//go:build windows

package overlay

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"wt-tactical-map/internal/crashlog"
)

var (
	ole32 = syscall.NewLazyDLL("ole32.dll")

	procCoInitializeEx    = ole32.NewProc("CoInitializeEx")
	procCoUninitialize    = ole32.NewProc("CoUninitialize")
	procCoTaskMemAlloc    = ole32.NewProc("CoTaskMemAlloc")
	procGetWindow         = user32.NewProc("GetWindow")
	procDwmExtendFrame    = dwmapi.NewProc("DwmExtendFrameIntoClientArea")
	procDwmFlush          = dwmapi.NewProc("DwmFlush")
	procGetStockObject    = gdi32.NewProc("GetStockObject")
	procFillRect          = user32.NewProc("FillRect")
	procGetClientRect     = user32.NewProc("GetClientRect")
	procGlobalAlloc       = kernel32.NewProc("GlobalAlloc")
	procGlobalFree        = kernel32.NewProc("GlobalFree")
)

const (
	coinitApartmentThreaded = 0x2
	gptrAllocFlags          = 0x0040
	blackBrushStock         = 4

	wmCreate           = 0x0001
	wmSize             = 0x0005
	wmMove             = 0x0003
	wmEraseBkgnd       = 0x0014
	wmWindowPosChanged = 0x0047
	wmDisplayChange    = 0x007E
	wmNcCalcSize       = 0x0083
	wmDpiChanged       = 0x02E0

	wmSyncHostState    = wmApp + 10
	wmCloseHost        = wmApp + 11
	wmRefreshDpiBounds = wmApp + 12
	wmEnsureTopMost    = wmApp + 13

	dwmwaBorderColor = 34
	dwmwaColorNone   = 0xFFFFFFFE

	eNoInterface = 0x80004002
	sOK          = 0
	gwHwndPrev   = 3

	webview2OverlayBrowserArgs = "--disable-background-timer-throttling --disable-backgrounding-occluded-windows --disable-renderer-backgrounding --disable-features=CalculateNativeWinOcclusion,IntensiveWakeUpThrottling"
)

type guid struct {
	Data1 uint32
	Data2 uint16
	Data3 uint16
	Data4 [8]byte
}

var (
	iidIUnknown                     = guid{0x00000000, 0x0000, 0x0000, [8]byte{0xC0, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x46}}
	iidICoreWebView2Controller2     = guid{0xc979903e, 0xd4ca, 0x4228, [8]byte{0x92, 0xeb, 0x47, 0xee, 0x3f, 0xa9, 0x6e, 0xab}}
	iidICoreWebView2Controller3     = guid{0xf9614724, 0x5d2b, 0x41dc, [8]byte{0xae, 0xf7, 0x73, 0xd6, 0x2b, 0x51, 0x54, 0x3b}}
	iidICoreWebView2EnvironmentOpts = guid{0x2fde08a8, 0x1e9a, 0x4766, [8]byte{0x8c, 0x05, 0x95, 0xa9, 0xce, 0xb9, 0xd1, 0xc5}}
)

// rawPtr converts a Win32/COM non-Go-heap address to unsafe.Pointer without triggering checkptr/go vet warnings.
func rawPtr(p uintptr) unsafe.Pointer {
	return *(*unsafe.Pointer)(unsafe.Pointer(&p))
}

type envOptionsVtbl struct {
	QueryInterface                         uintptr
	AddRef                                 uintptr
	Release                                uintptr
	GetAdditionalBrowserArguments          uintptr
	PutAdditionalBrowserArguments          uintptr
	GetLanguage                            uintptr
	PutLanguage                            uintptr
	GetTargetCompatibleBrowserVersion      uintptr
	PutTargetCompatibleBrowserVersion      uintptr
	GetAllowSingleSignOnUsingOSPrimaryAcct uintptr
	PutAllowSingleSignOnUsingOSPrimaryAcct uintptr
}

type envOptionsObj struct {
	vtbl uintptr
	id   uintptr
}

type winWindowPos struct {
	Hwnd            uintptr
	HwndInsertAfter uintptr
	X               int32
	Y               int32
	Cx              int32
	Cy              int32
	Flags           uint32
}

var (
	envOptsVtbl   *envOptionsVtbl
	envOptsVtblMu sync.Once
	envOptsArgsMu sync.RWMutex
	envOptsArgs   = map[uintptr]string{}
	envOptsSeq    uintptr
)

func coTaskMemDupUTF16(s string) uintptr {
	u16, err := syscall.UTF16FromString(s)
	if err != nil || len(u16) == 0 {
		return 0
	}
	byteLen := uintptr(len(u16) * 2)
	mem, _, _ := procCoTaskMemAlloc.Call(byteLen)
	if mem == 0 {
		return 0
	}
	dst := unsafe.Slice((*uint16)(rawPtr(mem)), len(u16))
	copy(dst, u16)
	return mem
}

