package wtclient

import (
	"math"
	"testing"
	"time"

	"wt-tactical-map/internal/offlinedata"
)

func TestPullupWarning_CanopyAdvancesForestPullupAndZeroOverRunwayWater(t *testing.T) {
	mapInfo := map[string]any{
		"map_min": []any{-10000.0, -10000.0},
		"map_max": []any{10000.0, 10000.0},
	}
	objects := []map[string]any{
		{"role": "player", "x": 0.5, "y": 0.5},
	}
	spec := &offlinedata.AircraftSpec{
		ModelKey:      "f_16c",
		Category:      "fixed_wing",
		RefPulloutG:   5.5,
		StallSpeedKmh: 200,
	}
	makeTel := func(altM, tasKmh, vy float64) map[string]any {
		tel := emptyTelemetry()
		tel["valid"] = true
		tel["vehicle_type"] = "f_16c"
		tel["altitude_m"] = altM
		tel["tas_kmh"] = tasKmh
		tel["ias_kmh"] = tasKmh
		tel["climb_mps"] = vy
		tel["heading_deg"] = 0.0
		tel["roll_deg"] = 0.0
		return tel
	}

	// Bare ground = 100m, aircraft at 235m MSL (bare AGL = 135m), diving at -65 m/s, TAS=720 km/h.
	// H_req at combat margin (1.1s) is ~129.5m:
	//   - Over bare runway / water (canopy = 0m): trueAgl = 135m > H_req (129.5m) -> NOT critical yet.
	//   - Over 24m pine forest (canopy = 24m): effective ground = 124m, trueAgl = 111m <= H_req -> CRITICAL pull-up!
	t0 := time.Unix(1700500000, 0)

	ftRunway := NewFlightTracker()
	telRunway := makeTel(235.0, 720.0, -65.0)
	ftRunway.EnrichTelemetryWithContext(telRunway, nil, nil, SubModeAir, "m_canopy_1", t0, &FlightTerrainContext{
		QueryElevation:    func(wx, wz float64) (float64, bool) { return 100.0, true },
		QueryCanopyHeight: func(wx, wz float64) (float64, bool) { return 0.0, true },
		MapInfo:           mapInfo,
		Objects:           objects,
		AircraftSpec:      spec,
		Config:            FlightConfig{PullupAlertMode: "combat", PullupMarginSec: 1.1},
	})
	if telRunway["pullup_risk"] != false {
		t.Fatalf("expected no critical pullup over 0m runway/water at 135m AGL, got risk=%v reason=%v",
			telRunway["pullup_risk"], telRunway["pullup_reason"])
	}

	ftForest := NewFlightTracker()
	telForest := makeTel(235.0, 720.0, -65.0)
	ftForest.EnrichTelemetryWithContext(telForest, nil, nil, SubModeAir, "m_canopy_2", t0, &FlightTerrainContext{
		QueryElevation:    func(wx, wz float64) (float64, bool) { return 100.0, true },
		QueryCanopyHeight: func(wx, wz float64) (float64, bool) { return 24.0, true },
		MapInfo:           mapInfo,
		Objects:           objects,
		AircraftSpec:      spec,
		Config:            FlightConfig{PullupAlertMode: "combat", PullupMarginSec: 1.1},
	})
	if telForest["pullup_risk"] != true || telForest["pullup_reason"] != "ground_dive" {
		t.Fatalf("expected critical pullup over 24m forest (effective AGL 111m), got risk=%v reason=%v",
			telForest["pullup_risk"], telForest["pullup_reason"])
	}
	if telForest["ground_elev_m"] != 100.0 || telForest["canopy_height_m"] != 24.0 || telForest["effective_ground_elev_m"] != 124.0 {
		t.Fatalf("unexpected ground/canopy telemetry: bare=%v canopy=%v eff=%v",
			telForest["ground_elev_m"], telForest["canopy_height_m"], telForest["effective_ground_elev_m"])
	}

	// Disabling canopy in FlightConfig restores bare-terrain behavior
	ftDisabled := NewFlightTracker()
	telDisabled := makeTel(235.0, 720.0, -65.0)
	ftDisabled.EnrichTelemetryWithContext(telDisabled, nil, nil, SubModeAir, "m_canopy_3", t0, &FlightTerrainContext{
		QueryElevation:    func(wx, wz float64) (float64, bool) { return 100.0, true },
		QueryCanopyHeight: func(wx, wz float64) (float64, bool) { return 24.0, true },
		MapInfo:           mapInfo,
		Objects:           objects,
		AircraftSpec:      spec,
		Config:            FlightConfig{PullupAlertMode: "combat", PullupMarginSec: 1.1, PullupCanopyDisabled: true},
	})
	if telDisabled["pullup_risk"] != false || telDisabled["canopy_height_m"] != 0.0 {
		t.Fatalf("expected PullupCanopyDisabled to ignore 24m canopy, got risk=%v canopy=%v",
			telDisabled["pullup_risk"], telDisabled["canopy_height_m"])
	}
}

