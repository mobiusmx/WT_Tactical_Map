package wtclient

import (
	"math"
	"path/filepath"
	"testing"
	"time"

	"wt-tactical-map/internal/offlinedata"
)

func loadTestOfflineStore(t *testing.T) *offlinedata.Store {
	t.Helper()
	return offlinedata.NewStore(filepath.Clean(filepath.Join("..", "..")))
}

func TestSolveBombTrajectoryConventionalVsRetarded(t *testing.T) {
	st := loadTestOfflineStore(t)

	mk82, ok := st.GetBombSpec("us_500lb_mk_82_ldgp")
	if !ok {
		t.Fatalf("missing us_500lb_mk_82_ldgp")
	}
	snakeye, ok := st.GetBombSpec("us_500lb_mk_82_ldgp_snakeye")
	if !ok {
		t.Fatalf("missing us_500lb_mk_82_ldgp_snakeye")
	}
	fab500, ok := st.GetBombSpec("su_fab500")
	if !ok {
		t.Fatalf("missing su_fab500")
	}
	fab500sh, ok := st.GetBombSpec("su_fab500sh")
	if !ok {
		t.Fatalf("missing su_fab500sh")
	}

	// Same altitude (1000m) and same speed (720 km/h = 200 m/s): retarded drop range must be significantly shorter
	resMk82 := SolveBombTrajectory(BombSolveInput{Bomb: mk82, PlaneAltM: 1000, TargetElevM: 0, TasMps: 200, ClimbMps: 0})
	resSnk := SolveBombTrajectory(BombSolveInput{Bomb: snakeye, PlaneAltM: 1000, TargetElevM: 0, TasMps: 200, ClimbMps: 0})
	resFab := SolveBombTrajectory(BombSolveInput{Bomb: fab500, PlaneAltM: 1000, TargetElevM: 0, TasMps: 200, ClimbMps: 0})
	resFabSh := SolveBombTrajectory(BombSolveInput{Bomb: fab500sh, PlaneAltM: 1000, TargetElevM: 0, TasMps: 200, ClimbMps: 0})

	if !resMk82.Valid || !resSnk.Valid || !resFab.Valid || !resFabSh.Valid {
		t.Fatalf("expected all trajectories valid: mk82=%+v snk=%+v fab=%+v fabsh=%+v", resMk82, resSnk, resFab, resFabSh)
	}

	t.Logf("1000m @ 720km/h | Mk82: R_drop=%.1fm TOF=%.2fs V_imp=%.1fm/s | Snakeye: R_drop=%.1fm TOF=%.2fs V_imp=%.1fm/s",
		resMk82.DropRangeM, resMk82.TimeOfFlightS, resMk82.ImpactSpeedMps,
		resSnk.DropRangeM, resSnk.TimeOfFlightS, resSnk.ImpactSpeedMps)
	t.Logf("1000m @ 720km/h | FAB-500: R_drop=%.1fm TOF=%.2fs V_imp=%.1fm/s | FAB-500Sh: R_drop=%.1fm TOF=%.2fs V_imp=%.1fm/s",
		resFab.DropRangeM, resFab.TimeOfFlightS, resFab.ImpactSpeedMps,
		resFabSh.DropRangeM, resFabSh.TimeOfFlightS, resFabSh.ImpactSpeedMps)

	if resSnk.DropRangeM >= resMk82.DropRangeM*0.45 {
		t.Fatalf("expected Snakeye drop range (%.1fm) < 45%% of Mk82 (%.1fm)", resSnk.DropRangeM, resMk82.DropRangeM)
	}
	if resFabSh.DropRangeM >= resFab.DropRangeM*0.45 {
		t.Fatalf("expected FAB-500Sh drop range (%.1fm) < 45%% of FAB-500 (%.1fm)", resFabSh.DropRangeM, resFab.DropRangeM)
	}
	if resSnk.TimeOfFlightS <= resMk82.TimeOfFlightS {
		t.Fatalf("expected Snakeye TOF (%.2fs) > Mk82 TOF (%.2fs)", resSnk.TimeOfFlightS, resMk82.TimeOfFlightS)
	}
}

