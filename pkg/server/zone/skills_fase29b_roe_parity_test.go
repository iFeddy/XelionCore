package zone

import (
	"math"
	"path/filepath"
	"testing"
	"time"

	"github.com/iFeddy/XelionCore/pkg/data/combat"
	"github.com/iFeddy/XelionCore/pkg/data/item"
	"github.com/iFeddy/XelionCore/pkg/database"
)

func loadFase29BTestDataStore(t *testing.T) *DataStore {
	t.Helper()
	dataDir := findTestDataDir()
	tables, err := LoadAllSHNTables(dataDir)
	if err != nil {
		t.Fatalf("LoadAllSHNTables failed: %v", err)
	}
	combatStore := combat.NewStore()
	if err := combatStore.LoadDir(filepath.Join(dataDir, "World", "Combat")); err != nil {
		t.Fatalf("combat.Store.LoadDir failed: %v", err)
	}
	itemStore := item.NewStore()
	if f := tables["ItemInfo"]; f != nil {
		if err := itemStore.LoadItemInfoFromSHN(f); err != nil {
			t.Fatalf("LoadItemInfoFromSHN failed: %v", err)
		}
	}
	ds := &DataStore{
		SHNTables:       tables,
		ActiveSkillSHN:  tables["ActiveSkill"],
		PassiveSkillSHN: tables["PassiveSkill"],
		CombatStore:     combatStore,
		ItemStore:       itemStore,
	}
	ds.SkillCatalog = BuildSkillCatalog(ds)
	return ds
}

// TestFase29B_ROEDamageMultiplicativeAndFreeStat verifica roe_Damage (0x00500510),
// NormalPY::roe_Damage (0x00500A30) y NormalMA::roe_Damage (0x00500E10) contra valores golden del ASM.
func TestFase29B_ROEDamageMultiplicativeAndFreeStat(t *testing.T) {
	// Golden 1: atk=100, def=50, lv=19, skillRate=1000 => (100 * 20) / 50 = 40.0
	got := ROEDamageBase(100, 50, 19, 1000)
	if math.Abs(got-40.0) > 1e-9 {
		t.Fatalf("ROEDamageBase(100,50,19,1000) = %v, want 40.0", got)
	}

	// Golden 2: skillRate=1500 => scaledAtk=150, (150 * 10) / 30 = 50.0
	got = ROEDamageBase(100, 30, 9, 1500)
	if math.Abs(got-50.0) > 1e-9 {
		t.Fatalf("ROEDamageBase(100,30,9,1500) = %v, want 50.0", got)
	}

	// Golden 3: FreeStat aplicado DESPUÉS del cociente en NormalPY (0x00500A30) y NormalMA (0x00500E10)
	py := ROENormalPYDamage(100, 50, 19, 1000, 18, 5)
	if math.Abs(py-53.0) > 1e-9 {
		t.Fatalf("ROENormalPYDamage = %v, want 53.0 (40 + 18 - 5)", py)
	}
	ma := ROENormalMADamage(100, 50, 19, 1000, 22, 10)
	if math.Abs(ma-52.0) > 1e-9 {
		t.Fatalf("ROENormalMADamage = %v, want 52.0 (40 + 22 - 10)", ma)
	}

	// Verificar separación ROERaw* vs Effective* en ZonePlayer (sin doble conteo de FreeStat)
	p := &ZonePlayer{
		Str:        10,
		EquipMinWC: 50,
		EquipMaxWC: 60,
		FreeBonus:  combat.FreeStatBonusResult{PhysicalAttack: 25, PhysicalDef: 12},
	}
	if p.ROERawMaxWC() != 70 {
		t.Fatalf("ROERawMaxWC = %d, want 70", p.ROERawMaxWC())
	}
	if p.EffectiveMaxWC() != 95 {
		t.Fatalf("EffectiveMaxWC = %d, want 95 (70 + 25 FreeStat)", p.EffectiveMaxWC())
	}
}

