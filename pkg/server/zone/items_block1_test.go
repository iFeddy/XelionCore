package zone

import (
	"encoding/binary"
	"testing"
	"time"

	"github.com/iFeddy/XelionCore/pkg/database"
	"github.com/iFeddy/XelionCore/pkg/network"
	"github.com/iFeddy/XelionCore/pkg/protocol"
)

func setupItemBlockTestEnv(t *testing.T) (*Handler, *ZoneMap, *ZonePlayer, *captureConn) {
	t.Helper()
	h, zMap, player, _ := setupFase12TestEnvironment(t)
	h.itemStore = loadOfficialItemStore(t)
	conn := &captureConn{}
	client, _ := network.NewClient(conn, nil)
	h.mu.Lock()
	delete(h.players, player.Client)
	player.Client = client
	h.players[client] = player
	h.mu.Unlock()
	return h, zMap, player, conn
}

func clearCapture(c *captureConn) {
	c.mu.Lock()
	c.packets = nil
	c.mu.Unlock()
}

func lastErrU16(t *testing.T, c *captureConn, op uint16) uint16 {
	t.Helper()
	pkts := c.findByOpcode(op)
	if len(pkts) == 0 {
		t.Fatalf("expected opcode 0x%04X, got none", op)
	}
	p := pkts[len(pkts)-1]
	if len(p.Payload) < 2 {
		t.Fatalf("opcode 0x%04X payload too short: %d", op, len(p.Payload))
	}
	return binary.LittleEndian.Uint16(p.Payload[:2])
}

func TestBlock1_ArrangeGradeAndDemandLvDesc(t *testing.T) {
	store := loadOfficialItemStore(t)

	// Verificar tabla oficial sp_ArrangeInven_nClassifyGrade (0x00560DF0)
	want := []uint8{7, 6, 5, 3, 0, 4, 2, 1}
	for g, w := range want {
		if got := classifyArrangeGrade(uint32(g)); got != w {
			t.Fatalf("classifyArrangeGrade(%d) = %d, want %d", g, got, w)
		}
	}

	var lowItem, highItem uint16
	found := false
	for idA := uint16(0); idA < 5000 && !found; idA++ {
		a, okA := store.GetItemInfo(idA)
		if !okA || a == nil || a.SortOrder < 0 {
			continue
		}
		for idB := idA + 1; idB < 5000; idB++ {
			b, okB := store.GetItemInfo(idB)
			if !okB || b == nil {
				continue
			}
			if a.SortOrder == b.SortOrder && a.Grade == b.Grade && a.DemandLv != b.DemandLv {
				if a.DemandLv < b.DemandLv {
					lowItem, highItem = idA, idB
				} else {
					lowItem, highItem = idB, idA
				}
				found = true
				break
			}
		}
	}
	if !found {
		t.Skip("no pair with same SortOrder & Grade and different DemandLv found")
	}

	items := []*database.Item{
		{ItemKey: 1, ItemID: lowItem, Storage: 0},
		{ItemKey: 2, ItemID: highItem, Storage: 1},
	}
	sortInventoryItems(items, store)
	if items[0].ItemID != highItem {
		t.Fatalf("expected higher DemandLv item (%d) first per ~uint16(DemandLv), got %d", highItem, items[0].ItemID)
	}
}

