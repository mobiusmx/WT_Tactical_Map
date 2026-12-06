package intel

import (
	"testing"
	"time"
)

func TestParseHudDamage_MultilingualAndComplexNames(t *testing.T) {
	cases := []struct {
		name        string
		item        HudItem
		wantKind    ParsedEventKind
		wantKiller  string
		wantKVeh    string
		wantVictim  string
		wantVVeh    string
		wantKAir    bool
		wantVAir    bool
	}{
		{
			name:       "CN squad tag and nested parens",
			item:       HudItem{ID: 1, Msg: "[ABC] Hans_Mueller (Tiger II (H)) 摧毁了 =MOD= Ivan_99 (M4A3 (76) W)", Enemy: true},
			wantKind:   EventEnemyKillAlly,
			wantKiller: "[ABC] Hans_Mueller",
			wantKVeh:   "Tiger II (H)",
			wantVictim: "=MOD= Ivan_99",
			wantVVeh:   "M4A3 (76) W",
		},
		{
			name:       "EN shot down with slash vehicle and PUA icon",
			item:       HudItem{ID: 2, Msg: "▃Ace Pilot (F/A-18C (Late)) shot down Wingman (MiG-29SMT)", Enemy: true},
			wantKind:   EventEnemyKillAlly,
			wantKiller: "▃Ace Pilot",
			wantKVeh:   "F/A-18C (Late)",
			wantVictim: "Wingman",
			wantVVeh:   "MiG-29SMT",
			wantKAir:   true,
			wantVAir:   true,
		},
		{
			name:       "CN ally kill enemy with slash armored car",
			item:       HudItem{ID: 3, Msg: "Friendly_1 (T-34-85) 击毁了 [XYZ] Scout (Sd.Kfz. 234/2)", Enemy: false},
			wantKind:   EventUnknown,
			wantKiller: "Friendly_1",
			wantKVeh:   "T-34-85",
			wantVictim: "[XYZ] Scout",
			wantVVeh:   "Sd.Kfz. 234/2",
		},
		{
			name:       "EN severely damaged",
			item:       HudItem{ID: 4, Msg: "Sniper_01 (Panther A) severely damaged Ally_Tank (IS-2)", Enemy: true},
			wantKind:   EventEnemyDamageAlly,
			wantKiller: "Sniper_01",
			wantKVeh:   "Panther A",
			wantVictim: "Ally_Tank",
			wantVVeh:   "IS-2",
		},
		{
			name:       "CN passive self death",
			item:       HudItem{ID: 5, Msg: "你被 [GHOST] Bomber (P-47D-25) 击毁", Enemy: true},
			wantKind:   EventEnemyKillAlly,
			wantKiller: "[GHOST] Bomber",
			wantKVeh:   "P-47D-25",
			wantVictim: "Me",
			wantKAir:   true,
		},
		{
			name:       "EN enemy crashed",
			item:       HudItem{ID: 6, Msg: "EnemyPilot (Bf 109 G-6) crashed.", Enemy: true},
			wantKind:   EventEnemyCrash,
			wantVictim: "EnemyPilot",
			wantVVeh:   "Bf 109 G-6",
			wantVAir:   true,
		},
		{
			name:       "Ground blacklist SU-152 vs Air Su-25",
			item:       HudItem{ID: 7, Msg: "Gunner (SU-152) 击毁了 Target (Panzer IV)", Enemy: true},
			wantKind:   EventEnemyKillAlly,
			wantKiller: "Gunner",
			wantKVeh:   "SU-152",
			wantVictim: "Target",
			wantVVeh:   "Panzer IV",
			wantKAir:   false,
		},
		{
			name:       "CN real hudmsg without 了 and faction prefix symbols",
			item:       HudItem{ID: 8, Msg: "[123] 摧毁者　(▂Tiger II (H)) 摧毁 PlayerB (␗M4A3 (76) W)", Enemy: false},
			wantKind:   EventUnknown,
			wantKiller: "[123] 摧毁者",
			wantKVeh:   "Tiger II (H)",
			wantVictim: "PlayerB",
			wantVVeh:   "M4A3 (76) W",
		},
		{
			name:       "CN zero-space verb without 了",
			item:       HudItem{ID: 9, Msg: "Ace_Pilot(▄P-47D-25)击落Wingman(▀Yak-3)", Enemy: false},
			wantKind:   EventUnknown,
			wantKiller: "Ace_Pilot",
			wantKVeh:   "P-47D-25",
			wantVictim: "Wingman",
			wantVVeh:   "Yak-3",
			wantKAir:   true,
			wantVAir:   true,
		},
		{
			name:       "CN severe damage without 了",
			item:       HudItem{ID: 10, Msg: "Sniper_01 (Panther A) 重创 Ally_2 (IS-2)", Enemy: false},
			wantKind:   EventUnknown,
			wantKiller: "Sniper_01",
			wantKVeh:   "Panther A",
			wantVictim: "Ally_2",
			wantVVeh:   "IS-2",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ev := ParseHudDamage(tc.item, "Me", nil)
			if ev.Kind != tc.wantKind {
				t.Fatalf("kind=%s, want %s (raw=%q)", ev.Kind, tc.wantKind, tc.item.Msg)
			}
			if tc.wantKiller != "" && ev.KillerName != tc.wantKiller {
				t.Fatalf("killer=%q, want %q", ev.KillerName, tc.wantKiller)
			}
			if tc.wantKVeh != "" && ev.KillerVehicle != tc.wantKVeh {
				t.Fatalf("killerVeh=%q, want %q", ev.KillerVehicle, tc.wantKVeh)
			}
			if tc.wantVictim != "" && ev.VictimName != tc.wantVictim {
				t.Fatalf("victim=%q, want %q", ev.VictimName, tc.wantVictim)
			}
			if tc.wantVVeh != "" && ev.VictimVehicle != tc.wantVVeh {
				t.Fatalf("victimVeh=%q, want %q", ev.VictimVehicle, tc.wantVVeh)
			}
			if ev.KillerIsAir != tc.wantKAir {
				t.Fatalf("killerIsAir=%v, want %v (veh=%q)", ev.KillerIsAir, tc.wantKAir, ev.KillerVehicle)
			}
			if tc.wantVAir != tc.wantVAir {
				t.Fatalf("victimIsAir=%v, want %v", ev.VictimIsAir, tc.wantVAir)
			}
		})
	}
}

