package wtclient

import (
	"fmt"
	"math"
	"testing"
	"time"

	"wt-tactical-map/internal/offlinedata"
)

// simulateTrueBombImpactM integrates true free-fall ballistics at 100Hz (dt=0.01s)
// from exact release state (posX, altM, vx, vy) down to targetElevM.
func simulateTrueBombImpactM(bomb offlinedata.BombSpec, startX, altM, targetElevM, vx0, vy0 float64) (impactX, tofS float64) {
	mass := bomb.MassKg
	if mass <= 1.0 {
		mass = 240.0
	}
	cda0, cdaBrake, tOpen0, tOpen1 := bombDragAreas(bomb)
	x, y := startX, altM
	vx, vy := vx0, vy0
	t := 0.0
	const dt = 0.01

	deriv := func(tc, yc, vxc, vyc float64) (dx, dy, dvx, dvy float64) {
		rho, sound := isaDensityAndSound(yc)
		spd := math.Hypot(vxc, vyc)
		cda := cda0
		if cdaBrake > cda0 && tc > tOpen0 {
			frac := math.Min(1.0, (tc-tOpen0)/(tOpen1-tOpen0))
			cda = cda0 + (cdaBrake-cda0)*frac
		}
		if sound > 1.0 {
			cda *= machDragMultiplier(spd / sound)
		}
		k := 0.5 * rho * spd * cda / mass
		return vxc, vyc, -k * vxc, -gravityMps2 - k*vyc
	}

	for t < 240.0 && y > targetElevM {
		dx1, dy1, dvx1, dvy1 := deriv(t, y, vx, vy)
		dx2, dy2, dvx2, dvy2 := deriv(t+0.5*dt, y+0.5*dt*dy1, vx+0.5*dt*dvx1, vy+0.5*dt*dvy1)
		dx3, dy3, dvx3, dvy3 := deriv(t+0.5*dt, y+0.5*dt*dy2, vx+0.5*dt*dvx2, vy+0.5*dt*dvy2)
		dx4, dy4, dvx4, dvy4 := deriv(t+dt, y+dt*dy3, vx+dt*dvx3, vy+dt*dvy3)

		nx := x + (dt/6.0)*(dx1+2*dx2+2*dx3+dx4)
		ny := y + (dt/6.0)*(dy1+2*dy2+2*dy3+dy4)
		nvx := vx + (dt/6.0)*(dvx1+2*dvx2+2*dvx3+dvx4)
		nvy := vy + (dt/6.0)*(dvy1+2*dvy2+2*dvy3+dvy4)
		if ny <= targetElevM {
			frac := 1.0
			if denom := y - ny; denom > 1e-6 {
				frac = math.Max(0, math.Min(1, (y-targetElevM)/denom))
			}
			return x + frac*(nx-x), t + frac*dt
		}
		x, y, vx, vy = nx, ny, nvx, nvy
		t += dt
	}
	return x, t
}

type metronomeSim struct {
	lastStage string
	lastAt    time.Time
	stamps    map[string]time.Time
	seq       []string
}

func newMetronomeSim() *metronomeSim {
	return &metronomeSim{stamps: make(map[string]time.Time)}
}

// step mirrors web/js/spatial_audio.js updateBombingCue 1.5s equidistant metronome logic.
func (m *metronomeSim) step(g *BombingGuidance, pullupRisk bool, now time.Time) string {
	if g == nil || !g.Enabled || !g.Valid || g.TargetSource == "none" || pullupRisk {
		return ""
	}
	if g.HeadingErrorDeg == nil || math.Abs(*g.HeadingErrorDeg) > 25.0 {
		return ""
	}
	tRel := g.TimeToReleaseS
	if tRel == nil && !g.InReleaseWindow {
		return ""
	}
	stage := ""
	if g.InReleaseWindow || (tRel != nil && *tRel <= 0.22 && *tRel >= -0.45) {
		if g.DiveTooSteep || g.LateralZone == "red" || g.ReleaseBlockedReason == "lateral_off" {
			return ""
		}
		stage = "drop"
	} else if tRel != nil && *tRel > 0.22 && *tRel <= 0.65 {
		stage = "m05"
	} else if tRel != nil && *tRel > 0.65 && *tRel <= 1.15 {
		stage = "m10"
	} else if tRel != nil && *tRel > 1.15 && *tRel <= 1.68 {
		stage = "m15"
	} else if tRel != nil && *tRel > 2.5 {
		m.lastStage = ""
		return ""
	}
	if stage == "" || stage == m.lastStage {
		return ""
	}
	if !m.lastAt.IsZero() && now.Sub(m.lastAt) < 200*time.Millisecond {
		return ""
	}
	m.lastStage = stage
	m.lastAt = now
	if _, exists := m.stamps[stage]; !exists {
		m.stamps[stage] = now
		m.seq = append(m.seq, stage)
	}
	return stage
}

