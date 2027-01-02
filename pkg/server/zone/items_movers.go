package zone

import (
	"strings"
	"time"

	"github.com/iFeddy/XelionCore/pkg/data/item"
	"github.com/iFeddy/XelionCore/pkg/database"
	"github.com/iFeddy/XelionCore/pkg/network"
	"github.com/iFeddy/XelionCore/pkg/protocol"
)

// RidingDef representa una montura clásica definida en Riding.shn (Coll, Claude).
type RidingDef struct {
	Handle      uint16
	ItemID      string
	Name        string
	FeedType    string
	FeedGauge   uint16
	HGauge      uint16
	InitHgauge  uint16
	Tick        uint32
	UGauge      uint16
	RunSpeed    uint16
	FootSpeed   uint16
	CastingTime uint32
	CoolTime    uint32
}

// lookupRiding consulta Riding.shn por ItemID (InxName del ítem clásico Class 23).
func (h *Handler) lookupRiding(itemInx string) (*RidingDef, bool) {
	if h == nil || itemInx == "" {
		return nil, false
	}
	tbl := h.getSHN("Riding")
	if tbl == nil {
		return nil, false
	}
	row := tbl.FindRow("ItemID", itemInx)
	if row == nil {
		return nil, false
	}
	return &RidingDef{
		Handle:      row.GetUint16("Handle"),
		ItemID:      strings.TrimSpace(row.GetString("ItemID")),
		Name:        strings.TrimSpace(row.GetString("Name")),
		FeedType:    strings.TrimSpace(row.GetString("FeedType")),
		FeedGauge:   row.GetUint16("FeedGauge"),
		HGauge:      row.GetUint16("HGauge"),
		InitHgauge:  row.GetUint16("InitHgauge"),
		Tick:        uint32(row.GetUint16("Tick")),
		UGauge:      row.GetUint16("UGauge"),
		RunSpeed:    row.GetUint16("RunSpeed"),
		FootSpeed:   row.GetUint16("FootSpeed"),
		CastingTime: uint32(row.GetUint16("CastingTime")),
		CoolTime:    row.GetUint32("CoolTime"),
	}, true
}

