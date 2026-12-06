//go:build windows

package overlay

import (
	"sync"
	"syscall"
	"unsafe"

	"wt-tactical-map/internal/crashlog"
)

const (
	eddGetDeviceInterfaceName = 0x00000001
	mdtEffectiveDpi           = 0
)

var (
	shcore = syscall.NewLazyDLL("shcore.dll")

	procEnumDisplayMonitors = user32.NewProc("EnumDisplayMonitors")
	procEnumDisplayDevicesW = user32.NewProc("EnumDisplayDevicesW")
	procEnumWindows         = user32.NewProc("EnumWindows")
	procIsIconic            = user32.NewProc("IsIconic")
	procGetDpiForSystem     = user32.NewProc("GetDpiForSystem")
	procGetDpiForMonitor    = shcore.NewProc("GetDpiForMonitor")
)

type monitorInfoExW struct {
	cbSize    uint32
	rcMonitor winRect
	rcWork    winRect
	dwFlags   uint32
	szDevice  [32]uint16
}

type displayDeviceW struct {
	cb           uint32
	deviceName   [32]uint16
	deviceString [128]uint16
	stateFlags   uint32
	deviceID     [128]uint16
	deviceKey    [128]uint16
}

func queryMonitorEDIDDeviceID(adapterName string) string {
	namePtr, err := syscall.UTF16PtrFromString(adapterName)
	if err != nil {
		return ""
	}
	var dd displayDeviceW
	dd.cb = uint32(unsafe.Sizeof(dd))
	// Try interface-name flag first (yields stable EDID path \\?\DISPLAY#...#{GUID})
	r1, _, _ := procEnumDisplayDevicesW.Call(
		uintptr(unsafe.Pointer(namePtr)),
		0,
		uintptr(unsafe.Pointer(&dd)),
		eddGetDeviceInterfaceName,
	)
	if r1 != 0 {
		if id := syscall.UTF16ToString(dd.deviceID[:]); id != "" {
			return id
		}
	}
	dd = displayDeviceW{cb: uint32(unsafe.Sizeof(dd))}
	r2, _, _ := procEnumDisplayDevicesW.Call(
		uintptr(unsafe.Pointer(namePtr)),
		0,
		uintptr(unsafe.Pointer(&dd)),
		0,
	)
	if r2 != 0 {
		return syscall.UTF16ToString(dd.deviceID[:])
	}
	return ""
}

func queryMonitorDPI(hMon uintptr) (int, float64) {
	if hMon != 0 && procGetDpiForMonitor.Find() == nil {
		var dpiX, dpiY uint32
		hr, _, _ := procGetDpiForMonitor.Call(
			hMon,
			uintptr(mdtEffectiveDpi),
			uintptr(unsafe.Pointer(&dpiX)),
			uintptr(unsafe.Pointer(&dpiY)),
		)
		if hr == 0 && dpiX >= 48 && dpiX <= 384 {
			return int(dpiX), float64(dpiX) / 96.0
		}
	}
	return 96, 1.0
}

var (
	enumMonitorsMu     sync.Mutex
	enumMonitorsResult []MonitorDescriptor
	enumMonitorsCb     = syscall.NewCallback(func(hMon uintptr, _ uintptr, _ uintptr, _ uintptr) uintptr {
		defer crashlog.Recover("overlay.enumMonitorsCb")
		var mi monitorInfoExW
		mi.cbSize = uint32(unsafe.Sizeof(mi))
		r1, _, _ := procGetMonitorInfoW.Call(hMon, uintptr(unsafe.Pointer(&mi)))
		if r1 == 0 {
			return 1
		}
		devName := syscall.UTF16ToString(mi.szDevice[:])
		devID := queryMonitorEDIDDeviceID(devName)
		w := int(mi.rcMonitor.Right - mi.rcMonitor.Left)
		h := int(mi.rcMonitor.Bottom - mi.rcMonitor.Top)
		if w <= 0 || h <= 0 {
			return 1
		}
		dpi, scale := queryMonitorDPI(hMon)
		enumMonitorsResult = append(enumMonitorsResult, MonitorDescriptor{
			ProfileKey:  BuildMonitorProfileKey(devID, devName, w, h),
			DeviceName:  devName,
			DeviceID:    devID,
			DPI:         dpi,
			ScaleFactor: scale,
			MonitorRect: ScreenRect{Left: mi.rcMonitor.Left, Top: mi.rcMonitor.Top, Right: mi.rcMonitor.Right, Bottom: mi.rcMonitor.Bottom},
			WorkRect:    ScreenRect{Left: mi.rcWork.Left, Top: mi.rcWork.Top, Right: mi.rcWork.Right, Bottom: mi.rcWork.Bottom},
			Width:       w,
			Height:      h,
			IsPrimary:   (mi.dwFlags & 1) != 0,
		})
		return 1
	})
)

