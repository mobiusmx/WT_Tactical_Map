package offlinedata

import (
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"encoding/json"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"math"
	"math/bits"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

func lanczosKernel(x float64) float64 {
	const a = 3.0
	if x == 0 {
		return 1.0
	}
	ax := math.Abs(x)
	if ax >= a {
		return 0.0
	}
	px := math.Pi * x
	return (math.Sin(px) / px) * (math.Sin(px/a) / (px / a))
}

func resample1DLanczos(src []float64, srcLen, dstLen int, stride int, srcOffset int, dst []float64, dstStride int, dstOffset int) {
	const a = 3.0
	scale := float64(srcLen) / float64(dstLen)
	support := a
	filterScale := 1.0
	if scale > 1.0 {
		support = a * scale
		filterScale = 1.0 / scale
	}

	for i := 0; i < dstLen; i++ {
		center := (float64(i)+0.5)*scale - 0.5
		left := int(math.Floor(center - support))
		right := int(math.Ceil(center + support))
		if left < 0 {
			left = 0
		}
		if right >= srcLen {
			right = srcLen - 1
		}
		var sum, wsum float64
		for j := left; j <= right; j++ {
			w := lanczosKernel((float64(j) - center) * filterScale)
			sum += src[srcOffset+j*stride] * w
			wsum += w
		}
		val := 0.0
		if wsum > 0 {
			val = sum / wsum
		}
		if val < 0 {
			val = 0
		} else if val > 255 {
			val = 255
		}
		dst[dstOffset+i*dstStride] = val
	}
}

// ComputeLanczosDHash computes the 64-bit MSB-first difference hash matching
// tools/terrain_extract/map_meta.py (9x8 Lanczos grayscale, row-major MSB-first).
func ComputeLanczosDHash(imgBytes []byte) (uint64, bool) {
	if len(imgBytes) == 0 {
		return 0, false
	}
	img, _, err := image.Decode(bytes.NewReader(imgBytes))
	if err != nil || img == nil {
		return 0, false
	}
	b := img.Bounds()
	w := b.Dx()
	h := b.Dy()
	if w < 9 || h < 8 {
		return 0, false
	}

	// Convert to 8-bit luminance matching PIL Image.convert("L") (BT.601)
	gray := make([]float64, w*h)
	for y := 0; y < h; y++ {
		rowOff := y * w
		for x := 0; x < w; x++ {
			r, g, bl, _ := img.At(b.Min.X+x, b.Min.Y+y).RGBA()
			gray[rowOff+x] = 0.299*float64(r>>8) + 0.587*float64(g>>8) + 0.114*float64(bl>>8)
		}
	}

	// Separable Lanczos-3 resample: (w x h) -> (9 x h) -> (9 x 8)
	horiz := make([]float64, 9*h)
	for y := 0; y < h; y++ {
		resample1DLanczos(gray, w, 9, 1, y*w, horiz, 1, y*9)
	}
	small := make([]float64, 9*8)
	for x := 0; x < 9; x++ {
		resample1DLanczos(horiz, h, 8, 9, x, small, 9, x)
	}

	var hash uint64
	for y := 0; y < 8; y++ {
		row := y * 9
		for x := 0; x < 8; x++ {
			left := math.Round(small[row+x])
			right := math.Round(small[row+x+1])
			hash <<= 1
			if right > left {
				hash |= 1
			}
		}
	}
	return hash, true
}

func parseHexDHash(s string) (uint64, bool) {
	s = strings.TrimSpace(strings.ToLower(s))
	if len(s) != 16 {
		return 0, false
	}
	v, err := strconv.ParseUint(s, 16, 64)
	if err != nil {
		return 0, false
	}
	return v, true
}

func extractPair(v any) ([2]float64, bool) {
	switch arr := v.(type) {
	case []any:
		if len(arr) < 2 {
			return [2]float64{}, false
		}
		f0, ok0 := toFloatVal(arr[0])
		f1, ok1 := toFloatVal(arr[1])
		if !ok0 || !ok1 {
			return [2]float64{}, false
		}
		return [2]float64{f0, f1}, true
	case []float64:
		if len(arr) < 2 {
			return [2]float64{}, false
		}
		return [2]float64{arr[0], arr[1]}, true
	}
	return [2]float64{}, false
}

func toFloatVal(v any) (float64, bool) {
	switch t := v.(type) {
	case float64:
		return t, true
	case float32:
		return float64(t), true
	case int:
		return float64(t), true
	case int64:
		return float64(t), true
	case json.Number:
		f, err := t.Float64()
		return f, err == nil
	default:
		return 0, false
	}
}

func closePair(a [2]float64, b []float64, tol float64) bool {
	if len(b) < 2 {
		return false
	}
	return math.Abs(a[0]-b[0]) <= tol && math.Abs(a[1]-b[1]) <= tol
}

func bestDHashDist(dhash uint64, entry TerrainMapEntry, mode string) int {
	best := 999
	check := func(hexStr string) {
		if v, ok := parseHexDHash(hexStr); ok {
			d := bits.OnesCount64(dhash ^ v)
			if d < best {
				best = d
			}
		}
	}
	switch mode {
	case "tank":
		check(entry.TankMinimapHash)
		if best == 999 {
			check(entry.MinimapDHash)
		}
	case "air":
		check(entry.AirMinimapHash)
		if best == 999 {
			check(entry.MinimapDHash)
		}
	default:
		check(entry.TankMinimapHash)
		check(entry.AirMinimapHash)
		check(entry.MinimapDHash)
	}
	return best
}

// MatchTerrainMap identifies the current battle map from 8111 map_info.json + map.img bytes.
func (s *Store) MatchTerrainMap(mapInfo map[string]any, imgBytes []byte) *TerrainMatch {
	snap := s.cur()
	if snap == nil || len(snap.terrainMaps) == 0 || mapInfo == nil {
		return nil
	}
	mmin, okMin := extractPair(mapInfo["map_min"])
	mmax, okMax := extractPair(mapInfo["map_max"])
	gsteps, hasSteps := extractPair(mapInfo["grid_steps"])
	gzero, hasZero := extractPair(mapInfo["grid_zero"])

	dhash, hasDHash := ComputeLanczosDHash(imgBytes)
	if !okMin && !okMax && !hasDHash {
		return nil
	}

	type cand struct {
		entry      TerrainMapEntry
		coordScore int
		coordMode  string
		hamming    int
	}
	var coordCands []cand

	if okMin && okMax {
		for _, m := range snap.terrainMaps {
			mode := ""
			score := 0
			if len(m.TankMapCoord) == 2 && closePair(mmin, m.TankMapCoord[0], 4.0) && closePair(mmax, m.TankMapCoord[1], 4.0) {
				mode = "tank"
				score = 10
				if hasSteps && closePair(gsteps, m.TankGridSteps, 4.0) {
					score += 3
				}
				if hasZero && closePair(gzero, m.TankGridZero, 4.0) {
					score += 3
				}
			} else if len(m.MapCoord) == 2 && closePair(mmin, m.MapCoord[0], 4.0) && closePair(mmax, m.MapCoord[1], 4.0) {
				mode = "air"
				score = 10
				if hasSteps && closePair(gsteps, m.GridSteps, 4.0) {
					score += 3
				}
				if hasZero && closePair(gzero, m.GridZero, 4.0) {
					score += 3
				}
			}
			if mode != "" {
				h := 999
				if hasDHash {
					h = bestDHashDist(dhash, m, mode)
				}
				coordCands = append(coordCands, cand{
					entry:      m,
					coordScore: score,
					coordMode:  mode,
					hamming:    h,
				})
			}
		}
	}

	if len(coordCands) == 1 {
		c := coordCands[0]
		if !hasDHash || c.hamming <= 24 || c.hamming == 999 {
			method := "coord_unique"
			hDist := -1
			if hasDHash && c.hamming != 999 {
				method = "coord+dhash"
				hDist = c.hamming
			}
			return &TerrainMatch{
				LevelID:         c.entry.LevelID,
				NameZh:          c.entry.NameZh,
				NameEn:          c.entry.NameEn,
				MatchMethod:     method,
				HammingDist:     hDist,
				CanopyMaxM:      c.entry.CanopyMaxM,
				CanopyForestPct: c.entry.CanopyForestPct,
				MinHM:           c.entry.MinHM,
				MaxHM:           c.entry.MaxHM,
				WaterLevelM:     c.entry.WaterLevelM,
			}
		}
	} else if len(coordCands) > 1 {
		if hasDHash {
			bestIdx := -1
			for i := range coordCands {
				if coordCands[i].hamming == 999 {
					continue
				}
				if bestIdx == -1 ||
					coordCands[i].hamming < coordCands[bestIdx].hamming ||
					(coordCands[i].hamming == coordCands[bestIdx].hamming && coordCands[i].coordScore > coordCands[bestIdx].coordScore) {
					bestIdx = i
				}
			}
			if bestIdx >= 0 && coordCands[bestIdx].hamming <= 18 {
				c := coordCands[bestIdx]
				return &TerrainMatch{
					LevelID:         c.entry.LevelID,
					NameZh:          c.entry.NameZh,
					NameEn:          c.entry.NameEn,
					MatchMethod:     "coord+dhash",
					HammingDist:     c.hamming,
					CanopyMaxM:      c.entry.CanopyMaxM,
					CanopyForestPct: c.entry.CanopyForestPct,
					MinHM:           c.entry.MinHM,
					MaxHM:           c.entry.MaxHM,
					WaterLevelM:     c.entry.WaterLevelM,
				}
			}
		}
		// Without usable dHash, only accept if one candidate strictly dominates on steps+zero
		bestScore := -1
		bestCount := 0
		bestIdx := -1
		for i := range coordCands {
			if coordCands[i].coordScore > bestScore {
				bestScore = coordCands[i].coordScore
				bestCount = 1
				bestIdx = i
			} else if coordCands[i].coordScore == bestScore {
				bestCount++
			}
		}
		if bestCount == 1 && bestScore >= 13 && bestIdx >= 0 {
			c := coordCands[bestIdx]
			return &TerrainMatch{
				LevelID:         c.entry.LevelID,
				NameZh:          c.entry.NameZh,
				NameEn:          c.entry.NameEn,
				MatchMethod:     "coord_unique",
				HammingDist:     -1,
				CanopyMaxM:      c.entry.CanopyMaxM,
				CanopyForestPct: c.entry.CanopyForestPct,
				MinHM:           c.entry.MinHM,
				MaxHM:           c.entry.MaxHM,
				WaterLevelM:     c.entry.WaterLevelM,
			}
		}
	}

	// Fallback: pure dHash match across all 162 maps when coordinates don't match
	if hasDHash {
		bestDist := 999
		secondDist := 999
		bestIdx := -1
		for i, m := range snap.terrainMaps {
			d := bestDHashDist(dhash, m, "")
			if d < bestDist {
				secondDist = bestDist
				bestDist = d
				bestIdx = i
			} else if d < secondDist {
				secondDist = d
			}
		}
		if bestIdx >= 0 && bestDist <= 8 && (secondDist-bestDist >= 3 || secondDist == 999) {
			m := snap.terrainMaps[bestIdx]
			return &TerrainMatch{
				LevelID:         m.LevelID,
				NameZh:          m.NameZh,
				NameEn:          m.NameEn,
				MatchMethod:     "dhash_only",
				HammingDist:     bestDist,
				CanopyMaxM:      m.CanopyMaxM,
				CanopyForestPct: m.CanopyForestPct,
				MinHM:           m.MinHM,
				MaxHM:           m.MaxHM,
				WaterLevelM:     m.WaterLevelM,
			}
		}
	}

	return nil
}

// EnsureTerrainLoaded lazily decompresses <level_id>.hmap.gz into memory.
func (s *Store) EnsureTerrainLoaded(levelID string) bool {
	snap := s.cur()
	if snap == nil {
		return false
	}
	lid := strings.ToLower(strings.TrimSpace(levelID))
	if lid == "" {
		return false
	}

	s.terrainMu.RLock()
	if s.activeTerrain != nil && s.activeTerrain.meta.LevelID == lid {
		s.terrainMu.RUnlock()
		return true
	}
	s.terrainMu.RUnlock()

	meta, ok := snap.terrainByID[lid]
	if !ok || meta.File == "" || meta.GridW <= 1 || meta.GridH <= 1 {
		return false
	}

	gzPath := filepath.Join(s.dataDir, "terrain", filepath.FromSlash(meta.File))
	f, err := os.Open(gzPath)
	if err != nil {
		return false
	}
	defer f.Close()

	gr, err := gzip.NewReader(f)
	if err != nil {
		return false
	}
	defer gr.Close()

	raw, err := io.ReadAll(gr)
	if err != nil {
		return false
	}
	expectedBytes := meta.GridW * meta.GridH * 2
	if len(raw) < expectedBytes {
		return false
	}

	n := meta.GridW * meta.GridH
	u16 := make([]uint16, n)
	for i := 0; i < n; i++ {
		u16[i] = binary.LittleEndian.Uint16(raw[i*2 : i*2+2])
	}

	s.terrainMu.Lock()
	s.activeTerrain = &activeTerrainGrid{
		meta: meta,
		w:    meta.GridW,
		h:    meta.GridH,
		data: u16,
	}
	s.terrainMu.Unlock()
	return true
}

// SetActiveTerrainGrid loads an in-memory heightmap grid (used for deterministic slope/interpolation tests).
func (s *Store) SetActiveTerrainGrid(meta TerrainMapEntry, data []uint16) bool {
	if s == nil || meta.GridW <= 1 || meta.GridH <= 1 || len(data) < meta.GridW*meta.GridH {
		return false
	}
	cp := make([]uint16, meta.GridW*meta.GridH)
	copy(cp, data[:meta.GridW*meta.GridH])
	s.terrainMu.Lock()
	s.activeTerrain = &activeTerrainGrid{
		meta: meta,
		w:    meta.GridW,
		h:    meta.GridH,
		data: cp,
	}
	s.terrainMu.Unlock()
	return true
}

// UnloadTerrain releases the active heightmap and canopy grids from memory.
func (s *Store) UnloadTerrain() {
	if s == nil {
		return
	}
	s.terrainMu.Lock()
	s.activeTerrain = nil
	s.terrainMu.Unlock()
	s.UnloadCanopy()
}

// HasActiveTerrain reports whether a heightmap grid is currently loaded.
func (s *Store) HasActiveTerrain() bool {
	if s == nil {
		return false
	}
	s.terrainMu.RLock()
	ok := s.activeTerrain != nil && len(s.activeTerrain.data) > 0
	s.terrainMu.RUnlock()
	return ok
}

// ActiveTerrainLevelID returns the currently loaded level_id, or empty string.
func (s *Store) ActiveTerrainLevelID() string {
	if s == nil {
		return ""
	}
	s.terrainMu.RLock()
	defer s.terrainMu.RUnlock()
	if s.activeTerrain == nil {
		return ""
	}
	return s.activeTerrain.meta.LevelID
}

// QueryRawElevation performs O(1) bilinear interpolation on the loaded heightmap
// without water-level clamping. Row 0 = world_max_z (north), matching tools/terrain_extract/query.py.
func (s *Store) QueryRawElevation(worldX, worldZ float64) (float64, bool) {
	if s == nil {
		return 0, false
	}
	s.terrainMu.RLock()
	g := s.activeTerrain
	s.terrainMu.RUnlock()
	if g == nil || len(g.data) < g.w*g.h {
		return 0, false
	}

	spanX := g.meta.WorldMaxX - g.meta.WorldMinX
	spanZ := g.meta.WorldMaxZ - g.meta.WorldMinZ
	if spanX <= 0 || spanZ <= 0 {
		return 0, false
	}

	u := (worldX - g.meta.WorldMinX) / spanX * float64(g.w-1)
	v := (g.meta.WorldMaxZ - worldZ) / spanZ * float64(g.h-1)
	if u < 0 {
		u = 0
	} else if u > float64(g.w-1) {
		u = float64(g.w - 1)
	}
	if v < 0 {
		v = 0
	} else if v > float64(g.h-1) {
		v = float64(g.h - 1)
	}

	x0 := int(u)
	y0 := int(v)
	x1 := x0 + 1
	if x1 >= g.w {
		x1 = g.w - 1
	}
	y1 := y0 + 1
	if y1 >= g.h {
		y1 = g.h - 1
	}
	fx := u - float64(x0)
	fy := v - float64(y0)

	e00 := float64(g.data[y0*g.w+x0])
	e10 := float64(g.data[y0*g.w+x1])
	e01 := float64(g.data[y1*g.w+x0])
	e11 := float64(g.data[y1*g.w+x1])

	e0 := e00 + (e10-e00)*fx
	e1 := e01 + (e11-e01)*fx
	norm := (e0 + (e1-e0)*fy) / 65535.0
	return g.meta.MinHM + norm*(g.meta.MaxHM-g.meta.MinHM), true
}

// QueryElevation performs O(1) bilinear interpolation on the loaded heightmap
// and clamps submerged seabed/riverbed values up to the map's water_level_m.
func (s *Store) QueryElevation(worldX, worldZ float64) (float64, bool) {
	elev, ok := s.QueryRawElevation(worldX, worldZ)
	if !ok {
		return 0, false
	}
	s.terrainMu.RLock()
	g := s.activeTerrain
	s.terrainMu.RUnlock()
	if g != nil && elev < g.meta.WaterLevelM {
		elev = g.meta.WaterLevelM
	}
	return elev, true
}

// NormalizedToWorld converts 8111 normalized minimap coordinates (nx, ny in [0,1])
// to War Thunder world (X, Z) meters, matching tools/terrain_extract/map_align.py.
func NormalizedToWorld(nx, ny float64, mapInfo map[string]any) (worldX, worldZ float64, ok bool) {
	if mapInfo == nil {
		return 0, 0, false
	}
	mmin, ok0 := extractPair(mapInfo["map_min"])
	mmax, ok1 := extractPair(mapInfo["map_max"])
	if !ok0 || !ok1 {
		return 0, 0, false
	}
	wx := mmin[0] + nx*(mmax[0]-mmin[0])
	wz := mmax[1] - ny*(mmax[1]-mmin[1])
	return wx, wz, true
}

// WorldToNormalized converts War Thunder world (X, Z) meters to 8111 normalized
// minimap coordinates (nx, ny), matching tools/terrain_extract/map_align.py.
func WorldToNormalized(worldX, worldZ float64, mapInfo map[string]any) (nx, ny float64, ok bool) {
	if mapInfo == nil {
		return 0, 0, false
	}
	mmin, ok0 := extractPair(mapInfo["map_min"])
	mmax, ok1 := extractPair(mapInfo["map_max"])
	if !ok0 || !ok1 {
		return 0, 0, false
	}
	dx := mmax[0] - mmin[0]
	dz := mmax[1] - mmin[1]
	if math.Abs(dx) < 1e-6 || math.Abs(dz) < 1e-6 {
		return 0, 0, false
	}
	nx = (worldX - mmin[0]) / dx
	ny = (mmax[1] - worldZ) / dz
	return nx, ny, true
}
