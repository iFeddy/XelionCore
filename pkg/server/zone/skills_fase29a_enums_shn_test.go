package zone

import (
	"testing"
	"time"
)

func loadFase29ATestCatalog(t *testing.T) (*DataStore, *SkillCatalog) {
	t.Helper()
	tables, err := LoadAllSHNTables("../../../data")
	if err != nil {
		t.Fatalf("LoadAllSHNTables failed: %v", err)
	}
	ds := &DataStore{
		SHNTables:       tables,
		ActiveSkillSHN:  tables["ActiveSkill"],
		PassiveSkillSHN: tables["PassiveSkill"],
	}
	cat := BuildSkillCatalog(ds)
	if cat == nil || len(cat.ByID) == 0 {
		t.Fatalf("BuildSkillCatalog returned empty catalog")
	}
	return ds, cat
}

func TestFase29A_OfficialEnumsAgainstRealSHNs(t *testing.T) {
	_, cat := loadFase29ATestCatalog(t)

	// 1. Validar EffectType, DemandType, SkillHitType y SkillSpecial en las 3.052 skills activas reales
	validSpecialExt := map[uint32]bool{
		SS_EXT_UTMOST_ARROW:    true,
		SS_EXT_MAGICFIELD_AOE:  true,
		SS_EXT_KAREN_HEAL_RATE: true,
		SS_EXT_BACKSTAB:        true,
		SS_EXT_SUDDEN_SLASH:    true,
		SS_EXT_TEVA_MAXHP_RATE: true,
	}
	for id, sk := range cat.ByID {
		if sk.EffectType >= MAX_SKILLEFFECTTYPE && sk.EffectType != SE_EXT_TEVA_MAXHP_DAMAGE {
			t.Errorf("ActiveSkill ID=%d (%s): EffectType=%d >= MAX_SKILLEFFECTTYPE(%d)", id, sk.InxName, sk.EffectType, MAX_SKILLEFFECTTYPE)
		}
		if sk.DemandType >= MAX_WEAPONDEMANDTYPE {
			t.Errorf("ActiveSkill ID=%d (%s): DemandType=%d >= MAX_WEAPONDEMANDTYPE(%d)", id, sk.InxName, sk.DemandType, MAX_WEAPONDEMANDTYPE)
		}
		if sk.SkillHitType >= MAX_SKILLHITTP {
			t.Errorf("ActiveSkillInfoServer ID=%d (%s): SkillHitType=%d >= MAX_SKILLHITTP(%d)", id, sk.InxName, sk.SkillHitType, MAX_SKILLHITTP)
		}
		for _, sp := range sk.Specials {
			if sp.Index >= MAX_SKILLSPECIAL && !validSpecialExt[sp.Index] {
				t.Errorf("ActiveSkill ID=%d (%s): SpecialIndex=%d fuera de enum oficial + extensiones", id, sk.InxName, sp.Index)
			}
		}
	}

	// 2. Validar DispelAttr, SubDispelAttr y AbStateSaveTypeEnum en AbState.shn (792 filas)
	for inx, ab := range cat.AbStateByInx {
		if ab.DispelIndex < 0 || ab.DispelIndex >= MAX_DISPELATTR {
			t.Errorf("AbState %s: DispelIndex=%d fuera de DispelAttr(0..%d)", inx, ab.DispelIndex, MAX_DISPELATTR-1)
		}
		if ab.SubDispelIndex < 0 || ab.SubDispelIndex >= MAX_SUBDISPELATTR {
			t.Errorf("AbState %s: SubDispelIndex=%d fuera de SubDispelAttr(0..%d)", inx, ab.SubDispelIndex, MAX_SUBDISPELATTR-1)
		}
		if ab.SaveType < 0 || ab.SaveType >= MAX_ABSTATESAVETYPEENUM {
			t.Errorf("AbState %s: SaveType=%d fuera de AbStateSaveTypeEnum(0..%d)", inx, ab.SaveType, MAX_ABSTATESAVETYPEENUM-1)
		}
	}

	// 3. Validar SubAbstateAction en SubAbState.shn (2.222 filas)
	for key, sub := range cat.SubAbStateByKey {
		for _, act := range sub.Actions {
			if act.Index < 0 || (act.Index >= MAX_SUBABSTATEACTION && act.Index != SAA_IGNOREHITS) {
				t.Errorf("SubAbState %s: ActionIndex=%d fuera de SubAbstateAction(0..%d + 122)", key, act.Index, MAX_SUBABSTATEACTION-1)
			}
		}
	}

	// 4. Validar PS_ConditionEnum y ToggleSkillEnum
	for psInx, list := range cat.PSkillSetAbstates {
		for _, e := range list {
			if e.Condition >= MAX_PS_CONDITIONENUM {
				t.Errorf("PSkillSetAbstate %s: Condition=%d >= MAX_PS_CONDITIONENUM(%d)", psInx, e.Condition, MAX_PS_CONDITIONENUM)
			}
		}
	}
	for skInx, ts := range cat.ToggleSkillsByInx {
		if ts.Condition >= MAX_TOGGLESKILLENUM {
			t.Errorf("ToggleSkill %s: Condition=%d >= MAX_TOGGLESKILLENUM(%d)", skInx, ts.Condition, MAX_TOGGLESKILLENUM)
		}
	}
}

