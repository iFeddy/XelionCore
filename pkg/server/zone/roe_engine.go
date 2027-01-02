package zone

import (
	"math"
	"math/rand"
	"time"

	"github.com/iFeddy/XelionCore/pkg/data/item"
	"github.com/iFeddy/XelionCore/pkg/protocol"
)

// ROERuleKind identifica la subclase oficial de RulesOfEngagement en re/XelZone.exe.
type ROERuleKind uint8

const (
	ROENormalPY      ROERuleKind = iota // RulesOfEngagementNormalPY (auto-ataque físico)
	ROENormalMA                         // RulesOfEngagementNormalMA (auto-ataque mágico)
	ROEPhysicalSkill                    // RulesOfEngagementPhisycalSkill (skill física)
	ROEMagicalSkill                     // RulesOfEngagementMagicalSkill (skill mágica)
	ROEHealAttack                       // RuleOfEngagementHealAttack (SS_UNDEADTODMG contra Undead)
)

// ROEArg replica ROE_ARGUMENT de re/XelZone.exe para evaluar impacto, bloqueo, inmunidad, crítico y daño.
type ROEArg struct {
	Attacker      GridEntity
	Defender      GridEntity
	Skill         *SkillDef
	EmpDmg        uint8 // Nibble 0 de Empower (daño/curación)
	SkillRate     int   // arg+0x28 en roe_Damage (permille; 0 o <=0 => 1000)
	DmgMultiplier int   // arg+0x1C en roe_CalcDamage (permille: DamageBySoul / MultiHit DmgRate; 0 o <=0 => 1000)
	CritBonus     int   // Bono adicional de probabilidad de crítico en permille
	Range         int   // Distancia del ataque o SkillDef.Range (para chequeo > 300 en roe_FreeStatHitRate)
	AngleDeg      int   // Si < 0 se calcula automáticamente desde posiciones y encaramiento del defensor
	AttAttr       int   // Atributo elemental ofensivo (0x0050605C)
	DefAttr       int   // Atributo elemental defensivo (0x0050606D)
	ForceHit       bool  // Garantiza impacto (ej. GM staticdamage / forcecritical)
	ForceCrit      bool  // Fuerza golpe crítico (ej. GM &critical true)
	DisableCrit    bool  // Deshabilita golpe crítico
	StaticDamage   int   // Override GM &staticdamage (> 0 omite el cálculo de daño)
	OverrideMinAtk int   // Override opcional de ataque mínimo (ej. MobWeapon.shn + MobSkillDef)
	OverrideMaxAtk int   // Override opcional de ataque máximo
	OverrideHit    int   // Override opcional de TH/MH (ej. MobWeapon.shn)
	RandFn         func(n int) int
}

// ROEResult encapsula el resultado completo de una evaluación de RulesOfEngagement.
type ROEResult struct {
	Hit                 bool
	IsMissed            bool
	IsBlocked           bool
	IsImmune            bool
	IsCrit              bool
	TriggerCritStun     bool // RulesOfEngagement::roe_CriticalStun (0x00500070): aplica AbState 0x133 (StaCommonStun02)
	IsOneDmg            bool
	AbsorbToHeal        bool
	Damage              int
	HitRatePermille     int
	CritRatePermille    int
	ShieldBlockPermille int
	AngleRate           int
	LvGapRate           int
}

func roeRand(arg *ROEArg, n int) int {
	if n <= 0 {
		return 0
	}
	if arg != nil && arg.RandFn != nil {
		return arg.RandFn(n)
	}
	return rand.Intn(n)
}

// ROEDamageBase replica RulesOfEngagement::roe_Damage (re/XelZone.exe @ 0x00500510):
//
//	attackPower = (attackPower * float64(skillRate)) / 1000.0
//	if attackPower <= 0.0 { attackPower = 1.0 }
//	if defendPower <= 0.0 { defendPower = 1.0 }
//	return (attackPower * (float64(attackerLevel) + 1.0)) / defendPower
func ROEDamageBase(attackPower, defendPower float64, attackerLevel, skillRate int) float64 {
	if skillRate <= 0 {
		skillRate = 1000
	}
	scaledAtk := (attackPower * float64(skillRate)) / 1000.0
	if scaledAtk <= 0.0 {
		scaledAtk = 1.0
	}
	if defendPower <= 0.0 {
		defendPower = 1.0
	}
	if attackerLevel < 0 {
		attackerLevel = 0
	}
	return (scaledAtk * (float64(attackerLevel) + 1.0)) / defendPower
}

// ROENormalPYDamage replica RulesOfEngagementNormalPY::roe_Damage (re/XelZone.exe @ 0x00500A30):
// suma (attFreePhysAtk - defFreePhysDef) DESPUÉS del cociente multiplicativo roe_Damage.
func ROENormalPYDamage(attackPower, defendPower float64, attackerLevel, skillRate, attFreePhysAtk, defFreePhysDef int) float64 {
	return ROEDamageBase(attackPower, defendPower, attackerLevel, skillRate) + float64(attFreePhysAtk-defFreePhysDef)
}

// ROENormalMADamage replica RulesOfEngagementNormalMA::roe_Damage (re/XelZone.exe @ 0x00500E10):
// suma (attFreeMagAtk - defFreeMagDef) DESPUÉS del cociente multiplicativo roe_Damage.
func ROENormalMADamage(attackPower, defendPower float64, attackerLevel, skillRate, attFreeMagAtk, defFreeMagDef int) float64 {
	return ROEDamageBase(attackPower, defendPower, attackerLevel, skillRate) + float64(attFreeMagAtk-defFreeMagDef)
}

// ROEApplyAttrFactor replica el bloque de atributo/elemento de roe_CalcDamage (re/XelZone.exe @ 0x0050605C..0x005060B9):
//   - attAttr > defAttr: dmg * (attAttr - defAttr + 1024) / 1024.0
//   - attAttr < defAttr: (dmg * 1024.0) / max(1, defAttr - attAttr + 1024)
func ROEApplyAttrFactor(dmg float64, attAttr, defAttr int) float64 {
	if attAttr > defAttr {
		return dmg * float64(attAttr-defAttr+1024) / 1024.0
	}
	if attAttr < defAttr {
		denom := defAttr - attAttr + 1024
		if denom <= 0 {
			denom = 1
		}
		return (dmg * 1024.0) / float64(denom)
	}
	return dmg
}

