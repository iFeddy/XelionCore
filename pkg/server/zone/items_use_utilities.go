package zone

import (
	"math/rand"
	"strings"
	"time"

	"github.com/iFeddy/XelionCore/pkg/data/item"
	"github.com/iFeddy/XelionCore/pkg/data/kq"
	"github.com/iFeddy/XelionCore/pkg/database"
	"github.com/iFeddy/XelionCore/pkg/network"
	"github.com/iFeddy/XelionCore/pkg/protocol"
)

// === Dept 2: iac_FoodEat (`0x0804`, `0x0805`) & Heartbeat compatibilidad ===

func (h *Handler) handleFoodEatCmd(client *network.Client, pkt *protocol.Packet) {
	// En Dept 2, 0x0804 y 0x0805 también transportan HEARTBEAT cuando no hay payload.
	if pkt == nil || pkt.Reader == nil || pkt.Reader.Remaining() == 0 {
		if pkt != nil && pkt.OpCode == protocol.PROTO_NC_MISC_HEARTBEAT_REQ {
			ack := protocol.NewPacketWriter(protocol.PROTO_NC_MISC_HEARTBEAT_ACK)
			_ = client.SendPacket(ack)
		}
		return
	}
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.Char == nil || h.charRepo == nil {
		return
	}
	slot, err := pkt.Reader.ReadByte()
	if err != nil {
		return
	}
	feedItem := h.findItemAt(player.Char.ID, 9, int16(slot))
	if feedItem == nil {
		return
	}
	foodInx := ""
	var feedAmt uint16
	if h.itemStore != nil {
		if info, ok := h.itemStore.GetItemInfo(feedItem.ItemID); ok && info != nil {
			foodInx = info.InxName
			if eff, hasEff := h.itemStore.GetItemUseEffect(info.InxName); hasEff && eff != nil && eff.UseValueA > 0 {
				feedAmt = eff.UseValueA
			}
		}
	}
	if _, fed := h.feedPlayerMoverWithFood(player, foodInx, feedAmt); fed {
		h.consumeItemUnits(player, feedItem, 1)
	}
}

// === Dept 12: UseAbort (`0x3019`), ActionByItem (`0x2067`), Minimon (`0x3050`, `0x1124..0x112A`) ===

// sp_NC_ITEM_USEABORT_CMD (Zone.exe VA 0x0053F960): valida bitmask 0x46 y limpia [esi+0x1D84] (timer de uso de ítem).
func (h *Handler) handleItemUseAbortCmd(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil {
		return
	}
	if !checkItemStateMask(player, 0x46) {
		return
	}
	h.cancelPendingItemUse(player)
	player.ItemUseEndAt = time.Time{}
}

func (h *Handler) handleActionByItemReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.Char == nil || h.charRepo == nil {
		return
	}
	slot, err := pkt.Reader.ReadByte()
	if err != nil {
		return
	}
	it := h.findItemAt(player.Char.ID, 9, int16(slot))
	sendAck := func(errCode uint16, emoticon uint8) {
		ack := protocol.NewPacketWriter(protocol.PROTO_NC_ACT_ACTIONBYITEM_ACK)
		ack.WriteUint16(errCode)
		ack.WriteByte(emoticon)
		_ = client.SendPacket(ack)
	}
	if it == nil || h.itemStore == nil {
		sendAck(0x0701, 0)
		return
	}
	info, ok := h.itemStore.GetItemInfo(it.ItemID)
	if !ok || info == nil {
		sendAck(0x0701, 0)
		return
	}
	emoticonID := h.resolveActionItemEmoticon(info)
	if emoticonID == 0 {
		emoticonID = 1
	}
	h.triggerItemActionsForItemID(player, it.ItemID)
	sendAck(0x0700, emoticonID)
}

func (h *Handler) handleMinimonEquipReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.Char == nil || h.charRepo == nil {
		return
	}
	slotNo, err := pkt.Reader.ReadByte()
	if err != nil {
		return
	}
	equipSlot, err := pkt.Reader.ReadByte()
	if err != nil {
		return
	}
	sendEquipAck := func(errCode uint16) {
		ack := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_EQUIP_ACK)
		ack.WriteUint16(errCode)
		_ = client.SendPacket(ack)
	}
	// Verificado en Zone.exe sp_NC_ITEM_MINIMON_EQUIP_REQ (0x0052D020):
	// bitmask 0x46 -> 0x0282; lock -> 0x0292; bounds/slot -> 0x0283; vacío -> 0x0284; clase/nivel -> 0x0285; éxito -> 0x0281.
	if !checkItemStateMask(player, 0x46) || player.ActiveTrade != nil || player.ActiveBooth != nil {
		sendEquipAck(0x0282)
		return
	}
	if int16(slotNo) >= bagPhysicalMaxSlots(9) || (equipSlot != 0x19 && equipSlot != 0x1C) {
		sendEquipAck(0x0283)
		return
	}
	if player.EquipInProgress {
		sendEquipAck(0x0292)
		return
	}
	player.EquipInProgress = true
	defer func() { player.EquipInProgress = false }()

	it := h.findItemAt(player.Char.ID, 9, int16(slotNo))
	if it == nil {
		sendEquipAck(0x0284)
		return
	}
	if tbl := h.getSHN("MinimonInfo"); tbl != nil && h.itemStore != nil {
		if info, ok := h.itemStore.GetItemInfo(it.ItemID); ok && info != nil {
			if tbl.FindRow("ItemIDX", info.InxName) == nil {
				sendEquipAck(0x0283)
				return
			}
		}
	}
	if !h.canEquipItem(player, it) {
		sendEquipAck(0x0285)
		return
	}
	if h.getBelongRule(it.ItemID).PutOnBelonged && h.charRepo != nil {
		_ = h.charRepo.SetItemOption(it.ItemKey, iotIsPutOnBelonged, 1)
	}
	// Colocar en slot de equipamiento (Box 8) e informar ambas celdas
	prevEquip := h.findItemAt(player.Char.ID, 8, int16(equipSlot))
	invenLoc := (uint16(9) << 10) | (uint16(slotNo) & 0x03FF)
	equipLoc := (uint16(8) << 10) | (uint16(equipSlot) & 0x03FF)
	if prevEquip != nil {
		_ = h.charRepo.ExchangeItemStorage(it.ItemKey, 8, int16(equipSlot), prevEquip.ItemKey, 9, int16(slotNo))
		prevEquip.StorageType = 9
		prevEquip.Storage = int16(slotNo)
		it.StorageType = 8
		it.Storage = int16(equipSlot)
		h.sendCellChangeFull(client, 8, int16(equipSlot), it, invenLoc)
		h.sendCellChangeFull(client, 9, int16(slotNo), prevEquip, equipLoc)
	} else {
		_ = h.charRepo.SetItemStorage(it.ItemKey, 8, int16(equipSlot))
		it.StorageType = 8
		it.Storage = int16(equipSlot)
		h.sendCellChangeFull(client, 9, int16(slotNo), nil, 0xFFFF)
		h.sendCellChangeFull(client, 8, int16(equipSlot), it, 0xFFFF)
	}
	sendEquipAck(0x0281)
	h.syncPlayerEquipsAndStats(player)
	h.broadcastEquipAppearance(player, equipSlot, it.ItemID, 0)
}