// TestFase29B_ROECritMultiplier2xAndCriDmgUpRate verifica el multiplicador crítico oficial
// de roe_CalcDamage (0x005060BC..0x005060F8): dmg*2.0 + (dmg*CriDmgUpRate)/1000.0.
func TestFase29B_ROECritMultiplier2xAndCriDmgUpRate(t *testing.T) {
	// Sin pasiva CriDmgUpRate: 2.0x exacto
	if got := ROEApplyCritMultiplier(100.0, 0); math.Abs(got-200.0) > 1e-9 {
		t.Fatalf("ROEApplyCritMultiplier(100, 0) = %v, want 200.0", got)
	}
	// Con CriDmgUpRate = 250 (+25%): 200 + 25 = 225.0
	if got := ROEApplyCritMultiplier(100.0, 250); math.Abs(got-225.0) > 1e-9 {
		t.Fatalf("ROEApplyCritMultiplier(100, 250) = %v, want 225.0", got)
	}

	// End-to-end con ROEEvaluate comparando normal vs crítico con CriDmgUpRate de pasiva
	ds := loadFase29BTestDataStore(t)
	att := &ZonePlayer{
		Char:       &database.Character{Level: 19},
		Str:        20,
		EquipMinWC:    80,
		EquipMaxWC:    80,
		LearnedSkills: map[uint16]*database.CharacterSkill{},
	}
	def := &ZoneMonster{Handle: 201, Level: 19, AC: 40, Con: 10, CurHP: 10000, MaxHP: 10000}

	norm := ROEEvaluate(ROENormalPY, ROEArg{
		Attacker:    att,
		Defender:    def,
		AngleDeg:    0, // 1000 permille
		ForceHit:    true,
		DisableCrit: true,
	}, ds)
	crit := ROEEvaluate(ROENormalPY, ROEArg{
		Attacker:  att,
		Defender:  def,
		AngleDeg:  0,
		ForceHit:  true,
		ForceCrit: true,
	}, ds)

	// atk = 100, def = 50, lv = 19 => base = (100*20)/50 = 40; crit = 80
	if norm.Damage != 40 {
		t.Fatalf("normal damage = %d, want 40", norm.Damage)
	}
	if !crit.IsCrit || crit.Damage != 80 {
		t.Fatalf("crit damage = %d (isCrit=%v), want 80 (2.0x)", crit.Damage, crit.IsCrit)
	}
}

// TestFase29B_ROELevelGapTables verifica DamageLvGapPVE.shn (0x005C8220),
// DamageLvGapEVP.shn (0x005C8280) y DamageLvGapPVP.shn (0x005C81C0).
func TestFase29B_ROELevelGapTables(t *testing.T) {
	ds := loadFase29BTestDataStore(t)
	cat := ds.SkillCatalog

	// PVE: Player lv 50 vs Mob lv 10 => gap = -40 (verificar match exacto contra fila de DamageLvGapPVE.shn)
	ratePveAdvantage := ROELevelGapRate(cat, true, false, 50, 10)
	if ratePveAdvantage <= 1000 {
		t.Fatalf("PVE player advantage (gap=-40) rate = %d, want > 1000 (rows=%+v)", ratePveAdvantage, cat.DamageLvGapPVE)
	}
	// PVE: Player lv 10 vs Mob lv 30 => gap = +20 (verificar match exacto contra primera fila con 20 <= LvGap)
	wantPve20 := 1000
	for _, row := range cat.DamageLvGapPVE {
		if 20 <= int(row.LvGap) {
			wantPve20 = int(row.DamageRate)
			break
		}
	}
	ratePvePenalty := ROELevelGapRate(cat, true, false, 10, 30)
	if ratePvePenalty != wantPve20 {
		t.Fatalf("PVE gap=+20 rate = %d, want %d (from DamageLvGapPVE.shn)", ratePvePenalty, wantPve20)
	}
	if rev := ROELevelGapDamageRevision(cat, true, false, 10, 30, 1000); rev != wantPve20 {
		t.Fatalf("ROELevelGapDamageRevision = %d, want %d", rev, wantPve20)
	}

	// EVP: Mob lv 30 vs Player lv 10 => gap = +20 (mob hace más daño >= 1000)
	rateEvpHigh := ROELevelGapRate(cat, false, true, 30, 10)
	if rateEvpHigh < 1000 {
		t.Fatalf("EVP mob +20 lv rate = %d, want >= 1000", rateEvpHigh)
	}

	// PVP: Matriz DamageLvGapPVP[attLv][defLv]
	ratePvpEqual := ROELevelGapRate(cat, true, true, 50, 50)
	if ratePvpEqual != int(cat.DamageLvGapPVP[50][50]) {
		t.Fatalf("PVP [50][50] rate = %d, want %d", ratePvpEqual, cat.DamageLvGapPVP[50][50])
	}
}

