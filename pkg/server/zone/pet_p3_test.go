package zone

import (
	"bytes"
	"encoding/binary"
	"testing"

	"github.com/iFeddy/XelionCore/pkg/database"
	"github.com/iFeddy/XelionCore/pkg/protocol"
)

func TestP3_ItemClass36FullSummonNameUnsummonResummonFlow(t *testing.T) {
	h, ds, repo, zMap, _ := setupFase14Handler(t)

	pA, connA := newTestClientAndPlayer(t, repo, ds, zMap, h, 3101, "TamerA", 30, 1000, 1000)
	_, connB := newTestClientAndPlayer(t, repo, ds, zMap, h, 3102, "ViewerB", 30, 1020, 1020)

	// Otorgar P_Slime (ItemClass 36) en slot 0 del inventario (box 9)
	petInfo, ok := ds.ItemStore.GetItemInfoByName("P_Slime")
	if !ok || petInfo == nil {
		t.Fatalf("P_Slime not found in ItemInfo.shn")
	}
	slimeItemID := petInfo.ID
	const slimeKey int64 = 9003601
	if err := repo.CreateItem(&database.Item{
		ItemKey:     slimeKey,
		Owner:       pA.Char.ID,
		ItemID:      slimeItemID,
		StorageType: 9,
		Storage:     0,
		Flags:       1,
	}); err != nil {
		t.Fatalf("CreateItem P_Slime failed: %v", err)
	}

	connA.clear()
	connB.clear()

	// 1. Primera invocación (C2S PROTO_NC_ITEM_USE_REQ 0x3015: byte slot=0, byte invenType=9)
	useBuf := []byte{0, 9}
	h.HandlePacket(pA.Client, buildTestPacket(protocol.PROTO_NC_ITEM_USE_REQ, useBuf))

	if pA.Pet == nil {
		t.Fatalf("expected pA.Pet to be summoned after first use of P_Slime (ID=%d, Class=%d), useAcks=%+v, petFails=%+v",
			slimeItemID, petInfo.Class, connA.findByOpcode(protocol.PROTO_NC_ITEM_USE_ACK), connA.findByOpcode(protocol.PROTO_NC_PET_USE_ITEM_FAIL_ACK))
	}
	if pA.Pet.PupID != 1 || pA.Pet.PupIDX != "P_Slime" || pA.Pet.PetRegNum == 0 {
		t.Fatalf("unexpected summoned pet identity: %+v", pA.Pet)
	}
	if !pA.Pet.PendingNewName || pA.Pet.AIActive {
		t.Fatalf("expected PendingNewName=true and AIActive=false until naming completes")
	}

	// Verificar S2C 0x1C1C (63B) recibido por A y B
	if spA := connA.findByOpcode(protocol.PROTO_NC_BRIEFINFO_REGENPET_CMD); len(spA) != 1 || len(spA[0].Payload) != RegenPetWireSize {
		t.Fatalf("expected 1 REGENPET_CMD (63B) for A, got %d", len(spA))
	}
	if spB := connB.findByOpcode(protocol.PROTO_NC_BRIEFINFO_REGENPET_CMD); len(spB) != 1 {
		t.Fatalf("expected 1 REGENPET_CMD for B, got %d", len(spB))
	}

	// Verificar S2C 0xD405 (7B): nPetHandle(2B), nPetID=1(4B), nFirstSummon=1(1B)
	asks := connA.findByOpcode(protocol.PROTO_NC_PET_ASK_NEW_NAME_REQ)
	if len(asks) != 1 || len(asks[0].Payload) != 7 {
		t.Fatalf("expected 1 S2C PROTO_NC_PET_ASK_NEW_NAME_REQ (7B), got %d", len(asks))
	}
	if gotH := binary.LittleEndian.Uint16(asks[0].Payload[0:2]); gotH != pA.Pet.Handle {
		t.Fatalf("0xD405 nPetHandle=%d, want %d", gotH, pA.Pet.Handle)
	}
	if gotID := binary.LittleEndian.Uint32(asks[0].Payload[2:6]); gotID != 1 {
		t.Fatalf("0xD405 nPetID=%d, want 1", gotID)
	}
	if asks[0].Payload[6] != 1 {
		t.Fatalf("0xD405 nFirstSummon=%d, want 1", asks[0].Payload[6])
	}

	// 2. Cliente responde C2S 0xD406 (4B: nError=0, nPetHandle)
	ackBuf := make([]byte, 4)
	binary.LittleEndian.PutUint16(ackBuf[0:2], 0)
	binary.LittleEndian.PutUint16(ackBuf[2:4], pA.Pet.Handle)
	h.HandlePacket(pA.Client, buildTestPacket(protocol.PROTO_NC_PET_ASK_NEW_NAME_ACK, ackBuf))

	// 3. Intento de nombre corto "<4" -> S2C 0xD408 con error 0x34C0
	connA.clear()
	badNameBuf := make([]byte, 18)
	binary.LittleEndian.PutUint16(badNameBuf[0:2], pA.Pet.Handle)
	copy(badNameBuf[2:18], "abc")
	h.HandlePacket(pA.Client, buildTestPacket(protocol.PROTO_NC_PET_SET_NAME_REQ, badNameBuf))

	setAcks := connA.findByOpcode(protocol.PROTO_NC_PET_SET_NAME_ACK)
	if len(setAcks) != 1 || len(setAcks[0].Payload) != 6 {
		t.Fatalf("expected 1 PROTO_NC_PET_SET_NAME_ACK (6B), got %d", len(setAcks))
	}
	if errCode := binary.LittleEndian.Uint16(setAcks[0].Payload[0:2]); errCode != 0x34C0 {
		t.Fatalf("expected error 0x34C0 for short name, got 0x%04X", errCode)
	}

	// 4. Nombre válido "SlimeKing" -> S2C 0xD408 (err=0, PupID=1) + S2C 0xD413 broadcast a A y B
	connA.clear()
	connB.clear()
	okNameBuf := make([]byte, 18)
	binary.LittleEndian.PutUint16(okNameBuf[0:2], pA.Pet.Handle)
	copy(okNameBuf[2:18], "SlimeKing")
	h.HandlePacket(pA.Client, buildTestPacket(protocol.PROTO_NC_PET_SET_NAME_REQ, okNameBuf))

	setAcks = connA.findByOpcode(protocol.PROTO_NC_PET_SET_NAME_ACK)
	if len(setAcks) != 1 || binary.LittleEndian.Uint16(setAcks[0].Payload[0:2]) != 0x34D0 || binary.LittleEndian.Uint32(setAcks[0].Payload[2:6]) != 1 {
		t.Fatalf("expected 0xD408 (err=0x34D0, PupID=1), got %+v", setAcks)
	}
	nameCmdsB := connB.findByOpcode(protocol.PROTO_NC_PET_SET_NAME_CMD)
	if len(nameCmdsB) != 1 || len(nameCmdsB[0].Payload) != 18 {
		t.Fatalf("expected 1 PROTO_NC_PET_SET_NAME_CMD (18B) broadcast to B, got %d", len(nameCmdsB))
	}
	if gotName := string(bytes.TrimRight(nameCmdsB[0].Payload[2:18], "\x00")); gotName != "SlimeKing" {
		t.Fatalf("0xD413 sPetName = %q, want \"SlimeKing\"", gotName)
	}
	if !pA.Pet.AIActive || pA.Pet.PendingNewName {
		t.Fatalf("expected AIActive=true and PendingNewName=false after valid naming")
	}

	// Verificar consumo intencional de la cápsula Class 36 tras registrar la mascota en tPetNew
	if h.findItemAt(pA.Char.ID, 9, 0) != nil {
		t.Fatalf("expected P_Slime capsule (Class 36) to be consumed into tPetNew on summon")
	}

	// 5. Desinvocar limpiamente mediante UnsummonPlayerPet
	petHandle1 := pA.Pet.Handle
	petRegNum := pA.Pet.PetRegNum
	connA.clear()
	connB.clear()
	if !h.UnsummonPlayerPet(pA, false) {
		t.Fatalf("expected UnsummonPlayerPet to return true")
	}

	if pA.Pet != nil {
		t.Fatalf("expected pA.Pet == nil after unsummon")
	}
	delsB := connB.findByOpcode(protocol.PROTO_NC_BRIEFINFO_BRIEFINFODELETE_CMD)
	foundDel := false
	for _, d := range delsB {
		if len(d.Payload) >= 2 && binary.LittleEndian.Uint16(d.Payload[0:2]) == petHandle1 {
			foundDel = true
		}
	}
	if !foundDel {
		t.Fatalf("expected BRIEFINFODELETE for pet handle %d on unsummon", petHandle1)
	}

	// 6. Reinvocar directamente desde tPetNew (SummonPetByRegNum) SIN 0xD405 y con el nombre persistido "SlimeKing"
	connA.clear()
	if okSum, msg := h.SummonPetByRegNum(pA, petRegNum); !okSum {
		t.Fatalf("expected SummonPetByRegNum(%d) to succeed, err=%q", petRegNum, msg)
	}

	if pA.Pet == nil || pA.Pet.PetRegNum != petRegNum || pA.Pet.Name != "SlimeKing" || !pA.Pet.AIActive {
		t.Fatalf("expected direct resummon with persisted PetRegNum=%d Name=\"SlimeKing\" AIActive=true, got %+v", petRegNum, pA.Pet)
	}
	if asks2 := connA.findByOpcode(protocol.PROTO_NC_PET_ASK_NEW_NAME_REQ); len(asks2) != 0 {
		t.Fatalf("did NOT expect S2C 0xD405 on subsequent summon, got %d", len(asks2))
	}

	// 7. Uso inválido dentro de MiniHouse con nueva cápsula -> S2C 0xD411 (PROTO_NC_PET_USE_ITEM_FAIL_ACK)
	h.UnsummonPlayerPet(pA, false)
	if err := repo.CreateItem(&database.Item{
		ItemKey:     slimeKey + 1,
		Owner:       pA.Char.ID,
		ItemID:      slimeItemID,
		StorageType: 9,
		Storage:     0,
		Flags:       1,
	}); err != nil {
		t.Fatalf("CreateItem second P_Slime failed: %v", err)
	}
	pA.ItemCooldowns = nil
	pA.InsideMiniHouseOwner = 999
	connA.clear()
	h.HandlePacket(pA.Client, buildTestPacket(protocol.PROTO_NC_ITEM_USE_REQ, useBuf))
	fails := connA.findByOpcode(protocol.PROTO_NC_PET_USE_ITEM_FAIL_ACK)
	if len(fails) != 1 || len(fails[0].Payload) != 2 {
		t.Fatalf("expected PROTO_NC_PET_USE_ITEM_FAIL_ACK (2B) inside minihouse, got %d", len(fails))
	}
}
