package zone

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/iFeddy/XelionCore/pkg/data/classparam"
	"github.com/iFeddy/XelionCore/pkg/data/item"
	"github.com/iFeddy/XelionCore/pkg/data/shn"
	"github.com/iFeddy/XelionCore/pkg/database"
)

func loadFase29CTestDataStore(t *testing.T) *DataStore {
	t.Helper()
	dataDir := filepath.Join("..", "..", "..", "data")
	tables := make(map[string]*shn.File)
	names := []string{
		"ActiveSkill", "ActiveSkillInfoServer", "ActiveSkillView",
		"PassiveSkill", "PassiveSkillView", "PSkillSetAbstate",
		"ActiveSkillGroup", "Abstate", "SubAbstate", "AbStateSaveTypeInfo",
		"ItemInfo", "SingleData", "DamageLvGapPVE", "DamageLvGapEVP", "DamageLvGapPVP",
	}
	for _, n := range names {
		f, err := shn.ReadFile(filepath.Join(dataDir, n+".shn"))
		if err != nil {
			t.Fatalf("failed to load %s.shn: %v", n, err)
		}
		tables[n] = f
	}
	itemStore := item.NewStore()
	if err := itemStore.LoadItemInfoFromSHN(tables["ItemInfo"]); err != nil {
		t.Fatalf("LoadItemInfoFromSHN failed: %v", err)
	}
	singleData := make(map[string]uint16, len(tables["SingleData"].Rows))
	for i := range tables["SingleData"].Rows {
		r := &tables["SingleData"].Rows[i]
		singleData[stringToLowerTrim(r.GetString("SingleDataIDX"))] = r.GetUint16("SingleDataValue")
	}
	ds := &DataStore{
		SHNTables:       tables,
		ActiveSkillSHN:  tables["ActiveSkill"],
		PassiveSkillSHN: tables["PassiveSkill"],
		ItemStore:       itemStore,
		SingleData:      singleData,
	}
	ds.SkillCatalog = BuildSkillCatalog(ds)
	return ds
}

func stringToLowerTrim(s string) string {
	out := make([]byte, 0, len(s))
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == ' ' || c == '\t' || c == '\r' || c == '\n' {
			continue
		}
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		out = append(out, c)
	}
	return string(out)
}