func TestFase29A_FixBug1_MagicFieldDurationAndTick(t *testing.T) {
	_, cat := loadFase29ATestCatalog(t)

	magicDmgCount := 0
	for _, sk := range cat.ByID {
		if sk.EffectType != SE_MAGICDAMAGE {
			continue
		}
		magicDmgCount++
		hasKeep := false
		for _, sp := range sk.Specials {
			if (sp.Index == SS_MAGICFIELD_KEEP || sp.Index == SS_MAGICFIELDPARTY) && sp.Value > 0 {
				hasKeep = true
			}
		}
		dur := sk.MagicFieldDurationMs()
		if !hasKeep && dur > 0 {
			t.Fatalf("Skill mágica %s (ID=%d) con EffectType=SE_MAGICDAMAGE sin SS_MAGICFIELD_KEEP(14)/SS_MAGICFIELDPARTY(49) devolvió MagicFieldDurationMs=%d",
				sk.InxName, sk.ID, dur)
		}
		if hasKeep && dur == 0 {
			t.Fatalf("Skill %s (ID=%d) con SS_MAGICFIELD_KEEP(14)/SS_MAGICFIELDPARTY(49) devolvió MagicFieldDurationMs=0", sk.InxName, sk.ID)
		}
	}
	if magicDmgCount < 500 {
		t.Fatalf("Se esperaban >= 500 skills con EffectType=SE_MAGICDAMAGE, got %d", magicDmgCount)
	}

	// Verificar separación estricta SS_MAGICFIELD_TICK(13) vs SS_MAGICFIELD_KEEP(14)
	mf := &SkillDef{
		EffectType: SE_MAGICDAMAGE,
		Specials: [5]SkillSpecialEntry{
			{Index: SS_MAGICFIELD_TICK, Value: 1500},
			{Index: SS_MAGICFIELD_KEEP, Value: 9000},
		},
	}
	if got := mf.MagicFieldTickMs(); got != 1500 {
		t.Errorf("MagicFieldTickMs() = %d, want 1500", got)
	}
	if got := mf.MagicFieldDurationMs(); got != 9000 {
		t.Errorf("MagicFieldDurationMs() = %d, want 9000", got)
	}
}

func TestFase29A_FixBug2_IsTeleportSkill(t *testing.T) {
	_, cat := loadFase29ATestCatalog(t)

	// SS_REVIVAL (12) NO debe clasificarse como teleport
	rev := &SkillDef{
		InxName:          "Revival01",
		SkillTargetState: 1,
		Specials:         [5]SkillSpecialEntry{{Index: SS_REVIVAL, Value: 1}},
	}
	if rev.IsTeleportSkill() {
		t.Errorf("Skill con SS_REVIVAL(12) NO debe retornar IsTeleportSkill()==true")
	}
	if !rev.IsReviveSkill() {
		t.Errorf("Skill con SS_REVIVAL(12) debe retornar IsReviveSkill()==true")
	}
	if realRev := cat.GetByInx("Revival01"); realRev != nil && realRev.IsTeleportSkill() {
		t.Errorf("ActiveSkill real Revival01 no debe retornar IsTeleportSkill()==true")
	}

	// Todos los especiales de desplazamiento oficiales + SE_TELEPORT deben retornar true
	for _, spIdx := range []uint32{SS_TELEPORT, SS_WARPING, SS_DASH, SS_DASH2, SS_JUMP, SS_MOVE_CHR} {
		sk := &SkillDef{Specials: [5]SkillSpecialEntry{{Index: spIdx, Value: 100}}}
		if !sk.IsTeleportSkill() {
			t.Errorf("SpecialIndex=%d debe retornar IsTeleportSkill()==true", spIdx)
		}
	}
	if !(&SkillDef{EffectType: SE_TELEPORT}).IsTeleportSkill() {
		t.Errorf("EffectType=SE_TELEPORT(6) debe retornar IsTeleportSkill()==true")
	}
}

