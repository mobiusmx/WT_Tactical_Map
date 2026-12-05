package overlay

import (
	"image"
	"math"
	"math/rand"
	"path/filepath"
	"testing"
)

func buildSyntheticTerrainMap(w, h int) *GrayImage {
	pix := make([]uint8, w*h)
	for y := 0; y < h; y++ {
		ny := float64(y) / float64(h)
		for x := 0; x < w; x++ {
			nx := float64(x) / float64(w)
			v := 115.0 +
				42.0*math.Sin(nx*13.0+ny*4.0) +
				30.0*math.Cos(ny*17.0-nx*6.0) +
				22.0*math.Sin((nx*nx+ny*ny)*21.0)
			// Asymmetric road & ridge landmarks
			if math.Abs(ny-(0.25+0.45*nx)) < 0.015 {
				v -= 48
			}
			if math.Abs(nx-0.62) < 0.012 && ny > 0.2 && ny < 0.8 {
				v += 52
			}
			if nx > 0.30 && nx < 0.44 && ny > 0.55 && ny < 0.68 {
				v -= 35
			}
			// Additional town blocks & river bend for realistic multi-scale Sobel edge features
			if math.Abs(ny-(0.68-0.25*math.Sin(nx*5.0))) < 0.014 {
				v -= 44
			}
			if nx > 0.48 && nx < 0.56 && ny > 0.32 && ny < 0.46 {
				v += 46
			}
			if nx > 0.22 && nx < 0.28 && ny > 0.28 && ny < 0.40 {
				v -= 40
			}
			if v < 10 {
				v = 10
			} else if v > 245 {
				v = 245
			}
			pix[y*w+x] = uint8(v)
		}
	}
	return &GrayImage{Width: w, Height: h, Pix: pix}
}