// TestFase29C_MasteryTablesStaffVsSword verifica las tablas 0x008BEA40/0x008BEA98 y la separación MA vs WC.
func TestFase29C_MasteryTablesStaffVsSword(t *testing.T) {
	ds := loadFase29CTestDataStore(t)

	// Buscar un Sword1 (wt=1, twoHand=false) y un Staff2 (wt=3, twoHand=true) reales en ItemInfo.shn
	var sword1ID, staff2ID uint16
	for i := range ds.SHNTables["ItemInfo"].Rows {
		r := &ds.SHNTables["ItemInfo"].Rows[i]
		wt := r.GetByte("WeaponType")
		th := r.GetByte("TwoHand") != 0
		id := r.GetUint16("ID")
		if sword1ID == 0 && wt == 1 && !th {
			sword1ID = id
		}
		if staff2ID == 0 && wt == 3 && th {
			staff2ID = id
		}
		if sword1ID != 0 && staff2ID != 0 {
			break
		}
	}
	if sword1ID == 0 || staff2ID == 0 {
		t.Fatalf("expected real Sword1 (%d) and Staff2 (%d) in ItemInfo.shn", sword1ID, staff2ID)
	}

	// Pasiva sintética de maestría con valores distintos por slot para verificar el enrutamiento exacto
	const synthID uint16 = 950
	ds.SkillCatalog.PassivesByID[synthID] = &PassiveSkillDef{
		ID:            synthID,
		DBID:          PassiveSkillIDOffset + synthID,
		InxName:       "TestMastery950",
		WeaponMastery: 1,
		MstRt:         [12]int{0, 120, 0, 0, 0, 0, 0, 0, 0, 180, 0, 0}, // [1]=Sword1=120, [9]=Staff2=180
		MstPl:         [12]int{0, 35, 0, 0, 0, 0, 0, 0, 0, 55, 0, 0},   // [1]=Sword1=35,  [9]=Staff2=55
	}

	p := &ZonePlayer{
		Char: &database.Character{
			Level:  50,
			Equips: map[byte]uint16{Slot_Weapon: sword1ID},
		},
		LevelParam: classparam.LevelParam{Strength: 100, Intelligence: 100},
		LearnedSkills: map[uint16]*database.CharacterSkill{
			PassiveSkillIDOffset + synthID: {SkillNo: PassiveSkillIDOffset + synthID, SkillLevel: 1},
		},
	}

	// 1. Con Sword1 -> bono va a WC, NO a MA
	p.RecalculatePassiveStats(ds)
	if p.PassiveStats.WeaponWCFlat != 35 || p.PassiveStats.WeaponWCRate != 120 {
		t.Fatalf("Sword1 mastery expected WCFlat=35 WCRate=120, got flat=%d rate=%d",
			p.PassiveStats.WeaponWCFlat, p.PassiveStats.WeaponWCRate)
	}
	if p.PassiveStats.WeaponMAFlat != 0 || p.PassiveStats.WeaponMARate != 0 {
		t.Fatalf("Sword1 mastery must not touch MA, got MAFlat=%d MARate=%d",
			p.PassiveStats.WeaponMAFlat, p.PassiveStats.WeaponMARate)
	}
	// Verificar impacto en ROERawMinWC: (100 + 35) * (1000 + 120) / 1000 = 151
	if got := p.ROERawMinWC(); got != 151 {
		t.Fatalf("ROERawMinWC with Sword1 mastery expected 151, got %d", got)
	}

	// 2. Cambiar arma a Staff2 -> bono va a MA, NO a WC
	p.Char.Equips[Slot_Weapon] = staff2ID
	p.RecalculatePassiveStats(ds)
	if p.PassiveStats.WeaponMAFlat != 55 || p.PassiveStats.WeaponMARate != 180 {
		t.Fatalf("Staff2 mastery expected MAFlat=55 MARate=180, got flat=%d rate=%d",
			p.PassiveStats.WeaponMAFlat, p.PassiveStats.WeaponMARate)
	}
	if p.PassiveStats.WeaponWCFlat != 0 || p.PassiveStats.WeaponWCRate != 0 {
		t.Fatalf("Staff2 mastery must not touch WC, got WCFlat=%d WCRate=%d",
			p.PassiveStats.WeaponWCFlat, p.PassiveStats.WeaponWCRate)
	}
	// Verificar impacto en ROERawMinMA: (100 + 55) * (1000 + 180) / 1000 = 182
	if got := p.ROERawMinMA(); got != 182 {
		t.Fatalf("ROERawMinMA with Staff2 mastery expected 182, got %d", got)
	}

	// 3. Verificar tabla estática para DSword(17), Claw(18), Sword2(21, TwoHand) y quirk TwoHand+wt=1
	psTable := &PassiveSkillDef{
		MstRtTmp: 7,
		MstPlTmp: 9,
		MstRt:    [12]int{0, 11, 22, 33, 44, 55, 66, 77, 88, 99, 101, 111},
		MstPl:    [12]int{0, 12, 23, 34, 45, 56, 67, 78, 89, 100, 102, 112},
	}
	if rt, pl := ResolvePassiveMasteryValues(psTable, 17, false); rt != 111 || pl != 112 {
		t.Fatalf("DSword (wt=17) expected (111,112), got (%d,%d)", rt, pl)
	}
	if rt, pl := ResolvePassiveMasteryValues(psTable, 18, false); rt != 101 || pl != 102 {
		t.Fatalf("Claw (wt=18) expected (101,102), got (%d,%d)", rt, pl)
	}
	if rt, pl := ResolvePassiveMasteryValues(psTable, 21, true); rt != 33 || pl != 34 {
		t.Fatalf("Sword2 (wt=21, 2H) expected (33,34), got (%d,%d)", rt, pl)
	}
	if rt, pl := ResolvePassiveMasteryValues(psTable, 1, true); rt != 9 || pl != 9 {
		t.Fatalf("Quirk 0x00444F3B (wt=1, 2H) expected MstPlTmp (9,9), got (%d,%d)", rt, pl)
	}
}

