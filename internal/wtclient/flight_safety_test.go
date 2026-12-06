package wtclient

import (
	"testing"
	"time"

	"wt-tactical-map/internal/offlinedata"
)

func TestAirborneGate_RunwayRollHighElevationNoStall(t *testing.T) {
	st := loadTestOfflineStore(t)
	p63, ok := st.LookupAircraft("p_63a_10")
	if !ok || p63 == nil {
		t.Fatalf("missing offline spec for p_63a_10")
	}

	mapInfo := map[string]any{
		"map_min": []any{-16000.0, -16000.0},
		"map_max": []any{16000.0, 16000.0},
	}
	objs := []map[string]any{{"role": "player", "x": 0.5, "y": 0.5}}

	// Case A: Terrain grid present (desert/plateau airfield at 161m elev, plane at 172m MSL => AGL=11m),
	// accelerating 180 -> 245 km/h with gear extended -> MUST NOT trigger stall_risk.
	ftA := NewFlightTracker()
	t0 := time.Unix(1700300000, 0)
	for sec := 0; sec <= 5; sec++ {
		ias := 160.0 + float64(sec)*17.0 // reaches 245 km/h
		tel := emptyTelemetry()
		tel["valid"] = true
		tel["vehicle_type"] = "p_63a_10"
		tel["aircraft_spec"] = p63
		tel["altitude_m"] = 172.0
		tel["ias_kmh"] = ias
		tel["climb_mps"] = 1.5
		tel["pitch_deg"] = 14.0
		ftA.EnrichTelemetryWithContext(
			tel,
			map[string]any{"valid": true, "army": "air", "type": "p-63a-10"},
			map[string]any{"valid": true, "IAS, km/h": ias, "AoA, deg": 16.0, "gear, %": 100.0},
			SubModeAir,
			"m_plateau_a",
			t0.Add(time.Duration(sec)*time.Second),
			&FlightTerrainContext{
				QueryElevation: func(wx, wz float64) (float64, bool) { return 161.0, true },
				MapInfo:        mapInfo,
				Objects:        objs,
				AircraftSpec:   p63,
			},
		)
		if tel["airborne_armed"] != false {
			t.Fatalf("case A sec=%d: expected airborne_armed=false on runway/liftoff at AGL 11m", sec)
		}
		if tel["stall_risk"] != false {
			t.Fatalf("case A sec=%d: expected stall_risk=false at 172m MSL / 11m AGL (IAS=%.0f)", sec, ias)
		}
	}

	// Case B: No terrain grid & no radio_alt -> fallback uses (H - spawnAltM), NOT raw H=172m
	ftB := NewFlightTracker()
	for sec := 0; sec <= 5; sec++ {
		ias := 160.0 + float64(sec)*17.0
		alt := 172.0 + float64(sec)*2.0 // climbs only +10m above spawnAltM=172m
		tel := emptyTelemetry()
		tel["valid"] = true
		tel["vehicle_type"] = "p_63a_10"
		tel["aircraft_spec"] = p63
		tel["altitude_m"] = alt
		tel["ias_kmh"] = ias
		tel["climb_mps"] = 2.0
		ftB.EnrichTelemetryWithContext(
			tel,
			map[string]any{"valid": true, "army": "air", "type": "p-63a-10"},
			map[string]any{"valid": true, "IAS, km/h": ias, "AoA, deg": 16.0, "gear, %": 100.0},
			SubModeAir,
			"m_plateau_b",
			t0.Add(time.Duration(sec)*time.Second),
			&FlightTerrainContext{AircraftSpec: p63},
		)
		if tel["airborne_armed"] != false || tel["stall_risk"] != false {
			t.Fatalf("case B sec=%d: expected airborne_armed=false and stall_risk=false at H=%.0f (rel AGL=%.0f)", sec, alt, alt-172.0)
		}
	}
}