// ROEApplyCritMultiplier replica el multiplicador crítico oficial de roe_CalcDamage (re/XelZone.exe @ 0x005060BC..0x005060F8):
//
//	dmg = dmg*2.0 + (dmg * float64(criDmgUpRate)) / 1000.0
func ROEApplyCritMultiplier(dmg float64, criDmgUpRate int) float64 {
	return dmg*2.0 + (dmg*float64(criDmgUpRate))/1000.0
}

// ROELevelGapRate consulta DamageLvGapPVE.shn (0x005C8220), DamageLvGapEVP.shn (0x005C8280)
// o DamageLvGapPVP.shn (0x005C81C0) según el tipo de atacante y defensor.
func ROELevelGapRate(cat *SkillCatalog, attackerIsPlayer, defenderIsPlayer bool, attLv, defLv int) int {
	if cat == nil {
		return 1000
	}
	if attackerIsPlayer && !defenderIsPlayer {
		// Player -> Mob (0x005C8220): gap = mobLv - plyLv, primera fila con gap <= row.LvGap
		gap := defLv - attLv
		for _, row := range cat.DamageLvGapPVE {
			if gap <= int(row.LvGap) {
				if row.DamageRate > 0 {
					return int(row.DamageRate)
				}
				return 1000
			}
		}
		return 1000
	}
	if !attackerIsPlayer && defenderIsPlayer {
		// Mob -> Player (0x005C8280): gap = mobLv - plyLv, primera fila con gap <= row.LvGap
		gap := attLv - defLv
		for _, row := range cat.DamageLvGapEVP {
			if gap <= int(row.LvGap) {
				if row.DamageRate > 0 {
					return int(row.DamageRate)
				}
				return 1000
			}
		}
		return 1000
	}
	if attackerIsPlayer && defenderIsPlayer {
		// Player -> Player (0x005C81C0): matriz DamageLvGapPVP[attLv][defLv]
		if attLv >= 0 && attLv < len(cat.DamageLvGapPVP) && defLv >= 0 && defLv < len(cat.DamageLvGapPVP[attLv]) {
			if rate := int(cat.DamageLvGapPVP[attLv][defLv]); rate > 0 {
				return rate
			}
		}
		return 1000
	}
	return 1000
}

// ROELevelGapDamageRevision replica RulesOfEngagement::roe_LevelGapDamageRevision (re/XelZone.exe @ 0x00500180).
func ROELevelGapDamageRevision(cat *SkillCatalog, attackerIsPlayer, defenderIsPlayer bool, attLv, defLv, dmg int) int {
	rate := ROELevelGapRate(cat, attackerIsPlayer, defenderIsPlayer, attLv, defLv)
	return (dmg * rate) / 1000
}

// ROEFreeStatHitRate replica RulesOfEngagement::roe_FreeStatHitRate (re/XelZone.exe @ 0x00500010):
// si la distancia o rango de la skill es > 300 (0x12C), resta la evasión de FreeStat del defensor.
func ROEFreeStatHitRate(hitRate int, attackRange int, defFreeEvasionRate int) int {
	if attackRange > 300 {
		return hitRate - defFreeEvasionRate
	}
	return hitRate
}

// ROEFreeStatCriRate replica RulesOfEngagement::roe_FreeStatCriRate (re/XelZone.exe @ 0x004FFDB0):
// suma FreeBonus.CritRate (vtable[+0x478] word[+3]) al crítico base en escala permille.
func ROEFreeStatCriRate(baseCri int, attFreeCriRate int) int {
	return baseCri + attFreeCriRate
}

// ROEShieldBlockRate replica RulesOfEngagementNormalPY::roe_ShieldBlock (re/XelZone.exe @ 0x004FF860):
//
//	block = ((defSB + equipSB) * sbRate) / 1000
//	if block > 0 { block += defFreeBlockRate }
func ROEShieldBlockRate(defSB, equipSB, sbRate, defFreeBlockRate int, shieldEquipped bool) int {
	if !shieldEquipped {
		return 0
	}
	if sbRate <= 0 {
		sbRate = 1000
	}
	block := ((defSB + equipSB) * sbRate) / 1000
	if block <= 0 {
		return 0
	}
	return block + defFreeBlockRate
}

// ROEIsDamageImmune replica RulesOfEngagementNormalPY::roe_IsDamageImmune (0x005043E0)
// y RulesOfEngagementNormalMA::roe_IsDamageImmune (0x005044E0).
func ROEIsDamageImmune(defender GridEntity, isMagical bool, randFn func(int) int) bool {
	if defender == nil {
		return true
	}
	if randFn == nil {
		randFn = rand.Intn
	}
	switch d := defender.(type) {
	case *ZonePlayer:
		if d.IsGMImmortal {
			return true
		}
		rate := d.AbPyImmuneRate
		if isMagical {
			rate = d.AbMaImmuneRate
		}
		if rate > 0 {
			if rate >= 1000 {
				return true
			}
			return randFn(1000) < rate
		}
	case *ZoneMonster:
		if d.ActiveStates != nil {
			rate := 0
			for _, st := range d.ActiveStates {
				if st == nil {
					continue
				}
				if isMagical {
					rate += st.MaImmuneRate
				} else {
					rate += st.PyImmuneRate
				}
			}
			if rate > 0 {
				if rate >= 1000 {
					return true
				}
				return randFn(1000) < rate
			}
		}
	}
	return false
}

// PlayerHasShieldEquipped verifica si el jugador lleva un escudo equipado en mano izquierda (Slot_Weapon2)
// y devuelve su ShieldAC oficial desde ItemInfo.shn.
func PlayerHasShieldEquipped(p *ZonePlayer, ds *DataStore) (bool, int) {
	if p == nil || p.Char == nil || p.Char.Equips == nil || ds == nil || ds.ItemStore == nil {
		return false, 0
	}
	itemID := p.Char.GetEquip(Slot_Weapon2)
	if itemID == 0 || itemID == 0xFFFF {
		return false, 0
	}
	info, ok := ds.ItemStore.GetItemInfo(itemID)
	if !ok || info == nil {
		return false, 0
	}
	if info.ShieldAC > 0 || info.Class == 7 {
		return true, int(info.ShieldAC)
	}
	return false, 0
}

// PlayerEquippedWeapon devuelve el ItemInfo oficial del arma equipada en Slot_Weapon (o nil si desarmado).
func PlayerEquippedWeapon(p *ZonePlayer, ds *DataStore) *item.ItemInfo {
	if p == nil || p.Char == nil || p.Char.Equips == nil || ds == nil || ds.ItemStore == nil {
		return nil
	}
	itemID := p.Char.GetEquip(Slot_Weapon)
	if itemID == 0 || itemID == 0xFFFF {
		return nil
	}
	info, ok := ds.ItemStore.GetItemInfo(itemID)
	if !ok {
		return nil
	}
	return info
}

