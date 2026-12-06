package zone

import (
	"encoding/binary"
	"testing"

	"github.com/iFeddy/XelionCore/pkg/data/item"
	"github.com/iFeddy/XelionCore/pkg/database"
	"github.com/iFeddy/XelionCore/pkg/protocol"
)

func TestVanitySlotBijection(t *testing.T) {
	expected := map[byte]byte{
		Slot_VanityHat:      Slot_Hat,
		Slot_VanityGlasses:  Slot_Glasses,
		Slot_VanityMask:     Slot_Mask,
		Slot_VanityBack:     Slot_Wing,
		Slot_VanityArmor:    Slot_CostumeArmor,
		Slot_VanityPants:    Slot_CostumePants,
		Slot_VanityBoots:    Slot_CostumeBoots,
		Slot_VanityMinimon1: Slot_Minimon1,
		Slot_VanityTail:     Slot_Tail,
		Slot_VanityMinimon2: Slot_Pet,
		Slot_VanityEffect:   Slot_CosEffect,
		Slot_VanityBow:      Slot_CostumeShield,
		Slot_VanityWeapon:   Slot_CostumeWeapon,
		Slot_VanityShield:   Slot_AccShield,
	}
	for v, c := range expected {
		if !IsVanitySlot(v) {
			t.Fatalf("IsVanitySlot(%d) = false, want true", v)
		}
		if got := VanityToClassicSlot(v); got != c {
			t.Fatalf("VanityToClassicSlot(%d) = %d, want %d", v, got, c)
		}
		if got := ClassicToVanitySlot(c); got != v {
			t.Fatalf("ClassicToVanitySlot(%d) = %d, want %d", c, got, v)
		}
	}
	if IsVanitySlot(Slot_Omamori) {
		t.Fatalf("Slot_Omamori (30) must NOT be treated as visual-only Vanity")
	}
}

