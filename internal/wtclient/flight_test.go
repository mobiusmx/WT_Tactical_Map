package wtclient

import (
	"math"
	"testing"
	"time"

	"wt-tactical-map/internal/offlinedata"
)

func TestFlightTrackerFuelBurnAndRefuelReset(t *testing.T) {
	ft := NewFlightTracker()
	t0 := time.Unix(1700000000, 0)

	makeJetTel := func(fuelKg, maxKg float64) map[string]any {
		tel := emptyTelemetry()
		tel["valid"] = true
		tel["vehicle_type"] = "f_16c"
		tel["fuel_kg"] = fuelKg
		tel["fuel_max_kg"] = maxKg
		tel["fuel_pct"] = (fuelKg / maxKg) * 100.0
		tel["altitude_m"] = 2500.0
		tel["ias_kmh"] = 650.0
		return tel
	}

	// Initial sample + airborne arming (>= 2s) + 25s sliding burn window + 45s spawn protection
	ft.EnrichTelemetry(makeJetTel(2000.0, 3000.0), nil, map[string]any{"gear, %": 0.0}, SubModeAir, "m1", t0)
	if tel0 := makeJetTel(2000.0, 3000.0); tel0["fuel_rem_sec"] != nil {
		t.Fatalf("expected nil fuel_rem_sec on initial sample, got %v", tel0["fuel_rem_sec"])
	}

	// Burn 2 kg/s steadily over 50s -> fuel drops from 2000 -> 1900 kg, fuel_low must be false
	for sec := 5; sec <= 50; sec += 5 {
		tel := makeJetTel(2000.0-float64(sec)*2.0, 3000.0)
		ft.EnrichTelemetry(tel, nil, map[string]any{"gear, %": 0.0}, SubModeAir, "m1", t0.Add(time.Duration(sec)*time.Second))
		if sec == 30 {
			rem, ok := toInt(tel["fuel_rem_sec"])
			if !ok || rem < 900 || rem > 1050 {
				t.Fatalf("expected fuel_rem_sec ~970 at 30s, got %v", tel["fuel_rem_sec"])
			}
		}
		if tel["fuel_low"] != false {
			t.Fatalf("at %ds with ~15+ min fuel, expected fuel_low=false", sec)
		}
	}

	// Low remaining fuel (<= 200kg at ~2 kg/s => ~100s < 240s) should trigger fuel_low even if pct > 15%
	telLow := makeJetTel(200.0, 1000.0)
	ft.EnrichTelemetry(telLow, nil, map[string]any{"gear, %": 0.0}, SubModeAir, "m1", t0.Add(52*time.Second))
	if telLow["fuel_low"] != true {
		t.Fatalf("expected fuel_low=true when remaining time < 240s, rem=%v", telLow["fuel_rem_sec"])
	}

	// Refuel (+1000kg) should reset burn estimate and clear fuel_low
	tel4 := makeJetTel(1200.0, 1000.0)
	ft.EnrichTelemetry(tel4, nil, map[string]any{"gear, %": 0.0}, SubModeAir, "m1", t0.Add(55*time.Second))
	if tel4["fuel_rem_sec"] != nil || tel4["fuel_low"] != false {
		t.Fatalf("expected fuel_rem_sec=nil and fuel_low=false after refuel, got rem=%v low=%v", tel4["fuel_rem_sec"], tel4["fuel_low"])
	}
}