// PlayerAutoAttackSpeedMs devuelve la cadencia oficial de auto-ataque en milisegundos desde ItemInfo.shn + Common.json + AbAtkSpeedRate.
// En SubAbstate.shn:
//   - SAA_ATTACKSPEEDRATE (21, ej. SubStaSeverBone debuff) suma positivo a AbAtkSpeedRate -> AUMENTA el intervalo (más lento).
//   - SAA_ATKSPEEDDOWNRATE (78, ej. SubStaHawkTalonAtkSpeed / SetA4AtkSpeedUp buffs) resta negativo a AbAtkSpeedRate -> REDUCE el intervalo (más rápido).
func PlayerAutoAttackSpeedMs(p *ZonePlayer, ds *DataStore) int {
	baseMs := 1300
	if ds != nil && ds.CombatStore != nil {
		if c := ds.CombatStore.Common(); c.AttackSpeed > 0 {
			baseMs = c.AttackSpeed * 100
		}
	}
	if wpn := PlayerEquippedWeapon(p, ds); wpn != nil && wpn.AtkSpeed > 0 {
		// En ItemInfo.shn AtkSpeed viene en ms (ej. 1200, 1400, 1800) o decenas/centenas si < 100.
		if wpn.AtkSpeed < 100 {
			baseMs = int(wpn.AtkSpeed) * 100
		} else {
			baseMs = int(wpn.AtkSpeed)
		}
	}
	if p != nil && p.AbAtkSpeedRate != 0 {
		factor := 1000 + p.AbAtkSpeedRate
		if factor < 200 {
			factor = 200
		}
		baseMs = (baseMs * factor) / 1000
	}
	if baseMs < 300 {
		baseMs = 300
	}
	if baseMs > 5000 {
		baseMs = 5000
	}
	return baseMs
}

// PlayerAutoAttackRange devuelve el rango oficial de auto-ataque verificado 1:1 en re/XelZone.exe
// ShinePlayer::so_ply_WeaponRangeSet (0x0043F520..0x0043F65B):
//   - Bow (WeaponType==2) o CrossBow (WeaponType==10): 0x258 (600)
//   - Resto de armas y desarmado: 0x78 (120)
//
// más el BodySize del objetivo.
func PlayerAutoAttackRange(p *ZonePlayer, target GridEntity, ds *DataStore) float64 {
	targetSize := 30
	if mob, ok := target.(*ZoneMonster); ok && mob != nil {
		targetSize = mob.BodySize()
	}
	wpnRange := 0x78 // 120 oficial (0x0043F607)
	if wpn := PlayerEquippedWeapon(p, ds); wpn != nil && (wpn.WeaponType == 2 || wpn.WeaponType == 10) {
		wpnRange = 0x258 // 600 oficial (0x0043F651)
	}
	return float64(targetSize + wpnRange)
}

// entityLevel devuelve el nivel de un GridEntity (jugador, monstruo o mascota).
func roeEntityLevel(e GridEntity) int {
	switch ent := e.(type) {
	case *ZonePlayer:
		if ent != nil && ent.Char != nil && ent.Char.Level > 0 {
			return int(ent.Char.Level)
		}
	case *ZoneMonster:
		if ent != nil && ent.Level > 0 {
			return int(ent.Level)
		}
	case *ZonePet:
		if ent != nil && ent.Level > 0 {
			return int(ent.Level)
		}
	}
	return 1
}

// roeDefenderMissRate devuelve SAA_MISSRATE ([param+0xCD0]) acumulado en el defensor.
func roeDefenderMissRate(defender GridEntity) int {
	switch d := defender.(type) {
	case *ZonePlayer:
		return d.AbMissRate
	case *ZoneMonster:
		if d.ActiveStates == nil {
			return 0
		}
		sum := 0
		for _, st := range d.ActiveStates {
			if st != nil {
				sum += st.MissRate
			}
		}
		return sum
	}
	return 0
}

// roeAttackRange calcula la distancia real (o SkillDef.Range) usada por roe_FreeStatHitRate (> 300).
func roeEffectiveRange(arg ROEArg) int {
	if arg.Range > 0 {
		return arg.Range
	}
	if arg.Skill != nil && arg.Skill.Range > 0 {
		return arg.Skill.Range
	}
	if arg.Attacker != nil && arg.Defender != nil {
		ax, ay := arg.Attacker.GetPosition()
		dx, dy := arg.Defender.GetPosition()
		return int(math.Hypot(float64(ax-dx), float64(ay-dy)))
	}
	return 0
}

