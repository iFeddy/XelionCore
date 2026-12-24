package zone

import (
	"time"

	"github.com/iFeddy/XelionCore/pkg/network"
	"github.com/iFeddy/XelionCore/pkg/protocol"
)

// ActiveAbState modela una instancia de estado anormal activo con sus atributos oficiales de combate.
type ActiveAbState struct {
	ID            uint16
	Name          string
	Level         int
	Duration      time.Duration
	ExpiresAt     time.Time
	DotDamage     int
	DotInterval   time.Duration
	LastDotTick   time.Time
	IsBuff        bool
	IsDebuff      bool
	IsStun        bool
	IsRoot        bool
	IsNoAttack    bool
	IsSilence     bool
	IsHide        bool
	ShieldHP      int
	ShieldHits    int
	SpeedRate     int
	SpeedDownRate int
	AtkSpeedRate  int
	ExpRate       int
	DropRate      int
	ResistPoison  int
	ResistDisease int
	ResistCurse   int
	AtkMod        int
	DefMod        int
	StrMod        int
	StrRate       int
	ConMod        int
	ConRate       int
	DexMod        int
	DexRate       int
	IntMod        int
	IntRate       int
	MenMod        int
	MenRate       int
	WCMod         int
	WCRate        int
	ACMod         int
	ACRate        int
	MAMod         int
	MARate        int
	MRMod         int
	MRRate        int
	THMod         int
	THRate        int
	TBMod         int
	TBRate        int
	MHMod         int
	MHRate        int
	MBMod         int
	MBRate        int
	MaxHPMod      int
	MaxHPRate     int
	MaxSPMod      int
	MaxSPRate     int
	CritRate        int
	DamageRate      int
	DmgDownRate     int
	MissRate        int
	PyImmuneRate    int
	MaImmuneRate    int
	ShieldBlockRate int
	ReflectRate     int
	HealRate      int
	CastTimeModMs   int
	CastDelayMs     int
	DelCastTime     bool
	IgnoreCoolTime  bool
	UseSPRate       int
	UseSPDown       int
	LPAmount        int
	MinHPFloor      int
	PolymorphID     uint16

	// Metadatos oficiales de AbstateElement (Zone.exe @ 0x0040D020 / 0x0040A340 / 0x00875228)
	StateType         uint16                   // SubAbState.Type (0x875230)
	SubType           uint16                   // SubAbState.SubType (0x875232)
	StateGrade        int                      // AbState.StateGrade
	Actions           [4]SubAbStateAction      // 4 pares (ActionIndex, ActionArg) para bp_AbStateChange
	ElementKind       AbnormalStateElementKind // Uno de los 12 ciclos de vida AbnormalStateElement*
	EnchantFrom       int                      // AbnormalStateContainer::EnchantFrom (EF_*)
	CasterHandle      uint16                   // Handle del caster (aeo_GetCaster)
	CasterLevel       uint8                    // Nivel del caster al aplicar (aeo_GetCasterLevel @ 0x00401260)
	CasterAttackPower int                      // Poder de ataque WC/MA al aplicar (aeo_GetCasterAttackPower @ 0x00401270)
	CasterWC          int                      // WC físico del caster al aplicar (SAA_DOTWCRATE=96)
	CasterMA          int                      // MA mágico del caster al aplicar (SAA_DOTMARATE=98)
	RestCount         int                      // Cargas restantes (AbnormalStateRestCount / RestCountHPRate)
	ResistGTI         int                      // SAA_GTIRESISTRATE (56)
	ResistSpeed       int                      // SAA_SPEEDRESISTRATE (116)
	AuraSourceHandle  uint16                   // Handle del portador de aura Party/GldAca/WedCpl (0 si directo)
	FromMapBuff       bool                     // Aplicado por MapBuff.shn (mbdb_SetAbstate @ 0x004645C0)
	FromStateField    bool                     // Aplicado por StateField.shn con StateSet==1
	FromStateMob      bool                     // Aplicado por StateMob.shn

	// Campos Fase 29F-1: DoT/HoT escalados, escudos y actores de combate
	DotRate         int  // SAA_DOTRATE (48): multiplicador permille de DoT
	MaxHPRateDamage int  // SAA_MAXHPRATEDAMAGE (57): MaxHP * arg / 1000 por tick
	HPRateDamage    int  // SAA_HPRATEDAMAGE (106): CurHP * arg / 1000 por tick
	DotWCRate       int  // SAA_DOTWCRATE (96): CasterWC * arg / 1000 por tick
	DotMARate       int  // SAA_DOTMARATE (98): CasterMA * arg / 1000 por tick
	DotDieDamage    int  // SAA_DOTDIEDAMAGE (67): daño extra si el objetivo muere con el DoT
	AddAllDotDmg    int  // SAA_ADDALLDOTDMG (68)
	AddBloodingDmg  int  // SAA_ADDBLOODINGDMG (69)
	AddPoisonDmg    int  // SAA_ADDPOISONDMG (70)
	SubAllDotDmg    int  // SAA_SUBTRACTALLDOTDMG (75)
	SubBloodingDmg  int  // SAA_SUBTRACTBLOODINGDMG (76)
	SubPoisonDmg    int  // SAA_SUBTRACTPOISONDMG (77)
	DotDmgDownRate  int  // SAA_DOTDMGDOWNRATE (111): sasa_Act_DotDamageDown (0x00402450)
	ConHealAmount   int  // SAA_CONHEAL (28): curación continua por tick (HPHeal/SPHeal/HPSPHeal)
	HealAmountMod   int  // SAA_HEALAMOUNT (30) (+) / SAA_HEALAMOUNTMINUS (82) (-)
	IsManaShield    bool // SubAbnormalStateActorManaShield (Type=17, 0x00407400)
	HasScanEnemy    bool // SAA_SCANENEMYUSER (63): revela enemigos en sigilo
	AttackCount     int  // SubAbnormalStateActorHideDamage::sasa_Act_AttackCount (0x00408EF0)

	// Campos Fase 29F-2: Control, CC avanzado, ticks de área y actores especiales
	AreaRadius        int       // SAA_AREA (55): radio de AreaDamage / Bomb / DetachProcess
	TargetEnemy       bool      // SAA_TARGETENEMY (45)
	TargetAll         bool      // SAA_TARGETALL (64)
	TargetNotMe       bool      // SAA_TARGETNOTME (66)
	TargetNumber      int       // SAA_TARGETNUMVER (97): límite de objetivos
	ReviveHealRate    int       // SAA_REVIVEHEALRATE (40): SelfRevive (0x00407910)
	DeadHPSPRecovRate int       // SAA_DEADHPSPRECOVRATE (24): PartyRecharge (0x00407730)
	DeadlyBlessing    int       // SAA_DEADLYBLESSING (43): evita penalización de muerte
	TotalDamageRate   int       // SAA_TOTALDAMAGERATE (50): LastDmgRatio / DefSide (0x00407570 / 0x00407650)
	DispelSpeedRate   int       // SAA_DISPELSPEEDRATE (51): TimeAttack (0x0040BA30) / Dispel
	SetAbStateMe      uint16    // SAA_SETABSTATEME (52): DetachProcess (0x0040C1D0)
	SetAbStateFriend  uint16    // SAA_SETABSTATEFRIEND (53): DetachProcess (0x0040C1D0)
	SetAbStateTarget  uint16    // SAA_SETABSTATE (54): DetachProcess (0x0040C1D0)
	SetAbStateTargets []uint16  // Múltiples SAA_SETABSTATE (54) (ej. SubStaGTIVirusMove: 8893 + 8894)
	SetActiveSkill    uint16    // SAA_SETACTIVESKILL (105): DetachProcess / MagicField tick
	IsMagicFieldActor bool      // Type=107 (SubStaEglack04 / SubStaEglackMad04): tick que dispara SAA_SETACTIVESKILL
	MetaAbilityID     uint16    // SAA_METAABILITY (58): reemplazo de atributos (separado de METASKIN)
	MetaSkinID        uint16    // SAA_METASKIN (59): cambio visual 0x10AF
	ReleaseAction     bool      // SAA_RELESEACTION (62): interrumpe acción/casteo
	MonsterStick      bool      // SAA_MONSTERSTICK (104): taunt stick en mob
	StopAni           bool      // SAA_STOPANI (110): congela animación/movimiento
	AwayDist          int       // SAA_AWAY (49) / SAA_AWAYBACK (79) / SAA_AWAYBACKSPOT (109)
	IsAwayBack        bool      // SAA_AWAYBACK (79) / SAA_AWAYBACKSPOT (109)
	IsFear            bool      // SAA_FEAR (38): SubAbnormalStateFear (0x00406E34)
	IsCaptivate       bool      // SubAbnormalStateCaptivate (Mesmerize: se rompe al recibir daño)
	IsCannotTarget    bool      // SubAbnormalStateCannotTarget
	IsOneUseSilence   bool      // SubAbnormalStateActorSilencetoone ("OneUseSilence")
	IsRangeIntercept  bool      // SubAbnormalStateActorRangeIntercept (0x004074F0)
	IsLastDmgRatioAtk bool      // SubAbnormalStateActorLastDmgRatio (0x00407570)
	IsLastDmgRatioDef bool      // SubAbnormalStateActorLastDmgRatio_DefSide (0x00407650)
	IsTimeAttack      bool      // SubAbnormalStateActerTimeAttack (0x0040BA30)
	IsDamageMinusDef  bool      // SubAbnormalStateDamageMinus (0x004094D0)
	IsDamageMinusAtk  bool      // SubAbnormalStateRangeDamageMinusAtk (0x004095F0)
	HasMeleeCond      bool      // SAA_MELEE (117)
	HasRangeCond      bool      // SAA_RANGE (118)
	RangeOverDist     int       // SAA_RANGEOVER (120)
	IsAreaDamage      bool      // SubAbnormalStateActorAreaDamage ("RangeDamage", 0x0040D8C0)
	IsBomb            bool      // SubAbnormalStateActorBomb ("Bomb", 0x0040C520)
	IsSelfRevive      bool      // SubAbnormalStateActorSelfRevive (0x00407910)
	IsPartyRecharge   bool      // SubAbnormalStateActorPartyRecharge (0x00407730)
	IsDispelActor     bool      // SubAbnormalStateActorDispel ("Dispel")
	IsMaxHPActor      bool      // SubAbnormalStateMaxHP ("MaxHP")
	CreatedAt         time.Time // Instante de aplicación (para TimeAttack)
	LastFearMove      time.Time // Último paso forzado de Fear (tick100ms)
}

