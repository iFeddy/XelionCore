package zone

import (
	"math"
	"math/rand"
	"sort"
	"strings"
	"time"

	"github.com/iFeddy/XelionCore/pkg/protocol"
)

// Tablas estáticas oficiales de maestría de armas extraídas 1:1 del constructor
// de re/XelZone.exe @ 0x00444DB0 (0x008BEA40 = MstRt, 0x008BEA98 = MstPl).
// Indexadas por [twoHand (0..1)][weaponType (0..21)] -> slot de PassiveSkillDef.MstRt / MstPl:
//   0 = MstRtTmp/MstPlTmp (+0x66/+0x96)
//   1 = Sword1 (+0x6A/+0x9A)
//   2 = Hammer1 (+0x6E/+0x9E)
//   3 = Sword2 (+0x72/+0xA2)
//   4 = Axe2 (+0x76/+0xA6)
//   5 = Mace1 (+0x7A/+0xAA)
//   6 = Bow2 (+0x7E/+0xAE)
//   7 = CrossBow2 (+0x82/+0xB2)
//   8 = Wand2 (+0x86/+0xB6)
//   9 = Staff2 (+0x8A/+0xBA)
//   10 = Claw (+0x8E/+0xBE)
//   11 = DSword (+0x92/+0xC2)
//   -1 = quirk oficial 0x00444F3B (twoHand=1, wt=1 -> 0x96 = MstPlTmp)
var (
	passiveMasteryRtTable = [2][22]int{
		// twoHand == 0 (0x008BEA40..0x008BEA94)
		{
			0,  // 0
			1,  // 1: Sword1 (0x6A)
			0,  // 2
			0,  // 3
			0,  // 4
			5,  // 5: Mace1 (0x7A)
			0,  // 6
			0,  // 7
			0,  // 8
			0,  // 9
			0,  // 10
			0,  // 11
			0,  // 12
			2,  // 13: Hammer1 (0x6E)
			0,  // 14
			0,  // 15
			0,  // 16
			11, // 17: DSword (0x92)
			10, // 18: Claw (0x8E)
			0,  // 19
			0,  // 20
			0,  // 21
		},
		// twoHand == 1 (0x008BEAF0..0x008BEB44)
		{
			0,  // 0
			-1, // 1: 0x00444F3B -> 0x96 (MstPlTmp)
			6,  // 2: Bow2 (0x7E)
			9,  // 3: Staff2 (0x8A)
			4,  // 4: Axe2 (0x76)
			0,  // 5
			0,  // 6
			0,  // 7
			0,  // 8
			0,  // 9
			7,  // 10: CrossBow2 (0x82)
			8,  // 11: Wand2 (0x86)
			0,  // 12
			0,  // 13
			0,  // 14
			0,  // 15
			0,  // 16
			11, // 17: DSword (0x92)
			10, // 18: Claw (0x8E)
			0,  // 19
			0,  // 20
			3,  // 21: Sword2 (0x72)
		},
	}

	passiveMasteryPlTable = [2][22]int{
		// twoHand == 0 (0x008BEA98..0x008BEAEC)
		{
			0,  // 0
			1,  // 1: Sword1 (0x9A)
			0,  // 2
			0,  // 3
			0,  // 4
			5,  // 5: Mace1 (0xAA)
			0,  // 6
			0,  // 7
			0,  // 8
			0,  // 9
			0,  // 10
			0,  // 11
			0,  // 12
			2,  // 13: Hammer1 (0x9E)
			0,  // 14
			0,  // 15
			0,  // 16
			11, // 17: DSword (0xC2)
			10, // 18: Claw (0xBE)
			0,  // 19
			0,  // 20
			0,  // 21
		},
		// twoHand == 1 (0x008BEB48..0x008BEB9C)
		{
			0,  // 0
			0,  // 1: MstPlTmp (0x96)
			6,  // 2: Bow2 (0xAE)
			9,  // 3: Staff2 (0xBA)
			4,  // 4: Axe2 (0xA6)
			0,  // 5
			0,  // 6
			0,  // 7
			0,  // 8
			0,  // 9
			7,  // 10: CrossBow2 (0xB2)
			8,  // 11: Wand2 (0xB6)
			0,  // 12
			0,  // 13
			0,  // 14
			0,  // 15
			0,  // 16
			11, // 17: DSword (0xC2)
			10, // 18: Claw (0xBE)
			0,  // 19
			0,  // 20
			3,  // 21: Sword2 (0xA2)
		},
	}
)