func TestFase29A_FixBug3_CureDispelSpec(t *testing.T) {
	// SS_DISPELONE (9) es Dispel enemigo, NO Cure aliado
	skDispelOne := &SkillDef{Specials: [5]SkillSpecialEntry{{Index: SS_DISPELONE, Value: 0}}}
	isCure, isDispel, maxR := skDispelOne.CureDispelSpec()
	if isCure || !isDispel || maxR != 1 {
		t.Errorf("SS_DISPELONE(9): got (cure=%v, dispel=%v, max=%d), want (false, true, 1)", isCure, isDispel, maxR)
	}

	// Todos los Cure aliados
	for _, idx := range []uint32{SS_CURE, SS_DISPELDEBUFF, SS_DISPELCURSE, SS_DISPELPOISON, SS_DISPELDISEASE, SS_DISPELDEEPER, SS_BOMBDISPELALL} {
		sk := &SkillDef{Specials: [5]SkillSpecialEntry{{Index: idx, Value: 2}}}
		c, d, m := sk.CureDispelSpec()
		if !c || d || m != 2 {
			t.Errorf("Cure SpecialIndex=%d: got (cure=%v, dispel=%v, max=%d), want (true, false, 2)", idx, c, d, m)
		}
	}

	// Todos los Dispel enemigos
	for _, idx := range []uint32{SS_DISPEL, SS_DISPELALL, SS_DISPELONE, SS_DISPELRANDOM, SS_DISPELBUFF, SS_DISPELABSTATE} {
		sk := &SkillDef{Specials: [5]SkillSpecialEntry{{Index: idx, Value: 3}}}
		c, d, m := sk.CureDispelSpec()
		if c || !d || m != 3 {
			t.Errorf("Dispel SpecialIndex=%d: got (cure=%v, dispel=%v, max=%d), want (false, true, 3)", idx, c, d, m)
		}
	}

	// Fallback por EffectType SE_CURE(8) y SE_DISPEL(9)
	if c, d, m := (&SkillDef{EffectType: SE_CURE}).CureDispelSpec(); !c || d || m != 1 {
		t.Errorf("SE_CURE fallback: got (%v, %v, %d), want (true, false, 1)", c, d, m)
	}
	if c, d, m := (&SkillDef{EffectType: SE_DISPEL}).CureDispelSpec(); c || !d || m != 1 {
		t.Errorf("SE_DISPEL fallback: got (%v, %v, %d), want (false, true, 1)", c, d, m)
	}
}

