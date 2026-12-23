package zone

import (
	"time"

	"github.com/iFeddy/XelionCore/pkg/network"
	"github.com/iFeddy/XelionCore/pkg/protocol"
)

// Constantes oficiales de enum SubAbstateAction (0..120) extraídas directamente de re/pdo/Zone.pdb (TPI LF_ENUMERATE).
const (
	SAA_NONE                = 0
	SAA_STRRATE             = 1
	SAA_STRPLUS             = 2
	SAA_WCPLUS              = 3
	SAA_WCRATE              = 4
	SAA_ACPLUS              = 5
	SAA_ACRATE              = 6
	SAA_DEXPLUS             = 7
	SAA_TBPLUS              = 8
	SAA_TBRATE              = 9
	SAA_THPLUS              = 10
	SAA_THRATE              = 11
	SAA_INTPLUS             = 12
	SAA_MAPLUS              = 13
	SAA_MENTALPLUS          = 14
	SAA_MRPLUS              = 15
	SAA_MRRATE              = 16
	SAA_SHIELDAMOUNT        = 17
	SAA_SHIELDACRATE        = 18
	SAA_NOMOVE              = 19
	SAA_SPEEDRATE           = 20
	SAA_ATTACKSPEEDRATE     = 21
	SAA_MAXHPRATE           = 22
	SAA_MAXSPRATE           = 23
	SAA_DEADHPSPRECOVRATE   = 24
	SAA_NOATTACK            = 25
	SAA_TICK                = 26
	SAA_DOTDAMAGE           = 27
	SAA_CONHEAL             = 28
	SAA_CASTINGTIMEPLUS     = 29
	SAA_HEALAMOUNT          = 30
	SAA_POISONRESISTRATE    = 31
	SAA_DISEASERESISTRATE   = 32
	SAA_CURSERESISTRATE     = 33
	SAA_CRITICALRATE        = 34
	SAA_MAXHPPLUS           = 35
	SAA_MAXSPPLUS           = 36
	SAA_INTRATE             = 37
	SAA_FEAR                = 38
	SAA_ALLSTATEPLUS        = 39
	SAA_REVIVEHEALRATE      = 40
	SAA_COUNT               = 41
	SAA_SILIENCE            = 42
	SAA_DEADLYBLESSING      = 43
	SAA_DAMAGERATE          = 44
	SAA_MARATE              = 46
	SAA_HEALRATE            = 47
	SAA_KNOCKBACK           = 49
	SAA_TOTALDAMAGERATE     = 50
	SAA_POLYMORPH           = 59
	SAA_REFLECTDAMAGE       = 61
	SAA_HIDEENEMY           = 65
	SAA_EVASIONAMOUNT       = 71
	SAA_USESPRATE           = 72
	SAA_ACMINUS             = 73
	SAA_ACDOWNRATE          = 74
	SAA_ATKSPEEDDOWNRATE    = 78
	SAA_CRITICALDOWNRATE    = 80
	SAA_DEXMINUS            = 81
	SAA_HEALAMOUNTMINUS     = 82
	SAA_MAMINUS             = 83
	SAA_MADOWNRATE          = 84
	SAA_MAXHPDOWNRATE       = 85
	SAA_MRMINUS             = 86
	SAA_MRDOWNRATE          = 87
	SAA_SPEEDDOWNRATE       = 88
	SAA_STRMINUS            = 89
	SAA_TBMINUS             = 90
	SAA_TBDOWNRATE          = 91
	SAA_THMINUS             = 92
	SAA_THDOWNRATE          = 93
	SAA_WCMINUS             = 94
	SAA_WCDOWNRATE          = 95
	SAA_CORRUPTIONDEBUFF    = 98
	SAA_MENDOWNRATE         = 99
	SAA_USESPDOWN           = 100
	SAA_CRIUPRATE           = 101
	SAA_MRSHIELDRATE        = 102
	SAA_ACSHIELDRATE        = 103
	SAA_EXPRATE             = 107
	SAA_SHIELDRATE          = 112
	SAA_MAGICSAFEGUARD      = 113
	SAA_MINHP               = 114
	SAA_DMGDOWNRATE         = 115
	SAA_LIGHTARMOR          = 116
	SAA_ALLSTATPLUS         = 119
	SAA_IGNOREHITS          = 122 // Nuevo en 9.7.7 (SubStaSpellProtect): ignora N golpes entrantes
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
	ResistPoison  int
	ResistDisease int
	ResistCurse   int
	AtkMod        int
	DefMod        int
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
	CritRate      int
	DamageRate    int
	DmgDownRate   int
	ReflectRate   int
	HealRate      int
	CastTimeModMs int
	MinHPFloor    int
	PolymorphID   uint16
}