func getEnvOptionsVtbl() uintptr {
	envOptsVtblMu.Do(func() {
		envOptsVtbl = &envOptionsVtbl{
			QueryInterface: syscall.NewCallback(func(this, riid, ppv uintptr) uintptr {
				if ppv == 0 {
					return eNoInterface
				}
				if riid != 0 {
					g := *(*guid)(rawPtr(riid))
					if g == iidIUnknown || g == iidICoreWebView2EnvironmentOpts {
						*(*uintptr)(rawPtr(ppv)) = this
						return sOK
					}
				}
				*(*uintptr)(rawPtr(ppv)) = 0
				return eNoInterface
			}),
			AddRef: syscall.NewCallback(func(this uintptr) uintptr { return 1 }),
			Release: syscall.NewCallback(func(this uintptr) uintptr { return 1 }),
			GetAdditionalBrowserArguments: syscall.NewCallback(func(this, outPtr uintptr) uintptr {
				if outPtr == 0 {
					return 0x80004003
				}
				obj := (*envOptionsObj)(rawPtr(this))
				envOptsArgsMu.RLock()
				args := envOptsArgs[obj.id]
				envOptsArgsMu.RUnlock()
				*(*uintptr)(rawPtr(outPtr)) = coTaskMemDupUTF16(args)
				return sOK
			}),
			PutAdditionalBrowserArguments: syscall.NewCallback(func(this, val uintptr) uintptr { return sOK }),
			GetLanguage: syscall.NewCallback(func(this, outPtr uintptr) uintptr {
				if outPtr != 0 {
					*(*uintptr)(rawPtr(outPtr)) = 0
				}
				return sOK
			}),
			PutLanguage: syscall.NewCallback(func(this, val uintptr) uintptr { return sOK }),
			GetTargetCompatibleBrowserVersion: syscall.NewCallback(func(this, outPtr uintptr) uintptr {
				if outPtr != 0 {
					*(*uintptr)(rawPtr(outPtr)) = 0
				}
				return sOK
			}),
			PutTargetCompatibleBrowserVersion: syscall.NewCallback(func(this, val uintptr) uintptr { return sOK }),
			GetAllowSingleSignOnUsingOSPrimaryAcct: syscall.NewCallback(func(this, outPtr uintptr) uintptr {
				if outPtr != 0 {
					*(*int32)(rawPtr(outPtr)) = 0
				}
				return sOK
			}),
			PutAllowSingleSignOnUsingOSPrimaryAcct: syscall.NewCallback(func(this, val uintptr) uintptr { return sOK }),
		}
	})
	return uintptr(unsafe.Pointer(envOptsVtbl))
}

func allocEnvOptions(args string) uintptr {
	envOptsArgsMu.Lock()
	envOptsSeq++
	id := envOptsSeq
	envOptsArgs[id] = args
	envOptsArgsMu.Unlock()

	ptr, _, _ := procGlobalAlloc.Call(gptrAllocFlags, unsafe.Sizeof(envOptionsObj{}))
	if ptr == 0 {
		return 0
	}
	obj := (*envOptionsObj)(rawPtr(ptr))
	obj.vtbl = getEnvOptionsVtbl()
	obj.id = id
	return ptr
}

func freeEnvOptions(ptr uintptr) {
	if ptr != 0 {
		obj := (*envOptionsObj)(rawPtr(ptr))
		envOptsArgsMu.Lock()
		delete(envOptsArgs, obj.id)
		envOptsArgsMu.Unlock()
		_, _, _ = procGlobalFree.Call(ptr)
	}
}

type dwmMargins struct {
	CxLeftWidth    int32
	CxRightWidth   int32
	CyTopHeight    int32
	CyBottomHeight int32
}

type comHandlerVtbl struct {
	QueryInterface uintptr
	AddRef         uintptr
	Release        uintptr
	Invoke         uintptr
}

type comHandlerObj struct {
	vtbl     uintptr
	id       uintptr
	refCount int32
}

var (
	wvHostRegMu    sync.RWMutex
	wvHostReg      = make(map[uintptr]*webview2Host)
	wvHostClsMu    sync.Mutex
	wvHostClsName  = "WTTacticalOverlayWebView2Host"
	wvHostClsDone  bool

	comCbMu      sync.Mutex
	comCbSeq     uintptr
	comCbMap     = make(map[uintptr]func(hr uintptr, iface uintptr))
	comLiveObjs  = make(map[uintptr]uintptr) // ptr -> id, tracks non-freed GlobalAlloc blocks
	comVtbl      *comHandlerVtbl
	comVtblMu    sync.Once

	wvHostWndProc = syscall.NewCallback(func(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
		defer crashlog.Recover("overlay.wvHostWndProc")
		if msg == wmNcCalcSize && wParam == 1 {
			return 0
		}
		wvHostRegMu.RLock()
		h := wvHostReg[hwnd]
		wvHostRegMu.RUnlock()
		if h == nil {
			r, _, _ := procDefWindowProcW.Call(hwnd, uintptr(msg), wParam, lParam)
			return r
		}
		return h.handleMsg(hwnd, msg, wParam, lParam)
	})
)