// lookupMoverMain es alias de lookupMoverDef para consultas de CastingTime/CoolTime/Speed desde MoverMain.shn.
func (h *Handler) lookupMoverMain(itemInx string) (*MoverDef, bool) {
	return h.lookupMoverDef(itemInx)
}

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

	// Leer grado/hungry del mover desde tItemOptions y clampear contra MoverHG.shn / Riding.shn
	var grade uint8
	var maxHG uint16 = 1000
	var initHG uint16 = 1000
	ridDef, hasRid := h.lookupRiding(info.InxName)
	if hg, hasHG := h.lookupMoverHG(info.InxName); hasHG {
		if hg.MaxHG > 0 {
			maxHG = hg.MaxHG
		}
		if hg.CreateHG > 0 {
			initHG = hg.CreateHG
		} else {
			initHG = maxHG
		}
	} else if hasRid && ridDef != nil {
		if ridDef.HGauge > 0 {
			maxHG = ridDef.HGauge
		}
		if ridDef.InitHgauge > 0 {
			initHG = ridDef.InitHgauge
		} else {
			initHG = maxHG
		}
	}
	hungry := initHG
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
		// Aplicar bono de velocidad y AbState de MoverUpgradeEffect.shn según el grado del Mover
		if upEff, hasUp := h.lookupMoverUpgradeEffect(grade); hasUp {
			if upEff.RunSpeed > 0 {
				runSpd += moverRunSpeedScale(upEff.RunSpeed)
			}
			if upEff.AbStateIDX != "" && upEff.AbStateIDX != "-" {
				str := int(upEff.Strength)
				if str <= 0 {
					str = 1
				}
				if abID, dur, abDef, sub, ok := h.resolveAbStateInfo(upEff.AbStateIDX, str); ok && abID > 0 {
					name := upEff.AbStateIDX
					if abDef != nil {
						name = abDef.InxName
					}
					h.applyOneAbStateToPlayer(player, abID, name, str, dur, true, sub)
					player.MoverUpgradeAbStateID = abID
				}
			}
		}

		if gmSpd := getGMHorseSpeed(player.Char.ID); gmSpd > 0 {
			runSpd = gmSpd
		}
		player.MoverHandle = moverHnd
		player.MoverSlot = 0
		player.MoverSpeed = runSpd
		player.MoverWalkSpeed = walkSpd
		player.ActiveRideItemID = 0
		player.ActiveMoverItemKey = srcItem.ItemKey
		player.ActiveMoverSlot = srcItem.Storage
		player.LastMoverHGTick = time.Now()
		player.LastMoverRegenTick = time.Now()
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
		// Montura clásica (Riding.shn: Coll/Claude -> PROTO_NC_ACT_RIDE_ON_CMD 0x203F + PROTO_NC_ACT_SOMEONERIDE_ON_CMD 0x2040)
		runSpd := uint16(200)
		walkSpd := uint16(110)
		if hasRid && ridDef != nil {
			runSpd = moverRunSpeedScale(ridDef.RunSpeed)
			walkSpd = moverWalkSpeedScale(ridDef.FootSpeed)
		}
		player.ActiveRideItemID = srcItem.ItemID
		player.MoverHandle = srcItem.ItemID
		player.MoverSlot = 0
		player.MoverSpeed = runSpd
		player.MoverWalkSpeed = walkSpd
		player.ActiveMoverItemKey = srcItem.ItemKey
		player.ActiveMoverSlot = srcItem.Storage
		player.LastMoverHGTick = time.Now()
		player.State = 6 // Mount

		rideOn := protocol.NewPacketWriter(protocol.PROTO_NC_ACT_RIDE_ON_CMD)
		rideOn.WriteUint16(srcItem.ItemID)
		_ = client.SendPacket(rideOn)

		someRide := protocol.NewPacketWriter(protocol.PROTO_NC_ACT_SOMEONERIDE_ON_CMD)
		someRide.WriteUint16(player.MapObjectID)
		someRide.WriteUint16(srcItem.ItemID)
		player.CurrentMap.grid.BroadcastAOI(someRide, player.Char.XPos, player.Char.YPos, player.MapObjectID)

		hungryPkt := protocol.NewPacketWriter(protocol.PROTO_NC_ACT_RIDE_HUNGRY_CMD)
		hungryPkt.WriteUint16(hungry)
		_ = client.SendPacket(hungryPkt)
		player.SendMoveSpeed()
	}

	// Aplicar bonos de MoverAbility.shn (Parameter::Container::c_StoreMover @ 0x0055E8D0) si está montado
	h.syncPlayerEquipsAndStats(player)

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
	player.MoverWalkSpeed = 0
	player.ActiveRideItemID = 0
	player.ActiveMoverItemKey = 0
	player.ActiveMoverSlot = -1
	if player.State == 6 {
		player.State = 1
	}
	if player.MoverUpgradeAbStateID > 0 {
		h.removeAndNotifyPlayerAbState(player, player.CurrentMap, player.MoverUpgradeAbStateID)
		player.MoverUpgradeAbStateID = 0
	}
	h.syncPlayerEquipsAndStats(player)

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
		player.SendMoveSpeed()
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

	// Restaurar velocidad del personaje al desmontar con PROTO_NC_ACT_MOVESPEED_CMD (0x203E)
	player.SendMoveSpeed()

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

// feedPlayerMover aplica comida de montura sin restringir FeedType (compatibilidad callers legacy).
func (h *Handler) feedPlayerMover(player *ZonePlayer, feedAmount uint16) (uint16, bool) {
	return h.feedPlayerMoverWithFood(player, "", feedAmount)
}