func makeAlly(x, y float64, icon string) map[string]any {
	return map[string]any{
		"role": "ally",
		"type": "ground_model",
		"icon": icon,
		"x":    x,
		"y":    y,
	}
}

func TestTracker_SingleKill_TripleKillChain_AndDeathExtinguish(t *testing.T) {
	tr := NewTracker(nil)
	mi := map[string]any{"valid": true, "map_min": []float64{-1024, -1024}, "map_max": []float64{1024, 1024}}
	base := time.Unix(1700000000, 0)

	a1 := makeAlly(0.25, 0.60, "MediumTank")
	a2 := makeAlly(0.24, 0.45, "MediumTank")
	a3 := makeAlly(0.28, 0.32, "HeavyTank")
	a4 := makeAlly(0.65, 0.70, "LightTank")

	// 4 frames with all 4 allies present
	for i := 0; i < 4; i++ {
		tr.Step(FrameInput{
			Now:     base.Add(time.Duration(i*150) * time.Millisecond),
			MatchID: "m1",
			InMatch: true,
			MapInfo: mi,
			Objects: []map[string]any{a1, a2, a3, a4},
		})
	}

	// Kill #1: a1 disappears for 3 frames -> hudmsg arrives
	for i := 0; i < 3; i++ {
		var dmg []HudItem
		if i == 2 {
			dmg = []HudItem{{ID: 10, Msg: "[GHOST] Hans (Tiger II (H)) 摧毁了 Ally1 (M4A3 (76) W)", Enemy: true}}
		}
		tr.Step(FrameInput{
			Now:       base.Add(time.Duration(600+i*150) * time.Millisecond),
			MatchID:   "m1",
			InMatch:   true,
			MapInfo:   mi,
			Objects:   []map[string]any{a2, a3, a4},
			HudDamage: dmg,
		})
	}

	snap := tr.Snapshot(base.Add(1 * time.Second))
	if len(snap.Enemies) != 1 {
		t.Fatalf("expected 1 enemy, got %d", len(snap.Enemies))
	}
	e := snap.Enemies[0]
	if !e.IsAlive || e.IsAirUnit || e.Kills != 1 || len(e.KillChain) != 1 {
		t.Fatalf("unexpected enemy state after 1st kill: %+v", e)
	}
	if e.KillChain[0].Confidence != "high" || e.KillChain[0].X != 0.25 {
		t.Fatalf("expected high confidence at (0.25,0.60), got %+v", e.KillChain[0])
	}

	// Kill #2 (hudmsg arrives 300ms BEFORE disappearance finishes -> pending backfill!)
	tr.Step(FrameInput{
		Now:       base.Add(2000 * time.Millisecond),
		MatchID:   "m1",
		InMatch:   true,
		MapInfo:   mi,
		Objects:   []map[string]any{a3, a4},
		HudDamage: []HudItem{{ID: 11, Msg: "[GHOST] Hans (Tiger II (H)) destroyed Ally2 (T-34-85)", Enemy: true}},
	})
	for i := 1; i <= 2; i++ {
		tr.Step(FrameInput{
			Now:     base.Add(time.Duration(2000+i*150) * time.Millisecond),
			MatchID: "m1",
			InMatch: true,
			MapInfo: mi,
			Objects: []map[string]any{a3, a4},
		})
	}

	// Kill #3 + spotted enemy dot nearby
	spotted := map[string]any{"role": "enemy", "type": "ground_model", "x": 0.22, "y": 0.29, "blink": 1, "scouted": true}
	for i := 0; i < 3; i++ {
		var dmg []HudItem
		if i == 2 {
			dmg = []HudItem{{ID: 12, Msg: "[GHOST] Hans (Tiger II (H)) 击毁了 Ally3 (IS-2)", Enemy: true}}
		}
		tr.Step(FrameInput{
			Now:       base.Add(time.Duration(3200+i*150) * time.Millisecond),
			MatchID:   "m1",
			InMatch:   true,
			MapInfo:   mi,
			Objects:   []map[string]any{a4, spotted},
			HudDamage: dmg,
		})
	}

	snap = tr.Snapshot(base.Add(3600 * time.Millisecond))
	e = snap.Enemies[0]
	if e.Kills != 3 || e.CurrentLifeKills != 3 || len(e.KillChain) != 3 {
		t.Fatalf("expected 3-kill chain, got kills=%d life=%d chain=%d", e.Kills, e.CurrentLifeKills, len(e.KillChain))
	}
	if e.LastSpottedRef == nil {
		t.Fatalf("expected LastSpottedRef recorded near kill #3")
	}

	// Ally kills Hans -> active KillChain must immediately extinguish, HistoryKillChain preserved
	tr.Step(FrameInput{
		Now:       base.Add(4500 * time.Millisecond),
		MatchID:   "m1",
		InMatch:   true,
		MapInfo:   mi,
		Objects:   []map[string]any{a4},
		HudDamage: []HudItem{{ID: 13, Msg: "Hero (M18) destroyed [GHOST] Hans (Tiger II (H))", Enemy: false}},
	})

	snap = tr.Snapshot(base.Add(4600 * time.Millisecond))
	e = snap.Enemies[0]
	if e.IsAlive || e.Deaths != 1 || len(e.KillChain) != 0 || len(e.HistoryKillChain) != 3 {
		t.Fatalf("expected dead enemy with extinguished active chain and 3 history nodes, got %+v", e)
	}
}

