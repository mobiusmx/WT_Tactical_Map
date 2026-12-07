package uistate

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func TestStoreDefaultsPersistenceAndPatch(t *testing.T) {
	dir := t.TempDir()
	st := NewStore(dir, DefaultUIState())

	snap := st.Snapshot()
	if snap.Version != 1 || snap.StrategyTier != "off" || snap.DangerZoneMode != "intersect" {
		t.Fatalf("unexpected defaults: %+v", snap)
	}

	_, ch, latest, cancel := st.Subscribe()
	defer cancel()
	if len(latest) == 0 {
		t.Fatalf("expected non-empty initial snapshot JSON")
	}

	// Patch with valid fields, clamping, invariant, and device-local ignored fields
	updated, changed, err := st.Patch(map[string]any{
		"strategy_tier":         "aggressive",
		"show_frontline":        false,
		"ally_alert_radius_m":   999,
		"wreck_danger_radius_m": 10,
		"danger_zone_mode":        "circle",
		"compass_hide_on_standby": true,
		"heading_up":              true, // should auto-enable follow_player
		"layer_visibility": map[string]any{
			"avg_poland": map[string]any{"l1": false, "l2": true},
		},
		// Device-local fields that MUST be ignored
		"opacity":          0.25,
		"minimap_size":     500,
		"compass_offset_y": 99,
	}, "mobile-1")
	if err != nil {
		t.Fatalf("Patch failed: %v", err)
	}
	if !changed {
		t.Fatalf("expected changed=true")
	}
	if updated.Version != 2 || updated.UpdatedBy != "mobile-1" {
		t.Fatalf("unexpected version/updatedBy: %+v", updated)
	}
	if updated.StrategyTier != "aggressive" || updated.ShowFrontline {
		t.Fatalf("unexpected strategy/frontline: %+v", updated)
	}
	if updated.AllyAlertRadiusM != 300 || updated.WreckDangerRadiusM != 40 {
		t.Fatalf("expected clamped radii (300, 40), got (%d, %d)", updated.AllyAlertRadiusM, updated.WreckDangerRadiusM)
	}
	if !updated.CompassHideOnStandby {
		t.Fatalf("expected compass_hide_on_standby=true")
	}
	if !updated.FollowPlayer || !updated.HeadingUp {
		t.Fatalf("expected heading_up=true to enable follow_player=true")
	}
	if updated.LayerVisibility["avg_poland"]["l1"] != false || updated.LayerVisibility["avg_poland"]["l2"] != true {
		t.Fatalf("unexpected layer_visibility: %+v", updated.LayerVisibility)
	}

	// Verify subscriber received broadcast
	select {
	case msg := <-ch:
		var parsed UIState
		if err := json.Unmarshal(msg, &parsed); err != nil {
			t.Fatalf("unmarshal broadcast failed: %v", err)
		}
		if parsed.Version != 2 || parsed.StrategyTier != "aggressive" {
			t.Fatalf("unexpected broadcast payload: %+v", parsed)
		}
	case <-time.After(time.Second):
		t.Fatalf("timed out waiting for ui_state broadcast")
	}

	// No-op patch should not bump version
	noop, changed2, err := st.Patch(map[string]any{
		"strategy_tier": "aggressive",
		"opacity":       0.1,
	}, "pc-1")
	if err != nil {
		t.Fatalf("noop patch failed: %v", err)
	}
	if changed2 || noop.Version != 2 {
		t.Fatalf("expected changed=false and version=2, got changed=%v version=%d", changed2, noop.Version)
	}

	// Turning follow_player off must also turn heading_up off
	updated2, changed3, err := st.Patch(map[string]any{
		"follow_player": false,
		"layer_visibility": map[string]any{
			"avg_sinai": map[string]any{"s1": true},
		},
	}, "pc-1")
	if err != nil || !changed3 {
		t.Fatalf("expected follow_player=false patch to succeed, changed=%v err=%v", changed3, err)
	}
	if updated2.FollowPlayer || updated2.HeadingUp {
		t.Fatalf("expected both follow_player and heading_up false")
	}
	// Deep merge should preserve avg_poland alongside avg_sinai
	if updated2.LayerVisibility["avg_poland"]["l1"] != false || updated2.LayerVisibility["avg_sinai"]["s1"] != true {
		t.Fatalf("expected deep-merged layer_visibility, got %+v", updated2.LayerVisibility)
	}

	// Verify file exists on disk and reloads cleanly
	if _, err := os.Stat(filepath.Join(dir, "ui_state.json")); err != nil {
		t.Fatalf("expected ui_state.json on disk: %v", err)
	}
	stReload := NewStore(dir, DefaultUIState())
	reloaded := stReload.Snapshot()
	if reloaded.Version != 3 || reloaded.StrategyTier != "aggressive" || reloaded.DangerZoneMode != "circle" {
		t.Fatalf("reloaded state mismatch: %+v", reloaded)
	}
}