func TestSolveBombTrajectoryMonotonicity(t *testing.T) {
	st := loadTestOfflineStore(t)
	mk82, ok := st.GetBombSpec("us_500lb_mk_82_ldgp")
	if !ok {
		t.Fatalf("missing us_500lb_mk_82_ldgp")
	}

	// Altitude monotonicity at fixed 180 m/s
	r300 := SolveBombTrajectory(BombSolveInput{Bomb: mk82, PlaneAltM: 300, TargetElevM: 0, TasMps: 180})
	r1000 := SolveBombTrajectory(BombSolveInput{Bomb: mk82, PlaneAltM: 1000, TargetElevM: 0, TasMps: 180})
	r3000 := SolveBombTrajectory(BombSolveInput{Bomb: mk82, PlaneAltM: 3000, TargetElevM: 0, TasMps: 180})
	if !(r300.Valid && r1000.Valid && r3000.Valid) {
		t.Fatalf("expected valid trajectories across altitudes")
	}
	if !(r300.DropRangeM < r1000.DropRangeM && r1000.DropRangeM < r3000.DropRangeM) {
		t.Fatalf("expected DropRangeM monotonic in altitude: 300=%.1f 1000=%.1f 3000=%.1f",
			r300.DropRangeM, r1000.DropRangeM, r3000.DropRangeM)
	}
	if !(r300.TimeOfFlightS < r1000.TimeOfFlightS && r1000.TimeOfFlightS < r3000.TimeOfFlightS) {
		t.Fatalf("expected TimeOfFlightS monotonic in altitude: 300=%.2f 1000=%.2f 3000=%.2f",
			r300.TimeOfFlightS, r1000.TimeOfFlightS, r3000.TimeOfFlightS)
	}

	// Speed monotonicity at fixed 1200m
	vSlow := SolveBombTrajectory(BombSolveInput{Bomb: mk82, PlaneAltM: 1200, TargetElevM: 0, TasMps: 110})
	vMid := SolveBombTrajectory(BombSolveInput{Bomb: mk82, PlaneAltM: 1200, TargetElevM: 0, TasMps: 180})
	vFast := SolveBombTrajectory(BombSolveInput{Bomb: mk82, PlaneAltM: 1200, TargetElevM: 0, TasMps: 260})
	if !(vSlow.DropRangeM < vMid.DropRangeM && vMid.DropRangeM < vFast.DropRangeM) {
		t.Fatalf("expected DropRangeM monotonic in speed: 110=%.1f 180=%.1f 260=%.1f",
			vSlow.DropRangeM, vMid.DropRangeM, vFast.DropRangeM)
	}
}