// TestFase29C_AllPassiveColumns verifica Intel, TB, MaxSP, MaxLP, SPRecover, CastingTime, KeepTimeBuffUPRate, etc.
func TestFase29C_AllPassiveColumns(t *testing.T) {
	ds := loadFase29CTestDataStore(t)

	const synthID uint16 = 951
	ds.SkillCatalog.PassivesByID[synthID] = &PassiveSkillDef{
		ID:                  synthID,
		DBID:                PassiveSkillIDOffset + synthID,
		InxName:             "TestAllCols951",
		SPRecover:           18,
		TB:                  25,
		MaxSP:               150,
		MaxLP:               40,
		Intel:               12,
		CastingTimeRate:     850,
		MACriRate:           75,
		WCRateUp:            50,
		MARateUp:            80,
		HealUpRate:          120,
		KeepTimeBuffUPRate:  200, // +20% duración de buffs (global: ActiveSkillGroupInx == 0)
		CriDmgUpRate:        300,
		ActiveSkillGroupInx: 0,
		DMGMinusRate:        150,
	}
	const synthGrpID uint16 = 952
	ds.SkillCatalog.PassivesByID[synthGrpID] = &PassiveSkillDef{
		ID:                  synthGrpID,
		DBID:                PassiveSkillIDOffset + synthGrpID,
		InxName:             "SynthGroupPassive",
		ActiveSkillGroupInx: 42,
		HealUpRate:          250, // acotado a grupo 42 (NO debe pisar global HealUpRate=120)
	}

	p := &ZonePlayer{
		Char: &database.Character{Level: 50, CurHP: 1000, CurSP: 500},
		LevelParam: classparam.LevelParam{
			Strength:     50,
			Dexterity:    40,
			Intelligence: 60,
			MentalPower:  30,
			MaxHP:        1000,
			MaxSP:        500,
		},
		BaseLP: 100,
		LearnedSkills: map[uint16]*database.CharacterSkill{
			PassiveSkillIDOffset + synthID:    {SkillNo: PassiveSkillIDOffset + synthID, SkillLevel: 1},
			PassiveSkillIDOffset + synthGrpID: {SkillNo: PassiveSkillIDOffset + synthGrpID, SkillLevel: 1},
		},
	}

	p.RecalculatePassiveStats(ds)

	if p.EffectiveInt() != 72 {
		t.Fatalf("EffectiveInt expected 60+12=72, got %d", p.EffectiveInt())
	}
	if p.EffectiveTB() != 65 {
		t.Fatalf("EffectiveTB expected 40+25=65, got %d", p.EffectiveTB())
	}
	if p.EffectiveMaxSP() != 650 {
		t.Fatalf("EffectiveMaxSP expected 500+150=650, got %d", p.EffectiveMaxSP())
	}
	if p.MaxLP != 140 {
		t.Fatalf("MaxLP expected 100+40=140, got %d", p.MaxLP)
	}
	if p.PassiveStats.SPRecover != 18 || p.PassiveStats.CastingTimeRate != 850 ||
		p.PassiveStats.MACriRate != 75 || p.PassiveStats.HealUpRate != 120 ||
		p.PassiveStats.KeepTimeBuffUPRate != 200 || p.PassiveStats.CriDmgUpRate != 300 ||
		p.PassiveStats.DMGMinusRate != 150 {
		t.Fatalf("unexpected PassiveStats values: %+v", p.PassiveStats)
	}
	if p.PassiveStats.ActiveSkillGroups[42] != synthGrpID {
		t.Fatalf("expected ActiveSkillGroups[42] == %d, got %v", synthGrpID, p.PassiveStats.ActiveSkillGroups)
	}

	// Verificar KeepTimeBuffUPRate (+20%) aplicado al lanzar un buff real (DispelIndex == DA_GOOD, sin aura ni KeepTimeRatio)
	h := &Handler{dataStore: ds}
	var buffName string
	var baseDurMs int
	for _, ab := range ds.SkillCatalog.AbStateByIndex {
		if ab == nil || !IsAbStateDefBuff(ab) || ab.DispelIndex != DA_GOOD || ab.HasPartyAura() || ab.KeepTimeRatio != 0 {
			continue
		}
		if sub := ds.SkillCatalog.LookupSubAbState(ab.SubAbState, 1); sub != nil && sub.KeepTimeMs >= 5000 {
			buffName = ab.InxName
			baseDurMs = sub.KeepTimeMs
			break
		}
	}
	if buffName == "" {
		t.Fatal("could not find a real buff AbState in Abstate.shn")
	}
	sk := &SkillDef{
		AbStates: [4]SkillAbStateEntry{
			{Name: buffName, Strength: 1, SucRate: 1000},
		},
	}
	if !h.applySkillAbStatesToPlayerWithCaster(p, p, sk, 0) {
		t.Fatal("expected applySkillAbStatesToPlayerWithCaster to apply buff")
	}
	abDef := ds.SkillCatalog.LookupAbState(buffName)
	st := p.ActiveStates[abDef.ID]
	expectedDur := time.Duration(baseDurMs)*time.Millisecond + time.Duration((int64(baseDurMs)*int64(time.Millisecond)*200)/1000)
	if st == nil || st.Duration != expectedDur {
		t.Fatalf("KeepTimeBuffUPRate expected duration %v, got %v", expectedDur, st)
	}
}

