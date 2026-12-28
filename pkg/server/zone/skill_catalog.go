package zone

import (
	"encoding/binary"
	"sort"
	"strings"

	"github.com/iFeddy/XelionCore/pkg/data/shn"
)

// SkillAbStateEntry representa uno de los 4 estados anormales (StaNameA..D) que una skill puede aplicar.
type SkillAbStateEntry struct {
	Name     string
	Strength int
	SucRate  int
}

// SkillSpecialEntry representa un par SpecialIndex/SpecialValue de ActiveSkill.shn (A..E).
type SkillSpecialEntry struct {
	Index uint32
	Value int
}

// SkillDef representa una habilidad activa cargada desde ActiveSkill.shn + ActiveSkillInfoServer.shn
// con paridad de campos respecto a SkillDataBox::SkillDataIndex en Zone.exe.
type SkillDef struct {
	ID               uint16
	InxName          string
	Name             string
	Grade            int
	Step             int
	MaxStep          int
	DemandType       uint32
	DemandSk         string
	UseItem          uint16
	ItemNumber       int
	ItemOption       int
	DemandItem1      uint16
	DemandItem2      uint16
	SP               int
	SPRate           int
	HP               int
	HPRate           int
	LP               int
	Range            int
	First            uint32
	Last             uint32
	IsMovingSkill    bool
	UsableDegree     uint16
	DirectionRotate  uint16
	SkillDegree      uint16
	SkillTargetState uint32
	CastTimeMs       int
	DlyTimeMs        int
	DlyGroupNum      int
	DlyTimeGroupMs   int

	// Escalado físico (RulesOfEngagementPhisycalSkill::roe_AttackPower 0x00506B40)
	MinWC     int
	MinWCRate int
	MaxWC     int
	MaxWCRate int

	// Escalado mágico (RulesOfEngagementMagicalSkill::roe_AttackPower 0x00506ED0)
	MinMA     int
	MinMARate int
	MaxMA     int
	MaxMARate int

	AC           int
	MR           int
	Area         int
	TargetNumber int
	UseClass     uint32
	DemandLv     int  // Nivel requerido oficial (ItemInfo.shn scroll DemandLv / ActiveSkillView.shn uiDemandLv)
	HasScroll    bool // true si existe libro/scroll de aprendizaje (Class == 11) en ItemInfo.shn (Zone.exe ac_AllLearnSKill VA 0x004213AF)

	AbStates [4]SkillAbStateEntry

	// Tablas de empoderamiento (ActiveSkill.shn nIMPT y nT0..nT3)
	// nIMPT: 4 columnas consecutivas de peso/importancia de empoderamiento
	// Track 0 (nT0): Damage / Heal bonus (Zone.exe +0x1BB)
	// Track 1 (nT1): SP reduction (Zone.exe +0x1CF)
	// Track 2 (nT2): AbState duration bonus in ms (Zone.exe +0x1E3)
	// Track 3 (nT3): Cooldown reduction in ms (Zone.exe +0x1F7)
	NIMPT           [4]int
	EmpowerDamage   [5]int
	EmpowerSP       [5]int
	EmpowerKeepTime [5]int
	EmpowerCoolTime [5]int

	EffectType       uint32
	Specials         [5]SkillSpecialEntry
	SkillClassifiers [3]string
	CannotInside     bool
	DemandSoul       uint8
	HitID            uint16

	// Campos de ActiveSkillInfoServer.shn
	UsualAttack   bool
	PyHitRate     int
	MaHitRate     int
	PsySucRate    int
	MagSucRate    int
	StaLevel      uint8
	DmgIncRate    int
	DmgIncValue   uint16
	SkillHitType  uint32
	ItemUseSkill  bool
	AggroPerDmg   int
	AbsoluteAggro int
	AttackStart   uint8
	AttackEnd     uint8
	SwingTime     uint16
	HitTime       uint16
	AddSoul       uint8
}

// HasSpecial verifica si alguno de los 5 slots SpecialIndex de ActiveSkill.shn coincide con idx.
func (s *SkillDef) HasSpecial(idx int) bool {
	if s == nil {
		return false
	}
	for _, sp := range s.Specials {
		if int(sp.Index) == idx {
			return true
		}
	}
	return false
}

// SpecialVal devuelve el SpecialValue asociado al primer slot SpecialIndex == idx (o 0 si no existe).
func (s *SkillDef) SpecialVal(idx int) int {
	if s == nil {
		return 0
	}
	for _, sp := range s.Specials {
		if int(sp.Index) == idx {
			return sp.Value
		}
	}
	return 0
}

// IsMagical indica si la skill utiliza escala mágica (MinMA/MaxMA o MinMARate/MaxMARate).
func (s *SkillDef) IsMagical() bool {
	if s == nil {
		return false
	}
	return s.MinMA > 0 || s.MaxMA > 0 || s.MinMARate > 0 || s.MaxMARate > 0
}

// EmpowerDamageBonus retorna el bono de daño/curación del track 0 (nivel 1..5).
func (s *SkillDef) EmpowerDamageBonus(level uint8) int {
	if s == nil || level == 0 {
		return 0
	}
	if level > 5 {
		level = 5
	}
	return s.EmpowerDamage[level-1]
}

// EmpowerSPReduction retorna la reducción de SP del track 1 (nivel 1..5).
func (s *SkillDef) EmpowerSPReduction(level uint8) int {
	if s == nil || level == 0 {
		return 0
	}
	if level > 5 {
		level = 5
	}
	return s.EmpowerSP[level-1]
}

// EmpowerKeepTimeBonus retorna el bono de duración de AbState del track 2 (nivel 1..5).
func (s *SkillDef) EmpowerKeepTimeBonus(level uint8) int {
	if s == nil || level == 0 {
		return 0
	}
	if level > 5 {
		level = 5
	}
	return s.EmpowerKeepTime[level-1]
}

// EmpowerCoolTimeReduction retorna la reducción de cooldown del track 3 (nivel 1..5).
func (s *SkillDef) EmpowerCoolTimeReduction(level uint8) int {
	if s == nil || level == 0 {
		return 0
	}
	if level > 5 {
		level = 5
	}
	return s.EmpowerCoolTime[level-1]
}

// HealAmount retorna el valor base de curación de HP si la skill tiene efecto de curación.
// En ActiveSkill.shn, SS_HEALAMOUNT (1) corresponde a HP Heal (SpecialValue = cantidad base).
func (s *SkillDef) HealAmount() int {
	if s == nil {
		return 0
	}
	for _, sp := range s.Specials {
		if sp.Index == SS_HEALAMOUNT && sp.Value > 0 {
			return sp.Value
		}
	}
	return 0
}

// IsReviveSkill indica si la skill apunta a jugadores muertos (SkillTargetState == 1 o EffectType == SE_REVIVAL / SS_REVIVAL).
func (s *SkillDef) IsReviveSkill() bool {
	if s == nil {
		return false
	}
	if s.SkillTargetState == 1 || s.EffectType == SE_REVIVAL {
		return true
	}
	for _, sp := range s.Specials {
		if sp.Index == SS_REVIVAL {
			return true
		}
	}
	return false
}

// IsTeleportSkill indica si la skill desplaza/teletransporta al lanzador hacia el objetivo o coordenada.
func (s *SkillDef) IsTeleportSkill() bool {
	if s == nil {
		return false
	}
	if s.EffectType == SE_TELEPORT {
		return true
	}
	for _, sp := range s.Specials {
		switch sp.Index {
		case SS_TELEPORT, SS_WARPING, SS_DASH, SS_DASH2, SS_JWALK, SS_JUMP, SS_MOVE_CHR, SS_RECALL, SS_EXT_SUDDEN_SLASH:
			return true
		}
	}
	return false
}

// IsHealSkill indica si la skill es una curación directa o de área (SS_HEALAMOUNT, SS_WHOLEHEALAMOUNT,
// SS_HEALFRIENDRATE, SS_EXT_KAREN_HEAL_RATE, SE_HEALING, SE_WHOLEHEAL).
// Excluye explícitamente skills ofensivas como PowerDrain (SS_THHPUP/SS_HPUPRATE) y ECrabAtkSkill (SS_HPRATE).
func (s *SkillDef) IsHealSkill() bool {
	if s == nil {
		return false
	}
	if s.EffectType == SE_HEALING || s.EffectType == SE_WHOLEHEAL {
		return true
	}
	for _, sp := range s.Specials {
		switch sp.Index {
		case SS_HEALAMOUNT, SS_WHOLEHEALAMOUNT, SS_HEALFRIENDRATE, SS_EXT_KAREN_HEAL_RATE:
			if sp.Value > 0 {
				return true
			}
		}
	}
	return false
}

