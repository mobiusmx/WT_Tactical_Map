package wtclient

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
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

func Test3D41BombingHeadingStabilityAndTwoStageFusion(t *testing.T) {
	st := loadTestOfflineStore(t)
	mapInfo := map[string]any{
		"map_min": []any{-32768.0, -32768.0},
		"map_max": []any{32768.0, 32768.0},
	}
	t0 := time.Unix(1700030000, 0)

	// 1. 15km far-range stability under map_obj position/dx-dy jitter + ±1.8° AoS noise
	bt := NewBombingTracker()
	minErr, maxErr := 999.0, -999.0
	for i := 0; i < 120; i++ {
		now := t0.Add(time.Duration(i) * 67 * time.Millisecond) // ~15Hz
		jitterX := 0.5 + 0.00025*math.Sin(float64(i)*1.9)
		jitterY := 0.72929 - float64(i)*0.00025
		dxNoise := 0.08 * math.Sin(float64(i)*2.7)
		aosNoise := 1.8 * math.Sin(float64(i)*2.3)
		objs := []map[string]any{
			{"role": "player", "x": jitterX, "y": jitterY, "dx": dxNoise, "dy": -1.0},
			{"role": "other", "type": "bombing_point", "color": "#FF2020", "x": 0.5, "y": 0.5}, // ~15km North
		}
		tel := map[string]any{
			"valid":        true,
			"vehicle_type": "fa_18c_late",
			"altitude_m":   3500.0,
			"tas_kmh":      900.0,
			"ias_kmh":      760.0,
			"climb_mps":    0.0,
			"heading_deg":  0.0, // Pure compass dead-on North
			"roll_deg":     0.0,
			"aos_deg":      aosNoise,
		}
		g := bt.Evaluate(BombingEvalInput{
			OfflineStore: st,
			Config:       BombingConfig{Enabled: true, SelectedBombID: "us_500lb_mk_82_ldgp", ReleaseDelaySec: 0.25},
			Telemetry:    tel,
			MapInfo:      mapInfo,
			Objects:      objs,
		}, now)
		if g == nil || g.HeadingErrorDeg == nil {
			t.Fatalf("frame %d: expected valid heading_error_deg", i)
		}
		e := *g.HeadingErrorDeg
		if e < minErr {
			minErr = e
		}
		if e > maxErr {
			maxErr = e
		}
		if i > 15 && g.LateralZone != "green" {
			t.Fatalf("frame %d: expected far-range aligned LateralZone=green, got %s (err=%.2f)", i, g.LateralZone, e)
		}
	}
	if p2p := maxErr - minErr; p2p >= 0.25 {
		t.Fatalf("expected 15km far-range CDI peak-to-peak jitter < 0.25°, got %.3f° (min=%.2f, max=%.2f)", p2p, minErr, maxErr)
	}

	// 2. T_release > 6s: nose aimed at target -> 0.0° error even with 25° bank & 3.0° AoS
	bt2 := NewBombingTracker()
	objsFar := []map[string]any{
		{"role": "player", "x": 0.5, "y": 0.72},
		{"role": "other", "type": "bombing_point", "color": "#FF2020", "x": 0.5, "y": 0.5}, // ~14.4km ahead, T_rel > 25s
	}
	telBankFar := map[string]any{
		"valid":        true,
		"vehicle_type": "fa_18c_late",
		"altitude_m":   3500.0,
		"tas_kmh":      900.0,
		"climb_mps":    0.0,
		"heading_deg":  0.0,
		"roll_deg":     25.0,
		"aos_deg":      3.0,
	}
	gFar := bt2.Evaluate(BombingEvalInput{
		OfflineStore: st,
		Config:       BombingConfig{Enabled: true, SelectedBombID: "us_500lb_mk_82_ldgp", ReleaseDelaySec: 0.25},
		Telemetry:    telBankFar,
		MapInfo:      mapInfo,
		Objects:      objsFar,
	}, t0)
	if gFar.TimeToReleaseS == nil || *gFar.TimeToReleaseS <= 6.0 {
		t.Fatalf("expected T_release > 6s, got %v", gFar.TimeToReleaseS)
	}
	if gFar.HeadingErrorDeg == nil || *gFar.HeadingErrorDeg != 0.0 {
		t.Fatalf("expected 0.0° error when nose aligned at T_release > 6s, got %v", gFar.HeadingErrorDeg)
	}

	// 3. Final window (T_release <= 2s): blends AoS + clamped ±2.0° turn lead & keeps lateral_err_m geometrically consistent
	bt3 := NewBombingTracker()
	objsFinal := []map[string]any{
		{"role": "player", "x": 0.5, "y": 0.562},
		{"role": "other", "type": "bombing_point", "color": "#FF2020", "x": 0.5, "y": 0.5}, // ~4063m ahead (T_rel ~ 0.8s)
	}
	var gFinal *BombingGuidance
	for i := 0; i < 15; i++ {
		telFinal := map[string]any{
			"valid":        true,
			"vehicle_type": "fa_18c_late",
			"altitude_m":   1200.0,
			"tas_kmh":      900.0,
			"climb_mps":    0.0,
			"heading_deg":  0.0,
			"roll_deg":     45.0, // high bank turn rate (~2.2 deg/s)
			"aos_deg":      2.0,
		}
		gFinal = bt3.Evaluate(BombingEvalInput{
			OfflineStore: st,
			Config:       BombingConfig{Enabled: true, SelectedBombID: "us_500lb_mk_82_ldgp", ReleaseDelaySec: 0.20},
			Telemetry:    telFinal,
			MapInfo:      mapInfo,
			Objects:      objsFinal,
		}, t0.Add(time.Duration(i)*67*time.Millisecond))
	}
	if gFinal.TimeToReleaseS == nil || *gFinal.TimeToReleaseS > 2.0 {
		t.Fatalf("expected T_release <= 2.0s for final fusion test, got %v", gFinal.TimeToReleaseS)
	}
	if gFinal.PredictedTrackDeg == nil || math.Abs(signedAngleDiffDeg(*gFinal.PredictedTrackDeg, 0.0)) > 6.0 {
		t.Fatalf("expected bounded fused track correction, got %v", gFinal.PredictedTrackDeg)
	}
	if gFinal.HeadingErrorDeg == nil || gFinal.LateralErrM == nil || gFinal.DistToTargetM == nil {
		t.Fatalf("missing lateral metrics in final window")
	}
	expectedLat := *gFinal.DistToTargetM * math.Sin(math.Abs(*gFinal.HeadingErrorDeg)*math.Pi/180.0)
	if math.Abs(*gFinal.LateralErrM-expectedLat) > 6.0 {
		t.Fatalf("expected lateral_err_m (%.1f) consistent with heading_error_deg (%.1f -> %.1f)",
			*gFinal.LateralErrM, *gFinal.HeadingErrorDeg, expectedLat)
	}

	// 4. One-Euro Filter fast turn responsiveness (0° -> +12° step tracks >= 85% within 0.4s) and zero deadband recovery
	bt4 := NewBombingTracker()
	objsTurn := []map[string]any{
		{"role": "player", "x": 0.5, "y": 0.72},
		{"role": "other", "type": "bombing_point", "color": "#FF2020", "x": 0.5, "y": 0.5},
	}
	// Prime at 0°
	for i := 0; i < 5; i++ {
		bt4.Evaluate(BombingEvalInput{
			OfflineStore: st,
			Config:       BombingConfig{Enabled: true, SelectedBombID: "us_500lb_mk_82_ldgp"},
			Telemetry:    map[string]any{"valid": true, "vehicle_type": "fa_18c_late", "altitude_m": 3500.0, "tas_kmh": 900.0, "heading_deg": 0.0},
			MapInfo:      mapInfo,
			Objects:      objsTurn,
		}, t0.Add(time.Duration(i)*67*time.Millisecond))
	}
	// Rapid yaw to 348° (bearing 0° - 348° = +12°) over 0.40s (6 frames @ 15Hz)
	var gTurn *BombingGuidance
	for i := 5; i < 11; i++ {
		gTurn = bt4.Evaluate(BombingEvalInput{
			OfflineStore: st,
			Config:       BombingConfig{Enabled: true, SelectedBombID: "us_500lb_mk_82_ldgp"},
			Telemetry:    map[string]any{"valid": true, "vehicle_type": "fa_18c_late", "altitude_m": 3500.0, "tas_kmh": 900.0, "heading_deg": 348.0},
			MapInfo:      mapInfo,
			Objects:      objsTurn,
		}, t0.Add(time.Duration(i)*67*time.Millisecond))
	}
	if gTurn.HeadingErrorDeg == nil || *gTurn.HeadingErrorDeg < 10.2 {
		t.Fatalf("expected 1€ filter to track +12° turn >= 85%% (10.2°) within 0.4s, got %v", gTurn.HeadingErrorDeg)
	}
	// Level back to 0.1° (inside ±0.15° deadband) -> settles to 0.0°
	var gSettle *BombingGuidance
	for i := 11; i < 35; i++ {
		gSettle = bt4.Evaluate(BombingEvalInput{
			OfflineStore: st,
			Config:       BombingConfig{Enabled: true, SelectedBombID: "us_500lb_mk_82_ldgp"},
			Telemetry:    map[string]any{"valid": true, "vehicle_type": "fa_18c_late", "altitude_m": 3500.0, "tas_kmh": 900.0, "heading_deg": 359.9},
			MapInfo:      mapInfo,
			Objects:      objsTurn,
		}, t0.Add(time.Duration(i)*67*time.Millisecond))
	}
	if gSettle.HeadingErrorDeg == nil || *gSettle.HeadingErrorDeg != 0.0 {
		t.Fatalf("expected ±0.15° deadband to settle to 0.0°, got %v", gSettle.HeadingErrorDeg)
	}
}

