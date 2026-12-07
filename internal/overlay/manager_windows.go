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

	"wt-tactical-map/internal/crashlog"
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

func EnsureProcessDPIAwareness() {
	ensureProcessDPIAwareness()
}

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
	alignMu        sync.Mutex
}

func NewManager(baseDir, routesDir string) *Manager {
	ensureProcessDPIAwareness()
	m := &Manager{
		sharedCore: newSharedCore(baseDir, routesDir, true),
		stopCh:     make(chan struct{}),
	}
	m.monitors = enumerateMonitors()
	m.floatBtn = newFloatButton(m)
	return m
}

func isWindowVisible(hwnd uintptr) bool {
	if hwnd == 0 {
		return false
	}
	vis, _, _ := procIsWindowVisible.Call(hwnd)
	return vis != 0
}

func (m *Manager) getFloatButtonState() floatBtnState {
	m.mu.Lock()
	defer m.mu.Unlock()
	return floatBtnState{
		running:      m.running,
		enabled:      m.cfg.FloatButtonEnabled && !m.capturingHide,
		visible:      m.visible,
		interactive:  m.interactive,
		posSet:       m.cfg.FloatButtonPosSet,
		x:            m.cfg.FloatButtonX,
		y:            m.cfg.FloatButtonY,
		anchorBounds: m.cfg.Bounds,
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

func monitorsEqual(a, b []MonitorDescriptor) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].ProfileKey != b[i].ProfileKey ||
			a[i].Label != b[i].Label ||
			a[i].DPI != b[i].DPI ||
			a[i].MonitorRect != b[i].MonitorRect ||
			a[i].IsPrimary != b[i].IsPrimary {
			return false
		}
	}
	return true
}