// HasAnyAbState indica si la skill declara al menos un AbState (StaNameA..D).
func (s *SkillDef) HasAnyAbState() bool {
	if s == nil {
		return false
	}
	for _, st := range s.AbStates {
		if st.Name != "" && st.Name != "-" && st.SucRate > 0 {
			return true
		}
	}
	return false
}

// MagicFieldDurationMs retorna la duración en ms si la skill crea una zona persistente en el suelo
// (ActiveSkill.shn: SS_MAGICFIELD_KEEP == 14 o SS_MAGICFIELDPARTY == 49, ej. CrossDrop01..03 = 30000ms).
func (s *SkillDef) MagicFieldDurationMs() int {
	if s == nil {
		return 0
	}
	for _, sp := range s.Specials {
		if (sp.Index == SS_MAGICFIELD_KEEP || sp.Index == SS_MAGICFIELDPARTY) && sp.Value > 0 {
			return sp.Value
		}
	}
	return 0
}

// MagicFieldTickMs retorna el intervalo de tick en ms de una MagicField
// (ActiveSkill.shn: SS_MAGICFIELD_TICK == 13).
func (s *SkillDef) MagicFieldTickMs() int {
	if s == nil {
		return 0
	}
	for _, sp := range s.Specials {
		if sp.Index == SS_MAGICFIELD_TICK && sp.Value > 0 {
			return sp.Value
		}
	}
	return 0
}

// CureDispelSpec retorna si la skill cura debuffs en aliados (SS_CURE, SS_DISPELDEBUFF/CURSE/POISON/DISEASE/DEEPER,
// SS_BOMBDISPELALL, SE_CURE) o disipa buffs en enemigos (SS_DISPEL, SS_DISPELALL, SS_DISPELONE, SS_DISPELRANDOM,
// SS_DISPELBUFF, SS_DISPELABSTATE, SE_DISPEL), respetando la composición de ActiveSkill.shn donde
// SS_DISPELALL/ONE/RANDOM se combinan con filtros explícitos (ej. DispelPillar01: SS_DISPELALL + SS_DISPELDEBUFF/POISON/DISEASE/CURSE).
func (s *SkillDef) CureDispelSpec() (isCure bool, isDispelEnemy bool, maxRemove int) {
	if s == nil {
		return false, false, 0
	}
	hasDebuffFilter := false
	hasBuffFilter := false
	hasSpecificAb := false
	hasMode := false
	modeVal := 0
	isOne := false
	for _, sp := range s.Specials {
		switch sp.Index {
		case SS_CURE, SS_DISPELDEBUFF, SS_DISPELCURSE, SS_DISPELPOISON, SS_DISPELDISEASE, SS_DISPELDEEPER, SS_BOMBDISPELALL:
			hasDebuffFilter = true
			if sp.Value > 0 && modeVal == 0 {
				modeVal = sp.Value
			}
		case SS_DISPELBUFF:
			hasBuffFilter = true
			if sp.Value > 0 && modeVal == 0 {
				modeVal = sp.Value
			}
		case SS_DISPELABSTATE:
			hasSpecificAb = true
			modeVal = sp.Value
		case SS_DISPEL, SS_DISPELALL, SS_DISPELRANDOM:
			hasMode = true
			if sp.Value > 0 {
				modeVal = sp.Value
			}
		case SS_DISPELONE:
			hasMode = true
			isOne = true
			if sp.Value > 0 {
				modeVal = sp.Value
			}
		}
	}
	if hasDebuffFilter && !hasBuffFilter {
		if isOne && modeVal == 0 {
			modeVal = 1
		}
		return true, false, modeVal
	}
	if hasBuffFilter || hasSpecificAb {
		if isOne && modeVal == 0 {
			modeVal = 1
		}
		return false, true, modeVal
	}
	if hasMode {
		if isOne && modeVal == 0 {
			modeVal = 1
		}
		return false, true, modeVal
	}
	if s.EffectType == SE_CURE {
		return true, false, 1
	}
	// StealEnchant01 tiene EffectType=SE_DISPEL pero su único especial es SS_STEALENCHANT (no dispel genérico)
	if s.EffectType == SE_DISPEL && !s.HasSpecial(SS_STEALENCHANT) {
		return false, true, 1
	}
	return false, false, 0
}

// IsPureBuff indica si la skill aplica únicamente AbStates, Cure/Dispel, StealEnchant o HPConvertSP sin daño ni curación directa.
// HasDirectDamage indica si la skill posee algún componente de daño directo (WC/MA plano o porcentual,
// empoderamiento de daño o especiales de daño como ManaBurn/HPRate/Volley/PyRate/TevaMaxHP/UndeadToDmg).
// Skills como SnearKick (Patada Burlona, solo taunt/aggro) tienen todos estos campos en 0 y no deben
// infligir daño de arma (autoattack) vía ROE.
func (s *SkillDef) HasDirectDamage(empDmg uint8) bool {
	if s == nil {
		return true
	}
	if s.MinWC > 0 || s.MaxWC > 0 || s.MinWCRate > 0 || s.MaxWCRate > 0 ||
		s.MinMA > 0 || s.MaxMA > 0 || s.MinMARate > 0 || s.MaxMARate > 0 {
		return true
	}
	if s.EmpowerDamageBonus(empDmg) > 0 {
		return true
	}
	if s.EffectType == SE_VOLLEY || s.EffectType == SE_PYRATEDAMAGE || s.EffectType == SE_EXT_TEVA_MAXHP_DAMAGE {
		return true
	}
	return s.HasSpecial(SS_MANABURN) || s.HasSpecial(SS_HPRATE) || s.HasSpecial(SS_EXT_TEVA_MAXHP_RATE) || s.HasSpecial(SS_UNDEADTODMG)
}

func (s *SkillDef) IsPureBuff() bool {
	if s == nil || s.HealAmount() > 0 || s.IsHealSkill() {
		return false
	}
	if s.MinWC > 0 || s.MaxWC > 0 || s.MinWCRate > 0 || s.MaxWCRate > 0 ||
		s.MinMA > 0 || s.MaxMA > 0 || s.MinMARate > 0 || s.MaxMARate > 0 {
		return false
	}
	if s.HasSpecial(SS_MANABURN) || s.HasSpecial(SS_HPRATE) || s.HasSpecial(SS_EXT_TEVA_MAXHP_RATE) {
		return false
	}
	isCure, isDispel, _ := s.CureDispelSpec()
	return s.HasAnyAbState() || isCure || isDispel || s.HasSpecial(SS_STEALENCHANT) || s.HasSpecial(SS_HPCONVERTSP)
}

// AbStateDef representa una entrada oficial de Abstate.shn (todos los 792 estados anormales del cliente).
// En Fiesta Online, el índice oficial de protocolo (enum ABSTATEINDEX en 0x2426/0x2428/0x2429 y bitfield 99B)
// es la columna AbStataIndex (0..791), NO la columna ID (que llega a 8880+).
type AbStateDef struct {
	ID                 uint16 // Abstate.shn AbStataIndex (0..791, enum ABSTATEINDEX oficial)
	RawID              uint16 // Abstate.shn ID (identificador interno de fila SHN)
	InxName            string
	KeepTimeRatio      int
	KeepTimePower      uint8
	StateGrade         uint8
	SubAbState         string
	PartyStates        [5]string
	PartyRange         int
	PartyEnchantNumber int
	DispelIndex        int // DispelAttr (0..11)
	SubDispelIndex     int // SubDispelAttr (0..13, usado por ShineMob::so_AbnormalState_Resist)
	SaveType           int // Abstate.shn AbStateSaveType (clave de AbStateSaveTypeInfo.shn: 0..3)
	MainStateInx       string
	Duplicate          uint8
}