// TestFase29B_ROEHitRateSkillHitTypeAndFreeStat verifica SkillHitType (0..5),
// SAA_MISSRATE, MoveTBUpPlus y roe_FreeStatHitRate (> 300).
func TestFase29B_ROEHitRateSkillHitTypeAndFreeStat(t *testing.T) {
	ds := loadFase29BTestDataStore(t)

	att := &ZonePlayer{
		Char:    &database.Character{Level: 30},
		Dex:     50,
		EquipTH: 50,
	}
	def := &ZonePlayer{
		Char:      &database.Character{Level: 30},
		Dex:       40,
		EquipTB:   40,
		FreeBonus: combat.FreeStatBonusResult{EvasionRate: 120},
	}

	// 1. SHT_ALWAYHIT siempre retorna 1000
	alwaysSkill := &SkillDef{ID: 10, SkillHitType: SHT_ALWAYHIT, PyHitRate: 850}
	if hr, _, _ := ROECalcHitRate(ROEPhysicalSkill, ROEArg{Attacker: att, Defender: def, Skill: alwaysSkill}, ds); hr != 1000 {
		t.Fatalf("SHT_ALWAYHIT hitRate = %d, want 1000", hr)
	}

	// 2. roe_FreeStatHitRate (0x00500010): distancia <= 300 NO resta FreeBonus.EvasionRate; distancia > 300 SÍ lo resta
	normSkill := &SkillDef{ID: 11, SkillHitType: SHT_FROM_PY_NORMAL_HITRATE, PyHitRate: 1000}
	hrNear, _, _ := ROECalcHitRate(ROEPhysicalSkill, ROEArg{Attacker: att, Defender: def, Skill: normSkill, Range: 250}, ds)
	hrFar, _, _ := ROECalcHitRate(ROEPhysicalSkill, ROEArg{Attacker: att, Defender: def, Skill: normSkill, Range: 350}, ds)
	if hrNear-hrFar != 120 {
		t.Fatalf("FreeStatHitRate diff (near=%d far=%d) = %d, want 120", hrNear, hrFar, hrNear-hrFar)
	}

	// 3. SAA_MISSRATE ([param+0xCD0]) retorno temprano 1000 - missRate
	def.AbMissRate = 300
	if hr, _, _ := ROECalcHitRate(ROENormalPY, ROEArg{Attacker: att, Defender: def}, ds); hr != 700 {
		t.Fatalf("SAA_MISSRATE=300 hitRate = %d, want 700", hr)
	}
	def.AbMissRate = 1000
	if hr, _, _ := ROECalcHitRate(ROENormalPY, ROEArg{Attacker: att, Defender: def}, ds); hr != 0 {
		t.Fatalf("SAA_MISSRATE=1000 hitRate = %d, want 0", hr)
	}
}

