//go:build windows

package overlay

import (
	"math"
	"runtime"
	"sync"
	"syscall"
	"unsafe"

	"wt-tactical-map/internal/crashlog"
)

var (
	gdi32 = syscall.NewLazyDLL("gdi32.dll")

	procRegisterClassExW   = user32.NewProc("RegisterClassExW")
	procCreateWindowExW    = user32.NewProc("CreateWindowExW")
	procDefWindowProcW     = user32.NewProc("DefWindowProcW")
	procGetMessageW        = user32.NewProc("GetMessageW")
	procTranslateMessage   = user32.NewProc("TranslateMessage")
	procDispatchMessageW   = user32.NewProc("DispatchMessageW")
	procDestroyWindow      = user32.NewProc("DestroyWindow")
	procPostQuitMessage    = user32.NewProc("PostQuitMessage")
	procSetWindowRgn       = user32.NewProc("SetWindowRgn")
	procInvalidateRect     = user32.NewProc("InvalidateRect")
	procBeginPaint         = user32.NewProc("BeginPaint")
	procEndPaint           = user32.NewProc("EndPaint")
	procGetCursorPos       = user32.NewProc("GetCursorPos")
	procSetCapture         = user32.NewProc("SetCapture")
	procReleaseCapture     = user32.NewProc("ReleaseCapture")
	procTrackMouseEvent    = user32.NewProc("TrackMouseEvent")
	procLoadCursorW        = user32.NewProc("LoadCursorW")
	procSetCursor          = user32.NewProc("SetCursor")
	procGetDpiForWindow    = user32.NewProc("GetDpiForWindow")
	procGetModuleHandleW   = kernel32.NewProc("GetModuleHandleW")

	procCreateRoundRectRgn = gdi32.NewProc("CreateRoundRectRgn")
	procCreateSolidBrush   = gdi32.NewProc("CreateSolidBrush")
	procCreatePen          = gdi32.NewProc("CreatePen")
	procSelectObject       = gdi32.NewProc("SelectObject")
	procDeleteObject       = gdi32.NewProc("DeleteObject")
	procRoundRect          = gdi32.NewProc("RoundRect")
	procMoveToEx           = gdi32.NewProc("MoveToEx")
	procLineTo             = gdi32.NewProc("LineTo")
	procArc                = gdi32.NewProc("Arc")
	procEllipse            = gdi32.NewProc("Ellipse")
)

const (
	wmDestroy       = 0x0002
	wmPaint         = 0x000F
	wmMouseActivate = 0x0021
	wmSetCursor     = 0x0020
	wmMouseMove     = 0x0200
	wmLButtonDown   = 0x0201
	wmLButtonUp     = 0x0202
	wmRButtonDown   = 0x0204
	wmRButtonUp     = 0x0205
	wmMouseLeave    = 0x02A3
	wmApp                   = 0x8000
	wmSyncFloatBtn          = wmApp + 1
	wmStopFloatBtn          = wmApp + 2
	wmEnsureTopMostFloatBtn = wmApp + 3

	maNoActivate = 3
	idcHand      = 32649
	tmeLeave     = 0x00000002
	psSolid      = 0

	smXVirtualScreen  = 76
	smYVirtualScreen  = 77
	smCxVirtualScreen = 78
	smCyVirtualScreen = 79
)

type wndClassExW struct {
	CbSize        uint32
	Style         uint32
	LpfnWndProc   uintptr
	CbClsExtra    int32
	CbWndExtra    int32
	HInstance     uintptr
	HIcon         uintptr
	HCursor       uintptr
	HbrBackground uintptr
	LpszMenuName  *uint16
	LpszClassName *uint16
	HIconSm       uintptr
}

type paintStruct struct {
	Hdc         uintptr
	FErase      int32
	RcPaint     winRect
	FRestore    int32
	FIncUpdate  int32
	RgbReserved [32]byte
}

type trackMouseEvent struct {
	CbSize      uint32
	DwFlags     uint32
	HwndTrack   uintptr
	DwHoverTime uint32
}

type winPoint struct {
	X int32
	Y int32
}

type winMsg struct {
	Hwnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      winPoint
}