// applySubAbStateActions traduce los 4 pares ActionIndex/ActionArg oficiales de SubAbstate.shn
// usando el enum oficial SubAbstateAction (SAA_*, 0..122) extraído de re/pdo/Zone.pdb (skill_enums.go).
func applySubAbStateActions(st *ActiveAbState, actions [4]SubAbStateAction, targetMaxHP int) {
	if st == nil {
		return
	}
	hasTick := false
	for _, a := range actions {
		if a.Index == SAA_TICK && a.Arg > 0 {
			hasTick = true
			break
		}
	}
	hasNoMove := false
	hasNoAttack := false
	for _, a := range actions {
		switch a.Index {
		case SAA_NONE:
			continue
		case SAA_STRRATE:
			st.StrRate += a.Arg
		case SAA_STRPLUS:
			st.StrMod += a.Arg
		case SAA_WCPLUS:
			st.WCMod += a.Arg
		case SAA_WCRATE:
			st.WCRate += a.Arg
		case SAA_ACPLUS:
			st.ACMod += a.Arg
		case SAA_ACRATE:
			st.ACRate += a.Arg
		case SAA_SHIELDACRATE:
			st.ShieldBlockRate += a.Arg
		case SAA_ACSHIELDRATE:
			// En SubAbstate.shn Type=104 (SubStaMobACS01), SAA_ACSHIELDRATE(103)=1000 otorga inmunidad física.
			if st.StateType == SubAbTypeImmune {
				st.PyImmuneRate += a.Arg
			} else {
				st.ACRate += a.Arg
			}
		case SAA_DEXPLUS:
			st.DexMod += a.Arg
		case SAA_TBPLUS, SAA_EVASIONAMOUNT:
			st.TBMod += a.Arg
		case SAA_TBRATE:
			st.TBRate += a.Arg
		case SAA_THPLUS:
			st.THMod += a.Arg
		case SAA_THRATE:
			st.THRate += a.Arg
		case SAA_INTPLUS:
			st.IntMod += a.Arg
		case SAA_MAPLUS:
			st.MAMod += a.Arg
		case SAA_MENTALPLUS:
			st.MenMod += a.Arg
		case SAA_MRPLUS:
			st.MRMod += a.Arg
		case SAA_MRRATE:
			st.MRRate += a.Arg
		case SAA_MRSHIELDRATE:
			// En SubAbstate.shn Type=104 (SubStaMobMRS01), SAA_MRSHIELDRATE(102)=1000 otorga inmunidad mágica.
			if st.StateType == SubAbTypeImmune {
				st.MaImmuneRate += a.Arg
			} else {
				st.MRRate += a.Arg
			}
		case SAA_SHIELDAMOUNT:
			st.ShieldHP += a.Arg
		case SAA_IGNOREHITS:
			if a.Arg > 0 {
				st.ShieldHits += a.Arg
			}
		case SAA_SHIELDRATE:
			if targetMaxHP > 0 && a.Arg > 0 {
				st.ShieldHP += (targetMaxHP * a.Arg) / 1000
			}
		case SAA_NOMOVE:
			st.IsRoot = true
			hasNoMove = true
		case SAA_SPEEDRATE:
			st.SpeedRate += a.Arg
		case SAA_ATTACKSPEEDRATE:
			st.AtkSpeedRate += a.Arg
		case SAA_ATKSPEEDDOWNRATE:
			st.AtkSpeedRate -= a.Arg
		case SAA_SPEEDDOWNRATE:
			st.SpeedDownRate += a.Arg
		case SAA_POISONRESISTRATE:
			st.ResistPoison += a.Arg
		case SAA_DISEASERESISTRATE:
			st.ResistDisease += a.Arg
		case SAA_CURSERESISTRATE:
			st.ResistCurse += a.Arg
		case SAA_AWAY:
			st.IsStun = true
			st.IsRoot = true
			if a.Arg > 0 {
				st.AwayDist = a.Arg
			}
		case SAA_AWAYBACK, SAA_AWAYBACKSPOT:
			st.IsStun = true
			st.IsRoot = true
			st.IsAwayBack = true
			if a.Arg > 0 {
				st.AwayDist = a.Arg
			}
		case SAA_METAABILITY:
			if a.Arg > 0 {
				st.MetaAbilityID = uint16(a.Arg)
			}
		case SAA_METASKIN:
			if a.Arg > 0 {
				st.MetaSkinID = uint16(a.Arg)
				st.PolymorphID = uint16(a.Arg)
			}
		case SAA_DOTWCRATE:
			if a.Arg > 0 {
				st.DotWCRate += a.Arg
				if st.DotInterval == 0 {
					st.DotInterval = 2 * time.Second
				}
			}
		case SAA_DOTMARATE:
			if a.Arg > 0 {
				st.DotMARate += a.Arg
				if st.DotInterval == 0 {
					st.DotInterval = 2 * time.Second
				}
			}
		case SAA_DOTRATE:
			st.DotRate += a.Arg
		case SAA_MAXHPRATEDAMAGE:
			if a.Arg > 0 {
				st.MaxHPRateDamage += a.Arg
				if st.DotInterval == 0 {
					st.DotInterval = 2 * time.Second
				}
			}
		case SAA_HPRATEDAMAGE:
			if a.Arg > 0 {
				st.HPRateDamage += a.Arg
				if st.DotInterval == 0 {
					st.DotInterval = 2 * time.Second
				}
			}
		case SAA_DOTDIEDAMAGE:
			st.DotDieDamage += a.Arg
		case SAA_ADDALLDOTDMG:
			st.AddAllDotDmg += a.Arg
		case SAA_ADDBLOODINGDMG:
			st.AddBloodingDmg += a.Arg
		case SAA_ADDPOISONDMG:
			st.AddPoisonDmg += a.Arg
		case SAA_SUBTRACTALLDOTDMG:
			st.SubAllDotDmg += a.Arg
		case SAA_SUBTRACTBLOODINGDMG:
			st.SubBloodingDmg += a.Arg
		case SAA_SUBTRACTPOISONDMG:
			st.SubPoisonDmg += a.Arg
		case SAA_DOTDMGDOWNRATE:
			st.DotDmgDownRate += a.Arg
		case SAA_EXPRATE:
			st.ExpRate += a.Arg
		case SAA_DROPRATE:
			st.DropRate += a.Arg
		case SAA_MAXHPRATE:
			st.MaxHPRate += a.Arg
		case SAA_MAXSPRATE:
			st.MaxSPRate += a.Arg
		case SAA_NOATTACK:
			st.IsNoAttack = true
			hasNoAttack = true
		case SAA_TICK:
			if a.Arg > 0 {
				st.DotInterval = time.Duration(a.Arg) * time.Millisecond
			}
		case SAA_DOTDAMAGE:
			if a.Arg > 0 {
				st.DotDamage += a.Arg
				if st.DotInterval == 0 {
					st.DotInterval = 2 * time.Second
				}
			}
		case SAA_CONHEAL:
			if a.Arg > 0 {
				st.ConHealAmount += a.Arg
				st.DotDamage -= a.Arg
				if st.DotInterval == 0 {
					st.DotInterval = 2 * time.Second
				}
			}
		case SAA_HEALAMOUNT:
			if a.Arg > 0 {
				// En SubAbstate.shn (Type 29/41/66: Restore, ConSPPotion, SoleFire), SAA_TICK + SAA_HEALAMOUNT indica HoT periódico.
				// Solo acumular en ConHealAmount/DotDamage (NO sumar también a HealAmountMod para evitar 2x curación).
				if hasTick || st.DotInterval > 0 || st.StateType == SubAbTypeHPHeal || st.StateType == SubAbTypeSPHeal || st.StateType == SubAbTypeHPSPHeal {
					st.ConHealAmount += a.Arg
					st.DotDamage -= a.Arg
					if st.DotInterval == 0 {
						st.DotInterval = 2 * time.Second
					}
				} else {
					st.HealAmountMod += a.Arg
				}
			}
		case SAA_HEALAMOUNTMINUS:
			if a.Arg > 0 {
				st.HealAmountMod -= a.Arg
			}
		case SAA_CASTINGTIMEPLUS:
			st.CastTimeModMs += a.Arg
		case SAA_CRITICALRATE, SAA_CRIUPRATE:
			st.CritRate += a.Arg
		case SAA_MAXHPPLUS:
			st.MaxHPMod += a.Arg
		case SAA_MAXSPPLUS:
			st.MaxSPMod += a.Arg
		case SAA_INTRATE:
			st.IntRate += a.Arg
		case SAA_FEAR:
			st.IsFear = true
			st.IsStun = true
		case SAA_REVIVEHEALRATE:
			st.ReviveHealRate = a.Arg
			st.IsSelfRevive = true
		case SAA_DEADHPSPRECOVRATE:
			st.DeadHPSPRecovRate = a.Arg
			st.IsPartyRecharge = true
		case SAA_DEADLYBLESSING:
			st.DeadlyBlessing = a.Arg
			st.IsSelfRevive = true
		case SAA_TARGETENEMY:
			st.TargetEnemy = true
		case SAA_TARGETALL:
			st.TargetAll = true
		case SAA_TARGETNOTME:
			st.TargetNotMe = true
		case SAA_TARGETNUMVER:
			st.TargetNumber = a.Arg
		case SAA_AREA:
			st.AreaRadius = a.Arg
		case SAA_DISPELSPEEDRATE:
			st.DispelSpeedRate = a.Arg
		case SAA_SETABSTATEME:
			st.SetAbStateMe = uint16(a.Arg)
		case SAA_SETABSTATEFRIEND:
			st.SetAbStateFriend = uint16(a.Arg)
		case SAA_SETABSTATE:
			st.SetAbStateTarget = uint16(a.Arg)
			if a.Arg > 0 {
				st.SetAbStateTargets = append(st.SetAbStateTargets, uint16(a.Arg))
			}
		case SAA_SETACTIVESKILL:
			st.SetActiveSkill = uint16(a.Arg)
		case SAA_RELESEACTION:
			st.ReleaseAction = true
		case SAA_MONSTERSTICK:
			// En SubAbstate.shn Type=106 (SubStaHideWC), arg 104=1 es AttackCount (SubAbnormalStateActorHideDamage), NO MonsterStick.
			if st.StateType == SubAbTypeHideDamage {
				st.AttackCount = a.Arg
			} else {
				st.MonsterStick = true
			}
		case SAA_STOPANI:
			st.StopAni = true
		case SAA_MELEE:
			st.HasMeleeCond = true
		case SAA_RANGE:
			st.HasRangeCond = true
		case SAA_RANGEOVER:
			st.RangeOverDist = a.Arg
		case SAA_ALLSTATEPLUS, SAA_ALLSTATPLUS:
			st.StrMod += a.Arg
			st.ConMod += a.Arg
			st.DexMod += a.Arg
			st.IntMod += a.Arg
			st.MenMod += a.Arg
		case SAA_SILIENCE:
			st.IsSilence = true
		case SAA_DAMAGERATE:
			st.DamageRate += a.Arg
		case SAA_TOTALDAMAGERATE:
			// Exclusivo de SubAbnormalStateActorLastDmgRatio / DefSide / HideDamage (0x00407570); NO duplicar en DamageRate.
			st.TotalDamageRate = a.Arg
		case SAA_MARATE:
			st.MARate += a.Arg
		case SAA_HEALRATE:
			st.HealRate += a.Arg
		case SAA_REFLECTDAMAGE:
			st.ReflectRate += a.Arg
		case SAA_MISSRATE:
			st.MissRate += a.Arg
		case SAA_SCANENEMYUSER:
			st.HasScanEnemy = true
		case SAA_HIDEENEMY:
			st.IsHide = true
		case SAA_ACMINUS:
			st.ACMod -= a.Arg
		case SAA_ACDOWNRATE:
			st.ACRate -= a.Arg
		case SAA_CRITICALDOWNRATE:
			st.CritRate -= a.Arg
		case SAA_DEXMINUS:
			st.DexMod -= a.Arg
		case SAA_MAMINUS:
			st.MAMod -= a.Arg
		case SAA_MADOWNRATE:
			st.MARate -= a.Arg
		case SAA_MAXHPDOWNRATE:
			st.MaxHPRate -= a.Arg
		case SAA_MRMINUS:
			st.MRMod -= a.Arg
		case SAA_MRDOWNRATE:
			st.MRRate -= a.Arg
		case SAA_MENDOWNRATE:
			st.MenRate -= a.Arg
		case SAA_STRMINUS:
			st.StrMod -= a.Arg
		case SAA_TBMINUS:
			st.TBMod -= a.Arg
		case SAA_TBDOWNRATE:
			st.TBRate -= a.Arg
		case SAA_THMINUS:
			st.THMod -= a.Arg
		case SAA_THDOWNRATE:
			st.THRate -= a.Arg
		case SAA_WCMINUS:
			st.WCMod -= a.Arg
		case SAA_WCDOWNRATE:
			st.WCRate -= a.Arg
		case SAA_USESPRATE:
			st.UseSPRate += a.Arg
		case SAA_USESPDOWN:
			st.UseSPDown += a.Arg
		case SAA_LPAMOUNT:
			// En SubAbstate.shn Type=115 (SubStaMagicSafeGuard), arg 113=2000 es escudo plano de HP.
			if st.StateType == SubAbTypeShieldHPRate {
				st.ShieldHP += a.Arg
			} else {
				st.LPAmount += a.Arg
			}
		case SAA_MINHP:
			if a.Arg > st.MinHPFloor {
				st.MinHPFloor = a.Arg
			}
		case SAA_DMGDOWNRATE:
			st.DmgDownRate += a.Arg
		case SAA_COUNT:
			if a.Arg > 0 {
				st.RestCount = a.Arg
			}
		case SAA_GTIRESISTRATE:
			st.ResistGTI += a.Arg
		case SAA_SPEEDRESISTRATE:
			// En SubAbstate.shn Type=116 (SubStaLightArmor, SubType=2), arg 116=500 es DmgDownRate.
			if st.StateType == SubAbTypeDamageDownRate {
				st.DmgDownRate += a.Arg
			} else {
				st.ResistSpeed += a.Arg
			}
		}
	}
	if hasNoMove && hasNoAttack {
		st.IsStun = true
	}
	applySubAbStateActorType(st)
}

