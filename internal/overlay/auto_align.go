package overlay

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	_ "image/jpeg"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"time"
)

// GrayImage stores a contiguous row-major 8-bit luminance buffer.
type GrayImage struct {
	Width  int
	Height int
	Pix    []uint8
}

// AutoAlignMatch contains the matched physical screen coordinates, confidence score, and diagnostics.
type AutoAlignMatch struct {
	Score             float64    `json:"score"`
	SecondBestScore   float64    `json:"second_best_score"`
	MapRect           ScreenRect `json:"map_rect"`            // Full map.img projected physical rect
	BoxRect           ScreenRect `json:"box_rect"`            // Visible native minimap outer box physical rect
	TargetMonitorRect ScreenRect `json:"target_monitor_rect"` // Physical monitor rect used
	CaptureRect       ScreenRect `json:"capture_rect"`        // Physical candidate capture rect
	ScaleRangeMin     int        `json:"scale_range_min"`     // Minimum searched physical map width
	ScaleRangeMax     int        `json:"scale_range_max"`     // Maximum searched physical map width
	MinimapSize       int        `json:"minimap_size"`        // Logical CSS size
	MinimapOffsetX    int        `json:"minimap_offset_x"`    // Logical CSS right offset
	MinimapOffsetY    int        `json:"minimap_offset_y"`    // Logical CSS bottom offset
	MapInnerScale     float64    `json:"map_inner_scale"`     // Inner scale relative to container base size
	MapInnerOffsetX   float64    `json:"map_inner_offset_x"`  // Inner X offset in logical CSS px
	MapInnerOffsetY   float64    `json:"map_inner_offset_y"`  // Inner Y offset in logical CSS px
	ElapsedMs         int64      `json:"elapsed_ms"`
	DebugDumpPath     string     `json:"debug_dump_path,omitempty"`
}

// DecodeMapImageToGray decodes JPEG/PNG bytes into a contiguous GrayImage.
func DecodeMapImageToGray(imgBytes []byte) (*GrayImage, error) {
	if len(imgBytes) == 0 {
		return nil, fmt.Errorf("当前对局尚未缓存地图底图 (map.img)")
	}
	img, _, err := image.Decode(bytes.NewReader(imgBytes))
	if err != nil {
		return nil, fmt.Errorf("解析地图底图失败: %v", err)
	}
	return ImageToGray(img), nil
}

// ImageToGray converts any Go image.Image into a contiguous GrayImage using BT.601 luminance.
func ImageToGray(img image.Image) *GrayImage {
	if img == nil {
		return &GrayImage{}
	}
	b := img.Bounds()
	w := b.Dx()
	h := b.Dy()
	if w <= 0 || h <= 0 {
		return &GrayImage{}
	}
	pix := make([]uint8, w*h)
	switch src := img.(type) {
	case *image.Gray:
		for y := 0; y < h; y++ {
			off := src.PixOffset(b.Min.X, b.Min.Y+y)
			copy(pix[y*w:(y+1)*w], src.Pix[off:off+w])
		}
	case *image.NRGBA:
		for y := 0; y < h; y++ {
			off := src.PixOffset(b.Min.X, b.Min.Y+y)
			row := src.Pix[off : off+w*4]
			dst := pix[y*w : (y+1)*w]
			for x := 0; x < w; x++ {
				p := x * 4
				dst[x] = uint8((299*uint32(row[p]) + 587*uint32(row[p+1]) + 114*uint32(row[p+2])) / 1000)
			}
		}
	case *image.RGBA:
		for y := 0; y < h; y++ {
			off := src.PixOffset(b.Min.X, b.Min.Y+y)
			row := src.Pix[off : off+w*4]
			dst := pix[y*w : (y+1)*w]
			for x := 0; x < w; x++ {
				p := x * 4
				dst[x] = uint8((299*uint32(row[p]) + 587*uint32(row[p+1]) + 114*uint32(row[p+2])) / 1000)
			}
		}
	default:
		for y := 0; y < h; y++ {
			dst := pix[y*w : (y+1)*w]
			for x := 0; x < w; x++ {
				r, g, bl, _ := img.At(b.Min.X+x, b.Min.Y+y).RGBA()
				dst[x] = uint8((299*(r>>8) + 587*(g>>8) + 114*(bl>>8)) / 1000)
			}
		}
	}
	return &GrayImage{Width: w, Height: h, Pix: pix}
}

func downsampleGray(src *GrayImage, factor int) *GrayImage {
	if factor <= 1 {
		return src
	}
	nw := src.Width / factor
	nh := src.Height / factor
	if nw < 16 || nh < 16 {
		return src
	}
	pix := make([]uint8, nw*nh)
	area := factor * factor
	for y := 0; y < nh; y++ {
		sy0 := y * factor
		for x := 0; x < nw; x++ {
			sx0 := x * factor
			sum := 0
			for dy := 0; dy < factor; dy++ {
				rowOff := (sy0+dy)*src.Width + sx0
				for dx := 0; dx < factor; dx++ {
					sum += int(src.Pix[rowOff+dx])
				}
			}
			pix[y*nw+x] = uint8(sum / area)
		}
	}
	return &GrayImage{Width: nw, Height: nh, Pix: pix}
}