// ResolvePassiveMasteryValues extrae (rtVal, plVal) de un PassiveSkillDef usando las tablas
// oficiales 0x008BEA40 / 0x008BEA98 de re/XelZone.exe @ 0x00445AA1..0x00445AE7.
func ResolvePassiveMasteryValues(ps *PassiveSkillDef, weaponType uint8, twoHand bool) (rtVal, plVal int) {
	if ps == nil {
		return 0, 0
	}
	th := 0
	if twoHand {
		th = 1
	}
	rtSlot, plSlot := 0, 0
	if weaponType < 22 {
		rtSlot = passiveMasteryRtTable[th][weaponType]
		plSlot = passiveMasteryPlTable[th][weaponType]
	}

	if rtSlot == -1 {
		rtVal = ps.MstPlTmp
	} else if rtSlot == 0 {
		rtVal = ps.MstRtTmp
	} else if rtSlot >= 1 && rtSlot < len(ps.MstRt) {
		rtVal = ps.MstRt[rtSlot]
	}

	if plSlot == 0 {
		plVal = ps.MstPlTmp
	} else if plSlot >= 1 && plSlot < len(ps.MstPl) {
		plVal = ps.MstPl[plSlot]
	}
	return rtVal, plVal
}

// IsMagicMasteryWeapon replica re/XelZone.exe @ 0x00445AE7..0x00445AEF:
// WeaponType == 3 (Staff2) o 11 (Wand2) aplican sus bonos de maestría a MA en vez de WC.
func IsMagicMasteryWeapon(weaponType uint8) bool {
	return weaponType == 3 || weaponType == 11
}

// ChangeByConditionParam replica 1:1 Parameter::ChangeByConditionParam de re/XelZone.exe:
//   - cbcp_Clear           (0x004C8ED0)
//   - cbcp_SetCondition    (0x004C8F10)
//   - cbcp_GetValue        (0x004C8FE0)
//   - cbcp_GetValue_Index  (0x004C9010)
//   - cbcp_MakeParam       (0x004CBB30)
//   - cbcp_MakeParam_Plus  (0x004CBCD0)
type ChangeByConditionParam struct {
	SkillID     uint16
	Condition   uint32
	Change      uint32
	BaseParam   int
	Rate        int
	MaxValueNum uint8
	Values      []int
}

// Clear replica cbcp_Clear (0x004C8ED0).
func (c *ChangeByConditionParam) Clear() {
	c.SkillID = 0xFFFF
	c.Condition = 0
	c.Change = 0
	c.BaseParam = 0
	c.Rate = 0
	c.MaxValueNum = 0
	c.Values = nil
}

// SetCondition replica cbcp_SetCondition (0x004C8F10):
// calcula MaxValueNum = ceil(1000 / condition) y reserva Values[MaxValueNum].
func (c *ChangeByConditionParam) SetCondition(skillID uint16, condition, change uint32) {
	c.SkillID = 0xFFFF
	c.Condition = 0
	c.Change = 0
	c.BaseParam = 0
	c.Rate = 0
	if condition == 0 || change == 0 {
		c.MaxValueNum = 0
		c.Values = nil
		return
	}
	c.SkillID = skillID
	c.Condition = condition
	c.Change = change

	count := 0
	rem := 1000
	for rem > 0 {
		rem -= int(condition)
		count++
		if count >= 255 {
			break
		}
	}
	c.MaxValueNum = uint8(count)
	c.Values = make([]int, count)
}

// MakeParam replica cbcp_MakeParam (0x004CBB30):
// para cada escalón i in [0..MaxValueNum-1], Values[i] = (baseParam * i * Change) / 1000.
func (c *ChangeByConditionParam) MakeParam(baseParam, rate int) {
	if (c.Condition == 0 && c.Change == 0) || c.MaxValueNum == 0 {
		return
	}
	c.BaseParam = baseParam
	c.Rate = rate
	if len(c.Values) < int(c.MaxValueNum) {
		c.Values = make([]int, c.MaxValueNum)
	}
	for i := 0; i < int(c.MaxValueNum); i++ {
		c.Values[i] = (baseParam * i * int(c.Change)) / 1000
	}
}

