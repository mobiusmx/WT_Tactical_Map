package history

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestComputeRuleScoreV2_Scenarios(t *testing.T) {
	// 1. Attica 19-min 4-death marathon battle (with derived metrics)
	evMarathon := ComputeRuleScoreV2(MatchInput{
		MapName:            "阿提卡 (Attica)",
		Vehicle:            "M41A1",
		DurationSec:        1157,
		AliveSec:           1020,
		MaxLifeSec:         360,
		CombatZoneSec:      840,
		HoldZoneSec:        180,
		PressureSurviveSec: 120,
		CapPresenceSec:     40,
		CapFlipNearby:      1,
		DistanceM:          4236,
		SelfDeaths:         4,
		NearbyAllyLosses:   1,
	})
	if evMarathon.Score < 75 {
		t.Fatalf("expected marathon battle score >= 75, got %d (breakdown=%+v)", evMarathon.Score, evMarathon.Breakdown)
	}

	// 1b. Attica 19-min 4-death fallback without derived metrics
	evFallback := ComputeRuleScoreV2(MatchInput{
		MapName:          "阿提卡 (Attica)",
		Vehicle:          "TANKMODEL",
		DurationSec:      1157,
		DistanceM:        4236,
		SelfDeaths:       4,
		NearbyAllyLosses: 1,
	})
	if evFallback.Score < 68 {
		t.Fatalf("expected marathon fallback score >= 68, got %d", evFallback.Score)
	}

	// 2. Heavy tank low-distance 12-min hold-line defense
	evDefender := ComputeRuleScoreV2(MatchInput{
		MapName:            "莱茵河畔",
		Vehicle:            "Tiger II",
		GroundClass:        "heavy_tank",
		DurationSec:        720,
		AliveSec:           690,
		MaxLifeSec:         540,
		CombatZoneSec:      600,
		HoldZoneSec:        420,
		PressureSurviveSec: 210,
		DistanceM:          480,
		SelfDeaths:         1,
		NearbyAllyLosses:   3,
	})
	if evDefender.Score < 88 {
		t.Fatalf("expected iron defender score >= 88, got %d", evDefender.Score)
	}
	hasHoldOrAnchor := false
	for _, tg := range evDefender.Tags {
		if tg == "iron_defender" || tg == "flank_anchor" {
			hasHoldOrAnchor = true
		}
	}
	if !hasHoldOrAnchor {
		t.Fatalf("expected iron_defender or flank_anchor tag, got %v", evDefender.Tags)
	}

	// 3. 3-min fast attrition (3 quick deaths)
	evFast := ComputeRuleScoreV2(MatchInput{
		MapName:            "波兰",
		Vehicle:            "M18",
		DurationSec:        180,
		AliveSec:           150,
		MaxLifeSec:         60,
		CombatZoneSec:      90,
		HoldZoneSec:        10,
		PressureSurviveSec: 15,
		DistanceM:          650,
		SelfDeaths:         3,
		NearbyAllyLosses:   2,
	})
	if evFast.Score > 50 {
		t.Fatalf("expected fast attrition score <= 50, got %d", evFast.Score)
	}
	if len(evFast.Tags) == 0 || evFast.Tags[0] != "fast_attrition" {
		t.Fatalf("expected fast_attrition tag, got %v", evFast.Tags)
	}

	// 4. 10-min spawn AFK
	evAfk := ComputeRuleScoreV2(MatchInput{
		MapName:       "突尼斯",
		Vehicle:       "M4A3",
		DurationSec:   600,
		AliveSec:      580,
		CombatZoneSec: 0,
		DistanceM:     40,
		SelfDeaths:    0,
	})
	if evAfk.Score > 60 {
		t.Fatalf("expected spawn AFK score <= 60, got %d", evAfk.Score)
	}
	if len(evAfk.Tags) == 0 || evAfk.Tags[0] != "low_presence" {
		t.Fatalf("expected low_presence tag, got %v", evAfk.Tags)
	}
}

