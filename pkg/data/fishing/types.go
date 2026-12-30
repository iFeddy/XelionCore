package fishing

// Config holds global fishing parameters loaded from data/World/Fishing/Config.json.
type Config struct {
	Version          int          `json:"version"`
	Enabled          bool         `json:"enabled"`
	WaterClickModal  bool         `json:"waterClickModal"`
	DefaultCastRange int32        `json:"defaultCastRange"`
	BiteMinMs        int          `json:"biteMinMs"`
	BiteMaxMs        int          `json:"biteMaxMs"`
	MaxDeltaZ        float64      `json:"maxDeltaZ"`
	Rods             []RodConfig  `json:"rods"`
	Baits            []BaitConfig `json:"baits"`
}

// RodConfig describes a fishing rod tier.
type RodConfig struct {
	ID            string `json:"id"`
	ItemInxName   string `json:"itemInxName"`
	MinLevel      int    `json:"minLevel"`
	SpeedBonusPct int    `json:"speedBonusPct"`
	RareBonusPct  int    `json:"rareBonusPct"`
}

// BaitConfig describes a bait modifier.
type BaitConfig struct {
	ID           string `json:"id"`
	ItemInxName  string `json:"itemInxName"`
	RareBonusPct int    `json:"rareBonusPct"`
	BiteSpeedPct int    `json:"biteSpeedPct"`
}

// Point2D represents a 2D map coordinate in world units.
type Point2D struct {
	X int32 `json:"x"`
	Y int32 `json:"y"`
}

// Area2D represents a 2D region supporting "rect", "circle", or "polygon".
type Area2D struct {
	Shape   string    `json:"shape"`
	MinX    int32     `json:"minX,omitempty"`
	MinY    int32     `json:"minY,omitempty"`
	MaxX    int32     `json:"maxX,omitempty"`
	MaxY    int32     `json:"maxY,omitempty"`
	CenterX int32     `json:"centerX,omitempty"`
	CenterY int32     `json:"centerY,omitempty"`
	Radius  int32     `json:"radius,omitempty"`
	Points  []Point2D `json:"points,omitempty"`
}

// WaterMask is a compact bitmask grid marking pure water cells (terrain <= waterZ && blocked in SHBD).
type WaterMask struct {
	Width      int     `json:"width"`
	Height     int     `json:"height"`
	CellSize   float64 `json:"cellSize"`
	BitsBase64 string  `json:"bitsBase64"`
	bits       []byte
}

// FishingSpot defines one fishable water/shoreline zone inside a map.
type FishingSpot struct {
	ID          string     `json:"id"`
	Name        string     `json:"name"`
	Map         string     `json:"-"`
	Enabled     bool       `json:"enabled"`
	MinLevel    int        `json:"minLevel"`
	WaterZ      float64    `json:"waterZ"`
	WaterTarget Point2D    `json:"waterTarget"`
	ShoreArea   *Area2D    `json:"shoreArea,omitempty"`
	WaterArea   *Area2D    `json:"waterArea,omitempty"`
	WaterMask   *WaterMask `json:"waterMask,omitempty"`
	LootTables  []string   `json:"lootTables"`
}

// MapSpotsFile is the per-map JSON format under data/World/Fishing/Spots/<Map>.json.
type MapSpotsFile struct {
	Map        string         `json:"map"`
	SourceNIFs []string       `json:"sourceNifs,omitempty"`
	Spots      []*FishingSpot `json:"spots"`
}

// LootEntry represents one weighted reward inside a fishing loot table.
type LootEntry struct {
	ItemInxName     string `json:"itemInxName"`
	Weight          int    `json:"weight"`
	MinQty          int    `json:"minQty"`
	MaxQty          int    `json:"maxQty"`
	MinFishingLevel int    `json:"minFishingLevel"`
	Rarity          string `json:"rarity"`
}

// LootTable is loaded from data/World/Fishing/Loot/<Table>.json.
type LootTable struct {
	ID      string      `json:"id"`
	Entries []LootEntry `json:"entries"`
}