// ROECalcHitRate implementa los 4 roe_HitRate oficiales de re/XelZone.exe:
//   - NormalPY (0x005011F0)
//   - NormalMA (0x005020B0)
//   - PhisycalSkill (0x00502D30)
//   - MagicalSkill (0x00503360)
//
// Respeta SAA_MISSRATE, SkillHitType (0..5), MoveTBUpPlus, FreeStatHitRate (> 300) y ShieldBlock (solo PY).
func ROECalcHitRate(kind ROERuleKind, arg ROEArg, ds *DataStore) (hitRate int, blocked bool, blockRate int) {
	if arg.Defender == nil {
		return 0, false, 0
	}

	// 1. ShieldBlock (NormalPY @ 0x0050140C y PhisycalSkill @ 0x00502DF1): solo si el defensor es jugador con escudo equipado
	if kind == ROENormalPY || kind == ROEPhysicalSkill {
		if defP, ok := arg.Defender.(*ZonePlayer); ok {
			hasShield, shieldAC := PlayerHasShieldEquipped(defP, ds)
			if hasShield {
				sbRate := 1000 + defP.AbShieldBlockRate
				blockRate = ROEShieldBlockRate(0, shieldAC, sbRate, defP.FreeBonus.BlockRate, true)
				if blockRate > 0 && roeRand(&arg, 1000) < blockRate {
					return 0, true, blockRate
				}
			}
		}
	}

	// 2. SAA_MISSRATE ([param+0xCD0] en 0x00501495 / 0x00502F4E): retorno temprano 1000 - missRate (o 0 si >= 1000)
	if missRate := roeDefenderMissRate(arg.Defender); missRate > 0 {
		if missRate >= 1000 {
			return 0, false, blockRate
		}
		return 1000 - missRate, false, blockRate
	}

	// 3. Resolver SkillHitType si es skill
	hitType := SHT_FROM_PY_NORMAL_HITRATE
	skillHitRate := 850
	if kind == ROENormalMA {
		hitType = SHT_FROM_MA_NORMAL_HITRATE
	}
	if arg.Skill != nil {
		hitType = int(arg.Skill.SkillHitType)
		if kind == ROEMagicalSkill || arg.Skill.IsMagical() {
			if arg.Skill.MaHitRate > 0 {
				skillHitRate = arg.Skill.MaHitRate
			}
		} else {
			if arg.Skill.PyHitRate > 0 {
				skillHitRate = arg.Skill.PyHitRate
			}
		}
	}

	if hitType == SHT_ALWAYHIT {
		return 1000, false, blockRate
	}

	// CURE / DISPEL / MANABURN (o SkillHitType no-estándar en 0x005030CB): (attLv / defLv) * skillHitRate
	if hitType == SHT_CURE || hitType == SHT_DISPEL || hitType == SHT_MANABURN ||
		(kind == ROEPhysicalSkill && hitType != SHT_FROM_PY_NORMAL_HITRATE) {
		attLv := roeEntityLevel(arg.Attacker)
		defLv := roeEntityLevel(arg.Defender)
		if defLv <= 0 {
			defLv = 1
		}
		rate := int((float64(attLv) / float64(defLv)) * float64(skillHitRate))
		if rate < 50 {
			rate = 50
		}
		return rate, false, blockRate
	}

	// 4. Obtener TH/TB (físico) o MH/MB (mágico) + MoveTBUpPlus si defensor se mueve + FreeStatHitRate (> 300)
	var atkHit, defEva float64
	var defFreeEva int

	useMagicHit := (kind == ROENormalMA) || (kind == ROEMagicalSkill && hitType == SHT_FROM_MA_NORMAL_HITRATE)

	if useMagicHit {
		if arg.OverrideHit > 0 {
			atkHit = float64(arg.OverrideHit)
		} else {
			switch a := arg.Attacker.(type) {
			case *ZonePlayer:
				atkHit = float64(a.EffectiveMH())
				if atkHit <= 0 {
					atkHit = float64(a.EffectiveTH())
				}
			case *ZoneMonster:
				atkHit = float64(a.EffectiveTH(a.MH))
			case *ZonePet:
				a.mu.RLock()
				atkHit = float64(a.HitRate)
				a.mu.RUnlock()
			default:
				atkHit = 10
			}
		}
		switch d := arg.Defender.(type) {
		case *ZonePlayer:
			defEva = float64(d.EffectiveMB())
			if defEva <= 0 {
				defEva = float64(d.EffectiveTB())
			}
			defFreeEva = d.FreeBonus.EvasionRate
		case *ZoneMonster:
			defEva = float64(d.EffectiveTB())
		case *ZonePet:
			d.mu.RLock()
			defEva = float64(d.Evasion)
			d.mu.RUnlock()
		default:
			defEva = 1
		}
	} else {
		if arg.OverrideHit > 0 {
			atkHit = float64(arg.OverrideHit)
		} else {
			switch a := arg.Attacker.(type) {
			case *ZonePlayer:
				atkHit = float64(a.EffectiveTH())
			case *ZoneMonster:
				atkHit = float64(a.EffectiveTH(a.TH))
			case *ZonePet:
				a.mu.RLock()
				atkHit = float64(a.HitRate)
				a.mu.RUnlock()
			default:
				atkHit = 10
			}
		}
		switch d := arg.Defender.(type) {
		case *ZonePlayer:
			defEva = float64(d.EffectiveTB())
			defFreeEva = d.FreeBonus.EvasionRate
		case *ZoneMonster:
			defEva = float64(d.EffectiveTB())
		case *ZonePet:
			d.mu.RLock()
			defEva = float64(d.Evasion)
			d.mu.RUnlock()
		default:
			defEva = 1
		}
	}

	// MoveTBUpPlus (PassiveSkill.shn, 0x00501546 / 0x0050303D / 0x005037EC): suma bono si el defensor está moviéndose
	if defP, ok := arg.Defender.(*ZonePlayer); ok && defP.IsMoving {
		if defP.PassiveStats.Computed {
			if bonus := defP.PassiveStats.CondMoveTBBonus(); bonus > 0 {
				defEva += float64(bonus)
			}
		} else if ds != nil && ds.SkillCatalog != nil {
			if pb := ds.SkillCatalog.ComputePassiveBonuses(defP); pb.MoveTBUpPlus > 0 {
				defEva += float64(pb.MoveTBUpPlus)
			}
		}
	}

	if atkHit <= 0 {
		atkHit = 1
	}
	if defEva <= 0 {
		defEva = 1
	}

	rawRate := int((atkHit * float64(skillHitRate)) / defEva)
	rawRate = ROEFreeStatHitRate(rawRate, roeEffectiveRange(arg), defFreeEva)
	if rawRate < 50 {
		rawRate = 50
	}
	return rawRate, false, blockRate
}

// ROECalcCritRate implementa los 4 roe_CriticalRate oficiales de re/XelZone.exe:
//   - NormalPY (0x00501700) / PhisycalSkill (0x00503200)
//   - NormalMA (0x00502550) / MagicalSkill (0x00503910)
//
// Fórmula verificada @ 0x00501781..0x00501F36:
//
//	(EquipCriRate + AbCritRate + [MACriPlus + PassiveMACri] - DefCriResist) + FreeStatCriRate, piso 1 permille.
func ROECalcCritRate(kind ROERuleKind, arg ROEArg, ds *DataStore) int {
	baseCri := 0
	freeCri := 0
	passiveMACri := 0
	defCriResist := 0

	isMag := kind == ROENormalMA || kind == ROEMagicalSkill

	switch a := arg.Attacker.(type) {
	case *ZonePlayer:
		baseCri = int(a.EquipCriRate) + a.AbCritRate
		freeCri = a.FreeBonus.CritRate
		if isMag {
			baseCri += int(a.EquipMACriPlus)
			if a.PassiveStats.Computed {
				passiveMACri = a.PassiveStats.MACriRate
			} else if ds != nil && ds.SkillCatalog != nil {
				passiveMACri = ds.SkillCatalog.ComputePassiveBonuses(a).MACriRate
			}
		}
	case *ZoneMonster:
		// Tasa crítica natural derivada de Dex de MobInfoServer.shn (sin hardcode arbitrario 50)
		baseCri = int(a.Dex) / 2
	case *ZonePet:
		a.mu.RLock()
		baseCri = int(math.Round(a.CritRate * 10.0)) // Escala porcentaje -> permille oficial (0..1000)
		a.mu.RUnlock()
	}

	if defP, ok := arg.Defender.(*ZonePlayer); ok && defP != nil {
		defCriResist = int(defP.EquipCriTB)
	}

	rate := ROEFreeStatCriRate(baseCri+passiveMACri-defCriResist+arg.CritBonus, freeCri)
	if rate < 1 {
		rate = 1
	}
	return rate
}

