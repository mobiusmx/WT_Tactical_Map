package airloadout

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

type Store struct {
	mu       sync.RWMutex
	filePath string
	userLib  UserLibraryFile
	builtins []AircraftEntry
}

func NewStore(baseDir string) *Store {
	if strings.TrimSpace(baseDir) == "" {
		baseDir = "."
	}
	s := &Store{
		filePath: filepath.Join(baseDir, "user_extensions", "air_loadouts.json"),
		userLib: UserLibraryFile{
			Version:  1,
			Aircraft: make(map[string]AircraftEntry),
		},
		builtins: BuiltinAircraftEntries(),
	}
	s.loadFromDisk()
	return s
}

func (s *Store) FilePath() string {
	return s.filePath
}

func (s *Store) loadFromDisk() {
	raw, err := os.ReadFile(s.filePath)
	if err != nil || len(raw) == 0 {
		return
	}
	var loaded UserLibraryFile
	if json.Unmarshal(raw, &loaded) != nil {
		return
	}
	if loaded.Aircraft == nil {
		loaded.Aircraft = make(map[string]AircraftEntry)
	}
	for k, e := range loaded.Aircraft {
		nk := NormalizeModelKey(k)
		if nk == "" {
			nk = NormalizeModelKey(e.ModelKey)
		}
		if nk == "" {
			continue
		}
		e.ModelKey = nk
		e.Source = "user"
		if e.DisplayName == "" {
			e.DisplayName = nk
		}
		loaded.Aircraft[nk] = e
		if nk != k {
			delete(loaded.Aircraft, k)
		}
	}
	s.userLib = loaded
}

func (s *Store) saveLocked() error {
	if err := os.MkdirAll(filepath.Dir(s.filePath), 0o755); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(s.userLib, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	tmp := s.filePath + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, s.filePath)
}

func clampRadius(v, minV, maxV int) int {
	if v < minV {
		return minV
	}
	if v > maxV {
		return maxV
	}
	return v
}

func matchEntryByKey(key string, entries []AircraftEntry) (AircraftEntry, bool) {
	if key == "" {
		return AircraftEntry{}, false
	}
	for _, e := range entries {
		if NormalizeModelKey(e.ModelKey) == key {
			return e, true
		}
	}
	// Longest alias / substring match
	bestLen := 0
	var best AircraftEntry
	found := false
	for _, e := range entries {
		candidates := append([]string{e.ModelKey}, e.Aliases...)
		for _, cand := range candidates {
			nc := NormalizeModelKey(cand)
			if nc == "" {
				continue
			}
			if nc == key {
				return e, true
			}
			if (strings.Contains(key, nc) || strings.Contains(nc, key)) && len(nc) > bestLen {
				bestLen = len(nc)
				best = e
				found = true
			}
		}
	}
	return best, found
}

// Resolve picks the active aircraft envelope using:
// 1. User custom library > 2. Built-in mainstream presets > 3. Speed/era fallback.
func (s *Store) Resolve(rawModel string, iasKmh, tasKmh, mach float64, preferredPresetID string) ResolvedAirEnvelope {
	key := NormalizeModelKey(rawModel)
	s.mu.RLock()
	userEntries := make([]AircraftEntry, 0, len(s.userLib.Aircraft))
	for _, e := range s.userLib.Aircraft {
		userEntries = append(userEntries, e)
	}
	builtins := s.builtins
	s.mu.RUnlock()

	pickPreset := func(presets []LoadoutPreset) (string, LoadoutPreset) {
		if len(presets) == 0 {
			return "", LoadoutPreset{}
		}
		if preferredPresetID != "" {
			for _, pr := range presets {
				if pr.ID == preferredPresetID {
					return pr.ID, pr
				}
			}
		}
		return presets[0].ID, presets[0]
	}

	if ue, ok := matchEntryByKey(key, userEntries); ok && len(ue.Presets) > 0 {
		pid, active := pickPreset(ue.Presets)
		return ResolvedAirEnvelope{
			ModelKey:       ue.ModelKey,
			DisplayName:    ue.DisplayName,
			Source:         "user",
			TierLabel:      "玩家自定义库",
			ActivePresetID: pid,
			ActivePreset:   active,
			Presets:        append([]LoadoutPreset(nil), ue.Presets...),
		}
	}

	if be, ok := matchEntryByKey(key, builtins); ok && len(be.Presets) > 0 {
		pid, active := pickPreset(be.Presets)
		return ResolvedAirEnvelope{
			ModelKey:       be.ModelKey,
			DisplayName:    be.DisplayName,
			Source:         "builtin",
			TierLabel:      "内置主流战机库",
			ActivePresetID: pid,
			ActivePreset:   active,
			Presets:        append([]LoadoutPreset(nil), be.Presets...),
		}
	}

	fb := ResolveFallback(rawModel, iasKmh, tasKmh, mach)
	pid, active := pickPreset(fb.Presets)
	fb.ActivePresetID = pid
	fb.ActivePreset = active
	return fb
}