func TestTracker_MultiLossAmbiguity_AndConvergence(t *testing.T) {
	tr := NewTracker(nil)
	mi := map[string]any{"valid": true, "map_min": []float64{-1024, -1024}, "map_max": []float64{1024, 1024}}
	base := time.Unix(1700001000, 0)

	left1 := makeAlly(0.20, 0.30, "MediumTank")
	right1 := makeAlly(0.80, 0.80, "MediumTank")
	left2 := makeAlly(0.22, 0.33, "HeavyTank")
	stay := makeAlly(0.50, 0.50, "LightTank")

	for i := 0; i < 4; i++ {
		tr.Step(FrameInput{
			Now:     base.Add(time.Duration(i*150) * time.Millisecond),
			MatchID: "m2",
			InMatch: true,
			MapInfo: mi,
			Objects: []map[string]any{left1, right1, left2, stay},
		})
	}

	// left1 and right1 disappear at the exact same moment, only 1 kill message arrives -> low confidence
	for i := 0; i < 3; i++ {
		var dmg []HudItem
		if i == 2 {
			dmg = []HudItem{{ID: 20, Msg: "Bomber_X (Pe-8) 摧毁了 VictimA (T-34)", Enemy: true}}
		}
		tr.Step(FrameInput{
			Now:       base.Add(time.Duration(600+i*150) * time.Millisecond),
			MatchID:   "m2",
			InMatch:   true,
			MapInfo:   mi,
			Objects:   []map[string]any{left2, stay},
			HudDamage: dmg,
		})
	}

	snap := tr.Snapshot(base.Add(1 * time.Second))
	if len(snap.Enemies) != 1 || len(snap.Enemies[0].KillChain) != 1 {
		t.Fatalf("expected 1 kill node, got %+v", snap.Enemies)
	}
	if snap.Enemies[0].KillChain[0].Confidence != "low" {
		t.Fatalf("expected low confidence on ambiguous multi-loss, got %s", snap.Enemies[0].KillChain[0].Confidence)
	}

	// Keep left2 alive at 3700ms before it disappears at 4000ms
	tr.Step(FrameInput{
		Now:     base.Add(3700 * time.Millisecond),
		MatchID: "m2",
		InMatch: true,
		MapInfo: mi,
		Objects: []map[string]any{left2, stay},
	})

	// Next kill by Bomber_X at left2 (0.22, 0.33) -> converges prior low node to left1 (0.20, 0.30)
	for i := 0; i < 3; i++ {
		var dmg []HudItem
		if i == 2 {
			dmg = []HudItem{{ID: 21, Msg: "Bomber_X (Pe-8) 摧毁了 VictimB (IS-2)", Enemy: true}}
		}
		tr.Step(FrameInput{
			Now:       base.Add(time.Duration(4000+i*150) * time.Millisecond),
			MatchID:   "m2",
			InMatch:   true,
			MapInfo:   mi,
			Objects:   []map[string]any{stay},
			HudDamage: dmg,
		})
	}

	snap = tr.Snapshot(base.Add(4500 * time.Millisecond))
	n0 := snap.Enemies[0].KillChain[0]
	if n0.Confidence != "converged" || n0.X != 0.20 || n0.Y != 0.30 {
		t.Fatalf("expected converged node at (0.20,0.30), got %+v", n0)
	}
}