// applySubAbStateActorType inicializa todos los actores oficiales SubAbnormalStateActor* según
// la tabla oficial SubAbState.Type verificada en re/XelZone.exe @ 0x00405A10..0x00406350 y data/SubAbstate.shn.
func applySubAbStateActorType(st *ActiveAbState) {
	if st == nil {
		return
	}
	switch st.StateType {
	case SubAbTypeManaShield:
		st.IsManaShield = true
	case SubAbTypeMaxHP24, SubAbTypeMaxHP25, SubAbTypeMaxHP39, SubAbTypeMaxHP40:
		st.IsMaxHPActor = true
	case SubAbTypePartyRecharge:
		st.IsPartyRecharge = true
	case SubAbTypeFear:
		st.IsFear = true
		st.IsStun = true
	case SubAbTypeIgnoreCoolTime:
		st.IgnoreCoolTime = true
	case SubAbTypeSilence:
		st.IsSilence = true
	case SubAbTypeSelfRevive:
		st.IsSelfRevive = true
	case SubAbTypeRangeIntercept:
		st.IsRangeIntercept = true
	case SubAbTypeHide:
		st.IsHide = true
	case SubAbTypeCaptivate:
		st.IsCaptivate = true
	case SubAbTypeLastDmgRatioAtk:
		st.IsLastDmgRatioAtk = true
	case SubAbTypeLastDmgRatioDef:
		st.IsLastDmgRatioDef = true
	case SubAbTypeTimeAttack:
		st.IsTimeAttack = true
	case SubAbTypeGTISpecial:
		// En SubAbstate.shn Type=82 (SubStaGTIBombDie, SubStaGTIVirusMove, SubStaEglackMad05),
		// cuando tienen SAA_AREA y NO son detonación solo al morir (DotDieDamage), actúan como AreaDamage.
		if st.AreaRadius > 0 && st.DotDieDamage == 0 {
			st.IsAreaDamage = true
		}
	case SubAbTypeOneUseSilence:
		st.IsOneUseSilence = true
	case SubAbTypeAreaDamage95, SubAbTypeAreaDamage101:
		st.IsAreaDamage = true
	case SubAbTypeBomb:
		st.IsBomb = true
	case SubAbTypeCannotTarget:
		st.IsCannotTarget = true
	case SubAbTypeHideDamage:
		if st.AttackCount <= 0 {
			st.AttackCount = 1
		}
	case SubAbTypeMagicField:
		st.IsMagicFieldActor = true
	case SubAbTypeDispel:
		st.IsDispelActor = true
	case SubAbTypeDamageMinusDef:
		st.IsDamageMinusDef = true
	case SubAbTypeDelCastTime:
		st.DelCastTime = true
	case SubAbTypeDamageMinusAtk:
		st.IsDamageMinusAtk = true
	}
}

