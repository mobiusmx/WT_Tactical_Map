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

func buildLowTextureDesertMap(w, h int) *GrayImage {
	pix := make([]uint8, w*h)
	for y := 0; y < h; y++ {
		ny := float64(y) / float64(h)
		for x := 0; x < w; x++ {
			nx := float64(x) / float64(w)
			// Broad smooth sand dunes + subtle dry wadi + faint desert track
			v := 168.0 + 26.0*math.Sin(nx*4.2+ny*1.9) + 18.0*math.Cos(ny*5.1-nx*2.7)
			if math.Abs(ny-(0.32+0.38*nx)) < 0.008 {
				v -= 18.0
			}
			if nx > 0.56 && nx < 0.72 && ny > 0.54 && ny < 0.66 {
				v -= 20.0
			}
			if v < 30 {
				v = 30
			} else if v > 230 {
				v = 230
			}
			pix[y*w+x] = uint8(v)
		}
	}
	return &GrayImage{Width: w, Height: h, Pix: pix}
}

func buildBrightSnowMap(w, h int) *GrayImage {
	pix := make([]uint8, w*h)
	for y := 0; y < h; y++ {
		ny := float64(y) / float64(h)
		for x := 0; x < w; x++ {
			nx := float64(x) / float64(w)
			// High-brightness snowfield (212..242) with subtle frozen lake & snow road
			v := 224.0 + 12.0*math.Sin(nx*5.5+ny*3.2) + 8.0*math.Cos(ny*6.4-nx*4.1)
			if math.Hypot(nx-0.38, ny-0.58) < 0.14 {
				v -= 28.0
			}
			if math.Abs(ny-(0.72-0.42*nx)) < 0.010 {
				v -= 22.0
			}
			if v < 140 {
				v = 140
			} else if v > 243 {
				v = 243
			}
			pix[y*w+x] = uint8(v)
		}
	}
	return &GrayImage{Width: w, Height: h, Pix: pix}
}

