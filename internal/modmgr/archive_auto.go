package modmgr

import (
	"archive/zip"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"time"
)

const (
	galleryMetaFileName   = ".wt_gallery_meta.json"
	sightGalleryIndexFile = ".sight_gallery_index.json"
)

var coverPreviewCandidates = []string{
	".wt_preview.jpg",
	".wt_preview.jpeg",
	".wt_preview.png",
	".wt_preview.webp",
}

// GalleryItemKey returns a canonical "source:item_id" lookup key when itemID is non-empty.
func GalleryItemKey(source, itemID string) string {
	src := strings.ToLower(strings.TrimSpace(source))
	id := strings.TrimSpace(itemID)
	if src == "" || id == "" {
		return ""
	}
	return src + ":" + id
}

// ExternalExtractorFunc extracts an archive (.7z/.rar) into destDir.
type ExternalExtractorFunc func(archivePath, ext, destDir string) error

// AutoImportOptions configures automatic archive detection, classification, and installation.
type AutoImportOptions struct {
	OrigFilename  string
	VehicleHint   string
	CategoryHint  string // optional: "skin" | "sight" | "sound"
	Source        string
	SourceItemID  string
	SourceTitle   string
	SourcePageURL string
	ThumbURL      string
	PreviewData   []byte
	PreviewCT     string
}

// AutoImportResult summarizes where and how the imported mod landed.
type AutoImportResult struct {
	Category    string `json:"category"` // "skin" | "sight" | "sound"
	Name        string `json:"name"`
	Vehicle     string `json:"vehicle,omitempty"`
	FileCount   int    `json:"file_count"`
	StashedOnly bool   `json:"stashed_only"`
	TargetPath  string `json:"target_path"`
	Message     string `json:"message"`
}

// SetExternalExtractor overrides external .7z/.rar extraction (intended for unit tests).
func (m *Manager) SetExternalExtractor(fn ExternalExtractorFunc) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.externalExtractor = fn
}

func defaultExternalExtract(archivePath, ext, destDir string) error {
	// 1. Try 7-Zip
	if exe := find7zExecutable(); exe != "" {
		cmd := exec.Command(exe, "x", "-y", "-o"+destDir, archivePath)
		if out, err := cmd.CombinedOutput(); err == nil {
			return nil
		} else if ext == ".7z" {
			// If 7z failed on .7z, still allow tar fallback below, otherwise keep error context
			_ = out
		}
	}

	// 2. Try UnRAR / WinRAR for .rar
	if ext == ".rar" {
		if exe := findWinRARExecutable(); exe != "" {
			cmd := exec.Command(exe, "x", "-y", "-o+", archivePath, destDir+string(filepath.Separator))
			if _, err := cmd.CombinedOutput(); err == nil {
				return nil
			}
		}
	}

	// 3. Try Windows built-in bsdtar (supports .7z and common .rar formats on Win10/11)
	if tarExe := findTarExecutable(); tarExe != "" {
		cmd := exec.Command(tarExe, "-xf", archivePath, "-C", destDir)
		if _, err := cmd.CombinedOutput(); err == nil {
			return nil
		}
	}

	return fmt.Errorf("无法解压 %s 文件：未检测到可用的 7-Zip 或 WinRAR（或系统 tar 不支持该压缩格式）。请安装 7-Zip / WinRAR 后重试，或先转为 .zip 格式导入", ext)
}

func find7zExecutable() string {
	if p, err := exec.LookPath("7z"); err == nil {
		return p
	}
	for _, cand := range []string{
		`C:\Program Files\7-Zip\7z.exe`,
		`C:\Program Files (x86)\7-Zip\7z.exe`,
		`D:\Program Files\7-Zip\7z.exe`,
		`D:\7-Zip\7z.exe`,
	} {
		if info, err := os.Stat(cand); err == nil && !info.IsDir() {
			return cand
		}
	}
	return ""
}

