package modmgr

import (
	"archive/zip"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"wt-tactical-map/internal/offlinedata"
)

const activeSoundPackMetaFile = ".active_pack.json"

type activeSoundMeta struct {
	ActivePack string `json:"active_pack"`
}

// RefreshRunner abstracts the offline .blk extraction script runner for testability.
type RefreshRunner func(wtDir, stagingDir, scope string, logf func(stage string, pct int, msg string)) error

// Manager coordinates War Thunder Mod management (UserSkins, UserSights, sound/mod, config.blk)
// and read-only offline .blk data refresh with strict EAC safety guards.
type Manager struct {
	baseDir       string
	routesDir     string
	vaultDir      string
	configPath    string
	offlineStore  *offlinedata.Store
	onOfflineLoad func()

	isGameRunning     func() bool
	refreshRunner     RefreshRunner
	externalExtractor ExternalExtractorFunc

	mu        sync.Mutex
	cfg       Config
	autoDir   string
	refreshMu sync.Mutex
	refresh   RefreshStatus
}

// NewManager creates a Mod & Offline Data manager.
func NewManager(baseDir, routesDir string, offlineStore *offlinedata.Store, onOfflineReload func()) *Manager {
	if strings.TrimSpace(baseDir) == "" {
		baseDir = "."
	}
	if strings.TrimSpace(routesDir) == "" {
		routesDir = filepath.Join(baseDir, "routes")
	}
	m := &Manager{
		baseDir:       filepath.Clean(baseDir),
		routesDir:     filepath.Clean(routesDir),
		vaultDir:      filepath.Join(filepath.Clean(baseDir), "mod_vault"),
		configPath:    filepath.Join(filepath.Clean(routesDir), "modmgr_config.json"),
		offlineStore:  offlineStore,
		onOfflineLoad: onOfflineReload,
		isGameRunning: detectWTProcessRunning,
		refresh: RefreshStatus{
			Stage: "idle",
			Logs:  []string{},
		},
	}
	m.refreshRunner = m.defaultRefreshRunner
	m.loadConfig()
	return m
}

// SetIsGameRunningFn overrides process detection (intended for isolated unit tests).
func (m *Manager) SetIsGameRunningFn(fn func() bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if fn != nil {
		m.isGameRunning = fn
	} else {
		m.isGameRunning = detectWTProcessRunning
	}
}

// SetRefreshRunner overrides the offline extraction runner (intended for isolated unit tests).
func (m *Manager) SetRefreshRunner(fn RefreshRunner) {
	m.refreshMu.Lock()
	defer m.refreshMu.Unlock()
	if fn != nil {
		m.refreshRunner = fn
	} else {
		m.refreshRunner = m.defaultRefreshRunner
	}
}

// IsGameRunning returns true when War Thunder (aces.exe / aces-min-cpu.exe / aces_be.exe) is active.
func (m *Manager) IsGameRunning() bool {
	if m == nil || m.isGameRunning == nil {
		return false
	}
	return m.isGameRunning()
}

func (m *Manager) loadConfig() {
	raw, err := os.ReadFile(m.configPath)
	if err == nil && len(raw) > 0 {
		var cfg Config
		if json.Unmarshal(raw, &cfg) == nil {
			cfg.WTGameDir = strings.TrimSpace(cfg.WTGameDir)
			if cfg.WTGameDir != "" {
				cfg.WTGameDir = filepath.Clean(cfg.WTGameDir)
			}
			m.cfg = cfg
		}
	}
	if m.cfg.WTGameDir == "" {
		detected, _ := AutoDetectGameDir()
		if detected != "" {
			m.autoDir = detected
		} else {
			m.autoDir = DefaultWTGameDir
		}
	}
}

func (m *Manager) saveConfigLocked() error {
	if err := os.MkdirAll(filepath.Dir(m.configPath), 0o755); err != nil {
		return err
	}
	pretty, err := json.MarshalIndent(m.cfg, "", "  ")
	if err != nil {
		return err
	}
	tmp := m.configPath + ".tmp"
	if err := os.WriteFile(tmp, pretty, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, m.configPath)
}

func (m *Manager) resolvedGameDirLocked() (dir string, autoDetected bool) {
	if strings.TrimSpace(m.cfg.WTGameDir) != "" {
		return filepath.Clean(m.cfg.WTGameDir), false
	}
	if strings.TrimSpace(m.autoDir) != "" {
		return filepath.Clean(m.autoDir), true
	}
	return DefaultWTGameDir, true
}

func (m *Manager) requireValidGameDirLocked() (string, error) {
	dir, _ := m.resolvedGameDirLocked()
	st := InspectGameDir(dir)
	if !st.Valid {
		return "", fmt.Errorf("%w: %s", ErrInvalidGameDir, st.Message)
	}
	return st.Path, nil
}

func (m *Manager) requireWritableGameDirLocked() (string, error) {
	if m.IsGameRunning() {
		return "", ErrGameRunning
	}
	return m.requireValidGameDirLocked()
}

// GetGameDirStatus returns current game directory validation, client version, and running status.
func (m *Manager) GetGameDirStatus() GameDirStatus {
	m.mu.Lock()
	dir, auto := m.resolvedGameDirLocked()
	m.mu.Unlock()

	st := InspectGameDir(dir)
	st.AutoDetected = auto
	st.GameRunning = m.IsGameRunning()
	_, validCands := AutoDetectGameDir()
	st.Candidates = validCands
	return st
}