func TestStore_RecordDedupTimeAndAnnotate(t *testing.T) {
	dir := t.TempDir()
	st := NewStore(dir)
	now := time.Now().Unix()

	// First record (shorter/partial)
	r1, recs, _, err := st.RecordMatch(MatchInput{
		MapName:     "阿提卡 (Attica)",
		Vehicle:     "tankModels/us_m41_walker_bulldog",
		MatchKey:    "sig_attica_100",
		StartedAt:   now - 500,
		EndedAt:     now - 5,
		DurationSec: 495,
		DistanceM:   1200,
		SelfDeaths:  1,
	})
	if err != nil {
		t.Fatalf("RecordMatch 1 error: %v", err)
	}
	if len(recs) != 1 {
		t.Fatalf("expected 1 record, got %d", len(recs))
	}
	if r1.EndedAt != now-5 || r1.StartedAt != now-500 || r1.DurationSec != 495 {
		t.Fatalf("unexpected timestamps: %+v", r1)
	}

	// Duplicate write within 1s with more complete duration -> merges in place
	r2, recs2, _, err := st.RecordMatch(MatchInput{
		MapName:     "阿提卡 (Attica)",
		Vehicle:     "M41A1",
		MatchKey:    "sig_attica_100",
		StartedAt:   now - 520,
		EndedAt:     now - 4,
		DurationSec: 516,
		DistanceM:   1350,
		SelfDeaths:  1,
	})
	if err != nil {
		t.Fatalf("RecordMatch 2 error: %v", err)
	}
	if len(recs2) != 1 {
		t.Fatalf("expected deduplicated length 1, got %d", len(recs2))
	}
	if r2.ID != r1.ID || r2.DurationSec != 516 {
		t.Fatalf("expected in-place merge keeping ID=%s and dur=516, got ID=%s dur=%d", r1.ID, r2.ID, r2.DurationSec)
	}

	// Annotate valid & invalid
	upd, _, _, err := st.AnnotateMatch(r1.ID, "win", "单点稳守")
	if err != nil {
		t.Fatalf("AnnotateMatch error: %v", err)
	}
	if upd.ManualResult != "win" || upd.ManualNote != "单点稳守" {
		t.Fatalf("unexpected annotation: %+v", upd)
	}
	if _, _, _, err := st.AnnotateMatch(r1.ID, "draw", ""); err == nil {
		t.Fatalf("expected error for invalid manual_result")
	}

	// Check persisted JSON readable
	if _, err := os.Stat(st.historyPath); err != nil {
		t.Fatalf("history file missing: %v", err)
	}
}

func TestComputeSummary_Alerts(t *testing.T) {
	now := time.Now().Unix()
	warnRecs := []MatchRecord{
		{ID: "1", StartedAt: now - 1800, EndedAt: now - 1200, DurationSec: 600, Score: 85, SelfDeaths: 0},
		{ID: "2", StartedAt: now - 1100, EndedAt: now - 900, DurationSec: 200, AliveSec: 180, SelfDeaths: 3, Score: 48},
		{ID: "3", StartedAt: now - 800, EndedAt: now - 620, DurationSec: 180, AliveSec: 160, SelfDeaths: 3, Score: 44},
		{ID: "4", StartedAt: now - 500, EndedAt: now - 340, DurationSec: 160, AliveSec: 140, SelfDeaths: 3, Score: 41},
	}
	sumWarn := ComputeSummary(warnRecs)
	if sumWarn.AlertLevel != "warn" || sumWarn.SuggestTier != "conservative" {
		t.Fatalf("expected warn alert & conservative suggestion, got %+v", sumWarn)
	}

	hotRecs := []MatchRecord{
		{ID: "1", StartedAt: now - 2000, EndedAt: now - 1500, DurationSec: 500, Score: 82},
		{ID: "2", StartedAt: now - 1400, EndedAt: now - 900, DurationSec: 500, Score: 86},
		{ID: "3", StartedAt: now - 800, EndedAt: now - 300, DurationSec: 500, Score: 90},
	}
	sumHot := ComputeSummary(hotRecs)
	if sumHot.AlertLevel != "hot" {
		t.Fatalf("expected hot alert, got %+v", sumHot)
	}
}

