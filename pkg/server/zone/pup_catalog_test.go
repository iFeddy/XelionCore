package zone

import (
	"path/filepath"
	"testing"

	"github.com/iFeddy/XelionCore/pkg/database"
)

func TestP1_PupCatalogLoadsOfficialSHNs(t *testing.T) {
	dataDir := filepath.Join("..", "..", "..", "data")
	ds := &DataStore{}
	cat := BuildPupCatalog(ds, dataDir)

	if len(cat.MainByID) != 3 {
		t.Fatalf("expected 3 PupMain entries, got %d", len(cat.MainByID))
	}
	for id, wantIDX := range map[uint32]string{1: "P_Slime", 2: "P_Honeying", 3: "P_Kebing"} {
		def := cat.MainByID[id]
		if def == nil {
			t.Fatalf("missing PupMain ID=%d", id)
		}
		if def.PupIDX != wantIDX || def.ItemIDX != wantIDX || def.PupSpeed != 130 {
			t.Fatalf("unexpected PupMain[%d]: %+v", id, def)
		}
		if cat.MainByItemIDX[wantIDX] != nil {
			// keys are lowercase
			t.Fatalf("expected lowercase key in MainByItemIDX")
		}
		srv := cat.ServerByIDX[toLower(wantIDX)]
		if srv == nil || srv.MinStress != 4 || srv.MaxStress != 7 {
			t.Fatalf("unexpected PupServer for %s: %+v", wantIDX, srv)
		}
		if cat.DefaultViewName(wantIDX) == "" || cat.DefaultViewName(wantIDX) == wantIDX {
			t.Fatalf("expected PupView display name for %s, got %q", wantIDX, cat.DefaultViewName(wantIDX))
		}
	}

	if len(cat.MindRanges) != 4 {
		t.Fatalf("expected 4 PupMind ranges, got %d", len(cat.MindRanges))
	}
	if cat.ResolveMindType(1) != 0 || cat.ResolveMindType(25) != 0 ||
		cat.ResolveMindType(26) != 1 || cat.ResolveMindType(50) != 1 ||
		cat.ResolveMindType(51) != 2 || cat.ResolveMindType(75) != 2 ||
		cat.ResolveMindType(76) != 3 || cat.ResolveMindType(100) != 3 {
		t.Fatalf("PupMind range resolution mismatch")
	}

	if len(cat.Cases) != 40 {
		t.Fatalf("expected 40 PupCase rows, got %d", len(cat.Cases))
	}
	if cat.ResolveCaseType(1, 1) != 0 || cat.ResolveCaseType(100, 10) != 39 {
		t.Fatalf("unexpected PupCase resolution: (1,1)=%d (100,10)=%d",
			cat.ResolveCaseType(1, 1), cat.ResolveCaseType(100, 10))
	}

	if len(cat.Priorities) != 5 {
		t.Fatalf("expected 5 PupPriority rows, got %d", len(cat.Priorities))
	}
	if len(cat.CaseDescRows) != 153 {
		t.Fatalf("expected 153 PupCaseDesc rows, got %d", len(cat.CaseDescRows))
	}
	if len(cat.FactorCondRows) != 64 {
		t.Fatalf("expected 64 PupFactorCondition rows, got %d", len(cat.FactorCondRows))
	}

	for _, prio := range []string{"link", "die", "call", "follow", "idle"} {
		ai, sm, eff, snd, ok := cat.SelectActionRecordByName("P_Slime", prio, 80, 5)
		if !ok || ai == "" || sm == "" || eff == "" || snd == "" {
			t.Fatalf("SelectActionRecordByName(P_Slime, %s) failed: ok=%v ai=%q sm=%q eff=%q snd=%q",
				prio, ok, ai, sm, eff, snd)
		}
	}

	// Verificar ApplyFactorCondition con acumulación en milésimas y clamping.
	mind, stress, mFrac, sFrac := uint8(10), uint8(5), int32(0), int32(0)
	// mindType=0, cond=1 (follow): factor=0 (Mind), isMinus=0, val=500 -> +0.5 por llamada.
	mind, stress, mFrac, sFrac = cat.ApplyFactorCondition(mind, stress, mFrac, sFrac, PupFactorCondFollow)
	if mind != 10 || mFrac != 500 {
		t.Fatalf("expected mind=10 mFrac=500 after first +500, got mind=%d mFrac=%d", mind, mFrac)
	}
	mind, stress, mFrac, sFrac = cat.ApplyFactorCondition(mind, stress, mFrac, sFrac, PupFactorCondFollow)
	if mind != 11 || mFrac != 0 {
		t.Fatalf("expected mind=11 mFrac=0 after second +500, got mind=%d mFrac=%d", mind, mFrac)
	}
	// cond=12 (Stress dec): factor=1 (Stress), isMinus=1, val=1000 -> -1 stress.
	mind, stress, mFrac, sFrac = cat.ApplyFactorCondition(mind, stress, mFrac, sFrac, PupFactorCondStressDecRest)
	if stress != 4 || sFrac != 0 {
		t.Fatalf("expected stress=4 sFrac=0 after cond=12, got stress=%d sFrac=%d", stress, sFrac)
	}
}