type floatBtnState struct {
	running      bool
	enabled      bool
	visible      bool
	interactive  bool
	posSet       bool
	x            int
	y            int
	anchorBounds OverlayBounds
}

type floatButton struct {
	mgr      *Manager
	mu       sync.Mutex
	hwnd     uintptr
	size     int
	started  bool
	lbtnDown bool
	dragging bool
	hovered  bool
	dragPt   winPoint
	dragRect winRect
}

var (
	floatBtnRegMu   sync.RWMutex
	floatBtnReg     = make(map[uintptr]*floatButton)
	floatBtnClassMu sync.Mutex
	floatBtnClass   = "WTTacticalOverlayFloatBtn"
	floatBtnClsDone bool

	floatBtnProc = syscall.NewCallback(func(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
		defer crashlog.Recover("overlay.floatBtnProc")
		floatBtnRegMu.RLock()
		fb := floatBtnReg[hwnd]
		floatBtnRegMu.RUnlock()
		if fb == nil {
			r, _, _ := procDefWindowProcW.Call(hwnd, uintptr(msg), wParam, lParam)
			return r
		}
		return fb.handleMsg(hwnd, msg, wParam, lParam)
	})
)

func newFloatButton(mgr *Manager) *floatButton {
	return &floatButton{
		mgr:  mgr,
		size: 36,
	}
}

func (fb *floatButton) ensureStarted() {
	fb.mu.Lock()
	if fb.started {
		hwnd := fb.hwnd
		fb.mu.Unlock()
		if hwnd != 0 {
			_, _, _ = procPostMessageW.Call(hwnd, wmSyncFloatBtn, 0, 0)
		}
		return
	}
	fb.started = true
	fb.mu.Unlock()

	ready := make(chan struct{})
	go fb.runLoop(ready)
	<-ready
	fb.Sync()
}

func (fb *floatButton) Sync() {
	fb.mu.Lock()
	hwnd := fb.hwnd
	fb.mu.Unlock()
	if hwnd != 0 {
		_, _, _ = procPostMessageW.Call(hwnd, wmSyncFloatBtn, 0, 0)
	}
}

func (fb *floatButton) EnsureTopMost() {
	fb.mu.Lock()
	hwnd := fb.hwnd
	fb.mu.Unlock()
	if hwnd == 0 {
		return
	}
	st := fb.mgr.getFloatButtonState()
	if !st.running || !st.enabled {
		return
	}
	_, _, _ = procPostMessageW.Call(hwnd, wmEnsureTopMostFloatBtn, 0, 0)
}

func (fb *floatButton) Close() {
	fb.mu.Lock()
	hwnd := fb.hwnd
	fb.mu.Unlock()
	if hwnd != 0 {
		_, _, _ = procPostMessageW.Call(hwnd, wmStopFloatBtn, 0, 0)
	}
}

func registerFloatBtnClass(hInst uintptr) bool {
	floatBtnClassMu.Lock()
	defer floatBtnClassMu.Unlock()
	if floatBtnClsDone {
		return true
	}
	clsPtr, _ := syscall.UTF16PtrFromString(floatBtnClass)
	cursor, _, _ := procLoadCursorW.Call(0, idcHand)
	var wc wndClassExW
	wc.CbSize = uint32(unsafe.Sizeof(wc))
	wc.Style = 0x0003 // CS_HREDRAW | CS_VREDRAW
	wc.LpfnWndProc = floatBtnProc
	wc.HInstance = hInst
	wc.HCursor = cursor
	wc.LpszClassName = clsPtr
	atom, _, _ := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
	if atom != 0 {
		floatBtnClsDone = true
		return true
	}
	return false
}