func TestTracker_AirPrioritySorting_SwitchAndReset(t *testing.T) {
	tr := NewTracker(nil)
	mi := map[string]any{"valid": true}
	base := time.Unix(1700002000, 0)

	tr.Step(FrameInput{
		Now:     base,
		MatchID: "m3",
		InMatch: true,
		MapInfo: mi,
		HudDamage: []HudItem{
			{ID: 1, Msg: "TankAce (Tiger II (H)) destroyed A1 (M4)", Enemy: true},
			{ID: 2, Msg: "TankAce (Tiger II (H)) destroyed A2 (M4)", Enemy: true},
			{ID: 3, Msg: "Ally1 (M18) destroyed PilotBob (Panther A)", Enemy: false},
			{ID: 4, Msg: "PilotBob (P-47D) 摧毁了 A3 (T-34)", Enemy: true},
		},
	})

	snap := tr.Snapshot(base.Add(100 * time.Millisecond))
	if len(snap.Enemies) != 2 {
		t.Fatalf("expected 2 enemies, got %d", len(snap.Enemies))
	}
	// Alive air unit must rank #1 ahead of 2-kill ground unit
	if snap.Enemies[0].Name != "PilotBob" || !snap.Enemies[0].IsAirUnit || !snap.Enemies[0].IsAlive {
		t.Fatalf("expected PilotBob air threat first, got %+v", snap.Enemies[0])
	}
	if len(snap.Enemies[0].VehiclesHistory) != 2 || snap.Enemies[0].VehiclesHistory[0] != "Panther A" || snap.Enemies[0].VehiclesHistory[1] != "P-47D" {
		t.Fatalf("expected vehicle history [Panther A, P-47D], got %+v", snap.Enemies[0].VehiclesHistory)
	}

	// Toggle off -> skips Step & returns disabled empty snapshot
	tr.SetEnabled(false)
	snapOff := tr.Snapshot(base.Add(200 * time.Millisecond))
	if snapOff.Enabled || len(snapOff.Enemies) != 0 {
		t.Fatalf("expected disabled empty snapshot, got %+v", snapOff)
	}

	// Re-enable & Reset -> clean slate
	tr.SetEnabled(true)
	tr.Reset()
	snapReset := tr.Snapshot(base.Add(300 * time.Millisecond))
	if len(snapReset.Enemies) != 0 {
		t.Fatalf("expected empty enemies after Reset, got %d", len(snapReset.Enemies))
	}
}

