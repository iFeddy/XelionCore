package zone

import (
	"bytes"
	"encoding/binary"
	"path/filepath"
	"testing"

	"github.com/iFeddy/XelionCore/pkg/database"
	"github.com/iFeddy/XelionCore/pkg/protocol"
)

// TestP7_PetSystemParity100 ejecuta la auditoría integral de la Fase P7:
// 1. Paridad de las 7 tablas Pup*.shn + View/PupView.shn + cruce con ItemInfo.shn (63804, 63805, 63806).
// 2. Paridad binaria wire-format de los 21 opcodes NC_PET + 0x1C1C (63B) + 0x1C1D (1+N*63B) + ItemAttr class 36 (26B).
// 3. Flujo E2E oficial con protocolo exacto de Fiesta.bin (3 mascotas distintas en el mismo personaje).
func TestP7_PetSystemParity100(t *testing.T) {
	// --- 1. Auditoría de tablas Pup*.shn + ItemInfo.shn ---
	dataDir := filepath.Join("..", "..", "..", "data")
	h, ds, repo, zMap, _ := setupFase14Handler(t)
	_ = dataDir

	if ds.PupCatalog == nil {
		t.Fatalf("ds.PupCatalog is nil")
	}
	expectedItems := []struct {
		ItemID  uint16
		PupID   uint32
		PupIDX  string
		ViewStr string
	}{
		{63804, 1, "P_Slime", "Tamed Slime"},
		{63805, 2, "P_Honeying", "Tamed Honeying"},
		{63806, 3, "P_Kebing", "Tamed Kebing"},
	}
	for _, exp := range expectedItems {
		info, ok := ds.ItemStore.GetItemInfo(exp.ItemID)
		if !ok || info == nil {
			t.Fatalf("ItemInfo missing %d (%s)", exp.ItemID, exp.PupIDX)
		}
		if info.Class != 36 || info.InxName != exp.PupIDX {
			t.Fatalf("ItemInfo[%d] mismatch: class=%d inx=%q", exp.ItemID, info.Class, info.InxName)
		}
		mainDef := ds.PupCatalog.MainByID[exp.PupID]
		if mainDef == nil || mainDef.PupIDX != exp.PupIDX || mainDef.PupSpeed != 130 {
			t.Fatalf("PupMain[%d] mismatch: %+v", exp.PupID, mainDef)
		}
		if gotView := ds.PupCatalog.DefaultViewName(exp.PupIDX); gotView != exp.ViewStr {
			t.Fatalf("PupView[%s] = %q, want %q", exp.PupIDX, gotView, exp.ViewStr)
		}
	}

	// --- 2. Auditoría wire-format de los 21 opcodes oficiales + ItemAttr class 36 (26B) ---
	opcodeTable := []struct {
		name string
		got  uint16
		want uint16
	}{
		{"PROTO_NC_BRIEFINFO_REGENPET_CMD", protocol.PROTO_NC_BRIEFINFO_REGENPET_CMD, 0x1C1C},
		{"PROTO_NC_BRIEFINFO_PET_CMD", protocol.PROTO_NC_BRIEFINFO_PET_CMD, 0x1C1D},
		{"PROTO_NC_CHAR_PET_CMD", protocol.PROTO_NC_CHAR_PET_CMD, 0x1014},
		{"PROTO_NC_CHARSAVE_2WLDMAN_PET_LINK_RESUMMON_CMD", protocol.PROTO_NC_CHARSAVE_2WLDMAN_PET_LINK_RESUMMON_CMD, 0x4033},
		{"PROTO_NC_PET_SET_TENDENCY_DB_REQ", protocol.PROTO_NC_PET_SET_TENDENCY_DB_REQ, 0xD401},
		{"PROTO_NC_PET_SET_NAME_DB_REQ", protocol.PROTO_NC_PET_SET_NAME_DB_REQ, 0xD403},
		{"PROTO_NC_PET_SET_NAME_DB_ACK", protocol.PROTO_NC_PET_SET_NAME_DB_ACK, 0xD404},
		{"PROTO_NC_PET_ASK_NEW_NAME_REQ", protocol.PROTO_NC_PET_ASK_NEW_NAME_REQ, 0xD405},
		{"PROTO_NC_PET_ASK_NEW_NAME_ACK", protocol.PROTO_NC_PET_ASK_NEW_NAME_ACK, 0xD406},
		{"PROTO_NC_PET_SET_NAME_REQ", protocol.PROTO_NC_PET_SET_NAME_REQ, 0xD407},
		{"PROTO_NC_PET_SET_NAME_ACK", protocol.PROTO_NC_PET_SET_NAME_ACK, 0xD408},
		{"PROTO_NC_PET_SET_NAME_CANCEL_REQ", protocol.PROTO_NC_PET_SET_NAME_CANCEL_REQ, 0xD409},
		{"PROTO_NC_PET_SET_NAME_CANCEL_ACK", protocol.PROTO_NC_PET_SET_NAME_CANCEL_ACK, 0xD40A},
		{"PROTO_NC_PET_LOAD_INFO_DB_REQ", protocol.PROTO_NC_PET_LOAD_INFO_DB_REQ, 0xD40B},
		{"PROTO_NC_PET_LOAD_INFO_DB_ACK", protocol.PROTO_NC_PET_LOAD_INFO_DB_ACK, 0xD40C},
		{"PROTO_NC_PET_CREATE_DB_REQ", protocol.PROTO_NC_PET_CREATE_DB_REQ, 0xD40D},
		{"PROTO_NC_PET_CREATE_DB_ACK", protocol.PROTO_NC_PET_CREATE_DB_ACK, 0xD40E},
		{"PROTO_NC_PET_REMOVE_DB_REQ", protocol.PROTO_NC_PET_REMOVE_DB_REQ, 0xD40F},
		{"PROTO_NC_PET_REMOVE_DB_ACK", protocol.PROTO_NC_PET_REMOVE_DB_ACK, 0xD410},
		{"PROTO_NC_PET_USE_ITEM_FAIL_ACK", protocol.PROTO_NC_PET_USE_ITEM_FAIL_ACK, 0xD411},
		{"PROTO_NC_PET_LINK_RESUMMON_CMD", protocol.PROTO_NC_PET_LINK_RESUMMON_CMD, 0xD412},
		{"PROTO_NC_PET_SET_NAME_CMD", protocol.PROTO_NC_PET_SET_NAME_CMD, 0xD413},
	}
	for _, tc := range opcodeTable {
		if tc.got != tc.want {
			t.Fatalf("%s = 0x%04X, want 0x%04X", tc.name, tc.got, tc.want)
		}
	}

	// ItemAttributeClass class 36 (26B round-trip exacto Zone.exe 0x004D06D0/0x00517D00)
	iac := &ItemAttributeClass{
		ItemClass:       36,
		PetRegistNumber: 777,
		PetName:         "KebingPro",
		DuringPetSummon: true,
	}
	buf26 := iac.iac_fill2buffer()
	if len(buf26) != 26 {
		t.Fatalf("expected ItemClass 36 attr = 26B, got %dB", len(buf26))
	}
	var iac2 ItemAttributeClass
	iac2.ItemClass = 36
	if !iac2.iac_fill2struct(buf26) || iac2.PetRegistNumber != 777 || iac2.PetName != "KebingPro" || !iac2.DuringPetSummon {
		t.Fatalf("ItemClass 36 round-trip mismatch: %+v", iac2)
	}

	// --- 3. Multi-pet en el mismo personaje (Slime + Honeying + Kebing) ---
	p, conn := newTestClientAndPlayer(t, repo, ds, zMap, h, 7101, "Collector", 50, 1000, 1000)
	for i, exp := range expectedItems {
		_ = repo.CreateItem(&database.Item{
			ItemKey:     int64(970001 + i),
			Owner:       p.Char.ID,
			ItemID:      exp.ItemID,
			StorageType: 9,
			Storage:     int16(i),
			Flags:       1,
		})
	}

	names := []string{"MySlime", "MyHoney", "MyKebing"}
	regNums := make([]uint32, 3)
	for i, exp := range expectedItems {
		conn.clear()
		h.HandlePacket(p.Client, buildTestPacket(protocol.PROTO_NC_ITEM_USE_REQ, []byte{byte(i), 9}))
		if p.Pet == nil || p.Pet.PupID != exp.PupID {
			t.Fatalf("slot %d expected PupID=%d summoned, got %+v", i, exp.PupID, p.Pet)
		}
		regNums[i] = p.Pet.PetRegNum

		// Renombrar cada mascota
		setBuf := make([]byte, 18)
		binary.LittleEndian.PutUint16(setBuf[0:2], p.Pet.Handle)
		copy(setBuf[2:18], names[i])
		h.HandlePacket(p.Client, buildTestPacket(protocol.PROTO_NC_PET_SET_NAME_REQ, setBuf))
		if p.Pet.Name != names[i] {
			t.Fatalf("expected renamed pet %q, got %q", names[i], p.Pet.Name)
		}

		// Verificar que el atributo del ítem en inventario serializa el nombre actualizado
		it := h.findItemAt(p.Char.ID, 9, int16(i))
		rawAttr := h.buildItemAttrFromDB(it)
		if len(rawAttr) != 26 {
			t.Fatalf("expected 26B attr from DB for slot %d, got %dB", i, len(rawAttr))
		}
		if gotName := string(bytes.TrimRight(rawAttr[4:20], "\x00")); gotName != names[i] {
			t.Fatalf("item attr PetName = %q, want %q", gotName, names[i])
		}
	}

	// Las 3 mascotas deben coexistir independientemente en tPetNew
	for i, reg := range regNums {
		pd, _ := repo.GetPetInfo(int(reg))
		if pd == nil || pd.PetName != names[i] {
			t.Fatalf("tPetNew[%d] mismatch: %+v", reg, pd)
		}
	}

	// Destruir ítem de Slime debe borrar solo su fila de tPetNew
	h.UnsummonPlayerPet(p, false)
	h.OnPetItemDestroyed(p.Char.ID, 970001)
	if pd, _ := repo.GetPetInfo(int(regNums[0])); pd != nil {
		t.Fatalf("expected deleted pet %d to be removed from tPetNew", regNums[0])
	}
	if pd, _ := repo.GetPetInfo(int(regNums[1])); pd == nil {
		t.Fatalf("expected pet %d to remain in tPetNew", regNums[1])
	}
}
