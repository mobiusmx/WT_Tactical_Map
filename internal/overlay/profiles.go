package overlay

import (
	"fmt"
	"math"
	"sort"
	"strings"
)

// MonitorDescriptor describes an active physical display with its stable EDID/device fingerprint.
type MonitorDescriptor struct {
	ProfileKey  string     `json:"profile_key"`
	Label       string     `json:"label,omitempty"`
	DeviceName  string     `json:"device_name"`
	DeviceID    string     `json:"device_id,omitempty"`
	DPI         int        `json:"dpi,omitempty"`
	ScaleFactor float64    `json:"scale_factor,omitempty"`
	MonitorRect ScreenRect `json:"monitor_rect"`
	WorkRect    ScreenRect `json:"work_rect"`
	Width       int        `json:"width"`
	Height      int        `json:"height"`
	IsPrimary   bool       `json:"is_primary"`
}

// MonitorTargetState tracks the resolved host target monitor for migration deduplication.
type MonitorTargetState struct {
	MonitorHandle uintptr
	ProfileKey    string
	Bounds        OverlayBounds
	DPI           int
}

// MonitorLayoutProfile stores per-monitor overlay window bounds and relative internal HUD ratios.
type MonitorLayoutProfile struct {
	ProfileKey        string        `json:"profile_key"`
	DeviceName        string        `json:"device_name,omitempty"`
	Width             int           `json:"width"`
	Height            int           `json:"height"`
	Bounds            OverlayBounds `json:"bounds"`
	CompassOffsetY    int           `json:"compass_offset_y"`
	CompassOffsetYPct float64       `json:"compass_offset_y_pct,omitempty"`
	MinimapSize       int           `json:"minimap_size"`
	MinimapSizePct    float64       `json:"minimap_size_pct,omitempty"`
	MinimapOffsetX    int           `json:"minimap_offset_x"`
	MinimapOffsetXPct float64       `json:"minimap_offset_x_pct,omitempty"`
	MinimapOffsetY    int           `json:"minimap_offset_y"`
	MinimapOffsetYPct float64       `json:"minimap_offset_y_pct,omitempty"`
	FloatButtonPosSet bool          `json:"float_button_pos_set,omitempty"`
	FloatButtonX      int           `json:"float_button_x,omitempty"`
	FloatButtonY      int           `json:"float_button_y,omitempty"`
	MapInnerScale     float64       `json:"map_inner_scale,omitempty"`
	MapInnerOffsetX   float64       `json:"map_inner_offset_x,omitempty"`
	MapInnerOffsetY   float64       `json:"map_inner_offset_y,omitempty"`
}