func (fb *floatButton) runLoop(ready chan struct{}) {
	defer crashlog.Recover("overlay.floatButton.runLoop")
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	ensureProcessDPIAwareness()

	hInst, _, _ := procGetModuleHandleW.Call(0)
	registerFloatBtnClass(hInst)

	clsPtr, _ := syscall.UTF16PtrFromString(floatBtnClass)
	winTitle, _ := syscall.UTF16PtrFromString("WT_Overlay_Toggle")

	exStyle := uintptr(wsExTopMost | wsExToolWindow | wsExNoActivate | wsExLayered)
	style := uintptr(wsPopup)
	hwnd, _, _ := procCreateWindowExW.Call(
		exStyle,
		uintptr(unsafe.Pointer(clsPtr)),
		uintptr(unsafe.Pointer(winTitle)),
		style,
		0, 0, 36, 36,
		0, 0, hInst, 0,
	)
	if hwnd == 0 {
		fb.mu.Lock()
		fb.started = false
		fb.mu.Unlock()
		close(ready)
		return
	}

	size := 36
	if procGetDpiForWindow.Find() == nil {
		dpi, _, _ := procGetDpiForWindow.Call(hwnd)
		if dpi >= 96 {
			size = int(math.Round(32.0 * float64(dpi) / 96.0))
			if size < 32 {
				size = 32
			} else if size > 52 {
				size = 52
			}
		}
	}

	rgn, _, _ := procCreateRoundRectRgn.Call(0, 0, uintptr(size+1), uintptr(size+1), 10, 10)
	if rgn != 0 {
		rgnOk, _, _ := procSetWindowRgn.Call(hwnd, rgn, 1)
		if rgnOk == 0 {
			_, _, _ = procDeleteObject.Call(rgn)
		}
	}

	floatBtnRegMu.Lock()
	floatBtnReg[hwnd] = fb
	floatBtnRegMu.Unlock()

	fb.mu.Lock()
	fb.hwnd = hwnd
	fb.size = size
	fb.mu.Unlock()

	close(ready)

	var m winMsg
	for {
		ret, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(ret) <= 0 {
			break
		}
		_, _, _ = procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		_, _, _ = procDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}

	floatBtnRegMu.Lock()
	delete(floatBtnReg, hwnd)
	floatBtnRegMu.Unlock()

	fb.mu.Lock()
	fb.hwnd = 0
	fb.started = false
	fb.mu.Unlock()
}

func clampToVirtualScreen(x, y, size int) (int, int) {
	vx, _, _ := procGetSystemMetrics.Call(smXVirtualScreen)
	vy, _, _ := procGetSystemMetrics.Call(smYVirtualScreen)
	vw, _, _ := procGetSystemMetrics.Call(smCxVirtualScreen)
	vh, _, _ := procGetSystemMetrics.Call(smCyVirtualScreen)
	minX := int(int32(vx))
	minY := int(int32(vy))
	maxW := int(int32(vw))
	maxH := int(int32(vh))
	if maxW < 640 {
		maxW = 1920
	}
	if maxH < 480 {
		maxH = 1080
	}
	maxX := minX + maxW - size
	maxY := minY + maxH - size
	if x < minX {
		x = minX
	} else if x > maxX {
		x = maxX
	}
	if y < minY {
		y = minY
	} else if y > maxY {
		y = maxY
	}
	return x, y
}

func (fb *floatButton) applySync(hwnd uintptr) {
	st := fb.mgr.getFloatButtonState()
	fb.mu.Lock()
	size := fb.size
	dragging := fb.dragging
	hovered := fb.hovered
	fb.mu.Unlock()

	if !st.running || !st.enabled {
		_, _, _ = procShowWindow.Call(hwnd, swHide)
		return
	}

	alpha := byte(115)
	if !st.visible {
		alpha = 85
		if hovered {
			alpha = 180
		}
	} else if st.interactive {
		alpha = 245
	} else if hovered {
		alpha = 195
	}
	_, _, _ = procSetLayeredWindowAttributes.Call(hwnd, 0, uintptr(alpha), lwaAlpha)

	if !dragging {
		x, y := st.x, st.y
		if !st.posSet {
			mon := st.anchorBounds
			if mon.Width < 320 || mon.Height < 240 {
				mon = primaryMonitorBounds()
			}
			x = mon.X + mon.Width - size - 16
			y = mon.Y + mon.Height/2 - size/2
		}
		x, y = clampToVirtualScreen(x, y, size)
		_, _, _ = procSetWindowPos.Call(hwnd, hwndTopMost, uintptr(int32(x)), uintptr(int32(y)), uintptr(size), uintptr(size), uintptr(swpNoActivate|swpShowWindow))
	}
	_, _, _ = procShowWindow.Call(hwnd, swShowNoActivate)
	_, _, _ = procInvalidateRect.Call(hwnd, 0, 1)
}