// AbsorbDamageWithShield absorbe daño entrante usando los actores de escudo oficiales
// (IgnoreHits/RestCount, Shield 0x00407370, ShieldHPRate 0x00402390 y ManaShield 0x00407400).
// Retorna el daño restante (>= 0).
func (p *ZonePlayer) AbsorbDamageWithShield(zMap *ZoneMap, dmg int) int {
	return AbsorbDamageWithCombatActors(p, zMap, dmg)
}

// RecalculateAbStateStats recalcula los bonos planos y porcentuales (permille) de todos los AbStates activos del jugador.
func (p *ZonePlayer) RecalculateAbStateStats() {
	if p == nil {
		return
	}
	var str, strR, con, conR, dex, dexR, intel, intelR, men, menR int
	var wc, wcR, ac, acR, ma, maR, mr, mrR, th, thR, tb, tbR, mh, mhR, mb, mbR, maxHP, maxHPR, maxSP, maxSPR int
	var critR, dmgR, dmgDownR, dotDmgDownR, missR, pyImmR, maImmR, sbR, reflR, healR, healAmtMod, castMod, castDelay, useSPR, useSPDown, lpAmt, minHP int
	var addAllDot, addBloodDot, addPoisonDot, subAllDot, subBloodDot, subPoisonDot int
	var delCast, ignoreCD bool
	var spdR, atkSpdR, expR, dropR, resPsn, resDss, resCur, resGTI, resSpd int
	var polyID, metaAbilityID uint16
	for _, st := range p.ActiveStates {
		if st == nil {
			continue
		}
		str += st.StrMod
		strR += st.StrRate
		con += st.ConMod
		conR += st.ConRate
		dex += st.DexMod
		dexR += st.DexRate
		intel += st.IntMod
		intelR += st.IntRate
		men += st.MenMod
		menR += st.MenRate
		wc += st.WCMod
		wcR += st.WCRate
		ac += st.ACMod
		acR += st.ACRate
		ma += st.MAMod
		maR += st.MARate
		mr += st.MRMod
		mrR += st.MRRate
		th += st.THMod
		thR += st.THRate
		tb += st.TBMod
		tbR += st.TBRate
		mh += st.MHMod
		mhR += st.MHRate
		mb += st.MBMod
		mbR += st.MBRate
		maxHP += st.MaxHPMod
		maxHPR += st.MaxHPRate
		maxSP += st.MaxSPMod
		maxSPR += st.MaxSPRate
		critR += st.CritRate
		dmgR += st.DamageRate
		if !st.HasMeleeCond && !st.HasRangeCond && st.RangeOverDist == 0 {
			dmgDownR += st.DmgDownRate
		}
		dotDmgDownR += st.DotDmgDownRate
		missR += st.MissRate
		pyImmR += st.PyImmuneRate
		maImmR += st.MaImmuneRate
		sbR += st.ShieldBlockRate
		reflR += st.ReflectRate
		healR += st.HealRate
		healAmtMod += st.HealAmountMod
		addAllDot += st.AddAllDotDmg
		addBloodDot += st.AddBloodingDmg
		addPoisonDot += st.AddPoisonDmg
		subAllDot += st.SubAllDotDmg
		subBloodDot += st.SubBloodingDmg
		subPoisonDot += st.SubPoisonDmg
		castMod += st.CastTimeModMs
		castDelay += st.CastDelayMs
		useSPR += st.UseSPRate
		useSPDown += st.UseSPDown
		lpAmt += st.LPAmount
		if st.DelCastTime {
			delCast = true
		}
		if st.IgnoreCoolTime {
			ignoreCD = true
		}
		spdR += st.SpeedRate - st.SpeedDownRate
		atkSpdR += st.AtkSpeedRate
		expR += st.ExpRate
		dropR += st.DropRate
		resPsn += st.ResistPoison
		resDss += st.ResistDisease
		resCur += st.ResistCurse
		resGTI += st.ResistGTI
		resSpd += st.ResistSpeed
		if st.PolymorphID != 0 {
			polyID = st.PolymorphID
		}
		if st.MetaAbilityID != 0 {
			metaAbilityID = st.MetaAbilityID
		}
		if st.MinHPFloor > minHP {
			minHP = st.MinHPFloor
		}
	}
	p.AbStr, p.AbStrRate = str, strR
	p.AbCon, p.AbConRate = con, conR
	p.AbDex, p.AbDexRate = dex, dexR
	p.AbInt, p.AbIntRate = intel, intelR
	p.AbMen, p.AbMenRate = men, menR
	p.AbWC, p.AbWCRate = wc, wcR
	p.AbAC, p.AbACRate = ac, acR
	p.AbMA, p.AbMARate = ma, maR
	p.AbMR, p.AbMRRate = mr, mrR
	p.AbTH, p.AbTHRate = th, thR
	p.AbTB, p.AbTBRate = tb, tbR
	p.AbMH, p.AbMHRate = mh, mhR
	p.AbMB, p.AbMBRate = mb, mbR
	p.AbMaxHP, p.AbMaxHPRate = maxHP, maxHPR
	p.AbMaxSP, p.AbMaxSPRate = maxSP, maxSPR
	p.AbCritRate = critR
	p.AbDamageRate = dmgR
	p.AbDmgDownRate = dmgDownR
	p.AbDotDmgDownRate = dotDmgDownR
	p.AbMissRate = missR
	p.AbPyImmuneRate = pyImmR
	p.AbMaImmuneRate = maImmR
	p.AbShieldBlockRate = sbR
	p.AbReflectRate = reflR
	p.AbHealRate = healR
	p.AbHealAmountMod = healAmtMod
	p.AbAddAllDotDmg = addAllDot
	p.AbAddBloodingDmg = addBloodDot
	p.AbAddPoisonDmg = addPoisonDot
	p.AbSubAllDotDmg = subAllDot
	p.AbSubBloodingDmg = subBloodDot
	p.AbSubPoisonDmg = subPoisonDot
	p.AbCastTimeMod = castMod
	p.AbCastDelayMs = castDelay
	p.AbDelCastTime = delCast
	p.AbIgnoreCoolTime = ignoreCD
	p.AbUseSPRate = useSPR
	p.AbUseSPDown = useSPDown
	p.AbLPAmount = lpAmt
	p.AbMinHPFloor = minHP
	oldWalk := p.GetMoveSpeed(true)
	oldRun := p.GetMoveSpeed(false)
	p.AbSpeedRate = spdR
	p.AbAtkSpeedRate = atkSpdR
	p.AbExpRate = expR
	p.AbDropRate = dropR
	p.AbResistPoison = resPsn
	p.AbResistDisease = resDss
	p.AbResistCurse = resCur
	p.AbResistGTI = resGTI
	p.AbResistSpeed = resSpd
	p.AbPolymorphID = polyID
	p.AbMetaAbilityID = metaAbilityID
	if p.GetMoveSpeed(true) != oldWalk || p.GetMoveSpeed(false) != oldRun {
		p.SendMoveSpeed()
	}
}

