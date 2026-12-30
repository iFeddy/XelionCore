package fishing

import (
	"math/rand"
	"path/filepath"
	"testing"
)

func TestLoadFishingDataAndPureWaterMask(t *testing.T) {
	dir := filepath.Join("..", "..", "..", "data", "World", "Fishing")
	store, err := Load(dir)
	if err != nil {
		t.Fatalf("Load(%s) failed: %v", dir, err)
	}
	if store.TotalSpots < 2 {
		t.Fatalf("expected at least 2 fishing spots (Rou + RouN), got %d", store.TotalSpots)
	}
	// Enable in-memory for unit-testing geometry/loot regardless of Config.json default flag.
	store.Config.Enabled = true

	// 1. RouN deep ocean (pure water) -> TRUE
	spot, hitWater, _ := store.MatchClick("RouN", 6200, 2000)
	if spot == nil || !hitWater {
		t.Fatalf("expected RouN ocean (6200,2000) to be pure water, got spot=%v hitWater=%v", spot, hitWater)
	}

	// 2. RouN dry land / shore (6200, 5500) -> FALSE (must NOT fire as water!)
	if spot, hitWater, _ := store.MatchClick("RouN", 6200, 5500); spot != nil || hitWater {
		t.Fatalf("expected RouN dry shore (6200,5500) NOT to be pure water, got spot=%v hitWater=%v", spot, hitWater)
	}

	// 3. Rou deep ocean (6000, 500) -> TRUE
	spot, hitWater, _ = store.MatchClick("Rou", 6000, 500)
	if spot == nil || !hitWater {
		t.Fatalf("expected Rou ocean (6000,500) to be pure water, got spot=%v hitWater=%v", spot, hitWater)
	}

	// 4. Rou inland town (6400, 8200) -> FALSE
	if spot, hitWater, _ := store.MatchClick("Rou", 6400, 8200); spot != nil || hitWater {
		t.Fatalf("expected Rou inland (6400,8200) NOT to be pure water, got spot=%v hitWater=%v", spot, hitWater)
	}

	// 5. Deterministic loot roll
	rng := rand.New(rand.NewSource(42))
	rouSpot := store.SpotsByMap["rou"][0]
	entry, qty, ok := store.RollLoot(rouSpot, 1, rng)
	if !ok || entry.ItemInxName == "" || qty < entry.MinQty || qty > entry.MaxQty {
		t.Fatalf("unexpected RollLoot result: entry=%+v qty=%d ok=%v", entry, qty, ok)
	}
}

func TestPolygonAndCircleArea(t *testing.T) {
	poly := &Area2D{
		Shape: "polygon",
		Points: []Point2D{
			{X: 0, Y: 0},
			{X: 100, Y: 0},
			{X: 100, Y: 100},
			{X: 0, Y: 100},
		},
	}
	if !poly.Contains(50, 50) {
		t.Fatalf("expected (50,50) inside polygon")
	}
	if poly.Contains(150, 50) {
		t.Fatalf("expected (150,50) outside polygon")
	}

	circ := &Area2D{Shape: "circle", CenterX: 100, CenterY: 100, Radius: 50}
	if !circ.Contains(120, 120) {
		t.Fatalf("expected (120,120) inside circle")
	}
	if circ.Contains(200, 200) {
		t.Fatalf("expected (200,200) outside circle")
	}
}
