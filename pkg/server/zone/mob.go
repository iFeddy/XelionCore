package zone

import (
	"fmt"
	"log"
	"math"
	"math/rand"
	"strings"
	"time"

	"github.com/iFeddy/XelionCore/pkg/data/blockinfo"
	"github.com/iFeddy/XelionCore/pkg/data/mobregen"
	"github.com/iFeddy/XelionCore/pkg/data/mobroam"
	"github.com/iFeddy/XelionCore/pkg/protocol"
)

// MobWeaponEntry representa una fila oficial completa de MobWeapon.shn (sizeof=152 en Zone.pdb).
type MobWeaponEntry struct {
	ID              uint32
	InxName         string
	Skill           string
	AtkSpd          uint16
	BlastRate       uint16
	AtkDly          uint16
	SwingTime       uint16
	HitTime         uint16
	AtkType         int
	MinWC           uint32
	MaxWC           uint32
	TH              uint16
	MinMA           uint32
	MaxMA           uint32
	MH              uint16
	Range           uint16
	MopAttackTarget int
	HitType         int
	StaName         string
	StaStrength     uint16
	StaRate         uint16
	AggroInitialize uint16
}

// MobKillAbleEntry representa una fila oficial de MobKillAble.shn (sizeof=7 en Zone.pdb).
type MobKillAbleEntry struct {
	MobKillInx int
	Cheat      bool
	Mob        bool
	User       bool
}

// MobResistEntry representa una fila oficial de MobResist.shn (sizeof=52 en Zone.pdb).
type MobResistEntry struct {
	InxName      string
	ResDot       uint16
	ResStun      uint16
	ResMoveSpeed uint16
	ResFear      uint16
	ResBinding   uint16
	ResReverse   uint16
	ResMesmerize uint16
	ResSeverBone uint16
	ResKnockBack uint16
	ResTBMinus   uint16
}

// MobAbStateDropEntry representa una fila oficial de MobAbStateDropSetting.shn (sizeof=71 en Zone.pdb).
type MobAbStateDropEntry struct {
	MobInx     string
	ABStateInx string
	DropType   int // 0 = Count de AbStates activos, 1 = Strength/Stack
	MaxCount   uint8
}

// MobRegenAniEntry representa una fila oficial de MobRegenAni.shn (sizeof=67 en Zone.pdb).
type MobRegenAniEntry struct {
	MobIDX          string
	RegenTimeMs     uint16
	GroupAbStateIDX string
	IsAggro         bool
}

// MobTemplate unifica la definición oficial de un monstruo desde MobInfo.shn,
// MobInfoServer.shn, MobSpecies.shn y MobWeapon.shn.
type MobTemplate struct {
	ID                uint16
	InxName           string
	Name              string
	Level             uint8
	MaxHP             int
	MaxSP             int
	WalkSpeed         uint16
	RunSpeed          uint16
	IsNPC             bool
	Size              int
	WeaponType        int
	ArmorType         int
	GradeType         int
	MobType           int
	IsPlayerSide      bool
	AbsoluteSize      int
	Visible           bool
	AC                uint32
	TB                uint32
	MR                uint32
	MB                uint32
	EnemyDetectType   int
	MobKillInx        int
	MonEXP            uint32
	EXPRange          int
	DetectRange       int
	FollowRange       int
	ResetInterval     uint8
	CutInterval       uint16
	CutNonAT          uint32
	PeaceHPRecovDly   int
	PeaceHPRecov      int
	AtkHPRcvDly       uint16
	AtkHPRcv          uint16
	Str               uint16
	Dex               uint16
	Con               uint16
	Int               uint16
	Men               uint16
	MobRaceType       int
	Rank              uint8
	FamilyArea        int
	FamilyRescueArea  int
	FamilyRescueCnt   int
	BloodingResi      uint16
	StunResi          uint16
	MoveSpeedResi     uint16
	FearResi          uint16
	ResIndex          string
	KQKillPoint       uint16
	ReturnToRegen     bool
	IsRoaming         bool
	RoamingNumber     uint8
	RoamDistance      int
	RoamRestTimeMs    int
	BroadAtDead       bool
	TurnSpeed         uint16
	WalkChase         uint16
	AllCanLoot        bool
	DmgByHealMin      uint16
	DmgByHealMax      uint16
	RegenIntervalSec  int
	// Arma básica (MobWeapon.shn) + lista completa de armas/skills
	MinWC             uint32
	MaxWC             uint32
	TH                uint32
	MinMA             uint32
	MaxMA             uint32
	MH                uint32
	AttackRange       int
	AttackDelayMs     int
	AttackSpeed       uint16
	SwingTimeMs       int
	HitTimeMs         int
	StaName           string
	StaStrength       int
	StaRate           int
	Weapons           []MobWeaponEntry
	SpeciesID         uint16
	SpeciesMembers    []string // MobSpecies.shn (FamilyMobManagement)
	SpeciesParent     string
	Resist            *MobResistEntry   // MobResist.shn via ResIndex
	LifeTimeSec       uint16            // MobLifeTime.shn (segundos)
	RegenAni          *MobRegenAniEntry // MobRegenAni.shn
	IsKillable        bool
	IsKillableByMob   bool
	IsKillableByCheat bool
}

// MobSkillDef almacena los atributos de una skill activa usable por monstruos desde ActiveSkill.shn + ActiveSkillInfoServer.shn.
type MobSkillDef struct {
	ID          uint16
	InxName     string
	DemandSP    uint16
	MinWC       uint32
	MaxWC       uint32
	MinMA       uint32
	MaxMA       uint32
	Range       int
	Area        int
	DelayMs     int
	PyHitRate   int
	MaHitRate   int
	StaName     string
	StaStrength int
	StaSucRate  int
}

// MobAutoActionEntry representa una regla automática de MobAutoAction.shn.
type MobAutoActionEntry struct {
	MobInx     string
	Attack     int
	Target     int
	ActionType int
	StateInx   string
	Strength   int
	EffectRate int
	Range      int
}