// IsAbStateDefBuff clasifica oficialmente un AbStateDef según DispelAttr (Zone.pdb enum DispelAttr 0..11):
// Son debuffs (false): DA_DEBUFF(2), DA_DISEASE(3), DA_POISON(4), DA_CURSE(5), DA_STUN(6), DA_FEAR(7), DA_DEEPER(8), DA_BOMB(10).
// Son buffs/neutros (true): DA_NONE(0), DA_GOOD(1), DA_HIDE(9), DA_CHARGED(11).
func IsAbStateDefBuff(def *AbStateDef) bool {
	if def == nil {
		return true
	}
	switch def.DispelIndex {
	case DA_DEBUFF, DA_DISEASE, DA_POISON, DA_CURSE, DA_STUN, DA_FEAR, DA_DEEPER, DA_BOMB:
		return false
	default:
		return true
	}
}
type AbStateSaveTypeRule struct {
	SaveType     int
	IsSaveLink   bool
	IsSaveDie    bool
	IsSaveLogoff bool
}

// SubAbStateAction representa un par ActionIndex/ActionArg de SubAbstate.shn (A..D).
type SubAbStateAction struct {
	Index int
	Arg   int
}

// SubAbStateDef representa una fila de SubAbstate.shn indexada por (InxName, Strength).
type SubAbStateDef struct {
	ID         uint16
	InxName    string
	Strength   int
	Type       uint32
	SubType    uint8
	KeepTimeMs int
	Actions    [4]SubAbStateAction
}

// PassiveSkillDef representa una habilidad pasiva oficial cargada desde PassiveSkill.shn + PassiveSkillView.shn + ItemInfo.shn.
type PassiveSkillDef struct {
	ID                  uint16 // ID base de PassiveSkill.shn (0..842, enviado al cliente en 0x103E / 0x4804 / 0x4827)
	DBID                uint16 // ID almacenado en tSkill.nSkillNo = PassiveSkillIDOffset + ID (>= 30000)
	InxName             string
	Name                string
	WeaponMastery       int
	DemandSk            string
	UseClass            uint32
	DemandLv            int
	HasScroll           bool
	MstRtTmp            int
	MstRt               [12]int // Permille de maestría por tipo de arma (1..11)
	MstPlTmp            int
	MstPl               [12]int // Bono plano de ataque por tipo de arma (1..11)
	SPRecover           int
	TB                  int
	MaxSP               int
	MaxLP               int
	Intel               int
	CastingTimeRate     int // Permille (1000 = 100%)
	MACriRate           int
	WCRateUp            int
	MARateUp            int
	HpDownDamegeUp      int
	DownDamegeHp        int
	HpDownAcUp          int
	DownAcHp            int
	MoveTBUpPlus        int
	HealUpRate          int
	KeepTimeBuffUPRate  int
	CriDmgUpRate        int
	ActiveSkillGroupInx uint32
	DMGMinusRate        int
}

// PSkillSetAbstateDef representa una fila oficial de PSkillSetAbstate.shn (16 filas).
type PSkillSetAbstateDef struct {
	PSInxName     string
	Condition     uint32 // PS_ConditionEnum
	ConditionRate uint16 // PS_ConditioRate
	AbStateInx    string // PS_AbStateInx
	Strength      uint8
}

// ToggleSkillDef representa una fila oficial de ToggleSkill.shn (6 filas).
type ToggleSkillDef struct {
	SkillInx  string // TS_SkillInx
	Condition uint32 // ToggleSkillEnum
	Value     uint16 // TS_Value
}

// AreaSkillDef representa una fila oficial de AreaSkill.shn (92 filas).
type AreaSkillDef struct {
	SkillInx    string // AS_SkillInx
	Step        uint8  // AS_Step
	BMPIndex    string // AS_BMPIndex
	ImagePin    uint32 // AS_ImagePin
	IsDirection bool   // AS_IsDirection
}

// MultiHitElementDef representa una fila oficial de MultiHitType.shn (182 filas).
type MultiHitElementDef struct {
	ID      uint16
	HitTime uint16
	AbIndex string
	ASStep  uint8
	AbStr   uint8
	AbRate  uint16
	DmgRate uint16
}

// DamageLvGapEntry representa una fila oficial de DamageLvGapPVE.shn / DamageLvGapEVP.shn (24 filas c/u).
type DamageLvGapEntry struct {
	LvGap      int16
	DamageRate uint16
}

// GroupAbStateEntry representa una fila oficial de GroupAbState.shn (9 filas).
type GroupAbStateEntry struct {
	GroupIDX   string // GroupAbStateIDX
	AbStateIDX string // AbstateIDX
	Strength   uint8
}

// StateFieldEntry representa una fila oficial de StateField.shn (6 filas).
type StateFieldEntry struct {
	AbStateInx string
	MapName    string
	StateSet   uint32
}

// StateMobEntry representa una fila oficial de StateMob.shn (6 filas).
type StateMobEntry struct {
	TargetMobInx    string
	ConditionMobInx string
	AbStateInx      string
	Strength        int
}

// MapBuffEntry representa una fila oficial de MapBuff.shn (5 filas).
type MapBuffEntry struct {
	MapName    string
	ModeIDLv   uint32
	AbStateIDX string
}

// ActionEffectAbStateEntry representa una fila oficial de ActionEffectAbState.shn.
type ActionEffectAbStateEntry struct {
	InxName      string
	Strength     int
	ItemActionID uint16
}

// PassiveBonusSummary resume los bonificadores efectivos de todas las pasivas aprendidas por un jugador.
type PassiveBonusSummary struct {
	WeaponRatePermille int // MstRt del arma equipada (permille)
	WeaponFlatPlus     int // MstPl del arma equipada (plano)
	WCRateUp           int
	MARateUp           int
	HealUpRate         int
	DMGMinusRate       int
	TB                 int
	MaxSP              int
	CastingTimeRate    int // Permille (1000 = sin reducción)
	MACriRate          int // Bono crítico mágico en permille (PassiveSkill.MACriRate)
	CriDmgUpRate       int // Bono daño crítico en permille (PassiveSkill.CriDmgUpRate)
	MoveTBUpPlus       int // Bono TB al moverse (PassiveSkill.MoveTBUpPlus)
}

func weaponTypeToMasterySlot(wt uint8) int {
	switch wt {
	case 1: // Sword1
		return 1
	case 13, 16: // Hammer1
		return 2
	case 21: // Sword2
		return 3
	case 4: // Axe2
		return 4
	case 5: // Mace1
		return 5
	case 2: // Bow2
		return 6
	case 10: // CrossBow2
		return 7
	case 11: // Wand2
		return 8
	case 3: // Staff2
		return 9
	case 17, 18: // Claw
		return 10
	case 19: // DSword
		return 11
	default:
		return 0
	}
}

// SkillCatalog indexa en memoria todas las skills activas, pasivas, AbStates y las 28 tablas SHN relacionadas.
type SkillCatalog struct {
	ByID             map[uint16]*SkillDef
	ByInx            map[string]*SkillDef
	PassivesByID     map[uint16]*PassiveSkillDef // índice: ID base de PassiveSkill.shn (0..842)
	PassivesByInx    map[string]*PassiveSkillDef // índice: lower(InxName) de PassiveSkill.shn
	ItemWeaponType   map[uint16]uint8            // índice: ItemInfo.shn ID -> WeaponType
	ItemTwoHand      map[uint16]bool             // índice: ItemInfo.shn ID -> TwoHand
	UseClassMatrix   map[uint32][28]bool         // índice 1..27 = Job ID oficial (Fig=1 .. Sav=27)
	AbStateByInx     map[string]*AbStateDef      // índice: lower(InxName) desde Abstate.shn
	AbStateByIndex   map[uint16]*AbStateDef      // índice: AbStataIndex (0..791) desde Abstate.shn
	AbStateByRawID   map[uint16]*AbStateDef      // índice: ID crudo (columna ID de Abstate.shn, ej. 4306, 8908, 9010)
	SubAbStateByKey  map[string]*SubAbStateDef   // índice: lower(InxName)#Strength desde SubAbstate.shn
	AbStateSaveTypes map[int]AbStateSaveTypeRule // índice: AbStateSaveType (0..3) desde AbStateSaveTypeInfo.shn

	// 13 SHNs adicionales indexados en Fase 29A
	ActiveSkillGroupByInx  map[string]uint32                    // ActiveSkillGroup.shn (1.380 skills únicas)
	ActiveSkillGroupsByInx map[string][]uint32                  // ActiveSkillGroup.shn (todas las 2.288 filas, multi-grupo sin pérdida)
	PSkillSetAbstates     map[string][]PSkillSetAbstateDef     // PSkillSetAbstate.shn (16 filas)
	ToggleSkillsByInx     map[string]*ToggleSkillDef           // ToggleSkill.shn (6 filas)
	AreaSkillsByInx       map[string][]AreaSkillDef            // AreaSkill.shn (92 filas)
	MultiHitsByID         map[uint16][]MultiHitElementDef      // MultiHitType.shn (182 filas)
	DamageLvGapPVE        []DamageLvGapEntry                   // DamageLvGapPVE.shn (24 filas)
	DamageLvGapEVP        []DamageLvGapEntry                   // DamageLvGapEVP.shn (24 filas)
	DamageLvGapPVP        [152][152]uint16                     // DamageLvGapPVP.shn (151 filas)
	GroupAbStates         map[string][]GroupAbStateEntry       // GroupAbState.shn (9 filas)
	StateFieldsByMap      map[string][]StateFieldEntry         // StateField.shn (6 filas)
	StateMobsByTarget     map[string][]StateMobEntry           // StateMob.shn (6 filas)
	MapBuffsByMap         map[string][]MapBuffEntry            // MapBuff.shn (5 filas)
	MoverUseSkills        map[string][]string                  // MoverUseSkill.shn
	ActionEffectAbStates  map[string][]ActionEffectAbStateEntry // ActionEffectAbState.shn
}