func TestSpatialAudioFieldsAndLegacyMigrationDefaults(t *testing.T) {
	dir := t.TempDir()
	// Simulate an older ui_state.json missing new spatial audio fields
	legacyJSON := `{
  "version": 5,
  "strategy_tier": "balanced",
  "show_allies": true
}`
	if err := os.WriteFile(filepath.Join(dir, "ui_state.json"), []byte(legacyJSON), 0o644); err != nil {
		t.Fatalf("write legacy ui_state: %v", err)
	}

	st := NewStore(dir, DefaultUIState())
	snap := st.Snapshot()
	if snap.AudioMasterVolume != 75 || !snap.DangerZoneSound || !snap.FlightAlertSound || snap.AudioOutputMode != "auto_single" {
		t.Fatalf("expected legacy json to inherit spatial audio defaults, got %+v", snap)
	}

	updated, changed, err := st.Patch(map[string]any{
		"audio_master_volume": 135, // clamp to 100
		"audio_muted":         true,
		"voice_alert_enabled": true,
		"audio_output_mode":   "all",
	}, "pc-web")
	if err != nil || !changed {
		t.Fatalf("patch spatial audio failed: changed=%v err=%v", changed, err)
	}
	if updated.AudioMasterVolume != 100 || !updated.AudioMuted || !updated.VoiceAlertEnabled || updated.AudioOutputMode != "all" {
		t.Fatalf("unexpected spatial audio state: %+v", updated)
	}

	updatedAir, changedAir, err := st.Patch(map[string]any{
		"show_air_envelopes": false,
		"show_notch_guides":  false,
		"air_selected_presets": map[string]any{
			"f_16c": "sparrow",
		},
	}, "pc-web")
	if err != nil || !changedAir {
		t.Fatalf("patch air combat state failed: changed=%v err=%v", changedAir, err)
	}
	if updatedAir.ShowAirEnvelopes || updatedAir.ShowNotchGuides || updatedAir.AirSelectedPresets["f_16c"] != "sparrow" {
		t.Fatalf("unexpected air state: %+v", updatedAir)
	}
}

