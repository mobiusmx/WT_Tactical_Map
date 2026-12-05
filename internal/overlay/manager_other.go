//go:build !windows

package overlay

import (
	"fmt"
	"time"
)

type Manager struct {
	sharedCore
}

func NewManager(baseDir, routesDir string) *Manager {
	return &Manager{
		sharedCore: newSharedCore(baseDir, routesDir, false),
	}
}

func (m *Manager) SetOnChange(fn func()) {
	m.mu.Lock()
	m.onChange = fn
	m.mu.Unlock()
}

func (m *Manager) notify() {
	m.mu.Lock()
	fn := m.onChange
	m.mu.Unlock()
	if fn != nil {
		fn()
	}
}

func (m *Manager) StartListeners(enableHotkeys bool) {}

func (m *Manager) Start(baseURL string) error {
	return fmt.Errorf("桌面透明穿透悬浮窗仅支持 Windows 系统；可使用网页叠加模式 %s/?mode=overlay", baseURL)
}

func (m *Manager) Stop() error {
	return nil
}

func (m *Manager) Close() {}

func (m *Manager) ToggleVisible() bool {
	m.mu.Lock()
	m.visible = !m.visible
	v := m.visible
	m.mu.Unlock()
	m.notify()
	return v
}

func (m *Manager) SetVisible(v bool) bool {
	m.mu.Lock()
	m.visible = v
	m.mu.Unlock()
	m.notify()
	return v
}

func (m *Manager) ToggleInteractive() bool {
	m.mu.Lock()
	m.interactive = !m.interactive
	v := m.interactive
	m.mu.Unlock()
	m.notify()
	return v
}

func (m *Manager) SetInteractive(v bool) bool {
	m.mu.Lock()
	m.interactive = v
	m.mu.Unlock()
	m.notify()
	return v
}

// SetAirManualBgOpacity sets or clears the runtime-only air-mode background opacity override.
func (m *Manager) SetAirManualBgOpacity(v *float64) *float64 {
	m.mu.Lock()
	out := m.setAirManualBgOpacityLocked(v)
	m.mu.Unlock()
	m.notify()
	return out
}

func (m *Manager) FitTargetMonitor() OverlayBounds {
	return m.FitPrimaryMonitor()
}

func (m *Manager) RefreshMonitors() OverlaySnapshot {
	mons := enumerateMonitors()
	m.mu.Lock()
	m.monitors = mons
	if len(mons) > 0 && m.activeMonitorKey == "" {
		m.activeMonitorKey = mons[0].ProfileKey
	}
	snap := m.snapshotLocked()
	m.mu.Unlock()
	return snap
}

func (m *Manager) FitPrimaryMonitor() OverlayBounds {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.cfg.Bounds
}

func (m *Manager) SetBounds(b OverlayBounds, saveNow bool) OverlayBounds {
	m.mu.Lock()
	m.cfg.Bounds = b
	if saveNow {
		_ = saveOverlayConfig(m.configPath, m.cfg)
	}
	out := m.cfg.Bounds
	m.mu.Unlock()
	m.notify()
	return out
}

func (m *Manager) UpdateConfig(patch map[string]any) (OverlayConfig, error) {
	m.mu.Lock()
	err := m.applyConfigPatchLocked(patch)
	cfg := CloneOverlayConfig(m.cfg)
	m.mu.Unlock()
	if err == nil {
		m.notify()
	}
	return cfg, err
}

func (m *Manager) SetHotkeyCapture(capturing bool) {
	m.mu.Lock()
	m.hotkeyCaptureActive = capturing
	m.mu.Unlock()
	m.notify()
}

func (m *Manager) TriggerAchievement(tier, title, subtitle, badge string, durationMs int) AchievementEvent {
	m.mu.Lock()
	evt := m.pushAchievementLocked(tier, title, subtitle, badge, durationMs)
	m.mu.Unlock()
	m.notify()
	return evt
}

func (m *Manager) SetMinimapRect(r MinimapClientRect) {
	m.mu.Lock()
	m.minimapRect = r
	m.mu.Unlock()
}

func (m *Manager) CheckFullscreenNow() FullscreenStatus {
	m.mu.Lock()
	m.fullscreen.LastCheckedAtTs = float64(time.Now().UnixNano()) / 1e9
	st := m.fullscreen
	m.mu.Unlock()
	return st
}

func (m *Manager) DismissFullscreenWarning() {
	m.mu.Lock()
	m.fullscreenDismissed = true
	m.fullscreen.WarningActive = false
	m.mu.Unlock()
	m.notify()
}

func (m *Manager) AutoAlign(manual bool) (*AutoAlignMatch, error) {
	return nil, fmt.Errorf("视觉自动贴合仅支持 Windows 桌面悬浮窗")
}

func (m *Manager) StartTwoPointAlign() error {
	return fmt.Errorf("两点框选贴合仅支持 Windows 桌面悬浮窗")
}

func (m *Manager) FinishTwoPointAlign(keepInteractive bool) {
	m.mu.Lock()
	m.twoPointAlignActive = false
	m.interactive = keepInteractive
	m.mu.Unlock()
	m.notify()
}

func (m *Manager) Snapshot() OverlaySnapshot {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.snapshotLocked()
}
