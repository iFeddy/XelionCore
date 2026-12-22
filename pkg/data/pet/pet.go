package pet

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
)

// ExpRow represents one level entry in PetExpTable.json.
type ExpRow struct {
	Level   int    `json:"level"`
	NextExp uint64 `json:"nextExp"`
}

// LevelParam mirrors ClassParam (data/World/ClassParam/*.json) level-by-level primary attributes.
type LevelParam struct {
	Level        int `json:"level"`
	Strength     int `json:"strength"`
	Constitution int `json:"constitution"`
	Intelligence int `json:"intelligence"`
	Dexterity    int `json:"dexterity"`
	MentalPower  int `json:"mentalPower"`
	MaxHP        int `json:"maxHp"`
	MaxSP        int `json:"maxSp"`
}

// SpeciesConfig holds the ClassParam-style level table (1..150) for one PupIDX.
type SpeciesConfig struct {
	PupIDX        string       `json:"pupIdx"`
	Role          string       `json:"role"`
	AttackRange   int32        `json:"attackRange"`
	AttackSpeedMs int          `json:"attackSpeedMs"`
	HPRegen       int          `json:"hpRegen"`
	SPRegen       int          `json:"spRegen"`
	Levels        []LevelParam `json:"levels"`

	levelMap map[int]LevelParam
	maxLevel int
}

// ComputedStats holds the resolved primary + combat stats for a pet at a given level.
type ComputedStats struct {
	Role          string
	Strength      int
	Constitution  int
	Intelligence  int
	Dexterity     int
	MentalPower   int
	MaxHP         int
	MaxSP         int
	MinDmg        int
	MaxDmg        int
	Def           int
	MDef          int
	HitRate       int
	Evasion       int
	CritRate      float64
	AttackRange   int32
	AttackSpeedMs int
	HPRegen       int
	SPRegen       int
}

// Store holds loaded pet EXP table and species definitions.
type Store struct {
	ExpByLevel map[int]uint64
	Species    map[string]*SpeciesConfig // lower(pupIdx) -> config
	MaxExpLvl  int
}

func (c *SpeciesConfig) buildIndex() {
	c.levelMap = make(map[int]LevelParam, len(c.Levels))
	c.maxLevel = 0
	for _, row := range c.Levels {
		if row.Level > 0 {
			c.levelMap[row.Level] = row
			if row.Level > c.maxLevel {
				c.maxLevel = row.Level
			}
		}
	}
}

func (c *SpeciesConfig) paramForLevel(level int) LevelParam {
	if len(c.levelMap) == 0 {
		return LevelParam{
			Level:        level,
			Strength:     5 + (level-1)*3,
			Constitution: 5 + (level-1)*2,
			Intelligence: 2 + (level-1),
			Dexterity:    4 + (level-1)*2,
			MentalPower:  3 + (level-1)*2,
			MaxHP:        80 + (level-1)*22,
			MaxSP:        30 + (level-1)*10,
		}
	}
	if level < 1 {
		level = 1
	}
	if c.maxLevel > 0 && level > c.maxLevel {
		level = c.maxLevel
	}
	if lp, ok := c.levelMap[level]; ok {
		return lp
	}
	// Fallback: nearest lower level present in the table
	for lv := level - 1; lv >= 1; lv-- {
		if lp, ok := c.levelMap[lv]; ok {
			return lp
		}
	}
	return c.Levels[0]
}

// Load reads PetExpTable.json and Species/*.json from worldPetDir (e.g. data/World/Pet).
func Load(worldPetDir string) (*Store, error) {
	s := &Store{
		ExpByLevel: make(map[int]uint64),
		Species:    make(map[string]*SpeciesConfig),
	}

	expPath := filepath.Join(worldPetDir, "PetExpTable.json")
	if raw, err := os.ReadFile(expPath); err == nil {
		var rows []ExpRow
		if err := json.Unmarshal(raw, &rows); err != nil {
			return nil, fmt.Errorf("parse %s: %w", expPath, err)
		}
		for _, r := range rows {
			if r.Level > 0 {
				s.ExpByLevel[r.Level] = r.NextExp
				if r.Level > s.MaxExpLvl {
					s.MaxExpLvl = r.Level
				}
			}
		}
	} else {
		return nil, fmt.Errorf("read %s: %w", expPath, err)
	}

	speciesDir := filepath.Join(worldPetDir, "Species")
	entries, err := os.ReadDir(speciesDir)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", speciesDir, err)
	}
	for _, ent := range entries {
		if ent.IsDir() || !strings.HasSuffix(strings.ToLower(ent.Name()), ".json") {
			continue
		}
		p := filepath.Join(speciesDir, ent.Name())
		raw, err := os.ReadFile(p)
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", p, err)
		}
		var cfg SpeciesConfig
		if err := json.Unmarshal(raw, &cfg); err != nil {
			return nil, fmt.Errorf("parse %s: %w", p, err)
		}
		cfg.buildIndex()
		key := strings.ToLower(strings.TrimSpace(cfg.PupIDX))
		if key != "" {
			cfgCopy := cfg
			s.Species[key] = &cfgCopy
		}
	}

	return s, nil
}