func TestAirThreatBandAndCasCorridorSync(t *testing.T) {
	dir := t.TempDir()
	// Legacy json without threat band / CAS fields must inherit defaults
	legacyJSON := `{"version": 2, "show_air_envelopes": true}`
	if err := os.WriteFile(filepath.Join(dir, "ui_state.json"), []byte(legacyJSON), 0o644); err != nil {
		t.Fatalf("write legacy ui_state: %v", err)
	}

	st := NewStore(dir, DefaultUIState())
	snap := st.Snapshot()
	if !snap.ShowAirThreatBand || snap.AirThreatBandWidthPct != 12 || snap.AirThreatBandOffsetPct != 0 || !snap.ShowCasCorridors {
		t.Fatalf("expected legacy json to inherit threat band & CAS defaults, got %+v", snap)
	}

	updated, changed, err := st.Patch(map[string]any{
		"show_air_threat_band":       false,
		"air_threat_band_width_pct":  99,  // clamp to 30
		"air_threat_band_offset_pct": -99, // clamp to -30
		"show_cas_corridors":         false,
	}, "overlay-1")
	if err != nil || !changed {
		t.Fatalf("patch threat band failed: changed=%v err=%v", changed, err)
	}
	if updated.ShowAirThreatBand || updated.AirThreatBandWidthPct != 30 || updated.AirThreatBandOffsetPct != -30 || updated.ShowCasCorridors {
		t.Fatalf("unexpected threat band state after clamp: %+v", updated)
	}

	// Verify offset=0 is preserved (not overwritten) and reloads cleanly
	updated2, changed2, err := st.Patch(map[string]any{
		"air_threat_band_width_pct":  2, // clamp to 4
		"air_threat_band_offset_pct": 0,
	}, "pc-1")
	if err != nil || !changed2 {
		t.Fatalf("patch reset offset=0 failed: changed=%v err=%v", changed2, err)
	}
	if updated2.AirThreatBandWidthPct != 4 || updated2.AirThreatBandOffsetPct != 0 {
		t.Fatalf("expected width=4 offset=0, got (%d, %d)", updated2.AirThreatBandWidthPct, updated2.AirThreatBandOffsetPct)
	}

	reloaded := NewStore(dir, DefaultUIState()).Snapshot()
	if reloaded.ShowAirThreatBand || reloaded.AirThreatBandWidthPct != 4 || reloaded.AirThreatBandOffsetPct != 0 || reloaded.ShowCasCorridors {
		t.Fatalf("reloaded threat band state mismatch: %+v", reloaded)
	}

	snap5, changed5, err := st.Patch(map[string]any{
		"air_envelope_mode":     "threat",
		"air_threat_missile_id": "su_r_27er",
	}, "pc")
	if err != nil {
		t.Fatalf("patch threat mode failed: %v", err)
	}
	if !changed5 || snap5.AirEnvelopeMode != "threat" || snap5.AirThreatMissileID != "su_r_27er" {
		t.Fatalf("expected threat mode persisted, got %+v", snap5)
	}
}

func TestBombingGuideSyncFieldsAndNullClear(t *testing.T) {
	dir := t.TempDir()
	legacyJSON := `{"version": 4, "show_air_envelopes": true}`
	if err := os.WriteFile(filepath.Join(dir, "ui_state.json"), []byte(legacyJSON), 0o644); err != nil {
		t.Fatalf("write legacy ui_state: %v", err)
	}

	st := NewStore(dir, DefaultUIState())
	snap := st.Snapshot()
	if snap.BombingGuideEnabled || !snap.BombingAudioEnabled || snap.BombingSelectedBombID != "" || snap.BombingManualTargetX != nil {
		t.Fatalf("expected legacy json to inherit bombing defaults, got %+v", snap)
	}

	updated, changed, err := st.Patch(map[string]any{
		"bombing_guide_enabled":    true,
		"bombing_audio_enabled":    false,
		"bombing_selected_bomb_id": "US_500LB_MK_82_LDGP_SNAKEYE",
		"bombing_manual_target_x":  0.42,
		"bombing_manual_target_y":  1.5, // clamp to 1.0
	}, "mobile-2")
	if err != nil || !changed {
		t.Fatalf("patch bombing fields failed: changed=%v err=%v", changed, err)
	}
	if !updated.BombingGuideEnabled || updated.BombingAudioEnabled || updated.BombingSelectedBombID != "us_500lb_mk_82_ldgp_snakeye" {
		t.Fatalf("unexpected bombing fields: %+v", updated)
	}
	if updated.BombingManualTargetX == nil || updated.BombingManualTargetY == nil ||
		*updated.BombingManualTargetX != 0.42 || *updated.BombingManualTargetY != 1.0 {
		t.Fatalf("unexpected manual target coords: x=%v y=%v", updated.BombingManualTargetX, updated.BombingManualTargetY)
	}

	// Clear manual target with nil
	cleared, changed2, err := st.Patch(map[string]any{
		"bombing_manual_target_x": nil,
		"bombing_manual_target_y": nil,
	}, "pc-1")
	if err != nil || !changed2 {
		t.Fatalf("clear manual target failed: changed=%v err=%v", changed2, err)
	}
	if cleared.BombingManualTargetX != nil || cleared.BombingManualTargetY != nil {
		t.Fatalf("expected nil manual target after clear, got x=%v y=%v", cleared.BombingManualTargetX, cleared.BombingManualTargetY)
	}

	reloaded := NewStore(dir, DefaultUIState()).Snapshot()
	if !reloaded.BombingGuideEnabled || reloaded.BombingAudioEnabled || reloaded.BombingManualTargetX != nil {
		t.Fatalf("reloaded bombing state mismatch: %+v", reloaded)
	}
}