func findWinRARExecutable() string {
	for _, name := range []string{"unrar", "winrar"} {
		if p, err := exec.LookPath(name); err == nil {
			return p
		}
	}
	for _, cand := range []string{
		`C:\Program Files\WinRAR\UnRAR.exe`,
		`C:\Program Files\WinRAR\WinRAR.exe`,
		`C:\Program Files (x86)\WinRAR\UnRAR.exe`,
		`D:\Program Files\WinRAR\UnRAR.exe`,
	} {
		if info, err := os.Stat(cand); err == nil && !info.IsDir() {
			return cand
		}
	}
	return ""
}

func findTarExecutable() string {
	if p, err := exec.LookPath("tar"); err == nil {
		return p
	}
	sysTar := `C:\Windows\System32\tar.exe`
	if info, err := os.Stat(sysTar); err == nil && !info.IsDir() {
		return sysTar
	}
	return ""
}

// AuditExtractedTree verifies an extracted staging directory contains no symlinks, path escapes,
// or dangerous executable files, and returns normalized forward-slash relative file paths.
func AuditExtractedTree(stageDir string) ([]string, error) {
	absStage, err := filepath.Abs(filepath.Clean(stageDir))
	if err != nil {
		return nil, err
	}
	if err := rejectSymlinksBetween(absStage, absStage); err != nil {
		return nil, err
	}

	var relFiles []string
	var totalBytes int64

	err = filepath.WalkDir(absStage, func(p string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("%w: 压缩包内禁止包含符号链接 %s", ErrPathViolation, d.Name())
		}
		if p == absStage {
			return nil
		}
		relOS, errRel := filepath.Rel(absStage, p)
		if errRel != nil {
			return errRel
		}
		relSlash := filepath.ToSlash(relOS)
		norm, errNorm := normalizeZipRelPath(relSlash)
		if errNorm != nil {
			return errNorm
		}
		if isIgnoredZipJunk(norm) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			_ = os.Remove(p)
			return nil
		}
		if _, errSafe := SafeResolveWithin(absStage, norm); errSafe != nil {
			return errSafe
		}
		if d.IsDir() {
			return nil
		}

		ext := strings.ToLower(path.Ext(norm))
		if dangerousExtensions[ext] {
			return fmt.Errorf("%w: 拒绝危险可执行文件 %q", ErrPathViolation, norm)
		}
		if len(relFiles) >= defaultMaxZipFiles {
			return fmt.Errorf("压缩包文件数量超过上限 (%d)", defaultMaxZipFiles)
		}
		info, errInfo := d.Info()
		if errInfo != nil {
			return errInfo
		}
		if info.Size() > maxSingleZipFileBytes {
			return fmt.Errorf("压缩包单文件 %q 体积超过上限", norm)
		}
		totalBytes += info.Size()
		if totalBytes > defaultMaxZipTotalBytes {
			return errors.New("压缩包解压总大小超过上限")
		}
		relFiles = append(relFiles, norm)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return relFiles, nil
}

// ClassifyExtractedFiles inspects extracted relative paths to determine skin | sight | sound.
func ClassifyExtractedFiles(relFiles []string, categoryHint string) (string, error) {
	if len(relFiles) == 0 {
		return "", errors.New("压缩包内未包含有效文件")
	}
	hasBank := false
	hasTex := false
	hasBlk := false
	for _, rel := range relFiles {
		ext := strings.ToLower(path.Ext(rel))
		switch ext {
		case ".bank":
			hasBank = true
		case ".dds", ".tga":
			hasTex = true
		case ".blk":
			hasBlk = true
		}
	}

	if hasBank {
		return "sound", nil
	}
	if hasTex && hasBlk {
		return "skin", nil
	}
	if hasBlk && !hasTex {
		return "sight", nil
	}
	if hasTex && strings.EqualFold(strings.TrimSpace(categoryHint), "skin") {
		return "skin", nil
	}
	if hasTex {
		return "skin", nil
	}
	return "", errors.New("无法自动识别压缩包模组类型（未发现 .dds/.tga 涂装、.blk 瞄具或 .bank 音效文件）")
}

