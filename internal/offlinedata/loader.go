package offlinedata

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type activeTerrainGrid struct {
	meta TerrainMapEntry
	w    int
	h    int
	data []uint16
}

type activeCanopyGrid struct {
	levelID     string
	worldMinX   float64
	worldMinZ   float64
	worldMaxX   float64
	worldMaxZ   float64
	waterLevelM float64
	w           int
	h           int
	scaleM      float64
	maxM        float64
	forestPct   float64
	data        []uint8
}

type storeSnapshot struct {
	stats LoadStats

	aircraftByKey map[string]*AircraftSpec
	aircraftKeys  []string // sorted descending by key length for longest-prefix fallback
	aircraftList  []*AircraftSpec

	missilesByID map[string]MissileMeta
	missilesList []MissileMeta

	acMissilesByKey map[string]*AircraftMissileEntry
	acMissileKeys   []string

	bombsByID       map[string]BombSpec
	bombsList       []BombSpec
	bombsUniqueList []BombSpec
	acBombsByKey    map[string]*AircraftBombEntry
	acBombKeys      []string

	terrainMaps []TerrainMapEntry
	terrainByID map[string]TerrainMapEntry
}

// Store holds read-only offline War Thunder aircraft, missile, and terrain datasets.
type Store struct {
	baseDir string
	dataDir string
	snap    atomic.Pointer[storeSnapshot]

	envMu         sync.RWMutex
	envelopeCache map[string]*rawEnvelopeFile

	terrainMu     sync.RWMutex
	activeTerrain *activeTerrainGrid
	activeCanopy  atomic.Pointer[activeCanopyGrid]
}

// NewStore loads all offline JSON indexes from <baseDir>/data/.
// Missing or unreadable files degrade gracefully without blocking startup.
func NewStore(baseDir string) *Store {
	if strings.TrimSpace(baseDir) == "" {
		baseDir = "."
	}
	dataDir := filepath.Join(baseDir, "data")
	s := &Store{
		baseDir:       baseDir,
		dataDir:       dataDir,
		envelopeCache: make(map[string]*rawEnvelopeFile),
	}

	snap := loadSnapshot(dataDir)
	s.snap.Store(snap)

	fmt.Printf(
		"[离线资产底座] 加载完成 (%dms): 载机=%d (%dms) | 导弹=%d (%dms) | 载机导弹=%d (%dms) | 炸弹=%d (%dms) | 载机炸弹=%d (%dms) | 地形=%d (%dms) | 树冠=%d/%d (有林区=%d)\n",
		snap.stats.TotalLoadMs,
		snap.stats.AircraftSpecs.Count, snap.stats.AircraftSpecs.LoadMs,
		snap.stats.MissilesIndex.Count, snap.stats.MissilesIndex.LoadMs,
		snap.stats.AircraftMissiles.Count, snap.stats.AircraftMissiles.LoadMs,
		snap.stats.BombsPhysics.Count, snap.stats.BombsPhysics.LoadMs,
		snap.stats.AircraftBombs.Count, snap.stats.AircraftBombs.LoadMs,
		snap.stats.TerrainIndex.Count, snap.stats.TerrainIndex.LoadMs,
		snap.stats.CanopyIndex.Count, snap.stats.TerrainIndex.Count, snap.stats.CanopyForestMaps,
	)
	return s
}

func loadSnapshot(dataDir string) *storeSnapshot {
	snap := &storeSnapshot{
		stats:           LoadStats{DataDir: dataDir},
		aircraftByKey:   make(map[string]*AircraftSpec),
		missilesByID:    make(map[string]MissileMeta),
		acMissilesByKey: make(map[string]*AircraftMissileEntry),
		bombsByID:       make(map[string]BombSpec),
		acBombsByKey:    make(map[string]*AircraftBombEntry),
		terrainByID:     make(map[string]TerrainMapEntry),
	}
	tAll := time.Now()
	snap.loadAircraftSpecs(dataDir)
	snap.loadMissilesIndex(dataDir)
	snap.loadAircraftMissilesMap(dataDir)
	snap.loadBombsPhysics(dataDir)
	snap.loadAircraftBombsMap(dataDir)
	snap.loadTerrainIndex(dataDir)
	snap.stats.TotalLoadMs = time.Since(tAll).Milliseconds()
	return snap
}