func TestAirborneGate_ApproachProtectionAndStallDebounceHysteresis(t *testing.T) {
	st := loadTestOfflineStore(t)
	p63, _ := st.LookupAircraft("p_63a_10") // stall ~157.5 km/h
	ft := NewFlightTracker()
	t0 := time.Unix(1700301000, 0)

	step := func(dt time.Duration, radioAlt, ias, aoa, gearPct, fuelKg float64) map[string]any {
		tel := emptyTelemetry()
		tel["valid"] = true
		tel["vehicle_type"] = "p_63a_10"
		tel["aircraft_spec"] = p63
		tel["altitude_m"] = radioAlt + 100.0
		tel["ias_kmh"] = ias
		tel["climb_mps"] = -2.0
		tel["fuel_kg"] = fuelKg
		tel["fuel_max_kg"] = 500.0
		ft.EnrichTelemetryWithContext(
			tel,
			map[string]any{"valid": true, "army": "air", "type": "p-63a-10", "radio_altitude": radioAlt},
			map[string]any{"valid": true, "IAS, km/h": ias, "AoA, deg": aoa, "gear, %": gearPct},
			SubModeAir,
			"m_gate",
			t0.Add(dt),
			&FlightTerrainContext{AircraftSpec: p63},
		)
		return tel
	}

	// 1. Arm airborne gate (requires >= 2.0s sustained AGL>=45, IAS>=takeoffSafe, gear<=10%)
	if tel := step(0, 60, 260, 4, 0, 200); tel["airborne_armed"] != false {
		t.Fatalf("expected airborne_armed=false at t=0")
	}
	if tel := step(1500*time.Millisecond, 75, 270, 4, 0, 199); tel["airborne_armed"] != false {
		t.Fatalf("expected airborne_armed=false before 2.0s")
	}
	if tel := step(2100*time.Millisecond, 90, 280, 4, 0, 198); tel["airborne_armed"] != true {
		t.Fatalf("expected airborne_armed=true after 2.1s")
	}

	// 2. Stall debounce: 0.3s transient spike must NOT trigger; >= 0.6s triggers
	if tel := step(3000*time.Millisecond, 300, 150, 15.5, 0, 197); tel["stall_risk"] != false {
		t.Fatalf("expected stall_risk=false at 0ms of stall condition")
	}
	if tel := step(3300*time.Millisecond, 300, 150, 15.5, 0, 196.8); tel["stall_risk"] != false {
		t.Fatalf("expected stall_risk=false at 300ms (<600ms debounce)")
	}
	if tel := step(3700*time.Millisecond, 300, 150, 15.5, 0, 196.5); tel["stall_risk"] != true {
		t.Fatalf("expected stall_risk=true at 700ms (>=600ms debounce)")
	}

	// 3. Hysteresis: recovering slightly (195 km/h < 157.5*1.35+10=222.6) keeps stall_risk=true;
	// accelerating above recovery line + low AoA clears stall_risk.
	if tel := step(4200*time.Millisecond, 300, 195, 10.0, 0, 196.0); tel["stall_risk"] != true {
		t.Fatalf("expected stall_risk to stay latched below recovery speed")
	}
	if tel := step(4800*time.Millisecond, 300, 240, 6.0, 0, 195.5); tel["stall_risk"] != false {
		t.Fatalf("expected stall_risk=false once recovered above safe speed & AoA < 11")
	}

	// 4. Approach protection: gear >= 50% and AGL < 80m suppresses stall even at low speed/high AoA
	for _, dt := range []time.Duration{5500 * time.Millisecond, 6500 * time.Millisecond} {
		tel := step(dt, 65, 145, 15.5, 85, 195.0)
		if tel["approach_protected"] != true {
			t.Fatalf("expected approach_protected=true when gear=85%% AGL=65m")
		}
		if tel["stall_risk"] != false || tel["fuel_low"] != false {
			t.Fatalf("expected stall and fuel_low suppressed during landing approach")
		}
	}
}