func (fb *floatButton) handleMsg(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
	switch msg {
	case wmMouseActivate:
		return maNoActivate

	case wmSetCursor:
		cur, _, _ := procLoadCursorW.Call(0, idcHand)
		if cur != 0 {
			_, _, _ = procSetCursor.Call(cur)
			return 1
		}

	case wmSyncFloatBtn:
		fb.applySync(hwnd)
		return 0

	case wmStopFloatBtn:
		_, _, _ = procDestroyWindow.Call(hwnd)
		return 0

	case wmEnsureTopMostFloatBtn:
		st := fb.mgr.getFloatButtonState()
		if st.running && st.enabled {
			_, _, _ = procSetWindowPos.Call(hwnd, hwndTopMost, 0, 0, 0, 0, uintptr(swpNoMove|swpNoSize|swpNoActivate))
		}
		return 0

	case wmDestroy:
		_, _, _ = procPostQuitMessage.Call(0)
		return 0

	case wmLButtonDown:
		var pt winPoint
		var rc winRect
		_, _, _ = procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
		_, _, _ = procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&rc)))
		fb.mu.Lock()
		fb.lbtnDown = true
		fb.dragging = false
		fb.dragPt = pt
		fb.dragRect = rc
		fb.mu.Unlock()
		_, _, _ = procSetCapture.Call(hwnd)
		return 0

	case wmMouseMove:
		fb.mu.Lock()
		wasHovered := fb.hovered
		fb.hovered = true
		down := fb.lbtnDown
		startPt := fb.dragPt
		startRc := fb.dragRect
		size := fb.size
		fb.mu.Unlock()

		if !wasHovered {
			var tme trackMouseEvent
			tme.CbSize = uint32(unsafe.Sizeof(tme))
			tme.DwFlags = tmeLeave
			tme.HwndTrack = hwnd
			_, _, _ = procTrackMouseEvent.Call(uintptr(unsafe.Pointer(&tme)))
			fb.applySync(hwnd)
		}

		if down {
			var cur winPoint
			_, _, _ = procGetCursorPos.Call(uintptr(unsafe.Pointer(&cur)))
			dx := int(cur.X - startPt.X)
			dy := int(cur.Y - startPt.Y)
			if dx >= 5 || dx <= -5 || dy >= 5 || dy <= -5 {
				fb.mu.Lock()
				fb.dragging = true
				fb.mu.Unlock()
				nx, ny := clampToVirtualScreen(int(startRc.Left)+dx, int(startRc.Top)+dy, size)
				_, _, _ = procSetWindowPos.Call(hwnd, hwndTopMost, uintptr(int32(nx)), uintptr(int32(ny)), 0, 0, uintptr(swpNoSize|swpNoActivate))
			}
		}
		return 0

	case wmMouseLeave:
		fb.mu.Lock()
		fb.hovered = false
		fb.mu.Unlock()
		fb.applySync(hwnd)
		return 0

	case wmLButtonUp:
		_, _, _ = procReleaseCapture.Call()
		fb.mu.Lock()
		wasDown := fb.lbtnDown
		wasDragging := fb.dragging
		fb.lbtnDown = false
		fb.dragging = false
		fb.mu.Unlock()
		if wasDown {
			if wasDragging {
				var rc winRect
				_, _, _ = procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&rc)))
				fb.mgr.SetFloatButtonPos(int(rc.Left), int(rc.Top))
			} else {
				fb.mgr.ToggleInteractive()
			}
		}
		return 0

	case wmRButtonDown:
		return 0

	case wmRButtonUp:
		fb.mgr.ToggleVisible()
		return 0

	case wmPaint:
		fb.paint(hwnd)
		return 0
	}

	r, _, _ := procDefWindowProcW.Call(hwnd, uintptr(msg), wParam, lParam)
	return r
}

func colorRef(r, g, b byte) uintptr {
	return uintptr(uint32(r) | uint32(g)<<8 | uint32(b)<<16)
}

