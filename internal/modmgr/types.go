package modmgr

import "errors"

var (
	// ErrGameRunning is returned when a write operation is attempted while aces.exe is running.
	ErrGameRunning = errors.New("检测到《战争雷霆》正在运行，请先关闭游戏再变更 Mod 或配置")
	// ErrInvalidGameDir is returned when no valid War Thunder directory is configured or detected.
	ErrInvalidGameDir = errors.New("未配置或无效的《战争雷霆》游戏目录")
	// ErrPathViolation is returned when a path escapes the allowed root or contains traversal/symlink tricks.
	ErrPathViolation = errors.New("路径安全校验未通过：拒绝越界或非法路径")
	// ErrRefreshRunning is returned when an offline refresh job is already executing.
	ErrRefreshRunning = errors.New("离线数据刷新任务正在进行中，请稍候")
)

// Config persists the user-selected War Thunder installation root.
type Config struct {
	WTGameDir string `json:"wt_game_dir"`
}

// GameDirStatus reports the resolved game directory, validation flags, version, and running state.
type GameDirStatus struct {
	Path          string   `json:"path"`
	Valid         bool     `json:"valid"`
	AutoDetected  bool     `json:"auto_detected"`
	HasConfigBlk  bool     `json:"has_config_blk"`
	HasAcesExe    bool     `json:"has_aces_exe"`
	HasAcesVromfs bool     `json:"has_aces_vromfs"`
	ClientVersion string   `json:"client_version"`
	VersionSource string   `json:"version_source"`
	LastModified  string   `json:"last_modified"`
	GameRunning   bool     `json:"game_running"`
	Candidates    []string `json:"candidates"`
	Message       string   `json:"message"`
}

// SkinItem represents a single UserSkins directory in either UserSkins/ or mod_vault/skins/.
type SkinItem struct {
	Name          string `json:"name"`
	Enabled       bool   `json:"enabled"`
	FileCount     int    `json:"file_count"`
	SizeBytes     int64  `json:"size_bytes"`
	HasPreview    bool   `json:"has_preview"`
	PreviewURL    string `json:"preview_url,omitempty"`
	PreviewRel    string `json:"-"`
	GallerySource string `json:"gallery_source,omitempty"`
	GalleryItemID string `json:"gallery_item_id,omitempty"`
	ModTime       string `json:"mod_time"`
}

// GallerySourceMeta persists the origin gallery item identity inside an installed mod folder.
type GallerySourceMeta struct {
	Source      string `json:"source"`
	ItemID      string `json:"item_id"`
	Title       string `json:"title,omitempty"`
	Category    string `json:"category,omitempty"`
	PageURL     string `json:"page_url,omitempty"`
	ThumbURL    string `json:"thumb_url,omitempty"`
	InstalledAt string `json:"installed_at,omitempty"`
}

// InstalledGalleryRecord describes a locally present mod installed from an online gallery source.
type InstalledGalleryRecord struct {
	Source   string `json:"source"`
	ItemID   string `json:"item_id"`
	Category string `json:"category"`
	Name     string `json:"name"`
	State    string `json:"state"` // "installed" | "stashed"
}

// SightFileItem represents a single .blk sight file under a vehicle group.
type SightFileItem struct {
	Vehicle   string `json:"vehicle"`
	FileName  string `json:"file_name"`
	Enabled   bool   `json:"enabled"`
	SizeBytes int64  `json:"size_bytes"`
	ModTime   string `json:"mod_time"`
}

// SightVehicleGroup groups enabled and disabled sights by vehicle folder (e.g. all_tanks).
type SightVehicleGroup struct {
	Vehicle       string          `json:"vehicle"`
	EnabledCount  int             `json:"enabled_count"`
	DisabledCount int             `json:"disabled_count"`
	Files         []SightFileItem `json:"files"`
}

// SoundConfigStatus reflects sound{ enable_mod:b=... } in config.blk and backup state.
type SoundConfigStatus struct {
	Exists     bool   `json:"exists"`
	EnableMod  *bool  `json:"enable_mod"`
	HasBackup  bool   `json:"has_backup"`
	BackupPath string `json:"backup_path,omitempty"`
	Error      string `json:"error,omitempty"`
}

// SoundPackItem represents a sound mod pack archived in mod_vault/sounds/<name>/ (or active).
type SoundPackItem struct {
	Name      string   `json:"name"`
	Active    bool     `json:"active"`
	BankCount int      `json:"bank_count"`
	FileCount int      `json:"file_count"`
	SizeBytes int64    `json:"size_bytes"`
	ModTime   string   `json:"mod_time"`
	Files     []string `json:"files,omitempty"`
}

// SoundsOverview aggregates active sound/mod files, managed packs, and config.blk sound switch.
type SoundsOverview struct {
	ActivePack      string            `json:"active_pack"`
	ActiveBankCount int               `json:"active_bank_count"`
	ActiveFiles     []string          `json:"active_files"`
	UnmanagedActive bool              `json:"unmanaged_active"`
	Packs           []SoundPackItem   `json:"packs"`
	SoundConfig     SoundConfigStatus `json:"sound_config"`
	GameRunning     bool              `json:"game_running"`
}

// OfflineAssetInfo summarizes one dataset inside data/.
type OfflineAssetInfo struct {
	Key       string `json:"key"`
	Label     string `json:"label"`
	FileName  string `json:"file_name"`
	Exists    bool   `json:"exists"`
	Count     int    `json:"count"`
	SizeBytes int64  `json:"size_bytes"`
	UpdatedAt string `json:"updated_at"`
	WTVersion string `json:"wt_version,omitempty"`
}

// OfflineOverview summarizes current local data/ assets, WT client version, and Python readiness.
type OfflineOverview struct {
	DataDir         string             `json:"data_dir"`
	DataWTVersion   string             `json:"data_wt_version"`
	ClientVersion   string             `json:"client_version"`
	VersionMismatch bool               `json:"version_mismatch"`
	PythonFound     bool               `json:"python_found"`
	PythonPath      string             `json:"python_path"`
	ScriptsReady    bool               `json:"scripts_ready"`
	MissingScripts  []string           `json:"missing_scripts,omitempty"`
	Assets          []OfflineAssetInfo `json:"assets"`
	Refresh         RefreshStatus      `json:"refresh"`
}

// RefreshStatus describes the async offline .blk refresh job state.
type RefreshStatus struct {
	Running         bool     `json:"running"`
	Scope           string   `json:"scope"` // "fast" | "full"
	Stage           string   `json:"stage"` // "idle" | "preflight" | "extract_core" | "extract_terrain" | "validate" | "swap" | "reload" | "done" | "failed"
	ProgressPct     int      `json:"progress_pct"`
	Message         string   `json:"message"`
	StartedAt       string   `json:"started_at,omitempty"`
	FinishedAt      string   `json:"finished_at,omitempty"`
	ElapsedMs       int64    `json:"elapsed_ms"`
	Error           string   `json:"error,omitempty"`
	BackupDir       string   `json:"backup_dir,omitempty"`
	Logs            []string `json:"logs"`
	ReloadedSummary string   `json:"reloaded_summary,omitempty"`
}