func (h *Handler) readMinimonSlots(pkt *protocol.Packet) [12]uint16 {
	var slots [12]uint16
	for i := 0; i < 12; i++ {
		v, err := pkt.Reader.ReadUint16()
		if err != nil {
			break
		}
		slots[i] = v
	}
	return slots
}

func (h *Handler) handleMinimonNormalOnReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.Char == nil || h.charRepo == nil {
		return
	}
	slots := h.readMinimonSlots(pkt)
	player.MinimonNormalSlots = slots
	for i, itemID := range slots {
		if itemID != 0 && itemID != 0xFFFF {
			_ = h.charRepo.SetMinimonAutoItem(player.Char.ID, 0, i, int(itemID))
		}
	}
	ack := protocol.NewPacketWriter(protocol.PROTO_NC_CHAR_USEITEM_MINIMON_NORMAL_ITEM_ON_ACK)
	ack.WriteUint16(0)
	_ = client.SendPacket(ack)
}

func (h *Handler) handleMinimonNormalOffReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.Char == nil || h.charRepo == nil {
		return
	}
	player.MinimonNormalSlots = [12]uint16{}
	for i := 0; i < 12; i++ {
		_ = h.charRepo.SetMinimonAutoItem(player.Char.ID, 0, i, 0)
	}
	ack := protocol.NewPacketWriter(protocol.PROTO_NC_CHAR_USEITEM_MINIMON_NORMAL_ITEM_OFF_ACK)
	ack.WriteUint16(0)
	_ = client.SendPacket(ack)
}

func (h *Handler) handleMinimonChargedOnReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.Char == nil || h.charRepo == nil {
		return
	}
	slots := h.readMinimonSlots(pkt)
	player.MinimonChargedSlots = slots
	for i, itemID := range slots {
		if itemID != 0 && itemID != 0xFFFF {
			_ = h.charRepo.SetMinimonAutoItem(player.Char.ID, 1, i, int(itemID))
		}
	}
	ack := protocol.NewPacketWriter(protocol.PROTO_NC_CHAR_USEITEM_MINIMON_CHARGED_ITEM_ON_ACK)
	ack.WriteUint16(0)
	_ = client.SendPacket(ack)
}

func (h *Handler) handleMinimonChargedOffReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.Char == nil || h.charRepo == nil {
		return
	}
	player.MinimonChargedSlots = [12]uint16{}
	for i := 0; i < 12; i++ {
		_ = h.charRepo.SetMinimonAutoItem(player.Char.ID, 1, i, 0)
	}
	ack := protocol.NewPacketWriter(protocol.PROTO_NC_CHAR_USEITEM_MINIMON_CHARGED_ITEM_OFF_ACK)
	ack.WriteUint16(0)
	_ = client.SendPacket(ack)
}

// === Dept 12: Durabilidad, Desligar, Chat Color, TermExtend, ClassChange, MapLink, Cofres (handleDiceGameStartReq vive en casino.go) ===

func (h *Handler) handleMHFurnitureEndureKitUseReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.Char == nil || h.charRepo == nil {
		return
	}
	invenSlot, err := pkt.Reader.ReadByte()
	if err != nil {
		return
	}
	furnHandle, err := pkt.Reader.ReadUint16()
	if err != nil {
		return
	}
	sendAck := func(endure uint32, code uint16) {
		ack := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_MH_FURNITURE_ENDURE_KIT_USE_ACK)
		ack.WriteUint32(endure)
		ack.WriteUint16(code)
		_ = client.SendPacket(ack)
	}

	if !checkItemStateMask(player, 0x46) || player.ActiveTrade != nil || player.ActiveBooth != nil {
		sendAck(0, 0x1A71)
		return
	}
	if player.CurrentMap == nil {
		sendAck(0, 0x1A72)
		return
	}
	// 0x005713FD / 0x005715BB: en MiniHouse (0x1A76) y dueño (0x1A7D)
	if player.InsideMiniHouseOwner == 0 {
		sendAck(0, 0x1A76)
		return
	}
	if player.InsideMiniHouseOwner != player.Char.ID {
		sendAck(0, 0x1A7D)
		return
	}
	kit := h.findItemAt(player.Char.ID, 9, int16(invenSlot))
	if kit == nil {
		sendAck(0, 0x1A73) // 0x0057162D
		return
	}
	if kit.Flags <= 0 {
		sendAck(0, 0x1A75) // 0x005716F7
		return
	}

	// Validar ItemFunc == 2 (ITEMFUNC_ENDUREKIT_F) si el ítem tiene definición en ItemInfo.shn
	hours := uint32(30 * 24)
	if h.itemStore != nil {
		if info, ok := h.itemStore.GetItemInfo(kit.ItemID); ok && info != nil {
			if info.ItemFunc != 0 && info.ItemFunc != 2 {
				sendAck(0, 0x1A74)
				return
			}
			if ceTbl := h.getSHN("ChargedEffect"); ceTbl != nil && info.InxName != "" {
				if ceRow := ceTbl.FindRow("ItemID", info.InxName); ceRow != nil {
					if kh := ceRow.GetUint16("KeepTime_Hour"); kh > 0 {
						hours = uint32(kh)
					} else if ev := ceRow.GetUint16("EffectValue"); ev > 0 {
						// Si EffectValue referencia un Handle de MiniHouseEndure.shn, tomar Endure[0]
						if mheTbl := h.getSHN("MiniHouseEndure"); mheTbl != nil {
							if mheRow := mheTbl.FindRowInt("Handle", int64(ev)); mheRow != nil && mheRow.ColumnCount() > 1 {
								if h0 := mheRow.GetIntAt(1); h0 > 0 {
									hours = uint32(h0)
								}
							}
						} else {
							hours = uint32(ev)
						}
					}
				}
			} else if eff, ok := h.itemStore.GetItemUseEffect(info.InxName); ok && eff != nil && eff.UseValueA > 0 {
				hours = uint32(eff.UseValueA) * 24
			}
		}
	}
	newEndure := EncodeShineDateTime(time.Now().Add(time.Duration(hours) * time.Hour))
	_ = h.charRepo.FurnitureEndureUpdate(player.Char.ID, kit.ItemKey, 0, int16(kit.Flags), int64(furnHandle), iotEndureEndTime, int64(newEndure))
	h.consumeItemUnits(player, kit, 1)

	st := h.currentMiniHouseOf(player)
	var furItemID uint16
	if st != nil {
		miniHousesMu.Lock()
		st.FurnitureEndure[furnHandle] = newEndure
		furItemID = st.FurnitureItems[furnHandle]
		miniHousesMu.Unlock()
	}
	endureGrade := h.resolveFurnitureEndureGrade(st, furnHandle, furItemID)

	// Zone.exe so_ply_MH_FurnitureEndureUpdate @ 0x00571265..0x0057128C:
	// PROTO_NC_MINIHOUSE_FURNITURE_ENDURE_CMD (0x8C61, 7B total = 2B opcode + 5B payload):
	//   [+0x02] uint8  nEndureFurnitureCnt = 1
	//   [+0x03] uint16 furniturehandle
	//   [+0x05] uint8  nEndureGrade
	//   [+0x06] uint8  bEffect = 1
	endCmd := protocol.NewPacketWriter(protocol.PROTO_NC_MINIHOUSE_FURNITURE_ENDURE_CMD)
	endCmd.WriteByte(1)
	endCmd.WriteUint16(furnHandle)
	endCmd.WriteByte(endureGrade)
	endCmd.WriteByte(1)
	if st != nil {
		h.broadcastMiniHouse(st, endCmd)
	} else {
		player.CurrentMap.Broadcast(endCmd, 0)
	}

	sendAck(newEndure, 0x1A70)
}

