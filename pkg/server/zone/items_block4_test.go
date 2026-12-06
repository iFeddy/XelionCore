package zone

import (
	"encoding/binary"
	"testing"
	"time"

	"github.com/iFeddy/XelionCore/pkg/database"
	"github.com/iFeddy/XelionCore/pkg/protocol"
)

func TestBlock4_UseAbortEndureUtilitiesClassChangeMapLinkReviveDice(t *testing.T) {
	h, _, player, conn := setupItemBlockTestEnv(t)
	ds, err := LoadAllData("../../../data")
	if err != nil {
		t.Fatalf("LoadAllData: %v", err)
	}
	h.dataStore = ds
	h.fieldStore = ds.FieldStore

	// 1. ITEM_USE: invenType == 0 rechazado con 0x0702 (sin coerción 0->9); celda vacía -> 0x0703
	useBadBox := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_USE_REQ)
	useBadBox.WriteByte(0)
	useBadBox.WriteByte(0) // invalid invenType
	h.handleItemUse(player.Client, protocol.NewPacket(useBadBox.Data()))
	if code := lastErrU16(t, conn, protocol.PROTO_NC_ITEM_USE_ACK); code != 0x0702 {
		t.Fatalf("use invenType=0 err = 0x%04X, want 0x0702", code)
	}
	clearCapture(conn)

	useEmpty := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_USE_REQ)
	useEmpty.WriteByte(5)
	useEmpty.WriteByte(9)
	h.handleItemUse(player.Client, protocol.NewPacket(useEmpty.Data()))
	if code := lastErrU16(t, conn, protocol.PROTO_NC_ITEM_USE_ACK); code != 0x0703 {
		t.Fatalf("use empty cell err = 0x%04X, want 0x0703", code)
	}
	clearCapture(conn)

	// 1b. ITEM_USE Box 8 (Equip): NO consume el ítem equipado (0x005415D0)
	eqBoot := &database.Item{StorageType: 8, Owner: player.Char.ID, Storage: int16(Slot_Boots), ItemID: 0, Flags: 1}
	_ = h.charRepo.CreateItem(eqBoot)
	player.Char.Level = 10
	useEquip := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_USE_REQ)
	useEquip.WriteByte(Slot_Boots)
	useEquip.WriteByte(8)
	h.handleItemUse(player.Client, protocol.NewPacket(useEquip.Data()))
	if code := lastErrU16(t, conn, protocol.PROTO_NC_ITEM_USE_ACK); code != 0x0700 {
		t.Fatalf("use equipped item err = 0x%04X, want 0x0700", code)
	}
	if h.findItemAt(player.Char.ID, 8, int16(Slot_Boots)) == nil {
		t.Fatal("equipped item in Box 8 must NOT be consumed by sp_NC_ITEM_USE_REQ")
	}
	clearCapture(conn)

	// 2. USEABORT_CMD limpia ItemUseEndAt (NO ActiveProduce)
	player.ItemUseEndAt = time.Now().Add(5 * time.Second)
	player.ActiveProduce = &ProduceSession{}
	h.handleItemUseAbortCmd(player.Client, protocol.NewPacket(protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_USEABORT_CMD).Data()))
	if !player.ItemUseEndAt.IsZero() {
		t.Fatal("expected ItemUseEndAt to be cleared by USEABORT_CMD")
	}
	if player.ActiveProduce == nil {
		t.Fatal("USEABORT_CMD must NOT clear ActiveProduce")
	}

	// 3. CLASS_CHANGE: clase no 3.er job -> 0x3682; con equipo en Box 8 -> 0x3685; con ClassChange + Box 8 vacío -> 4<->5 y sin 0x3060
	ccID, hasCC := h.getSpecialItemID("ClassChange")
	if !hasCC {
		t.Fatal("missing ClassChange in ItemInfo.shn")
	}
	ccItem := &database.Item{StorageType: 9, Owner: player.Char.ID, Storage: 0, ItemID: ccID, Flags: 2}
	_ = h.charRepo.CreateItem(ccItem)

	player.Char.Job = 1 // Fighter (no 3.er job)
	ccReq := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_CLASS_CHANGE_REQ)
	ccReq.WriteByte(0)
	h.handleClassChangeReq(player.Client, protocol.NewPacket(ccReq.Data()))
	if code := lastErrU16(t, conn, protocol.PROTO_NC_ITEM_CLASS_CHANGE_ACK); code != 0x3682 {
		t.Fatalf("class change non-3rd-job err = 0x%04X, want 0x3682", code)
	}
	clearCapture(conn)

	player.Char.Job = 4 // Gladiator (tiene eqBoot en Box 8)
	h.handleClassChangeReq(player.Client, protocol.NewPacket(ccReq.Data()))
	if code := lastErrU16(t, conn, protocol.PROTO_NC_ITEM_CLASS_CHANGE_ACK); code != 0x3685 {
		t.Fatalf("class change with equipped item err = 0x%04X, want 0x3685", code)
	}
	clearCapture(conn)

	_ = h.charRepo.DeleteItem(eqBoot.ItemKey)
	h.handleClassChangeReq(player.Client, protocol.NewPacket(ccReq.Data()))
	if code := lastErrU16(t, conn, protocol.PROTO_NC_ITEM_CLASS_CHANGE_ACK); code != 0x3680 {
		t.Fatalf("class change valid err = 0x%04X, want 0x3680", code)
	}
	if player.Char.Job != 5 { // Gladiator (4) -> Knight (5)
		t.Fatalf("expected sibling 3rd job 5 (Knight), got %d", player.Char.Job)
	}
	if len(conn.findByOpcode(protocol.PROTO_NC_ITEM_OPENCLASSCHANGEMENU_CMD)) != 0 {
		t.Fatal("CLASS_CHANGE must NOT emit 0x3060")
	}
	clearCapture(conn)

	// 4. MAPLINK_SCROLL: sin WorldLink -> 0x3749; con WorldLink -> consume scroll y envía 0x3748 con lvFrom=0, lvTo=0
	wlID, hasWL := h.getSpecialItemID("WorldLink")
	if !hasWL {
		t.Fatal("missing WorldLink in ItemInfo.shn")
	}
	mlReq := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_MAPLINK_SCROLL_REQ)
	mlReq.WriteUint32(1) // Eld (distinto de Rou serial 0)
	h.handleMapLinkScrollReq(player.Client, protocol.NewPacket(mlReq.Data()))
	if code := lastErrU16(t, conn, protocol.PROTO_NC_ITEM_MAPLINK_SCROLL_ACK); code != 0x3749 {
		t.Fatalf("maplink without WorldLink err = 0x%04X, want 0x3749", code)
	}
	clearCapture(conn)

	wlItem := &database.Item{StorageType: 9, Owner: player.Char.ID, Storage: 1, ItemID: wlID, Flags: 2}
	_ = h.charRepo.CreateItem(wlItem)
	player.Char.Level = 100
	h.handleMapLinkScrollReq(player.Client, protocol.NewPacket(mlReq.Data()))
	if pkts := conn.findByOpcode(protocol.PROTO_NC_ITEM_MAPLINK_SCROLL_ACK); len(pkts) == 0 {
		t.Fatal("expected PROTO_NC_ITEM_MAPLINK_SCROLL_ACK")
	} else {
		code := binary.LittleEndian.Uint16(pkts[0].Payload[0:2])
		if code != 0x3748 || pkts[0].Payload[2] != 0 || pkts[0].Payload[3] != 0 {
			t.Fatalf("maplink ok expected 0x3748 (0, 0), got 0x%04X (%d, %d)", code, pkts[0].Payload[2], pkts[0].Payload[3])
		}
	}
	if wlItem.Flags != 1 {
		t.Fatalf("expected WorldLink scroll to be consumed (2->1), got %d", wlItem.Flags)
	}
	if player.CurrentMap == nil || player.CurrentMap.MapID != "RouCos01" {
		t.Fatalf("expected player warped to RouCos01, got %v", player.CurrentMap)
	}
	player.CurrentMap.AddPlayer(player)
	clearCapture(conn)

	// 5. REVIVEITEMUSE_CMD: sin LifeDust -> 0x482B con 0x071E; con LifeDust -> 0x481E + 0x481F + AbState 0x123
	ldID, hasLD := h.getSpecialItemID("LifeDust")
	if !hasLD {
		t.Fatal("missing LifeDust in ItemInfo.shn")
	}
	player.State = 3
	player.MaxHP = 500
	player.MaxSP = 200
	player.Char.CurHP = 0
	h.handleItemReviveItemUseCmd(player.Client, protocol.NewPacket(protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_REVIVEITEMUSE_CMD).Data()))
	if code := lastErrU16(t, conn, protocol.PROTO_NC_SKILL_REPLYREVIVEFAIL_CMD); code != 0x071E {
		t.Fatalf("revive without LifeDust err = 0x%04X on 0x482B, want 0x071E", code)
	}
	clearCapture(conn)

	ldItem := &database.Item{StorageType: 9, Owner: player.Char.ID, Storage: 2, ItemID: ldID, Flags: 1}
	_ = h.charRepo.CreateItem(ldItem)
	h.handleItemReviveItemUseCmd(player.Client, protocol.NewPacket(protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_REVIVEITEMUSE_CMD).Data()))
	if len(conn.findByOpcode(protocol.PROTO_NC_SKILL_REVIVE_CMD)) == 0 {
		t.Fatal("expected PROTO_NC_SKILL_REVIVE_CMD (0x481E)")
	}
	if len(conn.findByOpcode(protocol.PROTO_NC_SKILL_SOMEONEREVIVE_CMD)) == 0 {
		t.Fatal("expected PROTO_NC_SKILL_SOMEONEREVIVE_CMD (0x481F)")
	}
	if !player.HasAbState(0x123) {
		t.Fatal("expected AbState 0x123 applied on revive")
	}
	clearCapture(conn)

	// 6. DICE_GAME_START_REQ: handle inexistente -> 0x2004; drop válido -> 0x303F escribe ItemID (no handle)
	diceMiss := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_DICE_GAME_START_REQ)
	diceMiss.WriteUint16(9999)
	diceMiss.WriteByte(1)
	h.handleDiceGameStartReq(player.Client, protocol.NewPacket(diceMiss.Data()))
	if code := lastErrU16(t, conn, protocol.PROTO_NC_ITEM_DICE_GAME_START_ACK); code != 0x2004 {
		t.Fatalf("dice missing drop err = 0x%04X, want 0x2004", code)
	}
	clearCapture(conn)

	drop := player.CurrentMap.SpawnDroppedItem(42, 1, 1, 0, 0, 0, player.Char.ID)
	diceOK := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_DICE_GAME_START_REQ)
	diceOK.WriteUint16(drop.Handle)
	diceOK.WriteByte(1)
	h.handleDiceGameStartReq(player.Client, protocol.NewPacket(diceOK.Data()))
	resPkts := conn.findByOpcode(protocol.PROTO_NC_ITEM_DICE_GAME_RESULT_CMD)
	if len(resPkts) == 0 {
		t.Fatal("expected PROTO_NC_ITEM_DICE_GAME_RESULT_CMD (0x303F)")
	}
	gotItemID := binary.LittleEndian.Uint16(resPkts[0].Payload[26:28])
	if gotItemID != 42 {
		t.Fatalf("dice result ItemID = %d, want 42 (not handle %d)", gotItemID, drop.Handle)
	}
}