func TestFlightTrackerOverheatDurationAndLevels(t *testing.T) {
	ft := NewFlightTracker()
	t0 := time.Unix(1700000100, 0)

	tel := emptyTelemetry()
	tel["valid"] = true
	tel["vehicle_type"] = "bf_109"
	tel["water_temp_c"] = 143.0

	ft.EnrichTelemetry(tel, nil, nil, SubModeAir, "m2", t0)
	if tel["overheat_level"] != "warn" || tel["engine_overheat"] != true {
		t.Fatalf("expected initial overheat_level=warn and engine_overheat=true, got level=%v oh=%v", tel["overheat_level"], tel["engine_overheat"])
	}

	// 9s later still overheating => critical
	tel2 := emptyTelemetry()
	tel2["valid"] = true
	tel2["vehicle_type"] = "bf_109"
	tel2["water_temp_c"] = 144.0
	ft.EnrichTelemetry(tel2, nil, nil, SubModeAir, "m2", t0.Add(9*time.Second))
	if tel2["overheat_level"] != "critical" {
		t.Fatalf("expected overheat_level=critical after 9s, got %v", tel2["overheat_level"])
	}
	if sec, _ := toInt(tel2["overheat_sec"]); sec != 9 {
		t.Fatalf("expected overheat_sec=9, got %v", tel2["overheat_sec"])
	}

	// Cooled down >= 10C below redline (142 - 10 = 132)
	tel3 := emptyTelemetry()
	tel3["valid"] = true
	tel3["vehicle_type"] = "bf_109"
	tel3["water_temp_c"] = 120.0
	ft.EnrichTelemetry(tel3, nil, nil, SubModeAir, "m2", t0.Add(15*time.Second))
	if tel3["overheat_level"] != "none" || tel3["overheat_sec"] != 0 || tel3["engine_overheat"] != false {
		t.Fatalf("expected overheat cleared, got level=%v sec=%v oh=%v", tel3["overheat_level"], tel3["overheat_sec"], tel3["engine_overheat"])
	}
}