// MobConditionEntry representa condiciones de MobConditionServer.shn.
type MobConditionEntry struct {
	MobInx     string
	AniLv      uint8
	MCType     int
	MCValueMin int
	MCValueMax int
}

// MobCatalog indexa en memoria todas las tablas .shn de monstruos y habilidades de ataque.
type MobCatalog struct {
	ByID                map[uint16]*MobTemplate
	ByInx               map[string]*MobTemplate
	KillAnnounce        map[uint16]uint32 // MobID -> TextIndex
	KillLog             map[uint16]bool   // MobKillLog.shn whitelist de MobID
	AutoActions         map[string][]MobAutoActionEntry
	Conditions          map[string][]MobConditionEntry
	Resists             map[string]*MobResistEntry     // MobResist.shn InxName(lower) -> entry
	AbStateDropSettings map[string][]MobAbStateDropEntry // MobAbStateDropSetting.shn MobInx(lower) -> entries
	LifeTimes           map[string]uint16              // MobLifeTime.shn MobIndex(lower) -> segundos
	RegenAnis           map[string]*MobRegenAniEntry   // MobRegenAni.shn MobIDX(lower) -> entry
	SkillsByInx         map[string]*MobSkillDef
	SkillsByID          map[uint16]*MobSkillDef
}

// BuildMobCatalog construye el índice completo de monstruos a partir de DataStore.
func BuildMobCatalog(ds *DataStore) *MobCatalog {
	cat := &MobCatalog{
		ByID:                make(map[uint16]*MobTemplate),
		ByInx:               make(map[string]*MobTemplate),
		KillAnnounce:        make(map[uint16]uint32),
		KillLog:             make(map[uint16]bool),
		AutoActions:         make(map[string][]MobAutoActionEntry),
		Conditions:          make(map[string][]MobConditionEntry),
		Resists:             make(map[string]*MobResistEntry),
		AbStateDropSettings: make(map[string][]MobAbStateDropEntry),
		LifeTimes:           make(map[string]uint16),
		RegenAnis:           make(map[string]*MobRegenAniEntry),
		SkillsByInx:         make(map[string]*MobSkillDef),
		SkillsByID:          make(map[uint16]*MobSkillDef),
	}
	if ds == nil {
		return cat
	}

	// 1. MobInfo.shn
	mobInfo := ds.MobInfoSHN
	if mobInfo == nil {
		mobInfo = ds.GetSHN("MobInfo")
	}
	if mobInfo != nil {
		for _, row := range mobInfo.Rows {
			id := row.GetUint16("ID")
			inx := strings.TrimSpace(row.GetString("InxName"))
			if inx == "" {
				continue
			}
			t := &MobTemplate{
				ID:                id,
				InxName:           inx,
				Name:              strings.TrimSpace(row.GetString("Name")),
				Level:             uint8(row.GetInt("Level")),
				MaxHP:             row.GetInt("MaxHP"),
				WalkSpeed:         uint16(row.GetInt("WalkSpeed")),
				RunSpeed:          uint16(row.GetInt("RunSpeed")),
				IsNPC:             row.GetByte("IsNPC") != 0,
				Size:              row.GetInt("Size"),
				WeaponType:        row.GetInt("WeaponType"),
				ArmorType:         row.GetInt("ArmorType"),
				GradeType:         row.GetInt("GradeType"),
				MobType:           row.GetInt("Type"),
				IsPlayerSide:      row.GetByte("IsPlayerSide") != 0,
				AbsoluteSize:      row.GetInt("AbsoluteSize"),
				MaxSP:             100,
				AttackRange:       120,
				AttackDelayMs:     1300,
				DetectRange:       264,
				FollowRange:       1500,
				EXPRange:          1500,
				RegenIntervalSec:  25,
				ReturnToRegen:     true,
				Visible:           true,
				IsKillable:        true,
				IsKillableByMob:   true,
				IsKillableByCheat: true,
			}
			cat.ByID[id] = t
			cat.ByInx[strings.ToLower(inx)] = t
		}
	}

	// 2. MobKillAble.shn (3 flags oficiales: Cheat, Mob, User)
	killAbleMap := make(map[int]MobKillAbleEntry)
	if f := ds.GetSHN("MobKillAble"); f != nil {
		for _, row := range f.Rows {
			killInx := row.GetInt("MobKillInx")
			killAbleMap[killInx] = MobKillAbleEntry{
				MobKillInx: killInx,
				Cheat:      row.GetByte("Cheat") != 0,
				Mob:        row.GetByte("Mob") != 0,
				User:       row.GetByte("User") != 0,
			}
		}
	}

	// 3. MobInfoServer.shn
	if f := ds.GetSHN("MobInfoServer"); f != nil {
		for _, row := range f.Rows {
			id := uint16(row.GetInt("ID"))
			inx := strings.ToLower(strings.TrimSpace(row.GetString("InxName")))
			t := cat.ByInx[inx]
			if t == nil {
				t = cat.ByID[id]
			}
			if t == nil {
				continue
			}
			t.Visible = row.GetByte("Visible") != 0
			t.AC = uint32(row.GetUint16("AC"))
			t.TB = uint32(row.GetUint16("TB"))
			t.MR = uint32(row.GetUint16("MR"))
			t.MB = uint32(row.GetUint16("MB"))
			t.EnemyDetectType = row.GetInt("EnemyDetectType")
			t.MobKillInx = row.GetInt("MobKillInx")
			if ka, ok := killAbleMap[t.MobKillInx]; ok {
				t.IsKillable = ka.User
				t.IsKillableByMob = ka.Mob
				t.IsKillableByCheat = ka.Cheat
			}
			t.MonEXP = uint32(row.GetInt("MonEXP"))
			if r := int(row.GetUint16("EXPRange")); r > 0 {
				t.EXPRange = r
			}
			if d := int(row.GetUint16("DetectCha")); d > 0 {
				t.DetectRange = d
			}
			t.ResetInterval = row.GetByte("ResetInterval")
			t.CutInterval = row.GetUint16("CutInterval")
			t.CutNonAT = row.GetUint32("CutNonAT")
			if fCha := row.GetInt("FollowCha"); fCha > 0 {
				t.FollowRange = fCha
			}
			t.PeaceHPRecovDly = int(row.GetUint16("PceHPRcvDly"))
			t.PeaceHPRecov = int(row.GetUint16("PceHPRcv"))
			t.AtkHPRcvDly = row.GetUint16("AtkHPRcvDly")
			t.AtkHPRcv = row.GetUint16("AtkHPRcv")
			t.Str = row.GetUint16("Str")
			t.Dex = row.GetUint16("Dex")
			t.Con = row.GetUint16("Con")
			t.Int = row.GetUint16("Int")
			t.Men = row.GetUint16("Men")
			t.MobRaceType = row.GetInt("MobRaceType")
			t.Rank = row.GetByte("Rank")
			t.FamilyArea = row.GetInt("FamilyArea")
			t.FamilyRescueArea = row.GetInt("FamilyRescArea")
			t.FamilyRescueCnt = int(row.GetByte("FamilyRescCount"))
			t.BloodingResi = row.GetUint16("BloodingResi")
			t.StunResi = row.GetUint16("StunResi")
			t.MoveSpeedResi = row.GetUint16("MoveSpeedResi")
			t.FearResi = row.GetUint16("FearResi")
			t.ResIndex = strings.TrimSpace(row.GetString("ResIndex"))
			t.KQKillPoint = row.GetUint16("KQKillPoint")
			t.ReturnToRegen = row.GetByte("Return2Regen") != 0
			t.IsRoaming = row.GetByte("IsRoaming") != 0
			t.RoamingNumber = row.GetByte("RoamingNumber")
			t.RoamDistance = int(row.GetUint16("RoamingDistance"))
			t.RoamRestTimeMs = int(row.GetUint16("RoamingRestTime"))
			if sp := int(row.GetUint16("MaxSP")); sp > 0 {
				t.MaxSP = sp
			}
			t.BroadAtDead = row.GetByte("BroadAtDead") != 0
			t.TurnSpeed = row.GetUint16("TurnSpeed")
			t.WalkChase = row.GetUint16("WalkChase")
			t.AllCanLoot = row.GetByte("AllCanLoot") != 0
			t.DmgByHealMin = row.GetUint16("DmgByHealMin")
			t.DmgByHealMax = row.GetUint16("DmgByHealMax")
			if ri := int(row.GetUint16("RegenInterval")); ri > 0 {
				t.RegenIntervalSec = ri
			}
		}
	}

	// 4. MobWeapon.shn (todas las armas y skills por mob InxName, paridad MobDataBoxIndex.weapon[])
	if f := ds.GetSHN("MobWeapon"); f != nil {
		for _, row := range f.Rows {
			inx := strings.ToLower(strings.TrimSpace(row.GetString("InxName")))
			t := cat.ByInx[inx]
			if t == nil {
				continue
			}
			skill := strings.TrimSpace(row.GetString("Skill"))
			if skill == "-" {
				skill = ""
			}
			sta := strings.TrimSpace(row.GetString("StaName"))
			if sta == "-" {
				sta = ""
			}
			we := MobWeaponEntry{
				ID:              row.GetUint32("ID"),
				InxName:         strings.TrimSpace(row.GetString("InxName")),
				Skill:           skill,
				AtkSpd:          row.GetUint16("AtkSpd"),
				BlastRate:       row.GetUint16("BlastRate"),
				AtkDly:          row.GetUint16("AtkDly"),
				SwingTime:       row.GetUint16("SwingTime"),
				HitTime:         row.GetUint16("HitTime"),
				AtkType:         row.GetInt("AtkType"),
				MinWC:           row.GetUint32("MinWC"),
				MaxWC:           row.GetUint32("MaxWC"),
				TH:              row.GetUint16("TH"),
				MinMA:           row.GetUint32("MinMA"),
				MaxMA:           row.GetUint32("MaxMA"),
				MH:              row.GetUint16("MH"),
				Range:           row.GetUint16("Range"),
				MopAttackTarget: row.GetInt("MopAttackTarget"),
				HitType:         row.GetInt("HitType"),
				StaName:         sta,
				StaStrength:     row.GetUint16("StaStrength"),
				StaRate:         row.GetUint16("StaRate"),
				AggroInitialize: row.GetUint16("AggroInitialize"),
			}
			t.Weapons = append(t.Weapons, we)

			// Mantener campos del arma básica primaria para compatibilidad directa
			if skill != "" {
				continue
			}
			if we.MinWC > 0 || we.MaxWC > 0 || (t.MinWC == 0 && t.MaxWC == 0) {
				t.MinWC = we.MinWC
				t.MaxWC = we.MaxWC
				t.TH = uint32(we.TH)
				t.MinMA = we.MinMA
				t.MaxMA = we.MaxMA
				t.MH = uint32(we.MH)
				t.AttackSpeed = we.AtkSpd
				t.SwingTimeMs = int(we.SwingTime)
				t.HitTimeMs = int(we.HitTime)
				if atkDly := int(we.AtkDly); atkDly > 0 {
					t.AttackDelayMs = atkDly
				}
				if rng := int(we.Range); rng > 0 {
					t.AttackRange = rng
				}
				if sta != "" {
					t.StaName = sta
					t.StaStrength = int(we.StaStrength)
					t.StaRate = int(we.StaRate)
				}
			}
		}
	}

	// 5. MobKillAnnounce.shn
	if f := ds.GetSHN("MobKillAnnounce"); f != nil {
		for _, row := range f.Rows {
			mobID := uint16(row.GetInt("MobID"))
			textIdx := uint32(row.GetInt("TextIndex"))
			cat.KillAnnounce[mobID] = textIdx
		}
	}

	// 6. MobAutoAction.shn
	if f := ds.GetSHN("MobAutoAction"); f != nil {
		for _, row := range f.Rows {
			inx := strings.ToLower(strings.TrimSpace(row.GetString("MobInx")))
			if inx == "" {
				continue
			}
			cat.AutoActions[inx] = append(cat.AutoActions[inx], MobAutoActionEntry{
				MobInx:     inx,
				Attack:     row.GetInt("Attack"),
				Target:     row.GetInt("Target"),
				ActionType: row.GetInt("ActionType"),
				StateInx:   strings.TrimSpace(row.GetString("StateInx")),
				Strength:   int(row.GetByte("Strength")),
				EffectRate: int(row.GetUint16("EffectRate")),
				Range:      int(row.GetUint16("Range")),
			})
		}
	}

	// 7. MobConditionServer.shn
	if f := ds.GetSHN("MobConditionServer"); f != nil {
		for _, row := range f.Rows {
			inx := strings.ToLower(strings.TrimSpace(row.GetString("MobInx")))
			if inx == "" {
				continue
			}
			cat.Conditions[inx] = append(cat.Conditions[inx], MobConditionEntry{
				MobInx:     inx,
				AniLv:      row.GetByte("AniLv"),
				MCType:     row.GetInt("MC_Type"),
				MCValueMin: row.GetInt("MC_ValueMin"),
				MCValueMax: row.GetInt("MC_ValueMax"),
			})
		}
	}

	// 7b. MobSpecies.shn (Zone.exe MobDataBoxIndex.species -> FamilyMobManagement)
	if f := ds.GetSHN("MobSpecies"); f != nil {
		for _, row := range f.Rows {
			speciesID := row.GetUint16("ID")
			mobName := strings.TrimSpace(row.GetStringAt(1))
			if mobName == "" || mobName == "-" {
				continue
			}
			t := cat.ByInx[strings.ToLower(mobName)]
			if t == nil {
				continue
			}
			t.SpeciesID = speciesID
			var members []string
			for c := 2; c < row.ColumnCount(); c++ {
				mName := strings.TrimSpace(row.GetStringAt(c))
				if mName != "" && mName != "-" {
					members = append(members, strings.ToLower(mName))
				}
			}
			t.SpeciesMembers = members
			if len(members) > 0 {
				t.SpeciesParent = members[0]
			}
		}
	}

	// 7c. MobResist.shn (Zone.exe MobResistTable @ 0x00644E80 -> MobInfoServer.ResIndex)
	if f := ds.GetSHN("MobResist"); f != nil {
		for _, row := range f.Rows {
			inx := strings.TrimSpace(row.GetString("InxName"))
			if inx == "" || inx == "-" {
				continue
			}
			entry := &MobResistEntry{
				InxName:      inx,
				ResDot:       row.GetUint16("ResDot"),
				ResStun:      row.GetUint16("ResStun"),
				ResMoveSpeed: row.GetUint16("ResMoveSpeed"),
				ResFear:      row.GetUint16("ResFear"),
				ResBinding:   row.GetUint16("ResBinding"),
				ResReverse:   row.GetUint16("ResReverse"),
				ResMesmerize: row.GetUint16("ResMesmerize"),
				ResSeverBone: row.GetUint16("ResSeverBone"),
				ResKnockBack: row.GetUint16("ResKnockBack"),
				ResTBMinus:   row.GetUint16("ResTBMinus"),
			}
			cat.Resists[strings.ToLower(inx)] = entry
		}
		for _, t := range cat.ByID {
			if t.ResIndex != "" && t.ResIndex != "-" {
				t.Resist = cat.Resists[strings.ToLower(t.ResIndex)]
			}
		}
	}

	// 7d. MobAbStateDropSetting.shn (Zone.exe BossFieldContent::ListOfMobStateCheckAtDead @ 0x005D5970)
	if f := ds.GetSHN("MobAbStateDropSetting"); f != nil {
		for _, row := range f.Rows {
			inx := strings.ToLower(strings.TrimSpace(row.GetString("MobInx")))
			abInx := strings.TrimSpace(row.GetString("ABStateInx"))
			if inx == "" || abInx == "" || abInx == "-" {
				continue
			}
			cat.AbStateDropSettings[inx] = append(cat.AbStateDropSettings[inx], MobAbStateDropEntry{
				MobInx:     inx,
				ABStateInx: abInx,
				DropType:   row.GetInt("DropType"),
				MaxCount:   row.GetByte("MaxCount"),
			})
		}
	}

	// 7e. MobKillLog.shn (Zone.exe MobDataBoxIndex.p_mobkilllog -> AxialListMobKillLog @ 0x00429590)
	if f := ds.GetSHN("MobKillLog"); f != nil {
		for _, row := range f.Rows {
			mobID := uint16(row.GetUint32("MobID"))
			if mobID > 0 {
				cat.KillLog[mobID] = true
			}
		}
	}

	// 7f. MobLifeTime.shn (Zone.exe MobDataBoxIndex.p_MobLifeTime -> so_mob_SetLifeTime @ 0x0055E5B0)
	if f := ds.GetSHN("MobLifeTime"); f != nil {
		for _, row := range f.Rows {
			inx := strings.ToLower(strings.TrimSpace(row.GetString("MobIndex")))
			lt := row.GetUint16("LifeTime")
			if inx == "" || lt == 0 {
				continue
			}
			cat.LifeTimes[inx] = lt
			if t := cat.ByInx[inx]; t != nil {
				t.LifeTimeSec = lt
			}
		}
	}

	// 7g. MobRegenAni.shn (Zone.exe MobDataBoxIndex.pRegenAni -> sm_DuringRegen @ 0x0055E760)
	if f := ds.GetSHN("MobRegenAni"); f != nil {
		for _, row := range f.Rows {
			inx := strings.TrimSpace(row.GetString("MobIDX"))
			if inx == "" || inx == "-" {
				continue
			}
			grp := strings.TrimSpace(row.GetString("GroupAbStateIDX"))
			if grp == "-" {
				grp = ""
			}
			entry := &MobRegenAniEntry{
				MobIDX:          inx,
				RegenTimeMs:     row.GetUint16("RegenTime"),
				GroupAbStateIDX: grp,
				IsAggro:         row.GetByte("IsAggro") != 0,
			}
			low := strings.ToLower(inx)
			cat.RegenAnis[low] = entry
			if t := cat.ByInx[low]; t != nil {
				t.RegenAni = entry
			}
		}
	}

	// 8. ActiveSkill.shn + ActiveSkillInfoServer.shn para skills de monstruos
	activeSHN := ds.ActiveSkillSHN
	if activeSHN == nil {
		activeSHN = ds.GetSHN("ActiveSkill")
	}
	if activeSHN != nil {
		for _, row := range activeSHN.Rows {
			id := row.GetUint16("ID")
			inx := strings.TrimSpace(row.GetString("InxName"))
			if inx == "" {
				continue
			}
			sk := &MobSkillDef{
				ID:          id,
				InxName:     inx,
				DemandSP:    row.GetUint16("DemandSP"),
				MinWC:       uint32(row.GetInt("MinWC")),
				MaxWC:       uint32(row.GetInt("MaxWC")),
				MinMA:       uint32(row.GetInt("MinMA")),
				MaxMA:       uint32(row.GetInt("MaxMA")),
				Range:       row.GetInt("Range"),
				Area:        row.GetInt("Area"),
				DelayMs:     row.GetInt("DlyTime"),
				StaName:     strings.TrimSpace(row.GetString("StaNameA")),
				StaStrength: row.GetInt("StaStrengthA"),
				StaSucRate:  row.GetInt("StaSucRateA"),
				PyHitRate:   950,
				MaHitRate:   950,
			}
			cat.SkillsByID[id] = sk
			cat.SkillsByInx[strings.ToLower(inx)] = sk
		}
	}
	if f := ds.GetSHN("ActiveSkillInfoServer"); f != nil {
		for _, row := range f.Rows {
			inx := strings.ToLower(strings.TrimSpace(row.GetString("InxName")))
			if sk := cat.SkillsByInx[inx]; sk != nil {
				if p := row.GetInt("SkilPyHitRate"); p > 0 {
					sk.PyHitRate = p
				}
				if m := row.GetInt("SkilMaHitRate"); m > 0 {
					sk.MaHitRate = m
				}
			}
		}
	}

	return cat
}

