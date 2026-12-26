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
	// Layout oficial Fiesta.bin.asm (0x006d2540 / 0x004b5f4d / 0x004d9fa0):
	// +0x00 uint32 ChargedBuffKey, +0x04 uint16 ChargedBuffID (Handle),
	// +0x06 uint32 UseDate (ShineDateTime), +0x0A uint32 EndDate (ShineDateTime)
	startPkts := conn.findByOpcode(protocol.PROTO_NC_CHARGED_BUFFSTART_CMD)
	if len(startPkts) == 0 || len(startPkts[0].Payload) != 14 {
		t.Fatalf("expected PROTO_NC_CHARGED_BUFFSTART_CMD (14B), got count=%d", len(startPkts))
	}
	startPayload := startPkts[0].Payload
	gotKey := binary.LittleEndian.Uint32(startPayload[0:4])
	gotHandle := binary.LittleEndian.Uint16(startPayload[4:6])
	gotUseSDT := binary.LittleEndian.Uint32(startPayload[6:10])
	gotEndSDT := binary.LittleEndian.Uint32(startPayload[10:14])
	if gotKey != uint32(expectedHandle) {
		t.Errorf("BUFFSTART key@0 = %d, want %d", gotKey, expectedHandle)
	}
	if gotHandle != expectedHandle {
		t.Errorf("BUFFSTART handle@4 = %d, want %d", gotHandle, expectedHandle)
	}
	useDT, useOK := DecodeShineDateTime(gotUseSDT)
	endDT, endOK := DecodeShineDateTime(gotEndSDT)
	if !useOK || !endOK {
		t.Errorf("BUFFSTART UseDate/EndDate invalid ShineDateTime: 0x%08X / 0x%08X", gotUseSDT, gotEndSDT)
	} else if endDT.Sub(useDT) < time.Duration(expectedHours)*time.Hour-2*time.Minute {
		t.Errorf("BUFFSTART duration = %v, want ~%dh", endDT.Sub(useDT), expectedHours)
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

	// 1. Verificar roundtrip de serialización para Class 10 (Decoration 8B: DeleteDateTime@0 + IsPutOnBelonged@4, Zone.pdb ShineItemAttr_Decoration),
	//    Class 18 (4B), Class 24 (Amount 4B), Class 39 (1B)
	ts := EncodeShineDateTime(time.Now().Add(30 * 24 * time.Hour))
	c10 := &ItemAttributeClass{ItemClass: 10, DeleteDateTime: ts, IsPutOnBelonged: true}
	b10 := c10.iac_fill2buffer()
	if len(b10) != 8 {
		t.Fatalf("Class 10 buffer len = %d, want 8", len(b10))
	}
	dec10 := &ItemAttributeClass{ItemClass: 10}
	if !dec10.iac_fill2struct(b10) || dec10.DeleteDateTime != ts || !dec10.IsPutOnBelonged {
		t.Errorf("Class 10 roundtrip mismatch: got del=0x%08X belonged=%v", dec10.DeleteDateTime, dec10.IsPutOnBelonged)
	}

	c24 := &ItemAttributeClass{ItemClass: 24, Lot: 1, Amount: 25000}
	b24 := c24.iac_fill2buffer()
	if len(b24) != 4 || binary.LittleEndian.Uint32(b24) != 25000 {
		t.Errorf("Class 24 should serialize Amount=25000, got %x", b24)
	}

	if sz := item.CalcAttrSizeForClass(39, 0); sz != 1 {
		t.Errorf("Class 39 attr size = %d, want 1", sz)
	}

	// 2. Verificar que ítems temporales Charged (ItemGradeType==4: Menian_RedA01_2, M_Sidecar01_2)
	//    nacen con DateTime=0 (sin activar) y se activan recién al primer equip/uso (Fiesta.bin.asm 0x0051dd02).
	if cosInfo, ok := h.itemStore.GetItemInfoByName("Menian_RedA01_2"); ok && cosInfo != nil {
		cosIt, created := h.addItemToInventory(player, cosInfo.ID, 1, nil)
		if !created || cosIt == nil {
			t.Fatalf("createItemInBag failed for Menian_RedA01_2")
		}
		opts, _ := h.charRepo.GetItemOptions(cosIt.ItemKey)
		if opts[iotUseableDateTime] != 0 || opts[iotDeleteDateTime] != 0 {
			t.Errorf("Menian_RedA01_2 (ItemGradeType=4) should start with DateTime=0 before first equip, got %d/%d", opts[iotUseableDateTime], opts[iotDeleteDateTime])
		}
		if !h.activateTimedItemIfNeeded(cosIt) {
			t.Fatalf("activateTimedItemIfNeeded should activate Menian_RedA01_2 on first equip")
		}
		opts, _ = h.charRepo.GetItemOptions(cosIt.ItemKey)
		if dt, ok := DecodeShineDateTime(uint32(opts[iotUseableDateTime])); !ok || !dt.After(time.Now()) {
			t.Errorf("expected Menian_RedA01_2 to have future ShineDateTime after equip, got raw=%d (%v)", opts[iotUseableDateTime], dt)
		}
	}
	if mvInfo, ok := h.itemStore.GetItemInfoByName("M_Sidecar01_2"); ok && mvInfo != nil {
		mvIt, created := h.addItemToInventory(player, mvInfo.ID, 1, nil)
		if !created || mvIt == nil {
			t.Fatalf("createItemInBag failed for M_Sidecar01_2")
		}
		opts, _ := h.charRepo.GetItemOptions(mvIt.ItemKey)
		if opts[iotUseableDateTime] != 0 || opts[iotDeleteDateTime] != 0 {
			t.Errorf("M_Sidecar01_2 (ItemGradeType=4) should start with DateTime=0 before first use, got %d/%d", opts[iotUseableDateTime], opts[iotDeleteDateTime])
		}
		if opts[iotPetHungry] <= 0 {
			t.Errorf("expected M_Sidecar01_2 to have iotPetHungry > 0 (from MoverHG.shn), got %d", opts[iotPetHungry])
		}
		if !h.activateTimedItemIfNeeded(mvIt) {
			t.Fatalf("activateTimedItemIfNeeded should activate M_Sidecar01_2 on first use")
		}
		opts, _ = h.charRepo.GetItemOptions(mvIt.ItemKey)
		if dt, ok := DecodeShineDateTime(uint32(opts[iotUseableDateTime])); !ok || !dt.After(time.Now()) {
			t.Errorf("expected M_Sidecar01_2 to have future ShineDateTime after use, got raw=%d (%v)", opts[iotUseableDateTime], dt)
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

func TestBlock5_ServerTimeNotifyAndAddInventory1Hour(t *testing.T) {
	h, zMap, player, conn := setupItemBlockTestEnv(t)
	ds, err := LoadAllData("../../../data")
	if err != nil {
		t.Fatalf("LoadAllData: %v", err)
	}
	h.dataStore = ds
	h.itemStore = ds.ItemStore
	h.fieldStore = ds.FieldStore
	zMap.handler = h

	// 1. Verificar PROTO_NC_MISC_SERVER_TIME_NOTIFY_CMD (0x0849, 37B)
	clearCapture(conn)
	sample := time.Date(2026, time.December, 13, 14, 35, 22, 0, time.UTC)
	h.sendServerTimeNotify(player.Client, sample)

	tmPkts := conn.findByOpcode(protocol.PROTO_NC_MISC_SERVER_TIME_NOTIFY_CMD)
	if len(tmPkts) != 1 || len(tmPkts[0].Payload) != 37 {
		t.Fatalf("expected 1 PROTO_NC_MISC_SERVER_TIME_NOTIFY_CMD (37B), got count=%d", len(tmPkts))
	}
	p := tmPkts[0].Payload
	if sec := int32(binary.LittleEndian.Uint32(p[0:4])); sec != 22 {
		t.Errorf("tm_sec = %d, want 22", sec)
	}
	if min := int32(binary.LittleEndian.Uint32(p[4:8])); min != 35 {
		t.Errorf("tm_min = %d, want 35", min)
	}
	if hour := int32(binary.LittleEndian.Uint32(p[8:12])); hour != 14 {
		t.Errorf("tm_hour = %d, want 14", hour)
	}
	if mday := int32(binary.LittleEndian.Uint32(p[12:16])); mday != 13 {
		t.Errorf("tm_mday = %d, want 13", mday)
	}
	if mon := int32(binary.LittleEndian.Uint32(p[16:20])); mon != 11 { // Dec = 11 (0-based)
		t.Errorf("tm_mon = %d, want 11", mon)
	}
	if yr := int32(binary.LittleEndian.Uint32(p[20:24])); yr != 126 { // 2026 - 1900 = 126
		t.Errorf("tm_year = %d, want 126", yr)
	}

	// 2. Verificar AddInventory01_4 (1 hora, Handle=757, EffectEnum=2):
	//    emite 0x9003 con Handle=757 en offset +4 y expande Box 9 de 48 a 72 slots (Zone.exe @ 0x00643030).
	info, ok := h.itemStore.GetItemInfoByName("AddInventory01_4")
	if !ok || info == nil {
		t.Skip("AddInventory01_4 not found in ItemInfo.shn")
	}
	if got := playerBagMaxSlots(player, 9); got != 48 {
		t.Fatalf("initial playerBagMaxSlots(9) = %d, want 48", got)
	}
	it := &database.Item{StorageType: 9, Owner: player.Char.ID, Storage: 0, ItemID: info.ID, Flags: 1}
	if err := h.charRepo.CreateItem(it); err != nil {
		t.Fatalf("CreateItem failed: %v", err)
	}
	clearCapture(conn)
	req := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_USE_REQ)
	req.WriteByte(0)
	req.WriteByte(9)
	h.handleItemUse(player.Client, protocol.NewPacket(req.Data()))

	if got := playerBagMaxSlots(player, 9); got != 72 {
		t.Errorf("playerBagMaxSlots(9) after AddInventory01_4 = %d, want 72", got)
	}
	buffPkts := conn.findByOpcode(protocol.PROTO_NC_CHARGED_BUFFSTART_CMD)
	if len(buffPkts) != 1 || len(buffPkts[0].Payload) != 14 {
		t.Fatalf("expected 1 PROTO_NC_CHARGED_BUFFSTART_CMD (14B), got count=%d", len(buffPkts))
	}
	if gotHandle := binary.LittleEndian.Uint16(buffPkts[0].Payload[4:6]); gotHandle != 757 {
		t.Errorf("AddInventory01_4 BUFFSTART handle@4 = %d, want 757", gotHandle)
	}
}
