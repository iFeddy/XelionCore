package zone

import (
	"math"
	"strings"

	"github.com/iFeddy/XelionCore/pkg/data/item"
	"github.com/iFeddy/XelionCore/pkg/database"
	"github.com/iFeddy/XelionCore/pkg/network"
	"github.com/iFeddy/XelionCore/pkg/protocol"
)

// Códigos de respuesta oficiales de Zone.exe para NC_ITEM Buy/Sell/Repurchase/Storage
const (
	errItemBuySuccess   uint16 = 0x0201
	errItemBuyNotInShop uint16 = 0x0203
	errItemBuyState     uint16 = 0x0204
	errItemBuyFull      uint16 = 0x020A
	errItemBuyNoCen     uint16 = 0x020B
	errItemBuyNoFame    uint16 = 0x020C
	errItemBuyUnique0D  uint16 = 0x020D
	errItemBuyNoGBCoin  uint16 = 0x020E
	errItemBuyNoToken   uint16 = 0x020F
	errItemBuyDemandLv  uint16 = 0x0211

	errItemSellSuccess uint16 = 0x0381
	errItemSellState   uint16 = 0x0382
	errItemSellMissing uint16 = 0x0383
	errItemSellBadSlot uint16 = 0x0384
	errItemSellOverLot uint16 = 0x0385
	errItemSellNoSell  uint16 = 0x038F

	errItemRepurchaseSuccess     uint16 = 0x3668
	errItemRepurchaseState       uint16 = 0x3669
	errItemRepurchaseFail        uint16 = 0x366A
	errItemRepurchaseDemandLv    uint16 = 0x366B
	errItemRepurchaseNoCen       uint16 = 0x366C
	errItemRepurchaseFull        uint16 = 0x366D
	errItemRepurchaseBadMerchant uint16 = 0x3671

	errItemStorageSuccess uint16 = 0x0F80
	errItemStorageState   uint16 = 0x0F81
	errItemStorageFail    uint16 = 0x0F82
	errItemStorageNoCen   uint16 = 0x0F83

	errGuildStorageSuccess uint16 = 0x1480
	errGuildStorageState   uint16 = 0x1481
	errGuildStorageNoGuild uint16 = 0x1482
	errGuildStorageNoCen   uint16 = 0x1483
	errGuildStorageDenied  uint16 = 0x1484

	errAcademyWithdrawSuccess uint16 = 0x17E0
	errAcademyWithdrawLock    uint16 = 0x17E1
	errAcademyWithdrawState   uint16 = 0x17E2
	errAcademyWithdrawNoGuild uint16 = 0x17E3
	errAcademyWithdrawNoCen   uint16 = 0x17E4
	errAcademyWithdrawDenied  uint16 = 0x17E5

	errAcademyDepositSuccess uint16 = 0x19A0
	errAcademyDepositLock    uint16 = 0x19A1
	errAcademyDepositState   uint16 = 0x19A2
	errAcademyDepositNoGuild uint16 = 0x19A3
	errAcademyDepositNoCen   uint16 = 0x19A4

	errAcademyStorageSuccess uint16 = 0x17D8
)

// so_ply_NpcReaction (Zone.exe VA 0x00523B10..0x00523C60):
// emite PROTO_NC_ACT_NPC_ACTION_CMD (0x2072, 9B total = 2B opcode + 7B payload):
//   +0x02: actionType (uint8)
//   +0x03: npcHandle  (uint16)
//   +0x05: nECode     (uint32, resuelto desde ReactionType.shn si el NPC coincide)
func (h *Handler) sendNpcReaction(player *ZonePlayer, actionType uint8) {
	if player == nil || player.Client == nil || player.OpenNPCHandle == 0 {
		return
	}
	var ecode uint32
	if player.CurrentMap != nil && h.dataStore != nil && h.dataStore.ReactionTypeCatalog != nil {
		if npc, ok := player.CurrentMap.GetNPC(player.OpenNPCHandle); ok && npc != nil {
			if code, found := h.dataStore.ReactionTypeCatalog.Lookup(actionType, npc.Name); found {
				ecode = code
			}
		}
	}
	pw := protocol.NewPacketWriter(protocol.PROTO_NC_ACT_NPC_ACTION_CMD)
	pw.WriteByte(actionType)
	pw.WriteUint16(player.OpenNPCHandle)
	pw.WriteUint32(ecode)
	_ = player.Client.SendPacket(pw)
}

// lookupMerchantCity implementa MerchantCityData::mcd_city (XelZone.exe @ 0x004C7860)
// leyendo ItemMerchantInfo.shn (Map -> Sub: Rou=0, Eld=1, Urg=2, ...).
func (h *Handler) lookupMerchantCity(mapID string) (uint8, bool) {
	if h == nil || mapID == "" {
		return 0, false
	}
	tbl := h.getSHN("ItemMerchantInfo")
	if tbl == nil || len(tbl.Rows) == 0 {
		return 0, false
	}
	norm := strings.TrimSpace(mapID)
	for i := range tbl.Rows {
		r := &tbl.Rows[i]
		if strings.EqualFold(strings.TrimSpace(r.GetString("Map")), norm) {
			return r.GetByte("Sub"), true
		}
	}
	return 0, false
}

// resolveMerchantCityItems implementa el catálogo por ciudad de NPCRole_Merchant::nrm_ShopMenuOpen
// (XelZone.exe @ 0x004C287E): cruza ItemMerchantInfo.shn (Map -> Sub) con ItemInfoServer.shn (MarketIndex + City > 0).
func (h *Handler) resolveMerchantCityItems(mapID string, marketIndex string) []*item.ItemInfo {
	if h == nil || h.itemStore == nil || marketIndex == "" {
		return nil
	}
	if _, ok := h.lookupMerchantCity(mapID); !ok {
		return nil
	}
	srvTbl := h.getSHN("ItemInfoServer")
	if srvTbl == nil {
		return nil
	}
	var out []*item.ItemInfo
	for i := range srvTbl.Rows {
		r := &srvTbl.Rows[i]
		if !strings.EqualFold(strings.TrimSpace(r.GetString("MarketIndex")), marketIndex) {
			continue
		}
		if r.GetByte("City") == 0 {
			continue
		}
		id := uint16(r.GetUint32("ID"))
		if info, ok := h.itemStore.GetItemInfo(id); ok && info != nil {
			out = append(out, info)
		}
	}
	return out
}

