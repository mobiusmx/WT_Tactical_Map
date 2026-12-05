package overlay

import (
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestKeyMappingAndFormatting(t *testing.T) {
	cases := []struct {
		raw      string
		norm     string
		wantVK   uint16
		wantText string
	}{
		{"o", "KeyO", 'O', "O"},
		{"KeyL", "KeyL", 'L', "L"},
		{"mouse4", "Mouse4", 0x05, "鼠标侧键4"},
		{"Mouse5", "Mouse5", 0x06, "鼠标侧键5"},
		{"MouseMiddle", "MouseMiddle", 0x04, "鼠标中键"},
		{"`", "Backquote", 0xC0, "`"},
		{"[", "BracketLeft", 0xDB, "["},
		{"F8", "F8", 0x77, "F8"},
		{"Numpad0", "Numpad0", 0x60, "Numpad0"},
		{"Numpad1", "Numpad1", 0x61, "Numpad1"},
		{"Numpad9", "Numpad9", 0x69, "Numpad9"},
		{"NumpadMultiply", "NumpadMultiply", 0x6A, "小键盘*"},
		{"NumpadAdd", "NumpadAdd", 0x6B, "小键盘+"},
		{"NumpadSubtract", "NumpadSubtract", 0x6D, "小键盘-"},
		{"NumpadDecimal", "NumpadDecimal", 0x6E, "小键盘."},
		{"NumpadDivide", "NumpadDivide", 0x6F, "小键盘/"},
		{"NumpadEnter", "NumpadEnter", 0x0D, "小键盘Enter"},
	}

	for _, tc := range cases {
		norm := NormalizeKey(tc.raw)
		if norm != tc.norm {
			t.Fatalf("NormalizeKey(%q) = %q, want %q", tc.raw, norm, tc.norm)
		}
		vk, ok := KeyToVK(norm)
		if !ok || vk != tc.wantVK {
			t.Fatalf("KeyToVK(%q) = (0x%X, %v), want (0x%X, true)", norm, vk, ok, tc.wantVK)
		}
		back, ok := VKToKey(vk)
		if !ok || back != tc.norm {
			t.Fatalf("VKToKey(0x%X) = (%q, %v), want (%q, true)", vk, back, ok, tc.norm)
		}
		if lbl := KeyDisplayLabel(norm); lbl != tc.wantText {
			t.Fatalf("KeyDisplayLabel(%q) = %q, want %q", norm, lbl, tc.wantText)
		}
	}

	hk := HotkeyBinding{Ctrl: true, Alt: true, Key: "Mouse4"}
	if got := FormatHotkey(hk); got != "Ctrl+Alt+鼠标侧键4" {
		t.Fatalf("FormatHotkey = %q", got)
	}
	if got := FormatHotkey(HotkeyBinding{Key: "Numpad1"}); got != "Numpad1" {
		t.Fatalf("FormatHotkey(Numpad1) = %q", got)
	}
	if got := FormatHotkey(HotkeyBinding{Ctrl: true, Key: "Numpad1"}); got != "Ctrl+Numpad1" {
		t.Fatalf("FormatHotkey(Ctrl+Numpad1) = %q", got)
	}
	if got := FormatHotkey(HotkeyBinding{Keys: []string{"Numpad1", "Numpad2", "KeyA"}}); got != "Numpad1+Numpad2+A" {
		t.Fatalf("FormatHotkey(multi-key) = %q", got)
	}
}

func TestNormalizeAndFormatMultiKey(t *testing.T) {
	norm, ok := NormalizeHotkeyBinding(HotkeyBinding{Keys: []string{"num1", "Numpad1", "Numpad2", "KeyA", "KeyB"}})
	if !ok {
		t.Fatalf("expected NormalizeHotkeyBinding to succeed")
	}
	if len(norm.Keys) != 3 || norm.Keys[0] != "Numpad1" || norm.Keys[1] != "Numpad2" || norm.Keys[2] != "KeyA" {
		t.Fatalf("unexpected deduplicated/capped keys: %v", norm.Keys)
	}
	if len(norm.VKs) != 3 || norm.VKs[0] != 0x61 || norm.VKs[1] != 0x62 || norm.VKs[2] != 'A' {
		t.Fatalf("unexpected VKs: %v", norm.VKs)
	}
	legacy, ok := NormalizeHotkeyBinding(HotkeyBinding{Ctrl: true, Key: "Numpad5"})
	if !ok || len(legacy.Keys) != 2 || legacy.Keys[0] != "Ctrl" || legacy.Keys[1] != "Numpad5" {
		t.Fatalf("legacy migration failed: %+v", legacy)
	}
}

func TestMultiHotkeyEvaluator_ArbitraryCombosAndSubsetPriority(t *testing.T) {
	var ev MultiHotkeyEvaluator
	now := time.Unix(1700000000, 0)

	bindings := []HotkeyBinding{
		{Keys: []string{"Numpad1"}},
		{Keys: []string{"Numpad1", "Numpad2"}},
	}

	makeDown := func(vks ...uint16) func(string, uint16) bool {
		m := make(map[uint16]bool, len(vks))
		for _, vk := range vks {
			m[vk] = true
		}
		return func(_ string, vk uint16) bool { return m[vk] }
	}

	// 1. Press Numpad1 then Numpad2 within 30ms -> must fire combo (1), never subset (0)
	if got := ev.Step(now, bindings, makeDown(0x61)); got != -1 {
		t.Fatalf("expected subset Numpad1 to defer while superset exists, got %d", got)
	}
	if got := ev.Step(now.Add(30*time.Millisecond), bindings, makeDown(0x61, 0x62)); got != 1 {
		t.Fatalf("expected Numpad1+Numpad2 (index 1) to trigger, got %d", got)
	}
	// Holding both keys must not re-fire
	if got := ev.Step(now.Add(150*time.Millisecond), bindings, makeDown(0x61, 0x62)); got != -1 {
		t.Fatalf("expected held combo not to repeat, got %d", got)
	}
	// Releasing Numpad2 while still holding Numpad1 must NOT misfire Numpad1
	if got := ev.Step(now.Add(200*time.Millisecond), bindings, makeDown(0x61)); got != -1 {
		t.Fatalf("expected suppressed subset not to fire on partial release, got %d", got)
	}
	// Full release clears latch & suppression
	ev.Step(now.Add(220*time.Millisecond), bindings, makeDown())

	// 2. Quick tap of Numpad1 alone (pressed & released within defer window) -> fires index 0
	t2 := now.Add(500 * time.Millisecond)
	if got := ev.Step(t2, bindings, makeDown(0x61)); got != -1 {
		t.Fatalf("expected quick tap initial tick to defer, got %d", got)
	}
	if got := ev.Step(t2.Add(30*time.Millisecond), bindings, makeDown()); got != 0 {
		t.Fatalf("expected quick tap release of Numpad1 to fire index 0, got %d", got)
	}

	// 3. Held Numpad1 past 90ms defer window -> fires index 0
	t3 := t2.Add(300 * time.Millisecond)
	if got := ev.Step(t3, bindings, makeDown(0x61)); got != -1 {
		t.Fatalf("expected initial hold to defer, got %d", got)
	}
	if got := ev.Step(t3.Add(95*time.Millisecond), bindings, makeDown(0x61)); got != 0 {
		t.Fatalf("expected Numpad1 held past 90ms to fire index 0, got %d", got)
	}
}

func TestConfigValidateAndPersistence(t *testing.T) {
	dir := t.TempDir()
	mgr := NewManager(dir, filepath.Join(dir, "routes"))

	cfg, err := mgr.UpdateConfig(map[string]any{
		"opacity":              0.1,
		"compass_fov_deg":      220,
		"compass_offset_y":     999,
		"minimap_size":         80,
		"achievement_position": "top-right",
		"hotkey_toggle_visible": map[string]any{
			"alt": true,
			"key": "Mouse5",
		},
	})
	if err != nil {
		t.Fatalf("UpdateConfig failed: %v", err)
	}
	if cfg.Opacity != 0.25 {
		t.Fatalf("expected clamped opacity 0.25, got %v", cfg.Opacity)
	}
	if cfg.CompassFovDeg != 160 {
		t.Fatalf("expected clamped compass_fov_deg 160, got %d", cfg.CompassFovDeg)
	}
	if cfg.CompassOffsetY != 300 {
		t.Fatalf("expected clamped compass_offset_y 300, got %d", cfg.CompassOffsetY)
	}
	if cfg.MinimapSize != 160 {
		t.Fatalf("expected clamped minimap_size 160, got %d", cfg.MinimapSize)
	}
	if cfg.AchievementPosition != "top-right" {
		t.Fatalf("expected achievement_position top-right, got %s", cfg.AchievementPosition)
	}
	if cfg.HotkeyToggleVisible.Key != "Mouse5" || !cfg.HotkeyToggleVisible.Alt {
		t.Fatalf("unexpected hotkey: %+v", cfg.HotkeyToggleVisible)
	}

	// Reload from disk to verify persistence
	mgr2 := NewManager(dir, filepath.Join(dir, "routes"))
	snap := mgr2.Snapshot()
	if snap.Config.HotkeyToggleVisible.Key != "Mouse5" || snap.Config.AchievementPosition != "top-right" {
		t.Fatalf("reloaded config mismatch: %+v", snap.Config)
	}
}

func TestAchievementQueueAndCap(t *testing.T) {
	dir := t.TempDir()
	mgr := NewManager(dir, filepath.Join(dir, "routes"))

	for i := 0; i < 25; i++ {
		tier := "normal"
		if i%2 == 0 {
			tier = "legendary"
		}
		mgr.TriggerAchievement(tier, "Test Title", "Sub", "BADGE", 4500)
	}
	snap := mgr.Snapshot()
	if snap.AchievementSeq != 25 {
		t.Fatalf("expected seq 25, got %d", snap.AchievementSeq)
	}
	if len(snap.Achievements) != 20 {
		t.Fatalf("expected capped queue len 20, got %d", len(snap.Achievements))
	}
	if snap.Achievements[0].Seq != 6 || snap.Achievements[19].Seq != 25 {
		t.Fatalf("unexpected queue range: %d..%d", snap.Achievements[0].Seq, snap.Achievements[19].Seq)
	}
}

func TestFloatButtonLegacyDefaultAndMultiMonitorCoords(t *testing.T) {
	dir := t.TempDir()
	routesDir := filepath.Join(dir, "routes")
	if err := os.MkdirAll(routesDir, 0o755); err != nil {
		t.Fatalf("mkdir failed: %v", err)
	}
	legacyJSON := `{"opacity": 0.9, "compass_fov_deg": 120}`
	if err := os.WriteFile(filepath.Join(routesDir, "overlay_config.json"), []byte(legacyJSON), 0o644); err != nil {
		t.Fatalf("write legacy config failed: %v", err)
	}

	mgr := NewManager(dir, routesDir)
	snap := mgr.Snapshot()
	if !snap.Config.FloatButtonEnabled {
		t.Fatalf("expected FloatButtonEnabled to default to true for legacy config")
	}
	if !snap.Config.MinimapEnabled || snap.Config.MinimapHideOnStandby || snap.Config.StrategyTier != "balanced" {
		t.Fatalf("unexpected legacy minimap/strategy defaults: %+v", snap.Config)
	}

	cfg, err := mgr.UpdateConfig(map[string]any{
		"float_button_enabled": false,
		"float_button_pos_set": true,
		"float_button_x":       -1680,
		"float_button_y":       420,
	})
	if err != nil {
		t.Fatalf("UpdateConfig failed: %v", err)
	}
	if cfg.FloatButtonEnabled {
		t.Fatalf("expected FloatButtonEnabled=false")
	}
	if !cfg.FloatButtonPosSet || cfg.FloatButtonX != -1680 || cfg.FloatButtonY != 420 {
		t.Fatalf("unexpected float button coords: posSet=%v x=%d y=%d", cfg.FloatButtonPosSet, cfg.FloatButtonX, cfg.FloatButtonY)
	}

	mgr2 := NewManager(dir, routesDir)
	snap2 := mgr2.Snapshot()
	if snap2.Config.FloatButtonEnabled || snap2.Config.FloatButtonX != -1680 || snap2.Config.FloatButtonY != 420 {
		t.Fatalf("reloaded float button config mismatch: %+v", snap2.Config)
	}
}

func TestMonitorProfileKeyAndMultiScreenClamp(t *testing.T) {
	k1 := BuildMonitorProfileKey(`\\?\DISPLAY#DELA123#5&1234abcd&0&UID4352#{e6f07b5f-ee97-4a90-b076-33f57bf4eaa7}`, `\\.\DISPLAY1`, 2560, 1440)
	k2 := BuildMonitorProfileKey(`\\?\DISPLAY#BOE0912#4&5678ef01&0&UID8388688#{e6f07b5f-ee97-4a90-b076-33f57bf4eaa7}`, `\\.\DISPLAY1`, 2560, 1440)
	k3 := BuildMonitorProfileKey(`\\?\DISPLAY#DELA123#5&1234abcd&0&UID4352#{e6f07b5f-ee97-4a90-b076-33f57bf4eaa7}`, `\\.\DISPLAY1`, 1920, 1080)
	if k1 == k2 {
		t.Fatalf("expected distinct EDID monitors with same resolution to have distinct keys, got %q", k1)
	}
	if k1 == k3 {
		t.Fatalf("expected same EDID monitor at different resolution to have distinct keys, got %q vs %q", k1, k3)
	}

	primary := MonitorDescriptor{
		ProfileKey:  k3,
		DeviceName:  `\\.\DISPLAY1`,
		MonitorRect: ScreenRect{Left: 0, Top: 0, Right: 1920, Bottom: 1080},
		WorkRect:    ScreenRect{Left: 0, Top: 0, Right: 1920, Bottom: 1040},
		Width:       1920,
		Height:      1080,
		IsPrimary:   true,
	}

	// Simulate unplugged external monitor bounds (x=2560) falling back onto primary 1920x1080
	offscreen := OverlayBounds{X: 2560, Y: 0, Width: 2560, Height: 1440}
	clamped := ClampBoundsToMonitor(offscreen, primary)
	if clamped.X != 0 || clamped.Y != 0 || clamped.Width != 1920 || clamped.Height != 1080 {
		t.Fatalf("expected offscreen bounds reset to primary 1920x1080, got %+v", clamped)
	}

	// Unknown monitor proportional initialization & inner minimap clamp
	defProf := BuildDefaultMonitorProfile(primary)
	if defProf.MinimapSize < 220 || defProf.MinimapOffsetX+defProf.MinimapSize > primary.Width || defProf.MinimapOffsetY+defProf.MinimapSize > primary.Height {
		t.Fatalf("expected default minimap within bounds, got %+v", defProf)
	}

	// Force out-of-bounds minimap offsets and verify ClampInnerLayoutToBounds pulls them back inside
	cfg := DefaultOverlayConfig()
	cfg.Bounds = OverlayBounds{X: 0, Y: 0, Width: 1280, Height: 720}
	cfg.MinimapSize = 900
	cfg.MinimapOffsetX = 2000
	cfg.MinimapOffsetY = 1500
	cfg.CompassOffsetY = 999
	smallMon := MonitorDescriptor{
		ProfileKey:  "TEST_SMALL@1280x720",
		MonitorRect: ScreenRect{Left: 0, Top: 0, Right: 1280, Bottom: 720},
		Width:       1280,
		Height:      720,
		IsPrimary:   true,
	}
	prof := ProfileFromConfig(cfg, smallMon)
	ApplyMonitorProfile(&cfg, prof, smallMon)
	if cfg.MinimapSize > 696 || cfg.MinimapOffsetX+cfg.MinimapSize > 1280 || cfg.MinimapOffsetY+cfg.MinimapSize > 720 || cfg.CompassOffsetY > 300 {
		t.Fatalf("expected inner layout clamped within 1280x720, got size=%d x=%d y=%d compY=%d", cfg.MinimapSize, cfg.MinimapOffsetX, cfg.MinimapOffsetY, cfg.CompassOffsetY)
	}
}

func TestResolveTargetMonitor_AutoFollowAndManualSwitch(t *testing.T) {
	laptopPrimary := MonitorDescriptor{
		ProfileKey:  "DISPLAY_BOE0912@1920x1080",
		DeviceName:  `\\.\DISPLAY1`,
		DPI:         144,
		ScaleFactor: 1.5,
		MonitorRect: ScreenRect{Left: 0, Top: 0, Right: 1920, Bottom: 1080},
		WorkRect:    ScreenRect{Left: 0, Top: 0, Right: 1920, Bottom: 1020},
		Width:       1920,
		Height:      1080,
		IsPrimary:   true,
	}
	extGaming := MonitorDescriptor{
		ProfileKey:  "DISPLAY_DELA123@2560x1440",
		DeviceName:  `\\.\DISPLAY2`,
		DPI:         96,
		ScaleFactor: 1.0,
		MonitorRect: ScreenRect{Left: 1920, Top: 0, Right: 4480, Bottom: 1440},
		WorkRect:    ScreenRect{Left: 1920, Top: 0, Right: 4480, Bottom: 1400},
		Width:       2560,
		Height:      1440,
		IsPrimary:   false,
	}
	monitors := FormatMonitorLabels([]MonitorDescriptor{extGaming, laptopPrimary})

	// 1. Default auto_game + War Thunder running on external monitor -> pick external monitor
	picked, hMon, ok := ResolveTargetMonitor(monitors, "auto_game", "", laptopPrimary.ProfileKey, OverlayBounds{}, &extGaming, 0x2222)
	if !ok || picked.ProfileKey != extGaming.ProfileKey || hMon != 0x2222 {
		t.Fatalf("expected external monitor 0x2222, got ok=%v key=%q hMon=0x%X", ok, picked.ProfileKey, hMon)
	}

	// 2. Game moves back to laptop primary -> pick laptop primary
	picked, hMon, ok = ResolveTargetMonitor(monitors, "auto_game", "", extGaming.ProfileKey, OverlayBounds{}, &laptopPrimary, 0x1111)
	if !ok || picked.ProfileKey != laptopPrimary.ProfileKey || hMon != 0x1111 {
		t.Fatalf("expected laptop primary 0x1111, got ok=%v key=%q hMon=0x%X", ok, picked.ProfileKey, hMon)
	}

	// 3. Game not running -> stay on last remembered active monitor if still connected
	picked, _, ok = ResolveTargetMonitor(monitors, "auto_game", "", extGaming.ProfileKey, OverlayBounds{}, nil, 0)
	if !ok || picked.ProfileKey != extGaming.ProfileKey {
		t.Fatalf("expected fallback to remembered external monitor, got %q", picked.ProfileKey)
	}

	// 4. Manual mode locked to external monitor even while game is on primary
	picked, _, ok = ResolveTargetMonitor(monitors, "manual", extGaming.ProfileKey, laptopPrimary.ProfileKey, OverlayBounds{}, &laptopPrimary, 0x1111)
	if !ok || picked.ProfileKey != extGaming.ProfileKey {
		t.Fatalf("expected manual mode to lock onto external monitor, got %q", picked.ProfileKey)
	}

	// 5. Manual monitor unplugged -> graceful fallback to primary
	onlyPrimary := []MonitorDescriptor{laptopPrimary}
	picked, _, ok = ResolveTargetMonitor(onlyPrimary, "manual", extGaming.ProfileKey, extGaming.ProfileKey, OverlayBounds{X: 1920, Y: 0, Width: 2560, Height: 1440}, nil, 0)
	if !ok || picked.ProfileKey != laptopPrimary.ProfileKey {
		t.Fatalf("expected graceful fallback to primary when manual monitor unplugged, got %q", picked.ProfileKey)
	}
}

func TestNegativeCoordSecondaryMonitorAndMixedDPI(t *testing.T) {
	leftNeg := MonitorDescriptor{
		ProfileKey:  "DISPLAY_LEFT@2560x1440",
		DeviceName:  `\\.\DISPLAY2`,
		DPI:         96,
		ScaleFactor: 1.0,
		MonitorRect: ScreenRect{Left: -2560, Top: 0, Right: 0, Bottom: 1440},
		Width:       2560,
		Height:      1440,
		IsPrimary:   false,
	}
	topNeg := MonitorDescriptor{
		ProfileKey:  "DISPLAY_TOP@1920x1080",
		DeviceName:  `\\.\DISPLAY3`,
		DPI:         120,
		ScaleFactor: 1.25,
		MonitorRect: ScreenRect{Left: 0, Top: -1080, Right: 1920, Bottom: 0},
		Width:       1920,
		Height:      1080,
		IsPrimary:   false,
	}
	mainHiDPI := MonitorDescriptor{
		ProfileKey:  "DISPLAY_MAIN@1920x1080",
		DeviceName:  `\\.\DISPLAY1`,
		DPI:         144,
		ScaleFactor: 1.5,
		MonitorRect: ScreenRect{Left: 0, Top: 0, Right: 1920, Bottom: 1080},
		Width:       1920,
		Height:      1080,
		IsPrimary:   true,
	}
	labeled := FormatMonitorLabels([]MonitorDescriptor{leftNeg, topNeg, mainHiDPI})
	if len(labeled) != 3 || !labeled[0].IsPrimary || labeled[0].Label != "显示器 1 (1920×1080 · 150% 主屏)" {
		t.Fatalf("unexpected labeled primary monitor: %+v", labeled)
	}
	if labeled[1].ProfileKey != leftNeg.ProfileKey || labeled[1].Label != "显示器 2 (2560×1440)" {
		t.Fatalf("unexpected labeled left negative monitor: %+v", labeled[1])
	}

	// Point lookup on negative coordinate monitors
	hitLeft, ok := SelectTargetMonitorByPoint(labeled, -1280, 720)
	if !ok || hitLeft.ProfileKey != leftNeg.ProfileKey {
		t.Fatalf("expected point (-1280, 720) to hit left negative monitor, got ok=%v key=%q", ok, hitLeft.ProfileKey)
	}
	hitTop, ok := SelectTargetMonitorByPoint(labeled, 500, -500)
	if !ok || hitTop.ProfileKey != topNeg.ProfileKey {
		t.Fatalf("expected point (500, -500) to hit top negative monitor, got ok=%v key=%q", ok, hitTop.ProfileKey)
	}

	// ClampBoundsToMonitor preserves negative origin
	clamped := ClampBoundsToMonitor(OverlayBounds{X: -2560, Y: 0, Width: 2560, Height: 1440}, leftNeg)
	if clamped.X != -2560 || clamped.Y != 0 || clamped.Width != 2560 || clamped.Height != 1440 {
		t.Fatalf("expected negative monitor bounds preserved, got %+v", clamped)
	}

	// ComputePhysicalMinimapRect with negative window origin and 1.25 DPR
	physRect, dpr, ok := ComputePhysicalMinimapRect(-2560, 0, MinimapClientRect{
		Visible: true,
		Left:    20,
		Top:     40,
		Width:   320,
		Height:  320,
		DPR:     1.25,
	})
	if !ok || dpr != 1.25 || physRect.Left != -2535 || physRect.Top != 50 || physRect.Right != -2135 || physRect.Bottom != 450 {
		t.Fatalf("unexpected negative-origin physical minimap rect: ok=%v dpr=%v rect=%+v", ok, dpr, physRect)
	}

	// 150% DPI on 1920x1080 physical => 1280x720 logical CSS viewport: inner layout must clamp to 1280x720
	cfg := DefaultOverlayConfig()
	cfg.Bounds = OverlayBounds{X: 0, Y: 0, Width: 1920, Height: 1080}
	cfg.MinimapSize = 400
	cfg.MinimapOffsetX = 1600
	cfg.MinimapOffsetY = 900
	prof := ProfileFromConfig(cfg, mainHiDPI)
	ApplyMonitorProfile(&cfg, prof, mainHiDPI)
	if cfg.MinimapOffsetX+cfg.MinimapSize > 1280 || cfg.MinimapOffsetY+cfg.MinimapSize > 720 {
		t.Fatalf("expected HiDPI inner layout clamped to logical 1280x720, got size=%d x=%d y=%d", cfg.MinimapSize, cfg.MinimapOffsetX, cfg.MinimapOffsetY)
	}
}

func TestMonitorSwitchDeduplication(t *testing.T) {
	s1 := MonitorTargetState{
		MonitorHandle: 0x1001,
		ProfileKey:    "MON_A@2560x1440",
		Bounds:        OverlayBounds{X: 1920, Y: 0, Width: 2560, Height: 1440},
		DPI:           96,
	}
	if !ShouldMigrateOverlay(MonitorTargetState{}, false, s1) {
		t.Fatalf("expected initial target without prev state to migrate")
	}
	if ShouldMigrateOverlay(s1, true, s1) {
		t.Fatalf("expected identical MonitorTargetState to skip migration (deduplication)")
	}

	diffHandle := s1
	diffHandle.MonitorHandle = 0x1002
	if !ShouldMigrateOverlay(s1, true, diffHandle) {
		t.Fatalf("expected handle change to trigger migration")
	}

	diffBounds := s1
	diffBounds.Bounds.X = -2560
	if !ShouldMigrateOverlay(s1, true, diffBounds) {
		t.Fatalf("expected negative topology bounds change to trigger migration")
	}

	diffDPI := s1
	diffDPI.DPI = 144
	if !ShouldMigrateOverlay(s1, true, diffDPI) {
		t.Fatalf("expected DPI change to trigger migration")
	}
}

func TestTargetMonitorConfigPersistence(t *testing.T) {
	dir := t.TempDir()
	routesDir := filepath.Join(dir, "routes")
	mgr := NewManager(dir, routesDir)
	defer mgr.Close()

	if snap := mgr.Snapshot(); snap.Config.TargetMonitorMode != "auto_game" {
		t.Fatalf("expected default target_monitor_mode=auto_game, got %q", snap.Config.TargetMonitorMode)
	}

	cfg, err := mgr.UpdateConfig(map[string]any{
		"target_monitor_mode": "manual",
		"target_monitor_key":  "DISPLAY_DELA123@2560x1440",
	})
	if err != nil {
		t.Fatalf("UpdateConfig failed: %v", err)
	}
	if cfg.TargetMonitorMode != "manual" || cfg.TargetMonitorKey != "DISPLAY_DELA123@2560x1440" {
		t.Fatalf("unexpected target monitor config: %+v", cfg)
	}

	mgr2 := NewManager(dir, routesDir)
	defer mgr2.Close()
	snap2 := mgr2.Snapshot()
	if snap2.Config.TargetMonitorMode != "manual" || snap2.Config.TargetMonitorKey != "DISPLAY_DELA123@2560x1440" {
		t.Fatalf("reloaded target monitor config mismatch: %+v", snap2.Config)
	}
}

func TestOverlayAutoRestoreBgInAirDefaultAndLegacyPersistence(t *testing.T) {
	def := DefaultOverlayConfig()
	if def.OverlayAutoRestoreBgInAir == nil || !*def.OverlayAutoRestoreBgInAir {
		t.Fatalf("expected DefaultOverlayConfig().OverlayAutoRestoreBgInAir to default to true")
	}

	dir := t.TempDir()
	routesDir := filepath.Join(dir, "routes")
	if err := os.MkdirAll(routesDir, 0o755); err != nil {
		t.Fatalf("mkdir failed: %v", err)
	}
	// Legacy config missing overlay_auto_restore_bg_in_air must default to true
	legacyJSON := `{"opacity": 0.9, "overlay_map_bg_opacity": 0.0}`
	if err := os.WriteFile(filepath.Join(routesDir, "overlay_config.json"), []byte(legacyJSON), 0o644); err != nil {
		t.Fatalf("write legacy config failed: %v", err)
	}

	mgr := NewManager(dir, routesDir)
	defer mgr.Close()
	snap := mgr.Snapshot()
	if snap.Config.OverlayAutoRestoreBgInAir == nil || !*snap.Config.OverlayAutoRestoreBgInAir {
		t.Fatalf("expected legacy config OverlayAutoRestoreBgInAir to default to true")
	}

	// Verify CloneOverlayConfig deep-copies pointer independently
	cloned := CloneOverlayConfig(snap.Config)
	*cloned.OverlayAutoRestoreBgInAir = false
	if !*mgr.Snapshot().Config.OverlayAutoRestoreBgInAir {
		t.Fatalf("expected CloneOverlayConfig to isolate OverlayAutoRestoreBgInAir pointer")
	}

	// Persist false to disk and reload
	cfg, err := mgr.UpdateConfig(map[string]any{
		"overlay_auto_restore_bg_in_air": false,
	})
	if err != nil {
		t.Fatalf("UpdateConfig failed: %v", err)
	}
	if cfg.OverlayAutoRestoreBgInAir == nil || *cfg.OverlayAutoRestoreBgInAir {
		t.Fatalf("expected OverlayAutoRestoreBgInAir=false after update")
	}

	mgr2 := NewManager(dir, routesDir)
	defer mgr2.Close()
	snap2 := mgr2.Snapshot()
	if snap2.Config.OverlayAutoRestoreBgInAir == nil || *snap2.Config.OverlayAutoRestoreBgInAir {
		t.Fatalf("expected persisted OverlayAutoRestoreBgInAir=false after reload")
	}

	// Verify AutoAlign(true) refuses air context immediately with user-facing message
	mgr2.SetAutoAlignSource(func() MatchAlignContext {
		return MatchAlignContext{
			InMatch:       true,
			IsGroundScale: false,
			IsAirContext:  true,
			MapGeneration: 1,
			PlayerAlive:   true,
			MapImageBytes: []byte{1, 2, 3, 4},
		}
	})
	if _, err := mgr2.AutoAlign(true); err == nil || err.Error() != "当前为空战/空中模式，无右下角原生小地图，无需贴合" {
		t.Fatalf("expected air context AutoAlign error, got: %v", err)
	}
}

func TestAirManualBgOpacityRuntimeSessionIsolation(t *testing.T) {
	dir := t.TempDir()
	routesDir := filepath.Join(dir, "routes")
	if err := os.MkdirAll(routesDir, 0o755); err != nil {
		t.Fatalf("mkdir failed: %v", err)
	}
	if err := os.WriteFile(filepath.Join(routesDir, "overlay_config.json"), []byte(`{"opacity": 0.9, "overlay_map_bg_opacity": 0.0, "overlay_auto_restore_bg_in_air": true}`), 0o644); err != nil {
		t.Fatalf("write config failed: %v", err)
	}

	mgr := NewManager(dir, routesDir)
	defer mgr.Close()

	v := 0.35
	ret := mgr.SetAirManualBgOpacity(&v)
	if ret == nil || math.Abs(*ret-0.35) > 1e-6 {
		t.Fatalf("expected SetAirManualBgOpacity to return 0.35, got %v", ret)
	}
	// Mutating returned pointer must not affect manager internal state
	*ret = 0.99
	snap := mgr.Snapshot()
	if snap.AirManualBgOpacity == nil || math.Abs(*snap.AirManualBgOpacity-0.35) > 1e-6 {
		t.Fatalf("expected isolated AirManualBgOpacity=0.35 in snapshot, got %v", snap.AirManualBgOpacity)
	}
	if snap.Config.OverlayMapBgOpacity == nil || *snap.Config.OverlayMapBgOpacity != 0.0 {
		t.Fatalf("expected persisted ground OverlayMapBgOpacity=0.0 untouched, got %v", snap.Config.OverlayMapBgOpacity)
	}

	// Reload from disk: session override must NOT persist to disk
	mgrReload := NewManager(dir, routesDir)
	defer mgrReload.Close()
	snapReload := mgrReload.Snapshot()
	if snapReload.AirManualBgOpacity != nil {
		t.Fatalf("expected AirManualBgOpacity=nil on fresh restart, got %v", *snapReload.AirManualBgOpacity)
	}
	if snapReload.Config.OverlayMapBgOpacity == nil || *snapReload.Config.OverlayMapBgOpacity != 0.0 {
		t.Fatalf("expected ground OverlayMapBgOpacity=0.0 after reload, got %v", snapReload.Config.OverlayMapBgOpacity)
	}

	// Disabling overlay_auto_restore_bg_in_air clears runtime override
	if _, err := mgr.UpdateConfig(map[string]any{"overlay_auto_restore_bg_in_air": false}); err != nil {
		t.Fatalf("UpdateConfig failed: %v", err)
	}
	if snapCleared := mgr.Snapshot(); snapCleared.AirManualBgOpacity != nil {
		t.Fatalf("expected AirManualBgOpacity=nil after disabling auto-restore, got %v", *snapCleared.AirManualBgOpacity)
	}
}