func TestComputeBombingGuidanceTargetsAndElevationFallback(t *testing.T) {
	st := loadTestOfflineStore(t)
	mapInfo := map[string]any{
		"map_min": []any{-65536.0, -65536.0},
		"map_max": []any{65536.0, 65536.0},
	}
	tel := map[string]any{
		"valid":        true,
		"vehicle_type": "a_20g",
		"altitude_m":   5500.0,
		"tas_kmh":      480.0,
		"climb_mps":    0.0,
		"heading_deg":  0.0, // North
	}
	objects := []map[string]any{
		{"role": "player", "x": 0.5, "y": 0.5},
		{"role": "other", "type": "bombing_point", "color": "#FF2020", "x": 0.5, "y": 0.42},
	}

	// 1. Without active terrain -> graceful fallback to 0m ("estimated") + auto_base captured ahead
	gNoTerrain := ComputeBombingGuidance(BombingEvalInput{
		OfflineStore: st,
		Config:       BombingConfig{Enabled: true, SelectedBombID: "us_500lb_mk_82_ldgp"},
		Telemetry:    tel,
		MapInfo:      mapInfo,
		Objects:      objects,
	})
	if gNoTerrain == nil || !gNoTerrain.Valid {
		t.Fatalf("expected valid bombing guidance without terrain, got %+v", gNoTerrain)
	}
	if gNoTerrain.ElevSource != "estimated" || gNoTerrain.TargetElevM != 0 {
		t.Fatalf("expected estimated 0m elev fallback, got src=%s elev=%.1f", gNoTerrain.ElevSource, gNoTerrain.TargetElevM)
	}
	if gNoTerrain.TargetSource != "auto_base" || gNoTerrain.HeadingErrorDeg == nil || math.Abs(*gNoTerrain.HeadingErrorDeg) > 1.0 {
		t.Fatalf("expected auto_base ahead (~0 deg), got %+v", gNoTerrain)
	}

	// 2. With loaded air_afghan terrain + manual target -> manual overrides auto_base and uses terrain_3c
	if !st.EnsureTerrainLoaded("air_afghan") {
		t.Fatalf("failed to load air_afghan")
	}
	defer st.UnloadTerrain()
	mx, my := 0.52, 0.46
	gManual := ComputeBombingGuidance(BombingEvalInput{
		OfflineStore: st,
		Config: BombingConfig{
			Enabled:        true,
			SelectedBombID: "us_500lb_mk_82_ldgp",
			ManualTargetX:  &mx,
			ManualTargetY:  &my,
		},
		Telemetry: tel,
		MapInfo:   mapInfo,
		Objects:   objects,
	})
	if gManual == nil || !gManual.Valid {
		t.Fatalf("expected valid manual bombing guidance, got %+v", gManual)
	}
	if gManual.TargetSource != "manual" || gManual.ElevSource != "terrain_3c" || gManual.TargetElevM < 1400 {
		t.Fatalf("expected manual target with air_afghan terrain_3c (>1400m), got %+v", gManual)
	}
	if gManual.DropRangeM >= gNoTerrain.DropRangeM {
		t.Fatalf("expected shorter drop range against high mountain target (%.1fm) vs 0m sea level (%.1fm)",
			gManual.DropRangeM, gNoTerrain.DropRangeM)
	}
}

func TestConstantAngleDiveVsLevelAndReleaseDelay(t *testing.T) {
	st := loadTestOfflineStore(t)
	mk82, ok := st.GetBombSpec("us_500lb_mk_82_ldgp")
	if !ok {
		t.Fatalf("missing us_500lb_mk_82_ldgp")
	}

	// 1. In a dive (vy = -60 m/s, TAS = 220 m/s, Alt = 2500m, Target dist = 5000m > DropRangeM),
	// constant-angle release range at future H(tau*) MUST be shorter than initial-alt DropRangeM.
	ca := SolveConstantAngleRelease(mk82, 2500, 0, 220, -60, 5000, 211.6, 0.0)
	lvl := SolveBombTrajectory(BombSolveInput{Bomb: mk82, PlaneAltM: 2500, TargetElevM: 0, TasMps: 220, ClimbMps: -60})
	if !ca.Valid || !lvl.Valid {
		t.Fatalf("expected valid dive and level solutions: ca=%+v lvl=%+v", ca, lvl)
	}
	if ca.ReleaseRangeM >= lvl.DropRangeM {
		t.Fatalf("expected constant-angle dive ReleaseRangeM (%.1fm) < current-altitude DropRangeM (%.1fm)", ca.ReleaseRangeM, lvl.DropRangeM)
	}

	// 2. Release delay shifts TauStarS earlier by delaySec and ReleaseRangeM forward by closingMps*delaySec
	caDelay := SolveConstantAngleRelease(mk82, 2500, 0, 220, -60, 5000, 211.6, 0.30)
	if !caDelay.Valid {
		t.Fatalf("expected valid delayed solution")
	}
	if math.Abs((ca.TauStarS-caDelay.TauStarS)-0.30) > 0.05 {
		t.Fatalf("expected TauStarS shifted by ~0.30s, got noDelay=%.2f delay=%.2f", ca.TauStarS, caDelay.TauStarS)
	}

	// 3. Extremely steep dive far from target -> DiveTooSteep=true
	steep := SolveConstantAngleRelease(mk82, 800, 0, 220, -160, 6000, 150, 0.25)
	if !steep.DiveTooSteep || steep.Valid {
		t.Fatalf("expected DiveTooSteep=true for suicidal dive far from target, got %+v", steep)
	}
}

