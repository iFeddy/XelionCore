package zone

import (
	"encoding/binary"
	"testing"
	"time"

	"github.com/iFeddy/XelionCore/pkg/data/item"
	"github.com/iFeddy/XelionCore/pkg/database"
	"github.com/iFeddy/XelionCore/pkg/protocol"
)

func TestBlock5_ChargedBuffUsePersistAndTerminate(t *testing.T) {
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

	ceTbl := h.getSHN("ChargedEffect")
	if ceTbl == nil {
		t.Fatalf("ChargedEffect.shn not loaded")
	}
	row := ceTbl.FindRow("ItemID", "PoveofBlass02")
	if row == nil {
		t.Fatalf("PoveofBlass02 not found in ChargedEffect.shn")
	}
	expectedHandle := row.GetUint16("Handle")
	expectedHours := int(row.GetUint16("KeepTime_Hour"))
	if expectedHandle == 0 || expectedHours <= 0 {
		t.Fatalf("unexpected ChargedEffect row: handle=%d hours=%d", expectedHandle, expectedHours)
	}

	info, ok := h.itemStore.GetItemInfoByName("PoveofBlass02")
	if !ok || info == nil {
		t.Fatalf("PoveofBlass02 not found in ItemInfo.shn")
	}

	it := &database.Item{StorageType: 9, Owner: player.Char.ID, Storage: 0, ItemID: info.ID, Flags: 1}
	if err := h.charRepo.CreateItem(it); err != nil {
		t.Fatalf("CreateItem failed: %v", err)
	}
	clearCapture(conn)

	// 1. Usar el ítem de 30 días vía PROTO_NC_ITEM_USE_REQ
	req := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_USE_REQ)
	req.WriteByte(0)
	req.WriteByte(9)
	h.handleItemUse(player.Client, protocol.NewPacket(req.Data()))

	// Verificar persistencia en DB con ID == expectedHandle (NO info.ID)
	buffs, err := h.charRepo.GetChargedBuffs(player.Char.ID)
	if err != nil {
		t.Fatalf("GetChargedBuffs failed: %v", err)
	}
	if len(buffs) != 1 {
		t.Fatalf("expected 1 persisted ChargedBuff, got %d", len(buffs))
	}
	if uint16(buffs[0].ID) != expectedHandle {
		t.Errorf("persisted ChargedBuff.ID = %d, want ChargedEffect Handle %d (not itemID %d)", buffs[0].ID, expectedHandle, info.ID)
	}
	if buffs[0].EndDate.Sub(buffs[0].UseDate) < time.Duration(expectedHours)*time.Hour-time.Second {
		t.Errorf("expected duration %dh, got %v", expectedHours, buffs[0].EndDate.Sub(buffs[0].UseDate))
	}

	// 2. Verificar emisión de PROTO_NC_CHARGED_BUFFSTART_CMD (0x9003, 14B)
	startPkts := conn.findByOpcode(protocol.PROTO_NC_CHARGED_BUFFSTART_CMD)
	if len(startPkts) == 0 || len(startPkts[0].Payload) != 14 {
		t.Fatalf("expected PROTO_NC_CHARGED_BUFFSTART_CMD (14B), got count=%d", len(startPkts))
	}
	startPayload := startPkts[0].Payload
	gotHandle := binary.LittleEndian.Uint16(startPayload[0:2])
	gotRemain := binary.LittleEndian.Uint32(startPayload[2:6])
	gotKeep := binary.LittleEndian.Uint32(startPayload[6:10])
	gotKey := binary.LittleEndian.Uint32(startPayload[10:14])
	if gotHandle != expectedHandle {
		t.Errorf("BUFFSTART handle = %d, want %d", gotHandle, expectedHandle)
	}
	wantSec := uint32(expectedHours * 3600)
	if gotRemain != wantSec || gotKeep != wantSec {
		t.Errorf("BUFFSTART remain/keep = %d/%d, want %d", gotRemain, gotKeep, wantSec)
	}
	if gotKey != uint32(expectedHandle) {
		t.Errorf("BUFFSTART key = %d, want %d", gotKey, expectedHandle)
	}

	// 3. Verificar expiración en GameLoop -> emite PROTO_NC_CHARGED_BUFFTERMINATE_CMD (0x9004, 4B) y limpia DB
	player.ActiveChargedBuffs[gotKey].EndDate = time.Now().Add(-time.Minute)
	clearCapture(conn)
	gl := NewMapGameLoop(zMap)
	gl.Step1s()

	if len(player.ActiveChargedBuffs) != 0 {
		t.Errorf("expected ActiveChargedBuffs to be empty after expiration, got %d", len(player.ActiveChargedBuffs))
	}
	buffsAfter, _ := h.charRepo.GetChargedBuffs(player.Char.ID)
	if len(buffsAfter) != 0 {
		t.Errorf("expected DB ChargedBuffs to be deleted after expiration, got %d", len(buffsAfter))
	}
	termPkts := conn.findByOpcode(protocol.PROTO_NC_CHARGED_BUFFTERMINATE_CMD)
	foundTerm := false
	for _, p := range termPkts {
		if len(p.Payload) == 4 && binary.LittleEndian.Uint32(p.Payload[0:4]) == gotKey {
			foundTerm = true
		}
	}
	if !foundTerm {
		t.Errorf("expected PROTO_NC_CHARGED_BUFFTERMINATE_CMD (0x9004) for key %d", gotKey)
	}
}