func Test3D3FieldsDefaultsClampAndPersistence(t *testing.T) {
	dir := t.TempDir()
	legacyJSON := `{"version": 6, "bombing_guide_enabled": true}`
	if err := os.WriteFile(filepath.Join(dir, "ui_state.json"), []byte(legacyJSON), 0o644); err != nil {
		t.Fatalf("write legacy ui_state: %v", err)
	}

	st := NewStore(dir, DefaultUIState())
	snap := st.Snapshot()
	if snap.PullupAlertMode != "combat" || snap.PullupMarginSec != 1.1 ||
		snap.BombingReleaseDelaySec != 0.0 || !snap.BombingFollowInGameMarker ||
		snap.GroundCompassMode != "tape" {
		t.Fatalf("unexpected 3D-3 legacy defaults: %+v", snap)
	}

	updated, changed, err := st.Patch(map[string]any{
		"pullup_alert_mode":            "cruise",
		"pullup_margin_sec":            4.5,   // clamp to 3.0
		"bombing_release_delay_sec":    -0.5,  // clamp to -0.2
		"bombing_follow_ingame_marker": false,
		"ground_compass_mode":          "compact_abs",
	}, "pc-web")
	if err != nil || !changed {
		t.Fatalf("patch 3D-3 fields failed: changed=%v err=%v", changed, err)
	}
	if updated.PullupAlertMode != "cruise" || updated.PullupMarginSec != 3.0 ||
		updated.BombingReleaseDelaySec != -0.2 || updated.BombingFollowInGameMarker ||
		updated.GroundCompassMode != "compact_abs" {
		t.Fatalf("unexpected 3D-3 patched values: %+v", updated)
	}

	reloaded := NewStore(dir, DefaultUIState()).Snapshot()
	if reloaded.PullupAlertMode != "cruise" || reloaded.PullupMarginSec != 3.0 ||
		reloaded.BombingReleaseDelaySec != -0.2 || reloaded.BombingFollowInGameMarker ||
		reloaded.GroundCompassMode != "compact_abs" {
		t.Fatalf("reloaded 3D-3 values mismatch: %+v", reloaded)
	}
}

func Test3D4FieldsDefaultsZeroNegativeMarginAndPersistence(t *testing.T) {
	dir := t.TempDir()
	legacyJSON := `{"version": 7, "pullup_alert_mode": "combat"}`
	if err := os.WriteFile(filepath.Join(dir, "ui_state.json"), []byte(legacyJSON), 0o644); err != nil {
		t.Fatalf("write legacy ui_state: %v", err)
	}

	st := NewStore(dir, DefaultUIState())
	snap := st.Snapshot()
	if snap.FlightPhysicsMode != "auto" || !snap.StructuralWarnEnabled ||
		snap.BombingFuzeDelaySec != 0.0 || snap.BombingReleaseKey != "Space" || snap.BombingSeriesKey != "" {
		t.Fatalf("unexpected 3D-4 defaults: %+v", snap)
	}

	// Verify 0.0s and -0.3s pullup_margin_sec are preserved (not reset to 1.1s)
	up0, ch0, err := st.Patch(map[string]any{
		"pullup_margin_sec":       0.0,
		"flight_physics_mode":     "ab",
		"structural_warn_enabled": false,
		"bombing_fuze_delay_sec":  1.5,
		"bombing_release_key":     "B",
		"bombing_series_key":      "N",
	}, "pc")
	if err != nil || !ch0 {
		t.Fatalf("patch 3D-4 failed: changed=%v err=%v", ch0, err)
	}
	if up0.PullupMarginSec != 0.0 || up0.FlightPhysicsMode != "ab" || up0.StructuralWarnEnabled ||
		up0.BombingFuzeDelaySec != 1.5 || up0.BombingReleaseKey != "B" || up0.BombingSeriesKey != "N" {
		t.Fatalf("unexpected 3D-4 patched state: %+v", up0)
	}

	upNeg, chNeg, err := st.Patch(map[string]any{
		"pullup_margin_sec": -0.9, // clamp to -0.3
	}, "pc")
	if err != nil || !chNeg || upNeg.PullupMarginSec != -0.3 {
		t.Fatalf("expected pullup_margin_sec=-0.3, got %v (err=%v)", upNeg.PullupMarginSec, err)
	}

	reloaded := NewStore(dir, DefaultUIState()).Snapshot()
	if reloaded.PullupMarginSec != -0.3 || reloaded.FlightPhysicsMode != "ab" || reloaded.StructuralWarnEnabled ||
		reloaded.BombingFuzeDelaySec != 1.5 || reloaded.BombingReleaseKey != "B" || reloaded.BombingSeriesKey != "N" {
		t.Fatalf("reloaded 3D-4 state mismatch: %+v", reloaded)
	}
}

