//go:build windows

package overlay

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")
	dwmapi   = syscall.NewLazyDLL("dwmapi.dll")
	shell32  = syscall.NewLazyDLL("shell32.dll")

	procSetProcessDpiAwarenessContext = user32.NewProc("SetProcessDpiAwarenessContext")
	procSetProcessDPIAware            = user32.NewProc("SetProcessDPIAware")
	procGetSystemMetrics              = user32.NewProc("GetSystemMetrics")
	procIsWindow                      = user32.NewProc("IsWindow")
	procIsWindowVisible               = user32.NewProc("IsWindowVisible")
	procGetWindowLongPtrW             = user32.NewProc("GetWindowLongPtrW")
	procSetWindowLongPtrW             = user32.NewProc("SetWindowLongPtrW")
	procSetLayeredWindowAttributes    = user32.NewProc("SetLayeredWindowAttributes")
	procSetWindowPos                  = user32.NewProc("SetWindowPos")
	procShowWindow                    = user32.NewProc("ShowWindow")
	procPostMessageW                  = user32.NewProc("PostMessageW")
	procGetForegroundWindow           = user32.NewProc("GetForegroundWindow")
	procGetWindowThreadProcessId      = user32.NewProc("GetWindowThreadProcessId")
	procGetWindowRect                 = user32.NewProc("GetWindowRect")
	procMonitorFromWindow             = user32.NewProc("MonitorFromWindow")
	procGetMonitorInfoW               = user32.NewProc("GetMonitorInfoW")
	procGetAsyncKeyState              = user32.NewProc("GetAsyncKeyState")
	procGetKeyState                   = user32.NewProc("GetKeyState")
	procGetCursorInfo                 = user32.NewProc("GetCursorInfo")

	procOpenProcess               = kernel32.NewProc("OpenProcess")
	procCloseHandle               = kernel32.NewProc("CloseHandle")
	procQueryFullProcessImageName = kernel32.NewProc("QueryFullProcessImageNameW")

	procDwmSetWindowAttribute = dwmapi.NewProc("DwmSetWindowAttribute")

	procSHQueryUserNotificationState = shell32.NewProc("SHQueryUserNotificationState")
)

const (
	smCxScreen = 0
	smCyScreen = 1

	gwlStyle   = -16
	gwlExStyle = -20

	wsPopup       = 0x80000000
	wsVisible     = 0x10000000
	wsCaption     = 0x00C00000
	wsThickFrame  = 0x00040000
	wsSysMenu     = 0x00080000
	wsMinimizeBox = 0x00020000
	wsMaximizeBox = 0x00010000
	wsBorder      = 0x00800000

	wsExTopMost     = 0x00000008
	wsExTransparent = 0x00000020
	wsExToolWindow  = 0x00000080
	wsExAppWindow   = 0x00040000
	wsExLayered     = 0x00080000
	wsExNoActivate  = 0x08000000

	lwaAlpha    = 0x00000002

	hwndTopMost    = ^uintptr(0) // -1
	swpNoSize      = 0x0001
	swpNoMove      = 0x0002
	swpNoZOrder    = 0x0004
	swpNoActivate  = 0x0010
	swpFrameChange = 0x0020
	swpShowWindow  = 0x0040

	swHide           = 0
	swShowNoActivate = 4
	swShow           = 5

	wmClose = 0x0010

	dwmwaNCRenderingPolicy       = 2
	dwmncrpDisabled              = 1
	dwmwaWindowCornerPreference  = 33
	dwmwcpDoNotRound             = 1
	monitorDefaultToNearest      = 2
	processQueryLimitedInfo      = 0x1000
	qunsRunningD3DFullScreen     = 3
	vkControl                    = 0x11
	vkMenu                       = 0x12
	vkShift                      = 0x10
	vkLShift                     = 0xA0
	vkRShift                     = 0xA1
	vkLControl                   = 0xA2
	vkRControl                   = 0xA3
	vkLMenu                      = 0xA4
	vkRMenu                      = 0xA5
	vkEscape                     = 0x1B
	vkNumLock                    = 0x90
	vkLButton                    = 0x01
	vkRButton                    = 0x02
	cursorShowing                = 0x00000001
	dpiAwarenessPerMonitorV2     = ^uintptr(3)
	fullscreenWarningHoldTimeout = 5 * time.Minute
)

