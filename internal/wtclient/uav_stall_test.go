package wtclient

import (
	"testing"
	"time"

	"wt-tactical-map/internal/offlinedata"
)

func TestUAVClassification_RealOfflineSpecs(t *testing.T) {
	st := loadTestOfflineStore(t)

	reconCases := []string{
		"ucav_recon_micro",
		"ucav_recon_micro_flir",
		"uav_quadcopter",
		"scout_uav",
	}
	for _, id := range reconCases {
		spec, _ := st.LookupAircraft(id)
		kind := ClassifyUAV(id, nil, spec)
		if kind != UAVKindRecon {
			t.Fatalf("expected %s -> UAVKindRecon, got %q", id, kind)
		}
		_, _, isUAV, detKind := DetectVehicleClassification(
			map[string]any{"valid": true, "army": "air", "type": id},
			map[string]any{"valid": true, "IAS, km/h": 95.0},
			nil,
			map[string]any{"valid": true, "army": "air", "vehicle_type": id, "aircraft_spec": spec},
		)
		if !isUAV || detKind != UAVKindRecon {
			t.Fatalf("expected DetectVehicleClassification(%s) isUAV=true kind=recon_uav, got isUAV=%v kind=%q", id, isUAV, detKind)
		}
	}

	strikeCases := []struct {
		id      string
		wantSub VehicleSubMode
	}{
		{"ucav_mq_1_predator", SubModeAir},
		{"ucav_mq_1_predator_usa_killstreak", SubModeAir},
		{"ucav_orion", SubModeAir},
		{"ucav_wing_loong_i", SubModeAir},
		{"uav_inf_strike_drone", SubModeAir},
		{"uav_inf_fpv_strike_drone", SubModeHeli},
	}
	for _, tc := range strikeCases {
		spec, _ := st.LookupAircraft(tc.id)
		kind := ClassifyUAV(tc.id, nil, spec)
		if kind != UAVKindStrike {
			t.Fatalf("expected %s -> UAVKindStrike, got %q", tc.id, kind)
		}
		sub, _, isUAV, detKind := DetectVehicleClassification(
			map[string]any{"valid": true, "army": "air", "type": tc.id},
			map[string]any{"valid": true, "IAS, km/h": 155.0},
			nil,
			map[string]any{"valid": true, "army": "air", "vehicle_type": tc.id, "aircraft_spec": spec},
		)
		if sub != tc.wantSub || !isUAV || detKind != UAVKindStrike {
			t.Fatalf("expected %s -> sub=%s isUAV=true kind=strike_ucav, got sub=%s isUAV=%v kind=%q", tc.id, tc.wantSub, sub, isUAV, detKind)
		}
	}

	normalCases := []string{
		"meteor_fmk8_reaper",
		"scout_ah_mk1",
		"fa_18c_late",
		"f_4s",
		"f4u_4b",
	}
	for _, id := range normalCases {
		spec, _ := st.LookupAircraft(id)
		if kind := ClassifyUAV(id, nil, spec); kind != UAVKindNone {
			t.Fatalf("expected normal aircraft %s -> UAVKindNone, got %q", id, kind)
		}
		if IsUAVVehicle(id, nil) {
			t.Fatalf("expected IsUAVVehicle(%s)=false", id)
		}
	}
}