// roeCalcAttackPower implementa roe_AttackPower para NormalPY (0x00506660), NormalMA (0x005068D0),
// PhisycalSkill (0x00506B40) y MagicalSkill (0x00506ED0) usando los parámetros crudos SIN FreeStat.
func roeCalcAttackPower(kind ROERuleKind, arg ROEArg, ds *DataStore) float64 {
	var minBase, maxBase float64
	isMag := kind == ROENormalMA || kind == ROEMagicalSkill

	if arg.OverrideMinAtk > 0 || arg.OverrideMaxAtk > 0 {
		minBase = float64(arg.OverrideMinAtk)
		maxBase = float64(arg.OverrideMaxAtk)
	} else {
		switch a := arg.Attacker.(type) {
		case *ZonePlayer:
			if isMag {
				minBase = float64(a.ROERawMinMA())
				maxBase = float64(a.ROERawMaxMA())
			} else {
				minBase = float64(a.ROERawMinWC())
				maxBase = float64(a.ROERawMaxWC())
			}
			if a.PassiveStats.Computed {
				// ChangeByConditionParam (HpDownDamegeUp / DownDamegeHp, 0x0050672F / 0x0050699F)
				curHP := a.MaxHP
				if a.Char != nil {
					curHP = a.Char.CurHP
				}
				maxHP := int(a.EffectiveMaxHP())
				if isMag {
					minBase += float64(a.PassiveStats.CondMinMABonus(curHP, maxHP))
					maxBase += float64(a.PassiveStats.CondMaxMABonus(curHP, maxHP))
				} else {
					minBase += float64(a.PassiveStats.CondMinWCBonus(curHP, maxHP))
					maxBase += float64(a.PassiveStats.CondMaxWCBonus(curHP, maxHP))
				}
			} else if ds != nil && ds.SkillCatalog != nil {
				pb := ds.SkillCatalog.ComputePassiveBonuses(a)
				if pb.WeaponFlatPlus > 0 {
					minBase += float64(pb.WeaponFlatPlus)
					maxBase += float64(pb.WeaponFlatPlus)
				}
				rateBoost := pb.WeaponRatePermille
				if isMag {
					rateBoost += pb.MARateUp
				} else {
					rateBoost += pb.WCRateUp
				}
				if rateBoost > 0 {
					minBase += (minBase * float64(rateBoost)) / 1000.0
					maxBase += (maxBase * float64(rateBoost)) / 1000.0
				}
			}
		case *ZoneMonster:
			if isMag {
				lo, hi := a.EffectiveMA(a.MinMA, a.MaxMA)
				minBase, maxBase = float64(lo), float64(hi)
			} else {
				lo, hi := a.EffectiveWC(a.MinWC, a.MaxWC)
				minBase, maxBase = float64(lo), float64(hi)
			}
		case *ZonePet:
			a.mu.RLock()
			minBase = float64(a.MinDmg)
			maxBase = float64(a.MaxDmg)
			a.mu.RUnlock()
		default:
			minBase, maxBase = 1, 1
		}
	}

	if arg.Skill != nil && (kind == ROEPhysicalSkill || kind == ROEMagicalSkill) {
		empBonus := float64(arg.Skill.EmpowerDamageBonus(arg.EmpDmg))
		var minRate, maxRate, minAdd, maxAdd float64
		if isMag {
			minRate = float64(arg.Skill.MinMARate)
			maxRate = float64(arg.Skill.MaxMARate)
			minAdd = float64(arg.Skill.MinMA)
			maxAdd = float64(arg.Skill.MaxMA)
		} else {
			minRate = float64(arg.Skill.MinWCRate)
			maxRate = float64(arg.Skill.MaxWCRate)
			minAdd = float64(arg.Skill.MinWC)
			maxAdd = float64(arg.Skill.MaxWC)
		}
		minBase = minBase + (minBase*minRate)/1000.0 + minAdd + empBonus
		maxBase = maxBase + (maxBase*maxRate)/1000.0 + maxAdd + empBonus
	}

	if maxBase < minBase {
		maxBase = minBase
	}
	val := minBase
	span := int(maxBase - minBase)
	if span > 0 {
		val += float64(roeRand(&arg, span+1))
	}
	if val < 1.0 {
		val = 1.0
	}
	return val
}

// roeCalcDefendPower implementa NormalPY::roe_DefendPower (0x00501FA0) y NormalMA::roe_DefendPower (0x00502C20)
// usando los parámetros crudos SIN FreeStat.
func roeCalcDefendPower(kind ROERuleKind, arg ROEArg) float64 {
	isMag := kind == ROENormalMA || kind == ROEMagicalSkill
	var def float64
	switch d := arg.Defender.(type) {
	case *ZonePlayer:
		if isMag {
			def = float64(d.ROERawMR())
		} else {
			def = float64(d.ROERawAC())
		}
		if d.PassiveStats.Computed {
			// ChangeByConditionParam (HpDownAcUp / DownAcHp, 0x0050206A / 0x00502CEA)
			curHP := d.MaxHP
			if d.Char != nil {
				curHP = d.Char.CurHP
			}
			maxHP := int(d.EffectiveMaxHP())
			if isMag {
				def += float64(d.PassiveStats.CondMRBonus(curHP, maxHP))
			} else {
				def += float64(d.PassiveStats.CondACBonus(curHP, maxHP))
			}
		}
	case *ZoneMonster:
		if isMag {
			def = float64(d.EffectiveMR())
		} else {
			def = float64(d.EffectiveAC())
		}
	case *ZonePet:
		d.mu.RLock()
		if isMag {
			def = float64(d.MDef)
		} else {
			def = float64(d.Def)
		}
		d.mu.RUnlock()
	default:
		def = 1.0
	}
	if def < 1.0 {
		def = 1.0
	}
	return def
}

