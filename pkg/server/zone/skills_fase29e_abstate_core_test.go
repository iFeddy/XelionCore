package zone

import (
	"testing"
	"time"

	"github.com/iFeddy/XelionCore/pkg/database"
)

func loadFase29ETestEnv(t *testing.T) (*DataStore, *SkillCatalog, *MobCatalog, *Handler) {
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
	skillCat := BuildSkillCatalog(ds)
	mobCat := BuildMobCatalog(ds)
	ds.SkillCatalog = skillCat
	ds.MobCatalog = mobCat
	h := &Handler{dataStore: ds}
	return ds, skillCat, mobCat, h
}

func makeFase29ETestPlayer(id int, handle uint16, name string, x, y int) *ZonePlayer {
	p := &ZonePlayer{
		MapObjectID: handle,
		Char: &database.Character{
			ID:    id,
			Name:  name,
			Level: 50,
			CurHP: 1000,
			CurSP: 500,
			XPos:  x,
			YPos:  y,
		},
		MaxHP:        1000,
		MaxSP:        500,
		EquipMinWC:   120,
		EquipMaxWC:   180,
		EquipMinMA:   90,
		EquipMaxMA:   140,
		ActiveStates: make(map[uint16]*ActiveAbState),
	}
	return p
}

func TestFase29E_Priority_bpAbStateChange(t *testing.T) {
	base := [4]SubAbStateAction{
		{Index: SAA_WCPLUS, Arg: 20},
		{Index: SAA_NONE, Arg: 0},
		{Index: SAA_NONE, Arg: 0},
		{Index: SAA_NONE, Arg: 0},
	}
	stronger := [4]SubAbStateAction{
		{Index: SAA_WCPLUS, Arg: 35},
		{Index: SAA_NONE, Arg: 0},
		{Index: SAA_NONE, Arg: 0},
		{Index: SAA_NONE, Arg: 0},
	}
	weaker := [4]SubAbStateAction{
		{Index: SAA_WCPLUS, Arg: 10},
		{Index: SAA_NONE, Arg: 0},
		{Index: SAA_NONE, Arg: 0},
		{Index: SAA_NONE, Arg: 0},
	}
	different := [4]SubAbStateAction{
		{Index: SAA_ACPLUS, Arg: 50},
		{Index: SAA_NONE, Arg: 0},
		{Index: SAA_NONE, Arg: 0},
		{Index: SAA_NONE, Arg: 0},
	}
	allZero := [4]SubAbStateAction{}

	// Entrante más fuerte -> SAP_SUBSCRIPT (1)
	if got := EvaluateAbStatePriority(base, stronger); got != SAP_SUBSCRIPT {
		t.Errorf("stronger over base: got %d, want SAP_SUBSCRIPT(%d)", got, SAP_SUBSCRIPT)
	}
	// Entrante más débil -> SAP_VANISH (2)
	if got := EvaluateAbStatePriority(base, weaker); got != SAP_VANISH {
		t.Errorf("weaker over base: got %d, want SAP_VANISH(%d)", got, SAP_VANISH)
	}
	// Igual con Arg > 0 -> SAP_SUBSCRIPT (1) (refresh)
	if got := EvaluateAbStatePriority(base, base); got != SAP_SUBSCRIPT {
		t.Errorf("equal positive over base: got %d, want SAP_SUBSCRIPT(%d)", got, SAP_SUBSCRIPT)
	}
	// Todos iguales con Arg <= 0 -> SAP_VANISH (2) (verificado en 0x00591D1A..0x00591D23)
	if got := EvaluateAbStatePriority(allZero, allZero); got != SAP_VANISH {
		t.Errorf("allZero equal: got %d, want SAP_VANISH(%d)", got, SAP_VANISH)
	}
	// Distinto ActionIndex -> SAP_NORELATION (0) (coexisten)
	if got := EvaluateAbStatePriority(base, different); got != SAP_NORELATION {
		t.Errorf("different action index: got %d, want SAP_NORELATION(%d)", got, SAP_NORELATION)
	}
}