func TestReconUAV_ZeroStallPullupAndBombingAlerts(t *testing.T) {
	st := loadTestOfflineStore(t)
	ft := NewFlightTracker()
	t0 := time.Unix(1700100000, 0)

	mapInfo := map[string]any{
		"map_min": []any{-4000.0, -4000.0},
		"map_max": []any{4000.0, 4000.0},
	}
	objs := []map[string]any{
		{"role": "player", "type": "aircraft", "icon": "uav", "x": 0.5, "y": 0.5},
		{"role": "other", "type": "bombing_point", "color": "#FF2020", "x": 0.5, "y": 0.25},
	}
	ridgeElev := func(wx, wz float64) (float64, bool) {
		if wz > 120.0 {
			return 500.0, true
		}
		return 0.0, true
	}

	reconVehicles := []struct {
		id   string
		ias  float64
		alt  float64
		vy   float64
		aoa  float64
		roll float64
	}{
		{"ucav_recon_micro", 82.0, 65.0, -10.0, 18.0, 40.0},
		{"ucav_recon_micro_flir", 110.0, 55.0, -12.0, 16.0, 35.0},
		{"uav_quadcopter", 130.0, 90.0, -8.0, 15.0, 25.0},
	}

	for i, rc := range reconVehicles {
		spec, _ := st.LookupAircraft(rc.id)
		for frame := 0; frame < 4; frame++ {
			tel := emptyTelemetry()
			tel["valid"] = true
			tel["vehicle_type"] = rc.id
			tel["aircraft_spec"] = spec
			tel["altitude_m"] = rc.alt
			tel["ias_kmh"] = rc.ias
			tel["tas_kmh"] = rc.ias + 5.0
			tel["climb_mps"] = rc.vy
			tel["heading_deg"] = 0.0
			tel["roll_deg"] = rc.roll
			tel["pitch_deg"] = 12.0

			ind := map[string]any{"valid": true, "army": "air", "type": rc.id, "radio_altitude": rc.alt}
			stData := map[string]any{"valid": true, "IAS, km/h": rc.ias, "AoA, deg": rc.aoa, "Ny": 1.1}

			ft.EnrichTelemetryWithContext(tel, ind, stData, SubModeAir, "m_recon", t0.Add(time.Duration(i*10+frame)*time.Second), &FlightTerrainContext{
				QueryElevation: ridgeElev,
				MapInfo:        mapInfo,
				Objects:        objs,
				AircraftSpec:   spec,
				Config:         FlightConfig{PullupAlertMode: "combat", PullupMarginSec: 1.1, PhysicsMode: "rb", StructuralWarnEnabled: true},
			})

			if tel["is_recon_uav"] != true || tel["is_uav"] != true {
				t.Fatalf("%s frame %d: expected is_recon_uav=true & is_uav=true", rc.id, frame)
			}
			if tel["stall_risk"] != false || tel["pullup_risk"] != false || tel["pullup_caution"] != false ||
				tel["high_g_risk"] != false || tel["overspeed_risk"] != false {
				t.Fatalf("%s frame %d: recon UAV must stay silent, got stall=%v pullup=%v caution=%v highG=%v overspeed=%v",
					rc.id, frame, tel["stall_risk"], tel["pullup_risk"], tel["pullup_caution"], tel["high_g_risk"], tel["overspeed_risk"])
			}
			if warns, _ := tel["flight_warnings"].([]string); len(warns) != 0 {
				t.Fatalf("%s frame %d: expected empty flight_warnings, got %v", rc.id, frame, warns)
			}
			if tel["climb_advice"] != nil {
				t.Fatalf("%s frame %d: expected climb_advice=nil, got %v", rc.id, frame, tel["climb_advice"])
			}

			g := ComputeBombingGuidance(BombingEvalInput{
				OfflineStore: st,
				Config:       BombingConfig{Enabled: true, ShowCasCorridors: true},
				Telemetry:    tel,
				MapInfo:      mapInfo,
				Objects:      objs,
			})
			if g != nil {
				t.Fatalf("%s: expected ComputeBombingGuidance=nil for recon UAV, got %+v", rc.id, g)
			}
		}
	}
}