// TestFase29C_ChangeByConditionParam verifica cbcp_SetCondition, cbcp_MakeParam, cbcp_GetValue y cbcp_GetValue_Index.
func TestFase29C_ChangeByConditionParam(t *testing.T) {
	ds := loadFase29CTestDataStore(t)

	const synthID uint16 = 952
	ds.SkillCatalog.PassivesByID[synthID] = &PassiveSkillDef{
		ID:             synthID,
		DBID:           PassiveSkillIDOffset + synthID,
		InxName:        "TestCBCP952",
		HpDownDamegeUp: 100, // +10% por cada escalón de 200 (20% HP perdido)
		DownDamegeHp:   200,
		HpDownAcUp:     150, // +15% AC/MR por cada escalón de 250 (25% HP perdido)
		DownAcHp:       250,
		MoveTBUpPlus:   40, // +40 TB al moverse
	}

	p := &ZonePlayer{
		Char: &database.Character{Level: 50, CurHP: 1000},
		LevelParam: classparam.LevelParam{
			Strength:     100,
			Constitution: 100,
			Dexterity:    50,
			Intelligence: 100,
			MentalPower:  100,
			MaxHP:        1000,
		},
		MaxHP: 1000,
		LearnedSkills: map[uint16]*database.CharacterSkill{
			PassiveSkillIDOffset + synthID: {SkillNo: PassiveSkillIDOffset + synthID, SkillLevel: 1},
		},
	}

	p.RecalculatePassiveStats(ds)

	// 1. HpDownDamegeUp (base MinWC=100, cond=200, chg=100):
	//    100% HP (lost=0 -> idx=0) => 0
	//    50% HP (lost=500 -> idx=500/200=2) => (100 * 2 * 100) / 1000 = 20
	//    10% HP (lost=900 -> idx=900/200=4) => (100 * 4 * 100) / 1000 = 40
	if got := p.PassiveStats.CondMinWCBonus(1000, 1000); got != 0 {
		t.Fatalf("CondMinWCBonus at 100%% HP expected 0, got %d", got)
	}
	if got := p.PassiveStats.CondMinWCBonus(500, 1000); got != 20 {
		t.Fatalf("CondMinWCBonus at 50%% HP expected 20, got %d", got)
	}
	if got := p.PassiveStats.CondMinWCBonus(100, 1000); got != 40 {
		t.Fatalf("CondMinWCBonus at 10%% HP expected 40, got %d", got)
	}

	// Verificar integración en roeCalcAttackPower
	p.Char.CurHP = 1000
	atkFull := roeCalcAttackPower(ROENormalPY, ROEArg{Attacker: p, RandFn: func(int) int { return 0 }}, ds)
	p.Char.CurHP = 500
	atkHalf := roeCalcAttackPower(ROENormalPY, ROEArg{Attacker: p, RandFn: func(int) int { return 0 }}, ds)
	if atkHalf != atkFull+20 {
		t.Fatalf("roeCalcAttackPower expected +20 at 50%% HP: full=%.1f half=%.1f", atkFull, atkHalf)
	}

	// 2. HpDownAcUp (base AC=100, cond=250, chg=150):
	//    50% HP (lost=500 -> idx=2) => (100 * 2 * 150) / 1000 = 30
	p.Char.CurHP = 1000
	defFull := roeCalcDefendPower(ROENormalPY, ROEArg{Defender: p})
	p.Char.CurHP = 500
	defHalf := roeCalcDefendPower(ROENormalPY, ROEArg{Defender: p})
	if defHalf != defFull+30 {
		t.Fatalf("roeCalcDefendPower expected +30 at 50%% HP: full=%.1f half=%.1f", defFull, defHalf)
	}

	// 3. MoveTBUpPlus (+40 TB solo cuando IsMoving == true)
	if got := p.PassiveStats.CondMoveTBBonus(); got != 40 {
		t.Fatalf("CondMoveTBBonus expected 40, got %d", got)
	}
	attacker := &ZoneMonster{Level: 50, TH: 50}
	p.IsMoving = false
	hrStand, _, _ := ROECalcHitRate(ROENormalPY, ROEArg{Attacker: attacker, Defender: p}, ds)
	p.IsMoving = true
	hrMove, _, _ := ROECalcHitRate(ROENormalPY, ROEArg{Attacker: attacker, Defender: p}, ds)
	if hrMove >= hrStand {
		t.Fatalf("expected MoveTBUpPlus to lower hit rate while moving: stand=%d move=%d", hrStand, hrMove)
	}
}