// LookupTemplate busca una plantilla oficial por InxName (o nombre legible).
func (c *MobCatalog) LookupTemplate(nameOrInx string) *MobTemplate {
	if c == nil {
		return nil
	}
	k := strings.ToLower(strings.TrimSpace(nameOrInx))
	return c.ByInx[k]
}

// MobRegenGroup mantiene el estado vivo de un grupo de data/MobRegen/<Map>.json.
type MobRegenGroup struct {
	GroupID string
	Def     mobregen.Group
}

// SetDataStore vincula el DataStore de datos oficiales al MapManager e inicializa el MobCatalog.
func (mm *MapManager) SetDataStore(ds *DataStore) {
	mm.mu.Lock()
	mm.dataStore = ds
	if ds != nil {
		if ds.MapInfoCatalog == nil {
			ds.MapInfoCatalog = BuildMapInfoCatalog(ds.GetSHN("MapInfo"))
		}
		if ds.MobCatalog == nil {
			ds.MobCatalog = BuildMobCatalog(ds)
		}
		if ds.TitleCatalog == nil {
			ds.TitleCatalog = BuildTitleCatalog(ds)
		}
		if ds.CollectCatalog == nil {
			ds.CollectCatalog = BuildCollectCatalog(ds)
		}
		if mm.blockStore == nil && ds.BlockInfo != nil {
			mm.blockStore = ds.BlockInfo
		}
	}
	maps := make([]*ZoneMap, 0, len(mm.maps))
	for _, zMap := range mm.maps {
		mm.applyMapInfoLocked(zMap)
		if mm.blockStore != nil && (zMap.blockInfo == nil || zMap.aid == nil) {
			mm.loadGeometryLocked(zMap)
		}
		maps = append(maps, zMap)
	}
	mm.mu.Unlock()

	for _, zMap := range maps {
		zMap.SetDataStore(ds)
	}
}

