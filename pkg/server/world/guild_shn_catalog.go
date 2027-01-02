package world

import (
	"strings"
	"time"
)

// GuildGradeDef modela una fila completa de data/GuildGradeData.shn (10 cols).
type GuildGradeDef struct {
	Grade            uint8
	NeedFame         uint32
	MaxOfMember      uint16
	MaxOfGradeMember [7]uint16
}

// GuildLevelScoreDef modela una fila completa de data/GuildLevelScoreData.shn (2 cols).
type GuildLevelScoreDef struct {
	CheckLevel    uint16
	AddLevelScore uint16
}

// GuildAcademyConfigDef modela la fila de data/GuildAcademy.shn (4 cols).
type GuildAcademyConfigDef struct {
	BuffName            string
	LeastJoinTime       uint32
	RankAggregationHour uint8
	RankAggregationMin  uint8
}

// GuildAcademyLevelUpDef modela una fila de data/GuildAcademyLevelUp.shn (3 cols).
type GuildAcademyLevelUpDef struct {
	Level    uint16
	Point    uint32
	BuffTime uint32
}

// GuildAcademyRankDef modela una fila de data/GuildAcademyRank.shn (4 cols).
type GuildAcademyRankDef struct {
	Rank     uint8
	RankEnd  uint8
	Point    uint32
	BuffName string
}

// GuildTournamentScheduleDef modela una fila completa de data/GuildTournament.shn (18 cols).
type GuildTournamentScheduleDef struct {
	IsActive        uint8
	Weeks           uint8
	Week            uint8
	Hour            uint8
	Minute          uint8
	TermHour        uint8
	TermMinute      uint8
	MatchCycleMin   uint16
	ExploerTimeMin  uint16
	WaitPlayTimeSec uint16
	PlayTime        uint16
	Deadline        uint16
	MatchDelay      uint16
	Match161        uint16
	Match162        uint16
	Match8          uint16
	Match4          uint16
	Match2          uint16
}

// WorldGTRequireDef modela data/GuildTournamentRequire.shn (3 cols).
type WorldGTRequireDef struct {
	MinLv     uint8
	MinMem    uint8
	JoinMoney uint64
}

// WorldGTRewardDef modela data/GuildTournamentReward.shn (11 cols).
type WorldGTRewardDef struct {
	Rank        uint8
	RewardGroup uint16
	RewardType  uint16
	Value1      uint32
	Value2      uint32
	Value3      uint32
	IOStr       uint32
	IOCon       uint32
	IODex       uint32
	IOInt       uint32
	IOMen       uint32
}

// GuildSHNCatalog consolida en memoria las 9 tablas SHN de Gremio/Academia/Torneo cargadas por WorldService.
type GuildSHNCatalog struct {
	Grades        map[uint8]*GuildGradeDef
	GradeScores   [7][7]uint16
	LevelScores   []GuildLevelScoreDef
	AcademyConfig GuildAcademyConfigDef
	AcademyLvUp   map[uint16]*GuildAcademyLevelUpDef
	AcademyRanks  []GuildAcademyRankDef
	Tournaments   []GuildTournamentScheduleDef
	GTRequire     WorldGTRequireDef
	GTRewards     []WorldGTRewardDef
}

