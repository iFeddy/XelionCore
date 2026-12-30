package fishing

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
)

// Store holds all fishing configuration, per-map spots and loot tables in RAM.
type Store struct {
	Config     Config
	SpotsByMap map[string][]*FishingSpot // key: strings.ToLower(mapName)
	LootTables map[string]*LootTable     // key: table ID
	TotalSpots int
}

// Contains reports whether world coordinate (x, y) falls inside the area.
func (a *Area2D) Contains(x, y int32) bool {
	if a == nil {
		return false
	}
	switch strings.ToLower(a.Shape) {
	case "rect":
		return x >= a.MinX && x <= a.MaxX && y >= a.MinY && y <= a.MaxY
	case "circle":
		dx := int64(x - a.CenterX)
		dy := int64(y - a.CenterY)
		r := int64(a.Radius)
		return dx*dx+dy*dy <= r*r
	case "polygon":
		return pointInPolygon(x, y, a.Points)
	default:
		return false
	}
}

func pointInPolygon(x, y int32, pts []Point2D) bool {
	n := len(pts)
	if n < 3 {
		return false
	}
	inside := false
	px, py := float64(x), float64(y)
	j := n - 1
	for i := 0; i < n; i++ {
		xi, yi := float64(pts[i].X), float64(pts[i].Y)
		xj, yj := float64(pts[j].X), float64(pts[j].Y)
		if ((yi > py) != (yj > py)) && (px < (xj-xi)*(py-yi)/(yj-yi)+xi) {
			inside = !inside
		}
		j = i
	}
	return inside
}

func validateArea(a *Area2D, label string) error {
	if a == nil {
		return nil
	}
	switch strings.ToLower(a.Shape) {
	case "rect":
		if a.MinX > a.MaxX || a.MinY > a.MaxY {
			return fmt.Errorf("%s: rect bounds inverted", label)
		}
	case "circle":
		if a.Radius <= 0 {
			return fmt.Errorf("%s: circle radius must be > 0", label)
		}
	case "polygon":
		if len(a.Points) < 3 {
			return fmt.Errorf("%s: polygon requires at least 3 points", label)
		}
	default:
		return fmt.Errorf("%s: unsupported shape %q", label, a.Shape)
	}
	return nil
}

// Load reads Config.json, Loot/*.json and Spots/*.json from baseDir (e.g. data/World/Fishing).
func Load(baseDir string) (*Store, error) {
	store := &Store{
		SpotsByMap: make(map[string][]*FishingSpot),
		LootTables: make(map[string]*LootTable),
	}

	// 1. Config.json
	cfgPath := filepath.Join(baseDir, "Config.json")
	cfgRaw, err := os.ReadFile(cfgPath)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", cfgPath, err)
	}
	if err := json.Unmarshal(cfgRaw, &store.Config); err != nil {
		return nil, fmt.Errorf("parse %s: %w", cfgPath, err)
	}

	// 2. Loot/*.json
	lootDir := filepath.Join(baseDir, "Loot")
	lootEntries, err := os.ReadDir(lootDir)
	if err != nil {
		return nil, fmt.Errorf("read loot dir %s: %w", lootDir, err)
	}
	for _, de := range lootEntries {
		if de.IsDir() || !strings.HasSuffix(strings.ToLower(de.Name()), ".json") {
			continue
		}
		lp := filepath.Join(lootDir, de.Name())
		raw, err := os.ReadFile(lp)
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", lp, err)
		}
		var lt LootTable
		if err := json.Unmarshal(raw, &lt); err != nil {
			return nil, fmt.Errorf("parse %s: %w", lp, err)
		}
		if lt.ID == "" {
			return nil, fmt.Errorf("%s: missing loot table id", lp)
		}
		if _, dup := store.LootTables[lt.ID]; dup {
			return nil, fmt.Errorf("%s: duplicate loot table id %q", lp, lt.ID)
		}
		for idx, e := range lt.Entries {
			if e.Weight <= 0 {
				return nil, fmt.Errorf("%s: entry[%d] (%s) weight must be > 0", lp, idx, e.ItemInxName)
			}
			if e.MinQty <= 0 || e.MaxQty < e.MinQty {
				return nil, fmt.Errorf("%s: entry[%d] (%s) invalid qty [%d..%d]", lp, idx, e.ItemInxName, e.MinQty, e.MaxQty)
			}
		}
		store.LootTables[lt.ID] = &lt
	}

	// 3. Spots/*.json
	spotsDir := filepath.Join(baseDir, "Spots")
	spotEntries, err := os.ReadDir(spotsDir)
	if err != nil {
		return nil, fmt.Errorf("read spots dir %s: %w", spotsDir, err)
	}
	seenSpotIDs := make(map[string]bool)
	for _, de := range spotEntries {
		if de.IsDir() || !strings.HasSuffix(strings.ToLower(de.Name()), ".json") {
			continue
		}
		sp := filepath.Join(spotsDir, de.Name())
		raw, err := os.ReadFile(sp)
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", sp, err)
		}
		var mf MapSpotsFile
		if err := json.Unmarshal(raw, &mf); err != nil {
			return nil, fmt.Errorf("parse %s: %w", sp, err)
		}
		if mf.Map == "" {
			return nil, fmt.Errorf("%s: missing map name", sp)
		}
		mapKey := strings.ToLower(strings.TrimSpace(mf.Map))
		for _, spot := range mf.Spots {
			if spot == nil || spot.ID == "" {
				return nil, fmt.Errorf("%s: spot missing id", sp)
			}
			if seenSpotIDs[spot.ID] {
				return nil, fmt.Errorf("%s: duplicate spot id %q", sp, spot.ID)
			}
			seenSpotIDs[spot.ID] = true
			spot.Map = mf.Map
			if spot.ShoreArea == nil && spot.WaterArea == nil && spot.WaterMask == nil {
				return nil, fmt.Errorf("%s: spot %q must define shoreArea, waterArea or waterMask", sp, spot.ID)
			}
			if spot.WaterMask != nil {
				if spot.WaterMask.Width <= 0 || spot.WaterMask.Height <= 0 || spot.WaterMask.CellSize <= 0 {
					return nil, fmt.Errorf("%s: spot %q invalid waterMask dimensions", sp, spot.ID)
				}
				decoded, err := base64.StdEncoding.DecodeString(spot.WaterMask.BitsBase64)
				if err != nil {
					return nil, fmt.Errorf("%s: spot %q decode waterMask: %w", sp, spot.ID, err)
				}
				needBytes := (spot.WaterMask.Width*spot.WaterMask.Height + 7) / 8
				if len(decoded) < needBytes {
					return nil, fmt.Errorf("%s: spot %q waterMask too short (%d < %d)", sp, spot.ID, len(decoded), needBytes)
				}
				spot.WaterMask.bits = decoded
			}
			if err := validateArea(spot.ShoreArea, sp+":"+spot.ID+".shoreArea"); err != nil {
				return nil, err
			}
			if err := validateArea(spot.WaterArea, sp+":"+spot.ID+".waterArea"); err != nil {
				return nil, err
			}
			for _, ltID := range spot.LootTables {
				if _, ok := store.LootTables[ltID]; !ok {
					return nil, fmt.Errorf("%s: spot %q references unknown loot table %q", sp, spot.ID, ltID)
				}
			}
			store.SpotsByMap[mapKey] = append(store.SpotsByMap[mapKey], spot)
			store.TotalSpots++
		}
	}

	return store, nil
}