type winRect struct {
	Left   int32
	Top    int32
	Right  int32
	Bottom int32
}

type monitorInfo struct {
	CbSize    uint32
	RcMonitor winRect
	RcWork    winRect
	DwFlags   uint32
}

var (
	dpiInitOnce sync.Once
)

func ensureProcessDPIAwareness() {
	dpiInitOnce.Do(func() {
		if procSetProcessDpiAwarenessContext.Find() == nil {
			r1, _, _ := procSetProcessDpiAwarenessContext.Call(dpiAwarenessPerMonitorV2)
			if r1 != 0 {
				return
			}
		}
		if procSetProcessDPIAware.Find() == nil {
			_, _, _ = procSetProcessDPIAware.Call()
		}
	})
}

func primaryMonitorBounds() OverlayBounds {
	ensureProcessDPIAwareness()
	w, _, _ := procGetSystemMetrics.Call(smCxScreen)
	h, _, _ := procGetSystemMetrics.Call(smCyScreen)
	iw := int(w)
	ih := int(h)
	if iw < 640 {
		iw = 1920
	}
	if ih < 480 {
		ih = 1080
	}
	return OverlayBounds{X: 0, Y: 0, Width: iw, Height: ih}
}

func getWindowLongPtr(hwnd uintptr, idx int32) uintptr {
	r1, _, _ := procGetWindowLongPtrW.Call(hwnd, uintptr(int64(idx)))
	return r1
}

func setWindowLongPtr(hwnd uintptr, idx int32, val uintptr) uintptr {
	r1, _, _ := procSetWindowLongPtrW.Call(hwnd, uintptr(int64(idx)), val)
	return r1
}

type winCursorInfo struct {
	CbSize      uint32
	Flags       uint32
	HCursor     uintptr
	PtScreenPos struct{ X, Y int32 }
}

func queryCursorScreenPos() (x, y int32, visible bool, ok bool) {
	if procGetCursorInfo.Find() == nil {
		var ci winCursorInfo
		ci.CbSize = uint32(unsafe.Sizeof(ci))
		if r1, _, _ := procGetCursorInfo.Call(uintptr(unsafe.Pointer(&ci))); r1 != 0 {
			return ci.PtScreenPos.X, ci.PtScreenPos.Y, (ci.Flags & cursorShowing) != 0, true
		}
	}
	var pt struct{ X, Y int32 }
	if r1, _, _ := procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt))); r1 != 0 {
		return pt.X, pt.Y, true, true
	}
	return 0, 0, false, false
}

func isKeyDown(vk uint16) bool {
	r1, _, _ := procGetAsyncKeyState.Call(uintptr(vk))
	return (r1 & 0x8000) != 0
}

func isCtrlDown() bool {
	return isKeyDown(vkControl) || isKeyDown(vkLControl) || isKeyDown(vkRControl)
}

func isAltDown() bool {
	return isKeyDown(vkMenu) || isKeyDown(vkLMenu) || isKeyDown(vkRMenu)
}

func isShiftDown() bool {
	return isKeyDown(vkShift) || isKeyDown(vkLShift) || isKeyDown(vkRShift)
}

func isNumLockOn() bool {
	if procGetKeyState.Find() != nil {
		return true
	}
	r1, _, _ := procGetKeyState.Call(uintptr(vkNumLock))
	return (r1 & 0x0001) != 0
}