// TestFase29C_DecreaseDmgPassiveSkill_RangeAndAngle verifica so_ply_DecreaseDmgPassiveSkill (0x005651E0).
func TestFase29C_DecreaseDmgPassiveSkill_RangeAndAngle(t *testing.T) {
	ds := loadFase29CTestDataStore(t)

	// Verificar que SingleData.shn carga DMG_MinusArea == 300
	if area, ok := ds.GetSingleData("DMG_MinusArea"); !ok || area != 300 {
		t.Fatalf("SingleData.shn DMG_MinusArea expected 300, got (%d, %v)", area, ok)
	}

	defender := &ZonePlayer{
		Char:         &database.Character{XPos: 1000, YPos: 1000},
		PassiveStats: PassiveParamContainer{Computed: true, DMGMinusRate: 200}, // -20%
	}

	// 1. Atacante jugador -> NO reduce (solo Monster type == 5)
	otherPlayer := &ZonePlayer{Char: &database.Character{XPos: 1100, YPos: 1000}}
	if got := DecreaseDmgPassiveSkill(defender, otherPlayer, 1000, ds); got != 1000 {
		t.Fatalf("player attacker must not trigger DMG_MinusRate, got %d", got)
	}

	// 2. Monster fuera de DMG_MinusArea (dist = 350 > 300) -> NO reduce
	mobFar := &ZoneMonster{X: 1350, Y: 1000, Direct: 0} // facing +X (away from player at -X)
	if got := DecreaseDmgPassiveSkill(defender, mobFar, 1000, ds); got != 1000 {
		t.Fatalf("mob outside 300 range must not trigger DMG_MinusRate, got %d", got)
	}

	// 3. Monster dentro de 300 mirando directamente al jugador (player en -X -> 180°, mob.Direct=180) -> diff=0 <= 45 -> NO reduce
	mobFacing := &ZoneMonster{X: 1100, Y: 1000, Direct: 180}
	if got := DecreaseDmgPassiveSkill(defender, mobFacing, 1000, ds); got != 1000 {
		t.Fatalf("mob facing directly at player (diff<=45) must not reduce dmg, got %d", got)
	}

	// 4. Monster dentro de 300 mirando en dirección opuesta (mob.Direct=0, player en 180° -> diff=90 > 45) -> REDUCE 20%
	mobAway := &ZoneMonster{X: 1100, Y: 1000, Direct: 0}
	if got := DecreaseDmgPassiveSkill(defender, mobAway, 1000, ds); got != 800 {
		t.Fatalf("mob within 300 with angle diff>45 expected 800 (-20%%), got %d", got)
	}
}