// MakeParamPlus replica cbcp_MakeParam_Plus (0x004CBCD0):
// para cada escalón i in [0..MaxValueNum-1], Values[i] = Change * (i + 1).
func (c *ChangeByConditionParam) MakeParamPlus(baseParam, rate int) {
	if (c.Condition == 0 && c.Change == 0) || c.MaxValueNum == 0 {
		return
	}
	c.BaseParam = baseParam
	c.Rate = rate
	if len(c.Values) < int(c.MaxValueNum) {
		c.Values = make([]int, c.MaxValueNum)
	}
	for i := 0; i < int(c.MaxValueNum); i++ {
		c.Values[i] = int(c.Change) * (i + 1)
	}
}

// GetValue replica cbcp_GetValue (0x004C8FE0):
// idx = currentValue / Condition; si idx < MaxValueNum retorna Values[idx], si no 0.
func (c *ChangeByConditionParam) GetValue(currentValue uint32) int {
	if c == nil || c.MaxValueNum == 0 || c.Condition == 0 {
		return 0
	}
	idx := currentValue / c.Condition
	if idx >= uint32(c.MaxValueNum) || int(idx) >= len(c.Values) {
		return 0
	}
	return c.Values[idx]
}

// GetValueIndex replica cbcp_GetValue_Index (0x004C9010):
// si 0 <= idx < MaxValueNum retorna Values[idx], si no 0.
func (c *ChangeByConditionParam) GetValueIndex(idx int) int {
	if c == nil || c.MaxValueNum == 0 || idx < 0 || idx >= int(c.MaxValueNum) || idx >= len(c.Values) {
		return 0
	}
	return c.Values[idx]
}

// HPLostPermille calcula ((maxHP - curHP) * 1000) / maxHP según re/XelZone.exe @ 0x00506704.
func HPLostPermille(curHP, maxHP int) uint32 {
	if maxHP <= 0 || curHP >= maxHP {
		return 0
	}
	if curHP < 0 {
		curHP = 0
	}
	return uint32(((maxHP - curHP) * 1000) / maxHP)
}

// PassiveParamContainer agrupa la totalidad de las 48 columnas de PassiveSkill.shn
// recalculadas por CharacterPassiveList::cpl_RecalcParam (re/XelZone.exe @ 0x00445940).
type PassiveParamContainer struct {
	Computed bool // true tras ejecutar RecalculatePassiveStats (cpl_RecalcParam)

	// Maestría de armas (separada por Staff/Wand -> MA vs resto -> WC)
	WeaponWCFlat int // [param+0x78C]
	WeaponWCRate int // permille bonus; [param+0x858] = 1000 + WeaponWCRate
	WeaponMAFlat int // [param+0x790]
	WeaponMARate int // permille bonus; [param+0x85C] = 1000 + WeaponMARate

	// Atributos y tasas pasivas
	SPRecover          int // [param+0x780] (+0xC6)
	TB                 int // [param+0x750] (+0xCA)
	MaxSP              int // [param+0x7C0] (+0xCE)
	MaxLP              int // [param+0x7F0] (+0xD2)
	Intel              int // [param+0x738] (+0xD6)
	CastingTimeRate    int // [param+0x850] (+0xDA, default 1000)
	MACriRate          int // [param+0x87C] (+0xDE)
	WCRateUp           int // permille bonus; [param+0x80C/0x810] = 1000 + WCRateUp (+0xE0)
	MARateUp           int // permille bonus; [param+0x820/0x824] = 1000 + MARateUp (+0xE4)
	HealUpRate         int // [param+0xCDA] (+0xF2)
	KeepTimeBuffUPRate int // [param+0xCD8] (+0xF4)
	CriDmgUpRate       int // [param+0xCDC] (+0xF6)
	DMGMinusRate       int // [param+0xDAC] (+0xFC)

	// Bonos condicionales ChangeByConditionParam (0x00445B98..0x00445C82)
	CBCPMinWC  ChangeByConditionParam // [param+0xCE0] HpDownDamegeUp / DownDamegeHp
	CBCPMaxWC  ChangeByConditionParam // [param+0xCFC] HpDownDamegeUp / DownDamegeHp
	CBCPMinMA  ChangeByConditionParam // [param+0xD18] HpDownDamegeUp / DownDamegeHp
	CBCPMaxMA  ChangeByConditionParam // [param+0xD34] HpDownDamegeUp / DownDamegeHp
	CBCPAC     ChangeByConditionParam // [param+0xD50] HpDownAcUp / DownAcHp
	CBCPMR     ChangeByConditionParam // [param+0xD6C] HpDownAcUp / DownAcHp
	CBCPMoveTB ChangeByConditionParam // [param+0xD88] MoveTBUpPlus (condition=1000)

	// Grupos de ActiveSkillGroup.shn referenciados por pasivas aprendidas (+0xF8 ActiveSkillGroupInx)
	ActiveSkillGroups map[uint32]uint16
}