func TestVanityEquipUnequipAndVisualPriority(t *testing.T) {
	h, _, player, _ := setupItemBlockTestEnv(t)
	repo := h.charRepo
	player.Char.Level = 150

	if bagMaxSlots(8) != 45 {
		t.Fatalf("bagMaxSlots(8) = %d, want 45", bagMaxSlots(8))
	}

	// Buscar ítems reales en el ItemInfo.shn oficial cargado:
	// - classicInfo: Equip == 8 (CostumeArmor)
	// - vanityInfo:  Equip == 35 (VanityArmor)
	// - omamoriInfo: Equip == 30 (Omamori)
	var classicInfo, vanityInfo, omamoriInfo *item.ItemInfo
	for id := uint16(1); id < 65000; id++ {
		inf, ok := h.itemStore.GetItemInfo(id)
		if !ok || inf == nil {
			continue
		}
		canUse, _ := h.itemStore.CanUseItemByClassID(id, player.Char.Job)
		if !canUse {
			continue
		}
		if classicInfo == nil && inf.Equip == Slot_CostumeArmor {
			classicInfo = inf
		}
		if vanityInfo == nil && inf.Equip == Slot_VanityArmor {
			vanityInfo = inf
		}
		if omamoriInfo == nil && inf.Equip == Slot_Omamori {
			omamoriInfo = inf
		}
		if classicInfo != nil && vanityInfo != nil && omamoriInfo != nil {
			break
		}
	}
	if classicInfo == nil || vanityInfo == nil || omamoriInfo == nil {
		t.Fatalf("missing official items in ItemInfo.shn: classic=%v vanity=%v omamori=%v",
			classicInfo != nil, vanityInfo != nil, omamoriInfo != nil)
	}

	// Ajustar AC sintético en memoria para verificar que Vanity NO suma stats y Omamori SÍ suma
	origClassicAC, origVanityAC, origOmaAC := classicInfo.AC, vanityInfo.AC, omamoriInfo.AC
	classicInfo.AC = 10
	vanityInfo.AC = 999
	omamoriInfo.AC = 25
	defer func() {
		classicInfo.AC = origClassicAC
		vanityInfo.AC = origVanityAC
		omamoriInfo.AC = origOmaAC
	}()

	_ = repo.CreateItem(&database.Item{Owner: player.Char.ID, ItemID: classicInfo.ID, Flags: 1, StorageType: 9, Storage: 0})
	_ = repo.CreateItem(&database.Item{Owner: player.Char.ID, ItemID: vanityInfo.ID, Flags: 1, StorageType: 9, Storage: 1})
	_ = repo.CreateItem(&database.Item{Owner: player.Char.ID, ItemID: omamoriInfo.ID, Flags: 1, StorageType: 9, Storage: 2})

	// 1. Equipar clásico (slot 0 -> Equip 8), Vanity (slot 1 -> Equip 35) y Omamori (slot 2 -> Equip 30)
	for _, invSlot := range []byte{0, 1, 2} {
		req := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_EQUIP_REQ)
		req.WriteByte(invSlot)
		h.handleItemEquip(player.Client, protocol.NewPacket(req.Data()))
	}

	if got := player.Char.GetEquip(Slot_CostumeArmor); got != classicInfo.ID {
		t.Fatalf("classic slot 8 = %d, want %d", got, classicInfo.ID)
	}
	if got := player.Char.GetEquip(Slot_VanityArmor); got != vanityInfo.ID {
		t.Fatalf("vanity slot 35 = %d, want %d", got, vanityInfo.ID)
	}
	if got := player.Char.GetEquip(Slot_Omamori); got != omamoriInfo.ID {
		t.Fatalf("omamori slot 30 = %d, want %d", got, omamoriInfo.ID)
	}

	// 2. Verificar stats: AC = 10 (clásico) + 25 (omamori) = 35; Vanity (999) NO debe sumar.
	if player.EquipAC != 35 {
		t.Fatalf("EquipAC = %d, want 35 (classic 10 + omamori 25, vanity ignored)", player.EquipAC)
	}

	// 3. Verificar WriteEquipment (43 bytes): Equ_AccBody (offset 9*2 = 18) debe ser vanityInfo.ID
	pw := protocol.NewPacketWriter(protocol.PROTO_NC_BRIEFINFO_CHARACTER_CMD)
	player.WriteEquipment(pw)
	eqBytes := pw.Data()[2:] // sin opcode de 2 bytes
	if len(eqBytes) != 43 {
		t.Fatalf("WriteEquipment size = %d, want 43", len(eqBytes))
	}
	accBody := binary.LittleEndian.Uint16(eqBytes[18:20])
	if accBody != vanityInfo.ID {
		t.Fatalf("Equ_AccBody with Vanity = %d, want %d", accBody, vanityInfo.ID)
	}

	// 4. Desequipar Vanity (slot 35 -> inven slot 5) y verificar que restaura classicInfo.ID en Equ_AccBody
	uneq := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_UNEQUIP_REQ)
	uneq.WriteByte(Slot_VanityArmor)
	uneq.WriteByte(5)
	h.handleItemUnequip(player.Client, protocol.NewPacket(uneq.Data()))

	if got := player.Char.GetEquip(Slot_VanityArmor); got != 0 && got != 0xFFFF {
		t.Fatalf("vanity slot 35 after unequip = %d, want 0 or 0xFFFF", got)
	}
	if it := h.findItemAt(player.Char.ID, 9, 5); it == nil || it.ItemID != vanityInfo.ID {
		t.Fatalf("expected vanity item %d back in inven slot 5, got %+v", vanityInfo.ID, it)
	}

	pw2 := protocol.NewPacketWriter(protocol.PROTO_NC_BRIEFINFO_CHARACTER_CMD)
	player.WriteEquipment(pw2)
	eqBytes2 := pw2.Data()[2:]
	accBody2 := binary.LittleEndian.Uint16(eqBytes2[18:20])
	if accBody2 != classicInfo.ID {
		t.Fatalf("Equ_AccBody after Vanity unequip = %d, want %d", accBody2, classicInfo.ID)
	}

	// 5. Desequipar Omamori (slot 30 -> inven slot 6) y verificar que baja EquipAC a 10
	uneqOma := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_UNEQUIP_REQ)
	uneqOma.WriteByte(Slot_Omamori)
	uneqOma.WriteByte(6)
	h.handleItemUnequip(player.Client, protocol.NewPacket(uneqOma.Data()))
	if player.EquipAC != 10 {
		t.Fatalf("EquipAC after Omamori unequip = %d, want 10", player.EquipAC)
	}
}
