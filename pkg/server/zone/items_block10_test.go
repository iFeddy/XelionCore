package zone

import (
	"testing"

	"github.com/iFeddy/XelionCore/pkg/database"
	"github.com/iFeddy/XelionCore/pkg/network"
	"github.com/iFeddy/XelionCore/pkg/protocol"
)

func TestBlock10_MoverAOIHungryDrainMultiSeatAndMinimonSHN(t *testing.T) {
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

	// 1. Invocar Mover moderno (M_Sidecar01_2, MaxCharSlot=2)
	mvInfo, ok := h.itemStore.GetItemInfoByName("M_Sidecar01_2")
	if !ok || mvInfo == nil {
		t.Fatalf("M_Sidecar01_2 not found")
	}
	mvIt, _ := h.addItemToInventory(player, mvInfo.ID, 1, nil)
	req := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_USE_REQ)
	req.WriteByte(byte(mvIt.Storage))
	req.WriteByte(9)
	h.handleItemUse(player.Client, protocol.NewPacket(req.Data()))

	if player.MoverHandle == 0 || player.State != 6 {
		t.Fatalf("expected mounted modern mover, got State=%d Handle=%d", player.State, player.MoverHandle)
	}

	// 2. Nuevo jugador entra al mapa -> debe recibir PROTO_NC_BRIEFINFO_MOVER_CMD (0x1C1B, 1 + 139 = 140B)
	conn2 := &captureConn{}
	cli2, _ := network.NewClient(conn2, nil)
	p2 := &ZonePlayer{
		Client: cli2,
		Char:   &database.Character{ID: 9999, Name: "Arriver", XPos: 0, YPos: 0},
	}
	zMap.AddPlayer(p2)
	mvPkts := conn2.findByOpcode(protocol.PROTO_NC_BRIEFINFO_MOVER_CMD)
	if len(mvPkts) == 0 || len(mvPkts[0].Payload) != 140 {
		t.Errorf("expected PROTO_NC_BRIEFINFO_MOVER_CMD (140B) on AddPlayer, got %d pkts", len(mvPkts))
	}

	// 3. Multi-plaza: asignar pasajero p2 en slot 1 y sincronizar posición al moverse el conductor
	mv := zMap.GetMover(player.MoverHandle)
	mv.SlotHandle[1] = p2.MapObjectID
	h.syncMoverPosition(player, 1234, 5678)
	if mv.X != 1234 || mv.Y != 5678 || p2.Char.XPos != 1234 || p2.Char.YPos != 5678 {
		t.Errorf("syncMoverPosition failed: mv=(%d,%d) p2=(%d,%d)", mv.X, mv.Y, p2.Char.XPos, p2.Char.YPos)
	}

	// 4. Drenaje de Hungry en GameLoop.Step30s():
	//    - M_Sidecar01_2 tiene ConsumeHG == 0 en MoverHG.shn -> NO debe drenar ni desmontar.
	_ = h.charRepo.SetItemOption(mvIt.ItemKey, iotPetHungry, 100)
	gl := NewMapGameLoop(zMap)
	gl.Step30s()
	optsNoDrain, _ := h.charRepo.GetItemOptions(mvIt.ItemKey)
	if optsNoDrain[iotPetHungry] != 100 || player.State != 6 {
		t.Errorf("M_Sidecar01_2 (ConsumeHG=0) should NOT drain or dismount, got Hungry=%d State=%d", optsNoDrain[iotPetHungry], player.State)
	}

	//    - Buscar un Mover con ConsumeHG > 0 en MoverHG.shn (o simularlo con ItemID sin fila -> consume=1)
	//      y verificar protección de JewelCarrot, emisión de 0xCC0A y auto-desmontaje al llegar a 0.
	mvIt.ItemID = 1 // sin entrada en MoverHG -> consume=1
	_ = h.charRepo.SetItemOption(mvIt.ItemKey, iotPetHungry, 2)
	player.ChargedBonuses.MoverNoHungryDrain = true
	gl.Step30s()
	optsProtected, _ := h.charRepo.GetItemOptions(mvIt.ItemKey)
	if optsProtected[iotPetHungry] != 2 {
		t.Errorf("JewelCarrot (MoverNoHungryDrain) should prevent hungry drain, got %d", optsProtected[iotPetHungry])
	}

	player.ChargedBonuses.MoverNoHungryDrain = false
	clearCapture(conn)
	gl.Step30s()
	optsDrained, _ := h.charRepo.GetItemOptions(mvIt.ItemKey)
	if optsDrained[iotPetHungry] != 1 {
		t.Errorf("expected Hungry drained to 1, got %d", optsDrained[iotPetHungry])
	}
	if pkts := conn.findByOpcode(protocol.PROTO_NC_MOVER_HUNGRY_CMD); len(pkts) == 0 {
		t.Errorf("expected PROTO_NC_MOVER_HUNGRY_CMD (0xCC0A) on modern mover drain")
	}

	// Segundo drain llega a 0 -> auto-desmonta
	gl.Step30s()
	if player.State != 1 || player.MoverHandle != 0 {
		t.Errorf("expected auto-dismount when Hungry hits 0, got State=%d Handle=%d", player.State, player.MoverHandle)
	}

	// 5. Validación oficial contra MinimonAutoUseItem.shn
	if h.isAllowedMinimonAutoUseItem("ShortSword") {
		t.Errorf("ShortSword should NOT be allowed by MinimonAutoUseItem.shn")
	}
	if tbl := h.getSHN("MinimonAutoUseItem"); tbl != nil && len(tbl.Rows) > 0 {
		firstAllowed := tbl.Rows[0].GetString("ItemIDX")
		if !h.isAllowedMinimonAutoUseItem(firstAllowed) {
			t.Errorf("expected %q from MinimonAutoUseItem.shn to be allowed", firstAllowed)
		}
	}
}