func TestAutoAlign_LowTextureDesertAndSnowTranslucent4K(t *testing.T) {
	mon4K := MonitorDescriptor{
		ProfileKey:  "TCL_4K@3840x2160",
		DPI:         144,
		ScaleFactor: 1.5,
		MonitorRect: ScreenRect{Left: 0, Top: 0, Right: 3840, Bottom: 2160},
		Width:       3840,
		Height:      2160,
		IsPrimary:   true,
	}

	cases := []struct {
		name     string
		mapGray  *GrayImage
		trueMapW int
		marginR  int
		marginB  int
	}{
		{
			name:     "LowTexture_Desert_4K150_819px",
			mapGray:  buildLowTextureDesertMap(1024, 1024),
			trueMapW: 819,
			marginR:  18,
			marginB:  18,
		},
		{
			name:     "Bright_Snow_4K150_660px",
			mapGray:  buildBrightSnowMap(1024, 1024),
			trueMapW: 660,
			marginR:  24,
			marginB:  24,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cx, cy, cw, ch := ComputeCandidateCaptureRect(mon4K)
			cand := &GrayImage{Width: cw, Height: ch, Pix: make([]uint8, cw*ch)}
			rng := rand.New(rand.NewSource(108))

			// Strong 3D foliage/building clutter background
			for y := 0; y < ch; y++ {
				for x := 0; x < cw; x++ {
					bg := 75.0 + 48.0*math.Sin(float64(x)*0.035)*math.Cos(float64(y)*0.041) + 25.0*math.Sin(float64(x*2-y)*0.06)
					if bg < 10 {
						bg = 10
					} else if bg > 205 {
						bg = 205
					}
					cand.Pix[y*cw+x] = uint8(bg)
				}
			}

			scaledMap := resizeGrayBilinear(tc.mapGray, tc.trueMapW, tc.trueMapW)
			embedX := cw - tc.marginR - tc.trueMapW
			embedY := ch - tc.marginB - tc.trueMapW

			// 60% translucent map + 40% underlying 3D scene + 7x7 grid + outer border
			for y := 0; y < tc.trueMapW; y++ {
				dy := embedY + y
				for x := 0; x < tc.trueMapW; x++ {
					dx := embedX + x
					bg := float64(cand.Pix[dy*cw+dx])
					mp := float64(scaledMap.Pix[y*tc.trueMapW+x])
					blended := 0.60*mp + 0.40*bg
					if x <= 1 || y <= 1 || x >= tc.trueMapW-2 || y >= tc.trueMapW-2 {
						blended = 215
					} else if x%(tc.trueMapW/7) == 0 || y%(tc.trueMapW/7) == 0 {
						blended = blended*0.78 + 38.0
					}
					cand.Pix[dy*cw+dx] = uint8(blended)
				}
			}

			// Pure-white camera FOV cone
			apexX := float64(embedX) + float64(tc.trueMapW)*0.45
			apexY := float64(embedY) + float64(tc.trueMapW)*0.55
			radius := float64(tc.trueMapW) * 0.44
			for y := embedY; y < embedY+tc.trueMapW; y++ {
				for x := embedX; x < embedX+tc.trueMapW; x++ {
					dx := float64(x) - apexX
					dy := float64(y) - apexY
					if math.Hypot(dx, dy) <= radius {
						ang := math.Atan2(dy, dx)
						if ang > -1.2 && ang < -0.2 {
							cand.Pix[y*cw+x] = uint8(248 + rng.Intn(7))
						}
					}
				}
			}

			match, err := MatchMinimapInCandidate(cand, cx, cy, tc.mapGray, mon4K)
			if err != nil {
				t.Fatalf("MatchMinimapInCandidate failed for %s: %v (diag=%+v)", tc.name, err, match)
			}
			if match.ElapsedMs >= maxAutoAlignMatchMs() {
				t.Fatalf("expected match elapsed < %dms, got %dms", maxAutoAlignMatchMs(), match.ElapsedMs)
			}

			wantPhysX := cx + embedX
			wantPhysY := cy + embedY
			gotPhysW := int(match.MapRect.Right - match.MapRect.Left)
			posErrX := math.Abs(float64(int(match.MapRect.Left) - wantPhysX))
			posErrY := math.Abs(float64(int(match.MapRect.Top) - wantPhysY))
			scaleErr := math.Abs(float64(gotPhysW-tc.trueMapW)) / float64(tc.trueMapW)

			t.Logf("%s: score=%.3f(thr=%.3f edge=%.3f luma=%.3f frame=%.3f) elapsed=%dms pos=(%d,%d) want=(%d,%d) width=%d wantW=%d logicalSize=%d inner=(%.2f,%.1f,%.1f)",
				tc.name, match.Score, match.Threshold, match.EdgeScore, match.LumaScore, match.FrameScore,
				match.ElapsedMs, match.MapRect.Left, match.MapRect.Top, wantPhysX, wantPhysY,
				gotPhysW, tc.trueMapW, match.MinimapSize, match.MapInnerScale, match.MapInnerOffsetX, match.MapInnerOffsetY)

			if posErrX > 4.0 || posErrY > 4.0 {
				t.Fatalf("position error exceeded 4px: got (%d,%d), want (%d,%d)", match.MapRect.Left, match.MapRect.Top, wantPhysX, wantPhysY)
			}
			if scaleErr > 0.015 {
				t.Fatalf("scale error exceeded 1.5%%: got width=%d, want=%d", gotPhysW, tc.trueMapW)
			}
			if match.MapInnerScale != 1.0 || match.MapInnerOffsetX != 0 || match.MapInnerOffsetY != 0 {
				t.Fatalf("expected zero top-left phantom inner offset, got scale=%v off=(%v,%v)",
					match.MapInnerScale, match.MapInnerOffsetX, match.MapInnerOffsetY)
			}
			wantLog := int(math.Round(float64(tc.trueMapW) / 1.5))
			if math.Abs(float64(match.MinimapSize-wantLog)) > 5 {
				t.Fatalf("expected logical MinimapSize ~%d, got %d", wantLog, match.MinimapSize)
			}
		})
	}
}