// TestFase29C_PSkillSetAbstate_All4Conditions verifica las 4 condiciones de PSkillSetAbstate.shn (0x00446A10).
func TestFase29C_PSkillSetAbstate_All4Conditions(t *testing.T) {
	ds := loadFase29CTestDataStore(t)
	h := &Handler{dataStore: ds}

	// Buscar un CrossBow (WeaponType == 10) y una Sword (WeaponType == 1) reales
	var cbowID, swordID uint16
	for i := range ds.SHNTables["ItemInfo"].Rows {
		r := &ds.SHNTables["ItemInfo"].Rows[i]
		wt := r.GetByte("WeaponType")
		id := r.GetUint16("ID")
		if cbowID == 0 && wt == 10 {
			cbowID = id
		}
		if swordID == 0 && wt == 1 {
			swordID = id
		}
		if cbowID != 0 && swordID != 0 {
			break
		}
	}
	if cbowID == 0 || swordID == 0 {
		t.Fatalf("expected real CrossBow (%d) and Sword (%d)", cbowID, swordID)
	}

	// Condición 0: PS_CBOWATKRATEKNOCKBACK (inyectar entrada en catálogo sobre pasiva sintética)
	const cbowPSID uint16 = 960
	ds.SkillCatalog.PassivesByID[cbowPSID] = &PassiveSkillDef{
		ID:      cbowPSID,
		DBID:    PassiveSkillIDOffset + cbowPSID,
		InxName: "TestCbowKB",
	}
	ds.SkillCatalog.PSkillSetAbstates["testcbowkb"] = []PSkillSetAbstateDef{
		{PSInxName: "TestCbowKB", Condition: PS_CBOWATKRATEKNOCKBACK, ConditionRate: 1000, AbStateInx: "StaShameCRIUp01", Strength: 1},
	}

	// Condiciones reales de PSkillSetAbstate.shn: MagicDance01 (1), DeepFear01 (2), Shame01 (3)
	magicDance := ds.SkillCatalog.GetPassiveByInx("MagicDance01")
	deepFear := ds.SkillCatalog.GetPassiveByInx("DeepFear01")
	shame := ds.SkillCatalog.GetPassiveByInx("Shame01")
	if magicDance == nil || deepFear == nil || shame == nil {
		t.Fatalf("expected real passives MagicDance01 (%v), DeepFear01 (%v), Shame01 (%v)", magicDance, deepFear, shame)
	}

	caster := &ZonePlayer{
		Char: &database.Character{
			Level:  60,
			Equips: map[byte]uint16{Slot_Weapon: swordID},
		},
		MaxHP: 1000,
		LearnedSkills: map[uint16]*database.CharacterSkill{
			PassiveSkillIDOffset + cbowPSID: {SkillNo: PassiveSkillIDOffset + cbowPSID, SkillLevel: 1},
			magicDance.DBID:                 {SkillNo: magicDance.DBID, SkillLevel: 1},
			deepFear.DBID:                   {SkillNo: deepFear.DBID, SkillLevel: 1},
			shame.DBID:                      {SkillNo: shame.DBID, SkillLevel: 1},
		},
	}
	targetMob := &ZoneMonster{Handle: 100, MaxHP: 1000, CurHP: 1000}

	// 1. PS_CBOWATKRATEKNOCKBACK con Sword -> NO debe disparar
	if h.TriggerPassiveSetAbstate(caster, PS_CBOWATKRATEKNOCKBACK, targetMob, true, func(int) int { return 0 }) {
		t.Fatal("PS_CBOWATKRATEKNOCKBACK must not proc with Sword equipped")
	}
	// Con CrossBow pero flag=false -> NO debe disparar
	caster.Char.Equips[Slot_Weapon] = cbowID
	if h.TriggerPassiveSetAbstate(caster, PS_CBOWATKRATEKNOCKBACK, targetMob, false, func(int) int { return 0 }) {
		t.Fatal("PS_CBOWATKRATEKNOCKBACK must not proc when flag==false")
	}
	// Con CrossBow y flag=true -> DEBE disparar
	if !h.TriggerPassiveSetAbstate(caster, PS_CBOWATKRATEKNOCKBACK, targetMob, true, func(int) int { return 0 }) {
		t.Fatal("PS_CBOWATKRATEKNOCKBACK expected to proc with CrossBow and flag==true")
	}

	// 2. PS_SKILLSPUSEDOWN (MagicDance01 -> StaMagicDanceUseSPDown01 sobre caster)
	if !h.TriggerPassiveSetAbstate(caster, PS_SKILLSPUSEDOWN, caster, false, func(int) int { return 0 }) {
		t.Fatal("PS_SKILLSPUSEDOWN expected to proc MagicDance01")
	}
	mdAb := ds.SkillCatalog.LookupAbState("StaMagicDanceUseSPDown01")
	if mdAb == nil || !caster.HasAbState(mdAb.ID) {
		t.Fatalf("expected caster to have StaMagicDanceUseSPDown01")
	}

	// 3. PS_AREAENEMYSPDOWN (DeepFear01 -> StaDeepFearMenDownRate01 sobre targetMob)
	if !h.TriggerPassiveSetAbstate(caster, PS_AREAENEMYSPDOWN, targetMob, false, func(int) int { return 0 }) {
		t.Fatal("PS_AREAENEMYSPDOWN expected to proc DeepFear01")
	}
	dfAb := ds.SkillCatalog.LookupAbState("StaDeepFearMenDownRate01")
	if dfAb == nil || targetMob.ActiveStates[dfAb.ID] == nil {
		t.Fatalf("expected targetMob to have StaDeepFearMenDownRate01")
	}

	// 4. PS_MEDMGMISSCRIUPRATE (Shame01 -> StaShameCRIUp01 solo cuando flag==true)
	if h.TriggerPassiveSetAbstate(caster, PS_MEDMGMISSCRIUPRATE, caster, false, func(int) int { return 0 }) {
		t.Fatal("PS_MEDMGMISSCRIUPRATE must not proc when flag==false")
	}
	if !h.TriggerPassiveSetAbstate(caster, PS_MEDMGMISSCRIUPRATE, caster, true, func(int) int { return 0 }) {
		t.Fatal("PS_MEDMGMISSCRIUPRATE expected to proc Shame01 on miss")
	}
	shameAb := ds.SkillCatalog.LookupAbState("StaShameCRIUp01")
	if shameAb == nil || !caster.HasAbState(shameAb.ID) {
		t.Fatalf("expected caster to have StaShameCRIUp01")
	}
}