// isItemSoldByMerchantCity verifica si un ítem pertenece al catálogo de ciudad (ItemMerchantInfo.shn + ItemInfoServer.shn).
func (h *Handler) isItemSoldByMerchantCity(mapID string, marketIndex string, info *item.ItemInfo) bool {
	if h == nil || info == nil || marketIndex == "" {
		return false
	}
	if _, ok := h.lookupMerchantCity(mapID); !ok {
		return false
	}
	return strings.EqualFold(strings.TrimSpace(info.MarketIndex), marketIndex) && info.City > 0
}

// handleItemBuyReq implementa sp_NC_ITEM_BUY_REQ (0x3003, VA 0x00524A60) contra NPCItemList/*.json e ItemMoney.shn.
func (h *Handler) handleItemBuyReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.Char == nil || h.charRepo == nil {
		return
	}

	itemID, err := pkt.Reader.ReadUint16()
	if err != nil {
		return
	}
	lot, err := pkt.Reader.ReadUint32()
	if err != nil {
		return
	}

	sendBuyAck := func(errCode uint16) {
		ack := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_BUY_ACK)
		ack.WriteUint16(errCode)
		_ = client.SendPacket(ack)
	}

	// 0x00524AE3: bitmask 0x46 -> 0x0204
	if !checkItemStateMask(player, 0x46) || player.ActiveTrade != nil || player.ActiveBooth != nil {
		sendBuyAck(errItemBuyState)
		return
	}
	if lot == 0 || h.itemStore == nil {
		sendBuyAck(errItemBuyNotInShop)
		return
	}
	info, ok := h.itemStore.GetItemInfo(itemID)
	if !ok || info == nil {
		sendBuyAck(errItemBuyNotInShop)
		return
	}

	// 0x00524BCE..0x00524BE7: DemandLv / BuyDemandLv -> 0x0211
	reqLv := info.DemandLv
	if uint32(info.BuyDemandLv) > reqLv {
		reqLv = uint32(info.BuyDemandLv)
	}
	if uint32(player.Char.Level) < reqLv {
		sendBuyAck(errItemBuyDemandLv)
		return
	}

	// 0x00524C1B..0x00524C75: exigir NPC mercader abierto y validar su catálogo oficial -> 0x0203
	if player.OpenNPCMobID == 0 || player.CurrentMap == nil || h.dataStore == nil || h.dataStore.NPCItem == nil {
		sendBuyAck(errItemBuyNotInShop)
		return
	}
	var openNPC *ZoneNPC
	for _, n := range player.CurrentMap.GetAllNPCs() {
		if n != nil && n.MobID == player.OpenNPCMobID {
			openNPC = n
			break
		}
	}
	if openNPC == nil {
		sendBuyAck(errItemBuyNotInShop)
		return
	}
	// data/NPCItemList/<MobName>.json se indexa por MobName (openNPC.Name); fallback a RoleArg
	// y, si no existe JSON explícito, al catálogo oficial por ciudad (ItemMerchantInfo.shn + ItemInfoServer.shn).
	merchant, exists := h.dataStore.NPCItem.GetMerchant(openNPC.Name)
	if (!exists || merchant == nil) && openNPC.RoleArg != "" {
		merchant, exists = h.dataStore.NPCItem.GetMerchant(openNPC.RoleArg)
	}
	inShop := exists && merchant != nil && merchant.HasItem(info.InxName)
	if !inShop && (!exists || merchant == nil) && openNPC.RoleArg != "" && player.CurrentMap != nil {
		inShop = h.isItemSoldByMerchantCity(player.CurrentMap.MapID, openNPC.RoleArg, info)
	}
	if !inShop {
		sendBuyAck(errItemBuyNotInShop)
		return
	}

	// 0x00524F56..0x00524F63: clamp lot = min(lot, MaxLot) sin mutar por ItemShop.shn
	maxLot := info.MaxLot
	if maxLot == 0 {
		maxLot = 1
	}
	actualLot := lot
	if actualLot > maxLot {
		actualLot = maxLot
	}

	// 0x00524E80..0x00524F31: ítem clase 0x0D único en Box 9 -> 0x020D
	items, _ := h.charRepo.GetCharacterItems(player.Char.ID)
	if info.Class == 0x0D {
		for _, it := range items {
			if it != nil && it.StorageType == 9 {
				if exInfo, exOk := h.itemStore.GetItemInfo(it.ItemID); exOk && exInfo != nil && exInfo.Class == 0x0D {
					sendBuyAck(errItemBuyUnique0D)
					return
				}
			}
		}
	}

	// 0x00526AC0 (so_ply_ItemBuyItemMoney): suma tokens a través de TODOS los stacks en Box 9 -> 0x020F
	var tokenStacks []*database.Item
	var tokenQty uint32
	isItemMoney := false
	if tbl := h.getSHN("ItemMoney"); tbl != nil {
		if row := tbl.FindRow("IM_ItemIDX", info.InxName); row != nil {
			moneyIdx := strings.TrimSpace(row.GetString("IM_MoneyIDX"))
			moneyLot := uint32(row.GetUint16("IM_MoneyLot")) * actualLot
			if moneyIdx != "" && moneyIdx != "-" && moneyLot > 0 {
				if moneyInfo, mOk := h.itemStore.GetItemInfoByName(moneyIdx); mOk && moneyInfo != nil {
					isItemMoney = true
					var totalTokens uint32
					for _, it := range items {
						if it != nil && it.StorageType == 9 && it.ItemID == moneyInfo.ID {
							c := uint32(it.Flags)
							if c == 0 {
								c = 1
							}
							totalTokens += c
							tokenStacks = append(tokenStacks, it)
						}
					}
					if totalTokens < moneyLot {
						sendBuyAck(errItemBuyNoToken)
						return
					}
					tokenQty = moneyLot
				}
			}
		}
	}

	// 0x00524D33..0x00524DF0: validar monedas alternativas (BuyFame -> 0x020C, BuyGBCoin -> 0x020E, BuyGToken -> 0x020F) y Cen (BuyPrice -> 0x020B)
	var totalFame uint64
	if info.BuyFame > 0 {
		totalFame = uint64(info.BuyFame) * uint64(actualLot)
		if player.Char.TCharacterState.Fame < 0 || uint64(player.Char.TCharacterState.Fame) < totalFame {
			sendBuyAck(errItemBuyNoFame)
			return
		}
	}
	var totalGBCoin uint64
	if info.BuyGBCoin > 0 {
		totalGBCoin = uint64(info.BuyGBCoin) * uint64(actualLot)
		if player.CasinoCoins < totalGBCoin {
			sendBuyAck(errItemBuyNoGBCoin)
			return
		}
	}
	var gTokenStacks []*database.Item
	var totalGToken uint32
	if info.BuyGToken > 0 {
		totalGToken = info.BuyGToken * actualLot
		var gTokenID uint16
		for _, cand := range []string{"GToken", "GuildToken", "IM_GuildToken"} {
			if gi, gOk := h.itemStore.GetItemInfoByName(cand); gOk && gi != nil {
				gTokenID = gi.ID
				break
			}
		}
		var haveGToken uint32
		if gTokenID > 0 {
			for _, it := range items {
				if it != nil && it.StorageType == 9 && it.ItemID == gTokenID {
					c := uint32(it.Flags)
					if c == 0 {
						c = 1
					}
					haveGToken += c
					gTokenStacks = append(gTokenStacks, it)
				}
			}
		}
		if haveGToken < totalGToken {
			sendBuyAck(errItemBuyNoToken)
			return
		}
	}

	hasAltCurrency := isItemMoney || totalFame > 0 || totalGBCoin > 0 || totalGToken > 0
	var totalPrice uint64
	if isItemMoney {
		totalPrice = 0
	} else if info.BuyPrice == 0 && !hasAltCurrency {
		sendBuyAck(errItemBuyNotInShop)
		return
	} else if info.BuyPrice > 0 && uint64(info.BuyPrice) > uint64(math.MaxInt64)/uint64(actualLot) {
		sendBuyAck(errItemBuyNoCen)
		return
	} else {
		totalPrice = uint64(info.BuyPrice) * uint64(actualLot)
	}

	player.moneyMu.Lock()
	defer player.moneyMu.Unlock()

	// 0x00524D60..0x00524DA8: Cen insuficiente -> 0x020B
	if player.Char.TCharacterState.Money < 0 || uint64(player.Char.TCharacterState.Money) < totalPrice {
		sendBuyAck(errItemBuyNoCen)
		return
	}

	// Verificar espacio / apilamiento en inventario (Box 9)
	var targetItem *database.Item
	var stacked bool
	if maxLot > 1 {
		for _, it := range items {
			if it != nil && it.StorageType == 9 && it.ItemID == itemID {
				cur := uint32(it.Flags)
				if cur == 0 {
					cur = 1
				}
				if cur+actualLot <= maxLot {
					targetItem = it
					stacked = true
					break
				}
			}
		}
	}

	if stacked && targetItem != nil {
		newFlags := targetItem.Flags + int32(actualLot)
		if err := h.charRepo.BuyItemLot(targetItem.ItemKey, player.Char.ID, 0, 0, int64(totalPrice), 0, 0); err != nil {
			sendBuyAck(errItemBuyNotInShop)
			return
		}
		targetItem.Flags = newFlags
		_ = h.charRepo.UpdateItemFlags(targetItem.ItemKey, int(newFlags))
	} else {
		freeSlot, ok := h.findFreeInvenSlot(player.Char.ID)
		if !ok {
			sendBuyAck(errItemBuyFull) // 0x020A (0x00523DDB)
			return
		}
		newIt := &database.Item{
			StorageType: 9,
			Owner:       player.Char.ID,
			Storage:     freeSlot,
			ItemID:      itemID,
			Flags:       int32(actualLot),
		}
		if err := h.charRepo.BuyItemAll(newIt.ItemKey, player.Char.ID, 9, freeSlot, int(itemID), int(actualLot), int64(totalPrice), 0, 0); err != nil {
			sendBuyAck(errItemBuyNotInShop)
			return
		}
		reloaded, _ := h.charRepo.GetCharacterItems(player.Char.ID)
		for _, r := range reloaded {
			if r.StorageType == 9 && r.Storage == freeSlot && r.ItemID == itemID {
				targetItem = r
				break
			}
		}
		if targetItem == nil {
			targetItem = newIt
		}
		if targetItem != nil && targetItem.ItemKey > 0 {
			h.initItemDefaultOptions(targetItem)
		}
	}

	// Consumir tokens (ItemMoney / BuyGToken) a través de múltiples stacks si corresponde
	remTokens := tokenQty
	for _, st := range tokenStacks {
		if remTokens == 0 {
			break
		}
		avail := uint32(st.Flags)
		if avail == 0 {
			avail = 1
		}
		take := remTokens
		if take > avail {
			take = avail
		}
		h.consumeItemUnits(player, st, take)
		remTokens -= take
	}
	remGTokens := totalGToken
	for _, st := range gTokenStacks {
		if remGTokens == 0 {
			break
		}
		avail := uint32(st.Flags)
		if avail == 0 {
			avail = 1
		}
		take := remGTokens
		if take > avail {
			take = avail
		}
		h.consumeItemUnits(player, st, take)
		remGTokens -= take
	}
	if totalFame > 0 {
		beforeFame := player.Char.TCharacterState.Fame
		_ = h.charRepo.SubCharFame(player.Char.ID, int(totalFame))
		if player.Char.TCharacterState.Fame == beforeFame {
			player.Char.TCharacterState.Fame -= int(totalFame)
		}
	}
	if totalGBCoin > 0 {
		player.CasinoCoins -= totalGBCoin
		if player.Client != nil {
			coinCmd := protocol.NewPacketWriter(protocol.PROTO_NC_GAMBLE_COIN_CHANGE_CMD)
			coinCmd.WriteUint64(player.CasinoCoins)
			_ = player.Client.SendPacket(coinCmd)
		}
	}

	if totalPrice > 0 {
		player.Char.TCharacterState.Money -= int64(totalPrice)
		h.syncPlayerMoney(player)
	}

	if targetItem != nil {
		h.sendCellChangeFull(client, 9, targetItem.Storage, targetItem, 0xFFFF)
	}
	sendBuyAck(errItemBuySuccess)

	// 0x00525267: so_ply_NpcReaction(1) emite 0x2072 (no 0x3047)
	h.sendNpcReaction(player, 1)

	if h.gameLogDispatcher != nil && player.CurrentMap != nil {
		h.gameLogDispatcher.EnqueueType3(1, player.Char.ID, player.CurrentMap.MapID, player.Char.XPos, player.Char.YPos, 0, int(itemID), int(player.OpenNPCMobID), int(totalPrice))
	}
}