func TestComputeRuleScoreV2_DroneRecon(t *testing.T) {
	// 1. Light tank parked forward in cover flying scout UAV for 4 min
	baseNoDrone := ComputeRuleScoreV2(MatchInput{
		MapName:       "东欧",
		Vehicle:       "M41A1",
		GroundClass:   "light_tank",
		DurationSec:   600,
		AliveSec:      580,
		MaxLifeSec:    580,
		CombatZoneSec: 500,
		DistanceM:     900,
		SelfDeaths:    0,
	})
	withDrone := ComputeRuleScoreV2(MatchInput{
		MapName:        "东欧",
		Vehicle:        "M41A1",
		GroundClass:    "light_tank",
		DurationSec:    600,
		AliveSec:       580,
		MaxLifeSec:     580,
		CombatZoneSec:  500,
		DistanceM:      900,
		SelfDeaths:     0,
		DroneSec:       240,
		DroneDistanceM: 3200,
	})
	if withDrone.Breakdown.Recon != 5 {
		t.Fatalf("expected Recon=5, got %d", withDrone.Breakdown.Recon)
	}
	if withDrone.Score <= baseNoDrone.Score {
		t.Fatalf("expected drone recon score (%d) > without drone (%d)", withDrone.Score, baseNoDrone.Score)
	}
	hasReconTag := false
	for _, tg := range withDrone.Tags {
		if tg == "recon_eye" {
			hasReconTag = true
		}
	}
	if !hasReconTag {
		t.Fatalf("expected recon_eye tag, got %v", withDrone.Tags)
	}

	// 2. Spawn-parked UAV flying into 3000m combat coverage -> full recon bonus, no low_presence penalty
	spawnAfk := ComputeRuleScoreV2(MatchInput{
		MapName:       "突尼斯",
		Vehicle:       "M41A1",
		DurationSec:   400,
		AliveSec:      380,
		CombatZoneSec: 0,
		DistanceM:     30,
		SelfDeaths:    0,
	})
	if spawnAfk.Breakdown.LowActiveAdj != -8 {
		t.Fatalf("expected pure AFK LowActiveAdj=-8, got %d", spawnAfk.Breakdown.LowActiveAdj)
	}
	spawnDrone := ComputeRuleScoreV2(MatchInput{
		MapName:        "突尼斯",
		Vehicle:        "M41A1",
		DurationSec:    400,
		AliveSec:       380,
		CombatZoneSec:  0,
		DistanceM:      30,
		SelfDeaths:     0,
		DroneSec:       240,
		DroneCombatSec: 220,
		DroneDistanceM: 3000,
	})
	if spawnDrone.Breakdown.Recon != 5 {
		t.Fatalf("expected full Recon=5 when UAV covers 3000m combat zone, got %d", spawnDrone.Breakdown.Recon)
	}
	if spawnDrone.Breakdown.LowActiveAdj != 0 {
		t.Fatalf("expected LowActiveAdj=0 for active 3000m UAV recon, got %d", spawnDrone.Breakdown.LowActiveAdj)
	}
	hasSpawnReconTag := false
	for _, tg := range spawnDrone.Tags {
		if tg == "low_presence" {
			t.Fatalf("did not expect low_presence tag for active UAV recon: %v", spawnDrone.Tags)
		}
		if tg == "recon_eye" {
			hasSpawnReconTag = true
		}
	}
	if !hasSpawnReconTag {
		t.Fatalf("expected recon_eye tag for spawn-launched 3000m UAV, got %v", spawnDrone.Tags)
	}
	if spawnDrone.Score < 75 || spawnDrone.Score <= spawnAfk.Score {
		t.Fatalf("expected spawn 3000m UAV score >= 75 and > AFK (%d), got %d", spawnAfk.Score, spawnDrone.Score)
	}
}