func TestFase29E_AslAbstateSet_DuplicateAndCrossIDPriority(t *testing.T) {
	_, skillCat, _, _ := loadFase29ETestEnv(t)

	// 1. Duplicate stacking (0x0040A3D6..0x0040A425)
	stackDef := &AbStateDef{ID: 100, InxName: "StaStackTest", Duplicate: 3}
	states := map[uint16]*ActiveAbState{
		100: {ID: 100, Name: "StaStackTest", Level: 1},
	}
	dec := CheckAndResolveAbStateSet(states, skillCat, stackDef, nil, 1)
	if dec.Result != SAP_SUBSCRIPT || dec.ResolvedStrength != 2 {
		t.Fatalf("Duplicate stack 1->2 failed: %+v", dec)
	}
	states[100].Level = 3
	dec = CheckAndResolveAbStateSet(states, skillCat, stackDef, nil, 1)
	if dec.Result != SAP_SUBSCRIPT || dec.ResolvedStrength != 3 {
		t.Fatalf("Duplicate cap at 3 failed: %+v", dec)
	}

	// 2. Mismo ID con fuerza menor -> SAP_VANISH
	noStackDef := &AbStateDef{ID: 101, InxName: "StaStrongTest", Duplicate: 0}
	states = map[uint16]*ActiveAbState{
		101: {ID: 101, Name: "StaStrongTest", Level: 5},
	}
	dec = CheckAndResolveAbStateSet(states, skillCat, noStackDef, nil, 2)
	if dec.Result != SAP_VANISH {
		t.Fatalf("Weaker strength on same ID should return SAP_VANISH, got %+v", dec)
	}

	// 3. Cruce entre distintos IDs con mismo (Type, SubType)
	subWeak := &SubAbStateDef{
		Type:    10,
		SubType: 1,
		Actions: [4]SubAbStateAction{{Index: SAA_ACPLUS, Arg: 15}},
	}
	subStrong := &SubAbStateDef{
		Type:    10,
		SubType: 1,
		Actions: [4]SubAbStateAction{{Index: SAA_ACPLUS, Arg: 40}},
	}
	states = map[uint16]*ActiveAbState{
		200: {ID: 200, StateType: 10, SubType: 1, Actions: subWeak.Actions},
	}
	strongDef := &AbStateDef{ID: 201, InxName: "StaACStrong"}
	dec = CheckAndResolveAbStateSet(states, skillCat, strongDef, subStrong, 1)
	if dec.Result != SAP_SUBSCRIPT || len(dec.ReplaceIDs) != 1 || dec.ReplaceIDs[0] != 200 {
		t.Fatalf("Stronger cross-ID should replace 200, got %+v", dec)
	}

	// Inverso: débil contra fuerte -> SAP_VANISH
	states = map[uint16]*ActiveAbState{
		201: {ID: 201, StateType: 10, SubType: 1, Actions: subStrong.Actions},
	}
	weakDef := &AbStateDef{ID: 200, InxName: "StaACWeak"}
	dec = CheckAndResolveAbStateSet(states, skillCat, weakDef, subWeak, 1)
	if dec.Result != SAP_VANISH {
		t.Fatalf("Weaker cross-ID should return SAP_VANISH, got %+v", dec)
	}

	// 4. Duración oficial con KeepTimeRatio + Empower + KeepTimeBuffUPRate
	durDef := &AbStateDef{ID: 202, KeepTimeRatio: 1500}
	gotDur := ComputeOfficialAbStateDuration(10*time.Second, durDef, 2000, 200, true)
	// 10s * 1.5 = 15s; + 2s = 17s; + 20% = 20.4s
	wantDur := 20400 * time.Millisecond
	if gotDur != wantDur {
		t.Errorf("ComputeOfficialAbStateDuration = %v, want %v", gotDur, wantDur)
	}
}