// handleItemSellReq implementa sp_NC_ITEM_SELL_REQ (0x3006, VA 0x00539020) con soporte de Recompra (0x305C, cap 42).
func (h *Handler) handleItemSellReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.Char == nil || h.charRepo == nil {
		return
	}

	slot, err := pkt.Reader.ReadByte()
	if err != nil {
		return
	}
	lot, err := pkt.Reader.ReadUint32()
	if err != nil {
		return
	}

	sendSellAck := func(errCode uint16) {
		ack := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_SELL_ACK)
		ack.WriteUint16(errCode)
		_ = client.SendPacket(ack)
	}

	// 0x00539099: bitmask 0x46 -> 0x0382
	if !checkItemStateMask(player, 0x46) || player.ActiveTrade != nil || player.ActiveBooth != nil {
		sendSellAck(errItemSellState)
		return
	}
	// 0x00539172..0x00539190: slot >= bagSize -> 0x0384
	if int16(slot) >= bagPhysicalMaxSlots(9) {
		sendSellAck(errItemSellBadSlot)
		return
	}

	srcItem := h.findItemAt(player.Char.ID, 9, int16(slot))
	if srcItem == nil || lot == 0 {
		sendSellAck(errItemSellMissing)
		return
	}
	if h.IsPetItemSummoned(player, srcItem.ItemKey) || h.isItemDuringUse(player, srcItem) {
		sendSellAck(errItemSellNoSell)
		return
	}
	// 0x00539213..0x0053921C: IA_CanNpcSell == 0 -> 0x038F
	rule := h.getBelongRule(srcItem.ItemID)
	if rule.NoSell {
		sendSellAck(errItemSellNoSell)
		return
	}

	curLot := uint32(srcItem.Flags)
	if curLot == 0 {
		curLot = 1
	}

	var unitSell uint64
	if h.itemStore != nil {
		if info, ok := h.itemStore.GetItemInfo(srcItem.ItemID); ok && info != nil {
			// 0x00539237..0x0053923F: curLot > MaxLot -> 0x0385
			if info.MaxLot > 0 && curLot > info.MaxLot {
				sendSellAck(errItemSellOverLot)
				return
			}
			unitSell = uint64(info.SellPrice)
		}
	}
	// 0x005392A2..0x005392C7: SellPrice == 0 -> 0x0383
	if unitSell == 0 {
		sendSellAck(errItemSellMissing)
		return
	}
	// 0x00539337..0x00539353: si lot >= curLot hace clamp a curLot
	if lot > curLot {
		lot = curLot
	}

	sellTotal := unitSell * uint64(lot)
	itemOpts, _ := h.charRepo.GetItemOptions(srcItem.ItemKey)
	snapItem := &database.Item{
		ItemKey: srcItem.ItemKey,
		ItemID:  srcItem.ItemID,
		Flags:   int32(lot),
	}
	inlineAttr := h.buildItemInlineAttr(snapItem)
	infoBytes := h.buildFixed103ItemInfo(snapItem)

	if lot == curLot {
		if err := h.charRepo.SellItemAll(srcItem.ItemKey, player.Char.ID, int64(sellTotal)); err != nil {
			sendSellAck(errItemSellMissing)
			return
		}
		h.sendCellChangeFull(client, 9, int16(slot), nil, 0xFFFF)
	} else {
		rem := int32(curLot - lot)
		if err := h.charRepo.SellItemLot(srcItem.ItemKey, player.Char.ID, 0, 0, int64(sellTotal)); err != nil {
			sendSellAck(errItemSellMissing)
			return
		}
		srcItem.Flags = rem
		_ = h.charRepo.UpdateItemFlags(srcItem.ItemKey, int(rem))
		h.sendCellChangeFull(client, 9, int16(slot), srcItem, 0xFFFF)
	}

	player.Char.TCharacterState.Money += int64(sellTotal)
	h.syncPlayerMoney(player)

	// CSellItemManager (0x0050E1BB / 0x0050E3AB): capacidad 42 (0x2A), evicción emite 0x305D
	var maxH uint16
	for _, rp := range player.RepurchaseItems {
		if rp.Handle > maxH {
			maxH = rp.Handle
		}
	}
	repHandle := maxH + 1
	repEntry := &RepurchaseEntry{
		Handle:     repHandle,
		ItemID:     srcItem.ItemID,
		Lot:        lot,
		Price:      sellTotal,
		Options:    itemOpts,
		InlineAttr: inlineAttr,
	}
	player.RepurchaseItems = append(player.RepurchaseItems, repEntry)
	if len(player.RepurchaseItems) > 42 {
		evicted := player.RepurchaseItems[0]
		player.RepurchaseItems = player.RepurchaseItems[1:]
		if evicted != nil {
			delCmd := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_SELL_ITEM_DELETE_CMD)
			delCmd.WriteUint16(evicted.Handle)
			_ = client.SendPacket(delCmd)
		}
	}
	h.saveRepurchaseList(player.Char.ID, player.RepurchaseItems)

	ins := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_SELL_ITEM_INSERT_CMD)
	ins.WriteUint16(repHandle)
	ins.WriteBytes(infoBytes[:])
	_ = client.SendPacket(ins)

	sendSellAck(errItemSellSuccess)

	if h.gameLogDispatcher != nil && player.CurrentMap != nil {
		h.gameLogDispatcher.EnqueueType3(2, player.Char.ID, player.CurrentMap.MapID, player.Char.XPos, player.Char.YPos, 0, int(srcItem.ItemID), int(player.OpenNPCMobID), int(sellTotal))
	}
}