func getComHandlerVtbl() uintptr {
	comVtblMu.Do(func() {
		comVtbl = &comHandlerVtbl{
			QueryInterface: syscall.NewCallback(func(this, riid, ppv uintptr) uintptr {
				if ppv == 0 {
					return eNoInterface
				}
				if this != 0 {
					obj := (*comHandlerObj)(rawPtr(this))
					atomic.AddInt32(&obj.refCount, 1)
				}
				*(*uintptr)(rawPtr(ppv)) = this
				return sOK
			}),
			AddRef: syscall.NewCallback(func(this uintptr) uintptr {
				if this == 0 {
					return 0
				}
				obj := (*comHandlerObj)(rawPtr(this))
				return uintptr(atomic.AddInt32(&obj.refCount, 1))
			}),
			Release: syscall.NewCallback(func(this uintptr) uintptr {
				if this == 0 {
					return 0
				}
				comCbMu.Lock()
				id, alive := comLiveObjs[this]
				if !alive {
					comCbMu.Unlock()
					return 0
				}
				obj := (*comHandlerObj)(rawPtr(this))
				n := atomic.AddInt32(&obj.refCount, -1)
				if n <= 0 {
					delete(comLiveObjs, this)
					delete(comCbMap, id)
					comCbMu.Unlock()
					_, _, _ = procGlobalFree.Call(this)
					return 0
				}
				comCbMu.Unlock()
				return uintptr(n)
			}),
			Invoke: syscall.NewCallback(func(this, hr, iface uintptr) uintptr {
				defer crashlog.Recover("overlay.comHandler.Invoke")
				obj := (*comHandlerObj)(rawPtr(this))
				comCbMu.Lock()
				fn := comCbMap[obj.id]
				delete(comCbMap, obj.id)
				comCbMu.Unlock()
				if fn != nil {
					fn(hr, iface)
				}
				return sOK
			}),
		}
	})
	return uintptr(unsafe.Pointer(comVtbl))
}

func allocComHandler(fn func(hr uintptr, iface uintptr)) uintptr {
	comCbMu.Lock()
	comCbSeq++
	id := comCbSeq
	comCbMap[id] = fn
	comCbMu.Unlock()

	ptr, _, _ := procGlobalAlloc.Call(gptrAllocFlags, unsafe.Sizeof(comHandlerObj{}))
	if ptr == 0 {
		comCbMu.Lock()
		delete(comCbMap, id)
		comCbMu.Unlock()
		return 0
	}
	obj := (*comHandlerObj)(rawPtr(ptr))
	obj.vtbl = getComHandlerVtbl()
	obj.id = id
	obj.refCount = 1

	comCbMu.Lock()
	comLiveObjs[ptr] = id
	comCbMu.Unlock()
	return ptr
}

func releaseComHandler(ptr uintptr) {
	if ptr == 0 {
		return
	}
	comCbMu.Lock()
	id, alive := comLiveObjs[ptr]
	if !alive {
		comCbMu.Unlock()
		return
	}
	delete(comCbMap, id)
	obj := (*comHandlerObj)(rawPtr(ptr))
	n := atomic.AddInt32(&obj.refCount, -1)
	if n <= 0 {
		delete(comLiveObjs, ptr)
		comCbMu.Unlock()
		_, _, _ = procGlobalFree.Call(ptr)
		return
	}
	comCbMu.Unlock()
}

func comCall(obj uintptr, slot int, args ...uintptr) uintptr {
	if obj == 0 {
		return 0x80004003 // E_POINTER
	}
	vtbl := *(*uintptr)(rawPtr(obj))
	fn := *(*uintptr)(rawPtr(vtbl + uintptr(slot)*unsafe.Sizeof(uintptr(0))))
	all := make([]uintptr, 0, len(args)+1)
	all = append(all, obj)
	all = append(all, args...)
	r, _, _ := syscall.SyscallN(fn, all...)
	return r
}

func comRelease(obj uintptr) {
	if obj != 0 {
		comCall(obj, 2)
	}
}

func readRegString(root syscall.Handle, subKey, valName string) string {
	keyPtr, err := syscall.UTF16PtrFromString(subKey)
	if err != nil {
		return ""
	}
	var hKey syscall.Handle
	if err := syscall.RegOpenKeyEx(root, keyPtr, 0, syscall.KEY_READ, &hKey); err != nil {
		return ""
	}
	defer syscall.RegCloseKey(hKey)

	valPtr, err := syscall.UTF16PtrFromString(valName)
	if err != nil {
		return ""
	}
	var typ uint32
	var buf [512]uint16
	n := uint32(len(buf) * 2)
	if err := syscall.RegQueryValueEx(hKey, valPtr, nil, &typ, (*byte)(unsafe.Pointer(&buf[0])), &n); err != nil {
		return ""
	}
	if n < 2 {
		return ""
	}
	return strings.TrimSpace(syscall.UTF16ToString(buf[:n/2]))
}