func TestFase29E_StateField_RefuseAndEnterLeave(t *testing.T) {
	_, skillCat, _, h := loadFase29ETestEnv(t)

	// Verificar rechazo real de StaHide en BH_Helga y BH_Cracker (StateField.shn, StateSet == 0)
	if !IsRefuseAbStateOnMap(skillCat, nil, "BH_Helga", "StaHide") {
		t.Fatalf("StateField.shn debe rechazar StaHide en BH_Helga")
	}
	if !IsRefuseAbStateOnMap(skillCat, nil, "BH_Cracker", "StaHide") {
		t.Fatalf("StateField.shn debe rechazar StaHide en BH_Cracker")
	}
	if IsRefuseAbStateOnMap(skillCat, nil, "Rou", "StaHide") {
		t.Fatalf("StateField.shn NO debe rechazar StaHide en Rou")
	}

	// Verificar integración directa en applyOneAbStateToPlayerWithContext
	helgaMap := NewZoneMap(100, "BH_Helga", "BH_Helga")
	helgaMap.handler = h
	p := makeFase29ETestPlayer(1, 10001, "Rogue", 500, 500)
	p.CurrentMap = helgaMap

	hideID, dur, hideDef, hideSub, ok := h.resolveAbStateInfo("StaHide", 1)
	if !ok {
		t.Fatalf("StaHide no encontrado en AbState.shn")
	}
	if h.applyOneAbStateToPlayerWithContext(p, p, hideID, "StaHide", 1, dur, true, hideDef, hideSub, EF_JUSTENCHANTHIDE, 0) {
		t.Fatalf("StaHide NO debe aplicarse en mapa BH_Helga (fm_IsRefuseAbstate)")
	}
	if p.HasAbState(hideID) {
		t.Fatalf("El jugador no debe tener StaHide activo en BH_Helga")
	}

	// Verificar StateSet == 1 al entrar y limpiar al salir
	crackerMap := NewZoneMap(101, "BH_Cracker", "BH_Cracker")
	crackerMap.handler = h
	p.CurrentMap = crackerMap
	applied := h.ApplyStateFieldOnMapEnter(p, crackerMap, "BH_Cracker")
	if applied == 0 {
		t.Logf("StateField.shn entries for bh_cracker: %+v", skillCat.StateFieldsByMap["bh_cracker"])
	} else {
		cleared := h.ClearStateFieldOnMapLeave(p, crackerMap)
		if cleared != applied {
			t.Errorf("ClearStateFieldOnMapLeave cleared %d, want %d", cleared, applied)
		}
	}
}

func TestFase29E_MapBuff_EnterAndLeave(t *testing.T) {
	_, skillCat, _, h := loadFase29ETestEnv(t)

	entries := skillCat.MapBuffsByMap["tower01"]
	if len(entries) == 0 {
		t.Fatalf("MapBuff.shn debe contener entradas para Tower01")
	}

	towerMap := NewZoneMap(200, "Tower01", "Tower01")
	towerMap.handler = h
	p := makeFase29ETestPlayer(2, 10002, "Climber", 500, 500)
	p.CurrentMap = towerMap

	applied := h.ApplyMapBuffsOnMapEnter(p, towerMap, "Tower01", entries[0].ModeIDLv)
	if applied == 0 {
		t.Fatalf("ApplyMapBuffsOnMapEnter en Tower01 debe aplicar al menos 1 MapBuff (entry=%+v)", entries[0])
	}

	abDef := skillCat.LookupAbState(entries[0].AbStateIDX)
	if abDef == nil || !p.HasAbState(abDef.ID) {
		t.Fatalf("El jugador debe tener el MapBuff %s activo en Tower01", entries[0].AbStateIDX)
	}
	if !p.GetAbState(abDef.ID).FromMapBuff {
		t.Errorf("El estado aplicado por MapBuff.shn debe tener FromMapBuff=true")
	}

	cleared := h.ClearMapBuffsOnMapLeave(p, towerMap)
	if cleared != applied {
		t.Errorf("ClearMapBuffsOnMapLeave removió %d, esperaba %d", cleared, applied)
	}
	if p.HasAbState(abDef.ID) {
		t.Errorf("El MapBuff %s debe haberse removido al salir de Tower01", entries[0].AbStateIDX)
	}
}