func toLower(s string) string {
	out := make([]byte, len(s))
	for i := range s {
		c := s[i]
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		out[i] = c
	}
	return string(out)
}

func TestP1_MemoryCharacterRepoMultiPetCRUD(t *testing.T) {
	repo := database.NewMemoryCharacterRepository()
	ownerNo := 1001

	pet1, err := repo.CreatePet(ownerNo, "SlimeOne", 80, 5)
	if err != nil || pet1 <= 0 {
		t.Fatalf("CreatePet 1 failed: petNo=%d err=%v", pet1, err)
	}
	pet2, err := repo.CreatePet(ownerNo, "KebingTwo", 20, 7)
	if err != nil || pet2 <= 0 || pet2 == pet1 {
		t.Fatalf("CreatePet 2 failed: petNo=%d err=%v", pet2, err)
	}

	got1, err := repo.GetPetInfo(pet1)
	if err != nil || got1 == nil || got1.PetName != "SlimeOne" || got1.Mind != 80 || got1.Stress != 5 {
		t.Fatalf("GetPetInfo(pet1) mismatch: %+v err=%v", got1, err)
	}
	got2, err := repo.GetPetInfo(pet2)
	if err != nil || got2 == nil || got2.PetName != "KebingTwo" || got2.Mind != 20 || got2.Stress != 7 {
		t.Fatalf("GetPetInfo(pet2) mismatch: %+v err=%v", got2, err)
	}

	if err := repo.SetPetName(pet2, ownerNo, "RenamedKebing"); err != nil {
		t.Fatalf("SetPetName failed: %v", err)
	}
	if err := repo.SetPetTendency(pet2, 42, 3); err != nil {
		t.Fatalf("SetPetTendency failed: %v", err)
	}
	got2, _ = repo.GetPetInfo(pet2)
	if got2.PetName != "RenamedKebing" || got2.Mind != 42 || got2.Stress != 3 {
		t.Fatalf("updated pet2 mismatch: %+v", got2)
	}
	// Asegurar que pet1 no fue alterado
	got1, _ = repo.GetPetInfo(pet1)
	if got1.PetName != "SlimeOne" || got1.Mind != 80 || got1.Stress != 5 {
		t.Fatalf("pet1 was unexpectedly mutated: %+v", got1)
	}

	if err := repo.DeletePet(ownerNo, pet1); err != nil {
		t.Fatalf("DeletePet failed: %v", err)
	}
	if deleted, _ := repo.GetPetInfo(pet1); deleted != nil {
		t.Fatalf("expected pet1 to be deleted, got %+v", deleted)
	}
	if still, _ := repo.GetPetInfo(pet2); still == nil {
		t.Fatalf("expected pet2 to remain after deleting pet1")
	}
}