func findWebView2RuntimeDLL() string {
	regKeys := []struct {
		root syscall.Handle
		path string
	}{
		{syscall.HKEY_LOCAL_MACHINE, `SOFTWARE\WOW6432Node\Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}`},
		{syscall.HKEY_CURRENT_USER, `SOFTWARE\Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}`},
		{syscall.HKEY_LOCAL_MACHINE, `SOFTWARE\Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}`},
	}
	for _, rk := range regKeys {
		loc := readRegString(rk.root, rk.path, "location")
		pv := readRegString(rk.root, rk.path, "pv")
		if loc != "" && pv != "" {
			cand := filepath.Join(loc, pv, "EBWebView", "x64", "EmbeddedBrowserWebView.dll")
			if st, err := os.Stat(cand); err == nil && !st.IsDir() {
				return cand
			}
		}
	}

	// Fallback: scan EdgeWebView Application directories
	for _, base := range []string{
		filepath.Join(os.Getenv("ProgramFiles(x86)"), "Microsoft", "EdgeWebView", "Application"),
		filepath.Join(os.Getenv("ProgramFiles"), "Microsoft", "EdgeWebView", "Application"),
		filepath.Join(os.Getenv("LocalAppData"), "Microsoft", "EdgeWebView", "Application"),
	} {
		entries, err := os.ReadDir(base)
		if err != nil {
			continue
		}
		var vers []string
		for _, e := range entries {
			if e.IsDir() && len(e.Name()) > 0 && e.Name()[0] >= '0' && e.Name()[0] <= '9' {
				vers = append(vers, e.Name())
			}
		}
		sort.Sort(sort.Reverse(sort.StringSlice(vers)))
		for _, v := range vers {
			cand := filepath.Join(base, v, "EBWebView", "x64", "EmbeddedBrowserWebView.dll")
			if st, err := os.Stat(cand); err == nil && !st.IsDir() {
				return cand
			}
		}
	}
	return ""
}

func registerWVHostClass(hInst uintptr) bool {
	wvHostClsMu.Lock()
	defer wvHostClsMu.Unlock()
	if wvHostClsDone {
		return true
	}
	clsPtr, _ := syscall.UTF16PtrFromString(wvHostClsName)
	var wc wndClassExW
	wc.CbSize = uint32(unsafe.Sizeof(wc))
	wc.Style = 0x0003 // CS_HREDRAW | CS_VREDRAW
	wc.LpfnWndProc = wvHostWndProc
	wc.HInstance = hInst
	wc.LpszClassName = clsPtr
	atom, _, _ := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
	if atom != 0 {
		wvHostClsDone = true
		return true
	}
	return false
}

type wvDesiredState struct {
	shouldShow         bool
	clickThrough       bool
	minimapHoverActive bool
	bounds             OverlayBounds
}

type webview2Host struct {
	mgr         *Manager
	runtimePath string

	mu                 sync.Mutex
	hwnd               uintptr
	env                uintptr
	envOpts            uintptr
	controller         uintptr
	controller2        uintptr
	webview            uintptr
	desired            wvDesiredState
	hasDesired         bool
	lastShown          bool
	lastBounds         OverlayBounds
	lastWindowDPI      uint32
	hasAppliedExStyle  bool
	lastAppliedExStyle uintptr
	styleWriteCount    uint64
	posWriteCount      uint64
	closed             bool
	doneCh             chan struct{}
	envHandler         uintptr
	ctrlHandler        uintptr
}

func newWebView2Host(mgr *Manager) *webview2Host {
	return &webview2Host{
		mgr:    mgr,
		doneCh: make(chan struct{}),
	}
}

func (h *webview2Host) RuntimePath() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.runtimePath
}

func (h *webview2Host) HWND() uintptr {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.hwnd
}

func (h *webview2Host) Start(targetURL, profileDir string, bounds OverlayBounds) error {
	dllPath := findWebView2RuntimeDLL()
	if dllPath == "" {
		return fmt.Errorf("未找到 Microsoft Edge WebView2 Runtime (EmbeddedBrowserWebView.dll)")
	}
	h.mu.Lock()
	h.runtimePath = dllPath
	h.desired = wvDesiredState{
		shouldShow:   true,
		clickThrough: true,
		bounds:       bounds,
	}
	h.hasDesired = true
	h.mu.Unlock()

	readyCh := make(chan error, 1)
	go h.runLoop(targetURL, profileDir, dllPath, bounds, readyCh)

	select {
	case err := <-readyCh:
		return err
	case <-time.After(10 * time.Second):
		h.Close()
		return fmt.Errorf("WebView2 透明悬浮窗初始化超时")
	}
}

func (h *webview2Host) Sync(shouldShow, clickThrough, minimapHoverActive bool, bounds OverlayBounds) {
	nextDesired := wvDesiredState{
		shouldShow:         shouldShow,
		clickThrough:       clickThrough,
		minimapHoverActive: minimapHoverActive,
		bounds:             bounds,
	}
	h.mu.Lock()
	if h.hasDesired && h.desired == nextDesired {
		h.mu.Unlock()
		return
	}
	h.desired = nextDesired
	h.hasDesired = true
	hwnd := h.hwnd
	closed := h.closed
	h.mu.Unlock()

	if !closed && hwnd != 0 {
		_, _, _ = procPostMessageW.Call(hwnd, wmSyncHostState, 0, 0)
	}
}

func (h *webview2Host) EnsureTopMost() {
	h.mu.Lock()
	hwnd := h.hwnd
	closed := h.closed
	show := h.desired.shouldShow
	h.mu.Unlock()
	if !closed && hwnd != 0 && show {
		_, _, _ = procPostMessageW.Call(hwnd, wmEnsureTopMost, 0, 0)
	}
}