func (s *Store) cur() *storeSnapshot {
	if s == nil {
		return nil
	}
	return s.snap.Load()
}

// DataDir returns the resolved <baseDir>/data directory path.
func (s *Store) DataDir() string {
	if s == nil {
		return ""
	}
	return s.dataDir
}

// Reload atomically reloads all offline JSON indexes and clears envelope/terrain caches.
func (s *Store) Reload() LoadStats {
	if s == nil {
		return LoadStats{}
	}
	newSnap := loadSnapshot(s.dataDir)
	s.snap.Store(newSnap)

	s.envMu.Lock()
	s.envelopeCache = make(map[string]*rawEnvelopeFile)
	s.envMu.Unlock()

	s.terrainMu.Lock()
	s.activeTerrain = nil
	s.terrainMu.Unlock()
	s.activeCanopy.Store(nil)

	fmt.Printf(
		"[离线资产底座] 热重载完成 (%dms): 载机=%d | 导弹=%d | 载机导弹=%d | 炸弹=%d | 载机炸弹=%d | 地形=%d | 树冠=%d/%d\n",
		newSnap.stats.TotalLoadMs,
		newSnap.stats.AircraftSpecs.Count,
		newSnap.stats.MissilesIndex.Count,
		newSnap.stats.AircraftMissiles.Count,
		newSnap.stats.BombsPhysics.Count,
		newSnap.stats.AircraftBombs.Count,
		newSnap.stats.TerrainIndex.Count,
		newSnap.stats.CanopyIndex.Count,
		newSnap.stats.TerrainIndex.Count,
	)
	return newSnap.stats
}

// Stats returns a snapshot of module load status and timings.
func (s *Store) Stats() LoadStats {
	snap := s.cur()
	if snap == nil {
		return LoadStats{}
	}
	return snap.stats
}