// applySubAbStateActions traduce los 4 pares ActionIndex/ActionArg oficiales de SubAbstate.shn
// usando el enum oficial SubAbstateAction (SAA_*, 0..120) extraído de re/pdo/Zone.pdb.
func applySubAbStateActions(st *ActiveAbState, actions [4]SubAbStateAction, targetMaxHP int) {
	if st == nil {
		return
	}
	hasNoMove := false
	hasNoAttack := false
	for _, a := range actions {
		switch a.Index {
		case SAA_NONE:
			continue
		case SAA_STRRATE:
			st.WCRate += a.Arg
		case SAA_STRPLUS:
			st.WCMod += a.Arg
		case SAA_WCPLUS:
			st.WCMod += a.Arg
		case SAA_WCRATE:
			st.WCRate += a.Arg
		case SAA_ACPLUS:
			st.ACMod += a.Arg
		case SAA_ACRATE, SAA_SHIELDACRATE, SAA_ACSHIELDRATE:
			st.ACRate += a.Arg
		case SAA_DEXPLUS:
			st.TBMod += a.Arg
			st.THMod += a.Arg
		case SAA_TBPLUS, SAA_EVASIONAMOUNT:
			st.TBMod += a.Arg
		case SAA_TBRATE:
			st.TBRate += a.Arg
		case SAA_THPLUS:
			st.THMod += a.Arg
		case SAA_THRATE:
			st.THRate += a.Arg
		case SAA_INTPLUS:
			st.MAMod += a.Arg
		case SAA_MAPLUS:
			st.MAMod += a.Arg
		case SAA_MENTALPLUS:
			st.MRMod += a.Arg
		case SAA_MRPLUS:
			st.MRMod += a.Arg
		case SAA_MRRATE, SAA_MRSHIELDRATE:
			st.MRRate += a.Arg
		case SAA_SHIELDAMOUNT, SAA_MAGICSAFEGUARD:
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
		case SAA_ATTACKSPEEDRATE, SAA_ATKSPEEDDOWNRATE:
			st.AtkSpeedRate += a.Arg
		case SAA_SPEEDDOWNRATE:
			st.SpeedDownRate += a.Arg
		case SAA_POISONRESISTRATE:
			st.ResistPoison += a.Arg
		case SAA_DISEASERESISTRATE:
			st.ResistDisease += a.Arg
		case SAA_CURSERESISTRATE:
			st.ResistCurse += a.Arg
		case SAA_KNOCKBACK:
			st.IsStun = true
			st.IsRoot = true
		case SAA_POLYMORPH:
			if a.Arg > 0 {
				st.PolymorphID = uint16(a.Arg)
			}
		case SAA_CORRUPTIONDEBUFF:
			st.ACRate -= a.Arg
			st.MRRate -= a.Arg
		case SAA_EXPRATE:
			st.ExpRate += a.Arg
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
		case SAA_CONHEAL, SAA_HEALAMOUNT:
			if a.Arg > 0 {
				st.DotDamage -= a.Arg
				if st.DotInterval == 0 {
					st.DotInterval = 2 * time.Second
				}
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
			st.MARate += a.Arg
		case SAA_FEAR:
			st.IsStun = true
		case SAA_ALLSTATEPLUS, SAA_ALLSTATPLUS:
			st.WCMod += a.Arg
			st.ACMod += a.Arg
			st.MAMod += a.Arg
			st.MRMod += a.Arg
			st.THMod += a.Arg
			st.TBMod += a.Arg
		case SAA_SILIENCE:
			st.IsSilence = true
		case SAA_DAMAGERATE, SAA_TOTALDAMAGERATE:
			st.DamageRate += a.Arg
		case SAA_MARATE:
			st.MARate += a.Arg
		case SAA_HEALRATE:
			st.HealRate += a.Arg
		case SAA_REFLECTDAMAGE:
			st.ReflectRate += a.Arg
		case SAA_HIDEENEMY:
			st.IsHide = true
		case SAA_ACMINUS:
			st.ACMod -= a.Arg
		case SAA_ACDOWNRATE:
			st.ACRate -= a.Arg
		case SAA_CRITICALDOWNRATE:
			st.CritRate -= a.Arg
		case SAA_DEXMINUS:
			st.TBMod -= a.Arg
			st.THMod -= a.Arg
		case SAA_MAMINUS:
			st.MAMod -= a.Arg
		case SAA_MADOWNRATE:
			st.MARate -= a.Arg
		case SAA_MAXHPDOWNRATE:
			st.MaxHPRate -= a.Arg
		case SAA_MRMINUS:
			st.MRMod -= a.Arg
		case SAA_MRDOWNRATE, SAA_MENDOWNRATE:
			st.MRRate -= a.Arg
		case SAA_STRMINUS:
			st.WCMod -= a.Arg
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
		case SAA_MINHP:
			if a.Arg > st.MinHPFloor {
				st.MinHPFloor = a.Arg
			}
		case SAA_DMGDOWNRATE, SAA_LIGHTARMOR:
			st.DmgDownRate += a.Arg
		}
	}
	if hasNoMove && hasNoAttack {
		st.IsStun = true
	}
}

// AbsorbDamageWithShield absorbe daño entrante usando escudos activos:
// primero escudos por cargas (ActionIndex=122: SpellProtect), luego escudos de HP (17/112/113: Invincible, MagicSafeGuard).
// Si un escudo se agota, remueve el AbState y notifica 0x2429(0) + 0x2428. Retorna el daño restante (>= 0).
func (p *ZonePlayer) AbsorbDamageWithShield(zMap *ZoneMap, dmg int) int {
	if p == nil || dmg <= 0 || len(p.ActiveStates) == 0 {
		return dmg
	}
	var broken []uint16
	// 1. Escudos por cargas (ActionIndex=122: ignora N golpes)
	for id, st := range p.ActiveStates {
		if st == nil || st.ShieldHits <= 0 {
			continue
		}
		st.ShieldHits--
		dmg = 0
		if st.ShieldHits == 0 {
			broken = append(broken, id)
		}
		break
	}
	// 2. Escudos de HP (ActionIndex=17/112/113)
	if dmg > 0 {
		for id, st := range p.ActiveStates {
			if st == nil || st.ShieldHP <= 0 {
				continue
			}
			if st.ShieldHP >= dmg {
				st.ShieldHP -= dmg
				dmg = 0
				if st.ShieldHP == 0 {
					broken = append(broken, id)
				}
				break
			}
			dmg -= st.ShieldHP
			st.ShieldHP = 0
			broken = append(broken, id)
		}
	}
	for _, id := range broken {
		p.RemoveAbState(id)
		if p.Client != nil {
			inform := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_ABSTATEINFORM_CMD)
			inform.WriteUint32(uint32(id))
			inform.WriteUint32(0)
			_ = p.Client.SendPacket(inform)
		}
		if zMap != nil {
			resetCmd := protocol.NewPacketWriter(protocol.PROTO_NC_BAT_ABSTATERESET_CMD)
			resetCmd.WriteUint16(p.MapObjectID)
			resetCmd.WriteUint32(uint32(id))
			zMap.Broadcast(resetCmd, 0)
		}
	}
	return dmg
}