func TestBlock5_InitItemDefaultOptionsAndAttrSerialization(t *testing.T) {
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

	// 1. Verificar roundtrip de serialización para Class 10 (Decoration 8B), Class 18 (4B), Class 24 (Amount 4B), Class 39 (1B)
	ts := uint32(time.Now().Add(30 * 24 * time.Hour).Unix())
	c10 := &ItemAttributeClass{ItemClass: 10, UseableDateTime: ts, DeleteDateTime: ts + 3600}
	b10 := c10.iac_fill2buffer()
	if len(b10) != 8 {
		t.Fatalf("Class 10 buffer len = %d, want 8", len(b10))
	}
	dec10 := &ItemAttributeClass{ItemClass: 10}
	if !dec10.iac_fill2struct(b10) || dec10.UseableDateTime != ts || dec10.DeleteDateTime != ts+3600 {
		t.Errorf("Class 10 roundtrip mismatch: got useable=%d del=%d", dec10.UseableDateTime, dec10.DeleteDateTime)
	}

	c24 := &ItemAttributeClass{ItemClass: 24, Lot: 1, Amount: 25000}
	b24 := c24.iac_fill2buffer()
	if len(b24) != 4 || binary.LittleEndian.Uint32(b24) != 25000 {
		t.Errorf("Class 24 should serialize Amount=25000, got %x", b24)
	}

	if sz := item.CalcAttrSizeForClass(39, 0); sz != 1 {
		t.Errorf("Class 39 attr size = %d, want 1", sz)
	}

	// 2. Verificar initItemDefaultOptions para costume de 30 días (Menian_RedA01_2) y mover de 30 días (M_Sidecar01_2)
	if cosInfo, ok := h.itemStore.GetItemInfoByName("Menian_RedA01_2"); ok && cosInfo != nil {
		cosIt, created := h.addItemToInventory(player, cosInfo.ID, 1, nil)
		if !created || cosIt == nil {
			t.Fatalf("createItemInBag failed for Menian_RedA01_2")
		}
		opts, _ := h.charRepo.GetItemOptions(cosIt.ItemKey)
		if dt, ok := DecodeShineDateTime(uint32(opts[iotUseableDateTime])); !ok || !dt.After(time.Now()) {
			t.Errorf("expected Menian_RedA01_2 to have future ShineDateTime, got raw=%d (%v)", opts[iotUseableDateTime], dt)
		}
	}
	if mvInfo, ok := h.itemStore.GetItemInfoByName("M_Sidecar01_2"); ok && mvInfo != nil {
		mvIt, created := h.addItemToInventory(player, mvInfo.ID, 1, nil)
		if !created || mvIt == nil {
			t.Fatalf("createItemInBag failed for M_Sidecar01_2")
		}
		opts, _ := h.charRepo.GetItemOptions(mvIt.ItemKey)
		if dt, ok := DecodeShineDateTime(uint32(opts[iotUseableDateTime])); !ok || !dt.After(time.Now()) {
			t.Errorf("expected M_Sidecar01_2 to have future ShineDateTime, got raw=%d (%v)", opts[iotUseableDateTime], dt)
		}
		if opts[iotPetHungry] != 10000 {
			t.Errorf("expected M_Sidecar01_2 to have iotPetHungry=10000, got %d", opts[iotPetHungry])
		}
	}

	// 3. Verificar que un ítem caducado es rechazado en handleItemUse (0x0704) y canPlayerEquipItem (false)
	var expiredItemID uint16 = 1
	if info, ok := h.itemStore.GetItemInfoByName("Menian_RedA01_2"); ok && info != nil {
		expiredItemID = info.ID
	}
	it := &database.Item{StorageType: 9, Owner: player.Char.ID, Storage: 10, ItemID: expiredItemID, Flags: 1}
	if err := h.charRepo.CreateItem(it); err != nil {
		t.Fatalf("CreateItem failed: %v", err)
	}
	_ = h.charRepo.SetItemOption(it.ItemKey, iotUseableDateTime, int64(EncodeShineDateTime(time.Now().Add(-time.Hour))))

	if !h.isItemExpired(it) {
		t.Fatalf("expected isItemExpired == true for past timestamp")
	}
	if h.canEquipItem(player, it) {
		t.Errorf("expected canPlayerEquipItem == false for expired item")
	}

	clearCapture(conn)
	req := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_USE_REQ)
	req.WriteByte(10)
	req.WriteByte(9)
	h.handleItemUse(player.Client, protocol.NewPacket(req.Data()))

	if got := lastErrU16(t, conn, protocol.PROTO_NC_ITEM_USE_ACK); got != 0x0704 {
		t.Errorf("expected PROTO_NC_ITEM_USE_ACK 0x0704 for expired item, got 0x%04X", got)
	}
}