// DefaultSpecies returns a safe fallback config when a PupIDX JSON is missing.
func DefaultSpecies(pupIDX string) *SpeciesConfig {
	cfg := &SpeciesConfig{
		PupIDX:        pupIDX,
		Role:          "Equilibrado",
		AttackRange:   75,
		AttackSpeedMs: 1600,
		HPRegen:       5,
		SPRegen:       2,
	}
	cfg.buildIndex()
	return cfg
}

// ComputeStats derives combat stats from the species ClassParam-style level table (same formulas as ZonePlayer):
//   - MinDmg = Strength (EffectiveMinWC base), MaxDmg = round(Strength * 1.25)
//   - Def    = Constitution (EffectiveAC base)
//   - MDef   = MentalPower (EffectiveMR base)
//   - HitRate = Dexterity (EffectiveTH base)
//   - Evasion = Dexterity (EffectiveTB base)
//   - CritRate = clamp(2.0 + Dexterity * 0.15, 2.0, 50.0)
func (s *Store) ComputeStats(pupIDX string, level int) ComputedStats {
	if level < 1 {
		level = 1
	}
	var cfg *SpeciesConfig
	if s != nil {
		cfg = s.Species[strings.ToLower(strings.TrimSpace(pupIDX))]
	}
	if cfg == nil {
		cfg = DefaultSpecies(pupIDX)
	}
	lp := cfg.paramForLevel(level)

	minD := lp.Strength
	if minD < 1 {
		minD = 1
	}
	maxD := int(math.Round(float64(minD) * 1.25))
	if maxD < minD+2 {
		maxD = minD + 2
	}
	def := lp.Constitution
	if def < 1 {
		def = 1
	}
	mDef := lp.MentalPower
	if mDef < 1 {
		mDef = 1
	}
	hitRate := lp.Dexterity
	if hitRate < 1 {
		hitRate = 1
	}
	evasion := lp.Dexterity
	if evasion < 1 {
		evasion = 1
	}
	crit := 2.0 + float64(lp.Dexterity)*0.15
	if crit > 50.0 {
		crit = 50.0
	}

	atkRange := cfg.AttackRange
	if atkRange <= 0 {
		atkRange = 75
	}
	atkSpeed := cfg.AttackSpeedMs
	if atkSpeed < 400 {
		atkSpeed = 1600
	}
	hpRegen := cfg.HPRegen
	if hpRegen < 1 {
		hpRegen = 5
	}
	spRegen := cfg.SPRegen
	if spRegen < 1 {
		spRegen = 2
	}

	return ComputedStats{
		Role:          cfg.Role,
		Strength:      lp.Strength,
		Constitution:  lp.Constitution,
		Intelligence:  lp.Intelligence,
		Dexterity:     lp.Dexterity,
		MentalPower:   lp.MentalPower,
		MaxHP:         lp.MaxHP,
		MaxSP:         lp.MaxSP,
		MinDmg:        minD,
		MaxDmg:        maxD,
		Def:           def,
		MDef:          mDef,
		HitRate:       hitRate,
		Evasion:       evasion,
		CritRate:      math.Round(crit*100) / 100,
		AttackRange:   atkRange,
		AttackSpeedMs: atkSpeed,
		HPRegen:       hpRegen,
		SPRegen:       spRegen,
	}
}

// NextExpForLevel returns the EXP needed to advance from level to level+1 (0 at/above maxLevel).
func (s *Store) NextExpForLevel(level, maxLevel int) uint64 {
	if level < 1 {
		level = 1
	}
	if maxLevel > 0 && level >= maxLevel {
		return 0
	}
	if s != nil {
		if v, ok := s.ExpByLevel[level]; ok {
			return v
		}
	}
	return uint64(10 + level*level*15)
}
