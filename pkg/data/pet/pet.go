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

// BaseStats holds level-1 attributes for a pet species.
type BaseStats struct {
	MaxHP         int     `json:"maxHp"`
	MaxSP         int     `json:"maxSp"`
	MinDmg        int     `json:"minDmg"`
	MaxDmg        int     `json:"maxDmg"`
	Def           int     `json:"def"`
	MDef          int     `json:"mDef"`
	HitRate       int     `json:"hitRate"`
	Evasion       int     `json:"evasion"`
	CritRate      float64 `json:"critRate"`
	AttackRange   int32   `json:"attackRange"`
	AttackSpeedMs int     `json:"attackSpeedMs"`
	HPRegen       int     `json:"hpRegen"`
	SPRegen       int     `json:"spRegen"`
}

// PerLevelStats holds per-level stat growth for a pet species.
type PerLevelStats struct {
	MaxHP    float64 `json:"maxHp"`
	MaxSP    float64 `json:"maxSp"`
	MinDmg   float64 `json:"minDmg"`
	MaxDmg   float64 `json:"maxDmg"`
	Def      float64 `json:"def"`
	MDef     float64 `json:"mDef"`
	HitRate  float64 `json:"hitRate"`
	Evasion  float64 `json:"evasion"`
	CritRate float64 `json:"critRate"`
}

// SpeciesConfig holds the full JSON configuration for one PupIDX.
type SpeciesConfig struct {
	PupIDX   string        `json:"pupIdx"`
	Role     string        `json:"role"`
	Base     BaseStats     `json:"base"`
	PerLevel PerLevelStats `json:"perLevel"`
}

// ComputedStats holds the resolved stats for a pet at a given level.
type ComputedStats struct {
	Role          string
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
	return &SpeciesConfig{
		PupIDX: pupIDX,
		Role:   "Equilibrado",
		Base: BaseStats{
			MaxHP:         150,
			MaxSP:         50,
			MinDmg:        10,
			MaxDmg:        15,
			Def:           10,
			MDef:          8,
			HitRate:       85,
			Evasion:       10,
			CritRate:      5.0,
			AttackRange:   75,
			AttackSpeedMs: 1600,
			HPRegen:       5,
			SPRegen:       2,
		},
		PerLevel: PerLevelStats{
			MaxHP:    24,
			MaxSP:    5,
			MinDmg:   3.0,
			MaxDmg:   4.0,
			Def:      2.5,
			MDef:     2.0,
			HitRate:  2.0,
			Evasion:  1.0,
			CritRate: 0.15,
		},
	}
}

// ComputeStats calculates effective pet stats at the given level (>= 1).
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
	lv := float64(level - 1)
	crit := cfg.Base.CritRate + cfg.PerLevel.CritRate*lv
	if crit > 75.0 {
		crit = 75.0
	}
	minD := cfg.Base.MinDmg + int(math.Round(cfg.PerLevel.MinDmg*lv))
	maxD := cfg.Base.MaxDmg + int(math.Round(cfg.PerLevel.MaxDmg*lv))
	if maxD < minD {
		maxD = minD
	}
	atkRange := cfg.Base.AttackRange
	if atkRange <= 0 {
		atkRange = 75
	}
	atkSpeed := cfg.Base.AttackSpeedMs
	if atkSpeed < 400 {
		atkSpeed = 1600
	}
	return ComputedStats{
		Role:          cfg.Role,
		MaxHP:         cfg.Base.MaxHP + int(math.Round(cfg.PerLevel.MaxHP*lv)),
		MaxSP:         cfg.Base.MaxSP + int(math.Round(cfg.PerLevel.MaxSP*lv)),
		MinDmg:        minD,
		MaxDmg:        maxD,
		Def:           cfg.Base.Def + int(math.Round(cfg.PerLevel.Def*lv)),
		MDef:          cfg.Base.MDef + int(math.Round(cfg.PerLevel.MDef*lv)),
		HitRate:       cfg.Base.HitRate + int(math.Round(cfg.PerLevel.HitRate*lv)),
		Evasion:       cfg.Base.Evasion + int(math.Round(cfg.PerLevel.Evasion*lv)),
		CritRate:      math.Round(crit*100) / 100,
		AttackRange:   atkRange,
		AttackSpeedMs: atkSpeed,
		HPRegen:       cfg.Base.HPRegen,
		SPRegen:       cfg.Base.SPRegen,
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
