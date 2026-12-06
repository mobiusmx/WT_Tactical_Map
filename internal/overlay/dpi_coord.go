package overlay

import "math"

// OverlayMinimapLayout represents the logical CSS minimap container and inner alignment
// derived from a physical screen rectangle on a specific monitor DPI scale.
type OverlayMinimapLayout struct {
	Anchor          string
	MinimapSize     int
	MinimapOffsetX  int
	MinimapOffsetY  int
	MapInnerScale   float64
	MapInnerOffsetX float64
	MapInnerOffsetY float64
	BoxRect         ScreenRect
}

// NormalizeDPIScale returns a validated DPI scale factor in [0.5, 4.0], falling back to dpi/96 or 1.0.
func NormalizeDPIScale(scale float64, dpi int) float64 {
	if scale >= 0.5 && scale <= 4.0 && !math.IsNaN(scale) && !math.IsInf(scale, 0) {
		return scale
	}
	if dpi >= 48 && dpi <= 384 {
		return float64(dpi) / 96.0
	}
	return 1.0
}

// PhysicalToLogicalPx converts physical pixels to logical CSS pixels at the given DPI scale.
func PhysicalToLogicalPx(phys, scale float64) float64 {
	s := NormalizeDPIScale(scale, 0)
	return phys / s
}

// LogicalToPhysicalPx converts logical CSS pixels to physical pixels at the given DPI scale.
func LogicalToPhysicalPx(css, scale float64) float64 {
	s := NormalizeDPIScale(scale, 0)
	return css * s
}

func monitorPhysicalBounds(mon MonitorDescriptor) (monL, monT, monR, monB int) {
	monL = int(mon.MonitorRect.Left)
	monT = int(mon.MonitorRect.Top)
	monR = int(mon.MonitorRect.Right)
	monB = int(mon.MonitorRect.Bottom)
	if monR <= monL {
		w := mon.Width
		if w <= 0 {
			w = 1920
		}
		monR = monL + w
	}
	if monB <= monT {
		h := mon.Height
		if h <= 0 {
			h = 1080
		}
		monB = monT + h
	}
	return monL, monT, monR, monB
}

// PhysicalMapRectToOverlayLayout converts a matched physical map rectangle into unified
// logical CSS overlay layout coordinates without introducing top-left phantom padding.
func PhysicalMapRectToOverlayLayout(mapRect ScreenRect, mon MonitorDescriptor, scale float64) OverlayMinimapLayout {
	return PhysicalMapRectToOverlayLayoutForCorner(mapRect, mon, scale, MinimapAnchorBottomRight)
}