// RecalculateAbStateStats recalcula los bonos planos y porcentuales (permille) de todos los AbStates activos del jugador.
func (p *ZonePlayer) RecalculateAbStateStats() {
	if p == nil {
		return
	}
	var wc, wcR, ac, acR, ma, maR, mr, mrR, th, thR, tb, tbR, mh, mhR, mb, mbR, maxHP, maxHPR, maxSP, maxSPR int
	var critR, dmgR, dmgDownR, reflR, healR, castMod, minHP int
	var spdR, atkSpdR, expR, resPsn, resDss, resCur int
	var polyID uint16
	for _, st := range p.ActiveStates {
		if st == nil {
			continue
		}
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
		dmgDownR += st.DmgDownRate
		reflR += st.ReflectRate
		healR += st.HealRate
		castMod += st.CastTimeModMs
		spdR += st.SpeedRate - st.SpeedDownRate
		atkSpdR += st.AtkSpeedRate
		expR += st.ExpRate
		resPsn += st.ResistPoison
		resDss += st.ResistDisease
		resCur += st.ResistCurse
		if st.PolymorphID != 0 {
			polyID = st.PolymorphID
		}
		if st.MinHPFloor > minHP {
			minHP = st.MinHPFloor
		}
	}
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
	p.AbReflectRate = reflR
	p.AbHealRate = healR
	p.AbCastTimeMod = castMod
	p.AbMinHPFloor = minHP
	oldWalk := p.GetMoveSpeed(true)
	oldRun := p.GetMoveSpeed(false)
	p.AbSpeedRate = spdR
	p.AbAtkSpeedRate = atkSpdR
	p.AbExpRate = expR
	p.AbResistPoison = resPsn
	p.AbResistDisease = resDss
	p.AbResistCurse = resCur
	p.AbPolymorphID = polyID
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

// CanMove verifica si el jugador puede desplazarse (falso si está aturdido o inmovilizado).
func (p *ZonePlayer) CanMove() bool {
	if p.State == 3 { // Dead
		return false
	}
	for _, st := range p.ActiveStates {
		if st.IsStun || st.IsRoot {
			return false
		}
	}
	return true
}

// CanAttack verifica si el jugador puede ejecutar golpes físicos (falso si está aturdido).
func (p *ZonePlayer) CanAttack() bool {
	if p.State == 3 {
		return false
	}
	for _, st := range p.ActiveStates {
		if st.IsStun {
			return false
		}
	}
	return true
}

// CanCast verifica si el jugador puede canalizar habilidades (falso si está aturdido o silenciado).
func (p *ZonePlayer) CanCast() bool {
	if p.State == 3 {
		return false
	}
	for _, st := range p.ActiveStates {
		if st.IsStun || st.IsSilence {
			return false
		}
	}
	return true
}

// IsSilenced verifica si el jugador tiene un estado de silencio activo (Zone.exe smo_SkillBlastOption == 2 -> 0x0FC7).
func (p *ZonePlayer) IsSilenced() bool {
	for _, st := range p.ActiveStates {
		if st != nil && st.IsSilence {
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
