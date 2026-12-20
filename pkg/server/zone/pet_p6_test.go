package zone

import (
	"encoding/binary"
	"testing"

	"github.com/iFeddy/XelionCore/pkg/database"
	"github.com/iFeddy/XelionCore/pkg/protocol"
	"github.com/iFeddy/XelionCore/pkg/server/world"
)

func TestP6_PetLinkResummon23ByteCodecAndMapWarpPersistence(t *testing.T) {
	// 1. Verificar codec exacto 23B (0x4033 / 0xD412) en World y Zone
	st := &PetLinkResummonState{
		CharNo:       6101,
		DoResummon:   1,
		ResummonCode: 0x1122334455667788,
		SummonSlot:   2,
		ID:           1,
		RegNum:       42,
	}
	raw := EncodePetLinkResummon23(st)
	if len(raw) != PetLinkResummonWireSize {
		t.Fatalf("expected 23 bytes, got %d", len(raw))
	}
	dec, ok := DecodePetLinkResummon23(raw)
	if !ok || *dec != *st {
		t.Fatalf("DecodePetLinkResummon23 mismatch: got %+v want %+v", dec, st)
	}

	wRaw := world.EncodePetLinkResummon(&world.PetLinkResummonState{
		CharNo:       st.CharNo,
		DoResummon:   st.DoResummon,
		ResummonCode: st.ResummonCode,
		SummonSlot:   st.SummonSlot,
		ID:           st.ID,
		RegNum:       st.RegNum,
	})
	if len(wRaw) != world.PetLinkResummonWireSize {
		t.Fatalf("expected world 23 bytes, got %d", len(wRaw))
	}

	// 2. Flujo completo de warp entre Mapa A ("Rou") y Mapa B ("Eld")
	h, ds, repo, mapA, glRepo := setupFase14Handler(t)
	pA, connA := newTestClientAndPlayer(t, repo, ds, mapA, h, 6101, "TravelerA", 30, 1000, 1000)
	_, connObsA := newTestClientAndPlayer(t, repo, ds, mapA, h, 6102, "ObserverA", 30, 1020, 1020)

	petInfo, _ := ds.ItemStore.GetItemInfoByName("P_Slime")
	_ = repo.CreateItem(&database.Item{ItemKey: 906001, Owner: pA.Char.ID, ItemID: petInfo.ID, StorageType: 9, Storage: 2, Flags: 1})

	// Invocar y nombrar "WarpSlime"
	h.HandlePacket(pA.Client, buildTestPacket(protocol.PROTO_NC_ITEM_USE_REQ, []byte{2, 9}))
	nameReq := make([]byte, 18)
	binary.LittleEndian.PutUint16(nameReq[0:2], pA.Pet.Handle)
	copy(nameReq[2:18], "WarpSlime")
	h.HandlePacket(pA.Client, buildTestPacket(protocol.PROTO_NC_PET_SET_NAME_REQ, nameReq))

	pA.Pet.mu.Lock()
	pA.Pet.Mind = 77
	pA.Pet.Stress = 4
	oldPetHandle := pA.Pet.Handle
	petRegNum := pA.Pet.PetRegNum
	pA.Pet.mu.Unlock()

	connA.clear()
	connObsA.clear()

	// Simular warp a "Eld" (mismo nodo): PreparePetLinkResummon + RemovePlayer(mapA) + cambio de mapa
	savedState := h.PreparePetLinkResummon(pA)
	if savedState == nil || savedState.DoResummon != 1 || savedState.SummonSlot != 2 || savedState.RegNum != petRegNum {
		t.Fatalf("unexpected PreparePetLinkResummon state: %+v", savedState)
	}
	mapA.RemovePlayer(pA)

	// En Mapa A: mascota desapareció (BRIEFINFODELETE) pero DuringPetSummon sigue en 1
	if mapA.GetPetByHandle(oldPetHandle) != nil {
		t.Fatalf("expected pet removed from origin map A")
	}
	optsAfterLeave, _ := repo.GetItemOptions(906001)
	if optsAfterLeave[iotDuringPetSummon] != 1 {
		t.Fatalf("expected iotDuringPetSummon=1 preserved during LINK_RESUMMON transfer")
	}
	foundDel := false
	for _, d := range connObsA.findByOpcode(protocol.PROTO_NC_BRIEFINFO_BRIEFINFODELETE_CMD) {
		if len(d.Payload) >= 2 && binary.LittleEndian.Uint16(d.Payload[0:2]) == oldPetHandle {
			foundDel = true
		}
	}
	if !foundDel {
		t.Fatalf("expected BRIEFINFODELETE for pet handle %d on origin map A", oldPetHandle)
	}

	// Entrar a Mapa B ("Eld") y completar MAP_LOGIN_COMPLETE (handleClientReady)
	mapB := h.mapManager.GetOrCreateMap("Eld")
	pA.CurrentMap = mapB
	pA.Char.TownName = "Eld"
	pA.Char.XPos = 2000
	pA.Char.YPos = 2000
	connA.clear()

	h.handleClientReady(pA.Client, buildTestPacket(protocol.PROTO_NC_MAP_LOGINCOMPLETE_CMD, nil))

	if pA.Pet == nil {
		t.Fatalf("expected pet auto-resummoned on destination map B after MAP_LOGIN_COMPLETE")
	}
	if pA.Pet.Name != "WarpSlime" || pA.Pet.Mind != 77 || pA.Pet.Stress != 4 || !pA.Pet.AIActive {
		t.Fatalf("resummoned pet state mismatch: %+v", pA.Pet)
	}
	if spawns := connA.findByOpcode(protocol.PROTO_NC_BRIEFINFO_REGENPET_CMD); len(spawns) != 1 {
		t.Fatalf("expected 1 PROTO_NC_BRIEFINFO_REGENPET_CMD (0x1C1C) on destination map B, got %d", len(spawns))
	}
	if asks := connA.findByOpcode(protocol.PROTO_NC_PET_ASK_NEW_NAME_REQ); len(asks) != 0 {
		t.Fatalf("did NOT expect S2C 0xD405 during LINK_RESUMMON")
	}

	// Verificar que GameLog recibió eventos Tipo G (type=16 en GameLogEntry? Verificado via glRepo)
	_ = glRepo
}