func TestBombingMixedMapScaleConsistencyAndMatchReset(t *testing.T) {
	st := loadTestOfflineStore(t)

	// 1. 8111 classifyObject must NOT misclassify Oahu mission/port hostile markers as bomb_target,
	// and findInGameBombingMarker must ignore normal squad/team pings.
	rawMissionMarker := map[string]any{
		"type": "mission_target", "icon": "port_marker", "color": "#FF2020", "blink": 0, "x": 0.48, "y": 0.52,
	}
	classifiedMission := classifyObject(rawMissionMarker)
	if classifiedMission["role"] == "ping" && classifiedMission["ping_kind"] == "bomb_target" {
		t.Fatalf("expected mission_target not to be classified as ping/bomb_target, got %+v", classifiedMission)
	}

	rawSquadPing := map[string]any{
		"type": "attention", "icon": "squad", "color": "#FFFF00", "blink": 1, "x": 0.42, "y": 0.42,
	}
	classifiedPing := classifyObject(rawSquadPing)
	if _, _, _, ok := findInGameBombingMarker([]map[string]any{classifiedPing}); ok {
		t.Fatalf("expected normal squad ping NOT to be locked as bombing target")
	}

	rawTrueDesignator := map[string]any{
		"type": "target_point", "icon": "target_point", "color": "#FF2020", "blink": 0, "x": 0.50, "y": 0.44,
	}
	classifiedTrue := classifyObject(rawTrueDesignator)
	if tx, ty, name, ok := findInGameBombingMarker([]map[string]any{classifiedTrue}); !ok || name != "轰炸目标·游戏标点" || math.Abs(tx-0.50) > 1e-6 || math.Abs(ty-0.44) > 1e-6 {
		t.Fatalf("expected explicit target_point to lock as 轰炸目标·游戏标点, got ok=%v name=%s (%v,%v)", ok, name, tx, ty)
	}

	// 2. Oahu full-map [-65536, 65536] vs local ground-zone [-4000, 4000] zoom consistency
	// World coordinates: Target at (0, 3500), Player at (0, -3500) -> 7000m due North (0 deg)
	airMap := map[string]any{"map_min": []any{-65536.0, -65536.0}, "map_max": []any{65536.0, 65536.0}}
	gndMap := map[string]any{"map_min": []any{-4000.0, -4000.0}, "map_max": []any{4000.0, 4000.0}}

	pAirX, pAirY, _ := offlinedata.WorldToNormalized(0, -3500, airMap)
	tAirX, tAirY, _ := offlinedata.WorldToNormalized(0, 3500, airMap)
	pGndX, pGndY, _ := offlinedata.WorldToNormalized(0, -3500, gndMap)
	tGndX, tGndY, _ := offlinedata.WorldToNormalized(0, 3500, gndMap)

	tel := map[string]any{
		"valid":        true,
		"vehicle_type": "fa_18c_late",
		"altitude_m":   1500.0,
		"tas_kmh":      850.0,
		"climb_mps":    0.0,
		"heading_deg":  0.0,
	}

	bt := NewBombingTracker()
	t0 := time.Unix(1700050000, 0)
	gAir := bt.Evaluate(BombingEvalInput{
		OfflineStore: st,
		Config:       BombingConfig{Enabled: true, SelectedBombID: "us_500lb_mk_82_ldgp", ManualTargetX: &tAirX, ManualTargetY: &tAirY},
		Telemetry:    tel,
		MapInfo:      airMap,
		Objects:      []map[string]any{{"role": "player", "x": pAirX, "y": pAirY}},
		MatchID:      "oahu_match_1",
	}, t0)

	// Switch to ground-scale viewport with same raw manual config (reprojected via world coords)
	gGnd := bt.Evaluate(BombingEvalInput{
		OfflineStore: st,
		Config:       BombingConfig{Enabled: true, SelectedBombID: "us_500lb_mk_82_ldgp", ManualTargetX: &tAirX, ManualTargetY: &tAirY},
		Telemetry:    tel,
		MapInfo:      gndMap,
		Objects:      []map[string]any{{"role": "player", "x": pGndX, "y": pGndY}},
		MatchID:      "oahu_match_1",
	}, t0.Add(100*time.Millisecond))

	if gAir == nil || gGnd == nil || !gAir.Valid || !gGnd.Valid {
		t.Fatalf("expected valid guidance in both viewports, got air=%+v gnd=%+v", gAir, gGnd)
	}
	if gAir.DistToTargetM == nil || gGnd.DistToTargetM == nil || math.Abs(*gAir.DistToTargetM-7000.0) > 1.0 || math.Abs(*gGnd.DistToTargetM-7000.0) > 1.0 {
		t.Fatalf("expected 7000m dist in both air and ground viewports, got air=%v gnd=%v", gAir.DistToTargetM, gGnd.DistToTargetM)
	}
	if gGnd.TargetX == nil || gGnd.TargetY == nil || math.Abs(*gGnd.TargetX-tGndX) > 1e-4 || math.Abs(*gGnd.TargetY-tGndY) > 1e-4 {
		t.Fatalf("expected manual target reprojected to ground viewport (%v,%v), got (%v,%v)", tGndX, tGndY, gGnd.TargetX, gGnd.TargetY)
	}
	if gAir.CCIPX == nil || gGnd.CCIPX == nil || gAir.ReleaseX == nil || gGnd.ReleaseX == nil {
		t.Fatalf("expected valid CCIP and ReleaseX/Y in both viewports")
	}
	ccipAirWX, ccipAirWZ, _ := offlinedata.NormalizedToWorld(*gAir.CCIPX, *gAir.CCIPY, airMap)
	ccipGndWX, ccipGndWZ, _ := offlinedata.NormalizedToWorld(*gGnd.CCIPX, *gGnd.CCIPY, gndMap)
	if math.Hypot(ccipAirWX-ccipGndWX, ccipAirWZ-ccipGndWZ) > 1.0 {
		t.Fatalf("expected CCIP world impact to match across zoom scales, diff=%.2fm", math.Hypot(ccipAirWX-ccipGndWX, ccipAirWZ-ccipGndWZ))
	}
	relAirWX, relAirWZ, _ := offlinedata.NormalizedToWorld(*gAir.ReleaseX, *gAir.ReleaseY, airMap)
	relGndWX, relGndWZ, _ := offlinedata.NormalizedToWorld(*gGnd.ReleaseX, *gGnd.ReleaseY, gndMap)
	if math.Hypot(relAirWX-relGndWX, relAirWZ-relGndWZ) > 1.0 {
		t.Fatalf("expected CCRP ReleaseX/Y world coords to match across zoom scales, diff=%.2fm", math.Hypot(relAirWX-relGndWX, relAirWZ-relGndWZ))
	}

	// 3. Flying away from target (heading 180 South while target is North) -> TargetAligned=false, ReleaseX/Y=nil
	telSouth := map[string]any{
		"valid": true, "vehicle_type": "fa_18c_late", "altitude_m": 1500.0, "tas_kmh": 850.0, "climb_mps": 0.0, "heading_deg": 180.0,
	}
	gAway := bt.Evaluate(BombingEvalInput{
		OfflineStore: st,
		Config:       BombingConfig{Enabled: true, SelectedBombID: "us_500lb_mk_82_ldgp", ManualTargetX: &tAirX, ManualTargetY: &tAirY},
		Telemetry:    telSouth,
		MapInfo:      airMap,
		Objects:      []map[string]any{{"role": "player", "x": pAirX, "y": pAirY}},
		MatchID:      "oahu_match_1",
	}, t0.Add(200*time.Millisecond))
	if gAway.TargetAligned || gAway.ReleaseX != nil || gAway.ReleaseY != nil {
		t.Fatalf("expected TargetAligned=false and ReleaseX/Y=nil when flying away, got aligned=%v relX=%v", gAway.TargetAligned, gAway.ReleaseX)
	}

	// 4. MatchID change resets tracker manual world cache & locks
	bt.Evaluate(BombingEvalInput{
		OfflineStore: st,
		Config:       BombingConfig{Enabled: true, SelectedBombID: "us_500lb_mk_82_ldgp"},
		Telemetry:    tel,
		MapInfo:      airMap,
		Objects:      []map[string]any{{"role": "player", "x": pAirX, "y": pAirY}},
		MatchID:      "oahu_match_2",
	}, t0.Add(300*time.Millisecond))
	if bt.hasManualWorld || bt.hasLastManualRaw || bt.hasLockedBase {
		t.Fatalf("expected MatchID change to clear manualWorld & lockedBase caches")
	}
}