// handleItemRepurchaseReq implementa sp_NC_ITEM_REPURCHASE_REQ (0x3059, VA 0x00538580).
func (h *Handler) handleItemRepurchaseReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.Char == nil || h.charRepo == nil {
		return
	}
	handle, err := pkt.Reader.ReadUint16()
	if err != nil {
		return
	}

	sendAck := func(errCode uint16) {
		ack := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_REPURCHASE_ACK)
		ack.WriteUint16(errCode)
		_ = client.SendPacket(ack)
	}

	// 0x005385F9..0x0053894F: bitmask 0x46 -> 0x3669
	if !checkItemStateMask(player, 0x46) || player.ActiveTrade != nil || player.ActiveBooth != nil {
		sendAck(errItemRepurchaseState)
		return
	}

	// 0x0053865A (nrb_CanItemRepurchase 0x004C7690): solo mercader "Item" o "Weapon" -> 0x3671
	if player.OpenNPCMobID != 0 && player.CurrentMap != nil {
		for _, n := range player.CurrentMap.GetAllNPCs() {
			if n != nil && n.MobID == player.OpenNPCMobID {
				role := strings.TrimSpace(n.Role)
				roleArg := strings.TrimSpace(n.RoleArg)
				checkVal := roleArg
				if checkVal == "" || checkVal == "-" {
					checkVal = role
				}
				if checkVal != "" && !strings.EqualFold(checkVal, "Item") && !strings.EqualFold(checkVal, "Weapon") {
					sendAck(errItemRepurchaseBadMerchant)
					return
				}
				break
			}
		}
	}

	idx := -1
	var found *RepurchaseEntry
	for i, rp := range player.RepurchaseItems {
		if rp != nil && rp.Handle == handle {
			idx = i
			found = rp
			break
		}
	}
	if found == nil {
		sendAck(errItemRepurchaseFail)
		return
	}

	lot := found.Lot
	maxLot := uint32(1)
	if h.itemStore != nil {
		if info, ok := h.itemStore.GetItemInfo(found.ItemID); ok && info != nil {
			// 0x0053872C..0x00538748: DemandLv -> 0x366B
			if uint32(player.Char.Level) < info.DemandLv {
				sendAck(errItemRepurchaseDemandLv)
				return
			}
			if info.MaxLot > 0 {
				maxLot = info.MaxLot
			}
		}
	}
	if lot > maxLot {
		lot = maxLot
	}

	// 0x0053879D..0x005387BE: Cen insuficiente -> 0x366C
	if uint64(player.Char.TCharacterState.Money) < found.Price {
		sendAck(errItemRepurchaseNoCen)
		return
	}

	// 0x005387DC..0x00538935: fusionar con stack existente en Box 9 antes de pedir slot libre
	var mergeTarget *database.Item
	if maxLot > 1 {
		items, _ := h.charRepo.GetCharacterItems(player.Char.ID)
		for _, it := range items {
			if it != nil && it.StorageType == 9 && it.ItemID == found.ItemID {
				cur := uint32(it.Flags)
				if cur == 0 {
					cur = 1
				}
				if cur+lot <= maxLot {
					mergeTarget = it
					break
				}
			}
		}
	}

	if mergeTarget != nil {
		newFlags := mergeTarget.Flags + int32(lot)
		if err := h.charRepo.BuyItemLot(mergeTarget.ItemKey, player.Char.ID, 0, 0, int64(found.Price), 0, 0); err != nil {
			sendAck(errItemRepurchaseFail)
			return
		}
		mergeTarget.Flags = newFlags
		_ = h.charRepo.UpdateItemFlags(mergeTarget.ItemKey, int(newFlags))
		h.sendCellChangeFull(client, 9, mergeTarget.Storage, mergeTarget, 0xFFFF)
	} else {
		freeSlot, ok := h.findFreeInvenSlot(player.Char.ID)
		if !ok {
			sendAck(errItemRepurchaseFull) // 0x366D (0x00537DBB)
			return
		}
		if err := h.charRepo.BuyItemAll(0, player.Char.ID, 9, freeSlot, int(found.ItemID), int(lot), int64(found.Price), 0, 0); err != nil {
			sendAck(errItemRepurchaseFail)
			return
		}
		var restored *database.Item
		items, _ := h.charRepo.GetCharacterItems(player.Char.ID)
		for _, it := range items {
			if it != nil && it.StorageType == 9 && it.Storage == freeSlot && it.ItemID == found.ItemID {
				restored = it
				break
			}
		}
		if restored != nil {
			for k, v := range found.Options {
				_ = h.charRepo.SetItemOption(restored.ItemKey, k, v)
			}
			h.sendCellChangeFull(client, 9, freeSlot, restored, 0xFFFF)
		}
	}

	player.RepurchaseItems = append(player.RepurchaseItems[:idx], player.RepurchaseItems[idx+1:]...)
	h.saveRepurchaseList(player.Char.ID, player.RepurchaseItems)
	player.Char.TCharacterState.Money -= int64(found.Price)
	h.syncPlayerMoney(player)

	delCmd := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_SELL_ITEM_DELETE_CMD)
	delCmd.WriteUint16(handle)
	_ = client.SendPacket(delCmd)

	sendAck(errItemRepurchaseSuccess)
	h.sendNpcReaction(player, 1)

	if h.gameLogDispatcher != nil && player.CurrentMap != nil {
		h.gameLogDispatcher.EnqueueType3(3, player.Char.ID, player.CurrentMap.MapID, player.Char.XPos, player.Char.YPos, 0, int(found.ItemID), int(handle), int(found.Price))
	}
}

