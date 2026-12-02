package zone

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/iFeddy/XelionCore/pkg/data/item"
	"github.com/iFeddy/XelionCore/pkg/database"
	"github.com/iFeddy/XelionCore/pkg/network"
	"github.com/iFeddy/XelionCore/pkg/protocol"
)

func TestGMCommand_MakeRItem_ByID_ByInxName_AndFullInventory(t *testing.T) {
	dataDir := filepath.Join("..", "..", "..", "data")
	ds, err := LoadAllData(dataDir)
	if err != nil {
		t.Fatalf("LoadAllData failed: %v", err)
	}

	// Verificar que AdminLvSet.shn define 'makeritem' con ALS_Lv=100 (igual que makeitem)
	reqLv, ok := ds.AdminLvCatalog.RequiredLevel("makeritem")
	if !ok || reqLv != 100 {
		t.Fatalf("AdminLvSet.shn debe definir 'makeritem' con ALS_Lv=100 (got ok=%v lv=%d)", ok, reqLv)
	}

	h, _, player, _ := setupFase12TestEnvironment(t)
	h.dataStore = ds
	h.itemStore = ds.ItemStore
	player.Char.AdminLevel = 100

	cc := &aoiCaptureConn{}
	cli, _ := network.NewClient(cc, nil)
	player.Client = cli

	// Buscar un ítem real que tenga reglas oficiales de RandomOption en RandomOption.shn + RandomOptionCount.shn
	// o RandomOptionTable.json (sin fallbacks ficticios)
	roc := getRandomOptCatalog(ds)
	var sampleEquip *item.ItemInfo
	for id := uint16(1); id < 20000; id++ {
		info, exists := ds.ItemStore.GetItemInfo(id)
		if !exists || info == nil || info.InxName == "" {
			continue
		}
		key := strings.ToLower(strings.TrimSpace(info.InxName))
		if roc != nil {
			if grp, okGrp := roc.DropGroupByItem[key]; okGrp && grp != "" {
				key = grp
			}
		}
		if roc != nil && len(roc.RulesByItem[key]) > 0 && len(roc.CountsByItem[key]) > 0 {
			// Verificar que todas las reglas de conteo tengan LimitCount > 0 o que tenga reglas válidas
			hasNonZero := false
			for _, cr := range roc.CountsByItem[key] {
				if cr.LimitCount > 0 && cr.DropRate > 0 {
					hasNonZero = true
					break
				}
			}
			if hasNonZero {
				sampleEquip = info
				break
			}
		}
		if entry, okRand := ds.ItemStore.GetRandomOption(key); okRand && entry != nil && entry.MinOptions > 0 {
			sampleEquip = info
			break
		}
	}
	if sampleEquip == nil {
		t.Fatalf("no item with official RandomOption rules found in ItemInfo.shn + RandomOption*.shn/RandomOptionTable.json")
	}

	// 1. Crear ítem por ID con &makeritem <id>
	if !h.handleGMCommand(player, fmt.Sprintf("&makeritem %d", sampleEquip.ID)) {
		t.Fatalf("&makeritem <id> should be handled as GM command")
	}

	items, err := h.charRepo.GetItemsByStorage(player.Char.ID, 9)
	if err != nil || len(items) != 1 {
		t.Fatalf("expected 1 item in inventory after &makeritem <id>, got %d (err=%v)", len(items), err)
	}

	// Verificar que se envió PROTO_NC_ITEM_CELLCHANGE_CMD
	var sawCellChange bool
	for _, pkt := range decodeCapturedPackets(t, cc.buf.Bytes()) {
		if pkt.OpCode == protocol.PROTO_NC_ITEM_CELLCHANGE_CMD {
			sawCellChange = true
			break
		}
	}
	if !sawCellChange {
		t.Fatalf("expected PROTO_NC_ITEM_CELLCHANGE_CMD after &makeritem")
	}

	// 2. Crear ítem por InxName con &makeritem <InxName> (y verificar que las opciones oficiales se persisten en tItemOptions)
	cc.buf.Reset()
	if !h.handleGMCommand(player, fmt.Sprintf("&makeritem %s", sampleEquip.InxName)) {
		t.Fatalf("&makeritem <InxName> should be handled as GM command")
	}
	items, err = h.charRepo.GetItemsByStorage(player.Char.ID, 9)
	if err != nil || len(items) != 2 {
		t.Fatalf("expected 2 items in inventory after &makeritem <InxName>, got %d (err=%v)", len(items), err)
	}

	// Al menos una tirada sobre el ítem con reglas oficiales (o reintentando hasta 20 veces si LimitCount=0 tiene peso)
	// debe persistir RandomOptions en tItemOptions (slot 600)
	hasOpts := false
	for _, it := range items {
		if opts, _ := h.charRepo.GetItemOptions(it.ItemKey); opts[iotRandomOptSlotBase] > 0 {
			hasOpts = true
			break
		}
	}
	for tries := 0; !hasOpts && tries < 20; tries++ {
		if !h.handleGMCommand(player, fmt.Sprintf("&makeritem %d", sampleEquip.ID)) {
			t.Fatalf("&makeritem retry failed")
		}
		all, _ := h.charRepo.GetItemsByStorage(player.Char.ID, 9)
		if opts, _ := h.charRepo.GetItemOptions(all[len(all)-1].ItemKey); opts[iotRandomOptSlotBase] > 0 {
			hasOpts = true
		}
	}
	if !hasOpts {
		t.Fatalf("expected official RandomOptions persisted in tItemOptions slot %d for %s (%d)", iotRandomOptSlotBase, sampleEquip.InxName, sampleEquip.ID)
	}

	// 3. Llenar todos los slots del inventario (0..95) y verificar que &makeritem rechaza sin crear ítem
	items, _ = h.charRepo.GetItemsByStorage(player.Char.ID, 9)
	occupied := make(map[int16]bool)
	for _, it := range items {
		occupied[it.Storage] = true
	}
	for s := int16(0); s < 96; s++ {
		if occupied[s] {
			continue
		}
		_ = h.charRepo.CreateItem(&database.Item{
			StorageType: 9,
			Owner:       player.Char.ID,
			Storage:     s,
			ItemID:      sampleEquip.ID,
			Flags:       1,
		})
	}
	beforeFull, _ := h.charRepo.GetItemsByStorage(player.Char.ID, 9)
	cc.buf.Reset()
	if !h.handleGMCommand(player, fmt.Sprintf("&makeritem %d", sampleEquip.ID)) {
		t.Fatalf("&makeritem with full inventory should still be handled as GM command")
	}
	afterFull, _ := h.charRepo.GetItemsByStorage(player.Char.ID, 9)
	if len(afterFull) != len(beforeFull) {
		t.Fatalf("full inventory must NOT create item: before=%d after=%d", len(beforeFull), len(afterFull))
	}
}