// Reset limpia todos los parámetros pasivos a sus valores neutros oficiales.
func (ps *PassiveParamContainer) Reset() {
	*ps = PassiveParamContainer{
		CastingTimeRate: 1000,
	}
	ps.CBCPMinWC.Clear()
	ps.CBCPMaxWC.Clear()
	ps.CBCPMinMA.Clear()
	ps.CBCPMaxMA.Clear()
	ps.CBCPAC.Clear()
	ps.CBCPMR.Clear()
	ps.CBCPMoveTB.Clear()
}

// CondMinWCBonus evalúa CBCPMinWC según el porcentaje de HP perdido (0x0050672F).
func (ps *PassiveParamContainer) CondMinWCBonus(curHP, maxHP int) int {
	return ps.CBCPMinWC.GetValue(HPLostPermille(curHP, maxHP))
}

// CondMaxWCBonus evalúa CBCPMaxWC según el porcentaje de HP perdido (0x0050674A).
func (ps *PassiveParamContainer) CondMaxWCBonus(curHP, maxHP int) int {
	return ps.CBCPMaxWC.GetValue(HPLostPermille(curHP, maxHP))
}

// CondMinMABonus evalúa CBCPMinMA según el porcentaje de HP perdido (0x0050699F).
func (ps *PassiveParamContainer) CondMinMABonus(curHP, maxHP int) int {
	return ps.CBCPMinMA.GetValue(HPLostPermille(curHP, maxHP))
}

// CondMaxMABonus evalúa CBCPMaxMA según el porcentaje de HP perdido (0x005069BA).
func (ps *PassiveParamContainer) CondMaxMABonus(curHP, maxHP int) int {
	return ps.CBCPMaxMA.GetValue(HPLostPermille(curHP, maxHP))
}

// CondACBonus evalúa CBCPAC según el porcentaje de HP perdido (0x0050206A).
func (ps *PassiveParamContainer) CondACBonus(curHP, maxHP int) int {
	return ps.CBCPAC.GetValue(HPLostPermille(curHP, maxHP))
}

// CondMRBonus evalúa CBCPMR según el porcentaje de HP perdido (0x00502CEA).
func (ps *PassiveParamContainer) CondMRBonus(curHP, maxHP int) int {
	return ps.CBCPMR.GetValue(HPLostPermille(curHP, maxHP))
}

// CondMoveTBBonus evalúa CBCPMoveTB en índice 0 cuando el jugador se mueve (0x00501565).
func (ps *PassiveParamContainer) CondMoveTBBonus() int {
	return ps.CBCPMoveTB.GetValueIndex(0)
}