func TestFase29E_StateMob_SpawnAndDeath(t *testing.T) {
	_, skillCat, mobCat, h := loadFase29ETestEnv(t)

	rules := skillCat.StateMobsByTarget["bh_karatemplerac"]
	if len(rules) == 0 {
		t.Fatalf("StateMob.shn debe contener regla para BH_KaraTemplerAC")
	}

	zMap := NewZoneMap(300, "BH_Helga", "BH_Helga")
	zMap.handler = h
	zMap.dataStore = h.dataStore
	zMap.mobCatalog = mobCat

	helgaTmpl := mobCat.LookupTemplate(rules[0].ConditionMobInx)
	templarTmpl := mobCat.LookupTemplate(rules[0].TargetMobInx)
	if helgaTmpl == nil || templarTmpl == nil {
		t.Fatalf("Templates faltantes en MobInfo.shn: cond=%q (%v) target=%q (%v)",
			rules[0].ConditionMobInx, helgaTmpl != nil, rules[0].TargetMobInx, templarTmpl != nil)
	}

	helga := zMap.SpawnMobFromTemplate(helgaTmpl, 1000, 1000, 0, "", 0, false)
	templar := zMap.SpawnMobFromTemplate(templarTmpl, 1200, 1000, 0, "", 0, false)

	abDef := skillCat.LookupAbState(rules[0].AbStateInx)
	if abDef == nil {
		t.Fatalf("AbState %s no encontrado en AbState.shn", rules[0].AbStateInx)
	}

	templar.mu.RLock()
	st := templar.ActiveStates[abDef.ID]
	templar.mu.RUnlock()
	if st == nil {
		t.Fatalf("Al spawnear %s con %s vivo, debe aplicarse %s", templar.InxName, helga.InxName, rules[0].AbStateInx)
	}
	if st.Level != rules[0].Strength {
		t.Errorf("Strength aplicado = %d, want %d", st.Level, rules[0].Strength)
	}

	// Al morir BH_Helga, se remueve el AbState de BH_KaraTemplerAC
	helga.IsDead = true
	removed := h.EvaluateStateMobOnDeath(zMap, helga)
	if removed == 0 {
		t.Fatalf("EvaluateStateMobOnDeath debe remover %s de %s al morir %s", rules[0].AbStateInx, templar.InxName, helga.InxName)
	}
	templar.mu.RLock()
	_, stillHas := templar.ActiveStates[abDef.ID]
	templar.mu.RUnlock()
	if stillHas {
		t.Errorf("%s no debe conservar %s tras morir %s", templar.InxName, rules[0].AbStateInx, helga.InxName)
	}
}

func TestFase29E_GroupAbState_And_MobAbStateDropSetting(t *testing.T) {
	_, skillCat, mobCat, _ := loadFase29ETestEnv(t)

	if len(skillCat.GroupAbStates) == 0 {
		t.Fatalf("GroupAbState.shn debe estar cargado")
	}

	// Tomar un grupo real de GroupAbState.shn y verificar resolución
	var sampleGroup string
	var sampleEntry GroupAbStateEntry
	for k, list := range skillCat.GroupAbStates {
		if len(list) > 0 {
			sampleGroup = k
			sampleEntry = list[0]
			break
		}
	}
	if !skillCat.IsAbStateInGroup(sampleGroup, sampleEntry.AbStateIDX, int(sampleEntry.Strength)) {
		t.Fatalf("IsAbStateInGroup(%q, %q, %d) debe ser true", sampleGroup, sampleEntry.AbStateIDX, sampleEntry.Strength)
	}

	// Verificar MobAbStateDropSetting.shn con GroupAbStateIDX
	testMob := &ZoneMonster{
		InxName: "GroupDropTestMob",
		ActiveStates: map[uint16]*ActiveAbState{
			55: {ID: 55, Name: sampleEntry.AbStateIDX, Level: int(sampleEntry.Strength) + 1},
		},
	}
	customMobCat := &MobCatalog{
		AbStateDropSettings: map[string][]MobAbStateDropEntry{
			"groupdroptestmob": {
				{MobInx: "GroupDropTestMob", ABStateInx: sampleGroup, DropType: 0, MaxCount: 2},
			},
		},
	}
	if bonus := testMob.EvalAbStateDropBonusWithSkillCatalog(customMobCat, skillCat); bonus != 1 {
		t.Errorf("EvalAbStateDropBonusWithSkillCatalog con GroupAbStateIDX = %d, want 1", bonus)
	}

	// Verificar reglas reales cargadas de MobAbStateDropSetting.shn
	if len(mobCat.AbStateDropSettings) == 0 {
		t.Fatalf("MobAbStateDropSetting.shn debe tener reglas cargadas")
	}
}