// PhysicalMapRectToOverlayLayoutForCorner converts a matched physical map rectangle into unified
// logical CSS overlay layout coordinates anchored at either "bottom-right" or "top-right".
func PhysicalMapRectToOverlayLayoutForCorner(mapRect ScreenRect, mon MonitorDescriptor, scale float64, corner string) OverlayMinimapLayout {
	anchor := NormalizeMinimapAnchor(corner, MinimapAnchorBottomRight)
	s := NormalizeDPIScale(scale, mon.DPI)
	monL, monT, monR, monB := monitorPhysicalBounds(mon)

	mapPhysX := int(mapRect.Left)
	mapPhysY := int(mapRect.Top)
	mapPhysW := int(mapRect.Right - mapRect.Left)
	mapPhysH := int(mapRect.Bottom - mapRect.Top)
	if mapPhysW < 1 {
		mapPhysW = 1
	}
	if mapPhysH < 1 {
		mapPhysH = 1
	}

	boxL := clampIntRange(mapPhysX, monL, monR-64)
	boxT := clampIntRange(mapPhysY, monT, monB-64)
	boxR := clampIntRange(mapPhysX+mapPhysW, boxL+64, monR)
	boxB := clampIntRange(mapPhysY+mapPhysH, boxT+64, monB)
	boxPhysW := boxR - boxL
	boxPhysH := boxB - boxT

	logicalMonW := int(math.Round(float64(monR-monL) / s))
	logicalMonH := int(math.Round(float64(monB-monT) / s))
	if logicalMonW < 320 {
		logicalMonW = 320
	}
	if logicalMonH < 240 {
		logicalMonH = 240
	}
	maxLogicalSize := MaxMinimapSizeForViewport(logicalMonW, logicalMonH)

	logicalBoxW := float64(boxPhysW) / s
	logicalBoxH := float64(boxPhysH) / s
	logicalSize := clampIntRange(int(math.Round(math.Max(logicalBoxW, logicalBoxH))), MinMinimapSizeCSS, maxLogicalSize)

	maxOffX := logicalMonW - logicalSize
	if maxOffX < 0 {
		maxOffX = 0
	}
	maxOffY := logicalMonH - logicalSize
	if maxOffY < 0 {
		maxOffY = 0
	}
	offsetX := clampIntRange(int(math.Round(float64(monR-boxR)/s)), 0, maxOffX)
	var offsetY int
	if anchor == MinimapAnchorTopRight {
		offsetY = clampIntRange(int(math.Round(float64(boxT-monT)/s)), 0, maxOffY)
	} else {
		offsetY = clampIntRange(int(math.Round(float64(monB-boxB)/s)), 0, maxOffY)
	}

	clipped := mapPhysX < monL || mapPhysY < monT || (mapPhysX+mapPhysW) > monR || (mapPhysY+mapPhysH) > monB
	squareAspect := math.Abs(float64(mapPhysW-mapPhysH))/float64(maxInt(mapPhysW, mapPhysH)) <= 0.02

	innerScale := 1.0
	innerOffX := 0.0
	innerOffY := 0.0
	if clipped || !squareAspect {
		aspect := float64(mapPhysH) / math.Max(1.0, float64(mapPhysW))
		baseW := float64(logicalSize)
		if aspect > 1.0 {
			baseW = float64(logicalSize) / aspect
		}
		logicalMapW := float64(mapPhysW) / s
		innerScale = logicalMapW / math.Max(1.0, baseW)
		if innerScale < MinMapInnerScale {
			innerScale = MinMapInnerScale
		} else if innerScale > MaxMapInnerScale {
			innerScale = MaxMapInnerScale
		}
		innerScale = math.Round(innerScale*10000) / 10000

		stageRight := float64(monR) - float64(offsetX)*s
		stageSizePhys := float64(logicalSize) * s
		stageCenterX := stageRight - stageSizePhys*0.5
		var stageCenterY float64
		if anchor == MinimapAnchorTopRight {
			stageTop := float64(monT) + float64(offsetY)*s
			stageCenterY = stageTop + stageSizePhys*0.5
		} else {
			stageBottom := float64(monB) - float64(offsetY)*s
			stageCenterY = stageBottom - stageSizePhys*0.5
		}

		mapCenterX := float64(mapPhysX) + float64(mapPhysW)*0.5
		mapCenterY := float64(mapPhysY) + float64(mapPhysH)*0.5
		innerOffX = math.Round(((mapCenterX-stageCenterX)/s)*10) / 10
		innerOffY = math.Round(((mapCenterY-stageCenterY)/s)*10) / 10
		if innerOffX < -MaxMapInnerOffset {
			innerOffX = -MaxMapInnerOffset
		} else if innerOffX > MaxMapInnerOffset {
			innerOffX = MaxMapInnerOffset
		}
		if innerOffY < -MaxMapInnerOffset {
			innerOffY = -MaxMapInnerOffset
		} else if innerOffY > MaxMapInnerOffset {
			innerOffY = MaxMapInnerOffset
		}
	}

	return OverlayMinimapLayout{
		Anchor:          anchor,
		MinimapSize:     logicalSize,
		MinimapOffsetX:  offsetX,
		MinimapOffsetY:  offsetY,
		MapInnerScale:   innerScale,
		MapInnerOffsetX: innerOffX,
		MapInnerOffsetY: innerOffY,
		BoxRect: ScreenRect{
			Left:   int32(boxL),
			Top:    int32(boxT),
			Right:  int32(boxR),
			Bottom: int32(boxB),
		},
	}
}

// PhysicalBoxAndMapRectToOverlayLayout converts a visible native minimap outer box (boxRect)
// and the full projected map.img rectangle (mapRect) into logical CSS layout coordinates.
// For uncropped square maps where boxRect == mapRect, it delegates to PhysicalMapRectToOverlayLayout.
func PhysicalBoxAndMapRectToOverlayLayout(boxRect, mapRect ScreenRect, mon MonitorDescriptor, scale float64) OverlayMinimapLayout {
	return PhysicalBoxAndMapRectToOverlayLayoutForCorner(boxRect, mapRect, mon, scale, MinimapAnchorBottomRight)
}