// BuildGuildSHNCatalog parsea todas las columnas de las 9 tablas SHN de Gremio/Academia/Torneo desde WorldDataStore.
func BuildGuildSHNCatalog(ds *WorldDataStore) *GuildSHNCatalog {
	cat := &GuildSHNCatalog{
		Grades:      make(map[uint8]*GuildGradeDef),
		AcademyLvUp: make(map[uint16]*GuildAcademyLevelUpDef),
		AcademyConfig: GuildAcademyConfigDef{
			LeastJoinTime: 3600,
		},
		GTRequire: WorldGTRequireDef{
			MinLv:     1,
			MinMem:    1,
			JoinMoney: 0,
		},
	}
	if ds == nil {
		return cat
	}

	// 1. data/GuildGradeData.shn (10 cols: Grade, NeedFame, MaxOfMember, MaxOfGradeMember + 6 cols)
	if f := ds.GuildGradeData; f != nil {
		for _, r := range f.Rows {
			g := uint8(r.GetIntAt(0))
			def := &GuildGradeDef{
				Grade:       g,
				NeedFame:    uint32(r.GetInt("NeedFame")),
				MaxOfMember: uint16(r.GetInt("MaxOfMember")),
			}
			for j := 0; j < 7; j++ {
				def.MaxOfGradeMember[j] = uint16(r.GetIntAt(3 + j))
			}
			cat.Grades[g] = def
		}
	}

	// 2. data/GuildGradeScoreData.shn (7x7 cols: GradeScore + 6 cols)
	if f := ds.GuildGradeScoreData; f != nil {
		for i, r := range f.Rows {
			if i >= 7 {
				break
			}
			for j := 0; j < 7; j++ {
				cat.GradeScores[i][j] = uint16(r.GetIntAt(j))
			}
		}
	}

	// 3. data/GuildLevelScoreData.shn (2 cols: CheckLevel, AddLevelScore)
	if f := ds.GuildLevelScoreData; f != nil {
		for _, r := range f.Rows {
			cat.LevelScores = append(cat.LevelScores, GuildLevelScoreDef{
				CheckLevel:    uint16(r.GetInt("CheckLevel")),
				AddLevelScore: uint16(r.GetInt("AddLevelScore")),
			})
		}
	}

	// 4. data/GuildAcademy.shn (4 cols: BuffName, LeastJoinTime, RankAggregationTime[2])
	if f := ds.GuildAcademy; f != nil && len(f.Rows) > 0 {
		r := f.Rows[0]
		cat.AcademyConfig = GuildAcademyConfigDef{
			BuffName:            strings.TrimSpace(r.GetString("BuffName")),
			LeastJoinTime:       uint32(r.GetInt("LeastJoinTime")),
			RankAggregationHour: uint8(r.GetIntAt(2)),
			RankAggregationMin:  uint8(r.GetIntAt(3)),
		}
	}

	// 5. data/GuildAcademyLevelUp.shn (3 cols: Level, Point, BuffTime)
	if f := ds.GuildAcademyLevelUp; f != nil {
		for _, r := range f.Rows {
			lv := uint16(r.GetInt("Level"))
			if lv == 0 {
				lv = uint16(r.GetIntAt(0))
			}
			cat.AcademyLvUp[lv] = &GuildAcademyLevelUpDef{
				Level:    lv,
				Point:    uint32(r.GetInt("Point")),
				BuffTime: uint32(r.GetInt("BuffTime")),
			}
		}
	}

	// 6. data/GuildAcademyRank.shn (4 cols: Rank, <unnamed_1>, Point, BuffName)
	if f := ds.GuildAcademyRank; f != nil {
		for _, r := range f.Rows {
			cat.AcademyRanks = append(cat.AcademyRanks, GuildAcademyRankDef{
				Rank:     uint8(r.GetIntAt(0)),
				RankEnd:  uint8(r.GetIntAt(1)),
				Point:    uint32(r.GetInt("Point")),
				BuffName: strings.TrimSpace(r.GetString("BuffName")),
			})
		}
	}

	// 7. data/GuildTournament.shn (18 cols)
	if f := ds.GuildTournament; f != nil {
		for _, r := range f.Rows {
			cat.Tournaments = append(cat.Tournaments, GuildTournamentScheduleDef{
				IsActive:        uint8(r.GetInt("isActive")),
				Weeks:           uint8(r.GetInt("Weeks")),
				Week:            uint8(r.GetInt("Week")),
				Hour:            uint8(r.GetInt("Hour")),
				Minute:          uint8(r.GetInt("Minute")),
				TermHour:        uint8(r.GetInt("TermHour")),
				TermMinute:      uint8(r.GetInt("TermMinute")),
				MatchCycleMin:   uint16(r.GetInt("MatchCycleMin")),
				ExploerTimeMin:  uint16(r.GetInt("ExploerTimeMin")),
				WaitPlayTimeSec: uint16(r.GetInt("WaitPlayTimeSec")),
				PlayTime:        uint16(r.GetInt("PlayTime")),
				Deadline:        uint16(r.GetInt("Deadline")),
				MatchDelay:      uint16(r.GetInt("MatchDelay")),
				Match161:        uint16(r.GetInt("Match_161")),
				Match162:        uint16(r.GetInt("Match_162")),
				Match8:          uint16(r.GetInt("Match_8")),
				Match4:          uint16(r.GetInt("Match_4")),
				Match2:          uint16(r.GetInt("Match_2")),
			})
		}
	}

	// 8. data/GuildTournamentRequire.shn (3 cols: MinLv, MinMem, JoinMoney)
	if f := ds.GuildTournamentRequire; f != nil && len(f.Rows) > 0 {
		r := f.Rows[0]
		if v := r.GetInt("MinLv"); v > 0 {
			cat.GTRequire.MinLv = uint8(v)
		}
		if v := r.GetInt("MinMem"); v > 0 {
			cat.GTRequire.MinMem = uint8(v)
		}
		cat.GTRequire.JoinMoney = uint64(r.GetInt("JoinMoney"))
	}

	// 9. data/GuildTournamentReward.shn (11 cols: Rank..Value3, IO_Str..IO_Men)
	if f := ds.GuildTournamentReward; f != nil {
		for _, r := range f.Rows {
			cat.GTRewards = append(cat.GTRewards, WorldGTRewardDef{
				Rank:        uint8(r.GetInt("Rank")),
				RewardGroup: uint16(r.GetInt("RewardGroup")),
				RewardType:  uint16(r.GetInt("RewardType")),
				Value1:      uint32(r.GetInt("Value1")),
				Value2:      uint32(r.GetInt("Value2")),
				Value3:      uint32(r.GetInt("Value3")),
				IOStr:       uint32(r.GetInt("IO_Str")),
				IOCon:       uint32(r.GetInt("IO_Con")),
				IODex:       uint32(r.GetInt("IO_Dex")),
				IOInt:       uint32(r.GetInt("IO_Int")),
				IOMen:       uint32(r.GetInt("IO_Men")),
			})
		}
	}

	return cat
}

