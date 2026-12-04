package history

import (
	"os"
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