func TestFase29A_FixBug4And5_AbStateBaseStatsAtkSpeedAndCanAttack(t *testing.T) {
	_, _, player, _ := setupFase12TestEnvironment(t)
	baseStr := player.EffectiveStr()
	baseDex := player.EffectiveDex()
	baseInt := player.EffectiveInt()
	baseMen := player.EffectiveMen()

	// 1. SAA_STRPLUS, SAA_INTPLUS, SAA_DEXPLUS, SAA_MENTALPLUS deben modificar stats base (NO AbWC/AbMA/AbMR/AbTB/AbTH)
	st := &ActiveAbState{ID: 700, Name: "StaBaseStats", IsBuff: true, ExpiresAt: time.Now().Add(time.Minute)}
	applySubAbStateActions(st, [4]SubAbStateAction{
		{Index: SAA_STRPLUS, Arg: 15},
		{Index: SAA_INTPLUS, Arg: 20},
		{Index: SAA_DEXPLUS, Arg: 10},
		{Index: SAA_MENTALPLUS, Arg: 12},
	}, 1000)
	player.AddAbState(st)
	player.RecalculateAbStateStats()

	if player.AbStr != 15 || player.AbInt != 20 || player.AbDex != 10 || player.AbMen != 12 {
		t.Fatalf("AbStr/AbInt/AbDex/AbMen incorrectos: str=%d int=%d dex=%d men=%d",
			player.AbStr, player.AbInt, player.AbDex, player.AbMen)
	}
	if player.AbWC != 0 || player.AbMA != 0 || player.AbMR != 0 || player.AbTB != 0 || player.AbTH != 0 {
		t.Fatalf("Stats base no deben escribir directo en AbWC/AbMA/AbMR/AbTB/AbTH: wc=%d ma=%d mr=%d tb=%d th=%d",
			player.AbWC, player.AbMA, player.AbMR, player.AbTB, player.AbTH)
	}
	if player.EffectiveStr() != baseStr+15 {
		t.Errorf("EffectiveStr() = %d, want %d", player.EffectiveStr(), baseStr+15)
	}
	if player.EffectiveInt() != baseInt+20 {
		t.Errorf("EffectiveInt() = %d, want %d", player.EffectiveInt(), baseInt+20)
	}
	if player.EffectiveDex() != baseDex+10 {
		t.Errorf("EffectiveDex() = %d, want %d", player.EffectiveDex(), baseDex+10)
	}
	if player.EffectiveMen() != baseMen+12 {
		t.Errorf("EffectiveMen() = %d, want %d", player.EffectiveMen(), baseMen+12)
	}

	// 2. SAA_ATKSPEEDDOWNRATE(78) resta, SAA_ATTACKSPEEDRATE(21) suma
	stSpd := &ActiveAbState{ID: 701, Name: "StaAtkSpdDown", IsDebuff: true, ExpiresAt: time.Now().Add(time.Minute)}
	applySubAbStateActions(stSpd, [4]SubAbStateAction{
		{Index: SAA_ATTACKSPEEDRATE, Arg: 100},
		{Index: SAA_ATKSPEEDDOWNRATE, Arg: 350},
	}, 1000)
	player.AddAbState(stSpd)
	player.RecalculateAbStateStats()
	if player.AbAtkSpeedRate != -250 {
		t.Errorf("AbAtkSpeedRate = %d, want -250 (100 - 350)", player.AbAtkSpeedRate)
	}

	// 3. CanAttack() debe retornar false bajo SAA_NOATTACK(25) aunque no esté stuneado
	if !player.CanAttack() {
		t.Fatalf("player debería poder atacar antes de SAA_NOATTACK")
	}
	stNoAtk := &ActiveAbState{ID: 702, Name: "StaNoAttack", IsDebuff: true, ExpiresAt: time.Now().Add(time.Minute)}
	applySubAbStateActions(stNoAtk, [4]SubAbStateAction{{Index: SAA_NOATTACK, Arg: 1}}, 1000)
	player.AddAbState(stNoAtk)
	if stNoAtk.IsStun {
		t.Errorf("SAA_NOATTACK solo no debe marcar IsStun")
	}
	if player.CanAttack() {
		t.Errorf("CanAttack() debe retornar false cuando SAA_NOATTACK está activo")
	}
}

