//go:build windows

package overlay

import (
	"fmt"
	"unsafe"
)

var (
	procGetDC                  = user32.NewProc("GetDC")
	procReleaseDC              = user32.NewProc("ReleaseDC")
	procCreateCompatibleDC     = gdi32.NewProc("CreateCompatibleDC")
	procDeleteDC               = gdi32.NewProc("DeleteDC")
	procCreateDIBSection       = gdi32.NewProc("CreateDIBSection")
	procBitBlt                 = gdi32.NewProc("BitBlt")
)

const (
	biRGB       = 0
	dibRGBColors = 0
	srcCopy     = 0x00CC0020
)

type bitmapInfoHeader struct {
	BiSize          uint32
	BiWidth         int32
	BiHeight        int32
	BiPlanes        uint16
	BiBitCount      uint16
	BiCompression   uint32
	BiSizeImage     uint32
	BiXPelsPerMeter int32
	BiYPelsPerMeter int32
	BiClrUsed       uint32
	BiClrImportant  uint32
}

type bitmapInfo struct {
	BmiHeader bitmapInfoHeader
	BmiColors [1]uint32
}

// VirtualScreenRect returns the Per-Monitor V2 physical virtual desktop bounds.
func VirtualScreenRect() ScreenRect {
	ensureProcessDPIAwareness()
	vx, _, _ := procGetSystemMetrics.Call(smXVirtualScreen)
	vy, _, _ := procGetSystemMetrics.Call(smYVirtualScreen)
	vw, _, _ := procGetSystemMetrics.Call(smCxVirtualScreen)
	vh, _, _ := procGetSystemMetrics.Call(smCyVirtualScreen)
	l := int32(vx)
	t := int32(vy)
	w := int32(vw)
	h := int32(vh)
	if w <= 0 {
		w = 1920
	}
	if h <= 0 {
		h = 1080
	}
	return ScreenRect{Left: l, Top: t, Right: l + w, Bottom: t + h}
}

// CaptureScreenRectGray captures a physical desktop rectangle [x, y, x+w, y+h)
// using standard Windows GDI desktop composition (GetDC(0) + BitBlt) and converts it
// directly to a contiguous grayscale image buffer (row-major, 1 byte per pixel).
// Supports negative secondary monitor coordinates and mixed-DPI monitors.
func CaptureScreenRectGray(x, y, w, h int) (*GrayImage, error) {
	if w <= 0 || h <= 0 || w > 16384 || h > 16384 {
		return nil, fmt.Errorf("无效截屏尺寸: %dx%d", w, h)
	}
	ensureProcessDPIAwareness()

	virt := VirtualScreenRect()
	x0 := int32(x)
	y0 := int32(y)
	x1 := int32(x + w)
	y1 := int32(y + h)
	if x0 < virt.Left {
		x0 = virt.Left
	}
	if y0 < virt.Top {
		y0 = virt.Top
	}
	if x1 > virt.Right {
		x1 = virt.Right
	}
	if y1 > virt.Bottom {
		y1 = virt.Bottom
	}
	if x1 <= x0 || y1 <= y0 {
		return nil, fmt.Errorf("截屏区域 (%d,%d %dx%d) 超出虚拟桌面 (%d,%d,%d,%d)", x, y, w, h, virt.Left, virt.Top, virt.Right, virt.Bottom)
	}
	x = int(x0)
	y = int(y0)
	w = int(x1 - x0)
	h = int(y1 - y0)

	hdcScreen, _, _ := procGetDC.Call(0)
	if hdcScreen == 0 {
		return nil, fmt.Errorf("GetDC(0) 失败")
	}
	defer procReleaseDC.Call(0, hdcScreen)

	hdcMem, _, _ := procCreateCompatibleDC.Call(hdcScreen)
	if hdcMem == 0 {
		return nil, fmt.Errorf("CreateCompatibleDC 失败")
	}
	defer procDeleteDC.Call(hdcMem)

	var bmi bitmapInfo
	bmi.BmiHeader = bitmapInfoHeader{
		BiSize:        uint32(unsafe.Sizeof(bmi.BmiHeader)),
		BiWidth:       int32(w),
		BiHeight:      -int32(h), // top-down DIB
		BiPlanes:      1,
		BiBitCount:    32,
		BiCompression: biRGB,
	}

	var bits unsafe.Pointer
	hBmp, _, _ := procCreateDIBSection.Call(
		hdcMem,
		uintptr(unsafe.Pointer(&bmi)),
		dibRGBColors,
		uintptr(unsafe.Pointer(&bits)),
		0,
		0,
	)
	if hBmp != 0 {
		defer procDeleteObject.Call(hBmp)
	}
	if hBmp == 0 || bits == nil {
		return nil, fmt.Errorf("CreateDIBSection 失败")
	}

	oldObj, _, _ := procSelectObject.Call(hdcMem, hBmp)
	if oldObj == 0 || oldObj == ^uintptr(0) {
		return nil, fmt.Errorf("SelectObject 失败")
	}
	defer procSelectObject.Call(hdcMem, oldObj)

	ok, _, _ := procBitBlt.Call(
		hdcMem,
		0, 0, uintptr(w), uintptr(h),
		hdcScreen,
		uintptr(int32(x)), uintptr(int32(y)),
		srcCopy,
	)
	if ok == 0 {
		return nil, fmt.Errorf("BitBlt 截屏失败 (rect=%d,%d %dx%d)", x, y, w, h)
	}

	totalPixels := w * h
	bgra := unsafe.Slice((*byte)(bits), totalPixels*4)
	pix := make([]uint8, totalPixels)
	for i := 0; i < totalPixels; i++ {
		off := i * 4
		b := uint32(bgra[off])
		g := uint32(bgra[off+1])
		r := uint32(bgra[off+2])
		// ITU-R BT.601 luminance
		pix[i] = uint8((299*r + 587*g + 114*b) / 1000)
	}
	return &GrayImage{
		Width:  w,
		Height: h,
		Pix:    pix,
	}, nil
}