func clampStatUint32(base uint32, mod int) uint32 {
	v := int(base) + mod
	if v < 0 {
		return 0
	}
	return uint32(v)
}

func applyStatWithRate(base uint32, flatMod, ratePermille int) uint32 {
	v := int(base) + flatMod
	if ratePermille != 0 {
		v += (v * ratePermille) / 1000
	}
	if v < 0 {
		return 0
	}
	return uint32(v)
}

// playerParamSnapshot captura todos los parámetros efectivos visibles al cliente (0x1035 CHANGEPARAMCHANGE_CMD)
// combinando Base + Equip + Upgrades + ItemOptions + AbStates + FreeStat (Zone.exe @ 0x00503F8C..0x00504146).
type playerParamSnapshot struct {
	Str, Con, Dex, Int, Men  uint32
	MinWC, MaxWC, AC, TH, TB uint32
	MinMA, MaxMA, MR, MH, MB uint32
	MaxHP, MaxSP             uint32
	// Bonos de la Ventana de Estado Libre (0x12..0x1B en Zone.exe @ 0x00504029..0x00504146)
	FreePhysAtk, FreePhysDef uint32
	FreeMagAtk, FreeMagDef   uint32
	FreeAim, FreeEva         uint32
	FreeCrit, FreeBlock      uint32
	FreeMaxHP, FreeMaxSP     uint32
}