// MaxMembersForGrade retorna el cupo máximo de miembros para el grado de gremio (GuildGradeData.shn).
func (c *GuildSHNCatalog) MaxMembersForGrade(grade uint8) uint16 {
	if c != nil {
		if def, ok := c.Grades[grade]; ok && def.MaxOfMember > 0 {
			return def.MaxOfMember
		}
	}
	return 30
}

// MaxOfGradeMember retorna el cupo máximo para un rango interno dentro del grado de gremio.
func (c *GuildSHNCatalog) MaxOfGradeMember(guildGrade, memberGrade uint8) uint16 {
	if c != nil && memberGrade < 7 {
		if def, ok := c.Grades[guildGrade]; ok {
			return def.MaxOfGradeMember[memberGrade]
		}
	}
	return 0
}

// NeedFameForGrade retorna la fama necesaria para subir al grado indicado.
func (c *GuildSHNCatalog) NeedFameForGrade(grade uint8) uint32 {
	if c != nil {
		if def, ok := c.Grades[grade]; ok {
			return def.NeedFame
		}
	}
	return 0
}

// WarKillScore calcula el puntaje por baja en Guild War combinando GuildGradeScoreData.shn y GuildLevelScoreData.shn.
func (c *GuildSHNCatalog) WarKillScore(killerGrade, victimGrade, victimLevel uint8) uint32 {
	if c == nil {
		return 1
	}
	var base uint32 = 1
	if killerGrade < 7 && victimGrade < 7 && c.GradeScores[killerGrade][victimGrade] > 0 {
		base = uint32(c.GradeScores[killerGrade][victimGrade])
	}
	var bonus uint32
	for _, ls := range c.LevelScores {
		if uint16(victimLevel) >= ls.CheckLevel && uint32(ls.AddLevelScore) > bonus {
			bonus = uint32(ls.AddLevelScore)
		}
	}
	return base + bonus
}

