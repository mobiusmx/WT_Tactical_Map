package intel

import (
	"context"
	"sync"
	"time"

	"wt-tactical-map/internal/crashlog"
)

// MockRunner drives a deterministic ~18s offline scripted battle scenario into Tracker
// so UI overlays, kill chains, and the enemy roster can be verified without launching War Thunder.
type MockRunner struct {
	tracker *Tracker
	mu      sync.Mutex
	cancel  context.CancelFunc
	running bool
}

// NewMockRunner creates a mock scenario runner bound to the given Tracker.
func NewMockRunner(tracker *Tracker) *MockRunner {
	return &MockRunner{tracker: tracker}
}

// IsRunning reports whether the scripted scenario is currently playing.
func (m *MockRunner) IsRunning() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.running
}

// Stop cancels any active mock scenario and clears mock flags/state.
func (m *MockRunner) Stop(onNotify func()) {
	m.mu.Lock()
	if m.cancel != nil {
		m.cancel()
		m.cancel = nil
	}
	m.running = false
	m.mu.Unlock()

	if m.tracker != nil {
		m.tracker.SetMockStatus(false, "", 0, nil)
		m.tracker.Reset()
	}
	if onNotify != nil {
		onNotify()
	}
}

// Start launches the ~18s scripted demo from a clean slate.
func (m *MockRunner) Start(onNotify func()) (bool, string) {
	if m.tracker == nil {
		return false, "tracker unavailable"
	}

	m.mu.Lock()
	if m.cancel != nil {
		m.cancel()
		m.cancel = nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	m.cancel = cancel
	m.running = true
	m.mu.Unlock()

	go func() {
		defer crashlog.Recover("intel.MockRunner")
		defer func() {
			m.mu.Lock()
			m.running = false
			m.mu.Unlock()
		}()
		RunScenarioWithClock(
			ctx,
			m.tracker,
			func(d time.Duration) bool {
				select {
				case <-ctx.Done():
					return false
				case <-time.After(d):
					return true
				}
			},
			time.Now,
			onNotify,
			nil,
		)
	}()
	return true, "mock scenario started"
}

func mockMapInfo() map[string]any {
	return map[string]any{
		"valid":   true,
		"map_min": []float64{-1024, -1024},
		"map_max": []float64{1024, 1024},
	}
}

// RunScenarioWithClock executes the deterministic scripted demo using caller-supplied
// clock and wait functions so unit tests can verify every stage without sleeping.
func RunScenarioWithClock(
	ctx context.Context,
	t *Tracker,
	waitFn func(time.Duration) bool,
	nowFn func() time.Time,
	onNotify func(),
	onStage func(stage int, snap IntelSnapshot),
) {
	if t == nil {
		return
	}
	notify := func() {
		if onNotify != nil {
			onNotify()
		}
	}

	t.SetEnabled(true)
	t.Reset()

	const matchID = "mock_intel_demo"
	mi := mockMapInfo()

	ally1 := map[string]any{"role": "ally", "type": "ground_model", "icon": "MediumTank", "x": 0.26, "y": 0.58}
	ally2 := map[string]any{"role": "ally", "type": "ground_model", "icon": "MediumTank", "x": 0.24, "y": 0.44}
	ally3 := map[string]any{"role": "ally", "type": "ground_model", "icon": "HeavyTank", "x": 0.29, "y": 0.31}
	ally4 := map[string]any{"role": "ally", "type": "ground_model", "icon": "MediumTank", "x": 0.52, "y": 0.48}
	ally5 := map[string]any{"role": "ally", "type": "ground_model", "icon": "LightTank", "x": 0.72, "y": 0.60}
	playerObj := map[string]any{"role": "player", "type": "ground_model", "icon": "Player", "x": 0.46, "y": 0.72}
	spottedTiger := map[string]any{"role": "enemy", "type": "ground_model", "icon": "HeavyTank", "x": 0.22, "y": 0.28, "blink": 1, "scouted": true}

	feedFrames := func(objs []map[string]any, frames int, interval time.Duration, dmg []HudItem) bool {
		for i := 0; i < frames; i++ {
			if ctx != nil && ctx.Err() != nil {
				return false
			}
			var curDmg []HudItem
			if i == frames-1 {
				curDmg = dmg
			}
			t.Step(FrameInput{
				Now:         nowFn(),
				MatchID:     matchID,
				InMatch:     true,
				MapInfo:     mi,
				Objects:     objs,
				HudDamage:   curDmg,
				MatchEnding: false,
			})
			if i < frames-1 && waitFn != nil && !waitFn(interval) {
				return false
			}
		}
		return true
	}

	holdFrames := func(objs []map[string]any, total time.Duration, interval time.Duration) bool {
		if interval <= 0 {
			interval = 200 * time.Millisecond
		}
		steps := int(total / interval)
		if steps < 1 {
			steps = 1
		}
		for i := 0; i < steps; i++ {
			if waitFn != nil && !waitFn(interval) {
				return false
			}
			if ctx != nil && ctx.Err() != nil {
				return false
			}
			t.Step(FrameInput{
				Now:         nowFn(),
				MatchID:     matchID,
				InMatch:     true,
				MapInfo:     mi,
				Objects:     objs,
				MatchEnding: false,
			})
		}
		return true
	}

	// Stage 0: Initial positions (establish stable friendly tracks)
	stage0Objs := []map[string]any{playerObj, ally1, ally2, ally3, ally4, ally5}
	t.SetMockStatus(true, "演练中 (1/5) · 左侧战线接敌", 10, stage0Objs)
	notify()
	if !feedFrames(stage0Objs, 4, 180*time.Millisecond, nil) {
		return
	}
	if onStage != nil {
		onStage(0, t.Snapshot(nowFn()))
	}

	// Stage 1: Tiger II (H) Kill #1 (Ally1 disappears)
	stage1Objs := []map[string]any{playerObj, ally2, ally3, ally4, ally5}
	t.SetMockStatus(true, "演练中 (2/5) · Tiger II (H) 左侧首杀", 28, stage1Objs)
	if !feedFrames(stage1Objs, 3, 220*time.Millisecond, []HudItem{
		{ID: 9001, Msg: "[GHOST] Hans_Mueller (Tiger II (H)) 摧毁了 Ally_One (M4A3 (76) W)", Enemy: true},
	}) {
		return
	}
	notify()
	if onStage != nil {
		onStage(1, t.Snapshot(nowFn()))
	}
	if !holdFrames(stage1Objs, 2400*time.Millisecond, 200*time.Millisecond) {
		return
	}

	// Stage 2: Tiger II (H) Kill #2 (Ally2 disappears) -> dashed kill chain
	stage2Objs := []map[string]any{playerObj, ally3, ally4, ally5}
	t.SetMockStatus(true, "演练中 (3/5) · Tiger II (H) 2连杀生成击杀链", 48, stage2Objs)
	if !feedFrames(stage2Objs, 3, 220*time.Millisecond, []HudItem{
		{ID: 9002, Msg: "[GHOST] Hans_Mueller (Tiger II (H)) destroyed Ally_Two (T-34-85)", Enemy: true},
	}) {
		return
	}
	notify()
	if onStage != nil {
		onStage(2, t.Snapshot(nowFn()))
	}
	if !holdFrames(stage2Objs, 2400*time.Millisecond, 200*time.Millisecond) {
		return
	}

	// Stage 3: Tiger II (H) Kill #3 (Ally3 disappears + blinking enemy ref)
	stage3Objs := []map[string]any{playerObj, ally4, ally5, spottedTiger}
	t.SetMockStatus(true, "演练中 (4/5) · Tiger II (H) 3连杀 + 敌方点亮校准", 66, stage3Objs)
	if !feedFrames(stage3Objs, 3, 220*time.Millisecond, []HudItem{
		{ID: 9003, Msg: "[GHOST] Hans_Mueller (Tiger II (H)) 击毁了 Ally_Three (IS-2)", Enemy: true},
	}) {
		return
	}
	notify()
	if onStage != nil {
		onStage(3, t.Snapshot(nowFn()))
	}
	if !holdFrames(stage3Objs, 1600*time.Millisecond, 200*time.Millisecond) {
		return
	}

	// Stage 4: Ace_Viper loses Panther A, respawns P-47D and kills Ally4 -> Air Threat Alert!
	t.Step(FrameInput{
		Now:     nowFn(),
		MatchID: matchID,
		InMatch: true,
		MapInfo: mi,
		Objects: stage3Objs,
		HudDamage: []HudItem{
			{ID: 9004, Msg: "Friendly_Sniper (M18 GMC) destroyed Ace_Viper (Panther A)", Enemy: false},
		},
	})
	notify()
	if !holdFrames(stage3Objs, 1600*time.Millisecond, 200*time.Millisecond) {
		return
	}

	stage4Objs := []map[string]any{playerObj, ally5, spottedTiger}
	t.SetMockStatus(true, "演练中 (5/5) · 敌方换出 P-47D（空情活跃置顶）", 84, stage4Objs)
	if !feedFrames(stage4Objs, 3, 220*time.Millisecond, []HudItem{
		{ID: 9005, Msg: "Ace_Viper (P-47D) 摧毁了 Ally_Four (T-44)", Enemy: true},
	}) {
		return
	}
	notify()
	if onStage != nil {
		onStage(4, t.Snapshot(nowFn()))
	}
	if !holdFrames(stage4Objs, 2800*time.Millisecond, 200*time.Millisecond) {
		return
	}

	// Stage 5: Friendly CAS destroys Tiger II (H) -> kill chain immediately extinguishes!
	t.Step(FrameInput{
		Now:     nowFn(),
		MatchID: matchID,
		InMatch: true,
		MapInfo: mi,
		Objects: []map[string]any{playerObj, ally5},
		HudDamage: []HudItem{
			{ID: 9006, Msg: "Friendly_CAS (Tu-2S) destroyed [GHOST] Hans_Mueller (Tiger II (H))", Enemy: false},
		},
	})
	t.SetMockStatus(true, "演练完成 · 虎王连杀线已自动熄灭，悬停花名册可看历史链", 100, []map[string]any{playerObj, ally5})
	notify()
	if onStage != nil {
		onStage(5, t.Snapshot(nowFn()))
	}
}