func (h *Handler) handleEndureChargeCommon(player *ZonePlayer, pkt *protocol.Packet, isShield bool) {
	chargingSlot, err := pkt.Reader.ReadByte()
	if err != nil {
		return
	}
	targetLoc, err := pkt.Reader.ReadUint16()
	if err != nil {
		return
	}
	box := uint8(targetLoc >> 10)
	slot := int16(targetLoc & 0x03FF)

	sendAck := func(charged uint32, errCode uint16) {
		op := protocol.PROTO_NC_ITEM_WEAPONENDURE_CHARGE_ACK
		if isShield {
			op = protocol.PROTO_NC_ITEM_SHIELDENDURE_CHARGE_ACK
		}
		ack := protocol.NewPacketWriter(op)
		ack.WriteUint32(charged)
		ack.WriteUint16(targetLoc)
		ack.WriteUint16(errCode)
		_ = player.Client.SendPacket(ack)
	}

	// 0x00519510 / 0x00519AB0: bitmask 0x06 -> 0x1A81; trade/booth -> 0x1A84; box != 8/9 -> 0x1A85
	if !checkItemStateMask(player, 0x06) {
		sendAck(0, 0x1A81)
		return
	}
	if player.ActiveTrade != nil || player.ActiveBooth != nil {
		sendAck(0, 0x1A84)
		return
	}
	if box != 8 && box != 9 {
		sendAck(0, 0x1A85)
		return
	}
	kit := h.findItemAt(player.Char.ID, 9, int16(chargingSlot))
	if kit == nil {
		sendAck(0, 0x1A88) // 0x00519767: kit faltante/inválido
		return
	}
	target := h.findItemAt(player.Char.ID, box, slot)
	if target == nil {
		sendAck(0, 0x1A86) // 0x005196F0: target faltante/inválido
		return
	}
	addEndure := uint32(0)
	maxEndure := uint32(0)
	if h.itemStore != nil {
		ceTbl := h.getSHN("ChargedEffect")
		if info, ok := h.itemStore.GetItemInfo(kit.ItemID); ok && info != nil {
			// Validar ChargedEffect.shn (EffectEnum==27, EffectValue) primero; fallback ItemUseEffect
			if ceTbl != nil && info.InxName != "" {
				if row := ceTbl.FindRow("ItemID", info.InxName); row != nil && row.GetUint32("EffectEnum") == 27 {
					if ev := row.GetUint16("EffectValue"); ev > 0 {
						addEndure = uint32(ev)
					}
				}
			}
			if addEndure == 0 {
				if eff, ok := h.itemStore.GetItemUseEffect(info.InxName); ok && eff != nil && eff.UseValueA > 0 {
					addEndure = uint32(eff.UseValueA)
				}
			}
		}
		if tInfo, ok := h.itemStore.GetItemInfo(target.ItemID); ok && tInfo != nil {
			if ceTbl != nil && tInfo.InxName != "" {
				if row := ceTbl.FindRow("ItemID", tInfo.InxName); row != nil && (row.GetUint32("EffectEnum") == 28 || row.GetUint16("EffectValue") > 0) {
					if ev := row.GetUint16("EffectValue"); ev > 0 {
						maxEndure = uint32(ev)
					}
				}
			}
		}
	}
	if addEndure == 0 {
		addEndure = 1000
	}
	if maxEndure == 0 {
		maxEndure = 10000
	}
	opts, _ := h.charRepo.GetItemOptions(target.ItemKey)
	curVal := uint32(opts[iotEndureEndTime])
	if curVal >= maxEndure {
		sendAck(curVal, 0x1A87) // 0x00519750: ya está al máximo
		return
	}
	cur := curVal + addEndure
	if cur > maxEndure {
		cur = maxEndure
	}
	_ = h.charRepo.CostumeWeaponEndureUpdate(player.Char.ID, kit.ItemKey, 0, int16(kit.Flags), target.ItemKey, iotEndureEndTime, int64(cur))
	h.consumeItemUnits(player, kit, 1)

	// 0x0051A463 / 0x0051AA73: emite SOLO 0x3036 / 0x3065 (sin 0x3037/0x3066 ni cellChange extra)
	sendAck(cur, 0x1A80)
}

func (h *Handler) handleWeaponEndureChargeReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.Char == nil || h.charRepo == nil {
		return
	}
	h.handleEndureChargeCommon(player, pkt, false)
}

func (h *Handler) handleShieldEndureChargeReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.Char == nil || h.charRepo == nil {
		return
	}
	h.handleEndureChargeCommon(player, pkt, true)
}

func (h *Handler) handleEquipBelongedCancelUseReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.Char == nil || h.charRepo == nil {
		return
	}
	cancelSlot, err := pkt.Reader.ReadByte()
	if err != nil {
		return
	}
	belongSlot, err := pkt.Reader.ReadByte()
	if err != nil {
		return
	}
	sendAck := func(errCode uint16) {
		ack := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_EQUIP_BELONGED_CANCEL_USE_ACK)
		ack.WriteUint16(errCode)
		_ = client.SendPacket(ack)
	}

	// 0x0051B9A0: bitmask 0x06 -> 0x2882; mapa null -> 0x2883; trade/booth -> 0x2887
	if !checkItemStateMask(player, 0x06) {
		sendAck(0x2882)
		return
	}
	if player.CurrentMap == nil {
		sendAck(0x2883)
		return
	}
	if player.ActiveTrade != nil || player.ActiveBooth != nil {
		sendAck(0x2887)
		return
	}
	targetIt := h.findItemAt(player.Char.ID, 9, int16(belongSlot))
	if targetIt == nil {
		sendAck(0x2888)
		return
	}
	cancelIt := h.findItemAt(player.Char.ID, 9, int16(cancelSlot))
	if cancelIt == nil {
		sendAck(0x2889)
		return
	}
	// 0x0051BBDF: !IA_IsDataPutOnBelonged -> 0x288C; 0x0051BC04: no está bound -> 0x288D
	if !h.getBelongRule(targetIt.ItemID).PutOnBelonged {
		sendAck(0x288C)
		return
	}
	if !h.isItemBound(targetIt) {
		sendAck(0x288D)
		return
	}
	// 0x0051BCE0: validar ItemFunc == 6 (ITEMFUNC_PUTON_CLEAR -> 0x288E) y 0x0051BD03: cancel.Grade != target.Grade -> 0x288F
	if h.itemStore != nil {
		cInfo, cOk := h.itemStore.GetItemInfo(cancelIt.ItemID)
		tInfo, tOk := h.itemStore.GetItemInfo(targetIt.ItemID)
		if cOk && cInfo != nil && cInfo.ItemFunc != 0 && cInfo.ItemFunc != 6 {
			sendAck(0x288E)
			return
		}
		if cOk && tOk && cInfo != nil && tInfo != nil && cInfo.Grade != tInfo.Grade {
			sendAck(0x288F)
			return
		}
	}
	if err := h.charRepo.PutOnBelongedCancel(player.Char.ID, cancelIt.ItemKey, 0, 0, targetIt.ItemKey, iotIsPutOnBelonged, 0); err != nil {
		sendAck(0x2882)
		return
	}
	h.consumeItemUnits(player, cancelIt, 1)
	h.sendCellChangeFull(client, 9, int16(belongSlot), targetIt, 0xFFFF)
	sendAck(0x2880)

	if h.gameLogDispatcher != nil && player.CurrentMap != nil {
		h.gameLogDispatcher.EnqueueType6(10, player.Char.ID, player.CurrentMap.MapID, player.Char.XPos, player.Char.YPos, 0, int(targetIt.ItemID), targetIt.ItemKey)
	}
}

func (h *Handler) handleChatColorChangeReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.Char == nil || h.charRepo == nil {
		return
	}
	slot, err := pkt.Reader.ReadByte()
	if err != nil {
		return
	}
	sendAck := func(errCode uint16, colorID uint8) {
		ack := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_CHAT_COLOR_CHANGE_ACK)
		ack.WriteUint16(errCode)
		ack.WriteByte(colorID)
		_ = client.SendPacket(ack)
	}
	// 0x0051E639 / 0x0051E6DB: estado/trade/booth -> 0x3602; mapa -> 0x3604; bounds -> 0x3603
	if !checkItemStateMask(player, 0x46) || player.ActiveTrade != nil || player.ActiveBooth != nil {
		sendAck(0x3602, 0)
		return
	}
	if player.CurrentMap == nil {
		sendAck(0x3604, 0)
		return
	}
	if int16(slot) >= bagPhysicalMaxSlots(9) {
		sendAck(0x3603, 0)
		return
	}
	it := h.findItemAt(player.Char.ID, 9, int16(slot))
	if it == nil || it.Flags <= 0 {
		sendAck(0x3605, 0) // 0x0051E880: celda vacía o lot == 0
		return
	}
	// Determinar tipo de tinte desde ChargedEffect.shn (EffectEnum==36: EffectValue 1=Font, 2=Balloon, 3=Both)
	isFont := true
	isBalloon := false
	if h.itemStore != nil {
		if info, ok := h.itemStore.GetItemInfo(it.ItemID); ok && info != nil {
			if info.DemandLv > 0 && uint32(player.Char.Level) < info.DemandLv {
				sendAck(0x3606, 0) // 0x0051E8FE
				return
			}
			resolvedFromSHN := false
			if ceTbl := h.getSHN("ChargedEffect"); ceTbl != nil && info.InxName != "" {
				if row := ceTbl.FindRow("ItemID", info.InxName); row != nil && row.GetUint32("EffectEnum") == 36 {
					switch row.GetUint16("EffectValue") {
					case 1:
						isFont, isBalloon, resolvedFromSHN = true, false, true
					case 2:
						isFont, isBalloon, resolvedFromSHN = false, true, true
					case 3:
						isFont, isBalloon, resolvedFromSHN = true, true, true
					}
				}
			}
			if !resolvedFromSHN {
				switch strings.ToLower(strings.TrimSpace(info.InxName)) {
				case "chatcolor01":
					isFont, isBalloon = true, false
				case "chatcolor02":
					isFont, isBalloon = false, true
				case "chatcolor03":
					isFont, isBalloon = true, true
				}
			}
		}
	}

	// Seleccionar un ChatColorID válido (> 0) desde ChatColor.shn evitando repetir el actual
	var candidates []uint8
	currentColor := player.Char.ChatFontColorID
	if !isFont && isBalloon {
		currentColor = player.Char.ChatBalloonColorID
	}
	if tbl := h.getSHN("ChatColor"); tbl != nil && len(tbl.Rows) > 0 {
		for _, r := range tbl.Rows {
			cid := uint8(r.GetByte("ChatColorID"))
			if cid == 0 {
				continue
			}
			if cid != currentColor {
				candidates = append(candidates, cid)
			}
		}
	}
	colorID := uint8(1)
	if len(candidates) > 0 {
		colorID = candidates[rand.Intn(len(candidates))]
	}

	player.ChatColorID = uint32(colorID) // so_ply_ChatColorInfoApply (0x00563AC0)
	if isFont {
		player.Char.ChatFontColorID = colorID
		_ = h.charRepo.SetChatFontColor(player.Char.ID, colorID)
	}
	if isBalloon {
		player.Char.ChatBalloonColorID = colorID
		_ = h.charRepo.SetChatBalloonColor(player.Char.ID, colorID)
	}
	h.consumeItemUnits(player, it, 1)
	sendAck(0x3600, colorID)
}

