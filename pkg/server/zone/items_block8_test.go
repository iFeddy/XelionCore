package zone

import (
	"encoding/binary"
	"testing"
	"time"

	"github.com/iFeddy/XelionCore/pkg/data/item"
	"github.com/iFeddy/XelionCore/pkg/database"
	"github.com/iFeddy/XelionCore/pkg/protocol"
)

func TestBlock8_ShineDateTimeBitExactParity(t *testing.T) {
	// Centinela permanente verificado en Zone.exe VA 0x0063E530: 0x76BBECFF == 2255-12-31 23:59
	perm := time.Date(2255, time.December, 31, 23, 59, 0, 0, time.Local)
	if got := EncodeShineDateTime(perm); got != ShineDateTimePermanent {
		t.Fatalf("EncodeShineDateTime(2255-12-31 23:59) = 0x%08X, want 0x%08X", got, ShineDateTimePermanent)
	}
	if _, ok := DecodeShineDateTime(ShineDateTimePermanent); ok {
		t.Errorf("DecodeShineDateTime(0x76BBECFF) should return ok=false (permanent sentinel)")
	}

	// Fecha concreta roundtrip
	sample := time.Date(2026, time.December, 13, 9, 45, 0, 0, time.Local)
	enc := EncodeShineDateTime(sample)
	dec, ok := DecodeShineDateTime(enc)
	if !ok {
		t.Fatalf("DecodeShineDateTime(0x%08X) returned ok=false", enc)
	}
	if dec.Year() != 2026 || dec.Month() != time.December || dec.Day() != 13 || dec.Hour() != 9 || dec.Minute() != 45 {
		t.Errorf("ShineDateTime roundtrip mismatch: got %v, want %v", dec, sample)
	}
	if isShineDateTimeExpired(int64(ShineDateTimePermanent), time.Now()) {
		t.Errorf("ShineDateTimePermanent must never expire")
	}
	past := EncodeShineDateTime(time.Now().Add(-2 * time.Hour))
	if !isShineDateTimeExpired(int64(past), time.Now()) {
		t.Errorf("past ShineDateTime 0x%08X should be expired", past)
	}
	future := EncodeShineDateTime(time.Now().Add(48 * time.Hour))
	if isShineDateTimeExpired(int64(future), time.Now()) {
		t.Errorf("future ShineDateTime 0x%08X should NOT be expired", future)
	}
}

