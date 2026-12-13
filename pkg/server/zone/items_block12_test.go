package zone

import (
	"testing"
)

func TestBlock12_ItemActionEngineAndMoverAdvancedSHNs(t *testing.T) {
	h, zMap, player, _ := setupItemBlockTestEnv(t)
	ds, err := LoadAllData("../../../data")
	if err != nil {
		t.Fatalf("LoadAllData: %v", err)
	}
	h.dataStore = ds
	h.itemStore = ds.ItemStore
	h.fieldStore = ds.FieldStore
	zMap.handler = h

	// 1. ItemAction.shn + ItemActionCondition.shn + ItemActionEffect.shn
	iaTbl := h.getSHN("ItemAction")
	if iaTbl == nil || len(iaTbl.Rows) == 0 {
		t.Fatalf("ItemAction.shn not loaded")
	}
	firstActID := uint32(iaTbl.Rows[0].GetInt("ItemActionID"))
	act, ok := h.lookupItemAction(firstActID)
	if !ok || act.ItemActionID != firstActID {
		t.Fatalf("lookupItemAction(%d) failed", firstActID)
	}
	if act.ConditionID > 0 {
		if _, ok := h.lookupItemActionCondition(act.ConditionID); !ok {
			t.Errorf("lookupItemActionCondition(%d) failed", act.ConditionID)
		}
	}
	if act.EffectID > 0 {
		if _, ok := h.lookupItemActionEffect(act.EffectID); !ok {
			t.Errorf("lookupItemActionEffect(%d) failed", act.EffectID)
		}
	}
	_ = h.evaluateItemAction(player, firstActID)

	// 2. MoverHG.shn (M_Sidecar01_2)
	hg, ok := h.lookupMoverHG("M_Sidecar01_2")
	if !ok || hg.MaxHG == 0 {
		t.Fatalf("lookupMoverHG(M_Sidecar01_2) failed: ok=%v %+v", ok, hg)
	}

	// 3. MoverUpgradeEffect.shn (grados 0..5)
	if _, ok := h.lookupMoverUpgradeEffect(0); !ok {
		t.Errorf("lookupMoverUpgradeEffect(0) failed")
	}
	if _, ok := h.lookupMoverUpgradeEffect(5); !ok {
		t.Errorf("lookupMoverUpgradeEffect(5) failed")
	}

	// 4. MoverUseSkill.shn (0 filas -> false seguro)
	if h.canUseSkillWhileMounted("M_Sidecar01_2", "NonExistentSkill") {
		t.Errorf("canUseSkillWhileMounted should return false for empty MoverUseSkill.shn")
	}
}
