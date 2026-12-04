package wtclient

import (
	"math"
	"testing"
	"time"
)

func TestFlightTrackerFuelBurnAndRefuelReset(t *testing.T) {
	ft := NewFlightTracker()
	t0 := time.Unix(1700000000, 0)

	tel := emptyTelemetry()
	tel["valid"] = true
	tel["vehicle_type"] = "f_16c"
	tel["fuel_kg"] = 2000.0
	tel["fuel_max_kg"] = 3000.0
	tel["fuel_pct"] = 66.7
	tel["altitude_m"] = 2500.0
	tel["ias_kmh"] = 650

	ft.EnrichTelemetry(tel, nil, nil, SubModeAir, "m1", t0)
	if tel["fuel_rem_sec"] != nil {
		t.Fatalf("expected nil fuel_rem_sec on initial sample, got %v", tel["fuel_rem_sec"])
	}

	// 10s later burned 20kg => ~2 kg/s => 1980 / 2 = 990s
	tel2 := emptyTelemetry()
	tel2["valid"] = true
	tel2["vehicle_type"] = "f_16c"
	tel2["fuel_kg"] = 1980.0
	tel2["fuel_max_kg"] = 3000.0
	tel2["fuel_pct"] = 66.0
	tel2["altitude_m"] = 2500.0
	tel2["ias_kmh"] = 650
	ft.EnrichTelemetry(tel2, nil, nil, SubModeAir, "m1", t0.Add(10*time.Second))

	rem, ok := toInt(tel2["fuel_rem_sec"])
	if !ok || rem < 950 || rem > 1030 {
		t.Fatalf("expected fuel_rem_sec ~990, got %v", tel2["fuel_rem_sec"])
	}

	// Low remaining fuel (< 180s) should trigger fuel_low even if pct > 15%
	tel3 := emptyTelemetry()
	tel3["valid"] = true
	tel3["vehicle_type"] = "f_16c"
	tel3["fuel_kg"] = 200.0
	tel3["fuel_max_kg"] = 1000.0
	tel3["fuel_pct"] = 20.0
	ft.EnrichTelemetry(tel3, nil, nil, SubModeAir, "m1", t0.Add(20*time.Second))
	if tel3["fuel_low"] != true {
		t.Fatalf("expected fuel_low=true when remaining time <= 180s, rem=%v", tel3["fuel_rem_sec"])
	}

	// Refuel (+1000kg) should reset burn estimate
	tel4 := emptyTelemetry()
	tel4["valid"] = true
	tel4["vehicle_type"] = "f_16c"
	tel4["fuel_kg"] = 1200.0
	tel4["fuel_max_kg"] = 1000.0
	tel4["fuel_pct"] = 100.0
	ft.EnrichTelemetry(tel4, nil, nil, SubModeAir, "m1", t0.Add(25*time.Second))
	if tel4["fuel_rem_sec"] != nil {
		t.Fatalf("expected fuel_rem_sec reset to nil after refuel, got %v", tel4["fuel_rem_sec"])
	}
}

func TestFlightTrackerOverheatDurationAndLevels(t *testing.T) {
	ft := NewFlightTracker()
	t0 := time.Unix(1700000100, 0)

	tel := emptyTelemetry()
	tel["valid"] = true
	tel["vehicle_type"] = "bf_109"
	tel["water_temp_c"] = 109.0
	tel["engine_overheat"] = true

	ft.EnrichTelemetry(tel, nil, nil, SubModeAir, "m2", t0)
	if tel["overheat_level"] != "warn" {
		t.Fatalf("expected initial overheat_level=warn, got %v", tel["overheat_level"])
	}

	// 9s later still overheating => critical
	tel2 := emptyTelemetry()
	tel2["valid"] = true
	tel2["vehicle_type"] = "bf_109"
	tel2["water_temp_c"] = 110.0
	tel2["engine_overheat"] = true
	ft.EnrichTelemetry(tel2, nil, nil, SubModeAir, "m2", t0.Add(9*time.Second))
	if tel2["overheat_level"] != "critical" {
		t.Fatalf("expected overheat_level=critical after 9s, got %v", tel2["overheat_level"])
	}
	if sec, _ := toInt(tel2["overheat_sec"]); sec != 9 {
		t.Fatalf("expected overheat_sec=9, got %v", tel2["overheat_sec"])
	}

	// Cooled down
	tel3 := emptyTelemetry()
	tel3["valid"] = true
	tel3["vehicle_type"] = "bf_109"
	tel3["water_temp_c"] = 90.0
	tel3["engine_overheat"] = false
	ft.EnrichTelemetry(tel3, nil, nil, SubModeAir, "m2", t0.Add(15*time.Second))
	if tel3["overheat_level"] != "none" || tel3["overheat_sec"] != 0 {
		t.Fatalf("expected overheat cleared, got level=%v sec=%v", tel3["overheat_level"], tel3["overheat_sec"])
	}
}