func TestStrikeUCAV_StallFallbackCruiseSilentAndTrueStall(t *testing.T) {
	st := loadTestOfflineStore(t)
	ft := NewFlightTracker()
	t0 := time.Unix(1700101000, 0)

	// 1. Stall speed resolution & fallback (>125 km/h or missing -> 95 km/h)
	mq1, okMQ := st.LookupAircraft("ucav_mq_1_predator")
	orion, okOr := st.LookupAircraft("ucav_orion")
	wing, okWL := st.LookupAircraft("ucav_wing_loong_i")
	infDrone, okInf := st.LookupAircraft("uav_inf_strike_drone")
	if !okMQ || !okOr || !okWL || !okInf {
		t.Fatalf("missing strike UCAV offline specs: mq1=%v orion=%v wing=%v inf=%v", okMQ, okOr, okWL, okInf)
	}
	for _, spec := range []*offlinedata.AircraftSpec{mq1, orion, wing} {
		got := resolveEffectiveStallSpeedKmh(spec, UAVKindStrike)
		if got < 90.0 || got > 105.0 {
			t.Fatalf("%s: expected real stall ~96.2 km/h, got %.1f", spec.ModelKey, got)
		}
	}
	if got := resolveEffectiveStallSpeedKmh(infDrone, UAVKindStrike); got != strikeUCAVDefaultStallKmh {
		t.Fatalf("uav_inf_strike_drone (stall=%.1f > 125) expected fallback %.1f, got %.1f", infDrone.StallSpeedKmh, strikeUCAVDefaultStallKmh, got)
	}
	if got := resolveEffectiveStallSpeedKmh(nil, UAVKindStrike); got != strikeUCAVDefaultStallKmh {
		t.Fatalf("nil strike UCAV spec expected fallback %.1f, got %.1f", strikeUCAVDefaultStallKmh, got)
	}

	// 2. Cruise/orbit at 140~190 km/h (with gentle descent -2.5 m/s) -> ZERO stall
	mapInfo := map[string]any{"map_min": []any{-8000.0, -8000.0}, "map_max": []any{8000.0, 8000.0}}
	objs := []map[string]any{
		{"role": "player", "x": 0.5, "y": 0.5},
		{"role": "other", "type": "bombing_point", "color": "#FF2020", "x": 0.5, "y": 0.3},
	}

	for idx, item := range []struct {
		id   string
		spec *offlinedata.AircraftSpec
	}{
		{"ucav_mq_1_predator", mq1},
		{"ucav_wing_loong_i", wing},
		{"ucav_orion", orion},
	} {
		for _, ias := range []float64{140.0, 165.0, 190.0} {
			telCruise := emptyTelemetry()
			telCruise["valid"] = true
			telCruise["vehicle_type"] = item.id
			telCruise["aircraft_spec"] = item.spec
			telCruise["altitude_m"] = 3200.0
			telCruise["ias_kmh"] = ias
			telCruise["tas_kmh"] = ias + 25.0
			telCruise["climb_mps"] = -2.5
			telCruise["roll_deg"] = 22.0
			telCruise["pitch_deg"] = 2.0

			ft.EnrichTelemetryWithContext(
				telCruise,
				map[string]any{"valid": true, "army": "air", "type": item.id},
				map[string]any{"valid": true, "IAS, km/h": ias, "AoA, deg": 8.0, "Ny": 1.1},
				SubModeAir,
				"m_ucav",
				t0.Add(time.Duration(idx*10)*time.Second),
				&FlightTerrainContext{AircraftSpec: item.spec},
			)
			if telCruise["is_strike_ucav"] != true || telCruise["is_uav"] != true {
				t.Fatalf("%s: expected is_strike_ucav=true", item.id)
			}
			if telCruise["stall_risk"] != false {
				t.Fatalf("%s at %.0f km/h cruise/orbit triggered false stall_risk", item.id, ias)
			}
		}

		// 3. True stall at 85 km/h + high AoA (14 deg) -> MUST trigger stall_risk after airborne arming & 0.6s debounce
		baseT := t0.Add(time.Duration(idx*20) * time.Second)
		for _, dt := range []time.Duration{0, 2200 * time.Millisecond} {
			telArm := emptyTelemetry()
			telArm["valid"] = true
			telArm["vehicle_type"] = item.id
			telArm["aircraft_spec"] = item.spec
			telArm["altitude_m"] = 2500.0
			telArm["ias_kmh"] = 175.0
			telArm["tas_kmh"] = 195.0
			telArm["climb_mps"] = 1.0
			ft.EnrichTelemetryWithContext(
				telArm,
				map[string]any{"valid": true, "army": "air", "type": item.id},
				map[string]any{"valid": true, "IAS, km/h": 175.0, "AoA, deg": 5.0, "gear, %": 0.0},
				SubModeAir,
				"m_ucav_"+item.id,
				baseT.Add(dt),
				&FlightTerrainContext{AircraftSpec: item.spec},
			)
		}
		var telStall map[string]any
		for _, dt := range []time.Duration{3 * time.Second, 3700 * time.Millisecond} {
			telStall = emptyTelemetry()
			telStall["valid"] = true
			telStall["vehicle_type"] = item.id
			telStall["aircraft_spec"] = item.spec
			telStall["altitude_m"] = 2500.0
			telStall["ias_kmh"] = 85.0
			telStall["tas_kmh"] = 95.0
			telStall["climb_mps"] = -6.0
			telStall["pitch_deg"] = 14.0
			ft.EnrichTelemetryWithContext(
				telStall,
				map[string]any{"valid": true, "army": "air", "type": item.id},
				map[string]any{"valid": true, "IAS, km/h": 85.0, "AoA, deg": 14.0, "Ny": 0.9, "gear, %": 0.0},
				SubModeAir,
				"m_ucav_"+item.id,
				baseT.Add(dt),
				&FlightTerrainContext{AircraftSpec: item.spec},
			)
		}
		if telStall["stall_risk"] != true {
			t.Fatalf("%s at 85 km/h + 14 deg AoA expected stall_risk=true", item.id)
		}

		// 4. Iron-bomb CCRP / bomb_overspeed guidance suppressed for strike UCAV
		g := ComputeBombingGuidance(BombingEvalInput{
			OfflineStore: st,
			Config:       BombingConfig{Enabled: true, ShowCasCorridors: true},
			Telemetry:    telStall,
			MapInfo:      mapInfo,
			Objects:      objs,
		})
		if g != nil {
			t.Fatalf("%s: expected ComputeBombingGuidance=nil for strike UCAV, got %+v", item.id, g)
		}
	}
}