func (h *webview2Host) applyEnsureTopMost(hwnd uintptr) {
	h.mu.Lock()
	closed := h.closed
	show := h.desired.shouldShow
	h.mu.Unlock()
	if !closed && hwnd != 0 && show {
		// Dirty check: only call SetWindowPos when WS_EX_TOPMOST is lost or a foreign window sits above us.
		ex := getWindowLongPtr(hwnd, gwlExStyle)
		needTop := (ex & wsExTopMost) == 0
		if !needTop {
			prevHwnd, _, _ := procGetWindow.Call(hwnd, gwHwndPrev)
			if prevHwnd != 0 {
				var prevPID uint32
				_, _, _ = procGetWindowThreadProcessId.Call(prevHwnd, uintptr(unsafe.Pointer(&prevPID)))
				if prevPID != 0 && int(prevPID) != os.Getpid() {
					needTop = true
				}
			}
		}
		if needTop {
			_, _, _ = procSetWindowPos.Call(hwnd, hwndTopMost, 0, 0, 0, 0, uintptr(swpNoMove|swpNoSize|swpNoActivate))
		}
	}
}

func (h *webview2Host) Close() {
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		return
	}
	h.closed = true
	hwnd := h.hwnd
	h.mu.Unlock()

	if hwnd != 0 {
		_, _, _ = procPostMessageW.Call(hwnd, wmCloseHost, 0, 0)
		select {
		case <-h.doneCh:
		case <-time.After(1500 * time.Millisecond):
		}
	}
}

