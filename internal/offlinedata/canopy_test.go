package offlinedata

import (
	"math"
	"path/filepath"
	"testing"
)

func TestCanopyGrid_BilinearWaterZeroAndReloadIsolation(t *testing.T) {
	baseDir := filepath.Join("..", "..")
	st := NewStore(baseDir)

	stats := st.Stats()
	if !stats.TerrainIndex.Loaded || stats.TerrainIndex.Count == 0 {
		t.Fatalf("expected terrain_index loaded, got %+v", stats.TerrainIndex)
	}
	if !stats.CanopyIndex.Loaded || stats.CanopyIndex.Count == 0 {
		t.Fatalf("expected canopy_index loaded, got %+v", stats.CanopyIndex)
	}

	// Test real canopy file load on avg_karelia_forest_a
	if !st.EnsureTerrainLoaded("avg_karelia_forest_a") {
		t.Fatalf("failed to load avg_karelia_forest_a terrain")
	}
	if !st.EnsureCanopyLoaded("avg_karelia_forest_a") {
		t.Fatalf("failed to load avg_karelia_forest_a canopy")
	}
	if !st.HasActiveCanopy() || st.ActiveCanopyLevelID() != "avg_karelia_forest_a" {
		t.Fatalf("unexpected active canopy state: has=%v id=%q", st.HasActiveCanopy(), st.ActiveCanopyLevelID())
	}

	// Synthetic bilinear + water-zero + bare-terrain isolation check
	meta := TerrainMapEntry{
		LevelID:     "synth_canopy_test",
		GridW:       4,
		GridH:       4,
		WorldMinX:   -1000,
		WorldMinZ:   -1000,
		WorldMaxX:   1000,
		WorldMaxZ:   1000,
		MinHM:       0,
		MaxHM:       200,
		WaterLevelM: 10,
		CanopyW:     2,
		CanopyH:     2,
		CanopyScaleM: 0.25,
	}
	// Bare terrain: top row (z=+1000) is 120m land, bottom row (z=-1000) is 0m submerged seabed (< waterLevel 10m)
	bare := make([]uint16, 16)
	for y := 0; y < 4; y++ {
		val := uint16(39321) // ~120m
		if y >= 2 {
			val = 0 // 0m seabed -> clamped to 10m water
		}
		for x := 0; x < 4; x++ {
			bare[y*4+x] = val
		}
	}
	if !st.SetActiveTerrainGrid(meta, bare) {
		t.Fatalf("SetActiveTerrainGrid failed")
	}
	// Canopy: top-left=0 (0m), top-right=100 (25m), bottom-left=80 (20m over water!), bottom-right=80 (20m over water!)
	canopy := []uint8{0, 100, 80, 80}
	if !st.SetActiveCanopyGrid(meta, canopy) {
		t.Fatalf("SetActiveCanopyGrid failed")
	}

	// 1. Over dry forest center-north (x=0, z=1000): bilinear between 0m and 25m = 12.5m
	cMid, okC := st.QueryCanopyHeight(0, 1000)
	if !okC || math.Abs(cMid-12.5) > 0.25 {
		t.Fatalf("expected ~12.5m canopy at (0,1000), got %.3f (ok=%v)", cMid, okC)
	}
	// 2. Over water (x=0, z=-1000): MUST force canopy to 0m
	cWater, okW := st.QueryCanopyHeight(0, -1000)
	if !okW || cWater != 0 {
		t.Fatalf("expected 0m canopy over water, got %.3f (ok=%v)", cWater, okW)
	}
	// 3. Bare QueryElevation MUST NOT include canopy
	bareLand, okB := st.QueryElevation(1000, 1000)
	if !okB || math.Abs(bareLand-120.0) > 0.1 {
		t.Fatalf("expected pure bare terrain ~120.0m, got %.3f", bareLand)
	}
	// 4. QueryEffectivePullupElevation returns bare + canopy
	b, c, eff, okE := st.QueryEffectivePullupElevation(1000, 1000)
	if !okE || math.Abs(c-25.0) > 0.1 || math.Abs(eff-(b+25.0)) > 0.1 {
		t.Fatalf("expected effective ~145m (120+25), got bare=%.2f canopy=%.2f eff=%.2f", b, c, eff)
	}

	// 5. Missing canopy file degrades gracefully
	if st.EnsureCanopyLoaded("nonexistent_map_xyz") {
		t.Fatalf("expected false for missing canopy map")
	}
	if st.HasActiveCanopy() {
		t.Fatalf("expected active canopy cleared after failed load")
	}

	// 6. Reload clears active canopy
	st.SetActiveCanopyGrid(meta, canopy)
	st.Reload()
	if st.HasActiveCanopy() {
		t.Fatalf("expected Reload to clear active canopy")
	}
}