// handleItemDepositReq implementa sp_NC_ITEM_DEPOSIT_REQ (0x301C, VA 0x00533DC0 -> p_User_Deposit).
func (h *Handler) handleItemDepositReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.Char == nil || h.charRepo == nil {
		return
	}
	cen, err := pkt.Reader.ReadUint64()
	if err != nil {
		return
	}

	// Errores tempranos usan so_SendErrorCode (4B: opcode + uint16 errCode, 0x00533E6C/EB0/EF2)
	sendShortErr := func(errCode uint16) {
		ack := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_DEPOSIT_ACK)
		ack.WriteUint16(errCode)
		_ = client.SendPacket(ack)
	}
	sendFullAck := func(remStorage uint64, errCode uint16) {
		ack := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_DEPOSIT_ACK)
		ack.WriteUint64(remStorage)
		ack.WriteUint16(errCode)
		_ = client.SendPacket(ack)
	}

	if !checkItemStateMask(player, 0x46) || player.ActiveTrade != nil || player.ActiveBooth != nil {
		sendShortErr(errItemStorageState)
		return
	}
	player.moneyMu.Lock()
	defer player.moneyMu.Unlock()
	// 0x00533EA3..0x00533EB5: depósito debe estar abierto -> 0x0F82
	if !player.AccountStorageOpen && player.OpenNPCMobID == 0 && !player.ChargedBonuses.StorageAnywhere {
		sendShortErr(errItemStorageFail)
		return
	}
	// 0x00533EB7..0x00533EDD: clamp cen = min(cen, CurrentMoney)
	avail := uint64(0)
	if player.Char.TCharacterState.Money > 0 {
		avail = uint64(player.Char.TCharacterState.Money)
	}
	if cen > avail {
		cen = avail
	}
	if cen == 0 {
		sendShortErr(errItemStorageNoCen)
		return
	}

	beforeMoney := player.Char.TCharacterState.Money
	storedCen, err := h.charRepo.UserDepositMoney(player.Char.AccountID, player.Char.ID, int64(cen))
	if err != nil {
		cur, _ := h.charRepo.UserGetMoney(player.Char.AccountID)
		sendFullAck(uint64(cur), errItemStorageFail)
		return
	}
	if player.Char.TCharacterState.Money == beforeMoney {
		player.Char.TCharacterState.Money -= int64(cen)
	}
	h.syncPlayerMoney(player)
	sendFullAck(uint64(storedCen), errItemStorageSuccess)

	if h.gameLogDispatcher != nil {
		h.gameLogDispatcher.EnqueueType5(1, player.Char.ID, int(cen), int(storedCen))
	}
}