// ImportArchiveAuto extracts .zip/.7z/.rar/.blk into an isolated sandbox, audits safety,
// classifies the mod type, and installs it to the target directory or stashes it in mod_vault/ when game is running.
func (m *Manager) ImportArchiveAuto(archivePath string, opts AutoImportOptions) (AutoImportResult, error) {
	origName := strings.TrimSpace(opts.OrigFilename)
	if origName == "" {
		origName = filepath.Base(archivePath)
	}
	ext := strings.ToLower(filepath.Ext(origName))
	if ext == "" {
		ext = strings.ToLower(filepath.Ext(archivePath))
	}

	if ext != ".zip" && ext != ".7z" && ext != ".rar" && ext != ".blk" {
		return AutoImportResult{}, fmt.Errorf("不支持的文件格式 %q，仅支持 .zip / .7z / .rar / .blk", ext)
	}

	if err := os.MkdirAll(m.vaultDir, 0o755); err != nil {
		return AutoImportResult{}, err
	}
	stageDir, err := os.MkdirTemp(m.vaultDir, ".tmp_auto_import_*")
	if err != nil {
		return AutoImportResult{}, err
	}
	defer os.RemoveAll(stageDir)

	var relFiles []string
	if ext == ".blk" {
		info, errStat := os.Stat(archivePath)
		if errStat != nil {
			return AutoImportResult{}, errStat
		}
		if info.Size() == 0 {
			return AutoImportResult{}, errors.New("瞄具 .blk 文件内容为空")
		}
		if info.Size() > 8<<20 {
			return AutoImportResult{}, errors.New("单个 .blk 瞄具文件过大（超过 8MB）")
		}
		fn := SanitizeFolderName(filepath.Base(origName))
		if !strings.EqualFold(filepath.Ext(fn), ".blk") {
			fn += ".blk"
		}
		dst, errRes := SafeResolveWithin(stageDir, fn)
		if errRes != nil {
			return AutoImportResult{}, errRes
		}
		if errCopy := copySingleFile(archivePath, dst); errCopy != nil {
			return AutoImportResult{}, errCopy
		}
		relFiles = []string{fn}
	} else if ext == ".zip" {
		zr, errZip := zip.OpenReader(archivePath)
		if errZip != nil {
			return AutoImportResult{}, fmt.Errorf("无效的 ZIP 压缩包: %w", errZip)
		}
		files, errExt := SafeExtractZip(&zr.Reader, stageDir, ZipExtractOptions{})
		_ = zr.Close()
		if errExt != nil {
			return AutoImportResult{}, errExt
		}
		relFiles = files
	} else {
		m.mu.Lock()
		extFn := m.externalExtractor
		m.mu.Unlock()
		if extFn == nil {
			extFn = defaultExternalExtract
		}
		if errExt := extFn(archivePath, ext, stageDir); errExt != nil {
			return AutoImportResult{}, errExt
		}
		files, errAudit := AuditExtractedTree(stageDir)
		if errAudit != nil {
			return AutoImportResult{}, errAudit
		}
		relFiles = files
	}

	category, errCls := ClassifyExtractedFiles(relFiles, opts.CategoryHint)
	if errCls != nil {
		return AutoImportResult{}, errCls
	}

	running := m.IsGameRunning()
	m.mu.Lock()
	defer m.mu.Unlock()

	var gameDir string
	if !running {
		var errDir error
		gameDir, errDir = m.requireValidGameDirLocked()
		if errDir != nil {
			return AutoImportResult{}, errDir
		}
	}

	baseTitle := SanitizeFolderName(strings.TrimSuffix(filepath.Base(origName), filepath.Ext(origName)))

	switch category {
	case "skin":
		return m.commitAutoSkinLocked(stageDir, relFiles, baseTitle, gameDir, running, opts)
	case "sight":
		return m.commitAutoSightLocked(stageDir, relFiles, opts.VehicleHint, gameDir, running, opts)
	case "sound":
		return m.commitAutoSoundLocked(stageDir, relFiles, baseTitle, running, opts)
	default:
		return AutoImportResult{}, fmt.Errorf("未知分类: %s", category)
	}
}