// SetHandler registra la referencia al Handler principal para callbacks de drops/combat/AI.
func (mm *MapManager) SetHandler(h *Handler) {
	mm.mu.Lock()
	mm.handler = h
	maps := make([]*ZoneMap, 0, len(mm.maps))
	for _, zMap := range mm.maps {
		maps = append(maps, zMap)
	}
	mm.mu.Unlock()

	for _, zMap := range maps {
		zMap.SetHandler(h)
	}
}

// SetDataStore configura los catálogos en un ZoneMap e instancia los spawns iniciales de MobRegen.
func (m *ZoneMap) SetDataStore(ds *DataStore) {
	m.mu.Lock()
	m.dataStore = ds
	if ds != nil && ds.MobCatalog != nil {
		m.mobCatalog = ds.MobCatalog
	}
	alreadyLoaded := len(m.regenGroups) > 0
	m.mu.Unlock()

	if ds != nil && !alreadyLoaded {
		m.LoadMobsFromRegen(ds)
	}
}

// SetHandler registra el Handler propietario en el ZoneMap.
func (m *ZoneMap) SetHandler(h *Handler) {
	m.mu.Lock()
	m.handler = h
	m.mu.Unlock()
}

// LoadMobsFromRegen carga todos los grupos de data/MobRegen/<BaseMapID>.json (incluyendo Instant/ y KingdomQuest/)
// y genera las instancias vivas de ZoneMonster.
func (m *ZoneMap) LoadMobsFromRegen(ds *DataStore) int {
	if m == nil || ds == nil {
		return 0
	}
	baseID := m.EffectiveBaseMapID()
	mr := ds.GetMobRegen(baseID, m.IsInstance, m.InstanceKind == "KQ")
	if mr == nil || len(mr.Groups) == 0 {
		return 0
	}

	if ds.MobCatalog == nil {
		ds.MobCatalog = BuildMobCatalog(ds)
	}

	m.mu.Lock()
	m.dataStore = ds
	m.mobCatalog = ds.MobCatalog
	m.regenGroups = make(map[string]*MobRegenGroup, len(mr.Groups))
	m.mu.Unlock()

	spawnedCount := 0
	for groupID, grp := range mr.Groups {
		rg := &MobRegenGroup{GroupID: groupID, Def: grp}
		m.mu.Lock()
		m.regenGroups[groupID] = rg
		m.mu.Unlock()

		if !grp.Enabled {
			continue
		}

		for _, entry := range grp.Mobs {
			if !entry.Enabled || entry.Count <= 0 {
				continue
			}
			tmpl := ds.MobCatalog.LookupTemplate(entry.Mob)
			if tmpl == nil {
				continue
			}

			// Calcular intervalo de regeneración en segundos desde entrada de regen o MobInfoServer.
			regenSec := entry.RegStandard
			if regenSec <= 0 {
				regenSec = tmpl.RegenIntervalSec
			}
			if regenSec <= 0 {
				regenSec = 25
			}

			for i := 0; i < entry.Count; i++ {
				sx, sy := m.pickWalkableCoordInGroup(grp)
				dir := int16(rand.Intn(256))
				mob := m.SpawnMobFromTemplate(tmpl, sx, sy, dir, groupID, regenSec, false)
				if mob != nil {
					mob.AttachRegenEntry(entry)
					if grp.IsFamily && mob.FamilyRescueCnt == 0 {
						mob.FamilyRescueCnt = 2
						if mob.FamilyRescueArea == 0 {
							mob.FamilyRescueArea = 500
						}
					}
					spawnedCount++
				}
			}
		}
	}

	// Inicializar Lua Behavior/AIScript bridge del mapa solo si posee script KQ propio o mobs con AIScriptFunc;
	// en el resto de los mapas el motor Lua se instancia perezosamente en el primer llamado a RunMobBehaviorLua/ensureMapLuaAI.
	if m.needsEagerLuaAI() {
		m.initMapLuaAI()
	}

	log.Printf("[Zone][Map %s] Spawned %d live monsters from %d MobRegen groups.", m.MapID, spawnedCount, len(mr.Groups))
	return spawnedCount
}