func TestMockScenario_KillChainAndAirGroundMatch(t *testing.T) {
	tr := NewTracker(nil)
	cur := time.Unix(1700003000, 0)
	waitFn := func(d time.Duration) bool {
		cur = cur.Add(d)
		return true
	}
	nowFn := func() time.Time {
		return cur
	}

	stages := make(map[int]IntelSnapshot)
	RunScenarioWithClock(nil, tr, waitFn, nowFn, nil, func(stage int, snap IntelSnapshot) {
		stages[stage] = snap
	})

	// Stage 3: Tiger II (H) has 3 distinct killChain nodes + LastSpottedRef
	s3, ok := stages[3]
	if !ok || len(s3.Enemies) != 1 {
		t.Fatalf("stage 3 expected 1 enemy, got %+v", s3)
	}
	tiger := s3.Enemies[0]
	if len(tiger.KillChain) != 3 {
		t.Fatalf("stage 3 expected Tiger II (H) KillChain len=3, got %d (%+v)", len(tiger.KillChain), tiger.KillChain)
	}
	wantCoords := [][2]float64{{0.26, 0.58}, {0.24, 0.44}, {0.29, 0.31}}
	for i, w := range wantCoords {
		if tiger.KillChain[i].X != w[0] || tiger.KillChain[i].Y != w[1] {
			t.Fatalf("stage 3 node[%d]=(%.2f,%.2f), want (%.2f,%.2f)", i, tiger.KillChain[i].X, tiger.KillChain[i].Y, w[0], w[1])
		}
	}
	if tiger.LastSpottedRef == nil || tiger.LastSpottedRef.X != 0.22 || tiger.LastSpottedRef.Y != 0.28 {
		t.Fatalf("stage 3 expected LastSpottedRef at (0.22,0.28), got %+v", tiger.LastSpottedRef)
	}

	// Stage 4: P-47D kills ground Ally_Four -> ranked #1 air threat with 1 killChain node at (0.52, 0.48)
	s4, ok := stages[4]
	if !ok || len(s4.Enemies) != 2 {
		t.Fatalf("stage 4 expected 2 enemies, got %+v", s4)
	}
	p47 := s4.Enemies[0]
	if p47.Name != "Ace_Viper" || !p47.IsAirUnit || !p47.IsAlive {
		t.Fatalf("stage 4 expected Ace_Viper P-47D ranked #1 alive air threat, got %+v", p47)
	}
	if len(p47.KillChain) != 1 || p47.KillChain[0].X != 0.52 || p47.KillChain[0].Y != 0.48 {
		t.Fatalf("stage 4 expected P-47D KillChain len=1 at (0.52,0.48), got %+v", p47.KillChain)
	}

	// Stage 5: Tiger II (H) dies -> active KillChain cleared, HistoryKillChain=3 preserved
	s5, ok := stages[5]
	if !ok || len(s5.Enemies) != 2 {
		t.Fatalf("stage 5 expected 2 enemies, got %+v", s5)
	}
	var deadTiger *EnemyRecord
	for i := range s5.Enemies {
		if s5.Enemies[i].CurrentVehicle == "Tiger II (H)" {
			deadTiger = &s5.Enemies[i]
			break
		}
	}
	if deadTiger == nil || deadTiger.IsAlive || len(deadTiger.KillChain) != 0 || len(deadTiger.HistoryKillChain) != 3 {
		t.Fatalf("stage 5 expected dead Tiger II (H) with 0 active chain and 3 history nodes, got %+v", deadTiger)
	}
}

func TestTracker_CrossDomainFallback(t *testing.T) {
	tr := NewTracker(nil)
	mi := map[string]any{"valid": true, "map_min": []float64{-1024, -1024}, "map_max": []float64{1024, 1024}}
	base := time.Unix(1700004000, 0)

	groundAlly := makeAlly(0.41, 0.55, "MediumTank")
	stay := makeAlly(0.75, 0.75, "LightTank")
	for i := 0; i < 4; i++ {
		tr.Step(FrameInput{
			Now:     base.Add(time.Duration(i*150) * time.Millisecond),
			MatchID: "m_fb",
			InMatch: true,
			MapInfo: mi,
			Objects: []map[string]any{groundAlly, stay},
		})
	}
	for i := 0; i < 3; i++ {
		var dmg []HudItem
		if i == 2 {
			// Enemy plane shoots down an unknown/misclassified vehicle label
			dmg = []HudItem{{ID: 50, Msg: "SkyAce (P-47D) 击落了 GroundBuddy (UnknownTarget)", Enemy: true}}
		}
		tr.Step(FrameInput{
			Now:       base.Add(time.Duration(600+i*150) * time.Millisecond),
			MatchID:   "m_fb",
			InMatch:   true,
			MapInfo:   mi,
			Objects:   []map[string]any{stay},
			HudDamage: dmg,
		})
	}
	snap := tr.Snapshot(base.Add(1200 * time.Millisecond))
	if len(snap.Enemies) != 1 || len(snap.Enemies[0].KillChain) != 1 {
		t.Fatalf("expected cross-domain fallback match, got %+v", snap.Enemies)
	}
	if snap.Enemies[0].KillChain[0].X != 0.41 || snap.Enemies[0].KillChain[0].Y != 0.55 {
		t.Fatalf("unexpected coords: %+v", snap.Enemies[0].KillChain[0])
	}
}