func isHotkeyVKDown(key string, vk uint16) bool {
	switch vk {
	case vkControl:
		return isCtrlDown()
	case vkMenu:
		return isAltDown()
	case vkShift:
		return isShiftDown()
	}
	if isKeyDown(vk) {
		return true
	}
	if !isNumLockOn() {
		if fbVK, hasFB := NumpadFallbackVK(key); hasFB && isKeyDown(fbVK) {
			return true
		}
	}
	return false
}

type Manager struct {
	sharedCore
	hwnd           uintptr
	wvHost         *webview2Host
	floatBtn       *floatButton
	stopCh         chan struct{}
	listenersOnce  sync.Once
	toastTimer     *time.Timer
	boundsSaveTime *time.Timer
	displayTimer   *time.Timer
	saveMu         sync.Mutex
	startMu        sync.Mutex
}

func NewManager(baseDir, routesDir string) *Manager {
	ensureProcessDPIAwareness()
	m := &Manager{
		sharedCore: newSharedCore(baseDir, routesDir, true),
		stopCh:     make(chan struct{}),
	}
	m.floatBtn = newFloatButton(m)
	return m
}

func (m *Manager) getFloatButtonState() floatBtnState {
	m.mu.Lock()
	defer m.mu.Unlock()
	return floatBtnState{
		running:     m.running,
		enabled:     m.cfg.FloatButtonEnabled,
		visible:     m.visible,
		interactive: m.interactive,
		posSet:      m.cfg.FloatButtonPosSet,
		x:           m.cfg.FloatButtonX,
		y:           m.cfg.FloatButtonY,
	}
}

func (m *Manager) syncFloatButton() {
	if m.floatBtn != nil {
		m.floatBtn.Sync()
	}
}

func (m *Manager) SetFloatButtonPos(x, y int) {
	m.mu.Lock()
	m.cfg.FloatButtonPosSet = true
	m.cfg.FloatButtonX = x
	m.cfg.FloatButtonY = y
	m.cfg = ValidateAndClamp(m.cfg)
	m.syncCurrentMonitorProfileLocked()
	_ = saveOverlayConfig(m.configPath, m.cfg)
	m.mu.Unlock()
	m.notify()
}

func (m *Manager) pickTargetMonitorLocked() (MonitorDescriptor, bool) {
	monitors := enumerateMonitors()
	if len(monitors) == 0 {
		return MonitorDescriptor{}, false
	}
	return SelectTargetMonitor(monitors, m.cfg.Bounds, nil)
}

func (m *Manager) applyMonitorProfileLocked(mon MonitorDescriptor) {
	var prof MonitorLayoutProfile
	if existing, ok := m.cfg.MonitorProfiles[mon.ProfileKey]; ok {
		prof = existing
	} else {
		prof = BuildDefaultMonitorProfile(mon)
	}
	ApplyMonitorProfile(&m.cfg, prof, mon)
}

func (m *Manager) syncCurrentMonitorProfileLocked() {
	mon, ok := m.pickTargetMonitorLocked()
	if !ok {
		return
	}
	prof := ProfileFromConfig(m.cfg, mon)
	ApplyMonitorProfile(&m.cfg, prof, mon)
}

func (m *Manager) ScheduleDisplayChange() {
	m.saveMu.Lock()
	if m.displayTimer != nil {
		m.displayTimer.Stop()
	}
	m.displayTimer = time.AfterFunc(250*time.Millisecond, func() {
		m.HandleDisplayChange()
	})
	m.saveMu.Unlock()
}