func TestFuelEndurance_27MinSpawnNoFalseLowAndTieredSingleShot(t *testing.T) {
	ft := NewFlightTracker()
	t0 := time.Unix(1700302000, 0)

	// Scenario 1: Spawn with 20% tank ratio (600kg / 3000kg) => ~27:13 endurance (~0.367 kg/s).
	// Include integer kg quantization & a 5s 110% WEP burn spike -> MUST NEVER trigger fuel_low.
	fuel := 600.0
	for sec := 0; sec <= 90; sec += 2 {
		burn := 0.367 * 2.0
		if sec >= 30 && sec <= 34 {
			burn = 0.85 * 2.0 // brief 110% WEP spike
		}
		fuel -= burn
		quantizedFuel := float64(int(fuel)) // simulate 8111 integer kg step jumps
		tel := emptyTelemetry()
		tel["valid"] = true
		tel["vehicle_type"] = "f_16c"
		tel["altitude_m"] = 1200.0
		tel["ias_kmh"] = 620.0
		tel["fuel_kg"] = quantizedFuel
		tel["fuel_max_kg"] = 3000.0
		tel["fuel_pct"] = (quantizedFuel / 3000.0) * 100.0
		ft.EnrichTelemetry(tel, map[string]any{"radio_altitude": 1100.0}, map[string]any{"gear, %": 0.0}, SubModeAir, "m_fuel_27m", t0.Add(time.Duration(sec)*time.Second))
		if tel["fuel_low"] != false {
			t.Fatalf("sec=%d: 27min fuel (20%% tank) must NOT false-trigger fuel_low (rem=%v, burn=%v)", sec, tel["fuel_rem_sec"], tel["fuel_burn_kgps"])
		}
	}

	// Scenario 2: Genuine low endurance (< 4 min tier 1, < 2 min tier 2) -> single-shot seq increments, refuel resets
	ft2 := NewFlightTracker()
	stepFuel := func(sec int, fKg float64) map[string]any {
		tel := emptyTelemetry()
		tel["valid"] = true
		tel["vehicle_type"] = "f_16c"
		tel["altitude_m"] = 1500.0
		tel["ias_kmh"] = 600.0
		tel["fuel_kg"] = fKg
		tel["fuel_max_kg"] = 3000.0
		tel["fuel_pct"] = (fKg / 3000.0) * 100.0
		ft2.EnrichTelemetry(tel, map[string]any{"radio_altitude": 1400.0}, map[string]any{"gear, %": 0.0}, SubModeAir, "m_fuel_real", t0.Add(time.Duration(sec)*time.Second))
		return tel
	}

	// Spawn with 120kg burning ~1.0 kg/s => 120s total, but first 45s MUST stay silent
	for sec := 0; sec <= 44; sec += 2 {
		tel := stepFuel(sec, 120.0-float64(sec)*0.5)
		if tel["fuel_low"] != false {
			t.Fatalf("sec=%d: expected fuel_low=false within first 45s", sec)
		}
	}

	// Continue burning at ~1.0 kg/s across 46s..80s: enters < 4 min (tier 1) once, seq increments to 1 and does NOT repeat
	seqAtTier1 := 0
	for sec := 46; sec <= 80; sec += 2 {
		// Burn faster so rem < 240s (~190s)
		fKg := 98.0 - float64(sec-46)*1.0
		if fKg < 70.0 {
			fKg = 70.0
		}
		tel := stepFuel(sec, fKg)
		if tel["fuel_low"] == true && seqAtTier1 == 0 {
			seqAtTier1, _ = toInt(tel["fuel_alert_seq"])
			if seqAtTier1 != 1 || tel["fuel_low_tier"] != 1 {
				t.Fatalf("expected tier=1 seq=1, got tier=%v seq=%v", tel["fuel_low_tier"], tel["fuel_alert_seq"])
			}
		} else if seqAtTier1 > 0 && tel["fuel_low_tier"] == 1 {
			curSeq, _ := toInt(tel["fuel_alert_seq"])
			if curSeq != seqAtTier1 {
				t.Fatalf("tier 1 fuel alert repeated! seq went %d -> %d", seqAtTier1, curSeq)
			}
		}
	}
	if seqAtTier1 != 1 {
		t.Fatalf("expected tier 1 fuel_low to trigger once, got seq=%d", seqAtTier1)
	}

	// Drop further to < 120s => escalates to tier 2, seq increments once to 2
	var telCrit map[string]any
	for sec := 82; sec <= 104; sec += 2 {
		fKg := 65.0 - float64(sec-82)*1.5
		if fKg < 25.0 {
			fKg = 25.0
		}
		telCrit = stepFuel(sec, fKg)
	}
	if telCrit["fuel_low_tier"] != 2 || telCrit["fuel_alert_seq"] != 2 {
		t.Fatalf("expected escalation to tier=2 seq=2, got tier=%v seq=%v (rem=%v)", telCrit["fuel_low_tier"], telCrit["fuel_alert_seq"], telCrit["fuel_rem_sec"])
	}

	// Refuel resets tier & clears fuel_low
	telRefuel := stepFuel(108, 600.0)
	if telRefuel["fuel_low"] != false || telRefuel["fuel_low_tier"] != 0 {
		t.Fatalf("expected refuel to clear fuel_low & tier, got low=%v tier=%v", telRefuel["fuel_low"], telRefuel["fuel_low_tier"])
	}
}