func TestFlightTrackerSafetyRisks(t *testing.T) {
	ft := NewFlightTracker()
	t0 := time.Unix(1700000200, 0)

	// Runway roll (AGL <= 35m, gear down): should NOT trigger stall
	telRunway := emptyTelemetry()
	telRunway["valid"] = true
	telRunway["vehicle_type"] = "su_25"
	telRunway["altitude_m"] = 20.0
	telRunway["ias_kmh"] = 110
	telRunway["climb_mps"] = 0.0
	ft.EnrichTelemetry(telRunway, map[string]any{"radio_altitude": 10.0}, map[string]any{"AoA, deg": 16.0, "gear, %": 100.0}, SubModeAir, "m3", t0)
	if telRunway["stall_risk"] != false {
		t.Fatalf("expected no stall_risk on runway roll")
	}

	// Arm airborne gate (>= 2.0s with AGL >= 45m, IAS >= 180, gear <= 10%)
	for _, dt := range []time.Duration{2 * time.Second, 4500 * time.Millisecond} {
		telArm := emptyTelemetry()
		telArm["valid"] = true
		telArm["vehicle_type"] = "su_25"
		telArm["altitude_m"] = 400.0
		telArm["ias_kmh"] = 420.0
		telArm["climb_mps"] = 5.0
		ft.EnrichTelemetry(telArm, map[string]any{"radio_altitude": 350.0}, map[string]any{"AoA, deg": 4.0, "gear, %": 0.0}, SubModeAir, "m3", t0.Add(dt))
	}

	// Airborne high AoA low speed sustained >= 0.6s => stall_risk
	var telStall map[string]any
	for _, dt := range []time.Duration{5 * time.Second, 5700 * time.Millisecond} {
		telStall = emptyTelemetry()
		telStall["valid"] = true
		telStall["vehicle_type"] = "su_25"
		telStall["altitude_m"] = 400.0
		telStall["ias_kmh"] = 210
		telStall["climb_mps"] = -5.0
		ft.EnrichTelemetry(telStall, map[string]any{"radio_altitude": 350.0}, map[string]any{"AoA, deg": 18.5, "gear, %": 0.0}, SubModeAir, "m3", t0.Add(dt))
	}
	if telStall["stall_risk"] != true {
		t.Fatalf("expected stall_risk=true at high AoA & low speed after 0.6s debounce")
	}

	// Low altitude high sink rate => pullup_risk (105m AGL <= H_req ~110m)
	telPull := emptyTelemetry()
	telPull["valid"] = true
	telPull["vehicle_type"] = "su_25"
	telPull["altitude_m"] = 135.0
	telPull["ias_kmh"] = 580
	telPull["climb_mps"] = -45.0
	ft.EnrichTelemetry(telPull, map[string]any{"radio_altitude": 105.0}, nil, SubModeAir, "m3", t0.Add(4*time.Second))
	if telPull["pullup_risk"] != true {
		t.Fatalf("expected pullup_risk=true at 105m AGL, -45 m/s")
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

func TestForwardTerrainPullupAndSilencing(t *testing.T) {
	mapInfo := map[string]any{
		"map_min": []any{-10000.0, -10000.0},
		"map_max": []any{10000.0, 10000.0},
	}
	objects := []map[string]any{
		{"role": "player", "x": 0.5, "y": 0.5},
	}
	spec := &offlinedata.AircraftSpec{
		ModelKey:      "su_27sm",
		Category:      "fixed_wing",
		RefPulloutG:   5.5,
		StallSpeedKmh: 200,
	}
	// Mountain wall 700m ahead (north, z > 0) rising to 900m MSL
	queryMountain := func(wx, wz float64) (float64, bool) {
		if wz > 400.0 {
			return 900.0, true
		}
		return 100.0, true
	}

	makeTel := func(altM, tasKmh, vy float64) map[string]any {
		tel := emptyTelemetry()
		tel["valid"] = true
		tel["vehicle_type"] = "su_27sm"
		tel["altitude_m"] = altM
		tel["tas_kmh"] = tasKmh
		tel["ias_kmh"] = tasKmh
		tel["climb_mps"] = vy
		tel["heading_deg"] = 0.0 // due North (+Z)
		return tel
	}

	// 1. Flying North at 720 km/h (200 m/s), 600m MSL toward 900m mountain -> requires 3 consecutive frames
	ft := NewFlightTracker()
	t0 := time.Unix(1700000500, 0)
	var telHit map[string]any
	for f := 0; f < 3; f++ {
		telHit = makeTel(600, 720, -2.0)
		ft.EnrichTelemetryWithContext(telHit, nil, nil, SubModeAir, "m_cfit", t0.Add(time.Duration(f)*100*time.Millisecond), &FlightTerrainContext{
			QueryElevation: queryMountain,
			MapInfo:        mapInfo,
			Objects:        objects,
			AircraftSpec:   spec,
		})
		if f < 2 && telHit["pullup_risk"] != false {
			t.Fatalf("frame %d: expected single/2-frame spike not to trigger critical pullup_risk yet", f+1)
		}
	}
	if telHit["pullup_risk"] != true || telHit["pullup_reason"] != "terrain_ridge" {
		t.Fatalf("expected terrain_ridge pullup_risk=true after 3 frames, got risk=%v reason=%v", telHit["pullup_risk"], telHit["pullup_reason"])
	}

	// 2. Landing gear extended -> silenced
	telGear := makeTel(600, 720, -2.0)
	ft.EnrichTelemetryWithContext(telGear, nil, map[string]any{"gear, %": 100.0}, SubModeAir, "m_cfit", t0.Add(time.Second), &FlightTerrainContext{
		QueryElevation: queryMountain,
		MapInfo:        mapInfo,
		Objects:        objects,
		AircraftSpec:   spec,
	})
	if telGear["pullup_risk"] != false {
		t.Fatalf("expected pullup silenced when gear extended")
	}

	// 3. Near friendly airfield (<1500m) -> silenced
	telAF := makeTel(600, 720, -2.0)
	ft.EnrichTelemetryWithContext(telAF, nil, nil, SubModeAir, "m_cfit", t0.Add(2*time.Second), &FlightTerrainContext{
		QueryElevation:          queryMountain,
		MapInfo:                 mapInfo,
		Objects:                 objects,
		NearestFriendlyAirfield: &NearestAirfieldInfo{DistM: 1200},
		AircraftSpec:            spec,
	})
	if telAF["pullup_risk"] != false {
		t.Fatalf("expected pullup silenced near friendly airfield")
	}

	// 4. Flat ground level cruise -> no false alarm
	telFlat := makeTel(250, 720, 0.0)
	ft.EnrichTelemetryWithContext(telFlat, nil, nil, SubModeAir, "m_cfit", t0.Add(3*time.Second), &FlightTerrainContext{
		QueryElevation: func(wx, wz float64) (float64, bool) { return 100.0, true },
		MapInfo:        mapInfo,
		Objects:        objects,
		AircraftSpec:   spec,
	})
	if telFlat["pullup_risk"] != false {
		t.Fatalf("expected no false alarm in level cruise over flat terrain")
	}
}

func TestComputeEnemyAirfieldsClassification(t *testing.T) {
	mapInfo := map[string]any{
		"map_min": []any{-16000.0, -16000.0},
		"map_max": []any{16000.0, 16000.0},
	}
	hdg := 0.0
	spd := 540.0

	// Pure air battle: 2 long hostile runways (>=400m), no heliport -> enemyHeli MUST be nil
	pureAirObjs := []map[string]any{
		{"role": "player", "x": 0.5, "y": 0.5},
		// Runway 1: length = 0.05 * 32000 = 1600m
		{"role": "airfield", "type": "airfield", "color": "#FF2020", "sx": 0.5, "sy": 0.2, "ex": 0.55, "ey": 0.2},
		// Runway 2: length = 0.04 * 32000 = 1280m
		{"role": "airfield", "type": "airfield", "color": "#FF2020", "sx": 0.7, "sy": 0.3, "ex": 0.74, "ey": 0.3},
	}
	ef, eh := ComputeEnemyAirfields(pureAirObjs, mapInfo, &hdg, &spd)
	if ef == nil || ef.Kind != "runway" || ef.RunwayLenM < 400 {
		t.Fatalf("expected enemy fixed runway, got %+v", ef)
	}
	if eh != nil {
		t.Fatalf("expected enemyHeli=nil in pure air battle with 2 long runways, got %+v", eh)
	}

	// Ground RB: 1 long runway + 1 short helipad (<350m)
	grbObjs := []map[string]any{
		{"role": "player", "x": 0.5, "y": 0.5},
		{"role": "airfield", "type": "airfield", "color": "#FF2020", "sx": 0.5, "sy": 0.1, "ex": 0.55, "ey": 0.1},
		// Helipad: length = 0.005 * 32000 = 160m (<350m)
		{"role": "airfield", "type": "airfield", "color": "#FF2020", "sx": 0.6, "sy": 0.4, "ex": 0.605, "ey": 0.4},
	}
	ef2, eh2 := ComputeEnemyAirfields(grbObjs, mapInfo, &hdg, &spd)
	if ef2 == nil || ef2.Kind != "runway" {
		t.Fatalf("expected enemy fixed runway, got %+v", ef2)
	}
	if eh2 == nil || eh2.Kind != "heliport" || eh2.RunwayLenM >= 350 {
		t.Fatalf("expected enemy heliport <350m, got %+v", eh2)
	}

	// Fallback to hostile fighter air spawn when no runway exists
	spawnOnlyObjs := []map[string]any{
		{"role": "player", "x": 0.5, "y": 0.5},
		{"role": "spawn_enemy", "type": "respawn_base_fighter", "color": "#FF2020", "x": 0.8, "y": 0.2},
	}
	ef3, eh3 := ComputeEnemyAirfields(spawnOnlyObjs, mapInfo, &hdg, &spd)
	if ef3 == nil || ef3.Kind != "air_spawn" {
		t.Fatalf("expected air_spawn fallback, got %+v", ef3)
	}
	if eh3 != nil {
		t.Fatalf("expected nil heli when none present, got %+v", eh3)
	}
}

func TestPullupRidgeVsGroundDiveAndKineticWindow(t *testing.T) {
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
	makeTel := func(altM, tasKmh, vy, rollDeg float64) map[string]any {
		tel := emptyTelemetry()
		tel["valid"] = true
		tel["vehicle_type"] = "f_16c"
		tel["altitude_m"] = altM
		tel["tas_kmh"] = tasKmh
		tel["ias_kmh"] = tasKmh
		tel["climb_mps"] = vy
		tel["heading_deg"] = 0.0
		tel["roll_deg"] = rollDeg
		return tel
	}

	// 1. Flat terrain dive -> ground_dive (AGL 120m <= H_req ~129.5m at 720 km/h, -65 m/s)
	ft := NewFlightTracker()
	t0 := time.Unix(1700000600, 0)
	telDive := makeTel(220, 720, -65.0, 0)
	ft.EnrichTelemetryWithContext(telDive, nil, nil, SubModeAir, "m_3d3_1", t0, &FlightTerrainContext{
		QueryElevation: func(wx, wz float64) (float64, bool) { return 100.0, true },
		MapInfo:        mapInfo,
		Objects:        objects,
		AircraftSpec:   spec,
		Config:         FlightConfig{PullupAlertMode: "combat", PullupMarginSec: 1.1},
	})
	if telDive["pullup_risk"] != true || telDive["pullup_reason"] != "ground_dive" {
		t.Fatalf("expected ground_dive critical pullup, got risk=%v reason=%v", telDive["pullup_risk"], telDive["pullup_reason"])
	}

	// 2. Close ridge ahead (deltaE >= 60m, 2.1s ahead) -> single frame triggers caution, 3 frames trigger critical
	queryRidge := func(wx, wz float64) (float64, bool) {
		if wz > 420.0 {
			return 650.0, true
		}
		return 100.0, true
	}
	// At 200 m/s, 750m = 3.75s ahead; single frame triggers caution without critical
	telCaution := makeTel(450, 720, 0.0, 0)
	ft.EnrichTelemetryWithContext(telCaution, nil, nil, SubModeAir, "m_3d3_1", t0.Add(time.Second), &FlightTerrainContext{
		QueryElevation: queryRidge,
		MapInfo:        mapInfo,
		Objects:        objects,
		AircraftSpec:   spec,
		Config:         FlightConfig{PullupAlertMode: "combat", PullupMarginSec: 1.1},
	})
	if telCaution["pullup_risk"] != false || telCaution["pullup_caution"] != true || telCaution["pullup_reason"] != "terrain_ridge" {
		t.Fatalf("expected terrain_ridge caution without voice outside window, got risk=%v caution=%v reason=%v",
			telCaution["pullup_risk"], telCaution["pullup_caution"], telCaution["pullup_reason"])
	}

	// 3. High bank dive (|roll| > 35 deg) MUST NOT suppress pull-up voice; instead adds roll recovery height margin
	telBankDiveLevel := makeTel(160, 820, -55.0, 0.0)
	ft.EnrichTelemetryWithContext(telBankDiveLevel, nil, nil, SubModeAir, "m_3d3_1", t0.Add(2*time.Second), &FlightTerrainContext{
		QueryElevation: func(wx, wz float64) (float64, bool) { return 100.0, true },
		MapInfo:        mapInfo,
		Objects:        objects,
		AircraftSpec:   spec,
		Config:         FlightConfig{PullupAlertMode: "combat", PullupMarginSec: 0.0, StructuralWarnEnabled: true},
	})
	telBankDiveSteep := makeTel(160, 820, -55.0, 65.0)
	ft.EnrichTelemetryWithContext(telBankDiveSteep, nil, nil, SubModeAir, "m_3d3_1", t0.Add(3*time.Second), &FlightTerrainContext{
		QueryElevation: func(wx, wz float64) (float64, bool) { return 100.0, true },
		MapInfo:        mapInfo,
		Objects:        objects,
		AircraftSpec:   spec,
		Config:         FlightConfig{PullupAlertMode: "combat", PullupMarginSec: 0.0, StructuralWarnEnabled: true},
	})
	hReqLevel, _ := toFloat(telBankDiveLevel["pullup_h_req_m"])
	hReqBank, _ := toFloat(telBankDiveSteep["pullup_h_req_m"])
	if hReqBank <= hReqLevel {
		t.Fatalf("expected banked dive H_req (%.1f) > level dive H_req (%.1f)", hReqBank, hReqLevel)
	}
	if telBankDiveSteep["pullup_risk"] != true || telBankDiveSteep["pullup_audio_suppressed"] != false {
		t.Fatalf("expected banked dive NOT to suppress pullup audio, got risk=%v suppressed=%v",
			telBankDiveSteep["pullup_risk"], telBankDiveSteep["pullup_audio_suppressed"])
	}

	// 4. visual_only mode sets pullup_voice_muted=true while preserving HUD pullup_risk
	telVis := makeTel(220, 720, -65.0, 0)
	ft.EnrichTelemetryWithContext(telVis, nil, nil, SubModeAir, "m_3d3_1", t0.Add(4*time.Second), &FlightTerrainContext{
		QueryElevation: func(wx, wz float64) (float64, bool) { return 100.0, true },
		MapInfo:        mapInfo,
		Objects:        objects,
		AircraftSpec:   spec,
		Config:         FlightConfig{PullupAlertMode: "visual_only", PullupMarginSec: 1.1},
	})
	if telVis["pullup_risk"] != true || telVis["pullup_voice_muted"] != true {
		t.Fatalf("expected visual_only to keep pullup_risk=true and set pullup_voice_muted=true")
	}
}

func TestDynamicOptimalClimbAdvice(t *testing.T) {
	ft := NewFlightTracker()
	t0 := time.Unix(1700000700, 0)
	jetSpec := &offlinedata.AircraftSpec{
		ModelKey:      "f_16c",
		Category:      "fixed_wing",
		Role:          "fighter",
		BrRB:          13.7,
		StallSpeedKmh: 205,
		HasRWR:        true,
	}

	// 1. Fixed-wing climb at 850 km/h IAS (faster than ~720 optimal) -> recommends pitching up ("up")
	telClimb := emptyTelemetry()
	telClimb["valid"] = true
	telClimb["vehicle_type"] = "f_16c"
	telClimb["altitude_m"] = 1200.0
	telClimb["ias_kmh"] = 850.0
	telClimb["tas_kmh"] = 900.0
	telClimb["climb_mps"] = 25.0
	telClimb["throttle_pct"] = 105.0
	telClimb["roll_deg"] = 2.0
	telClimb["g_load"] = 1.0
	ft.EnrichTelemetryWithContext(telClimb, nil, nil, SubModeAir, "m_cl", t0, &FlightTerrainContext{AircraftSpec: jetSpec})
	ca, ok := telClimb["climb_advice"].(*ClimbAdvice)
	if !ok || ca == nil || !ca.Active || ca.Trend != "up" {
		t.Fatalf("expected active climb_advice with trend=up at high IAS, got %+v", telClimb["climb_advice"])
	}

	// 2. Steep dive -> hidden
	telDive := emptyTelemetry()
	telDive["valid"] = true
	telDive["vehicle_type"] = "f_16c"
	telDive["altitude_m"] = 3000.0
	telDive["ias_kmh"] = 700.0
	telDive["tas_kmh"] = 820.0
	telDive["climb_mps"] = -45.0
	telDive["throttle_pct"] = 100.0
	ft.EnrichTelemetryWithContext(telDive, nil, nil, SubModeAir, "m_cl", t0.Add(time.Second), &FlightTerrainContext{AircraftSpec: jetSpec})
	if telDive["climb_advice"] != nil {
		t.Fatalf("expected climb_advice hidden during dive, got %+v", telDive["climb_advice"])
	}

	// 3. High-G dogfight turn -> hidden
	telDogfight := emptyTelemetry()
	telDogfight["valid"] = true
	telDogfight["vehicle_type"] = "f_16c"
	telDogfight["altitude_m"] = 2000.0
	telDogfight["ias_kmh"] = 700.0
	telDogfight["tas_kmh"] = 760.0
	telDogfight["climb_mps"] = 15.0
	telDogfight["throttle_pct"] = 105.0
	telDogfight["roll_deg"] = 60.0
	telDogfight["g_load"] = 6.5
	ft.EnrichTelemetryWithContext(telDogfight, nil, nil, SubModeAir, "m_cl", t0.Add(2*time.Second), &FlightTerrainContext{AircraftSpec: jetSpec})
	if telDogfight["climb_advice"] != nil {
		t.Fatalf("expected climb_advice hidden during dogfight, got %+v", telDogfight["climb_advice"])
	}

	// 4. Heli -> hidden
	telHeli := emptyTelemetry()
	telHeli["valid"] = true
	telHeli["vehicle_type"] = "ka_52"
	telHeli["altitude_m"] = 200.0
	telHeli["ias_kmh"] = 180.0
	telHeli["climb_mps"] = 8.0
	ft.EnrichTelemetryWithContext(telHeli, nil, nil, SubModeHeli, "m_cl", t0.Add(3*time.Second), nil)
	if telHeli["climb_advice"] != nil {
		t.Fatalf("expected climb_advice hidden for helicopter")
	}
}

func TestChineseEnvelopeABAdaptationAndStructuralProtection(t *testing.T) {
	ft := NewFlightTracker()
	t0 := time.Unix(1700000900, 0)
	fa18Spec := &offlinedata.AircraftSpec{
		ModelKey:      "fa_18c_late",
		Category:      "fixed_wing",
		Role:          "fighter",
		BrRB:          14.0,
		MaxGPos:       8.6,
		RefPulloutG:   4.8,
		StallSpeedKmh: 215,
		HasRWR:        true,
	}

	// 1. Level supersonic cruise (Mach 1.15, IAS 1100, Ny 1.0, Vy 0) -> silent on pullup, high_g, overspeed
	telCruise := emptyTelemetry()
	telCruise["valid"] = true
	telCruise["vehicle_type"] = "fa_18c_late"
	telCruise["altitude_m"] = 2500.0
	telCruise["ias_kmh"] = 1100.0
	telCruise["tas_kmh"] = 1280.0
	telCruise["mach"] = 1.15
	telCruise["climb_mps"] = 0.0
	ft.EnrichTelemetryWithContext(telCruise, map[string]any{"radio_altitude": 80.0}, map[string]any{"Ny": 1.0}, SubModeAir, "m_3d4", t0, &FlightTerrainContext{
		AircraftSpec: fa18Spec,
		Config:       FlightConfig{PullupAlertMode: "combat", PullupMarginSec: 0.0, PhysicsMode: "auto", StructuralWarnEnabled: true},
	})
	if telCruise["pullup_risk"] != false || telCruise["high_g_risk"] != false || telCruise["overspeed_risk"] != false {
		t.Fatalf("expected silent supersonic level cruise, got pullup=%v highG=%v overspeed=%v",
			telCruise["pullup_risk"], telCruise["high_g_risk"], telCruise["overspeed_risk"])
	}
	if telCruise["agl_source"] != "radio_alt" || telCruise["true_agl_m"] != 80.0 {
		t.Fatalf("expected radio_alt priority true_agl=80, got src=%v agl=%v", telCruise["agl_source"], telCruise["true_agl_m"])
	}

	// 2. High-speed sudden high-G pull in RB triggers high_g_risk at 7.6G;
	// sustained Ny >> ref_pullout_g*1.15 auto-detects AB physics and raises redline.
	telHighGRB := emptyTelemetry()
	telHighGRB["valid"] = true
	telHighGRB["vehicle_type"] = "fa_18c_late"
	telHighGRB["altitude_m"] = 2500.0
	telHighGRB["ias_kmh"] = 1050.0
	telHighGRB["tas_kmh"] = 1150.0
	telHighGRB["mach"] = 0.95
	telHighGRB["climb_mps"] = 5.0
	telHighGRB["roll_deg"] = 60.0
	ft.EnrichTelemetryWithContext(telHighGRB, nil, map[string]any{"Ny": 7.6}, SubModeAir, "m_3d4", t0.Add(100*time.Millisecond), &FlightTerrainContext{
		AircraftSpec: fa18Spec,
		Config:       FlightConfig{PullupAlertMode: "combat", PullupMarginSec: 0.5, PhysicsMode: "rb", StructuralWarnEnabled: true},
	})
	if telHighGRB["high_g_risk"] != true {
		t.Fatalf("expected high_g_risk=true in RB at 1050 km/h 7.6G banked pull")
	}

	// Auto-detect AB physics on sustained high-G (> 4.8 * 1.15)
	for i := 0; i < 2; i++ {
		telAutoAB := emptyTelemetry()
		telAutoAB["valid"] = true
		telAutoAB["vehicle_type"] = "fa_18c_late"
		telAutoAB["altitude_m"] = 2500.0
		telAutoAB["ias_kmh"] = 1050.0
		telAutoAB["tas_kmh"] = 1150.0
		telAutoAB["mach"] = 0.95
		telAutoAB["climb_mps"] = 5.0
		telAutoAB["roll_deg"] = 60.0
		ft.EnrichTelemetryWithContext(telAutoAB, nil, map[string]any{"Ny": 10.6}, SubModeAir, "m_3d4", t0.Add(time.Duration(i+2)*100*time.Millisecond), &FlightTerrainContext{
			AircraftSpec: fa18Spec,
			Config:       FlightConfig{PullupAlertMode: "combat", PullupMarginSec: 0.5, PhysicsMode: "auto", StructuralWarnEnabled: true},
		})
		if i == 1 {
			if telAutoAB["physics_mode_effective"] != "ab" {
				t.Fatalf("expected auto physics_mode_effective='ab' after sustained Ny > ref_pullout_g*1.15, got %v", telAutoAB["physics_mode_effective"])
			}
			if telAutoAB["high_g_risk"] != true {
				t.Fatalf("expected high_g_risk=true at 10.6G even in AB mode")
			}
		}
	}

	// 3. Approaching Vne redline -> triggers overspeed_risk
	telVne := emptyTelemetry()
	telVne["valid"] = true
	telVne["vehicle_type"] = "fa_18c_late"
	telVne["altitude_m"] = 500.0
	telVne["ias_kmh"] = 1380.0
	telVne["tas_kmh"] = 1400.0
	telVne["mach"] = 1.14
	telVne["climb_mps"] = 0.0
	ft.EnrichTelemetryWithContext(telVne, nil, map[string]any{"Ny": 1.0}, SubModeAir, "m_3d4", t0.Add(time.Second), &FlightTerrainContext{
		AircraftSpec: fa18Spec,
		Config:       FlightConfig{PullupAlertMode: "combat", PullupMarginSec: 0.5, PhysicsMode: "rb", StructuralWarnEnabled: true},
	})
	if telVne["overspeed_risk"] != true {
		t.Fatalf("expected overspeed_risk=true near Vne redline (1380 km/h RB)")
	}
}
