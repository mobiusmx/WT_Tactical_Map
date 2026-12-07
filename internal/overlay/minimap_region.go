package overlay

import "math"

// MinimapClientRect describes the minimap stage bounding rect reported by the WebView2 overlay.
type MinimapClientRect struct {
	Visible       bool    `json:"visible"`
	Left          float64 `json:"left"`
	Top           float64 `json:"top"`
	Width         float64 `json:"width"`
	Height        float64 `json:"height"`
	DPR           float64 `json:"dpr"`
	CasAutoHidden bool    `json:"cas_auto_hidden,omitempty"`
}

// ScreenRect represents a physical screen coordinate rectangle [Left, Right) x [Top, Bottom).
type ScreenRect struct {
	Left   int32
	Top    int32
	Right  int32
	Bottom int32
}

// Contains reports whether physical screen coordinates (x, y) lie inside the rectangle.
func (r ScreenRect) Contains(x, y int32) bool {
	return r.Right > r.Left && r.Bottom > r.Top && x >= r.Left && x < r.Right && y >= r.Top && y < r.Bottom
}

// ComputePhysicalMinimapRect converts CSS client rect + window physical origin into screen coordinates.
func ComputePhysicalMinimapRect(winLeft, winTop int, r MinimapClientRect) (ScreenRect, float64, bool) {
	dpr := r.DPR
	if dpr <= 0.25 || dpr > 4.0 || math.IsNaN(dpr) || math.IsInf(dpr, 0) {
		dpr = 1.0
	}
	if !r.Visible || r.Width < 32 || r.Height < 32 {
		return ScreenRect{}, dpr, false
	}
	rect := ScreenRect{
		Left:   int32(winLeft) + int32(math.Round(r.Left*dpr)),
		Top:    int32(winTop) + int32(math.Round(r.Top*dpr)),
		Right:  int32(winLeft) + int32(math.Round((r.Left+r.Width)*dpr)),
		Bottom: int32(winTop) + int32(math.Round((r.Top+r.Height)*dpr)),
	}
	return rect, dpr, rect.Right > rect.Left && rect.Bottom > rect.Top
}

// MinimapHoverEvalInput contains window, cursor visibility, and rect state for evaluating
// whether the locked overlay should lift WS_EX_TRANSPARENT strictly over the minimap rect.
type MinimapHoverEvalInput struct {
	Running             bool
	Visible             bool
	Interactive         bool
	MinimapEnabled      bool
	HotkeyCaptureActive bool
	CursorVisible       bool
	MouseButtonDown     bool
	PrevHoverActive     bool
	CursorX             int32
	CursorY             int32
	MinimapRect         ScreenRect
	HasMinimapRect      bool
}

// EvaluateMinimapHoverMode returns true only when the frame-locked overlay has a visible cursor
// inside the minimap rect (or continuing an active drag). Areas outside always remain WS_EX_TRANSPARENT.
func EvaluateMinimapHoverMode(in MinimapHoverEvalInput) bool {
	if !in.Running || !in.Visible || in.Interactive || !in.MinimapEnabled || in.HotkeyCaptureActive || !in.HasMinimapRect {
		return false
	}
	if !in.CursorVisible {
		return false
	}
	if in.MinimapRect.Contains(in.CursorX, in.CursorY) {
		return true
	}
	if in.PrevHoverActive && in.MouseButtonDown {
		return true
	}
	return false
}