func (h *webview2Host) runLoop(targetURL, profileDir, dllPath string, bounds OverlayBounds, readyCh chan error) {
	defer crashlog.Recover("overlay.webview2Host.runLoop")
	defer close(h.doneCh)
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	ensureProcessDPIAwareness()

	_ = os.Setenv("WEBVIEW2_DEFAULT_BACKGROUND_COLOR", "00000000")
	_ = os.Setenv("WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS", webview2OverlayBrowserArgs)
	_, _, _ = procCoInitializeEx.Call(0, coinitApartmentThreaded)
	defer procCoUninitialize.Call()

	wvDLL := syscall.NewLazyDLL(dllPath)
	createEnvProc := wvDLL.NewProc("CreateWebViewEnvironmentWithOptionsInternal")
	if err := createEnvProc.Find(); err != nil {
		readyCh <- fmt.Errorf("加载 WebView2 入口失败: %v", err)
		return
	}

	hInst, _, _ := procGetModuleHandleW.Call(0)
	registerWVHostClass(hInst)

	clsPtr, _ := syscall.UTF16PtrFromString(wvHostClsName)
	titlePtr, _ := syscall.UTF16PtrFromString("WT_Tactical_WebView2_Overlay")

	// Pure borderless WS_POPUP with zero WS_CAPTION / WS_THICKFRAME / WS_BORDER.
	exStyle := uintptr(wsExTopMost | wsExToolWindow | wsExLayered | wsExTransparent | wsExNoActivate)
	style := uintptr(wsPopup)
	hwnd, _, _ := procCreateWindowExW.Call(
		exStyle,
		uintptr(unsafe.Pointer(clsPtr)),
		uintptr(unsafe.Pointer(titlePtr)),
		style,
		uintptr(int32(bounds.X)), uintptr(int32(bounds.Y)), uintptr(int32(bounds.Width)), uintptr(int32(bounds.Height)),
		0, 0, hInst, 0,
	)
	if hwnd == 0 {
		readyCh <- fmt.Errorf("创建 WebView2 宿主窗口失败")
		return
	}

	// Extend DWM glass/transparent composition across the entire client area & disable borders/rounding.
	if procDwmExtendFrame.Find() == nil {
		margins := dwmMargins{-1, -1, -1, -1}
		_, _, _ = procDwmExtendFrame.Call(hwnd, uintptr(unsafe.Pointer(&margins)))
	}
	if procDwmSetWindowAttribute.Find() == nil {
		ncPolicy := uint32(dwmncrpDisabled)
		_, _, _ = procDwmSetWindowAttribute.Call(hwnd, dwmwaNCRenderingPolicy, uintptr(unsafe.Pointer(&ncPolicy)), unsafe.Sizeof(ncPolicy))
		cornerPref := uint32(dwmwcpDoNotRound)
		_, _, _ = procDwmSetWindowAttribute.Call(hwnd, dwmwaWindowCornerPreference, uintptr(unsafe.Pointer(&cornerPref)), unsafe.Sizeof(cornerPref))
		borderNone := uint32(dwmwaColorNone)
		_, _, _ = procDwmSetWindowAttribute.Call(hwnd, dwmwaBorderColor, uintptr(unsafe.Pointer(&borderNone)), unsafe.Sizeof(borderNone))
	}

	wvHostRegMu.Lock()
	wvHostReg[hwnd] = h
	wvHostRegMu.Unlock()

	h.mu.Lock()
	h.hwnd = hwnd
	h.mu.Unlock()

	_ = os.MkdirAll(profileDir, 0o755)
	profilePtr, _ := syscall.UTF16PtrFromString(profileDir)
	urlPtr, _ := syscall.UTF16PtrFromString(targetURL)

	signalOnce := sync.Once{}
	sendReady := func(err error) {
		signalOnce.Do(func() {
			readyCh <- err
		})
	}

	envHandler := allocComHandler(func(hr uintptr, envPtr uintptr) {
		if int32(hr) < 0 || envPtr == 0 {
			sendReady(fmt.Errorf("CreateWebViewEnvironment 失败: 0x%X", uint32(hr)))
			return
		}
		comCall(envPtr, 1) // AddRef
		h.mu.Lock()
		h.env = envPtr
		h.mu.Unlock()

		ctrlHandler := allocComHandler(func(hr2 uintptr, ctrlPtr uintptr) {
			if int32(hr2) < 0 || ctrlPtr == 0 {
				sendReady(fmt.Errorf("CreateCoreWebView2Controller 失败: 0x%X", uint32(hr2)))
				return
			}
			comCall(ctrlPtr, 1) // AddRef

			var ctrl2 uintptr
			_ = comCall(ctrlPtr, 0, uintptr(unsafe.Pointer(&iidICoreWebView2Controller2)), uintptr(unsafe.Pointer(&ctrl2)))
			if ctrl2 != 0 {
				// COREWEBVIEW2_COLOR{A:0, R:0, G:0, B:0} => 0x00000000
				comCall(ctrl2, 27, 0)
			}

			var ctrl3 uintptr
			_ = comCall(ctrlPtr, 0, uintptr(unsafe.Pointer(&iidICoreWebView2Controller3)), uintptr(unsafe.Pointer(&ctrl3)))
			if ctrl3 != 0 {
				// put_ShouldDetectMonitorScaleChanges(true) & put_BoundsMode(COREWEBVIEW2_BOUNDS_MODE_USE_RAW_PIXELS = 0)
				_ = comCall(ctrl3, 31, 1)
				_ = comCall(ctrl3, 35, 0)
				comRelease(ctrl3)
			}

			var wvPtr uintptr
			_ = comCall(ctrlPtr, 25, uintptr(unsafe.Pointer(&wvPtr)))
			if wvPtr != 0 {
				var settingsPtr uintptr
				_ = comCall(wvPtr, 3, uintptr(unsafe.Pointer(&settingsPtr)))
				if settingsPtr != 0 {
					comCall(settingsPtr, 10, 0) // put_IsStatusBarEnabled(false)
					comCall(settingsPtr, 14, 0) // put_AreDefaultContextMenusEnabled(false)
					comCall(settingsPtr, 18, 0) // put_IsZoomControlEnabled(false)
					comRelease(settingsPtr)
				}
				comCall(wvPtr, 5, uintptr(unsafe.Pointer(urlPtr))) // Navigate
			}

			h.mu.Lock()
			h.controller = ctrlPtr
			h.controller2 = ctrl2
			h.webview = wvPtr
			h.mu.Unlock()

			h.applySync(hwnd)
			sendReady(nil)
		})

		h.mu.Lock()
		h.ctrlHandler = ctrlHandler
		h.mu.Unlock()

		r := comCall(envPtr, 3, hwnd, ctrlHandler) // CreateCoreWebView2Controller
		if int32(r) < 0 {
			sendReady(fmt.Errorf("CreateCoreWebView2Controller 调用失败: 0x%X", uint32(r)))
		}
	})

	h.mu.Lock()
	h.envHandler = envHandler
	h.mu.Unlock()

	r1, _, _ := createEnvProc.Call(1, 0, uintptr(unsafe.Pointer(profilePtr)), 0, envHandler)
	if int32(r1) < 0 {
		sendReady(fmt.Errorf("CreateWebViewEnvironmentWithOptionsInternal 调用失败: 0x%X", uint32(r1)))
	}

	var m winMsg
	for {
		ret, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(ret) <= 0 {
			break
		}
		_, _, _ = procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		_, _, _ = procDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}

	runtime.KeepAlive(profilePtr)
	runtime.KeepAlive(urlPtr)

	h.cleanupComLocked()

	wvHostRegMu.Lock()
	delete(wvHostReg, hwnd)
	wvHostRegMu.Unlock()

	h.mu.Lock()
	h.hwnd = 0
	h.closed = true
	h.mu.Unlock()
}

func (h *webview2Host) cleanupComLocked() {
	h.mu.Lock()
	wv := h.webview
	c2 := h.controller2
	c := h.controller
	env := h.env
	eh := h.envHandler
	ch := h.ctrlHandler
	eo := h.envOpts
	h.webview = 0
	h.controller2 = 0
	h.controller = 0
	h.env = 0
	h.envHandler = 0
	h.ctrlHandler = 0
	h.envOpts = 0
	h.mu.Unlock()

	if c != 0 {
		comCall(c, 24) // Close
	}
	comRelease(wv)
	comRelease(c2)
	comRelease(c)
	comRelease(env)
	releaseComHandler(ch)
	releaseComHandler(eh)
	freeEnvOptions(eo)
}