func TestAutoAlign_DiagnosticErrorAndZoomedMinimapHint(t *testing.T) {
	mon4K := MonitorDescriptor{
		ProfileKey:  "TCL_4K@3840x2160",
		DPI:         144,
		ScaleFactor: 1.5,
		MonitorRect: ScreenRect{Left: 0, Top: 0, Right: 3840, Bottom: 2160},
		Width:       3840,
		Height:      2160,
		IsPrimary:   true,
	}
	mapGray := buildSyntheticTerrainMap(1024, 1024)
	cx, cy, cw, ch := ComputeCandidateCaptureRect(mon4K)

	// Draw a clear square minimap box at bottom-right containing an uncorrelated zoomed/mismatched pattern
	cand := &GrayImage{Width: cw, Height: ch, Pix: make([]uint8, cw*ch)}
	for i := range cand.Pix {
		cand.Pix[i] = 48
	}
	boxW := 660
	bx := cw - 20 - boxW
	by := ch - 20 - boxW
	for y := 0; y < boxW; y++ {
		for x := 0; x < boxW; x++ {
			v := uint8(95 + ((x/18)+(y/18))%2*35)
			if x <= 2 || y <= 2 || x >= boxW-3 || y >= boxW-3 {
				v = 235
			}
			cand.Pix[(by+y)*cw+(bx+x)] = v
		}
	}

	diag, err := MatchMinimapInCandidate(cand, cx, cy, mapGray, mon4K)
	if err == nil {
		t.Fatalf("expected uncorrelated zoomed/mismatched box to be rejected, got match=%+v", diag)
	}
	if diag == nil || diag.MonitorWidth != 3840 || diag.MonitorHeight != 2160 || diag.MonitorDPI != 144 || diag.MonitorScale != 1.5 {
		t.Fatalf("expected diagnostic monitor metadata on failure, got %+v", diag)
	}
	if diag.Threshold <= 0 {
		t.Fatalf("expected positive diagnostic threshold, got %+v", diag)
	}
}

func buildAlaskaLikeCroppedTerrainMap(w, h int) *GrayImage {
	pix := make([]uint8, w*h)
	for y := 0; y < h; y++ {
		ny := float64(y) / float64(h)
		for x := 0; x < w; x++ {
			nx := float64(x) / float64(w)
			var v float64
			if nx >= 0.72 {
				// Right-side wide river channel & isolated island (cropped out on native minimap)
				v = 72.0 + 8.0*math.Sin(ny*10.0)
				if math.Hypot(nx-0.86, ny-0.48) < 0.08 {
					v = 135.0
				}
			} else {
				// Left-side town blocks, ridges & road network
				v = 120.0 +
					38.0*math.Sin(nx*18.0+ny*7.0) +
					28.0*math.Cos(ny*22.0-nx*9.0) +
					18.0*math.Sin((nx*nx+ny*ny)*25.0)
				if math.Abs(ny-(0.22+0.50*nx)) < 0.014 {
					v -= 50.0
				}
				if math.Abs(nx-0.36) < 0.012 && ny > 0.16 && ny < 0.84 {
					v += 54.0
				}
				if nx > 0.14 && nx < 0.30 && ny > 0.30 && ny < 0.44 {
					v -= 42.0
				}
				if nx > 0.44 && nx < 0.62 && ny > 0.50 && ny < 0.66 {
					v += 46.0
				}
				if math.Abs(ny-(0.72-0.30*math.Sin(nx*7.0))) < 0.013 {
					v -= 45.0
				}
			}
			if v < 12 {
				v = 12
			} else if v > 242 {
				v = 242
			}
			pix[y*w+x] = uint8(v)
		}
	}
	return &GrayImage{Width: w, Height: h, Pix: pix}
}

