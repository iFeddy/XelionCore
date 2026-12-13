package zone

import (
	"strings"

	"github.com/iFeddy/XelionCore/pkg/data/item"
	"github.com/iFeddy/XelionCore/pkg/database"
	"github.com/iFeddy/XelionCore/pkg/network"
	"github.com/iFeddy/XelionCore/pkg/protocol"
)

// MoverDef representa la definición oficial de un Mover desde MoverMain.shn / MoverItem.shn.
type MoverDef struct {
	MoverID      uint32
	MoverIDX     string
	CastingTime  uint32
	CoolTime     uint32
	RunSpeed     uint16
	WalkSpeed    uint16
	DurationHour uint16
	MaxCharSlot  uint8
}

// lookupMoverDef resuelve MoverItem.shn -> MoverMain.shn para un InxName de ítem (Class 23).
func (h *Handler) lookupMoverDef(itemInx string) (*MoverDef, bool) {
	if h == nil || itemInx == "" {
		return nil, false
	}
	moverInx := itemInx
	if miTbl := h.getSHN("MoverItem"); miTbl != nil {
		if row := miTbl.FindRow("ItemIDX", itemInx); row != nil {
			if idx := strings.TrimSpace(row.GetString("MoverIDX")); idx != "" {
				moverInx = idx
			}
		}
	}
	mmTbl := h.getSHN("MoverMain")
	if mmTbl == nil {
		return nil, false
	}
	row := mmTbl.FindRow("MoverIDX", moverInx)
	if row == nil {
		return nil, false
	}
	maxSlot := row.GetByte("MaxCharSlot")
	if maxSlot == 0 {
		maxSlot = 1
	}
	return &MoverDef{
		MoverID:      row.GetUint32("MoverID"),
		MoverIDX:     moverInx,
		CastingTime:  row.GetUint32("CastingTime"),
		CoolTime:     row.GetUint32("CoolTime"),
		RunSpeed:     row.GetUint16("RunSpeed"),
		WalkSpeed:    row.GetUint16("WalkSpeed"),
		DurationHour: row.GetUint16("DurationHour"),
		MaxCharSlot:  maxSlot,
	}, true
}

// lookupMoverDefByID busca un MoverDef en MoverMain.shn por su MoverID numérico.
func (h *Handler) lookupMoverDefByID(moverID uint32) (*MoverDef, bool) {
	if h == nil || moverID == 0 {
		return nil, false
	}
	mmTbl := h.getSHN("MoverMain")
	if mmTbl == nil {
		return nil, false
	}
	for i := range mmTbl.Rows {
		r := &mmTbl.Rows[i]
		if r.GetUint32("MoverID") == moverID {
			maxSlot := r.GetByte("MaxCharSlot")
			if maxSlot == 0 {
				maxSlot = 1
			}
			return &MoverDef{
				MoverID:      moverID,
				MoverIDX:     strings.TrimSpace(r.GetString("MoverIDX")),
				CastingTime:  r.GetUint32("CastingTime"),
				CoolTime:     r.GetUint32("CoolTime"),
				RunSpeed:     r.GetUint16("RunSpeed"),
				WalkSpeed:    r.GetUint16("WalkSpeed"),
				DurationHour: r.GetUint16("DurationHour"),
				MaxCharSlot:  maxSlot,
			}, true
		}
	}
	return nil, false
}

// moverRunSpeedScale convierte RunSpeed de MoverMain.shn (ej. 2600) a la escala de movimiento del servidor (260).
func moverRunSpeedScale(raw uint16) uint16 {
	if raw == 0 {
		return 220
	}
	if raw >= 500 {
		return raw / 10
	}
	return raw
}

// moverWalkSpeedScale convierte WalkSpeed de MoverMain.shn (ej. 1100) a escala de movimiento (110).
func moverWalkSpeedScale(raw uint16) uint16 {
	if raw == 0 {
		return 110
	}
	if raw >= 500 {
		return raw / 10
	}
	return raw
}