func TestBombingFeedforwardLeadAndDropBlackBoxLog(t *testing.T) {
	st := loadTestOfflineStore(t)
	mapInfo := map[string]any{
		"map_min": []any{-32768.0, -32768.0},
		"map_max": []any{32768.0, 32768.0},
	}
	objs := []map[string]any{
		{"role": "player", "x": 0.5, "y": 0.65},
		{"role": "other", "type": "bombing_point", "color": "#FF2020", "x": 0.5, "y": 0.50}, // ~9830m North
	}
	t0 := time.Unix(1700040000, 0)

	lead0 := 0
	lead180 := 180

	// 1. High-speed (320 m/s = 1152 km/h) vs low-speed (120 m/s = 432 km/h) adaptive lead distance
	gFast0 := ComputeBombingGuidance(BombingEvalInput{
		OfflineStore: st,
		Config:       BombingConfig{Enabled: true, SelectedBombID: "us_500lb_mk_82_ldgp", ReleaseDelaySec: 0.0, ReleaseLeadMs: &lead0},
		Telemetry:    map[string]any{"valid": true, "vehicle_type": "fa_18c_late", "altitude_m": 4000.0, "tas_kmh": 1152.0, "climb_mps": 0.0, "heading_deg": 0.0},
		MapInfo:      mapInfo,
		Objects:      objs,
	})
	gFast180 := ComputeBombingGuidance(BombingEvalInput{
		OfflineStore: st,
		Config:       BombingConfig{Enabled: true, SelectedBombID: "us_500lb_mk_82_ldgp", ReleaseDelaySec: 0.0, ReleaseLeadMs: &lead180},
		Telemetry:    map[string]any{"valid": true, "vehicle_type": "fa_18c_late", "altitude_m": 4000.0, "tas_kmh": 1152.0, "climb_mps": 0.0, "heading_deg": 0.0},
		MapInfo:      mapInfo,
		Objects:      objs,
	})
	fastDiff := gFast180.ReleaseRangeM - gFast0.ReleaseRangeM
	if fastDiff < 55.0 || fastDiff > 70.0 {
		t.Fatalf("expected 320m/s @ 180ms lead ~57.6m (55..70m), got %.1fm", fastDiff)
	}

	gSlow0 := ComputeBombingGuidance(BombingEvalInput{
		OfflineStore: st,
		Config:       BombingConfig{Enabled: true, SelectedBombID: "us_500lb_mk_82_ldgp", ReleaseDelaySec: 0.0, ReleaseLeadMs: &lead0},
		Telemetry:    map[string]any{"valid": true, "vehicle_type": "a_20g", "altitude_m": 4000.0, "tas_kmh": 432.0, "climb_mps": 0.0, "heading_deg": 0.0},
		MapInfo:      mapInfo,
		Objects:      objs,
	})
	gSlow180 := ComputeBombingGuidance(BombingEvalInput{
		OfflineStore: st,
		Config:       BombingConfig{Enabled: true, SelectedBombID: "us_500lb_mk_82_ldgp", ReleaseDelaySec: 0.0, ReleaseLeadMs: &lead180},
		Telemetry:    map[string]any{"valid": true, "vehicle_type": "a_20g", "altitude_m": 4000.0, "tas_kmh": 432.0, "climb_mps": 0.0, "heading_deg": 0.0},
		MapInfo:      mapInfo,
		Objects:      objs,
	})
	slowDiff := gSlow180.ReleaseRangeM - gSlow0.ReleaseRangeM
	if slowDiff < 18.0 || slowDiff > 26.0 {
		t.Fatalf("expected 120m/s @ 180ms lead ~21.6m (18..26m), got %.1fm", slowDiff)
	}

	// 2. Longitudinal acceleration (+4 m/s^2) increases ReleaseRangeM smoothly and records black-box log
	logDir := t.TempDir()
	logPath := filepath.Join(logDir, "bomb_drops.log")
	bt := NewBombingTracker()
	bt.SetDropLogPath(logPath)
	var gAccel *BombingGuidance
	for i := 0; i < 12; i++ {
		tasMps := 280.0 + float64(i)*0.4 // +4.0 m/s^2 at 10Hz
		gAccel = bt.Evaluate(BombingEvalInput{
			OfflineStore: st,
			Config:       BombingConfig{Enabled: true, SelectedBombID: "us_500lb_mk_82_ldgp", ReleaseDelaySec: 0.0, ReleaseLeadMs: &lead180},
			Telemetry:    map[string]any{"valid": true, "vehicle_type": "fa_18c_late", "altitude_m": 4000.0, "tas_kmh": tasMps * 3.6, "climb_mps": 0.0, "heading_deg": 0.0},
			MapInfo:      mapInfo,
			Objects:      objs,
		}, t0.Add(time.Duration(i)*100*time.Millisecond))
	}
	if gAccel == nil || !gAccel.Valid || gAccel.SmoothLongAccelMps2 <= 1.0 || gAccel.ReleaseLeadMs != 180 {
		t.Fatalf("expected positive SmoothLongAccelMps2 and ReleaseLeadMs=180, got %+v", gAccel)
	}

	bt.RecordDrop(BombingEvalInput{
		OfflineStore: st,
		Config:       BombingConfig{Enabled: true, SelectedBombID: "us_500lb_mk_82_ldgp", ReleaseDelaySec: 0.0, ReleaseLeadMs: &lead180},
		Telemetry:    map[string]any{"valid": true, "vehicle_type": "fa_18c_late", "altitude_m": 4000.0, "tas_kmh": 284.4 * 3.6, "climb_mps": 0.0, "heading_deg": 0.0},
		MapInfo:      mapInfo,
		Objects:      objs,
	}, "Space", t0.Add(1200*time.Millisecond))
	bt.CloseDropLog()

	rawLog, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("expected bomb_drops.log written: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(string(rawLog)), "\n")
	if len(lines) != 1 {
		t.Fatalf("expected 1 JSONL entry, got %d: %q", len(lines), string(rawLog))
	}
	var entry BombDropLogEntry
	if err := json.Unmarshal([]byte(lines[0]), &entry); err != nil {
		t.Fatalf("invalid JSONL entry: %v", err)
	}
	if entry.Vehicle != "fa_18c_late" || entry.BombID != "us_500lb_mk_82_ldgp" || entry.ReleaseLeadMs != 180 ||
		entry.CdaM2 <= 0 || entry.DropRangeM <= 0 || entry.DistToTargetM == nil || entry.DistToReleaseM == nil || entry.TimeToReleaseS == nil {
		t.Fatalf("incomplete BombDropLogEntry: %+v", entry)
	}

	// 3. Verify 2 MiB automatic log rotation
	rotPath := filepath.Join(logDir, "rot_drops.log")
	if err := os.WriteFile(rotPath, make([]byte, maxBombDropLogBytes+128), 0o644); err != nil {
		t.Fatalf("seed oversized log: %v", err)
	}
	btRot := NewBombingTracker()
	btRot.SetDropLogPath(rotPath)
	btRot.RecordDrop(BombingEvalInput{
		OfflineStore: st,
		Config:       BombingConfig{Enabled: true, SelectedBombID: "us_500lb_mk_82_ldgp", ReleaseLeadMs: &lead180},
		Telemetry:    map[string]any{"valid": true, "vehicle_type": "fa_18c_late", "altitude_m": 4000.0, "tas_kmh": 1000.0, "climb_mps": 0.0, "heading_deg": 0.0},
		MapInfo:      mapInfo,
		Objects:      objs,
	}, "Space", t0)
	btRot.CloseDropLog()

	if _, err := os.Stat(rotPath + ".1"); err != nil {
		t.Fatalf("expected rotated backup .1 file: %v", err)
	}
	if info, err := os.Stat(rotPath); err != nil || info.Size() <= 0 || info.Size() >= 4096 {
		t.Fatalf("expected fresh small rot_drops.log after rotation, err=%v info=%v", err, info)
	}
}

func TestSelectBombSpecPerVehicleMemoryAndPriority(t *testing.T) {
	st := loadTestOfflineStore(t)

	// 1. F/A-18C Late with no user selection defaults to heaviest conventional bomb: us_2000lb_mk_84_ldgp
	defFA18 := selectBombSpec(st, "fa_18c_late", "", nil)
	if defFA18.BombID != "us_2000lb_mk_84_ldgp" {
		t.Fatalf("expected F/A-18C default bomb us_2000lb_mk_84_ldgp, got %s", defFA18.BombID)
	}
	// Unknown vehicle falls back to us_500lb_mk_82_ldgp
	defUnknown := selectBombSpec(st, "unknown_jet_xyz", "", nil)
	if defUnknown.BombID != "us_500lb_mk_82_ldgp" {
		t.Fatalf("expected unknown vehicle fallback us_500lb_mk_82_ldgp, got %s", defUnknown.BombID)
	}

	// 2. Per-vehicle memory overrides default & global preferredID, without leaking to other aircraft
	mem := map[string]string{
		"fa_18c_late": "us_1000lb_mk_83_ldgp",
	}
	selFA18 := selectBombSpec(st, "FA-18C Late", "us_500lb_mk_82_ldgp", mem)
	if selFA18.BombID != "us_1000lb_mk_83_ldgp" {
		t.Fatalf("expected per-vehicle memory us_1000lb_mk_83_ldgp, got %s", selFA18.BombID)
	}
	selSu25 := selectBombSpec(st, "su_25", "", mem)
	if selSu25.BombID == "us_1000lb_mk_83_ldgp" {
		t.Fatalf("expected su_25 not to inherit fa_18c_late memory, got %s", selSu25.BombID)
	}

	// 3. BombShortTag & BombDragLabel & black-box log reflect selected per-vehicle bomb
	mapInfo := map[string]any{
		"map_min": []any{-32768.0, -32768.0},
		"map_max": []any{32768.0, 32768.0},
	}
	objs := []map[string]any{
		{"role": "player", "x": 0.5, "y": 0.65},
		{"role": "other", "type": "bombing_point", "color": "#FF2020", "x": 0.5, "y": 0.50},
	}
	logPath := filepath.Join(t.TempDir(), "per_veh_drops.log")
	bt := NewBombingTracker()
	bt.SetDropLogPath(logPath)
	t0 := time.Unix(1700045000, 0)
	lead180 := 180
	cfg := BombingConfig{
		Enabled:       true,
		BombByVehicle: mem,
		ReleaseLeadMs: &lead180,
	}
	tel := map[string]any{"valid": true, "vehicle_type": "fa_18c_late", "altitude_m": 5000.0, "tas_kmh": 1080.0, "climb_mps": 0.0, "heading_deg": 0.0}
	g := bt.Evaluate(BombingEvalInput{OfflineStore: st, Config: cfg, Telemetry: tel, MapInfo: mapInfo, Objects: objs}, t0)
	if g == nil || !g.Valid || g.BombID != "us_1000lb_mk_83_ldgp" || g.BombShortTag != "Mk83" || g.BombDragLabel != "低阻" {
		t.Fatalf("expected Mk83 低阻 guidance from per-vehicle memory, got %+v", g)
	}
	bt.RecordDrop(BombingEvalInput{OfflineStore: st, Config: cfg, Telemetry: tel, MapInfo: mapInfo, Objects: objs}, "Space", t0)
	bt.CloseDropLog()

	raw, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("read per_veh_drops.log failed: %v", err)
	}
	var entry BombDropLogEntry
	if err := json.Unmarshal([]byte(strings.TrimSpace(string(raw))), &entry); err != nil {
		t.Fatalf("unmarshal log failed: %v", err)
	}
	if entry.BombID != "us_1000lb_mk_83_ldgp" {
		t.Fatalf("expected black-box log to record us_1000lb_mk_83_ldgp, got %s", entry.BombID)
	}
}

