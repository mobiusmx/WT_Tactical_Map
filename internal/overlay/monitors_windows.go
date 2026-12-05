//go:build windows

package overlay

import (
	"syscall"
	"unsafe"
)

const eddGetDeviceInterfaceName = 0x00000001

var (
	procEnumDisplayMonitors = user32.NewProc("EnumDisplayMonitors")
	procEnumDisplayDevicesW = user32.NewProc("EnumDisplayDevicesW")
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

func enumerateMonitors() []MonitorDescriptor {
	var list []MonitorDescriptor
	cb := syscall.NewCallback(func(hMon uintptr, _ uintptr, _ uintptr, _ uintptr) uintptr {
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
		list = append(list, MonitorDescriptor{
			ProfileKey:  BuildMonitorProfileKey(devID, devName, w, h),
			DeviceName:  devName,
			DeviceID:    devID,
			MonitorRect: ScreenRect{Left: mi.rcMonitor.Left, Top: mi.rcMonitor.Top, Right: mi.rcMonitor.Right, Bottom: mi.rcMonitor.Bottom},
			WorkRect:    ScreenRect{Left: mi.rcWork.Left, Top: mi.rcWork.Top, Right: mi.rcWork.Right, Bottom: mi.rcWork.Bottom},
			Width:       w,
			Height:      h,
			IsPrimary:   (mi.dwFlags & 1) != 0,
		})
		return 1
	})

	_, _, _ = procEnumDisplayMonitors.Call(0, 0, cb, 0)
	if len(list) == 0 {
		pb := primaryMonitorBounds()
		list = append(list, MonitorDescriptor{
			ProfileKey:  BuildMonitorProfileKey("", "PRIMARY", pb.Width, pb.Height),
			DeviceName:  "PRIMARY",
			MonitorRect: ScreenRect{Left: int32(pb.X), Top: int32(pb.Y), Right: int32(pb.X + pb.Width), Bottom: int32(pb.Y + pb.Height)},
			WorkRect:    ScreenRect{Left: int32(pb.X), Top: int32(pb.Y), Right: int32(pb.X + pb.Width), Bottom: int32(pb.Y + pb.Height)},
			Width:       pb.Width,
			Height:      pb.Height,
			IsPrimary:   true,
		})
	}
	return list
}