func TestBombingReleaseLeadMsDefaultsClampStepAndZeroPersistence(t *testing.T) {
	dir := t.TempDir()
	legacyJSON := `{"version": 8, "bombing_guide_enabled": true}`
	if err := os.WriteFile(filepath.Join(dir, "ui_state.json"), []byte(legacyJSON), 0o644); err != nil {
		t.Fatalf("write legacy ui_state: %v", err)
	}

	st := NewStore(dir, DefaultUIState())
	if got := st.Snapshot().BombingReleaseLeadMs; got != 280 {
		t.Fatalf("expected legacy json to inherit default bombing_release_lead_ms=280, got %d", got)
	}

	upStep, chStep, err := st.Patch(map[string]any{"bombing_release_lead_ms": 214}, "pc")
	if err != nil || !chStep || upStep.BombingReleaseLeadMs != 210 {
		t.Fatalf("expected step-10 rounding 214->210, got %d changed=%v err=%v", upStep.BombingReleaseLeadMs, chStep, err)
	}

	upMax, chMax, err := st.Patch(map[string]any{"bombing_release_lead_ms": 999}, "pc")
	if err != nil || !chMax || upMax.BombingReleaseLeadMs != 800 {
		t.Fatalf("expected clamp 999->800, got %d changed=%v err=%v", upMax.BombingReleaseLeadMs, chMax, err)
	}

	upMin, chMin, err := st.Patch(map[string]any{"bombing_release_lead_ms": -50}, "pc")
	if err != nil || !chMin || upMin.BombingReleaseLeadMs != 0 {
		t.Fatalf("expected clamp -50->0, got %d changed=%v err=%v", upMin.BombingReleaseLeadMs, chMin, err)
	}

	reloaded := NewStore(dir, DefaultUIState()).Snapshot()
	if reloaded.BombingReleaseLeadMs != 0 {
		t.Fatalf("expected explicit 0ms to persist across reload, got %d", reloaded.BombingReleaseLeadMs)
	}
}