func (m *Manager) HandleDisplayChange() {
	m.mu.Lock()
	monitors := enumerateMonitors()
	if len(monitors) == 0 {
		m.mu.Unlock()
		return
	}
	var mon MonitorDescriptor
	var ok bool
	// Prefer a monitor whose saved profile differs from current or matches current bounds
	if m.cfg.ActiveMonitorProfile != "" {
		for _, cand := range monitors {
			if cand.ProfileKey == m.cfg.ActiveMonitorProfile {
				mon = cand
				ok = true
				break
			}
		}
	}
	if !ok {
		mon, ok = SelectTargetMonitor(monitors, m.cfg.Bounds, nil)
	}
	if !ok {
		m.mu.Unlock()
		return
	}
	m.applyMonitorProfileLocked(mon)
	_ = saveOverlayConfig(m.configPath, m.cfg)
	m.applyWindowStateLocked()
	m.mu.Unlock()

	m.syncFloatButton()
	m.notify()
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

func (m *Manager) StartListeners(enableHotkeys bool) {
	m.listenersOnce.Do(func() {
		m.mu.Lock()
		m.hotkeysEnabled = enableHotkeys && procGetAsyncKeyState.Find() == nil
		m.mu.Unlock()

		go m.fullscreenMonitorLoop()
		go m.minimapHoverLoop()
		if enableHotkeys && procGetAsyncKeyState.Find() == nil {
			go m.hotkeyLoop()
		}
	})
}

func (m *Manager) Start(baseURL string) error {
	m.startMu.Lock()
	defer m.startMu.Unlock()

	ensureProcessDPIAwareness()

	m.mu.Lock()
	if m.running && m.hwnd != 0 {
		r1, _, _ := procIsWindow.Call(m.hwnd)
		if r1 != 0 {
			m.visible = true
			m.applyWindowStateLocked()
			m.mu.Unlock()
			m.syncFloatButton()
			m.notify()
			return nil
		}
		m.running = false
		m.hwnd = 0
		m.wvHost = nil
	}
	m.mu.Unlock()

	bounds := m.resolveInitialBounds()
	profileDir := filepath.Join(m.baseDir, ".webview2_profile")
	_ = os.MkdirAll(profileDir, 0o755)
	targetURL := fmt.Sprintf("%s/?mode=overlay&overlay_host=1", strings.TrimRight(baseURL, "/"))

	host := newWebView2Host(m)
	if err := host.Start(targetURL, profileDir, bounds); err != nil {
		m.mu.Lock()
		m.lastErr = err.Error()
		m.mu.Unlock()
		m.notify()
		return err
	}

	hwnd := host.HWND()
	m.mu.Lock()
	m.wvHost = host
	m.hwnd = hwnd
	m.browserPath = host.RuntimePath()
	m.running = true
	m.visible = true
	m.interactive = false
	m.lastErr = ""
	m.cfg.Bounds = bounds
	_ = saveOverlayConfig(m.configPath, m.cfg)
	m.applyWindowStateLocked()
	m.mu.Unlock()

	if m.floatBtn != nil {
		m.floatBtn.ensureStarted()
	}
	go m.watchWindowLoop(host, hwnd)
	m.notify()
	return nil
}

func (m *Manager) resolveInitialBounds() OverlayBounds {
	m.mu.Lock()
	defer m.mu.Unlock()
	if mon, ok := m.pickTargetMonitorLocked(); ok {
		m.applyMonitorProfileLocked(mon)
		return m.cfg.Bounds
	}
	b := m.cfg.Bounds
	if b.Width >= 320 && b.Height >= 240 {
		return b
	}
	return primaryMonitorBounds()
}

func (m *Manager) applyWindowStateLocked() {
	if !m.running || m.wvHost == nil {
		m.minimapHoverActive = false
		return
	}
	shouldShow := m.visible || m.toastActive
	// Toast-only wakeups when main map is hidden must always remain strictly click-through.
	clickThrough := !m.interactive || (!m.visible && m.toastActive)
	if !clickThrough || !m.visible || !m.cfg.MinimapEnabled {
		m.minimapHoverActive = false
	}

	b := m.cfg.Bounds
	if b.Width < 320 || b.Height < 240 {
		b = primaryMonitorBounds()
		m.cfg.Bounds = b
	}
	m.wvHost.Sync(shouldShow, clickThrough, m.minimapHoverActive, b)
}

func (m *Manager) SetMinimapRect(r MinimapClientRect) {
	m.mu.Lock()
	m.minimapRect = r
	changed := false
	if !r.Visible && m.minimapHoverActive {
		m.minimapHoverActive = false
		m.applyWindowStateLocked()
		changed = true
	}
	m.mu.Unlock()
	if changed {
		m.notify()
	}
}

func (m *Manager) watchWindowLoop(host *webview2Host, hwnd uintptr) {
	ticker := time.NewTicker(800 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-m.stopCh:
			return
		case <-ticker.C:
			r1, _, _ := procIsWindow.Call(hwnd)
			if r1 == 0 {
				m.mu.Lock()
				if m.hwnd == hwnd {
					m.running = false
					m.hwnd = 0
					m.wvHost = nil
					m.interactive = false
					m.toastActive = false
				}
				m.mu.Unlock()
				m.syncFloatButton()
				m.notify()
				return
			}
			m.mu.Lock()
			active := m.running && m.hwnd == hwnd && (m.visible || m.toastActive)
			m.mu.Unlock()
			if active {
				host.EnsureTopMost()
			}
			if m.floatBtn != nil {
				m.floatBtn.EnsureTopMost()
			}
		}
	}
}