func enumerateMonitors() []MonitorDescriptor {
	ensureProcessDPIAwareness()

	var list []MonitorDescriptor
	enumMonitorsMu.Lock()
	func() {
		defer func() {
			enumMonitorsResult = nil
			enumMonitorsMu.Unlock()
		}()
		enumMonitorsResult = nil
		_, _, _ = procEnumDisplayMonitors.Call(0, 0, enumMonitorsCb, 0)
		list = enumMonitorsResult
	}()

	if len(list) == 0 {
		pb := primaryMonitorBounds()
		sysDPI := 96
		if procGetDpiForSystem.Find() == nil {
			if r, _, _ := procGetDpiForSystem.Call(); r >= 48 && r <= 384 {
				sysDPI = int(r)
			}
		}
		list = append(list, MonitorDescriptor{
			ProfileKey:  BuildMonitorProfileKey("", "PRIMARY", pb.Width, pb.Height),
			DeviceName:  "PRIMARY",
			DPI:         sysDPI,
			ScaleFactor: float64(sysDPI) / 96.0,
			MonitorRect: ScreenRect{Left: int32(pb.X), Top: int32(pb.Y), Right: int32(pb.X + pb.Width), Bottom: int32(pb.Y + pb.Height)},
			WorkRect:    ScreenRect{Left: int32(pb.X), Top: int32(pb.Y), Right: int32(pb.X + pb.Width), Bottom: int32(pb.Y + pb.Height)},
			Width:       pb.Width,
			Height:      pb.Height,
			IsPrimary:   true,
		})
	}
	return FormatMonitorLabels(list)
}

func queryProcessImageName(pid uint32) string {
	if pid == 0 {
		return ""
	}
	hProc, _, _ := procOpenProcess.Call(processQueryLimitedInfo, 0, uintptr(pid))
	if hProc == 0 {
		return ""
	}
	defer procCloseHandle.Call(hProc)
	var buf [512]uint16
	sz := uint32(len(buf))
	r1, _, _ := procQueryFullProcessImageName.Call(hProc, 0, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&sz)))
	if r1 != 0 && sz > 0 {
		return syscall.UTF16ToString(buf[:sz])
	}
	return ""
}

type wtWindowCandidate struct {
	hwnd     uintptr
	procName string
	rect     ScreenRect
	area     int64
	isFg     bool
}

var (
	enumWindowsMu   sync.Mutex
	enumWindowsFg   uintptr
	enumWindowsBest *wtWindowCandidate
	enumWindowsCb   = syscall.NewCallback(func(hwnd uintptr, _ uintptr) uintptr {
		defer crashlog.Recover("overlay.enumWindowsCb")
		if hwnd == 0 {
			return 1
		}
		vis, _, _ := procIsWindowVisible.Call(hwnd)
		if vis == 0 {
			return 1
		}
		if procIsIconic.Find() == nil {
			iconic, _, _ := procIsIconic.Call(hwnd)
			if iconic != 0 {
				return 1
			}
		}
		var rc winRect
		r1, _, _ := procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&rc)))
		if r1 == 0 {
			return 1
		}
		w := int64(rc.Right - rc.Left)
		h := int64(rc.Bottom - rc.Top)
		if w < 320 || h < 240 {
			return 1
		}
		var pid uint32
		_, _, _ = procGetWindowThreadProcessId.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
		procName := queryProcessImageName(pid)
		if !isWTProcessName(procName) {
			return 1
		}
		cand := &wtWindowCandidate{
			hwnd:     hwnd,
			procName: procName,
			rect:     ScreenRect{Left: rc.Left, Top: rc.Top, Right: rc.Right, Bottom: rc.Bottom},
			area:     w * h,
			isFg:     hwnd == enumWindowsFg,
		}
		if enumWindowsBest == nil {
			enumWindowsBest = cand
			return 1
		}
		if cand.isFg && !enumWindowsBest.isFg {
			enumWindowsBest = cand
		} else if cand.isFg == enumWindowsBest.isFg && cand.area > enumWindowsBest.area {
			enumWindowsBest = cand
		}
		return 1
	})
)

func findWarThunderWindow() (hwnd uintptr, procName string, rect ScreenRect, hMon uintptr, ok bool) {
	fg, _, _ := procGetForegroundWindow.Call()

	var best *wtWindowCandidate
	enumWindowsMu.Lock()
	func() {
		defer func() {
			enumWindowsBest = nil
			enumWindowsFg = 0
			enumWindowsMu.Unlock()
		}()
		enumWindowsFg = fg
		enumWindowsBest = nil
		_, _, _ = procEnumWindows.Call(enumWindowsCb, 0)
		best = enumWindowsBest
	}()

	if best == nil {
		return 0, "", ScreenRect{}, 0, false
	}
	hMon, _, _ = procMonitorFromWindow.Call(best.hwnd, monitorDefaultToNearest)
	return best.hwnd, best.procName, best.rect, hMon, true
}

func findWarThunderMonitor(monitors []MonitorDescriptor) (MonitorDescriptor, uintptr, ScreenRect, bool) {
	_, _, wtRect, hMon, ok := findWarThunderWindow()
	if !ok {
		return MonitorDescriptor{}, 0, ScreenRect{}, false
	}
	if hMon != 0 {
		var mi monitorInfoExW
		mi.cbSize = uint32(unsafe.Sizeof(mi))
		r1, _, _ := procGetMonitorInfoW.Call(hMon, uintptr(unsafe.Pointer(&mi)))
		if r1 != 0 {
			devName := syscall.UTF16ToString(mi.szDevice[:])
			mRect := ScreenRect{
				Left:   mi.rcMonitor.Left,
				Top:    mi.rcMonitor.Top,
				Right:  mi.rcMonitor.Right,
				Bottom: mi.rcMonitor.Bottom,
			}
			for _, m := range monitors {
				if m.MonitorRect == mRect && (devName == "" || m.DeviceName == devName) {
					return m, hMon, wtRect, true
				}
			}
			for _, m := range monitors {
				if m.MonitorRect == mRect {
					return m, hMon, wtRect, true
				}
			}
		}
	}
	if m, matched := SelectTargetMonitor(monitors, OverlayBounds{}, &wtRect); matched {
		return m, hMon, wtRect, true
	}
	return MonitorDescriptor{}, hMon, wtRect, false
}