func TestTracker_ZeroPrior_BlueDotSeed_SnowballAndBackfill(t *testing.T) {
	tr := NewTracker(nil)
	mi := map[string]any{"valid": true, "map_min": []float64{-1024, -1024}, "map_max": []float64{1024, 1024}}
	base := time.Unix(1700005000, 0)

	// Zero prior: ConfiguredOwner="", all HudItem.Enemy == false, no prior faction sets.
	// 1) Two early kills happen before any blue dot disappears -> buffered in pendingEvents:
	//    - Event 1: EnemyA (Tiger II (H)) 摧毁 FriendX (M4A1)
	//    - Event 2: FriendY (T-34-85) 击毁 EnemyB (Panther A)
	// Neither has faction yet!
	ally1 := makeAlly(0.32, 0.48, "MediumTank")
	ally2 := makeAlly(0.68, 0.72, "LightTank")
	for i := 0; i < 4; i++ {
		var dmg []HudItem
		if i == 1 {
			dmg = []HudItem{{ID: 101, Msg: "EnemyA (▂Tiger II (H)) 摧毁 FriendX (M4A1)", Enemy: false}}
		} else if i == 2 {
			dmg = []HudItem{{ID: 102, Msg: "FriendY (T-34-85) 击毁 EnemyB (Panther A)", Enemy: false}}
		}
		tr.Step(FrameInput{
			Now:       base.Add(time.Duration(i*150) * time.Millisecond),
			MatchID:   "m_zero",
			InMatch:   true,
			MapInfo:   mi,
			Objects:   []map[string]any{ally1, ally2},
			HudDamage: dmg,
		})
	}

	diag := tr.Diagnostics()
	if diag.RawDmgReceived != 2 || diag.ParsedEvents != 2 || diag.PendingEventsCount != 2 {
		t.Fatalf("expected 2 buffered pending events before seed, got %+v", diag)
	}

	// 2) Blue dot ally1 disappears! Event 3 arrives: EnemyA (Tiger II (H)) 击毁 FriendY (T-34-85)
	//    -> Blue-dot seed establishes FriendY=friendly, EnemyA=enemy!
	//    -> Chronological backfill immediately resolves:
	//       Event 1 (EnemyA is enemy -> FriendX is friendly, EnemyA +1 kill)
	//       Event 2 (FriendY is friendly -> EnemyB is enemy, EnemyB dead)
	for i := 0; i < 3; i++ {
		var dmg []HudItem
		if i == 2 {
			dmg = []HudItem{{ID: 103, Msg: "EnemyA (▂Tiger II (H)) 击毁 FriendY (T-34-85)", Enemy: false}}
		}
		tr.Step(FrameInput{
			Now:       base.Add(time.Duration(600+i*150) * time.Millisecond),
			MatchID:   "m_zero",
			InMatch:   true,
			MapInfo:   mi,
			Objects:   []map[string]any{ally2},
			HudDamage: dmg,
		})
	}

	snap := tr.Snapshot(base.Add(1100 * time.Millisecond))
	if len(snap.Enemies) != 2 {
		t.Fatalf("expected 2 enemies after snowball backfill, got %d (%+v)", len(snap.Enemies), snap.Enemies)
	}
	// EnemyA should be alive with 2 kills and 1 anchored killChain node at (0.32, 0.48)
	var enemyA, enemyB *EnemyRecord
	for i := range snap.Enemies {
		switch snap.Enemies[i].Name {
		case "EnemyA":
			enemyA = &snap.Enemies[i]
		case "EnemyB":
			enemyB = &snap.Enemies[i]
		}
	}
	if enemyA == nil || !enemyA.IsAlive || enemyA.Kills != 2 || enemyA.CurrentVehicle != "Tiger II (H)" {
		t.Fatalf("unexpected EnemyA after backfill: %+v", enemyA)
	}
	if len(enemyA.KillChain) != 1 || enemyA.KillChain[0].X != 0.32 || enemyA.KillChain[0].Y != 0.48 {
		t.Fatalf("expected EnemyA KillChain anchored at (0.32,0.48), got %+v", enemyA.KillChain)
	}
	if enemyB == nil || enemyB.IsAlive || enemyB.Deaths != 1 || enemyB.CurrentVehicle != "Panther A" {
		t.Fatalf("expected EnemyB dead via FriendY snowball backfill, got %+v", enemyB)
	}

	diagAfter := tr.Diagnostics()
	if diagAfter.PendingEventsCount != 0 || diagAfter.KnownEnemiesCount != 2 || diagAfter.KnownFriendliesCount != 2 {
		t.Fatalf("unexpected diagnostics after backfill: %+v", diagAfter)
	}
}

func TestTracker_SelfDeathSeed_NoPlayerName(t *testing.T) {
	tr := NewTracker(nil)
	mi := map[string]any{"valid": true, "map_min": []float64{-1024, -1024}, "map_max": []float64{1024, 1024}}
	base := time.Unix(1700006000, 0)

	player := map[string]any{"role": "player", "type": "ground_model", "icon": "Player", "x": 0.44, "y": 0.62}
	stay := makeAlly(0.70, 0.70, "LightTank")

	for i := 0; i < 4; i++ {
		tr.Step(FrameInput{
			Now:     base.Add(time.Duration(i*150) * time.Millisecond),
			MatchID: "m_self",
			InMatch: true,
			MapInfo: mi,
			Objects: []map[string]any{player, stay},
		})
	}

	// Player dies without ConfiguredOwner and Enemy=false in hudmsg, SelfDeathCount increments
	for i := 0; i < 3; i++ {
		var dmg []HudItem
		var sd int
		if i == 2 {
			sd = 1
			dmg = []HudItem{{ID: 201, Msg: "SniperBoss (▄Leopard I) 摧毁 SomeLocalPlayer (M60)", Enemy: false}}
		}
		tr.Step(FrameInput{
			Now:            base.Add(time.Duration(600+i*150) * time.Millisecond),
			MatchID:        "m_self",
			InMatch:        true,
			MapInfo:        mi,
			Objects:        []map[string]any{stay},
			HudDamage:      dmg,
			SelfDeathCount: sd,
		})
	}

	snap := tr.Snapshot(base.Add(1100 * time.Millisecond))
	if len(snap.Enemies) != 1 || snap.Enemies[0].Name != "SniperBoss" || snap.Enemies[0].CurrentVehicle != "Leopard I" {
		t.Fatalf("expected SniperBoss seeded by self death, got %+v", snap.Enemies)
	}
	if len(snap.Enemies[0].KillChain) != 1 || snap.Enemies[0].KillChain[0].X != 0.44 || snap.Enemies[0].KillChain[0].Y != 0.62 {
		t.Fatalf("expected kill anchored at player pos (0.44,0.62), got %+v", snap.Enemies[0].KillChain)
	}
}