func TestAutoAlign_4K150CroppedMinimapSubwindowMatch(t *testing.T) {
	mon4K := MonitorDescriptor{
		ProfileKey:  "TCL_4K@3840x2160",
		DPI:         144,
		ScaleFactor: 1.5,
		MonitorRect: ScreenRect{Left: 0, Top: 0, Right: 3840, Bottom: 2160},
		Width:       3840,
		Height:      2160,
		IsPrimary:   true,
	}
	mapGray := buildAlaskaLikeCroppedTerrainMap(1024, 1024)
	cx, cy, cw, ch := ComputeCandidateCaptureRect(mon4K)
	cand := &GrayImage{Width: cw, Height: ch, Pix: make([]uint8, cw*ch)}
	rng := rand.New(rand.NewSource(2026))

	// Rich 3D scene background clutter outside & bleeding through translucent minimap
	for y := 0; y < ch; y++ {
		for x := 0; x < cw; x++ {
			bg := 78.0 + 44.0*math.Sin(float64(x)*0.024)*math.Cos(float64(y)*0.029) + 18.0*math.Sin(float64(x+y)*0.05)
			if bg < 12 {
				bg = 12
			} else if bg > 205 {
				bg = 205
			}
			cand.Pix[y*cw+x] = uint8(bg)
		}
	}

	// Native minimap is 820x820 at bottom-right (margin 20px), showing only left ~68% of map.img
	const boxW = 820
	const cropFrac = 0.68
	const u0 = 0.02
	const v0 = 0.14
	srcX := int(math.Round(u0 * float64(mapGray.Width)))
	srcY := int(math.Round(v0 * float64(mapGray.Height)))
	srcW := int(math.Round(cropFrac * float64(mapGray.Width)))
	srcH := int(math.Round(cropFrac * float64(mapGray.Height)))
	croppedMap := cropGray(mapGray, srcX, srcY, srcW, srcH)
	scaledCrop := resizeGrayBilinear(croppedMap, boxW, boxW)

	bx := cw - 20 - boxW
	by := ch - 20 - boxW
	for y := 0; y < boxW; y++ {
		dy := by + y
		for x := 0; x < boxW; x++ {
			dx := bx + x
			bg := float64(cand.Pix[dy*cw+dx])
			mp := float64(scaledCrop.Pix[y*boxW+x])
			blended := 0.62*mp + 0.38*bg
			if x <= 1 || y <= 1 || x >= boxW-2 || y >= boxW-2 {
				blended = 225
			} else if x%(boxW/7) == 0 || y%(boxW/7) == 0 {
				blended = blended*0.76 + 40.0
			}
			cand.Pix[dy*cw+dx] = uint8(blended)
		}
	}

	// Overlay bright-white camera FOV cone inside the cropped minimap
	apexX := float64(bx) + float64(boxW)*0.48
	apexY := float64(by) + float64(boxW)*0.58
	radius := float64(boxW) * 0.42
	for y := by; y < by+boxW; y++ {
		for x := bx; x < bx+boxW; x++ {
			dx := float64(x) - apexX
			dy := float64(y) - apexY
			if math.Hypot(dx, dy) <= radius {
				ang := math.Atan2(dy, dx)
				if ang > -1.3 && ang < -0.25 {
					cand.Pix[y*cw+x] = uint8(246 + rng.Intn(9))
				}
			}
		}
	}

	match, err := MatchMinimapInCandidate(cand, cx, cy, mapGray, mon4K)
	if err != nil {
		t.Fatalf("MatchMinimapInCandidate failed on 4K cropped minimap: %v (diag=%+v)", err, match)
	}
	gotBoxW := int(match.BoxRect.Right - match.BoxRect.Left)
	gotBoxH := int(match.BoxRect.Bottom - match.BoxRect.Top)
	wantBoxLeft := cx + bx
	wantBoxTop := cy + by

	t.Logf("4K_150pct_Cropped_820px_68pct: score=%.3f(edge=%.3f luma=%.3f frame=%.3f) box=(%d,%d %dx%d) wantBox=(%d,%d %dx%d) cropFrac=%.4f cropRect=%+v innerScale=%.4f innerOff=(%.1f,%.1f) logicalSize=%d elapsed=%dms",
		match.Score, match.EdgeScore, match.LumaScore, match.FrameScore,
		match.BoxRect.Left, match.BoxRect.Top, gotBoxW, gotBoxH,
		wantBoxLeft, wantBoxTop, boxW, boxW,
		match.CropFraction, match.CropRect, match.MapInnerScale, match.MapInnerOffsetX, match.MapInnerOffsetY,
		match.MinimapSize, match.ElapsedMs)

	if math.Abs(float64(gotBoxW-boxW)) > 12 || math.Abs(float64(gotBoxH-boxW)) > 12 {
		t.Fatalf("expected outer box locked near %dx%d (not shrunk to 399x399), got %dx%d", boxW, boxW, gotBoxW, gotBoxH)
	}
	if math.Abs(float64(int(match.BoxRect.Left)-wantBoxLeft)) > 8 || math.Abs(float64(int(match.BoxRect.Top)-wantBoxTop)) > 8 {
		t.Fatalf("outer box position error exceeded 8px: got (%d,%d), want (%d,%d)", match.BoxRect.Left, match.BoxRect.Top, wantBoxLeft, wantBoxTop)
	}
	if !match.CropDetected {
		t.Fatalf("expected CropDetected=true for cropped minimap")
	}
	if math.Abs(match.CropFraction-cropFrac) > 0.03 {
		t.Fatalf("expected CropFraction ~%.2f, got %.4f", cropFrac, match.CropFraction)
	}
	wantInnerScale := 1.0 / cropFrac
	if math.Abs(match.MapInnerScale-wantInnerScale) > 0.08 {
		t.Fatalf("expected MapInnerScale ~%.4f, got %.4f", wantInnerScale, match.MapInnerScale)
	}

	// Verify frontend coordinate projection (map_canvas.js formula) onto physical screen pixels
	scale := 1.5
	stageW := float64(match.MinimapSize)
	stagePhysRight := 3840.0 - float64(match.MinimapOffsetX)*scale
	stagePhysBottom := 2160.0 - float64(match.MinimapOffsetY)*scale
	stagePhysLeft := stagePhysRight - stageW*scale
	stagePhysTop := stagePhysBottom - stageW*scale
	drawW := stageW * match.MapInnerScale
	drawH := stageW * match.MapInnerScale
	rectX := stageW/2.0 - drawW/2.0 + match.MapInnerOffsetX
	rectY := stageW/2.0 - drawH/2.0 + match.MapInnerOffsetY

	testPts := [][2]float64{
		{0.15, 0.28},
		{0.36, 0.48},
		{0.58, 0.66},
	}
	for _, pt := range testPts {
		nx, ny := pt[0], pt[1]
		gotPhysX := stagePhysLeft + (rectX+nx*drawW)*scale
		gotPhysY := stagePhysTop + (rectY+ny*drawH)*scale
		wantPhysX := float64(wantBoxLeft) + ((nx-u0)/cropFrac)*float64(boxW)
		wantPhysY := float64(wantBoxTop) + ((ny-v0)/cropFrac)*float64(boxW)
		errPx := math.Hypot(gotPhysX-wantPhysX, gotPhysY-wantPhysY)
		if errPx > 8.0 {
			t.Fatalf("tactical coord (%.2f,%.2f) physical screen error %.2fpx > 8px: got (%.1f,%.1f), want (%.1f,%.1f)",
				nx, ny, errPx, gotPhysX, gotPhysY, wantPhysX, wantPhysY)
		}
	}
}

