package wtclient

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"image"
	"image/draw"
	_ "image/jpeg"
	"image/png"
	"math"
)

// FullMapCrop represents an uncropped full-texture view [u0, v0, u1, v1].
var FullMapCrop = [4]float64{0, 0, 1, 1}

// MapBounds holds world-space coordinates from /map_info.json.
type MapBounds struct {
	MinX float64 `json:"min_x"`
	MinY float64 `json:"min_y"`
	MaxX float64 `json:"max_x"`
	MaxY float64 `json:"max_y"`
}

func (b MapBounds) Width() float64 {
	return math.Abs(b.MaxX - b.MinX)
}

func (b MapBounds) Height() float64 {
	return math.Abs(b.MaxY - b.MinY)
}

func (b MapBounds) Valid() bool {
	return b.Width() >= 100 && b.Height() >= 100
}

func ExtractMapBounds(mapInfo map[string]any) (MapBounds, bool) {
	if mapInfo == nil {
		return MapBounds{}, false
	}
	minArr, ok1 := mapInfo["map_min"].([]any)
	maxArr, ok2 := mapInfo["map_max"].([]any)
	var minX, minY, maxX, maxY float64
	if ok1 && ok2 && len(minArr) >= 2 && len(maxArr) >= 2 {
		var okA, okB, okC, okD bool
		minX, okA = toFloat(minArr[0])
		minY, okB = toFloat(minArr[1])
		maxX, okC = toFloat(maxArr[0])
		maxY, okD = toFloat(maxArr[1])
		if !okA || !okB || !okC || !okD {
			return MapBounds{}, false
		}
	} else if fMin, okF1 := mapInfo["map_min"].([]float64); okF1 && len(fMin) >= 2 {
		fMax, okF2 := mapInfo["map_max"].([]float64)
		if !okF2 || len(fMax) < 2 {
			return MapBounds{}, false
		}
		minX, minY, maxX, maxY = fMin[0], fMin[1], fMax[0], fMax[1]
	} else {
		return MapBounds{}, false
	}
	b := MapBounds{MinX: minX, MinY: minY, MaxX: maxX, MaxY: maxY}
	return b, b.Valid()
}

// ComputeMapViewSignature produces a viewport-specific fingerprint from
// map_generation, map_min, map_max, and grid_steps. Unlike MatchID, this
// deliberately changes when the player switches between air-scale and
// ground-scale map views inside the same match.
func ComputeMapViewSignature(mapInfo map[string]any) string {
	if mapInfo == nil {
		return ""
	}
	var genStr string
	if g := mapInfo["map_generation"]; g != nil {
		genStr = fmt.Sprintf("%v", g)
	}
	minStr := canonicalPairStr(mapInfo["map_min"])
	maxStr := canonicalPairStr(mapInfo["map_max"])
	stepStr := canonicalPairStr(mapInfo["grid_steps"])
	canonical := fmt.Sprintf("gen=%s|min=%s|max=%s|steps=%s", genStr, minStr, maxStr, stepStr)
	sum := sha256.Sum256([]byte(canonical))
	return "v_" + hex.EncodeToString(sum[:])[:16]
}

// IsGroundScale reports whether the current map_info viewport is at ground-battle scale.
func IsGroundScale(mapInfo map[string]any) bool {
	if b, ok := ExtractMapBounds(mapInfo); ok {
		return b.Width() <= 8000 && b.Height() <= 8000
	}
	if mapInfo != nil {
		if arr, ok := mapInfo["grid_steps"].([]any); ok && len(arr) >= 1 {
			if s, okS := toFloat(arr[0]); okS && s > 0 {
				return s <= 800
			}
		}
		if fArr, ok := mapInfo["grid_steps"].([]float64); ok && len(fArr) >= 1 && fArr[0] > 0 {
			return fArr[0] <= 800
		}
	}
	return false
}

// ComputeNormalizedCrop calculates [u0, v0, u1, v1] of groundBounds inside airBounds.
func ComputeNormalizedCrop(airBounds, groundBounds MapBounds) ([4]float64, bool) {
	if !airBounds.Valid() || !groundBounds.Valid() {
		return FullMapCrop, false
	}
	ax0, ax1 := airBounds.MinX, airBounds.MaxX
	ay0, ay1 := airBounds.MinY, airBounds.MaxY
	dx := ax1 - ax0
	dy := ay1 - ay0
	if math.Abs(dx) < 1 || math.Abs(dy) < 1 {
		return FullMapCrop, false
	}

	ux0 := (groundBounds.MinX - ax0) / dx
	ux1 := (groundBounds.MaxX - ax0) / dx
	vy0 := (groundBounds.MinY - ay0) / dy
	vy1 := (groundBounds.MaxY - ay0) / dy

	u0 := math.Max(0, math.Min(1, math.Min(ux0, ux1)))
	u1 := math.Max(0, math.Min(1, math.Max(ux0, ux1)))
	v0 := math.Max(0, math.Min(1, math.Min(vy0, vy1)))
	v1 := math.Max(0, math.Min(1, math.Max(vy0, vy1)))

	cw := u1 - u0
	ch := v1 - v0
	if cw < 0.02 || ch < 0.02 || (cw >= 0.995 && ch >= 0.995) {
		return FullMapCrop, false
	}
	round4 := func(x float64) float64 { return math.Round(x*10000) / 10000 }
	return [4]float64{round4(u0), round4(v0), round4(u1), round4(v1)}, true
}

func isFullCrop(crop [4]float64) bool {
	return crop[0] <= 0.001 && crop[1] <= 0.001 && crop[2] >= 0.999 && crop[3] >= 0.999
}

// CropImageBytes extracts the normalized [u0, v0, u1, v1] sub-rectangle from imgBytes
// as PNG bytes for visual fingerprint matching when WT reuses the air map texture.
func CropImageBytes(imgBytes []byte, crop [4]float64) []byte {
	if len(imgBytes) == 0 || isFullCrop(crop) {
		return imgBytes
	}
	src, _, err := image.Decode(bytes.NewReader(imgBytes))
	if err != nil || src == nil {
		return imgBytes
	}
	b := src.Bounds()
	w := b.Dx()
	h := b.Dy()
	if w < 16 || h < 16 {
		return imgBytes
	}
	x0 := b.Min.X + int(math.Round(crop[0]*float64(w)))
	y0 := b.Min.Y + int(math.Round(crop[1]*float64(h)))
	x1 := b.Min.X + int(math.Round(crop[2]*float64(w)))
	y1 := b.Min.Y + int(math.Round(crop[3]*float64(h)))
	if x1-x0 < 9 || y1-y0 < 8 {
		return imgBytes
	}
	dst := image.NewRGBA(image.Rect(0, 0, x1-x0, y1-y0))
	draw.Draw(dst, dst.Bounds(), src, image.Point{X: x0, Y: y0}, draw.Src)
	var buf bytes.Buffer
	if err := png.Encode(&buf, dst); err != nil {
		return imgBytes
	}
	return buf.Bytes()
}