func detectSingleWrapperDir(relFiles []string) (dirName string, ok bool) {
	topDirs := make(map[string]bool)
	for _, rel := range relFiles {
		parts := strings.Split(rel, "/")
		if len(parts) < 2 {
			return "", false
		}
		topDirs[parts[0]] = true
		if len(topDirs) > 1 {
			return "", false
		}
	}
	for k := range topDirs {
		return k, true
	}
	return "", false
}

func uniqueFolderTarget(root, baseName string) (string, string, error) {
	clean := SanitizeFolderName(baseName)
	target, err := SafeResolveWithin(root, clean)
	if err != nil {
		return "", "", err
	}
	if _, errStat := os.Stat(target); errors.Is(errStat, os.ErrNotExist) {
		return clean, target, nil
	}
	for i := 2; i <= 99; i++ {
		cand := fmt.Sprintf("%s_%d", clean, i)
		t, errT := SafeResolveWithin(root, cand)
		if errT != nil {
			return "", "", errT
		}
		if _, errStat := os.Stat(t); errors.Is(errStat, os.ErrNotExist) {
			return cand, t, nil
		}
	}
	cand := fmt.Sprintf("%s_%d", clean, time.Now().Unix())
	t, errT := SafeResolveWithin(root, cand)
	return cand, t, errT
}

func writeCoverPreview(dir string, data []byte, contentType string) string {
	if len(data) == 0 || len(data) > 5<<20 {
		return ""
	}
	ct := strings.ToLower(strings.TrimSpace(strings.Split(contentType, ";")[0]))
	if !strings.HasPrefix(ct, "image/") {
		ct = strings.ToLower(strings.TrimSpace(http.DetectContentType(data)))
	}
	var filename string
	switch ct {
	case "image/png":
		filename = ".wt_preview.png"
	case "image/webp":
		filename = ".wt_preview.webp"
	case "image/jpeg", "image/jpg":
		filename = ".wt_preview.jpg"
	default:
		return ""
	}
	dst := filepath.Join(dir, filename)
	tmp := dst + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		_ = os.Remove(tmp)
		return ""
	}
	if err := os.Rename(tmp, dst); err != nil {
		_ = os.Remove(tmp)
		return ""
	}
	return filename
}

func readGallerySourceMeta(dir string) (GallerySourceMeta, bool) {
	raw, err := os.ReadFile(filepath.Join(dir, galleryMetaFileName))
	if err != nil || len(raw) == 0 {
		return GallerySourceMeta{}, false
	}
	var meta GallerySourceMeta
	if err := json.Unmarshal(raw, &meta); err != nil {
		return GallerySourceMeta{}, false
	}
	if strings.TrimSpace(meta.Source) == "" || strings.TrimSpace(meta.ItemID) == "" {
		return GallerySourceMeta{}, false
	}
	return meta, true
}

func writeGallerySourceMeta(dir string, opts AutoImportOptions, category string) {
	src := strings.ToLower(strings.TrimSpace(opts.Source))
	itemID := strings.TrimSpace(opts.SourceItemID)
	if src == "" || itemID == "" {
		return
	}
	meta := GallerySourceMeta{
		Source:      src,
		ItemID:      itemID,
		Title:       strings.TrimSpace(opts.SourceTitle),
		Category:    category,
		PageURL:     strings.TrimSpace(opts.SourcePageURL),
		ThumbURL:    strings.TrimSpace(opts.ThumbURL),
		InstalledAt: time.Now().Format(time.RFC3339),
	}
	pretty, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return
	}
	dst := filepath.Join(dir, galleryMetaFileName)
	tmp := dst + ".tmp"
	if err := os.WriteFile(tmp, pretty, 0o644); err != nil {
		_ = os.Remove(tmp)
		return
	}
	_ = os.Rename(tmp, dst)
}

type sightGalleryIndexEntry struct {
	Source   string   `json:"source"`
	ItemID   string   `json:"item_id"`
	Vehicle  string   `json:"vehicle"`
	Files    []string `json:"files"`
	PageURL  string   `json:"page_url,omitempty"`
	ThumbURL string   `json:"thumb_url,omitempty"`
}