// handleUseMoverItem implementa UseItemRide::uib_Effect para ítems Class 23 (Riding / Mover)
// SIN consumir/borrar el ítem del inventario:
//   - Si ya está montado en ese mover -> desmonta (dismountPlayerMover).
//   - Si el ítem existe en MoverMain.shn -> spawnea entidad ZoneMoverBrief (0x1C1A) y monta vía NC_MOVER_RIDE_ON (0xCC02/0xCC04/0xCC0D).
//   - Si es montura clásica (Coll/Hobby fuera de MoverMain.shn) -> monta vía NC_ACT_RIDE_ON_CMD (0x203F/0x2040).
func (h *Handler) handleUseMoverItem(client *network.Client, player *ZonePlayer, srcItem *database.Item, info *item.ItemInfo) bool {
	if player == nil || player.Char == nil || player.CurrentMap == nil || srcItem == nil || info == nil || info.Class != 23 {
		return false
	}

	// Si ya está montado: desmontar primero
	if player.State == 6 || player.MoverHandle != 0 || player.ActiveRideItemID != 0 {
		sameMover := player.ActiveMoverItemKey == srcItem.ItemKey
		h.dismountPlayerMover(client, player)
		if sameMover {
			ack := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_USE_ACK)
			ack.WriteUint16(0x0700)
			ack.WriteUint16(srcItem.ItemID)
			ack.WriteByte(srcItem.StorageType)
			_ = client.SendPacket(ack)
			comp := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_USECOMPLETE_CMD)
			_ = client.SendPacket(comp)
			return true
		}
	}

	// Activar contador de expiración en el primer uso si es Mover temporal Charged (ItemGradeType == 4)
	h.activateTimedItemIfNeeded(srcItem)

	// Leer grado/hungry del mover desde tItemOptions y clampear contra MoverHG.shn (MaxHG)
	var grade uint8
	var maxHG uint16 = 1000
	if hg, hasHG := h.lookupMoverHG(info.InxName); hasHG && hg.MaxHG > 0 {
		maxHG = hg.MaxHG
	}
	hungry := maxHG
	if h.charRepo != nil && srcItem.ItemKey > 0 {
		if opts, err := h.charRepo.GetItemOptions(srcItem.ItemKey); err == nil {
			if g, ok := opts[iotMoverGrade]; ok && g > 0 {
				grade = uint8(g)
			}
			if hu, ok := opts[iotPetHungry]; ok && hu > 0 {
				hungry = uint16(hu)
			}
		}
		if hungry > maxHG {
			hungry = maxHG
			_ = h.charRepo.SetItemOption(srcItem.ItemKey, iotPetHungry, int64(hungry))
		}
		_ = h.charRepo.SetItemOption(srcItem.ItemKey, iotDuringRide, 1)
	}

	if def, isModern := h.lookupMoverDef(info.InxName); isModern && def != nil {
		// Mover moderno (MoverMain.shn): spawnear entidad ZoneMoverBrief + NC_MOVER_RIDE_ON
		moverHnd := player.CurrentMap.AllocMoverHandle()
		mv := &ZoneMoverBrief{
			Handle: moverHnd,
			ID:     def.MoverID,
			HP:     uint32(hungry),
			X:      int32(player.Char.XPos),
			Y:      int32(player.Char.YPos),
			Direct: 0,
			Grade:  grade,
		}
		mv.SlotHandle[0] = player.MapObjectID
		player.CurrentMap.RegisterMover(mv)

		// Broadcast PROTO_NC_BRIEFINFO_REGENMOVER_CMD (0x1C1A, 139B) al AOI
		regenPw := protocol.NewPacketWriter(protocol.PROTO_NC_BRIEFINFO_REGENMOVER_CMD)
		mv.WriteRegenMover(regenPw)
		player.CurrentMap.grid.BroadcastAOI(regenPw, player.Char.XPos, player.Char.YPos, 0)

		runSpd := moverRunSpeedScale(def.RunSpeed)
		walkSpd := moverWalkSpeedScale(def.WalkSpeed)
		// Aplicar bono de velocidad de MoverUpgradeEffect.shn según el grado del Mover
		if upEff, hasUp := h.lookupMoverUpgradeEffect(grade); hasUp && upEff.RunSpeed > 0 {
			runSpd += moverRunSpeedScale(upEff.RunSpeed)
		}

		player.MoverHandle = moverHnd
		player.MoverSlot = 0
		player.MoverSpeed = runSpd
		player.ActiveRideItemID = 0
		player.ActiveMoverItemKey = srcItem.ItemKey
		player.ActiveMoverSlot = srcItem.Storage
		player.State = 6 // Mount

		rideCmd := protocol.NewPacketWriter(protocol.PROTO_NC_MOVER_RIDE_ON_CMD)
		rideCmd.WriteUint16(moverHnd)
		rideCmd.WriteByte(0)     // slot 0 (conductor)
		rideCmd.WriteByte(grade) // nGrade
		_ = client.SendPacket(rideCmd)

		someonePw := protocol.NewPacketWriter(protocol.PROTO_NC_MOVER_SOMEONE_RIDE_ON_CMD)
		someonePw.WriteUint16(player.MapObjectID)
		someonePw.WriteUint16(moverHnd)
		someonePw.WriteByte(0)
		someonePw.WriteByte(grade)
		player.CurrentMap.grid.BroadcastAOI(someonePw, player.Char.XPos, player.Char.YPos, player.MapObjectID)

		// PROTO_NC_MOVER_MOVESPEED_CMD (0xCC0D, 6B): nMoverHandle(2) + nWalk(2) + nRun(2)
		spdPw := protocol.NewPacketWriter(protocol.PROTO_NC_MOVER_MOVESPEED_CMD)
		spdPw.WriteUint16(moverHnd)
		spdPw.WriteUint16(walkSpd)
		spdPw.WriteUint16(runSpd)
		player.CurrentMap.grid.BroadcastAOI(spdPw, player.Char.XPos, player.Char.YPos, 0)

		// PROTO_NC_MOVER_HUNGRY_CMD (0xCC0A, 2B): nHungry(2).
		// CRÍTICO (Fiesta.bin.asm 0x004b3da0..0x004b3de2 / 0x004f46fa): sin 0xCC0A con nHungry > 0,
		// el HUD queda en 0/-1000 y el cliente bloquea el movimiento hasta recibir 0xCC0A -> 0x48d810.
		hgPw := protocol.NewPacketWriter(protocol.PROTO_NC_MOVER_HUNGRY_CMD)
		hgPw.WriteUint16(hungry)
		_ = client.SendPacket(hgPw)
	} else {
		// Montura clásica (PROTO_NC_ACT_RIDE_ON_CMD 0x203F + PROTO_NC_ACT_SOMEONERIDE_ON_CMD 0x2040)
		player.ActiveRideItemID = srcItem.ItemID
		player.MoverHandle = srcItem.ItemID
		player.MoverSlot = 0
		player.MoverSpeed = 200
		player.ActiveMoverItemKey = srcItem.ItemKey
		player.ActiveMoverSlot = srcItem.Storage
		player.State = 6 // Mount

		rideOn := protocol.NewPacketWriter(protocol.PROTO_NC_ACT_RIDE_ON_CMD)
		rideOn.WriteUint16(srcItem.ItemID)
		_ = client.SendPacket(rideOn)

		someRide := protocol.NewPacketWriter(protocol.PROTO_NC_ACT_SOMEONERIDE_ON_CMD)
		someRide.WriteUint16(player.MapObjectID)
		someRide.WriteUint16(srcItem.ItemID)
		player.CurrentMap.grid.BroadcastAOI(someRide, player.Char.XPos, player.Char.YPos, player.MapObjectID)
	}

	// Actualizar celda del Mover con iotDuringRide=1 (sin consumir el ítem)
	h.sendCellChangeFull(client, srcItem.StorageType, srcItem.Storage, srcItem, 0xFFFF)

	ack := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_USE_ACK)
	ack.WriteUint16(0x0700)
	ack.WriteUint16(srcItem.ItemID)
	ack.WriteByte(srcItem.StorageType)
	_ = client.SendPacket(ack)

	comp := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_USECOMPLETE_CMD)
	_ = client.SendPacket(comp)
	return true
}