// SetGameDir validates and persists a user-specified War Thunder directory.
func (m *Manager) SetGameDir(rawDir string) (GameDirStatus, error) {
	clean := strings.TrimSpace(rawDir)
	if clean != "" {
		clean = filepath.Clean(clean)
	}
	st := InspectGameDir(clean)
	if !st.Valid {
		st.GameRunning = m.IsGameRunning()
		return st, fmt.Errorf("%w: %s", ErrInvalidGameDir, st.Message)
	}

	m.mu.Lock()
	m.cfg.WTGameDir = st.Path
	err := m.saveConfigLocked()
	m.mu.Unlock()
	if err != nil {
		return st, err
	}
	st.AutoDetected = false
	st.GameRunning = m.IsGameRunning()
	_, validCands := AutoDetectGameDir()
	st.Candidates = validCands
	return st, nil
}

// AutoDetectAndSaveGameDir probes common paths and saves the first valid War Thunder installation.
func (m *Manager) AutoDetectAndSaveGameDir() (GameDirStatus, error) {
	detected, cands := AutoDetectGameDir()
	if detected == "" {
		st := m.GetGameDirStatus()
		st.Candidates = cands
		return st, fmt.Errorf("%w: 未能自动探测到游戏目录，请手动输入路径", ErrInvalidGameDir)
	}
	m.mu.Lock()
	m.cfg.WTGameDir = detected
	err := m.saveConfigLocked()
	m.mu.Unlock()
	if err != nil {
		return GameDirStatus{}, err
	}
	st := InspectGameDir(detected)
	st.AutoDetected = true
	st.GameRunning = m.IsGameRunning()
	st.Candidates = cands
	return st, nil
}

// OpenSafeFolder opens a whitelisted Mod or data directory in Explorer.
func (m *Manager) OpenSafeFolder(kind, subPath string) error {
	m.mu.Lock()
	gameDir, _ := m.resolvedGameDirLocked()
	m.mu.Unlock()

	var target string
	var err error
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "game_root":
		st := InspectGameDir(gameDir)
		if !st.Valid {
			return ErrInvalidGameDir
		}
		target = st.Path
	case "skins":
		st := InspectGameDir(gameDir)
		if !st.Valid {
			return ErrInvalidGameDir
		}
		base, e := SafeResolveWithin(st.Path, "UserSkins")
		if e != nil {
			return e
		}
		_ = os.MkdirAll(base, 0o755)
		if strings.TrimSpace(subPath) != "" {
			target, err = SafeResolveWithin(base, subPath)
		} else {
			target = base
		}
	case "sights":
		st := InspectGameDir(gameDir)
		if !st.Valid {
			return ErrInvalidGameDir
		}
		base, e := SafeResolveWithin(st.Path, "UserSights")
		if e != nil {
			return e
		}
		_ = os.MkdirAll(base, 0o755)
		if strings.TrimSpace(subPath) != "" {
			target, err = SafeResolveWithin(base, subPath)
		} else {
			target = base
		}
	case "sounds":
		st := InspectGameDir(gameDir)
		if !st.Valid {
			return ErrInvalidGameDir
		}
		target, err = SafeResolveWithin(st.Path, "sound", "mod")
		if err == nil {
			_ = os.MkdirAll(target, 0o755)
		}
	case "vault":
		target = m.vaultDir
		_ = os.MkdirAll(target, 0o755)
	case "data":
		target = filepath.Join(m.baseDir, "data")
		_ = os.MkdirAll(target, 0o755)
	default:
		return fmt.Errorf("%w: 不支持的目录类型 %q", ErrPathViolation, kind)
	}
	if err != nil {
		return err
	}
	if _, statErr := os.Stat(target); statErr != nil {
		return fmt.Errorf("目标文件夹不存在: %w", statErr)
	}
	return OpenFolderInExplorer(target)
}

func (m *Manager) vaultSubDir(sub string) string {
	return filepath.Join(m.vaultDir, sub)
}

// ---------------- UserSkins ----------------

func isInternalModMetaFile(name string) bool {
	low := strings.ToLower(strings.TrimSpace(name))
	if low == galleryMetaFileName {
		return true
	}
	for _, cand := range coverPreviewCandidates {
		if low == cand {
			return true
		}
	}
	return false
}

func scanSkinDirStats(dirPath string) (fileCount int, sizeBytes int64, previewRel string) {
	for _, cand := range coverPreviewCandidates {
		p := filepath.Join(dirPath, cand)
		if info, err := os.Stat(p); err == nil && !info.IsDir() && info.Size() > 0 {
			previewRel = cand
			break
		}
	}
	_ = filepath.WalkDir(dirPath, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		if isInternalModMetaFile(d.Name()) {
			return nil
		}
		info, errInfo := d.Info()
		if errInfo != nil {
			return nil
		}
		fileCount++
		sizeBytes += info.Size()
		if previewRel == "" {
			ext := strings.ToLower(filepath.Ext(d.Name()))
			if ext == ".jpg" || ext == ".jpeg" || ext == ".png" || ext == ".webp" {
				if rel, errRel := filepath.Rel(dirPath, p); errRel == nil {
					previewRel = filepath.ToSlash(rel)
				}
			}
		}
		return nil
	})
	return fileCount, sizeBytes, previewRel
}