func TestBombingBombByVehiclePersistenceAndConcurrency(t *testing.T) {
	dir := t.TempDir()
	legacyJSON := `{"version": 9, "bombing_guide_enabled": true}`
	if err := os.WriteFile(filepath.Join(dir, "ui_state.json"), []byte(legacyJSON), 0o644); err != nil {
		t.Fatalf("write legacy ui_state: %v", err)
	}

	st := NewStore(dir, DefaultUIState())
	if st.Snapshot().BombingBombByVehicle == nil {
		t.Fatalf("expected non-nil BombingBombByVehicle map on legacy load")
	}

	up, ch, err := st.Patch(map[string]any{
		"bombing_bomb_by_vehicle": map[string]any{
			"FA-18C Late": "US_1000LB_MK_83_LDGP",
			"su-25":       "su_fab500",
		},
	}, "pc-web")
	if err != nil || !ch {
		t.Fatalf("patch bombing_bomb_by_vehicle failed: changed=%v err=%v", ch, err)
	}
	if up.BombingBombByVehicle["fa_18c_late"] != "us_1000lb_mk_83_ldgp" || up.BombingBombByVehicle["su_25"] != "su_fab500" {
		t.Fatalf("unexpected normalized bombing_bomb_by_vehicle: %+v", up.BombingBombByVehicle)
	}

	// Mutating returned snapshot map must not affect store internal state
	up.BombingBombByVehicle["fa_18c_late"] = "mutated_outside"
	if got := st.Snapshot().BombingBombByVehicle["fa_18c_late"]; got != "us_1000lb_mk_83_ldgp" {
		t.Fatalf("expected deep-copied map, store was mutated to %q", got)
	}

	// Clear single vehicle entry with empty string
	up2, ch2, err := st.Patch(map[string]any{
		"bombing_bomb_by_vehicle": map[string]any{
			"su_25": "",
		},
	}, "pc-web")
	if err != nil || !ch2 {
		t.Fatalf("clear single vehicle entry failed: changed=%v err=%v", ch2, err)
	}
	if _, exists := up2.BombingBombByVehicle["su_25"]; exists {
		t.Fatalf("expected su_25 deleted from bombing_bomb_by_vehicle")
	}

	reloaded := NewStore(dir, DefaultUIState()).Snapshot()
	if reloaded.BombingBombByVehicle["fa_18c_late"] != "us_1000lb_mk_83_ldgp" {
		t.Fatalf("expected reloaded bombing_bomb_by_vehicle preserved, got %+v", reloaded.BombingBombByVehicle)
	}

	// Concurrent read/write stress test (16 readers + 8 writers)
	var wg sync.WaitGroup
	for r := 0; r < 16; r++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 40; i++ {
				snap := st.Snapshot()
				_ = snap.BombingBombByVehicle["fa_18c_late"]
				_ = st.SnapshotJSON()
			}
		}()
	}
	for w := 0; w < 8; w++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := 0; i < 20; i++ {
				_, _, _ = st.Patch(map[string]any{
					"bombing_bomb_by_vehicle": map[string]any{
						fmt.Sprintf("veh_%d", id): fmt.Sprintf("bomb_%d", i),
					},
				}, "stress")
			}
		}(w)
	}
	wg.Wait()
}

func TestBombingBombsByVehiclePersistence(t *testing.T) {
	dir := t.TempDir()
	st := NewStore(dir, DefaultUIState())
	up, changed, err := st.Patch(map[string]any{
		"bombing_bomb_by_vehicle": map[string]any{
			"F/A-18C Late": "us_2000lb_mk_84_ldgp",
		},
		"bombing_bombs_by_vehicle": map[string]any{
			"F/A-18C Late": []any{"us_2000lb_mk_84_ldgp", "us_500lb_mk_82_ldgp", "US_2000LB_MK_84_LDGP"},
		},
	}, "pc")
	if err != nil || !changed {
		t.Fatalf("patch bombing_bombs_by_vehicle failed: changed=%v err=%v", changed, err)
	}
	got := up.BombingBombsByVehicle["f_a_18c_late"]
	if len(got) != 2 || got[0] != "us_2000lb_mk_84_ldgp" || got[1] != "us_500lb_mk_82_ldgp" {
		t.Fatalf("expected normalized deduplicated bombing_bombs_by_vehicle, got %v", got)
	}

	reloaded := NewStore(dir, DefaultUIState()).Snapshot()
	if len(reloaded.BombingBombsByVehicle["f_a_18c_late"]) != 2 {
		t.Fatalf("expected persisted bombing_bombs_by_vehicle, got %+v", reloaded.BombingBombsByVehicle)
	}
}