// dismountPlayerMover desmonta al jugador de una montura clásica o moderna, limpia iotDuringRide y despawnea la entidad Mover si es el conductor.
func (h *Handler) dismountPlayerMover(client *network.Client, player *ZonePlayer) {
	if player == nil || player.CurrentMap == nil {
		return
	}
	oldHnd := player.MoverHandle
	oldSlot := player.MoverSlot
	wasClassic := player.ActiveRideItemID != 0
	itemKey := player.ActiveMoverItemKey
	itemSlot := player.ActiveMoverSlot

	player.MoverHandle = 0
	player.MoverSlot = 0
	player.MoverSpeed = 0
	player.ActiveRideItemID = 0
	player.ActiveMoverItemKey = 0
	player.ActiveMoverSlot = -1
	if player.State == 6 {
		player.State = 1
	}

	if itemKey > 0 && h.charRepo != nil {
		_ = h.charRepo.SetItemOption(itemKey, iotDuringRide, 0)
		if itemSlot >= 0 {
			if mvIt := h.findItemAt(player.Char.ID, 9, itemSlot); mvIt != nil && client != nil {
				h.sendCellChangeFull(client, 9, itemSlot, mvIt, 0xFFFF)
			}
		}
	}

	if wasClassic {
		if client != nil {
			offCmd := protocol.NewPacketWriter(protocol.PROTO_NC_ACT_RIDE_OFF_CMD)
			_ = client.SendPacket(offCmd)
		}
		someOff := protocol.NewPacketWriter(protocol.PROTO_NC_ACT_SOMEONERIDE_OFF_CMD)
		someOff.WriteUint16(player.MapObjectID)
		player.CurrentMap.grid.BroadcastAOI(someOff, player.Char.XPos, player.Char.YPos, player.MapObjectID)
		return
	}

	if client != nil {
		// PROTO_NC_MOVER_RIDE_OFF_CMD (0xCC06, 0B payload)
		ack := protocol.NewPacketWriter(protocol.PROTO_NC_MOVER_RIDE_OFF_CMD)
		_ = client.SendPacket(ack)
	}
	someonePw := protocol.NewPacketWriter(protocol.PROTO_NC_MOVER_SOMEONE_RIDE_OFF_CMD)
	someonePw.WriteUint16(player.MapObjectID)
	player.CurrentMap.grid.BroadcastAOI(someonePw, player.Char.XPos, player.Char.YPos, player.MapObjectID)

	// Restaurar velocidad del personaje al desmontar (PROTO_NC_ACT_MOVESPEED_CMD o MOVER_MOVESPEED_CMD si el mover sigue vivo)
	if oldHnd != 0 {
		spdPw := protocol.NewPacketWriter(protocol.PROTO_NC_MOVER_MOVESPEED_CMD)
		spdPw.WriteUint16(oldHnd)
		spdPw.WriteUint16(player.GetMoveSpeed(true))
		spdPw.WriteUint16(player.GetMoveSpeed(false))
		player.CurrentMap.grid.BroadcastAOI(spdPw, player.Char.XPos, player.Char.YPos, 0)
	}

	if oldHnd != 0 {
		if mv := player.CurrentMap.GetMover(oldHnd); mv != nil {
			if int(oldSlot) < len(mv.SlotHandle) && mv.SlotHandle[oldSlot] == player.MapObjectID {
				mv.SlotHandle[oldSlot] = 0
			}
			// Si era el conductor (slot 0), despawnear la entidad Mover del mapa
			if oldSlot == 0 {
				player.CurrentMap.UnregisterMover(oldHnd)
				delPw := protocol.NewPacketWriter(protocol.PROTO_NC_BRIEFINFO_BRIEFINFODELETE_CMD)
				delPw.WriteUint16(oldHnd)
				player.CurrentMap.grid.BroadcastAOI(delPw, player.Char.XPos, player.Char.YPos, 0)
			}
		}
	}
}