func TestIsGhostMatchInput_FiltersGarbagePreservesValid(t *testing.T) {
	// 1. Exact ghost pattern: 未知地图 / A / alive=2s / dist=0 / deaths=2
	if ghost, reason := IsGhostMatchInput(MatchInput{
		MapName:     "未知地图",
		Vehicle:     "A",
		DurationSec: 23,
		AliveSec:    2,
		DistanceM:   0,
		SelfDeaths:  2,
	}); !ghost {
		t.Fatalf("expected ghost record to be rejected, got ghost=false (reason=%s)", reason)
	}

	// 2. Unknown map + short idle even with valid vehicle (<15s, <50m, no combat)
	if ghost, _ := IsGhostMatchInput(MatchInput{
		MapName:     "未知地图",
		Vehicle:     "M41A1",
		DurationSec: 12,
		AliveSec:    5,
		DistanceM:   0,
	}); !ghost {
		t.Fatalf("expected short unknown-map idle record to be rejected")
	}

	// 3. Normal match on uncataloged "未知地图" (>=15s alive, valid vehicle) MUST be accepted!
	if ghost, reason := IsGhostMatchInput(MatchInput{
		MapName:     "未知地图",
		Vehicle:     "M41A1",
		DurationSec: 180,
		AliveSec:    120,
		DistanceM:   800,
		SelfDeaths:  1,
	}); ghost {
		t.Fatalf("expected real match on 未知地图 to be accepted, got rejected (%s)", reason)
	}

	// 4. Stationary cap-hold on "未知地图" (>=15s alive, 0m move) MUST be accepted!
	if ghost, reason := IsGhostMatchInput(MatchInput{
		MapName:     "未知地图",
		Vehicle:     "RDF",
		DurationSec: 180,
		AliveSec:    165,
		DistanceM:   0,
		SelfDeaths:  0,
	}); ghost {
		t.Fatalf("expected stationary match on 未知地图 to be accepted, got rejected (%s)", reason)
	}

	// 5. Normal stationary cap-hold match (valid map & vehicle, >15s alive, 0m move) MUST be accepted
	if ghost, reason := IsGhostMatchInput(MatchInput{
		MapName:     "北荷兰省 (North Holland)",
		Vehicle:     "RDF",
		DurationSec: 180,
		AliveSec:    165,
		DistanceM:   0,
		SelfDeaths:  0,
	}); ghost {
		t.Fatalf("expected legitimate stationary cap-hold match to be accepted, got rejected (%s)", reason)
	}
}

func TestLegacyHistoryLoadBackwardCompatible(t *testing.T) {
	dir := t.TempDir()
	legacyJSON := `[
  {
    "id": "m_legacy_1",
    "timestamp": 1700000000,
    "map_name": "波兰",
    "vehicle": "M41A1",
    "duration_sec": 420,
    "distance_m": 1800,
    "max_speed_kmh": 54,
    "self_deaths": 1,
    "nearby_ally_losses": 0,
    "strategy_tier": "balanced",
    "score": 76,
    "delta": 0,
    "source": "rule",
    "comment": "legacy record"
  }
]`
	if err := os.WriteFile(filepath.Join(dir, "match_history.json"), []byte(legacyJSON), 0o644); err != nil {
		t.Fatalf("write legacy json failed: %v", err)
	}
	st := NewStore(dir)
	recs, sum := st.GetHistory()
	if len(recs) != 1 || recs[0].ID != "m_legacy_1" || sum.Count != 1 {
		t.Fatalf("expected legacy history load cleanly, got recs=%+v sum=%+v", recs, sum)
	}
	if len(recs[0].TrackPoints) != 0 || len(recs[0].AirEvents) != 0 || recs[0].AirSummary != nil {
		t.Fatalf("expected nil/empty air fields on legacy record")
	}
}