func TestConventionalFixedWing_StallJointConfirmationAndSensitivity(t *testing.T) {
	st := loadTestOfflineStore(t)
	ft := NewFlightTracker()
	t0 := time.Unix(1700102000, 0)

	cases := []struct {
		id           string
		cruiseIasKmh float64
		stallIasKmh  float64
	}{
		{"fa_18c_late", 235.0, 240.0},
		{"f_4s", 270.0, 285.0},
		{"f4u_4b", 175.0, 190.0},
	}

	for i, tc := range cases {
		spec, ok := st.LookupAircraft(tc.id)
		if !ok || spec == nil {
			t.Fatalf("missing spec for %s", tc.id)
		}

		// Arm airborne gate (>= 2.0s) before testing stall confirmation
		baseT := t0.Add(time.Duration(i*20) * time.Second)
		for _, dt := range []time.Duration{0, 2200 * time.Millisecond} {
			telArm := emptyTelemetry()
			telArm["valid"] = true
			telArm["vehicle_type"] = tc.id
			telArm["aircraft_spec"] = spec
			telArm["altitude_m"] = 1800.0
			telArm["ias_kmh"] = tc.cruiseIasKmh + 120.0
			telArm["tas_kmh"] = tc.cruiseIasKmh + 140.0
			telArm["climb_mps"] = 2.0
			ft.EnrichTelemetryWithContext(
				telArm,
				map[string]any{"valid": true, "army": "air", "type": tc.id},
				map[string]any{"valid": true, "IAS, km/h": tc.cruiseIasKmh + 120.0, "AoA, deg": 3.0, "gear, %": 0.0},
				SubModeAir,
				"m_fw_"+tc.id,
				baseT.Add(dt),
				&FlightTerrainContext{AircraftSpec: spec},
			)
		}

		// Stable low-AoA level/orbit flight inside margin -> silent
		telLevel := emptyTelemetry()
		telLevel["valid"] = true
		telLevel["vehicle_type"] = tc.id
		telLevel["aircraft_spec"] = spec
		telLevel["altitude_m"] = 1800.0
		telLevel["ias_kmh"] = tc.cruiseIasKmh
		telLevel["tas_kmh"] = tc.cruiseIasKmh + 20.0
		telLevel["climb_mps"] = -1.5
		telLevel["pitch_deg"] = 4.0
		ft.EnrichTelemetryWithContext(
			telLevel,
			map[string]any{"valid": true, "army": "air", "type": tc.id},
			map[string]any{"valid": true, "IAS, km/h": tc.cruiseIasKmh, "AoA, deg": 5.0, "gear, %": 0.0},
			SubModeAir,
			"m_fw_"+tc.id,
			baseT.Add(3*time.Second),
			&FlightTerrainContext{AircraftSpec: spec},
		)
		if telLevel["stall_risk"] != false {
			t.Fatalf("%s at stable %.0f km/h AoA 5 deg should not false-trigger stall", tc.id, tc.cruiseIasKmh)
		}

		// Genuine low-speed high-AoA stall approach sustained >= 0.6s -> triggers stall_risk
		var telStall map[string]any
		for _, dt := range []time.Duration{4 * time.Second, 4700 * time.Millisecond} {
			telStall = emptyTelemetry()
			telStall["valid"] = true
			telStall["vehicle_type"] = tc.id
			telStall["aircraft_spec"] = spec
			telStall["altitude_m"] = 1800.0
			telStall["ias_kmh"] = tc.stallIasKmh
			telStall["tas_kmh"] = tc.stallIasKmh + 20.0
			telStall["climb_mps"] = -4.0
			telStall["pitch_deg"] = 15.0
			ft.EnrichTelemetryWithContext(
				telStall,
				map[string]any{"valid": true, "army": "air", "type": tc.id},
				map[string]any{"valid": true, "IAS, km/h": tc.stallIasKmh, "AoA, deg": 15.0, "gear, %": 0.0},
				SubModeAir,
				"m_fw_"+tc.id,
				baseT.Add(dt),
				&FlightTerrainContext{AircraftSpec: spec},
			)
		}
		if telStall["stall_risk"] != true {
			t.Fatalf("%s at %.0f km/h + 15 deg AoA expected stall_risk=true", tc.id, tc.stallIasKmh)
		}
	}
}