func TestNoDoubleDelayStackingWithReleaseLeadMs(t *testing.T) {
	st := loadTestOfflineStore(t)
	mapInfo := map[string]any{
		"map_min": []any{-32768.0, -32768.0},
		"map_max": []any{32768.0, 32768.0},
	}
	objs := []map[string]any{
		{"role": "player", "x": 0.5, "y": 0.65},
		{"role": "other", "type": "bombing_point", "color": "#FF2020", "x": 0.5, "y": 0.50},
	}
	tel := map[string]any{
		"valid":        true,
		"vehicle_type": "fa_18c_late",
		"altitude_m":   4000.0,
		"tas_kmh":      1008.0,
		"climb_mps":    0.0,
		"heading_deg":  0.0,
	}
	lead180 := 180
	gClean := ComputeBombingGuidance(BombingEvalInput{
		OfflineStore: st,
		Config:       BombingConfig{Enabled: true, SelectedBombID: "us_2000lb_mk_84_ldgp", ReleaseDelaySec: 0.0, ReleaseLeadMs: &lead180},
		Telemetry:    tel,
		MapInfo:      mapInfo,
		Objects:      objs,
	})
	gLegacyStale := ComputeBombingGuidance(BombingEvalInput{
		OfflineStore: st,
		Config:       BombingConfig{Enabled: true, SelectedBombID: "us_2000lb_mk_84_ldgp", ReleaseDelaySec: 0.25, ReleaseLeadMs: &lead180},
		Telemetry:    tel,
		MapInfo:      mapInfo,
		Objects:      objs,
	})
	if gClean == nil || gLegacyStale == nil || !gClean.Valid || !gLegacyStale.Valid {
		t.Fatalf("expected valid guidance")
	}
	if gLegacyStale.ReleaseDelaySec != 0.0 {
		t.Fatalf("expected ReleaseDelaySec forced to 0.0 when ReleaseLeadMs is active, got %.2f", gLegacyStale.ReleaseDelaySec)
	}
	if math.Abs(gClean.ReleaseRangeM-gLegacyStale.ReleaseRangeM) > 1e-6 ||
		*gClean.TimeToReleaseS != *gLegacyStale.TimeToReleaseS {
		t.Fatalf("stale ReleaseDelaySec=0.25 must not stack onto ReleaseLeadMs=180ms: clean=(%.2fm, %.2fs) stale=(%.2fm, %.2fs)",
			gClean.ReleaseRangeM, *gClean.TimeToReleaseS, gLegacyStale.ReleaseRangeM, *gLegacyStale.TimeToReleaseS)
	}
}