func TestFase29E_PlayerResistances(t *testing.T) {
	p := makeFase29ETestPlayer(3, 10003, "Paladin", 500, 500)
	p.AddAbState(&ActiveAbState{
		ID:            10,
		ResistPoison:  600,
		ResistDisease: 1000,
		ResistCurse:   400,
		ResistGTI:     750,
		ResistSpeed:   500,
	})
	p.RecalculateAbStateStats()

	if p.AbResistPoison != 600 || p.AbResistDisease != 1000 || p.AbResistCurse != 400 || p.AbResistGTI != 750 || p.AbResistSpeed != 500 {
		t.Fatalf("RecalculateAbStateStats resistencias incorrectas: Psn=%d Dss=%d Cur=%d GTI=%d Spd=%d",
			p.AbResistPoison, p.AbResistDisease, p.AbResistCurse, p.AbResistGTI, p.AbResistSpeed)
	}

	rngLow := func(int) int { return 300 }  // < 400, 500, 600, 750
	rngHigh := func(int) int { return 800 } // >= 400, 500, 600, 750

	poisonDef := &AbStateDef{DispelIndex: DA_POISON}
	diseaseDef := &AbStateDef{DispelIndex: DA_DISEASE}
	curseDef := &AbStateDef{DispelIndex: DA_CURSE}
	gtiDef := &AbStateDef{DispelIndex: DA_DEBUFF, SubDispelIndex: SDA_GTIRESIST}
	speedDef := &AbStateDef{DispelIndex: DA_DEBUFF, SubDispelIndex: SDA_MOVESPEED}
	buffDef := &AbStateDef{DispelIndex: DA_GOOD}

	if !CheckPlayerAbStateResist(p, poisonDef, rngLow) || CheckPlayerAbStateResist(p, poisonDef, rngHigh) {
		t.Errorf("DA_POISON resist check falló")
	}
	if !CheckPlayerAbStateResist(p, diseaseDef, rngHigh) {
		t.Errorf("DA_DISEASE con 1000 permille siempre debe resistir")
	}
	if !CheckPlayerAbStateResist(p, curseDef, rngLow) || CheckPlayerAbStateResist(p, curseDef, rngHigh) {
		t.Errorf("DA_CURSE resist check falló")
	}
	if !CheckPlayerAbStateResist(p, gtiDef, rngLow) || CheckPlayerAbStateResist(p, gtiDef, rngHigh) {
		t.Errorf("SDA_GTIRESIST resist check falló")
	}
	if !CheckPlayerAbStateResist(p, speedDef, rngLow) || CheckPlayerAbStateResist(p, speedDef, rngHigh) {
		t.Errorf("SDA_MOVESPEED resist check falló")
	}
	if CheckPlayerAbStateResist(p, buffDef, rngLow) {
		t.Errorf("DA_GOOD nunca debe resistirse")
	}
}