func (s *storeSnapshot) loadAircraftSpecs(dataDir string) {
	t0 := time.Now()
	p := filepath.Join(dataDir, "aircraft_specs.json")
	raw, err := os.ReadFile(p)
	if err != nil {
		s.stats.AircraftSpecs = ModuleLoadStat{Loaded: false, LoadMs: time.Since(t0).Milliseconds(), Error: err.Error()}
		return
	}
	var payload struct {
		Aircraft map[string]AircraftSpec `json:"aircraft"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		s.stats.AircraftSpecs = ModuleLoadStat{Loaded: false, LoadMs: time.Since(t0).Milliseconds(), Error: err.Error()}
		return
	}

	keySet := make(map[string]struct{}, len(payload.Aircraft)*2)
	addIndex := func(k string, spec *AircraftSpec) {
		if k == "" {
			return
		}
		if _, exists := s.aircraftByKey[k]; !exists {
			s.aircraftByKey[k] = spec
			keySet[k] = struct{}{}
		}
	}

	list := make([]*AircraftSpec, 0, len(payload.Aircraft))
	for mapKey, item := range payload.Aircraft {
		spec := item
		spec.ModelKey = cleanText(spec.ModelKey)
		if spec.ModelKey == "" {
			spec.ModelKey = cleanText(mapKey)
		}
		spec.RawID = cleanText(spec.RawID)
		spec.NameEn = cleanText(spec.NameEn)
		spec.NameZh = cleanText(spec.NameZh)
		spec.Category = strings.ToLower(cleanText(spec.Category))
		spec.Role = strings.ToLower(cleanText(spec.Role))
		spec.Country = strings.ToLower(cleanText(spec.Country))
		list = append(list, &spec)

		// Index exact lowercase keys first, then normalized, then country-stripped
		rawCandidates := []string{mapKey, spec.ModelKey, spec.RawID}
		rawCandidates = append(rawCandidates, spec.Aliases...)
		for _, c := range rawCandidates {
			low := strings.ToLower(cleanText(c))
			if low != "" {
				addIndex(low, &spec)
			}
		}
		for _, c := range rawCandidates {
			nk := NormalizeKey(c)
			if nk != "" {
				addIndex(nk, &spec)
				stripped := stripCountryPrefix(nk)
				if stripped != nk {
					addIndex(stripped, &spec)
				}
			}
		}
	}

	keys := make([]string, 0, len(keySet))
	for k := range keySet {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if len(keys[i]) != len(keys[j]) {
			return len(keys[i]) > len(keys[j])
		}
		return keys[i] < keys[j]
	})
	sort.Slice(list, func(i, j int) bool {
		return list[i].ModelKey < list[j].ModelKey
	})
	s.aircraftList = list
	s.aircraftKeys = keys
	s.stats.AircraftSpecs = ModuleLoadStat{
		Loaded: true,
		Count:  len(payload.Aircraft),
		LoadMs: time.Since(t0).Milliseconds(),
	}
}

func (s *storeSnapshot) loadMissilesIndex(dataDir string) {
	t0 := time.Now()
	p := filepath.Join(dataDir, "missiles_index.json")
	raw, err := os.ReadFile(p)
	if err != nil {
		s.stats.MissilesIndex = ModuleLoadStat{Loaded: false, LoadMs: time.Since(t0).Milliseconds(), Error: err.Error()}
		return
	}
	var payload struct {
		Missiles []MissileMeta `json:"missiles"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		s.stats.MissilesIndex = ModuleLoadStat{Loaded: false, LoadMs: time.Since(t0).Milliseconds(), Error: err.Error()}
		return
	}

	list := make([]MissileMeta, 0, len(payload.Missiles))
	for _, m := range payload.Missiles {
		m.MissileID = strings.ToLower(cleanText(m.MissileID))
		m.NameEn = cleanText(m.NameEn)
		m.NameZh = cleanText(m.NameZh)
		m.GuidanceType = strings.ToUpper(cleanText(m.GuidanceType))
		m.EnvelopeFile = cleanText(m.EnvelopeFile)
		if m.MissileID == "" {
			continue
		}
		s.missilesByID[m.MissileID] = m
		list = append(list, m)
	}
	s.missilesList = list
	s.stats.MissilesIndex = ModuleLoadStat{
		Loaded: true,
		Count:  len(list),
		LoadMs: time.Since(t0).Milliseconds(),
	}
}