// GetPassiveByInx devuelve una PassiveSkillDef por InxName (insensible a mayúsculas/minúsculas).
func (c *SkillCatalog) GetPassiveByInx(inx string) *PassiveSkillDef {
	if c == nil || inx == "" {
		return nil
	}
	k := strings.ToLower(strings.TrimSpace(inx))
	if ps := c.PassivesByInx[k]; ps != nil {
		return ps
	}
	for _, ps := range c.PassivesByID {
		if ps != nil && strings.EqualFold(ps.InxName, inx) {
			return ps
		}
	}
	return nil
}

// ComputePassiveBonuses calcula los bonificadores efectivos de las skills pasivas aprendidas por el jugador
// cruzando el tipo de arma equipada en ItemInfo.shn con PassiveSkill.shn usando las tablas oficiales 0x008BEA40/0x008BEA98.
func (c *SkillCatalog) ComputePassiveBonuses(p *ZonePlayer) PassiveBonusSummary {
	out := PassiveBonusSummary{CastingTimeRate: 1000}
	if c == nil || p == nil || len(p.LearnedSkills) == 0 || len(c.PassivesByID) == 0 {
		return out
	}

	if p.PassiveStats.Computed {
		ps := &p.PassiveStats
		out.WeaponRatePermille = ps.WeaponWCRate
		out.WeaponFlatPlus = ps.WeaponWCFlat
		if ps.WeaponMARate > out.WeaponRatePermille {
			out.WeaponRatePermille = ps.WeaponMARate
		}
		if ps.WeaponMAFlat > out.WeaponFlatPlus {
			out.WeaponFlatPlus = ps.WeaponMAFlat
		}
		out.WCRateUp = ps.WCRateUp
		out.MARateUp = ps.MARateUp
		out.HealUpRate = ps.HealUpRate
		out.DMGMinusRate = ps.DMGMinusRate
		out.TB = ps.TB
		out.MaxSP = ps.MaxSP
		out.CastingTimeRate = ps.CastingTimeRate
		out.MACriRate = ps.MACriRate
		out.CriDmgUpRate = ps.CriDmgUpRate
		out.MoveTBUpPlus = ps.CondMoveTBBonus()
		return out
	}

	var wt uint8
	var twoHand bool
	hasWeapon := false
	if p.Char != nil && p.Char.Equips != nil && len(c.ItemWeaponType) > 0 {
		checkSlot := func(slot byte) bool {
			id := p.Char.GetEquip(slot)
			if id == 0 || id == 0xFFFF {
				return false
			}
			if w := c.ItemWeaponType[id]; w > 0 {
				wt = w
				twoHand = c.ItemTwoHand[id]
				hasWeapon = true
				return true
			}
			return false
		}
		if !checkSlot(Slot_Weapon) && !checkSlot(Slot_Weapon2) {
			for _, itemID := range p.Char.Equips {
				if itemID == 0 || itemID == 0xFFFF {
					continue
				}
				if w := c.ItemWeaponType[itemID]; w > 0 {
					wt = w
					twoHand = c.ItemTwoHand[itemID]
					hasWeapon = true
					break
				}
			}
		}
	}

	passiveIDs := make([]uint16, 0, len(p.LearnedSkills))
	for skillNo := range p.LearnedSkills {
		if skillNo < PassiveSkillIDOffset {
			continue
		}
		passiveIDs = append(passiveIDs, skillNo-PassiveSkillIDOffset)
	}
	sort.Slice(passiveIDs, func(i, j int) bool { return passiveIDs[i] < passiveIDs[j] })

	for _, rawID := range passiveIDs {
		ps := c.PassivesByID[rawID]
		if ps == nil {
			continue
		}
		if hasWeapon && ps.WeaponMastery != 0 {
			rtVal, plVal := ResolvePassiveMasteryValues(ps, wt, twoHand)
			if rtVal != 0 {
				out.WeaponRatePermille = rtVal
			}
			if plVal != 0 {
				out.WeaponFlatPlus = plVal
			}
		}
		if ps.ActiveSkillGroupInx == 0 {
			if ps.WCRateUp > 0 {
				out.WCRateUp = ps.WCRateUp
			}
			if ps.MARateUp > 0 {
				out.MARateUp = ps.MARateUp
			}
			if ps.HealUpRate != 0 {
				out.HealUpRate = ps.HealUpRate
			}
		}
		if ps.DMGMinusRate != 0 {
			out.DMGMinusRate = ps.DMGMinusRate
		}
		if ps.TB != 0 {
			out.TB = ps.TB
		}
		if ps.MaxSP != 0 {
			out.MaxSP = ps.MaxSP
		}
		if ps.CastingTimeRate != 0 && ps.CastingTimeRate != 1000 {
			out.CastingTimeRate = ps.CastingTimeRate
		}
		if ps.MACriRate != 0 {
			out.MACriRate = ps.MACriRate
		}
		if ps.CriDmgUpRate != 0 {
			out.CriDmgUpRate = ps.CriDmgUpRate
		}
		if ps.MoveTBUpPlus != 0 {
			out.MoveTBUpPlus = ps.MoveTBUpPlus
		}
	}
	return out
}

func subAbStateKey(inx string, strength int) string {
	var buf [12]byte
	i := len(buf)
	v := strength
	if v == 0 {
		i--
		buf[i] = '0'
	} else {
		neg := v < 0
		if neg {
			v = -v
		}
		for v > 0 {
			i--
			buf[i] = byte('0' + v%10)
			v /= 10
		}
		if neg {
			i--
			buf[i] = '-'
		}
	}
	return strings.ToLower(strings.TrimSpace(inx)) + "#" + string(buf[i:])
}

// LookupAbState busca un AbState oficial por InxName (case-insensitive) en Abstate.shn.
func (c *SkillCatalog) LookupAbState(name string) *AbStateDef {
	if c == nil || c.AbStateByInx == nil {
		return nil
	}
	return c.AbStateByInx[strings.ToLower(strings.TrimSpace(name))]
}

// LookupAbStateByIndex busca un AbState oficial por AbStataIndex (0..791) en Abstate.shn.
func (c *SkillCatalog) LookupAbStateByIndex(idx uint16) *AbStateDef {
	if c == nil || c.AbStateByIndex == nil {
		return nil
	}
	return c.AbStateByIndex[idx]
}

// LookupAbStateByAnyID resuelve un AbState oficial aceptando tanto AbStataIndex (0..791)
// como el ID crudo de fila en AbState.shn (ej. 4306, 8893, 8907, 8908, 8963, 9010 usados en
// SAA_SETABSTATE* y SS_SETABSTATE*).
func (c *SkillCatalog) LookupAbStateByAnyID(id uint16) *AbStateDef {
	if c == nil {
		return nil
	}
	if id < 792 && c.AbStateByIndex != nil {
		if def := c.AbStateByIndex[id]; def != nil {
			return def
		}
	}
	if c.AbStateByRawID != nil {
		if def := c.AbStateByRawID[id]; def != nil {
			return def
		}
	}
	if c.AbStateByIndex != nil {
		return c.AbStateByIndex[id]
	}
	return nil
}