// TestFase29C_PreSkillCheck verifica cpl_PreSkillCheck (0x00445810) y csl_PreSkillCheck (0x00447110).
func TestFase29C_PreSkillCheck(t *testing.T) {
	ds := loadFase29CTestDataStore(t)
	cat := ds.SkillCatalog

	// Buscar una pasiva real con DemandSk != "-" y su prerrequisito
	var reqPassive, childPassive *PassiveSkillDef
	for _, ps := range cat.PassivesByID {
		if ps != nil && ps.DemandSk != "" && ps.DemandSk != "-" {
			if req := cat.GetPassiveByInx(ps.DemandSk); req != nil {
				reqPassive = req
				childPassive = ps
				break
			}
		}
	}
	if reqPassive == nil || childPassive == nil {
		t.Fatal("expected at least one PassiveSkill with a valid DemandSk prerequisite in PassiveSkill.shn")
	}

	// Buscar una activa real con DemandSk != "-" y su prerrequisito
	var reqActive, childActive *SkillDef
	for _, sk := range cat.ByID {
		if sk != nil && sk.DemandSk != "" && sk.DemandSk != "-" {
			if req := cat.GetByInx(sk.DemandSk); req != nil {
				reqActive = req
				childActive = sk
				break
			}
		}
	}
	if reqActive == nil || childActive == nil {
		t.Fatal("expected at least one ActiveSkill with a valid DemandSk prerequisite in ActiveSkill.shn")
	}

	p := &ZonePlayer{LearnedSkills: map[uint16]*database.CharacterSkill{}}

	// Sin prerrequisito aprendido -> false
	if CheckPassivePreSkill(p, childPassive, cat) {
		t.Fatalf("CheckPassivePreSkill(%s) expected false without %s", childPassive.InxName, reqPassive.InxName)
	}
	if CheckActivePreSkill(p, childActive, cat) {
		t.Fatalf("CheckActivePreSkill(%s) expected false without %s", childActive.InxName, reqActive.InxName)
	}

	// Skill sin DemandSk ("-") -> true
	if !CheckPassivePreSkill(p, &PassiveSkillDef{DemandSk: "-"}, cat) {
		t.Fatal("CheckPassivePreSkill with '-' expected true")
	}
	if !CheckActivePreSkill(p, &SkillDef{DemandSk: "-"}, cat) {
		t.Fatal("CheckActivePreSkill with '-' expected true")
	}

	// Aprender prerrequisitos -> true
	p.SetLearnedSkill(&database.CharacterSkill{SkillNo: reqPassive.DBID, SkillLevel: 1})
	p.SetLearnedSkill(&database.CharacterSkill{SkillNo: reqActive.ID, SkillLevel: 1})
	if !CheckPassivePreSkill(p, childPassive, cat) {
		t.Fatalf("CheckPassivePreSkill(%s) expected true after learning %s", childPassive.InxName, reqPassive.InxName)
	}
	if !CheckActivePreSkill(p, childActive, cat) {
		t.Fatalf("CheckActivePreSkill(%s) expected true after learning %s", childActive.InxName, reqActive.InxName)
	}
}