func TestAirEventCollectorAndSummary(t *testing.T) {
	c := NewAirEventCollector()
	t0 := time.Unix(1700002000, 0)

	// Frame 1: loft bomb drop (salvo 1) + high threat enemy fighter inside 3km
	f1 := map[string]any{
		"status":         "active",
		"matched_map_id": "avg_poland",
		"match":          map[string]any{"seq": 1, "started_ts": float64(t0.Unix())},
		"lifecycle":      map[string]any{"match_id": "m_air_1", "sub_mode": "air", "is_uav": false, "self_deaths": 0},
		"map_info":       map[string]any{"map_min": []any{-16000.0, -16000.0}, "map_max": []any{16000.0, 16000.0}},
		"telemetry": map[string]any{
			"altitude_m":  3200.0,
			"ias_kmh":     880.0,
			"tas_kmh":     1020.0,
			"mach":        0.92,
			"g_load":      1.4,
			"heading_deg": 0.0,
		},
		"bombing_guidance": map[string]any{"dive_angle_deg": 18.0},
		"active_bombs": []any{
			map[string]any{"id": 1, "bomb_id": "us_500lb_mk_82_ldgp", "bomb_name": "MK82", "total_flight_sec": 18.4, "fuze_delay_sec": 1.0, "impact_x": 0.5, "impact_y": 0.38},
		},
		"objects": []any{
			map[string]any{"role": "player", "x": 0.5, "y": 0.6},
			map[string]any{"role": "enemy", "type": "aircraft", "icon": "Fighter", "x": 0.5, "y": 0.52}, // ~2.56km ahead
		},
	}
	c.ConsumeFrame(f1, t0)

	// Frame 2 (0.5s later): salvo 2 same bomb -> must merge into 1 bomb_drop event with salvo_count=2
	f2 := map[string]any{
		"status":         "active",
		"matched_map_id": "avg_poland",
		"lifecycle":      map[string]any{"match_id": "m_air_1", "sub_mode": "air", "is_uav": false, "self_deaths": 0},
		"map_info":       f1["map_info"],
		"telemetry":      f1["telemetry"],
		"bombing_guidance": f1["bombing_guidance"],
		"active_bombs": []any{
			map[string]any{"id": 1, "bomb_id": "us_500lb_mk_82_ldgp", "bomb_name": "MK82", "total_flight_sec": 18.4, "fuze_delay_sec": 1.0, "impact_x": 0.5, "impact_y": 0.38},
			map[string]any{"id": 2, "bomb_id": "us_500lb_mk_82_ldgp", "bomb_name": "MK82", "total_flight_sec": 18.4, "fuze_delay_sec": 1.0, "impact_x": 0.5, "impact_y": 0.38},
		},
		"objects": f1["objects"],
	}
	c.ConsumeFrame(f2, t0.Add(500*time.Millisecond))

	// Frame 3-4: low pullup episode (lowest AGL 38m) -> recover climb_mps >= 0
	f3 := map[string]any{
		"status":    "active",
		"lifecycle": map[string]any{"match_id": "m_air_1", "sub_mode": "air", "is_uav": false, "self_deaths": 0},
		"telemetry": map[string]any{
			"altitude_m": 120.0, "true_agl_m": 38.0, "ias_kmh": 1060.0, "mach": 0.94, "g_load": 8.1,
			"climb_mps": -42.0, "pullup_risk": true, "pullup_reason": "ground_dive", "high_g_risk": true,
		},
		"objects": []any{map[string]any{"role": "player", "x": 0.51, "y": 0.45}},
	}
	c.ConsumeFrame(f3, t0.Add(4*time.Second))

	f4 := map[string]any{
		"status":    "active",
		"lifecycle": map[string]any{"match_id": "m_air_1", "sub_mode": "air", "is_uav": false, "self_deaths": 0},
		"telemetry": map[string]any{
			"altitude_m": 140.0, "true_agl_m": 58.0, "ias_kmh": 920.0, "mach": 0.80, "g_load": 3.5,
			"climb_mps": 6.0, "pullup_risk": false, "high_g_risk": false,
		},
		"objects": []any{map[string]any{"role": "player", "x": 0.52, "y": 0.42}},
	}
	c.ConsumeFrame(f4, t0.Add(6*time.Second))

	bundle := c.SnapshotOrConsume("m_air_1")
	if bundle.MapID != "avg_poland" || len(bundle.TrackPoints) < 2 {
		t.Fatalf("expected map_id=avg_poland and >=2 track points, got %+v", bundle)
	}
	if bundle.AirSummary == nil || bundle.AirSummary.BombDrops != 2 || bundle.AirSummary.BombModes["loft"] != 2 {
		t.Fatalf("expected 2 merged loft drops, got summary=%+v", bundle.AirSummary)
	}
	if bundle.AirSummary.PullupCount != 1 || bundle.AirSummary.MinPullupAglM == nil || *bundle.AirSummary.MinPullupAglM != 38.0 {
		t.Fatalf("expected 1 pullup with min AGL 38m, got summary=%+v", bundle.AirSummary)
	}
	if bundle.AirSummary.HighGCount != 1 || bundle.AirSummary.MissileThreatPeaks != 1 {
		t.Fatalf("expected 1 high-G and 1 missile threat peak, got summary=%+v", bundle.AirSummary)
	}
}