// ROECalcHealAttackDamage implementa RuleOfEngagementHealAttack::roe_CalcDamage (re/XelZone.exe @ 0x005002A0):
// aplica daño por habilidades con SS_UNDEADTODMG (7) exclusivamente sobre monstruos Undead (RaceType == 16 / 0x10).
func ROECalcHealAttackDamage(arg ROEArg, ds *DataStore) ROEResult {
	res := ROEResult{Hit: true, AngleRate: 1000, LvGapRate: 1000}
	mob, ok := arg.Defender.(*ZoneMonster)
	if !ok || mob == nil || mob.RaceType != 0x10 {
		res.Hit = false
		return res
	}
	healVal := calcOfficialSkillHeal(arg.Skill, arg.EmpDmg)
	if healVal <= 0 {
		if arg.Skill != nil && arg.Skill.SpecialVal(SS_UNDEADTODMG) > 0 {
			healVal = arg.Skill.SpecialVal(SS_UNDEADTODMG)
		} else {
			healVal = 1
		}
	}
	var cat *SkillCatalog
	if ds != nil {
		cat = ds.SkillCatalog
	}
	attLv := roeEntityLevel(arg.Attacker)
	defLv := roeEntityLevel(arg.Defender)
	_, attIsPly := arg.Attacker.(*ZonePlayer)
	res.LvGapRate = ROELevelGapRate(cat, attIsPly, false, attLv, defLv)
	dmg := (healVal * res.LvGapRate) / 1000
	skillRate := arg.SkillRate
	if skillRate <= 0 {
		skillRate = 1000
	}
	dmg = (dmg * skillRate) / 1000
	if dmg < 1 {
		dmg = 1
	}
	res.Damage = dmg
	return res
}