// handleItemWithdrawReq implementa sp_NC_ITEM_WITHDRAW_REQ (0x301E, VA 0x005342B0 -> p_User_Withdraw).
func (h *Handler) handleItemWithdrawReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.Char == nil || h.charRepo == nil {
		return
	}
	cen, err := pkt.Reader.ReadUint64()
	if err != nil {
		return
	}

	sendShortErr := func(errCode uint16) {
		ack := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_WITHDRAW_ACK)
		ack.WriteUint16(errCode)
		_ = client.SendPacket(ack)
	}
	sendFullAck := func(remStorage uint64, errCode uint16) {
		ack := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_WITHDRAW_ACK)
		ack.WriteUint64(remStorage)
		ack.WriteUint16(errCode)
		_ = client.SendPacket(ack)
	}

	if !checkItemStateMask(player, 0x46) || player.ActiveTrade != nil || player.ActiveBooth != nil {
		sendShortErr(errItemStorageState)
		return
	}
	player.moneyMu.Lock()
	defer player.moneyMu.Unlock()
	// 0x00534393..0x005343A1: depósito debe estar abierto -> 0x0F82
	if !player.AccountStorageOpen && player.OpenNPCMobID == 0 && !player.ChargedBonuses.StorageAnywhere {
		sendShortErr(errItemStorageFail)
		return
	}
	// 0x005343A6..0x005343C1: clamp cen = min(cen, storageMoney)
	curStored, _ := h.charRepo.UserGetMoney(player.Char.AccountID)
	avail := uint64(0)
	if curStored > 0 {
		avail = uint64(curStored)
	}
	if cen > avail {
		cen = avail
	}
	if cen == 0 {
		sendShortErr(errItemStorageNoCen)
		return
	}

	beforeMoney := player.Char.TCharacterState.Money
	storedCen, err := h.charRepo.UserWithdrawMoney(player.Char.AccountID, player.Char.ID, int64(cen))
	if err != nil {
		cur, _ := h.charRepo.UserGetMoney(player.Char.AccountID)
		sendFullAck(uint64(cur), errItemStorageNoCen)
		return
	}
	if player.Char.TCharacterState.Money == beforeMoney {
		player.Char.TCharacterState.Money += int64(cen)
	}
	h.syncPlayerMoney(player)
	sendFullAck(uint64(storedCen), errItemStorageSuccess)

	if h.gameLogDispatcher != nil {
		h.gameLogDispatcher.EnqueueType5(2, player.Char.ID, int(cen), int(storedCen))
	}
}

// sendStoragePage envia PROTO_NC_MENU_OPENSTORAGE_CMD (0x3C08, so_accountstoragefill 0x0044C530):
// maxpage = 16 (0x10), box = 6, solo slots [page*36 .. page*36+35].
func (h *Handler) sendStoragePage(player *ZonePlayer, box uint8, page uint8, openType uint8) {
	if player == nil || player.Client == nil || player.Char == nil || h.charRepo == nil {
		return
	}
	storedCen, _ := h.charRepo.UserGetMoney(player.Char.AccountID)
	items, _ := h.charRepo.GetCharacterItems(player.Char.ID)
	fromSlot := int16(page) * 36
	toSlot := fromSlot + 35
	var list []*database.Item
	for _, it := range items {
		if it != nil && it.StorageType == box && it.Storage >= fromSlot && it.Storage <= toSlot {
			list = append(list, it)
		}
	}

	pw := protocol.NewPacketWriter(protocol.PROTO_NC_MENU_OPENSTORAGE_CMD)
	pw.WriteUint64(uint64(storedCen))
	pw.WriteByte(16)       // maxpage = 0x10 (0x0044C5DB)
	pw.WriteByte(page)     // curpage
	pw.WriteByte(openType) // nOpenType
	if len(list) > 36 {
		list = list[:36]
	}
	pw.WriteByte(byte(len(list)))
	for _, it := range list {
		pw.WriteBytes(h.buildItemPacketInformWithLoc(box, it.Storage, it))
	}
	_ = player.Client.SendPacket(pw)
}

func (h *Handler) handleItemOpenStoragePageReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil {
		return
	}
	page, err := pkt.Reader.ReadByte()
	if err != nil {
		return
	}
	// 0x005366E6: bitmask 0x46 -> 0x3007/0x0802
	if !checkItemStateMask(player, 0x46) || player.ActiveTrade != nil || player.ActiveBooth != nil {
		pw := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_DROP_REQ)
		pw.WriteUint16(0x0802)
		_ = client.SendPacket(pw)
		return
	}
	// 0x00536717: depósito cerrado -> 0x3007/0x0803
	if !player.AccountStorageOpen && player.OpenNPCMobID == 0 && !player.ChargedBonuses.StorageAnywhere {
		pw := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_DROP_REQ)
		pw.WriteUint16(0x0803)
		_ = client.SendPacket(pw)
		return
	}
	// 0x00535D48: page >= 16 -> 0x3C07/0x0804
	if page >= 16 {
		pw := protocol.NewPacketWriter(protocol.PROTO_NC_MENU_OPENSTORAGE_FAIL_CMD)
		pw.WriteUint16(0x0804)
		_ = client.SendPacket(pw)
		return
	}
	h.sendStoragePage(player, 6, page, 0)
}

func (h *Handler) handleAccountStorageOpenCmd(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil {
		return
	}
	// 0x0051C21F: ya abierto -> ignorar
	if player.AccountStorageOpen {
		return
	}
	player.AccountStorageOpen = true
	// 0x0051C23B..0x0051C262: emite 4 páginas (p = 0, 1, 2, 3) con openType = 1
	for p := uint8(0); p < 4; p++ {
		h.sendStoragePage(player, 6, p, 1)
	}
}

func (h *Handler) handleAccountStorageCloseCmd(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil {
		return
	}
	player.AccountStorageOpen = false
}