func (s *Store) ListLibrary() (userList []AircraftEntry, builtinList []AircraftEntry) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	userList = make([]AircraftEntry, 0, len(s.userLib.Aircraft))
	for _, e := range s.userLib.Aircraft {
		cp := e
		cp.Presets = append([]LoadoutPreset(nil), e.Presets...)
		userList = append(userList, cp)
	}
	sort.Slice(userList, func(i, j int) bool {
		return userList[i].ModelKey < userList[j].ModelKey
	})

	builtinList = make([]AircraftEntry, len(s.builtins))
	for i, e := range s.builtins {
		cp := e
		cp.Presets = append([]LoadoutPreset(nil), e.Presets...)
		builtinList[i] = cp
	}
	return userList, builtinList
}

func (s *Store) UpsertUserPreset(in UpsertPresetInput) (AircraftEntry, error) {
	key := NormalizeModelKey(in.ModelKey)
	if key == "" {
		return AircraftEntry{}, errors.New("飞机代号不能为空")
	}
	presetName := strings.TrimSpace(in.PresetName)
	if presetName == "" {
		presetName = "自定义挂载"
	}
	cleanBombIDs, defBombID := sanitizePresetBombs(in.BombIDs, in.DefaultBombID)
	innerM := in.InnerRadiusM
	outerM := in.OuterRadiusM
	if (len(in.MissileIDs) > 0 || len(cleanBombIDs) > 0) && innerM <= 0 && outerM <= 0 {
		innerM = 3500
		outerM = 22000
	}
	innerM = clampRadius(innerM, 100, 150000)
	outerM = clampRadius(outerM, 100, 150000)
	if outerM < innerM {
		outerM = innerM
	}
	var cleanMissileIDs []string
	if len(in.MissileIDs) > 0 {
		seen := make(map[string]bool, len(in.MissileIDs))
		for _, mid := range in.MissileIDs {
			m := strings.ToLower(strings.TrimSpace(mid))
			if m != "" && !seen[m] {
				seen[m] = true
				cleanMissileIDs = append(cleanMissileIDs, m)
			}
		}
	}
	pid := strings.TrimSpace(in.PresetID)
	if pid == "" {
		pid = fmt.Sprintf("u_%d", time.Now().UnixMilli()%10000000)
	}
	innerLbl := strings.TrimSpace(in.InnerLabel)
	if innerLbl == "" {
		innerLbl = "格斗 NEZ"
	}
	outerLbl := strings.TrimSpace(in.OuterLabel)
	if outerLbl == "" {
		outerLbl = presetName
	}

	newPreset := LoadoutPreset{
		ID:            pid,
		Name:          presetName,
		InnerRadiusM:  innerM,
		OuterRadiusM:  outerM,
		InnerLabel:    innerLbl,
		OuterLabel:    outerLbl,
		Note:          strings.TrimSpace(in.Note),
		MissileIDs:    cleanMissileIDs,
		BombIDs:       cleanBombIDs,
		DefaultBombID: defBombID,
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	entry, exists := s.userLib.Aircraft[key]
	if !exists {
		disp := strings.TrimSpace(in.DisplayName)
		if disp == "" {
			if be, ok := matchEntryByKey(key, s.builtins); ok {
				disp = be.DisplayName
			} else {
				disp = strings.TrimSpace(in.ModelKey)
			}
		}
		entry = AircraftEntry{
			ModelKey:    key,
			DisplayName: disp,
			Source:      "user",
		}
	} else if strings.TrimSpace(in.DisplayName) != "" {
		entry.DisplayName = strings.TrimSpace(in.DisplayName)
	}

	replaced := false
	for i := range entry.Presets {
		if entry.Presets[i].ID == pid {
			entry.Presets[i] = newPreset
			replaced = true
			break
		}
	}
	if !replaced {
		entry.Presets = append(entry.Presets, newPreset)
	}
	entry.Source = "user"
	entry.UpdatedAt = time.Now().Unix()

	s.userLib.Aircraft[key] = entry
	if err := s.saveLocked(); err != nil {
		return AircraftEntry{}, err
	}
	return entry, nil
}

func (s *Store) DeleteUserPreset(modelKey, presetID string) error {
	key := NormalizeModelKey(modelKey)
	if key == "" {
		return errors.New("飞机代号不能为空")
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	entry, ok := s.userLib.Aircraft[key]
	if !ok {
		return nil
	}
	if strings.TrimSpace(presetID) == "" {
		delete(s.userLib.Aircraft, key)
	} else {
		kept := entry.Presets[:0]
		for _, pr := range entry.Presets {
			if pr.ID != presetID {
				kept = append(kept, pr)
			}
		}
		if len(kept) == 0 {
			delete(s.userLib.Aircraft, key)
		} else {
			entry.Presets = kept
			entry.UpdatedAt = time.Now().Unix()
			s.userLib.Aircraft[key] = entry
		}
	}
	return s.saveLocked()
}

func (s *Store) ExportUserJSON() ([]byte, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return json.MarshalIndent(s.userLib, "", "  ")
}

func (s *Store) ImportUserJSON(raw []byte, merge bool) (int, error) {
	var incoming UserLibraryFile
	if err := json.Unmarshal(raw, &incoming); err != nil {
		return 0, fmt.Errorf("JSON 解析失败: %w", err)
	}
	if len(incoming.Aircraft) == 0 {
		return 0, errors.New("导入文件中没有可用的机型配置")
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if !merge {
		s.userLib.Aircraft = make(map[string]AircraftEntry)
	}
	count := 0
	for k, e := range incoming.Aircraft {
		nk := NormalizeModelKey(k)
		if nk == "" {
			nk = NormalizeModelKey(e.ModelKey)
		}
		if nk == "" || len(e.Presets) == 0 {
			continue
		}
		e.ModelKey = nk
		e.Source = "user"
		if e.DisplayName == "" {
			e.DisplayName = nk
		}
		for i := range e.Presets {
			e.Presets[i].InnerRadiusM = clampRadius(e.Presets[i].InnerRadiusM, 100, 150000)
			e.Presets[i].OuterRadiusM = clampRadius(e.Presets[i].OuterRadiusM, e.Presets[i].InnerRadiusM, 150000)
			e.Presets[i].BombIDs, e.Presets[i].DefaultBombID = sanitizePresetBombs(e.Presets[i].BombIDs, e.Presets[i].DefaultBombID)
			if strings.TrimSpace(e.Presets[i].ID) == "" {
				e.Presets[i].ID = fmt.Sprintf("imp_%d_%d", count, i)
			}
		}
		s.userLib.Aircraft[nk] = e
		count++
	}
	if err := s.saveLocked(); err != nil {
		return 0, err
	}
	return count, nil
}

func sanitizePresetBombs(bombIDs []string, defBomb string) ([]string, string) {
	var clean []string
	seen := make(map[string]bool, len(bombIDs)+1)
	for _, raw := range bombIDs {
		b := strings.ToLower(strings.TrimSpace(raw))
		if b != "" && !seen[b] {
			seen[b] = true
			clean = append(clean, b)
		}
	}
	def := strings.ToLower(strings.TrimSpace(defBomb))
	if def != "" && !seen[def] {
		clean = append([]string{def}, clean...)
	}
	if def == "" && len(clean) > 0 {
		def = clean[0]
	}
	return clean, def
}

// FindPreset looks up a preset by modelKey and presetID (user library first, then builtins).
func (s *Store) FindPreset(modelKey, presetID string) (LoadoutPreset, bool) {
	if s == nil {
		return LoadoutPreset{}, false
	}
	key := NormalizeModelKey(modelKey)
	pid := strings.TrimSpace(presetID)
	if key == "" || pid == "" {
		return LoadoutPreset{}, false
	}
	s.mu.RLock()
	userEntries := make([]AircraftEntry, 0, len(s.userLib.Aircraft))
	for _, e := range s.userLib.Aircraft {
		userEntries = append(userEntries, e)
	}
	builtins := s.builtins
	s.mu.RUnlock()

	if ue, ok := matchEntryByKey(key, userEntries); ok {
		for _, pr := range ue.Presets {
			if pr.ID == pid {
				return pr, true
			}
		}
	}
	if be, ok := matchEntryByKey(key, builtins); ok {
		for _, pr := range be.Presets {
			if pr.ID == pid {
				return pr, true
			}
		}
	}
	return LoadoutPreset{}, false
}