// RecalculatePassiveStats implementa 1:1 CharacterPassiveList::cpl_RecalcParam (re/XelZone.exe @ 0x00445940)
// y actualiza las tablas ChangeByConditionParam (cbcp_MakeParam / cbcp_MakeParam_Plus).
func (p *ZonePlayer) RecalculatePassiveStats(ds *DataStore) {
	if p == nil {
		return
	}
	p.PassiveStats.Reset()
	if ds == nil || ds.SkillCatalog == nil || len(p.LearnedSkills) == 0 || len(ds.SkillCatalog.PassivesByID) == 0 {
		p.MaxLP = p.BaseMaxLP()
		return
	}

	// 1. Resolver arma equipada: Slot 12 (Weapon) prioritario, fallback Slot 10 (Weapon2) (0x004459A8..0x004459D6)
	var weaponID uint16 = 0xFFFF
	if p.Char != nil && p.Char.Equips != nil {
		if id := p.Char.GetEquip(Slot_Weapon); id != 0 && id != 0xFFFF {
			weaponID = id
		} else if id2 := p.Char.GetEquip(Slot_Weapon2); id2 != 0 && id2 != 0xFFFF {
			weaponID = id2
		}
	}
	var weaponType uint8
	var weaponTwoHand bool
	hasWeaponInfo := false
	if weaponID != 0xFFFF && ds.ItemStore != nil {
		if info, ok := ds.ItemStore.GetItemInfo(weaponID); ok && info != nil {
			weaponType = info.WeaponType
			weaponTwoHand = info.TwoHand
			hasWeaponInfo = true
		}
	}

	// 2. Ordenar IDs de pasivas aprendidas en orden ascendente (0..999, exacto 0x004459DC..0x00445D48)
	passiveIDs := make([]uint16, 0, len(p.LearnedSkills))
	for skillNo := range p.LearnedSkills {
		if skillNo < PassiveSkillIDOffset {
			continue
		}
		rawID := skillNo - PassiveSkillIDOffset
		if rawID < 1000 {
			passiveIDs = append(passiveIDs, rawID)
		}
	}
	sort.Slice(passiveIDs, func(i, j int) bool { return passiveIDs[i] < passiveIDs[j] })

	psOut := &p.PassiveStats
	for _, rawID := range passiveIDs {
		def := ds.SkillCatalog.PassivesByID[rawID]
		if def == nil {
			continue
		}

		// Maestría de arma (0x00445A39..0x00445B31)
		if def.WeaponMastery != 0 && hasWeaponInfo {
			rtVal, plVal := ResolvePassiveMasteryValues(def, weaponType, weaponTwoHand)
			if IsMagicMasteryWeapon(weaponType) {
				if plVal != 0 {
					psOut.WeaponMAFlat = plVal
				}
				if rtVal != 0 {
					psOut.WeaponMARate = rtVal
				}
			} else {
				if plVal != 0 {
					psOut.WeaponWCFlat = plVal
				}
				if rtVal != 0 {
					psOut.WeaponWCRate = rtVal
				}
			}
		}

		// Resto de columnas de PassiveSkill.shn (0x00445B31..0x00445D37)
		if def.SPRecover != 0 {
			psOut.SPRecover = def.SPRecover
		}
		if def.TB != 0 {
			psOut.TB = def.TB
		}
		if def.MaxSP != 0 {
			psOut.MaxSP = def.MaxSP
		}
		if def.MaxLP != 0 {
			psOut.MaxLP = def.MaxLP
		}
		if def.Intel != 0 {
			psOut.Intel = def.Intel
		}
		if def.CastingTimeRate != 0 && def.CastingTimeRate != 1000 {
			psOut.CastingTimeRate = def.CastingTimeRate
		}
		if def.MACriRate != 0 {
			psOut.MACriRate = def.MACriRate
		}
		if def.HpDownDamegeUp != 0 && def.DownDamegeHp != 0 {
			cond := uint32(def.DownDamegeHp)
			chg := uint32(def.HpDownDamegeUp)
			psOut.CBCPMinWC.SetCondition(def.ID, cond, chg)
			psOut.CBCPMaxWC.SetCondition(def.ID, cond, chg)
			psOut.CBCPMinMA.SetCondition(def.ID, cond, chg)
			psOut.CBCPMaxMA.SetCondition(def.ID, cond, chg)
		}
		if def.HpDownAcUp != 0 && def.DownAcHp != 0 {
			cond := uint32(def.DownAcHp)
			chg := uint32(def.HpDownAcUp)
			psOut.CBCPAC.SetCondition(def.ID, cond, chg)
			psOut.CBCPMR.SetCondition(def.ID, cond, chg)
		}
		if def.MoveTBUpPlus != 0 {
			psOut.CBCPMoveTB.SetCondition(def.ID, 1000, uint32(def.MoveTBUpPlus))
		}
		// Si ActiveSkillGroupInx != 0 (ej. HealReinforce01..04 grupo 98, BiffTimeIncrease01..04 grupo 99),
		// sus bonos HealUpRate / KeepTimeBuffUPRate se aplican de forma acotada vía GetSkillGroupBonus,
		// evitando doble conteo y filtración hacia skills fuera del grupo.
		if def.ActiveSkillGroupInx == 0 {
			if def.HealUpRate != 0 {
				psOut.HealUpRate = def.HealUpRate
			}
			if def.KeepTimeBuffUPRate != 0 {
				psOut.KeepTimeBuffUPRate = def.KeepTimeBuffUPRate
			}
		}
		if def.CriDmgUpRate != 0 {
			psOut.CriDmgUpRate = def.CriDmgUpRate
		}
		if def.ActiveSkillGroupInx == 0 {
			if def.WCRateUp > 0 {
				psOut.WCRateUp = def.WCRateUp
			}
			if def.MARateUp > 0 {
				psOut.MARateUp = def.MARateUp
			}
		}
		if def.ActiveSkillGroupInx != 0 {
			if psOut.ActiveSkillGroups == nil {
				psOut.ActiveSkillGroups = make(map[uint32]uint16)
			}
			psOut.ActiveSkillGroups[def.ActiveSkillGroupInx] = def.ID
		}
		if def.DMGMinusRate != 0 {
			psOut.DMGMinusRate = def.DMGMinusRate
		}
	}

	// 3. Poblar los 7 ChangeByConditionParam con los valores efectivos base actuales (cbcp_MakeParam / cbcp_MakeParam_Plus)
	psOut.Computed = true
	p.RefreshPassiveCBCP()
	p.MaxLP = p.BaseMaxLP() + psOut.MaxLP
}