func buildDenseGroundTownMap(w, h int) *GrayImage {
	pix := make([]uint8, w*h)
	for y := 0; y < h; y++ {
		ny := float64(y) / float64(h)
		for x := 0; x < w; x++ {
			nx := float64(x) / float64(w)
			v := 112.0 +
				34.0*math.Sin(nx*26.0+ny*11.0) +
				28.0*math.Cos(ny*31.0-nx*14.0) +
				18.0*math.Sin((nx*nx+ny*ny)*35.0)
			// Diagonal arterial roads and curved river
			if math.Abs(ny-(0.18+0.64*nx)) < 0.008 {
				v -= 55.0
			}
			if math.Abs(ny-(0.82-0.55*nx)) < 0.007 {
				v += 52.0
			}
			if math.Abs(ny-(0.52+0.12*math.Sin(nx*9.0))) < 0.011 {
				v -= 48.0
			}
			// Asymmetric town blocks inside the 35% inner sub-window
			if nx > 0.28 && nx < 0.37 && ny > 0.36 && ny < 0.44 {
				v += 48.0
			}
			if nx > 0.42 && nx < 0.52 && ny > 0.47 && ny < 0.56 {
				v -= 44.0
			}
			if nx > 0.34 && nx < 0.40 && ny > 0.56 && ny < 0.62 {
				v += 42.0
			}
			if v < 12 {
				v = 12
			} else if v > 240 {
				v = 240
			}
			pix[y*w+x] = uint8(v)
		}
	}
	return &GrayImage{Width: w, Height: h, Pix: pix}
}