func TestAutoAlign_SyntheticCapturePrecisionAndSpeed(t *testing.T) {
	mapGray := buildSyntheticTerrainMap(1024, 1024)

	cases := []struct {
		name      string
		mon       MonitorDescriptor
		trueMapW  int
		marginR   int
		marginB   int
		clipRight int
	}{
		{
			name: "External_2560x1440_100pct",
			mon: MonitorDescriptor{
				ProfileKey:  "EXT_DELA@2560x1440",
				DPI:         96,
				ScaleFactor: 1.0,
				MonitorRect: ScreenRect{Left: 0, Top: 0, Right: 2560, Bottom: 1440},
				Width:       2560,
				Height:      1440,
			},
			trueMapW:  347,
			marginR:   24,
			marginB:   22,
			clipRight: 6,
		},
		{
			name: "Negative_Left_1920x1080_150pct_MixedDPI",
			mon: MonitorDescriptor{
				ProfileKey:  "LAPTOP_BOE@1920x1080",
				DPI:         144,
				ScaleFactor: 1.5,
				MonitorRect: ScreenRect{Left: -1920, Top: 0, Right: 0, Bottom: 1080},
				Width:       1920,
				Height:      1080,
			},
			trueMapW:  311,
			marginR:   18,
			marginB:   18,
			clipRight: 0,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cx, cy, cw, ch := ComputeCandidateCaptureRect(tc.mon)
			cand := &GrayImage{Width: cw, Height: ch, Pix: make([]uint8, cw*ch)}
			rng := rand.New(rand.NewSource(42))

			// Fill game scene background clutter outside minimap
			for y := 0; y < ch; y++ {
				for x := 0; x < cw; x++ {
					cand.Pix[y*cw+x] = uint8(55 + (x*7+y*13)%35)
				}
			}

			// Embed scaled map with brightness/contrast shift + slight right clipping
			scaledMap := resizeGrayBilinear(mapGray, tc.trueMapW, tc.trueMapW)
			embedX := cw - tc.marginR - tc.trueMapW + tc.clipRight
			embedY := ch - tc.marginB - tc.trueMapW
			for y := 0; y < tc.trueMapW; y++ {
				dy := embedY + y
				if dy < 0 || dy >= ch {
					continue
				}
				for x := 0; x < tc.trueMapW; x++ {
					dx := embedX + x
					if dx < 0 || dx >= cw {
						continue
					}
					v := float64(scaledMap.Pix[y*tc.trueMapW+x])*0.84 + 12.0
					if v > 250 {
						v = 250
					}
					cand.Pix[dy*cw+dx] = uint8(v)
				}
			}

			// Overlay simulated A/B/C & tank icon noise blocks inside minimap
			for i := 0; i < 12; i++ {
				ix := embedX + 30 + rng.Intn(tc.trueMapW-60)
				iy := embedY + 30 + rng.Intn(tc.trueMapW-60)
				for dy := -4; dy <= 4; dy++ {
					for dx := -4; dx <= 4; dx++ {
						px, py := ix+dx, iy+dy
						if px >= 0 && py >= 0 && px < cw && py < ch {
							cand.Pix[py*cw+px] = 240
						}
					}
				}
			}

			match, err := MatchMinimapInCandidate(cand, cx, cy, mapGray, tc.mon)
			if err != nil {
				t.Fatalf("MatchMinimapInCandidate failed: %v", err)
			}
			if match.ElapsedMs >= maxAutoAlignMatchMs() {
				t.Fatalf("expected match elapsed < %dms, got %dms", maxAutoAlignMatchMs(), match.ElapsedMs)
			}
			if match.Score < 0.45 {
				t.Fatalf("expected ZNCC score >= 0.45, got %.3f", match.Score)
			}

			wantPhysX := cx + embedX
			wantPhysY := cy + embedY
			gotPhysW := int(match.MapRect.Right - match.MapRect.Left)
			posErrX := math.Abs(float64(int(match.MapRect.Left) - wantPhysX))
			posErrY := math.Abs(float64(int(match.MapRect.Top) - wantPhysY))
			scaleErr := math.Abs(float64(gotPhysW-tc.trueMapW)) / float64(tc.trueMapW)

			t.Logf("%s: score=%.3f elapsed=%dms pos=(%d,%d) want=(%d,%d) width=%d wantW=%d scaleErr=%.3f%% logicalSize=%d off=(%d,%d) innerScale=%.4f",
				tc.name, match.Score, match.ElapsedMs,
				match.MapRect.Left, match.MapRect.Top, wantPhysX, wantPhysY,
				gotPhysW, tc.trueMapW, scaleErr*100,
				match.MinimapSize, match.MinimapOffsetX, match.MinimapOffsetY, match.MapInnerScale)

			if posErrX > 2.0 || posErrY > 2.0 {
				t.Fatalf("position error exceeded 2px: got (%d,%d), want (%d,%d)", match.MapRect.Left, match.MapRect.Top, wantPhysX, wantPhysY)
			}
			if scaleErr > 0.01 {
				t.Fatalf("scale error exceeded 1%%: got width=%d, want=%d (%.2f%%)", gotPhysW, tc.trueMapW, scaleErr*100)
			}
		})
	}
}

func TestAutoAlign_RejectsHangarOrLowConfidence(t *testing.T) {
	mapGray := buildSyntheticTerrainMap(512, 512)
	mon := MonitorDescriptor{
		ProfileKey:  "MAIN@1920x1080",
		DPI:         96,
		ScaleFactor: 1.0,
		MonitorRect: ScreenRect{Left: 0, Top: 0, Right: 1920, Bottom: 1080},
		Width:       1920,
		Height:      1080,
	}
	cx, cy, cw, ch := ComputeCandidateCaptureRect(mon)

	// 1. Solid uniform screen (loading/black)
	solid := &GrayImage{Width: cw, Height: ch, Pix: make([]uint8, cw*ch)}
	for i := range solid.Pix {
		solid.Pix[i] = 32
	}
	if _, err := MatchMinimapInCandidate(solid, cx, cy, mapGray, mon); err == nil {
		t.Fatalf("expected solid screen to be rejected by confidence gate")
	}

	// 2. Hangar / random noise clutter without map
	rng := rand.New(rand.NewSource(99))
	hangar := &GrayImage{Width: cw, Height: ch, Pix: make([]uint8, cw*ch)}
	for i := range hangar.Pix {
		hangar.Pix[i] = uint8(rng.Intn(255))
	}
	if _, err := MatchMinimapInCandidate(hangar, cx, cy, mapGray, mon); err == nil {
		t.Fatalf("expected hangar noise screen to be rejected by confidence gate")
	}
}