func TestEvaluateMatchTitlesAndAIPromptAirContext(t *testing.T) {
	agl := 42.0
	in := MatchInput{
		MapName:     "波兰",
		MapID:       "avg_poland",
		Vehicle:     "fa_18c_late",
		DurationSec: 360,
		AliveSec:    350,
		DistanceM:   45000,
		SelfDeaths:  0,
		AirEvents: []AirCombatEvent{
			{ID: "e1", Type: "bomb_drop", TSec: 120, BombMode: "loft", AltM: 5000, BombName: "MK84", FlightSec: 28.4, SalvoCount: 1, Summary: "仰角甩投 MK84 · 滞空 28.4s"},
			{ID: "e2", Type: "low_pullup", TSec: 210, AglM: &agl, Summary: "擦地拉起 · 最低 AGL 42m"},
		},
		AirSummary: &AirCombatSummary{
			BombDrops:         1,
			BombModes:         map[string]int{"loft": 1},
			MinPullupAglM:     &agl,
			PullupCount:       1,
			MaxGLoad:          7.8,
			MaxIasKmh:         1120,
			MaxMach:           1.04,
			TotalDangerEvents: 1,
		},
	}
	ev := ComputeRuleScoreV2(in)
	titles := EvaluateMatchTitles(in, ev)
	if len(titles) < 2 {
		t.Fatalf("expected 2 air titles, got %+v", titles)
	}
	prompt := buildAIPrompt(in, ev, nil)
	for _, needle := range []string{"【空战专项遥测】", "【关键空战事件时间轴】", "仰角甩投", "擦地拉起", "贴地惊鸿"} {
		if !strings.Contains(prompt, needle) {
			t.Fatalf("expected AI prompt to contain %q, got:\n%s", needle, prompt)
		}
	}

	// Verify classic ground titles still trigger cleanly
	classicIn := MatchInput{
		MapName:            "莱茵河畔",
		Vehicle:            "Tiger II",
		DurationSec:        720,
		AliveSec:           690,
		HoldZoneSec:        220,
		PressureSurviveSec: 160,
		NearbyAllyLosses:   3,
		SelfDeaths:         2,
		DistanceM:          1200,
	}
	classicTitles := EvaluateMatchTitles(classicIn, ComputeRuleScoreV2(classicIn))
	hasGaixia := false
	for _, ct := range classicTitles {
		if ct.ID == "gaixia_siege" || ct.ID == "masu_jieting" {
			hasGaixia = true
		}
	}
	if !hasGaixia {
		t.Fatalf("expected classic ground titles preserved, got %+v", classicTitles)
	}
	_ = json.Marshal
}