func (m *Manager) pickTargetMonitorLocked() (MonitorDescriptor, bool) {
	monitors := enumerateMonitors()
	if len(monitors) == 0 {
		return MonitorDescriptor{}, false
	}
	if m.cfg.ActiveMonitorProfile != "" {
		if mon, ok := MatchMonitorByKey(monitors, m.cfg.ActiveMonitorProfile); ok {
			return mon, true
		}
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

func (m *Manager) applyMonitorProfileForMigrationLocked(mon MonitorDescriptor, forceFullBounds bool) {
	var prof MonitorLayoutProfile
	if existing, ok := m.cfg.MonitorProfiles[mon.ProfileKey]; ok {
		prof = existing
	} else {
		prof = BuildDefaultMonitorProfile(mon)
	}
	if forceFullBounds {
		prof.Bounds = monitorFullBounds(mon)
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

func (m *Manager) reconcileTargetMonitor(force bool) bool {
	monitors := enumerateMonitors()
	gameMon, gameHMon, _, hasGame := findWarThunderMonitor(monitors)
	var gameMonPtr *MonitorDescriptor
	nextGameKey := ""
	if hasGame {
		gm := gameMon
		gameMonPtr = &gm
		nextGameKey = gm.ProfileKey
	}

	m.mu.Lock()
	metaChanged := !monitorsEqual(m.monitors, monitors) || m.gameMonitorKey != nextGameKey
	m.monitors = monitors
	m.gameMonitorKey = nextGameKey

	if !force && m.interactive {
		m.mu.Unlock()
		if metaChanged {
			m.notify()
		}
		return false
	}

	targetMon, targetHMon, ok := ResolveTargetMonitor(
		monitors,
		m.cfg.TargetMonitorMode,
		m.cfg.TargetMonitorKey,
		m.cfg.ActiveMonitorProfile,
		m.cfg.Bounds,
		gameMonPtr,
		gameHMon,
	)
	if !ok {
		m.mu.Unlock()
		if metaChanged {
			m.notify()
		}
		return false
	}

	nextState := MonitorTargetState{
		MonitorHandle: targetHMon,
		ProfileKey:    targetMon.ProfileKey,
		Bounds:        monitorFullBounds(targetMon),
		DPI:           targetMon.DPI,
	}

	needMigrate := force || ShouldMigrateOverlay(m.lastMonitorTarget, m.hasMonitorTarget, nextState)
	if !needMigrate && m.cfg.Bounds != nextState.Bounds {
		needMigrate = true
	}

	if needMigrate {
		m.applyMonitorProfileForMigrationLocked(targetMon, true)
		m.activeMonitorKey = targetMon.ProfileKey
		m.lastMonitorTarget = nextState
		m.hasMonitorTarget = true
		_ = saveOverlayConfig(m.configPath, m.cfg)
		m.applyWindowStateLocked()
		m.mu.Unlock()

		m.syncFloatButton()
		m.notify()
		return true
	}

	if m.activeMonitorKey != targetMon.ProfileKey {
		m.activeMonitorKey = targetMon.ProfileKey
		metaChanged = true
	}
	m.mu.Unlock()

	if metaChanged {
		m.notify()
	}
	return false
}

func (m *Manager) RefreshMonitors() OverlaySnapshot {
	m.reconcileTargetMonitor(false)
	return m.Snapshot()
}

func (m *Manager) ScheduleDisplayChange() {
	m.saveMu.Lock()
	if m.displayTimer != nil {
		m.displayTimer.Stop()
	}
	m.displayTimer = time.AfterFunc(120*time.Millisecond, func() {
		defer crashlog.Recover("overlay.displayChangeTimer")
		m.HandleDisplayChange()
	})
	m.saveMu.Unlock()
}

func (m *Manager) HandleDisplayChange() {
	m.reconcileTargetMonitor(false)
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
		go m.monitorFollowLoop()
		go m.autoAlignLoop()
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
	monitors := enumerateMonitors()
	gameMon, gameHMon, _, hasGame := findWarThunderMonitor(monitors)
	var gameMonPtr *MonitorDescriptor
	nextGameKey := ""
	if hasGame {
		gm := gameMon
		gameMonPtr = &gm
		nextGameKey = gm.ProfileKey
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	m.monitors = monitors
	m.gameMonitorKey = nextGameKey

	if targetMon, targetHMon, ok := ResolveTargetMonitor(
		monitors,
		m.cfg.TargetMonitorMode,
		m.cfg.TargetMonitorKey,
		m.cfg.ActiveMonitorProfile,
		m.cfg.Bounds,
		gameMonPtr,
		gameHMon,
	); ok {
		m.applyMonitorProfileForMigrationLocked(targetMon, true)
		m.activeMonitorKey = targetMon.ProfileKey
		m.lastMonitorTarget = MonitorTargetState{
			MonitorHandle: targetHMon,
			ProfileKey:    targetMon.ProfileKey,
			Bounds:        monitorFullBounds(targetMon),
			DPI:           targetMon.DPI,
		}
		m.hasMonitorTarget = true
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
	shouldShow := (m.visible || m.toastActive) && !m.capturingHide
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
	if m.casMinimapAutoHidden != r.CasAutoHidden {
		m.casMinimapAutoHidden = r.CasAutoHidden
		changed = true
	}
	if !r.CasAutoHidden && m.casMinimapTempReveal {
		m.casMinimapTempReveal = false
		changed = true
	}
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
	defer crashlog.Recover("overlay.watchWindowLoop")
	ticker := time.NewTicker(800 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-m.stopCh:
			return
		case <-ticker.C:
			var closed bool
			func() {
				defer crashlog.Recover("overlay.watchWindowLoop.tick")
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
					closed = true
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
			}()
			if closed {
				return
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
	m.twoPointAlignActive = false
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
	m.saveMu.Lock()
	if m.toastTimer != nil {
		m.toastTimer.Stop()
		m.toastTimer = nil
	}
	if m.boundsSaveTime != nil {
		m.boundsSaveTime.Stop()
		m.boundsSaveTime = nil
	}
	if m.displayTimer != nil {
		m.displayTimer.Stop()
		m.displayTimer = nil
	}
	m.saveMu.Unlock()
	_ = m.Stop()
	if m.floatBtn != nil {
		m.floatBtn.Close()
	}
}

func (m *Manager) ToggleVisible() bool {
	m.mu.Lock()
	if m.visible && m.casMinimapAutoHidden {
		m.casMinimapTempReveal = !m.casMinimapTempReveal
		m.casTempRevealSeq++
		m.applyWindowStateLocked()
		m.mu.Unlock()
		m.syncFloatButton()
		m.notify()
		return true
	}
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

func (m *Manager) SetCasMinimapTempReveal(reveal bool) bool {
	m.mu.Lock()
	if m.casMinimapAutoHidden {
		m.casMinimapTempReveal = reveal
		m.casTempRevealSeq++
	} else {
		m.casMinimapTempReveal = false
	}
	res := m.casMinimapTempReveal
	m.applyWindowStateLocked()
	m.mu.Unlock()
	m.syncFloatButton()
	m.notify()
	return res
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
		m.twoPointAlignActive = false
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
		m.twoPointAlignActive = false
		m.captureAndSaveBoundsLocked()
	}
	m.applyWindowStateLocked()
	m.mu.Unlock()
	m.syncFloatButton()
	m.notify()
	return v
}

// SetAirManualBgOpacity sets or clears the runtime-only air-mode background opacity override
// without mutating persisted ground overlay_map_bg_opacity configuration.
func (m *Manager) SetAirManualBgOpacity(v *float64) *float64 {
	m.mu.Lock()
	out := m.setAirManualBgOpacityLocked(v)
	m.mu.Unlock()
	m.notify()
	return out
}

func (m *Manager) FitTargetMonitor() OverlayBounds {
	monitors := enumerateMonitors()
	gameMon, gameHMon, _, hasGame := findWarThunderMonitor(monitors)
	var gameMonPtr *MonitorDescriptor
	if hasGame {
		gm := gameMon
		gameMonPtr = &gm
	}

	m.mu.Lock()
	m.monitors = monitors
	if hasGame {
		m.gameMonitorKey = gameMon.ProfileKey
	} else {
		m.gameMonitorKey = ""
	}
	targetMon, targetHMon, ok := ResolveTargetMonitor(
		monitors,
		m.cfg.TargetMonitorMode,
		m.cfg.TargetMonitorKey,
		m.cfg.ActiveMonitorProfile,
		m.cfg.Bounds,
		gameMonPtr,
		gameHMon,
	)
	var b OverlayBounds
	if ok {
		prof := BuildDefaultMonitorProfile(targetMon)
		ApplyMonitorProfile(&m.cfg, prof, targetMon)
		b = m.cfg.Bounds
		m.activeMonitorKey = targetMon.ProfileKey
		m.lastMonitorTarget = MonitorTargetState{
			MonitorHandle: targetHMon,
			ProfileKey:    targetMon.ProfileKey,
			Bounds:        monitorFullBounds(targetMon),
			DPI:           targetMon.DPI,
		}
		m.hasMonitorTarget = true
	} else {
		b = primaryMonitorBounds()
		m.cfg.Bounds = b
	}
	_ = saveOverlayConfig(m.configPath, m.cfg)
	m.applyWindowStateLocked()
	m.mu.Unlock()
	m.syncFloatButton()
	m.notify()
	return b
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
	m.syncFloatButton()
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
	monitors := enumerateMonitors()
	m.mu.Lock()
	m.monitors = monitors
	m.cfg.Bounds = b
	if saveNow {
		cx := b.X + b.Width/2
		cy := b.Y + b.Height/2
		mon, ok := SelectTargetMonitorByPoint(monitors, cx, cy)
		if !ok {
			mon, ok = SelectTargetMonitor(monitors, b, nil)
		}
		if ok {
			prof := ProfileFromConfig(m.cfg, mon)
			ApplyMonitorProfile(&m.cfg, prof, mon)
			b = m.cfg.Bounds
			m.activeMonitorKey = mon.ProfileKey
			m.lastMonitorTarget = MonitorTargetState{
				ProfileKey: mon.ProfileKey,
				Bounds:     monitorFullBounds(mon),
				DPI:        mon.DPI,
			}
			m.hasMonitorTarget = true
		}
	}
	m.applyWindowStateLocked()
	cfgCopy := CloneOverlayConfig(m.cfg)
	m.mu.Unlock()

	if saveNow {
		_ = saveOverlayConfig(m.configPath, cfgCopy)
		m.syncFloatButton()
	} else {
		m.saveMu.Lock()
		if m.boundsSaveTime != nil {
			m.boundsSaveTime.Stop()
		}
		m.boundsSaveTime = time.AfterFunc(300*time.Millisecond, func() {
			defer crashlog.Recover("overlay.boundsSaveTimer")
			m.mu.Lock()
			c := CloneOverlayConfig(m.cfg)
			m.mu.Unlock()
			_ = saveOverlayConfig(m.configPath, c)
		})
		m.saveMu.Unlock()
	}
	m.notify()
	return b
}

func (m *Manager) UpdateConfig(patch map[string]any) (OverlayConfig, error) {
	_, hasMode := patch["target_monitor_mode"]
	_, hasKey := patch["target_monitor_key"]
	monitorSwitchRequested := hasMode || hasKey

	m.mu.Lock()
	prevMode := NormalizeDockMode(m.cfg.ActiveDockMode)
	reqDockModeRaw, hasDockMode := patch["active_dock_mode"]
	var workPatch map[string]any
	if hasDockMode {
		workPatch = make(map[string]any, len(patch))
		for k, v := range patch {
			if k != "active_dock_mode" {
				workPatch[k] = v
			}
		}
	} else {
		workPatch = patch
	}
	err := m.applyConfigPatchLocked(workPatch)
	if err != nil {
		cfg := CloneOverlayConfig(m.cfg)
		m.mu.Unlock()
		return cfg, err
	}
	if monitorSwitchRequested {
		m.mu.Unlock()
		if !m.reconcileTargetMonitor(true) {
			m.notify()
		}
		m.mu.Lock()
		if hasDockMode {
			if modeStr, okS := reqDockModeRaw.(string); okS {
				if mon, okMon := m.pickTargetMonitorLocked(); okMon {
					SwitchProfileDockMode(&m.cfg, mon, modeStr)
					_ = saveOverlayConfig(m.configPath, m.cfg)
					m.applyWindowStateLocked()
				}
			}
		}
		cfg := CloneOverlayConfig(m.cfg)
		m.mu.Unlock()
		return cfg, nil
	}
	m.syncCurrentMonitorProfileLocked()
	if hasDockMode {
		if modeStr, okS := reqDockModeRaw.(string); okS && NormalizeDockMode(modeStr) != prevMode {
			if mon, okMon := m.pickTargetMonitorLocked(); okMon {
				SwitchProfileDockMode(&m.cfg, mon, modeStr)
			}
		}
	}
	m.applyWindowStateLocked()
	_ = saveOverlayConfig(m.configPath, m.cfg)
	cfg := CloneOverlayConfig(m.cfg)
	m.mu.Unlock()
	m.syncFloatButton()
	m.notify()
	return cfg, nil
}

func (m *Manager) SetActiveDockMode(mode string) OverlaySnapshot {
	m.mu.Lock()
	targetMode := NormalizeDockMode(mode)
	if mon, ok := m.pickTargetMonitorLocked(); ok {
		if SwitchProfileDockMode(&m.cfg, mon, targetMode) {
			_ = saveOverlayConfig(m.configPath, m.cfg)
			m.applyWindowStateLocked()
		}
	}
	snap := m.snapshotLocked()
	m.mu.Unlock()
	m.syncFloatButton()
	m.notify()
	return snap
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
			defer crashlog.Recover("overlay.toastTimer")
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
	defer crashlog.Recover("overlay.hotkeyLoop")
	ticker := time.NewTicker(15 * time.Millisecond)
	defer ticker.Stop()

	wasCapturing := false
	var evaluator MultiHotkeyEvaluator

	for {
		select {
		case <-m.stopCh:
			return
		case <-ticker.C:
			func() {
				defer crashlog.Recover("overlay.hotkeyLoop.tick")
				now := time.Now()

				m.mu.Lock()
				capturing := m.hotkeyCaptureActive
				hkVis := m.cfg.HotkeyToggleVisible
				hkInt := m.cfg.HotkeyToggleInteractive
				m.mu.Unlock()

				if capturing {
					wasCapturing = true
					return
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
			}()
		}
	}
}

// minimapHoverLoop lifts WS_EX_TRANSPARENT strictly over the minimap rect whenever the user's
// cursor is visible and hovering inside it (frame-locked mode), keeping all other regions click-through.
func (m *Manager) minimapHoverLoop() {
	defer crashlog.Recover("overlay.minimapHoverLoop")
	ticker := time.NewTicker(16 * time.Millisecond)
	defer ticker.Stop()

	for {
		select {
		case <-m.stopCh:
			return
		case <-ticker.C:
			func() {
				defer crashlog.Recover("overlay.minimapHoverLoop.tick")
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
					return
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
			}()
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
	defer crashlog.Recover("overlay.fullscreenMonitorLoop")
	ticker := time.NewTicker(1500 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-m.stopCh:
			return
		case <-ticker.C:
			func() {
				defer crashlog.Recover("overlay.fullscreenMonitorLoop.tick")
				m.mu.Lock()
				prevWarn := m.fullscreen.WarningActive
				prevExcl := m.fullscreen.Exclusive
				m.mu.Unlock()

				st := m.CheckFullscreenNow()
				if st.WarningActive != prevWarn || st.Exclusive != prevExcl {
					m.notify()
				}
			}()
		}
	}
}

func (m *Manager) AutoAlign(manual bool) (*AutoAlignMatch, error) {
	return m.AutoAlignForMode(manual, "")
}

func (m *Manager) AutoAlignForMode(manual bool, requestedMode string) (*AutoAlignMatch, error) {
	m.alignMu.Lock()
	defer m.alignMu.Unlock()

	m.mu.Lock()
	srcFn := m.alignSource
	curDockMode := NormalizeDockMode(m.cfg.ActiveDockMode)
	autoDock := m.cfg.AutoDockByMode == nil || *m.cfg.AutoDockByMode
	curAnchor := NormalizeMinimapAnchor(m.cfg.MinimapAnchor, MinimapAnchorBottomRight)
	m.mu.Unlock()
	if srcFn == nil {
		return nil, fmt.Errorf("未接入战局状态源，无法自动贴合")
	}

	ctx := srcFn()
	if !ctx.InMatch || len(ctx.MapImageBytes) == 0 {
		return nil, fmt.Errorf("当前未进入有效对局或尚未加载地图底图 (map.img)")
	}
	if !manual && (ctx.IsAirContext || !ctx.IsGroundScale) {
		return nil, fmt.Errorf("当前为空战/大尺度地图模式，跳过自动贴合")
	}

	dockMode := curDockMode
	if strings.TrimSpace(requestedMode) != "" {
		dockMode = NormalizeDockMode(requestedMode)
	} else if ctx.IsAirContext {
		dockMode = DockModeAir
	}
	corner := MinimapAnchorBottomRight
	if autoDock {
		if dockMode == DockModeAir {
			corner = MinimapAnchorTopRight
		} else {
			corner = MinimapAnchorBottomRight
		}
	} else {
		corner = curAnchor
	}

	mapGray, err := DecodeMapImageToGray(ctx.MapImageBytes)
	if err != nil {
		return nil, err
	}

	monitors := enumerateMonitors()
	if len(monitors) == 0 {
		return nil, fmt.Errorf("未检测到可用显示器")
	}

	m.mu.Lock()
	mon, ok := MatchMonitorByKey(monitors, m.activeMonitorKey)
	if !ok {
		mon, ok = MatchMonitorByKey(monitors, m.cfg.ActiveMonitorProfile)
	}
	if !ok {
		mon, _, ok = ResolveTargetMonitor(monitors, m.cfg.TargetMonitorMode, m.cfg.TargetMonitorKey, m.cfg.ActiveMonitorProfile, m.cfg.Bounds, nil, 0)
	}
	if !ok {
		mon = monitors[0]
	}

	needHide := m.running && (m.visible || m.toastActive || (m.hwnd != 0 && isWindowVisible(m.hwnd)))
	debugDump := m.cfg.AutoAlignDebugDump
	host := m.wvHost
	if needHide {
		m.capturingHide = true
		m.applyWindowStateLocked()
	}
	m.mu.Unlock()

	if needHide {
		m.syncFloatButton()
	}

	restoreHide := func() {
		if !needHide {
			return
		}
		needHide = false
		m.mu.Lock()
		m.capturingHide = false
		m.applyWindowStateLocked()
		m.mu.Unlock()
		m.syncFloatButton()
		m.notify()
	}
	defer restoreHide()

	if needHide {
		if host != nil {
			host.WaitHidden(150 * time.Millisecond)
		}
		// Wait ~80ms and flush DWM compositor so hidden overlay & float button never self-occlude GDI capture
		time.Sleep(80 * time.Millisecond)
		flushDWMCompositor()
	}

	var hostDPI int
	var hostScale float64
	if host != nil {
		hostDPI, hostScale = host.WindowDPI()
	}

	virt := VirtualScreenRect()
	cx, cy, cw, ch := ComputeCandidateCaptureRectForCorner(mon, corner)
	candGray, capErr := CaptureScreenRectGray(cx, cy, cw, ch)

	restoreHide()

	if capErr != nil {
		fmt.Fprintf(os.Stderr, "[AutoAlign] capture failed: mon=(%d,%d,%d,%d) virt=(%d,%d,%d,%d) req=(%d,%d %dx%d) err=%v\n",
			mon.MonitorRect.Left, mon.MonitorRect.Top, mon.MonitorRect.Right, mon.MonitorRect.Bottom,
			virt.Left, virt.Top, virt.Right, virt.Bottom, cx, cy, cw, ch, capErr)
		return nil, capErr
	}

	gridStep := ctx.GridStepX
	if ctx.GridStepY > 0 && (gridStep <= 0 || ctx.GridStepY < gridStep) {
		gridStep = ctx.GridStepY
	}
	worldSpan := ctx.WorldSpanX
	if ctx.WorldSpanY > 0 && (worldSpan <= 0 || ctx.WorldSpanY > worldSpan) {
		worldSpan = ctx.WorldSpanY
	}
	match, err := MatchMinimapInCandidateWithOptions(candGray, cx, cy, mapGray, mon, AutoAlignOptions{
		Corner:          corner,
		GridStepMeters:  gridStep,
		WorldSpanMeters: worldSpan,
	})
	if err != nil {
		var bestScore, secScore, thrScore, edgeSc, lumaSc, frameSc, cropBestSc float64
		var candRect ScreenRect
		var sMin, sMax int
		var elapsed int64
		var cropDet bool
		if match != nil {
			bestScore = match.Score
			secScore = match.SecondBestScore
			thrScore = match.Threshold
			edgeSc = match.EdgeScore
			lumaSc = match.LumaScore
			frameSc = match.FrameScore
			cropDet = match.CropDetected
			cropBestSc = match.CropBestScore
			candRect = match.MapRect
			sMin = match.ScaleRangeMin
			sMax = match.ScaleRangeMax
			elapsed = match.ElapsedMs
		}
		dumpNote := ""
		if debugDump {
			if dp, dErr := SaveAutoAlignDebugPNG(candGray, cx, cy, candRect); dErr == nil {
				dumpNote = " debugDump=" + dp
			}
		}
		fmt.Fprintf(os.Stderr, "[AutoAlign] match failed: mon=(%d,%d,%d,%d) scale=%.2f hostDPI=%d(%.2f) virt=(%d,%d,%d,%d) cap=(%d,%d %dx%d) scaleRange=[%d..%d] score=%.3f thr=%.3f sec=%.3f edge=%.3f luma=%.3f frame=%.3f cropDet=%v cropBest=%.3f bestCand=(%d,%d,%d,%d) elapsed=%dms%s err=%v\n",
			mon.MonitorRect.Left, mon.MonitorRect.Top, mon.MonitorRect.Right, mon.MonitorRect.Bottom,
			monitorScaleFactor(mon), hostDPI, hostScale,
			virt.Left, virt.Top, virt.Right, virt.Bottom,
			cx, cy, cw, ch, sMin, sMax, bestScore, thrScore, secScore, edgeSc, lumaSc, frameSc, cropDet, cropBestSc,
			candRect.Left, candRect.Top, candRect.Right, candRect.Bottom, elapsed, dumpNote, err)
		return match, err
	}

	fmt.Fprintf(os.Stderr, "[AutoAlign] matched: mon=%s dpi=%d(%.2f) hostDPI=%d(%.2f) score=%.3f(thr=%.3f edge=%.3f luma=%.3f frame=%.3f) box=(%d,%d %dx%d) logicalSize=%d off=(%d,%d) innerScale=%.4f innerOff=(%.1f,%.1f) cropDet=%v cropFrac=%.3f elapsed=%dms\n",
		mon.ProfileKey, mon.DPI, monitorScaleFactor(mon), hostDPI, hostScale,
		match.Score, match.Threshold, match.EdgeScore, match.LumaScore, match.FrameScore,
		match.BoxRect.Left, match.BoxRect.Top,
		match.BoxRect.Right-match.BoxRect.Left, match.BoxRect.Bottom-match.BoxRect.Top,
		match.MinimapSize, match.MinimapOffsetX, match.MinimapOffsetY,
		match.MapInnerScale, match.MapInnerOffsetX, match.MapInnerOffsetY,
		match.CropDetected, match.CropFraction, match.ElapsedMs)

	m.mu.Lock()
	m.cfg.Bounds = monitorFullBounds(mon)
	if autoDock {
		m.cfg.ActiveDockMode = dockMode
	}
	m.cfg.MinimapAnchor = NormalizeMinimapAnchor(match.Anchor, corner)
	m.cfg.MinimapSize = match.MinimapSize
	m.cfg.MinimapOffsetX = match.MinimapOffsetX
	m.cfg.MinimapOffsetY = match.MinimapOffsetY
	m.cfg.MapInnerScale = match.MapInnerScale
	m.cfg.MapInnerOffsetX = match.MapInnerOffsetX
	m.cfg.MapInnerOffsetY = match.MapInnerOffsetY
	m.cfg = ValidateAndClamp(m.cfg)
	prof := ProfileFromConfig(m.cfg, mon)
	ApplyMonitorProfile(&m.cfg, prof, mon)
	m.activeMonitorKey = mon.ProfileKey
	_ = saveOverlayConfig(m.configPath, m.cfg)
	m.applyWindowStateLocked()
	m.mu.Unlock()

	m.syncFloatButton()
	m.notify()
	return match, nil
}

func (m *Manager) StartTwoPointAlign() error {
	m.mu.Lock()
	if !m.running {
		m.mu.Unlock()
		return fmt.Errorf("请先启动桌面透明悬浮窗后再使用「两点框选贴合」")
	}
	m.visible = true
	m.interactive = true
	m.twoPointAlignActive = true
	m.twoPointAlignSeq++
	m.applyWindowStateLocked()
	m.mu.Unlock()

	m.syncFloatButton()
	m.notify()
	return nil
}

func (m *Manager) FinishTwoPointAlign(keepInteractive bool) {
	m.mu.Lock()
	wasInteractive := m.interactive
	m.twoPointAlignActive = false
	m.interactive = keepInteractive
	if wasInteractive && !m.interactive {
		m.captureAndSaveBoundsLocked()
	}
	m.applyWindowStateLocked()
	m.mu.Unlock()

	m.syncFloatButton()
	m.notify()
}

func (m *Manager) autoAlignLoop() {
	defer crashlog.Recover("overlay.autoAlignLoop")
	ticker := time.NewTicker(800 * time.Millisecond)
	defer ticker.Stop()

	var readyGen int
	var readySince time.Time

	for {
		select {
		case <-m.stopCh:
			return
		case <-ticker.C:
			func() {
				defer crashlog.Recover("overlay.autoAlignLoop.tick")
				m.mu.Lock()
				enabled := m.running && m.cfg.MinimapEnabled && m.cfg.AutoAlignOnMatchStart != nil && *m.cfg.AutoAlignOnMatchStart
				srcFn := m.alignSource
				lastGen := m.lastAutoAlignGen
				m.mu.Unlock()

				if !enabled || srcFn == nil {
					readyGen = 0
					readySince = time.Time{}
					return
				}

				ctx := srcFn()
				if !ctx.InMatch || !ctx.IsGroundScale || ctx.IsAirContext || len(ctx.MapImageBytes) == 0 || !ctx.PlayerAlive || ctx.MapGeneration <= 0 {
					readyGen = 0
					readySince = time.Time{}
					return
				}
				if ctx.MapGeneration == lastGen {
					return
				}

				now := time.Now()
				if readyGen != ctx.MapGeneration {
					readyGen = ctx.MapGeneration
					readySince = now
					return
				}
				if now.Sub(readySince) < 2*time.Second {
					return
				}

				m.mu.Lock()
				if m.lastAutoAlignGen == ctx.MapGeneration {
					m.mu.Unlock()
					return
				}
				m.lastAutoAlignGen = ctx.MapGeneration
				m.mu.Unlock()

				// Run at most once per match generation; silently skip if failed
				_, _ = m.AutoAlign(false)
			}()
		}
	}
}

func (m *Manager) monitorFollowLoop() {
	defer crashlog.Recover("overlay.monitorFollowLoop")
	ticker := time.NewTicker(1000 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-m.stopCh:
			return
		case <-ticker.C:
			func() {
				defer crashlog.Recover("overlay.monitorFollowLoop.tick")
				m.reconcileTargetMonitor(false)
			}()
		}
	}
}

func (m *Manager) Snapshot() OverlaySnapshot {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.snapshotLocked()
}