func TestAutoAlign_ProfilePersistenceAndTransparencyConfig(t *testing.T) {
	dir := t.TempDir()
	routesDir := filepath.Join(dir, "routes")
	mgr := NewManager(dir, routesDir)
	defer mgr.Close()

	autoFalse := false
	cfg, err := mgr.UpdateConfig(map[string]any{
		"overlay_map_bg_opacity":     0.0,
		"overlay_tactical_opacity":   0.95,
		"overlay_dedupe_native_icons": true,
		"auto_align_on_match_start":  autoFalse,
		"map_inner_scale":            1.065,
		"map_inner_offset_x":         -12.5,
		"map_inner_offset_y":         8.0,
	})
	if err != nil {
		t.Fatalf("UpdateConfig failed: %v", err)
	}
	if cfg.OverlayMapBgOpacity == nil || *cfg.OverlayMapBgOpacity != 0.0 {
		t.Fatalf("expected overlay_map_bg_opacity=0.0, got %+v", cfg.OverlayMapBgOpacity)
	}
	if cfg.OverlayTacticalOpacity == nil || *cfg.OverlayTacticalOpacity != 0.95 {
		t.Fatalf("expected overlay_tactical_opacity=0.95, got %+v", cfg.OverlayTacticalOpacity)
	}
	if !cfg.OverlayDedupeNativeIcons || cfg.AutoAlignOnMatchStart == nil || *cfg.AutoAlignOnMatchStart {
		t.Fatalf("unexpected dedupe/autoAlign flags: %+v", cfg)
	}
	if math.Abs(cfg.MapInnerScale-1.065) > 1e-4 || cfg.MapInnerOffsetX != -12.5 || cfg.MapInnerOffsetY != 8.0 {
		t.Fatalf("unexpected inner alignment: scale=%v off=(%v,%v)", cfg.MapInnerScale, cfg.MapInnerOffsetX, cfg.MapInnerOffsetY)
	}

	mgr2 := NewManager(dir, routesDir)
	defer mgr2.Close()
	snap2 := mgr2.Snapshot()
	if snap2.Config.OverlayMapBgOpacity == nil || *snap2.Config.OverlayMapBgOpacity != 0.0 ||
		!snap2.Config.OverlayDedupeNativeIcons ||
		math.Abs(snap2.Config.MapInnerScale-1.065) > 1e-4 {
		t.Fatalf("reloaded alignment config mismatch: %+v", snap2.Config)
	}
	prof, ok := snap2.Config.MonitorProfiles[snap2.Config.ActiveMonitorProfile]
	if !ok || math.Abs(prof.MapInnerScale-1.065) > 1e-4 || prof.MapInnerOffsetX != -12.5 {
		t.Fatalf("expected monitor profile to persist inner alignment, got ok=%v prof=%+v", ok, prof)
	}
}

// Keep unused import check clean if image is referenced
var _ = image.Rect