func TestEvaluateMatchTitles_HuaihaiAndCaochuan(t *testing.T) {
	// 1. 98分 / 0战损纯顺风碾压局绝不触发「八十万对六十万，优势在我」
	domIn := MatchInput{
		MapName:            "波兰",
		Vehicle:            "Tiger II",
		GroundClass:        "heavy_tank",
		DurationSec:        720,
		AliveSec:           710,
		MaxLifeSec:         710,
		CombatZoneSec:      660,
		HoldZoneSec:        360,
		PressureSurviveSec: 200,
		CapPresenceSec:     120,
		CapFlipNearby:      2,
		PeakCapLead:        2,
		DistanceM:          2400,
		SelfDeaths:         0,
		HudKills:           6,
		HudResult:          "victory",
	}
	domEv := ComputeRuleScoreV2(domIn)
	domTitles := EvaluateMatchTitles(domIn, domEv)
	for _, tt := range domTitles {
		if tt.Name == "八十万对六十万，优势在我" || tt.ID == "huaihai_advantage" || tt.ID == "feishui_advantage" {
			t.Fatalf("0-death dominant win (score=%d) must NOT trigger huaihai_advantage, got %+v", domEv.Score, domTitles)
		}
	}

	// 2. 前期占优（领先据点+高击杀/翻点）但终盘败北或中后期崩盘 -> 准确触发「八十万对六十万，优势在我」
	revIn := MatchInput{
		MapName:          "东欧",
		Vehicle:          "M4A3",
		GroundClass:      "medium_tank",
		DurationSec:      600,
		AliveSec:         420,
		MaxLifeSec:       240,
		CombatZoneSec:    360,
		CapFlipNearby:    1,
		PeakCapLead:      2,
		DistanceM:        1400,
		SelfDeaths:       3,
		NearbyAllyLosses: 3,
		HudKills:         3,
		HudResult:        "defeat",
	}
	revEv := ComputeRuleScoreV2(revIn)
	revTitles := EvaluateMatchTitles(revIn, revEv)
	foundHuaihai := false
	for _, tt := range revTitles {
		if tt.ID == "huaihai_advantage" && tt.Name == "八十万对六十万，优势在我" {
			foundHuaihai = true
			if !strings.Contains(tt.Allusion, "大决战：淮海战役") || strings.Contains(tt.Allusion, "淝水") {
				t.Fatalf("expected Huaihai Campaign allusion, got %q", tt.Allusion)
			}
		}
	}
	if !foundHuaihai {
		t.Fatalf("expected early-lead reversal/defeat match to trigger huaihai_advantage, got %+v", revTitles)
	}

	// 3. RDF 轻坦高压区仅 11s + 侦察无人机 120s 零战损 -> 绝不触发「草船借箭」，应触发「暗渡陈仓 · 哨探奇兵」
	rdfIn := MatchInput{
		MapName:            "北荷兰省",
		Vehicle:            "us_rdf_lt",
		GroundClass:        "light_tank",
		DurationSec:        500,
		AliveSec:           480,
		CombatZoneSec:      320,
		PressureSurviveSec: 11,
		DroneSec:           120,
		DroneDistanceM:     2600,
		DistanceM:          1800,
		SelfDeaths:         0,
	}
	rdfTitles := EvaluateMatchTitles(rdfIn, ComputeRuleScoreV2(rdfIn))
	foundRecon := false
	for _, tt := range rdfTitles {
		if tt.ID == "caochuan_arrows" || tt.Name == "草船借箭" {
			t.Fatalf("light tank with 11s pressure must NOT trigger caochuan_arrows, got %+v", rdfTitles)
		}
		if tt.ID == "recon_anduchencang" {
			foundRecon = true
		}
	}
	if !foundRecon {
		t.Fatalf("expected recon_anduchencang for light tank UAV recon, got %+v", rdfTitles)
	}

	// 4. 重坦前线持续扛压 110s + /hudmsg 受击互动存活 -> 准确触发「草船借箭」
	heavyIn := MatchInput{
		MapName:            "莱茵河畔",
		Vehicle:            "Tiger II",
		GroundClass:        "heavy_tank",
		DurationSec:        650,
		AliveSec:           620,
		CombatZoneSec:      540,
		HoldZoneSec:        260,
		PressureSurviveSec: 110,
		HudHitsTaken:       3,
		NearbyAllyLosses:   2,
		DistanceM:          650,
		SelfDeaths:         0,
	}
	heavyTitles := EvaluateMatchTitles(heavyIn, ComputeRuleScoreV2(heavyIn))
	foundCaochuan := false
	for _, tt := range heavyTitles {
		if tt.ID == "caochuan_arrows" && tt.Name == "草船借箭" {
			foundCaochuan = true
		}
	}
	if !foundCaochuan {
		t.Fatalf("expected heavy tank sustained pressure + hits taken to trigger caochuan_arrows, got %+v", heavyTitles)
	}
}