// ListSkins lists enabled skins in <WT_ROOT>/UserSkins and disabled skins in mod_vault/skins.
func (m *Manager) ListSkins() ([]SkinItem, error) {
	m.mu.Lock()
	gameDir, err := m.requireValidGameDirLocked()
	m.mu.Unlock()
	if err != nil {
		return nil, err
	}

	skinsRoot, err := SafeResolveWithin(gameDir, "UserSkins")
	if err != nil {
		return nil, err
	}
	vaultSkins := m.vaultSubDir("skins")

	var out []SkinItem
	scanRoot := func(root string, enabled bool) {
		entries, errRead := os.ReadDir(root)
		if errRead != nil {
			return
		}
		stateStr := "disabled"
		if enabled {
			stateStr = "enabled"
		}
		for _, ent := range entries {
			if !ent.IsDir() || ent.Type()&os.ModeSymlink != 0 {
				continue
			}
			name := ent.Name()
			if strings.HasPrefix(name, ".") || strings.HasSuffix(name, ".moving.tmp") {
				continue
			}
			full := filepath.Join(root, name)
			cnt, sz, prevRel := scanSkinDirStats(full)
			modTime := ""
			if info, errInfo := ent.Info(); errInfo == nil {
				modTime = info.ModTime().Format(time.RFC3339)
			}
			item := SkinItem{
				Name:       name,
				Enabled:    enabled,
				FileCount:  cnt,
				SizeBytes:  sz,
				HasPreview: prevRel != "",
				PreviewRel: prevRel,
				ModTime:    modTime,
			}
			if meta, ok := readGallerySourceMeta(full); ok {
				item.GallerySource = meta.Source
				item.GalleryItemID = meta.ItemID
			}
			if prevRel != "" {
				item.PreviewURL = fmt.Sprintf("/api/mods/skins/preview?name=%s&state=%s", urlQueryEscape(name), stateStr)
			}
			out = append(out, item)
		}
	}

	scanRoot(skinsRoot, true)
	scanRoot(vaultSkins, false)
	sort.Slice(out, func(i, j int) bool {
		if out[i].Enabled != out[j].Enabled {
			return out[i].Enabled
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out, nil
}

// ReadSkinPreview reads the first safe image preview inside a skin folder (max 10MB).
func (m *Manager) ReadSkinPreview(name, state string) ([]byte, string, error) {
	cleanName, err := ValidateSingleName(name)
	if err != nil {
		return nil, "", err
	}
	m.mu.Lock()
	gameDir, err := m.requireValidGameDirLocked()
	m.mu.Unlock()
	if err != nil {
		return nil, "", err
	}

	var skinDir string
	if state == "disabled" {
		skinDir, err = SafeResolveWithin(m.vaultSubDir("skins"), cleanName)
	} else {
		skinDir, err = SafeResolveWithin(gameDir, "UserSkins", cleanName)
	}
	if err != nil {
		return nil, "", err
	}
	_, _, prevRel := scanSkinDirStats(skinDir)
	if prevRel == "" {
		return nil, "", os.ErrNotExist
	}
	imgPath, err := SafeResolveWithin(skinDir, prevRel)
	if err != nil {
		return nil, "", err
	}
	info, err := os.Stat(imgPath)
	if err != nil {
		return nil, "", err
	}
	if info.Size() > 10<<20 {
		return nil, "", errors.New("预览图过大（超过 10MB）")
	}
	data, err := os.ReadFile(imgPath)
	if err != nil {
		return nil, "", err
	}
	ctype := "image/png"
	switch strings.ToLower(filepath.Ext(imgPath)) {
	case ".jpg", ".jpeg":
		ctype = "image/jpeg"
	case ".webp":
		ctype = "image/webp"
	}
	return data, ctype, nil
}

// ToggleSkin losslessly moves a skin directory between UserSkins and mod_vault/skins.
func (m *Manager) ToggleSkin(name string, enable bool) error {
	cleanName, err := ValidateSingleName(name)
	if err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()

	gameDir, err := m.requireWritableGameDirLocked()
	if err != nil {
		return err
	}
	enabledRoot, err := SafeResolveWithin(gameDir, "UserSkins")
	if err != nil {
		return err
	}
	disabledRoot := m.vaultSubDir("skins")

	var src, dst string
	if enable {
		src, err = SafeResolveWithin(disabledRoot, cleanName)
		if err != nil {
			return err
		}
		dst, err = SafeResolveWithin(enabledRoot, cleanName)
		if err != nil {
			return err
		}
	} else {
		src, err = SafeResolveWithin(enabledRoot, cleanName)
		if err != nil {
			return err
		}
		dst, err = SafeResolveWithin(disabledRoot, cleanName)
		if err != nil {
			return err
		}
	}
	if _, err := os.Stat(src); err != nil {
		return fmt.Errorf("未找到涂装目录 %q", cleanName)
	}
	if _, err := os.Stat(dst); err == nil {
		return fmt.Errorf("目标位置已存在同名涂装 %q，为防覆盖已拒绝操作", cleanName)
	}
	return safeMoveDir(src, dst)
}

// ImportSkinZip safely extracts a skin zip into <WT_ROOT>/UserSkins/<skin_name>.
func (m *Manager) ImportSkinZip(origFilename string, zr *zip.Reader) (string, int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	gameDir, err := m.requireWritableGameDirLocked()
	if err != nil {
		return "", 0, err
	}
	skinsRoot, err := SafeResolveWithin(gameDir, "UserSkins")
	if err != nil {
		return "", 0, err
	}
	if err := os.MkdirAll(skinsRoot, 0o755); err != nil {
		return "", 0, err
	}

	topDirs := make(map[string]bool)
	hasRootFiles := false
	for _, f := range zr.File {
		norm, errNorm := normalizeZipRelPath(f.Name)
		if errNorm != nil {
			return "", 0, errNorm
		}
		if isIgnoredZipJunk(norm) {
			continue
		}
		if f.Mode()&os.ModeSymlink != 0 {
			return "", 0, fmt.Errorf("%w: ZIP 内禁止符号链接 %q", ErrPathViolation, f.Name)
		}
		parts := strings.Split(norm, "/")
		if len(parts) == 1 && !f.FileInfo().IsDir() {
			hasRootFiles = true
		} else if len(parts) >= 1 && parts[0] != "" {
			topDirs[parts[0]] = true
		}
	}

	var targetDirName string
	var stripPrefix string
	if !hasRootFiles && len(topDirs) == 1 {
		for k := range topDirs {
			targetDirName = SanitizeFolderName(k)
			stripPrefix = k
		}
	} else {
		base := strings.TrimSuffix(filepath.Base(origFilename), filepath.Ext(origFilename))
		targetDirName = SanitizeFolderName(base)
	}
	targetDir, err := SafeResolveWithin(skinsRoot, targetDirName)
	if err != nil {
		return "", 0, err
	}
	if _, err := os.Stat(targetDir); err == nil {
		return "", 0, fmt.Errorf("UserSkins 中已存在同名涂装 %q", targetDirName)
	}

	tmpStage := targetDir + ".import.tmp"
	_ = os.RemoveAll(tmpStage)
	files, err := SafeExtractZip(zr, tmpStage, ZipExtractOptions{StripPrefix: stripPrefix})
	if err != nil {
		_ = os.RemoveAll(tmpStage)
		return "", 0, err
	}
	if len(files) == 0 {
		_ = os.RemoveAll(tmpStage)
		return "", 0, errors.New("压缩包中未包含有效涂装文件")
	}
	if err := os.Rename(tmpStage, targetDir); err != nil {
		_ = os.RemoveAll(tmpStage)
		return "", 0, err
	}
	return targetDirName, len(files), nil
}

// DeleteSkin permanently removes a skin folder only when confirm==true and game is not running.
func (m *Manager) DeleteSkin(name, state string, confirm bool) error {
	if !confirm {
		return errors.New("需要二次确认才能彻底删除涂装")
	}
	cleanName, err := ValidateSingleName(name)
	if err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()

	gameDir, err := m.requireWritableGameDirLocked()
	if err != nil {
		return err
	}
	var target string
	if state == "disabled" {
		target, err = SafeResolveWithin(m.vaultSubDir("skins"), cleanName)
	} else {
		target, err = SafeResolveWithin(gameDir, "UserSkins", cleanName)
	}
	if err != nil {
		return err
	}
	if _, err := os.Stat(target); err != nil {
		return fmt.Errorf("未找到涂装 %q", cleanName)
	}
	return os.RemoveAll(target)
}

// ---------------- UserSights ----------------

// ListSights groups enabled (<WT_ROOT>/UserSights) and disabled (mod_vault/sights) .blk files by vehicle.
func (m *Manager) ListSights() ([]SightVehicleGroup, error) {
	m.mu.Lock()
	gameDir, err := m.requireValidGameDirLocked()
	m.mu.Unlock()
	if err != nil {
		return nil, err
	}
	sightsRoot, err := SafeResolveWithin(gameDir, "UserSights")
	if err != nil {
		return nil, err
	}
	vaultSights := m.vaultSubDir("sights")

	groupMap := make(map[string]*SightVehicleGroup)
	ensureGroup := func(veh string) *SightVehicleGroup {
		g, ok := groupMap[veh]
		if !ok {
			g = &SightVehicleGroup{Vehicle: veh}
			groupMap[veh] = g
		}
		return g
	}

	scan := func(root string, enabled bool) {
		vehDirs, errRead := os.ReadDir(root)
		if errRead != nil {
			return
		}
		for _, vd := range vehDirs {
			if !vd.IsDir() || vd.Type()&os.ModeSymlink != 0 {
				continue
			}
			veh := vd.Name()
			if strings.HasPrefix(veh, ".") {
				continue
			}
			vehPath := filepath.Join(root, veh)
			files, errFiles := os.ReadDir(vehPath)
			if errFiles != nil {
				continue
			}
			for _, f := range files {
				if f.IsDir() || f.Type()&os.ModeSymlink != 0 {
					continue
				}
				if !strings.EqualFold(filepath.Ext(f.Name()), ".blk") {
					continue
				}
				info, errInfo := f.Info()
				var sz int64
				var mt string
				if errInfo == nil {
					sz = info.Size()
					mt = info.ModTime().Format(time.RFC3339)
				}
				g := ensureGroup(veh)
				if enabled {
					g.EnabledCount++
				} else {
					g.DisabledCount++
				}
				g.Files = append(g.Files, SightFileItem{
					Vehicle:   veh,
					FileName:  f.Name(),
					Enabled:   enabled,
					SizeBytes: sz,
					ModTime:   mt,
				})
			}
		}
	}

	scan(sightsRoot, true)
	scan(vaultSights, false)

	groups := make([]SightVehicleGroup, 0, len(groupMap))
	for _, g := range groupMap {
		sort.Slice(g.Files, func(i, j int) bool {
			if g.Files[i].Enabled != g.Files[j].Enabled {
				return g.Files[i].Enabled
			}
			return strings.ToLower(g.Files[i].FileName) < strings.ToLower(g.Files[j].FileName)
		})
		groups = append(groups, *g)
	}
	sort.Slice(groups, func(i, j int) bool {
		if groups[i].Vehicle == "all_tanks" && groups[j].Vehicle != "all_tanks" {
			return true
		}
		if groups[j].Vehicle == "all_tanks" && groups[i].Vehicle != "all_tanks" {
			return false
		}
		return strings.ToLower(groups[i].Vehicle) < strings.ToLower(groups[j].Vehicle)
	})
	return groups, nil
}

// ToggleSight losslessly moves one .blk sight between UserSights/<vehicle> and mod_vault/sights/<vehicle>.
func (m *Manager) ToggleSight(vehicle, fileName string, enable bool) error {
	veh, err := ValidateSingleName(vehicle)
	if err != nil {
		return err
	}
	fn, err := ValidateSingleName(fileName)
	if err != nil {
		return err
	}
	if !strings.EqualFold(filepath.Ext(fn), ".blk") {
		return fmt.Errorf("%w: 仅支持 .blk 瞄具文件", ErrPathViolation)
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	gameDir, err := m.requireWritableGameDirLocked()
	if err != nil {
		return err
	}
	enabledRoot, err := SafeResolveWithin(gameDir, "UserSights")
	if err != nil {
		return err
	}
	disabledRoot := m.vaultSubDir("sights")

	var src, dst string
	if enable {
		src, err = SafeResolveWithin(disabledRoot, veh, fn)
		if err != nil {
			return err
		}
		dst, err = SafeResolveWithin(enabledRoot, veh, fn)
		if err != nil {
			return err
		}
	} else {
		src, err = SafeResolveWithin(enabledRoot, veh, fn)
		if err != nil {
			return err
		}
		dst, err = SafeResolveWithin(disabledRoot, veh, fn)
		if err != nil {
			return err
		}
	}
	if _, err := os.Stat(src); err != nil {
		return fmt.Errorf("未找到瞄具文件 %s/%s", veh, fn)
	}
	if _, err := os.Stat(dst); err == nil {
		return fmt.Errorf("目标目录已存在同名瞄具 %s/%s", veh, fn)
	}
	return safeMoveFile(src, dst)
}

// ImportSightFile imports a single .blk sight file into UserSights/<vehicle>/ (default all_tanks).
func (m *Manager) ImportSightFile(vehicle, fileName string, data []byte) (string, string, error) {
	if strings.TrimSpace(vehicle) == "" {
		vehicle = "all_tanks"
	}
	veh, err := ValidateSingleName(vehicle)
	if err != nil {
		return "", "", err
	}
	fn, err := ValidateSingleName(filepath.Base(fileName))
	if err != nil {
		return "", "", err
	}
	if !strings.EqualFold(filepath.Ext(fn), ".blk") {
		return "", "", fmt.Errorf("%w: 仅允许导入 .blk 瞄具文件", ErrPathViolation)
	}
	if len(data) == 0 {
		return "", "", errors.New("瞄具文件内容为空")
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	gameDir, err := m.requireWritableGameDirLocked()
	if err != nil {
		return "", "", err
	}
	target, err := SafeResolveWithin(gameDir, "UserSights", veh, fn)
	if err != nil {
		return "", "", err
	}
	if _, err := os.Stat(target); err == nil {
		return "", "", fmt.Errorf("已存在同名瞄具 %s/%s", veh, fn)
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return "", "", err
	}
	if err := os.WriteFile(target, data, 0o644); err != nil {
		return "", "", err
	}
	return veh, fn, nil
}

// ImportSightZip imports .blk files from a zip archive safely into UserSights.
func (m *Manager) ImportSightZip(targetVehicle string, zr *zip.Reader) (int, error) {
	targetVeh := strings.TrimSpace(targetVehicle)
	if targetVeh != "" {
		var err error
		targetVeh, err = ValidateSingleName(targetVeh)
		if err != nil {
			return 0, err
		}
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	gameDir, err := m.requireWritableGameDirLocked()
	if err != nil {
		return 0, err
	}
	sightsRoot, err := SafeResolveWithin(gameDir, "UserSights")
	if err != nil {
		return 0, err
	}
	if err := os.MkdirAll(sightsRoot, 0o755); err != nil {
		return 0, err
	}

	tmpStage := filepath.Join(m.vaultDir, ".tmp_sight_import")
	_ = os.RemoveAll(tmpStage)
	defer os.RemoveAll(tmpStage)

	files, err := SafeExtractZip(zr, tmpStage, ZipExtractOptions{
		AllowedExts: map[string]bool{".blk": true},
	})
	if err != nil {
		return 0, err
	}
	if len(files) == 0 {
		return 0, errors.New("压缩包内未找到 .blk 瞄具文件")
	}

	count := 0
	for _, rel := range files {
		src := filepath.Join(tmpStage, filepath.FromSlash(rel))
		parts := strings.Split(rel, "/")
		var veh, fn string
		if targetVeh != "" {
			veh = targetVeh
			fn = SanitizeFolderName(path.Base(rel))
		} else if len(parts) >= 2 {
			// If wrapped in UserSights/<vehicle>/xxx.blk, strip UserSights
			idx := 0
			if strings.EqualFold(parts[0], "UserSights") && len(parts) >= 3 {
				idx = 1
			}
			veh = SanitizeFolderName(parts[idx])
			fn = SanitizeFolderName(parts[len(parts)-1])
		} else {
			veh = "all_tanks"
			fn = SanitizeFolderName(parts[0])
		}
		dst, errDst := SafeResolveWithin(sightsRoot, veh, fn)
		if errDst != nil {
			return count, errDst
		}
		if _, errStat := os.Stat(dst); errStat == nil {
			continue
		}
		if errMove := safeMoveFile(src, dst); errMove != nil {
			return count, errMove
		}
		count++
	}
	if count == 0 {
		return 0, errors.New("压缩包中的 .blk 瞄具在目标目录均已存在")
	}
	return count, nil
}

// DeleteSight permanently deletes a .blk sight file when confirm==true and game is not running.
func (m *Manager) DeleteSight(vehicle, fileName, state string, confirm bool) error {
	if !confirm {
		return errors.New("需要二次确认才能彻底删除瞄具")
	}
	veh, err := ValidateSingleName(vehicle)
	if err != nil {
		return err
	}
	fn, err := ValidateSingleName(fileName)
	if err != nil {
		return err
	}
	if !strings.EqualFold(filepath.Ext(fn), ".blk") {
		return fmt.Errorf("%w: 仅支持 .blk 瞄具文件", ErrPathViolation)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	gameDir, err := m.requireWritableGameDirLocked()
	if err != nil {
		return err
	}
	var target string
	if state == "disabled" {
		target, err = SafeResolveWithin(m.vaultSubDir("sights"), veh, fn)
	} else {
		target, err = SafeResolveWithin(gameDir, "UserSights", veh, fn)
	}
	if err != nil {
		return err
	}
	if _, err := os.Stat(target); err != nil {
		return fmt.Errorf("未找到瞄具文件 %s/%s", veh, fn)
	}
	return os.Remove(target)
}

// ---------------- sound/mod & config.blk ----------------

func (m *Manager) readActiveSoundPackLocked() string {
	metaPath := filepath.Join(m.vaultSubDir("sounds"), activeSoundPackMetaFile)
	raw, err := os.ReadFile(metaPath)
	if err != nil {
		return ""
	}
	var meta activeSoundMeta
	if json.Unmarshal(raw, &meta) != nil {
		return ""
	}
	return strings.TrimSpace(meta.ActivePack)
}

func (m *Manager) writeActiveSoundPackLocked(name string) error {
	dir := m.vaultSubDir("sounds")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	metaPath := filepath.Join(dir, activeSoundPackMetaFile)
	raw, _ := json.MarshalIndent(activeSoundMeta{ActivePack: name}, "", "  ")
	return os.WriteFile(metaPath, raw, 0o644)
}

func listSoundModFiles(soundModDir string) ([]string, int) {
	entries, err := os.ReadDir(soundModDir)
	if err != nil {
		return nil, 0
	}
	var files []string
	bankCnt := 0
	for _, ent := range entries {
		if ent.IsDir() || ent.Type()&os.ModeSymlink != 0 {
			continue
		}
		name := ent.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		files = append(files, name)
		if strings.EqualFold(filepath.Ext(name), ".bank") {
			bankCnt++
		}
	}
	sort.Strings(files)
	return files, bankCnt
}

func scanSoundPackStats(packDir string) (bankCount, fileCount int, sizeBytes int64, files []string, modTime string) {
	entries, err := os.ReadDir(packDir)
	if err != nil {
		return
	}
	for _, ent := range entries {
		if ent.IsDir() || ent.Type()&os.ModeSymlink != 0 {
			continue
		}
		name := ent.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		fileCount++
		files = append(files, name)
		if strings.EqualFold(filepath.Ext(name), ".bank") {
			bankCount++
		}
		if info, errInfo := ent.Info(); errInfo == nil {
			sizeBytes += info.Size()
			if modTime == "" {
				modTime = info.ModTime().Format(time.RFC3339)
			}
		}
	}
	sort.Strings(files)
	return
}

// ListSounds returns active sound/mod files, archived sound packs in mod_vault/sounds, and config.blk sound status.
func (m *Manager) ListSounds() (SoundsOverview, error) {
	m.mu.Lock()
	gameDir, err := m.requireValidGameDirLocked()
	activePack := m.readActiveSoundPackLocked()
	m.mu.Unlock()
	if err != nil {
		return SoundsOverview{}, err
	}

	soundModDir, err := SafeResolveWithin(gameDir, "sound", "mod")
	if err != nil {
		return SoundsOverview{}, err
	}
	activeFiles, activeBanks := listSoundModFiles(soundModDir)
	soundCfg := ReadSoundModConfig(gameDir)

	vaultSounds := m.vaultSubDir("sounds")
	packsMap := make(map[string]SoundPackItem)
	if entries, errRead := os.ReadDir(vaultSounds); errRead == nil {
		for _, ent := range entries {
			if !ent.IsDir() || ent.Type()&os.ModeSymlink != 0 {
				continue
			}
			name := ent.Name()
			if strings.HasPrefix(name, ".") {
				continue
			}
			bc, fc, sz, fl, mt := scanSoundPackStats(filepath.Join(vaultSounds, name))
			packsMap[name] = SoundPackItem{
				Name:      name,
				Active:    false,
				BankCount: bc,
				FileCount: fc,
				SizeBytes: sz,
				Files:     fl,
				ModTime:   mt,
			}
		}
	}

	unmanaged := false
	if len(activeFiles) > 0 {
		if activePack == "" {
			unmanaged = true
		} else {
			var sz int64
			var mt string
			for _, fn := range activeFiles {
				if info, errInfo := os.Stat(filepath.Join(soundModDir, fn)); errInfo == nil {
					sz += info.Size()
					if mt == "" {
						mt = info.ModTime().Format(time.RFC3339)
					}
				}
			}
			packsMap[activePack] = SoundPackItem{
				Name:      activePack,
				Active:    true,
				BankCount: activeBanks,
				FileCount: len(activeFiles),
				SizeBytes: sz,
				Files:     activeFiles,
				ModTime:   mt,
			}
		}
	} else if activePack != "" {
		// Active pack metadata stale (folder empty) -> mark inactive
		activePack = ""
	}

	packs := make([]SoundPackItem, 0, len(packsMap))
	for _, p := range packsMap {
		packs = append(packs, p)
	}
	sort.Slice(packs, func(i, j int) bool {
		if packs[i].Active != packs[j].Active {
			return packs[i].Active
		}
		return strings.ToLower(packs[i].Name) < strings.ToLower(packs[j].Name)
	})

	return SoundsOverview{
		ActivePack:      activePack,
		ActiveBankCount: activeBanks,
		ActiveFiles:     activeFiles,
		UnmanagedActive: unmanaged,
		Packs:           packs,
		SoundConfig:     soundCfg,
		GameRunning:     m.IsGameRunning(),
	}, nil
}

func (m *Manager) stowActiveSoundFilesLocked(soundModDir string) error {
	activeFiles, _ := listSoundModFiles(soundModDir)
	if len(activeFiles) == 0 {
		return nil
	}
	activePack := m.readActiveSoundPackLocked()
	if activePack == "" {
		activePack = "原有音效包_" + time.Now().Format("20060102_150405")
	}
	destPackDir, err := SafeResolveWithin(m.vaultSubDir("sounds"), activePack)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(destPackDir, 0o755); err != nil {
		return err
	}
	for _, fn := range activeFiles {
		src, errSrc := SafeResolveWithin(soundModDir, fn)
		if errSrc != nil {
			return errSrc
		}
		dst, errDst := SafeResolveWithin(destPackDir, fn)
		if errDst != nil {
			return errDst
		}
		if errMove := safeMoveFile(src, dst); errMove != nil {
			return errMove
		}
	}
	return m.writeActiveSoundPackLocked("")
}

// ActivateSoundPack performs mutually-exclusive switching of sound packs into <WT_ROOT>/sound/mod.
func (m *Manager) ActivateSoundPack(name string) error {
	packName, err := ValidateSingleName(name)
	if err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()

	gameDir, err := m.requireWritableGameDirLocked()
	if err != nil {
		return err
	}
	soundModDir, err := SafeResolveWithin(gameDir, "sound", "mod")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(soundModDir, 0o755); err != nil {
		return err
	}

	curActive := m.readActiveSoundPackLocked()
	activeFiles, _ := listSoundModFiles(soundModDir)
	if curActive == packName && len(activeFiles) > 0 {
		return nil
	}

	packDir, err := SafeResolveWithin(m.vaultSubDir("sounds"), packName)
	if err != nil {
		return err
	}
	packFiles, _ := listSoundModFiles(packDir)
	if len(packFiles) == 0 {
		return fmt.Errorf("音效包 %q 不存在或为空", packName)
	}

	if err := m.stowActiveSoundFilesLocked(soundModDir); err != nil {
		return err
	}
	for _, fn := range packFiles {
		src, errSrc := SafeResolveWithin(packDir, fn)
		if errSrc != nil {
			return errSrc
		}
		dst, errDst := SafeResolveWithin(soundModDir, fn)
		if errDst != nil {
			return errDst
		}
		if errMove := safeMoveFile(src, dst); errMove != nil {
			return errMove
		}
	}
	return m.writeActiveSoundPackLocked(packName)
}

// DeactivateSoundMod losslessly moves all files in <WT_ROOT>/sound/mod back into mod_vault/sounds.
func (m *Manager) DeactivateSoundMod() error {
	m.mu.Lock()
	defer m.mu.Unlock()

	gameDir, err := m.requireWritableGameDirLocked()
	if err != nil {
		return err
	}
	soundModDir, err := SafeResolveWithin(gameDir, "sound", "mod")
	if err != nil {
		return err
	}
	return m.stowActiveSoundFilesLocked(soundModDir)
}

// ArchiveCurrentSoundMod registers unmanaged files currently inside <WT_ROOT>/sound/mod under a named pack.
func (m *Manager) ArchiveCurrentSoundMod(packName string) (string, error) {
	cleanName, err := ValidateSingleName(packName)
	if err != nil {
		return "", err
	}
	m.mu.Lock()
	defer m.mu.Unlock()

	gameDir, err := m.requireWritableGameDirLocked()
	if err != nil {
		return "", err
	}
	soundModDir, err := SafeResolveWithin(gameDir, "sound", "mod")
	if err != nil {
		return "", err
	}
	activeFiles, _ := listSoundModFiles(soundModDir)
	if len(activeFiles) == 0 {
		return "", errors.New("当前 sound/mod 目录为空，无需归档")
	}
	packDir, err := SafeResolveWithin(m.vaultSubDir("sounds"), cleanName)
	if err != nil {
		return "", err
	}
	if _, err := os.Stat(packDir); err == nil {
		return "", fmt.Errorf("仓库中已存在同名音效包 %q", cleanName)
	}
	if err := os.MkdirAll(packDir, 0o755); err != nil {
		return "", err
	}
	if err := m.writeActiveSoundPackLocked(cleanName); err != nil {
		return "", err
	}
	return cleanName, nil
}

// ImportSoundZip imports a sound mod .zip into mod_vault/sounds/<packName> (requiring >= 1 .bank file).
func (m *Manager) ImportSoundZip(packName, origFilename string, zr *zip.Reader) (string, int, error) {
	if strings.TrimSpace(packName) == "" {
		base := strings.TrimSuffix(filepath.Base(origFilename), filepath.Ext(origFilename))
		packName = SanitizeFolderName(base)
	} else {
		var err error
		packName, err = ValidateSingleName(packName)
		if err != nil {
			return "", 0, err
		}
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if _, err := m.requireWritableGameDirLocked(); err != nil {
		return "", 0, err
	}

	packDir, err := SafeResolveWithin(m.vaultSubDir("sounds"), packName)
	if err != nil {
		return "", 0, err
	}
	if _, err := os.Stat(packDir); err == nil {
		return "", 0, fmt.Errorf("音效包 %q 已存在", packName)
	}

	tmpStage := packDir + ".import.tmp"
	_ = os.RemoveAll(tmpStage)
	files, err := SafeExtractZip(zr, tmpStage, ZipExtractOptions{})
	if err != nil {
		_ = os.RemoveAll(tmpStage)
		return "", 0, err
	}

	// Flatten nested sound/mod or wrapper folder to collect .bank/.fsb/.fev files at pack root.
	var bankCount int
	if err := os.MkdirAll(packDir, 0o755); err != nil {
		_ = os.RemoveAll(tmpStage)
		return "", 0, err
	}
	for _, rel := range files {
		ext := strings.ToLower(path.Ext(rel))
		if ext != ".bank" && ext != ".fsb" && ext != ".fev" && ext != ".txt" && ext != ".md" {
			continue
		}
		if ext == ".bank" {
			bankCount++
		}
		src := filepath.Join(tmpStage, filepath.FromSlash(rel))
		base := SanitizeFolderName(path.Base(rel))
		dst, errDst := SafeResolveWithin(packDir, base)
		if errDst != nil {
			continue
		}
		_ = safeMoveFile(src, dst)
	}
	_ = os.RemoveAll(tmpStage)

	if bankCount == 0 {
		_ = os.RemoveAll(packDir)
		return "", 0, errors.New("压缩包中未检测到 .bank 音效文件，已中止导入")
	}
	return packName, bankCount, nil
}

// DeleteSoundPack permanently deletes an archived sound pack when inactive, confirmed, and game is not running.
func (m *Manager) DeleteSoundPack(name string, confirm bool) error {
	if !confirm {
		return errors.New("需要二次确认才能彻底删除音效包")
	}
	packName, err := ValidateSingleName(name)
	if err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()

	if _, err := m.requireWritableGameDirLocked(); err != nil {
		return err
	}
	if m.readActiveSoundPackLocked() == packName {
		return errors.New("请先停用当前正在使用的音效包再删除")
	}
	packDir, err := SafeResolveWithin(m.vaultSubDir("sounds"), packName)
	if err != nil {
		return err
	}
	if _, err := os.Stat(packDir); err != nil {
		return fmt.Errorf("未找到音效包 %q", packName)
	}
	return os.RemoveAll(packDir)
}

// SetSoundConfigEnabled safely toggles sound{ enable_mod:b=... } in <WT_ROOT>/config.blk.
func (m *Manager) SetSoundConfigEnabled(enable bool) (SoundConfigStatus, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	gameDir, err := m.requireWritableGameDirLocked()
	if err != nil {
		return SoundConfigStatus{}, err
	}
	return SetSoundModEnabled(gameDir, enable)
}

func urlQueryEscape(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_' || c == '.' {
			b.WriteByte(c)
		} else {
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}
