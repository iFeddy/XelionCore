package zone

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/iFeddy/XelionCore/pkg/data/field"
)

func loadFase30DataStore(t *testing.T) *DataStore {
	t.Helper()
	dataDir := filepath.Join("..", "..", "..", "data")
	ds, err := LoadAllData(dataDir)
	if err != nil {
		t.Fatalf("LoadAllData(%s) failed: %v", dataDir, err)
	}
	return ds
}

func TestMapsFase30A_All228MapsHaveMapInfoAndSHBD(t *testing.T) {
	ds := loadFase30DataStore(t)

	if ds.MapInfoCatalog == nil {
		t.Fatalf("MapInfoCatalog is nil")
	}
	if got := ds.MapInfoCatalog.Count(); got != 228 {
		t.Fatalf("expected 228 MapInfo entries, got %d", got)
	}

	mm := NewMapManager(ds.FieldStore)
	mm.SetBlockStore(ds.BlockInfo)
	mm.SetDataStore(ds)
	defer mm.StopAll()

	var missingSHBD []string
	var badScale []string
	sightCounts := map[uint32]int{}

	for _, info := range ds.MapInfoCatalog.All() {
		sightCounts[info.Sight]++
		zMap := mm.GetOrCreateMap(info.MapName)
		if zMap == nil {
			t.Fatalf("GetOrCreateMap(%q) returned nil", info.MapName)
		}
		if zMap.blockInfo == nil {
			missingSHBD = append(missingSHBD, info.MapName+"(folder="+info.MapFolderName+")")
			continue
		}
		expectedW := int(zMap.blockInfo.WidthTiles * 50 / 8)
		expectedH := int(zMap.blockInfo.HeightTiles * 50 / 8)
		if zMap.Width != expectedW || zMap.Height != expectedH {
			badScale = append(badScale, info.MapName)
		}
		if zMap.Sight != int(info.Sight) || zMap.grid.CellSize() != int(info.Sight) {
			t.Errorf("map %s: expected Sight/grid=%d, got Sight=%d grid=%d", info.MapName, info.Sight, zMap.Sight, zMap.grid.CellSize())
		}
	}

	if len(missingSHBD) > 0 {
		t.Fatalf("expected 228/228 maps with .shbd via MapFolderName, missing %d: %v", len(missingSHBD), missingSHBD)
	}
	if len(badScale) > 0 {
		t.Fatalf("maps with wrong Width/Height scale (expected WidthTiles*50/8): %v", badScale)
	}

	// Verify specific previously-broken maps explicitly listed in Plan 30A
	spotCheck := []string{"FroTundra", "BorIce", "LTower", "Kas", "Wedding", "Linkfield01", "KDPShipE1", "SX_Tower01"}
	for _, name := range spotCheck {
		zMap := mm.GetOrCreateMap(name)
		if zMap.blockInfo == nil {
			t.Errorf("spot-check map %s still missing blockInfo (.shbd)", name)
		}
	}

	// Verify Sight varies beyond 1600 according to MapInfo.shn
	if len(sightCounts) < 2 {
		t.Errorf("expected multiple Sight values from MapInfo.shn, got %v", sightCounts)
	}
}

func TestMapsFase30A_FieldAttrMetadataAndEnums(t *testing.T) {
	ds := loadFase30DataStore(t)

	cases := []struct {
		mapID string
		fmt   uint8
	}{
		{"Rou", field.FieldMapTypeNormal},
		{"KDPrtShip", field.FieldMapTypeKingdomQuest},
		{"MHBasic", field.FieldMapTypeMiniHouse},
		{"AdlF", field.FieldMapTypeInstanceDungeon},
		{"RouT", field.FieldMapTypeTutorial},
	}
	for _, tc := range cases {
		fe, ok := ds.FieldStore.GetField(tc.mapID)
		if !ok || fe == nil {
			t.Fatalf("FieldStore.GetField(%q) not found", tc.mapID)
		}
		if fe.FieldMapType != tc.fmt {
			t.Errorf("map %s: expected FieldMapType=%d, got %d", tc.mapID, tc.fmt, fe.FieldMapType)
		}
	}

	ox, ok := ds.FieldStore.GetField("OX_field")
	if !ok || ox == nil {
		t.Fatalf("OX_field not found in FieldList.json")
	}
	if ox.ScriptName != "Map/OXFieldInit" {
		t.Errorf("OX_field: expected ScriptName='Map/OXFieldInit', got %q", ox.ScriptName)
	}

	kd, ok := ds.FieldStore.GetField("KDPrtShip")
	if !ok || kd == nil {
		t.Fatalf("KDPrtShip not found")
	}
	if kd.SubFrom != "00" || kd.SubTo != "09" || !kd.IsSystemMap() {
		t.Errorf("KDPrtShip metadata mismatch: subFrom=%q subTo=%q systemMap=%v", kd.SubFrom, kd.SubTo, kd.IsSystemMap())
	}

	// Verify PDB enum values
	if FMT_NORMAL != 0 || FMT_KINGDOMQUEST != 1 || FMT_MINIHOUSE != 2 || FMT_INSTANCEDUNGEON != 3 || FMT_TUTORIAL != 4 || FMT_MAX != 5 {
		t.Errorf("FIELD_MAP_TYPE enum mismatch")
	}
	if ILT_EASY != 0 || ILT_NORMAL != 1 || ILT_HARD != 2 || ILT_MAX != 3 {
		t.Errorf("ID_LEVEL_TYPE enum mismatch")
	}
	if CATEGORY_CLASSIC != -1 || CATEGORY_PARTY != 0 || CATEGORY_GUILD != 1 || CATEGORY_INDIVIDUAL != 2 || CATEGORY_RAID != 3 {
		t.Errorf("InstanceDungeonCategory enum mismatch")
	}
	if DA_CLOSE != 0 || DA_OPEN != 1 || DA_BREAK != 2 {
		t.Errorf("DoorAction enum mismatch")
	}
}

func TestMapsFase30A_MobRegenInstantAndBaseMapID(t *testing.T) {
	ds := loadFase30DataStore(t)

	expectedInstant := []string{"AdlF", "AdlFH", "Leviathan", "Siren", "Tower01", "Tower02", "Tower03", "UrgDragon", "WarN"}
	if len(ds.MobRegenInstant) != len(expectedInstant) {
		t.Fatalf("expected %d Instant MobRegen files, got %d", len(expectedInstant), len(ds.MobRegenInstant))
	}
	for _, name := range expectedInstant {
		mr := ds.GetMobRegen(name, true, false)
		if mr == nil {
			t.Errorf("GetMobRegen(%q, instance=true) returned nil", name)
		}
	}

	mm := NewMapManager(ds.FieldStore)
	mm.SetBlockStore(ds.BlockInfo)
	mm.SetNPCStore(ds.NPCStore, ds.MobInfoSHN)
	mm.SetDataStore(ds)
	defer mm.StopAll()

	inst := mm.CreateInstanceMap("AdlF", "AdlF_inst_30a", "ID", 1, 1800, "")
	if inst == nil {
		t.Fatalf("CreateInstanceMap(AdlF) returned nil")
	}
	if !strings.EqualFold(inst.EffectiveBaseMapID(), "AdlF") {
		t.Errorf("expected EffectiveBaseMapID='AdlF', got %q", inst.EffectiveBaseMapID())
	}
	if inst.blockInfo == nil {
		t.Errorf("expected instance AdlF to resolve .shbd via BaseMapID")
	}
	if len(inst.regenGroups) == 0 {
		t.Errorf("expected instance AdlF to load Instant MobRegen groups")
	}
}