// ContainsPureWater reports whether world point (x, y) lies on a pure water cell (excluding land/bridges/piers).
func (sp *FishingSpot) ContainsPureWater(x, y float64) bool {
	if sp == nil || !sp.Enabled {
		return false
	}
	if sp.WaterMask != nil && len(sp.WaterMask.bits) > 0 {
		gx := int(math.Round(x / sp.WaterMask.CellSize))
		gy := int(math.Round(y / sp.WaterMask.CellSize))
		if gx < 0 || gy < 0 || gx >= sp.WaterMask.Width || gy >= sp.WaterMask.Height {
			return false
		}
		idx := gy*sp.WaterMask.Width + gx
		return (sp.WaterMask.bits[idx>>3] & (1 << uint(idx&7))) != 0
	}
	if sp.WaterArea != nil {
		return sp.WaterArea.Contains(int32(math.Round(x)), int32(math.Round(y)))
	}
	return false
}

// SpotsForMap returns all enabled fishing spots configured for mapName.
func (s *Store) SpotsForMap(mapName string) []*FishingSpot {
	if s == nil || !s.Config.Enabled {
		return nil
	}
	return s.SpotsByMap[strings.ToLower(strings.TrimSpace(mapName))]
}

// MatchClick checks if world coordinate (x, y) on mapName hits any enabled fishing spot's water or shore area.
func (s *Store) MatchClick(mapName string, x, y int32) (spot *FishingSpot, hitWater bool, hitShore bool) {
	if s == nil || !s.Config.Enabled {
		return nil, false, false
	}
	spots := s.SpotsByMap[strings.ToLower(strings.TrimSpace(mapName))]
	for _, sp := range spots {
		if !sp.Enabled {
			continue
		}
		w := sp.ContainsPureWater(float64(x), float64(y))
		sh := sp.ShoreArea != nil && sp.ShoreArea.Contains(x, y)
		if w || sh {
			return sp, w, sh
		}
	}
	return nil, false, false
}

// RollLoot picks one weighted reward from the spot's configured loot tables.
func (s *Store) RollLoot(spot *FishingSpot, fishingLevel int, rng *rand.Rand) (LootEntry, int, bool) {
	if s == nil || spot == nil {
		return LootEntry{}, 0, false
	}
	if rng == nil {
		rng = rand.New(rand.NewSource(1))
	}
	var pool []LootEntry
	totalWeight := 0
	for _, ltID := range spot.LootTables {
		lt, ok := s.LootTables[ltID]
		if !ok {
			continue
		}
		for _, e := range lt.Entries {
			if fishingLevel >= e.MinFishingLevel {
				pool = append(pool, e)
				totalWeight += e.Weight
			}
		}
	}
	if len(pool) == 0 || totalWeight <= 0 {
		return LootEntry{}, 0, false
	}
	roll := rng.Intn(totalWeight)
	acc := 0
	for _, e := range pool {
		acc += e.Weight
		if roll < acc {
			qty := e.MinQty
			if e.MaxQty > e.MinQty {
				qty += rng.Intn(e.MaxQty - e.MinQty + 1)
			}
			return e, qty, true
		}
	}
	last := pool[len(pool)-1]
	return last, last.MinQty, true
}