// AbStateSaveRule retorna la regla oficial de AbStateSaveTypeInfo.shn para un SaveType (0..3).
func (c *SkillCatalog) AbStateSaveRule(saveType int) AbStateSaveTypeRule {
	if c != nil && c.AbStateSaveTypes != nil {
		if r, ok := c.AbStateSaveTypes[saveType]; ok {
			return r
		}
	}
	// Fallback idéntico a AbStateSaveTypeInfo.shn (4 filas oficiales 0..3)
	switch saveType {
	case 1:
		return AbStateSaveTypeRule{SaveType: 1, IsSaveLink: true, IsSaveDie: false, IsSaveLogoff: true}
	case 2:
		return AbStateSaveTypeRule{SaveType: 2, IsSaveLink: true, IsSaveDie: true, IsSaveLogoff: true}
	case 3:
		return AbStateSaveTypeRule{SaveType: 3, IsSaveLink: true, IsSaveDie: true, IsSaveLogoff: false}
	default:
		return AbStateSaveTypeRule{SaveType: 0, IsSaveLink: false, IsSaveDie: false, IsSaveLogoff: false}
	}
}

// LookupSubAbState busca la entrada de SubAbstate.shn por (InxName, Strength) con fallback a 999 y 1.
func (c *SkillCatalog) LookupSubAbState(inxName string, strength int) *SubAbStateDef {
	if c == nil || c.SubAbStateByKey == nil || inxName == "" || inxName == "-" {
		return nil
	}
	if s := c.SubAbStateByKey[subAbStateKey(inxName, strength)]; s != nil {
		return s
	}
	if s := c.SubAbStateByKey[subAbStateKey(inxName, 999)]; s != nil {
		return s
	}
	return c.SubAbStateByKey[subAbStateKey(inxName, 1)]
}

// CanClassUseSkill verifica según UseClassTypeInfo.shn si una clase (job 1..27) puede usar/aprender una skill con dado UseClass.
func (c *SkillCatalog) CanClassUseSkill(useClass uint32, job byte) bool {
	if c == nil || job < 1 || job > 27 {
		return false
	}
	if len(c.UseClassMatrix) == 0 {
		return false
	}
	row, ok := c.UseClassMatrix[useClass]
	if !ok {
		return false
	}
	return row[job]
}

// IsRealClassActiveSkill retorna true solo para skills activas reales de clase (UseClass > 1, con scroll Class=11 en ItemInfo.shn)
// habilitadas para el job indicado. Excluye skills globales (UseClass=1: Ball*, Recipe_*, SummonMate01) y DT_*.
func (c *SkillCatalog) IsRealClassActiveSkill(sk *SkillDef, job byte) bool {
	if c == nil || sk == nil || sk.UseClass <= 1 || !sk.HasScroll {
		return false
	}
	return c.CanClassUseSkill(sk.UseClass, job)
}

// IsRealClassPassiveSkill retorna true solo para skills pasivas reales de clase (UseClass > 1, con scroll Class=11 en ItemInfo.shn)
// habilitadas para el job indicado. Excluye pasivas globales (UseClass=1 como PowerofLove01).
func (c *SkillCatalog) IsRealClassPassiveSkill(ps *PassiveSkillDef, job byte) bool {
	if c == nil || ps == nil || ps.UseClass <= 1 || !ps.HasScroll {
		return false
	}
	return c.CanClassUseSkill(ps.UseClass, job)
}

// Get retorna la definición oficial de una skill activa por ID.
func (c *SkillCatalog) Get(id uint16) *SkillDef {
	if c == nil || c.ByID == nil {
		return nil
	}
	return c.ByID[id]
}

// GetByInx retorna la definición oficial de una skill activa por InxName (case-insensitive).
func (c *SkillCatalog) GetByInx(inx string) *SkillDef {
	if c == nil || c.ByInx == nil {
		return nil
	}
	return c.ByInx[strings.ToLower(strings.TrimSpace(inx))]
}

func readSHNIntAt(row *shn.Row, idx int) int {
	b := row.GetBytesAt(idx)
	switch len(b) {
	case 4:
		return int(int32(binary.LittleEndian.Uint32(b)))
	case 2:
		return int(int16(binary.LittleEndian.Uint16(b)))
	case 1:
		return int(b[0])
	default:
		return 0
	}
}