func TestFase29E_Auras_PartyState1To5_GldAca_WedCpl_AndProximity(t *testing.T) {
	_, skillCat, _, h := loadFase29ETestEnv(t)

	zMap := NewZoneMap(400, "Rou", "Rou")
	zMap.handler = h

	holder := makeFase29ETestPlayer(10, 10010, "Cleric", 1000, 1000)
	holder.GuildAcademyID = 77
	holder.CouplePartnerCharID = 12
	mate := makeFase29ETestPlayer(11, 10011, "AcademyMate", 1100, 1000)
	mate.GuildAcademyID = 77
	partner := makeFase29ETestPlayer(12, 10012, "Partner", 1150, 1000)
	farMate := makeFase29ETestPlayer(13, 10013, "FarMate", 5000, 5000)
	farMate.GuildAcademyID = 77

	zMap.AddPlayer(holder)
	zMap.AddPlayer(mate)
	zMap.AddPlayer(partner)
	zMap.AddPlayer(farMate)

	// Verificar selección de escalón oficial AbnormalStatePartyEnchant::ase_Routine (0x0040EDEB..0x0040EE0B):
	// con 2 destinatarios (holder + mate en rango), selecciona el escalón PartyStates[1] (StaBlessing) sin apilar PartyState1+2 simultáneamente.
	ps1 := skillCat.LookupAbState("StaMentalShout")
	ps2 := skillCat.LookupAbState("StaBlessing")
	if ps1 == nil || ps2 == nil {
		t.Fatalf("Estados base StaMentalShout / StaBlessing no encontrados en AbState.shn")
	}
	gldAcaAura := &AbStateDef{
		ID:                 700,
		InxName:            "StaGldAcaAuraTest",
		PartyStates:        [5]string{"StaMentalShout", "StaBlessing", "-", "-", "-"},
		PartyRange:         500,
		PartyEnchantNumber: 2,
	}
	if !h.ApplyAuraAbStates(holder, holder, gldAcaAura, 1, 30*time.Second) {
		t.Fatalf("ApplyAuraAbStates(GldAca) debe retornar true")
	}
	if !holder.HasAbState(ps2.ID) || holder.HasAbState(ps1.ID) {
		t.Errorf("holder con 2 miembros en rango debe recibir únicamente el escalón PartyState2 (ps2=%v ps1=%v)", holder.HasAbState(ps2.ID), holder.HasAbState(ps1.ID))
	}
	if !mate.HasAbState(ps2.ID) || mate.HasAbState(ps1.ID) {
		t.Errorf("mate en rango debe recibir únicamente el escalón PartyState2 (ps2=%v ps1=%v)", mate.HasAbState(ps2.ID), mate.HasAbState(ps1.ID))
	}
	if farMate.HasAbState(ps2.ID) || farMate.HasAbState(ps1.ID) {
		t.Errorf("farMate fuera de PartyRange NO debe recibir aura")
	}

	// Verificar variante WedCpl
	wedAura := &AbStateDef{
		ID:          701,
		InxName:     "StaWedCplAuraTest",
		PartyStates: [5]string{"StaBlessing", "-", "-", "-", "-"},
		PartyRange:  500,
	}
	if !h.ApplyAuraAbStates(holder, holder, wedAura, 1, 30*time.Second) {
		t.Fatalf("ApplyAuraAbStates(WedCpl) debe retornar true")
	}
	if !partner.HasAbState(ps2.ID) {
		t.Errorf("partner WedCpl en rango debe recibir el aura")
	}

	// Alejar a mate fuera de rango -> TickAuraProximity debe limpiar el estado de aura
	mate.Char.XPos = 9000
	mate.Char.YPos = 9000
	h.TickAuraProximity(zMap, time.Now())
	if mate.HasAbState(ps1.ID) || mate.HasAbState(ps2.ID) {
		t.Errorf("TickAuraProximity debe remover estados de aura cuando el aliado sale de rango")
	}
}