// feedPlayerMover aplica comida de montura (Class 22: Hay/FlyStone/Sap/Meat) al Mover activo o al primero encontrado en inventario.
func (h *Handler) feedPlayerMover(player *ZonePlayer, feedAmount uint16) (uint16, bool) {
	if h == nil || player == nil || player.Char == nil || h.charRepo == nil {
		return 0, false
	}
	if feedAmount == 0 {
		feedAmount = 2500
	}
	var target *database.Item
	if player.ActiveMoverItemKey > 0 && player.ActiveMoverSlot >= 0 {
		target = h.findItemAt(player.Char.ID, 9, player.ActiveMoverSlot)
	}
	if target == nil && h.itemStore != nil {
		if items, err := h.charRepo.GetCharacterItems(player.Char.ID); err == nil {
			for _, it := range items {
				if it == nil || (it.StorageType != 9 && it.StorageType != 8) {
					continue
				}
				if info, ok := h.itemStore.GetItemInfo(it.ItemID); ok && info != nil && info.Class == 23 {
					target = it
					break
				}
			}
		}
	}
	if target == nil {
		return 0, false
	}
	opts, _ := h.charRepo.GetItemOptions(target.ItemKey)
	iac := NewItemAttributeFromDB(target, opts, h.itemStore)
	// Consultar MoverHG.shn para RestoreAmount y MaxHG reales del Mover (sin hardcodear 2500/10000)
	var maxHG uint16
	if h.itemStore != nil {
		if mInfo, ok := h.itemStore.GetItemInfo(target.ItemID); ok && mInfo != nil {
			if hg, hasHG := h.lookupMoverHG(mInfo.InxName); hasHG {
				if hg.RestoreAmount > 0 {
					feedAmount = hg.RestoreAmount
				}
				if hg.MaxHG > 0 {
					maxHG = hg.MaxHG
				}
			}
		}
	}
	if feedAmount == 0 {
		return 0, false
	}
	newHungry := iac.iac_FoodEat(feedAmount)
	if maxHG > 0 && newHungry > maxHG {
		newHungry = maxHG
	}
	_ = h.charRepo.SetItemOption(target.ItemKey, iotPetHungry, int64(newHungry))

	if player.Client != nil {
		h.sendCellChangeFull(player.Client, target.StorageType, target.Storage, target, 0xFFFF)
		if player.ActiveRideItemID == 0 {
			hgPkt := protocol.NewPacketWriter(protocol.PROTO_NC_MOVER_HUNGRY_CMD)
			hgPkt.WriteUint16(newHungry)
			_ = player.Client.SendPacket(hgPkt)
		} else {
			hungryPkt := protocol.NewPacketWriter(protocol.PROTO_NC_ACT_RIDE_HUNGRY_CMD)
			hungryPkt.WriteUint16(newHungry)
			_ = player.Client.SendPacket(hungryPkt)
		}
	}
	return newHungry, true
}