func TestBombingLevelFlightVyJitterNoCountdownOscillation(t *testing.T) {
	st := loadTestOfflineStore(t)
	tracker := NewBombingTracker()
	mapInfo := map[string]any{
		"map_min": []any{-65536.0, -65536.0},
		"map_max": []any{65536.0, 65536.0},
	}
	lead180 := 180
	cfg := BombingConfig{
		Enabled:            true,
		SelectedBombID:     "us_2000lb_mk_84_ldgp",
		ReleaseLeadMs:      &lead180,
		FollowInGameMarker: true,
	}

	// Simulate 8Hz level-flight approach (~10km drop range) with +-1.5 m/s high-frequency Vy jitter
	t0 := time.Date(2026, 12, 5, 15, 30, 0, 0, time.UTC)
	dt := 125 * time.Millisecond
	tasMps := 330.0
	targetWX := 0.0
	targetWZ := 14000.0
	tx, ty, _ := offlinedata.WorldToNormalized(targetWX, targetWZ, mapInfo)

	var prevTRel float64
	hasPrev := false
	windowTransitions := 0
	prevWin := false

	for step := 0; step < 36; step++ {
		now := t0.Add(time.Duration(step) * dt)
		wz := float64(step) * (tasMps * dt.Seconds())
		px, py, _ := offlinedata.WorldToNormalized(0, wz, mapInfo)
		vyJitter := 1.5
		if step%2 == 1 {
			vyJitter = -1.5
		}
		g := tracker.Evaluate(BombingEvalInput{
			OfflineStore: st,
			Config:       cfg,
			Telemetry: map[string]any{
				"vehicle_type": "fa_18c_late",
				"altitude_m":   6800.0,
				"tas_kmh":      tasMps * 3.6,
				"climb_mps":    vyJitter,
				"pitch_deg":    0.5,
				"heading_deg":  0.0,
			},
			MapInfo: mapInfo,
			Objects: []map[string]any{
				{"role": "player", "type": "aircraft", "x": px, "y": py, "dx": 0.0, "dy": -1.0},
				{"role": "ping", "ping_kind": "bomb_target", "x": tx, "y": ty},
			},
			MatchID: "jitter_10km",
		}, now)
		if g == nil || !g.Valid || g.TimeToReleaseS == nil {
			t.Fatalf("step %d: expected valid guidance", step)
		}
		if g.ActivePitchManeuver {
			t.Fatalf("step %d: +-1.5 m/s 8Hz Vy jitter must not trigger ActivePitchManeuver", step)
		}
		tRel := *g.TimeToReleaseS
		if hasPrev && tRel > prevTRel+0.12 {
			t.Fatalf("step %d: countdown bounced upward too much under +-1.5 m/s Vy jitter: prev=%.2fs cur=%.2fs", step, prevTRel, tRel)
		}
		prevTRel = tRel
		hasPrev = true
		if step > 0 && g.InReleaseWindow != prevWin {
			windowTransitions++
		}
		prevWin = g.InReleaseWindow
	}
	if windowTransitions > 2 {
		t.Fatalf("release window flickered under level-flight Vy jitter: transitions=%d", windowTransitions)
	}

	// Verify intentional dive maneuver still sets ActivePitchManeuver=true and shortens DropRangeM quickly
	var baseDrop, diveDrop float64
	activeSeen := false
	for step := 0; step < 8; step++ {
		now := t0.Add(time.Duration(36+step) * dt)
		vy := -float64(step+1) * 10.0
		pitch := -float64(step+1) * 2.5
		px, py, _ := offlinedata.WorldToNormalized(0, 1200.0, mapInfo)
		g := tracker.Evaluate(BombingEvalInput{
			OfflineStore: st,
			Config:       cfg,
			Telemetry: map[string]any{
				"vehicle_type": "fa_18c_late",
				"altitude_m":   6800.0 - float64(step)*15.0,
				"tas_kmh":      tasMps * 3.6,
				"climb_mps":    vy,
				"pitch_deg":    pitch,
				"heading_deg":  0.0,
			},
			MapInfo: mapInfo,
			Objects: []map[string]any{
				{"role": "player", "type": "aircraft", "x": px, "y": py, "dx": 0.0, "dy": -1.0},
				{"role": "ping", "ping_kind": "bomb_target", "x": tx, "y": ty},
			},
			MatchID: "jitter_10km",
		}, now)
		if step == 0 {
			baseDrop = g.DropRangeM
		}
		diveDrop = g.DropRangeM
		if g.ActivePitchManeuver {
			activeSeen = true
		}
	}
	if !activeSeen || diveDrop >= baseDrop-400.0 {
		t.Fatalf("intentional dive must keep agile response: active=%v baseDrop=%.1f diveDrop=%.1f", activeSeen, baseDrop, diveDrop)
	}
}