func TestAutoAlign_4K150SmallScale35PctCropWithYellowFOVAndGrid(t *testing.T) {
	mon4K := MonitorDescriptor{
		ProfileKey:  "TCL_4K@3840x2160",
		DPI:         144,
		ScaleFactor: 1.5,
		MonitorRect: ScreenRect{Left: 0, Top: 0, Right: 3840, Bottom: 2160},
		Width:       3840,
		Height:      2160,
		IsPrimary:   true,
	}
	mapGray := buildDenseGroundTownMap(1024, 1024)
	cx, cy, cw, ch := ComputeCandidateCaptureRect(mon4K)
	cand := &GrayImage{Width: cw, Height: ch, Pix: make([]uint8, cw*ch)}
	rng := rand.New(rand.NewSource(4026))

	// Translucent 3D foliage/building clutter background
	for y := 0; y < ch; y++ {
		for x := 0; x < cw; x++ {
			bg := 76.0 + 40.0*math.Sin(float64(x)*0.022)*math.Cos(float64(y)*0.027) + 16.0*math.Sin(float64(x+y)*0.045)
			if bg < 12 {
				bg = 12
			} else if bg > 200 {
				bg = 200
			}
			cand.Pix[y*cw+x] = uint8(bg)
		}
	}

	// 866x866 native minimap showing 35% (200m x 7 = 1400m out of 4000m) sub-viewport -> innerScale ~ 2.857
	const boxW = 866
	const cropFrac = 0.35
	const u0 = 0.24
	const v0 = 0.31
	srcX := int(math.Round(u0 * float64(mapGray.Width)))
	srcY := int(math.Round(v0 * float64(mapGray.Height)))
	srcW := int(math.Round(cropFrac * float64(mapGray.Width)))
	srcH := int(math.Round(cropFrac * float64(mapGray.Height)))
	croppedMap := cropGray(mapGray, srcX, srcY, srcW, srcH)
	scaledCrop := resizeGrayBilinear(croppedMap, boxW, boxW)

	bx := cw - 20 - boxW
	by := ch - 20 - boxW
	for y := 0; y < boxW; y++ {
		dy := by + y
		for x := 0; x < boxW; x++ {
			dx := bx + x
			bg := float64(cand.Pix[dy*cw+dx])
			mp := float64(scaledCrop.Pix[y*boxW+x])
			blended := 0.62*mp + 0.38*bg
			if x <= 1 || y <= 1 || x >= boxW-2 || y >= boxW-2 {
				blended = 228
			} else if x%(boxW/7) == 0 || y%(boxW/7) == 0 {
				// Strong dark 7x7 coordinate grid lines
				blended = blended*0.58 + 14.0
			}
			cand.Pix[dy*cw+dx] = uint8(blended)
		}
	}

	// Large semi-transparent bright-yellow FOV cone on the right side (elevated luma ~185..228, below pure-white cutoff)
	apexX := float64(bx) + float64(boxW)*0.48
	apexY := float64(by) + float64(boxW)*0.52
	radius := float64(boxW) * 0.48
	for y := by; y < by+boxW; y++ {
		for x := bx; x < bx+boxW; x++ {
			dx := float64(x) - apexX
			dy := float64(y) - apexY
			if math.Hypot(dx, dy) <= radius {
				ang := math.Atan2(dy, dx)
				if ang > -0.85 && ang < 0.65 {
					cur := float64(cand.Pix[y*cw+x])
					// Translucent yellow overlay raises luma +55 and compresses local contrast
					yv := cur*0.68 + 110.0 + float64(rng.Intn(6))
					if yv > 228 {
						yv = 228
					}
					cand.Pix[y*cw+x] = uint8(yv)
				}
			}
		}
	}

	match, err := MatchMinimapInCandidateWithOptions(cand, cx, cy, mapGray, mon4K, AutoAlignOptions{
		Corner:          MinimapAnchorBottomRight,
		GridStepMeters:  200,
		WorldSpanMeters: 4000,
	})
	if err != nil {
		t.Fatalf("MatchMinimapInCandidateWithOptions failed on 35%% crop + yellow FOV + 7x7 grid: %v (diag=%+v)", err, match)
	}
	if match.ElapsedMs >= maxAutoAlignMatchMs() {
		t.Fatalf("expected match elapsed < %dms, got %dms", maxAutoAlignMatchMs(), match.ElapsedMs)
	}
	if !match.CropDetected {
		t.Fatalf("expected CropDetected=true")
	}
	if math.Abs(match.CropFraction-cropFrac) > 0.03 {
		t.Fatalf("expected CropFraction ~%.2f, got %.4f", cropFrac, match.CropFraction)
	}
	wantInnerScale := 1.0 / cropFrac // ~2.857
	if math.Abs(match.MapInnerScale-wantInnerScale) > 0.22 || match.MapInnerScale <= 2.5 {
		t.Fatalf("expected MapInnerScale ~%.4f (>2.5), got %.4f", wantInnerScale, match.MapInnerScale)
	}
	gotBoxW := int(match.BoxRect.Right - match.BoxRect.Left)
	if math.Abs(float64(gotBoxW-boxW)) > 10 {
		t.Fatalf("expected BoxRect width ~%d, got %d", boxW, gotBoxW)
	}
	t.Logf("35pct_YellowFOV_7x7Grid: score=%.3f(thr=%.3f edge=%.3f luma=%.3f) cropFrac=%.4f innerScale=%.4f boxW=%d elapsed=%dms",
		match.Score, match.Threshold, match.EdgeScore, match.LumaScore, match.CropFraction, match.MapInnerScale, gotBoxW, match.ElapsedMs)

	// Strictly reject pure random noise or checkerboard inside identical 866x866 frame
	noiseCand := &GrayImage{Width: cw, Height: ch, Pix: make([]uint8, cw*ch)}
	copy(noiseCand.Pix, cand.Pix)
	for y := 2; y < boxW-2; y++ {
		for x := 2; x < boxW-2; x++ {
			v := uint8(60 + ((x/24)+(y/24))%2*70 + rng.Intn(25))
			noiseCand.Pix[(by+y)*cw+(bx+x)] = v
		}
	}
	if badMatch, badErr := MatchMinimapInCandidateWithOptions(noiseCand, cx, cy, mapGray, mon4K, AutoAlignOptions{
		Corner:          MinimapAnchorBottomRight,
		GridStepMeters:  200,
		WorldSpanMeters: 4000,
	}); badErr == nil {
		t.Fatalf("expected checkerboard/noise inside 866x866 box to be rejected, got %+v", badMatch)
	}
}