// MoverAbilityBonus modela los bonos pasivos de MoverAbility.shn por (MoverIDX, MoverLv).
type MoverAbilityBonus struct {
	HP    uint32
	WCMin uint32
	WCMax uint32
	MAMin uint32
	MAMax uint32
	AC    uint16
	MR    uint16
	TH    uint16
	TB    uint16
}

// lookupMoverAbility consulta MoverAbility.shn por (MoverIDX, MoverLv).
func (h *Handler) lookupMoverAbility(moverIDX string, moverLv uint8) (MoverAbilityBonus, bool) {
	var out MoverAbilityBonus
	if h == nil || moverIDX == "" {
		return out, false
	}
	tbl := h.getSHN("MoverAbility")
	if tbl == nil {
		return out, false
	}
	for i := range tbl.Rows {
		r := &tbl.Rows[i]
		if strings.EqualFold(strings.TrimSpace(r.GetString("MoverIDX")), moverIDX) && r.GetByte("MoverLv") == moverLv {
			return MoverAbilityBonus{
				HP:    r.GetUint32("HP"),
				WCMin: r.GetUint32("WCMin"),
				WCMax: r.GetUint32("WCMax"),
				MAMin: r.GetUint32("MAMin"),
				MAMax: r.GetUint32("MAMax"),
				AC:    r.GetUint16("AC"),
				MR:    r.GetUint16("MR"),
				TH:    r.GetUint16("TH"),
				TB:    r.GetUint16("TB"),
			}, true
		}
	}
	return out, false
}