func TestBombingFullChainStrictlyBareTerrainIgnoresCanopy(t *testing.T) {
	st := offlinedata.NewStore(t.TempDir())
	meta := offlinedata.TerrainMapEntry{
		LevelID:     "test_forest_bomb",
		GridW:       2,
		GridH:       2,
		WorldMinX:   -10000,
		WorldMinZ:   -10000,
		WorldMaxX:   10000,
		WorldMaxZ:   10000,
		MinHM:       150.0,
		MaxHM:       150.0,
		WaterLevelM: 0.0,
		CanopyW:     2,
		CanopyH:     2,
		CanopyScaleM: 0.25,
	}
	if !st.SetActiveTerrainGrid(meta, []uint16{0, 0, 0, 0}) {
		t.Fatalf("SetActiveTerrainGrid failed")
	}
	mapInfo := map[string]any{
		"map_min": []any{-10000.0, -10000.0},
		"map_max": []any{10000.0, 10000.0},
	}
	tel := map[string]any{
		"valid":        true,
		"vehicle_type": "fa_18c_late",
		"altitude_m":   3200.0,
		"tas_kmh":      1008.0,
		"climb_mps":    0.0,
		"heading_deg":  0.0,
	}
	objs := []map[string]any{
		{"role": "player", "type": "aircraft", "x": 0.5, "y": 0.75},
		{"role": "other", "type": "bombing_point", "color": "#FF2020", "x": 0.5, "y": 0.45},
	}
	lead280 := 280
	in := BombingEvalInput{
		OfflineStore: st,
		Config:       BombingConfig{Enabled: true, SelectedBombID: "us_2000lb_mk_84_ldgp", ReleaseLeadMs: &lead280},
		Telemetry:    tel,
		MapInfo:      mapInfo,
		Objects:      objs,
	}

	gBare := ComputeBombingGuidance(in)
	if gBare == nil || !gBare.Valid || gBare.ElevSource != "terrain_3c" || gBare.TargetElevM != 150.0 {
		t.Fatalf("expected valid bare terrain guidance at 150.0m, got %+v", gBare)
	}

	// Load 35m tall forest canopy (140 * 0.25m = 35m) everywhere
	if !st.SetActiveCanopyGrid(meta, []uint8{140, 140, 140, 140}) {
		t.Fatalf("SetActiveCanopyGrid failed")
	}
	gWithCanopy := ComputeBombingGuidance(in)
	if gWithCanopy == nil || !gWithCanopy.Valid {
		t.Fatalf("expected valid guidance with canopy loaded")
	}
	if gWithCanopy.TargetElevM != gBare.TargetElevM ||
		gWithCanopy.DropRangeM != gBare.DropRangeM ||
		gWithCanopy.ReleaseRangeM != gBare.ReleaseRangeM ||
		*gWithCanopy.TimeToReleaseS != *gBare.TimeToReleaseS ||
		*gWithCanopy.CCIPX != *gBare.CCIPX ||
		*gWithCanopy.CCIPY != *gBare.CCIPY {
		t.Fatalf("bombing guidance must strictly ignore canopy height: bare=%+v canopy=%+v", gBare, gWithCanopy)
	}
}

