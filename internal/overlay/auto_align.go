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

// AutoAlignOptions configures optional corner anchoring and map_info.json grid priors.
type AutoAlignOptions struct {
	Corner          string  // "bottom-right" (default) | "top-right"
	GridStepMeters  float64 // optional map_info.json grid_steps
	WorldSpanMeters float64 // optional map_info.json world span
}

// AutoAlignMatch contains the matched physical screen coordinates, confidence score, and diagnostics.
type AutoAlignMatch struct {
	Score             float64    `json:"score"`
	Threshold         float64    `json:"threshold"`
	SecondBestScore   float64    `json:"second_best_score"`
	EdgeScore         float64    `json:"edge_score"`
	LumaScore         float64    `json:"luma_score"`
	FrameScore        float64    `json:"frame_score"`
	TextureDensity    float64    `json:"texture_density"`
	MapRect           ScreenRect `json:"map_rect"`            // Full map.img projected physical rect
	BoxRect           ScreenRect `json:"box_rect"`            // Visible native minimap outer box physical rect
	TargetMonitorRect ScreenRect `json:"target_monitor_rect"` // Physical monitor rect used
	MonitorWidth      int        `json:"monitor_width"`
	MonitorHeight     int        `json:"monitor_height"`
	MonitorDPI        int        `json:"monitor_dpi"`
	MonitorScale      float64    `json:"monitor_scale"`
	CaptureRect       ScreenRect `json:"capture_rect"`        // Physical candidate capture rect
	ScaleRangeMin     int        `json:"scale_range_min"`     // Minimum searched physical map width
	ScaleRangeMax     int        `json:"scale_range_max"`     // Maximum searched physical map width
	MinimapSize       int        `json:"minimap_size"`        // Logical CSS size
	MinimapOffsetX    int        `json:"minimap_offset_x"`    // Logical CSS right offset
	MinimapOffsetY    int        `json:"minimap_offset_y"`    // Logical CSS bottom/top offset
	Anchor            string     `json:"anchor,omitempty"`    // "bottom-right" | "top-right"
	MapInnerScale     float64    `json:"map_inner_scale"`           // Inner scale relative to container base size
	MapInnerOffsetX   float64    `json:"map_inner_offset_x"`        // Inner X offset in logical CSS px
	MapInnerOffsetY   float64    `json:"map_inner_offset_y"`        // Inner Y offset in logical CSS px
	CropDetected      bool       `json:"crop_detected,omitempty"`   // True when native minimap shows a cropped sub-viewport
	CropRect          [4]float64 `json:"crop_rect,omitempty"`       // [u0, v0, u1, v1] inside full map.img
	CropFraction      float64    `json:"crop_fraction,omitempty"`   // Visible sub-viewport ratio (e.g. 0.68)
	CropBestScore     float64    `json:"crop_best_score,omitempty"` // Best Stage 3 sub-window fused score
	ElapsedMs         int64      `json:"elapsed_ms"`
	FailReason        string     `json:"fail_reason,omitempty"`
	DebugDumpPath     string     `json:"debug_dump_path,omitempty"`
}

var edgeCompressLUT [256]uint8

func init() {
	for i := 0; i < 256; i++ {
		if i == 0 {
			edgeCompressLUT[i] = 0
			continue
		}
		v := math.Round(128.0 * float64(i) / (float64(i) + 22.0))
		if v < 1 {
			v = 1
		} else if v > 128 {
			v = 128
		}
		edgeCompressLUT[i] = uint8(v)
	}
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

func computeSobelEdgeMap(src *GrayImage, suppressWhiteHighlights bool) *GrayImage {
	return computeSobelEdgeMapAdaptive(src, suppressWhiteHighlights, false)
}

// computeSobelEdgeMapAdaptive extracts 3x3 Sobel gradient magnitude with concave LUT compression
// (suppressing strong 3D foliage/building bleed-through edges) and adaptive white-highlight suppression
// that preserves snow/bright-desert terrain edges while still zeroing out pure-white FOV sectors.
func computeSobelEdgeMapAdaptive(src *GrayImage, suppressWhiteHighlights, brightMap bool) *GrayImage {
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

			if suppressWhiteHighlights {
				minNb := p00
				for _, v := range [8]int{p01, p02, p10, p11, p12, p20, p21, p22} {
					if v < minNb {
						minNb = v
					}
				}
				if brightMap {
					if p11 >= 246 && minNb >= 236 {
						continue
					}
				} else {
					if p11 >= 238 || (p11 >= 228 && minNb >= 218) {
						continue
					}
				}
			}

			gx := (-p00 + p02) + 2*(-p10+p12) + (-p20 + p22)
			gy := (-p00 - 2*p01 - p02) + (p20 + 2*p21 + p22)
			if gx < 0 {
				gx = -gx
			}
			if gy < 0 {
				gy = -gy
			}
			mag := (gx + gy) >> 2
			if mag > 255 {
				mag = 255
			}
			pix[r1+x] = edgeCompressLUT[mag]
		}
	}
	return &GrayImage{Width: w, Height: h, Pix: pix}
}

// computeSobelEdgeMapNoGrid suppresses pure horizontal/vertical periodic 7x7 grid lines
// on the native minimap while preserving diagonal roads, river bends, and building contours.
func computeSobelEdgeMapNoGrid(src *GrayImage, suppressWhiteHighlights, brightMap bool, innerMargin float64) *GrayImage {
	w, h := src.Width, src.Height
	pix := make([]uint8, w*h)
	if w < 5 || h < 5 {
		return &GrayImage{Width: w, Height: h, Pix: pix}
	}
	s := src.Pix
	gxArr := make([]int, w*h)
	gyArr := make([]int, w*h)
	colAxial := make([]float64, w)
	rowAxial := make([]float64, h)
	var sumCol, sumRow float64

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

			if suppressWhiteHighlights {
				minNb := p00
				for _, v := range [8]int{p01, p02, p10, p11, p12, p20, p21, p22} {
					if v < minNb {
						minNb = v
					}
				}
				if brightMap {
					if p11 >= 246 && minNb >= 236 {
						continue
					}
				} else {
					if p11 >= 238 || (p11 >= 228 && minNb >= 218) {
						continue
					}
				}
			}

			gx := (-p00 + p02) + 2*(-p10+p12) + (-p20 + p22)
			gy := (-p00 - 2*p01 - p02) + (p20 + 2*p21 + p22)
			if gx < 0 {
				gx = -gx
			}
			if gy < 0 {
				gy = -gy
			}
			idx := r1 + x
			gxArr[idx] = gx
			gyArr[idx] = gy
			mag := (gx + gy) >> 2
			if mag > 255 {
				mag = 255
			}
			pix[idx] = edgeCompressLUT[mag]
			if gx > gy*18/10 {
				colAxial[x] += float64(gx)
			}
			if gy > gx*18/10 {
				rowAxial[y] += float64(gy)
			}
		}
	}

	for x := 1; x < w-1; x++ {
		colAxial[x] /= float64(h - 2)
		sumCol += colAxial[x]
	}
	for y := 1; y < h-1; y++ {
		rowAxial[y] /= float64(w - 2)
		sumRow += rowAxial[y]
	}
	avgCol := sumCol / float64(maxInt(1, w-2))
	avgRow := sumRow / float64(maxInt(1, h-2))

	suppressCol := make([]bool, w)
	suppressRow := make([]bool, h)
	innerSpan := 1.0 - 2.0*innerMargin
	if innerSpan <= 0.1 {
		innerSpan = 0.84
	}
	for _, n := range [3]int{7, 6, 8} {
		for k := 1; k < n; k++ {
			rel := (float64(k)/float64(n) - innerMargin) / innerSpan
			if rel <= 0.03 || rel >= 0.97 {
				continue
			}
			px := int(math.Round(rel * float64(w)))
			for dx := -1; dx <= 1; dx++ {
				cx := px + dx
				if cx >= 2 && cx < w-2 && colAxial[cx] > avgCol*1.20 {
					suppressCol[cx] = true
				}
			}
			py := int(math.Round(rel * float64(h)))
			for dy := -1; dy <= 1; dy++ {
				cy := py + dy
				if cy >= 2 && cy < h-2 && rowAxial[cy] > avgRow*1.20 {
					suppressRow[cy] = true
				}
			}
		}
	}

	for y := 1; y < h-1; y++ {
		r1 := y * w
		sRow := suppressRow[y]
		for x := 1; x < w-1; x++ {
			idx := r1 + x
			if pix[idx] == 0 {
				continue
			}
			gx := gxArr[idx]
			gy := gyArr[idx]
			if (suppressCol[x] && gx*10 > gy*16) || (sRow && gy*10 > gx*16) {
				pix[idx] = uint8(int(pix[idx]) * 15 / 100)
			}
		}
	}
	return &GrayImage{Width: w, Height: h, Pix: pix}
}

type mapTemplateProfile struct {
	edgeDensity float64
	brightFrac  float64
	brightMap   bool
	lowTexture  bool
}