func TestAutoAlign_SobelHandlesTranslucentAndWhiteFOVCone4K(t *testing.T) {
	mapGray := buildSyntheticTerrainMap(1024, 1024)

	cases := []struct {
		name     string
		mon      MonitorDescriptor
		trueMapW int // physical width on screen
		marginR  int
		marginB  int
	}{
		{
			name: "4K_150pct_Large_860px",
			mon: MonitorDescriptor{
				ProfileKey:  "TCL_4K@3840x2160",
				DPI:         144,
				ScaleFactor: 1.5,
				MonitorRect: ScreenRect{Left: 0, Top: 0, Right: 3840, Bottom: 2160},
				Width:       3840,
				Height:      2160,
			},
			trueMapW: 860, // logical ~573px
			marginR:  20,
			marginB:  20,
		},
		{
			name: "4K_150pct_ExtraLarge_1140px_AboveOld720Limit",
			mon: MonitorDescriptor{
				ProfileKey:  "TCL_4K@3840x2160",
				DPI:         144,
				ScaleFactor: 1.5,
				MonitorRect: ScreenRect{Left: 0, Top: 0, Right: 3840, Bottom: 2160},
				Width:       3840,
				Height:      2160,
			},
			trueMapW: 1140, // logical 760px (> old 720 limit!)
			marginR:  16,
			marginB:  16,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cx, cy, cw, ch := ComputeCandidateCaptureRect(tc.mon)
			cand := &GrayImage{Width: cw, Height: ch, Pix: make([]uint8, cw*ch)}
			rng := rand.New(rand.NewSource(77))

			// Rich 3D game-world background texture (grass, shadows, terrain) bleeding through translucent minimap
			for y := 0; y < ch; y++ {
				for x := 0; x < cw; x++ {
					bg := 80.0 + 42.0*math.Sin(float64(x)*0.018)*math.Cos(float64(y)*0.022) + 18.0*math.Sin(float64(x+y)*0.04)
					if bg < 10 {
						bg = 10
					} else if bg > 210 {
						bg = 210
					}
					cand.Pix[y*cw+x] = uint8(bg)
				}
			}

			scaledMap := resizeGrayBilinear(mapGray, tc.trueMapW, tc.trueMapW)
			embedX := cw - tc.marginR - tc.trueMapW
			embedY := ch - tc.marginB - tc.trueMapW

			// Blend 60% map + 40% underlying game scene (translucent minimap)
			for y := 0; y < tc.trueMapW; y++ {
				dy := embedY + y
				for x := 0; x < tc.trueMapW; x++ {
					dx := embedX + x
					bg := float64(cand.Pix[dy*cw+dx])
					mp := float64(scaledMap.Pix[y*tc.trueMapW+x])
					blended := 0.60*mp + 0.40*bg
					// Overlay grid lines every 1/7th width
					if x%(tc.trueMapW/7) == 0 || y%(tc.trueMapW/7) == 0 {
						blended = blended*0.75 + 45.0
					}
					cand.Pix[dy*cw+dx] = uint8(blended)
				}
			}

			// Overlay large bright-white camera FOV cone covering center & upper-right (~30% area)
			coneApexX := float64(embedX) + float64(tc.trueMapW)*0.48
			coneApexY := float64(embedY) + float64(tc.trueMapW)*0.56
			coneRadius := float64(tc.trueMapW) * 0.48
			for y := embedY; y < embedY+tc.trueMapW; y++ {
				for x := embedX; x < embedX+tc.trueMapW; x++ {
					dx := float64(x) - coneApexX
					dy := float64(y) - coneApexY
					dist := math.Hypot(dx, dy)
					if dist <= coneRadius {
						ang := math.Atan2(dy, dx)
						// ~70 degree bright white FOV wedge pointing up-right
						if ang > -1.35 && ang < -0.15 {
							cand.Pix[y*cw+x] = uint8(244 + rng.Intn(11))
						}
					}
				}
			}

			// Overlay simulated red/blue tank & cap icons
			for i := 0; i < 16; i++ {
				ix := embedX + 40 + rng.Intn(tc.trueMapW-80)
				iy := embedY + 40 + rng.Intn(tc.trueMapW-80)
				for dy := -6; dy <= 6; dy++ {
					for dx := -6; dx <= 6; dx++ {
						cand.Pix[(iy+dy)*cw+(ix+dx)] = 250
					}
				}
			}

			match, err := MatchMinimapInCandidate(cand, cx, cy, mapGray, tc.mon)
			if err != nil {
				t.Fatalf("MatchMinimapInCandidate failed under white FOV cone + 40%% translucency: %v", err)
			}
			wantPhysX := cx + embedX
			wantPhysY := cy + embedY
			gotPhysW := int(match.MapRect.Right - match.MapRect.Left)
			posErrX := math.Abs(float64(int(match.MapRect.Left) - wantPhysX))
			posErrY := math.Abs(float64(int(match.MapRect.Top) - wantPhysY))
			scaleErr := math.Abs(float64(gotPhysW-tc.trueMapW)) / float64(tc.trueMapW)

			t.Logf("%s: score=%.3f elapsed=%dms pos=(%d,%d) want=(%d,%d) width=%d wantW=%d scaleErr=%.3f%% logicalSize=%d",
				tc.name, match.Score, match.ElapsedMs,
				match.MapRect.Left, match.MapRect.Top, wantPhysX, wantPhysY,
				gotPhysW, tc.trueMapW, scaleErr*100, match.MinimapSize)

			if match.ElapsedMs >= maxAutoAlignMatchMs() {
				t.Fatalf("expected match elapsed < %dms on 4K, got %dms", maxAutoAlignMatchMs(), match.ElapsedMs)
			}
			if posErrX > 2.0 || posErrY > 2.0 {
				t.Fatalf("position error exceeded 2px: got (%d,%d), want (%d,%d)", match.MapRect.Left, match.MapRect.Top, wantPhysX, wantPhysY)
			}
			if scaleErr > 0.01 {
				t.Fatalf("scale error exceeded 1%%: got width=%d, want=%d (%.2f%%)", gotPhysW, tc.trueMapW, scaleErr*100)
			}
			if tc.trueMapW == 1140 && match.MinimapSize <= 720 {
				t.Fatalf("expected 4K 1140px/1.5=760 logical minimap not to be truncated to <=720, got %d", match.MinimapSize)
			}
		})
	}
}