type simRunResult struct {
	label          string
	released       bool
	releaseT       float64
	releaseAltM    float64
	releaseTasKmh  float64
	releaseDiveDeg float64
	missM          float64 // signed: + = long, - = short
	dt15to10       float64
	dt10to05       float64
	dt05to00       float64
	steepFrames    int
	pullupFrames   int
	beatSeq        []string
}

func runBombing60HzSim(
	st *offlinedata.Store,
	aircraftKey, bombID, label string,
	initAltM, initTasMps, targetDistM, delaySec float64,
	gammaProfile func(t float64, tas float64) (gammaRad float64, nextTas float64),
) simRunResult {
	const dt = 1.0 / 60.0
	mapSize := 65536.0
	mapInfo := map[string]any{
		"map_min": []any{-mapSize / 2, -mapSize / 2},
		"map_max": []any{mapSize / 2, mapSize / 2},
	}
	bomb, _ := st.GetBombSpec(bombID)
	acSpec, _ := st.LookupAircraft(aircraftKey)

	bt := NewBombingTracker()
	ft := NewFlightTracker()
	met := newMetronomeSim()

	xM := 0.0
	altM := initAltM
	tasMps := initTasMps
	t0 := time.Unix(1700010000, 0)
	res := simRunResult{label: label}

	for step := 0; step < 60*45; step++ {
		t := float64(step) * dt
		now := t0.Add(time.Duration(math.Round(t * float64(time.Second))))
		gammaRad, nextTas := gammaProfile(t, tasMps)
		vx := tasMps * math.Cos(gammaRad)
		vy := tasMps * math.Sin(gammaRad)

		rho, sound := isaDensityAndSound(altM)
		iasMps := tasMps * math.Sqrt(math.Max(0.2, rho)/1.225)
		mach := tasMps / math.Max(200.0, sound)

		pxNorm := 0.5
		pyNorm := 0.5 + (mapSize/4-xM)/mapSize
		tyNorm := 0.5 + (mapSize/4-targetDistM)/mapSize
		objs := []map[string]any{
			{"role": "player", "x": pxNorm, "y": pyNorm},
			{"role": "other", "type": "bombing_point", "color": "#FF2020", "x": 0.5, "y": tyNorm},
		}
		tel := map[string]any{
			"valid":        true,
			"vehicle_type": aircraftKey,
			"altitude_m":   altM,
			"tas_kmh":      tasMps * 3.6,
			"ias_kmh":      iasMps * 3.6,
			"mach":         mach,
			"climb_mps":    vy,
			"heading_deg":  0.0,
			"roll_deg":     0.0,
		}
		ft.EnrichTelemetryWithContext(tel, nil, map[string]any{"Ny": 1.0}, SubModeAir, "sim_"+label, now, &FlightTerrainContext{
			AircraftSpec: acSpec,
			Config:       FlightConfig{PullupAlertMode: "combat", PullupMarginSec: 1.1, PhysicsMode: "rb", StructuralWarnEnabled: true},
		})
		g := bt.Evaluate(BombingEvalInput{
			OfflineStore: st,
			Config: BombingConfig{
				Enabled:         true,
				SelectedBombID:  bombID,
				ReleaseDelaySec: delaySec,
			},
			Telemetry: tel,
			MapInfo:   mapInfo,
			Objects:   objs,
		}, now)

		pullupRisk, _ := tel["pullup_risk"].(bool)
		if pullupRisk {
			res.pullupFrames++
		}
		if g != nil && g.DiveTooSteep {
			res.steepFrames++
		}
		stage := met.step(g, pullupRisk, now)
		_ = stage
		// Simulate pilot pressing Space at CCRP T-0.0s (metronome "Di!" target moment)
		if g != nil && g.TimeToReleaseS != nil && *g.TimeToReleaseS <= 0.0 && !res.released && !g.DiveTooSteep {
			// Simulate physical bomb release after player reaction delay + 65ms link latency
			effLag := math.Max(0, delaySec+bombSystemLatencySec)
			relX := xM + vx*effLag
			relAlt := altM + vy*effLag
			impX, _ := simulateTrueBombImpactM(bomb, relX, relAlt, 0, vx, vy)
			res.released = true
			res.releaseT = t
			res.releaseAltM = altM
			res.releaseTasKmh = tasMps * 3.6
			res.releaseDiveDeg = gammaRad * 180.0 / math.Pi
			res.missM = impX - targetDistM
			break
		}

		xM += vx * dt
		altM += vy * dt
		tasMps = nextTas
		if altM <= 20.0 || xM > targetDistM+1500.0 {
			break
		}
	}

	res.beatSeq = met.seq
	if t15, ok15 := met.stamps["m15"]; ok15 {
		if t10, ok10 := met.stamps["m10"]; ok10 {
			res.dt15to10 = t10.Sub(t15).Seconds()
		}
	}
	if t10, ok10 := met.stamps["m10"]; ok10 {
		if t05, ok05 := met.stamps["m05"]; ok05 {
			res.dt10to05 = t05.Sub(t10).Seconds()
		}
	}
	if t05, ok05 := met.stamps["m05"]; ok05 {
		if t00, ok00 := met.stamps["drop"]; ok00 {
			res.dt05to00 = t00.Sub(t05).Seconds()
		}
	}
	return res
}