func snapshotPlayerParams(p *ZonePlayer) playerParamSnapshot {
	if p == nil {
		return playerParamSnapshot{}
	}
	return playerParamSnapshot{
		Str:         p.EffectiveStr(),
		Con:         p.EffectiveCon(),
		Dex:         p.EffectiveDex(),
		Int:         p.EffectiveInt(),
		Men:         p.EffectiveMen(),
		MinWC:       p.EffectiveMinWC(),
		MaxWC:       p.EffectiveMaxWC(),
		AC:          p.EffectiveAC(),
		TH:          p.EffectiveTH(),
		TB:          p.EffectiveTB(),
		MinMA:       p.EffectiveMinMA(),
		MaxMA:       p.EffectiveMaxMA(),
		MR:          p.EffectiveMR(),
		MH:          p.EffectiveMH(),
		MB:          p.EffectiveMB(),
		MaxHP:       p.EffectiveMaxHP(),
		MaxSP:       p.EffectiveMaxSP(),
		FreePhysAtk: uint32(p.FreeBonus.PhysicalAttack),
		FreePhysDef: uint32(p.FreeBonus.PhysicalDef),
		FreeMagAtk:  uint32(p.FreeBonus.MagicAttack),
		FreeMagDef:  uint32(p.FreeBonus.MagicDef),
		FreeAim:     uint32(p.FreeBonus.AimRate),
		FreeEva:     uint32(p.FreeBonus.EvasionRate),
		FreeCrit:    uint32(p.FreeBonus.CritRate),
		FreeBlock:   uint32(p.FreeBonus.BlockRate),
		FreeMaxHP:   uint32(p.FreeBonus.MaxHP),
		FreeMaxSP:   uint32(p.FreeBonus.MaxSP),
	}
}

// sendPlayerParamDiffs compara oldSnap contra los parámetros efectivos actuales del jugador
// y emite PROTO_NC_CHAR_CHANGEPARAMCHANGE_CMD (0x1035) únicamente con los campos modificados.
// Paridad oficial: Zone.exe ShinePlayer::smo_NotifyParameterChange @ 0x00503F8C (c_compare @ 0x004C96F0,
// incluyendo FreeStat 0x12..0x1B @ 0x00504029..0x00504146) y Fiesta.bin @ 0x00499810 -> sub_662de0.
func sendPlayerParamDiffs(p *ZonePlayer, oldSnap playerParamSnapshot) {
	if p == nil || p.Client == nil {
		return
	}
	newSnap := snapshotPlayerParams(p)
	type paramDelta struct {
		what uint8
		val  uint32
	}
	candidates := []struct {
		what uint8
		oldV uint32
		newV uint32
	}{
		{0x00, oldSnap.Str, newSnap.Str},                 // Strength
		{0x01, oldSnap.Con, newSnap.Con},                 // Constitute
		{0x02, oldSnap.Dex, newSnap.Dex},                 // Dexterity
		{0x03, oldSnap.Int, newSnap.Int},                 // Intelligence
		{0x05, oldSnap.Men, newSnap.Men},                 // MentalPower (0x04 = Wizdom)
		{0x06, oldSnap.MinWC, newSnap.MinWC},             // WClow
		{0x07, oldSnap.MaxWC, newSnap.MaxWC},             // WChigh
		{0x08, oldSnap.AC, newSnap.AC},                   // AC
		{0x09, oldSnap.TH, newSnap.TH},                   // TH
		{0x0A, oldSnap.TB, newSnap.TB},                   // TB
		{0x0B, oldSnap.MinMA, newSnap.MinMA},             // MAlow
		{0x0C, oldSnap.MaxMA, newSnap.MaxMA},             // MAhigh
		{0x0D, oldSnap.MR, newSnap.MR},                   // MR
		{0x0E, oldSnap.MH, newSnap.MH},                   // MH
		{0x0F, oldSnap.MB, newSnap.MB},                   // MB
		{0x10, oldSnap.MaxHP, newSnap.MaxHP},             // MaxHP
		{0x11, oldSnap.MaxSP, newSnap.MaxSP},             // MaxSP
		{0x12, oldSnap.FreePhysAtk, newSnap.FreePhysAtk}, // FreeStat Str -> PhysicalAttack
		{0x13, oldSnap.FreePhysDef, newSnap.FreePhysDef}, // FreeStat Con -> PhysicalDef
		{0x14, oldSnap.FreeMagAtk, newSnap.FreeMagAtk},   // FreeStat Int -> MagicAttack
		{0x15, oldSnap.FreeMagDef, newSnap.FreeMagDef},   // FreeStat Men -> MagicDef
		{0x16, oldSnap.FreeAim, newSnap.FreeAim},         // FreeStat Dex -> AimRate
		{0x17, oldSnap.FreeEva, newSnap.FreeEva},         // FreeStat Dex -> EvasionRate
		{0x18, oldSnap.FreeCrit, newSnap.FreeCrit},       // FreeStat Men -> CritRate
		{0x19, oldSnap.FreeBlock, newSnap.FreeBlock},     // FreeStat Con -> BlockRate
		{0x1A, oldSnap.FreeMaxHP, newSnap.FreeMaxHP},     // FreeStat Con -> MaxHP
		{0x1B, oldSnap.FreeMaxSP, newSnap.FreeMaxSP},     // FreeStat Men -> MaxSP
	}
	var diffs []paramDelta
	for _, c := range candidates {
		if c.oldV != c.newV {
			diffs = append(diffs, paramDelta{what: c.what, val: c.newV})
		}
	}
	if len(diffs) > 0 {
		pw := protocol.NewPacketWriter(protocol.PROTO_NC_CHAR_CHANGEPARAMCHANGE_CMD)
		pw.WriteByte(byte(len(diffs)))
		for _, d := range diffs {
			pw.WriteByte(d.what)
			pw.WriteUint32(d.val)
		}
		_ = p.Client.SendPacket(pw)
	}
}

