package wtclient

import (
	"net"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"wt-tactical-map/internal/store"
)

func testGroundObjects(px, py float64, withPlayer bool) []map[string]any {
	objs := []map[string]any{
		{"role": "capture_zone", "type": "capture_zone", "x": 0.25, "y": 0.50},
		{"role": "capture_zone", "type": "capture_zone", "x": 0.50, "y": 0.50},
		{"role": "capture_zone", "type": "capture_zone", "x": 0.75, "y": 0.50},
		{"role": "airfield", "type": "airfield", "sx": 0.10, "sy": 0.85, "ex": 0.15, "ey": 0.85},
	}
	if withPlayer {
		objs = append(objs, map[string]any{"role": "player", "type": "ground_model", "icon": "Player", "x": px, "y": py})
	}
	return objs
}

func testMapInfo(hudType int, gridSize float64) map[string]any {
	return map[string]any{
		"valid":          true,
		"map_generation": 42,
		"grid_size":      []float64{gridSize, gridSize},
		"grid_steps":     []float64{250, 250},
		"hud_type":       hudType,
	}
}

func TestLifecycleFSM_MatchIDLockedAcrossSubModeSwitches(t *testing.T) {
	fsm := NewMatchLifecycleFSM()
	t0 := time.Unix(1700000000, 0)

	// 1. Spawn Tank (Ground)
	fsm.Step(LifecycleInput{
		Now:          t0,
		MapInfo:      testMapInfo(0, 2048),
		MapInfoValid: true,
		MatchedMapID: "avg_poland",
		Objects:      testGroundObjects(0.20, 0.80, true),
		Indicators:   map[string]any{"valid": true, "army": "tank", "type": "us_m18_hellcat"},
		Telemetry:    map[string]any{"valid": true, "army": "tank", "vehicle_type": "us_m18_hellcat"},
		HudResp:      &HudMsgResponse{Damage: []HudMsgItem{{ID: 10, Msg: "Ally destroyed Enemy"}}},
		HudPolled:    true,
	})
	if fsm.State != MatchActive || fsm.MatchSeq != 1 || fsm.SubMode != SubModeGround {
		t.Fatalf("expected active ground match seq=1, got state=%s seq=%d sub=%s", fsm.State, fsm.MatchSeq, fsm.SubMode)
	}
	lockedID := fsm.MatchID

	// 2. Switch to Helicopter (even if hud_type changes) -> same MatchID, no split
	fsm.Step(LifecycleInput{
		Now:          t0.Add(120 * time.Second),
		MapInfo:      testMapInfo(1, 2048),
		MapInfoValid: true,
		MatchedMapID: "avg_poland",
		Objects:      testGroundObjects(0.15, 0.85, true),
		Indicators:   map[string]any{"valid": true, "army": "air", "type": "us_ah_1g", "radio_altitude": 150.0},
		StateData:    map[string]any{"valid": true},
		Telemetry:    map[string]any{"valid": true, "army": "air", "vehicle_type": "us_ah_1g"},
		HudResp:      &HudMsgResponse{Damage: []HudMsgItem{{ID: 12, Msg: "Enemy crashed"}}},
		HudPolled:    true,
	})
	if fsm.MatchID != lockedID || fsm.MatchSeq != 1 || fsm.SubMode != SubModeHeli {
		t.Fatalf("expected same MatchID & heli submode, got id=%s (want %s) seq=%d sub=%s", fsm.MatchID, lockedID, fsm.MatchSeq, fsm.SubMode)
	}

	// 3. Switch to Fixed-wing Nuke (even if WT expands grid_size to 16384 and hud_type=2) -> hudmsg monotonic keeps same MatchID
	fsm.Step(LifecycleInput{
		Now:          t0.Add(240 * time.Second),
		MapInfo:      testMapInfo(2, 16384),
		MapInfoValid: true,
		MatchedMapID: "avg_poland",
		Objects:      testGroundObjects(0.12, 0.85, true),
		Indicators:   map[string]any{"valid": true, "army": "air", "type": "b_29_nuke"},
		StateData:    map[string]any{"valid": true, "IAS, km/h": 420.0},
		Telemetry:    map[string]any{"valid": true, "army": "air", "vehicle_type": "b_29_nuke"},
		HudResp:      &HudMsgResponse{Damage: []HudMsgItem{{ID: 15, Msg: "Nuclear siren"}}},
		HudPolled:    true,
	})
	if fsm.MatchID != lockedID || fsm.MatchSeq != 1 || fsm.SubMode != SubModeAir || !fsm.IsNuke {
		t.Fatalf("expected same MatchID & nuke air submode, got id=%s seq=%d sub=%s nuke=%v", fsm.MatchID, fsm.MatchSeq, fsm.SubMode, fsm.IsNuke)
	}
}

func TestLifecycleFSM_GracePeriodDelayedKillsAndOutcome(t *testing.T) {
	fsm := NewMatchLifecycleFSM()
	t0 := time.Unix(1700001000, 0)

	// Enter match and spawn
	fsm.Step(LifecycleInput{
		Now:          t0,
		MapInfo:      testMapInfo(0, 2048),
		MapInfoValid: true,
		MatchedMapID: "avg_normandy",
		Objects:      testGroundObjects(0.30, 0.70, true),
		Indicators:   map[string]any{"valid": true, "army": "tank", "type": "germ_tiger"},
		Telemetry:    map[string]any{"valid": true, "army": "tank", "vehicle_type": "germ_tiger"},
	})
	matchID := fsm.MatchID

	// Die & return to spawn screen -> enters GRACE_PERIOD (40s)
	fsm.Step(LifecycleInput{
		Now:          t0.Add(60 * time.Second),
		MapInfo:      testMapInfo(0, 2048),
		MapInfoValid: true,
		MatchedMapID: "avg_normandy",
		Objects:      testGroundObjects(0, 0, false),
		Indicators:   map[string]any{"valid": false},
		StateData:    map[string]any{"valid": false},
		Telemetry:    map[string]any{"valid": false},
	})
	if fsm.State != MatchGracePeriod {
		t.Fatalf("expected MatchGracePeriod, got %s", fsm.State)
	}

	// During grace period (at +10s), delayed bomb kill + victory arrive via hudmsg
	fsm.Step(LifecycleInput{
		Now:          t0.Add(70 * time.Second),
		MapInfo:      testMapInfo(0, 2048),
		MapInfoValid: true,
		MatchedMapID: "avg_normandy",
		Objects:      testGroundObjects(0, 0, false),
		HudResp: &HudMsgResponse{
			Events: []HudMsgItem{{ID: 5, Msg: "Mission accomplished"}},
			Damage: []HudMsgItem{{ID: 21, Msg: "你击毁了 T-34-85"}},
		},
		HudPolled: true,
	})
	if fsm.State != MatchGracePeriod || fsm.MatchID != matchID || fsm.HudKills != 1 || fsm.HudResult != "victory" {
		t.Fatalf("expected grace period with hud_kills=1 victory, got state=%s kills=%d res=%s", fsm.State, fsm.HudKills, fsm.HudResult)
	}

	// After 40s grace AND explicit HTTP 200 hangar confirmation -> settles cleanly
	fsm.Step(LifecycleInput{
		Now:                   t0.Add(101 * time.Second),
		MapInfoValid:          false,
		ExplicitExitConfirmed: true,
	})
	if fsm.State != MatchStandby || fsm.EndedSnapshot == nil || fsm.EndedSnapshot.MatchID != matchID || fsm.EndedSnapshot.HudKills != 1 || fsm.EndedSnapshot.HudResult != "victory" {
		t.Fatalf("expected settled snapshot after 40s hangar, got state=%s snap=%+v", fsm.State, fsm.EndedSnapshot)
	}
}