func TestHighAltLateralMetricZonesAndFloatHeading(t *testing.T) {
	st := loadTestOfflineStore(t)
	mapInfo := map[string]any{
		"map_min": []any{-65536.0, -65536.0},
		"map_max": []any{65536.0, 65536.0},
	}
	// Target due North at 6553.6m (dy = -0.05 * 131072 = -6553.6m)
	objects := []map[string]any{
		{"role": "player", "x": 0.5, "y": 0.5},
		{"role": "other", "type": "bombing_point", "color": "#FF2020", "x": 0.5, "y": 0.45},
	}

	// High altitude (6000m) + 0.25 deg floating-point heading error -> ~28.6m lateral error (GREEN <= 45m)
	telGreen := map[string]any{
		"valid":        true,
		"vehicle_type": "f_16c",
		"altitude_m":   6000.0,
		"tas_kmh":      900.0,
		"climb_mps":    0.0,
		"heading_deg":  0.25,
	}
	gGreen := ComputeBombingGuidance(BombingEvalInput{
		OfflineStore: st,
		Config:       BombingConfig{Enabled: true, SelectedBombID: "us_500lb_mk_82_ldgp", ReleaseDelaySec: 0.25},
		Telemetry:    telGreen,
		MapInfo:      mapInfo,
		Objects:      objects,
	})
	if gGreen == nil || !gGreen.Valid || gGreen.LateralZone != "green" || gGreen.LateralErrM == nil || *gGreen.LateralErrM > 45.0 {
		t.Fatalf("expected green lateral zone <=45m for 0.25deg at 6.5km, got %+v", gGreen)
	}
	if gGreen.AutoZoomScaleDeg > 2.0 {
		t.Fatalf("expected tight high-altitude auto-zoom scale <=2.0deg, got %.1f", gGreen.AutoZoomScaleDeg)
	}

	// 1.5 deg error at 6.55km -> ~171m lateral error (RED > 100m), must block InReleaseWindow even at exact release distance
	telRed := map[string]any{
		"valid":        true,
		"vehicle_type": "f_16c",
		"altitude_m":   6000.0,
		"tas_kmh":      900.0,
		"climb_mps":    0.0,
		"heading_deg":  1.5,
	}
	// Place target at exact DropRangeM ahead
	relY := 0.5 - gGreen.DropRangeM/131072.0
	objsAtRelease := []map[string]any{
		{"role": "player", "x": 0.5, "y": 0.5},
		{"role": "other", "type": "bombing_point", "color": "#FF2020", "x": 0.5, "y": relY},
	}
	gRed := ComputeBombingGuidance(BombingEvalInput{
		OfflineStore: st,
		Config:       BombingConfig{Enabled: true, SelectedBombID: "us_500lb_mk_82_ldgp", ReleaseDelaySec: 0.0},
		Telemetry:    telRed,
		MapInfo:      mapInfo,
		Objects:      objsAtRelease,
	})
	if gRed == nil || gRed.LateralZone != "red" || gRed.InReleaseWindow || gRed.ReleaseBlockedReason != "lateral_off" {
		t.Fatalf("expected red lateral zone to block InReleaseWindow, got zone=%s inWin=%v blocked=%s",
			gRed.LateralZone, gRed.InReleaseWindow, gRed.ReleaseBlockedReason)
	}
}