func resizeGrayBilinear(src *GrayImage, dstW, dstH int) *GrayImage {
	if src == nil || src.Width <= 0 || src.Height <= 0 || len(src.Pix) < src.Width*src.Height || dstW <= 0 || dstH <= 0 {
		return &GrayImage{}
	}
	if src.Width == dstW && src.Height == dstH {
		cp := make([]uint8, len(src.Pix))
		copy(cp, src.Pix)
		return &GrayImage{Width: dstW, Height: dstH, Pix: cp}
	}
	pix := make([]uint8, dstW*dstH)
	scaleX := float64(src.Width) / float64(dstW)
	scaleY := float64(src.Height) / float64(dstH)
	maxSX := src.Width - 1
	maxSY := src.Height - 1

	for y := 0; y < dstH; y++ {
		fy := (float64(y)+0.5)*scaleY - 0.5
		if fy < 0 {
			fy = 0
		}
		y0 := int(fy)
		if y0 > maxSY {
			y0 = maxSY
		}
		y1 := y0 + 1
		if y1 > maxSY {
			y1 = maxSY
		}
		wy := fy - float64(y0)
		wy0 := 1.0 - wy

		row0 := y0 * src.Width
		row1 := y1 * src.Width
		dstRow := y * dstW
		for x := 0; x < dstW; x++ {
			fx := (float64(x)+0.5)*scaleX - 0.5
			if fx < 0 {
				fx = 0
			}
			x0 := int(fx)
			if x0 > maxSX {
				x0 = maxSX
			}
			x1 := x0 + 1
			if x1 > maxSX {
				x1 = maxSX
			}
			wx := fx - float64(x0)
			wx0 := 1.0 - wx

			p00 := float64(src.Pix[row0+x0])
			p10 := float64(src.Pix[row0+x1])
			p01 := float64(src.Pix[row1+x0])
			p11 := float64(src.Pix[row1+x1])
			val := (p00*wx0+p10*wx)*wy0 + (p01*wx0+p11*wx)*wy
			if val < 0 {
				val = 0
			} else if val > 255 {
				val = 255
			}
			pix[dstRow+x] = uint8(val + 0.5)
		}
	}
	return &GrayImage{Width: dstW, Height: dstH, Pix: pix}
}

func cropGray(src *GrayImage, x, y, w, h int) *GrayImage {
	if src == nil || src.Width <= 0 || src.Height <= 0 || len(src.Pix) < src.Width*src.Height {
		return &GrayImage{}
	}
	if x < 0 {
		x = 0
	}
	if y < 0 {
		y = 0
	}
	if x+w > src.Width {
		w = src.Width - x
	}
	if y+h > src.Height {
		h = src.Height - y
	}
	if w <= 0 || h <= 0 {
		return &GrayImage{}
	}
	pix := make([]uint8, w*h)
	for row := 0; row < h; row++ {
		srcOff := (y+row)*src.Width + x
		copy(pix[row*w:(row+1)*w], src.Pix[srcOff:srcOff+w])
	}
	return &GrayImage{Width: w, Height: h, Pix: pix}
}

// computeSobelEdgeMap extracts 3x3 Sobel gradient magnitude from a grayscale buffer.
// When suppressWhiteHighlights is true (for live game screenshots), extreme bright pixels
// (e.g. War Thunder's bright white view-cone sector and white HUD icons) are attenuated
// so roads, rivers, terrain ridges, and blocks dominate the ZNCC correlation.
func computeSobelEdgeMap(src *GrayImage, suppressWhiteHighlights bool) *GrayImage {
	w, h := src.Width, src.Height
	pix := make([]uint8, w*h)
	if w < 3 || h < 3 {
		return &GrayImage{Width: w, Height: h, Pix: pix}
	}
	s := src.Pix
	for y := 1; y < h-1; y++ {
		r0 := (y - 1) * w
		r1 := y * w
		r2 := (y + 1) * w
		for x := 1; x < w-1; x++ {
			p00 := int(s[r0+x-1])
			p01 := int(s[r0+x])
			p02 := int(s[r0+x+1])
			p10 := int(s[r1+x-1])
			p11 := int(s[r1+x])
			p12 := int(s[r1+x+1])
			p20 := int(s[r2+x-1])
			p21 := int(s[r2+x])
			p22 := int(s[r2+x+1])

			gx := (-p00 + p02) + 2*(-p10+p12) + (-p20 + p22)
			gy := (-p00 - 2*p01 - p02) + (p20 + 2*p21 + p22)
			if gx < 0 {
				gx = -gx
			}
			if gy < 0 {
				gy = -gy
			}
			mag := (gx + gy) >> 2
			if mag > 128 {
				mag = 128
			}

			if suppressWhiteHighlights {
				maxNb := p00
				for _, v := range [8]int{p01, p02, p10, p11, p12, p20, p21, p22} {
					if v > maxNb {
						maxNb = v
					}
				}
				if maxNb >= 232 || p11 >= 225 {
					mag = 0
				}
			}
			pix[r1+x] = uint8(mag)
		}
	}
	return &GrayImage{Width: w, Height: h, Pix: pix}
}