func TestFase29E_12AbnormalStateElements_AndCasterSnapshot(t *testing.T) {
	cases := []struct {
		name  string
		abDef *AbStateDef
		sub   *SubAbStateDef
		want  AbnormalStateElementKind
	}{
		{"Normal", &AbStateDef{InxName: "StaNormal"}, &SubAbStateDef{Actions: [4]SubAbStateAction{{Index: SAA_WCPLUS, Arg: 10}}}, ASE_Normal},
		{"Party", &AbStateDef{InxName: "StaMentalShoutMain", PartyStates: [5]string{"StaMentalShout"}}, nil, ASE_Party},
		{"GldAca", &AbStateDef{InxName: "StaGldAcaBuff", PartyStates: [5]string{"StaMentalShout"}}, nil, ASE_GldAca},
		{"WedCpl", &AbStateDef{InxName: "StaWedCplBuff", PartyStates: [5]string{"StaMentalShout"}}, nil, ASE_WedCpl},
		{"Recover", &AbStateDef{InxName: "StaRecover"}, &SubAbStateDef{Actions: [4]SubAbStateAction{{Index: SAA_TICK, Arg: 2000}, {Index: SAA_CONHEAL, Arg: 50}}}, ASE_Recover},
		{"ReinforcedMove", &AbStateDef{InxName: "StaDash"}, &SubAbStateDef{Type: 20, Actions: [4]SubAbStateAction{{Index: SAA_SPEEDRATE, Arg: 200}}}, ASE_ReinforcedMove},
		{"RestCount", &AbStateDef{InxName: "StaSpellProtect"}, &SubAbStateDef{Actions: [4]SubAbStateAction{{Index: SAA_IGNOREHITS, Arg: 3}}}, ASE_RestCount},
		{"Tick", &AbStateDef{InxName: "StaPoison"}, &SubAbStateDef{Actions: [4]SubAbStateAction{{Index: SAA_TICK, Arg: 2000}, {Index: SAA_DOTDAMAGE, Arg: 40}}}, ASE_Tick},
		{"EachTick", &AbStateDef{InxName: "StaAreaDot"}, &SubAbStateDef{Actions: [4]SubAbStateAction{{Index: SAA_TICK, Arg: 1000}, {Index: SAA_AREA, Arg: 300}}}, ASE_EachTick},
		{"Hide", &AbStateDef{InxName: "StaHide", DispelIndex: DA_HIDE}, &SubAbStateDef{Actions: [4]SubAbStateAction{{Index: SAA_HIDEENEMY, Arg: 1}}}, ASE_Hide},
		{"Polymorph", &AbStateDef{InxName: "StaPoly"}, &SubAbStateDef{Actions: [4]SubAbStateAction{{Index: SAA_METASKIN, Arg: 9326}}}, ASE_Polymorph},
		{"RestCountHPRate", &AbStateDef{InxName: "StaHPShieldCount"}, &SubAbStateDef{Actions: [4]SubAbStateAction{{Index: SAA_SHIELDRATE, Arg: 250}, {Index: SAA_COUNT, Arg: 2}}}, ASE_RestCountHPRate},
	}

	seen := make(map[AbnormalStateElementKind]bool)
	for _, tc := range cases {
		got := ResolveAbnormalStateElementKind(tc.abDef, tc.sub)
		if got != tc.want {
			t.Errorf("%s: ResolveAbnormalStateElementKind = %s (%d), want %s (%d)", tc.name, got, got, tc.want, tc.want)
		}
		if got.String() != tc.name {
			t.Errorf("%s: String() = %q, want %q", tc.name, got.String(), tc.name)
		}
		seen[got] = true
	}
	if len(seen) != 12 {
		t.Fatalf("Se esperaban los 12 ciclos de vida AbnormalStateElement*, got %d", len(seen))
	}

	// Verificar ciclo de vida OnSet + OnHitReceived en RestCountHPRate y Hide
	stHP := &ActiveAbState{
		Actions: [4]SubAbStateAction{{Index: SAA_SHIELDRATE, Arg: 250}, {Index: SAA_COUNT, Arg: 2}},
	}
	applySubAbStateActions(stHP, stHP.Actions, 1000)
	lcHP := AbnormalStateElementLifecycle{Kind: ASE_RestCountHPRate}
	lcHP.OnSet(stHP, 1000)
	if stHP.ShieldHP != 250 || stHP.RestCount != 2 {
		t.Fatalf("RestCountHPRate OnSet: ShieldHP=%d RestCount=%d, want 250/2", stHP.ShieldHP, stHP.RestCount)
	}
	if lcHP.OnHitReceived(stHP) {
		t.Errorf("Primer golpe no debe agotar RestCount=2")
	}
	if !lcHP.OnHitReceived(stHP) {
		t.Errorf("Segundo golpe debe agotar RestCount=2")
	}

	stHide := &ActiveAbState{}
	lcHide := AbnormalStateElementLifecycle{Kind: ASE_Hide}
	lcHide.OnSet(stHide, 1000)
	if !stHide.IsHide || !lcHide.OnHitReceived(stHide) {
		t.Errorf("Hide OnSet debe activar IsHide y OnHitReceived debe romper sigilo")
	}

	// Verificar snapshot de CasterHandle / CasterLevel / CasterAttackPower
	_, _, _, h := loadFase29ETestEnv(t)
	caster := makeFase29ETestPlayer(20, 10020, "Mage", 500, 500)
	caster.Char.Level = 85
	caster.EquipMaxMA = 420
	target := makeFase29ETestPlayer(21, 10021, "Target", 550, 500)

	abID, dur, abDef, sub, ok := h.resolveAbStateInfo("StaBlessing", 1)
	if !ok {
		t.Fatalf("StaBlessing no encontrado")
	}
	if !h.applyOneAbStateToPlayerWithContext(caster, target, abID, "StaBlessing", 1, dur, true, abDef, sub, EF_JUSTENCHANTBATTLEOBJECT, 0) {
		t.Fatalf("applyOneAbStateToPlayerWithContext falló")
	}
	appliedSt := target.GetAbState(abID)
	if appliedSt == nil || appliedSt.CasterHandle != caster.MapObjectID || appliedSt.CasterLevel != 85 || appliedSt.CasterAttackPower < 420 {
		t.Errorf("Caster snapshot incorrecto: %+v", appliedSt)
	}
}