func (h *Handler) handleTermExtendReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.Char == nil || h.charRepo == nil {
		return
	}
	extSlot, err := pkt.Reader.ReadByte()
	if err != nil {
		return
	}
	termSlot, err := pkt.Reader.ReadByte()
	if err != nil {
		return
	}
	sendAck := func(errCode uint16) {
		ack := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_TERMEXTEND_ACK)
		ack.WriteUint16(errCode)
		_ = client.SendPacket(ack)
	}
	// 0x0051EC0E: estado/trade/booth/slot -> 0x361A; mapa -> 0x361C
	if !checkItemStateMask(player, 0x46) || player.ActiveTrade != nil || player.ActiveBooth != nil || int16(extSlot) >= bagPhysicalMaxSlots(9) || int16(termSlot) >= bagPhysicalMaxSlots(9) {
		sendAck(0x361A)
		return
	}
	if player.CurrentMap == nil {
		sendAck(0x361C)
		return
	}
	extIt := h.findItemAt(player.Char.ID, 9, int16(extSlot))
	termIt := h.findItemAt(player.Char.ID, 9, int16(termSlot))
	if extIt == nil || termIt == nil {
		sendAck(0x361D) // 0x0051EDEB / 0x0051F003: celda vacía
		return
	}
	if h.itemStore == nil {
		sendAck(0x361B)
		return
	}
	extInfo, _ := h.itemStore.GetItemInfo(extIt.ItemID)
	termInfo, _ := h.itemStore.GetItemInfo(termIt.ItemID)
	addHours := uint32(24 * 7)
	if extInfo != nil && extInfo.InxName != "" {
		if ceTbl := h.getSHN("ChargedEffect"); ceTbl != nil {
			if ceRow := ceTbl.FindRow("ItemID", extInfo.InxName); ceRow != nil {
				if kh := ceRow.GetUint16("KeepTime_Hour"); kh > 0 {
					addHours = uint32(kh)
				}
			}
		}
	}
	if tbl := h.getSHN("TermExtendMatch"); tbl != nil && extInfo != nil && termInfo != nil {
		matched := false
		for _, r := range tbl.Rows {
			if strings.EqualFold(r.GetString("ExtendItemIDX"), extInfo.InxName) &&
				strings.EqualFold(r.GetString("TermItemIDX"), termInfo.InxName) {
				matched = true
				break
			}
		}
		if !matched {
			sendAck(0x3620) // 0x0051F17B: sin fallback permisivo
			return
		}
	}

	// 0x0051F237..0x0051F2E2: extender en horas usando formato oficial ShineDateTime con tope now + 2160h (90 días)
	opts, _ := h.charRepo.GetItemOptions(termIt.ItemKey)
	now := time.Now()
	baseTime := now
	rawExisting := opts[iotUseableDateTime]
	if rawExisting == 0 {
		rawExisting = opts[iotDeleteDateTime]
	}
	if rawExisting > 0 {
		if dt, ok := DecodeShineDateTime(uint32(rawExisting)); ok && dt.Year() >= 2000 && dt.Year() <= 2100 {
			if dt.After(baseTime) {
				baseTime = dt
			}
		} else if rawExisting > now.Unix() {
			baseTime = time.Unix(rawExisting, 0)
		}
	}
	newEndTime := baseTime.Add(time.Duration(addHours) * time.Hour)
	maxEndTime := now.Add(2160 * time.Hour) // 0x870 = 2160 horas = 90 días
	if newEndTime.After(maxEndTime) {
		newEndTime = maxEndTime
	}
	newEndSDT := EncodeShineDateTime(newEndTime)
	_ = h.charRepo.SetItemOption(termIt.ItemKey, iotUseableDateTime, int64(newEndSDT))
	_ = h.charRepo.SetItemOption(termIt.ItemKey, iotDeleteDateTime, int64(newEndSDT))
	if termInfo != nil && (termInfo.Class == 9 || termInfo.Class == 26 || termInfo.Class == 37) {
		_ = h.charRepo.SetItemOption(termIt.ItemKey, iotEndureEndTime, int64(newEndSDT))
	}
	h.consumeItemUnits(player, extIt, 1)
	h.sendCellChangeFull(client, 9, int16(termSlot), termIt, 0xFFFF)
	sendAck(0x3618)

	if h.gameLogDispatcher != nil && player.CurrentMap != nil {
		h.gameLogDispatcher.EnqueueType6(11, player.Char.ID, player.CurrentMap.MapID, player.Char.XPos, player.Char.YPos, 0, int(termIt.ItemID), int64(newEndSDT))
	}
}

// siblingThirdClass implementa el XOR de bits oficial de sp_NC_ITEM_CLASS_CHANGE_REQ (0x0051F704..0x0051F74B):
// intercambia entre las 2 clases hermanas de 3.er job (rechaza el resto con ok=false -> 0x3682).
func siblingThirdClass(job byte) (byte, bool) {
	switch job {
	case 4: // Gladiator <-> Knight
		return 5, true
	case 5:
		return 4, true
	case 9: // HolyKnight <-> Guardian
		return 10, true
	case 10:
		return 9, true
	case 14: // SharpShooter <-> Ranger
		return 15, true
	case 15:
		return 14, true
	case 19: // Warrock <-> Wizard
		return 20, true
	case 20:
		return 19, true
	case 24: // Closer <-> Assassin
		return 25, true
	case 25:
		return 24, true
	default:
		return 0, false
	}
}

