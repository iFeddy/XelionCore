package world

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadWorldDataStore_AllFiles(t *testing.T) {
	// Locate data directory relative to this test file (pkg/server/world -> root is ../../..)
	dataDir := filepath.Join("..", "..", "..", "data")
	if _, err := os.Stat(filepath.Join(dataDir, "BadNameFilter.shn")); os.IsNotExist(err) {
		t.Skip("data directory not found, skipping file loading test")
	}

	store, err := LoadWorldDataStore(dataDir)
	if err != nil {
		t.Fatalf("LoadWorldDataStore failed: %v", err)
	}

	if store == nil {
		t.Fatal("expected non-nil WorldDataStore")
	}

	// Verify ChecksumEngine was initialized with 49 files
	if store.Checksums == nil {
		t.Fatal("expected non-nil ChecksumEngine")
	}
	checksums := store.Checksums.GetChecksums()
	if len(checksums) != 49 {
		t.Errorf("expected 49 checksum files loaded, got %d", len(checksums))
	}
	// Verify first and last checksums are not empty
	if checksums[0].String() == "" || checksums[48].String() == "" {
		t.Errorf("expected valid non-empty checksums at indices 0 and 48")
	}

	// Verify BadNameFilter
	if store.BadNames == nil {
		t.Fatal("expected non-nil BadNameFilter")
	}
	if !store.BadNames.IsBadName("admin") {
		t.Errorf("expected 'admin' to be flagged as bad name")
	}
	if store.BadNames.IsBadName("Legolas") {
		t.Errorf("expected 'Legolas' not to be flagged as bad name")
	}

	// Verify Default Character Data loaded for all 6 official base classes (Fighter, Cleric, Archer, Mage, Joker, Sentinel)
	if store.DefaultData == nil {
		t.Fatal("expected non-nil DefaultData")
	}
	classes := []byte{1, 6, 11, 16, 21, 26}
	for _, c := range classes {
		cd, ok := store.DefaultData.GetClassData(c)
		if !ok {
			t.Errorf("expected class data for class ID %d", c)
		}
		if cd.HP <= 0 || cd.SP <= 0 {
			t.Errorf("invalid HP/SP for class %d: HP=%d SP=%d", c, cd.HP, cd.SP)
		}
	}
	if sent, ok := store.DefaultData.GetClassData(26); !ok || sent.StartMap != "Eld" || sent.InitLevel != 60 || sent.InitExp != 24346145 {
		t.Errorf("unexpected Sentinel (26) default data: %+v", sent)
	}

	// Verify Tutorial Character Data loaded for all 5 official tutorial classes (1, 6, 11, 16, 21)
	if store.TutorialData == nil {
		t.Fatal("expected non-nil TutorialData")
	}
	for _, c := range []byte{1, 6, 11, 16, 21} {
		td, ok := store.TutorialData.GetClassData(c)
		if !ok {
			t.Errorf("expected tutorial class data for class ID %d", c)
		}
		if td.StartMap != "Rou" || td.StartX != 7597 || td.StartY != 4492 || td.Money != 300 || len(td.StarterItems) == 0 {
			t.Errorf("invalid tutorial class data for class %d: %+v", c, td)
		}
	}

	// Verify Appearance Validation against official FaceInfo, HairInfo, HairColorInfo
	// Joker with Hair=1, Color=12, Face=4 (official starter selection)
	if !store.ValidateAppearance(21, 1, 12, 4) {
		t.Errorf("expected valid appearance for Joker (Hair=1, Color=12, Face=4)")
	}
	// Invalid hair ID 250 not in HairInfo.shn
	if store.ValidateAppearance(1, 250, 1, 1) {
		t.Errorf("expected invalid hair=250 to fail appearance check")
	}
	// Premium face ID 13 (Grade 4) must be rejected on creation (requires coupon)
	if store.ValidateAppearance(1, 1, 0, 13) {
		t.Errorf("expected Premium face=13 (Grade 4) to be rejected at character creation")
	}
	// Premium color ID 3 (Grade 4) must be rejected on creation (requires coupon)
	if store.ValidateAppearance(1, 1, 3, 0) {
		t.Errorf("expected Premium color=3 (Grade 4) to be rejected at character creation")
	}

	// Verify Loaded SHN files count (73 unique files; AttendReward/AttendSchedule migrated to AttendanceReward.json)
	if len(store.LoadedFiles) < 73 {
		t.Errorf("expected at least 73 SHN files loaded in WorldDataStore, got %d", len(store.LoadedFiles))
	}

	// Verify ClassParam loaded with all 27 official classes
	if store.ClassParams == nil {
		t.Fatal("expected non-nil ClassParams")
	}
	if count := store.ClassParams.ClassCount(); count != 27 {
		t.Errorf("expected 27 classes loaded in ClassParams, got %d", count)
	}

	// Verify Field and Map store loaded
	if store.Fields == nil {
		t.Fatal("expected non-nil Fields")
	}
	if store.Fields.FieldCount() == 0 {
		t.Errorf("expected at least 1 map in Fields store")
	}
	if store.Fields.TutorialMap() == nil {
		t.Errorf("expected valid non-nil TutorialMap")
	}

	// Verify beauty coupons loaded dynamically from ItemInfo.shn
	if coupon1 := store.GetStyleCouponID(1); coupon1 != 30490 {
		t.Errorf("expected HairShop01 coupon ID 30490, got %d", coupon1)
	}
	if coupon5 := store.GetStyleCouponID(5); coupon5 != 30494 {
		t.Errorf("expected HairShop05 coupon ID 30494, got %d", coupon5)
	}

	// Verify ClassName loaded from ClassName.shn
	if className := store.GetClassName(1); className != "Fighter" {
		t.Errorf("expected class 1 name 'Fighter', got '%s'", className)
	}
	if className := store.GetClassName(26); className != "Sentinel" {
		t.Errorf("expected class 26 name 'Sentinel', got '%s'", className)
	}

	// Verify Attendance config loaded from data/World/Attendance/AttendanceReward.json
	cfgPath := filepath.Join(dataDir, "World", "Attendance", "AttendanceReward.json")
	attCfg, err := LoadAttendanceRewardConfig(cfgPath)
	if err != nil {
		t.Fatalf("LoadAttendanceRewardConfig failed: %v", err)
	}
	if attCfg.JoinKeepMinutes <= 0 || len(attCfg.Daily) != 28 || len(attCfg.Milestones) == 0 {
		t.Errorf("invalid AttendanceReward.json: keep=%d daily=%d milestones=%d",
			attCfg.JoinKeepMinutes, len(attCfg.Daily), len(attCfg.Milestones))
	}
}