func TestParseHudDamage_ArrowWeaponPUAAndChinesePassive(t *testing.T) {
	cases := []struct {
		name       string
		item       HudItem
		wantAction ParsedActionKind
		wantKiller string
		wantKVeh   string
		wantWeapon string
		wantVictim string
		wantVVeh   string
		wantKAir   bool
	}{
		{
			name:       "Real CN arrow with shell and Chinese tank parens",
			item:       HudItem{ID: 301, Msg: "倔乡胡 (M7) -> M61 -> wczhendezhishila (四号坦克 H 型)", Enemy: false},
			wantAction: ActionKill,
			wantKiller: "倔乡胡",
			wantKVeh:   "M7",
			wantWeapon: "M61",
			wantVictim: "wczhendezhishila",
			wantVVeh:   "四号坦克 H 型",
		},
		{
			name:       "Unicode arrow with NBSP and fullwidth parens",
			item:       HudItem{ID: 302, Msg: "倔乡胡\u00a0（M7）\u3000→\u3000wczhendezhishila（四号坦克 H 型）", Enemy: false},
			wantAction: ActionKill,
			wantKiller: "倔乡胡",
			wantKVeh:   "M7",
			wantVictim: "wczhendezhishila",
			wantVVeh:   "四号坦克 H 型",
		},
		{
			name:       "PUA weapon icon divider between two vehicle actors",
			item:       HudItem{ID: 303, Msg: "AceKiller (Tiger II (H)) \ue012 PzGr 39/43  TargetAlly (T-34-85)", Enemy: false},
			wantAction: ActionKill,
			wantKiller: "AceKiller",
			wantKVeh:   "Tiger II (H)",
			wantVictim: "TargetAlly",
			wantVVeh:   "T-34-85",
		},
		{
			name:       "icon/hud_msg_mp_dmg divider",
			item:       HudItem{ID: 304, Msg: "PilotA (F-16C) icon/hud_msg_mp_dmg/aim9m VictimB (MiG-29)", Enemy: false},
			wantAction: ActionKill,
			wantKiller: "PilotA",
			wantKVeh:   "F-16C",
			wantWeapon: "icon/hud_msg_mp_dmg/aim9m",
			wantVictim: "VictimB",
			wantVVeh:   "MiG-29",
			wantKAir:   true,
		},
		{
			name:       "Generalized CN passive kill",
			item:       HudItem{ID: 305, Msg: "wczhendezhishila (四号坦克 H 型) 被 倔乡胡 (M7) 击毁", Enemy: false},
			wantAction: ActionKill,
			wantKiller: "倔乡胡",
			wantKVeh:   "M7",
			wantVictim: "wczhendezhishila",
			wantVVeh:   "四号坦克 H 型",
		},
		{
			name:       "CN 对...造成了致命伤害",
			item:       HudItem{ID: 306, Msg: "倔乡胡 (M7) 对 wczhendezhishila (四号坦克 H 型) 造成了致命伤害", Enemy: false},
			wantAction: ActionDamage,
			wantKiller: "倔乡胡",
			wantKVeh:   "M7",
			wantVictim: "wczhendezhishila",
			wantVVeh:   "四号坦克 H 型",
		},
		{
			name:       "CN 使...着火",
			item:       HudItem{ID: 307, Msg: "倔乡胡 (M7) 使 wczhendezhishila (四号坦克 H 型) 着火", Enemy: false},
			wantAction: ActionDamage,
			wantKiller: "倔乡胡",
			wantKVeh:   "M7",
			wantVictim: "wczhendezhishila",
			wantVVeh:   "四号坦克 H 型",
		},
		{
			name:       "CN 将...击毁",
			item:       HudItem{ID: 308, Msg: "倔乡胡 (M7) 将 wczhendezhishila (四号坦克 H 型) 击毁", Enemy: false},
			wantAction: ActionKill,
			wantKiller: "倔乡胡",
			wantKVeh:   "M7",
			wantVictim: "wczhendezhishila",
			wantVVeh:   "四号坦克 H 型",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ev := ParseHudDamage(tc.item, "Me", nil)
			if ev.Action != tc.wantAction {
				t.Fatalf("action=%s, want %s (raw=%q)", ev.Action, tc.wantAction, tc.item.Msg)
			}
			if ev.KillerName != tc.wantKiller {
				t.Fatalf("killer=%q, want %q", ev.KillerName, tc.wantKiller)
			}
			if ev.KillerVehicle != tc.wantKVeh {
				t.Fatalf("killerVeh=%q, want %q", ev.KillerVehicle, tc.wantKVeh)
			}
			if tc.wantWeapon != "" && ev.Weapon != tc.wantWeapon {
				t.Fatalf("weapon=%q, want %q", ev.Weapon, tc.wantWeapon)
			}
			if ev.VictimName != tc.wantVictim {
				t.Fatalf("victim=%q, want %q", ev.VictimName, tc.wantVictim)
			}
			if ev.VictimVehicle != tc.wantVVeh {
				t.Fatalf("victimVeh=%q, want %q", ev.VictimVehicle, tc.wantVVeh)
			}
			if ev.KillerIsAir != tc.wantKAir {
				t.Fatalf("killerIsAir=%v, want %v", ev.KillerIsAir, tc.wantKAir)
			}
		})
	}
}

