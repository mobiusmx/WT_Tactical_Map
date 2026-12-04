package store

import "testing"

func TestDetectBattleLayout(t *testing.T) {
	entry := map[string]any{
		"physical_hints": []any{
			map[string]any{"grid_size": []any{4096.0, 4096.0}},
			map[string]any{"grid_size": []any{1700.0, 1700.0}},
		},
		"workbench_meta": map[string]any{
			"layouts": []any{
				map[string]any{"id": "eastern_europe_dom", "name": "三点占领", "postfix": "_Dom"},
				map[string]any{"id": "european_province_dom", "name": "三点占领 · 大东欧", "postfix": "_Dom"},
				map[string]any{"id": "eastern_europe_bttl", "name": "双基地战斗", "postfix": "_Bttl"},
				map[string]any{"id": "eastern_europe_conq1", "name": "单点争夺 1", "postfix": "_Conq1"},
			},
		},
	}

	// 1. Compact Domination (3 caps + 1700m grid)
	layDom := DetectBattleLayout(
		map[string]any{"grid_size": []any{1700.0, 1700.0}},
		[]map[string]any{
			{"role": "capture_zone", "x": 0.3, "y": 0.5},
			{"role": "capture_zone", "x": 0.5, "y": 0.5},
			{"role": "capture_zone", "x": 0.7, "y": 0.5},
		},
		entry,
	)
	if layDom.Mode != "domination" || layDom.ScaleVariant != "compact" || layDom.LayoutID != "eastern_europe_dom" {
		t.Fatalf("expected compact domination eastern_europe_dom, got %+v", layDom)
	}

	// 2. Large Domination (3 caps + 4096m grid)
	layLarge := DetectBattleLayout(
		map[string]any{"grid_size": []any{4096.0, 4096.0}},
		[]map[string]any{
			{"role": "capture_zone", "x": 0.3, "y": 0.5},
			{"role": "capture_zone", "x": 0.5, "y": 0.5},
			{"role": "capture_zone", "x": 0.7, "y": 0.5},
		},
		entry,
	)
	if layLarge.Mode != "domination" || layLarge.ScaleVariant != "large" || layLarge.LayoutID != "european_province_dom" {
		t.Fatalf("expected large domination european_province_dom, got %+v", layLarge)
	}

	// 3. Battle (2 caps)
	layBttl := DetectBattleLayout(
		map[string]any{"grid_size": []any{1700.0, 1700.0}},
		[]map[string]any{
			{"role": "capture_zone", "x": 0.5, "y": 0.3},
			{"role": "capture_zone", "x": 0.5, "y": 0.7},
		},
		entry,
	)
	if layBttl.Mode != "battle" || layBttl.LayoutID != "eastern_europe_bttl" {
		t.Fatalf("expected battle eastern_europe_bttl, got %+v", layBttl)
	}

	// 4. Conquest (1 cap)
	layConq := DetectBattleLayout(
		map[string]any{"grid_size": []any{1700.0, 1700.0}},
		[]map[string]any{
			{"role": "capture_zone", "x": 0.25, "y": 0.5},
		},
		entry,
	)
	if layConq.Mode != "conquest" || layConq.LayoutID != "eastern_europe_conq1" {
		t.Fatalf("expected conquest eastern_europe_conq1, got %+v", layConq)
	}
}