func TestBombingReleaseLeadDirectionCCIPAndCCRP(t *testing.T) {
	st := loadTestOfflineStore(t)
	mapInfo := map[string]any{
		"map_min": []any{-32768.0, -32768.0},
		"map_max": []any{32768.0, 32768.0},
	}
	objs := []map[string]any{
		{"role": "player", "type": "aircraft", "x": 0.5, "y": 0.65},
		{"role": "other", "type": "bombing_point", "color": "#FF2020", "x": 0.5, "y": 0.50}, // North
	}
	tel := map[string]any{
		"valid":        true,
		"vehicle_type": "fa_18c_late",
		"altitude_m":   5000.0,
		"tas_kmh":      1080.0, // 300 m/s
		"climb_mps":    0.0,
		"heading_deg":  0.0, // North (-Y)
	}

	evalWithLead := func(lead int) *BombingGuidance {
		return ComputeBombingGuidance(BombingEvalInput{
			OfflineStore: st,
			Config:       BombingConfig{Enabled: true, SelectedBombID: "us_2000lb_mk_84_ldgp", ReleaseLeadMs: &lead},
			Telemetry:    tel,
			MapInfo:      mapInfo,
			Objects:      objs,
		})
	}

	g0 := evalWithLead(0)
	g280 := evalWithLead(280)
	g600 := evalWithLead(600)
	g950 := evalWithLead(950)

	if g0 == nil || g280 == nil || g600 == nil || g950 == nil {
		t.Fatalf("expected all guidance outputs non-nil")
	}
	if g280.ReleaseLeadMs != 280 || g600.ReleaseLeadMs != 600 || g950.ReleaseLeadMs != 800 {
		t.Fatalf("unexpected clamped ReleaseLeadMs: 280->%d 600->%d 950->%d", g280.ReleaseLeadMs, g600.ReleaseLeadMs, g950.ReleaseLeadMs)
	}
	// Increasing lead MUST increase ReleaseRangeM, decrease TimeToReleaseS, and shift CCIP forward (smaller Y when heading North)
	if !(g0.ReleaseRangeM < g280.ReleaseRangeM && g280.ReleaseRangeM < g600.ReleaseRangeM) {
		t.Fatalf("ReleaseRangeM must increase with lead: 0=%.1f 280=%.1f 600=%.1f", g0.ReleaseRangeM, g280.ReleaseRangeM, g600.ReleaseRangeM)
	}
	if !(*g0.TimeToReleaseS > *g280.TimeToReleaseS && *g280.TimeToReleaseS > *g600.TimeToReleaseS) {
		t.Fatalf("TimeToReleaseS must trigger earlier with larger lead: 0=%.2f 280=%.2f 600=%.2f", *g0.TimeToReleaseS, *g280.TimeToReleaseS, *g600.TimeToReleaseS)
	}
	if !(*g0.CCIPY > *g280.CCIPY && *g280.CCIPY > *g600.CCIPY) {
		t.Fatalf("CCIPY (heading North) must move further ahead with larger lead: 0=%.5f 280=%.5f 600=%.5f", *g0.CCIPY, *g280.CCIPY, *g600.CCIPY)
	}
}