func (h *Handler) handleClassChangeReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.Char == nil || h.charRepo == nil {
		return
	}
	stuffSlot, err := pkt.Reader.ReadByte()
	if err != nil {
		return
	}
	sendAck := func(errCode uint16) {
		ack := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_CLASS_CHANGE_ACK)
		ack.WriteUint16(errCode)
		_ = client.SendPacket(ack)
	}

	if !checkItemStateMask(player, 0x46) || player.ActiveTrade != nil || player.ActiveBooth != nil {
		sendAck(0x3681)
		return
	}
	// 0x0051F704..0x0051F74B: clase hermana de 3.er job (sino 0x3682)
	newClass, validJob := siblingThirdClass(player.Char.Job)
	if !validJob {
		sendAck(0x3682)
		return
	}
	// 0x0051FA1B..0x0051FA50: equipamiento (Box 8) debe estar completamente vacío -> 0x3685
	if allItems, err := h.charRepo.GetCharacterItems(player.Char.ID); err == nil {
		for _, eq := range allItems {
			if eq != nil && eq.StorageType == 8 {
				sendAck(0x3685)
				return
			}
		}
	}
	// 0x0051FB23..0x0051FBEB: ítem debe ser word [0x14D504D4] ("ClassChange") y lot > 0 -> 0x3684
	stuff := h.findItemAt(player.Char.ID, 9, int16(stuffSlot))
	if stuff == nil || stuff.Flags <= 0 {
		sendAck(0x3684)
		return
	}
	if ccID, hasCC := h.getSpecialItemID("ClassChange"); hasCC && stuff.ItemID != ccID {
		sendAck(0x3684)
		return
	}

	// 0x0051FCC0..0x0051FEA0: borrar skills exclusivas del 3.er job anterior y reembolsar costo en Cen
	var refundCen int64
	if h.dataStore != nil && h.dataStore.SkillCatalog != nil {
		if learned, err := h.charRepo.GetCharacterSkills(player.Char.ID); err == nil {
			for _, sk := range learned {
				if sk == nil {
					continue
				}
				var remove bool
				var scrollInx string
				if sk.SkillNo >= PassiveSkillIDOffset {
					if ps := h.dataStore.SkillCatalog.PassivesByID[sk.SkillNo-PassiveSkillIDOffset]; ps != nil && ps.UseClass > 0 {
						if !h.dataStore.SkillCatalog.CanClassUseSkill(ps.UseClass, newClass) {
							remove = true
							scrollInx = ps.InxName
						}
					}
				} else if as := h.dataStore.SkillCatalog.Get(sk.SkillNo); as != nil && as.UseClass > 0 {
					if !h.dataStore.SkillCatalog.CanClassUseSkill(as.UseClass, newClass) {
						remove = true
						scrollInx = as.InxName
					}
				}
				if remove {
					_ = h.charRepo.DeleteCharacterSkill(player.Char.ID, int16(sk.SkillNo))
					if player.LearnedSkills != nil {
						delete(player.LearnedSkills, sk.SkillNo)
					}
					if scrollInx != "" && h.itemStore != nil {
						if sInfo, ok := h.itemStore.GetItemInfoByName(scrollInx); ok && sInfo != nil && sInfo.BuyPrice > 0 {
							refundCen += int64(sInfo.BuyPrice)
						}
					}
				}
			}
		}
	}

	player.Char.Job = newClass
	player.Char.Sync()
	if refundCen > 0 {
		player.Char.TCharacterState.Money += refundCen
		h.syncPlayerMoney(player)
	}
	_ = h.charRepo.UpdateCharacter(player.Char)
	player.RecalculatePassiveStats(h.dataStore)
	h.consumeItemUnits(player, stuff, 1)

	// gds_NC_ITEMDB_CLASS_CHANGE_ACK (0x004696C1): emite SOLO 0x305F (NO 0x3060!)
	sendAck(0x3680)

	if h.gameLogDispatcher != nil && player.CurrentMap != nil {
		h.gameLogDispatcher.EnqueueType6(12, player.Char.ID, player.CurrentMap.MapID, player.Char.XPos, player.Char.YPos, 0, int(newClass), stuff.ItemKey)
	}
}

func (h *Handler) handleMapLinkScrollReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.Char == nil || h.charRepo == nil {
		return
	}
	targetMapID, err := pkt.Reader.ReadUint32()
	if err != nil {
		return
	}

	sendAck := func(errCode uint16, lvFrom, lvTo uint8) {
		ack := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_MAPLINK_SCROLL_ACK)
		ack.WriteUint16(errCode)
		ack.WriteByte(lvFrom)
		ack.WriteByte(lvTo)
		_ = client.SendPacket(ack)
	}

	// 0x00520190 / 0x0052070C: bitmask 0x46/trade/booth -> 0x3751
	if !checkItemStateMask(player, 0x46) || player.ActiveTrade != nil || player.ActiveBooth != nil {
		sendAck(0x3751, 0, 0)
		return
	}
	// 0x005201AE: targetMapID == 0 -> 0x374E
	if targetMapID == 0 {
		sendAck(0x374E, 0, 0)
		return
	}
	// 0x00520204: mapa actual nulo -> 0x3752
	if player.CurrentMap == nil {
		sendAck(0x3752, 0, 0)
		return
	}
	if !CanMapLinkOut(player.CurrentMap) {
		sendAck(0x3752, 0, 0)
		return
	}
	if h.fieldStore == nil {
		sendAck(0x374C, 0, 0)
		return
	}
	fld, ok := h.fieldStore.GetFieldBySerial(int(targetMapID))
	if !ok || fld == nil {
		sendAck(0x374C, 0, 0)
		return
	}
	if !CanMapLinkIn(fld) {
		sendAck(0x374C, 0, 0)
		return
	}
	// 0x0052024F: destino == mapa actual -> 0x374F
	if strings.EqualFold(fld.MapID, player.CurrentMap.MapID) {
		sendAck(0x374F, 0, 0)
		return
	}
	// Leer rango de nivel desde FieldLvCondition.shn (no columnas inexistentes de MapInfo.shn)
	lvFrom, lvTo, foundLv := LookupFieldLvCondition(h.dataStore, fld.MapID, 1)
	if !foundLv {
		lvFrom, lvTo = 0, 150
	}
	// 0x0052028A..0x005202AC: level < LvFrom || level > LvTo -> 0x374D
	if player.Char.Level < lvFrom || player.Char.Level > lvTo {
		sendAck(0x374D, lvFrom, lvTo)
		return
	}

	// 0x005203B4..0x00520544: buscar, validar y CONSUMIR word [0x14D504D6] ("WorldLink") -> 0x3749 si falta
	wlID, hasWL := h.getSpecialItemID("WorldLink")
	if !hasWL {
		sendAck(0x3750, 0, 0)
		return
	}
	var scrollItem *database.Item
	if items, err := h.charRepo.GetCharacterItems(player.Char.ID); err == nil {
		for _, it := range items {
			if it != nil && it.StorageType == 9 && it.ItemID == wlID && it.Flags > 0 {
				scrollItem = it
				break
			}
		}
	}
	if scrollItem == nil {
		sendAck(0x3749, 0, 0)
		return
	}
	if h.itemStore != nil {
		if wlInfo, ok := h.itemStore.GetItemInfo(wlID); ok && wlInfo != nil && wlInfo.DemandLv > 0 && uint32(player.Char.Level) < wlInfo.DemandLv {
			sendAck(0x374A, 0, 0)
			return
		}
	}
	h.consumeItemUnits(player, scrollItem, 1)

	rx, ry := 0, 0
	if len(fld.Respawn.Spots) > 0 {
		rx = fld.Respawn.Spots[0].X
		ry = fld.Respawn.Spots[0].Y
	}
	// gds_NC_ITEMDB_MAPLINK_ITEM_CONSUME_ACK (0x004699AD): éxito envía lvFrom=0, lvTo=0
	sendAck(0x3748, 0, 0)
	h.WarpPlayer(player, fld.MapID, rx, ry, 0)
}