func (m *ZoneMap) pickWalkableCoordInGroup(grp mobregen.Group) (int32, int32) {
	halfW := grp.Width / 2
	halfH := grp.Height / 2
	isRect := halfW > 0 || halfH > 0
	// En MobRegen oficial de Fiesta: si Width==0 && Height==0, RangeDegree es el radio circular del grupo.
	// Si Width>0 || Height>0, RangeDegree es el ángulo de rotación en grados del rectángulo.
	radius := float64(grp.RangeDegree)
	if !isRect && radius < 0 {
		radius = -radius
	}
	rotRad := float64(grp.RangeDegree) * math.Pi / 180.0
	cosR, sinR := math.Cos(rotRad), math.Sin(rotRad)

	for attempt := 0; attempt < 16; attempt++ {
		x := grp.CenterX
		y := grp.CenterY
		if isRect {
			dx := 0.0
			dy := 0.0
			if halfW > 0 {
				dx = float64(rand.Intn(halfW*2+1) - halfW)
			}
			if halfH > 0 {
				dy = float64(rand.Intn(halfH*2+1) - halfH)
			}
			if grp.RangeDegree != 0 {
				rx := dx*cosR - dy*sinR
				ry := dx*sinR + dy*cosR
				x += int(math.Round(rx))
				y += int(math.Round(ry))
			} else {
				x += int(dx)
				y += int(dy)
			}
		} else if radius > 0 {
			angle := rand.Float64() * 2 * math.Pi
			r := math.Sqrt(rand.Float64()) * radius
			x += int(math.Round(math.Cos(angle) * r))
			y += int(math.Round(math.Sin(angle) * r))
		}
		if m.IsPositionWalkable(float64(x), float64(y)) {
			return int32(x), int32(y)
		}
	}
	if m.blockInfo != nil {
		tx, ty := blockinfo.WorldToTile(float64(grp.CenterX), float64(grp.CenterY))
		if nx, ny, ok := m.blockInfo.FindNearestWalkable(tx, ty, 6); ok {
			wx, wy := blockinfo.TileToWorld(nx, ny)
			return int32(wx), int32(wy)
		}
	}
	return int32(grp.CenterX), int32(grp.CenterY)
}

