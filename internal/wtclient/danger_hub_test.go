package wtclient

import (
	"fmt"
	"testing"
	"time"
)

func TestDangerTracker_UnifiedWrecksAndIntersectionCount(t *testing.T) {
	dt := NewDangerTracker()
	t0 := time.Unix(1700005000, 0)
	mi := map[string]any{
		"map_min": []float64{-1024, -1024},
		"map_max": []float64{1024, 1024},
	}

	// Build 9 ground allies clustered around (0.50, 0.50)
	all9 := make([]map[string]any, 0, 10)
	all9 = append(all9, map[string]any{"role": "player", "type": "ground_model", "icon": "Player", "x": 0.2, "y": 0.8})
	for i := 0; i < 9; i++ {
		all9 = append(all9, map[string]any{
			"role": "ally",
			"type": "ground_model",
			"icon": "MediumTank",
			"x":    0.49 + float64(i%3)*0.01,
			"y":    0.49 + float64(i/3)*0.01,
		})
	}

	// Seen for 14 frames up to t0 + 1950ms (past reset grace, keeping lastSeenAt fresh)
	for f := 0; f < 14; f++ {
		dt.Step(t0.Add(time.Duration(f*150)*time.Millisecond), "m_sync_1", mi, all9, nil, nil, false)
	}

	// Now all 9 disappear together and hudmsg confirms ally deaths
	onlyPlayer := []map[string]any{
		{"role": "player", "type": "ground_model", "icon": "Player", "x": 0.2, "y": 0.8},
	}
	tDrop := t0.Add(2100 * time.Millisecond)
	for f := 0; f < 4; f++ {
		dt.Step(tDrop.Add(time.Duration(f*125)*time.Millisecond), "m_sync_1", mi, onlyPlayer, nil, nil, false)
	}

	// Confirm via hudmsg at tDrop + 1600ms
	hud := []AllyDeathHudEvent{{ID: 101, TimestampMs: tDrop.UnixMilli(), Message: "Ally destroyed"}}
	dt.Step(tDrop.Add(1700*time.Millisecond), "m_sync_1", mi, onlyPlayer, hud, nil, false)

	snap := dt.Snapshot(tDrop.Add(1700 * time.Millisecond))
	if len(snap.AllyWrecks) != 9 {
		t.Fatalf("expected 9 authoritative ally wrecks, got %d", len(snap.AllyWrecks))
	}
	if len(snap.DangerZones) != 1 || snap.DangerZones[0].Count != 9 {
		t.Fatalf("expected 1 unified intersection zone with Count=9, got %+v", snap.DangerZones)
	}
}

func TestDangerTracker_DebounceRevokesLagFlash(t *testing.T) {
	dt := NewDangerTracker()
	t0 := time.Unix(1700006000, 0)
	mi := map[string]any{
		"map_min": []float64{-1024, -1024},
		"map_max": []float64{1024, 1024},
	}

	withAlly := []map[string]any{
		{"role": "player", "type": "ground_model", "icon": "Player", "x": 0.2, "y": 0.8},
		{"role": "ally", "type": "ground_model", "icon": "MediumTank", "x": 0.50, "y": 0.50},
	}
	onlyPlayer := []map[string]any{
		{"role": "player", "type": "ground_model", "icon": "Player", "x": 0.2, "y": 0.8},
	}

	for f := 0; f < 14; f++ {
		dt.Step(t0.Add(time.Duration(f*150)*time.Millisecond), "m_flash", mi, withAlly, nil, nil, false)
	}
	tDrop := t0.Add(2100 * time.Millisecond)
	for f := 0; f < 3; f++ {
		dt.Step(tDrop.Add(time.Duration(f*125)*time.Millisecond), "m_flash", mi, onlyPlayer, nil, nil, false)
	}
	// Ally reappears 600ms after vanishing (within 1500ms debounce) -> lag flash must be revoked!
	dt.Step(tDrop.Add(600*time.Millisecond), "m_flash", mi, withAlly, nil, nil, false)
	dt.Step(tDrop.Add(4000*time.Millisecond), "m_flash", mi, withAlly, nil, nil, false)

	snap := dt.Snapshot(tDrop.Add(4000 * time.Millisecond))
	if len(snap.AllyWrecks) != 0 {
		t.Fatalf("expected lag flash to be revoked with 0 wrecks, got %d", len(snap.AllyWrecks))
	}
}

func TestStateHub_DropsStaleFramesForSlowSubscriber(t *testing.T) {
	hub := NewStateHub()
	_, ch, _, cancel := hub.Subscribe()
	defer cancel()

	// Publish 10 frames rapidly without reading from ch (simulating slow mobile client)
	for i := 1; i <= 10; i++ {
		hub.Publish(StateFrame{
			Seq:  uint64(i),
			JSON: []byte(fmt.Sprintf(`{"state_seq":%d}`, i)),
		})
	}

	select {
	case frame := <-ch:
		if frame.Seq != 10 {
			t.Fatalf("expected slow subscriber to receive only latest frame Seq=10, got Seq=%d", frame.Seq)
		}
	default:
		t.Fatalf("expected latest frame in channel")
	}

	// Channel must now be empty (no stale backlog!)
	select {
	case extra := <-ch:
		t.Fatalf("expected empty channel after reading latest frame, got Seq=%d", extra.Seq)
	default:
	}
}

func TestSelfWrecksPermanentAndImmuneToTTLAndIntersection(t *testing.T) {
	dt := NewDangerTracker()
	t0 := time.Unix(1700004000, 0)
	mi := map[string]any{
		"map_min": []any{-1000.0, -1000.0},
		"map_max": []any{1000.0, 1000.0},
	}

	x1, y1 := 0.40, 0.40
	x2, y2 := 0.41, 0.41
	deaths := []SelfDeathEvent{
		{Seq: 1, Source: "hudmsg", X: &x1, Y: &y1, Model: "ussr_t_80bvm", Timestamp: float64(t0.UnixNano()) / 1e9},
		{Seq: 2, Source: "map_obj_disappeared", X: &x2, Y: &y2, Model: "ussr_pantsir_s1", Timestamp: float64(t0.Add(15*time.Second).UnixNano()) / 1e9},
	}

	dt.Step(t0.Add(15*time.Second), "m_perm", mi, nil, nil, deaths, false)
	// Advance 6 minutes (> 120s TTL)
	snap := dt.Snapshot(t0.Add(6 * time.Minute))
	dt.Step(t0.Add(6*time.Minute), "m_perm", mi, nil, nil, deaths, false)
	snap = dt.Snapshot(t0.Add(6 * time.Minute))

	if len(snap.SelfWrecks) != 2 {
		t.Fatalf("expected 2 permanent self_wrecks after 6 minutes, got %d", len(snap.SelfWrecks))
	}
	if snap.SelfWrecks[0].Seq != 1 || snap.SelfWrecks[1].Seq != 2 {
		t.Fatalf("expected seq 1, 2 on self_wrecks, got %+v", snap.SelfWrecks)
	}
	if len(snap.DangerZones) != 0 {
		t.Fatalf("expected self_wrecks NOT to be swallowed into yellow danger_zones, got %d zones", len(snap.DangerZones))
	}
}