func TestMinimapSizeClamp_4KLargeScaleNotTruncated(t *testing.T) {
	mon4K := MonitorDescriptor{
		ProfileKey:  "DISPLAY_TCL2006@3840x2160",
		DeviceName:  `\\.\DISPLAY2`,
		DPI:         144,
		ScaleFactor: 1.5,
		MonitorRect: ScreenRect{Left: 0, Top: 0, Right: 3840, Bottom: 2160},
		Width:       3840,
		Height:      2160,
		IsPrimary:   true,
	}
	// Logical viewport is 2560x1440 => 85% of 1440 = 1224
	if got := MaxMinimapSizeForViewport(2560, 1440); got != 1224 {
		t.Fatalf("expected MaxMinimapSizeForViewport(2560, 1440)=1224, got %d", got)
	}

	cfg := DefaultOverlayConfig()
	cfg.Bounds = OverlayBounds{X: 0, Y: 0, Width: 3840, Height: 2160}
	cfg.MinimapSize = 750
	cfg = ValidateAndClamp(cfg)
	if cfg.MinimapSize != 750 {
		t.Fatalf("expected ValidateAndClamp to preserve 750px, got %d", cfg.MinimapSize)
	}
	prof := ProfileFromConfig(cfg, mon4K)
	ApplyMonitorProfile(&cfg, prof, mon4K)
	if cfg.MinimapSize != 750 {
		t.Fatalf("expected ApplyMonitorProfile on 4K@150%% to preserve 750px, got %d", cfg.MinimapSize)
	}

	// Exceeding 85% (1224px) clamps safely to 1224px
	cfg.MinimapSize = 1600
	prof2 := ProfileFromConfig(cfg, mon4K)
	ApplyMonitorProfile(&cfg, prof2, mon4K)
	if cfg.MinimapSize != 1224 {
		t.Fatalf("expected ApplyMonitorProfile to clamp 1600px to 85%% height (1224px), got %d", cfg.MinimapSize)
	}
}