func TestReconUAV_DummyAndEmptyType_RealWorldRepro(t *testing.T) {
	st := loadTestOfflineStore(t)
	c := NewClient(DefaultAppConfig(), nil, false)
	c.SetOfflineStore(st)
	ft := NewFlightTracker()
	t0 := time.Unix(1700200000, 0)

	mapInfo := map[string]any{
		"map_min": []any{-2000.0, -2000.0},
		"map_max": []any{2000.0, 2000.0},
	}
	objs := []map[string]any{
		{"role": "player", "type": "ground_model", "icon": "Player", "x": 0.5, "y": 0.5},
		{"role": "other", "type": "bombing_point", "color": "#FF2020", "x": 0.5, "y": 0.2},
	}

	// Scenario A & B: dummy_plane and empty type with electric zero-fuel telemetry (IAS=118, ALT=113, V/S=+0.1, throttle=92%, Mfuel=0, Mfuel0=0)
	for idx, ind := range []map[string]any{
		{"valid": true, "army": "air", "type": "dummy_plane", "altitude_hour": 113.0, "vario": 0.1, "throttle": 0.92},
		{"valid": false, "type": ""},
	} {
		stData := map[string]any{
			"valid":         true,
			"IAS, km/h":     118.0,
			"TAS, km/h":     121.0,
			"H, m":          113.0,
			"Vy, m/s":       0.1,
			"throttle 1, %": 92.0,
			"Mfuel, kg":     0.0,
			"Mfuel0, kg":    0.0,
		}
		tel := c.buildTelemetry(ind, stData)
		fsm := NewMatchLifecycleFSM()
		fsm.Step(LifecycleInput{
			Now:          t0.Add(time.Duration(idx*10) * time.Second),
			MapInfo:      mapInfo,
			MapInfoValid: true,
			MatchedMapID: "avg_poland",
			Objects:      objs,
			Indicators:   ind,
			StateData:    stData,
			Telemetry:    tel,
		})
		if !fsm.IsReconUAV || !fsm.IsUAV || fsm.UAVKind != UAVKindRecon {
			t.Fatalf("scenario %d: expected FSM IsReconUAV=true, got isUAV=%v isRecon=%v kind=%q sub=%s",
				idx, fsm.IsUAV, fsm.IsReconUAV, fsm.UAVKind, fsm.SubMode)
		}

		ft.EnrichTelemetryWithContext(tel, ind, stData, fsm.SubMode, "m_repro", t0.Add(time.Duration(idx*10)*time.Second), &FlightTerrainContext{
			MapInfo: mapInfo,
			Objects: objs,
		})
		if tel["is_recon_uav"] != true || tel["stall_risk"] != false || tel["pullup_risk"] != false {
			t.Fatalf("scenario %d: expected is_recon_uav=true, stall_risk=false, pullup_risk=false; got recon=%v stall=%v pullup=%v",
				idx, tel["is_recon_uav"], tel["stall_risk"], tel["pullup_risk"])
		}
		if warns, _ := tel["flight_warnings"].([]string); len(warns) != 0 {
			t.Fatalf("scenario %d: expected zero flight_warnings, got %v", idx, warns)
		}
		if g := ComputeBombingGuidance(BombingEvalInput{
			OfflineStore: st,
			Config:       BombingConfig{Enabled: true, ShowCasCorridors: true},
			Telemetry:    tel,
			MapInfo:      mapInfo,
			Objects:      objs,
		}); g != nil {
			t.Fatalf("scenario %d: expected bombing guidance nil, got %+v", idx, g)
		}
		wantRawType := "dummy_plane"
		if idx == 1 {
			wantRawType = ""
		}
		if tel["raw_indicator_type"] != wantRawType || tel["mfuel_kg"] != 0.0 || tel["mfuel0_kg"] != 0.0 {
			t.Fatalf("scenario %d: unexpected debug fields raw=%v mfuel=%v mfuel0=%v",
				idx, tel["raw_indicator_type"], tel["mfuel_kg"], tel["mfuel0_kg"])
		}
	}

	// Scenario C: Prior ground tank frame in same match, then dummy_plane flight even without Mfuel/Mfuel0 fields
	fsmGround := NewMatchLifecycleFSM()
	fsmGround.Step(LifecycleInput{
		Now:          t0,
		MapInfo:      mapInfo,
		MapInfoValid: true,
		MatchedMapID: "avg_poland",
		Objects:      objs,
		Indicators:   map[string]any{"valid": true, "army": "tank", "type": "tankModels/ussr_bmp_2m"},
		StateData:    map[string]any{"valid": true},
		Telemetry:    map[string]any{"valid": true, "army": "tank", "vehicle_type": "tankModels/ussr_bmp_2m"},
	})
	indC := map[string]any{"valid": true, "army": "air", "type": "dummy_plane"}
	stC := map[string]any{"valid": true, "IAS, km/h": 118.0, "H, m": 113.0, "Vy, m/s": 0.1, "throttle 1, %": 92.0}
	telC := c.buildTelemetry(indC, stC)
	fsmGround.Step(LifecycleInput{
		Now:          t0.Add(5 * time.Second),
		MapInfo:      mapInfo,
		MapInfoValid: true,
		MatchedMapID: "avg_poland",
		Objects:      []map[string]any{{"role": "player", "type": "aircraft", "icon": "Player", "x": 0.6, "y": 0.4}},
		Indicators:   indC,
		StateData:    stC,
		Telemetry:    telC,
	})
	if !fsmGround.IsReconUAV || fsmGround.SubMode != SubModeGround {
		t.Fatalf("scenario C: expected priorGround -> IsReconUAV=true & SubModeGround, got recon=%v sub=%s",
			fsmGround.IsReconUAV, fsmGround.SubMode)
	}
}