func (m *Manager) Stop() error {
	m.startMu.Lock()
	defer m.startMu.Unlock()

	m.mu.Lock()
	host := m.wvHost
	m.running = false
	m.hwnd = 0
	m.wvHost = nil
	m.interactive = false
	m.minimapHoverActive = false
	m.toastActive = false
	m.mu.Unlock()

	if host != nil {
		host.Close()
	}
	m.syncFloatButton()
	m.notify()
	return nil
}

func (m *Manager) Close() {
	select {
	case <-m.stopCh:
	default:
		close(m.stopCh)
	}
	_ = m.Stop()
	if m.floatBtn != nil {
		m.floatBtn.Close()
	}
}

func (m *Manager) ToggleVisible() bool {
	m.mu.Lock()
	m.visible = !m.visible
	if !m.visible {
		m.interactive = false
	}
	v := m.visible
	m.applyWindowStateLocked()
	m.mu.Unlock()
	m.syncFloatButton()
	m.notify()
	return v
}

func (m *Manager) SetVisible(v bool) bool {
	m.mu.Lock()
	m.visible = v
	if !m.visible {
		m.interactive = false
	}
	m.applyWindowStateLocked()
	m.mu.Unlock()
	m.syncFloatButton()
	m.notify()
	return v
}

func (m *Manager) captureAndSaveBoundsLocked() {
	if m.hwnd == 0 {
		return
	}
	var rc winRect
	if r1, _, _ := procGetWindowRect.Call(m.hwnd, uintptr(unsafe.Pointer(&rc))); r1 == 0 {
		return
	}
	w := int(rc.Right - rc.Left)
	h := int(rc.Bottom - rc.Top)
	if w < 320 || h < 240 {
		return
	}
	m.cfg.Bounds = OverlayBounds{
		X:      int(rc.Left),
		Y:      int(rc.Top),
		Width:  w,
		Height: h,
	}
	m.syncCurrentMonitorProfileLocked()
	_ = saveOverlayConfig(m.configPath, m.cfg)
}

func (m *Manager) ToggleInteractive() bool {
	m.mu.Lock()
	wasInteractive := m.interactive
	m.interactive = !m.interactive
	if m.interactive && !m.visible {
		m.visible = true
	}
	if wasInteractive && !m.interactive {
		m.captureAndSaveBoundsLocked()
	}
	v := m.interactive
	m.applyWindowStateLocked()
	m.mu.Unlock()
	m.syncFloatButton()
	m.notify()
	return v
}