// RefreshPassiveCBCP actualiza los valores precalculados de los 7 ChangeByConditionParam
// a partir de los parámetros crudos actuales (MinWC, MaxWC, MinMA, MaxMA, AC, MR).
func (p *ZonePlayer) RefreshPassiveCBCP() {
	if p == nil {
		return
	}
	ps := &p.PassiveStats
	ps.CBCPMinWC.MakeParam(int(p.ROERawMinWC()), 1024)
	ps.CBCPMaxWC.MakeParam(int(p.ROERawMaxWC()), 1024)
	ps.CBCPMinMA.MakeParam(int(p.ROERawMinMA()), 1024)
	ps.CBCPMaxMA.MakeParam(int(p.ROERawMaxMA()), 1024)
	ps.CBCPAC.MakeParam(int(p.ROERawAC()), 1024)
	ps.CBCPMR.MakeParam(int(p.ROERawMR()), 1024)
	ps.CBCPMoveTB.MakeParamPlus(int(p.EffectiveTB()), 1024)
}

// BaseMaxLP devuelve el MaxLP base de la clase (ej. 100 para Crusader/Templar/etc. si existe, o 0).
func (p *ZonePlayer) BaseMaxLP() int {
	if p == nil {
		return 0
	}
	return p.BaseLP
}

// fiestaDirFromDelta calcula el ángulo discreto en unidades Fiesta de 2 grados [0..179]
// replicando la tabla de dirección de re/XelZone.exe @ 0x00401330.
func fiestaDirFromDelta(dx, dy int) int {
	rad := math.Atan2(float64(dy), float64(dx))
	deg := rad * 180.0 / math.Pi
	if deg < 0 {
		deg += 360.0
	}
	d := int(math.Round(deg/2.0)) % 180
	if d < 0 {
		d += 180
	}
	return d
}