// sendPlayerFreeStatParams envía los 10 bonos de la Ventana de Estado Libre (0x12..0x1B) vía 0x1035
// al entrar al mapa (Zone.exe @ 0x00504029..0x00504146; Fiesta.bin FreeStatView @ 0x00A8CD38).
func sendPlayerFreeStatParams(p *ZonePlayer) {
	if p == nil || p.Client == nil {
		return
	}
	entries := [10]struct {
		what uint8
		val  uint32
	}{
		{0x12, uint32(p.FreeBonus.PhysicalAttack)},
		{0x13, uint32(p.FreeBonus.PhysicalDef)},
		{0x14, uint32(p.FreeBonus.MagicAttack)},
		{0x15, uint32(p.FreeBonus.MagicDef)},
		{0x16, uint32(p.FreeBonus.AimRate)},
		{0x17, uint32(p.FreeBonus.EvasionRate)},
		{0x18, uint32(p.FreeBonus.CritRate)},
		{0x19, uint32(p.FreeBonus.BlockRate)},
		{0x1A, uint32(p.FreeBonus.MaxHP)},
		{0x1B, uint32(p.FreeBonus.MaxSP)},
	}
	pw := protocol.NewPacketWriter(protocol.PROTO_NC_CHAR_CHANGEPARAMCHANGE_CMD)
	pw.WriteByte(byte(len(entries)))
	for _, e := range entries {
		pw.WriteByte(e.what)
		pw.WriteUint32(e.val)
	}
	_ = p.Client.SendPacket(pw)
}

// syncPlayerAbStateParams recalcula los bonos de AbState y notifica al cliente vía PROTO_NC_CHAR_CHANGEPARAMCHANGE_CMD (0x1035)
// cualquier cambio en Str..Men, WC, AC, TH, TB, MA, MR, MH, MB, MaxHP o MaxSP.
func (h *Handler) syncPlayerAbStateParams(p *ZonePlayer) {
	if p == nil {
		return
	}
	oldSnap := snapshotPlayerParams(p)
	p.RecalculateAbStateStats()
	sendPlayerParamDiffs(p, oldSnap)
}

// ComputeAbStateBit genera el bitfield oficial de 99 bytes (792 bits) a partir de los estados activos.
func ComputeAbStateBit(states map[uint16]*ActiveAbState) [99]byte {
	var bitfield [99]byte
	for id := range states {
		if id >= 792 {
			continue
		}
		byteIdx := id / 8
		bit := id % 8
		bitfield[byteIdx] |= (1 << bit)
	}
	return bitfield
}

// AddAbState incorpora un estado anormal activo al jugador y recalcula flags.
func (p *ZonePlayer) AddAbState(st *ActiveAbState) {
	if st == nil {
		return
	}
	if p.ActiveStates == nil {
		p.ActiveStates = make(map[uint16]*ActiveAbState)
	}
	p.ActiveStates[st.ID] = st
}

// RemoveAbState elimina un estado anormal por su ID oficial.
func (p *ZonePlayer) RemoveAbState(id uint16) {
	if p.ActiveStates != nil {
		delete(p.ActiveStates, id)
	}
}

// GetAbState obtiene un estado anormal por su ID si está presente.
func (p *ZonePlayer) GetAbState(id uint16) *ActiveAbState {
	if p.ActiveStates == nil {
		return nil
	}
	return p.ActiveStates[id]
}

// GetAbStateBit devuelve el bitfield oficial de 99 bytes correspondiente a sus estados activos.
func (p *ZonePlayer) GetAbStateBit() [99]byte {
	return ComputeAbStateBit(p.ActiveStates)
}

// CanMove verifica si el jugador puede desplazarse (falso si está aturdido, inmovilizado, con Fear, Captivate o StopAni).
func (p *ZonePlayer) CanMove() bool {
	if p.State == 3 { // Dead
		return false
	}
	for _, st := range p.ActiveStates {
		if st != nil && (st.IsStun || st.IsRoot || st.IsFear || st.IsCaptivate || st.StopAni) {
			return false
		}
	}
	return true
}

// CanAttack verifica si el jugador puede ejecutar golpes físicos (falso si está aturdido, con Fear, Captivate o SAA_NOATTACK).
func (p *ZonePlayer) CanAttack() bool {
	if p.State == 3 {
		return false
	}
	for _, st := range p.ActiveStates {
		if st != nil && (st.IsStun || st.IsNoAttack || st.IsFear || st.IsCaptivate) {
			return false
		}
	}
	return true
}

// CanCast verifica si el jugador puede canalizar habilidades (falso si está aturdido, con Fear, Captivate o silenciado).
func (p *ZonePlayer) CanCast() bool {
	if p.State == 3 {
		return false
	}
	for _, st := range p.ActiveStates {
		if st != nil && (st.IsStun || st.IsSilence || st.IsOneUseSilence || st.IsFear || st.IsCaptivate) {
			return false
		}
	}
	return true
}

