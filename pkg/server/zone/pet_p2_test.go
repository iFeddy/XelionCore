package zone

import (
	"bytes"
	"encoding/binary"
	"testing"

	"github.com/iFeddy/XelionCore/pkg/protocol"
)

func TestP2_BriefInfoPetBinaryLayout(t *testing.T) {
	pet := &ZonePet{
		Handle:         60001,
		PupID:          1, // P_Slime
		X:              1234,
		Y:              5678,
		Dir:            45,
		Name:           "Slimey",
		AnimationIndex: "Idle",
	}

	pw := protocol.NewPacketWriter(protocol.PROTO_NC_BRIEFINFO_REGENPET_CMD)
	WriteRegenPet(pw, pet)
	payload := pw.Data()[2:]
	if len(payload) != RegenPetWireSize {
		t.Fatalf("expected PROTO_NC_BRIEFINFO_REGENPET_CMD payload = 63B, got %dB", len(payload))
	}

	if got := binary.LittleEndian.Uint16(payload[0x00:0x02]); got != 60001 {
		t.Fatalf("offset 0x00 nHandle = %d, want 60001", got)
	}
	if got := binary.LittleEndian.Uint32(payload[0x02:0x06]); got != 1 {
		t.Fatalf("offset 0x02 nID = %d, want 1", got)
	}
	if got := int32(binary.LittleEndian.Uint32(payload[0x06:0x0A])); got != 1234 {
		t.Fatalf("offset 0x06 X = %d, want 1234", got)
	}
	if got := int32(binary.LittleEndian.Uint32(payload[0x0A:0x0E])); got != 5678 {
		t.Fatalf("offset 0x0A Y = %d, want 5678", got)
	}
	if got := payload[0x0E]; got != 45 {
		t.Fatalf("offset 0x0E Dir = %d, want 45", got)
	}
	if got := string(bytes.TrimRight(payload[0x0F:0x1F], "\x00")); got != "Slimey" {
		t.Fatalf("offset 0x0F sPetName = %q, want \"Slimey\"", got)
	}
	if got := string(bytes.TrimRight(payload[0x1F:0x3F], "\x00")); got != "Idle" {
		t.Fatalf("offset 0x1F sAnimationIndex = %q, want \"Idle\"", got)
	}

	// Verificar lote PROTO_NC_BRIEFINFO_PET_CMD (1 + N*63)
	batch := protocol.NewPacketWriter(protocol.PROTO_NC_BRIEFINFO_PET_CMD)
	batch.WriteByte(2)
	WriteRegenPet(batch, pet)
	pet2 := &ZonePet{Handle: 60002, PupID: 2, X: 2000, Y: 3000, Dir: 90, Name: "Honey"}
	WriteRegenPet(batch, pet2)
	bp := batch.Data()[2:]
	if len(bp) != 1+2*RegenPetWireSize {
		t.Fatalf("expected PROTO_NC_BRIEFINFO_PET_CMD payload = %dB, got %dB", 1+2*RegenPetWireSize, len(bp))
	}
	if bp[0] != 2 {
		t.Fatalf("expected count=2, got %d", bp[0])
	}
	if got := binary.LittleEndian.Uint16(bp[1+RegenPetWireSize : 1+RegenPetWireSize+2]); got != 60002 {
		t.Fatalf("second entry handle = %d, want 60002", got)
	}
}

func TestP2_ZonePetVisibilityAndCleanupOnLeave(t *testing.T) {
	h, ds, repo, zMap, _ := setupFase14Handler(t)

	pA, connA := newTestClientAndPlayer(t, repo, ds, zMap, h, 2101, "MasterA", 10, 1000, 1000)
	connA.clear()

	petNo, err := repo.CreatePet(pA.Char.ID, "SlimeA", 75, 5)
	if err != nil {
		t.Fatalf("CreatePet failed: %v", err)
	}

	pet := &ZonePet{
		Handle:       zMap.AllocPetHandle(),
		MasterHandle: pA.MapObjectID,
		MasterCharID: pA.Char.ID,
		PetRegNum:    uint32(petNo),
		PupID:        1,
		PupIDX:       "P_Slime",
		Name:         "SlimeA",
		X:            1020,
		Y:            1020,
		Dir:          0,
		Mind:         82,
		Stress:       3,
	}
	pA.Pet = pet
	zMap.RegisterPet(pet)
	zMap.BroadcastPetSpawn(pet)

	// Jugador A recibe 0x1C1C (63B)
	spawnsA := connA.findByOpcode(protocol.PROTO_NC_BRIEFINFO_REGENPET_CMD)
	if len(spawnsA) != 1 || len(spawnsA[0].Payload) != RegenPetWireSize {
		t.Fatalf("expected 1 PROTO_NC_BRIEFINFO_REGENPET_CMD (63B) for A, got %d", len(spawnsA))
	}

	// Jugador B entra al mapa -> recibe 0x1C1D (1 + 63 = 64B) con la pet de A
	_, connB := newTestClientAndPlayer(t, repo, ds, zMap, h, 2102, "ObserverB", 10, 1050, 1050)

	petBatchesB := connB.findByOpcode(protocol.PROTO_NC_BRIEFINFO_PET_CMD)
	if len(petBatchesB) != 1 || len(petBatchesB[0].Payload) != 1+RegenPetWireSize {
		t.Fatalf("expected 1 PROTO_NC_BRIEFINFO_PET_CMD (64B) for B, got %d", len(petBatchesB))
	}
	if petBatchesB[0].Payload[0] != 1 {
		t.Fatalf("expected pet batch count=1, got %d", petBatchesB[0].Payload[0])
	}
	if gotH := binary.LittleEndian.Uint16(petBatchesB[0].Payload[1:3]); gotH != pet.Handle {
		t.Fatalf("expected pet handle %d in 0x1C1D, got %d", pet.Handle, gotH)
	}

	// Jugador A abandona el mapa -> B recibe BRIEFINFODELETE para la pet y tendencia queda persistida
	connB.clear()
	zMap.RemovePlayer(pA)

	if zMap.GetPetByHandle(pet.Handle) != nil {
		t.Fatalf("expected pet to be unregistered from ZoneMap after RemovePlayer")
	}
	delsB := connB.findByOpcode(protocol.PROTO_NC_BRIEFINFO_BRIEFINFODELETE_CMD)
	foundPetDel := false
	for _, d := range delsB {
		if len(d.Payload) >= 2 && binary.LittleEndian.Uint16(d.Payload[0:2]) == pet.Handle {
			foundPetDel = true
		}
	}
	if !foundPetDel {
		t.Fatalf("expected BRIEFINFODELETE for pet handle %d sent to B", pet.Handle)
	}

	saved, _ := repo.GetPetInfo(petNo)
	if saved == nil || saved.Mind != 82 || saved.Stress != 3 {
		t.Fatalf("expected persisted tendency (82, 3) on leave, got %+v", saved)
	}
}