func TestGroundCASFarRangeOutOfBoundsImmediateGuidance(t *testing.T) {
	st := loadTestOfflineStore(t)
	// Ground-scale 4km x 4km map [-2000, 2000]
	groundMap := map[string]any{
		"map_min": []any{-2000.0, -2000.0},
		"map_max": []any{2000.0, 2000.0},
	}
	// Player spawned 9km South of target at (0, -9000) -> normalized (0.5, 2.75), OUTSIDE [0,1] bounds!
	px, py, _ := offlinedata.WorldToNormalized(0, -9000, groundMap)
	tx, ty := 0.5, 0.5 // world (0, 0)

	// 1. Diving approach from 9km out (DropRange ~ 4.8km)
	telDive := map[string]any{
		"valid":        true,
		"vehicle_type": "fa_18c_late",
		"altitude_m":   3000.0,
		"tas_kmh":      1008.0, // 280 m/s
		"climb_mps":    -40.0,
		"heading_deg":  0.0, // North toward target
	}
	gDive := ComputeBombingGuidance(BombingEvalInput{
		OfflineStore: st,
		Config: BombingConfig{
			Enabled:        true,
			SelectedBombID: "us_500lb_mk_82_ldgp",
			ManualTargetX:  &tx,
			ManualTargetY:  &ty,
		},
		Telemetry: telDive,
		MapInfo:   groundMap,
		Objects: []map[string]any{
			{"role": "player", "type": "aircraft", "x": px, "y": py},
		},
	})
	if gDive == nil || !gDive.Valid {
		t.Fatalf("expected valid bombing guidance for out-of-bounds ground CAS spawn, got %+v", gDive)
	}
	if gDive.DiveTooSteep {
		t.Fatalf("expected far-range 9km CAS dive NOT to falsely trigger DiveTooSteep")
	}
	if gDive.DistToTargetM == nil || math.Abs(*gDive.DistToTargetM-9000.0) > 10.0 {
		t.Fatalf("expected DistToTargetM ~9000m, got %v", gDive.DistToTargetM)
	}
	if gDive.HeadingErrorDeg == nil || gDive.DistToReleaseM == nil || gDive.TimeToReleaseS == nil {
		t.Fatalf("expected immediate HeadingErrorDeg, DistToReleaseM, and TimeToReleaseS at 9km out: %+v", gDive)
	}

	// 2. Large off-axis angle (110 deg off target) -> still immediate persistent guidance!
	telOffAxis := map[string]any{
		"valid":        true,
		"vehicle_type": "fa_18c_late",
		"altitude_m":   3000.0,
		"tas_kmh":      1008.0,
		"climb_mps":    0.0,
		"heading_deg":  110.0,
	}
	gOff := ComputeBombingGuidance(BombingEvalInput{
		OfflineStore: st,
		Config: BombingConfig{
			Enabled:        true,
			SelectedBombID: "us_500lb_mk_82_ldgp",
			ManualTargetX:  &tx,
			ManualTargetY:  &ty,
		},
		Telemetry: telOffAxis,
		MapInfo:   groundMap,
		Objects: []map[string]any{
			{"role": "player", "type": "aircraft", "x": px, "y": py},
		},
	})
	if gOff == nil || !gOff.Valid {
		t.Fatalf("expected valid guidance for off-axis ground CAS, got %+v", gOff)
	}
	if gOff.HeadingErrorDeg == nil || math.Abs(*gOff.HeadingErrorDeg-(-110.0)) > 1.0 {
		t.Fatalf("expected HeadingErrorDeg ~ -110 deg, got %v", gOff.HeadingErrorDeg)
	}
	if gOff.DistToReleaseM == nil || gOff.LateralZone != "red" {
		t.Fatalf("expected DistToReleaseM populated and LateralZone=red, got dist=%v zone=%s", gOff.DistToReleaseM, gOff.LateralZone)
	}
}