func TestPipelineA_SelfDeathPureStateDriven(t *testing.T) {
	fsm := NewMatchLifecycleFSM()
	t0 := time.Unix(1700002000, 0)

	// 1. Stay in WAITING_SPAWN for 90 seconds -> 0 deaths
	for i := 0; i < 6; i++ {
		fsm.Step(LifecycleInput{
			Now:          t0.Add(time.Duration(i*15) * time.Second),
			MapInfo:      testMapInfo(0, 2048),
			MapInfoValid: true,
			MatchedMapID: "avg_poland",
			Objects:      testGroundObjects(0, 0, false),
			Indicators:   map[string]any{"valid": false},
			StateData:    map[string]any{"valid": false},
		})
	}
	if fsm.PlayerLife != PlayerWaitingSpawn || fsm.SelfDeaths != 0 {
		t.Fatalf("expected waiting_spawn with 0 deaths after 90s, got life=%s deaths=%d", fsm.PlayerLife, fsm.SelfDeaths)
	}

	// 2. First-spawn Helicopter directly from WAITING_SPAWN -> ALIVE, 0 deaths, SubModeHeli
	fsm.Step(LifecycleInput{
		Now:          t0.Add(91 * time.Second),
		MapInfo:      testMapInfo(1, 2048),
		MapInfoValid: true,
		MatchedMapID: "avg_poland",
		Objects:      testGroundObjects(0.10, 0.90, true),
		Indicators:   map[string]any{"valid": true, "army": "air", "type": "ussr_mi_24v", "radio_altitude": 35.0},
		StateData:    map[string]any{"valid": true},
		Telemetry:    map[string]any{"valid": true, "army": "air", "vehicle_type": "ussr_mi_24v"},
	})
	if fsm.PlayerLife != PlayerAlive || fsm.SelfDeaths != 0 || fsm.SubMode != SubModeHeli {
		t.Fatalf("expected first-spawn heli ALIVE with 0 deaths, got life=%s deaths=%d sub=%s", fsm.PlayerLife, fsm.SelfDeaths, fsm.SubMode)
	}

	// 3. Large coordinate jump while ALIVE -> 0 deaths (no coordinate-jump heuristic!)
	fsm.Step(LifecycleInput{
		Now:          t0.Add(92 * time.Second),
		MapInfo:      testMapInfo(1, 2048),
		MapInfoValid: true,
		MatchedMapID: "avg_poland",
		Objects:      testGroundObjects(0.88, 0.12, true),
		Indicators:   map[string]any{"valid": true, "army": "air", "type": "ussr_mi_24v", "radio_altitude": 50.0},
		StateData:    map[string]any{"valid": true},
		Telemetry:    map[string]any{"valid": true, "army": "air", "vehicle_type": "ussr_mi_24v"},
	})
	if fsm.SelfDeaths != 0 {
		t.Fatalf("coordinate jump must NEVER trigger self death, got %d", fsm.SelfDeaths)
	}

	// 4. Transient valid=false jitter (1.0s < 1.5s) -> 0 deaths
	fsm.Step(LifecycleInput{
		Now:          t0.Add(93 * time.Second),
		MapInfo:      testMapInfo(1, 2048),
		MapInfoValid: true,
		MatchedMapID: "avg_poland",
		Objects:      testGroundObjects(0.88, 0.12, false),
		Indicators:   map[string]any{"valid": false},
		StateData:    map[string]any{"valid": false},
	})
	fsm.Step(LifecycleInput{
		Now:          t0.Add(94 * time.Second),
		MapInfo:      testMapInfo(1, 2048),
		MapInfoValid: true,
		MatchedMapID: "avg_poland",
		Objects:      testGroundObjects(0.88, 0.12, true),
		Indicators:   map[string]any{"valid": true, "army": "air", "type": "ussr_mi_24v"},
		StateData:    map[string]any{"valid": true},
	})
	if fsm.SelfDeaths != 0 {
		t.Fatalf("transient <1.5s jitter must not trigger death, got %d", fsm.SelfDeaths)
	}

	// 5. hudmsg self-death followed by valid=false >= 1.5s within 10s -> deduplicated to 1 death!
	fsm.Step(LifecycleInput{
		Now:          t0.Add(100 * time.Second),
		MapInfo:      testMapInfo(1, 2048),
		MapInfoValid: true,
		MatchedMapID: "avg_poland",
		Objects:      testGroundObjects(0.50, 0.50, true),
		Indicators:   map[string]any{"valid": true, "army": "air", "type": "ussr_mi_24v"},
		HudResp:      &HudMsgResponse{Damage: []HudMsgItem{{ID: 30, Msg: "你被 Gepard 击落", Enemy: true}}},
		HudPolled:    true,
	})
	fsm.Step(LifecycleInput{
		Now:          t0.Add(102 * time.Second),
		MapInfo:      testMapInfo(1, 2048),
		MapInfoValid: true,
		MatchedMapID: "avg_poland",
		Objects:      testGroundObjects(0, 0, false),
		Indicators:   map[string]any{"valid": false},
		StateData:    map[string]any{"valid": false},
	})
	fsm.Step(LifecycleInput{
		Now:          t0.Add(104 * time.Second),
		MapInfo:      testMapInfo(1, 2048),
		MapInfoValid: true,
		MatchedMapID: "avg_poland",
		Objects:      testGroundObjects(0, 0, false),
		Indicators:   map[string]any{"valid": false},
		StateData:    map[string]any{"valid": false},
	})
	if fsm.SelfDeaths != 1 || fsm.PlayerLife != PlayerDead {
		t.Fatalf("expected deduped SelfDeaths=1 and PlayerDead, got deaths=%d life=%s", fsm.SelfDeaths, fsm.PlayerLife)
	}

	// 6. Respawn & stabilize >= 3.0s to unlock respawn latch (PlayerDead -> PlayerAlive), then die after >= 2.0s valid=false -> 2nd death
	for dt := 0; dt <= 3100; dt += 1000 {
		fsm.Step(LifecycleInput{
			Now:          t0.Add(115*time.Second + time.Duration(dt)*time.Millisecond),
			MapInfo:      testMapInfo(0, 2048),
			MapInfoValid: true,
			MatchedMapID: "avg_poland",
			Objects:      testGroundObjects(0.20, 0.80, true),
			Indicators:   map[string]any{"valid": true, "army": "tank", "type": "ussr_t_80bvm"},
			StateData:    map[string]any{"valid": true},
			Telemetry:    map[string]any{"valid": true, "army": "tank", "vehicle_type": "ussr_t_80bvm"},
		})
	}
	if fsm.PlayerLife != PlayerAlive {
		t.Fatalf("expected PlayerAlive after >= 3.0s stable respawn, got %s", fsm.PlayerLife)
	}
	fsm.Step(LifecycleInput{
		Now:          t0.Add(119 * time.Second),
		MapInfo:      testMapInfo(0, 2048),
		MapInfoValid: true,
		MatchedMapID: "avg_poland",
		Objects:      testGroundObjects(0, 0, false),
		Indicators:   map[string]any{"valid": false},
		StateData:    map[string]any{"valid": false},
	})
	fsm.Step(LifecycleInput{
		Now:          t0.Add(121200 * time.Millisecond),
		MapInfo:      testMapInfo(0, 2048),
		MapInfoValid: true,
		MatchedMapID: "avg_poland",
		Objects:      testGroundObjects(0, 0, false),
		Indicators:   map[string]any{"valid": false},
		StateData:    map[string]any{"valid": false},
	})
	if fsm.SelfDeaths != 2 || fsm.PlayerLife != PlayerDead {
		t.Fatalf("expected 2nd death after >= 2.0s valid=false, got deaths=%d life=%s", fsm.SelfDeaths, fsm.PlayerLife)
	}
}