type integralImages struct {
	stride int
	sum    []uint64
	sumSq  []uint64
}

func buildIntegralImages(img *GrayImage) integralImages {
	w, h := img.Width, img.Height
	stride := w + 1
	sum := make([]uint64, stride*(h+1))
	sumSq := make([]uint64, stride*(h+1))
	for y := 0; y < h; y++ {
		var rowSum uint64
		var rowSq uint64
		srcRow := y * w
		curRow := (y + 1) * stride
		prevRow := y * stride
		for x := 0; x < w; x++ {
			v := uint64(img.Pix[srcRow+x])
			rowSum += v
			rowSq += v * v
			sum[curRow+x+1] = sum[prevRow+x+1] + rowSum
			sumSq[curRow+x+1] = sumSq[prevRow+x+1] + rowSq
		}
	}
	return integralImages{stride: stride, sum: sum, sumSq: sumSq}
}

func (ii integralImages) rectSums(x, y, w, h int) (uint64, uint64) {
	s := ii.stride
	r0 := y * s
	r1 := (y + h) * s
	x0 := x
	x1 := x + w
	sum := ii.sum[r1+x1] + ii.sum[r0+x0] - ii.sum[r1+x0] - ii.sum[r0+x1]
	sq := ii.sumSq[r1+x1] + ii.sumSq[r0+x0] - ii.sumSq[r1+x0] - ii.sumSq[r0+x1]
	return sum, sq
}

type preparedTemplate struct {
	width    int
	height   int
	step     int
	sw       int
	sh       int
	zeroMean []float32
	stdSumSq float64
	valid    bool
}

func prepareTemplate(tpl *GrayImage, sampleStep int) preparedTemplate {
	if sampleStep < 1 {
		sampleStep = 1
	}
	if tpl == nil || tpl.Width < 4 || tpl.Height < 4 {
		return preparedTemplate{}
	}
	// Skip outer 1px border of Sobel template where gradient is zero
	startX, startY := 1, 1
	endX, endY := tpl.Width-1, tpl.Height-1
	if endX <= startX || endY <= startY {
		return preparedTemplate{}
	}
	sw := (endX - startX + sampleStep - 1) / sampleStep
	sh := (endY - startY + sampleStep - 1) / sampleStep
	cnt := sw * sh
	if cnt < 16 {
		return preparedTemplate{}
	}
	raw := make([]float32, cnt)
	var sum float64
	idx := 0
	for y := startY; y < endY; y += sampleStep {
		rowOff := y * tpl.Width
		for x := startX; x < endX; x += sampleStep {
			v := float64(tpl.Pix[rowOff+x])
			raw[idx] = float32(v)
			sum += v
			idx++
		}
	}
	mean := sum / float64(cnt)
	var ss float64
	for i := 0; i < cnt; i++ {
		d := float64(raw[i]) - mean
		raw[i] = float32(d)
		ss += d * d
	}
	if ss/float64(cnt) < 4.0 {
		return preparedTemplate{}
	}
	return preparedTemplate{
		width:    tpl.Width,
		height:   tpl.Height,
		step:     sampleStep,
		sw:       sw,
		sh:       sh,
		zeroMean: raw,
		stdSumSq: ss,
		valid:    true,
	}
}

func znccPrepared(target *GrayImage, ii integralImages, pt preparedTemplate, ox, oy int) float64 {
	if !pt.valid || ox < 0 || oy < 0 || ox+pt.width > target.Width || oy+pt.height > target.Height {
		return -1
	}
	if pt.step == 1 {
		n := float64(pt.sw * pt.sh)
		sumI, sumI2 := ii.rectSums(ox+1, oy+1, pt.sw, pt.sh)
		meanI := float64(sumI) / n
		varI := float64(sumI2)/n - meanI*meanI
		if varI < 3.0 {
			return -1
		}
		var dot float64
		tIdx := 0
		for dy := 0; dy < pt.sh; dy++ {
			iOff := (oy+1+dy)*target.Width + ox + 1
			for dx := 0; dx < pt.sw; dx++ {
				dot += float64(pt.zeroMean[tIdx]) * float64(target.Pix[iOff+dx])
				tIdx++
			}
		}
		denom := math.Sqrt(pt.stdSumSq * varI * n)
		if denom <= 1e-6 {
			return -1
		}
		return dot / denom
	}

	var sumI, sumI2, dot float64
	tIdx := 0
	endY := oy + pt.height - 1
	endX := ox + pt.width - 1
	for y := oy + 1; y < endY; y += pt.step {
		rowOff := y * target.Width
		for x := ox + 1; x < endX; x += pt.step {
			iv := float64(target.Pix[rowOff+x])
			sumI += iv
			sumI2 += iv * iv
			dot += float64(pt.zeroMean[tIdx]) * iv
			tIdx++
		}
	}
	n := float64(tIdx)
	if n < 16 {
		return -1
	}
	meanI := sumI / n
	varI := sumI2/n - meanI*meanI
	if varI < 3.0 {
		return -1
	}
	denom := math.Sqrt(pt.stdSumSq * varI * n)
	if denom <= 1e-6 {
		return -1
	}
	return dot / denom
}

type coarseCandidate struct {
	fullX    float64
	fullY    float64
	fullMapW float64
	score    float64
}