// ROEEvaluate ejecuta el pipeline completo 1:1 de RulesOfEngagement::roe_CalcDamage (0x00505C00)
// junto con roe_HitRate, roe_ShieldBlock, roe_IsDamageImmune, roe_CriticalRate, DamageByAngle y DamageLvGap*.
func ROEEvaluate(kind ROERuleKind, arg ROEArg, ds *DataStore) ROEResult {
	if kind == ROEHealAttack {
		return ROECalcHealAttackDamage(arg, ds)
	}

	res := ROEResult{AngleRate: 1000, LvGapRate: 1000}
	if arg.Defender == nil {
		res.IsImmune = true
		return res
	}

	isMag := kind == ROENormalMA || kind == ROEMagicalSkill

	// Paso 0: HitRate y ShieldBlock (salvo ForceHit / StaticDamage > 0)
	if arg.ForceHit || arg.StaticDamage > 0 {
		res.Hit = true
		res.HitRatePermille = 1000
	} else {
		hitRate, blocked, blockRate := ROECalcHitRate(kind, arg, ds)
		res.HitRatePermille = hitRate
		res.ShieldBlockPermille = blockRate
		if blocked {
			res.IsBlocked = true
			res.IsMissed = true
			return res
		}
		if hitRate <= 0 || (hitRate < 1000 && roeRand(&arg, 1000) >= hitRate) {
			res.IsMissed = true
			return res
		}
		res.Hit = true
	}

	// Paso 1: Verificar AbState 0x16D (365 -> daño fijo 1) y 0xC9/0xCA (absorción daño->heal)
	switch d := arg.Defender.(type) {
	case *ZoneMonster:
		if d.ActiveStates != nil {
			if _, ok := d.ActiveStates[0x16D]; ok {
				res.IsOneDmg = true
			}
			if (!isMag && d.ActiveStates[0xC9] != nil) || (isMag && d.ActiveStates[0xCA] != nil) {
				res.AbsorbToHeal = true
			}
		}
	case *ZonePlayer:
		if d.HasAbState(0x16D) {
			res.IsOneDmg = true
		}
		if (!isMag && d.HasAbState(0xC9)) || (isMag && d.HasAbState(0xCA)) {
			res.AbsorbToHeal = true
		}
	}

	if res.IsOneDmg {
		res.Damage = 1
		return res
	}

	// Paso 2: roe_IsDamageImmune (0x005043E0 / 0x005044E0)
	if ROEIsDamageImmune(arg.Defender, isMag, arg.RandFn) {
		res.IsImmune = true
		res.Damage = 0
		return res
	}

	// Override GM &staticdamage (Zone.exe ac_staticdamage @ 0x0041DFD0)
	if arg.StaticDamage > 0 {
		res.Damage = arg.StaticDamage
		res.IsCrit = arg.ForceCrit
		return res
	}

	// Paso 3: Roll de crítico (roe_CriticalRate vs rand(1000)) + roe_CriticalStun (0x00500070 -> 0x00500170 = 200/1000)
	if !arg.DisableCrit {
		res.CritRatePermille = ROECalcCritRate(kind, arg, ds)
		if arg.ForceCrit || roeRand(&arg, 1000) < res.CritRatePermille {
			res.IsCrit = true
			if roeRand(&arg, 1000) < 200 {
				res.TriggerCritStun = true
			}
		}
	}

	// Paso 4: AttackPower, DefendPower y roe_Damage (multiplicativo + FreeStat)
	atk := roeCalcAttackPower(kind, arg, ds)
	def := roeCalcDefendPower(kind, arg)
	attLv := roeEntityLevel(arg.Attacker)
	defLv := roeEntityLevel(arg.Defender)

	var attFreeAtk, defFreeDef int
	if attP, ok := arg.Attacker.(*ZonePlayer); ok && attP != nil {
		if isMag {
			attFreeAtk = attP.FreeBonus.MagicAttack
		} else {
			attFreeAtk = attP.FreeBonus.PhysicalAttack
		}
	}
	if defP, ok := arg.Defender.(*ZonePlayer); ok && defP != nil {
		if isMag {
			defFreeDef = defP.FreeBonus.MagicDef
		} else {
			defFreeDef = defP.FreeBonus.PhysicalDef
		}
	}

	var dmgFloat float64
	if isMag {
		dmgFloat = ROENormalMADamage(atk, def, attLv, arg.SkillRate, attFreeAtk, defFreeDef)
	} else {
		dmgFloat = ROENormalPYDamage(atk, def, attLv, arg.SkillRate, attFreeAtk, defFreeDef)
	}

	// Paso 5: Factor elemental/atributo (1024 ratio en 0x0050605C..0x005060B9)
	dmgFloat = ROEApplyAttrFactor(dmgFloat, arg.AttAttr, arg.DefAttr)

	// Paso 6: Multiplicador Crítico Oficial 2.0x + CriDmgUpRate/1000 (0x005060BC..0x005060F8)
	if res.IsCrit {
		criDmgUpRate := 0
		if attP, ok := arg.Attacker.(*ZonePlayer); ok && attP != nil {
			if isMag {
				criDmgUpRate += int(attP.EquipMagCriDamPlus)
			} else {
				criDmgUpRate += int(attP.EquipCriDamPlus)
			}
			if attP.PassiveStats.Computed {
				criDmgUpRate += attP.PassiveStats.CriDmgUpRate
			} else if ds != nil && ds.SkillCatalog != nil {
				criDmgUpRate += ds.SkillCatalog.ComputePassiveBonuses(attP).CriDmgUpRate
			}
		}
		dmgFloat = ROEApplyCritMultiplier(dmgFloat, criDmgUpRate)
	}

	// Paso 7: DamageByAngle.json × arg.DmgMultiplier / 1000.0 (0x00506100..0x00506187)
	angleRate := 1000
	computedAngleDeg := arg.AngleDeg
	if computedAngleDeg < 0 && arg.Attacker != nil && arg.Defender != nil {
		ax, ay := arg.Attacker.GetPosition()
		dx, dy := arg.Defender.GetPosition()
		var defFacing int16
		switch d := arg.Defender.(type) {
		case *ZoneMonster:
			defFacing = d.GetDirect()
		case *ZonePlayer:
			defFacing = int16(d.Rotation) * 2
		}
		computedAngleDeg = CalculateAngleDeg(float64(ax), float64(ay), float64(dx), float64(dy), defFacing)
	}
	if ds != nil && ds.CombatStore != nil && computedAngleDeg >= 0 {
		_, defIsMob := arg.Defender.(*ZoneMonster)
		angleRate = ds.CombatStore.GetAngleDamageRate(defIsMob, computedAngleDeg)
	}
	res.AngleRate = angleRate

	dmgMult := arg.DmgMultiplier
	if dmgMult <= 0 {
		dmgMult = 1000
	}
	// Extensiones 9.7.7: SS_EXT_UTMOST_ARROW (74) y SS_EXT_BACKSTAB (77, espalda >= 135°)
	if arg.Skill != nil {
		dmgMult = ApplySkillBackStabAndUtmostMultiplier(arg.Skill, arg.Attacker, arg.Defender, dmgMult, computedAngleDeg)
	}
	if attP, ok := arg.Attacker.(*ZonePlayer); ok && attP != nil && attP.AbDamageRate != 0 {
		dmgMult += attP.AbDamageRate
		if dmgMult < 1 {
			dmgMult = 1
		}
	}

	dmgInt := int(((dmgFloat * float64(angleRate)) / 1000.0) * float64(dmgMult) / 1000.0)

	// SS_TARGETHPDOWNDMGUPRATE (57) (re/XelZone.exe @ 0x00581B09..0x00581B96)
	if arg.Skill != nil && arg.Skill.HasSpecial(SS_TARGETHPDOWNDMGUPRATE) {
		dmgInt = ApplyTargetHPDownDmgUpRate(arg.Skill, arg.Defender, dmgInt)
	}

	// KQItem.shn AbsoluteAttack (re/XelZone.exe @ 0x004CB172: [ebx+0x10C8], ej. KQ_InvincibleHammer = +30000)
	if attP, ok := arg.Attacker.(*ZonePlayer); ok && attP != nil && attP.EquipAbsoluteAttack > 0 {
		dmgInt += attP.EquipAbsoluteAttack
	}

	// Paso 8: defender.so_ply_DecreaseDmgPassiveSkill (0x005651E0)
	if defP, ok := arg.Defender.(*ZonePlayer); ok && defP != nil {
		if !defP.PassiveStats.Computed && ds != nil && ds.SkillCatalog != nil && len(defP.LearnedSkills) > 0 {
			defP.RecalculatePassiveStats(ds)
		}
		dmgInt = DecreaseDmgPassiveSkill(defP, arg.Attacker, dmgInt, ds)
	}

	// Paso 9: roe_LevelGapDamageRevision (0x00500180)
	var cat *SkillCatalog
	if ds != nil {
		cat = ds.SkillCatalog
	}
	_, attIsPly := arg.Attacker.(*ZonePlayer)
	_, attIsPet := arg.Attacker.(*ZonePet)
	_, defIsPly := arg.Defender.(*ZonePlayer)
	_, defIsPet := arg.Defender.(*ZonePet)
	res.LvGapRate = ROELevelGapRate(cat, attIsPly || attIsPet, defIsPly || defIsPet, attLv, defLv)
	dmgInt = (dmgInt * res.LvGapRate) / 1000

	// Paso 10: Piso mínimo 1 (0x005061C9..0x005061D4)
	if dmgInt <= 0 {
		dmgInt = 1
	}

	// Paso 11: Hooks de AbState post-daño (Fase 29F-1 y 29F-2)
	// - SubAbnormalStateActorDamageDownRate::sasa_Act_NormalDamageDown (0x004023D0)
	// - SubAbnormalStateDamageMinus / RangeDamageMinusAtk (0x004094D0 / 0x004095F0)
	// - SubAbnormalStateActorRangeIntercept (0x004074F0)
	// - SubAbnormalStateActorLastDmgRatio / DefSide / TimeAttack (0x00407570 / 0x00407650 / 0x0040BA30)
	if defP, ok := arg.Defender.(*ZonePlayer); ok && defP != nil && defP.AbDmgDownRate > 0 {
		dmgInt = ApplyNormalDamageDown(dmgInt, defP.AbDmgDownRate)
	}
	dmgInt = ApplyDamageMinusByRangeWithBase(arg.Attacker, arg.Defender, dmgInt, roeEffectiveRange(arg))
	var zMapRef *ZoneMap
	if defP, ok := arg.Defender.(*ZonePlayer); ok && defP != nil {
		zMapRef = defP.CurrentMap
	} else if attP, ok := arg.Attacker.(*ZonePlayer); ok && attP != nil {
		zMapRef = attP.CurrentMap
	}
	dmgInt = ApplyRangeIntercept(zMapRef, arg.Attacker, arg.Defender, dmgInt)
	dmgInt = ApplyLastDmgRatioByAtk(arg.Attacker, dmgInt)
	dmgInt = ApplyLastDmgRatioByDef(arg.Defender, dmgInt, time.Now())

	res.Damage = dmgInt
	return res
}