// PhysicalBoxAndMapRectToOverlayLayoutForCorner is the corner-aware variant of PhysicalBoxAndMapRectToOverlayLayout.
func PhysicalBoxAndMapRectToOverlayLayoutForCorner(boxRect, mapRect ScreenRect, mon MonitorDescriptor, scale float64, corner string) OverlayMinimapLayout {
	anchor := NormalizeMinimapAnchor(corner, MinimapAnchorBottomRight)
	if boxRect == mapRect || boxRect.Right <= boxRect.Left || boxRect.Bottom <= boxRect.Top {
		return PhysicalMapRectToOverlayLayoutForCorner(mapRect, mon, scale, anchor)
	}
	s := NormalizeDPIScale(scale, mon.DPI)
	monL, monT, monR, monB := monitorPhysicalBounds(mon)

	boxL := clampIntRange(int(boxRect.Left), monL, monR-64)
	boxT := clampIntRange(int(boxRect.Top), monT, monB-64)
	boxR := clampIntRange(int(boxRect.Right), boxL+64, monR)
	boxB := clampIntRange(int(boxRect.Bottom), boxT+64, monB)
	boxPhysW := boxR - boxL
	boxPhysH := boxB - boxT

	logicalMonW := int(math.Round(float64(monR-monL) / s))
	logicalMonH := int(math.Round(float64(monB-monT) / s))
	if logicalMonW < 320 {
		logicalMonW = 320
	}
	if logicalMonH < 240 {
		logicalMonH = 240
	}
	maxLogicalSize := MaxMinimapSizeForViewport(logicalMonW, logicalMonH)

	logicalBoxW := float64(boxPhysW) / s
	logicalBoxH := float64(boxPhysH) / s
	logicalSize := clampIntRange(int(math.Round(math.Max(logicalBoxW, logicalBoxH))), MinMinimapSizeCSS, maxLogicalSize)

	maxOffX := logicalMonW - logicalSize
	if maxOffX < 0 {
		maxOffX = 0
	}
	maxOffY := logicalMonH - logicalSize
	if maxOffY < 0 {
		maxOffY = 0
	}
	offsetX := clampIntRange(int(math.Round(float64(monR-boxR)/s)), 0, maxOffX)
	var offsetY int
	if anchor == MinimapAnchorTopRight {
		offsetY = clampIntRange(int(math.Round(float64(boxT-monT)/s)), 0, maxOffY)
	} else {
		offsetY = clampIntRange(int(math.Round(float64(monB-boxB)/s)), 0, maxOffY)
	}

	mapPhysX := int(mapRect.Left)
	mapPhysY := int(mapRect.Top)
	mapPhysW := int(mapRect.Right - mapRect.Left)
	mapPhysH := int(mapRect.Bottom - mapRect.Top)
	if mapPhysW < 1 {
		mapPhysW = 1
	}
	if mapPhysH < 1 {
		mapPhysH = 1
	}

	aspect := float64(mapPhysH) / math.Max(1.0, float64(mapPhysW))
	baseW := float64(logicalSize)
	if aspect > 1.0 {
		baseW = float64(logicalSize) / aspect
	}
	logicalMapW := float64(mapPhysW) / s
	innerScale := logicalMapW / math.Max(1.0, baseW)
	if innerScale < MinMapInnerScale {
		innerScale = MinMapInnerScale
	} else if innerScale > MaxMapInnerScale {
		innerScale = MaxMapInnerScale
	}
	innerScale = math.Round(innerScale*10000) / 10000

	stageRight := float64(monR) - float64(offsetX)*s
	stageSizePhys := float64(logicalSize) * s
	stageCenterX := stageRight - stageSizePhys*0.5
	var stageCenterY float64
	if anchor == MinimapAnchorTopRight {
		stageTop := float64(monT) + float64(offsetY)*s
		stageCenterY = stageTop + stageSizePhys*0.5
	} else {
		stageBottom := float64(monB) - float64(offsetY)*s
		stageCenterY = stageBottom - stageSizePhys*0.5
	}

	mapCenterX := float64(mapPhysX) + float64(mapPhysW)*0.5
	mapCenterY := float64(mapPhysY) + float64(mapPhysH)*0.5
	innerOffX := math.Round(((mapCenterX-stageCenterX)/s)*10) / 10
	innerOffY := math.Round(((mapCenterY-stageCenterY)/s)*10) / 10
	if innerOffX < -MaxMapInnerOffset {
		innerOffX = -MaxMapInnerOffset
	} else if innerOffX > MaxMapInnerOffset {
		innerOffX = MaxMapInnerOffset
	}
	if innerOffY < -MaxMapInnerOffset {
		innerOffY = -MaxMapInnerOffset
	} else if innerOffY > MaxMapInnerOffset {
		innerOffY = MaxMapInnerOffset
	}

	return OverlayMinimapLayout{
		Anchor:          anchor,
		MinimapSize:     logicalSize,
		MinimapOffsetX:  offsetX,
		MinimapOffsetY:  offsetY,
		MapInnerScale:   innerScale,
		MapInnerOffsetX: innerOffX,
		MapInnerOffsetY: innerOffY,
		BoxRect: ScreenRect{
			Left:   int32(boxL),
			Top:    int32(boxT),
			Right:  int32(boxR),
			Bottom: int32(boxB),
		},
	}
}

// OverlayLayoutToPhysicalRect converts logical CSS minimap layout parameters back into
// a physical screen rectangle on the target monitor.
func OverlayLayoutToPhysicalRect(mon MonitorDescriptor, scale float64, minimapSize, offsetX, offsetY int) ScreenRect {
	s := NormalizeDPIScale(scale, mon.DPI)
	_, _, monR, monB := monitorPhysicalBounds(mon)
	right := int32(monR) - int32(math.Round(float64(offsetX)*s))
	bottom := int32(monB) - int32(math.Round(float64(offsetY)*s))
	sizePhys := int32(math.Round(float64(minimapSize) * s))
	return ScreenRect{
		Left:   right - sizePhys,
		Top:    bottom - sizePhys,
		Right:  right,
		Bottom: bottom,
	}
}