func (m *Manager) loadSightGalleryIndexLocked() map[string]sightGalleryIndexEntry {
	out := make(map[string]sightGalleryIndexEntry)
	raw, err := os.ReadFile(filepath.Join(m.vaultDir, sightGalleryIndexFile))
	if err != nil || len(raw) == 0 {
		return out
	}
	_ = json.Unmarshal(raw, &out)
	return out
}

func (m *Manager) recordSightGalleryIndexLocked(opts AutoImportOptions, vehicle string, files []string) {
	key := GalleryItemKey(opts.Source, opts.SourceItemID)
	if key == "" || len(files) == 0 {
		return
	}
	idx := m.loadSightGalleryIndexLocked()
	idx[key] = sightGalleryIndexEntry{
		Source:   strings.ToLower(strings.TrimSpace(opts.Source)),
		ItemID:   strings.TrimSpace(opts.SourceItemID),
		Vehicle:  vehicle,
		Files:    files,
		PageURL:  strings.TrimSpace(opts.SourcePageURL),
		ThumbURL: strings.TrimSpace(opts.ThumbURL),
	}
	_ = os.MkdirAll(m.vaultDir, 0o755)
	pretty, err := json.MarshalIndent(idx, "", "  ")
	if err != nil {
		return
	}
	dst := filepath.Join(m.vaultDir, sightGalleryIndexFile)
	tmp := dst + ".tmp"
	if err := os.WriteFile(tmp, pretty, 0o644); err == nil {
		_ = os.Rename(tmp, dst)
	} else {
		_ = os.Remove(tmp)
	}
}

func (m *Manager) commitAutoSkinLocked(stageDir string, relFiles []string, baseTitle, gameDir string, running bool, opts AutoImportOptions) (AutoImportResult, error) {
	srcRoot := stageDir
	skinName := baseTitle
	if wrapper, hasWrapper := detectSingleWrapperDir(relFiles); hasWrapper {
		srcRoot = filepath.Join(stageDir, wrapper)
		skinName = SanitizeFolderName(wrapper)
	}

	var destRoot string
	var err error
	if running {
		destRoot = m.vaultSubDir("skins")
	} else {
		destRoot, err = SafeResolveWithin(gameDir, "UserSkins")
		if err != nil {
			return AutoImportResult{}, err
		}
	}
	if err := os.MkdirAll(destRoot, 0o755); err != nil {
		return AutoImportResult{}, err
	}

	finalName, targetDir, err := uniqueFolderTarget(destRoot, skinName)
	if err != nil {
		return AutoImportResult{}, err
	}
	if err := safeMoveDir(srcRoot, targetDir); err != nil {
		return AutoImportResult{}, err
	}
	writeCoverPreview(targetDir, opts.PreviewData, opts.PreviewCT)
	writeGallerySourceMeta(targetDir, opts, "skin")

	msg := fmt.Sprintf("已自动识别为涂装并安装至 UserSkins/%s（%d 个文件）", finalName, len(relFiles))
	if running {
		msg = fmt.Sprintf("游戏运行中，涂装「%s」已安全存入仓库 (mod_vault/skins)，关闭游戏后可一键启用", finalName)
	}
	return AutoImportResult{
		Category:    "skin",
		Name:        finalName,
		FileCount:   len(relFiles),
		StashedOnly: running,
		TargetPath:  targetDir,
		Message:     msg,
	}, nil
}