func analyzeMapTemplate(coreTpl *GrayImage) mapTemplateProfile {
	if coreTpl == nil || coreTpl.Width < 16 || coreTpl.Height < 16 {
		return mapTemplateProfile{}
	}
	probe := resizeGrayBilinear(coreTpl, 96, 96)
	var brightCnt int
	for _, v := range probe.Pix {
		if v >= 218 {
			brightCnt++
		}
	}
	brightFrac := float64(brightCnt) / float64(len(probe.Pix))
	brightMap := brightFrac >= 0.35

	// Measure raw (uncompressed) Sobel gradient density & strong-edge fraction
	// so smooth dunes/snow gradients amplified by edgeCompressLUT don't mask low-texture maps.
	w, h := probe.Width, probe.Height
	s := probe.Pix
	var sumRaw float64
	var strongCnt int
	for y := 1; y < h-1; y++ {
		r0 := (y - 1) * w
		r1 := y * w
		r2 := (y + 1) * w
		for x := 1; x < w-1; x++ {
			gx := (-int(s[r0+x-1]) + int(s[r0+x+1])) + 2*(-int(s[r1+x-1])+int(s[r1+x+1])) + (-int(s[r2+x-1]) + int(s[r2+x+1]))
			gy := (-int(s[r0+x-1]) - 2*int(s[r0+x]) - int(s[r0+x+1])) + (int(s[r2+x-1]) + 2*int(s[r2+x]) + int(s[r2+x+1]))
			if gx < 0 {
				gx = -gx
			}
			if gy < 0 {
				gy = -gy
			}
			mag := (gx + gy) >> 2
			sumRaw += float64(mag)
			if mag >= 14 {
				strongCnt++
			}
		}
	}
	innerN := float64((w - 2) * (h - 2))
	rawDensity := sumRaw / math.Max(1.0, innerN)
	strongFrac := float64(strongCnt) / math.Max(1.0, innerN)
	return mapTemplateProfile{
		edgeDensity: rawDensity,
		brightFrac:  brightFrac,
		brightMap:   brightMap,
		lowTexture:  rawDensity < 9.5 || strongFrac < 0.09,
	}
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
	if ss/float64(cnt) < 2.2 {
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
		if varI < 1.8 {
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
	if varI < 1.8 {
		return -1
	}
	denom := math.Sqrt(pt.stdSumSq * varI * n)
	if denom <= 1e-6 {
		return -1
	}
	return dot / denom
}

// maskedLumaZNCC correlates low-frequency luminance while masking out bright white FOV sector/icon pixels.
func maskedLumaZNCC(target *GrayImage, tpl *GrayImage, ox, oy, step int, brightMap bool) float64 {
	if target == nil || tpl == nil || ox < 0 || oy < 0 || ox+tpl.Width > target.Width || oy+tpl.Height > target.Height {
		return -1
	}
	if step < 1 {
		step = 1
	}
	whiteCutoff := uint8(236)
	if brightMap {
		whiteCutoff = 247
	}
	var sumT, sumT2, sumI, sumI2, sumTI float64
	var validCnt, totalCnt int
	for y := 0; y < tpl.Height; y += step {
		tRow := y * tpl.Width
		iRow := (oy + y) * target.Width
		for x := 0; x < tpl.Width; x += step {
			totalCnt++
			iv := target.Pix[iRow+ox+x]
			if iv >= whiteCutoff {
				continue
			}
			tv := float64(tpl.Pix[tRow+x])
			fv := float64(iv)
			sumT += tv
			sumT2 += tv * tv
			sumI += fv
			sumI2 += fv * fv
			sumTI += tv * fv
			validCnt++
		}
	}
	if validCnt < 24 || totalCnt == 0 || float64(validCnt)/float64(totalCnt) < 0.45 {
		return -1
	}
	n := float64(validCnt)
	meanT := sumT / n
	meanI := sumI / n
	varT := sumT2/n - meanT*meanT
	varI := sumI2/n - meanI*meanI
	if varT < 4.0 || varI < 4.0 {
		return -1
	}
	cov := sumTI/n - meanT*meanI
	return cov / math.Sqrt(varT*varI)
}

type coarseCandidate struct {
	fullX    float64
	fullY    float64
	fullMapW float64
	score    float64
}

type frameCandidate struct {
	fullX       float64
	fullY       float64
	fullMapW    float64
	borderScore float64
	gridScore   float64
	anchorScore float64
	score       float64
}

type refinedFrameBox struct {
	rect        ScreenRect
	frameScore  float64
	anchorScore float64
	combined    float64
}

type maskedTemplate struct {
	width   int
	height  int
	offsets []int
	vals    []float32
	stdSS   float64
	valid   bool
}

func prepareMaskedTemplate(grad, rawGray *GrayImage, whiteCutoff uint8, sampleStep int) maskedTemplate {
	if grad == nil || rawGray == nil || grad.Width != rawGray.Width || grad.Height != rawGray.Height {
		return maskedTemplate{}
	}
	if grad.Width < 8 || grad.Height < 8 {
		return maskedTemplate{}
	}
	if sampleStep < 1 {
		sampleStep = 1
	}
	var offsets []int
	var vals []float32
	var sum float64
	var totalSamples int
	for y := 1; y < grad.Height-1; y += sampleStep {
		rowOff := y * grad.Width
		for x := 1; x < grad.Width-1; x += sampleStep {
			totalSamples++
			if rawGray.Pix[rowOff+x] >= whiteCutoff {
				continue
			}
			v := float64(grad.Pix[rowOff+x])
			offsets = append(offsets, rowOff+x)
			vals = append(vals, float32(v))
			sum += v
		}
	}
	cnt := len(vals)
	if cnt < 24 || totalSamples == 0 || float64(cnt)/float64(totalSamples) < 0.35 {
		return maskedTemplate{}
	}
	mean := sum / float64(cnt)
	var ss float64
	for i := 0; i < cnt; i++ {
		d := float64(vals[i]) - mean
		vals[i] = float32(d)
		ss += d * d
	}
	if ss/float64(cnt) < 2.2 {
		return maskedTemplate{}
	}
	return maskedTemplate{
		width:   grad.Width,
		height:  grad.Height,
		offsets: offsets,
		vals:    vals,
		stdSS:   ss,
		valid:   true,
	}
}

func znccMasked(target *GrayImage, mt maskedTemplate, ox, oy int) float64 {
	if !mt.valid || target == nil || ox < 0 || oy < 0 || ox+mt.width > target.Width || oy+mt.height > target.Height {
		return -1
	}
	n := float64(len(mt.offsets))
	baseOff := oy*target.Width + ox
	tw := target.Width
	mw := mt.width
	var sumI, sumI2, dot float64
	for i, off := range mt.offsets {
		ty := off / mw
		tx := off - ty*mw
		iv := float64(target.Pix[baseOff+ty*tw+tx])
		sumI += iv
		sumI2 += iv * iv
		dot += float64(mt.vals[i]) * iv
	}
	meanI := sumI / n
	varI := sumI2/n - meanI*meanI
	if varI < 1.8 {
		return -1
	}
	denom := math.Sqrt(mt.stdSS * varI * n)
	if denom <= 1e-6 {
		return -1
	}
	return dot / denom
}

// maskedLumaZNCCScreenToMap correlates screenTpl against mapImg at (ox, oy) while masking bright white
// FOV sectors/icons on the screenTpl side.
func maskedLumaZNCCScreenToMap(mapImg, screenTpl *GrayImage, ox, oy, step int, brightMap bool) float64 {
	if mapImg == nil || screenTpl == nil || ox < 0 || oy < 0 || ox+screenTpl.Width > mapImg.Width || oy+screenTpl.Height > mapImg.Height {
		return -1
	}
	if step < 1 {
		step = 1
	}
	whiteCutoff := uint8(236)
	if brightMap {
		whiteCutoff = 247
	}
	var sumM, sumM2, sumS, sumS2, sumMS float64
	var validCnt, totalCnt int
	for y := 0; y < screenTpl.Height; y += step {
		sRow := y * screenTpl.Width
		mRow := (oy + y) * mapImg.Width
		for x := 0; x < screenTpl.Width; x += step {
			totalCnt++
			sv := screenTpl.Pix[sRow+x]
			if sv >= whiteCutoff {
				continue
			}
			mv := float64(mapImg.Pix[mRow+ox+x])
			fsv := float64(sv)
			sumM += mv
			sumM2 += mv * mv
			sumS += fsv
			sumS2 += fsv * fsv
			sumMS += mv * fsv
			validCnt++
		}
	}
	if validCnt < 24 || totalCnt == 0 || float64(validCnt)/float64(totalCnt) < 0.35 {
		return -1
	}
	n := float64(validCnt)
	meanM := sumM / n
	meanS := sumS / n
	varM := sumM2/n - meanM*meanM
	varS := sumS2/n - meanS*meanS
	if varM < 4.0 || varS < 4.0 {
		return -1
	}
	cov := sumMS/n - meanM*meanS
	return cov / math.Sqrt(varM*varS)
}

type weightedMaskedTemplate struct {
	width   int
	height  int
	offsets []int
	vals    []float32
	weights []float32
	stdSS   float64
	sumW    float64
	valid   bool
}

func prepareWeightedMaskedTemplate(grad, rawGray *GrayImage, whiteCutoff uint8, brightMap bool, sampleStep int) weightedMaskedTemplate {
	if grad == nil || rawGray == nil || grad.Width != rawGray.Width || grad.Height != rawGray.Height {
		return weightedMaskedTemplate{}
	}
	if grad.Width < 8 || grad.Height < 8 {
		return weightedMaskedTemplate{}
	}
	if sampleStep < 1 {
		sampleStep = 1
	}

	// Compute mean and std of non-white pixels to detect translucent bright-yellow FOV cones
	var rSum, rSumSq float64
	var rCnt int
	for y := 1; y < grad.Height-1; y += sampleStep {
		rowOff := y * grad.Width
		for x := 1; x < grad.Width-1; x += sampleStep {
			rv := rawGray.Pix[rowOff+x]
			if rv >= whiteCutoff {
				continue
			}
			fr := float64(rv)
			rSum += fr
			rSumSq += fr * fr
			rCnt++
		}
	}
	if rCnt < 24 {
		return weightedMaskedTemplate{}
	}
	gMean := rSum / float64(rCnt)
	gVar := math.Max(0, rSumSq/float64(rCnt)-gMean*gMean)
	gStd := math.Sqrt(gVar)
	yellowCutoff := gMean + 1.15*gStd
	if yellowCutoff < 165.0 {
		yellowCutoff = 165.0
	}

	var offsets []int
	var vals []float32
	var weights []float32
	var wSum, wTotal float64
	var totalSamples int
	for y := 1; y < grad.Height-1; y += sampleStep {
		rowOff := y * grad.Width
		for x := 1; x < grad.Width-1; x += sampleStep {
			totalSamples++
			rv := rawGray.Pix[rowOff+x]
			if rv >= whiteCutoff {
				continue
			}
			w := 1.0
			if !brightMap && float64(rv) > yellowCutoff {
				w = 0.40
			}
			v := float64(grad.Pix[rowOff+x])
			offsets = append(offsets, rowOff+x)
			vals = append(vals, float32(v))
			weights = append(weights, float32(w))
			wSum += w * v
			wTotal += w
		}
	}
	cnt := len(vals)
	if cnt < 24 || wTotal <= 1e-6 || totalSamples == 0 || float64(cnt)/float64(totalSamples) < 0.35 {
		return weightedMaskedTemplate{}
	}
	mean := wSum / wTotal
	var ss float64
	for i := 0; i < cnt; i++ {
		d := float64(vals[i]) - mean
		vals[i] = float32(d * float64(weights[i]))
		ss += float64(weights[i]) * d * d
	}
	if ss/wTotal < 2.2 {
		return weightedMaskedTemplate{}
	}
	return weightedMaskedTemplate{
		width:   grad.Width,
		height:  grad.Height,
		offsets: offsets,
		vals:    vals,
		weights: weights,
		stdSS:   ss,
		sumW:    wTotal,
		valid:   true,
	}
}

func znccWeightedMasked(target *GrayImage, mt weightedMaskedTemplate, ox, oy int) float64 {
	if !mt.valid || target == nil || ox < 0 || oy < 0 || ox+mt.width > target.Width || oy+mt.height > target.Height {
		return -1
	}
	baseOff := oy*target.Width + ox
	tw := target.Width
	mw := mt.width
	var sumWI, sumWI2, dot float64
	for i, off := range mt.offsets {
		ty := off / mw
		tx := off - ty*mw
		iv := float64(target.Pix[baseOff+ty*tw+tx])
		w := float64(mt.weights[i])
		sumWI += w * iv
		sumWI2 += w * iv * iv
		dot += float64(mt.vals[i]) * iv
	}
	meanI := sumWI / mt.sumW
	varI := sumWI2/mt.sumW - meanI*meanI
	if varI < 1.8 {
		return -1
	}
	denom := math.Sqrt(mt.stdSS * varI * mt.sumW)
	if denom <= 1e-6 {
		return -1
	}
	return dot / denom
}

// highPassGray removes low-frequency illumination bias (such as translucent FOV sectors)
// using an O(1) integral-image box filter of radius r.
func highPassGray(src *GrayImage, r int) *GrayImage {
	if src == nil || src.Width < 4 || src.Height < 4 {
		return src
	}
	if r < 2 {
		r = 2
	}
	w, h := src.Width, src.Height
	ii := buildIntegralImages(src)
	pix := make([]uint8, w*h)
	for y := 0; y < h; y++ {
		y0 := maxInt(0, y-r)
		y1 := minInt(h-1, y+r)
		bh := y1 - y0 + 1
		rowOff := y * w
		for x := 0; x < w; x++ {
			x0 := maxInt(0, x-r)
			x1 := minInt(w-1, x+r)
			bw := x1 - x0 + 1
			sum, _ := ii.rectSums(x0, y0, bw, bh)
			mean := float64(sum) / float64(bw*bh)
			hp := 128.0 + (float64(src.Pix[rowOff+x]) - mean)
			if hp < 0 {
				hp = 0
			} else if hp > 255 {
				hp = 255
			}
			pix[rowOff+x] = uint8(hp + 0.5)
		}
	}
	return &GrayImage{Width: w, Height: h, Pix: pix}
}

// localNormalizedLumaZNCCScreenToMap correlates high-pass normalized luminance while masking
// bright white pixels and down-weighting bright yellow translucent FOV sectors.
func localNormalizedLumaZNCCScreenToMap(mapHP, screenHP, screenRaw *GrayImage, ox, oy, step int, brightMap bool) float64 {
	if mapHP == nil || screenHP == nil || screenRaw == nil ||
		ox < 0 || oy < 0 || ox+screenHP.Width > mapHP.Width || oy+screenHP.Height > mapHP.Height {
		return -1
	}
	if step < 1 {
		step = 1
	}
	whiteCutoff := uint8(236)
	if brightMap {
		whiteCutoff = 247
	}
	var sumWM, sumWM2, sumWS, sumWS2, sumWMS, sumW float64
	var validCnt, totalCnt int
	for y := 0; y < screenHP.Height; y += step {
		sRow := y * screenHP.Width
		mRow := (oy + y) * mapHP.Width
		for x := 0; x < screenHP.Width; x += step {
			totalCnt++
			rawV := screenRaw.Pix[sRow+x]
			if rawV >= whiteCutoff {
				continue
			}
			w := 1.0
			if !brightMap && rawV >= 195 {
				w = 0.45
			}
			mv := float64(mapHP.Pix[mRow+ox+x])
			sv := float64(screenHP.Pix[sRow+x])
			sumWM += w * mv
			sumWM2 += w * mv * mv
			sumWS += w * sv
			sumWS2 += w * sv * sv
			sumWMS += w * mv * sv
			sumW += w
			validCnt++
		}
	}
	if validCnt < 24 || sumW <= 1e-6 || totalCnt == 0 || float64(validCnt)/float64(totalCnt) < 0.35 {
		return -1
	}
	meanM := sumWM / sumW
	meanS := sumWS / sumW
	varM := sumWM2/sumW - meanM*meanM
	varS := sumWS2/sumW - meanS*meanS
	if varM < 3.0 || varS < 3.0 {
		return -1
	}
	cov := sumWMS/sumW - meanM*meanS
	return cov / math.Sqrt(varM*varS)
}

type croppedMatchResult struct {
	boxRect     ScreenRect
	projMapRect ScreenRect
	cropRect    [4]float64
	cropFrac    float64
	fusedScore  float64
	secondBest  float64
	threshold   float64
	edgeScore   float64
	lumaScore   float64
	frameScore  float64
	matched     bool
}

// matchCroppedMinimapInBoxes runs Stage 3 multi-scale sub-window matching inside map.img
// for candidate native minimap outer boxes when full-frame 1:1 matching fails.
func matchCroppedMinimapInBoxes(
	candGray *GrayImage,
	candOriginX, candOriginY int,
	mapGray *GrayImage,
	tplProf mapTemplateProfile,
	boxes []refinedFrameBox,
	opts AutoAlignOptions,
) (croppedMatchResult, bool) {
	if candGray == nil || mapGray == nil || len(boxes) == 0 {
		return croppedMatchResult{}, false
	}

	var validBoxes []refinedFrameBox
	for _, b := range boxes {
		bw := int(b.rect.Right - b.rect.Left)
		bh := int(b.rect.Bottom - b.rect.Top)
		if b.frameScore >= 0.34 && bw >= 96 && bh >= 96 {
			validBoxes = append(validBoxes, b)
		}
	}
	if len(validBoxes) == 0 {
		return croppedMatchResult{}, false
	}
	if len(validBoxes) > 3 {
		validBoxes = validBoxes[:3]
	}

	const innerMargin = 0.08
	const innerSpan = 1.0 - 2.0*innerMargin // 0.84
	whiteCutoff := uint8(234)
	if tplProf.brightMap {
		whiteCutoff = 246
	}

	const coarseM = 180
	mapCoarse := resizeGrayBilinear(mapGray, coarseM, coarseM)
	mapCoarseGrad := computeSobelEdgeMapAdaptive(mapCoarse, false, tplProf.brightMap)
	mapCoarseHP := highPassGray(mapCoarse, 9)

	// Build Stage 3 frac search grid: [0.26, 0.90], prioritizing 7*gridStep/worldSpan if available
	var priorFrac float64
	if opts.GridStepMeters > 0 && opts.WorldSpanMeters > 0 {
		pf := (7.0 * opts.GridStepMeters) / opts.WorldSpanMeters
		if pf >= 0.25 && pf <= 0.92 {
			priorFrac = pf
		}
	}
	var fracList []float64
	if priorFrac > 0 {
		fracList = append(fracList, priorFrac)
	}
	addFrac := func(f float64) {
		if priorFrac > 0 && math.Abs(f-priorFrac) < 0.008 {
			return
		}
		fracList = append(fracList, f)
	}
	for frac := 0.26; frac < 0.455; frac += 0.03 {
		addFrac(frac)
	}
	for frac := 0.46; frac <= 0.91; frac += 0.04 {
		addFrac(frac)
	}

	type cropPeak struct {
		boxIdx  int
		frac    float64
		iu0     float64
		iv0     float64
		score   float64
		isPrior bool
	}
	var allPeaks []cropPeak
	var bgPeaks []cropPeak
	bestAny := croppedMatchResult{}

	for bIdx, b := range validBoxes {
		bx := int(b.rect.Left) - candOriginX
		by := int(b.rect.Top) - candOriginY
		bw := int(b.rect.Right - b.rect.Left)
		bh := int(b.rect.Bottom - b.rect.Top)
		inX := clampIntRange(bx+int(math.Round(float64(bw)*innerMargin)), 0, candGray.Width-24)
		inY := clampIntRange(by+int(math.Round(float64(bh)*innerMargin)), 0, candGray.Height-24)
		inW := clampIntRange(int(math.Round(float64(bw)*innerSpan)), 24, candGray.Width-inX)
		inH := clampIntRange(int(math.Round(float64(bh)*innerSpan)), 24, candGray.Height-inY)
		boxInner := cropGray(candGray, inX, inY, inW, inH)
		if boxInner.Width < 24 || boxInner.Height < 24 {
			continue
		}

		for fIdx, frac := range fracList {
			isPrior := priorFrac > 0 && fIdx == 0
			tW := int(math.Round(float64(coarseM) * frac * innerSpan))
			tH := int(math.Round(float64(coarseM) * frac * innerSpan))
			if tW < 18 || tH < 18 || tW >= coarseM || tH >= coarseM {
				continue
			}
			boxScaled := resizeGrayBilinear(boxInner, tW, tH)
			boxGrad := computeSobelEdgeMapNoGrid(boxScaled, true, tplProf.brightMap, innerMargin)
			mt := prepareWeightedMaskedTemplate(boxGrad, boxScaled, whiteCutoff, tplProf.brightMap, maxInt(1, tW/22))

			bestSc := -1.0
			bestX, bestY := 0, 0
			secSc := -1.0
			secX, secY := 0, 0
			stride := 2
			if mt.valid {
				for y := 0; y <= coarseM-tH; y += stride {
					for x := 0; x <= coarseM-tW; x += stride {
						sc := znccWeightedMasked(mapCoarseGrad, mt, x, y)
						if sc > bestSc {
							if bestSc > 0.08 && math.Hypot(float64(x-bestX), float64(y-bestY)) > float64(coarseM)*0.16 && bestSc > secSc {
								secSc, secX, secY = bestSc, bestX, bestY
							}
							bestSc = sc
							bestX, bestY = x, y
						} else if sc > secSc && math.Hypot(float64(x-bestX), float64(y-bestY)) > float64(coarseM)*0.16 {
							secSc, secX, secY = sc, x, y
						}
					}
				}
			}
			if tplProf.lowTexture || bestSc < 0.22 {
				boxHP := highPassGray(boxScaled, clampIntRange(tW/8, 3, 12))
				lStep := maxInt(2, tW/18)
				for y := 0; y <= coarseM-tH; y += 3 {
					for x := 0; x <= coarseM-tW; x += 3 {
						lsc := localNormalizedLumaZNCCScreenToMap(mapCoarseHP, boxHP, boxScaled, x, y, lStep, tplProf.brightMap)
						if tplProf.lowTexture {
							lscRaw := maskedLumaZNCCScreenToMap(mapCoarse, boxScaled, x, y, lStep, tplProf.brightMap)
							if lscRaw > lsc {
								lsc = lscRaw
							}
						}
						if lsc*0.78 > bestSc {
							bestSc = lsc * 0.78
							bestX, bestY = x, y
						}
					}
				}
			}
			if secSc > 0.08 {
				bgPeaks = append(bgPeaks, cropPeak{
					boxIdx: bIdx,
					frac:   frac,
					iu0:    float64(secX) / float64(coarseM),
					iv0:    float64(secY) / float64(coarseM),
					score:  secSc,
				})
			}
			if bestSc > 0.12 {
				if mt.valid {
					for dy := -1; dy <= 1; dy++ {
						for dx := -1; dx <= 1; dx++ {
							nx, ny := bestX+dx, bestY+dy
							if nx >= 0 && ny >= 0 && nx+tW <= coarseM && ny+tH <= coarseM {
								sc := znccWeightedMasked(mapCoarseGrad, mt, nx, ny)
								if sc > bestSc {
									bestSc = sc
									bestX, bestY = nx, ny
								}
							}
						}
					}
				}
				allPeaks = append(allPeaks, cropPeak{
					boxIdx:  bIdx,
					frac:    frac,
					iu0:     float64(bestX) / float64(coarseM),
					iv0:     float64(bestY) / float64(coarseM),
					score:   bestSc,
					isPrior: isPrior,
				})
			}
		}
	}

	if len(allPeaks) == 0 {
		return bestAny, false
	}

	for i := 0; i < len(allPeaks); i++ {
		for j := i + 1; j < len(allPeaks); j++ {
			if allPeaks[j].score > allPeaks[i].score {
				allPeaks[i], allPeaks[j] = allPeaks[j], allPeaks[i]
			}
		}
	}

	var topPeaks []cropPeak
	topPeaks = append(topPeaks, allPeaks[0])
	for i := 1; i < len(allPeaks); i++ {
		p := allPeaks[i]
		distinct := true
		for _, tp := range topPeaks {
			if math.Hypot(p.iu0-tp.iu0, p.iv0-tp.iv0) <= 0.14 && math.Abs(p.frac-tp.frac) <= 0.08 {
				distinct = false
				break
			}
		}
		if distinct {
			topPeaks = append(topPeaks, p)
			if len(topPeaks) >= 3 {
				break
			}
		}
	}
	// Ensure grid-step prior peak is included if it has meaningful signal
	if priorFrac > 0 {
		hasPrior := false
		for _, tp := range topPeaks {
			if tp.isPrior {
				hasPrior = true
				break
			}
		}
		if !hasPrior {
			for _, p := range allPeaks {
				if p.isPrior && p.score >= 0.12 {
					topPeaks = append(topPeaks, p)
					break
				}
			}
		}
	}

	const fineM = 384
	mapFine := resizeGrayBilinear(mapGray, fineM, fineM)
	mapFineGrad := computeSobelEdgeMapAdaptive(mapFine, false, tplProf.brightMap)
	mapFineHP := highPassGray(mapFine, 14)

	bestFine := cropPeak{score: -1}
	for _, pk := range topPeaks {
		b := validBoxes[pk.boxIdx]
		bx := int(b.rect.Left) - candOriginX
		by := int(b.rect.Top) - candOriginY
		bw := int(b.rect.Right - b.rect.Left)
		bh := int(b.rect.Bottom - b.rect.Top)
		inX := clampIntRange(bx+int(math.Round(float64(bw)*innerMargin)), 0, candGray.Width-24)
		inY := clampIntRange(by+int(math.Round(float64(bh)*innerMargin)), 0, candGray.Height-24)
		inW := clampIntRange(int(math.Round(float64(bw)*innerSpan)), 24, candGray.Width-inX)
		inH := clampIntRange(int(math.Round(float64(bh)*innerSpan)), 24, candGray.Height-inY)
		boxInner := cropGray(candGray, inX, inY, inW, inH)

		for df := -0.042; df <= 0.043; df += 0.006 {
			frac := pk.frac + df
			if frac < 0.24 || frac > 0.94 {
				continue
			}
			tW := int(math.Round(float64(fineM) * frac * innerSpan))
			tH := int(math.Round(float64(fineM) * frac * innerSpan))
			if tW < 32 || tH < 32 || tW >= fineM || tH >= fineM {
				continue
			}
			boxScaled := resizeGrayBilinear(boxInner, tW, tH)
			boxGrad := computeSobelEdgeMapNoGrid(boxScaled, true, tplProf.brightMap, innerMargin)
			mt := prepareWeightedMaskedTemplate(boxGrad, boxScaled, whiteCutoff, tplProf.brightMap, maxInt(1, tW/48))
			if !mt.valid && !tplProf.lowTexture {
				continue
			}

			var boxHP *GrayImage
			if tplProf.lowTexture {
				boxHP = highPassGray(boxScaled, clampIntRange(tW/8, 4, 18))
			}
			cx0 := int(math.Round(pk.iu0 * float64(fineM)))
			cy0 := int(math.Round(pk.iv0 * float64(fineM)))
			for dy := -7; dy <= 7; dy += 2 {
				ny := cy0 + dy
				if ny < 0 || ny+tH > fineM {
					continue
				}
				for dx := -7; dx <= 7; dx += 2 {
					nx := cx0 + dx
					if nx < 0 || nx+tW > fineM {
						continue
					}
					sc := -1.0
					if mt.valid {
						sc = znccWeightedMasked(mapFineGrad, mt, nx, ny)
					}
					if tplProf.lowTexture && boxHP != nil {
						lsc := math.Max(
							maskedLumaZNCCScreenToMap(mapFine, boxScaled, nx, ny, maxInt(2, tW/28), tplProf.brightMap),
							localNormalizedLumaZNCCScreenToMap(mapFineHP, boxHP, boxScaled, nx, ny, maxInt(2, tW/28), tplProf.brightMap),
						)
						if lsc > 0 {
							sc = math.Max(sc, 0.50*math.Max(0, sc)+0.50*lsc)
						}
					}
					if sc > bestFine.score {
						bestFine = cropPeak{
							boxIdx: pk.boxIdx,
							frac:   frac,
							iu0:    float64(nx) / float64(fineM),
							iv0:    float64(ny) / float64(fineM),
							score:  sc,
						}
					}
				}
			}
		}
	}

	if bestFine.score < 0 {
		return bestAny, false
	}

	// Ultra-fine convergence on 640x640 (or native mapGray if smaller)
	hiM := minInt(640, minInt(mapGray.Width, mapGray.Height))
	if hiM < 256 {
		hiM = minInt(mapGray.Width, mapGray.Height)
	}
	mapHi := resizeGrayBilinear(mapGray, hiM, hiM)
	mapHiGrad := computeSobelEdgeMapAdaptive(mapHi, false, tplProf.brightMap)
	mapHiHP := highPassGray(mapHi, 18)

	bWin := validBoxes[bestFine.boxIdx]
	bx := int(bWin.rect.Left) - candOriginX
	by := int(bWin.rect.Top) - candOriginY
	bw := int(bWin.rect.Right - bWin.rect.Left)
	bh := int(bWin.rect.Bottom - bWin.rect.Top)
	inX := clampIntRange(bx+int(math.Round(float64(bw)*innerMargin)), 0, candGray.Width-24)
	inY := clampIntRange(by+int(math.Round(float64(bh)*innerMargin)), 0, candGray.Height-24)
	inW := clampIntRange(int(math.Round(float64(bw)*innerSpan)), 24, candGray.Width-inX)
	inH := clampIntRange(int(math.Round(float64(bh)*innerSpan)), 24, candGray.Height-inY)
	boxInner := cropGray(candGray, inX, inY, inW, inH)

	bestHi := bestFine
	bestHi.score = -1
	for df := -0.008; df <= 0.0085; df += 0.002 {
		frac := bestFine.frac + df
		if frac < 0.24 || frac > 0.94 {
			continue
		}
		tW := int(math.Round(float64(hiM) * frac * innerSpan))
		tH := int(math.Round(float64(hiM) * frac * innerSpan))
		if tW < 32 || tH < 32 || tW >= hiM || tH >= hiM {
			continue
		}
		boxScaled := resizeGrayBilinear(boxInner, tW, tH)
		boxGrad := computeSobelEdgeMapNoGrid(boxScaled, true, tplProf.brightMap, innerMargin)
		mt := prepareWeightedMaskedTemplate(boxGrad, boxScaled, whiteCutoff, tplProf.brightMap, maxInt(1, tW/72))
		if !mt.valid && !tplProf.lowTexture {
			continue
		}
		var boxHP *GrayImage
		if tplProf.lowTexture {
			boxHP = highPassGray(boxScaled, clampIntRange(tW/8, 4, 18))
		}
		cx0 := int(math.Round(bestFine.iu0 * float64(hiM)))
		cy0 := int(math.Round(bestFine.iv0 * float64(hiM)))
		for dy := -5; dy <= 5; dy++ {
			ny := cy0 + dy
			if ny < 0 || ny+tH > hiM {
				continue
			}
			for dx := -5; dx <= 5; dx++ {
				nx := cx0 + dx
				if nx < 0 || nx+tW > hiM {
					continue
				}
				sc := -1.0
				if mt.valid {
					sc = znccWeightedMasked(mapHiGrad, mt, nx, ny)
				}
				if tplProf.lowTexture && boxHP != nil {
					lsc := math.Max(
						maskedLumaZNCCScreenToMap(mapHi, boxScaled, nx, ny, maxInt(2, tW/32), tplProf.brightMap),
						localNormalizedLumaZNCCScreenToMap(mapHiHP, boxHP, boxScaled, nx, ny, maxInt(2, tW/32), tplProf.brightMap),
					)
					if lsc > 0 {
						sc = math.Max(sc, 0.50*math.Max(0, sc)+0.50*lsc)
					}
				}
				if sc > bestHi.score {
					bestHi = cropPeak{
						boxIdx: bestFine.boxIdx,
						frac:   frac,
						iu0:    float64(nx) / float64(hiM),
						iv0:    float64(ny) / float64(hiM),
						score:  sc,
					}
				}
			}
		}
	}
	if bestHi.score < 0 {
		bestHi = bestFine
	}

	// Evaluate final edge & luma scores (including high-pass local-normalized luma robust to bright-yellow FOV)
	tW := int(math.Round(float64(hiM) * bestHi.frac * innerSpan))
	tH := int(math.Round(float64(hiM) * bestHi.frac * innerSpan))
	hx := clampIntRange(int(math.Round(bestHi.iu0*float64(hiM))), 0, hiM-tW)
	hy := clampIntRange(int(math.Round(bestHi.iv0*float64(hiM))), 0, hiM-tH)
	boxScaled := resizeGrayBilinear(boxInner, tW, tH)
	boxGrad := computeSobelEdgeMapNoGrid(boxScaled, true, tplProf.brightMap, innerMargin)
	mtFinal := prepareWeightedMaskedTemplate(boxGrad, boxScaled, whiteCutoff, tplProf.brightMap, maxInt(1, tW/72))
	cropEdgeScore := 0.0
	if mtFinal.valid {
		if sc := znccWeightedMasked(mapHiGrad, mtFinal, hx, hy); sc > 0 {
			cropEdgeScore = sc
		}
	}
	cropLumaScore := 0.0
	if lsc := maskedLumaZNCCScreenToMap(mapHi, boxScaled, hx, hy, maxInt(2, tW/32), tplProf.brightMap); lsc > cropLumaScore {
		cropLumaScore = lsc
	}
	boxHPFinal := highPassGray(boxScaled, clampIntRange(tW/8, 4, 18))
	if lscHP := localNormalizedLumaZNCCScreenToMap(mapHiHP, boxHPFinal, boxScaled, hx, hy, maxInt(2, tW/32), tplProf.brightMap); lscHP > cropLumaScore {
		cropLumaScore = lscHP
	}

	secondBest := 0.0
	for _, p := range allPeaks {
		if math.Hypot(p.iu0-bestHi.iu0, p.iv0-bestHi.iv0) > 0.16 && p.score > secondBest {
			secondBest = p.score
		}
	}
	for _, p := range bgPeaks {
		if math.Hypot(p.iu0-bestHi.iu0, p.iv0-bestHi.iv0) > 0.16 && p.score > secondBest {
			secondBest = p.score
		}
	}

	cropInternalBest := math.Max(cropEdgeScore, cropLumaScore)
	var cropFused float64
	if tplProf.lowTexture {
		cropFused = math.Max(cropEdgeScore, 0.50*cropEdgeScore+0.50*cropLumaScore)
	} else {
		cropFused = math.Max(cropEdgeScore, 0.72*cropEdgeScore+0.28*cropLumaScore)
	}
	if bWin.frameScore >= 0.42 && cropInternalBest >= 0.22 {
		bonus := math.Min(0.06, (bWin.frameScore-0.40)*0.18)
		if bonus > 0 {
			cropFused = math.Min(1.0, cropFused+bonus)
		}
	}

	cropThreshold := 0.34
	minInternalGate := 0.24
	psr := cropFused / math.Max(0.05, secondBest)
	if tplProf.lowTexture {
		if cropInternalBest >= 0.24 && (secondBest == 0 || (cropFused-secondBest) >= 0.07 || psr >= 1.35) {
			cropThreshold = 0.28
		}
	} else if bWin.frameScore >= 0.45 && cropEdgeScore >= 0.20 && cropLumaScore >= 0.18 && cropInternalBest >= 0.22 {
		// PSR joint acceptance: Stage 0 high-confidence outer box + consistent edge & luma + clear peak separation
		if secondBest == 0 || (psr >= 1.45 && (cropFused-secondBest) >= 0.08) {
			cropThreshold = 0.27
			minInternalGate = 0.22
		}
	}

	u0 := bestHi.iu0 - bestHi.frac*innerMargin
	v0 := bestHi.iv0 - bestHi.frac*innerMargin
	u1 := u0 + bestHi.frac
	v1 := v0 + bestHi.frac

	mapPhysW := float64(bw) / bestHi.frac
	mapPhysH := float64(bh) / bestHi.frac
	mapPhysL := float64(bWin.rect.Left) - u0*mapPhysW
	mapPhysT := float64(bWin.rect.Top) - v0*mapPhysH
	projMapRect := ScreenRect{
		Left:   int32(math.Round(mapPhysL)),
		Top:    int32(math.Round(mapPhysT)),
		Right:  int32(math.Round(mapPhysL + mapPhysW)),
		Bottom: int32(math.Round(mapPhysT + mapPhysH)),
	}

	ambiguous := secondBest > 0 && cropFused < 0.45 && (cropFused-secondBest) < 0.055
	boundsValid := u0 >= -0.04 && v0 >= -0.04 && u1 <= 1.04 && v1 <= 1.04
	matched := cropInternalBest >= minInternalGate && cropFused >= cropThreshold && !ambiguous && boundsValid

	round4 := func(x float64) float64 { return math.Round(x*10000) / 10000 }
	res := croppedMatchResult{
		boxRect:     bWin.rect,
		projMapRect: projMapRect,
		cropRect:    [4]float64{round4(u0), round4(v0), round4(u1), round4(v1)},
		cropFrac:    round4(bestHi.frac),
		fusedScore:  cropFused,
		secondBest:  secondBest,
		threshold:   cropThreshold,
		edgeScore:   cropEdgeScore,
		lumaScore:   cropLumaScore,
		frameScore:  bWin.frameScore,
		matched:     matched,
	}
	return res, matched
}

// detectMinimapFrameCandidates locates strong rectangular outer box edges anchored near the target corner ROI
// ("bottom-right" or "top-right") using local band projections, NMS edge picking, 7x7 grid periodicity, and containment suppression.
func detectMinimapFrameCandidates(
	candCoarse *GrayImage,
	coarseDown int,
	monW, monH int,
	aspect, minMapW, maxMapW float64,
	corner string,
) []frameCandidate {
	if candCoarse == nil || candCoarse.Width < 48 || candCoarse.Height < 48 {
		return nil
	}
	isTopRight := NormalizeMinimapAnchor(corner, MinimapAnchorBottomRight) == MinimapAnchorTopRight
	w, h := candCoarse.Width, candCoarse.Height
	minW := maxInt(16, int(math.Floor(minMapW/float64(coarseDown))))
	maxW := minInt(w-4, int(math.Ceil(maxMapW/float64(coarseDown))))
	if maxW <= minW {
		return nil
	}

	maxMarginR := maxInt(10, int(math.Ceil(float64(monW)*0.08/float64(coarseDown))))
	maxMarginV := maxInt(10, int(math.Ceil(float64(monH)*0.10/float64(coarseDown))))
	if maxMarginR > w/3 {
		maxMarginR = w / 3
	}
	if maxMarginV > h/3 {
		maxMarginV = h / 3
	}

	// Local band projection near the target corner minimap region avoids diluting borders across the full ROI.
	bandTop := 2
	bandBottom := h - 2
	if isTopRight {
		bandBottom = minInt(h-2, maxW+maxMarginV+4)
	} else {
		bandTop = maxInt(2, h-maxW-maxMarginV-4)
	}
	bandLeft := maxInt(2, w-maxW-maxMarginR-4)
	colDenom := float64(maxInt(1, bandBottom-bandTop))
	rowDenom := float64(maxInt(1, w-2-bandLeft))

	colEdge := make([]float64, w)
	rowEdge := make([]float64, h)
	for y := bandTop; y < bandBottom; y++ {
		off := y * w
		for x := 2; x < w-2; x++ {
			gx := int(candCoarse.Pix[off+x+1]) - int(candCoarse.Pix[off+x-1])
			if gx < 0 {
				gx = -gx
			}
			colEdge[x] += float64(gx)
		}
	}
	for y := 2; y < h-2; y++ {
		off := y * w
		for x := bandLeft; x < w-2; x++ {
			gy := int(candCoarse.Pix[off+w+x]) - int(candCoarse.Pix[off-w+x])
			if gy < 0 {
				gy = -gy
			}
			rowEdge[y] += float64(gy)
		}
	}
	for x := range colEdge {
		colEdge[x] /= colDenom
	}
	for y := range rowEdge {
		rowEdge[y] /= rowDenom
	}

	rightEdgeMinX := maxInt(minW+4, w-1-maxMarginR)
	rightCols := pickTopEdgeIndices(colEdge, rightEdgeMinX, w-2, 12, 3.2, 2)
	leftCols := pickTopEdgeIndices(colEdge, 2, w-2-minW, 32, 3.2, 2)
	var topRows, botRows []int
	var botEdgeMinY, topEdgeMaxY int
	if isTopRight {
		topEdgeMaxY = minInt(h-2-minW, maxMarginV+2)
		topRows = pickTopEdgeIndices(rowEdge, 2, topEdgeMaxY, 12, 3.2, 2)
		botRows = pickTopEdgeIndices(rowEdge, minW+2, h-2, 32, 3.2, 2)
	} else {
		botEdgeMinY = maxInt(minW+4, h-1-maxMarginV)
		botRows = pickTopEdgeIndices(rowEdge, botEdgeMinY, h-2, 12, 3.2, 2)
		topRows = pickTopEdgeIndices(rowEdge, 2, h-2-minW, 32, 3.2, 2)
	}
	if len(rightCols) == 0 || len(botRows) == 0 || len(leftCols) == 0 || len(topRows) == 0 {
		return nil
	}

	evalBorderAndGrid := func(xL, xR, yT, yB int) (float64, float64) {
		boxW := xR - xL
		boxH := yB - yT
		if boxW < minW || boxH < minW {
			return 0, 0
		}
		var hit, total int
		stepX := maxInt(1, boxW/28)
		for x := xL + 2; x <= xR-2; x += stepX {
			bestT := 0
			bestB := 0
			for dy := -1; dy <= 1; dy++ {
				if yT+dy >= 1 && yT+dy < h-1 {
					d := int(candCoarse.Pix[(yT+dy+1)*w+x]) - int(candCoarse.Pix[(yT+dy-1)*w+x])
					if d < 0 {
						d = -d
					}
					if d > bestT {
						bestT = d
					}
				}
				if yB+dy >= 1 && yB+dy < h-1 {
					d := int(candCoarse.Pix[(yB+dy+1)*w+x]) - int(candCoarse.Pix[(yB+dy-1)*w+x])
					if d < 0 {
						d = -d
					}
					if d > bestB {
						bestB = d
					}
				}
			}
			if bestT >= 10 {
				hit++
			}
			if bestB >= 10 {
				hit++
			}
			total += 2
		}
		stepY := maxInt(1, boxH/28)
		for y := yT + 2; y <= yB-2; y += stepY {
			bestL := 0
			bestR := 0
			for dx := -1; dx <= 1; dx++ {
				if xL+dx >= 1 && xL+dx < w-1 {
					d := int(candCoarse.Pix[y*w+xL+dx+1]) - int(candCoarse.Pix[y*w+xL+dx-1])
					if d < 0 {
						d = -d
					}
					if d > bestL {
						bestL = d
					}
				}
				if xR+dx >= 1 && xR+dx < w-1 {
					d := int(candCoarse.Pix[y*w+xR+dx+1]) - int(candCoarse.Pix[y*w+xR+dx-1])
					if d < 0 {
						d = -d
					}
					if d > bestR {
						bestR = d
					}
				}
			}
			if bestL >= 10 {
				hit++
			}
			if bestR >= 10 {
				hit++
			}
			total += 2
		}
		if total == 0 {
			return 0, 0
		}
		borderScore := float64(hit) / float64(total)

		bestGrid := 0.0
		gStep := maxInt(2, boxW/24)
		for n := 6; n <= 9; n++ {
			var gHit, gTot int
			for k := 1; k < n; k++ {
				gx := xL + (boxW*k)/n
				gy := yT + (boxH*k)/n
				if gx >= 2 && gx < w-2 {
					for y := yT + 3; y <= yB-3; y += gStep {
						d := int(candCoarse.Pix[y*w+gx+1]) - int(candCoarse.Pix[y*w+gx-1])
						if d < 0 {
							d = -d
						}
						gTot++
						if d >= 7 {
							gHit++
						}
					}
				}
				if gy >= 2 && gy < h-2 {
					for x := xL + 3; x <= xR-3; x += gStep {
						d := int(candCoarse.Pix[(gy+1)*w+x]) - int(candCoarse.Pix[(gy-1)*w+x])
						if d < 0 {
							d = -d
						}
						gTot++
						if d >= 7 {
							gHit++
						}
					}
				}
			}
			if gTot > 0 {
				sc := float64(gHit) / float64(gTot)
				if n == 7 {
					sc = math.Min(1.0, sc+0.04)
				}
				if sc > bestGrid {
					bestGrid = sc
				}
			}
		}
		return borderScore, bestGrid
	}

	var out []frameCandidate
	seenBox := make(map[int]struct{})
	tryBox := func(xL, xR, yT, yB int) {
		boxW := xR - xL
		boxH := yB - yT
		if boxW < minW || boxW > maxW || xL < 1 || yT < 1 || xR >= w-1 || yB >= h-1 {
			return
		}
		if xR < rightEdgeMinX {
			return
		}
		if isTopRight {
			if yT > topEdgeMaxY {
				return
			}
		} else {
			if yB < botEdgeMinY {
				return
			}
		}
		key := ((xL >> 1) << 24) | ((yT >> 1) << 16) | ((boxW >> 1) << 8) | (boxH >> 1)
		if _, ok := seenBox[key]; ok {
			return
		}
		seenBox[key] = struct{}{}

		borderScore, gridScore := evalBorderAndGrid(xL, xR, yT, yB)
		if borderScore < 0.42 {
			return
		}
		marginR := float64(w - 1 - xR)
		anchorR := math.Max(0, 1.0-marginR/math.Max(1.0, float64(maxMarginR)))
		var anchorV float64
		if isTopRight {
			marginT := float64(yT)
			anchorV = math.Max(0, 1.0-marginT/math.Max(1.0, float64(maxMarginV)))
		} else {
			marginB := float64(h - 1 - yB)
			anchorV = math.Max(0, 1.0-marginB/math.Max(1.0, float64(maxMarginV)))
		}
		anchorScore := 0.5*anchorR + 0.5*anchorV

		physW := float64(boxW * coarseDown)
		sizeRatio := physW / math.Max(1.0, float64(monH))
		sizeBonus := 0.02 * math.Max(0, math.Min(1.0, (sizeRatio-0.24)/0.25))
		combined := 0.62*borderScore + 0.22*gridScore + 0.14*anchorScore + sizeBonus

		out = append(out, frameCandidate{
			fullX:       float64(xL * coarseDown),
			fullY:       float64(yT * coarseDown),
			fullMapW:    physW,
			borderScore: borderScore,
			gridScore:   gridScore,
			anchorScore: anchorScore,
			score:       combined,
		})
	}

	for _, xL := range leftCols {
		for _, xR := range rightCols {
			boxW := xR - xL
			if boxW < minW || boxW > maxW {
				continue
			}
			boxH := int(math.Round(float64(boxW) * aspect))
			if boxH < minW || boxH >= h-3 {
				continue
			}
			for _, yB := range botRows {
				tryBox(xL, xR, yB-boxH, yB)
			}
			for _, yT := range topRows {
				tryBox(xL, xR, yT, yT+boxH)
			}
		}
	}
	if len(out) == 0 {
		return nil
	}

	for i := 0; i < len(out); i++ {
		for j := i + 1; j < len(out); j++ {
			if out[j].score > out[i].score {
				out[i], out[j] = out[j], out[i]
			}
		}
	}

	// Containment suppression: only a genuinely strong outer frame suppresses smaller internal sub-grids.
	suppressed := make([]bool, len(out))
	for i := 0; i < len(out); i++ {
		if suppressed[i] {
			continue
		}
		bi := out[i]
		if bi.borderScore < 0.65 {
			continue
		}
		biR := bi.fullX + bi.fullMapW
		biB := bi.fullY + bi.fullMapW*aspect
		for j := 0; j < len(out); j++ {
			if i == j || suppressed[j] {
				continue
			}
			bj := out[j]
			if bi.fullMapW >= bj.fullMapW*1.30 && bi.borderScore >= bj.borderScore-0.05 {
				bjR := bj.fullX + bj.fullMapW
				bjB := bj.fullY + bj.fullMapW*aspect
				pad := float64(coarseDown * 3)
				if bj.fullX >= bi.fullX-pad && bj.fullY >= bi.fullY-pad && bjR <= biR+pad && bjB <= biB+pad {
					suppressed[j] = true
				}
			}
		}
	}

	var dedup []frameCandidate
	for i, c := range out {
		if suppressed[i] {
			continue
		}
		distinct := true
		for _, kept := range dedup {
			if math.Hypot(c.fullX-kept.fullX, c.fullY-kept.fullY) <= kept.fullMapW*0.18 &&
				math.Abs(c.fullMapW-kept.fullMapW) <= kept.fullMapW*0.18 {
				distinct = false
				break
			}
		}
		if distinct {
			dedup = append(dedup, c)
			if len(dedup) >= 6 {
				break
			}
		}
	}
	return dedup
}

func pickTopEdgeIndices(scores []float64, lo, hi, limit int, minVal float64, minGap int) []int {
	type idxVal struct {
		idx int
		val float64
	}
	if lo < 0 {
		lo = 0
	}
	if hi >= len(scores) {
		hi = len(scores) - 1
	}
	var cands []idxVal
	for i := lo; i <= hi; i++ {
		if scores[i] >= minVal {
			cands = append(cands, idxVal{idx: i, val: scores[i]})
		}
	}
	for i := 0; i < len(cands); i++ {
		for j := i + 1; j < len(cands); j++ {
			if cands[j].val > cands[i].val {
				cands[i], cands[j] = cands[j], cands[i]
			}
		}
	}
	out := make([]int, 0, limit)
	for _, c := range cands {
		tooClose := false
		for _, picked := range out {
			diff := c.idx - picked
			if diff < 0 {
				diff = -diff
			}
			if diff <= minGap {
				tooClose = true
				break
			}
		}
		if tooClose {
			continue
		}
		out = append(out, c.idx)
		if len(out) >= limit {
			break
		}
	}
	return out
}

// refineFrameRectFullRes snaps a coarse Stage 0 frame candidate to exact +/-1..2px borders
// on the full-resolution capture and computes its full-resolution frame+grid score.
func refineFrameRectFullRes(candGray *GrayImage, candOriginX, candOriginY int, fc frameCandidate, aspect float64, coarseDown int, corner string) (ScreenRect, float64) {
	if candGray == nil || candGray.Width < 64 || candGray.Height < 64 {
		return ScreenRect{}, 0
	}
	w, h := candGray.Width, candGray.Height
	estL := clampIntRange(int(math.Round(fc.fullX)), 2, w-32)
	estT := clampIntRange(int(math.Round(fc.fullY)), 2, h-32)
	estR := clampIntRange(int(math.Round(fc.fullX+fc.fullMapW)), estL+32, w-3)
	estB := clampIntRange(int(math.Round(fc.fullY+fc.fullMapW*aspect)), estT+32, h-3)

	scanR := coarseDown + 3
	stepX := maxInt(2, (estR-estL)/80)
	stepY := maxInt(2, (estB-estT)/80)

	bestHLine := func(estY, x0, x1 int) int {
		bestY := estY
		bestSum := -1
		for yy := maxInt(2, estY-scanR); yy <= minInt(h-3, estY+scanR); yy++ {
			sum := 0
			for x := maxInt(2, x0+6); x <= minInt(w-3, x1-6); x += stepX {
				d1 := int(candGray.Pix[(yy+1)*w+x]) - int(candGray.Pix[(yy-1)*w+x])
				if d1 < 0 {
					d1 = -d1
				}
				d2 := int(candGray.Pix[(yy+2)*w+x]) - int(candGray.Pix[(yy-2)*w+x])
				if d2 < 0 {
					d2 = -d2
				}
				if d2 > d1 {
					d1 = d2
				}
				sum += d1
			}
			if sum > bestSum {
				bestSum = sum
				bestY = yy
			}
		}
		return bestY
	}
	bestVLine := func(estX, y0, y1 int) int {
		bestX := estX
		bestSum := -1
		for xx := maxInt(2, estX-scanR); xx <= minInt(w-3, estX+scanR); xx++ {
			sum := 0
			for y := maxInt(2, y0+6); y <= minInt(h-3, y1-6); y += stepY {
				d1 := int(candGray.Pix[y*w+xx+1]) - int(candGray.Pix[y*w+xx-1])
				if d1 < 0 {
					d1 = -d1
				}
				d2 := int(candGray.Pix[y*w+xx+2]) - int(candGray.Pix[y*w+xx-2])
				if d2 < 0 {
					d2 = -d2
				}
				if d2 > d1 {
					d1 = d2
				}
				sum += d1
			}
			if sum > bestSum {
				bestSum = sum
				bestX = xx
			}
		}
		return bestX
	}

	rL := bestVLine(estL, estT, estB)
	rR := bestVLine(estR, estT, estB)
	rT := bestHLine(estT, estL, estR)
	rB := bestHLine(estB, estL, estR)

	rw := rR - rL + 1
	rh := rB - rT + 1
	if rw < 64 || rh < 64 {
		rect := ScreenRect{
			Left:   int32(candOriginX + estL),
			Top:    int32(candOriginY + estT),
			Right:  int32(candOriginX + estR),
			Bottom: int32(candOriginY + estB),
		}
		return rect, scoreMinimapFrameAndGrid(candGray, candOriginX, candOriginY, rect)
	}

	// Enforce consistent square/aspect geometry anchored at target corner (rR, rT) or (rR, rB)
	side := int(math.Round((float64(rw) + float64(rh)/math.Max(0.25, aspect)) * 0.5))
	sideH := int(math.Round(float64(side) * aspect))
	rL = clampIntRange(rR+1-side, 0, w-64)
	if NormalizeMinimapAnchor(corner, MinimapAnchorBottomRight) == MinimapAnchorTopRight {
		rT = clampIntRange(rT, 0, h-sideH)
	} else {
		rT = clampIntRange(rB+1-sideH, 0, h-64)
	}
	rect := ScreenRect{
		Left:   int32(candOriginX + rL),
		Top:    int32(candOriginY + rT),
		Right:  int32(candOriginX + rL + side),
		Bottom: int32(candOriginY + rT + sideH),
	}
	sc := scoreMinimapFrameAndGrid(candGray, candOriginX, candOriginY, rect)
	return rect, sc
}

// scoreMinimapFrameAndGrid measures how strongly a candidate rectangle aligns with a rectangular
// minimap outer border and internal periodic coordinate grid lines (1..7 / a..g).
func scoreMinimapFrameAndGrid(candGray *GrayImage, candOriginX, candOriginY int, rect ScreenRect) float64 {
	if candGray == nil || candGray.Width < 32 || candGray.Height < 32 {
		return 0
	}
	x0 := int(rect.Left) - candOriginX
	y0 := int(rect.Top) - candOriginY
	x1 := int(rect.Right) - candOriginX
	y1 := int(rect.Bottom) - candOriginY
	w := x1 - x0
	h := y1 - y0
	if w < 64 || h < 64 {
		return 0
	}

	step := maxInt(2, w/96)
	var borderHits, borderSamples int

	checkHLine := func(y int) {
		if y < 2 || y >= candGray.Height-2 {
			return
		}
		for x := maxInt(1, x0+4); x < minInt(candGray.Width-1, x1-4); x += step {
			bestD := 0
			for dy := -1; dy <= 1; dy++ {
				yy := y + dy
				d := int(candGray.Pix[(yy+1)*candGray.Width+x]) - int(candGray.Pix[(yy-1)*candGray.Width+x])
				if d < 0 {
					d = -d
				}
				if d > bestD {
					bestD = d
				}
			}
			borderSamples++
			if bestD >= 12 {
				borderHits++
			}
		}
	}
	checkVLine := func(x int) {
		if x < 2 || x >= candGray.Width-2 {
			return
		}
		for y := maxInt(1, y0+4); y < minInt(candGray.Height-1, y1-4); y += step {
			bestD := 0
			for dx := -1; dx <= 1; dx++ {
				xx := x + dx
				d := int(candGray.Pix[y*candGray.Width+xx+1]) - int(candGray.Pix[y*candGray.Width+xx-1])
				if d < 0 {
					d = -d
				}
				if d > bestD {
					bestD = d
				}
			}
			borderSamples++
			if bestD >= 12 {
				borderHits++
			}
		}
	}

	checkHLine(y0)
	checkHLine(y1 - 1)
	checkVLine(x0)
	checkVLine(x1 - 1)

	borderScore := 0.0
	if borderSamples > 0 {
		borderScore = float64(borderHits) / float64(borderSamples)
	}

	// Evaluate internal 6..9 grid periodicity inside the candidate box
	bestGrid := 0.0
	for n := 6; n <= 9; n++ {
		var gHits, gSamples int
		for k := 1; k < n; k++ {
			gx := x0 + (w*k)/n
			gy := y0 + (h*k)/n
			if gx >= 2 && gx < candGray.Width-2 {
				for y := maxInt(2, y0+8); y < minInt(candGray.Height-2, y1-8); y += step * 2 {
					d := int(candGray.Pix[y*candGray.Width+gx+1]) - int(candGray.Pix[y*candGray.Width+gx-1])
					if d < 0 {
						d = -d
					}
					gSamples++
					if d >= 8 {
						gHits++
					}
				}
			}
			if gy >= 2 && gy < candGray.Height-2 {
				for x := maxInt(2, x0+8); x < minInt(candGray.Width-2, x1-8); x += step * 2 {
					d := int(candGray.Pix[(gy+1)*candGray.Width+x]) - int(candGray.Pix[(gy-1)*candGray.Width+x])
					if d < 0 {
						d = -d
					}
					gSamples++
					if d >= 8 {
						gHits++
					}
				}
			}
		}
		if gSamples > 0 {
			sc := float64(gHits) / float64(gSamples)
			if sc > bestGrid {
				bestGrid = sc
			}
		}
	}

	return math.Min(1.0, 0.70*borderScore+0.30*bestGrid)
}

// ComputeCandidateCaptureRect returns the physical bottom-right candidate region (55% W x 65% H)
// for the given target monitor (supports negative monitor coordinates and 4K large minimaps).
func ComputeCandidateCaptureRect(mon MonitorDescriptor) (x, y, w, h int) {
	return ComputeCandidateCaptureRectForCorner(mon, MinimapAnchorBottomRight)
}

// ComputeCandidateCaptureRectForCorner returns the physical corner candidate region (55% W x 65% H)
// for either "bottom-right" or "top-right" on the target monitor.
func ComputeCandidateCaptureRectForCorner(mon MonitorDescriptor, corner string) (x, y, w, h int) {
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
	if NormalizeMinimapAnchor(corner, MinimapAnchorBottomRight) == MinimapAnchorTopRight {
		y = int(mon.MonitorRect.Top)
	} else {
		y = int(mon.MonitorRect.Bottom) - h
	}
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

// MatchMinimapInCandidate runs a pure-Go multi-feature (compressed Sobel + masked low-frequency
// luminance + outer border/grid prior) pyramid matcher over a bottom-right candidate screenshot
// to locate the War Thunder native minimap across high-texture, low-texture (desert/snow/plains/water),
// and translucent 4K scenarios.
func MatchMinimapInCandidate(
	candGray *GrayImage,
	candOriginX, candOriginY int,
	mapGray *GrayImage,
	mon MonitorDescriptor,
) (*AutoAlignMatch, error) {
	return MatchMinimapInCandidateWithOptions(candGray, candOriginX, candOriginY, mapGray, mon, AutoAlignOptions{
		Corner: MinimapAnchorBottomRight,
	})
}

func MatchMinimapInCandidateWithOptions(
	candGray *GrayImage,
	candOriginX, candOriginY int,
	mapGray *GrayImage,
	mon MonitorDescriptor,
	opts AutoAlignOptions,
) (*AutoAlignMatch, error) {
	start := time.Now()
	if candGray == nil || candGray.Width < 120 || candGray.Height < 120 || len(candGray.Pix) < candGray.Width*candGray.Height {
		return nil, fmt.Errorf("截屏区域尺寸异常")
	}
	if mapGray == nil || mapGray.Width < 64 || mapGray.Height < 64 || len(mapGray.Pix) < mapGray.Width*mapGray.Height {
		return nil, fmt.Errorf("地图底图尺寸无效")
	}

	monL, monT, monR, monB := monitorPhysicalBounds(mon)
	monW := monR - monL
	monH := monB - monT
	scale := monitorScaleFactor(mon)
	dpi := mon.DPI
	if dpi <= 0 {
		dpi = int(math.Round(scale * 96.0))
	}

	// Crop central 72% x 72% of map.img to cover more terrain while avoiding outer grid labels & edge clipping
	const cropFrac = 0.72
	const cropMargin = (1.0 - cropFrac) * 0.5
	tplX := int(math.Round(float64(mapGray.Width) * cropMargin))
	tplY := int(math.Round(float64(mapGray.Height) * cropMargin))
	tplW := int(math.Round(float64(mapGray.Width) * cropFrac))
	tplH := int(math.Round(float64(mapGray.Height) * cropFrac))
	coreTpl := cropGray(mapGray, tplX, tplY, tplW, tplH)
	if coreTpl.Width < 32 || coreTpl.Height < 32 {
		return nil, fmt.Errorf("地图核心模板尺寸过小")
	}
	tplProf := analyzeMapTemplate(coreTpl)

	aspect := float64(mapGray.Height) / float64(mapGray.Width)
	minRatio := 0.18
	if monH >= 1800 {
		// 4K displays (2160p): enforce >= ~518px minimum minimap size so small sub-grid tiles (~399px) cannot win
		minRatio = 0.24
	}
	minMapW := float64(monH) * minRatio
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
	gradCoarse := computeSobelEdgeMapAdaptive(candCoarseGray, true, tplProf.brightMap)
	iiCoarse := buildIntegralImages(gradCoarse)

	var peaks []coarseCandidate
	var lumaPeaks []coarseCandidate

	corner := NormalizeMinimapAnchor(opts.Corner, MinimapAnchorBottomRight)
	// Stage 0: Outer minimap border candidate injection + full-res edge snapping
	frameCands := detectMinimapFrameCandidates(candCoarseGray, coarseDown, monW, monH, aspect, minMapW, maxMapW, corner)
	var refinedFrames []refinedFrameBox
	for _, fc := range frameCands {
		rect, fSc := refineFrameRectFullRes(candGray, candOriginX, candOriginY, fc, aspect, coarseDown, corner)
		if rect.Right > rect.Left && rect.Bottom > rect.Top {
			refinedFrames = append(refinedFrames, refinedFrameBox{
				rect:        rect,
				frameScore:  fSc,
				anchorScore: fc.anchorScore,
				combined:    0.72*fSc + 0.28*fc.anchorScore,
			})
		}
	}
	for i := 0; i < len(refinedFrames); i++ {
		for j := i + 1; j < len(refinedFrames); j++ {
			if refinedFrames[j].combined > refinedFrames[i].combined {
				refinedFrames[i], refinedFrames[j] = refinedFrames[j], refinedFrames[i]
			}
		}
	}

	// Geometric scale progression (~5.5% step) keeps thin-edge scale mismatch <= 2.7% across 480..1140px
	for ratio := 0.18; ratio <= 0.725; ratio *= 1.055 {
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
		gradTpl := computeSobelEdgeMapAdaptive(scaledGray, false, tplProf.brightMap)
		sampleStep := maxInt(1, cTplW/24)
		pt := prepareTemplate(gradTpl, sampleStep)

		stride := 2
		if cTplW >= 64 {
			stride = 3
		}
		if pt.valid {
			bestScore := -1.0
			bestX, bestY := 0, 0
			for y := 0; y <= gradCoarse.Height-cTplH; y += stride {
				for x := 0; x <= gradCoarse.Width-cTplW; x += stride {
					sc := znccPrepared(gradCoarse, iiCoarse, pt, x, y)
					if sc > bestScore {
						bestScore = sc
						bestX = x
						bestY = y
					}
				}
			}
			if bestScore > 0.11 {
				ptFull := prepareTemplate(gradTpl, maxInt(1, cTplW/44))
				if ptFull.valid {
					for dy := -stride; dy <= stride; dy++ {
						for dx := -stride; dx <= stride; dx++ {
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

		// Low-texture fallback: supplement with masked low-frequency luminance coarse search
		if tplProf.lowTexture {
			bestLuma := -1.0
			bestLX, bestLY := 0, 0
			lStep := maxInt(2, cTplW/18)
			lStride := maxInt(3, stride+1)
			for y := 0; y <= candCoarseGray.Height-cTplH; y += lStride {
				for x := 0; x <= candCoarseGray.Width-cTplW; x += lStride {
					lsc := maskedLumaZNCC(candCoarseGray, scaledGray, x, y, lStep, tplProf.brightMap)
					if lsc > bestLuma {
						bestLuma = lsc
						bestLX = x
						bestLY = y
					}
				}
			}
			if bestLuma > 0.22 {
				lumaPeaks = append(lumaPeaks, coarseCandidate{
					fullX:    float64(bestLX*coarseDown) - fullMapW*cropMargin,
					fullY:    float64(bestLY*coarseDown) - fullMapW*aspect*cropMargin,
					fullMapW: fullMapW,
					score:    bestLuma * 0.72,
				})
			}
		}
	}

	for _, lp := range lumaPeaks {
		peaks = append(peaks, lp)
	}

	if len(peaks) == 0 && len(frameCands) == 0 {
		elapsedMs := time.Since(start).Milliseconds()
		return &AutoAlignMatch{
			Threshold:         0.30,
			TextureDensity:    math.Round(tplProf.edgeDensity*100) / 100,
			TargetMonitorRect: mon.MonitorRect,
			MonitorWidth:      monW,
			MonitorHeight:     monH,
			MonitorDPI:        dpi,
			MonitorScale:      scale,
			CaptureRect:       capRect,
			ScaleRangeMin:     int(math.Round(minMapW)),
			ScaleRangeMax:     int(math.Round(maxMapW)),
			ElapsedMs:         elapsedMs,
			FailReason:        "无有效边缘或低频地形候选",
		}, fmt.Errorf("未识别到清晰的游戏原生小地图（无有效边缘候选，目标屏 %d×%d@%.0f%%，耗时 %dms），请在战斗画面且未打开全屏地图时重试", monW, monH, scale*100, elapsedMs)
	}

	for i := 0; i < len(peaks); i++ {
		for j := i + 1; j < len(peaks); j++ {
			if peaks[j].score > peaks[i].score {
				peaks[i], peaks[j] = peaks[j], peaks[i]
			}
		}
	}

	var topCandidates []coarseCandidate
	if len(peaks) > 0 {
		topCandidates = append(topCandidates, peaks[0])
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
	}
	// Inject distinct Stage 0 outer-frame candidates if Stage 1 peak is not already overwhelming
	if len(refinedFrames) > 0 && (len(topCandidates) == 0 || topCandidates[0].score < 0.55) {
		for _, rf := range refinedFrames {
			fx := float64(int(rf.rect.Left) - candOriginX)
			fy := float64(int(rf.rect.Top) - candOriginY)
			fw := float64(rf.rect.Right - rf.rect.Left)
			distinct := true
			for _, tc := range topCandidates {
				if math.Hypot(fx-tc.fullX, fy-tc.fullY) <= tc.fullMapW*0.22 {
					distinct = false
					break
				}
			}
			if distinct && len(topCandidates) < 3 {
				topCandidates = append(topCandidates, coarseCandidate{
					fullX:    fx,
					fullY:    fy,
					fullMapW: fw,
					score:    rf.frameScore,
				})
			}
		}
	}

	// Stage 2a: Mid-resolution Sobel refinement (downsample 2, or 3 on 4K)
	halfDown := 2
	if candGray.Width >= 1800 {
		halfDown = 3
	}
	candHalfGray := downsampleGray(candGray, halfDown)
	gradHalf := computeSobelEdgeMapAdaptive(candHalfGray, true, tplProf.brightMap)
	iiHalf := buildIntegralImages(gradHalf)

	if len(topCandidates) >= 2 && len(peaks) > 0 && peaks[0].score >= 0.44 && peaks[0].score-topCandidates[1].score >= 0.14 {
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
			gradTpl := computeSobelEdgeMapAdaptive(scaledGray, false, tplProf.brightMap)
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
					if tplProf.lowTexture && sc > 0.05 {
						lsc := maskedLumaZNCC(candHalfGray, scaledGray, nx, ny, maxInt(2, hTplW/28), tplProf.brightMap)
						if lsc > 0 {
							sc = math.Max(sc, 0.55*sc+0.45*lsc)
						}
					}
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

	if bestHalf.score < 0 && len(topCandidates) > 0 {
		bestHalf = topCandidates[0]
	} else if bestHalf.score >= 0 {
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
			gradTpl := computeSobelEdgeMapAdaptive(scaledGray, false, tplProf.brightMap)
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
					if tplProf.lowTexture && sc > 0.05 {
						lsc := maskedLumaZNCC(candHalfGray, scaledGray, nx, ny, maxInt(2, hTplW/28), tplProf.brightMap)
						if lsc > 0 {
							sc = math.Max(sc, 0.55*sc+0.45*lsc)
						}
					}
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
	gradFull := computeSobelEdgeMapAdaptive(candROI, true, tplProf.brightMap)
	iiFull := buildIntegralImages(gradFull)

	roiDown := 1
	searchR := 4
	preGrad := gradFull
	preGray := candROI
	iiPre := iiFull
	if bestHalf.fullMapW*cropFrac >= 240 {
		roiDown = 2
		searchR = 4
		candROI2 := downsampleGray(candROI, 2)
		preGray = candROI2
		preGrad = computeSobelEdgeMapAdaptive(candROI2, true, tplProf.brightMap)
		iiPre = buildIntegralImages(preGrad)
	}

	bestPre := bestHalf
	bestPre.score = -1
	for sMul := 0.960; sMul <= 1.041; sMul += 0.006 {
		testW := bestHalf.fullMapW * sMul
		rTplW := int(math.Round((testW * cropFrac) / float64(roiDown)))
		rTplH := int(math.Round((testW * aspect * cropFrac) / float64(roiDown)))
		if rTplW < 24 || rTplH < 24 || rTplW >= preGrad.Width || rTplH >= preGrad.Height {
			continue
		}
		scaledGray := resizeGrayBilinear(coreTpl, rTplW, rTplH)
		gradTpl := computeSobelEdgeMapAdaptive(scaledGray, false, tplProf.brightMap)
		ptPre := prepareTemplate(gradTpl, maxInt(1, rTplW/64))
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
				if tplProf.lowTexture && sc > 0.05 {
					lsc := maskedLumaZNCC(preGray, scaledGray, nx, ny, maxInt(3, rTplW/24), tplProf.brightMap)
					if lsc > 0 {
						sc = math.Max(sc, 0.52*sc+0.48*lsc)
					}
				}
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

	bestFull := bestPre
	bestFull.score = -1
	preCenterX := bestPre.fullX + bestPre.fullMapW*0.5
	preCenterY := bestPre.fullY + bestPre.fullMapW*aspect*0.5
	for _, sMul := range [5]float64{0.992, 0.996, 1.0, 1.004, 1.008} {
		testW := bestPre.fullMapW * sMul
		fTplW := int(math.Round(testW * cropFrac))
		fTplH := int(math.Round(testW * aspect * cropFrac))
		if fTplW < 32 || fTplH < 32 || fTplW >= gradFull.Width || fTplH >= gradFull.Height {
			continue
		}
		scaledGray := resizeGrayBilinear(coreTpl, fTplW, fTplH)
		gradTpl := computeSobelEdgeMapAdaptive(scaledGray, false, tplProf.brightMap)
		ptFine := prepareTemplate(gradTpl, maxInt(1, fTplW/72))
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

	// Compute masked low-frequency luminance score & structural frame/grid prior on converged candidate
	edgeScore := math.Max(0, bestFull.score)
	lumaScore := 0.0
	{
		hTplW := int(math.Round((bestFull.fullMapW * cropFrac) / float64(halfDown)))
		hTplH := int(math.Round((bestFull.fullMapW * aspect * cropFrac) / float64(halfDown)))
		if hTplW >= 20 && hTplH >= 20 && hTplW < candHalfGray.Width && hTplH < candHalfGray.Height {
			hx := clampIntRange(int(math.Round((bestFull.fullX+bestFull.fullMapW*cropMargin)/float64(halfDown))), 0, candHalfGray.Width-hTplW)
			hy := clampIntRange(int(math.Round((bestFull.fullY+bestFull.fullMapW*aspect*cropMargin)/float64(halfDown))), 0, candHalfGray.Height-hTplH)
			lumaTpl := resizeGrayBilinear(coreTpl, hTplW, hTplH)
			if lsc := maskedLumaZNCC(candHalfGray, lumaTpl, hx, hy, maxInt(2, hTplW/32), tplProf.brightMap); lsc > 0 {
				lumaScore = lsc
			}
		}
	}
	frameScore := scoreMinimapFrameAndGrid(candGray, candOriginX, candOriginY, candMapRect)

	// Recompute non-adjacent second-best peak relative to final converged bestFull
	secondBest := 0.0
	for _, p := range peaks {
		dist := math.Hypot(p.fullX-bestFull.fullX, p.fullY-bestFull.fullY)
		if dist > bestFull.fullMapW*0.40 && p.score > secondBest {
			secondBest = p.score
		}
	}

	// Fuse multi-feature confidence score while guarding against false positives on pure noise/hangar
	internalBest := math.Max(edgeScore, lumaScore)
	var fusedScore float64
	if tplProf.lowTexture {
		fusedScore = math.Max(edgeScore, 0.52*edgeScore+0.48*lumaScore)
	} else {
		fusedScore = math.Max(edgeScore, 0.78*edgeScore+0.22*lumaScore)
	}
	if frameScore >= 0.40 && internalBest >= 0.18 {
		bonus := math.Min(0.08, (frameScore-0.35)*0.22)
		if bonus > 0 {
			fusedScore = math.Min(1.0, fusedScore+bonus)
		}
	}

	threshold := 0.30
	if tplProf.lowTexture {
		psr := fusedScore / math.Max(0.05, secondBest)
		if internalBest >= 0.20 && (secondBest == 0 || (fusedScore-secondBest) >= 0.06 || psr >= 1.30) {
			threshold = 0.24
		}
	}

	elapsedMs := time.Since(start).Milliseconds()

	// Strict confidence gate
	ambiguous := secondBest > 0 && fusedScore < 0.40 && (fusedScore-secondBest) < 0.045
	if internalBest < 0.18 || fusedScore < threshold || ambiguous {
		// Stage 3: Fallback sub-window matching for cropped/zoomed native minimap inside locked corner frames
		cropRes, cropMatched := matchCroppedMinimapInBoxes(candGray, candOriginX, candOriginY, mapGray, tplProf, refinedFrames, opts)
		if cropMatched {
			elapsedMs = time.Since(start).Milliseconds()
			layout := PhysicalBoxAndMapRectToOverlayLayoutForCorner(cropRes.boxRect, cropRes.projMapRect, mon, scale, corner)
			return &AutoAlignMatch{
				Score:             math.Round(cropRes.fusedScore*1000) / 1000,
				Threshold:         math.Round(cropRes.threshold*1000) / 1000,
				SecondBestScore:   math.Round(cropRes.secondBest*1000) / 1000,
				EdgeScore:         math.Round(cropRes.edgeScore*1000) / 1000,
				LumaScore:         math.Round(cropRes.lumaScore*1000) / 1000,
				FrameScore:        math.Round(cropRes.frameScore*1000) / 1000,
				TextureDensity:    math.Round(tplProf.edgeDensity*100) / 100,
				MapRect:           cropRes.projMapRect,
				BoxRect:           layout.BoxRect,
				TargetMonitorRect: mon.MonitorRect,
				MonitorWidth:      monW,
				MonitorHeight:     monH,
				MonitorDPI:        dpi,
				MonitorScale:      scale,
				CaptureRect:       capRect,
				ScaleRangeMin:     int(math.Round(minMapW)),
				ScaleRangeMax:     int(math.Round(maxMapW)),
				MinimapSize:       layout.MinimapSize,
				MinimapOffsetX:    layout.MinimapOffsetX,
				MinimapOffsetY:    layout.MinimapOffsetY,
				Anchor:            layout.Anchor,
				MapInnerScale:     layout.MapInnerScale,
				MapInnerOffsetX:   layout.MapInnerOffsetX,
				MapInnerOffsetY:   layout.MapInnerOffsetY,
				CropDetected:      true,
				CropRect:          cropRes.cropRect,
				CropFraction:      cropRes.cropFrac,
				CropBestScore:     math.Round(cropRes.fusedScore*1000) / 1000,
				ElapsedMs:         elapsedMs,
			}, nil
		}

		// Prefer strong Stage 0 bottom-right outer box over spurious sub-block peak in diagnostics
		diagBoxRect := candMapRect
		diagFrameScore := frameScore
		cropSuspected := false
		if len(refinedFrames) > 0 && refinedFrames[0].frameScore >= 0.42 && internalBest < 0.22 {
			diagBoxRect = refinedFrames[0].rect
			diagFrameScore = refinedFrames[0].frameScore
			cropSuspected = true
		} else if frameScore >= 0.42 && internalBest < 0.22 {
			cropSuspected = true
		}
		diagW := int(diagBoxRect.Right - diagBoxRect.Left)
		diagH := int(diagBoxRect.Bottom - diagBoxRect.Top)
		cropBestRounded := math.Round(cropRes.fusedScore*1000) / 1000

		failReason := "相关分低于置信阈值"
		if ambiguous {
			failReason = "主次峰接近，存在多处相似干扰"
		} else if cropSuspected {
			failReason = "检测到疑似局部缩放/裁切小地图外框，但全图及子窗地形相关分均偏低"
		}
		diag := &AutoAlignMatch{
			Score:             math.Round(fusedScore*1000) / 1000,
			Threshold:         math.Round(threshold*1000) / 1000,
			SecondBestScore:   math.Round(secondBest*1000) / 1000,
			EdgeScore:         math.Round(edgeScore*1000) / 1000,
			LumaScore:         math.Round(lumaScore*1000) / 1000,
			FrameScore:        math.Round(diagFrameScore*1000) / 1000,
			TextureDensity:    math.Round(tplProf.edgeDensity*100) / 100,
			MapRect:           diagBoxRect,
			BoxRect:           diagBoxRect,
			TargetMonitorRect: mon.MonitorRect,
			MonitorWidth:      monW,
			MonitorHeight:     monH,
			MonitorDPI:        dpi,
			MonitorScale:      scale,
			CaptureRect:       capRect,
			ScaleRangeMin:     int(math.Round(minMapW)),
			ScaleRangeMax:     int(math.Round(maxMapW)),
			CropDetected:      cropSuspected,
			CropBestScore:     cropBestRounded,
			ElapsedMs:         elapsedMs,
			FailReason:        failReason,
		}
		if cropSuspected {
			return diag, fmt.Errorf("检测到原生小地图外框（候选 %d×%d，疑似局部裁切/缩放），全图相关 %.0f%% · 最高子窗匹配 %.0f%%/阈值 %.0f%%（目标屏 %d×%d@%.0f%%），请恢复默认缩放或改用「两点框选贴合」",
				diagW, diagH, fusedScore*100, cropRes.fusedScore*100, math.Max(threshold, cropRes.threshold)*100, monW, monH, scale*100)
		}
		return diag, fmt.Errorf("未识别到清晰的游戏原生小地图（综合匹配 %.0f%%/阈值 %.0f%%，边缘 %.0f%% · 亮度 %.0f%% · 候选 %d×%d · 目标屏 %d×%d@%.0f%%），请在战斗画面重试或改用「两点框选贴合」",
			fusedScore*100, threshold*100, edgeScore*100, lumaScore*100, diagW, diagH, monW, monH, scale*100)
	}

	// Unified physical <-> logical DPI layout mapping (eliminates top-left phantom padding)
	layout := PhysicalMapRectToOverlayLayoutForCorner(candMapRect, mon, scale, corner)

	return &AutoAlignMatch{
		Score:             math.Round(fusedScore*1000) / 1000,
		Threshold:         math.Round(threshold*1000) / 1000,
		SecondBestScore:   math.Round(secondBest*1000) / 1000,
		EdgeScore:         math.Round(edgeScore*1000) / 1000,
		LumaScore:         math.Round(lumaScore*1000) / 1000,
		FrameScore:        math.Round(frameScore*1000) / 1000,
		TextureDensity:    math.Round(tplProf.edgeDensity*100) / 100,
		MapRect:           candMapRect,
		BoxRect:           layout.BoxRect,
		TargetMonitorRect: mon.MonitorRect,
		MonitorWidth:      monW,
		MonitorHeight:     monH,
		MonitorDPI:        dpi,
		MonitorScale:      scale,
		CaptureRect:       capRect,
		ScaleRangeMin:     int(math.Round(minMapW)),
		ScaleRangeMax:     int(math.Round(maxMapW)),
		MinimapSize:       layout.MinimapSize,
		MinimapOffsetX:    layout.MinimapOffsetX,
		MinimapOffsetY:    layout.MinimapOffsetY,
		Anchor:            layout.Anchor,
		MapInnerScale:     layout.MapInnerScale,
		MapInnerOffsetX:   layout.MapInnerOffsetX,
		MapInnerOffsetY:   layout.MapInnerOffsetY,
		ElapsedMs:         elapsedMs,
	}, nil
}