func (s *storeSnapshot) loadAircraftMissilesMap(dataDir string) {
	t0 := time.Now()
	p := filepath.Join(dataDir, "aircraft_missiles_map.json")
	raw, err := os.ReadFile(p)
	if err != nil {
		s.stats.AircraftMissiles = ModuleLoadStat{Loaded: false, LoadMs: time.Since(t0).Milliseconds(), Error: err.Error()}
		return
	}
	var payload struct {
		Aircraft map[string]AircraftMissileEntry `json:"aircraft"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		s.stats.AircraftMissiles = ModuleLoadStat{Loaded: false, LoadMs: time.Since(t0).Milliseconds(), Error: err.Error()}
		return
	}

	keySet := make(map[string]struct{}, len(payload.Aircraft)*2)
	addIndex := func(k string, entry *AircraftMissileEntry) {
		if k == "" {
			return
		}
		if _, exists := s.acMissilesByKey[k]; !exists {
			s.acMissilesByKey[k] = entry
			keySet[k] = struct{}{}
		}
	}

	for mapKey, item := range payload.Aircraft {
		entry := item
		entry.ModelKey = cleanText(entry.ModelKey)
		entry.RawID = cleanText(entry.RawID)
		entry.NameEn = cleanText(entry.NameEn)
		entry.NameZh = cleanText(entry.NameZh)
		for i := range entry.Missiles {
			entry.Missiles[i].ID = strings.ToLower(cleanText(entry.Missiles[i].ID))
			entry.Missiles[i].NameEn = cleanText(entry.Missiles[i].NameEn)
			entry.Missiles[i].NameZh = cleanText(entry.Missiles[i].NameZh)
			entry.Missiles[i].GuidanceType = strings.ToUpper(cleanText(entry.Missiles[i].GuidanceType))
		}

		rawCandidates := []string{mapKey, entry.ModelKey, entry.RawID}
		rawCandidates = append(rawCandidates, entry.Aliases...)
		for _, c := range rawCandidates {
			low := strings.ToLower(cleanText(c))
			if low != "" {
				addIndex(low, &entry)
			}
		}
		for _, c := range rawCandidates {
			nk := NormalizeKey(c)
			if nk != "" {
				addIndex(nk, &entry)
				stripped := stripCountryPrefix(nk)
				if stripped != nk {
					addIndex(stripped, &entry)
				}
			}
		}
	}

	keys := make([]string, 0, len(keySet))
	for k := range keySet {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if len(keys[i]) != len(keys[j]) {
			return len(keys[i]) > len(keys[j])
		}
		return keys[i] < keys[j]
	})
	s.acMissileKeys = keys
	s.stats.AircraftMissiles = ModuleLoadStat{
		Loaded: true,
		Count:  len(payload.Aircraft),
		LoadMs: time.Since(t0).Milliseconds(),
	}
}

func (s *storeSnapshot) loadTerrainIndex(dataDir string) {
	t0 := time.Now()
	p := filepath.Join(dataDir, "terrain", "terrain_index.json")
	raw, err := os.ReadFile(p)
	if err != nil {
		s.stats.TerrainIndex = ModuleLoadStat{Loaded: false, LoadMs: time.Since(t0).Milliseconds(), Error: err.Error()}
		return
	}
	var payload struct {
		Maps []TerrainMapEntry `json:"maps"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		s.stats.TerrainIndex = ModuleLoadStat{Loaded: false, LoadMs: time.Since(t0).Milliseconds(), Error: err.Error()}
		return
	}

	maps := make([]TerrainMapEntry, 0, len(payload.Maps))
	canopyOK := 0
	canopyForest := 0
	for _, m := range payload.Maps {
		m.LevelID = strings.ToLower(cleanText(m.LevelID))
		m.NameZh = cleanText(m.NameZh)
		m.NameEn = cleanText(m.NameEn)
		m.File = cleanText(m.File)
		m.CanopyFile = cleanText(m.CanopyFile)
		m.CanopyStatus = strings.ToLower(cleanText(m.CanopyStatus))
		if m.LevelID == "" {
			continue
		}
		if m.CanopyFile != "" && m.CanopyW > 1 && m.CanopyH > 1 && m.CanopyStatus != "fallback_zero" {
			canopyOK++
			if m.CanopyMaxM > 0 {
				canopyForest++
			}
		}
		s.terrainByID[m.LevelID] = m
		maps = append(maps, m)
	}
	s.terrainMaps = maps
	ms := time.Since(t0).Milliseconds()
	s.stats.TerrainIndex = ModuleLoadStat{
		Loaded: true,
		Count:  len(maps),
		LoadMs: ms,
	}
	s.stats.CanopyIndex = ModuleLoadStat{
		Loaded: canopyOK > 0,
		Count:  canopyOK,
		LoadMs: ms,
	}
	s.stats.CanopyForestMaps = canopyForest
}