func Test3D4VirtualFlightBench(t *testing.T) {
	st := loadTestOfflineStore(t)

	// Verify real offline specs for F/A-18C Late, F-4S, Mk82, Mk84 exist
	fa18, okFA := st.LookupAircraft("fa_18c_late")
	f4s, okF4 := st.LookupAircraft("f_4s")
	mk82, ok82 := st.GetBombSpec("us_500lb_mk_82_ldgp")
	mk84, ok84 := st.GetBombSpec("us_2000lb_mk_84_ldgp")
	if !okFA || !okF4 || !ok82 || !ok84 {
		t.Fatalf("missing offline specs: fa18=%v f4s=%v mk82=%v mk84=%v", okFA, okF4, ok82, ok84)
	}
	t.Logf("Loaded specs: F/A-18C Late (MaxG=%.1f RefPull=%.1f) | F-4S (MaxG=%.1f RefPull=%.1f) | Mk82 (%.1fkg) | Mk84 (%.1fkg)",
		fa18.MaxGPos, fa18.RefPulloutG, f4s.MaxGPos, f4s.RefPulloutG, mk82.MassKg, mk84.MassKg)

	const dt = 1.0 / 60.0

	// 工况 1：中高空平飞投弹
	c1A := runBombing60HzSim(st, "fa_18c_late", "us_500lb_mk_82_ldgp", "C1_FA18_3500m_Level_Mk82",
		3500.0, 250.0, 9500.0, 0.25,
		func(t, tas float64) (float64, float64) { return 0.0, tas })
	c1B := runBombing60HzSim(st, "fa_18c_late", "us_2000lb_mk_84_ldgp", "C1_FA18_3500m_Level_Mk84",
		3500.0, 250.0, 9500.0, 0.25,
		func(t, tas float64) (float64, float64) { return 0.0, tas })
	c1C := runBombing60HzSim(st, "f_4s", "us_500lb_mk_82_ldgp", "C1_F4S_4000m_Level_Mk82",
		4000.0, 265.0, 10500.0, 0.25,
		func(t, tas float64) (float64, float64) { return 0.0, tas })

	// 工况 2：5000m 高空 +20° 仰角动态甩投（从平飞拉起至 +20°，含重力爬升掉速）
	c2A := runBombing60HzSim(st, "fa_18c_late", "us_500lb_mk_82_ldgp", "C2_FA18_5000m_Loft20_Mk82",
		5000.0, 290.0, 14500.0, 0.25,
		func(t, tas float64) (float64, float64) {
			pitchDeg := math.Min(20.0, t*10.0) // 2s smooth pullup to +20 deg
			gRad := pitchDeg * math.Pi / 180.0
			nextTas := math.Max(180.0, tas-(gravityMps2*math.Sin(gRad)+1.2)*dt)
			return gRad, nextTas
		})
	c2B := runBombing60HzSim(st, "f_4s", "us_2000lb_mk_84_ldgp", "C2_F4S_5000m_Loft20_Mk84",
		5000.0, 295.0, 15000.0, 0.25,
		func(t, tas float64) (float64, float64) {
			pitchDeg := math.Min(20.0, t*10.0)
			gRad := pitchDeg * math.Pi / 180.0
			nextTas := math.Max(180.0, tas-(gravityMps2*math.Sin(gRad)+1.4)*dt)
			return gRad, nextTas
		})

	// 工况 3：30°~50° 急俯冲加速投弹（重点审计 DiveTooSteep 是否过早抢占倒计时 + 节拍均匀性）
	makeDiveProfile := func(startDeg, targetDiveDeg float64) func(float64, float64) (float64, float64) {
		return func(t, tas float64) (float64, float64) {
			pitchDeg := -math.Min(targetDiveDeg, startDeg+t*18.0)
			gRad := pitchDeg * math.Pi / 180.0
			nextTas := math.Min(355.0, tas+(gravityMps2*math.Sin(-gRad)*0.85)*dt)
			return gRad, nextTas
		}
	}
	c3A := runBombing60HzSim(st, "fa_18c_late", "us_500lb_mk_82_ldgp", "C3_FA18_Dive30_Mk82",
		3600.0, 225.0, 6200.0, 0.25, makeDiveProfile(12.0, 30.0))
	c3B := runBombing60HzSim(st, "fa_18c_late", "us_2000lb_mk_84_ldgp", "C3_FA18_Dive40_Mk84",
		4200.0, 225.0, 4600.0, 0.25, makeDiveProfile(35.0, 40.0))
	c3C := runBombing60HzSim(st, "f_4s", "us_500lb_mk_82_ldgp", "C3_F4S_Dive50_Mk82",
		4500.0, 220.0, 3550.0, 0.25, makeDiveProfile(45.0, 50.0))

	results := []simRunResult{c1A, c1B, c1C, c2A, c2B, c3A, c3B, c3C}
	for _, r := range results {
		t.Logf("%-26s | rel=%v alt=%.0fm tas=%.0fkm/h dive=%.1f° miss=%+.1fm | beats=%v dt=(%.2f,%.2f,%.2f)s | steepFrames=%d pullupFrames=%d",
			r.label, r.released, r.releaseAltM, r.releaseTasKmh, r.releaseDiveDeg, r.missM,
			r.beatSeq, r.dt15to10, r.dt10to05, r.dt05to00, r.steepFrames, r.pullupFrames)
	}

	for _, r := range []simRunResult{c1A, c1B, c1C} {
		if !r.released || math.Abs(r.missM) > 35.0 {
			t.Fatalf("%s level drop failed: released=%v miss=%.1fm", r.label, r.released, r.missM)
		}
		if len(r.beatSeq) != 4 {
			t.Fatalf("%s expected 4 metronome beats, got %v", r.label, r.beatSeq)
		}
	}
	for _, r := range []simRunResult{c2A, c2B} {
		if !r.released || math.Abs(r.missM) > 120.0 {
			t.Fatalf("%s loft toss error too large: released=%v miss=%.1fm", r.label, r.released, r.missM)
		}
	}
	for _, r := range []simRunResult{c3A, c3B, c3C} {
		if !r.released {
			t.Fatalf("%s steep dive failed to release (steepFrames=%d, beats=%v)", r.label, r.steepFrames, r.beatSeq)
		}
		if r.steepFrames > 0 {
			t.Fatalf("%s DiveTooSteep preempted countdown for %d frames in safe high-alt dive window", r.label, r.steepFrames)
		}
		if len(r.beatSeq) != 4 {
			t.Fatalf("%s expected complete 4-beat metronome without skip, got %v", r.label, r.beatSeq)
		}
		if math.Abs(r.missM) > 95.0 {
			t.Fatalf("%s steep dive impact miss too large: %.1fm", r.label, r.missM)
		}
	}

	// 工况 4：贴地拉起与高速满舵过载（F/A-18C Late & F-4S 真实离线规格）
	ft := NewFlightTracker()
	t0 := time.Unix(1700020000, 0)
	flatElev := func(wx, wz float64) (float64, bool) { return 0.0, true }
	mapInfo := map[string]any{"map_min": []any{-16000.0, -16000.0}, "map_max": []any{16000.0, 16000.0}}
	objs := []map[string]any{{"role": "player", "x": 0.5, "y": 0.5}}

	// 4a: 60m AGL 高速平飞 -> 零误报
	telLowLevel := emptyTelemetry()
	telLowLevel["valid"] = true
	telLowLevel["vehicle_type"] = "fa_18c_late"
	telLowLevel["altitude_m"] = 60.0
	telLowLevel["ias_kmh"] = 960.0
	telLowLevel["tas_kmh"] = 965.0
	telLowLevel["mach"] = 0.79
	telLowLevel["climb_mps"] = 0.0
	ft.EnrichTelemetryWithContext(telLowLevel, map[string]any{"radio_altitude": 60.0}, map[string]any{"Ny": 1.0}, SubModeAir, "c4", t0, &FlightTerrainContext{
		QueryElevation: flatElev, MapInfo: mapInfo, Objects: objs, AircraftSpec: fa18,
		Config: FlightConfig{PullupAlertMode: "combat", PullupMarginSec: 1.1, PhysicsMode: "auto", StructuralWarnEnabled: true},
	})
	if telLowLevel["pullup_risk"] != false || telLowLevel["high_g_risk"] != false || telLowLevel["overspeed_risk"] != false {
		t.Fatalf("C4a low-level cruise false alarm: pullup=%v highG=%v vne=%v", telLowLevel["pullup_risk"], telLowLevel["high_g_risk"], telLowLevel["overspeed_risk"])
	}

	// 4b: 45° 滚转大坡度俯冲 -> 绝不漏报且不静音
	telBankDive := emptyTelemetry()
	telBankDive["valid"] = true
	telBankDive["vehicle_type"] = "fa_18c_late"
	telBankDive["altitude_m"] = 220.0
	telBankDive["ias_kmh"] = 900.0
	telBankDive["tas_kmh"] = 920.0
	telBankDive["climb_mps"] = -140.0
	telBankDive["roll_deg"] = 45.0
	ft.EnrichTelemetryWithContext(telBankDive, map[string]any{"radio_altitude": 220.0}, map[string]any{"Ny": 1.5}, SubModeAir, "c4", t0.Add(time.Second), &FlightTerrainContext{
		QueryElevation: flatElev, MapInfo: mapInfo, Objects: objs, AircraftSpec: fa18,
		Config: FlightConfig{PullupAlertMode: "combat", PullupMarginSec: 1.1, PhysicsMode: "auto", StructuralWarnEnabled: true},
	})
	if telBankDive["pullup_risk"] != true || telBankDive["pullup_audio_suppressed"] != false {
		t.Fatalf("C4b 45deg banked dive missed pullup or suppressed audio: risk=%v sup=%v", telBankDive["pullup_risk"], telBankDive["pullup_audio_suppressed"])
	}

	// 4c: F-4S AB/RB 自适应 + 4d: IAS 1050 急拉杆触发 high_g_risk
	telF4HighG := emptyTelemetry()
	telF4HighG["valid"] = true
	telF4HighG["vehicle_type"] = "f_4s"
	telF4HighG["altitude_m"] = 1800.0
	telF4HighG["ias_kmh"] = 1050.0
	telF4HighG["tas_kmh"] = 1120.0
	telF4HighG["mach"] = 0.96
	telF4HighG["climb_mps"] = 12.0
	telF4HighG["roll_deg"] = 50.0
	ft.EnrichTelemetryWithContext(telF4HighG, nil, map[string]any{"Ny": 8.4}, SubModeAir, "c4_f4", t0.Add(2*time.Second), &FlightTerrainContext{
		AircraftSpec: f4s,
		Config:       FlightConfig{PullupAlertMode: "combat", PullupMarginSec: 1.1, PhysicsMode: "rb", StructuralWarnEnabled: true},
	})
	if telF4HighG["high_g_risk"] != true {
		t.Fatalf("C4d expected F-4S high_g_risk=true at 1050 km/h 8.4G banked pull")
	}

	// AB auto-detect on sustained > 1.15 * ref_pullout_g (F-4S ref=5.4 -> >6.21G)
	for i := 0; i < 2; i++ {
		telAB := emptyTelemetry()
		telAB["valid"] = true
		telAB["vehicle_type"] = "f_4s"
		telAB["altitude_m"] = 1800.0
		telAB["ias_kmh"] = 1050.0
		telAB["tas_kmh"] = 1120.0
		telAB["mach"] = 0.96
		telAB["climb_mps"] = 15.0
		ft.EnrichTelemetryWithContext(telAB, nil, map[string]any{"Ny": 11.2}, SubModeAir, "c4_ab", t0.Add(time.Duration(i+3)*time.Second), &FlightTerrainContext{
			AircraftSpec: f4s,
			Config:       FlightConfig{PullupAlertMode: "combat", PullupMarginSec: 1.1, PhysicsMode: "auto", StructuralWarnEnabled: true},
		})
		if i == 1 && telAB["physics_mode_effective"] != "ab" {
			t.Fatalf("C4c expected AB auto-detect on F-4S sustained 11.2G, got %v", telAB["physics_mode_effective"])
		}
	}
	t.Logf("C4 PASS: low-level=%.0fm silent=%v | 45deg-banked-dive pullup=%v | F-4S 1050km/h 8.4G high_g=%v (%s) | AB auto-detect=OK",
		60.0, telLowLevel["pullup_risk"] == false, telBankDive["pullup_risk"], telF4HighG["high_g_risk"], fmt.Sprint(telF4HighG["high_g_hint"]))
}