// handleItemGuildStorageWithdrawReq implementa sp_NC_ITEM_GUILD_STORAGE_WITHDRAW_REQ (0x3026, VA 0x00537330).
func (h *Handler) handleItemGuildStorageWithdrawReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.Char == nil || h.charRepo == nil {
		return
	}
	cen, err := pkt.Reader.ReadUint64()
	if err != nil {
		return
	}

	sendAck := func(rem uint64, errCode uint16) {
		ack := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_GUILD_STORAGE_WITHDRAW_ACK)
		ack.WriteUint64(rem)
		ack.WriteUint16(errCode)
		_ = client.SendPacket(ack)
	}

	if !checkItemStateMask(player, 0x46) || player.ActiveTrade != nil || player.ActiveBooth != nil {
		sendAck(0, errGuildStorageState)
		return
	}
	h.guildStorageMu.Lock()
	defer h.guildStorageMu.Unlock()
	player.moneyMu.Lock()
	defer player.moneyMu.Unlock()

	// 0x00537472: solo so_ply_GetMyGuildNo (sin fallback a Academy) + validar grado de permiso de retiro
	g, member, gErr := h.charRepo.GetGuildByCharID(player.Char.ID)
	if gErr != nil || g == nil || g.ID <= 0 {
		sendAck(0, errGuildStorageNoGuild)
		return
	}
	if member != nil && member.Grade > 2 {
		sendAck(g.Money, errGuildStorageDenied)
		return
	}
	gid := g.ID
	// 0x00537503..0x0053752D: clamp a saldo del gremio; 0 -> 0x1483
	if g.Money <= 0 {
		sendAck(0, errGuildStorageNoCen)
		return
	}
	if cen > uint64(g.Money) {
		cen = uint64(g.Money)
	}
	if cen == 0 || cen > uint64(math.MaxInt64) || player.Char.TCharacterState.Money > math.MaxInt64-int64(cen) {
		sendAck(0, errGuildStorageNoCen)
		return
	}
	memberMoney, guildRem, err := h.charRepo.SubGuildMoney(gid, player.Char.ID, int64(cen))
	if err != nil {
		sendAck(0, errGuildStorageDenied)
		return
	}
	player.Char.TCharacterState.Money = memberMoney
	h.syncPlayerMoney(player)
	sendAck(uint64(guildRem), errGuildStorageSuccess)
	// Nota: 0x7493 en Zone.exe (0x005377C8) es S2S Zone->WorldManager (zs_worlddata), no S2C al cliente.

	if h.gameLogDispatcher != nil && player.CurrentMap != nil {
		h.gameLogDispatcher.EnqueueTypeB(1, player.Char.ID, player.CurrentMap.MapID, player.Char.XPos, player.Char.YPos, 0, gid, 0, int64(cen), int(guildRem), 0, 0)
	}
}

func (h *Handler) resolvePlayerGuildID(player *ZonePlayer) int {
	if player == nil || player.Char == nil {
		return 0
	}
	if h.charRepo != nil {
		if g, _, err := h.charRepo.GetGuildByCharID(player.Char.ID); err == nil && g != nil {
			return g.ID
		}
		if ac, _, err := h.charRepo.GetAcademyByCharID(player.Char.ID); err == nil && ac != nil {
			return ac.GuildID
		}
	}
	return 0
}

func (h *Handler) handleItemAcademyStorageWithdrawReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.Char == nil || h.charRepo == nil {
		return
	}
	cen, err := pkt.Reader.ReadUint64()
	if err != nil {
		return
	}
	sendAck := func(rem uint64, errCode uint16) {
		ack := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_GUILD_ACADEMY_REWARD_STORAGE_WITHDRAW_ACK)
		ack.WriteUint64(rem)
		ack.WriteUint16(errCode)
		_ = client.SendPacket(ack)
	}
	if !checkItemStateMask(player, 0x46) || player.ActiveTrade != nil || player.ActiveBooth != nil {
		sendAck(0, errAcademyWithdrawState)
		return
	}
	h.guildStorageMu.Lock()
	defer h.guildStorageMu.Unlock()
	player.moneyMu.Lock()
	defer player.moneyMu.Unlock()

	gid := h.resolvePlayerGuildID(player)
	if gid <= 0 {
		sendAck(0, errAcademyWithdrawNoGuild)
		return
	}
	if _, member, mErr := h.charRepo.GetGuildByCharID(player.Char.ID); mErr == nil && member != nil && member.Grade > 2 {
		cur, _ := h.charRepo.GetAcademyMoney(gid)
		sendAck(uint64(cur), errAcademyWithdrawDenied)
		return
	}
	// 0x00470337..0x00470347: cen == 0 retorna silenciosamente sin paquete
	if cen == 0 {
		return
	}
	// 0x0047034D..0x00470377: clamp a saldo de academia; si 0 -> 0x17E4
	cur, _ := h.charRepo.GetAcademyMoney(gid)
	avail := uint64(0)
	if cur > 0 {
		avail = uint64(cur)
	}
	if cen > avail {
		cen = avail
	}
	if cen == 0 || cen > uint64(math.MaxInt64) || player.Char.TCharacterState.Money > math.MaxInt64-int64(cen) {
		sendAck(uint64(cur), errAcademyWithdrawNoCen)
		return
	}
	if err := h.charRepo.WithdrawAcademyMoney(gid, player.Char.ID, int64(cen)); err != nil {
		cur, _ := h.charRepo.GetAcademyMoney(gid)
		sendAck(uint64(cur), errAcademyWithdrawDenied)
		return
	}
	rem, _ := h.charRepo.GetAcademyMoney(gid)
	player.Char.TCharacterState.Money += int64(cen)
	h.syncPlayerMoney(player)
	sendAck(uint64(rem), errAcademyWithdrawSuccess)
	// Nota: 0x9872 en Zone.exe (0x0046FB0E) es S2S Zone->WorldManager (zs_worlddata), no S2C al cliente.

	if h.gameLogDispatcher != nil && player.CurrentMap != nil {
		h.gameLogDispatcher.EnqueueTypeB(2, player.Char.ID, player.CurrentMap.MapID, player.Char.XPos, player.Char.YPos, 0, gid, 0, int64(cen), int(rem), 0, 0)
	}
}