func TestTracker_ArrowChineseKill_ZeroPrior_AndDiagnosticsRecentLogs(t *testing.T) {
	tr := NewTracker(nil)
	mi := map[string]any{"valid": true, "map_min": []float64{-1024, -1024}, "map_max": []float64{1024, 1024}}
	base := time.Unix(1700007000, 0)

	ally1 := makeAlly(0.36, 0.54, "MediumTank")
	stay := makeAlly(0.70, 0.70, "LightTank")

	for i := 0; i < 4; i++ {
		tr.Step(FrameInput{
			Now:     base.Add(time.Duration(i*150) * time.Millisecond),
			MatchID: "m_cn_arrow",
			InMatch: true,
			MapInfo: mi,
			Objects: []map[string]any{ally1, stay},
		})
	}

	// ally1 disappears for 3 frames -> arrow-separated CN hudmsg arrives with Enemy:false and HudKills:0
	for i := 0; i < 3; i++ {
		var dmg []HudItem
		if i == 2 {
			dmg = []HudItem{
				{ID: 501, Msg: "倔乡胡 (M7) -> M61 -> wczhendezhishila (四号坦克 H 型)", Enemy: false},
				{ID: 502, Msg: "无关系统提示文本", Enemy: false},
			}
		}
		tr.Step(FrameInput{
			Now:       base.Add(time.Duration(600+i*150) * time.Millisecond),
			MatchID:   "m_cn_arrow",
			InMatch:   true,
			MapInfo:   mi,
			Objects:   []map[string]any{stay},
			HudDamage: dmg,
		})
	}

	snap := tr.Snapshot(base.Add(1200 * time.Millisecond))
	if len(snap.Enemies) != 1 {
		t.Fatalf("expected 1 enemy, got %d (%+v)", len(snap.Enemies), snap.Enemies)
	}
	e := snap.Enemies[0]
	if e.Name != "倔乡胡" || e.CurrentVehicle != "M7" || len(e.KillChain) != 1 {
		t.Fatalf("unexpected enemy record: %+v", e)
	}
	if e.KillChain[0].X != 0.36 || e.KillChain[0].Y != 0.54 || e.KillChain[0].VictimVehicle != "四号坦克 H 型" {
		t.Fatalf("unexpected kill chain node: %+v", e.KillChain[0])
	}

	diag := tr.Diagnostics()
	if diag.RawDmgReceived != 2 || diag.ParsedEvents != 1 || diag.AnchoredKillsCount != 1 {
		t.Fatalf("unexpected diag counts: %+v", diag)
	}
	if len(diag.RecentLogs) != 2 {
		t.Fatalf("expected 2 recentLogs, got %d", len(diag.RecentLogs))
	}
	if diag.RecentLogs[0].FactionStatus != string(EventEnemyKillAlly) || diag.RecentLogs[0].CoordStatus != "anchored_high" || diag.RecentLogs[0].Weapon != "M61" {
		t.Fatalf("unexpected resolved log entry: %+v", diag.RecentLogs[0])
	}
	if diag.RecentLogs[1].FactionStatus != "unparsed" || diag.RecentLogs[1].CoordStatus != "na" {
		t.Fatalf("unexpected unparsed log entry: %+v", diag.RecentLogs[1])
	}
}