func TestUnknownFixedWing_LevelPoweredCruiseNoFalseStall(t *testing.T) {
	ft := NewFlightTracker()
	t0 := time.Unix(1700201000, 0)

	// Unknown fixed-wing with real fuel tank (Mfuel0 = 120 kg) cruising level at 95~145 km/h -> no false stall
	for i, ias := range []float64{95.0, 118.0, 145.0} {
		tel := emptyTelemetry()
		tel["valid"] = true
		tel["vehicle_type"] = "custom_unknown_biplane"
		tel["altitude_m"] = 250.0
		tel["ias_kmh"] = ias
		tel["climb_mps"] = 0.2
		tel["throttle_pct"] = 85.0
		tel["mfuel_kg"] = 90.0
		tel["mfuel0_kg"] = 120.0
		ft.EnrichTelemetryWithContext(
			tel,
			map[string]any{"valid": true, "army": "air", "type": "custom_unknown_biplane"},
			map[string]any{"valid": true, "IAS, km/h": ias, "AoA, deg": 6.0, "Mfuel, kg": 90.0, "Mfuel0, kg": 120.0, "throttle 1, %": 85.0},
			SubModeAir,
			"m_unk",
			t0.Add(time.Duration(i)*time.Second),
			nil,
		)
		if tel["is_uav"] != false {
			t.Fatalf("unknown fuel-tank aircraft at %.0f km/h must not be classified as UAV", ias)
		}
		if tel["stall_risk"] != false {
			t.Fatalf("unknown fixed-wing at stable %.0f km/h level cruise must not false-trigger stall", ias)
		}
	}

	// Genuine stall on same unknown fixed-wing: arm airborne gate (>= 2.0s climbing +70m above spawn) then 115 km/h + AoA 14 deg + V/S -5 m/s >= 0.6s -> triggers stall_risk
	for _, dt := range []time.Duration{5 * time.Second, 7200 * time.Millisecond} {
		telArm := emptyTelemetry()
		telArm["valid"] = true
		telArm["vehicle_type"] = "custom_unknown_biplane"
		telArm["altitude_m"] = 320.0
		telArm["ias_kmh"] = 200.0
		telArm["climb_mps"] = 1.0
		telArm["throttle_pct"] = 85.0
		telArm["mfuel_kg"] = 90.0
		telArm["mfuel0_kg"] = 120.0
		ft.EnrichTelemetryWithContext(
			telArm,
			map[string]any{"valid": true, "army": "air", "type": "custom_unknown_biplane"},
			map[string]any{"valid": true, "IAS, km/h": 200.0, "AoA, deg": 4.0, "Mfuel, kg": 90.0, "Mfuel0, kg": 120.0, "gear, %": 0.0},
			SubModeAir,
			"m_unk",
			t0.Add(dt),
			nil,
		)
	}
	var telStall map[string]any
	for _, dt := range []time.Duration{10 * time.Second, 10700 * time.Millisecond} {
		telStall = emptyTelemetry()
		telStall["valid"] = true
		telStall["vehicle_type"] = "custom_unknown_biplane"
		telStall["altitude_m"] = 320.0
		telStall["ias_kmh"] = 115.0
		telStall["climb_mps"] = -5.0
		telStall["throttle_pct"] = 30.0
		telStall["mfuel_kg"] = 90.0
		telStall["mfuel0_kg"] = 120.0
		ft.EnrichTelemetryWithContext(
			telStall,
			map[string]any{"valid": true, "army": "air", "type": "custom_unknown_biplane"},
			map[string]any{"valid": true, "IAS, km/h": 115.0, "AoA, deg": 14.0, "Mfuel, kg": 90.0, "Mfuel0, kg": 120.0, "gear, %": 0.0},
			SubModeAir,
			"m_unk",
			t0.Add(dt),
			nil,
		)
	}
	if telStall["stall_risk"] != true {
		t.Fatalf("expected genuine high-AoA stall on unknown fixed-wing to trigger stall_risk=true")
	}
}

func TestFuelExhaustedFighter_NotMisclassifiedAsUAV(t *testing.T) {
	st := loadTestOfflineStore(t)
	fa18, ok := st.LookupAircraft("fa_18c_late")
	if !ok || fa18 == nil {
		t.Fatalf("missing fa_18c_late spec")
	}
	ft := NewFlightTracker()
	t0 := time.Unix(1700202000, 0)

	// Fuel exhausted (Mfuel=0, Mfuel0=4900) gliding at 165 km/h with AoA 15 deg
	ind := map[string]any{"valid": true, "army": "air", "type": "fa_18c_late"}
	stData := map[string]any{"valid": true, "IAS, km/h": 165.0, "AoA, deg": 15.0, "Mfuel, kg": 0.0, "Mfuel0, kg": 4900.0, "throttle 1, %": 100.0}
	tel := emptyTelemetry()
	tel["valid"] = true
	tel["vehicle_type"] = "fa_18c_late"
	tel["aircraft_spec"] = fa18
	tel["altitude_m"] = 600.0
	tel["ias_kmh"] = 165.0
	tel["climb_mps"] = -8.0
	tel["throttle_pct"] = 100.0
	tel["mfuel_kg"] = 0.0
	tel["mfuel0_kg"] = 4900.0

	sub, _, isUAV, kind := DetectVehicleClassificationWithContext(ind, stData, nil, tel, true)
	if sub != SubModeAir || isUAV || kind != UAVKindNone {
		t.Fatalf("fuel-exhausted F/A-18C must remain SubModeAir non-UAV, got sub=%s isUAV=%v kind=%q", sub, isUAV, kind)
	}

	// Arm airborne gate (>= 2.0s) at safe speed, then glide dry at 165 km/h >= 0.6s
	for _, dt := range []time.Duration{0, 2200 * time.Millisecond} {
		telArm := emptyTelemetry()
		telArm["valid"] = true
		telArm["vehicle_type"] = "fa_18c_late"
		telArm["aircraft_spec"] = fa18
		telArm["altitude_m"] = 800.0
		telArm["ias_kmh"] = 450.0
		telArm["climb_mps"] = -2.0
		telArm["mfuel_kg"] = 0.0
		telArm["mfuel0_kg"] = 4900.0
		ft.EnrichTelemetryWithContext(telArm, ind, map[string]any{"valid": true, "IAS, km/h": 450.0, "AoA, deg": 5.0, "gear, %": 0.0}, sub, "m_dry", t0.Add(dt), &FlightTerrainContext{AircraftSpec: fa18})
	}

	for _, dt := range []time.Duration{3 * time.Second, 3700 * time.Millisecond} {
		tel = emptyTelemetry()
		tel["valid"] = true
		tel["vehicle_type"] = "fa_18c_late"
		tel["aircraft_spec"] = fa18
		tel["altitude_m"] = 600.0
		tel["ias_kmh"] = 165.0
		tel["climb_mps"] = -8.0
		tel["throttle_pct"] = 100.0
		tel["mfuel_kg"] = 0.0
		tel["mfuel0_kg"] = 4900.0
		ft.EnrichTelemetryWithContext(tel, ind, stData, sub, "m_dry", t0.Add(dt), &FlightTerrainContext{AircraftSpec: fa18})
	}
	if tel["is_uav"] != false || tel["is_recon_uav"] != false {
		t.Fatalf("expected is_uav=false for dry F/A-18C")
	}
	if tel["stall_risk"] != true {
		t.Fatalf("expected stall_risk=true for dry F/A-18C gliding at 165 km/h")
	}
}

