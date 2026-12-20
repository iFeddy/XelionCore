package zone

import (
	"bytes"
	"encoding/binary"
	"testing"
	"time"

	"github.com/iFeddy/XelionCore/pkg/database"
	"github.com/iFeddy/XelionCore/pkg/protocol"
)

func TestP5_MovementAnimationsOwnerCallAndPupFactors(t *testing.T) {
	h, ds, repo, zMap, _ := setupFase14Handler(t)

	pA, connA := newTestClientAndPlayer(t, repo, ds, zMap, h, 5101, "RunnerA", 30, 1000, 1000)
	petInfo, _ := ds.ItemStore.GetItemInfoByName("P_Slime")
	_ = repo.CreateItem(&database.Item{ItemKey: 905001, Owner: pA.Char.ID, ItemID: petInfo.ID, StorageType: 9, Storage: 0, Flags: 1})

	// Invocar y nombrar "SlimeP5"
	h.HandlePacket(pA.Client, buildTestPacket(protocol.PROTO_NC_ITEM_USE_REQ, []byte{0, 9}))
	nameReq := make([]byte, 18)
	binary.LittleEndian.PutUint16(nameReq[0:2], pA.Pet.Handle)
	copy(nameReq[2:18], "SlimeP5")
	h.HandlePacket(pA.Client, buildTestPacket(protocol.PROTO_NC_PET_SET_NAME_REQ, nameReq))

	pet := pA.Pet
	if pet == nil {
		t.Fatalf("expected active pet")
	}

	// 1. Movimiento en tiempo real: StartPetMoveTo -> SOMEONEMOVERUN_CMD -> StepPetMovement -> SOMEONESTOP_CMD
	connA.clear()
	zMap.StartPetMoveTo(pet, 1200, 1025, 1000)
	runs := connA.findByOpcode(protocol.PROTO_NC_ACT_SOMEONEMOVERUN_CMD)
	if len(runs) != 1 || len(runs[0].Payload) != 22 {
		t.Fatalf("expected 1 PROTO_NC_ACT_SOMEONEMOVERUN_CMD (22B), got %d", len(runs))
	}
	if gotH := binary.LittleEndian.Uint16(runs[0].Payload[0:2]); gotH != pet.Handle {
		t.Fatalf("SOMEONEMOVERUN handle=%d, want %d", gotH, pet.Handle)
	}

	// Avanzar suficientes ticks (dt=0.5s * 4 = 2.0s @ 130 u/s = 260u > 175u)
	for i := 0; i < 4; i++ {
		zMap.StepPetMovement(pet, 0.5)
	}
	px, py := pet.GetPosition()
	if px != 1200 || py != 1025 || pet.IsMoving {
		t.Fatalf("expected pet arrived at (1200, 1025) stopped, got (%d,%d) moving=%v", px, py, pet.IsMoving)
	}
	if stops := connA.findByOpcode(protocol.PROTO_NC_ACT_SOMEONESTOP_CMD); len(stops) == 0 || len(stops[0].Payload) != 10 {
		t.Fatalf("expected PROTO_NC_ACT_SOMEONESTOP_CMD (10B) on arrival, got %+v", stops)
	}

	// 2. Animación (0x207C, 6B), Efecto (0x207B, 6B), Sonido (0x207A, 34B) y Burbuja de Chat (0x2079, 39B)
	connA.clear()
	if !zMap.worldBridge.ActByEventCode(uint32(pet.Handle), 800000) {
		t.Fatalf("ActByEventCode Dance (800000) returned false")
	}
	zMap.worldBridge.ObjectEffect(uint32(pet.Handle), 1145)
	zMap.worldBridge.ObjectSoundFile(uint32(pet.Handle), "P_Slime_Angry")
	zMap.worldBridge.ScriptMsg(uint32(pet.Handle), "Pup_001")

	if evts := connA.findByOpcode(protocol.PROTO_NC_ACT_EVENT_CODE_ACTION_CMD); len(evts) != 1 || len(evts[0].Payload) != 6 {
		t.Fatalf("expected 1 PROTO_NC_ACT_EVENT_CODE_ACTION_CMD (6B), got %d", len(evts))
	} else if binary.LittleEndian.Uint32(evts[0].Payload[2:6]) != 800000 {
		t.Fatalf("expected eventCode 800000, got %d", binary.LittleEndian.Uint32(evts[0].Payload[2:6]))
	}
	if effs := connA.findByOpcode(protocol.PROTO_NC_ACT_OBJECT_EFFECT_CMD); len(effs) != 1 || len(effs[0].Payload) != 6 {
		t.Fatalf("expected 1 PROTO_NC_ACT_OBJECT_EFFECT_CMD (6B), got %d", len(effs))
	} else if binary.LittleEndian.Uint32(effs[0].Payload[2:6]) != 1145 {
		t.Fatalf("expected effectID 1145, got %d", binary.LittleEndian.Uint32(effs[0].Payload[2:6]))
	}
	if snds := connA.findByOpcode(protocol.PROTO_NC_ACT_OBJECT_SOUND_CMD); len(snds) != 1 || len(snds[0].Payload) != 34 {
		t.Fatalf("expected 1 PROTO_NC_ACT_OBJECT_SOUND_CMD (34B), got %d", len(snds))
	} else if got := string(bytes.TrimRight(snds[0].Payload[2:34], "\x00")); got != "P_Slime_Angry" {
		t.Fatalf("expected sound P_Slime_Angry, got %q", got)
	}
	if msgs := connA.findByOpcode(protocol.PROTO_NC_ACT_SCRIPT_MSG_CMD); len(msgs) != 1 || len(msgs[0].Payload) != 39 {
		t.Fatalf("expected 1 PROTO_NC_ACT_SCRIPT_MSG_CMD (39B), got %d", len(msgs))
	} else if got := string(bytes.TrimRight(msgs[0].Payload[2:34], "\x00")); got != "Pup_001" {
		t.Fatalf("expected scriptMsg Pup_001, got %q", got)
	}

	// 3. Llamado del dueño por chat normal ("ven SlimeP5!") activa MasterCalling y cPet_IsMasterCalling lo consume
	chatMsg := "ven SlimeP5!"
	chatBuf := append([]byte{0, byte(len(chatMsg))}, []byte(chatMsg)...)
	h.HandlePacket(pA.Client, buildTestPacket(protocol.PROTO_NC_ACT_CHAT_REQ, chatBuf))
	if !zMap.worldBridge.PetIsMasterCalling(uint32(pet.Handle)) {
		t.Fatalf("expected PetIsMasterCalling=true after owner said pet's name in chat")
	}
	if zMap.worldBridge.PetIsMasterCalling(uint32(pet.Handle)) {
		t.Fatalf("expected PetIsMasterCalling to reset to false after consumption")
	}

	// 4. Evolución de PupFactorCondition + clamping estricto [1..100] / [1..10] y persistencia via cPet_SaveTendency
	pet.mu.Lock()
	pet.Mind = 10
	pet.Stress = 5
	pet.MindFrac = 0
	pet.StressFrac = 0
	pet.mu.Unlock()

	zMap.worldBridge.PetChangeMindByCondition(uint32(pet.Handle), "revolution") // mindType=0, cond=2 -> +1000 (+1 Mind)
	zMap.ApplyPetFactorCondition(pet, PupFactorCondStressIncDeath)             // mindType=0, cond=16 -> +2000 (+2 Stress)
	if pet.Mind != 11 || pet.Stress != 7 {
		t.Fatalf("expected Mind=11 Stress=7, got Mind=%d Stress=%d", pet.Mind, pet.Stress)
	}
	if !zMap.worldBridge.PetSaveTendency(uint32(pet.Handle)) {
		t.Fatalf("PetSaveTendency returned false")
	}
	saved, _ := repo.GetPetInfo(int(pet.PetRegNum))
	if saved == nil || saved.Mind != 11 || saved.Stress != 7 {
		t.Fatalf("expected saved tendency (11, 7) in tPetNew, got %+v", saved)
	}

	// Clamping extremo
	for i := 0; i < 20; i++ {
		zMap.ApplyPetFactorCondition(pet, PupFactorCondStressIncDeath)
	}
	if pet.Stress != PupStressMax {
		t.Fatalf("expected Stress clamped at %d, got %d", PupStressMax, pet.Stress)
	}
	_ = time.Now()
}