func queryWindowDPI(hwnd uintptr) uint32 {
	if hwnd != 0 && procGetDpiForWindow.Find() == nil {
		if r, _, _ := procGetDpiForWindow.Call(hwnd); r >= 48 && r <= 384 {
			return uint32(r)
		}
	}
	return 0
}

func flushDWMCompositor() {
	if procDwmFlush.Find() == nil {
		_, _, _ = procDwmFlush.Call()
	}
}

func (h *webview2Host) WindowDPI() (int, float64) {
	h.mu.Lock()
	hwnd := h.hwnd
	h.mu.Unlock()
	if dpi := queryWindowDPI(hwnd); dpi > 0 {
		return int(dpi), float64(dpi) / 96.0
	}
	return 0, 0
}

func (h *webview2Host) WaitHidden(timeout time.Duration) bool {
	h.mu.Lock()
	hwnd := h.hwnd
	h.mu.Unlock()
	if hwnd == 0 {
		return true
	}
	deadline := time.Now().Add(timeout)
	for {
		vis, _, _ := procIsWindowVisible.Call(hwnd)
		if vis == 0 {
			flushDWMCompositor()
			return true
		}
		if time.Now().After(deadline) {
			flushDWMCompositor()
			return false
		}
		time.Sleep(8 * time.Millisecond)
	}
}

func (h *webview2Host) applySync(hwnd uintptr) {
	h.mu.Lock()
	st := h.desired
	ctrl := h.controller
	closed := h.closed
	prevShown := h.lastShown
	prevBounds := h.lastBounds
	prevDPI := h.lastWindowDPI
	hasAppliedEx := h.hasAppliedExStyle
	prevAppliedEx := h.lastAppliedExStyle
	h.mu.Unlock()

	if closed {
		return
	}

	if !st.shouldShow {
		if prevShown || !hasAppliedEx || isWindowVisible(hwnd) {
			if ctrl != 0 {
				comCall(ctrl, 4, 0) // put_IsVisible(false)
			}
			_, _, _ = procShowWindow.Call(hwnd, swHide)
			flushDWMCompositor()
			h.mu.Lock()
			h.lastShown = false
			h.hasAppliedExStyle = true
			h.mu.Unlock()
		}
		return
	}

	curExStyle := getWindowLongPtr(hwnd, gwlExStyle)
	targetExStyle := curExStyle
	targetExStyle &^= wsExAppWindow
	targetExStyle |= (wsExTopMost | wsExToolWindow)
	if st.clickThrough && !st.minimapHoverActive {
		// Frame Locked + outside minimap / cursor hidden: strictly click-through
		targetExStyle |= (wsExLayered | wsExTransparent | wsExNoActivate)
	} else if st.clickThrough && st.minimapHoverActive {
		// Frame Locked + visible cursor inside minimap: allow wheel/drag while strictly preserving WS_EX_NOACTIVATE
		targetExStyle &^= (wsExLayered | wsExTransparent)
		targetExStyle |= wsExNoActivate
	} else {
		// Frame Unlocked (Window Edit Mode): allow frame drag/resize
		targetExStyle &^= (wsExLayered | wsExTransparent | wsExNoActivate)
	}

	exStyleChanged := !hasAppliedEx || targetExStyle != curExStyle || targetExStyle != prevAppliedEx
	if exStyleChanged {
		setWindowLongPtr(hwnd, gwlExStyle, targetExStyle)
	}

	b := st.bounds
	if b.Width < 320 || b.Height < 240 {
		b = primaryMonitorBounds()
	}
	curDPI := queryWindowDPI(hwnd)
	dpiChanged := curDPI != 0 && prevDPI != 0 && curDPI != prevDPI
	boundsChanged := !prevShown || prevBounds != b
	needPosCall := !prevShown || boundsChanged || exStyleChanged || dpiChanged
	if needPosCall {
		flags := uintptr(0)
		if !prevShown || exStyleChanged {
			flags |= swpFrameChange
		}
		if !prevShown {
			flags |= swpShowWindow
		}
		if !boundsChanged {
			flags |= (swpNoMove | swpNoSize)
		}
		if st.clickThrough {
			flags |= swpNoActivate
		}
		_, _, _ = procSetWindowPos.Call(
			hwnd,
			hwndTopMost,
			uintptr(int32(b.X)),
			uintptr(int32(b.Y)),
			uintptr(int32(b.Width)),
			uintptr(int32(b.Height)),
			flags,
		)
		if boundsChanged {
			// Guard against cross-DPI WM_DPICHANGED scaling offsets during SetWindowPos
			var actualRc winRect
			if r1, _, _ := procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&actualRc))); r1 != 0 {
				aw := int(actualRc.Right - actualRc.Left)
				ah := int(actualRc.Bottom - actualRc.Top)
				if actualRc.Left != int32(b.X) || actualRc.Top != int32(b.Y) || aw != b.Width || ah != b.Height {
					_, _, _ = procSetWindowPos.Call(
						hwnd,
						hwndTopMost,
						uintptr(int32(b.X)),
						uintptr(int32(b.Y)),
						uintptr(int32(b.Width)),
						uintptr(int32(b.Height)),
						uintptr(swpNoZOrder|swpNoActivate),
					)
				}
			}
		}
	}
	if !prevShown {
		if st.clickThrough {
			_, _, _ = procShowWindow.Call(hwnd, swShowNoActivate)
		} else {
			_, _, _ = procShowWindow.Call(hwnd, swShow)
		}
	}
	if ctrl != 0 && (boundsChanged || dpiChanged) {
		var rc winRect
		_, _, _ = procGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&rc)))
		comCall(ctrl, 6, uintptr(unsafe.Pointer(&rc))) // put_Bounds(&rc)
		comCall(ctrl, 4, 1)                             // put_IsVisible(true)
		comCall(ctrl, 23)                               // NotifyParentWindowPositionChanged
	}
	h.mu.Lock()
	h.lastShown = true
	h.lastBounds = b
	if curDPI != 0 {
		h.lastWindowDPI = curDPI
	}
	h.hasAppliedExStyle = true
	h.lastAppliedExStyle = targetExStyle
	if exStyleChanged {
		h.styleWriteCount++
	}
	if needPosCall {
		h.posWriteCount++
	}
	h.mu.Unlock()
}