// BuildSkillCatalog construye SkillCatalog reutilizando los *shn.File ya cargados en DataStore.
func BuildSkillCatalog(ds *DataStore) *SkillCatalog {
	cat := &SkillCatalog{
		ByID:                  make(map[uint16]*SkillDef),
		ByInx:                 make(map[string]*SkillDef),
		PassivesByID:          make(map[uint16]*PassiveSkillDef),
		PassivesByInx:         make(map[string]*PassiveSkillDef),
		ItemWeaponType:        make(map[uint16]uint8),
		ItemTwoHand:           make(map[uint16]bool),
		UseClassMatrix:        make(map[uint32][28]bool),
		AbStateByInx:          make(map[string]*AbStateDef),
		AbStateByIndex:        make(map[uint16]*AbStateDef),
		AbStateByRawID:        make(map[uint16]*AbStateDef),
		SubAbStateByKey:       make(map[string]*SubAbStateDef),
		AbStateSaveTypes:      make(map[int]AbStateSaveTypeRule),
		ActiveSkillGroupByInx:  make(map[string]uint32),
		ActiveSkillGroupsByInx: make(map[string][]uint32),
		PSkillSetAbstates:     make(map[string][]PSkillSetAbstateDef),
		ToggleSkillsByInx:     make(map[string]*ToggleSkillDef),
		AreaSkillsByInx:       make(map[string][]AreaSkillDef),
		MultiHitsByID:         make(map[uint16][]MultiHitElementDef),
		GroupAbStates:         make(map[string][]GroupAbStateEntry),
		StateFieldsByMap:      make(map[string][]StateFieldEntry),
		StateMobsByTarget:     make(map[string][]StateMobEntry),
		MapBuffsByMap:         make(map[string][]MapBuffEntry),
		MoverUseSkills:        make(map[string][]string),
		ActionEffectAbStates:  make(map[string][]ActionEffectAbStateEntry),
	}
	if ds == nil {
		return cat
	}
	activeSHN := ds.ActiveSkillSHN
	if activeSHN == nil {
		activeSHN = ds.GetSHN("ActiveSkill")
	}
	if activeSHN == nil {
		return cat
	}

	// Localizar índices base de nIMPT (4 cols) y tablas de empower (nT0, nT1, nT2, nT3: 5 columnas consecutivas cada una)
	idxIMPT := activeSHN.ColumnIndex("nIMPT")
	idxT0 := activeSHN.ColumnIndex("nT0")
	idxT1 := activeSHN.ColumnIndex("nT1")
	idxT2 := activeSHN.ColumnIndex("nT2")
	idxT3 := activeSHN.ColumnIndex("nT3")

	for i := range activeSHN.Rows {
		row := &activeSHN.Rows[i]
		id := row.GetUint16("ID")
		inx := strings.TrimSpace(row.GetString("InxName"))
		if id == 0 && inx == "" {
			continue
		}

		def := &SkillDef{
			ID:               id,
			InxName:          inx,
			Name:             strings.TrimSpace(row.GetString("Name")),
			Grade:            row.GetInt("Grade"),
			Step:             row.GetInt("Step"),
			MaxStep:          row.GetInt("MaxStep"),
			DemandType:       row.GetUint32("DemandType"),
			DemandSk:         strings.TrimSpace(row.GetString("DemandSk")),
			UseItem:          row.GetUint16("UseItem"),
			ItemNumber:       row.GetInt("ItemNumber"),
			ItemOption:       row.GetInt("ItemOption"),
			DemandItem1:      row.GetUint16("DemandItem1"),
			DemandItem2:      row.GetUint16("DemandItem2"),
			SP:               row.GetInt("SP"),
			SPRate:           row.GetInt("SPRate"),
			HP:               row.GetInt("HP"),
			HPRate:           row.GetInt("HPRate"),
			LP:               row.GetInt("LP"),
			Range:            row.GetInt("Range"),
			First:            row.GetUint32("First"),
			Last:             row.GetUint32("Last"),
			IsMovingSkill:    row.GetByte("IsMovingSkill") != 0,
			UsableDegree:     row.GetUint16("UsableDegree"),
			DirectionRotate:  row.GetUint16("DirectionRotate"),
			SkillDegree:      row.GetUint16("SkillDegree"),
			SkillTargetState: row.GetUint32("SkillTargetState"),
			CastTimeMs:       row.GetInt("CastTime"),
			DlyTimeMs:        row.GetInt("DlyTime"),
			DlyGroupNum:      row.GetInt("DlyGroupNum"),
			DlyTimeGroupMs:   row.GetInt("DlyTimeGroup"),
			MinWC:            row.GetInt("MinWC"),
			MinWCRate:        row.GetInt("MinWCRate"),
			MaxWC:            row.GetInt("MaxWC"),
			MaxWCRate:        row.GetInt("MaxWCRate"),
			MinMA:            row.GetInt("MinMA"),
			MinMARate:        row.GetInt("MinMARate"),
			MaxMA:            row.GetInt("MaxMA"),
			MaxMARate:        row.GetInt("MaxMARate"),
			AC:               row.GetInt("AC"),
			MR:               row.GetInt("MR"),
			Area:             row.GetInt("Area"),
			TargetNumber:     row.GetInt("TargetNumber"),
			UseClass:         row.GetUint32("UseClass"),
			EffectType:       row.GetUint32("EffectType"),
			SkillClassifiers: [3]string{
				strings.TrimSpace(row.GetString("SkillClassifierA")),
				strings.TrimSpace(row.GetString("SkillClassifierB")),
				strings.TrimSpace(row.GetString("SkillClassifierC")),
			},
			CannotInside: row.GetByte("CannotInside") != 0,
			DemandSoul:   row.GetByte("DemandSoul"),
			HitID:        row.GetUint16("HitID"),
			PyHitRate:    950,
			MaHitRate:    950,
		}

		def.AbStates = [4]SkillAbStateEntry{
			{Name: strings.TrimSpace(row.GetString("StaNameA")), Strength: row.GetInt("StaStrengthA"), SucRate: row.GetInt("StaSucRateA")},
			{Name: strings.TrimSpace(row.GetString("StaNameB")), Strength: row.GetInt("StaStrengthB"), SucRate: row.GetInt("StaSucRateB")},
			{Name: strings.TrimSpace(row.GetString("StaNameC")), Strength: row.GetInt("StaStrengthC"), SucRate: row.GetInt("StaSucRateC")},
			{Name: strings.TrimSpace(row.GetString("StaNameD")), Strength: row.GetInt("StaStrengthD"), SucRate: row.GetInt("StaSucRateD")},
		}

		def.Specials = [5]SkillSpecialEntry{
			{Index: row.GetUint32("SpecialIndexA"), Value: row.GetInt("SpecialValueA")},
			{Index: row.GetUint32("SpecialIndexB"), Value: row.GetInt("SpecialValueB")},
			{Index: row.GetUint32("SpecialIndexC"), Value: row.GetInt("SpecialValueC")},
			{Index: row.GetUint32("SpecialIndexD"), Value: row.GetInt("SpecialValueD")},
			{Index: row.GetUint32("SpecialIndexE"), Value: row.GetInt("SpecialValueE")},
		}

		if idxIMPT >= 0 {
			for k := 0; k < 4; k++ {
				def.NIMPT[k] = readSHNIntAt(row, idxIMPT+k)
			}
		}
		if idxT0 >= 0 {
			for k := 0; k < 5; k++ {
				def.EmpowerDamage[k] = readSHNIntAt(row, idxT0+k)
			}
		}
		if idxT1 >= 0 {
			for k := 0; k < 5; k++ {
				def.EmpowerSP[k] = readSHNIntAt(row, idxT1+k)
			}
		}
		if idxT2 >= 0 {
			for k := 0; k < 5; k++ {
				def.EmpowerKeepTime[k] = readSHNIntAt(row, idxT2+k)
			}
		}
		if idxT3 >= 0 {
			for k := 0; k < 5; k++ {
				def.EmpowerCoolTime[k] = readSHNIntAt(row, idxT3+k)
			}
		}

		cat.ByID[id] = def
		if inx != "" {
			cat.ByInx[strings.ToLower(inx)] = def
		}
	}

	if srvSHN := ds.GetSHN("ActiveSkillInfoServer"); srvSHN != nil {
		for i := range srvSHN.Rows {
			row := &srvSHN.Rows[i]
			id := row.GetUint16("ID")
			def := cat.ByID[id]
			if def == nil {
				inx := strings.ToLower(strings.TrimSpace(row.GetString("InxName")))
				def = cat.ByInx[inx]
			}
			if def == nil {
				continue
			}
			def.UsualAttack = row.GetByte("UsualAttack") != 0
			if p := row.GetInt("SkilPyHitRate"); p > 0 {
				def.PyHitRate = p
			}
			if m := row.GetInt("SkilMaHitRate"); m > 0 {
				def.MaHitRate = m
			}
			def.PsySucRate = row.GetInt("PsySucRate")
			def.MagSucRate = row.GetInt("MagSucRate")
			def.StaLevel = row.GetByte("StaLevel")
			def.DmgIncRate = row.GetInt("DmgIncRate")
			def.DmgIncValue = row.GetUint16("DmgIncValue")
			def.SkillHitType = row.GetUint32("SkillHitType")
			def.ItemUseSkill = row.GetByte("ItremUseSkill") != 0
			def.AggroPerDmg = row.GetInt("AggroPerDamage")
			def.AbsoluteAggro = row.GetInt("AbsoluteAggro")
			def.AttackStart = row.GetByte("AttackStart")
			def.AttackEnd = row.GetByte("AttackEnd")
			def.SwingTime = row.GetUint16("SwingTime")
			def.HitTime = row.GetUint16("HitTime")
			def.AddSoul = row.GetByte("AddSoul")
		}
	}

	// Cargar uiDemandLv desde ActiveSkillView.shn (reutilizado desde ds.SHNTables)
	if viewSHN := ds.GetSHN("ActiveSkillView"); viewSHN != nil {
		for i := range viewSHN.Rows {
			row := &viewSHN.Rows[i]
			id := row.GetUint16("ID")
			def := cat.ByID[id]
			if def == nil {
				inx := strings.ToLower(strings.TrimSpace(row.GetString("InxName")))
				def = cat.ByInx[inx]
			}
			if def != nil {
				def.DemandLv = row.GetInt("uiDemandLv")
			}
		}
	}

	// Cargar matriz oficial UseClassTypeInfo.shn (columnas 1..27 corresponden 1:1 a Job 1..27)
	if ucSHN := ds.GetSHN("UseClassTypeInfo"); ucSHN != nil {
		for i := range ucSHN.Rows {
			row := &ucSHN.Rows[i]
			uc := row.GetUint32("UseClass")
			var flags [28]bool
			for job := 1; job <= 27 && job < row.ColumnCount(); job++ {
				flags[job] = row.GetByteAt(job) != 0
			}
			cat.UseClassMatrix[uc] = flags
		}
	}

	// Indexar libros/scrolls de habilidades (Class == 11) y WeaponType desde ItemInfo.shn
	scrollDemandByInx := make(map[string]int)
	if itemSHN := ds.GetSHN("ItemInfo"); itemSHN != nil {
		for i := range itemSHN.Rows {
			row := &itemSHN.Rows[i]
			if wt := row.GetByte("WeaponType"); wt > 0 {
				itemID := row.GetUint16("ID")
				cat.ItemWeaponType[itemID] = wt
				cat.ItemTwoHand[itemID] = row.GetByte("TwoHand") != 0
			}
			if row.GetInt("Class") != 11 {
				continue
			}
			inx := strings.ToLower(strings.TrimSpace(row.GetString("InxName")))
			if inx == "" {
				continue
			}
			scrollDemandByInx[inx] = row.GetInt("DemandLv")
		}
	}
	if len(scrollDemandByInx) > 0 {
		for _, def := range cat.ByID {
			if def == nil || def.InxName == "" {
				continue
			}
			if dlv, ok := scrollDemandByInx[strings.ToLower(def.InxName)]; ok {
				def.HasScroll = true
				if dlv > 0 {
					def.DemandLv = dlv
				}
			}
		}
	}

	// Indexar habilidades pasivas reales desde PassiveSkill.shn + PassiveSkillView.shn
	passiveSHN := ds.PassiveSkillSHN
	if passiveSHN == nil {
		passiveSHN = ds.GetSHN("PassiveSkill")
	}
	if passiveSHN != nil {
		for i := range passiveSHN.Rows {
			row := &passiveSHN.Rows[i]
			id := row.GetUint16("ID")
			inx := strings.TrimSpace(row.GetString("InxName"))
			if id == 0 && inx == "" {
				continue
			}
			pdef := &PassiveSkillDef{
				ID:                  id,
				DBID:                PassiveSkillIDOffset + id,
				InxName:             inx,
				Name:                strings.TrimSpace(row.GetString("Name")),
				WeaponMastery:       row.GetInt("WeaponMastery"),
				DemandSk:            strings.TrimSpace(row.GetString("DemandSk")),
				MstRtTmp:            row.GetInt("MstRtTmp"),
				MstPlTmp:            row.GetInt("MstPlTmp"),
				SPRecover:           row.GetInt("SPRecover"),
				TB:                  row.GetInt("TB"),
				MaxSP:               row.GetInt("MaxSP"),
				MaxLP:               row.GetInt("MaxLP"),
				Intel:               row.GetInt("Intel"),
				CastingTimeRate:     row.GetInt("CastingTime"),
				MACriRate:           row.GetInt("MACriRate"),
				WCRateUp:            row.GetInt("WCRateUp"),
				MARateUp:            row.GetInt("MARateUp"),
				HpDownDamegeUp:      row.GetInt("HpDownDamegeUp"),
				DownDamegeHp:        row.GetInt("DownDamegeHp"),
				HpDownAcUp:          row.GetInt("HpDownAcUp"),
				DownAcHp:            row.GetInt("DownAcHp"),
				MoveTBUpPlus:        row.GetInt("MoveTBUpPlus"),
				HealUpRate:          row.GetInt("HealUPRate"),
				KeepTimeBuffUPRate:  row.GetInt("KeepTimeBuffUPRate"),
				CriDmgUpRate:        row.GetInt("CriDmgUpRate"),
				ActiveSkillGroupInx: row.GetUint32("ActiveSkillGroupInx"),
				DMGMinusRate:        row.GetInt("DMG_MinusRate"),
				MstRt: [12]int{
					0,
					row.GetInt("MstRtSword1"),
					row.GetInt("MstRtHammer1"),
					row.GetInt("MstRtSword2"),
					row.GetInt("MstRtAxe2"),
					row.GetInt("MstRtMace1"),
					row.GetInt("MstRtBow2"),
					row.GetInt("MstRtCrossBow2"),
					row.GetInt("MstRtWand2"),
					row.GetInt("MstRtStaff2"),
					row.GetInt("MstRtClaw"),
					row.GetInt("MstRtDSword"),
				},
				MstPl: [12]int{
					0,
					row.GetInt("MstPlSword1"),
					row.GetInt("MstPlHammer1"),
					row.GetInt("MstPlSword2"),
					row.GetInt("MstPlAxe2"),
					row.GetInt("MstPlMace1"),
					row.GetInt("MstPlBow2"),
					row.GetInt("MstPlCrossBow2"),
					row.GetInt("MstPlWand2"),
					row.GetInt("MstPlStaff2"),
					row.GetInt("MstPlClaw"),
					row.GetInt("MstPlDSword"),
				},
			}
			if dlv, ok := scrollDemandByInx[strings.ToLower(inx)]; ok {
				pdef.HasScroll = true
				pdef.DemandLv = dlv
			}
			cat.PassivesByID[id] = pdef
			if inx != "" {
				cat.PassivesByInx[strings.ToLower(inx)] = pdef
			}
		}
	}
	if pvSHN := ds.GetSHN("PassiveSkillView"); pvSHN != nil {
		for i := range pvSHN.Rows {
			row := &pvSHN.Rows[i]
			id := row.GetUint16("ID")
			pdef := cat.PassivesByID[id]
			if pdef == nil {
				continue
			}
			pdef.UseClass = row.GetUint32("UseClass")
			if pdef.DemandLv == 0 {
				pdef.DemandLv = row.GetInt("DemandLv")
			}
		}
	}

	// Indexar todos los AbStates oficiales desde Abstate.shn + SubAbstate.shn
	if abSHN := ds.GetSHN("Abstate"); abSHN != nil {
		for i := range abSHN.Rows {
			row := &abSHN.Rows[i]
			inx := strings.TrimSpace(row.GetString("InxName"))
			if inx == "" || inx == "-" {
				continue
			}
			def := &AbStateDef{
				ID:                 row.GetUint16("AbStataIndex"),
				RawID:              row.GetUint16("ID"),
				InxName:            inx,
				KeepTimeRatio:      row.GetInt("KeepTimeRatio"),
				KeepTimePower:      row.GetByte("KeepTimePower"),
				StateGrade:         row.GetByte("StateGrade"),
				SubAbState:         strings.TrimSpace(row.GetString("SubAbState")),
				PartyRange:         row.GetInt("PartyRange"),
				PartyEnchantNumber: row.GetInt("PartyEnchantNumber"),
				DispelIndex:        row.GetInt("DispelIndex"),
				SubDispelIndex:     row.GetInt("SubDispelIndex"),
				SaveType:           row.GetInt("AbStateSaveType"),
				MainStateInx:       strings.TrimSpace(row.GetString("MainStateInx")),
				Duplicate:          row.GetByte("Duplicate"),
				PartyStates: [5]string{
					strings.TrimSpace(row.GetString("PartyState1")),
					strings.TrimSpace(row.GetString("PartyState2")),
					strings.TrimSpace(row.GetString("PartyState3")),
					strings.TrimSpace(row.GetString("PartyState4")),
					strings.TrimSpace(row.GetString("PartyState5")),
				},
			}
			cat.AbStateByInx[strings.ToLower(inx)] = def
			cat.AbStateByIndex[def.ID] = def
			if def.RawID != 0 {
				cat.AbStateByRawID[def.RawID] = def
			}
		}
	}
	if subSHN := ds.GetSHN("SubAbstate"); subSHN != nil {
		for i := range subSHN.Rows {
			row := &subSHN.Rows[i]
			inx := strings.TrimSpace(row.GetString("InxName"))
			if inx == "" || inx == "-" {
				continue
			}
			str := row.GetInt("Strength")
			cat.SubAbStateByKey[subAbStateKey(inx, str)] = &SubAbStateDef{
				ID:         row.GetUint16("ID"),
				InxName:    inx,
				Strength:   str,
				Type:       row.GetUint32("Type"),
				SubType:    row.GetByte("SubType"),
				KeepTimeMs: row.GetInt("KeepTime"),
				Actions: [4]SubAbStateAction{
					{Index: row.GetInt("ActionIndexA"), Arg: row.GetInt("ActionArgA")},
					{Index: row.GetInt("ActionIndexB"), Arg: row.GetInt("ActionArgB")},
					{Index: row.GetInt("ActionIndexC"), Arg: row.GetInt("ActionArgC")},
					{Index: row.GetInt("ActionIndexD"), Arg: row.GetInt("ActionArgD")},
				},
			}
		}
	}

	if stSHN := ds.GetSHN("AbStateSaveTypeInfo"); stSHN != nil {
		for i := range stSHN.Rows {
			row := &stSHN.Rows[i]
			st := row.GetInt("AbStateSaveType")
			cat.AbStateSaveTypes[st] = AbStateSaveTypeRule{
				SaveType:     st,
				IsSaveLink:   row.GetInt("IsSaveLink") != 0,
				IsSaveDie:    row.GetInt("IsSaveDie") != 0,
				IsSaveLogoff: row.GetInt("IsSaveLogoff") != 0,
			}
		}
	}

	// 1. ActiveSkillGroup.shn (2.288 filas, 1.380 skills únicas)
	if f := ds.GetSHN("ActiveSkillGroup"); f != nil {
		for i := range f.Rows {
			row := &f.Rows[i]
			inx := strings.TrimSpace(row.GetString("InxName"))
			if inx == "" {
				continue
			}
			k := strings.ToLower(inx)
			grp := row.GetUint32("ActiveSkillGroupIndex")
			cat.ActiveSkillGroupByInx[k] = grp
			cat.ActiveSkillGroupsByInx[k] = append(cat.ActiveSkillGroupsByInx[k], grp)
		}
	}

	// 2. PSkillSetAbstate.shn (16 filas)
	if f := ds.GetSHN("PSkillSetAbstate"); f != nil {
		for i := range f.Rows {
			row := &f.Rows[i]
			psInx := strings.TrimSpace(row.GetString("PS_InxName"))
			if psInx == "" {
				continue
			}
			entry := PSkillSetAbstateDef{
				PSInxName:     psInx,
				Condition:     row.GetUint32("PS_Condition"),
				ConditionRate: row.GetUint16("PS_ConditioRate"),
				AbStateInx:    strings.TrimSpace(row.GetString("PS_AbStateInx")),
				Strength:      row.GetByte("Strength"),
			}
			k := strings.ToLower(psInx)
			cat.PSkillSetAbstates[k] = append(cat.PSkillSetAbstates[k], entry)
		}
	}

	// 3. ToggleSkill.shn (6 filas)
	if f := ds.GetSHN("ToggleSkill"); f != nil {
		for i := range f.Rows {
			row := &f.Rows[i]
			skInx := strings.TrimSpace(row.GetString("TS_SkillInx"))
			if skInx == "" {
				continue
			}
			cat.ToggleSkillsByInx[strings.ToLower(skInx)] = &ToggleSkillDef{
				SkillInx:  skInx,
				Condition: row.GetUint32("TS_Condition"),
				Value:     row.GetUint16("TS_Value"),
			}
		}
	}

	// 4. AreaSkill.shn (92 filas)
	if f := ds.GetSHN("AreaSkill"); f != nil {
		for i := range f.Rows {
			row := &f.Rows[i]
			skInx := strings.TrimSpace(row.GetString("AS_SkillInx"))
			if skInx == "" {
				continue
			}
			entry := AreaSkillDef{
				SkillInx:    skInx,
				Step:        row.GetByte("AS_Step"),
				BMPIndex:    strings.TrimSpace(row.GetString("AS_BMPIndex")),
				ImagePin:    row.GetUint32("AS_ImagePin"),
				IsDirection: row.GetByte("AS_IsDirection") != 0,
			}
			k := strings.ToLower(skInx)
			cat.AreaSkillsByInx[k] = append(cat.AreaSkillsByInx[k], entry)
		}
	}

	// 5. MultiHitType.shn (182 filas)
	if f := ds.GetSHN("MultiHitType"); f != nil {
		for i := range f.Rows {
			row := &f.Rows[i]
			id := row.GetUint16("ID")
			entry := MultiHitElementDef{
				ID:      id,
				HitTime: row.GetUint16("HitTime"),
				AbIndex: strings.TrimSpace(row.GetString("AbIndex")),
				ASStep:  row.GetByte("AS_Step"),
				AbStr:   row.GetByte("AbStr"),
				AbRate:  row.GetUint16("AbRate"),
				DmgRate: row.GetUint16("DmgRate"),
			}
			cat.MultiHitsByID[id] = append(cat.MultiHitsByID[id], entry)
		}
	}

	// 6. DamageLvGapPVE.shn (24 filas)
	if f := ds.GetSHN("DamageLvGapPVE"); f != nil {
		cat.DamageLvGapPVE = make([]DamageLvGapEntry, 0, len(f.Rows))
		for i := range f.Rows {
			row := &f.Rows[i]
			cat.DamageLvGapPVE = append(cat.DamageLvGapPVE, DamageLvGapEntry{
				LvGap:      int16(row.GetUint16("LvGap")),
				DamageRate: row.GetUint16("DamageRate"),
			})
		}
	}

	// 7. DamageLvGapEVP.shn (24 filas)
	if f := ds.GetSHN("DamageLvGapEVP"); f != nil {
		cat.DamageLvGapEVP = make([]DamageLvGapEntry, 0, len(f.Rows))
		for i := range f.Rows {
			row := &f.Rows[i]
			cat.DamageLvGapEVP = append(cat.DamageLvGapEVP, DamageLvGapEntry{
				LvGap:      int16(row.GetUint16("LvGap")),
				DamageRate: row.GetUint16("DamageRate"),
			})
		}
	}

	// 8. DamageLvGapPVP.shn (151 filas: MyLv 0..150 x TargetLv1..TargetLv150)
	if f := ds.GetSHN("DamageLvGapPVP"); f != nil {
		for i := range f.Rows {
			row := &f.Rows[i]
			myLv := int(row.GetByte("MyLv"))
			if myLv < 0 || myLv >= len(cat.DamageLvGapPVP) {
				continue
			}
			cols := row.ColumnCount()
			for col := 1; col < cols && col < len(cat.DamageLvGapPVP[myLv]); col++ {
				b := row.GetBytesAt(col)
				if len(b) >= 2 {
					cat.DamageLvGapPVP[myLv][col] = binary.LittleEndian.Uint16(b)
				}
			}
		}
	}

	// 9. GroupAbState.shn (9 filas)
	if f := ds.GetSHN("GroupAbState"); f != nil {
		for i := range f.Rows {
			row := &f.Rows[i]
			grp := strings.TrimSpace(row.GetString("GroupAbStateIDX"))
			if grp == "" {
				continue
			}
			entry := GroupAbStateEntry{
				GroupIDX:   grp,
				AbStateIDX: strings.TrimSpace(row.GetString("AbstateIDX")),
				Strength:   row.GetByte("Strength"),
			}
			k := strings.ToLower(grp)
			cat.GroupAbStates[k] = append(cat.GroupAbStates[k], entry)
		}
	}

	// 10. StateField.shn (6 filas)
	if f := ds.GetSHN("StateField"); f != nil {
		for i := range f.Rows {
			row := &f.Rows[i]
			mapName := strings.TrimSpace(row.GetString("MapName"))
			if mapName == "" {
				continue
			}
			entry := StateFieldEntry{
				AbStateInx: strings.TrimSpace(row.GetString("AbStateInx")),
				MapName:    mapName,
				StateSet:   row.GetUint32("StateSet"),
			}
			k := strings.ToLower(mapName)
			cat.StateFieldsByMap[k] = append(cat.StateFieldsByMap[k], entry)
		}
	}

	// 11. StateMob.shn (6 filas)
	if f := ds.GetSHN("StateMob"); f != nil {
		for i := range f.Rows {
			row := &f.Rows[i]
			targetMob := strings.TrimSpace(row.GetString("TargetMobInx"))
			if targetMob == "" {
				continue
			}
			entry := StateMobEntry{
				TargetMobInx:    targetMob,
				ConditionMobInx: strings.TrimSpace(row.GetString("ConditionMobInx")),
				AbStateInx:      strings.TrimSpace(row.GetString("AbStateInx")),
				Strength:        row.GetInt("Strength"),
			}
			k := strings.ToLower(targetMob)
			cat.StateMobsByTarget[k] = append(cat.StateMobsByTarget[k], entry)
		}
	}

	// 12. MapBuff.shn (5 filas)
	if f := ds.GetSHN("MapBuff"); f != nil {
		for i := range f.Rows {
			row := &f.Rows[i]
			mapName := strings.TrimSpace(row.GetString("MapName"))
			if mapName == "" {
				continue
			}
			entry := MapBuffEntry{
				MapName:    mapName,
				ModeIDLv:   row.GetUint32("ModeIDLv"),
				AbStateIDX: strings.TrimSpace(row.GetString("AbStateIDX")),
			}
			k := strings.ToLower(mapName)
			cat.MapBuffsByMap[k] = append(cat.MapBuffsByMap[k], entry)
		}
	}

	// 13a. MoverUseSkill.shn
	if f := ds.GetSHN("MoverUseSkill"); f != nil {
		for i := range f.Rows {
			row := &f.Rows[i]
			mover := strings.TrimSpace(row.GetString("MoverIDX"))
			sk := strings.TrimSpace(row.GetString("ActiveSkillIDX"))
			if mover == "" || sk == "" {
				continue
			}
			k := strings.ToLower(mover)
			cat.MoverUseSkills[k] = append(cat.MoverUseSkills[k], sk)
		}
	}

	// 13b. ActionEffectAbState.shn
	if f := ds.GetSHN("ActionEffectAbState"); f != nil {
		for i := range f.Rows {
			row := &f.Rows[i]
			inx := strings.TrimSpace(row.GetString("InxName"))
			if inx == "" {
				continue
			}
			entry := ActionEffectAbStateEntry{
				InxName:      inx,
				Strength:     row.GetInt("Strength"),
				ItemActionID: row.GetUint16("ItemActionID"),
			}
			k := strings.ToLower(inx)
			cat.ActionEffectAbStates[k] = append(cat.ActionEffectAbStates[k], entry)
		}
	}

	return cat
}