func TestBombingTargetPriorityAndBaseHysteresis(t *testing.T) {
	st := loadTestOfflineStore(t)
	mapInfo := map[string]any{
		"map_min": []any{-32768.0, -32768.0},
		"map_max": []any{32768.0, 32768.0},
	}
	tel := map[string]any{
		"valid":        true,
		"vehicle_type": "su_25",
		"altitude_m":   1500.0,
		"tas_kmh":      720.0,
		"climb_mps":    0.0,
		"heading_deg":  0.0,
	}

	// Base is closer (0.45), in-game bomb_target marker is further (0.35)
	objects := []map[string]any{
		{"role": "player", "x": 0.5, "y": 0.5},
		{"role": "other", "type": "bombing_point", "color": "#FF2020", "x": 0.5, "y": 0.45},
		{"role": "ping", "ping_kind": "bomb_target", "color": "#FF2020", "x": 0.5, "y": 0.35},
	}

	// 1. FollowInGameMarker=true -> ingame_marker MUST override closer auto_base
	gMarker := ComputeBombingGuidance(BombingEvalInput{
		OfflineStore: st,
		Config:       BombingConfig{Enabled: true, FollowInGameMarker: true},
		Telemetry:    tel,
		MapInfo:      mapInfo,
		Objects:      objects,
	})
	if gMarker.TargetSource != "ingame_marker" || gMarker.TargetY == nil || math.Abs(*gMarker.TargetY-0.35) > 1e-4 {
		t.Fatalf("expected ingame_marker to override auto_base, got %+v", gMarker)
	}

	// 2. FollowInGameMarker=false -> falls back to auto_base
	gBase := ComputeBombingGuidance(BombingEvalInput{
		OfflineStore: st,
		Config:       BombingConfig{Enabled: true, FollowInGameMarker: false},
		Telemetry:    tel,
		MapInfo:      mapInfo,
		Objects:      objects,
	})
	if gBase.TargetSource != "auto_base" {
		t.Fatalf("expected auto_base when FollowInGameMarker=false, got %s", gBase.TargetSource)
	}

	// 3. Manual target overrides ingame_marker
	mx, my := 0.51, 0.40
	gManual := ComputeBombingGuidance(BombingEvalInput{
		OfflineStore: st,
		Config:       BombingConfig{Enabled: true, FollowInGameMarker: true, ManualTargetX: &mx, ManualTargetY: &my},
		Telemetry:    tel,
		MapInfo:      mapInfo,
		Objects:      objects,
	})
	if gManual.TargetSource != "manual" {
		t.Fatalf("expected manual to override ingame_marker, got %s", gManual.TargetSource)
	}

	// 4. Base hysteresis: lock base1 within 10s & <8 deg, then keep base1 even if base2 is slightly closer at 10 deg off
	bt := NewBombingTracker()
	t0 := time.Unix(1700000800, 0)
	base1Objs := []map[string]any{
		{"role": "player", "x": 0.5, "y": 0.5},
		{"role": "other", "type": "bombing_point", "color": "#FF2020", "x": 0.5, "y": 0.44}, // ~3932m ahead, T_rel < 6s
	}
	gLock := bt.Evaluate(BombingEvalInput{
		OfflineStore: st,
		Config:       BombingConfig{Enabled: true, SelectedBombID: "us_500lb_mk_82_ldgp"},
		Telemetry:    tel,
		MapInfo:      mapInfo,
		Objects:      base1Objs,
	}, t0)
	if !bt.baseLockEngaged || gLock.TargetSource != "auto_base" {
		t.Fatalf("expected baseLockEngaged=true within 12s, got engaged=%v tRel=%v", bt.baseLockEngaged, gLock.TimeToReleaseS)
	}
	// Now base2 appears closer, and heading drifts 10 deg (<=15 deg) -> must stay locked on base1 (y=0.44)
	tel10 := map[string]any{
		"valid":        true,
		"vehicle_type": "su_25",
		"altitude_m":   1500.0,
		"tas_kmh":      720.0,
		"climb_mps":    0.0,
		"heading_deg":  10.0,
	}
	twoBases := []map[string]any{
		{"role": "player", "x": 0.5, "y": 0.5},
		{"role": "other", "type": "bombing_point", "color": "#FF2020", "x": 0.5, "y": 0.44},
		{"role": "other", "type": "bombing_point", "color": "#FF2020", "x": 0.506, "y": 0.46},
	}
	gKeep := bt.Evaluate(BombingEvalInput{
		OfflineStore: st,
		Config:       BombingConfig{Enabled: true, SelectedBombID: "us_500lb_mk_82_ldgp"},
		Telemetry:    tel10,
		MapInfo:      mapInfo,
		Objects:      twoBases,
	}, t0.Add(200*time.Millisecond))
	if gKeep.TargetY == nil || math.Abs(*gKeep.TargetY-0.44) > 1e-4 {
		t.Fatalf("expected hysteresis to stay locked on base1 (0.44), got y=%v", gKeep.TargetY)
	}
}