func TestGroundRangeRingsDefaultsClampZeroAndPersistence(t *testing.T) {
	dir := t.TempDir()
	// Legacy ui_state.json missing range ring fields must inherit defaults (true, 300, 600, 1000)
	legacyJSON := `{"version": 10, "strategy_tier": "balanced"}`
	if err := os.WriteFile(filepath.Join(dir, "ui_state.json"), []byte(legacyJSON), 0o644); err != nil {
		t.Fatalf("write legacy ui_state: %v", err)
	}

	st := NewStore(dir, DefaultUIState())
	snap := st.Snapshot()
	if !snap.ShowGroundRangeRings || snap.GroundRangeRing1M != 300 || snap.GroundRangeRing2M != 600 || snap.GroundRangeRing3M != 1000 {
		t.Fatalf("expected legacy json to inherit ground range ring defaults, got %+v", snap)
	}

	_, ch, _, cancel := st.Subscribe()
	defer cancel()

	updated, changed, err := st.Patch(map[string]any{
		"show_ground_range_rings": false,
		"ground_range_ring_1_m":   -120, // clamp to 0 (explicit hide)
		"ground_range_ring_2_m":   450,
		"ground_range_ring_3_m":   5200, // clamp to 4000
	}, "pc-web")
	if err != nil || !changed {
		t.Fatalf("patch ground range rings failed: changed=%v err=%v", changed, err)
	}
	if updated.ShowGroundRangeRings || updated.GroundRangeRing1M != 0 || updated.GroundRangeRing2M != 450 || updated.GroundRangeRing3M != 4000 {
		t.Fatalf("unexpected ground range rings after clamp: %+v", updated)
	}

	select {
	case msg := <-ch:
		var parsed UIState
		if err := json.Unmarshal(msg, &parsed); err != nil {
			t.Fatalf("unmarshal broadcast failed: %v", err)
		}
		if parsed.ShowGroundRangeRings || parsed.GroundRangeRing1M != 0 || parsed.GroundRangeRing2M != 450 || parsed.GroundRangeRing3M != 4000 {
			t.Fatalf("unexpected broadcast ground range rings: %+v", parsed)
		}
	case <-time.After(time.Second):
		t.Fatalf("timed out waiting for ui_state broadcast")
	}

	// Reload from disk and verify explicit 0 persists without resetting to 300
	reloaded := NewStore(dir, DefaultUIState()).Snapshot()
	if reloaded.ShowGroundRangeRings || reloaded.GroundRangeRing1M != 0 || reloaded.GroundRangeRing2M != 450 || reloaded.GroundRangeRing3M != 4000 {
		t.Fatalf("reloaded ground range rings mismatch: %+v", reloaded)
	}
}

func TestGroundRangeRingsStyleColorsAlphaDefaultsClampAndPersistence(t *testing.T) {
	dir := t.TempDir()
	// Legacy ui_state.json without color/alpha fields must inherit defaults
	legacyJSON := `{"version": 11, "show_ground_range_rings": true, "ground_range_ring_1_m": 300}`
	if err := os.WriteFile(filepath.Join(dir, "ui_state.json"), []byte(legacyJSON), 0o644); err != nil {
		t.Fatalf("write legacy ui_state: %v", err)
	}

	st := NewStore(dir, DefaultUIState())
	snap := st.Snapshot()
	if snap.GroundRangeRing1Color != "#38bdf8" ||
		snap.GroundRangeRing2Color != "#e2e8f0" ||
		snap.GroundRangeRing3Color != "#fbbf24" ||
		snap.GroundRangeRingAlpha != 0.75 {
		t.Fatalf("expected legacy json to inherit default ring colors & alpha=0.75, got %+v", snap)
	}

	_, ch, _, cancel := st.Subscribe()
	defer cancel()

	updated, changed, err := st.Patch(map[string]any{
		"ground_range_ring_1_color": "#0f0",         // expands to #00ff00
		"ground_range_ring_2_color": "#FF5500",      // normalizes to #ff5500
		"ground_range_ring_3_color": "not-a-color",  // invalid ignored, keeps #fbbf24
		"ground_range_ring_alpha":   0.02,           // clamps to 0.15
	}, "pc-web")
	if err != nil || !changed {
		t.Fatalf("patch ground range ring styles failed: changed=%v err=%v", changed, err)
	}
	if updated.GroundRangeRing1Color != "#00ff00" ||
		updated.GroundRangeRing2Color != "#ff5500" ||
		updated.GroundRangeRing3Color != "#fbbf24" ||
		updated.GroundRangeRingAlpha != 0.15 {
		t.Fatalf("unexpected ground range ring styles after patch/clamp: %+v", updated)
	}

	select {
	case msg := <-ch:
		var parsed UIState
		if err := json.Unmarshal(msg, &parsed); err != nil {
			t.Fatalf("unmarshal broadcast failed: %v", err)
		}
		if parsed.GroundRangeRing1Color != "#00ff00" || parsed.GroundRangeRingAlpha != 0.15 {
			t.Fatalf("unexpected broadcast ring styles: %+v", parsed)
		}
	case <-time.After(time.Second):
		t.Fatalf("timed out waiting for ui_state broadcast")
	}

	updatedMax, changedMax, err := st.Patch(map[string]any{
		"ground_range_ring_alpha": 1.8, // clamps to 1.0
	}, "overlay")
	if err != nil || !changedMax || updatedMax.GroundRangeRingAlpha != 1.0 {
		t.Fatalf("expected alpha clamped to 1.0, got %v changed=%v err=%v", updatedMax.GroundRangeRingAlpha, changedMax, err)
	}

	reloaded := NewStore(dir, DefaultUIState()).Snapshot()
	if reloaded.GroundRangeRing1Color != "#00ff00" ||
		reloaded.GroundRangeRing2Color != "#ff5500" ||
		reloaded.GroundRangeRing3Color != "#fbbf24" ||
		reloaded.GroundRangeRingAlpha != 1.0 {
		t.Fatalf("reloaded ground range ring styles mismatch: %+v", reloaded)
	}
}