// IsPositionWalkable valida unas coordenadas mundo contra .shbd y puertas cerradas de .sbi.
func (m *ZoneMap) IsPositionWalkable(wx, wy float64) bool {
	if wx < 0 || wy < 0 {
		return false
	}
	if m.blockInfo != nil {
		if m.blockInfo.IsWorldMoveBlocked(wx, wy) {
			return false
		}
	}
	if m.doors != nil {
		tx, ty := blockinfo.WorldToTile(wx, wy)
		if m.doors.IsDoorMoveBlocked(tx, ty) {
			return false
		}
	}
	return true
}

// SpawnMobFromTemplate crea e inserta un ZoneMonster desde MobTemplate, enlazando MobRoam, MobSetting y MobAttackSequence.
func (m *ZoneMap) SpawnMobFromTemplate(tmpl *MobTemplate, x, y int32, dir int16, groupID string, regenSec int, broadcast bool) *ZoneMonster {
	if m == nil || tmpl == nil {
		return nil
	}

	m.mu.Lock()
	handle := m.nextObjID
	m.nextObjID++
	ds := m.dataStore
	m.mu.Unlock()

	minWC := tmpl.MinWC
	maxWC := tmpl.MaxWC
	if maxWC == 0 {
		maxWC = uint32(tmpl.Level)*4 + 6
		minWC = maxWC * 7 / 10
	}
	hp := tmpl.MaxHP
	if hp <= 0 {
		hp = int(tmpl.Level)*20 + 25
	}

	mob := NewZoneMonster(
		handle,
		tmpl.ID,
		tmpl.Name,
		m.MapID,
		x, y,
		dir,
		tmpl.Level,
		hp,
		tmpl.MaxSP,
		tmpl.AC,
		tmpl.MR,
		minWC,
		maxWC,
		tmpl.TH,
		tmpl.TB,
		tmpl.MonEXP,
	)
	mob.Template = tmpl
	mob.InxName = tmpl.InxName
	mob.MinMA = tmpl.MinMA
	mob.MaxMA = tmpl.MaxMA
	mob.MH = tmpl.MH
	mob.ResetInterval = tmpl.ResetInterval
	mob.CutInterval = tmpl.CutInterval
	mob.CutNonAT = tmpl.CutNonAT
	mob.RegenGroupID = groupID
	mob.SpawnedAt = time.Now()
	if regenSec < 0 {
		mob.RegenIntervalSec = -1
	} else if regenSec > 0 {
		mob.RegenIntervalSec = regenSec
	} else {
		mob.RegenIntervalSec = tmpl.RegenIntervalSec
	}
	mob.EXPRange = tmpl.EXPRange
	mob.WalkSpeed = tmpl.WalkSpeed
	mob.RunSpeed = tmpl.RunSpeed
	mob.DetectRange = tmpl.DetectRange
	mob.FollowRange = tmpl.FollowRange
	mob.AttackRange = tmpl.AttackRange
	mob.AttackDelayMs = tmpl.AttackDelayMs
	mob.AttackSpeed = tmpl.AttackSpeed
	mob.SwingTimeMs = tmpl.SwingTimeMs
	mob.HitTimeMs = tmpl.HitTimeMs
	mob.EnemyDetectType = tmpl.EnemyDetectType
	mob.ReturnToRegen = tmpl.ReturnToRegen
	mob.AllCanLoot = tmpl.AllCanLoot
	mob.Visible = tmpl.Visible
	mob.IsKillableByUser = tmpl.IsKillable
	mob.IsKillableByMob = tmpl.IsKillableByMob
	mob.IsKillableByCheat = tmpl.IsKillableByCheat
	mob.IsPlayerSide = tmpl.IsPlayerSide
	mob.AbsoluteSize = tmpl.AbsoluteSize
	mob.Str = tmpl.Str
	mob.Dex = tmpl.Dex
	mob.Con = tmpl.Con
	mob.Int = tmpl.Int
	mob.Men = tmpl.Men
	mob.KQKillPoint = tmpl.KQKillPoint
	mob.BroadAtDead = tmpl.BroadAtDead
	mob.TurnSpeed = tmpl.TurnSpeed
	mob.WalkChase = tmpl.WalkChase
	mob.RoamingNumber = tmpl.RoamingNumber
	mob.AtkHPRcvDly = tmpl.AtkHPRcvDly
	mob.AtkHPRcv = tmpl.AtkHPRcv
	mob.DmgByHealMin = tmpl.DmgByHealMin
	mob.DmgByHealMax = tmpl.DmgByHealMax
	mob.Resist = tmpl.Resist
	if tmpl.LifeTimeSec > 0 {
		mob.LifeExpireAt = time.Now().Add(time.Duration(tmpl.LifeTimeSec) * time.Second)
	}
	if tmpl.RegenAni != nil && tmpl.RegenAni.RegenTimeMs > 0 {
		mob.RegenAniUntil = time.Now().Add(time.Duration(tmpl.RegenAni.RegenTimeMs) * time.Millisecond)
		mob.RegenAniComplete = false
	} else {
		mob.RegenAniComplete = true
	}
	// MobRegenAni.shn GroupAbStateIDX (Zone.exe mdb_SkillStore @ 0x00642AF0)
	if tmpl.RegenAni != nil && tmpl.RegenAni.GroupAbStateIDX != "" && ds != nil && ds.SkillCatalog != nil {
		applyRegenAniAbState(mob, tmpl.RegenAni, ds.SkillCatalog, time.Now())
	}
	mob.Rank = tmpl.Rank
	mob.GradeType = tmpl.GradeType
	mob.MobType = tmpl.MobType
	mob.RaceType = tmpl.MobRaceType
	mob.FamilyArea = tmpl.FamilyArea
	mob.FamilyRescueArea = tmpl.FamilyRescueArea
	mob.FamilyRescueCnt = tmpl.FamilyRescueCnt
	mob.PeaceHPRecovDly = tmpl.PeaceHPRecovDly
	mob.PeaceHPRecov = tmpl.PeaceHPRecov
	mob.IsRoaming = tmpl.IsRoaming
	mob.RoamDistance = tmpl.RoamDistance
	mob.RoamRestTimeMs = tmpl.RoamRestTimeMs

	if ds != nil {
		if ds.MobAttack != nil {
			if ai, ok := ds.MobAttack.GetMobAI(tmpl.InxName); ok {
				mob.MobAI = ai
			}
		}
		if ds.MobSetting != nil {
			if trigs := ds.MobSetting.GetTriggers(tmpl.InxName); len(trigs) > 0 {
				mob.Triggers = trigs
			}
		}
		if ds.MobRoam != nil {
			var rt *mobroam.Route
			if groupID != "" {
				if r, ok := ds.MobRoam.GetRoute(groupID); ok && len(r.Points) > 0 {
					rt = r
				}
			}
			if rt == nil {
				if r, ok := ds.MobRoam.GetRoute(tmpl.InxName); ok && len(r.Points) > 0 {
					rt = r
				}
			}
			if rt != nil {
				mob.Route = rt
				mob.AIState = MobAIRoam
			}
		}
	}
	if mob.Route == nil && mob.IsRoaming {
		mob.AIState = MobAIRoam
	}

	// Auto-enlace de AIScript oficial por InxName (data/LuaScript/AIScript/<InxName>.lua)
	dataRoot := resolveZoneDataDir()
	if mob.AIScriptFunc == "" && tmpl.InxName != "" {
		aiIdx := getAIScriptFuncIndex(dataRoot)
		if _, ok := aiIdx[tmpl.InxName]; ok {
			mob.AIScriptFunc = tmpl.InxName
		} else if _, ok := aiIdx[strings.ToLower(tmpl.InxName)]; ok {
			mob.AIScriptFunc = tmpl.InxName
		}
	}

	m.AddMonster(mob)
	if mob.AIScriptFunc != "" {
		if eng := m.ensureMapLuaAI(); eng != nil {
			m.loadAIScriptForFunc(eng, dataRoot, mob.AIScriptFunc)
		}
	}
	if broadcast {
		m.BroadcastMobSpawn(mob, true)
	}
	// StateMob.shn: evaluar estados dependientes de monstruos vivos en el mapa
	if m.handler != nil {
		m.handler.EvaluateStateMobOnSpawn(m, mob)
	}
	return mob
}