// AcademyLevelUpReward consulta GuildAcademyLevelUp.shn para el nivel alcanzado.
func (c *GuildSHNCatalog) AcademyLevelUpReward(level uint16) (uint32, uint32, bool) {
	if c == nil {
		return 0, 0, false
	}
	if def, ok := c.AcademyLvUp[level]; ok && def != nil {
		return def.Point, def.BuffTime, true
	}
	return 0, 0, false
}

// AcademyRankBuff resuelve el buff de ranking de academia desde GuildAcademyRank.shn.
func (c *GuildSHNCatalog) AcademyRankBuff(rank uint32) (string, uint32, bool) {
	if c == nil {
		return "", 0, false
	}
	for _, r := range c.AcademyRanks {
		end := r.RankEnd
		if end < r.Rank {
			end = r.Rank
		}
		if rank >= uint32(r.Rank) && rank <= uint32(end) {
			return r.BuffName, r.Point, true
		}
	}
	return "", 0, false
}

// ActiveTournamentSchedule retorna el primer calendario activo de GuildTournament.shn.
func (c *GuildSHNCatalog) ActiveTournamentSchedule() *GuildTournamentScheduleDef {
	if c == nil {
		return nil
	}
	for i := range c.Tournaments {
		if c.Tournaments[i].IsActive != 0 {
			return &c.Tournaments[i]
		}
	}
	if len(c.Tournaments) > 0 {
		return &c.Tournaments[0]
	}
	return nil
}

// TournamentScheduleTimestamps calcula los 9 hitos (Start, Practice, PracticeEnd, 161, 162, 8, 4, 2, Finish) desde GuildTournament.shn.
func (c *GuildSHNCatalog) TournamentScheduleTimestamps(now time.Time) [9]time.Time {
	var out [9]time.Time
	sched := c.ActiveTournamentSchedule()
	if sched == nil {
		for i := range out {
			out[i] = now.Add(time.Duration(i*15) * time.Minute)
		}
		return out
	}
	base := time.Date(now.Year(), now.Month(), now.Day(), int(sched.Hour), int(sched.Minute), 0, 0, now.Location())
	// Ajustar al día de la semana (0=Dom..6=Sab)
	daysAhead := (int(sched.Week) - int(base.Weekday()) + 7) % 7
	if daysAhead == 0 && base.Before(now) {
		daysAhead = 7 * maxInt(1, int(sched.Weeks))
	}
	start := base.AddDate(0, 0, daysAhead)
	term := time.Duration(sched.TermHour)*time.Hour + time.Duration(sched.TermMinute)*time.Minute
	explore := time.Duration(sched.ExploerTimeMin) * time.Minute
	cycle := time.Duration(maxInt(1, int(sched.MatchCycleMin))) * time.Minute
	wait := time.Duration(sched.WaitPlayTimeSec) * time.Second
	play := time.Duration(maxInt(1, int(sched.PlayTime))) * time.Minute
	delay := time.Duration(sched.MatchDelay) * time.Minute
	deadline := time.Duration(sched.Deadline) * time.Minute

	out[0] = start                                                        // Time_Start
	out[1] = start.Add(term)                                              // Time_Practic
	out[2] = out[1].Add(explore)                                          // Time_PracticEnd
	out[3] = out[2].Add(time.Duration(sched.Match161)*time.Minute + wait) // Time_Match_161
	out[4] = out[3].Add(time.Duration(sched.Match162)*time.Minute + cycle)
	out[5] = out[4].Add(time.Duration(sched.Match8)*time.Minute + delay)
	out[6] = out[5].Add(time.Duration(sched.Match4)*time.Minute + play)
	out[7] = out[6].Add(time.Duration(sched.Match2)*time.Minute + play)
	out[8] = out[7].Add(play + deadline) // Time_Finish
	return out
}

// TournamentRewardsForRank devuelve las recompensas configuradas para un puesto en GuildTournamentReward.shn.
func (c *GuildSHNCatalog) TournamentRewardsForRank(rank uint8) []WorldGTRewardDef {
	if c == nil {
		return nil
	}
	var out []WorldGTRewardDef
	for _, rw := range c.GTRewards {
		if rw.Rank == rank {
			out = append(out, rw)
		}
	}
	return out
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