// TestFase29B_ROECritRateShieldBlockImmuneAndHealAttack verifica FreeStatCriRate, AbCritRate,
// ShieldBlock (0x004FF860), IsDamageImmune (0x005043E0/0x005044E0) y HealAttack (0x005002A0).
func TestFase29B_ROECritRateShieldBlockImmuneAndHealAttack(t *testing.T) {
	ds := loadFase29BTestDataStore(t)

	att := &ZonePlayer{
		Char:       &database.Character{Level: 25},
		AbCritRate: 80,
		FreeBonus:  combat.FreeStatBonusResult{CritRate: 45},
	}
	def := &ZonePlayer{
		Char:      &database.Character{Level: 25},
		FreeBonus: combat.FreeStatBonusResult{BlockRate: 35},
	}

	// 1. CriticalRate = AbCritRate + FreeBonus.CritRate
	if cr := ROECalcCritRate(ROENormalPY, ROEArg{Attacker: att, Defender: def}, ds); cr != 125 {
		t.Fatalf("ROECalcCritRate = %d, want 125", cr)
	}

	// 2. ShieldBlock (0x004FF860): sin escudo = 0; con escudo = ((defSB+equipSB)*sbRate)/1000 + FreeStat.BlockRate
	if sb := ROEShieldBlockRate(0, 100, 1000, 35, false); sb != 0 {
		t.Fatalf("ROEShieldBlockRate(no shield) = %d, want 0", sb)
	}
	if sb := ROEShieldBlockRate(0, 100, 1000, 35, true); sb != 135 {
		t.Fatalf("ROEShieldBlockRate(shield) = %d, want 135", sb)
	}

	// 3. IsDamageImmune (0x005043E0 PY / 0x005044E0 MA)
	def.AbPyImmuneRate = 1000
	def.AbMaImmuneRate = 0
	if !ROEIsDamageImmune(def, false, nil) {
		t.Fatal("expected PY immune when AbPyImmuneRate=1000")
	}
	if ROEIsDamageImmune(def, true, nil) {
		t.Fatal("expected NOT MA immune when AbMaImmuneRate=0")
	}
	resImm := ROEEvaluate(ROENormalPY, ROEArg{Attacker: att, Defender: def, ForceHit: true}, ds)
	if !resImm.IsImmune || resImm.Damage != 0 {
		t.Fatalf("expected immune result dmg=0, got %+v", resImm)
	}

	// 4. HealAttack (0x005002A0): SS_UNDEADTODMG solo daña a monstruos Undead (RaceType == 0x10)
	undeadMob := &ZoneMonster{Handle: 301, Level: 25, RaceType: 0x10, CurHP: 1000, MaxHP: 1000}
	livingMob := &ZoneMonster{Handle: 302, Level: 25, RaceType: 0x01, CurHP: 1000, MaxHP: 1000}
	undeadSkill := &SkillDef{
		ID: 500,
		Specials: [5]SkillSpecialEntry{
			{Index: SS_HEALAMOUNT, Value: 250},
			{Index: SS_UNDEADTODMG, Value: 1},
		},
	}
	resUndead := ROEEvaluate(ROEHealAttack, ROEArg{Attacker: att, Defender: undeadMob, Skill: undeadSkill}, ds)
	if !resUndead.Hit || resUndead.Damage <= 0 {
		t.Fatalf("HealAttack vs Undead expected Hit=true Damage>0, got %+v", resUndead)
	}
	resLiving := ROEEvaluate(ROEHealAttack, ROEArg{Attacker: att, Defender: livingMob, Skill: undeadSkill}, ds)
	if resLiving.Hit || resLiving.Damage != 0 {
		t.Fatalf("HealAttack vs non-Undead expected Hit=false Damage=0, got %+v", resLiving)
	}
}

