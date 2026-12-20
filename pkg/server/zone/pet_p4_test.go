package zone

import (
	"testing"
	"time"

	"github.com/iFeddy/XelionCore/pkg/database"
	"github.com/iFeddy/XelionCore/pkg/protocol"
	glua "github.com/yuin/gopher-lua"
)

func TestP4_RealPetBaseLuaExecutionAndStateTransitions(t *testing.T) {
	h, ds, repo, zMap, _ := setupFase14Handler(t)

	pA, connA := newTestClientAndPlayer(t, repo, ds, zMap, h, 4101, "LuaMaster", 30, 1000, 1000)
	pB, _ := newTestClientAndPlayer(t, repo, ds, zMap, h, 4102, "LuaFriend", 30, 1060, 1060)

	petInfo, ok := ds.ItemStore.GetItemInfoByName("P_Slime")
	if !ok || petInfo == nil {
		t.Fatalf("P_Slime not found")
	}
	_ = repo.CreateItem(&database.Item{ItemKey: 904001, Owner: pA.Char.ID, ItemID: petInfo.ID, StorageType: 9, Storage: 0, Flags: 1})
	_ = repo.CreateItem(&database.Item{ItemKey: 904002, Owner: pB.Char.ID, ItemID: petInfo.ID, StorageType: 9, Storage: 0, Flags: 1})

	// Invocar pet A y completar nombrado para activar AIActive=true
	h.HandlePacket(pA.Client, buildTestPacket(protocol.PROTO_NC_ITEM_USE_REQ, []byte{0, 9}))
	if pA.Pet == nil {
		t.Fatalf("expected pA.Pet summoned")
	}
	nameReq := make([]byte, 18)
	nameReq[0] = byte(pA.Pet.Handle)
	nameReq[1] = byte(pA.Pet.Handle >> 8)
	copy(nameReq[2:18], "SlimeLua")
	h.HandlePacket(pA.Client, buildTestPacket(protocol.PROTO_NC_PET_SET_NAME_REQ, nameReq))

	// Invocar pet B cerca para verificar cNearObjectList(..., ObjectType.Pet=12)
	h.HandlePacket(pB.Client, buildTestPacket(protocol.PROTO_NC_ITEM_USE_REQ, []byte{0, 9}))
	if pB.Pet == nil {
		t.Fatalf("expected pB.Pet summoned")
	}
	nameReqB := make([]byte, 18)
	nameReqB[0] = byte(pB.Pet.Handle)
	nameReqB[1] = byte(pB.Pet.Handle >> 8)
	copy(nameReqB[2:18], "SlimeTwo")
	h.HandlePacket(pB.Client, buildTestPacket(protocol.PROTO_NC_PET_SET_NAME_REQ, nameReqB))

	// 1. Cargar motor Lua real (data/LuaScript/PetSystem/PetBase.lua)
	eng, err := zMap.EnsurePetLuaEngine()
	if err != nil || eng == nil {
		t.Fatalf("EnsurePetLuaEngine failed: %v", err)
	}

	// Verificar NearObjectList(ObjectType.Pet == 12)
	near := zMap.worldBridge.NearObjectList(uint32(pA.Pet.Handle), 500, 12)
	if len(near) != 1 || near[0] != uint32(pB.Pet.Handle) {
		t.Fatalf("expected NearObjectList(Pet) to find pB.Pet (%d), got %v", pB.Pet.Handle, near)
	}

	// Reducir timer de PMM_FAR en el test para no esperar 30s reales
	eng.SetGlobal("PetSystem_nSecWaitMissingAtFar", glua.LNumber(0))

	// 2. Primer tick: PetBaseInit
	zMap.TickPetAI(pA.Pet)
	if !pA.Pet.AIActive {
		t.Fatalf("expected PetBaseInit to succeed and keep AIActive=true")
	}

	// 3. PMM_AWAY: mover dueño a ~375 unidades (entre AwayStart=300 y FarStart=500) -> SOMEONEMOVERUN_CMD
	time.Sleep(220 * time.Millisecond)
	connA.clear()
	pA.Char.XPos = 1400
	pA.Char.YPos = 1000
	zMap.TickPetAI(pA.Pet)
	if runs := connA.findByOpcode(protocol.PROTO_NC_ACT_SOMEONEMOVERUN_CMD); len(runs) == 0 {
		t.Fatalf("expected PROTO_NC_ACT_SOMEONEMOVERUN_CMD when master moves away (PMM_AWAY)")
	}

	// 4. PMM_CALL: activar MasterCalling -> mascota entra en PMM_CALL y corre/mira al dueño
	time.Sleep(220 * time.Millisecond)
	connA.clear()
	pA.Char.XPos = 1040
	pA.Char.YPos = 1040
	pA.Pet.mu.Lock()
	pA.Pet.MasterCalling = true
	pA.Pet.mu.Unlock()
	zMap.TickPetAI(pA.Pet)
	if !pA.Pet.AIActive {
		t.Fatalf("expected AIActive=true after PMM_CALL")
	}

	// 5. PMM_DIE: dueño entra en modo "corpse" -> la mascota reacciona sin fallar
	time.Sleep(220 * time.Millisecond)
	pA.State = 3 // corpse
	zMap.TickPetAI(pA.Pet)
	if !pA.Pet.AIActive {
		t.Fatalf("expected AIActive=true during PMM_DIE")
	}
	pA.State = 1 // normal

	// 6. PMM_FAR: mover dueño a >500 unidades -> tras PetSystem_nSecWaitMissingAtFar llama cPet_Unsummon(nMasterHandle)
	time.Sleep(220 * time.Millisecond)
	pA.Char.XPos = 5000
	pA.Char.YPos = 5000
	zMap.TickPetAI(pA.Pet)
	time.Sleep(220 * time.Millisecond)
	zMap.TickPetAI(pA.Pet)
	if pA.Pet != nil {
		t.Fatalf("expected PetBaseRoutineFunc PMM_FAR to auto-unsummon pet via cPet_Unsummon(nMasterHandle)")
	}
}
