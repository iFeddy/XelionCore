package zone

import (
	"encoding/binary"
	"testing"

	"github.com/iFeddy/XelionCore/pkg/database"
	"github.com/iFeddy/XelionCore/pkg/protocol"
)

func TestBlock6_ModernMoverSummonDismountAndHorseFood(t *testing.T) {
	h, zMap, player, conn := setupItemBlockTestEnv(t)
	ds, err := LoadAllData("../../../data")
	if err != nil {
		t.Fatalf("LoadAllData: %v", err)
	}
	h.dataStore = ds
	h.itemStore = ds.ItemStore
	h.fieldStore = ds.FieldStore
	zMap.handler = h
	player.Char.Level = 50
	player.Char.Job = 1

	// 1. Modern Mover: M_Sidecar01_2 (Class 23, presente en MoverMain.shn con RunSpeed=2600)
	mvInfo, ok := h.itemStore.GetItemInfoByName("M_Sidecar01_2")
	if !ok || mvInfo == nil {
		t.Fatalf("M_Sidecar01_2 not found in ItemInfo.shn")
	}
	mvIt, created := h.addItemToInventory(player, mvInfo.ID, 1, nil)
	if !created || mvIt == nil {
		t.Fatalf("addItemToInventory failed for M_Sidecar01_2")
	}
	clearCapture(conn)

	// Usar el Mover -> debe montar SIN borrar el ítem
	req := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_USE_REQ)
	req.WriteByte(byte(mvIt.Storage))
	req.WriteByte(9)
	h.handleItemUse(player.Client, protocol.NewPacket(req.Data()))

	if h.findItemAt(player.Char.ID, 9, mvIt.Storage) == nil {
		t.Fatalf("Mover item was erroneously consumed/deleted on use")
	}
	if player.State != 6 || player.MoverHandle == 0 {
		t.Fatalf("expected player mounted (State=6, MoverHandle!=0), got State=%d Handle=%d", player.State, player.MoverHandle)
	}
	if player.MoverSpeed != 260 {
		t.Errorf("expected MoverSpeed=260 (from MoverMain RunSpeed=2600), got %d", player.MoverSpeed)
	}
	if zMap.GetMover(player.MoverHandle) == nil {
		t.Errorf("expected ZoneMoverBrief registered on ZoneMap for handle %d", player.MoverHandle)
	}
	if pkts := conn.findByOpcode(protocol.PROTO_NC_BRIEFINFO_REGENMOVER_CMD); len(pkts) == 0 || len(pkts[0].Payload) != 139 {
		t.Errorf("expected PROTO_NC_BRIEFINFO_REGENMOVER_CMD (139B), got %d pkts", len(pkts))
	}
	if pkts := conn.findByOpcode(protocol.PROTO_NC_MOVER_RIDE_ON_CMD); len(pkts) == 0 {
		t.Errorf("expected PROTO_NC_MOVER_RIDE_ON_CMD (0xCC02)")
	}
	if hgPkts := conn.findByOpcode(protocol.PROTO_NC_MOVER_HUNGRY_CMD); len(hgPkts) == 0 || len(hgPkts[0].Payload) != 2 {
		t.Errorf("expected PROTO_NC_MOVER_HUNGRY_CMD (0xCC0A, 2B) on mount to unlock movement and set HUD fuel")
	} else if gotHG := uint16(hgPkts[0].Payload[0]) | (uint16(hgPkts[0].Payload[1]) << 8); gotHG == 0 {
		t.Errorf("expected 0xCC0A nHungry > 0, got 0")
	}
	opts, _ := h.charRepo.GetItemOptions(mvIt.ItemKey)
	if opts[iotDuringRide] != 1 {
		t.Errorf("expected iotDuringRide=1 while mounted, got %d", opts[iotDuringRide])
	}

	// Re-usar el mismo Mover -> debe desmontar y despawnear la entidad
	oldHandle := player.MoverHandle
	clearCapture(conn)
	req2 := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_USE_REQ)
	req2.WriteByte(byte(mvIt.Storage))
	req2.WriteByte(9)
	h.handleItemUse(player.Client, protocol.NewPacket(req2.Data()))

	if player.State != 1 || player.MoverHandle != 0 {
		t.Fatalf("expected dismounted (State=1, MoverHandle=0), got State=%d Handle=%d", player.State, player.MoverHandle)
	}
	if zMap.GetMover(oldHandle) != nil {
		t.Errorf("expected mover entity %d unregistered after dismount", oldHandle)
	}
	if pkts := conn.findByOpcode(protocol.PROTO_NC_MOVER_RIDE_OFF_CMD); len(pkts) == 0 {
		t.Errorf("expected PROTO_NC_MOVER_RIDE_OFF_CMD (0xCC06)")
	}
	optsAfter, _ := h.charRepo.GetItemOptions(mvIt.ItemKey)
	if optsAfter[iotDuringRide] != 0 {
		t.Errorf("expected iotDuringRide=0 after dismount, got %d", optsAfter[iotDuringRide])
	}

	// 2. HorseFood (Class 22: Hay) recarga Hungry (escala MoverHG.shn MaxHG=100) y emite PROTO_NC_ACT_RIDE_HUNGRY_CMD (0x2046)
	_ = h.charRepo.SetItemOption(mvIt.ItemKey, iotPetHungry, 50)
	hayInfo, ok := h.itemStore.GetItemInfoByName("Hay")
	if !ok || hayInfo == nil || hayInfo.Class != 22 {
		t.Fatalf("Hay (Class 22) not found in ItemInfo.shn")
	}
	hayIt := &database.Item{StorageType: 9, Owner: player.Char.ID, Storage: 5, ItemID: hayInfo.ID, Flags: 2}
	_ = h.charRepo.CreateItem(hayIt)
	clearCapture(conn)

	reqFeed := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_USE_REQ)
	reqFeed.WriteByte(5)
	reqFeed.WriteByte(9)
	h.handleItemUse(player.Client, protocol.NewPacket(reqFeed.Data()))

	optsFed, _ := h.charRepo.GetItemOptions(mvIt.ItemKey)
	if optsFed[iotPetHungry] <= 50 {
		t.Errorf("expected iotPetHungry > 50 after Hay, got %d", optsFed[iotPetHungry])
	}
	hungryPkts := conn.findByOpcode(protocol.PROTO_NC_ACT_RIDE_HUNGRY_CMD)
	if len(hungryPkts) == 0 || len(hungryPkts[0].Payload) < 2 {
		t.Fatalf("expected PROTO_NC_ACT_RIDE_HUNGRY_CMD (0x2046)")
	}
	if gotH := binary.LittleEndian.Uint16(hungryPkts[0].Payload[:2]); int64(gotH) != optsFed[iotPetHungry] {
		t.Errorf("RIDE_HUNGRY_CMD value=%d != DB %d", gotH, optsFed[iotPetHungry])
	}
}