// TestFase29B_AutoAttackUsesRealWeaponSpeedAndRange verifica que ExecuteAutoAttack use
// la velocidad y rango reales del arma equipada en ItemInfo.shn + AbAtkSpeedRate (sin hardcodes 1000ms / 250).
func TestFase29B_AutoAttackUsesRealWeaponSpeedAndRange(t *testing.T) {
	ds := loadFase29BTestDataStore(t)

	// Buscar un arco real (WeaponType == 2) en ItemInfo.shn
	var bowID uint16
	var bowAtkSpeed uint32
	for _, row := range ds.GetSHN("ItemInfo").Rows {
		if row.GetByte("WeaponType") == 2 && row.GetInt("AtkSpeed") > 0 {
			bowID = row.GetUint16("ID")
			bowAtkSpeed = uint32(row.GetInt("AtkSpeed"))
			break
		}
	}
	if bowID == 0 {
		t.Fatal("no bow (WeaponType=2) found in ItemInfo.shn")
	}

	p := &ZonePlayer{
		Char: &database.Character{
			Level:  20,
			Equips: map[byte]uint16{Slot_Weapon: bowID},
		},
		Str: 25,
		Dex: 30,
	}
	mob := &ZoneMonster{Handle: 401, Level: 20, AC: 15, Con: 5, CurHP: 500, MaxHP: 500}

	// Rango de arco debe superar ampliamente el viejo hardcode melee 250.0
	bowRange := PlayerAutoAttackRange(p, mob, ds)
	if bowRange <= 300.0 {
		t.Fatalf("bow PlayerAutoAttackRange = %v, want > 300.0", bowRange)
	}

	// Velocidad de ataque debe reflejar ItemInfo.shn AtkSpeed y acelerar con AbAtkSpeedRate > 0
	spdBase := PlayerAutoAttackSpeedMs(p, ds)
	wantBase := int(bowAtkSpeed)
	if wantBase < 100 {
		wantBase *= 100
	}
	if spdBase != wantBase {
		t.Fatalf("PlayerAutoAttackSpeedMs = %d, want %d (from ItemInfo.shn)", spdBase, wantBase)
	}

	// En SubAbstate.shn: SAA_ATKSPEEDDOWNRATE(78) resta negativo (acelera -> menor intervalo),
	// SAA_ATTACKSPEEDRATE(21) suma positivo (ralentiza -> mayor intervalo, ej. SubStaSeverBone).
	p.AbAtkSpeedRate = -250 // buff de velocidad de ataque (-25% intervalo)
	spdFast := PlayerAutoAttackSpeedMs(p, ds)
	if spdFast >= spdBase {
		t.Fatalf("AbAtkSpeedRate=-250 (SAA_ATKSPEEDDOWNRATE) should reduce interval: base=%d fast=%d", spdBase, spdFast)
	}
	p.AbAtkSpeedRate = 250 // debuff de lentitud de ataque (+25% intervalo)
	spdSlow := PlayerAutoAttackSpeedMs(p, ds)
	if spdSlow <= spdBase {
		t.Fatalf("AbAtkSpeedRate=+250 (SAA_ATTACKSPEEDRATE) should increase interval: base=%d slow=%d", spdBase, spdSlow)
	}
	p.AbAtkSpeedRate = 0

	// Verificar ejecución unificada de Handler.ExecuteAutoAttack sin pánico
	zm := NewZoneMap(1, "Rou", "Roumen")
	defer zm.gameLoop.Stop()
	h := &Handler{dataStore: ds}
	zm.handler = h
	p.CurrentMap = zm
	p.MapObjectID = 1001
	p.TargetHandle = mob.Handle
	p.IsAutoAttacking = true
	p.State = 1
	p.Char.CurHP = 500
	p.MaxHP = 500
	zm.AddPlayer(p)
	zm.AddMonster(mob)

	h.ExecuteAutoAttack(p, time.Now())
	if p.LastAttackTime.IsZero() {
		t.Fatal("expected ExecuteAutoAttack to update LastAttackTime")
	}
}