func (m *Manager) SetInteractive(v bool) bool {
	m.mu.Lock()
	wasInteractive := m.interactive
	m.interactive = v
	if m.interactive && !m.visible {
		m.visible = true
	}
	if wasInteractive && !m.interactive {
		m.captureAndSaveBoundsLocked()
	}
	m.applyWindowStateLocked()
	m.mu.Unlock()
	m.syncFloatButton()
	m.notify()
	return v
}

func (m *Manager) FitPrimaryMonitor() OverlayBounds {
	m.mu.Lock()
	monitors := enumerateMonitors()
	var targetMon MonitorDescriptor
	found := false
	for _, cand := range monitors {
		if cand.IsPrimary {
			targetMon = cand
			found = true
			break
		}
	}
	if !found && len(monitors) > 0 {
		targetMon = monitors[0]
		found = true
	}
	var b OverlayBounds
	if found {
		prof := BuildDefaultMonitorProfile(targetMon)
		ApplyMonitorProfile(&m.cfg, prof, targetMon)
		b = m.cfg.Bounds
	} else {
		b = primaryMonitorBounds()
		m.cfg.Bounds = b
	}
	_ = saveOverlayConfig(m.configPath, m.cfg)
	m.applyWindowStateLocked()
	m.mu.Unlock()
	m.notify()
	return b
}

func (m *Manager) SetBounds(b OverlayBounds, saveNow bool) OverlayBounds {
	if b.Width < 320 {
		b.Width = 320
	}
	if b.Height < 240 {
		b.Height = 240
	}
	m.mu.Lock()
	m.cfg.Bounds = b
	if mon, ok := SelectTargetMonitor(enumerateMonitors(), b, nil); ok {
		prof := ProfileFromConfig(m.cfg, mon)
		ApplyMonitorProfile(&m.cfg, prof, mon)
		b = m.cfg.Bounds
	}
	m.applyWindowStateLocked()
	cfgCopy := m.cfg
	m.mu.Unlock()

	if saveNow {
		_ = saveOverlayConfig(m.configPath, cfgCopy)
	} else {
		m.saveMu.Lock()
		if m.boundsSaveTime != nil {
			m.boundsSaveTime.Stop()
		}
		m.boundsSaveTime = time.AfterFunc(300*time.Millisecond, func() {
			m.mu.Lock()
			c := m.cfg
			m.mu.Unlock()
			_ = saveOverlayConfig(m.configPath, c)
		})
		m.saveMu.Unlock()
	}
	m.notify()
	return b
}