func TestFase29A_LoadAllMissingColumnsAnd13NewSHNs(t *testing.T) {
	_, cat := loadFase29ATestCatalog(t)

	// 1. Verificar conteo exacto de filas de los 13 SHNs nuevos
	if got := len(cat.ActiveSkillGroupByInx); got != 1380 {
		t.Errorf("ActiveSkillGroup.shn unique skills: got %d, want 1380", got)
	}
	asgRows := 0
	for _, grps := range cat.ActiveSkillGroupsByInx {
		asgRows += len(grps)
	}
	if asgRows != 2288 {
		t.Errorf("ActiveSkillGroup.shn total rows: got %d, want 2288", asgRows)
	}

	psCount := 0
	for _, list := range cat.PSkillSetAbstates {
		psCount += len(list)
	}
	if psCount != 16 {
		t.Errorf("PSkillSetAbstate.shn: got %d rows, want 16", psCount)
	}

	if got := len(cat.ToggleSkillsByInx); got != 6 {
		t.Errorf("ToggleSkill.shn: got %d rows, want 6", got)
	}
	if bp := cat.ToggleSkillsByInx["burnpain01"]; bp == nil || bp.Condition != TS_HPRATEOFF || bp.Value != 50 {
		t.Errorf("ToggleSkill BurnPain01 inesperado: %+v", bp)
	}

	areaCount := 0
	for _, list := range cat.AreaSkillsByInx {
		areaCount += len(list)
	}
	if areaCount != 92 {
		t.Errorf("AreaSkill.shn: got %d rows, want 92", areaCount)
	}
	if ls := cat.AreaSkillsByInx["lightshot01"]; len(ls) == 0 || !ls[0].IsDirection || ls[0].BMPIndex != "LightShot01" {
		t.Errorf("AreaSkill LightShot01 inesperado: %+v", ls)
	}

	mhCount := 0
	for _, list := range cat.MultiHitsByID {
		mhCount += len(list)
	}
	if mhCount != 182 {
		t.Errorf("MultiHitType.shn: got %d rows, want 182", mhCount)
	}

	if got := len(cat.DamageLvGapPVE); got != 24 {
		t.Errorf("DamageLvGapPVE.shn: got %d rows, want 24", got)
	} else if cat.DamageLvGapPVE[0].LvGap != -150 || cat.DamageLvGapPVE[0].DamageRate != 1500 {
		t.Errorf("DamageLvGapPVE[0] inesperado: %+v", cat.DamageLvGapPVE[0])
	}

	if got := len(cat.DamageLvGapEVP); got != 24 {
		t.Errorf("DamageLvGapEVP.shn: got %d rows, want 24", got)
	} else if cat.DamageLvGapEVP[0].LvGap != -150 || cat.DamageLvGapEVP[0].DamageRate != 1000 {
		t.Errorf("DamageLvGapEVP[0] inesperado: %+v", cat.DamageLvGapEVP[0])
	}

	if cat.DamageLvGapPVP[1][1] != 1000 || cat.DamageLvGapPVP[150][150] == 0 {
		t.Errorf("DamageLvGapPVP matriz inválida: [1][1]=%d [150][150]=%d",
			cat.DamageLvGapPVP[1][1], cat.DamageLvGapPVP[150][150])
	}

	grpCount := 0
	for _, list := range cat.GroupAbStates {
		grpCount += len(list)
	}
	if grpCount != 9 {
		t.Errorf("GroupAbState.shn: got %d rows, want 9", grpCount)
	}

	sfCount := 0
	for _, list := range cat.StateFieldsByMap {
		sfCount += len(list)
	}
	if sfCount != 6 {
		t.Errorf("StateField.shn: got %d rows, want 6", sfCount)
	}

	smCount := 0
	for _, list := range cat.StateMobsByTarget {
		smCount += len(list)
	}
	if smCount != 6 {
		t.Errorf("StateMob.shn: got %d rows, want 6", smCount)
	}

	mbCount := 0
	for _, list := range cat.MapBuffsByMap {
		mbCount += len(list)
	}
	if mbCount != 5 {
		t.Errorf("MapBuff.shn: got %d rows, want 5", mbCount)
	}
	if tb := cat.MapBuffsByMap["tower01"]; len(tb) == 0 || tb[0].AbStateIDX != "StaIDBuff_100" {
		t.Errorf("MapBuff Tower01 inesperado: %+v", tb)
	}

	if cat.MoverUseSkills == nil || cat.ActionEffectAbStates == nil {
		t.Errorf("MoverUseSkills y ActionEffectAbStates deben inicializarse no-nil")
	}

	// 2. Verificar carga de columnas faltantes en ActiveSkill/InfoServer, PassiveSkill, AbState y SubAbState
	if th := cat.GetByInx("TripleHit01"); th == nil {
		t.Fatalf("TripleHit01 no encontrado en SkillCatalog")
	} else {
		if !th.UsualAttack || th.SwingTime != 1000 || th.AttackStart != 1 {
			t.Errorf("TripleHit01 ActiveSkillInfoServer cols inesperadas: UsualAttack=%v SwingTime=%d AttackStart=%d",
				th.UsualAttack, th.SwingTime, th.AttackStart)
		}
	}

	foundPassiveExtra := false
	for _, ps := range cat.PassivesByID {
		if ps.SPRecover > 0 || ps.Intel > 0 || ps.CriDmgUpRate > 0 || ps.HpDownDamegeUp > 0 || ps.ActiveSkillGroupInx > 0 {
			foundPassiveExtra = true
			break
		}
	}
	if !foundPassiveExtra {
		t.Errorf("No se cargaron columnas extendidas de PassiveSkill.shn")
	}

	if ab := cat.LookupAbState("StaRedSlash"); ab == nil || ab.KeepTimePower != 1 {
		t.Errorf("AbState StaRedSlash KeepTimePower inesperado: %+v", ab)
	}
	if sub := cat.LookupSubAbState("SubStaSeverBone", 1); sub == nil || sub.Type == 0 || sub.SubType != 1 {
		t.Errorf("SubAbState SubStaSeverBone#1 Type/SubType inesperados: %+v", sub)
	}
}