func (m *Manager) commitAutoSightLocked(stageDir string, relFiles []string, vehicleHint, gameDir string, running bool, opts AutoImportOptions) (AutoImportResult, error) {
	var destRoot string
	var err error
	if running {
		destRoot = m.vaultSubDir("sights")
	} else {
		destRoot, err = SafeResolveWithin(gameDir, "UserSights")
		if err != nil {
			return AutoImportResult{}, err
		}
	}
	if err := os.MkdirAll(destRoot, 0o755); err != nil {
		return AutoImportResult{}, err
	}

	targetVeh := strings.TrimSpace(vehicleHint)
	if targetVeh != "" {
		targetVeh = SanitizeFolderName(targetVeh)
	}

	count := 0
	lastVeh := "all_tanks"
	lastFile := ""
	var installedFiles []string
	for _, rel := range relFiles {
		if !strings.EqualFold(path.Ext(rel), ".blk") {
			continue
		}
		src := filepath.Join(stageDir, filepath.FromSlash(rel))
		parts := strings.Split(rel, "/")
		var veh, fn string
		if targetVeh != "" {
			veh = targetVeh
			fn = SanitizeFolderName(path.Base(rel))
		} else if len(parts) >= 2 {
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
		dst, errDst := SafeResolveWithin(destRoot, veh, fn)
		if errDst != nil {
			return AutoImportResult{}, errDst
		}
		if _, errStat := os.Stat(dst); errStat == nil {
			stem := strings.TrimSuffix(fn, filepath.Ext(fn))
			fn = fmt.Sprintf("%s_%d.blk", stem, time.Now().Unix()%10000)
			dst, errDst = SafeResolveWithin(destRoot, veh, fn)
			if errDst != nil {
				return AutoImportResult{}, errDst
			}
		}
		if errMove := safeMoveFile(src, dst); errMove != nil {
			return AutoImportResult{}, errMove
		}
		count++
		lastVeh = veh
		lastFile = fn
		installedFiles = append(installedFiles, fn)
	}
	if count == 0 {
		return AutoImportResult{}, errors.New("压缩包内未包含有效 .blk 瞄具文件")
	}
	m.recordSightGalleryIndexLocked(opts, lastVeh, installedFiles)

	msg := fmt.Sprintf("已自动识别为瞄具并导入 %d 个文件至 UserSights/%s", count, lastVeh)
	if running {
		msg = fmt.Sprintf("游戏运行中，%d 个瞄具已安全存入仓库 (mod_vault/sights/%s)，关闭游戏后可一键启用", count, lastVeh)
	}
	return AutoImportResult{
		Category:    "sight",
		Name:        lastFile,
		Vehicle:     lastVeh,
		FileCount:   count,
		StashedOnly: running,
		TargetPath:  filepath.Join(destRoot, lastVeh),
		Message:     msg,
	}, nil
}

func (m *Manager) commitAutoSoundLocked(stageDir string, relFiles []string, baseTitle string, running bool, opts AutoImportOptions) (AutoImportResult, error) {
	vaultSounds := m.vaultSubDir("sounds")
	if err := os.MkdirAll(vaultSounds, 0o755); err != nil {
		return AutoImportResult{}, err
	}
	packName, packDir, err := uniqueFolderTarget(vaultSounds, baseTitle)
	if err != nil {
		return AutoImportResult{}, err
	}
	if err := os.MkdirAll(packDir, 0o755); err != nil {
		return AutoImportResult{}, err
	}

	bankCount := 0
	moved := 0
	for _, rel := range relFiles {
		ext := strings.ToLower(path.Ext(rel))
		if ext != ".bank" && ext != ".fsb" && ext != ".fev" && ext != ".txt" && ext != ".md" {
			continue
		}
		if ext == ".bank" {
			bankCount++
		}
		src := filepath.Join(stageDir, filepath.FromSlash(rel))
		fn := SanitizeFolderName(path.Base(rel))
		dst, errDst := SafeResolveWithin(packDir, fn)
		if errDst != nil {
			continue
		}
		if errMove := safeMoveFile(src, dst); errMove == nil {
			moved++
		}
	}
	if bankCount == 0 {
		_ = os.RemoveAll(packDir)
		return AutoImportResult{}, errors.New("未检测到有效 .bank 音效文件")
	}
	writeGallerySourceMeta(packDir, opts, "sound")

	msg := fmt.Sprintf("已自动识别为音效包「%s」（%d 个 .bank），已存入仓库待激活", packName, bankCount)
	if running {
		msg = fmt.Sprintf("游戏运行中，音效包「%s」（%d 个 .bank）已安全存入仓库，关闭游戏后可一键启用", packName, bankCount)
	}
	return AutoImportResult{
		Category:    "sound",
		Name:        packName,
		FileCount:   moved,
		StashedOnly: true, // Sound packs always stage in mod_vault/sounds first for mutual-exclusive activation
		TargetPath:  packDir,
		Message:     msg,
	}, nil
}

// ListInstalledGalleryItems scans UserSkins, UserSights, and mod_vault to map installed gallery items by "source:item_id".
func (m *Manager) ListInstalledGalleryItems() map[string]InstalledGalleryRecord {
	out := make(map[string]InstalledGalleryRecord)
	if m == nil {
		return out
	}
	m.mu.Lock()
	gameDir, errDir := m.requireValidGameDirLocked()
	activePack := m.readActiveSoundPackLocked()
	sightIdx := m.loadSightGalleryIndexLocked()
	m.mu.Unlock()

	scanMetaDirs := func(root, category, state string) {
		entries, err := os.ReadDir(root)
		if err != nil {
			return
		}
		for _, ent := range entries {
			if !ent.IsDir() || ent.Type()&os.ModeSymlink != 0 {
				continue
			}
			name := ent.Name()
			if strings.HasPrefix(name, ".") || strings.HasSuffix(name, ".moving.tmp") {
				continue
			}
			if meta, ok := readGallerySourceMeta(filepath.Join(root, name)); ok {
				if key := GalleryItemKey(meta.Source, meta.ItemID); key != "" {
					out[key] = InstalledGalleryRecord{
						Source:   meta.Source,
						ItemID:   meta.ItemID,
						Category: category,
						Name:     name,
						State:    state,
					}
				}
			}
		}
	}

	if errDir == nil {
		if skinsRoot, err := SafeResolveWithin(gameDir, "UserSkins"); err == nil {
			scanMetaDirs(skinsRoot, "skin", "installed")
		}
	}
	scanMetaDirs(m.vaultSubDir("skins"), "skin", "stashed")

	// Sounds: check mod_vault/sounds/* and active pack in sound/mod
	vaultSounds := m.vaultSubDir("sounds")
	if entries, err := os.ReadDir(vaultSounds); err == nil {
		hasActiveFiles := false
		if errDir == nil && activePack != "" {
			if soundModDir, err := SafeResolveWithin(gameDir, "sound", "mod"); err == nil {
				files, _ := listSoundModFiles(soundModDir)
				hasActiveFiles = len(files) > 0
			}
		}
		for _, ent := range entries {
			if !ent.IsDir() || ent.Type()&os.ModeSymlink != 0 || strings.HasPrefix(ent.Name(), ".") {
				continue
			}
			name := ent.Name()
			if meta, ok := readGallerySourceMeta(filepath.Join(vaultSounds, name)); ok {
				if key := GalleryItemKey(meta.Source, meta.ItemID); key != "" {
					st := "stashed"
					if hasActiveFiles && name == activePack {
						st = "installed"
					}
					out[key] = InstalledGalleryRecord{
						Source:   meta.Source,
						ItemID:   meta.ItemID,
						Category: "sound",
						Name:     name,
						State:    st,
					}
				}
			}
		}
	}

	// Sights: verify tracked files still exist on disk (so deleted sights become installable again)
	for key, rec := range sightIdx {
		if rec.Vehicle == "" || len(rec.Files) == 0 {
			continue
		}
		state := ""
		if errDir == nil {
			if sightsRoot, err := SafeResolveWithin(gameDir, "UserSights", rec.Vehicle); err == nil {
				for _, fn := range rec.Files {
					if p, errP := SafeResolveWithin(sightsRoot, fn); errP == nil {
						if _, errSt := os.Stat(p); errSt == nil {
							state = "installed"
							break
						}
					}
				}
			}
		}
		if state == "" {
			if vaultSightDir, err := SafeResolveWithin(m.vaultSubDir("sights"), rec.Vehicle); err == nil {
				for _, fn := range rec.Files {
					if p, errP := SafeResolveWithin(vaultSightDir, fn); errP == nil {
						if _, errSt := os.Stat(p); errSt == nil {
							state = "stashed"
							break
						}
					}
				}
			}
		}
		if state != "" {
			out[key] = InstalledGalleryRecord{
				Source:   rec.Source,
				ItemID:   rec.ItemID,
				Category: "sight",
				Name:     rec.Files[0],
				State:    state,
			}
		}
	}

	return out
}