func (h *Handler) handleItemAcademyStorageDepositReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.Char == nil || h.charRepo == nil {
		return
	}
	cen, err := pkt.Reader.ReadUint64()
	if err != nil {
		return
	}
	sendAck := func(rem uint64, errCode uint16) {
		ack := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_GUILD_ACADEMY_REWARD_STORAGE_DEPOSIT_ACK)
		ack.WriteUint64(rem)
		ack.WriteUint16(errCode)
		_ = client.SendPacket(ack)
	}
	if !checkItemStateMask(player, 0x46) || player.ActiveTrade != nil || player.ActiveBooth != nil {
		sendAck(0, errAcademyDepositState)
		return
	}
	gid := h.resolvePlayerGuildID(player)
	if gid <= 0 {
		sendAck(0, errAcademyDepositNoGuild)
		return
	}
	// 0x00470668..0x0047069A: clamp cen = min(cen, CurrentMoney); si 0 -> 0x19A4
	avail := uint64(0)
	if player.Char.TCharacterState.Money > 0 {
		avail = uint64(player.Char.TCharacterState.Money)
	}
	if cen > avail {
		cen = avail
	}
	if cen == 0 {
		cur, _ := h.charRepo.GetAcademyMoney(gid)
		sendAck(uint64(cur), errAcademyDepositNoCen)
		return
	}
	if err := h.charRepo.DepositAcademyMoney(gid, player.Char.ID, int64(cen)); err != nil {
		cur, _ := h.charRepo.GetAcademyMoney(gid)
		sendAck(uint64(cur), errAcademyDepositNoCen)
		return
	}
	rem, _ := h.charRepo.GetAcademyMoney(gid)
	player.Char.TCharacterState.Money -= int64(cen)
	h.syncPlayerMoney(player)
	sendAck(uint64(rem), errAcademyDepositSuccess)
	// Nota: 0x9874 en Zone.exe (0x0046FE1E) es S2S Zone->WorldManager (zs_worlddata), no S2C al cliente.

	if h.gameLogDispatcher != nil && player.CurrentMap != nil {
		h.gameLogDispatcher.EnqueueTypeB(3, player.Char.ID, player.CurrentMap.MapID, player.Char.XPos, player.Char.YPos, 0, gid, 0, int64(cen), int(rem), 0, 0)
	}
}

func (h *Handler) handleGuildAcademyRewardStorageOpenReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.Char == nil || h.charRepo == nil {
		return
	}
	openType, _ := pkt.Reader.ReadByte()
	gid := h.resolvePlayerGuildID(player)
	if gid <= 0 {
		// Zone.exe 0x0046F5EF: sp_GuildAcademyRewardStorageError(0x17DA)
		ack := protocol.NewPacketWriter(protocol.PROTO_NC_GUILD_ACADEMY_REWARD_STORAGE_OPEN_ACK)
		ack.WriteUint16(0x17DA)
		ack.WriteUint64(0)
		ack.WriteByte(0)
		_ = client.SendPacket(ack)
		return
	}
	player.AcademyStorageOpen = true
	cen, _ := h.charRepo.GetAcademyMoney(gid)
	rewards, _ := h.charRepo.GetAcademyRewardsAll(gid, int(openType))

	ack := protocol.NewPacketWriter(protocol.PROTO_NC_GUILD_ACADEMY_REWARD_STORAGE_OPEN_ACK)
	ack.WriteUint16(errAcademyStorageSuccess)
	ack.WriteUint64(uint64(cen))
	if len(rewards) > 250 {
		rewards = rewards[:250]
	}
	ack.WriteByte(byte(len(rewards)))
	for idx, rw := range rewards {
		cnt := int32(rw.Value)
		if cnt <= 0 {
			cnt = 1
		}
		it := &database.Item{ItemID: uint16(rw.ItemID), Flags: cnt}
		ack.WriteBytes(h.buildItemPacketInformWithLoc(0, int16(idx), it))
	}
	_ = client.SendPacket(ack)
}

func (h *Handler) handleGuildAcademyRewardStorageCloseCmd(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil {
		return
	}
	_, _ = pkt.Reader.ReadByte()
	player.AcademyStorageOpen = false
}

// saveRepurchaseList persiste en caché de zona la lista de recompra del personaje para sobrevivir relog/cambio de mapa.
func (h *Handler) saveRepurchaseList(charID int, list []*RepurchaseEntry) {
	if charID <= 0 {
		return
	}
	cp := make([]*RepurchaseEntry, len(list))
	copy(cp, list)
	h.repurchaseMu.Lock()
	if h.repurchaseCache == nil {
		h.repurchaseCache = make(map[int][]*RepurchaseEntry)
	}
	h.repurchaseCache[charID] = cp
	h.repurchaseMu.Unlock()
}

// restoreAndSendRepurchaseList implementa so_ply_SendSellItemInfo_Client (Zone.exe VA 0x00537970)
// y simg_FillBuffer_Client (VA 0x0050E6B0..0x0050E878):
//   - Restaura player.RepurchaseItems desde caché de zona si está vacío
//   - Si hay ítems, emite PROTO_NC_ITEM_SELL_ITEM_LIST_CMD (0x305B):
//     [1B NumOfSellItem] + por cada entrada: [1B datasize = 2+len(inlineAttr)][2B nHandle][inlineAttr]
func (h *Handler) restoreAndSendRepurchaseList(player *ZonePlayer) {
	if player == nil || player.Char == nil || player.Client == nil {
		return
	}
	if len(player.RepurchaseItems) == 0 {
		h.repurchaseMu.RLock()
		cached := h.repurchaseCache[player.Char.ID]
		h.repurchaseMu.RUnlock()
		if len(cached) > 0 {
			player.RepurchaseItems = make([]*RepurchaseEntry, len(cached))
			copy(player.RepurchaseItems, cached)
		}
	}
	if len(player.RepurchaseItems) == 0 {
		return
	}
	pw := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_SELL_ITEM_LIST_CMD)
	count := len(player.RepurchaseItems)
	if count > 42 {
		count = 42
	}
	pw.WriteByte(byte(count))
	for i := 0; i < count; i++ {
		rp := player.RepurchaseItems[i]
		if rp == nil {
			continue
		}
		inline := rp.InlineAttr
		if len(inline) == 0 {
			inline = h.buildItemInlineAttr(&database.Item{
				ItemID: rp.ItemID,
				Flags:  int32(rp.Lot),
			})
		}
		if len(inline) > 103 {
			inline = inline[:103]
		}
		pw.WriteByte(byte(2 + len(inline)))
		pw.WriteUint16(rp.Handle)
		pw.WriteBytes(inline)
	}
	_ = player.Client.SendPacket(pw)
}
