//go:build !windows

package overlay

import "fmt"

// VirtualScreenRect returns fallback bounds on non-Windows platforms.
func VirtualScreenRect() ScreenRect {
	return ScreenRect{Left: 0, Top: 0, Right: 1920, Bottom: 1080}
}

// CaptureScreenRectGray is only supported on Windows.
func CaptureScreenRectGray(x, y, w, h int) (*GrayImage, error) {
	return nil, fmt.Errorf("桌面截屏仅支持 Windows 系统")
}