func (s *storeSnapshot) loadBombsPhysics(dataDir string) {
	t0 := time.Now()
	p := filepath.Join(dataDir, "bombs_physics.json")
	raw, err := os.ReadFile(p)
	if err != nil {
		s.stats.BombsPhysics = ModuleLoadStat{Loaded: false, LoadMs: time.Since(t0).Milliseconds(), Error: err.Error()}
		return
	}
	var payload struct {
		Bombs map[string]BombSpec `json:"bombs"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		s.stats.BombsPhysics = ModuleLoadStat{Loaded: false, LoadMs: time.Since(t0).Milliseconds(), Error: err.Error()}
		return
	}

	list := make([]BombSpec, 0, len(payload.Bombs))
	for mapKey, b := range payload.Bombs {
		bid := strings.ToLower(cleanText(b.BombID))
		if bid == "" {
			bid = strings.ToLower(cleanText(mapKey))
		}
		if bid == "" {
			continue
		}
		b.BombID = bid
		b.NameEn = cleanText(b.NameEn)
		b.NameZh = cleanText(b.NameZh)
		b.Category = strings.ToLower(cleanText(b.Category))
		if b.Category == "" {
			b.Category = "conventional"
		}
		b.BulletType = strings.ToLower(cleanText(b.BulletType))
		b.IconType = strings.ToLower(cleanText(b.IconType))
		s.bombsByID[bid] = b
		list = append(list, b)
	}
	sort.Slice(list, func(i, j int) bool {
		return list[i].BombID < list[j].BombID
	})
	s.bombsList = list
	s.bombsUniqueList = dedupBombSpecs(list)
	s.stats.BombsPhysics = ModuleLoadStat{
		Loaded: true,
		Count:  len(list),
		LoadMs: time.Since(t0).Milliseconds(),
	}
}

func (s *storeSnapshot) loadAircraftBombsMap(dataDir string) {
	t0 := time.Now()
	p := filepath.Join(dataDir, "aircraft_bombs_map.json")
	raw, err := os.ReadFile(p)
	if err != nil {
		s.stats.AircraftBombs = ModuleLoadStat{Loaded: false, LoadMs: time.Since(t0).Milliseconds(), Error: err.Error()}
		return
	}
	var payload struct {
		Aircraft map[string]AircraftBombEntry `json:"aircraft"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		s.stats.AircraftBombs = ModuleLoadStat{Loaded: false, LoadMs: time.Since(t0).Milliseconds(), Error: err.Error()}
		return
	}

	keySet := make(map[string]struct{}, len(payload.Aircraft)*2)
	addIndex := func(k string, entry *AircraftBombEntry) {
		if k == "" {
			return
		}
		if _, exists := s.acBombsByKey[k]; !exists {
			s.acBombsByKey[k] = entry
			keySet[k] = struct{}{}
		}
	}

	for mapKey, item := range payload.Aircraft {
		entry := item
		entry.ModelKey = cleanText(entry.ModelKey)
		entry.RawID = cleanText(entry.RawID)
		entry.NameEn = cleanText(entry.NameEn)
		entry.NameZh = cleanText(entry.NameZh)
		for i := range entry.Bombs {
			entry.Bombs[i].ID = strings.ToLower(cleanText(entry.Bombs[i].ID))
			entry.Bombs[i].NameEn = cleanText(entry.Bombs[i].NameEn)
			entry.Bombs[i].NameZh = cleanText(entry.Bombs[i].NameZh)
			entry.Bombs[i].Category = strings.ToLower(cleanText(entry.Bombs[i].Category))
		}

		rawCandidates := []string{mapKey, entry.ModelKey, entry.RawID}
		rawCandidates = append(rawCandidates, entry.Aliases...)
		for _, c := range rawCandidates {
			low := strings.ToLower(cleanText(c))
			if low != "" {
				addIndex(low, &entry)
			}
		}
		for _, c := range rawCandidates {
			nk := NormalizeKey(c)
			if nk != "" {
				addIndex(nk, &entry)
				stripped := stripCountryPrefix(nk)
				if stripped != nk {
					addIndex(stripped, &entry)
				}
			}
		}
	}

	keys := make([]string, 0, len(keySet))
	for k := range keySet {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if len(keys[i]) != len(keys[j]) {
			return len(keys[i]) > len(keys[j])
		}
		return keys[i] < keys[j]
	})
	s.acBombKeys = keys
	s.stats.AircraftBombs = ModuleLoadStat{
		Loaded: true,
		Count:  len(payload.Aircraft),
		LoadMs: time.Since(t0).Milliseconds(),
	}
}