func TestBlock6_ClassicMountRideOnOff(t *testing.T) {
	h, zMap, player, conn := setupItemBlockTestEnv(t)
	ds, err := LoadAllData("../../../data")
	if err != nil {
		t.Fatalf("LoadAllData: %v", err)
	}
	h.dataStore = ds
	h.itemStore = ds.ItemStore
	h.fieldStore = ds.FieldStore
	zMap.handler = h
	player.Char.Level = 50
	player.Char.Job = 1

	// Forzar ruta clásica (sin tablas MoverMain) para validar 0x203F/0x2042
	h.dataStore = nil

	collInfo, ok := h.itemStore.GetItemInfoByName("Coll")
	if !ok || collInfo == nil || collInfo.Class != 23 {
		t.Fatalf("Coll (Class 23) not found in ItemInfo.shn")
	}
	collIt, created := h.addItemToInventory(player, collInfo.ID, 1, nil)
	if !created || collIt == nil {
		t.Fatalf("addItemToInventory failed for Coll")
	}
	clearCapture(conn)

	req := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_USE_REQ)
	req.WriteByte(byte(collIt.Storage))
	req.WriteByte(9)
	h.handleItemUse(player.Client, protocol.NewPacket(req.Data()))

	if player.State != 6 || player.ActiveRideItemID != collInfo.ID {
		t.Fatalf("expected classic ride active (State=6, ItemID=%d), got State=%d ID=%d", collInfo.ID, player.State, player.ActiveRideItemID)
	}
	if pkts := conn.findByOpcode(protocol.PROTO_NC_ACT_RIDE_ON_CMD); len(pkts) == 0 {
		t.Errorf("expected PROTO_NC_ACT_RIDE_ON_CMD (0x203F)")
	}
	if h.findItemAt(player.Char.ID, 9, collIt.Storage) == nil {
		t.Errorf("classic mount Coll should not be deleted on use")
	}

	// Re-usar -> desmontar clásico
	clearCapture(conn)
	req2 := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_USE_REQ)
	req2.WriteByte(byte(collIt.Storage))
	req2.WriteByte(9)
	h.handleItemUse(player.Client, protocol.NewPacket(req2.Data()))

	if player.State != 1 || player.ActiveRideItemID != 0 {
		t.Fatalf("expected dismounted classic ride, got State=%d ID=%d", player.State, player.ActiveRideItemID)
	}
	if pkts := conn.findByOpcode(protocol.PROTO_NC_ACT_RIDE_OFF_CMD); len(pkts) == 0 {
		t.Errorf("expected PROTO_NC_ACT_RIDE_OFF_CMD (0x2042)")
	}
}