func TestBlock1_EquipRingUnequipRelocSplitDropPickArrange(t *testing.T) {
	h, zMap, player, conn := setupItemBlockTestEnv(t)

	// 1. Equip: celda vacía -> 0x0284 (0x0052BADF)
	eqEmpty := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_EQUIP_REQ)
	eqEmpty.WriteByte(5)
	h.handleItemEquip(player.Client, protocol.NewPacket(eqEmpty.Data()))
	if code := lastErrU16(t, conn, protocol.PROTO_NC_ITEM_EQUIP_ACK); code != 0x0284 {
		t.Fatalf("empty equip slot err = 0x%04X, want 0x0284", code)
	}
	clearCapture(conn)

	// 2. Equip: ítem no equipable (Equip == 0) -> 0x0283 (NO fallback a weapon)
	var nonEquipID uint16
	for id := uint16(1); id < 20000; id++ {
		if info, ok := h.itemStore.GetItemInfo(id); ok && info != nil && info.Equip == 0 && info.MaxLot > 1 && !h.getBelongRule(id).NoDrop {
			nonEquipID = id
			break
		}
	}
	if nonEquipID == 0 {
		t.Fatal("could not find non-equippable stackable item in ItemInfo.shn")
	}
	potion := &database.Item{StorageType: 9, Owner: player.Char.ID, Storage: 0, ItemID: nonEquipID, Flags: 5}
	_ = h.charRepo.CreateItem(potion)
	eqNon := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_EQUIP_REQ)
	eqNon.WriteByte(0)
	h.handleItemEquip(player.Client, protocol.NewPacket(eqNon.Data()))
	if code := lastErrU16(t, conn, protocol.PROTO_NC_ITEM_EQUIP_ACK); code != 0x0283 {
		t.Fatalf("non-equippable err = 0x%04X, want 0x0283", code)
	}
	clearCapture(conn)

	// 3. Equip: opción 0x0D reduce DemandLv (0x0052BB6B)
	player.Char.Job = byte(protocol.Job_Fighter)
	player.Char.Level = 1
	boots := &database.Item{StorageType: 9, Owner: player.Char.ID, Storage: 1, ItemID: 0, Flags: 1}
	_ = h.charRepo.CreateItem(boots)
	if h.canEquipItem(player, boots) {
		t.Fatal("expected level 1 Fighter to fail DemandLv=2 without 0x0D option")
	}
	_ = h.charRepo.SetItemOption(boots.ItemKey, 0x0D, 1)
	if !h.canEquipItem(player, boots) {
		t.Fatal("expected level 1 Fighter to pass DemandLv=2 with 0x0D=1 option")
	}

	// 4. RingEquip: rechazar ítem que no sea anillo con 0x0283 (0x0052C8A2)
	ringReq := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_RINGEQUIP_REQ)
	ringReq.WriteByte(1)
	ringReq.WriteByte(0x0F)
	h.handleItemRingEquip(player.Client, protocol.NewPacket(ringReq.Data()))
	if code := lastErrU16(t, conn, protocol.PROTO_NC_ITEM_EQUIP_ACK); code != 0x0283 {
		t.Fatalf("non-ring in RingEquip err = 0x%04X, want 0x0283", code)
	}
	clearCapture(conn)

	// 5. Unequip: slot vacío -> 0x02C4 (0x0053ABEE)
	uneqEmpty := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_UNEQUIP_REQ)
	uneqEmpty.WriteByte(Slot_Boots)
	uneqEmpty.WriteByte(2)
	h.handleItemUnequip(player.Client, protocol.NewPacket(uneqEmpty.Data()))
	if code := lastErrU16(t, conn, protocol.PROTO_NC_ITEM_UNEQUIP_ACK); code != 0x02C4 {
		t.Fatalf("empty unequip err = 0x%04X, want 0x02C4", code)
	}
	clearCapture(conn)

	// 6. Reloc: Box 8 prohibido -> 0x0243; origen vacío -> 0x0245; TO Box 4 -> 0x0246
	relocBox8 := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_RELOC_REQ)
	relocBox8.WriteUint16((uint16(9) << 10) | 0)
	relocBox8.WriteUint16((uint16(8) << 10) | 12)
	h.handleItemReloc(player.Client, protocol.NewPacket(relocBox8.Data()))
	if code := lastErrU16(t, conn, protocol.PROTO_NC_ITEM_RELOC_ACK); code != 0x0243 {
		t.Fatalf("reloc to Box 8 err = 0x%04X, want 0x0243", code)
	}
	clearCapture(conn)

	relocEmpty := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_RELOC_REQ)
	relocEmpty.WriteUint16((uint16(9) << 10) | 50)
	relocEmpty.WriteUint16((uint16(9) << 10) | 51)
	h.handleItemReloc(player.Client, protocol.NewPacket(relocEmpty.Data()))
	if code := lastErrU16(t, conn, protocol.PROTO_NC_ITEM_RELOC_ACK); code != 0x0245 {
		t.Fatalf("reloc empty src err = 0x%04X, want 0x0245", code)
	}
	clearCapture(conn)

	// 7. Split: invalid box -> 0x0444
	splitBadBox := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_SPLIT_REQ)
	splitBadBox.WriteUint16((uint16(8) << 10) | 0)
	splitBadBox.WriteUint16((uint16(9) << 10) | 10)
	splitBadBox.WriteUint32(1)
	h.handleItemSplit(player.Client, protocol.NewPacket(splitBadBox.Data()))
	if code := lastErrU16(t, conn, protocol.PROTO_NC_ITEM_SPLIT_ACK); code != 0x0444 {
		t.Fatalf("split invalid box err = 0x%04X, want 0x0444", code)
	}
	clearCapture(conn)

	// 8. Drop: partial drop rechazado con 0x0303 (0x0052A288)
	dropPartial := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_DROP_REQ)
	dropPartial.WriteUint16((uint16(9) << 10) | 0)
	dropPartial.WriteUint32(2)
	dropPartial.WriteInt32(0)
	dropPartial.WriteInt32(0)
	h.handleItemDrop(player.Client, protocol.NewPacket(dropPartial.Data()))
	if code := lastErrU16(t, conn, protocol.PROTO_NC_ITEM_DROP_ACK); code != 0x0303 {
		t.Fatalf("partial drop err = 0x%04X, want 0x0303", code)
	}
	clearCapture(conn)

	// 9. Pick: auto-merge en stack existente + broadcast PROTO_NC_ITEM_SOMEONEPICK_CMD (0x3014)
	di := zMap.SpawnDroppedItem(nonEquipID, 3, 3, int32(player.Char.XPos), int32(player.Char.YPos), 0, player.Char.ID)
	pickReq := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_PICK_REQ)
	pickReq.WriteUint16(di.Handle)
	h.handleItemPick(player.Client, protocol.NewPacket(pickReq.Data()))
	if len(conn.findByOpcode(protocol.PROTO_NC_ITEM_SOMEONEPICK_CMD)) == 0 {
		t.Fatal("expected PROTO_NC_ITEM_SOMEONEPICK_CMD (0x3014) on pickup")
	}
	if potion.Flags != 8 {
		t.Fatalf("expected picked stack to merge into existing slot (5+3=8), got %d", potion.Flags)
	}
	clearCapture(conn)

	// 10. Auto-Arrange: Booth -> 0x30AB, éxito -> 0x30A8 (y cooldown inmediato -> 0x30A9)
	player.ActiveBooth = &PlayerBooth{}
	h.handleAutoArrangeInven(player.Client, protocol.NewPacket(protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_AUTO_ARRANGE_INVEN_REQ).Data()))
	if code := lastErrU16(t, conn, protocol.PROTO_NC_ITEM_AUTO_ARRANGE_INVEN_ACK); code != 0x30AB {
		t.Fatalf("auto-arrange in booth err = 0x%04X, want 0x30AB", code)
	}
	player.ActiveBooth = nil
	clearCapture(conn)

	player.LastArrangeAt = time.Time{}
	h.handleAutoArrangeInven(player.Client, protocol.NewPacket(protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_AUTO_ARRANGE_INVEN_REQ).Data()))
	if code := lastErrU16(t, conn, protocol.PROTO_NC_ITEM_AUTO_ARRANGE_INVEN_ACK); code != 0x30A8 {
		t.Fatalf("auto-arrange ok err = 0x%04X, want 0x30A8", code)
	}
	clearCapture(conn)

	h.handleAutoArrangeInven(player.Client, protocol.NewPacket(protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_AUTO_ARRANGE_INVEN_REQ).Data()))
	if code := lastErrU16(t, conn, protocol.PROTO_NC_ITEM_AUTO_ARRANGE_INVEN_ACK); code != 0x30A9 {
		t.Fatalf("auto-arrange cooldown err = 0x%04X, want 0x30A9", code)
	}
}