// DecreaseDmgPassiveSkill replica 1:1 ShinePlayer::so_ply_DecreaseDmgPassiveSkill (re/XelZone.exe @ 0x005651E0..0x00565399):
//   - Solo aplica si atacante es Monster (type == 5) y defender.PassiveStats.DMGMinusRate > 0.
//   - Lee DMG_MinusArea desde SingleData.shn (valor oficial = 300).
//   - Verifica distancia² <= DMG_MinusArea² y (defX, defY) != (attX, attY).
//   - Calcula diferencia angular en unidades de 2° (0..179): si diff > 90 -> abs(diff - 180).
//   - Si diff <= 45 (<= 90°): NO reduce daño; si diff > 45: dmg -= (dmg * DMGMinusRate) / 1000.
func DecreaseDmgPassiveSkill(defender *ZonePlayer, attacker GridEntity, dmg int, ds *DataStore) int {
	if defender == nil || attacker == nil || dmg <= 0 {
		return dmg
	}
	mob, isMob := attacker.(*ZoneMonster)
	if !isMob || mob == nil {
		return dmg
	}
	rate := defender.PassiveStats.DMGMinusRate
	if rate <= 0 {
		return dmg
	}

	area := 300
	if ds != nil {
		if v, ok := ds.GetSingleData("DMG_MinusArea"); ok && v > 0 {
			area = int(v)
		}
	}

	defX, defY := defender.GetPosition()
	attX, attY := mob.GetPosition()
	dx := defX - attX
	dy := defY - attY
	if dx*dx+dy*dy > area*area {
		return dmg
	}
	if dx == 0 && dy == 0 {
		return dmg
	}

	dirToPlayer := fiestaDirFromDelta(dx, dy)
	mobFacing := (int(mob.GetDirect()) / 2) % 180
	if mobFacing < 0 {
		mobFacing += 180
	}

	diff := mobFacing - dirToPlayer
	if diff < 0 {
		diff = -diff
	}
	if diff > 90 {
		// Exacto 0x00565320..0x0056534B: envuelve en múltiplos de 180 (0xB4) y toma abs
		k := (diff-91)/180 + 1
		diff -= k * 180
		if diff < 0 {
			diff = -diff
		}
	}
	if diff <= 45 {
		return dmg
	}

	return dmg - (dmg*rate)/1000
}