// feedPlayerMoverWithFood aplica comida de montura (Class 22: Hay/FlyStone/Sap/Meat) al Mover activo o al primero en inventario,
// validando FeedType contra MoverHG.shn / Riding.shn y usando RestoreAmount/FeedGauge y MaxHG/HGauge reales.
func (h *Handler) feedPlayerMoverWithFood(player *ZonePlayer, foodInx string, feedAmount uint16) (uint16, bool) {
	if h == nil || player == nil || player.Char == nil || h.charRepo == nil {
		return 0, false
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
	// Consultar MoverHG.shn o Riding.shn para FeedType, RestoreAmount/FeedGauge y MaxHG/HGauge reales
	var maxHG uint16
	if h.itemStore != nil {
		if mInfo, ok := h.itemStore.GetItemInfo(target.ItemID); ok && mInfo != nil {
			if hg, hasHG := h.lookupMoverHG(mInfo.InxName); hasHG {
				if foodInx != "" && hg.FeedType != "" && hg.FeedType != "-" && !strings.EqualFold(hg.FeedType, foodInx) {
					return iac.Hungry, false
				}
				if hg.RestoreAmount > 0 {
					feedAmount = hg.RestoreAmount
				}
				if hg.MaxHG > 0 {
					maxHG = hg.MaxHG
				}
			} else if rid, hasRid := h.lookupRiding(mInfo.InxName); hasRid && rid != nil {
				if foodInx != "" && rid.FeedType != "" && rid.FeedType != "-" && !strings.EqualFold(rid.FeedType, foodInx) {
					return iac.Hungry, false
				}
				if rid.FeedGauge > 0 {
					feedAmount = rid.FeedGauge
				}
				if rid.HGauge > 0 {
					maxHG = rid.HGauge
				}
			}
		}
	}
	if feedAmount == 0 {
		feedAmount = 100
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

// applyActiveMoverAbilityBonus aplica MoverAbility.shn (Parameter::Container::c_StoreMover @ 0x0055E8D0)
// a los stats equipados del jugador mientras está montado en un Mover activo.
func (h *Handler) applyActiveMoverAbilityBonus(player *ZonePlayer) {
	if h == nil || player == nil || player.Char == nil || player.ActiveMoverItemKey <= 0 || h.charRepo == nil || h.itemStore == nil {
		return
	}
	mvIt := h.findItemAt(player.Char.ID, 9, player.ActiveMoverSlot)
	if mvIt == nil || mvIt.ItemKey != player.ActiveMoverItemKey {
		return
	}
	info, ok := h.itemStore.GetItemInfo(mvIt.ItemID)
	if !ok || info == nil {
		return
	}
	moverIDX := info.InxName
	if mdef, okM := h.lookupMoverDef(info.InxName); okM && mdef != nil && mdef.MoverIDX != "" {
		moverIDX = mdef.MoverIDX
	}
	var moverLv uint8
	if opts, err := h.charRepo.GetItemOptions(mvIt.ItemKey); err == nil && opts != nil {
		moverLv = uint8(opts[iotUpgradeGrade])
	}
	ab, hasAb := h.lookupMoverAbility(moverIDX, moverLv)
	if !hasAb {
		return
	}
	player.EquipMaxHP += ab.HP
	player.EquipMinWC += ab.WCMin
	player.EquipMaxWC += ab.WCMax
	player.EquipMinMA += ab.MAMin
	player.EquipMaxMA += ab.MAMax
	player.EquipAC += uint32(ab.AC)
	player.EquipMR += uint32(ab.MR)
	player.EquipTH += uint32(ab.TH)
	player.EquipTB += uint32(ab.TB)
	player.RecalculateBaseVitals(h.dataStore)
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
	tickMs := uint32(0)
	hasHGEntry := false
	if h.itemStore != nil {
		if mInfo, ok := h.itemStore.GetItemInfo(mvIt.ItemID); ok && mInfo != nil {
			if hg, hasHG := h.lookupMoverHG(mInfo.InxName); hasHG {
				hasHGEntry = true
				consume = hg.ConsumeHG
				tickMs = hg.Tick
			} else if rid, hasRid := h.lookupRiding(mInfo.InxName); hasRid && rid != nil {
				hasHGEntry = true
				consume = rid.UGauge
				tickMs = rid.Tick
			}
		}
	}
	// Si MoverHG.shn / Riding.shn no define consumo > 0 (ej. M_Sidecar01_2 tiene ConsumeHG=0), no drenar nada.
	if !hasHGEntry || consume == 0 {
		return
	}
	now := time.Now()
	if tickMs > 0 && !player.LastMoverHGTick.IsZero() && now.Sub(player.LastMoverHGTick) < time.Duration(tickMs)*time.Millisecond {
		return
	}
	player.LastMoverHGTick = now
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

// tickMoverRegen aplica la regeneración de HP/SP de MoverUpgradeEffect.shn (HPSPRecoveryTick / HPSPRecovery)
// mientras el jugador está montado sobre un Mover con grado > 0.
func (h *Handler) tickMoverRegen(player *ZonePlayer, now time.Time) {
	if h == nil || player == nil || player.Char == nil || h.charRepo == nil {
		return
	}
	if player.State != 6 || player.ActiveMoverItemKey <= 0 || player.ActiveRideItemID != 0 {
		return
	}
	opts, _ := h.charRepo.GetItemOptions(player.ActiveMoverItemKey)
	grade := uint8(opts[iotMoverGrade])
	if grade == 0 {
		return
	}
	eff, ok := h.lookupMoverUpgradeEffect(grade)
	if !ok || eff.HPSPRecovery == 0 {
		return
	}
	interval := time.Duration(eff.HPSPRecoveryTick) * time.Millisecond
	if interval <= 0 {
		interval = time.Second
	}
	if !player.LastMoverRegenTick.IsZero() && now.Sub(player.LastMoverRegenTick) < interval {
		return
	}
	player.LastMoverRegenTick = now
	rec := int(eff.HPSPRecovery)
	hpChg := false
	spChg := false
	if player.MaxHP > 0 && player.Char.CurHP > 0 && player.Char.CurHP < player.MaxHP {
		player.Char.CurHP += rec
		if player.Char.CurHP > player.MaxHP {
			player.Char.CurHP = player.MaxHP
		}
		hpChg = true
	}
	if player.MaxSP > 0 && player.Char.CurSP < player.MaxSP {
		player.Char.CurSP += rec
		if player.Char.CurSP > player.MaxSP {
			player.Char.CurSP = player.MaxSP
		}
		spChg = true
	}
	if hpChg && player.Client != nil {
		hpPkt := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_HPCHANGE_CMD)
		hpPkt.WriteUint32(uint32(player.Char.CurHP))
		hpPkt.WriteUint16(player.NextHPChangeOrder())
		_ = player.Client.SendPacket(hpPkt)
	}
	if spChg && player.Client != nil {
		spPkt := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_SPCHANGE_CMD)
		spPkt.WriteUint32(uint32(player.Char.CurSP))
		_ = player.Client.SendPacket(spPkt)
	}
}

// MoverHGDef modela una fila de MoverHG.shn (hambre/estamina por MoverIDX; FeedType es STR(32)).
type MoverHGDef struct {
	MoverIDX      string
	FeedType      string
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
		FeedType:      strings.TrimSpace(row.GetString("FeedType")),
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

// canPlayerUseSkillWhileMounted resuelve la montura activa del jugador y consulta MoverUseSkill.shn.
func (h *Handler) canPlayerUseSkillWhileMounted(player *ZonePlayer, skillInx string) bool {
	if h == nil || player == nil || player.Char == nil || skillInx == "" {
		return false
	}
	if player.MoverHandle == 0 && player.ActiveMoverItemKey == 0 {
		return false
	}
	var moverIDX string
	if player.ActiveMoverItemKey > 0 && h.charRepo != nil && h.itemStore != nil {
		if it := h.findItemAt(player.Char.ID, 9, player.ActiveMoverSlot); it != nil && it.ItemKey == player.ActiveMoverItemKey {
			if info, ok := h.itemStore.GetItemInfo(it.ItemID); ok && info != nil {
				if mdef, okM := h.lookupMoverDef(info.InxName); okM && mdef != nil {
					moverIDX = mdef.MoverIDX
				} else {
					moverIDX = info.InxName
				}
			}
		}
	}
	if moverIDX == "" {
		return false
	}
	return h.canUseSkillWhileMounted(moverIDX, skillInx)
}