// CriticalStunAbStateID es el índice oficial de AbState.shn (0x133 = 307 = StaCommonStun02)
// aplicado por RulesOfEngagement::roe_CriticalStun (re/XelZone.exe @ 0x00500070).
const CriticalStunAbStateID uint16 = 0x133

// ApplyCriticalStunIfTriggered ejecuta la aplicación de AbState 0x133 (StaCommonStun02, strength=1,
// EnchantFrom=EF_JUSTENCHANTSWING=4) cuando ROEEvaluate marca TriggerCritStun (roe_CriticalStun @ 0x00500070).
func (h *Handler) ApplyCriticalStunIfTriggered(zMap *ZoneMap, attacker, defender GridEntity, res ROEResult) bool {
	if !res.TriggerCritStun || defender == nil || h == nil || h.dataStore == nil || h.dataStore.SkillCatalog == nil {
		return false
	}
	cat := h.dataStore.SkillCatalog
	abDef := cat.LookupAbStateByIndex(CriticalStunAbStateID)
	if abDef == nil {
		return false
	}
	sub := cat.LookupSubAbState(abDef.SubAbState, 1)
	dur := 2 * time.Second
	if sub != nil && sub.KeepTimeMs > 0 {
		dur = time.Duration(sub.KeepTimeMs) * time.Millisecond
	}
	switch d := defender.(type) {
	case *ZonePlayer:
		if d.State == 3 || (d.Char != nil && d.Char.CurHP <= 0) {
			return false
		}
		var casterP *ZonePlayer
		if ap, ok := attacker.(*ZonePlayer); ok {
			casterP = ap
		}
		return h.applyOneAbStateToPlayerWithContext(casterP, d, abDef.ID, abDef.InxName, 1, dur, false, abDef, sub, EF_JUSTENCHANTSWING, 0)
	case *ZoneMonster:
		d.mu.RLock()
		dead := d.IsDead || d.CurHP <= 0
		d.mu.RUnlock()
		if dead || d.CheckAbStateResist(abDef.SubDispelIndex) {
			return false
		}
		if zMap != nil && IsRefuseAbStateOnMap(cat, zMap, zMap.MapID, abDef.InxName) {
			return false
		}
		d.mu.RLock()
		decision := CheckAndResolveAbStateSet(d.ActiveStates, cat, abDef, sub, 1)
		d.mu.RUnlock()
		if decision.Result == SAP_VANISH {
			return false
		}
		st := &ActiveAbState{
			ID:          abDef.ID,
			Name:        abDef.InxName,
			Level:       decision.ResolvedStrength,
			Duration:    dur,
			ExpiresAt:   time.Now().Add(dur),
			IsDebuff:    true,
			StateGrade:  int(abDef.StateGrade),
			EnchantFrom: EF_JUSTENCHANTSWING,
		}
		if attacker != nil {
			st.CasterHandle = attacker.GetHandle()
		}
		if sub != nil {
			st.StateType = uint16(sub.Type)
			st.SubType = uint16(sub.SubType)
			st.Actions = sub.Actions
			applySubAbStateActions(st, sub.Actions, d.MaxHP)
		}
		d.mu.Lock()
		if d.ActiveStates == nil {
			d.ActiveStates = make(map[uint16]*ActiveAbState)
		}
		for _, rid := range decision.ReplaceIDs {
			delete(d.ActiveStates, rid)
		}
		d.ActiveStates[abDef.ID] = st
		d.mu.Unlock()
		if zMap != nil {
			setCmd := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_ABSTATESET_CMD)
			setCmd.WriteUint16(d.Handle)
			setCmd.WriteUint32(uint32(abDef.ID))
			zMap.Broadcast(setCmd, 0)
		}
		return true
	}
	return false
}

// SkillEffectResolution clasifica los 17 valores de SkillEffectType (0..16) para el motor ROE y skill_blast.
type SkillEffectResolution struct {
	RuleKind       ROERuleKind
	ElementAttr    int  // Atributo elemental ofensivo para SE_FIREDAMAGE/SE_COLDDAMAGE/SE_LIGHTNINGDAMAGE
	IsPyRateDamage bool // SE_PYRATEDAMAGE (15): daño físico escalado/porcentual
	IsMaxHPDamage  bool // SE_EXT_TEVA_MAXHP_DAMAGE (16) / SS_EXT_TEVA_MAXHP_RATE (81)
	IsVolley       bool // SE_VOLLEY (12): proyectil/descarga múltiple física
}

// ResolveSkillEffectType clasifica el SkillEffectType oficial (0..16) de ActiveSkill.shn
// en la subclase de RulesOfEngagement y atributos elementales correspondientes.
func ResolveSkillEffectType(skill *SkillDef, target GridEntity) SkillEffectResolution {
	res := SkillEffectResolution{RuleKind: ROEPhysicalSkill}
	if skill == nil {
		return res
	}
	if skill.HasSpecial(SS_UNDEADTODMG) {
		if mob, isMob := target.(*ZoneMonster); isMob && mob.RaceType == 0x10 {
			res.RuleKind = ROEHealAttack
			return res
		}
	}
	if skill.EffectType == SE_EXT_TEVA_MAXHP_DAMAGE || skill.HasSpecial(SS_EXT_TEVA_MAXHP_RATE) {
		res.RuleKind = ROEMagicalSkill
		res.IsMaxHPDamage = true
		return res
	}
	switch skill.EffectType {
	case SE_PHYSICDAMAGE:
		res.RuleKind = ROEPhysicalSkill
	case SE_MAGICDAMAGE, SE_FIREDAMAGE, SE_COLDDAMAGE, SE_LIGHTNINGDAMAGE:
		res.RuleKind = ROEMagicalSkill
	case SE_VOLLEY:
		res.RuleKind = ROEPhysicalSkill
		res.IsVolley = true
	case SE_PYRATEDAMAGE:
		res.RuleKind = ROEPhysicalSkill
		res.IsPyRateDamage = true
	case SE_HEALING, SE_TELEPORT, SE_REVIVAL, SE_CURE, SE_DISPEL, SE_WHOLEHEAL, SE_DEFAULT, SE_SUMMON, SE_METAMORPHOSIS:
		if skill.IsMagical() {
			res.RuleKind = ROEMagicalSkill
		} else {
			res.RuleKind = ROEPhysicalSkill
		}
	default:
		if skill.IsMagical() {
			res.RuleKind = ROEMagicalSkill
		}
	}
	return res
}