// TriggerPassiveSetAbstate replica 1:1 ShinePlayer::so_ply_PassiveSetAbstate (0x005798E0) ->
// CharacterPassiveList::cpl_SetAbstate (0x00446A10) usando PSkillSetAbstate.shn (16 filas).
//
// Condiciones oficiales (PS_ConditionEnum):
//   - PS_CBOWATKRATEKNOCKBACK (0): requiere flag==true (hit) y CrossBow equipado (WeaponType==10) -> aplica al objetivo.
//   - PS_SKILLSPUSEDOWN (1):       proc al usar skill/ataque -> aplica al caster.
//   - PS_AREAENEMYSPDOWN (2):      proc en skill AoE -> aplica al objetivo/caster.
//   - PS_MEDMGMISSCRIUPRATE (3):   requiere flag==true (miss) -> aplica al caster.
func (h *Handler) TriggerPassiveSetAbstate(caster *ZonePlayer, cond uint32, target GridEntity, flag bool, randFn func(int) int) bool {
	if h == nil || h.dataStore == nil || h.dataStore.SkillCatalog == nil || caster == nil || target == nil {
		return false
	}
	if cond >= MAX_PS_CONDITIONENUM || len(caster.LearnedSkills) == 0 {
		return false
	}
	if randFn == nil {
		randFn = rand.Intn
	}

	cat := h.dataStore.SkillCatalog
	passiveIDs := make([]uint16, 0, len(caster.LearnedSkills))
	for skillNo := range caster.LearnedSkills {
		if skillNo < PassiveSkillIDOffset {
			continue
		}
		passiveIDs = append(passiveIDs, skillNo-PassiveSkillIDOffset)
	}
	sort.Slice(passiveIDs, func(i, j int) bool { return passiveIDs[i] < passiveIDs[j] })

	appliedAny := false
	for _, rawID := range passiveIDs {
		pdef := cat.PassivesByID[rawID]
		if pdef == nil || pdef.InxName == "" {
			continue
		}
		entries := cat.PSkillSetAbstates[strings.ToLower(pdef.InxName)]
		if len(entries) == 0 {
			continue
		}
		for _, entry := range entries {
			if entry.Condition != cond {
				continue
			}
			switch cond {
			case PS_CBOWATKRATEKNOCKBACK:
				if !flag {
					continue
				}
				wpn := PlayerEquippedWeapon(caster, h.dataStore)
				if wpn == nil || wpn.WeaponType != 10 {
					continue
				}
			case PS_MEDMGMISSCRIUPRATE:
				if !flag {
					continue
				}
			case PS_SKILLSPUSEDOWN, PS_AREAENEMYSPDOWN:
				// Sin filtro adicional de flag en 0x00446B3E
			default:
				continue
			}

			if entry.ConditionRate == 0 {
				continue
			}
			if entry.ConditionRate < 1000 && randFn(1000) >= int(entry.ConditionRate) {
				continue
			}

			abID, dur, abDef, sub, ok := h.resolveAbStateInfo(entry.AbStateInx, int(entry.Strength))
			if !ok {
				continue
			}
			if caster.PassiveStats.KeepTimeBuffUPRate > 0 && IsAbStateDefBuff(abDef) {
				dur += time.Duration((int64(dur) * int64(caster.PassiveStats.KeepTimeBuffUPRate)) / 1000)
			}

			switch t := target.(type) {
			case *ZonePlayer:
				isBuff := IsAbStateDefBuff(abDef)
				h.applyOneAbStateToPlayer(t, abID, entry.AbStateInx, int(entry.Strength), dur, isBuff, sub)
				appliedAny = true
			case *ZoneMonster:
				if abDef != nil && t.CheckAbStateResist(abDef.SubDispelIndex) {
					continue
				}
				st := &ActiveAbState{
					ID:        abID,
					Name:      entry.AbStateInx,
					Level:     int(entry.Strength),
					Duration:  dur,
					ExpiresAt: time.Now().Add(dur),
					IsDebuff:  true,
				}
				if sub != nil {
					applySubAbStateActions(st, sub.Actions, int(t.MaxHP))
				}
				t.mu.Lock()
				if t.ActiveStates == nil {
					t.ActiveStates = make(map[uint16]*ActiveAbState)
				}
				t.ActiveStates[abID] = st
				t.mu.Unlock()
				if caster.CurrentMap != nil {
					setCmd := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_ABSTATESET_CMD)
					setCmd.WriteUint16(t.Handle)
					setCmd.WriteUint32(uint32(abID))
					caster.CurrentMap.Broadcast(setCmd, 0)
				}
				appliedAny = true
			}
		}
	}
	return appliedAny
}

// CheckPassivePreSkill replica 1:1 CharacterPassiveList::cpl_PreSkillCheck (re/XelZone.exe @ 0x00445810):
// si DemandSk está vacío o comienza por '-' (0x2D), retorna true; de lo contrario valida que la pasiva
// prerrequisito exista en PassiveSkill.shn y esté aprendida por el jugador.
func CheckPassivePreSkill(player *ZonePlayer, ps *PassiveSkillDef, cat *SkillCatalog) bool {
	if ps == nil {
		return false
	}
	demand := strings.TrimSpace(ps.DemandSk)
	if demand == "" || demand[0] == '-' {
		return true
	}
	if player == nil || cat == nil {
		return false
	}
	reqDef := cat.GetPassiveByInx(demand)
	if reqDef == nil {
		return false
	}
	return player.HasSkill(reqDef.DBID)
}

// CheckActivePreSkill replica 1:1 CharaterSkillList::csl_PreSkillCheck (re/XelZone.exe @ 0x00447110):
// si DemandSk está vacío o comienza por '-' (0x2D), retorna true; de lo contrario valida que la skill
// activa prerrequisito exista en ActiveSkill.shn y esté aprendida por el jugador.
func CheckActivePreSkill(player *ZonePlayer, sk *SkillDef, cat *SkillCatalog) bool {
	if sk == nil {
		return false
	}
	demand := strings.TrimSpace(sk.DemandSk)
	if demand == "" || demand[0] == '-' {
		return true
	}
	if player == nil || cat == nil {
		return false
	}
	reqDef := cat.GetByInx(demand)
	if reqDef == nil {
		return false
	}
	return player.HasSkill(reqDef.ID)
}