func TestAutoAlign_AirModeTopRightCornerROIAndLayout(t *testing.T) {
	mon4K := MonitorDescriptor{
		ProfileKey:  "TCL_4K@3840x2160",
		DPI:         144,
		ScaleFactor: 1.5,
		MonitorRect: ScreenRect{Left: 0, Top: 0, Right: 3840, Bottom: 2160},
		Width:       3840,
		Height:      2160,
		IsPrimary:   true,
	}
	mapGray := buildSyntheticTerrainMap(1024, 1024)
	cx, cy, cw, ch := ComputeCandidateCaptureRectForCorner(mon4K, MinimapAnchorTopRight)
	if cy != 0 || cx != 3840-cw {
		t.Fatalf("expected top-right ROI at y=0, x=%d; got (%d,%d)", 3840-cw, cx, cy)
	}

	cand := &GrayImage{Width: cw, Height: ch, Pix: make([]uint8, cw*ch)}
	for y := 0; y < ch; y++ {
		for x := 0; x < cw; x++ {
			cand.Pix[y*cw+x] = uint8(52 + (x*5+y*9)%30)
		}
	}

	const trueMapW = 750
	const marginR = 24
	const marginT = 30
	scaledMap := resizeGrayBilinear(mapGray, trueMapW, trueMapW)
	embedX := cw - marginR - trueMapW
	embedY := marginT
	for y := 0; y < trueMapW; y++ {
		for x := 0; x < trueMapW; x++ {
			v := float64(scaledMap.Pix[y*trueMapW+x])*0.85 + 10.0
			if x <= 1 || y <= 1 || x >= trueMapW-2 || y >= trueMapW-2 {
				v = 228
			}
			cand.Pix[(embedY+y)*cw+(embedX+x)] = uint8(v)
		}
	}

	match, err := MatchMinimapInCandidateWithOptions(cand, cx, cy, mapGray, mon4K, AutoAlignOptions{
		Corner: MinimapAnchorTopRight,
	})
	if err != nil {
		t.Fatalf("top-right AutoAlign failed: %v (diag=%+v)", err, match)
	}
	if match.Anchor != MinimapAnchorTopRight {
		t.Fatalf("expected Anchor=%q, got %q", MinimapAnchorTopRight, match.Anchor)
	}
	wantOffY := int(math.Round(float64(marginT) / 1.5)) // 20
	if math.Abs(float64(match.MinimapOffsetY-wantOffY)) > 3 {
		t.Fatalf("expected top-right MinimapOffsetY ~%d, got %d", wantOffY, match.MinimapOffsetY)
	}
	if math.Abs(float64(int(match.MapRect.Top)-marginT)) > 4 {
		t.Fatalf("expected MapRect.Top ~%d, got %d", marginT, match.MapRect.Top)
	}
}