// SpawnMonsterByInx genera un monstruo dinámico (por script Lua, regen de test, o evento).
func (m *ZoneMap) SpawnMonsterByInx(inxName string, x, y int32, broadcast bool) (*ZoneMonster, error) {
	m.mu.RLock()
	cat := m.mobCatalog
	ds := m.dataStore
	m.mu.RUnlock()

	if cat == nil && ds != nil {
		cat = BuildMobCatalog(ds)
	}
	if cat == nil {
		return nil, fmt.Errorf("mob catalog unavailable")
	}
	tmpl := cat.LookupTemplate(inxName)
	if tmpl == nil {
		return nil, fmt.Errorf("monster '%s' not found in MobInfo.shn", inxName)
	}
	mob := m.SpawnMobFromTemplate(tmpl, x, y, 0, "", tmpl.RegenIntervalSec, broadcast)
	return mob, nil
}

// applyRegenAniAbState aplica MobRegenAni.GroupAbStateIDX al mob durante su animación de respawn
// (paridad Zone.exe MobDataBox::mdb_SkillStore @ 0x00642B89..0x00642BFC).
func applyRegenAniAbState(mob *ZoneMonster, ra *MobRegenAniEntry, skillCat *SkillCatalog, now time.Time) {
	if mob == nil || ra == nil || ra.GroupAbStateIDX == "" || skillCat == nil {
		return
	}
	def := skillCat.LookupAbState(ra.GroupAbStateIDX)
	if def == nil {
		for _, grp := range skillCat.GetGroupAbStates(ra.GroupAbStateIDX) {
			if d := skillCat.LookupAbState(grp.AbStateIDX); d != nil {
				def = d
				break
			}
		}
	}
	if def == nil {
		return
	}
	dur := time.Duration(ra.RegenTimeMs) * time.Millisecond
	if dur <= 0 {
		dur = 3 * time.Second
	}
	if mob.ActiveStates == nil {
		mob.ActiveStates = make(map[uint16]*ActiveAbState)
	}
	mob.ActiveStates[def.ID] = &ActiveAbState{
		ID:        def.ID,
		Name:      def.InxName,
		Level:     1,
		Duration:  dur,
		ExpiresAt: now.Add(dur),
		IsBuff:    def.DispelIndex != 2,
		IsDebuff:  def.DispelIndex == 2,
	}
}