// ComputeCandidateCaptureRect returns the physical bottom-right candidate region (55% W x 65% H)
// for the given target monitor (supports negative monitor coordinates and 4K large minimaps).
func ComputeCandidateCaptureRect(mon MonitorDescriptor) (x, y, w, h int) {
	monW := int(mon.MonitorRect.Right - mon.MonitorRect.Left)
	monH := int(mon.MonitorRect.Bottom - mon.MonitorRect.Top)
	if monW <= 0 {
		monW = mon.Width
	}
	if monH <= 0 {
		monH = mon.Height
	}
	if monW < 640 {
		monW = 1920
	}
	if monH < 480 {
		monH = 1080
	}
	w = int(math.Round(float64(monW) * 0.55))
	h = int(math.Round(float64(monH) * 0.65))
	if w < 320 {
		w = monW
	}
	if h < 240 {
		h = monH
	}
	x = int(mon.MonitorRect.Right) - w
	y = int(mon.MonitorRect.Bottom) - h
	return x, y, w, h
}

// SaveAutoAlignDebugPNG writes the captured grayscale screenshot with the best candidate box
// into os.TempDir() for offline diagnostics when auto_align_debug_dump is explicitly enabled.
func SaveAutoAlignDebugPNG(candGray *GrayImage, candOriginX, candOriginY int, bestRect ScreenRect) (string, error) {
	if candGray == nil || candGray.Width <= 0 || candGray.Height <= 0 {
		return "", fmt.Errorf("empty capture")
	}
	rgba := image.NewRGBA(image.Rect(0, 0, candGray.Width, candGray.Height))
	for y := 0; y < candGray.Height; y++ {
		for x := 0; x < candGray.Width; x++ {
			v := candGray.Pix[y*candGray.Width+x]
			rgba.SetRGBA(x, y, color.RGBA{R: v, G: v, B: v, A: 255})
		}
	}
	bx0 := int(bestRect.Left) - candOriginX
	by0 := int(bestRect.Top) - candOriginY
	bx1 := int(bestRect.Right) - candOriginX
	by1 := int(bestRect.Bottom) - candOriginY
	if bx1 > bx0 && by1 > by0 {
		red := color.RGBA{R: 255, G: 60, B: 60, A: 255}
		for x := maxInt(0, bx0); x < minInt(candGray.Width, bx1); x++ {
			if by0 >= 0 && by0 < candGray.Height {
				rgba.SetRGBA(x, by0, red)
			}
			if by1-1 >= 0 && by1-1 < candGray.Height {
				rgba.SetRGBA(x, by1-1, red)
			}
		}
		for y := maxInt(0, by0); y < minInt(candGray.Height, by1); y++ {
			if bx0 >= 0 && bx0 < candGray.Width {
				rgba.SetRGBA(bx0, y, red)
			}
			if bx1-1 >= 0 && bx1-1 < candGray.Width {
				rgba.SetRGBA(bx1-1, y, red)
			}
		}
	}
	outPath := filepath.Join(os.TempDir(), fmt.Sprintf("wt_auto_align_debug_%d.png", time.Now().Unix()))
	f, err := os.Create(outPath)
	if err != nil {
		return "", err
	}
	defer f.Close()
	if err := png.Encode(f, rgba); err != nil {
		return "", err
	}
	return outPath, nil
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// MatchMinimapInCandidate runs a pure-Go Sobel-gradient multi-scale ZNCC pyramid matcher over a
// bottom-right candidate screenshot to locate the War Thunder native minimap (immune to
// translucent background bleed-through and bright white FOV view-cone highlights).
func MatchMinimapInCandidate(
	candGray *GrayImage,
	candOriginX, candOriginY int,
	mapGray *GrayImage,
	mon MonitorDescriptor,
) (*AutoAlignMatch, error) {
	start := time.Now()
	if candGray == nil || candGray.Width < 120 || candGray.Height < 120 || len(candGray.Pix) < candGray.Width*candGray.Height {
		return nil, fmt.Errorf("截屏区域尺寸异常")
	}
	if mapGray == nil || mapGray.Width < 64 || mapGray.Height < 64 || len(mapGray.Pix) < mapGray.Width*mapGray.Height {
		return nil, fmt.Errorf("地图底图尺寸无效")
	}

	// Crop central 60% x 60% of map.img to avoid outer grid labels and edge cropping
	const cropFrac = 0.60
	const cropMargin = (1.0 - cropFrac) * 0.5
	tplX := int(math.Round(float64(mapGray.Width) * cropMargin))
	tplY := int(math.Round(float64(mapGray.Height) * cropMargin))
	tplW := int(math.Round(float64(mapGray.Width) * cropFrac))
	tplH := int(math.Round(float64(mapGray.Height) * cropFrac))
	coreTpl := cropGray(mapGray, tplX, tplY, tplW, tplH)
	if coreTpl.Width < 32 || coreTpl.Height < 32 {
		return nil, fmt.Errorf("地图核心模板尺寸过小")
	}

	monL := int(mon.MonitorRect.Left)
	monT := int(mon.MonitorRect.Top)
	monR := int(mon.MonitorRect.Right)
	monB := int(mon.MonitorRect.Bottom)
	if monR <= monL {
		monL, monR = 0, 1920
	}
	if monB <= monT {
		monT, monB = 0, 1080
	}
	monH := monB - monT
	if monH < 480 {
		monH = 1080
	}
	aspect := float64(mapGray.Height) / float64(mapGray.Width)

	minMapW := float64(monH) * 0.18
	maxMapW := float64(monH) * 0.72
	if maxMapW > float64(candGray.Width)*0.96 {
		maxMapW = float64(candGray.Width) * 0.96
	}
	if maxMapW/aspect > float64(candGray.Height)*0.96 {
		maxMapW = float64(candGray.Height) * 0.96 * aspect
	}
	if minMapW < 100 {
		minMapW = 100
	}
	if maxMapW < minMapW {
		maxMapW = minMapW
	}

	capRect := ScreenRect{
		Left:   int32(candOriginX),
		Top:    int32(candOriginY),
		Right:  int32(candOriginX + candGray.Width),
		Bottom: int32(candOriginY + candGray.Height),
	}

	// Stage 1: Coarse Sobel-gradient pyramid search (adaptive downsample 4..6 for 1080p..4K)
	coarseDown := candGray.Width / 340
	if coarseDown < 4 {
		coarseDown = 4
	} else if coarseDown > 6 {
		coarseDown = 6
	}
	candCoarseGray := downsampleGray(candGray, coarseDown)
	gradCoarse := computeSobelEdgeMap(candCoarseGray, true)
	iiCoarse := buildIntegralImages(gradCoarse)

	var peaks []coarseCandidate
	for ratio := 0.18; ratio <= 0.725; ratio += 0.025 {
		fullMapW := float64(monH) * ratio
		if fullMapW < minMapW-16 || fullMapW > maxMapW+16 {
			continue
		}
		cTplW := int(math.Round((fullMapW * cropFrac) / float64(coarseDown)))
		cTplH := int(math.Round((fullMapW * aspect * cropFrac) / float64(coarseDown)))
		if cTplW < 18 || cTplH < 18 || cTplW >= gradCoarse.Width || cTplH >= gradCoarse.Height {
			continue
		}
		scaledGray := resizeGrayBilinear(coreTpl, cTplW, cTplH)
		gradTpl := computeSobelEdgeMap(scaledGray, false)
		sampleStep := maxInt(1, cTplW/30)
		pt := prepareTemplate(gradTpl, sampleStep)
		if !pt.valid {
			continue
		}
		bestScore := -1.0
		bestX, bestY := 0, 0
		for y := 0; y <= gradCoarse.Height-cTplH; y += 2 {
			for x := 0; x <= gradCoarse.Width-cTplW; x += 2 {
				sc := znccPrepared(gradCoarse, iiCoarse, pt, x, y)
				if sc > bestScore {
					bestScore = sc
					bestX = x
					bestY = y
				}
			}
		}
		if bestScore > 0.14 {
			ptFull := prepareTemplate(gradTpl, 1)
			if ptFull.valid {
				for dy := -1; dy <= 1; dy++ {
					for dx := -1; dx <= 1; dx++ {
						nx, ny := bestX+dx, bestY+dy
						if nx >= 0 && ny >= 0 && nx+cTplW <= gradCoarse.Width && ny+cTplH <= gradCoarse.Height {
							sc := znccPrepared(gradCoarse, iiCoarse, ptFull, nx, ny)
							if sc > bestScore {
								bestScore = sc
								bestX, bestY = nx, ny
							}
						}
					}
				}
			}
			fullCoreX := float64(bestX * coarseDown)
			fullCoreY := float64(bestY * coarseDown)
			peaks = append(peaks, coarseCandidate{
				fullX:    fullCoreX - fullMapW*cropMargin,
				fullY:    fullCoreY - fullMapW*aspect*cropMargin,
				fullMapW: fullMapW,
				score:    bestScore,
			})
		}
	}

	if len(peaks) == 0 {
		elapsedMs := time.Since(start).Milliseconds()
		return &AutoAlignMatch{
			TargetMonitorRect: mon.MonitorRect,
			CaptureRect:       capRect,
			ScaleRangeMin:     int(math.Round(minMapW)),
			ScaleRangeMax:     int(math.Round(maxMapW)),
			ElapsedMs:         elapsedMs,
		}, fmt.Errorf("未识别到清晰的游戏原生小地图（无有效边缘候选，耗时 %dms），请在战斗画面且未打开全屏地图时重试", elapsedMs)
	}

	for i := 0; i < len(peaks); i++ {
		for j := i + 1; j < len(peaks); j++ {
			if peaks[j].score > peaks[i].score {
				peaks[i], peaks[j] = peaks[j], peaks[i]
			}
		}
	}

	topCandidates := []coarseCandidate{peaks[0]}
	for i := 1; i < len(peaks); i++ {
		p := peaks[i]
		distinct := true
		for _, tc := range topCandidates {
			dist := math.Hypot(p.fullX-tc.fullX, p.fullY-tc.fullY)
			scaleDiff := math.Abs(p.fullMapW-tc.fullMapW) / math.Max(1.0, tc.fullMapW)
			if dist <= tc.fullMapW*0.30 && scaleDiff <= 0.12 {
				distinct = false
				break
			}
		}
		if distinct {
			topCandidates = append(topCandidates, p)
			if len(topCandidates) >= 2 {
				break
			}
		}
	}
	secondBest := 0.0

	// Stage 2a: Mid-resolution Sobel refinement (downsample 2, or 3 on 4K)
	halfDown := 2
	if candGray.Width >= 1800 {
		halfDown = 3
	}
	candHalfGray := downsampleGray(candGray, halfDown)
	gradHalf := computeSobelEdgeMap(candHalfGray, true)
	iiHalf := buildIntegralImages(gradHalf)

	if len(topCandidates) >= 2 && peaks[0].score >= 0.40 && peaks[0].score-topCandidates[1].score >= 0.12 {
		topCandidates = topCandidates[:1]
	}

	bestHalf := coarseCandidate{score: -1}
	for _, cand := range topCandidates {
		for sMul := 0.955; sMul <= 1.046; sMul += 0.015 {
			testW := cand.fullMapW * sMul
			hTplW := int(math.Round((testW * cropFrac) / float64(halfDown)))
			hTplH := int(math.Round((testW * aspect * cropFrac) / float64(halfDown)))
			if hTplW < 24 || hTplH < 24 || hTplW >= gradHalf.Width || hTplH >= gradHalf.Height {
				continue
			}
			scaledGray := resizeGrayBilinear(coreTpl, hTplW, hTplH)
			gradTpl := computeSobelEdgeMap(scaledGray, false)
			pt := prepareTemplate(gradTpl, maxInt(1, hTplW/48))
			if !pt.valid {
				continue
			}
			candCenterX := cand.fullX + cand.fullMapW*0.5
			candCenterY := cand.fullY + cand.fullMapW*aspect*0.5
			estCoreX := int(math.Round(candCenterX/float64(halfDown) - float64(hTplW)*0.5))
			estCoreY := int(math.Round(candCenterY/float64(halfDown) - float64(hTplH)*0.5))
			searchR := 6
			for dy := -searchR; dy <= searchR; dy += 2 {
				ny := estCoreY + dy
				if ny < 0 || ny+hTplH > gradHalf.Height {
					continue
				}
				for dx := -searchR; dx <= searchR; dx += 2 {
					nx := estCoreX + dx
					if nx < 0 || nx+hTplW > gradHalf.Width {
						continue
					}
					sc := znccPrepared(gradHalf, iiHalf, pt, nx, ny)
					if sc > bestHalf.score {
						bestHalf = coarseCandidate{
							fullX:    float64(nx*halfDown) - testW*cropMargin,
							fullY:    float64(ny*halfDown) - testW*aspect*cropMargin,
							fullMapW: testW,
							score:    sc,
						}
					}
				}
			}
		}
	}

	if bestHalf.score < 0 {
		bestHalf = peaks[0]
	} else {
		// Stage 2a stride-1 polish around bestHalf to eliminate halfDown*2 grid quantization offset
		baseHalf := bestHalf
		baseCenterX := baseHalf.fullX + baseHalf.fullMapW*0.5
		baseCenterY := baseHalf.fullY + baseHalf.fullMapW*aspect*0.5
		for _, sMul := range [3]float64{0.988, 1.0, 1.012} {
			testW := baseHalf.fullMapW * sMul
			hTplW := int(math.Round((testW * cropFrac) / float64(halfDown)))
			hTplH := int(math.Round((testW * aspect * cropFrac) / float64(halfDown)))
			if hTplW < 24 || hTplH < 24 || hTplW >= gradHalf.Width || hTplH >= gradHalf.Height {
				continue
			}
			scaledGray := resizeGrayBilinear(coreTpl, hTplW, hTplH)
			gradTpl := computeSobelEdgeMap(scaledGray, false)
			pt := prepareTemplate(gradTpl, maxInt(1, hTplW/48))
			if !pt.valid {
				continue
			}
			estCoreX := int(math.Round(baseCenterX/float64(halfDown) - float64(hTplW)*0.5))
			estCoreY := int(math.Round(baseCenterY/float64(halfDown) - float64(hTplH)*0.5))
			for dy := -2; dy <= 2; dy++ {
				ny := estCoreY + dy
				if ny < 0 || ny+hTplH > gradHalf.Height {
					continue
				}
				for dx := -2; dx <= 2; dx++ {
					nx := estCoreX + dx
					if nx < 0 || nx+hTplW > gradHalf.Width {
						continue
					}
					sc := znccPrepared(gradHalf, iiHalf, pt, nx, ny)
					if sc > bestHalf.score {
						bestHalf = coarseCandidate{
							fullX:    float64(nx*halfDown) - testW*cropMargin,
							fullY:    float64(ny*halfDown) - testW*aspect*cropMargin,
							fullMapW: testW,
							score:    sc,
						}
					}
				}
			}
		}
	}

	// Stage 2b: Full 1:1 Sobel fine convergence on a tight local ROI crop (+/-24px around bestHalf)
	halfCenterX := bestHalf.fullX + bestHalf.fullMapW*0.5
	halfCenterY := bestHalf.fullY + bestHalf.fullMapW*aspect*0.5
	maxTestW := bestHalf.fullMapW * 1.040
	roiPad := 24
	roiX := clampIntRange(int(math.Floor(halfCenterX-maxTestW*cropFrac*0.5))-roiPad, 0, candGray.Width-32)
	roiY := clampIntRange(int(math.Floor(halfCenterY-maxTestW*aspect*cropFrac*0.5))-roiPad, 0, candGray.Height-32)
	roiW := clampIntRange(int(math.Ceil(maxTestW*cropFrac))+roiPad*2, 32, candGray.Width-roiX)
	roiH := clampIntRange(int(math.Ceil(maxTestW*aspect*cropFrac))+roiPad*2, 32, candGray.Height-roiY)
	candROI := cropGray(candGray, roiX, roiY, roiW, roiH)
	gradFull := computeSobelEdgeMap(candROI, true)
	iiFull := buildIntegralImages(gradFull)

	// 2b-1: Find best scale across +/-3.6% using stride-1 search (2x downsample on 4K large minimaps)
	roiDown := 1
	searchR := 4
	preGrad := gradFull
	iiPre := iiFull
	if bestHalf.fullMapW*cropFrac >= 240 {
		roiDown = 2
		searchR = 3
		candROI2 := downsampleGray(candROI, 2)
		preGrad = computeSobelEdgeMap(candROI2, true)
		iiPre = buildIntegralImages(preGrad)
	}

	bestPre := bestHalf
	bestPre.score = -1
	for sMul := 0.964; sMul <= 1.037; sMul += 0.006 {
		testW := bestHalf.fullMapW * sMul
		rTplW := int(math.Round((testW * cropFrac) / float64(roiDown)))
		rTplH := int(math.Round((testW * aspect * cropFrac) / float64(roiDown)))
		if rTplW < 24 || rTplH < 24 || rTplW >= preGrad.Width || rTplH >= preGrad.Height {
			continue
		}
		scaledGray := resizeGrayBilinear(coreTpl, rTplW, rTplH)
		gradTpl := computeSobelEdgeMap(scaledGray, false)
		ptPre := prepareTemplate(gradTpl, maxInt(1, rTplW/52))
		if !ptPre.valid {
			continue
		}

		estCoreX := int(math.Round((halfCenterX-float64(roiX))/float64(roiDown) - float64(rTplW)*0.5))
		estCoreY := int(math.Round((halfCenterY-float64(roiY))/float64(roiDown) - float64(rTplH)*0.5))

		for dy := -searchR; dy <= searchR; dy++ {
			ny := estCoreY + dy
			if ny < 0 || ny+rTplH > preGrad.Height {
				continue
			}
			for dx := -searchR; dx <= searchR; dx++ {
				nx := estCoreX + dx
				if nx < 0 || nx+rTplW > preGrad.Width {
					continue
				}
				sc := znccPrepared(preGrad, iiPre, ptPre, nx, ny)
				if sc > bestPre.score {
					bestPre = coarseCandidate{
						fullX:    float64(roiX+nx*roiDown) - testW*cropMargin,
						fullY:    float64(roiY+ny*roiDown) - testW*aspect*cropMargin,
						fullMapW: testW,
						score:    sc,
					}
				}
			}
		}
	}

	// 2b-2: Exact 1:1 +/-3px fine convergence around top scale & +/-0.3% neighbors
	bestFull := bestPre
	bestFull.score = -1
	preCenterX := bestPre.fullX + bestPre.fullMapW*0.5
	preCenterY := bestPre.fullY + bestPre.fullMapW*aspect*0.5
	for _, sMul := range [3]float64{0.997, 1.0, 1.003} {
		testW := bestPre.fullMapW * sMul
		fTplW := int(math.Round(testW * cropFrac))
		fTplH := int(math.Round(testW * aspect * cropFrac))
		if fTplW < 32 || fTplH < 32 || fTplW >= gradFull.Width || fTplH >= gradFull.Height {
			continue
		}
		scaledGray := resizeGrayBilinear(coreTpl, fTplW, fTplH)
		gradTpl := computeSobelEdgeMap(scaledGray, false)
		ptFine := prepareTemplate(gradTpl, maxInt(1, fTplW/64))
		if !ptFine.valid {
			continue
		}
		estCoreX := int(math.Round(preCenterX-float64(fTplW)*0.5)) - roiX
		estCoreY := int(math.Round(preCenterY-float64(fTplH)*0.5)) - roiY
		for dy := -3; dy <= 3; dy++ {
			ny := estCoreY + dy
			if ny < 0 || ny+fTplH > gradFull.Height {
				continue
			}
			for dx := -3; dx <= 3; dx++ {
				nx := estCoreX + dx
				if nx < 0 || nx+fTplW > gradFull.Width {
					continue
				}
				sc := znccPrepared(gradFull, iiFull, ptFine, nx, ny)
				if sc > bestFull.score {
					bestFull = coarseCandidate{
						fullX:    float64(roiX+nx) - testW*cropMargin,
						fullY:    float64(roiY+ny) - testW*aspect*cropMargin,
						fullMapW: testW,
						score:    sc,
					}
				}
			}
		}
	}

	elapsedMs := time.Since(start).Milliseconds()

	mapPhysX := candOriginX + int(math.Round(bestFull.fullX))
	mapPhysY := candOriginY + int(math.Round(bestFull.fullY))
	mapPhysW := int(math.Round(bestFull.fullMapW))
	mapPhysH := int(math.Round(bestFull.fullMapW * aspect))
	candMapRect := ScreenRect{
		Left:   int32(mapPhysX),
		Top:    int32(mapPhysY),
		Right:  int32(mapPhysX + mapPhysW),
		Bottom: int32(mapPhysY + mapPhysH),
	}

	// Recompute non-adjacent second-best peak relative to final converged bestFull
	finalSecondBest := 0.0
	for _, p := range peaks {
		dist := math.Hypot(p.fullX-bestFull.fullX, p.fullY-bestFull.fullY)
		if dist > bestFull.fullMapW*0.40 && p.score > finalSecondBest {
			finalSecondBest = p.score
		}
	}
	secondBest = finalSecondBest

	// Confidence gate for Sobel edge-gradient ZNCC (rejects hangar, loading, fullscreen M-map)
	const minEdgeZNCCScore = 0.30
	if bestFull.score < minEdgeZNCCScore || (secondBest > 0 && bestFull.score < 0.42 && (bestFull.score-secondBest) < 0.05) {
		diag := &AutoAlignMatch{
			Score:             math.Round(math.Max(0, bestFull.score)*1000) / 1000,
			SecondBestScore:   math.Round(secondBest*1000) / 1000,
			MapRect:           candMapRect,
			TargetMonitorRect: mon.MonitorRect,
			CaptureRect:       capRect,
			ScaleRangeMin:     int(math.Round(minMapW)),
			ScaleRangeMax:     int(math.Round(maxMapW)),
			ElapsedMs:         elapsedMs,
		}
		return diag, fmt.Errorf("未识别到清晰的游戏原生小地图（边缘匹配度 %.0f%%），请在战斗画面且未打开全屏地图时重试", math.Max(0, bestFull.score)*100)
	}

	// Visible box clamping against monitor bounds (prevents HUD overflow when native minimap is clipped)
	boxL := clampIntRange(mapPhysX, monL, monR-64)
	boxT := clampIntRange(mapPhysY, monT, monB-64)
	boxR := clampIntRange(mapPhysX+mapPhysW, boxL+64, monR)
	boxB := clampIntRange(mapPhysY+mapPhysH, boxT+64, monB)
	boxPhysW := boxR - boxL
	boxPhysH := boxB - boxT

	// Convert physical coordinates to logical CSS coordinates using target monitor ScaleFactor
	scale := monitorScaleFactor(mon)
	logicalMonW := int(math.Round(float64(monR-monL) / scale))
	logicalMonH := int(math.Round(float64(monB-monT) / scale))
	maxLogicalSize := MaxMinimapSizeForViewport(logicalMonW, logicalMonH)

	logicalBoxW := float64(boxPhysW) / scale
	logicalBoxH := float64(boxPhysH) / scale
	logicalSize := clampIntRange(int(math.Round(math.Max(logicalBoxW, logicalBoxH))), MinMinimapSizeCSS, maxLogicalSize)

	offsetX := int(math.Round(float64(monR-boxR) / scale))
	offsetY := int(math.Round(float64(monB-boxB) / scale))

	baseW := float64(logicalSize)
	if aspect > 1.0 {
		baseW = float64(logicalSize) / aspect
	}
	logicalMapW := float64(mapPhysW) / scale
	innerScale := logicalMapW / math.Max(1.0, baseW)
	if innerScale < 0.75 {
		innerScale = 0.75
	} else if innerScale > 1.35 {
		innerScale = 1.35
	}
	innerScale = math.Round(innerScale*10000) / 10000

	mapCenterX := float64(mapPhysX) + float64(mapPhysW)/2.0
	mapCenterY := float64(mapPhysY) + float64(mapPhysH)/2.0
	boxCenterX := float64(boxL) + float64(boxPhysW)/2.0
	boxCenterY := float64(boxT) + float64(boxPhysH)/2.0
	innerOffX := math.Round(((mapCenterX-boxCenterX)/scale)*10) / 10
	innerOffY := math.Round(((mapCenterY-boxCenterY)/scale)*10) / 10

	return &AutoAlignMatch{
		Score:             math.Round(bestFull.score*1000) / 1000,
		SecondBestScore:   math.Round(secondBest*1000) / 1000,
		MapRect:           candMapRect,
		BoxRect:           ScreenRect{Left: int32(boxL), Top: int32(boxT), Right: int32(boxR), Bottom: int32(boxB)},
		TargetMonitorRect: mon.MonitorRect,
		CaptureRect:       capRect,
		ScaleRangeMin:     int(math.Round(minMapW)),
		ScaleRangeMax:     int(math.Round(maxMapW)),
		MinimapSize:       logicalSize,
		MinimapOffsetX:    offsetX,
		MinimapOffsetY:    offsetY,
		MapInnerScale:     innerScale,
		MapInnerOffsetX:   innerOffX,
		MapInnerOffsetY:   innerOffY,
		ElapsedMs:         elapsedMs,
	}, nil
}
