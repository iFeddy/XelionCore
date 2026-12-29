package zone

import (
	"testing"
	"time"

	"github.com/iFeddy/XelionCore/pkg/database"
	"github.com/iFeddy/XelionCore/pkg/protocol"
)

func TestBlock9_ChargedEffectGameplayBonusesAndCastingBar(t *testing.T) {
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
	player.MaxHP = 1000
	player.EquipMinWC = 100
	player.EquipMaxWC = 200
	player.EquipAC = 100

	h.syncPlayerEquipsAndStats(player)
	baseMaxWC := player.EffectiveMaxWC()

	// 1. Usar APower1 (enum=10, EffectValue=1200 -> +20% ATK) y verificar aumento real en EffectiveMaxWC()
	if info, ok := h.itemStore.GetItemInfoByName("APower1"); ok && info != nil {
		it := &database.Item{StorageType: 9, Owner: player.Char.ID, Storage: 0, ItemID: info.ID, Flags: 1}
		_ = h.charRepo.CreateItem(it)
		req := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_USE_REQ)
		req.WriteByte(0)
		req.WriteByte(9)
		h.handleItemUse(player.Client, protocol.NewPacket(req.Data()))

		if player.ChargedBonuses.AtkRatePermille <= 0 {
			t.Fatalf("expected ChargedBonuses.AtkRatePermille > 0 after APower1, got %d", player.ChargedBonuses.AtkRatePermille)
		}
		if boosted := player.EffectiveMaxWC(); boosted <= baseMaxWC {
			t.Errorf("expected EffectiveMaxWC boosted above %d, got %d", baseMaxWC, boosted)
		}
	}

	// 2. Usar AddShopSlot01_2 (enum=4 -> ExtraBoothSlots + PROTO_NC_CHARGED_BOOTHSLOTSIZE_CMD 0x9010)
	if info, ok := h.itemStore.GetItemInfoByName("AddShopSlot01_2"); ok && info != nil {
		it := &database.Item{StorageType: 9, Owner: player.Char.ID, Storage: 1, ItemID: info.ID, Flags: 1}
		_ = h.charRepo.CreateItem(it)
		clearCapture(conn)
		req := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_USE_REQ)
		req.WriteByte(1)
		req.WriteByte(9)
		h.handleItemUse(player.Client, protocol.NewPacket(req.Data()))

		if player.ChargedBonuses.ExtraBoothSlots <= 0 {
			t.Errorf("expected ExtraBoothSlots > 0 after AddShopSlot01_2")
		}
		if pkts := conn.findByOpcode(protocol.PROTO_NC_CHARGED_BOOTHSLOTSIZE_CMD); len(pkts) == 0 || len(pkts[0].Payload) < 1 {
			t.Errorf("expected PROTO_NC_CHARGED_BOOTHSLOTSIZE_CMD (0x9010)")
		} else if pkts[0].Payload[0] != 15 {
			t.Errorf("0x9010 boothSize = %d, want 15 (base 5 + 10, max 20)", pkts[0].Payload[0])
		}
	}

	// 3. Usar EXPCard01_1 (enum=18 -> ExpRatePermille) y ExpHold (enum=38 -> ExpHold=true)
	baseExp := h.applyLevelDiffAndPlayerExpBonuses(player, 100, player.Char.Level)
	if info, ok := h.itemStore.GetItemInfoByName("EXPCard01_1"); ok && info != nil {
		it := &database.Item{StorageType: 9, Owner: player.Char.ID, Storage: 2, ItemID: info.ID, Flags: 1}
		_ = h.charRepo.CreateItem(it)
		req := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_USE_REQ)
		req.WriteByte(2)
		req.WriteByte(9)
		h.handleItemUse(player.Client, protocol.NewPacket(req.Data()))
		if player.ChargedBonuses.ExpRatePermille <= 0 {
			t.Errorf("expected ExpRatePermille > 0 after EXPCard01_1")
		}
		boostedExp := h.applyLevelDiffAndPlayerExpBonuses(player, 100, player.Char.Level)
		if boostedExp != baseExp*2 {
			t.Errorf("applyLevelDiffAndPlayerExpBonuses with EXPCard01_1 = %d, want %d (2x base %d)", boostedExp, baseExp*2, baseExp)
		}
	}
	if info, ok := h.itemStore.GetItemInfoByName("ExpHold"); ok && info != nil {
		it := &database.Item{StorageType: 9, Owner: player.Char.ID, Storage: 3, ItemID: info.ID, Flags: 1}
		_ = h.charRepo.CreateItem(it)
		req := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_USE_REQ)
		req.WriteByte(3)
		req.WriteByte(9)
		h.handleItemUse(player.Client, protocol.NewPacket(req.Data()))
		if !player.ChargedBonuses.ExpHold {
			t.Errorf("expected ChargedBonuses.ExpHold == true after ExpHold")
		}
		if heldExp := h.applyLevelDiffAndPlayerExpBonuses(player, 100, player.Char.Level); heldExp != 0 {
			t.Errorf("applyLevelDiffAndPlayerExpBonuses with ExpHold = %d, want 0", heldExp)
		}
	}

	// 4. Casteo diferido (PendingItemUse) + cancelación por movimiento (0x2048) y ejecución al completar
	if potInfo, ok := h.itemStore.GetItemInfoByName("HPPotion01"); ok && potInfo != nil {
		potIt := &database.Item{StorageType: 9, Owner: player.Char.ID, Storage: 4, ItemID: potInfo.ID, Flags: 2}
		_ = h.charRepo.CreateItem(potIt)
		player.PendingItemUse = &PendingItemUseState{
			Slot:       4,
			InvenType:  9,
			ItemKey:    potIt.ItemKey,
			ItemID:     potInfo.ID,
			CompleteAt: time.Now().Add(2 * time.Second),
			StartX:     player.Char.XPos,
			StartY:     player.Char.YPos,
		}
		// Moverse cancela casteo y emite PROTO_NC_ACT_CANCELCASTBAR (0x2048)
		player.Char.XPos += 50
		clearCapture(conn)
		gl := NewMapGameLoop(zMap)
		gl.Step1s()
		if player.PendingItemUse != nil {
			t.Errorf("expected PendingItemUse cancelled on movement")
		}
		if pkts := conn.findByOpcode(protocol.PROTO_NC_ACT_CANCELCASTBAR); len(pkts) == 0 {
			t.Errorf("expected PROTO_NC_ACT_CANCELCASTBAR (0x2048) on movement cancel")
		}

		// Completar casteo vencido ejecuta el ítem y consume 1 unidad
		player.Char.CurHP = 500
		player.PendingItemUse = &PendingItemUseState{
			Slot:       4,
			InvenType:  9,
			ItemKey:    potIt.ItemKey,
			ItemID:     potInfo.ID,
			CompleteAt: time.Now().Add(-time.Second),
			StartX:     player.Char.XPos,
			StartY:     player.Char.YPos,
		}
		gl.Step1s()
		if player.PendingItemUse != nil {
			t.Errorf("expected PendingItemUse cleared after completion")
		}
		if player.Char.CurHP <= 500 {
			t.Errorf("expected deferred HPPotion01 to heal HP above 500, got %d", player.Char.CurHP)
		}
	}

	// 5. AddInventory01_2 (enum=2): expande Box 9 de 48 a 72 slots (Zone.exe @ 0x00643030: playerBagMaxSlots + findFreeInvenSlots)
	if info, ok := h.itemStore.GetItemInfoByName("AddInventory01_2"); ok && info != nil {
		it := &database.Item{StorageType: 9, Owner: player.Char.ID, Storage: 5, ItemID: info.ID, Flags: 1}
		_ = h.charRepo.CreateItem(it)
		req := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_USE_REQ)
		req.WriteByte(5)
		req.WriteByte(9)
		h.handleItemUse(player.Client, protocol.NewPacket(req.Data()))

		if got := playerBagMaxSlots(player, 9); got != 72 {
			t.Errorf("expected playerBagMaxSlots(9) == 72 after AddInventory01_2, got %d", got)
		}
		if slots, ok := h.findFreeInvenSlots(player.Char.ID, 60); !ok || len(slots) != 60 {
			t.Errorf("expected findFreeInvenSlots(60) to succeed with expanded bag, ok=%v len=%d", ok, len(slots))
		}
	}
}