func Test3D4BombingBallisticsSweepOverspeedAndMultiSalvo(t *testing.T) {
	st := loadTestOfflineStore(t)
	mk82, ok := st.GetBombSpec("us_500lb_mk_82_ldgp")
	if !ok {
		t.Fatalf("missing us_500lb_mk_82_ldgp")
	}

	// 1. High-altitude +20 deg loft toss: calibrated free-fall Cd*A must NOT under-predict range by ~1km
	// At 5000m, TAS=280m/s, +20 deg climb (Vy ~ 95.8 m/s), vacuum range ~11355m; calibrated Mk82 range should be > 10200m
	loftRes := SolveBombTrajectory(BombSolveInput{
		Bomb:        mk82,
		PlaneAltM:   5000,
		TargetElevM: 0,
		TasMps:      280,
		ClimbMps:    280 * math.Sin(20.0*math.Pi/180.0),
	})
	if !loftRes.Valid || loftRes.DropRangeM < 10200.0 {
		t.Fatalf("expected calibrated high-alt +20deg loft range > 10200m (without pylon drag_cx bug), got %+v", loftRes)
	}

	mapInfo := map[string]any{
		"map_min": []any{-32768.0, -32768.0},
		"map_max": []any{32768.0, 32768.0},
	}
	t0 := time.Unix(1700001000, 0)

	// 2. Dynamic adaptive Vy filter: sudden pitch-up from 0 -> +80 m/s in 100ms must track rapidly without severe lag
	bt := NewBombingTracker()
	objsFar := []map[string]any{
		{"role": "player", "x": 0.5, "y": 0.8},
		{"role": "other", "type": "bombing_point", "color": "#FF2020", "x": 0.5, "y": 0.2}, // ~39.3km ahead
	}
	telLevel := map[string]any{"valid": true, "vehicle_type": "fa_18c_late", "altitude_m": 4000.0, "tas_kmh": 1150.0, "ias_kmh": 1150.0, "mach": 1.05, "climb_mps": 0.0, "heading_deg": 0.0}
	bt.Evaluate(BombingEvalInput{OfflineStore: st, Config: BombingConfig{Enabled: true, SelectedBombID: "us_500lb_mk_82_ldgp"}, Telemetry: telLevel, MapInfo: mapInfo, Objects: objsFar}, t0)

	telPull := map[string]any{"valid": true, "vehicle_type": "fa_18c_late", "altitude_m": 4020.0, "tas_kmh": 1150.0, "ias_kmh": 1150.0, "mach": 1.05, "climb_mps": 80.0, "heading_deg": 0.0}
	gLoft := bt.Evaluate(BombingEvalInput{OfflineStore: st, Config: BombingConfig{Enabled: true, SelectedBombID: "us_500lb_mk_82_ldgp"}, Telemetry: telPull, MapInfo: mapInfo, Objects: objsFar}, t0.Add(100*time.Millisecond))
	if gLoft.DiveAngleDeg < 10.0 {
		t.Fatalf("expected adaptive Vy filter to track sudden loft without heavy lag, got DiveAngleDeg=%.1f", gLoft.DiveAngleDeg)
	}
	// Far-range supersonic cruise MUST silence BombOverspeed
	if gLoft.BombOverspeed {
		t.Fatalf("expected BombOverspeed=false during far-range cruise (dist=%.0fm)", *gLoft.DistToTargetM)
	}

	// 3. Far-range descent (6km away, -80 m/s) MUST NOT falsely report DiveTooSteep
	objs6km := []map[string]any{
		{"role": "player", "x": 0.5, "y": 0.5},
		{"role": "other", "type": "bombing_point", "color": "#FF2020", "x": 0.5, "y": 0.40}, // ~6553m ahead
	}
	telFarDescend := map[string]any{"valid": true, "vehicle_type": "fa_18c_late", "altitude_m": 1200.0, "tas_kmh": 900.0, "ias_kmh": 860.0, "mach": 0.78, "climb_mps": -80.0, "heading_deg": 0.0}
	gFarDesc := ComputeBombingGuidance(BombingEvalInput{OfflineStore: st, Config: BombingConfig{Enabled: true, SelectedBombID: "us_500lb_mk_82_ldgp"}, Telemetry: telFarDescend, MapInfo: mapInfo, Objects: objs6km})
	if gFarDesc.DiveTooSteep {
		t.Fatalf("expected far-range descent (>15s / >2*R_drop) NOT to trigger DiveTooSteep")
	}

	// 4. Final approach window (<12s, aligned <15deg, Mach >= 0.98) -> triggers BombOverspeed
	objsNear := []map[string]any{
		{"role": "player", "x": 0.5, "y": 0.5},
		{"role": "other", "type": "bombing_point", "color": "#FF2020", "x": 0.5, "y": 0.41}, // ~5898m ahead
	}
	telOverFinal := map[string]any{"valid": true, "vehicle_type": "fa_18c_late", "altitude_m": 1500.0, "tas_kmh": 1280.0, "ias_kmh": 1180.0, "mach": 1.05, "climb_mps": 0.0, "heading_deg": 0.0}
	gOver := ComputeBombingGuidance(BombingEvalInput{OfflineStore: st, Config: BombingConfig{Enabled: true, SelectedBombID: "us_500lb_mk_82_ldgp"}, Telemetry: telOverFinal, MapInfo: mapInfo, Objects: objsNear})
	if !gOver.BombOverspeed || gOver.BombOverspeedHint == "" {
		t.Fatalf("expected BombOverspeed=true inside final 12s aligned window at Mach 1.05, got %+v", gOver)
	}

	// 5. CCRP real-time sweep mode + AoS/turn-rate lead + multi-salvo bomb drop countdown
	bt2 := NewBombingTracker()
	objsSweep := []map[string]any{
		{"role": "player", "x": 0.5, "y": 0.5},
		{"role": "other", "type": "bombing_point", "color": "#FF2020", "x": 0.5, "y": 0.438}, // ~4063m ahead (tRel ~ +0.7s)
	}
	telSweep := map[string]any{"valid": true, "vehicle_type": "fa_18c_late", "altitude_m": 1200.0, "tas_kmh": 900.0, "ias_kmh": 850.0, "mach": 0.76, "climb_mps": 0.0, "heading_deg": 0.0, "aos_deg": 2.0, "roll_deg": 15.0}
	gSweep := bt2.Evaluate(BombingEvalInput{OfflineStore: st, Config: BombingConfig{Enabled: true, SelectedBombID: "us_500lb_mk_82_ldgp", ReleaseDelaySec: 0.2}, Telemetry: telSweep, MapInfo: mapInfo, Objects: objsSweep}, t0)
	if !gSweep.SweepMode || gSweep.SystemLatencyMs != 65 {
		t.Fatalf("expected SweepMode=true with 65ms latency compensation near target, got sweep=%v lat=%d", gSweep.SweepMode, gSweep.SystemLatencyMs)
	}
	if gSweep.RollLevelCue == "" {
		t.Fatalf("expected RollLevelCue when roll=15 deg in final 2s, got empty")
	}

	// Record 2 salvos with 1.5s fuze delay and verify parallel countdown
	bt2.RecordDrop(BombingEvalInput{OfflineStore: st, Config: BombingConfig{Enabled: true, SelectedBombID: "us_500lb_mk_82_ldgp", FuzeDelaySec: 1.5}, Telemetry: telSweep, MapInfo: mapInfo, Objects: objsSweep}, "Space", t0)
	bt2.RecordDrop(BombingEvalInput{OfflineStore: st, Config: BombingConfig{Enabled: true, SelectedBombID: "us_500lb_mk_82_ldgp", FuzeDelaySec: 1.5}, Telemetry: telSweep, MapInfo: mapInfo, Objects: objsSweep}, "Space", t0.Add(500*time.Millisecond))
	drops := bt2.ActiveDropsSnapshot(t0.Add(2 * time.Second))
	if len(drops) != 2 {
		t.Fatalf("expected 2 parallel active bomb drops, got %d", len(drops))
	}
	if drops[0].FuzeDelayS != 1.5 || drops[0].RemainDetonateS <= drops[0].RemainImpactS {
		t.Fatalf("expected fuze delay 1.5s added to detonate countdown, got %+v", drops[0])
	}
}