func TestBlock8_ItemAttrASMVerifiedLayouts(t *testing.T) {
	sdt := EncodeShineDateTime(time.Date(2027, time.January, 15, 18, 30, 0, 0, time.Local))

	// 1. Class 23 (Riding / Mover, 19B, Zone.exe 0x0063E460..0x006400F0)
	mv := &ItemAttributeClass{
		ItemClass:       23,
		Hungry:          8765,
		DeleteDateTime:  sdt,
		DuringRide:      true,
		IsPutOnBelonged: true,
		HP:              12345,
		Grade:           4,
		RareFailCount:   7,
	}
	b := mv.iac_fill2buffer()
	if len(b) != 19 {
		t.Fatalf("Class 23 len = %d, want 19", len(b))
	}
	if binary.LittleEndian.Uint16(b[0:2]) != 8765 {
		t.Errorf("Class 23 Hungry@0 = %d, want 8765", binary.LittleEndian.Uint16(b[0:2]))
	}
	if binary.LittleEndian.Uint32(b[2:6]) != sdt {
		t.Errorf("Class 23 DeleteDateTime@2 = 0x%08X, want 0x%08X", binary.LittleEndian.Uint32(b[2:6]), sdt)
	}
	if (binary.LittleEndian.Uint16(b[6:8]) >> 15) != 1 {
		t.Errorf("Class 23 DuringRide bit15@6 not set: 0x%04X", binary.LittleEndian.Uint16(b[6:8]))
	}
	if binary.LittleEndian.Uint32(b[8:12]) != 1 {
		t.Errorf("Class 23 IsPutOnBelonged@8 = %d, want 1", binary.LittleEndian.Uint32(b[8:12]))
	}
	if binary.LittleEndian.Uint32(b[12:16]) != 12345 {
		t.Errorf("Class 23 HP@12 = %d, want 12345", binary.LittleEndian.Uint32(b[12:16]))
	}
	if b[16] != 4 {
		t.Errorf("Class 23 Grade@16 = %d, want 4", b[16])
	}
	if binary.LittleEndian.Uint16(b[17:19]) != 7 {
		t.Errorf("Class 23 RareFailCount@17 = %d, want 7", binary.LittleEndian.Uint16(b[17:19]))
	}
	decMv := &ItemAttributeClass{ItemClass: 23}
	if !decMv.iac_fill2struct(b) || decMv.Hungry != 8765 || !decMv.DuringRide || decMv.Grade != 4 || decMv.RareFailCount != 7 {
		t.Errorf("Class 23 roundtrip failed: %+v", decMv)
	}

	// 2. Class 9 (Furniture, 36B, Zone.exe 0x0063E3E0/0x0063E400/0x0063FD30/0x0063FF40)
	furn := &ItemAttributeClass{ItemClass: 9, FurnitureKey: 42, DeleteDateTime: sdt, EndureEndTime: sdt, EndureGrade: 3}
	bf := furn.iac_fill2buffer()
	if len(bf) != 36 || binary.LittleEndian.Uint16(bf[1:3]) != 42 || binary.LittleEndian.Uint32(bf[3:7]) != sdt || binary.LittleEndian.Uint32(bf[23:27]) != sdt || bf[27] != 3 {
		t.Errorf("Class 9 layout mismatch")
	}

	// 3. Class 28 (Capsule, 12B, Zone.exe 0x0063ECA0) & Class 29 (GBCoin, 1B, Zone.exe 0x0063E970)
	if sz := item.CalcAttrSizeForClass(28, 0); sz != 12 {
		t.Errorf("Class 28 (Capsule) size = %d, want 12", sz)
	}
	if sz := item.CalcAttrSizeForClass(29, 0); sz != 1 {
		t.Errorf("Class 29 (GBCoin) size = %d, want 1", sz)
	}
	capIt := &ItemAttributeClass{ItemClass: 28, UseableDateTime: sdt}
	bc := capIt.iac_fill2buffer()
	if len(bc) != 12 || binary.LittleEndian.Uint32(bc[8:12]) != sdt {
		t.Errorf("Class 28 UseableDateTime@8 mismatch")
	}

	// 4. Class 36 (Pet, 26B, Zone.exe 0x004D06D0/0x00517D00)
	pet := &ItemAttributeClass{ItemClass: 36, PetRegistNumber: 999, PetName: "Slimey", DuringPetSummon: true}
	bp := pet.iac_fill2buffer()
	if len(bp) != 26 || binary.LittleEndian.Uint32(bp[0:4]) != 999 || bp[25] != 1 {
		t.Errorf("Class 36 layout mismatch")
	}
}

func TestBlock8_LiveExpirationInGameLoopBox8AndBox9(t *testing.T) {
	h, zMap, player, conn := setupItemBlockTestEnv(t)
	zMap.handler = h
	pastSDT := int64(EncodeShineDateTime(time.Now().Add(-3 * time.Hour)))

	// Ítem caducado en Box 8 (Equip) y en Box 9 (Inven)
	eq := &database.Item{StorageType: 8, Owner: player.Char.ID, Storage: int16(Slot_Weapon), ItemID: 1, Flags: 1}
	inv := &database.Item{StorageType: 9, Owner: player.Char.ID, Storage: 2, ItemID: 1, Flags: 1}
	_ = h.charRepo.CreateItem(eq)
	_ = h.charRepo.CreateItem(inv)
	_ = h.charRepo.SetItemOption(eq.ItemKey, iotDeleteDateTime, pastSDT)
	_ = h.charRepo.SetItemOption(inv.ItemKey, iotUseableDateTime, pastSDT)
	clearCapture(conn)

	gl := NewMapGameLoop(zMap)
	gl.Step30s()

	if h.findItemAt(player.Char.ID, 8, int16(Slot_Weapon)) != nil {
		t.Errorf("expired equipped item (Box 8) was not removed by GameLoop")
	}
	if h.findItemAt(player.Char.ID, 9, 2) != nil {
		t.Errorf("expired inventory item (Box 9) was not removed by GameLoop")
	}
	if pkts := conn.findByOpcode(protocol.PROTO_NC_ITEM_CELLCHANGE_CMD); len(pkts) == 0 {
		t.Errorf("expected PROTO_NC_ITEM_CELLCHANGE_CMD clearing expired Box 9 item")
	}
}