// BuildMonitorProfileKey creates a stable per-monitor + per-resolution profile key
// from Windows DISPLAY_DEVICEW DeviceID (EDID/PNP ID) and physical resolution.
func BuildMonitorProfileKey(deviceID, deviceName string, width, height int) string {
	if width <= 0 {
		width = 1920
	}
	if height <= 0 {
		height = 1080
	}

	raw := strings.TrimSpace(deviceID)
	if raw != "" {
		// Strip trailing interface GUID like #{e6f07b5f-ee97-4a90-b076-33f57bf4eaa7}
		if idx := strings.Index(raw, "#{"); idx > 0 {
			raw = raw[:idx]
		}
		raw = strings.TrimPrefix(raw, `\\?\`)
		raw = strings.TrimPrefix(raw, `\\.\`)
	}
	if raw == "" {
		raw = strings.TrimSpace(deviceName)
		raw = strings.TrimPrefix(raw, `\\.\`)
	}
	if raw == "" {
		raw = "default_display"
	}

	var b strings.Builder
	b.Grow(len(raw))
	prevUnder := false
	for _, r := range strings.ToUpper(raw) {
		isAlnum := (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')
		if isAlnum {
			b.WriteRune(r)
			prevUnder = false
		} else if !prevUnder && b.Len() > 0 {
			b.WriteByte('_')
			prevUnder = true
		}
	}
	ident := strings.Trim(b.String(), "_")
	if ident == "" {
		ident = "DISPLAY"
	}
	if len(ident) > 64 {
		ident = ident[:64]
	}
	return fmt.Sprintf("%s@%dx%d", ident, width, height)
}

func monitorFullBounds(mon MonitorDescriptor) OverlayBounds {
	w := int(mon.MonitorRect.Right - mon.MonitorRect.Left)
	h := int(mon.MonitorRect.Bottom - mon.MonitorRect.Top)
	if w < 320 {
		w = mon.Width
	}
	if h < 240 {
		h = mon.Height
	}
	if w < 320 {
		w = 1920
	}
	if h < 240 {
		h = 1080
	}
	return OverlayBounds{
		X:      int(mon.MonitorRect.Left),
		Y:      int(mon.MonitorRect.Top),
		Width:  w,
		Height: h,
	}
}

func rectOverlapArea(a OverlayBounds, r ScreenRect) int64 {
	ax0, ay0 := int64(a.X), int64(a.Y)
	ax1, ay1 := ax0+int64(a.Width), ay0+int64(a.Height)
	bx0, by0 := int64(r.Left), int64(r.Top)
	bx1, by1 := int64(r.Right), int64(r.Bottom)
	ix0 := ax0
	if bx0 > ix0 {
		ix0 = bx0
	}
	iy0 := ay0
	if by0 > iy0 {
		iy0 = by0
	}
	ix1 := ax1
	if bx1 < ix1 {
		ix1 = bx1
	}
	iy1 := ay1
	if by1 < iy1 {
		iy1 = by1
	}
	if ix1 <= ix0 || iy1 <= iy0 {
		return 0
	}
	return (ix1 - ix0) * (iy1 - iy0)
}

func monitorScaleFactor(mon MonitorDescriptor) float64 {
	if mon.ScaleFactor >= 0.5 && mon.ScaleFactor <= 4.0 && !math.IsNaN(mon.ScaleFactor) && !math.IsInf(mon.ScaleFactor, 0) {
		return mon.ScaleFactor
	}
	if mon.DPI >= 48 && mon.DPI <= 384 {
		return float64(mon.DPI) / 96.0
	}
	return 1.0
}

// FormatMonitorLabels sorts monitors deterministically (primary first, then left-to-right, top-to-bottom)
// and assigns human-readable Chinese labels including resolution, DPI scale (if != 100%), and primary badge.
func FormatMonitorLabels(monitors []MonitorDescriptor) []MonitorDescriptor {
	if len(monitors) == 0 {
		return nil
	}
	out := make([]MonitorDescriptor, len(monitors))
	copy(out, monitors)
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].IsPrimary != out[j].IsPrimary {
			return out[i].IsPrimary
		}
		if out[i].MonitorRect.Left != out[j].MonitorRect.Left {
			return out[i].MonitorRect.Left < out[j].MonitorRect.Left
		}
		if out[i].MonitorRect.Top != out[j].MonitorRect.Top {
			return out[i].MonitorRect.Top < out[j].MonitorRect.Top
		}
		return out[i].DeviceName < out[j].DeviceName
	})
	for i := range out {
		w := out[i].Width
		h := out[i].Height
		if w <= 0 {
			w = int(out[i].MonitorRect.Right - out[i].MonitorRect.Left)
		}
		if h <= 0 {
			h = int(out[i].MonitorRect.Bottom - out[i].MonitorRect.Top)
		}
		scale := monitorScaleFactor(out[i])
		pct := int(math.Round(scale * 100))
		var meta strings.Builder
		fmt.Fprintf(&meta, "%d×%d", w, h)
		if (out[i].DPI > 0 && out[i].DPI != 96) || (out[i].ScaleFactor > 0 && pct != 100) {
			fmt.Fprintf(&meta, " · %d%%", pct)
		}
		if out[i].IsPrimary {
			meta.WriteString(" 主屏")
		}
		out[i].Label = fmt.Sprintf("显示器 %d (%s)", i+1, meta.String())
	}
	return out
}

func monitorKeyPrefix(profileKey string) string {
	if idx := strings.IndexByte(profileKey, '@'); idx > 0 {
		return profileKey[:idx]
	}
	return profileKey
}

// MatchMonitorByKey finds a monitor by exact ProfileKey, EDID/device prefix, or DeviceName.
func MatchMonitorByKey(monitors []MonitorDescriptor, key string) (MonitorDescriptor, bool) {
	k := strings.TrimSpace(key)
	if k == "" || len(monitors) == 0 {
		return MonitorDescriptor{}, false
	}
	for _, m := range monitors {
		if m.ProfileKey == k {
			return m, true
		}
	}
	wantPrefix := monitorKeyPrefix(k)
	if wantPrefix != "" {
		for _, m := range monitors {
			if monitorKeyPrefix(m.ProfileKey) == wantPrefix {
				return m, true
			}
		}
	}
	for _, m := range monitors {
		if m.DeviceName != "" && strings.EqualFold(m.DeviceName, k) {
			return m, true
		}
	}
	return MonitorDescriptor{}, false
}

// SelectTargetMonitorByPoint returns the monitor whose MonitorRect contains physical screen coordinates (x, y).
func SelectTargetMonitorByPoint(monitors []MonitorDescriptor, x, y int) (MonitorDescriptor, bool) {
	px, py := int32(x), int32(y)
	for _, m := range monitors {
		if m.MonitorRect.Contains(px, py) {
			return m, true
		}
	}
	return MonitorDescriptor{}, false
}

// ResolveTargetMonitor picks the target monitor according to mode ("auto_game" vs "manual"),
// falling back gracefully if the manually selected monitor or game window is absent.
func ResolveTargetMonitor(
	monitors []MonitorDescriptor,
	mode string,
	manualKey string,
	activeProfileKey string,
	savedBounds OverlayBounds,
	gameMon *MonitorDescriptor,
	gameHMon uintptr,
) (MonitorDescriptor, uintptr, bool) {
	if len(monitors) == 0 {
		return MonitorDescriptor{}, 0, false
	}
	if mode == "manual" && strings.TrimSpace(manualKey) != "" {
		if m, ok := MatchMonitorByKey(monitors, manualKey); ok {
			return m, 0, true
		}
		fb, ok := SelectTargetMonitor(monitors, savedBounds, nil)
		return fb, 0, ok
	}
	if gameMon != nil {
		if m, ok := MatchMonitorByKey(monitors, gameMon.ProfileKey); ok {
			return m, gameHMon, true
		}
		fb, ok := SelectTargetMonitor(monitors, savedBounds, &gameMon.MonitorRect)
		return fb, gameHMon, ok
	}
	if strings.TrimSpace(activeProfileKey) != "" {
		if m, ok := MatchMonitorByKey(monitors, activeProfileKey); ok {
			return m, 0, true
		}
	}
	fb, ok := SelectTargetMonitor(monitors, savedBounds, nil)
	return fb, 0, ok
}

// ShouldMigrateOverlay prevents redundant SetWindowPos flicker by returning true only when
// the target monitor identity, bounds, handle, or DPI actually changed.
func ShouldMigrateOverlay(prev MonitorTargetState, hasPrev bool, next MonitorTargetState) bool {
	if !hasPrev {
		return true
	}
	if prev.Bounds != next.Bounds {
		return true
	}
	if prev.ProfileKey != next.ProfileKey {
		return true
	}
	if next.MonitorHandle != 0 && prev.MonitorHandle != 0 && prev.MonitorHandle != next.MonitorHandle {
		return true
	}
	if next.DPI != 0 && prev.DPI != 0 && prev.DPI != next.DPI {
		return true
	}
	return false
}

// SelectTargetMonitor picks the best monitor matching hintRect (e.g. game window),
// then savedBounds, then primary monitor.
func SelectTargetMonitor(monitors []MonitorDescriptor, savedBounds OverlayBounds, hintRect *ScreenRect) (MonitorDescriptor, bool) {
	if len(monitors) == 0 {
		return MonitorDescriptor{}, false
	}
	if hintRect != nil {
		hw := int(hintRect.Right - hintRect.Left)
		hh := int(hintRect.Bottom - hintRect.Top)
		if hw >= 200 && hh >= 200 {
			hb := OverlayBounds{X: int(hintRect.Left), Y: int(hintRect.Top), Width: hw, Height: hh}
			bestIdx := -1
			var bestArea int64
			for i, m := range monitors {
				area := rectOverlapArea(hb, m.MonitorRect)
				if area > bestArea {
					bestArea = area
					bestIdx = i
				}
			}
			if bestIdx >= 0 && bestArea > 0 {
				return monitors[bestIdx], true
			}
		}
	}
	if savedBounds.Width >= 320 && savedBounds.Height >= 240 {
		bestIdx := -1
		var bestArea int64
		for i, m := range monitors {
			area := rectOverlapArea(savedBounds, m.MonitorRect)
			if area > bestArea {
				bestArea = area
				bestIdx = i
			}
		}
		if bestIdx >= 0 && bestArea > 0 {
			return monitors[bestIdx], true
		}
	}
	for _, m := range monitors {
		if m.IsPrimary {
			return m, true
		}
	}
	return monitors[0], true
}

// ClampBoundsToMonitor guarantees that overlay bounds stay completely within the target monitor
// (and resets to full monitor bounds if saved coordinates were mostly off-screen).
func ClampBoundsToMonitor(b OverlayBounds, mon MonitorDescriptor) OverlayBounds {
	full := monitorFullBounds(mon)
	if b.Width < 320 || b.Height < 240 {
		return full
	}
	overlap := rectOverlapArea(b, mon.MonitorRect)
	bArea := int64(b.Width) * int64(b.Height)
	if bArea <= 0 || overlap*4 < bArea {
		// Less than 25% visible on target monitor -> reset safely to target monitor
		return full
	}

	w := b.Width
	h := b.Height
	if w > full.Width {
		w = full.Width
	}
	if h > full.Height {
		h = full.Height
	}
	if w < 320 {
		w = 320
	}
	if h < 240 {
		h = 240
	}

	x := b.X
	y := b.Y
	minX := full.X
	maxX := full.X + full.Width - w
	minY := full.Y
	maxY := full.Y + full.Height - h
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
	return OverlayBounds{X: x, Y: y, Width: w, Height: h}
}

func clampIntRange(v, minV, maxV int) int {
	if maxV < minV {
		return minV
	}
	if v < minV {
		return minV
	}
	if v > maxV {
		return maxV
	}
	return v
}

// MaxMinimapSizeForViewport returns the maximum logical CSS side length for the target viewport
// (85% of logical monitor height, bounded by logical width - 16 and [160, 2400]).
func MaxMinimapSizeForViewport(logicalW, logicalH int) int {
	if logicalW < 320 {
		logicalW = 1920
	}
	if logicalH < 240 {
		logicalH = 1080
	}
	byH := int(math.Floor(float64(logicalH) * 0.85))
	byW := logicalW - 16
	m := minInt(byH, byW)
	if m > MaxMinimapSizeCSS {
		m = MaxMinimapSizeCSS
	}
	if m < MinMinimapSizeCSS {
		m = MinMinimapSizeCSS
	}
	return m
}

// ClampInnerLayoutToBoundsForScale ensures minimap and compass coordinates never fly out of the
// logical CSS viewport (physical bounds divided by DPI scale) and updates relative percentages.
func ClampInnerLayoutToBoundsForScale(p *MonitorLayoutProfile, b OverlayBounds, scale float64) {
	if p == nil {
		return
	}
	if scale < 0.5 || scale > 4.0 || math.IsNaN(scale) || math.IsInf(scale, 0) {
		scale = 1.0
	}
	rawW := b.Width
	rawH := b.Height
	if rawW < 320 {
		rawW = 1920
	}
	if rawH < 240 {
		rawH = 1080
	}
	bw := int(math.Round(float64(rawW) / scale))
	bh := int(math.Round(float64(rawH) / scale))
	if bw < 320 {
		bw = 320
	}
	if bh < 240 {
		bh = 240
	}

	if p.MinimapSize <= 0 && p.MinimapSizePct > 0 {
		p.MinimapSize = int(math.Round(p.MinimapSizePct * float64(minInt(bw, bh))))
	}
	maxMapSize := MaxMinimapSizeForViewport(bw, bh)
	if p.MinimapSize <= 0 {
		p.MinimapSize = clampIntRange(int(math.Round(float64(minInt(bw, bh))*0.28)), 220, minInt(420, maxMapSize))
	} else {
		p.MinimapSize = clampIntRange(p.MinimapSize, MinMinimapSizeCSS, maxMapSize)
	}

	maxOffX := bw - p.MinimapSize - 8
	if maxOffX < 8 {
		maxOffX = 8
	}
	maxOffY := bh - p.MinimapSize - 8
	if maxOffY < 8 {
		maxOffY = 8
	}
	p.MinimapOffsetX = clampIntRange(p.MinimapOffsetX, 4, maxOffX)
	p.MinimapOffsetY = clampIntRange(p.MinimapOffsetY, 4, maxOffY)

	maxCompY := minInt(300, bh-90)
	if maxCompY < 20 {
		maxCompY = 20
	}
	p.CompassOffsetY = clampIntRange(p.CompassOffsetY, 0, maxCompY)

	baseDim := float64(minInt(bw, bh))
	if baseDim > 0 {
		p.MinimapSizePct = math.Round((float64(p.MinimapSize)/baseDim)*10000) / 10000
	}
	p.MinimapOffsetXPct = math.Round((float64(p.MinimapOffsetX)/float64(bw))*10000) / 10000
	p.MinimapOffsetYPct = math.Round((float64(p.MinimapOffsetY)/float64(bh))*10000) / 10000
	p.CompassOffsetYPct = math.Round((float64(p.CompassOffsetY)/float64(bh))*10000) / 10000
}

// ClampInnerLayoutToBounds ensures minimap and compass coordinates never fly out of the overlay frame,
// and updates relative percentage ratios for future cross-resolution scaling.
func ClampInnerLayoutToBounds(p *MonitorLayoutProfile, b OverlayBounds) {
	ClampInnerLayoutToBoundsForScale(p, b, 1.0)
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// BuildDefaultMonitorProfile initializes a safe proportional layout profile for an unseen monitor.
func BuildDefaultMonitorProfile(mon MonitorDescriptor) MonitorLayoutProfile {
	full := monitorFullBounds(mon)
	scale := monitorScaleFactor(mon)
	logicalW := int(math.Round(float64(full.Width) / scale))
	logicalH := int(math.Round(float64(full.Height) / scale))
	if logicalW < 320 {
		logicalW = 320
	}
	if logicalH < 240 {
		logicalH = 240
	}
	baseDim := float64(minInt(logicalW, logicalH))
	mapSize := clampIntRange(int(math.Round(baseDim*0.28)), 220, 420)
	compY := clampIntRange(int(math.Round(float64(logicalH)*0.04)), 28, 60)

	prof := MonitorLayoutProfile{
		ProfileKey:     mon.ProfileKey,
		DeviceName:     mon.DeviceName,
		Width:          full.Width,
		Height:         full.Height,
		Bounds:         full,
		CompassOffsetY: compY,
		MinimapSize:    mapSize,
		MinimapOffsetX: 18,
		MinimapOffsetY: 18,
		MapInnerScale:  1.0,
	}
	ClampInnerLayoutToBoundsForScale(&prof, full, scale)
	return prof
}

// ProfileFromConfig extracts a MonitorLayoutProfile from the active OverlayConfig fields.
func ProfileFromConfig(cfg OverlayConfig, mon MonitorDescriptor) MonitorLayoutProfile {
	b := ClampBoundsToMonitor(cfg.Bounds, mon)
	prof := MonitorLayoutProfile{
		ProfileKey:        mon.ProfileKey,
		DeviceName:        mon.DeviceName,
		Width:             mon.Width,
		Height:            mon.Height,
		Bounds:            b,
		CompassOffsetY:    cfg.CompassOffsetY,
		MinimapSize:       cfg.MinimapSize,
		MinimapOffsetX:    cfg.MinimapOffsetX,
		MinimapOffsetY:    cfg.MinimapOffsetY,
		FloatButtonPosSet: cfg.FloatButtonPosSet,
		FloatButtonX:      cfg.FloatButtonX,
		FloatButtonY:      cfg.FloatButtonY,
		MapInnerScale:     cfg.MapInnerScale,
		MapInnerOffsetX:   cfg.MapInnerOffsetX,
		MapInnerOffsetY:   cfg.MapInnerOffsetY,
	}
	ClampInnerLayoutToBoundsForScale(&prof, b, monitorScaleFactor(mon))
	return prof
}

// ApplyMonitorProfile applies a MonitorLayoutProfile onto OverlayConfig and clamps to target monitor.
func ApplyMonitorProfile(cfg *OverlayConfig, prof MonitorLayoutProfile, mon MonitorDescriptor) {
	if cfg == nil {
		return
	}
	b := ClampBoundsToMonitor(prof.Bounds, mon)
	prof.Bounds = b
	prof.ProfileKey = mon.ProfileKey
	prof.DeviceName = mon.DeviceName
	prof.Width = mon.Width
	prof.Height = mon.Height
	ClampInnerLayoutToBoundsForScale(&prof, b, monitorScaleFactor(mon))

	cfg.ActiveMonitorProfile = mon.ProfileKey
	cfg.Bounds = b
	cfg.CompassOffsetY = prof.CompassOffsetY
	cfg.MinimapSize = prof.MinimapSize
	cfg.MinimapOffsetX = prof.MinimapOffsetX
	cfg.MinimapOffsetY = prof.MinimapOffsetY
	if prof.FloatButtonPosSet {
		cfg.FloatButtonPosSet = true
		cfg.FloatButtonX = prof.FloatButtonX
		cfg.FloatButtonY = prof.FloatButtonY
	}
	if prof.MapInnerScale >= 0.75 && prof.MapInnerScale <= 1.35 {
		cfg.MapInnerScale = prof.MapInnerScale
	} else {
		cfg.MapInnerScale = 1.0
	}
	cfg.MapInnerOffsetX = prof.MapInnerOffsetX
	cfg.MapInnerOffsetY = prof.MapInnerOffsetY
	if cfg.MonitorProfiles == nil {
		cfg.MonitorProfiles = make(map[string]MonitorLayoutProfile)
	}
	cfg.MonitorProfiles[mon.ProfileKey] = prof
}
