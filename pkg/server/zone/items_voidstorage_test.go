package zone

import (
	"encoding/binary"
	"testing"

	"github.com/iFeddy/XelionCore/pkg/database"
	"github.com/iFeddy/XelionCore/pkg/protocol"
)

func TestVoidStorageRelocAndBounds(t *testing.T) {
	h, _, player, conn := setupItemBlockTestEnv(t)
	repo := h.charRepo

	if bagMaxSlots(18) != 288 {
		t.Fatalf("bagMaxSlots(18) = %d, want 288", bagMaxSlots(18))
	}
	if !isRelocFromBox(18) || !isRelocToBox(18) {
		t.Fatalf("Box 18 must be allowed for reloc FROM and TO")
	}

	// Crear un ítem en Inventario (Box 9, slot 0)
	itA := &database.Item{
		Owner:       player.Char.ID,
		ItemID:      5001,
		StorageType: 9,
		Storage:     0,
		Flags:       1,
	}
	if err := repo.CreateItem(itA); err != nil {
		t.Fatalf("CreateItem A failed: %v", err)
	}

	sendReloc := func(fromBox uint8, fromSlot int16, toBox uint8, toSlot int16) {
		conn.clear()
		pw := protocol.NewPacketWriter(protocol.PROTO_NC_ITEM_RELOC_REQ)
		pw.WriteUint16((uint16(fromBox) << 10) | (uint16(fromSlot) & 0x03FF))
		pw.WriteUint16((uint16(toBox) << 10) | (uint16(toSlot) & 0x03FF))
		h.handleItemReloc(player.Client, protocol.NewPacket(pw.Data()))
	}

	// 1. Mover de Box 9 slot 0 -> Box 18 slot 144 (Tab 2 primer slot)
	sendReloc(9, 0, 18, 144)
	foundAckOK := false
	for _, p := range conn.findByOpcode(protocol.PROTO_NC_ITEM_RELOC_ACK) {
		if len(p.Payload) >= 2 && binary.LittleEndian.Uint16(p.Payload[0:2]) == 0x0241 {
			foundAckOK = true
		}
	}
	foundBox18Cell := false
	for _, p := range conn.findByOpcode(protocol.PROTO_NC_ITEM_CELLCHANGE_CMD) {
		if len(p.Payload) >= 4 {
			loc := binary.LittleEndian.Uint16(p.Payload[2:4])
			if uint8(loc>>10) == 18 && int16(loc&0x03FF) == 144 {
				foundBox18Cell = true
			}
		}
	}
	if !foundAckOK || !foundBox18Cell {
		t.Fatalf("expected RELOC_ACK(0x0241) and CELLCHANGE(box=18,slot=144), got ack=%v cell=%v", foundAckOK, foundBox18Cell)
	}
	if got := h.findItemAt(player.Char.ID, 18, 144); got == nil || got.ItemID != 5001 {
		t.Fatalf("item not found at Box 18 slot 144 after move")
	}

	// 2. Fuera de rango: slot 288 debe rechazarse con 0x0244
	sendReloc(18, 144, 18, 288)
	foundErrBounds := false
	for _, p := range conn.findByOpcode(protocol.PROTO_NC_ITEM_RELOC_ACK) {
		if len(p.Payload) >= 2 && binary.LittleEndian.Uint16(p.Payload[0:2]) == 0x0244 {
			foundErrBounds = true
		}
	}
	if !foundErrBounds {
		t.Fatalf("expected RELOC_ACK(0x0244) for out-of-bounds Box 18 slot 288")
	}

	// 3. Mover de vuelta de Box 18 slot 144 -> Box 9 slot 5
	sendReloc(18, 144, 9, 5)
	if got := h.findItemAt(player.Char.ID, 9, 5); got == nil || got.ItemID != 5001 {
		t.Fatalf("item not found at Box 9 slot 5 after return from Void Storage")
	}
	if got := h.findItemAt(player.Char.ID, 18, 144); got != nil {
		t.Fatalf("Box 18 slot 144 should be empty after move back")
	}
}