func TestOverheat_ABExempt_P63Water135C_CoolingSuppress_SchmittHysteresis(t *testing.T) {
	st := loadTestOfflineStore(t)
	p63, ok := st.LookupAircraft("p_63a_10")
	if !ok || p63 == nil {
		t.Fatalf("missing offline spec for p_63a_10")
	}
	if p63.WaterRedlineC < 140.0 {
		t.Fatalf("expected p_63a_10 offline water_redline_c >= 140, got %.1f", p63.WaterRedlineC)
	}

	t0 := time.Unix(1700303000, 0)

	// 1. [AB] mode (explicit config) -> P-63 at 135C and even 160C NEVER triggers overheat
	ftAB := NewFlightTracker()
	for _, wt := range []float64{135.0, 160.0} {
		tel := emptyTelemetry()
		tel["valid"] = true
		tel["vehicle_type"] = "p_63a_10"
		tel["water_temp_c"] = wt
		tel["oil_temp_c"] = 125.0
		ftAB.EnrichTelemetryWithContext(tel, nil, nil, SubModeAir, "m_ab", t0, &FlightTerrainContext{
			AircraftSpec: p63,
			Config:       FlightConfig{PhysicsMode: "ab"},
		})
		if tel["physics_mode_effective"] != "ab" || tel["engine_overheat"] != false || tel["overheat_level"] != "none" {
			t.Fatalf("[AB] must completely disable overheat (water=%.0f), got oh=%v lvl=%v mode=%v", wt, tel["engine_overheat"], tel["overheat_level"], tel["physics_mode_effective"])
		}
	}

	// 2. [AB] auto-detected from Ny -> overheat disabled
	ftAutoAB := NewFlightTracker()
	for i := 0; i < 2; i++ {
		tel := emptyTelemetry()
		tel["valid"] = true
		tel["vehicle_type"] = "p_63a_10"
		tel["water_temp_c"] = 150.0
		ftAutoAB.EnrichTelemetryWithContext(tel, nil, map[string]any{"Ny": 8.0}, SubModeAir, "m_auto_ab", t0.Add(time.Duration(i)*200*time.Millisecond), &FlightTerrainContext{
			AircraftSpec: p63,
			Config:       FlightConfig{PhysicsMode: "auto"},
		})
		if i == 1 && (tel["physics_mode_effective"] != "ab" || tel["engine_overheat"] != false) {
			t.Fatalf("auto-detected [AB] must disable overheat, got mode=%v oh=%v", tel["physics_mode_effective"], tel["engine_overheat"])
		}
	}

	// 3. [RB] mode: P-63 at 135C water temp (with offline spec AND with nil spec fallback) -> NO overheat
	for _, spec := range []*offlinedata.AircraftSpec{p63, nil} {
		ftRB := NewFlightTracker()
		tel := emptyTelemetry()
		tel["valid"] = true
		tel["vehicle_type"] = "p_63a_10"
		tel["water_temp_c"] = 135.0
		tel["oil_temp_c"] = 108.0
		ftRB.EnrichTelemetryWithContext(tel, nil, nil, SubModeAir, "m_rb_135", t0, &FlightTerrainContext{
			AircraftSpec: spec,
			Config:       FlightConfig{PhysicsMode: "rb"},
		})
		if tel["engine_overheat"] != false || tel["overheat_level"] != "none" {
			t.Fatalf("[RB] P-63 at 135C water temp must NOT trigger overheat (spec=%v), got oh=%v lvl=%v", spec != nil, tel["engine_overheat"], tel["overheat_level"])
		}
	}

	// 4. [RB] mode: throttle <= 40% and temperature falling -> cooling suppression prevents trigger
	ftCool := NewFlightTracker()
	stepRB := func(ft *FlightTracker, dt time.Duration, wt, thr float64) map[string]any {
		tel := emptyTelemetry()
		tel["valid"] = true
		tel["vehicle_type"] = "p_63a_10"
		tel["water_temp_c"] = wt
		tel["oil_temp_c"] = 105.0
		tel["throttle_pct"] = thr
		ft.EnrichTelemetryWithContext(tel, nil, nil, SubModeAir, "m_rb_schmitt", t0.Add(dt), &FlightTerrainContext{
			AircraftSpec: p63,
			Config:       FlightConfig{PhysicsMode: "rb"},
		})
		return tel
	}
	stepRB(ftCool, 0, 146.0, 35.0) // baseline high temp sample at 35% throttle? wait: 1st sample has no falling history
	// Use below-redline 141C -> spike 145C at 100% -> cut throttle to 30% and drop 145 -> 143.5 (still >142.5 but falling!)
	ftCool2 := NewFlightTracker()
	stepRB(ftCool2, 0, 141.0, 100.0)
	stepRB(ftCool2, 2*time.Second, 141.5, 30.0)
	// Simulate starting below redline, brief 145C reading then cooling 143.5C at 30% throttle
	ftCool3 := NewFlightTracker()
	stepRB(ftCool3, 0, 145.0, 30.0) // already latched if >= 142.5 on first frame; test fresh crossing while cooling:
	ftCool4 := NewFlightTracker()
	stepRB(ftCool4, 0, 144.0, 100.0)           // latches at 144 (seq=1)
	stepRB(ftCool4, 2*time.Second, 132.0, 30.0) // drops >= 10C below 142.5 => unlatches!
	// Now jump to 146 -> wait: if cooling from 145 to 143.5 while unlatched:
	ftCool5 := NewFlightTracker()
	stepRB(ftCool5, 0, 141.0, 30.0)
	stepRB(ftCool5, 1*time.Second, 140.0, 30.0)
	// Suppose sensor jumps above redline but is falling relative to 1.5s ago
	ftCool5.tempWindow = []tempSample{
		{at: t0, maxExcess: 3.0},
		{at: t0.Add(1500 * time.Millisecond), maxExcess: 1.5},
	}
	telCoolSup := stepRB(ftCool5, 2*time.Second, 143.0, 30.0) // excess=0.5 <= 3.0-0.5 and <= 1.5+0.1
	if telCoolSup["engine_overheat"] != false {
		t.Fatalf("expected cooling suppression (throttle<=40%% & falling) to prevent overheat trigger")
	}

	// 5. [RB] Schmitt hysteresis: single-shot seq=1, no re-alert until -10C reset or +8C escalation
	ftHys := NewFlightTracker()
	t1 := stepRB(ftHys, 0, 143.0, 100.0) // excess +0.5 -> latch seq=1
	if t1["engine_overheat"] != true || t1["overheat_alert_seq"] != 1 {
		t.Fatalf("expected initial overheat latch seq=1, got oh=%v seq=%v", t1["engine_overheat"], t1["overheat_alert_seq"])
	}
	// Stays at 144C..146C (< +8C escalation) -> seq MUST stay 1 (no repeat!)
	t2 := stepRB(ftHys, 10*time.Second, 145.0, 100.0)
	if t2["overheat_alert_seq"] != 1 || t2["overheat_level"] != "critical" {
		t.Fatalf("expected no repeat seq=1 and critical at 10s, got seq=%v lvl=%v", t2["overheat_alert_seq"], t2["overheat_level"])
	}
	// Cool only 5C below redline (137.5C, within -10C hysteresis band) then rise to 144C -> stays latched, NO new seq
	t3 := stepRB(ftHys, 14*time.Second, 137.5, 80.0)
	if t3["engine_overheat"] != true || t3["overheat_alert_seq"] != 1 {
		t.Fatalf("expected hysteresis to keep latched at -5C without re-triggering, got oh=%v seq=%v", t3["engine_overheat"], t3["overheat_alert_seq"])
	}
	t4 := stepRB(ftHys, 16*time.Second, 144.0, 100.0)
	if t4["overheat_alert_seq"] != 1 {
		t.Fatalf("expected no re-announce when re-exceeding without -10C cooldown, got seq=%v", t4["overheat_alert_seq"])
	}
	// Escalate >= +8C above last announced (+0.5 + 8.0 => 151.0C) -> allowed to announce seq=2
	t5 := stepRB(ftHys, 18*time.Second, 151.5, 100.0)
	if t5["overheat_alert_seq"] != 2 {
		t.Fatalf("expected +8C worsening escalation to bump seq=2, got seq=%v", t5["overheat_alert_seq"])
	}
	// Cool >= 10C below redline (142.5 - 10 = 132.5 => 131.0C) -> unlatch; then re-exceed -> seq=3
	t6 := stepRB(ftHys, 22*time.Second, 131.0, 50.0)
	if t6["engine_overheat"] != false || t6["overheat_level"] != "none" {
		t.Fatalf("expected -10C cooldown to unlatch overheat, got oh=%v lvl=%v", t6["engine_overheat"], t6["overheat_level"])
	}
	t7 := stepRB(ftHys, 25*time.Second, 143.5, 100.0)
	if t7["engine_overheat"] != true || t7["overheat_alert_seq"] != 3 {
		t.Fatalf("expected fresh overheat after full -10C cooldown to bump seq=3, got oh=%v seq=%v", t7["engine_overheat"], t7["overheat_alert_seq"])
	}
}
