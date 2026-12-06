package offlinedata

import (
	"compress/gzip"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// EnsureCanopyLoaded lazily decompresses <level_id>.canopy.gz into the lock-free atomic cache.
// Missing, unreadable, or malformed canopy files degrade gracefully without affecting bare terrain.
func (s *Store) EnsureCanopyLoaded(levelID string) bool {
	snap := s.cur()
	if snap == nil {
		return false
	}
	lid := strings.ToLower(strings.TrimSpace(levelID))
	if lid == "" {
		return false
	}

	if cur := s.activeCanopy.Load(); cur != nil && cur.levelID == lid {
		return true
	}

	meta, ok := snap.terrainByID[lid]
	if !ok || meta.CanopyFile == "" || meta.CanopyW <= 1 || meta.CanopyH <= 1 {
		s.activeCanopy.Store(nil)
		return false
	}

	gzPath := filepath.Join(s.dataDir, "terrain", filepath.FromSlash(meta.CanopyFile))
	f, err := os.Open(gzPath)
	if err != nil {
		s.activeCanopy.Store(nil)
		return false
	}
	defer f.Close()

	gr, err := gzip.NewReader(f)
	if err != nil {
		s.activeCanopy.Store(nil)
		return false
	}
	defer gr.Close()

	raw, err := io.ReadAll(gr)
	if err != nil {
		s.activeCanopy.Store(nil)
		return false
	}

	expected := meta.CanopyW * meta.CanopyH
	if len(raw) < expected {
		s.activeCanopy.Store(nil)
		return false
	}

	scaleM := meta.CanopyScaleM
	if scaleM <= 0 {
		scaleM = 0.25
	}

	data := make([]uint8, expected)
	copy(data, raw[:expected])

	s.activeCanopy.Store(&activeCanopyGrid{
		levelID:     lid,
		worldMinX:   meta.WorldMinX,
		worldMinZ:   meta.WorldMinZ,
		worldMaxX:   meta.WorldMaxX,
		worldMaxZ:   meta.WorldMaxZ,
		waterLevelM: meta.WaterLevelM,
		w:           meta.CanopyW,
		h:           meta.CanopyH,
		scaleM:      scaleM,
		maxM:        meta.CanopyMaxM,
		forestPct:   meta.CanopyForestPct,
		data:        data,
	})
	return true
}

// SetActiveCanopyGrid loads an in-memory 2D canopy height grid (used for unit and isolation tests).
func (s *Store) SetActiveCanopyGrid(meta TerrainMapEntry, data []uint8) bool {
	if s == nil || meta.CanopyW <= 1 || meta.CanopyH <= 1 || len(data) < meta.CanopyW*meta.CanopyH {
		return false
	}
	scaleM := meta.CanopyScaleM
	if scaleM <= 0 {
		scaleM = 0.25
	}
	n := meta.CanopyW * meta.CanopyH
	cp := make([]uint8, n)
	copy(cp, data[:n])
	lid := strings.ToLower(strings.TrimSpace(meta.LevelID))
	if lid == "" {
		lid = "test_canopy"
	}
	s.activeCanopy.Store(&activeCanopyGrid{
		levelID:     lid,
		worldMinX:   meta.WorldMinX,
		worldMinZ:   meta.WorldMinZ,
		worldMaxX:   meta.WorldMaxX,
		worldMaxZ:   meta.WorldMaxZ,
		waterLevelM: meta.WaterLevelM,
		w:           meta.CanopyW,
		h:           meta.CanopyH,
		scaleM:      scaleM,
		maxM:        meta.CanopyMaxM,
		forestPct:   meta.CanopyForestPct,
		data:        cp,
	})
	return true
}

// UnloadCanopy releases the active canopy height grid from memory.
func (s *Store) UnloadCanopy() {
	if s == nil {
		return
	}
	s.activeCanopy.Store(nil)
}

// HasActiveCanopy reports whether a 2D canopy height grid is currently loaded.
func (s *Store) HasActiveCanopy() bool {
	if s == nil {
		return false
	}
	cg := s.activeCanopy.Load()
	return cg != nil && len(cg.data) > 0
}

// ActiveCanopyLevelID returns the currently loaded canopy level_id, or empty string.
func (s *Store) ActiveCanopyLevelID() string {
	if s == nil {
		return ""
	}
	cg := s.activeCanopy.Load()
	if cg == nil {
		return ""
	}
	return cg.levelID
}

// QueryCanopyHeight performs O(1) lock-free bilinear lookup on the loaded 2D canopy grid.
// Points over water (raw bare elevation <= waterLevelM + 0.05) strictly return 0m.
func (s *Store) QueryCanopyHeight(worldX, worldZ float64) (float64, bool) {
	if s == nil {
		return 0, false
	}
	cg := s.activeCanopy.Load()
	if cg == nil || len(cg.data) < cg.w*cg.h {
		return 0, false
	}
	if rawElev, okRaw := s.QueryRawElevation(worldX, worldZ); okRaw && rawElev <= cg.waterLevelM+0.05 {
		return 0, true
	}

	spanX := cg.worldMaxX - cg.worldMinX
	spanZ := cg.worldMaxZ - cg.worldMinZ
	if spanX <= 0 || spanZ <= 0 {
		return 0, false
	}

	u := (worldX - cg.worldMinX) / spanX * float64(cg.w-1)
	v := (cg.worldMaxZ - worldZ) / spanZ * float64(cg.h-1)
	if u < 0 {
		u = 0
	} else if u > float64(cg.w-1) {
		u = float64(cg.w - 1)
	}
	if v < 0 {
		v = 0
	} else if v > float64(cg.h-1) {
		v = float64(cg.h - 1)
	}

	x0 := int(u)
	y0 := int(v)
	x1 := x0 + 1
	if x1 >= cg.w {
		x1 = cg.w - 1
	}
	y1 := y0 + 1
	if y1 >= cg.h {
		y1 = cg.h - 1
	}
	fx := u - float64(x0)
	fy := v - float64(y0)

	c00 := float64(cg.data[y0*cg.w+x0])
	c10 := float64(cg.data[y0*cg.w+x1])
	c01 := float64(cg.data[y1*cg.w+x0])
	c11 := float64(cg.data[y1*cg.w+x1])

	c0 := c00 + (c10-c00)*fx
	c1 := c01 + (c11-c01)*fx
	return (c0 + (c1-c0)*fy) * cg.scaleM, true
}

// QueryEffectivePullupElevation returns bare terrain elevation, canopy height, and their sum
// exclusively for aircraft CFIT / pull-up safety warnings (never for bomb impact solving).
func (s *Store) QueryEffectivePullupElevation(worldX, worldZ float64) (bareElev, canopyM, effectiveElev float64, ok bool) {
	bareElev, ok = s.QueryElevation(worldX, worldZ)
	if !ok {
		return 0, 0, 0, false
	}
	if c, okC := s.QueryCanopyHeight(worldX, worldZ); okC && c > 0 {
		canopyM = c
	}
	return bareElev, canopyM, bareElev + canopyM, true
}