func TestFlightTrackerSafetyRisks(t *testing.T) {
	ft := NewFlightTracker()
	t0 := time.Unix(1700000200, 0)

	// Runway roll (alt <= 35m): should NOT trigger stall
	telRunway := emptyTelemetry()
	telRunway["valid"] = true
	telRunway["vehicle_type"] = "su_25"
	telRunway["altitude_m"] = 20.0
	telRunway["ias_kmh"] = 110
	telRunway["climb_mps"] = 0.0
	ft.EnrichTelemetry(telRunway, map[string]any{"radio_altitude": 10.0}, map[string]any{"AoA, deg": 16.0}, SubModeAir, "m3", t0)
	if telRunway["stall_risk"] != false {
		t.Fatalf("expected no stall_risk on runway roll")
	}

	// Airborne high AoA low speed => stall_risk
	telStall := emptyTelemetry()
	telStall["valid"] = true
	telStall["vehicle_type"] = "su_25"
	telStall["altitude_m"] = 400.0
	telStall["ias_kmh"] = 210
	telStall["climb_mps"] = -5.0
	ft.EnrichTelemetry(telStall, map[string]any{"radio_altitude": 350.0}, map[string]any{"AoA, deg": 18.5}, SubModeAir, "m3", t0.Add(2*time.Second))
	if telStall["stall_risk"] != true {
		t.Fatalf("expected stall_risk=true at high AoA & low speed")
	}

	// Low altitude high sink rate => pullup_risk
	telPull := emptyTelemetry()
	telPull["valid"] = true
	telPull["vehicle_type"] = "su_25"
	telPull["altitude_m"] = 180.0
	telPull["ias_kmh"] = 580
	telPull["climb_mps"] = -45.0
	ft.EnrichTelemetry(telPull, map[string]any{"radio_altitude": 150.0}, nil, SubModeAir, "m3", t0.Add(4*time.Second))
	if telPull["pullup_risk"] != true {
		t.Fatalf("expected pullup_risk=true at 150m AGL, -45 m/s")
	}

	// Overspeed Mach >= 0.96
	telOver := emptyTelemetry()
	telOver["valid"] = true
	telOver["vehicle_type"] = "f_16c"
	telOver["altitude_m"] = 1200.0
	telOver["ias_kmh"] = 1220
	telOver["mach"] = 1.02
	telOver["climb_mps"] = 0.0
	ft.EnrichTelemetry(telOver, nil, nil, SubModeAir, "m3", t0.Add(6*time.Second))
	if telOver["overspeed_risk"] != true {
		t.Fatalf("expected overspeed_risk=true at Mach 1.02 / 1220 km/h")
	}
}

func TestComputeNearestFriendlyAirfield(t *testing.T) {
	mapInfo := map[string]any{
		"map_min": []any{-16000.0, -16000.0},
		"map_max": []any{16000.0, 16000.0},
	}
	objects := []map[string]any{
		{"role": "player", "x": 0.5, "y": 0.5},
		// Enemy airfield is closer, must be ignored
		{"role": "airfield", "type": "airfield", "color": "#FF2020", "x": 0.55, "y": 0.5},
		// Friendly airfield due North (y = 0.25 => dy = -0.25 => -8000m => bearing 0 deg)
		{"role": "airfield", "type": "airfield", "color": "#174DFF", "x": 0.5, "y": 0.25},
	}
	hdg := 90.0  // Facing East
	spd := 360.0 // 100 m/s
	af := ComputeNearestFriendlyAirfield(objects, mapInfo, &hdg, &spd)
	if af == nil {
		t.Fatalf("expected non-nil nearest friendly airfield")
	}
	if af.DistM != 8000 {
		t.Fatalf("expected dist_m=8000, got %d", af.DistM)
	}
	if af.BearingDeg != 0 {
		t.Fatalf("expected bearing_deg=0, got %d", af.BearingDeg)
	}
	if af.RelBearingDeg == nil || *af.RelBearingDeg != -90 {
		t.Fatalf("expected rel_bearing_deg=-90, got %v", af.RelBearingDeg)
	}
	if af.ETASec == nil || *af.ETASec != 80 {
		t.Fatalf("expected eta_sec=80, got %v", af.ETASec)
	}
}