func TestAirEventCollector_ReconUAVSwitchNoCrossMapLine(t *testing.T) {
	c := NewAirEventCollector()
	t0 := time.Unix(1700003000, 0)

	// Step 1: RDF ground tank moves along (0.20, 0.70) -> (0.24, 0.68)
	for i := 0; i < 3; i++ {
		c.ConsumeFrame(map[string]any{
			"status":    "active",
			"match":     map[string]any{"seq": 10, "started_ts": float64(t0.Unix())},
			"lifecycle": map[string]any{"match_id": "m_uav_1", "sub_mode": "ground", "is_uav": false, "self_deaths": 0},
			"telemetry": map[string]any{"vehicle_type": "us_rdf_lt", "altitude_m": 12.0, "speed_kmh": 42.0},
			"objects":   []any{map[string]any{"role": "player", "x": 0.20 + float64(i)*0.02, "y": 0.70 - float64(i)*0.01}},
		}, t0.Add(time.Duration(i*2)*time.Second))
	}

	// Step 2: Switch to recon UAV flying far across map (0.85, 0.15) -> must be excluded from base track
	c.ConsumeFrame(map[string]any{
		"status":    "active",
		"lifecycle": map[string]any{"match_id": "m_uav_1", "sub_mode": "air", "is_uav": true, "is_recon_uav": true, "uav_kind": "recon_uav", "self_deaths": 0},
		"telemetry": map[string]any{"vehicle_type": "dummy_plane", "altitude_m": 420.0, "ias_kmh": 115.0},
		"objects":   []any{map[string]any{"role": "player", "x": 0.85, "y": 0.15}},
	}, t0.Add(8*time.Second))

	// Step 3: Unmarked 1-frame high-alt/high-speed teleport spike (0.88, 0.12) -> dropped by physical speed guard
	c.ConsumeFrame(map[string]any{
		"status":    "active",
		"lifecycle": map[string]any{"match_id": "m_uav_1", "sub_mode": "ground", "is_uav": false, "self_deaths": 0},
		"telemetry": map[string]any{"vehicle_type": "us_rdf_lt", "altitude_m": 380.0, "ias_kmh": 120.0},
		"objects":   []any{map[string]any{"role": "player", "x": 0.88, "y": 0.12}},
	}, t0.Add(9*time.Second))

	// Step 4: Return to tank at (0.25, 0.67)
	c.ConsumeFrame(map[string]any{
		"status":    "active",
		"lifecycle": map[string]any{"match_id": "m_uav_1", "sub_mode": "ground", "is_uav": false, "self_deaths": 0},
		"telemetry": map[string]any{"vehicle_type": "us_rdf_lt", "altitude_m": 12.0, "speed_kmh": 30.0},
		"objects":   []any{map[string]any{"role": "player", "x": 0.25, "y": 0.67}},
	}, t0.Add(11*time.Second))

	// Step 5: Death & respawn at (0.12, 0.88) -> must mark SegmentBreak = true
	c.ConsumeFrame(map[string]any{
		"status":    "active",
		"lifecycle": map[string]any{"match_id": "m_uav_1", "sub_mode": "ground", "is_uav": false, "self_deaths": 1},
		"telemetry": map[string]any{"vehicle_type": "us_rdf_lt", "altitude_m": 10.0, "speed_kmh": 20.0},
		"objects":   []any{map[string]any{"role": "player", "x": 0.12, "y": 0.88}},
	}, t0.Add(15*time.Second))

	bundle := c.SnapshotOrConsume("m_uav_1")
	if len(bundle.TrackPoints) != 5 {
		t.Fatalf("expected 5 ground points (UAV frames excluded), got %d (%+v)", len(bundle.TrackPoints), bundle.TrackPoints)
	}
	for _, pt := range bundle.TrackPoints {
		if pt.X > 0.5 || pt.Y < 0.5 {
			t.Fatalf("UAV coordinate leaked into ground track: %+v", pt)
		}
	}
	if !bundle.TrackPoints[4].SegmentBreak {
		t.Fatalf("expected SegmentBreak=true after respawn jump, got %+v", bundle.TrackPoints[4])
	}
}