func TestIsAirOverlayContext(t *testing.T) {
	cases := []struct {
		name  string
		state map[string]any
		want  bool
	}{
		{
			name:  "nil state",
			state: nil,
			want:  false,
		},
		{
			name:  "standby",
			state: map[string]any{"status": "standby", "in_match": false},
			want:  false,
		},
		{
			name: "pure air RB active",
			state: map[string]any{
				"status":   "active",
				"in_match": true,
				"lifecycle": map[string]any{
					"sub_mode": "air",
				},
				"telemetry": map[string]any{
					"army":         "air",
					"vehicle_type": "f_16c",
				},
				"objects": []map[string]any{
					{"role": "player", "type": "aircraft", "icon": "Fighter", "x": 0.5, "y": 0.5},
					{"role": "airfield", "type": "airfield", "x": 0.1, "y": 0.8},
				},
			},
			want: true,
		},
		{
			name: "pure air spawn selection before spawn",
			state: map[string]any{
				"status":   "active",
				"in_match": true,
				"map_info": map[string]any{"map_min": []any{-32000.0, -32000.0}, "map_max": []any{32000.0, 32000.0}},
				"objects": []map[string]any{
					{"role": "airfield", "type": "airfield", "x": 0.1, "y": 0.8},
					{"role": "spawn_ally", "type": "fighter", "icon": "Fighter", "x": 0.2, "y": 0.8},
				},
			},
			want: true,
		},
		{
			name: "ground tank in ground RB",
			state: map[string]any{
				"status":   "active",
				"in_match": true,
				"lifecycle": map[string]any{
					"sub_mode": "ground",
				},
				"telemetry": map[string]any{
					"army":         "tank",
					"vehicle_type": "us_m1a2_abrams",
				},
				"objects": []map[string]any{
					{"role": "player", "type": "ground_model", "icon": "Player", "x": 0.4, "y": 0.6},
					{"role": "capture_zone", "type": "capture_zone", "x": 0.5, "y": 0.5},
				},
			},
			want: false,
		},
		{
			name: "ground RB fixed-wing CAS",
			state: map[string]any{
				"status":   "active",
				"in_match": true,
				"lifecycle": map[string]any{
					"sub_mode": "air",
				},
				"telemetry": map[string]any{
					"army":         "air",
					"vehicle_type": "a_10a_early",
				},
				"objects": []map[string]any{
					{"role": "player", "type": "aircraft", "icon": "Assault", "x": 0.2, "y": 0.8},
					{"role": "capture_zone", "type": "capture_zone", "x": 0.5, "y": 0.5},
				},
			},
			want: true,
		},
		{
			name: "ground RB helicopter CAS",
			state: map[string]any{
				"status":   "active",
				"in_match": true,
				"lifecycle": map[string]any{
					"sub_mode": "heli",
				},
				"telemetry": map[string]any{
					"army":         "helicopter",
					"vehicle_type": "ah_64d",
				},
				"objects": []map[string]any{
					{"role": "player", "type": "helicopter", "icon": "Helicopter", "x": 0.3, "y": 0.7},
					{"role": "capture_zone", "type": "capture_zone", "x": 0.5, "y": 0.5},
				},
			},
			want: true,
		},
		{
			name: "ground RB recon UAV",
			state: map[string]any{
				"status":   "active",
				"in_match": true,
				"lifecycle": map[string]any{
					"sub_mode":     "ground",
					"is_uav":       true,
					"is_recon_uav": true,
				},
				"telemetry": map[string]any{
					"is_uav":       true,
					"is_recon_uav": true,
				},
				"objects": []map[string]any{
					{"role": "player", "type": "ground_model", "icon": "Player", "x": 0.4, "y": 0.6},
					{"role": "capture_zone", "type": "capture_zone", "x": 0.5, "y": 0.5},
				},
			},
			want: true,
		},
		{
			name: "ground RB strike UCAV",
			state: map[string]any{
				"status":   "active",
				"in_match": true,
				"lifecycle": map[string]any{
					"sub_mode":       "air",
					"is_uav":         true,
					"is_strike_ucav": true,
				},
				"telemetry": map[string]any{
					"army":         "air",
					"vehicle_type": "mq_1_predator",
					"is_uav":       true,
				},
				"objects": []map[string]any{
					{"role": "capture_zone", "type": "capture_zone", "x": 0.5, "y": 0.5},
				},
			},
			want: true,
		},
		{
			name: "naval ship on 20km map must NOT trigger",
			state: map[string]any{
				"status":   "active",
				"in_match": true,
				"lifecycle": map[string]any{
					"sub_mode": "ground",
				},
				"map_info": map[string]any{"map_min": []any{-10000.0, -10000.0}, "map_max": []any{10000.0, 10000.0}},
				"telemetry": map[string]any{
					"army":         "ship",
					"vehicle_type": "us_destroyer_fletcher",
				},
				"objects": []map[string]any{
					{"role": "player", "type": "ship", "icon": "Destroyer", "x": 0.5, "y": 0.5},
					{"role": "capture_zone", "type": "capture_zone", "x": 0.5, "y": 0.4},
				},
			},
			want: false,
		},
		{
			name: "naval scout plane / CAS aircraft",
			state: map[string]any{
				"status":   "active",
				"in_match": true,
				"lifecycle": map[string]any{
					"sub_mode": "air",
				},
				"telemetry": map[string]any{
					"army":         "air",
					"vehicle_type": "os2u_1",
				},
				"objects": []map[string]any{
					{"role": "player", "type": "aircraft", "icon": "Fighter", "x": 0.5, "y": 0.5},
					{"role": "ally", "type": "ship", "icon": "Destroyer", "x": 0.4, "y": 0.6},
				},
			},
			want: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := IsAirOverlayContext(tc.state); got != tc.want {
				t.Fatalf("IsAirOverlayContext(%s) = %v, want %v", tc.name, got, tc.want)
			}
		})
	}
}