func isMobInvisible(mob *ZoneMonster) bool {
	if mob == nil {
		return true
	}
	mob.mu.RLock()
	invis := !mob.Visible && (mob.Template != nil || mob.IsKillableByUser || mob.IsKillableByCheat)
	mob.mu.RUnlock()
	return invis
}

// BroadcastMobSpawn difunde PROTO_NC_BRIEFINFO_REGENMOB_CMD (0x1C08, 149B) al área AOI.
// Respeta MobInfoServer.Visible (mobs con Visible == false no se difunden a clientes).
func (m *ZoneMap) BroadcastMobSpawn(mob *ZoneMonster, regenAni bool) {
	if m == nil || mob == nil || isMobInvisible(mob) {
		return
	}
	pw := protocol.NewPacketWriter(protocol.PROTO_NC_BRIEFINFO_REGENMOB_CMD)
	var ani byte
	if regenAni {
		ani = 1
	}
	mob.WriteRegenMob(pw, ani)
	mx, my := mob.GetPosition()
	m.grid.BroadcastAOI(pw, mx, my, 0)
}

// SendMobs envía un lote de monstruos visibles al cliente mediante PROTO_NC_BRIEFINFO_MOB_CMD (0x1C09), máx 28 (0x1C) por paquete.
func (m *ZoneMap) SendMobs(p *ZonePlayer, mobs []*ZoneMonster) {
	if p == nil || p.Client == nil || len(mobs) == 0 {
		return
	}
	visibleMobs := make([]*ZoneMonster, 0, len(mobs))
	for _, mob := range mobs {
		if !isMobInvisible(mob) {
			visibleMobs = append(visibleMobs, mob)
		}
	}
	if len(visibleMobs) == 0 {
		return
	}
	for i := 0; i < len(visibleMobs); i += BriefInfoMaxBatch {
		end := i + BriefInfoMaxBatch
		if end > len(visibleMobs) {
			end = len(visibleMobs)
		}
		chunk := visibleMobs[i:end]
		pw := protocol.NewPacketWriter(protocol.PROTO_NC_BRIEFINFO_MOB_CMD)
		pw.WriteByte(byte(len(chunk)))
		for _, mob := range chunk {
			mob.WriteRegenMob(pw, 0)
		}
		_ = p.Client.SendPacket(pw)
	}
}