func TestDangerTrackerReprojectsWrecksAcrossCASViewport(t *testing.T) {
	dt := NewDangerTracker()
	now := time.Unix(1700000300, 0)

	// Ground battle viewport: [-1000, 1000] (2km x 2km)
	groundMap := map[string]any{
		"map_min": []any{-1000.0, -1000.0},
		"map_max": []any{1000.0, 1000.0},
	}
	// Self death at normalized (0.75, 0.25) => world (+500, -500)
	x0, y0 := 0.75, 0.25
	dt.Step(now, "match_cas", groundMap, nil, nil, []SelfDeathEvent{
		{Seq: 1, X: &x0, Y: &y0, Timestamp: float64(now.Unix()), SubMode: "ground"},
	}, false)

	// Switch to CAS air viewport: [-8000, 8000] (16km x 16km)
	// World (+500, -500) => normalized ((500 - (-8000))/16000, (-500 - (-8000))/16000) = (0.53125, 0.46875)
	airMap := map[string]any{
		"map_min": []any{-8000.0, -8000.0},
		"map_max": []any{8000.0, 8000.0},
	}
	dt.Step(now.Add(1*time.Second), "match_cas", airMap, nil, nil, nil, false)
	snap := dt.Snapshot(now.Add(1 * time.Second))
	if len(snap.SelfWrecks) != 1 {
		t.Fatalf("expected 1 self wreck, got %d", len(snap.SelfWrecks))
	}
	wk := snap.SelfWrecks[0]
	if math.Abs(wk.X-0.53125) > 1e-4 || math.Abs(wk.Y-0.46875) > 1e-4 {
		t.Fatalf("expected reprojected wreck (0.53125, 0.46875), got (%v, %v)", wk.X, wk.Y)
	}
}

func TestFlightTrackerRadioAltitudeValidation(t *testing.T) {
	ft := NewFlightTracker()
	t0 := time.Unix(1700000400, 0)

	// 1. Valid low-altitude radio echo -> AGL
	telLow := emptyTelemetry()
	telLow["valid"] = true
	telLow["vehicle_type"] = "f-4s"
	telLow["altitude_m"] = 300.0
	telLow["ias_kmh"] = 620
	ft.EnrichTelemetry(telLow, map[string]any{"radio_altitude": 185.4}, nil, SubModeAir, "m4", t0)
	if telLow["radio_alt_valid"] != true || telLow["alt_source"] != "agl" || telLow["radio_alt_m"] != 185.4 {
		t.Fatalf("expected valid AGL 185.4m, got valid=%v src=%v val=%v", telLow["radio_alt_valid"], telLow["alt_source"], telLow["radio_alt_m"])
	}

	// 2. Out-of-range (>1550m) or negative -> fallback to ALT
	telHigh := emptyTelemetry()
	telHigh["valid"] = true
	telHigh["vehicle_type"] = "f-4s"
	telHigh["altitude_m"] = 4500.0
	telHigh["ias_kmh"] = 850
	ft.EnrichTelemetry(telHigh, map[string]any{"radio_altitude": 2500.0}, nil, SubModeAir, "m4", t0.Add(2*time.Second))
	if telHigh["radio_alt_valid"] != false || telHigh["alt_source"] != "alt" || telHigh["radio_alt_m"] != nil {
		t.Fatalf("expected out-of-range radio_altitude rejected -> ALT, got valid=%v src=%v val=%v", telHigh["radio_alt_valid"], telHigh["alt_source"], telHigh["radio_alt_m"])
	}

	// 3. High-altitude zero-dropout (0m echo at 4200m flying 780 km/h) -> fallback to ALT
	telZeroDrop := emptyTelemetry()
	telZeroDrop["valid"] = true
	telZeroDrop["vehicle_type"] = "f-4s"
	telZeroDrop["altitude_m"] = 4200.0
	telZeroDrop["ias_kmh"] = 780
	ft.EnrichTelemetry(telZeroDrop, map[string]any{"radio_altitude": 0.0}, nil, SubModeAir, "m4", t0.Add(4*time.Second))
	if telZeroDrop["radio_alt_valid"] != false || telZeroDrop["alt_source"] != "alt" || telZeroDrop["radio_alt_m"] != nil {
		t.Fatalf("expected high-alt zero-dropout rejected -> ALT, got valid=%v src=%v val=%v", telZeroDrop["radio_alt_valid"], telZeroDrop["alt_source"], telZeroDrop["radio_alt_m"])
	}

	// 4. Runway sit (0m at 25m MSL, 0 km/h) -> valid AGL
	telRunway := emptyTelemetry()
	telRunway["valid"] = true
	telRunway["vehicle_type"] = "f-4s"
	telRunway["altitude_m"] = 25.0
	telRunway["ias_kmh"] = 0
	ft.EnrichTelemetry(telRunway, map[string]any{"radio_altitude": 0.0}, nil, SubModeAir, "m4", t0.Add(6*time.Second))
	if telRunway["radio_alt_valid"] != true || telRunway["alt_source"] != "agl" || telRunway["radio_alt_m"] != 0.0 {
		t.Fatalf("expected runway sit AGL 0m, got valid=%v src=%v val=%v", telRunway["radio_alt_valid"], telRunway["alt_source"], telRunway["radio_alt_m"])
	}
}