func (fb *floatButton) paint(hwnd uintptr) {
	var ps paintStruct
	hdc, _, _ := procBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
	if hdc == 0 {
		return
	}
	defer procEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))

	st := fb.mgr.getFloatButtonState()
	fb.mu.Lock()
	s := fb.size
	fb.mu.Unlock()
	if s <= 0 {
		s = 36
	}

	// Colors by state: locked (muted), interactive (bright cyan + amber), hidden (dim gray)
	bg := colorRef(20, 25, 35)
	border := colorRef(71, 85, 105)
	iconColor := colorRef(148, 163, 184)
	penWidth := 1

	if !st.visible {
		bg = colorRef(16, 19, 24)
		border = colorRef(51, 65, 85)
		iconColor = colorRef(100, 116, 139)
	} else if st.interactive {
		bg = colorRef(14, 42, 61)
		border = colorRef(56, 189, 248)
		iconColor = colorRef(251, 191, 36)
		penWidth = 2
	}

	brush, _, _ := procCreateSolidBrush.Call(bg)
	pen, _, _ := procCreatePen.Call(psSolid, uintptr(penWidth), border)
	oldBrush, _, _ := procSelectObject.Call(hdc, brush)
	oldPen, _, _ := procSelectObject.Call(hdc, pen)

	_, _, _ = procRoundRect.Call(hdc, 0, 0, uintptr(s), uintptr(s), 10, 10)

	// Draw vector icon inside button
	cx := s / 2
	cy := s / 2
	iconPen, _, _ := procCreatePen.Call(psSolid, 2, iconColor)
	_, _, _ = procSelectObject.Call(hdc, iconPen)

	if !st.visible {
		// Hidden eye / slash circle
		r := s / 5
		iconBrush, _, _ := procCreateSolidBrush.Call(bg)
		if iconBrush != 0 {
			_, _, _ = procSelectObject.Call(hdc, iconBrush)
		}
		_, _, _ = procEllipse.Call(hdc, uintptr(cx-r), uintptr(cy-r), uintptr(cx+r), uintptr(cy+r))
		_, _, _ = procMoveToEx.Call(hdc, uintptr(cx-r-3), uintptr(cy+r+3), 0)
		_, _, _ = procLineTo.Call(hdc, uintptr(cx+r+3), uintptr(cy-r-3))
		if iconBrush != 0 {
			_, _, _ = procSelectObject.Call(hdc, brush)
			_, _, _ = procDeleteObject.Call(iconBrush)
		}
	} else {
		// Padlock body
		bw := s * 42 / 100
		bh := s * 30 / 100
		bx0 := cx - bw/2
		by0 := cy - 1
		bx1 := cx + bw/2
		by1 := by0 + bh

		bodyBrush, _, _ := procCreateSolidBrush.Call(iconColor)
		if bodyBrush != 0 {
			_, _, _ = procSelectObject.Call(hdc, bodyBrush)
		}
		_, _, _ = procRoundRect.Call(hdc, uintptr(bx0), uintptr(by0), uintptr(bx1), uintptr(by1), 3, 3)
		if bodyBrush != 0 {
			_, _, _ = procSelectObject.Call(hdc, brush)
			_, _, _ = procDeleteObject.Call(bodyBrush)
		}

		// Shackle arc (closed when locked, raised/shifted when interactive)
		sw := bw * 64 / 100
		sx0 := cx - sw/2
		sx1 := cx + sw/2
		syTop := by0 - sw/2 - 2
		syBot := by0 + sw/2 - 2
		if st.interactive {
			syTop -= 3
			syBot -= 3
			_, _, _ = procArc.Call(hdc, uintptr(sx0), uintptr(syTop), uintptr(sx1), uintptr(syBot), uintptr(cx), uintptr(syTop), uintptr(sx0), uintptr(by0-3))
		} else {
			_, _, _ = procArc.Call(hdc, uintptr(sx0), uintptr(syTop), uintptr(sx1), uintptr(syBot), uintptr(sx1), uintptr(by0), uintptr(sx0), uintptr(by0))
		}
	}

	_, _, _ = procSelectObject.Call(hdc, oldBrush)
	_, _, _ = procSelectObject.Call(hdc, oldPen)
	if iconPen != 0 {
		_, _, _ = procDeleteObject.Call(iconPen)
	}
	if pen != 0 {
		_, _, _ = procDeleteObject.Call(pen)
	}
	if brush != 0 {
		_, _, _ = procDeleteObject.Call(brush)
	}
}