// openTreasureChestItem abre un cofre o MysteryVault según TreasureReward.json o MysteryVaultServer.shn.
func (h *Handler) openTreasureChestItem(player *ZonePlayer, chestItem *database.Item) ([]*database.Item, bool) {
	if player == nil || chestItem == nil || h.itemStore == nil {
		return nil, false
	}
	info, ok := h.itemStore.GetItemInfo(chestItem.ItemID)
	if !ok || info == nil {
		return nil, false
	}

	var granted []*database.Item
	applyUpgradeAndSync := func(created *database.Item, upgMin, upgMax int) {
		if created == nil || h.charRepo == nil || upgMax <= 0 {
			return
		}
		if upgMin < 0 {
			upgMin = 0
		}
		if upgMax < upgMin {
			upgMax = upgMin
		}
		upg := upgMin
		if upgMax > upgMin {
			upg += rand.Intn(upgMax - upgMin + 1)
		}
		if upg > 0 {
			_ = h.charRepo.SetItemOption(created.ItemKey, iotUpgradeGrade, int64(upg))
			if player.Client != nil {
				h.sendCellChangeFull(player.Client, 9, created.Storage, created, 0xFFFF)
			}
		}
	}

	if container, ok := h.itemStore.GetContainer(info.InxName); ok && container != nil && len(container.Rewards) > 0 {
		if container.MinLot >= len(container.Rewards) && container.MinLot > 1 {
			// Entrega múltiple garantizada (ej. cápsulas/cofres con minLot == len(rewards))
			for i := range container.Rewards {
				r := &container.Rewards[i]
				if rwInfo, ok := h.itemStore.GetItemInfoByName(r.ItemID); ok && rwInfo != nil {
					lot := uint32(r.Lot)
					if lot == 0 {
						lot = 1
					}
					if created, added := h.addItemToInventory(player, rwInfo.ID, lot, nil); added {
						applyUpgradeAndSync(created, r.UpgradeMin, r.UpgradeMax)
						granted = append(granted, created)
					}
				}
			}
		} else {
			numRolls := container.MinLot
			if numRolls <= 0 {
				numRolls = 1
			}
			if container.MaxLot > numRolls {
				numRolls += rand.Intn(container.MaxLot - numRolls + 1)
			}
			totalRate := 0
			for _, r := range container.Rewards {
				if r.Rate > 0 {
					totalRate += r.Rate
				}
			}
			for rollIdx := 0; rollIdx < numRolls; rollIdx++ {
				var picked *item.TreasureRewardItem
				if totalRate > 0 {
					roll := rand.Intn(totalRate)
					acc := 0
					for i := range container.Rewards {
						r := &container.Rewards[i]
						if r.Rate <= 0 {
							continue
						}
						acc += r.Rate
						if roll < acc {
							picked = r
							break
						}
					}
				} else {
					picked = &container.Rewards[rand.Intn(len(container.Rewards))]
				}
				if picked != nil {
					if rwInfo, ok := h.itemStore.GetItemInfoByName(picked.ItemID); ok && rwInfo != nil {
						lot := uint32(picked.Lot)
						if lot == 0 {
							lot = 1
						}
						if created, added := h.addItemToInventory(player, rwInfo.ID, lot, nil); added {
							applyUpgradeAndSync(created, picked.UpgradeMin, picked.UpgradeMax)
							granted = append(granted, created)
						}
					}
				}
			}
		}
	} else if mvTbl := h.getSHN("MysteryVaultServer"); mvTbl != nil {
		// BaseClass: Fighter=0 (1..5), Cleric=2 (6..10), Archer=1 (11..15), Mage=3 (16..20), Trickster=4 (21..25), Crusader=5 (26..27)
		baseCls := uint32(6)
		if player.Char != nil {
			switch {
			case player.Char.Job >= 1 && player.Char.Job <= 5:
				baseCls = 0
			case player.Char.Job >= 6 && player.Char.Job <= 10:
				baseCls = 2
			case player.Char.Job >= 11 && player.Char.Job <= 15:
				baseCls = 1
			case player.Char.Job >= 16 && player.Char.Job <= 20:
				baseCls = 3
			case player.Char.Job >= 21 && player.Char.Job <= 25:
				baseCls = 4
			case player.Char.Job >= 26 && player.Char.Job <= 27:
				baseCls = 5
			}
		}
		// Agrupar filas válidas por columna Group y sortear 1 recompensa ponderada por Rate en cada grupo
		type mvEntry struct {
			itemID uint16
			lot    uint32
			rate   int
		}
		byGroup := make(map[uint8][]mvEntry)
		var groupOrder []uint8
		for _, r := range mvTbl.Rows {
			if !strings.EqualFold(r.GetString("MV_GroupItemInx"), info.InxName) {
				continue
			}
			reqCls := r.GetUint32("ChrClass")
			if reqCls != 6 && reqCls != baseCls {
				continue
			}
			rwIdx := strings.TrimSpace(r.GetString("ItemInx"))
			rwInfo, ok := h.itemStore.GetItemInfoByName(rwIdx)
			if !ok || rwInfo == nil {
				continue
			}
			lot := r.GetUint32("Lot")
			if lot == 0 {
				lot = 1
			}
			grp := r.GetByte("Group")
			if _, exists := byGroup[grp]; !exists {
				groupOrder = append(groupOrder, grp)
			}
			byGroup[grp] = append(byGroup[grp], mvEntry{
				itemID: rwInfo.ID,
				lot:    lot,
				rate:   int(r.GetUint16("Rate")),
			})
		}
		for _, grp := range groupOrder {
			entries := byGroup[grp]
			if len(entries) == 0 {
				continue
			}
			totalRate := 0
			for _, e := range entries {
				if e.rate > 0 {
					totalRate += e.rate
				}
			}
			var chosen *mvEntry
			if totalRate > 0 {
				roll := rand.Intn(totalRate)
				acc := 0
				for i := range entries {
					if entries[i].rate <= 0 {
						continue
					}
					acc += entries[i].rate
					if roll < acc {
						chosen = &entries[i]
						break
					}
				}
			} else {
				chosen = &entries[rand.Intn(len(entries))]
			}
			if chosen != nil {
				if created, added := h.addItemToInventory(player, chosen.itemID, chosen.lot, nil); added {
					granted = append(granted, created)
				}
			}
		}
	} else if h.dataStore != nil && h.dataStore.KQStore != nil {
		// KingdomQuestRew.shn -> ShineReward.shn (cajas KQBox_* como KQBox_KingSlime)
		grantShineReward := func(sr *kq.SHINE_REWARD) bool {
			if sr == nil {
				return false
			}
			switch sr.RewardType {
			case kq.ShineRewardTypeItem:
				itemID, _, found := h.igc_Getitem(sr.ArgumentString(), player.Char.Job)
				if !found || itemID == 0xFFFF {
					return false
				}
				qty := sr.Quantity
				if qty == 0 {
					qty = 1
				}
				var opts []item.ItemStatOption
				if sr.OptionDegree > 0 {
					if rInfo, ok := h.itemStore.GetItemInfo(itemID); ok && rInfo != nil {
						opts = h.RollItemRandomOptions(rInfo.InxName)
					}
				}
				created, added := h.addItemToInventory(player, itemID, qty, opts)
				if !added || created == nil {
					return false
				}
				// Aplicar Upgrade[0..9] ponderado desde ShineReward.shn si está definido
				totalUpgRate := 0
				for _, ur := range sr.Upgrade {
					totalUpgRate += int(ur)
				}
				if totalUpgRate > 0 && h.charRepo != nil {
					roll := rand.Intn(totalUpgRate)
					acc := 0
					for lv, ur := range sr.Upgrade {
						acc += int(ur)
						if roll < acc {
							if lv > 0 {
								_ = h.charRepo.SetItemOption(created.ItemKey, iotUpgradeGrade, int64(lv))
								if player.Client != nil {
									h.sendCellChangeFull(player.Client, 9, created.Storage, created, 0xFFFF)
								}
							}
							break
						}
					}
				}
				granted = append(granted, created)
				return true
			case kq.ShineRewardTypeExp:
				if sr.Quantity > 0 && player.Char != nil {
					mapID := ""
					if player.CurrentMap != nil {
						mapID = player.CurrentMap.MapID
					}
					h.AddPlayerExpAndCheckLevelUp(player, uint64(sr.Quantity), 1, 1, 0, 0, mapID)
					return true
				}
			case kq.ShineRewardTypeCen:
				if sr.Quantity > 0 && player.Char != nil {
					player.Char.TCharacterState.Money += int64(sr.Quantity)
					h.syncPlayerMoney(player)
					return true
				}
			case kq.ShineRewardTypeFame:
				if sr.Quantity > 0 && player.Char != nil {
					beforeFame := player.Char.TCharacterState.Fame
					if h.charRepo != nil {
						_ = h.charRepo.AddCharFame(player.Char.ID, int(sr.Quantity))
					}
					if player.Char.TCharacterState.Fame == beforeFame {
						player.Char.TCharacterState.Fame += int(sr.Quantity)
					}
					return true
				}
			}
			return false
		}
		for i := range h.dataStore.KQStore.Rewards {
			rew := &h.dataStore.KQStore.Rewards[i]
			if !strings.EqualFold(strings.TrimSpace(rew.BoxItemIndex()), info.InxName) {
				continue
			}
			nonItemGranted := false
			for slot := 0; slot < len(rew.Reward); slot++ {
				if rew.Reward[slot] == 0 {
					continue
				}
				rate := int(rew.RewardRate[slot])
				if rate > 0 && rand.Intn(1000) >= rate {
					continue
				}
				sr, ok := h.dataStore.KQStore.GetShineReward(rew.Reward[slot])
				if ok && grantShineReward(sr) && sr.RewardType != kq.ShineRewardTypeItem {
					nonItemGranted = true
				}
			}
			// Si ningún roll salió por RNG, garantizar al menos el primer ítem válido de la caja KQ.
			if len(granted) == 0 && !nonItemGranted {
				for slot := 0; slot < len(rew.Reward); slot++ {
					if rew.Reward[slot] == 0 {
						continue
					}
					sr, ok := h.dataStore.KQStore.GetShineReward(rew.Reward[slot])
					if ok && grantShineReward(sr) {
						break
					}
				}
			}
			if nonItemGranted && len(granted) == 0 {
				h.consumeItemUnits(player, chestItem, 1)
				return nil, true
			}
			break
		}
	}

	if len(granted) == 0 {
		return nil, false
	}
	h.consumeItemUnits(player, chestItem, 1)
	if h.gameLogDispatcher != nil && player.CurrentMap != nil {
		h.gameLogDispatcher.EnqueueType6(13, player.Char.ID, player.CurrentMap.MapID, player.Char.XPos, player.Char.YPos, 0, int(granted[0].ItemID), granted[0].ItemKey)
	}
	return granted, true
}