func (h *webview2Host) refreshDpiBounds(hwnd uintptr) {
	h.mu.Lock()
	st := h.desired
	ctrl := h.controller
	closed := h.closed
	h.mu.Unlock()

	if closed || !st.shouldShow {
		return
	}
	b := st.bounds
	if b.Width >= 320 && b.Height >= 240 {
		var actualRc winRect
		if r1, _, _ := procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&actualRc))); r1 != 0 {
			aw := int(actualRc.Right - actualRc.Left)
			ah := int(actualRc.Bottom - actualRc.Top)
			if actualRc.Left != int32(b.X) || actualRc.Top != int32(b.Y) || aw != b.Width || ah != b.Height {
				_, _, _ = procSetWindowPos.Call(
					hwnd,
					hwndTopMost,
					uintptr(int32(b.X)),
					uintptr(int32(b.Y)),
					uintptr(int32(b.Width)),
					uintptr(int32(b.Height)),
					uintptr(swpNoZOrder|swpNoActivate),
				)
			}
		}
	}
	if ctrl != 0 {
		var rc winRect
		_, _, _ = procGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&rc)))
		comCall(ctrl, 6, uintptr(unsafe.Pointer(&rc))) // put_Bounds(&rc)
		comCall(ctrl, 23)                               // NotifyParentWindowPositionChanged
	}
}

func (h *webview2Host) handleMsg(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
	switch msg {
	case wmEraseBkgnd:
		return 1

	case wmPaint:
		var ps paintStruct
		hdc, _, _ := procBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		if hdc != 0 {
			brush, _, _ := procGetStockObject.Call(blackBrushStock)
			if brush != 0 {
				_, _, _ = procFillRect.Call(hdc, uintptr(unsafe.Pointer(&ps.RcPaint)), brush)
			}
			_, _, _ = procEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		}
		return 0

	case wmMouseActivate:
		h.mu.Lock()
		noAct := h.desired.clickThrough || h.desired.minimapHoverActive
		h.mu.Unlock()
		if noAct {
			return maNoActivate
		}

	case wmSize:
		h.mu.Lock()
		ctrl := h.controller
		h.mu.Unlock()
		if ctrl != 0 {
			var rc winRect
			_, _, _ = procGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&rc)))
			comCall(ctrl, 6, uintptr(unsafe.Pointer(&rc)))
		}
		return 0

	case wmMove:
		h.mu.Lock()
		ctrl := h.controller
		h.mu.Unlock()
		if ctrl != 0 {
			comCall(ctrl, 23) // NotifyParentWindowPositionChanged
		}

	case wmWindowPosChanged:
		if lParam != 0 {
			wp := (*winWindowPos)(rawPtr(lParam))
			if (wp.Flags & (swpNoMove | swpNoSize)) == (swpNoMove | swpNoSize) {
				break
			}
		}
		h.mu.Lock()
		ctrl := h.controller
		h.mu.Unlock()
		if ctrl != 0 {
			comCall(ctrl, 23) // NotifyParentWindowPositionChanged
		}

	case wmSyncHostState:
		h.applySync(hwnd)
		return 0

	case wmDisplayChange:
		if h.mgr != nil {
			h.mgr.ScheduleDisplayChange()
		}
		return 0

	case wmDpiChanged:
		h.refreshDpiBounds(hwnd)
		_, _, _ = procPostMessageW.Call(hwnd, wmRefreshDpiBounds, 0, 0)
		if h.mgr != nil {
			h.mgr.ScheduleDisplayChange()
		}
		return 0

	case wmRefreshDpiBounds:
		h.refreshDpiBounds(hwnd)
		return 0

	case wmEnsureTopMost:
		h.applyEnsureTopMost(hwnd)
		return 0

	case wmCloseHost:
		h.cleanupComLocked()
		_, _, _ = procDestroyWindow.Call(hwnd)
		return 0

	case wmDestroy:
		_, _, _ = procPostQuitMessage.Call(0)
		return 0
	}

	r, _, _ := procDefWindowProcW.Call(hwnd, uintptr(msg), wParam, lParam)
	return r
}