func TestClassifyObject_MarksUAV(t *testing.T) {
	uav := classifyObject(map[string]any{
		"type":  "aircraft",
		"icon":  "uav",
		"color": "#174DFF",
		"x":     0.4,
		"y":     0.4,
	})
	if b, _ := uav["is_uav"].(bool); !b {
		t.Fatalf("expected is_uav=true for UAV object, got %+v", uav)
	}
}

func TestProbe8111ProxyHealth(t *testing.T) {
	// 1. Empty 200 body -> proxy_suspected
	srvEmpty := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	stEmpty := Probe8111ProxyHealth(srvEmpty.URL)
	srvEmpty.Close()
	if !stEmpty.ProxySuspected || stEmpty.Reason != "empty_body" {
		t.Fatalf("expected empty_body proxy_suspected, got %+v", stEmpty)
	}

	// 2. Valid JSON -> ok
	srvOK := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"valid":false}`))
	}))
	stOK := Probe8111ProxyHealth(srvOK.URL)
	srvOK.Close()
	if stOK.ProxySuspected || stOK.Status != "ok" {
		t.Fatalf("expected ok status, got %+v", stOK)
	}

	// 3. Closed port -> game_offline (NOT proxy_suspected)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	closedAddr := "http://" + ln.Addr().String()
	_ = ln.Close()
	stOff := Probe8111ProxyHealth(closedAddr)
	if stOff.ProxySuspected || stOff.Status != "game_offline" {
		t.Fatalf("expected game_offline without proxy warning, got %+v", stOff)
	}
}

func TestSelfDeath_AircraftCASOutOfBoundsNeverTriggersDeath(t *testing.T) {
	fsm := NewMatchLifecycleFSM()
	t0 := time.Unix(1700001000, 0)

	// A-10C flying CAS: repeatedly exits [0,1] bounds and disappears from map_obj for 60s while indicators.valid=true
	for sec := 0; sec <= 60; sec += 2 {
		objs := testGroundObjects(0, 0, false)
		if sec%6 == 0 {
			objs = append(objs, map[string]any{"role": "player", "type": "assault", "icon": "Fighter", "x": 1.28, "y": -0.15})
		} else if sec%6 == 2 {
			objs = append(objs, map[string]any{"role": "player", "type": "assault", "icon": "Fighter", "x": 0.92, "y": 0.12})
		}
		fsm.Step(LifecycleInput{
			Now:          t0.Add(time.Duration(sec) * time.Second),
			MapInfo:      testMapInfo(2, 2048),
			MapInfoValid: true,
			MatchedMapID: "avg_poland",
			Objects:      objs,
			Indicators:   map[string]any{"valid": true, "army": "air", "type": "a_10c"},
			StateData:    map[string]any{"valid": true, "IAS, km/h": 540.0},
			Telemetry:    map[string]any{"valid": true, "army": "air", "vehicle_type": "a_10c"},
		})
		if fsm.PlayerLife != PlayerAlive || fsm.SelfDeaths != 0 || fsm.State != MatchActive {
			t.Fatalf("sec=%d: CAS aircraft out-of-bounds/missing icon must NEVER die, got life=%s deaths=%d state=%s", sec, fsm.PlayerLife, fsm.SelfDeaths, fsm.State)
		}
	}
}

func TestSelfDeath_RespawnLatchBlocksSpam(t *testing.T) {
	fsm := NewMatchLifecycleFSM()
	t0 := time.Unix(1700001500, 0)

	fsm.Step(LifecycleInput{
		Now:          t0,
		MapInfo:      testMapInfo(0, 2048),
		MapInfoValid: true,
		MatchedMapID: "avg_poland",
		Objects:      testGroundObjects(0.35, 0.62, true),
		Indicators:   map[string]any{"valid": true, "army": "tank", "type": "ussr_t_80bvm"},
		StateData:    map[string]any{"valid": true},
		Telemetry:    map[string]any{"valid": true, "army": "tank", "vehicle_type": "ussr_t_80bvm"},
	})

	// Die via hudmsg -> immediately locks into PlayerDead (1 death)
	fsm.Step(LifecycleInput{
		Now:          t0.Add(5 * time.Second),
		MapInfo:      testMapInfo(0, 2048),
		MapInfoValid: true,
		MatchedMapID: "avg_poland",
		Objects:      testGroundObjects(0.35, 0.62, false),
		Indicators:   map[string]any{"valid": true, "army": "tank", "type": "ussr_t_80bvm"},
		HudResp:      &HudMsgResponse{Damage: []HudMsgItem{{ID: 1, Msg: "你被 Tiger II 击毁", Enemy: true}}},
		HudPolled:    true,
	})
	if fsm.PlayerLife != PlayerDead || fsm.SelfDeaths != 1 {
		t.Fatalf("expected PlayerDead & SelfDeaths=1, got life=%s deaths=%d", fsm.PlayerLife, fsm.SelfDeaths)
	}

	// Lingering valid=true for 1.5s (< 3.0s RespawnConfirmDuration) must NOT unlock PlayerDead
	fsm.Step(LifecycleInput{
		Now:          t0.Add(6500 * time.Millisecond),
		MapInfo:      testMapInfo(0, 2048),
		MapInfoValid: true,
		MatchedMapID: "avg_poland",
		Objects:      testGroundObjects(0.35, 0.62, false),
		Indicators:   map[string]any{"valid": true, "army": "tank", "type": "ussr_t_80bvm"},
	})
	if fsm.PlayerLife != PlayerDead || fsm.SelfDeaths != 1 {
		t.Fatalf("expected respawn latch to remain locked at 1.5s, got life=%s deaths=%d", fsm.PlayerLife, fsm.SelfDeaths)
	}

	// Valid=false for 12s while in spawn screen -> still 1 death (no repeated death spam!)
	fsm.Step(LifecycleInput{
		Now:          t0.Add(18 * time.Second),
		MapInfo:      testMapInfo(0, 2048),
		MapInfoValid: true,
		MatchedMapID: "avg_poland",
		Objects:      testGroundObjects(0, 0, false),
		Indicators:   map[string]any{"valid": false},
		StateData:    map[string]any{"valid": false},
	})
	if fsm.SelfDeaths != 1 || fsm.PlayerLife != PlayerDead {
		t.Fatalf("expected SelfDeaths to stay 1 while DEAD, got %d life=%s", fsm.SelfDeaths, fsm.PlayerLife)
	}
}

func TestSelfDeath_HttpTimeoutFreezesLifeFSM(t *testing.T) {
	fsm := NewMatchLifecycleFSM()
	t0 := time.Unix(1700001800, 0)

	fsm.Step(LifecycleInput{
		Now:          t0,
		MapInfo:      testMapInfo(2, 2048),
		MapInfoValid: true,
		MatchedMapID: "avg_poland",
		Objects:      testGroundObjects(0.50, 0.50, true),
		Indicators:   map[string]any{"valid": true, "army": "air", "type": "a_10c"},
		Telemetry:    map[string]any{"valid": true, "army": "air", "vehicle_type": "a_10c"},
	})

	for sec := 1; sec <= 10; sec++ {
		fsm.Step(LifecycleInput{
			Now:            t0.Add(time.Duration(sec) * time.Second),
			MapInfo:        testMapInfo(2, 2048),
			MapInfoValid:   true,
			MatchedMapID:   "avg_poland",
			Objects:        testGroundObjects(0, 0, false),
			Indicators:     nil,
			StateData:      nil,
			TelemetryError: true,
		})
	}
	if fsm.PlayerLife != PlayerAlive || fsm.SelfDeaths != 0 {
		t.Fatalf("HTTP timeout must freeze life FSM with 0 deaths, got life=%s deaths=%d", fsm.PlayerLife, fsm.SelfDeaths)
	}
}

func TestSelfDeath_HudMsgStrictSelfOnly(t *testing.T) {
	fsm := NewMatchLifecycleFSM()
	t0 := time.Unix(1700001900, 0)

	fsm.Step(LifecycleInput{
		Now:          t0,
		MapInfo:      testMapInfo(2, 2048),
		MapInfoValid: true,
		MatchedMapID: "avg_poland",
		Objects:      testGroundObjects(0.50, 0.50, true),
		Indicators:   map[string]any{"valid": true, "army": "air", "type": "a_10c"},
		Telemetry:    map[string]any{"valid": true, "army": "air", "vehicle_type": "a_10c"},
	})

	// Non-self / ambiguous messages must be ignored
	fsm.Step(LifecycleInput{
		Now:             t0.Add(2 * time.Second),
		MapInfo:         testMapInfo(2, 2048),
		MapInfoValid:    true,
		MatchedMapID:    "avg_poland",
		Objects:         testGroundObjects(0.50, 0.50, true),
		Indicators:      map[string]any{"valid": true, "army": "air", "type": "a_10c"},
		Telemetry:       map[string]any{"valid": true, "army": "air", "vehicle_type": "a_10c"},
		ConfiguredOwner: "PilotOne",
		HudResp: &HudMsgResponse{Damage: []HudMsgItem{
			{ID: 1, Msg: "你被点亮", Enemy: true},
			{ID: 2, Msg: "AllyTank destroyed by EnemySPAA", Enemy: true},
			{ID: 3, Msg: "PilotOne destroyed EnemyTank", Enemy: false},
		}},
		HudPolled: true,
	})
	if fsm.SelfDeaths != 0 || fsm.PlayerLife != PlayerAlive {
		t.Fatalf("non-self hudmsg must not trigger death, got deaths=%d life=%s", fsm.SelfDeaths, fsm.PlayerLife)
	}

	// Explicit self death -> 1 death and locked PlayerDead
	fsm.Step(LifecycleInput{
		Now:          t0.Add(4 * time.Second),
		MapInfo:      testMapInfo(2, 2048),
		MapInfoValid: true,
		MatchedMapID: "avg_poland",
		Objects:      testGroundObjects(0.50, 0.50, true),
		Indicators:   map[string]any{"valid": true, "army": "air", "type": "a_10c"},
		Telemetry:    map[string]any{"valid": true, "army": "air", "vehicle_type": "a_10c"},
		HudResp:      &HudMsgResponse{Damage: []HudMsgItem{{ID: 4, Msg: "You were shot down by Pantsir-S1", Enemy: true}}},
		HudPolled:    true,
	})
	if fsm.SelfDeaths != 1 || fsm.PlayerLife != PlayerDead {
		t.Fatalf("expected 1 death and PlayerDead on explicit self hudmsg, got deaths=%d life=%s", fsm.SelfDeaths, fsm.PlayerLife)
	}
}

func TestSelfDeath_OffMapAirCrashCountsWithoutBorderWreck(t *testing.T) {
	fsm := NewMatchLifecycleFSM()
	t0 := time.Unix(1700001950, 0)

	fsm.Step(LifecycleInput{
		Now:          t0,
		MapInfo:      testMapInfo(2, 2048),
		MapInfoValid: true,
		MatchedMapID: "avg_poland",
		Objects: []map[string]any{
			{"role": "capture_zone", "type": "capture_zone", "x": 0.50, "y": 0.50},
			{"role": "player", "type": "assault", "icon": "Fighter", "x": 1.40, "y": -0.20},
		},
		Indicators: map[string]any{"valid": true, "army": "air", "type": "a_10c"},
		Telemetry:  map[string]any{"valid": true, "army": "air", "vehicle_type": "a_10c"},
	})
	fsm.Step(LifecycleInput{
		Now:          t0.Add(5 * time.Second),
		MapInfo:      testMapInfo(2, 2048),
		MapInfoValid: true,
		MatchedMapID: "avg_poland",
		Objects:      testGroundObjects(0, 0, false),
		Indicators:   map[string]any{"valid": false},
		StateData:    map[string]any{"valid": false},
	})
	fsm.Step(LifecycleInput{
		Now:          t0.Add(7200 * time.Millisecond),
		MapInfo:      testMapInfo(2, 2048),
		MapInfoValid: true,
		MatchedMapID: "avg_poland",
		Objects:      testGroundObjects(0, 0, false),
		Indicators:   map[string]any{"valid": false},
		StateData:    map[string]any{"valid": false},
	})
	if fsm.SelfDeaths != 1 || len(fsm.DeathEvents) != 1 {
		t.Fatalf("expected 1 off-map death, got %d", fsm.SelfDeaths)
	}
	ev := fsm.DeathEvents[0]
	if !ev.OffMap || ev.X != nil || ev.Y != nil {
		t.Fatalf("expected OffMap=true and nil X/Y (never pinned to border), got %+v", ev)
	}
}

func TestSelfDeath_FastRespawnVehicleSwitch(t *testing.T) {
	fsm := NewMatchLifecycleFSM()
	t0 := time.Unix(1700002000, 0)

	// Alive in T-80BVM at frontline (0.55, 0.48)
	fsm.Step(LifecycleInput{
		Now:          t0,
		MapInfo:      testMapInfo(0, 2048),
		MapInfoValid: true,
		MatchedMapID: "avg_poland",
		Objects:      testGroundObjects(0.55, 0.48, true),
		Indicators:   map[string]any{"valid": true, "army": "tank", "type": "ussr_t_80bvm"},
		Telemetry:    map[string]any{"valid": true, "army": "tank", "vehicle_type": "ussr_t_80bvm"},
	})
	// Brief 0.8s dropout (< 1.5s)
	fsm.Step(LifecycleInput{
		Now:          t0.Add(800 * time.Millisecond),
		MapInfo:      testMapInfo(0, 2048),
		MapInfoValid: true,
		MatchedMapID: "avg_poland",
		Objects:      testGroundObjects(0, 0, false),
		Indicators:   map[string]any{"valid": false},
	})
	// Immediately spawns into Pantsir-S1 at spawn (0.12, 0.88)
	fsm.Step(LifecycleInput{
		Now:          t0.Add(1400 * time.Millisecond),
		MapInfo:      testMapInfo(0, 2048),
		MapInfoValid: true,
		MatchedMapID: "avg_poland",
		Objects:      testGroundObjects(0.12, 0.88, true),
		Indicators:   map[string]any{"valid": true, "army": "tank", "type": "ussr_pantsir_s1"},
		Telemetry:    map[string]any{"valid": true, "army": "tank", "vehicle_type": "ussr_pantsir_s1"},
	})

	if fsm.SelfDeaths != 1 || len(fsm.DeathEvents) != 1 {
		t.Fatalf("expected fast respawn vehicle switch to record 1 death, got %d", fsm.SelfDeaths)
	}
	ev := fsm.DeathEvents[0]
	if ev.X == nil || ev.Y == nil || *ev.X != 0.55 || *ev.Y != 0.48 {
		t.Fatalf("expected death recorded at OLD frontline pos (0.55, 0.48), got (%v, %v)", ev.X, ev.Y)
	}
}

func TestSelfDeath_TankDestroyedDuringUAV(t *testing.T) {
	fsm := NewMatchLifecycleFSM()
	t0 := time.Unix(1700003000, 0)

	// Tank parked at (0.42, 0.58)
	fsm.Step(LifecycleInput{
		Now:          t0,
		MapInfo:      testMapInfo(0, 2048),
		MapInfoValid: true,
		MatchedMapID: "avg_poland",
		Objects:      testGroundObjects(0.42, 0.58, true),
		Indicators:   map[string]any{"valid": true, "army": "tank", "type": "ussr_bmp_2m"},
		Telemetry:    map[string]any{"valid": true, "army": "tank", "vehicle_type": "ussr_bmp_2m"},
	})
	// Switch to scout UAV flying at (0.80, 0.20) and receive hudmsg self-death
	fsm.Step(LifecycleInput{
		Now:          t0.Add(5 * time.Second),
		MapInfo:      testMapInfo(0, 2048),
		MapInfoValid: true,
		MatchedMapID: "avg_poland",
		Objects: []map[string]any{
			{"type": "aircraft", "icon": "uav", "role": "player", "is_uav": true, "x": 0.80, "y": 0.20},
		},
		Indicators: map[string]any{"valid": true, "army": "air", "type": "scout_uav"},
		Telemetry:  map[string]any{"valid": true, "army": "air", "vehicle_type": "scout_uav"},
		HudResp:    &HudMsgResponse{Damage: []HudMsgItem{{ID: 55, Msg: "你的载具被摧毁", Enemy: true}}},
		HudPolled:  true,
	})

	if fsm.SelfDeaths != 1 || len(fsm.DeathEvents) != 1 {
		t.Fatalf("expected 1 death while in UAV, got %d", fsm.SelfDeaths)
	}
	ev := fsm.DeathEvents[0]
	if ev.X == nil || ev.Y == nil || *ev.X != 0.42 || *ev.Y != 0.58 {
		t.Fatalf("expected tank pos (0.42, 0.58), got (%v, %v)", ev.X, ev.Y)
	}
}

func TestLifecycleFSM_OfflineFastExitVsOnlineGracePeriod(t *testing.T) {
	fsm := NewMatchLifecycleFSM()
	t0 := time.Unix(1700005000, 0)

	// Start active match
	fsm.Step(LifecycleInput{
		Now:          t0,
		MapInfo:      testMapInfo(0, 2048),
		MapInfoValid: true,
		MatchedMapID: "avg_poland",
		Objects:      testGroundObjects(0.45, 0.55, true),
		Indicators:   map[string]any{"valid": true, "army": "tank", "type": "ussr_t_80bvm"},
		Telemetry:    map[string]any{"valid": true, "army": "tank", "vehicle_type": "ussr_t_80bvm"},
	})
	if fsm.State != MatchActive {
		t.Fatalf("expected MatchActive, got %s", fsm.State)
	}

	// 1. In-match vehicle switch / spawn screen while map_info.valid == true (HostOffline=false):
	// Must stay in MatchGracePeriod even after 10s (< 40s GracePeriodDuration).
	fsm.Step(LifecycleInput{
		Now:          t0.Add(2 * time.Second),
		MapInfo:      testMapInfo(0, 2048),
		MapInfoValid: true,
		MatchedMapID: "avg_poland",
		Objects:      testGroundObjects(0, 0, false),
		Indicators:   map[string]any{"valid": false},
		StateData:    map[string]any{"valid": false},
		HostOffline:  false,
	})
	fsm.Step(LifecycleInput{
		Now:          t0.Add(10 * time.Second),
		MapInfo:      testMapInfo(0, 2048),
		MapInfoValid: true,
		MatchedMapID: "avg_poland",
		Objects:      testGroundObjects(0, 0, false),
		Indicators:   map[string]any{"valid": false},
		StateData:    map[string]any{"valid": false},
		HostOffline:  false,
	})
	if fsm.State != MatchGracePeriod {
		t.Fatalf("expected MatchGracePeriod during in-match respawn (map_info.valid=true), got %s", fsm.State)
	}

	// 2. Game process exits (HostOffline=true):
	// Brief 1.0s offline -> still in grace period; >= 3.0s offline -> immediately finalizes to MatchStandby.
	offStart := t0.Add(12 * time.Second)
	fsm.Step(LifecycleInput{
		Now:              offStart.Add(1 * time.Second),
		MapInfoValid:     false,
		HostOffline:      true,
		HostOfflineSince: offStart,
	})
	if fsm.State != MatchGracePeriod {
		t.Fatalf("expected MatchGracePeriod during 1s offline debounce, got %s", fsm.State)
	}

	fsm.Step(LifecycleInput{
		Now:              offStart.Add(3100 * time.Millisecond),
		MapInfoValid:     false,
		HostOffline:      true,
		HostOfflineSince: offStart,
	})
	if fsm.State != MatchStandby {
		t.Fatalf("expected fast exit to MatchStandby after 3.1s offline, got %s", fsm.State)
	}
	if fsm.EndedSnapshot == nil || fsm.EndedSnapshot.EndReason != "game_offline" {
		t.Fatalf("expected EndedSnapshot EndReason=game_offline, got %+v", fsm.EndedSnapshot)
	}
}

func TestLifecycleFSM_TwoLayerExitAndTimeoutFreeze(t *testing.T) {
	fsm := NewMatchLifecycleFSM()
	t0 := time.Unix(1700006000, 0)

	fsm.Step(LifecycleInput{
		Now:          t0,
		MapInfo:      testMapInfo(0, 2048),
		MapInfoValid: true,
		MatchedMapID: "avg_poland",
		Objects:      testGroundObjects(0.45, 0.55, true),
		Indicators:   map[string]any{"valid": true, "army": "tank", "type": "ussr_t_80bvm"},
		Telemetry:    map[string]any{"valid": true, "army": "tank", "vehicle_type": "ussr_t_80bvm"},
	})
	if fsm.State != MatchActive {
		t.Fatalf("expected MatchActive, got %s", fsm.State)
	}
	matchID := fsm.MatchID

	// 1. Transient HTTP timeout / reset (MapInfoValid=false, ExplicitExitConfirmed=false) for 15s:
	// MUST freeze state without hiding overlay or settling match!
	for sec := 1; sec <= 15; sec++ {
		fsm.Step(LifecycleInput{
			Now:                   t0.Add(time.Duration(sec) * time.Second),
			MapInfoValid:          false,
			ExplicitExitConfirmed: false,
			HostOffline:           false,
			LinkLost:              false,
		})
	}
	if fsm.State != MatchActive || fsm.OverlayHidden || fsm.MatchID != matchID {
		t.Fatalf("HTTP timeout must freeze MatchActive without hiding/settling, got state=%s hidden=%v id=%s", fsm.State, fsm.OverlayHidden, fsm.MatchID)
	}

	// 2. Explicit HTTP 200 hangar exit:
	// @1.9s -> Layer 1 OverlayHidden=true, match NOT settled yet (reversible!)
	hangarAt := t0.Add(20 * time.Second)
	fsm.Step(LifecycleInput{
		Now:                   hangarAt,
		MapInfoValid:          false,
		ExplicitExitConfirmed: true,
	})
	fsm.Step(LifecycleInput{
		Now:                   hangarAt.Add(1900 * time.Millisecond),
		MapInfoValid:          false,
		ExplicitExitConfirmed: true,
	})
	if fsm.State != MatchGracePeriod || !fsm.OverlayHidden || fsm.MatchID != matchID || fsm.EndedSnapshot != nil {
		t.Fatalf("expected Layer 1 OverlayHidden=true without settling at 1.9s, got state=%s hidden=%v snap=%+v", fsm.State, fsm.OverlayHidden, fsm.EndedSnapshot)
	}

	// @3.5s -> map_info.valid=true returns on same map -> seamlessly restores OverlayHidden=false & MatchActive
	fsm.Step(LifecycleInput{
		Now:          hangarAt.Add(3500 * time.Millisecond),
		MapInfo:      testMapInfo(0, 2048),
		MapInfoValid: true,
		MatchedMapID: "avg_poland",
		Objects:      testGroundObjects(0.46, 0.54, true),
		Indicators:   map[string]any{"valid": true, "army": "tank", "type": "ussr_t_80bvm"},
		Telemetry:    map[string]any{"valid": true, "army": "tank", "vehicle_type": "ussr_t_80bvm"},
	})
	if fsm.State != MatchActive || fsm.OverlayHidden || fsm.MatchID != matchID {
		t.Fatalf("expected seamless reversible recovery to MatchActive, got state=%s hidden=%v id=%s", fsm.State, fsm.OverlayHidden, fsm.MatchID)
	}

	// 3. Genuine continuous hangar exit >= 7.0s -> Layer 2 settles cleanly with EndReason=hangar_exit
	realExitAt := t0.Add(30 * time.Second)
	fsm.Step(LifecycleInput{
		Now:                   realExitAt,
		MapInfoValid:          false,
		ExplicitExitConfirmed: true,
	})
	fsm.Step(LifecycleInput{
		Now:                   realExitAt.Add(7200 * time.Millisecond),
		MapInfoValid:          false,
		ExplicitExitConfirmed: true,
	})
	if fsm.State != MatchStandby {
		t.Fatalf("expected Layer 2 MatchStandby at 7.2s, got %s", fsm.State)
	}
	if fsm.EndedSnapshot == nil || fsm.EndedSnapshot.EndReason != "hangar_exit" || fsm.EndedSnapshot.MatchID != matchID {
		t.Fatalf("expected EndReason=hangar_exit for match %s, got %+v", matchID, fsm.EndedSnapshot)
	}
}

func TestDetectVehicleSubMode_FixedWingVsHeliPriority(t *testing.T) {
	// 1. Modern jets with radio_altitude & prop_pitch must NEVER be misclassified as heli
	fixedWingCases := []struct {
		name       string
		vehType    string
		playerType string
	}{
		{"F-4S", "f-4s", "aircraft"},
		{"F-16C", "f_16c", "Fighter"},
		{"MiG-29", "mig-29", "Fighter"},
		{"Mirage-2000", "mirage_2000c_s5", "Fighter"},
		{"Saab JA37", "saab_ja37d", "Fighter"},
		{"Z.1007", "z_1007_bis_serie3", "Bomber"},
		{"F-5E Tiger II", "f-5e_tiger", "Fighter"},
		{"Su-25", "su_25k", "Assault"},
	}
	for _, tc := range fixedWingCases {
		sub, _, uav := DetectVehicleSubMode(
			map[string]any{"valid": true, "army": "air", "type": tc.vehType, "radio_altitude": 420.0, "prop_pitch": 1.0},
			map[string]any{"valid": true, "IAS, km/h": 650.0},
			map[string]any{"role": "player", "icon": "Player", "type": tc.playerType},
			map[string]any{"valid": true, "army": "air", "vehicle_type": tc.vehType},
		)
		if sub != SubModeAir || uav {
			t.Fatalf("%s (%s): expected SubModeAir, got sub=%s uav=%v", tc.name, tc.vehType, sub, uav)
		}
	}

	// 2. Priority 1: /map_obj.json Player Fighter/Bomber/Assault overrides ambiguous indicators
	subP1, _, _ := DetectVehicleSubMode(
		map[string]any{"valid": true, "army": "air", "type": "unknown_jet", "collective": 50.0},
		map[string]any{"valid": true},
		map[string]any{"role": "player", "icon": "Player", "type": "Fighter"},
		map[string]any{"valid": true, "army": "air", "vehicle_type": "unknown_jet"},
	)
	if subP1 != SubModeAir {
		t.Fatalf("expected Priority 1 Fighter -> SubModeAir, got %s", subP1)
	}

	// 3. Priority 1 Helicopter & Priority 2 helicopter models / rotor_rpm / collective
	heliCases := []struct {
		name       string
		vehType    string
		playerType string
		ind        map[string]any
	}{
		{"Player Helicopter type", "unknown", "Helicopter", map[string]any{"valid": true, "army": "air"}},
		{"AH-64D", "ah-64d", "aircraft", map[string]any{"valid": true, "army": "air", "type": "ah-64d"}},
		{"UH-1B", "uh-1b", "", map[string]any{"valid": true, "army": "air", "type": "uh-1b"}},
		{"Ka-52", "ka-52", "", map[string]any{"valid": true, "army": "air", "type": "ka-52"}},
		{"Z-19", "z-19", "", map[string]any{"valid": true, "army": "air", "type": "z-19"}},
		{"WZ-10", "wz-10", "", map[string]any{"valid": true, "army": "air", "type": "wz-10"}},
		{"SA 342M", "sa_342m", "", map[string]any{"valid": true, "army": "air", "type": "sa_342m"}},
		{"Bo 105", "bo_105_pah1", "", map[string]any{"valid": true, "army": "air", "type": "bo_105_pah1"}},
		{"EC 665 Tiger UHT", "ec_665_tiger_uht", "", map[string]any{"valid": true, "army": "air", "type": "ec_665_tiger_uht"}},
		{"A129", "a129_cbt", "", map[string]any{"valid": true, "army": "air", "type": "a129_cbt"}},
		{"Unknown with rotor_rpm", "custom_air", "", map[string]any{"valid": true, "army": "air", "rotor_rpm": 320.0}},
		{"Unknown with collective", "custom_air", "", map[string]any{"valid": true, "army": "air", "collective": 65.0}},
	}
	for _, tc := range heliCases {
		var pObj map[string]any
		if tc.playerType != "" {
			pObj = map[string]any{"role": "player", "icon": "Player", "type": tc.playerType}
		}
		sub, _, _ := DetectVehicleSubMode(
			tc.ind,
			map[string]any{"valid": true},
			pObj,
			map[string]any{"valid": true, "army": "air", "vehicle_type": tc.vehType},
		)
		if sub != SubModeHeli {
			t.Fatalf("%s (%s): expected SubModeHeli, got %s", tc.name, tc.vehType, sub)
		}
	}
}

func TestLifecycle_PathA_StaleIndicatorsInLobby(t *testing.T) {
	fsm := NewMatchLifecycleFSM()
	t0 := time.Unix(1700020000, 0)
	mi := testMapInfo(0, 2000)

	// Active in match
	fsm.Step(LifecycleInput{
		Now:          t0,
		MapInfo:      mi,
		MapInfoValid: true,
		MatchedMapID: "avg_falklands",
		Objects:      testGroundObjects(0.5, 0.5, true),
		Indicators:   map[string]any{"valid": true, "army": "tank", "type": "tankModels/us_rdf_lt"},
		StateData:    map[string]any{"valid": true},
		Telemetry:    map[string]any{"valid": true, "army": "tank", "vehicle_type": "tankModels/us_rdf_lt"},
	})
	if fsm.State != MatchActive {
		t.Fatalf("expected MatchActive, got %s", fsm.State)
	}

	// Returned to lobby: map_info.valid=false, map_obj=[], but WT leaves indicators.valid=true stale!
	// Path A sets ExplicitExitConfirmed=true solely from HTTP 200 map_info.valid=false.
	fsm.Step(LifecycleInput{
		Now:                   t0.Add(2 * time.Second),
		MapInfoValid:          false,
		Indicators:            map[string]any{"valid": true, "army": "tank", "type": "tankModels/us_rdf_lt"},
		StateData:             map[string]any{"valid": false},
		ExplicitExitConfirmed: true,
		ExplicitExitReason:    "hangar_exit",
	})
	if fsm.OverlayHidden {
		t.Fatalf("expected OverlayHidden=false on initial explicit exit frame")
	}

	// After 1.9s -> Layer 1 hides overlay
	fsm.Step(LifecycleInput{
		Now:                   t0.Add(3900 * time.Millisecond),
		MapInfoValid:          false,
		Indicators:            map[string]any{"valid": true, "army": "tank", "type": "tankModels/us_rdf_lt"},
		StateData:             map[string]any{"valid": false},
		ExplicitExitConfirmed: true,
		ExplicitExitReason:    "hangar_exit",
	})
	if !fsm.OverlayHidden {
		t.Fatalf("expected OverlayHidden=true at 1.9s despite stale indicators.valid=true")
	}

	// After 7.1s -> Layer 2 settles match even with stale indicators.valid=true
	fsm.Step(LifecycleInput{
		Now:                   t0.Add(9200 * time.Millisecond),
		MapInfoValid:          false,
		Indicators:            map[string]any{"valid": true, "army": "tank", "type": "tankModels/us_rdf_lt"},
		StateData:             map[string]any{"valid": false},
		ExplicitExitConfirmed: true,
		ExplicitExitReason:    "hangar_exit",
	})
	if fsm.State != MatchStandby || fsm.EndedSnapshot == nil {
		t.Fatalf("expected MatchStandby with EndedSnapshot, got state=%s ended=%+v", fsm.State, fsm.EndedSnapshot)
	}
	if fsm.EndedSnapshot.EndReason != "hangar_exit" {
		t.Fatalf("expected EndReason=hangar_exit, got %s", fsm.EndedSnapshot.EndReason)
	}
}

func TestLifecycle_PathB_MissionEndedWhileMapInfoStale(t *testing.T) {
	fsm := NewMatchLifecycleFSM()
	t0 := time.Unix(1700030000, 0)
	mi := testMapInfo(0, 2000)

	fsm.Step(LifecycleInput{
		Now:          t0,
		MapInfo:      mi,
		MapInfoValid: true,
		MatchedMapID: "custom_arena",
		Objects:      testGroundObjects(0.5, 0.5, true),
		Indicators:   map[string]any{"valid": true, "army": "tank", "type": "tankModels/us_m41"},
		StateData:    map[string]any{"valid": true},
		Telemetry:    map[string]any{"valid": true, "army": "tank", "vehicle_type": "tankModels/us_m41"},
	})

	// Custom lobby stale cache: map_info.valid=true, but indicators/state=false and mission.status=success
	fsm.Step(LifecycleInput{
		Now:                   t0.Add(10 * time.Second),
		MapInfo:               mi,
		MapInfoValid:          true,
		Objects:               testGroundObjects(0.5, 0.5, false),
		Indicators:            map[string]any{"valid": false},
		StateData:             map[string]any{"valid": false},
		ExplicitExitConfirmed: true,
		ExplicitExitReason:    "mission_ended",
	})
	// 2.0s later -> Layer 1 hides overlay AND must NOT record fake death while exiting
	fsm.Step(LifecycleInput{
		Now:                   t0.Add(12100 * time.Millisecond),
		MapInfo:               mi,
		MapInfoValid:          true,
		Objects:               testGroundObjects(0.5, 0.5, false),
		Indicators:            map[string]any{"valid": false},
		StateData:             map[string]any{"valid": false},
		ExplicitExitConfirmed: true,
		ExplicitExitReason:    "mission_ended",
	})
	if !fsm.OverlayHidden {
		t.Fatalf("expected OverlayHidden=true at +2.1s under Path B")
	}
	if fsm.SelfDeaths != 0 {
		t.Fatalf("expected 0 self deaths during explicit exit countdown, got %d", fsm.SelfDeaths)
	}

	// 7.1s later -> Layer 2 settles match
	fsm.Step(LifecycleInput{
		Now:                   t0.Add(17200 * time.Millisecond),
		MapInfo:               mi,
		MapInfoValid:          true,
		Objects:               testGroundObjects(0.5, 0.5, false),
		Indicators:            map[string]any{"valid": false},
		StateData:             map[string]any{"valid": false},
		ExplicitExitConfirmed: true,
		ExplicitExitReason:    "mission_ended",
	})
	if fsm.State != MatchStandby || fsm.EndedSnapshot == nil {
		t.Fatalf("expected MatchStandby with EndedSnapshot, got state=%s ended=%+v", fsm.State, fsm.EndedSnapshot)
	}
	if fsm.EndedSnapshot.EndReason != "mission_ended" {
		t.Fatalf("expected EndReason=mission_ended, got %s", fsm.EndedSnapshot.EndReason)
	}

	// Subsequent frame in lobby with stale map_info.valid=true + ExplicitExitConfirmed=true MUST stay MatchStandby!
	fsm.Step(LifecycleInput{
		Now:                   t0.Add(18 * time.Second),
		MapInfo:               mi,
		MapInfoValid:          true,
		Objects:               testGroundObjects(0.5, 0.5, false),
		Indicators:            map[string]any{"valid": false},
		StateData:             map[string]any{"valid": false},
		ExplicitExitConfirmed: true,
		ExplicitExitReason:    "mission_ended",
	})
	if fsm.State != MatchStandby {
		t.Fatalf("expected FSM to stay MatchStandby while stale custom lobby persists, got %s", fsm.State)
	}
}

func TestLifecycle_DummyPlaneLoad_NoFalseDeath(t *testing.T) {
	fsm := NewMatchLifecycleFSM()
	t0 := time.Unix(1700040000, 0)
	mi := testMapInfo(0, 2000)

	// Cockpit loading transiently reports dummy_plane
	fsm.Step(LifecycleInput{
		Now:          t0,
		MapInfo:      mi,
		MapInfoValid: true,
		Objects:      testGroundObjects(0.5, 0.5, true),
		Indicators:   map[string]any{"valid": true, "army": "air", "type": "dummy_plane"},
		StateData:    map[string]any{"valid": true},
		Telemetry:    map[string]any{"valid": true, "army": "air", "vehicle_type": "dummy_plane"},
	})
	// Brief flicker
	fsm.Step(LifecycleInput{
		Now:          t0.Add(200 * time.Millisecond),
		MapInfo:      mi,
		MapInfoValid: true,
		Objects:      testGroundObjects(0.5, 0.5, false),
		Indicators:   map[string]any{"valid": false},
		StateData:    map[string]any{"valid": false},
		Telemetry:    map[string]any{"valid": false},
	})
	// Real aircraft model loads: a_10c
	fsm.Step(LifecycleInput{
		Now:          t0.Add(500 * time.Millisecond),
		MapInfo:      mi,
		MapInfoValid: true,
		Objects:      testGroundObjects(0.5, 0.5, false),
		Indicators:   map[string]any{"valid": true, "army": "air", "type": "a_10c"},
		StateData:    map[string]any{"valid": true},
		Telemetry:    map[string]any{"valid": true, "army": "air", "vehicle_type": "a_10c"},
	})
	if fsm.SelfDeaths != 0 {
		t.Fatalf("expected 0 deaths on dummy_plane -> a_10c load transition, got %d (%+v)", fsm.SelfDeaths, fsm.DeathEvents)
	}
}

func TestClient_MultiPathExit_CustomLobbyFrozenVsRespawn(t *testing.T) {
	var (
		mu          sync.Mutex
		mapInfoJSON = `{"valid":true,"hud_type":0,"grid_size":[4000,4000],"grid_steps":[400,400],"grid_zero":[0,0],"map_min":[-2000,-2000],"map_max":[2000,2000],"map_generation":1}`
		mapObjJSON  = `[{"type":"capture_zone","x":0.5,"y":0.5},{"role":"player","type":"ground_model","icon":"Player","x":0.5,"y":0.5}]`
		indJSON     = `{"valid":true,"army":"tank","type":"tankModels/us_rdf_lt"}`
		stateJSON   = `{"valid":true,"speed":0}`
		missionJSON = `{"status":"running","objectives":[{"primary":true,"status":"in_progress"}]}`
	)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/map_info.json":
			_, _ = w.Write([]byte(mapInfoJSON))
		case "/map_obj.json":
			_, _ = w.Write([]byte(mapObjJSON))
		case "/indicators":
			_, _ = w.Write([]byte(indJSON))
		case "/state":
			_, _ = w.Write([]byte(stateJSON))
		case "/mission.json":
			_, _ = w.Write([]byte(missionJSON))
		case "/hudmsg":
			_, _ = w.Write([]byte(`{"events":[],"damage":[]}`))
		case "/map.img", "/map_img.jpg":
			w.Header().Set("Content-Type", "image/jpeg")
			_, _ = w.Write([]byte{0xFF, 0xD8, 0xFF, 0xD9})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	rs, err := store.NewRouteStore(t.TempDir(), nil)
	if err != nil {
		t.Fatalf("NewRouteStore failed: %v", err)
	}
	cfg := DefaultAppConfig()
	cfg.WTHost = srv.URL
	cfg.PollHz = 20
	cfg.MapInfoHz = 20
	cfg.IndicatorsHz = 20
	c := NewClient(cfg, rs, false)
	c.mapInfoInterval = 0
	c.indicatorsInterval = 0

	// 1. Active & parked in cap (indicators.valid=true) -> NEVER exits
	if !c.pollOnce() || c.fsm.State != MatchActive {
		t.Fatalf("expected active match on initial poll, got %s", c.fsm.State)
	}
	if c.fsm.OverlayHidden || !c.fsm.ExplicitExitSince.IsZero() {
		t.Fatalf("expected no exit timer while parked in cap")
	}

	// 2. Respawn screen: indicators=false, state=false, mission=running, but allies moving in map_obj -> NEVER exits
	mu.Lock()
	indJSON = `{"valid":false}`
	stateJSON = `{"valid":false}`
	mapObjJSON = `[{"type":"capture_zone","x":0.5,"y":0.5},{"type":"ground_model","icon":"Tank","color":"#174DFF","x":0.30,"y":0.50}]`
	mu.Unlock()
	c.pollOnce()
	mu.Lock()
	mapObjJSON = `[{"type":"capture_zone","x":0.5,"y":0.5},{"type":"ground_model","icon":"Tank","color":"#174DFF","x":0.35,"y":0.50}]`
	mu.Unlock()
	c.pollOnce()
	if !c.fsm.ExplicitExitSince.IsZero() {
		t.Fatalf("expected no exit while allies are moving during respawn screen")
	}

	// 3. Custom lobby stale cache: indicators=false, state=false, mission=running, map_obj completely frozen for >= 2.0s
	c.pollOnce()
	c.mapObjFrozenSince = time.Now().Add(-2100 * time.Millisecond)
	c.pollOnce()
	if c.fsm.ExplicitExitSince.IsZero() {
		t.Fatalf("expected Path C (lobby_cache_frozen) to start exit timer after >=2.0s frozen map_obj")
	}

	// Fast-forward ExplicitExitSince past 7.0s -> settles to standby immediately
	c.fsm.ExplicitExitSince = time.Now().Add(-7100 * time.Millisecond)
	active := c.pollOnce()
	if active || c.fsm.State != MatchStandby {
		t.Fatalf("expected MatchStandby and active=false after Path C settle, got active=%v state=%s", active, c.fsm.State)
	}
}

func TestHudMsg_NonFatalHitsTakenAndDealt(t *testing.T) {
	fsm := NewMatchLifecycleFSM()
	now := time.Unix(1700004000, 0)
	fsm.Step(LifecycleInput{
		Now:          now,
		MapInfoValid: true,
		MatchedMapID: "avg_poland",
		Objects:      []map[string]any{{"role": "player", "x": 0.5, "y": 0.5}},
		Indicators:   map[string]any{"valid": true, "army": "tank", "type": "germ_pzkpfw_vi_ausf_b_tiger_iip"},
		Telemetry:    map[string]any{"valid": true, "army": "tank", "vehicle_type": "germ_pzkpfw_vi_ausf_b_tiger_iip"},
		ConfiguredOwner: "TigerPlayer",
		HudResp: &HudMsgResponse{
			Damage: []HudMsgItem{
				{ID: 1, Msg: "你严重损伤了敌方 M26", Enemy: false},
				{ID: 2, Msg: "你的炮塔履带受损", Enemy: true},
				{ID: 3, Msg: "PlayerB (T34) critically damaged TigerPlayer", Enemy: true},
				{ID: 4, Msg: "You severely damaged EnemyTank", Enemy: false},
			},
		},
		HudPolled: true,
	})
	if fsm.SelfDeaths != 0 {
		t.Fatalf("non-fatal hits must not increment SelfDeaths, got %d", fsm.SelfDeaths)
	}
	if fsm.HudHitsTaken != 2 || fsm.HudHitsDealt != 2 {
		t.Fatalf("expected HudHitsTaken=2 and HudHitsDealt=2, got taken=%d dealt=%d", fsm.HudHitsTaken, fsm.HudHitsDealt)
	}
}