// TestCCIP_CCRP_StrictlyIgnoresCanopyHeight is the mandatory isolation regression test:
// even with a uniform 25m canopy grid active in OfflineStore, both CCRP (manual target) and
// CCIP (forward impact) bomb trajectory solving MUST strictly use bareTerrainElev (120m).
func TestCCIP_CCRP_StrictlyIgnoresCanopyHeight(t *testing.T) {
	st := loadTestOfflineStore(t)
	meta := offlinedata.TerrainMapEntry{
		LevelID:      "iso_test_map",
		GridW:        4,
		GridH:        4,
		WorldMinX:    -32768,
		WorldMinZ:    -32768,
		WorldMaxX:    32768,
		WorldMaxZ:    32768,
		MinHM:        0,
		MaxHM:        200,
		WaterLevelM:  0,
		CanopyW:      4,
		CanopyH:      4,
		CanopyScaleM: 0.25,
	}
	// Uniform 120.0m bare terrain (120 / 200 * 65535 = 39321)
	bare := make([]uint16, 16)
	for i := range bare {
		bare[i] = 39321
	}
	if !st.SetActiveTerrainGrid(meta, bare) {
		t.Fatalf("SetActiveTerrainGrid failed")
	}
	defer st.UnloadTerrain()

	mapInfo := map[string]any{
		"map_min": []any{-32768.0, -32768.0},
		"map_max": []any{32768.0, 32768.0},
	}
	tel := map[string]any{
		"valid":        true,
		"vehicle_type": "a_20g",
		"altitude_m":   2500.0,
		"tas_kmh":      520.0,
		"climb_mps":    -5.0,
		"heading_deg":  0.0,
	}
	objects := []map[string]any{
		{"role": "player", "x": 0.5, "y": 0.5},
	}

	mx, my := 0.5, 0.45
	// Baseline without canopy (pure bare terrain = 120m)
	ccrpBase := ComputeBombingGuidance(BombingEvalInput{
		OfflineStore: st,
		Config:       BombingConfig{Enabled: true, SelectedBombID: "us_500lb_mk_82_ldgp", ManualTargetX: &mx, ManualTargetY: &my},
		Telemetry:    tel,
		MapInfo:      mapInfo,
		Objects:      objects,
	})
	ccipBase := ComputeBombingGuidance(BombingEvalInput{
		OfflineStore: st,
		Config:       BombingConfig{Enabled: true, SelectedBombID: "us_500lb_mk_82_ldgp"},
		Telemetry:    tel,
		MapInfo:      mapInfo,
		Objects:      objects,
	})
	if ccrpBase == nil || !ccrpBase.Valid || ccipBase == nil || !ccipBase.Valid {
		t.Fatalf("expected valid baseline bombing guidance: ccrp=%+v ccip=%+v", ccrpBase, ccipBase)
	}

	// Inject uniform 25.0m canopy grid (100 * 0.25m = 25.0m)
	canopy := make([]uint8, 16)
	for i := range canopy {
		canopy[i] = 100
	}
	if !st.SetActiveCanopyGrid(meta, canopy) {
		t.Fatalf("SetActiveCanopyGrid failed")
	}
	if c, ok := st.QueryCanopyHeight(0, 0); !ok || math.Abs(c-25.0) > 0.01 {
		t.Fatalf("expected 25.0m canopy active in store, got %.2f (ok=%v)", c, ok)
	}

	ccrpWithCanopy := ComputeBombingGuidance(BombingEvalInput{
		OfflineStore: st,
		Config:       BombingConfig{Enabled: true, SelectedBombID: "us_500lb_mk_82_ldgp", ManualTargetX: &mx, ManualTargetY: &my},
		Telemetry:    tel,
		MapInfo:      mapInfo,
		Objects:      objects,
	})
	ccipWithCanopy := ComputeBombingGuidance(BombingEvalInput{
		OfflineStore: st,
		Config:       BombingConfig{Enabled: true, SelectedBombID: "us_500lb_mk_82_ldgp"},
		Telemetry:    tel,
		MapInfo:      mapInfo,
		Objects:      objects,
	})
	if ccrpWithCanopy == nil || !ccrpWithCanopy.Valid || ccipWithCanopy == nil || !ccipWithCanopy.Valid {
		t.Fatalf("expected valid bombing guidance with canopy")
	}

	if math.Abs(ccrpWithCanopy.TargetElevM-120.0) > 0.2 {
		t.Fatalf("CCRP TargetElevM polluted by canopy! got %.2f, want ~120.0", ccrpWithCanopy.TargetElevM)
	}
	if math.Abs(ccipWithCanopy.TargetElevM-120.0) > 0.2 {
		t.Fatalf("CCIP TargetElevM polluted by canopy! got %.2f, want ~120.0", ccipWithCanopy.TargetElevM)
	}
	if ccrpWithCanopy.DropRangeM != ccrpBase.DropRangeM {
		t.Fatalf("CCRP DropRangeM changed with canopy: base=%.2f with_canopy=%.2f", ccrpBase.DropRangeM, ccrpWithCanopy.DropRangeM)
	}
	if ccipWithCanopy.DropRangeM != ccipBase.DropRangeM {
		t.Fatalf("CCIP DropRangeM changed with canopy: base=%.2f with_canopy=%.2f", ccipBase.DropRangeM, ccipWithCanopy.DropRangeM)
	}
}