func TestClassifyObjects_OwnYellowReconUAVNeverEnemy(t *testing.T) {
	raw := []map[string]any{
		// Ground player tank (RDF/LT) in yellow/gold player color
		{"type": "ground_model", "icon": "Player", "color": "#FAC81E", "color[]": []any{250.0, 200.0, 30.0}, "x": 0.42, "y": 0.61},
		// Own airborne recon UAV after switching back to tank: yellow color, reported as aircraft/Fighter or scout_uav
		{"type": "aircraft", "icon": "Fighter", "color": "#FAC81E", "color[]": []any{250.0, 200.0, 30.0}, "x": 0.48, "y": 0.49, "dx": 0.6, "dy": -0.8},
		{"type": "aircraft", "icon": "scout_uav", "color": "#FA9600", "color[]": []any{250.0, 150.0, 0.0}, "x": 0.50, "y": 0.47},
		{"type": "aircraft", "icon": "uav", "color": "#FACC15", "color[]": []any{250.0, 204.0, 21.0}, "x": 0.51, "y": 0.46},
		// Normal hostile red fixed-wing & helicopter & scouted enemy tank (must remain enemy)
		{"type": "aircraft", "icon": "Fighter", "color": "#FA0C00", "color[]": []any{250.0, 12.0, 0.0}, "x": 0.72, "y": 0.25},
		{"type": "helicopter", "icon": "Helicopter", "color": "#FF2020", "color[]": []any{255.0, 32.0, 32.0}, "x": 0.78, "y": 0.22},
		{"type": "ground_model", "icon": "MediumTank", "color": "#FF2020", "blink": 1.0, "x": 0.64, "y": 0.35},
		// Normal friendly blue fighter (must remain ally and NOT marked is_uav)
		{"type": "aircraft", "icon": "Fighter", "color": "#174DFF", "color[]": []any{23.0, 77.0, 255.0}, "x": 0.22, "y": 0.75},
	}

	objs := classifyObjects(raw)
	if len(objs) != len(raw) {
		t.Fatalf("expected %d objects, got %d", len(raw), len(objs))
	}

	if objs[0]["role"] != "player" {
		t.Fatalf("expected ground player role=player, got %v", objs[0]["role"])
	}
	for _, idx := range []int{1, 2, 3} {
		o := objs[idx]
		if o["role"] != "ally" {
			t.Fatalf("own UAV idx=%d must be role=ally, got %v (%+v)", idx, o["role"], o)
		}
		if scouted, _ := o["scouted"].(bool); scouted {
			t.Fatalf("own UAV idx=%d must not be scouted=true", idx)
		}
		if isUAV, _ := o["is_uav"].(bool); !isUAV {
			t.Fatalf("own UAV idx=%d expected is_uav=true", idx)
		}
		if isRecon, _ := o["is_recon_uav"].(bool); !isRecon {
			t.Fatalf("own UAV idx=%d expected is_recon_uav=true", idx)
		}
		if isOwn, _ := o["is_own_uav"].(bool); !isOwn {
			t.Fatalf("own UAV idx=%d expected is_own_uav=true", idx)
		}
	}

	for _, idx := range []int{4, 5, 6} {
		if objs[idx]["role"] != "enemy" {
			t.Fatalf("hostile unit idx=%d must remain role=enemy, got %v", idx, objs[idx]["role"])
		}
	}
	if objs[7]["role"] != "ally" {
		t.Fatalf("friendly blue fighter must remain role=ally, got %v", objs[7]["role"])
	}
	if isUAV, _ := objs[7]["is_uav"].(bool); isUAV {
		t.Fatalf("friendly blue fighter must not be marked is_uav=true")
	}
}