// IsSilenced verifica si el jugador tiene un estado de silencio activo (Zone.exe smo_SkillBlastOption == 2 -> 0x0FC7).
func (p *ZonePlayer) IsSilenced() bool {
	for _, st := range p.ActiveStates {
		if st != nil && (st.IsSilence || st.IsOneUseSilence) {
			return true
		}
	}
	return false
}

// IsStunned verifica si el jugador tiene un estado de aturdimiento activo.
func (p *ZonePlayer) IsStunned() bool {
	for _, st := range p.ActiveStates {
		if st != nil && st.IsStun {
			return true
		}
	}
	return false
}

// HasAbState verifica si el jugador tiene activo un AbState por su ID oficial.
func (p *ZonePlayer) HasAbState(id uint16) bool {
	return p.GetAbState(id) != nil
}

// broadcastPolymorph emite PROTO_NC_CHAR_POLYMORPH_CMD (0x10AF, 8B: player[2] + polymorph[2] + AbstateIndex[4])
// al mapa (incluyendo al propio jugador). Verificado en Fiesta.bin.asm 0x004B8B26: mobID=0xFFFF revierte al modelo normal.
func broadcastPolymorph(zMap *ZoneMap, playerHandle, mobID, abID uint16) {
	if zMap == nil {
		return
	}
	poly := protocol.NewPacketWriter(protocol.PROTO_NC_CHAR_POLYMORPH_CMD)
	poly.WriteUint16(playerHandle)
	poly.WriteUint16(mobID)
	poly.WriteUint32(uint32(abID))
	zMap.Broadcast(poly, 0)
}

// handleDepolymorphCmd implementa PROTO_NC_CHAR_DEPOLYMORPH_CMD (0x10B0).
func (h *Handler) handleDepolymorphCmd(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil {
		return
	}

	// Remueve estado de polimorfismo si existe
	var removedID uint16
	for id, st := range player.ActiveStates {
		if st.PolymorphID > 0 {
			removedID = id
			player.RemoveAbState(id)
			break
		}
	}

	// Notificar actualización de estado según Zone.exe (0x2429 ABSTATEINFORM_CMD 8B + 0x2428 ABSTATERESET_CMD 6B)
	if removedID != 0 {
		broadcastPolymorph(player.CurrentMap, player.MapObjectID, 0xFFFF, removedID)
		if player.Client != nil {
			inform := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_ABSTATEINFORM_CMD)
			inform.WriteUint32(uint32(removedID))
			inform.WriteUint32(0)
			_ = player.Client.SendPacket(inform)
		}
		if player.CurrentMap != nil {
			resetCmd := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_ABSTATERESET_CMD)
			resetCmd.WriteUint16(player.MapObjectID)
			resetCmd.WriteUint32(uint32(removedID))
			player.CurrentMap.Broadcast(resetCmd, 0)
		}
	}
}

// handleChargedBuffEraseReq implementa PROTO_NC_CHAR_CHARGEDBUFF_ERASE_REQ (0x112E).
// Struct oficial PDB: PROTO_NC_CHAR_CHARGEDBUFF_ERASE_REQ (4 bytes: unsigned int nChargedBuffKey).
func (h *Handler) handleChargedBuffEraseReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil || player.Char == nil {
		return
	}

	var key uint32
	if pkt.Reader.Remaining() >= 4 {
		v, err := pkt.Reader.ReadUint32()
		if err != nil {
			return
		}
		key = v
	} else if pkt.Reader.Remaining() >= 2 {
		v, err := pkt.Reader.ReadUint16()
		if err != nil {
			return
		}
		key = uint32(v)
	} else {
		return
	}

	// Validar contra ChargedDeletableBuff.shn si el buff pago puede cancelarse manualmente
	if player.ActiveChargedBuffs != nil {
		if cb, exists := player.ActiveChargedBuffs[key]; exists && cb != nil {
			if !h.isChargedBuffDeletable(uint16(cb.ID)) {
				ack := protocol.NewPacketWriter(protocol.PROTO_NC_CHAR_CHARGEDBUFF_ERASE_ACK)
				ack.WriteUint16(0)
				_ = client.SendPacket(ack)
				return
			}
		}
	}

	if h.charRepo != nil {
		_ = h.charRepo.DelChargedBuff(player.Char.ID, int(key))
	}
	if player.ActiveChargedBuffs != nil {
		delete(player.ActiveChargedBuffs, key)
	}
	h.recalcPlayerChargedBuffs(player)

	termPkt := protocol.NewPacketWriter(protocol.PROTO_NC_CHARGED_BUFFTERMINATE_CMD)
	termPkt.WriteUint32(key)
	_ = client.SendPacket(termPkt)

	ack := protocol.NewPacketWriter(protocol.PROTO_NC_CHAR_CHARGEDBUFF_ERASE_ACK)
	ack.WriteUint16(uint16(key))
	_ = client.SendPacket(ack)
}

// handleAbStateEraseReq implementa PROTO_NC_BAT_ABSTATE_ERASE_REQ (0x2454).
func (h *Handler) handleAbStateEraseReq(client *network.Client, pkt *protocol.Packet) {
	player, ok := h.getPlayer(client)
	if !ok || player == nil {
		return
	}

	stateIndex, err := pkt.Reader.ReadUint16()
	if err != nil {
		return
	}

	st := player.GetAbState(stateIndex)

	// Verificado en Zone.exe sp_NC_BAT_ABSTATE_ERASE_REQ (0x0042B900) / EraseGoodBuff (0x0042ACC0):
	// PROTO_NC_BAT_ABSTATE_ERASE_ACK (0x2455, 2B):
	//   - 0x1C70: borrado exitoso (buff válido dentro de rango < 792)
	//   - 0x1C71: el estado no está activo en el personaje
	//   - 0x1C72: ID fuera de bitfield (>= 0x318 / 792) o debuff no removible manualmente
	var errCode uint16
	removed := false
	switch {
	case stateIndex >= 792:
		errCode = 0x1C72
	case st == nil:
		errCode = 0x1C71
	case st.IsDebuff && !st.IsBuff:
		errCode = 0x1C72
	default:
		player.RemoveAbState(stateIndex)
		errCode = 0x1C70
		removed = true
	}

	ack := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_ABSTATE_ERASE_ACK)
	ack.WriteUint16(errCode)
	_ = client.SendPacket(ack)

	if removed {
		h.syncPlayerAbStateParams(player)
		inform := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_ABSTATEINFORM_CMD)
		inform.WriteUint32(uint32(stateIndex))
		inform.WriteUint32(0)
		_ = client.SendPacket(inform)

		if player.CurrentMap != nil {
			resetCmd := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_ABSTATERESET_CMD)
			resetCmd.WriteUint16(player.MapObjectID)
			resetCmd.WriteUint32(uint32(stateIndex))
			player.CurrentMap.Broadcast(resetCmd, 0)
		}
	}
}