// syncMoverPosition actualiza la posición del ZoneMoverBrief y de los pasajeros multi-plaza cuando el conductor se mueve.
func (h *Handler) syncMoverPosition(driver *ZonePlayer, x, y int) {
	if driver == nil || driver.CurrentMap == nil || driver.MoverHandle == 0 || driver.MoverSlot != 0 {
		return
	}
	mv := driver.CurrentMap.GetMover(driver.MoverHandle)
	if mv == nil {
		return
	}
	mv.X = int32(x)
	mv.Y = int32(y)
	for s := 1; s < len(mv.SlotHandle); s++ {
		passObjID := mv.SlotHandle[s]
		if passObjID == 0 {
			continue
		}
		for _, p := range driver.CurrentMap.GetPlayers() {
			if p != nil && p.MapObjectID == passObjID && p.Char != nil {
				p.Char.XPos = x
				p.Char.YPos = y
				break
			}
		}
	}
}

// tickMoverHungryDrain drena periódicamente la estamina (Hungry) del Mover mientras está montado.
// Respeta JewelCarrot (ChargedBonuses.MoverNoHungryDrain) y desmonta automáticamente si Hungry llega a 0.
func (h *Handler) tickMoverHungryDrain(player *ZonePlayer) {
	if h == nil || player == nil || player.Char == nil || h.charRepo == nil {
		return
	}
	if player.State != 6 || player.ActiveMoverItemKey <= 0 || player.ChargedBonuses.MoverNoHungryDrain {
		return
	}
	mvIt := h.findItemAt(player.Char.ID, 9, player.ActiveMoverSlot)
	if mvIt == nil {
		return
	}
	opts, _ := h.charRepo.GetItemOptions(mvIt.ItemKey)
	curHungry := uint16(10000)
	if v, ok := opts[iotPetHungry]; ok && v >= 0 {
		curHungry = uint16(v)
	}
	consume := uint16(0)
	hasHGEntry := false
	if h.itemStore != nil {
		if mInfo, ok := h.itemStore.GetItemInfo(mvIt.ItemID); ok && mInfo != nil {
			if hg, hasHG := h.lookupMoverHG(mInfo.InxName); hasHG {
				hasHGEntry = true
				consume = hg.ConsumeHG
			}
		}
	}
	// Si MoverHG.shn no define ConsumeHG > 0 (ej. M_Sidecar01_2 tiene ConsumeHG=0), no drenar nada.
	if !hasHGEntry || consume == 0 {
		return
	}
	if curHungry <= consume {
		curHungry = 0
	} else {
		curHungry -= consume
	}
	_ = h.charRepo.SetItemOption(mvIt.ItemKey, iotPetHungry, int64(curHungry))
	if player.Client != nil {
		h.sendCellChangeFull(player.Client, 9, mvIt.Storage, mvIt, 0xFFFF)
		if player.ActiveRideItemID == 0 {
			hgPkt := protocol.NewPacketWriter(protocol.PROTO_NC_MOVER_HUNGRY_CMD)
			hgPkt.WriteUint16(curHungry)
			_ = player.Client.SendPacket(hgPkt)
		} else {
			hungryPkt := protocol.NewPacketWriter(protocol.PROTO_NC_ACT_RIDE_HUNGRY_CMD)
			hungryPkt.WriteUint16(curHungry)
			_ = player.Client.SendPacket(hungryPkt)
		}
	}
	if curHungry == 0 {
		h.dismountPlayerMover(player.Client, player)
	}
}