func (m *Manager) UpdateConfig(patch map[string]any) (OverlayConfig, error) {
	m.mu.Lock()
	err := m.applyConfigPatchLocked(patch)
	if err == nil {
		m.syncCurrentMonitorProfileLocked()
		m.applyWindowStateLocked()
		_ = saveOverlayConfig(m.configPath, m.cfg)
	}
	cfg := m.cfg
	m.mu.Unlock()
	if err == nil {
		m.syncFloatButton()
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
	needWake := m.running && m.hwnd != 0 && !m.visible && m.cfg.AchievementEnabled
	if needWake {
		m.toastActive = true
		m.applyWindowStateLocked()
	}
	m.mu.Unlock()

	if needWake {
		m.saveMu.Lock()
		if m.toastTimer != nil {
			m.toastTimer.Stop()
		}
		hold := time.Duration(evt.DurationMs+700) * time.Millisecond
		m.toastTimer = time.AfterFunc(hold, func() {
			m.mu.Lock()
			m.toastActive = false
			m.applyWindowStateLocked()
			m.mu.Unlock()
			m.notify()
		})
		m.saveMu.Unlock()
	}

	m.notify()
	return evt
}

func (m *Manager) hotkeyLoop() {
	ticker := time.NewTicker(15 * time.Millisecond)
	defer ticker.Stop()

	wasCapturing := false
	var evaluator MultiHotkeyEvaluator

	for {
		select {
		case <-m.stopCh:
			return
		case <-ticker.C:
			now := time.Now()

			m.mu.Lock()
			capturing := m.hotkeyCaptureActive
			hkVis := m.cfg.HotkeyToggleVisible
			hkInt := m.cfg.HotkeyToggleInteractive
			m.mu.Unlock()

			if capturing {
				wasCapturing = true
				continue
			}

			if wasCapturing {
				wasCapturing = false
				evaluator.Reset()
			}

			switch evaluator.Step(now, []HotkeyBinding{hkVis, hkInt}, isHotkeyVKDown) {
			case 0:
				m.ToggleVisible()
			case 1:
				m.ToggleInteractive()
			}
		}
	}
}

// minimapHoverLoop lifts WS_EX_TRANSPARENT strictly over the minimap rect whenever the user's
// cursor is visible and hovering inside it (frame-locked mode), keeping all other regions click-through.
func (m *Manager) minimapHoverLoop() {
	ticker := time.NewTicker(16 * time.Millisecond)
	defer ticker.Stop()

	for {
		select {
		case <-m.stopCh:
			return
		case <-ticker.C:
			m.mu.Lock()
			canEval := m.running && m.visible && !m.interactive && m.cfg.MinimapEnabled && !m.hotkeyCaptureActive && m.hwnd != 0
			hwnd := m.hwnd
			mr := m.minimapRect
			bounds := m.cfg.Bounds
			prevHover := m.minimapHoverActive
			if !canEval {
				changed := false
				if m.minimapHoverActive {
					m.minimapHoverActive = false
					m.applyWindowStateLocked()
					changed = true
				}
				m.mu.Unlock()
				if changed {
					m.notify()
				}
				continue
			}
			m.mu.Unlock()

			cx, cy, curVisible, hasCursor := queryCursorScreenPos()
			mouseBtnDown := isKeyDown(vkLButton) || isKeyDown(vkRButton)

			var physRect ScreenRect
			var hasRect bool
			if hasCursor {
				winX, winY := bounds.X, bounds.Y
				var rc winRect
				if r1, _, _ := procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&rc))); r1 != 0 {
					winX = int(rc.Left)
					winY = int(rc.Top)
				}
				physRect, _, hasRect = ComputePhysicalMinimapRect(winX, winY, mr)
			}

			m.mu.Lock()
			nextHover := EvaluateMinimapHoverMode(MinimapHoverEvalInput{
				Running:             m.running,
				Visible:             m.visible,
				Interactive:         m.interactive,
				MinimapEnabled:      m.cfg.MinimapEnabled,
				HotkeyCaptureActive: m.hotkeyCaptureActive,
				CursorVisible:       curVisible && hasCursor,
				MouseButtonDown:     mouseBtnDown,
				PrevHoverActive:     prevHover,
				CursorX:             cx,
				CursorY:             cy,
				MinimapRect:         physRect,
				HasMinimapRect:      hasRect,
			})
			hoverChanged := nextHover != m.minimapHoverActive
			if hoverChanged {
				m.minimapHoverActive = nextHover
				m.applyWindowStateLocked()
			}
			m.mu.Unlock()
			if hoverChanged {
				m.notify()
			}
		}
	}
}

func isWTProcessName(name string) bool {
	low := strings.ToLower(filepath.Base(strings.TrimSpace(name)))
	return low == "aces.exe" || low == "aces-min-cpu.exe" || low == "wt.exe"
}