func TestCasAutoHideMinimapDefaultsLegacyAndPersistence(t *testing.T) {
	if !DefaultUIState().CasAutoHideMinimap {
		t.Fatalf("expected DefaultUIState().CasAutoHideMinimap to be true")
	}

	dir := t.TempDir()
	// Legacy ui_state.json missing cas_auto_hide_minimap must inherit true
	legacyJSON := `{"version": 12, "strategy_tier": "balanced"}`
	if err := os.WriteFile(filepath.Join(dir, "ui_state.json"), []byte(legacyJSON), 0o644); err != nil {
		t.Fatalf("write legacy ui_state: %v", err)
	}

	st := NewStore(dir, DefaultUIState())
	if !st.Snapshot().CasAutoHideMinimap {
		t.Fatalf("expected legacy json without cas_auto_hide_minimap to default to true")
	}

	_, ch, _, cancel := st.Subscribe()
	defer cancel()

	updated, changed, err := st.Patch(map[string]any{
		"cas_auto_hide_minimap": false,
	}, "pc-web")
	if err != nil || !changed {
		t.Fatalf("patch cas_auto_hide_minimap=false failed: changed=%v err=%v", changed, err)
	}
	if updated.CasAutoHideMinimap {
		t.Fatalf("expected CasAutoHideMinimap=false after patch")
	}

	select {
	case msg := <-ch:
		var parsed UIState
		if err := json.Unmarshal(msg, &parsed); err != nil {
			t.Fatalf("unmarshal broadcast failed: %v", err)
		}
		if parsed.CasAutoHideMinimap {
			t.Fatalf("expected broadcast cas_auto_hide_minimap=false")
		}
	case <-time.After(time.Second):
		t.Fatalf("timed out waiting for ui_state broadcast")
	}

	reloaded := NewStore(dir, DefaultUIState()).Snapshot()
	if reloaded.CasAutoHideMinimap {
		t.Fatalf("expected reloaded CasAutoHideMinimap=false")
	}

	updated2, changed2, err := st.Patch(map[string]any{
		"cas_auto_hide_minimap": true,
	}, "overlay-1")
	if err != nil || !changed2 || !updated2.CasAutoHideMinimap {
		t.Fatalf("patch cas_auto_hide_minimap=true failed: changed=%v err=%v", changed2, err)
	}
	if !NewStore(dir, DefaultUIState()).Snapshot().CasAutoHideMinimap {
		t.Fatalf("expected reloaded CasAutoHideMinimap=true")
	}
}