// MoverHGDef modela una fila de MoverHG.shn (hambre/estamina por MoverIDX).
type MoverHGDef struct {
	MoverIDX      string
	FeedType      uint8
	RestoreAmount uint16
	MaxHG         uint16
	CreateHG      uint16
	Tick          uint32
	ConsumeHG     uint16
}

// MoverUpgradeEffectDef modela una fila de MoverUpgradeEffect.shn (bonos por grado 0..5).
type MoverUpgradeEffectDef struct {
	RunSpeed         uint16
	HPSPRecoveryTick uint32
	HPSPRecovery     uint16
	CastingTime      uint32
	CastingCoolTime  uint32
	AbStateIDX       string
	Strength         uint8
}

// lookupMoverHG consulta MoverHG.shn por ItemIDX / MoverIDX.
func (h *Handler) lookupMoverHG(itemInx string) (MoverHGDef, bool) {
	var out MoverHGDef
	if h == nil || itemInx == "" {
		return out, false
	}
	moverInx := itemInx
	if miTbl := h.getSHN("MoverItem"); miTbl != nil {
		if row := miTbl.FindRow("ItemIDX", itemInx); row != nil {
			if idx := strings.TrimSpace(row.GetString("MoverIDX")); idx != "" {
				moverInx = idx
			}
		}
	}
	tbl := h.getSHN("MoverHG")
	if tbl == nil {
		return out, false
	}
	row := tbl.FindRow("MoverIDX", moverInx)
	if row == nil {
		return out, false
	}
	return MoverHGDef{
		MoverIDX:      moverInx,
		FeedType:      uint8(row.GetInt("FeedType")),
		RestoreAmount: uint16(row.GetInt("RestoreAmount")),
		MaxHG:         uint16(row.GetInt("MaxHG")),
		CreateHG:      uint16(row.GetInt("CreateHG")),
		Tick:          uint32(row.GetInt("Tick")),
		ConsumeHG:     uint16(row.GetInt("ConsumeHG")),
	}, true
}

// lookupMoverUpgradeEffect consulta MoverUpgradeEffect.shn por grado del Mover (0..5).
func (h *Handler) lookupMoverUpgradeEffect(grade uint8) (MoverUpgradeEffectDef, bool) {
	var out MoverUpgradeEffectDef
	if h == nil {
		return out, false
	}
	tbl := h.getSHN("MoverUpgradeEffect")
	if tbl == nil || int(grade) >= len(tbl.Rows) {
		return out, false
	}
	r := &tbl.Rows[grade]
	return MoverUpgradeEffectDef{
		RunSpeed:         uint16(r.GetInt("RunSpeed")),
		HPSPRecoveryTick: uint32(r.GetInt("HPSPRecoveryTick")),
		HPSPRecovery:     uint16(r.GetInt("HPSPRecovery")),
		CastingTime:      uint32(r.GetInt("CastingTime")),
		CastingCoolTime:  uint32(r.GetInt("CastingCoolTime")),
		AbStateIDX:       strings.TrimSpace(r.GetString("AbStateIDX")),
		Strength:         uint8(r.GetInt("Strength")),
	}, true
}

// canUseSkillWhileMounted consulta MoverUseSkill.shn para validar si un skill puede lanzarse montado.
func (h *Handler) canUseSkillWhileMounted(moverIDX string, skillInx string) bool {
	if h == nil || moverIDX == "" || skillInx == "" {
		return false
	}
	tbl := h.getSHN("MoverUseSkill")
	if tbl == nil || len(tbl.Rows) == 0 {
		return false
	}
	for i := range tbl.Rows {
		r := &tbl.Rows[i]
		if strings.EqualFold(strings.TrimSpace(r.GetString("MoverIDX")), moverIDX) &&
			strings.EqualFold(strings.TrimSpace(r.GetString("ActiveSkillIDX")), skillInx) {
			return true
		}
	}
	return false
}