func foregroundProcessInfo() (hwnd uintptr, procName string, rect winRect, monRect winRect, ok bool) {
	fg, _, _ := procGetForegroundWindow.Call()
	if fg == 0 {
		return 0, "", rect, monRect, false
	}
	var pid uint32
	_, _, _ = procGetWindowThreadProcessId.Call(fg, uintptr(unsafe.Pointer(&pid)))
	if pid == 0 {
		return fg, "", rect, monRect, false
	}
	hProc, _, _ := procOpenProcess.Call(processQueryLimitedInfo, 0, uintptr(pid))
	if hProc != 0 {
		defer procCloseHandle.Call(hProc)
		var buf [512]uint16
		sz := uint32(len(buf))
		r1, _, _ := procQueryFullProcessImageName.Call(hProc, 0, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&sz)))
		if r1 != 0 && sz > 0 {
			procName = syscall.UTF16ToString(buf[:sz])
		}
	}
	_, _, _ = procGetWindowRect.Call(fg, uintptr(unsafe.Pointer(&rect)))
	hMon, _, _ := procMonitorFromWindow.Call(fg, monitorDefaultToNearest)
	if hMon != 0 {
		var mi monitorInfo
		mi.CbSize = uint32(unsafe.Sizeof(mi))
		r1, _, _ := procGetMonitorInfoW.Call(hMon, uintptr(unsafe.Pointer(&mi)))
		if r1 != 0 {
			monRect = mi.RcMonitor
			ok = true
		}
	}
	return fg, procName, rect, monRect, true
}

func (m *Manager) CheckFullscreenNow() FullscreenStatus {
	now := time.Now()
	var quns uint32
	if procSHQueryUserNotificationState.Find() == nil {
		_, _, _ = procSHQueryUserNotificationState.Call(uintptr(unsafe.Pointer(&quns)))
	}
	_, procName, _, _, _ := foregroundProcessInfo()
	isWT := isWTProcessName(procName)
	exclusive := quns == qunsRunningD3DFullScreen

	m.mu.Lock()
	defer m.mu.Unlock()

	if isWT {
		m.fullscreen.GameRunning = true
		m.fullscreen.GameProcess = filepath.Base(procName)
	}
	m.fullscreen.LastCheckedAtTs = float64(now.UnixNano()) / 1e9

	if exclusive && isWT {
		m.exclusiveSeenAt = now
		m.fullscreen.Exclusive = true
		if !m.fullscreenDismissed {
			m.fullscreen.WarningActive = true
			m.fullscreen.Message = "检测到《战争雷霆》正处于独占全屏模式，系统置顶悬浮窗可能被画面遮挡；建议在游戏图像设置中切换为「无边框窗口模式（Fullscreen Window）」。"
		}
	} else if isWT && !exclusive {
		// User switched WT to borderless/windowed: clear latched warning
		m.exclusiveSeenAt = time.Time{}
		m.fullscreen.Exclusive = false
		m.fullscreen.WarningActive = false
		m.fullscreen.Message = ""
		m.fullscreenDismissed = false
	} else {
		// User Alt-Tabbed to browser/settings: keep warning latched within hold timeout
		if !m.exclusiveSeenAt.IsZero() && now.Sub(m.exclusiveSeenAt) < fullscreenWarningHoldTimeout && !m.fullscreenDismissed {
			m.fullscreen.Exclusive = true
			m.fullscreen.WarningActive = true
			m.fullscreen.Message = "检测到《战争雷霆》此前处于独占全屏模式，悬浮窗可能被遮挡；建议在游戏图像设置中切换为「无边框窗口模式（Fullscreen Window）」。"
		} else {
			m.fullscreen.Exclusive = false
			m.fullscreen.WarningActive = false
		}
	}
	return m.fullscreen
}

func (m *Manager) DismissFullscreenWarning() {
	m.mu.Lock()
	m.fullscreenDismissed = true
	m.fullscreen.WarningActive = false
	m.mu.Unlock()
	m.notify()
}

func (m *Manager) fullscreenMonitorLoop() {
	ticker := time.NewTicker(1500 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-m.stopCh:
			return
		case <-ticker.C:
			m.mu.Lock()
			prevWarn := m.fullscreen.WarningActive
			prevExcl := m.fullscreen.Exclusive
			m.mu.Unlock()

			st := m.CheckFullscreenNow()
			if st.WarningActive != prevWarn || st.Exclusive != prevExcl {
				m.notify()
			}
		}
	}
}

func (m *Manager) Snapshot() OverlaySnapshot {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.snapshotLocked()
}
