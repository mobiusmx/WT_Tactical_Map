package gallery

import (
	"context"
	"strings"
)

const (
	CategorySkin  = "skin"
	CategorySight = "sight"
	CategorySound = "sound"
)

// NormalizeCategory canonicalizes gallery category values to skin | sight | sound.
func NormalizeCategory(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "sight", "sights", "usersight", "usersights", "瞄具":
		return CategorySight
	case "sound", "sounds", "audio", "voice", "音效", "语音":
		return CategorySound
	default:
		return CategorySkin
	}
}

// GalleryItem represents a normalized mod card returned by any gallery provider.
type GalleryItem struct {
	ID               string   `json:"id"`
	Source           string   `json:"source"`
	Title            string   `json:"title"`
	Author           string   `json:"author"`
	Vehicle          string   `json:"vehicle"`
	Category         string   `json:"category"`
	ThumbURL         string   `json:"thumb_url"`
	ThumbProxyURL    string   `json:"thumb_proxy_url"`
	PageURL          string   `json:"page_url"`
	DownloadURL      string   `json:"download_url"`
	CanDirectInstall bool     `json:"can_direct_install"`
	Likes            int      `json:"likes"`
	Downloads        int      `json:"downloads"`
	SizeText         string   `json:"size_text,omitempty"`
	Tags             []string `json:"tags,omitempty"`
	InstalledState   string   `json:"installed_state,omitempty"`
}

// SearchQuery carries both the user's raw query and normalized multilingual keywords.
type SearchQuery struct {
	RawQuery   string
	VehicleKey string
	Category   string
	Page       int
	EnKeyword  string
	ZhKeyword  string
	WTLiveTag  string
}

// SearchResult is returned per provider so fast sources render immediately without waiting on slow ones.
type SearchResult struct {
	Source      string        `json:"source"`
	SourceLabel string        `json:"source_label"`
	QueryUsed   string        `json:"query_used"`
	Page        int           `json:"page"`
	Items       []GalleryItem `json:"items"`
	HasMore     bool          `json:"has_more"`
	Cached      bool          `json:"cached"`
	ElapsedMs   int64         `json:"elapsed_ms"`
	Error       string        `json:"error,omitempty"`
	ErrorCode   string        `json:"error_code,omitempty"`
	ErrorShort  string        `json:"error_short,omitempty"`
	FallbackURL string        `json:"fallback_url,omitempty"`
}

// GalleryProvider defines a pluggable mod gallery source.
type GalleryProvider interface {
	Name() string
	Label() string
	Search(ctx context.Context, q SearchQuery) (SearchResult, error)
}

// VehicleEntry summarizes an aircraft or ground vehicle for gallery selection.
type VehicleEntry struct {
	Key         string  `json:"key"`
	NameEn      string  `json:"name_en"`
	NameZh      string  `json:"name_zh"`
	DisplayName string  `json:"display_name"`
	Country     string  `json:"country"`
	Army        string  `json:"army"` // "air" | "ground" | "heli"
	BrRB        float64 `json:"br_rb,omitempty"`
	EnQuery     string  `json:"en_query"`
	ZhQuery     string  `json:"zh_query"`
	WTLiveTag   string  `json:"wtlive_tag"`
}

// VehicleKeywords holds normalized search terms for English/Chinese mod sites.
type VehicleKeywords struct {
	RawKey      string `json:"raw_key"`
	DisplayName string `json:"display_name"`
	EnQuery     string `json:"en_query"`
	ZhQuery     string `json:"zh_query"`
	WTLiveTag   string `json:"wtlive_tag"`
	Army        string `json:"army"`
}

// InstallResultSummary mirrors the archive import outcome for an async gallery install job.
type InstallResultSummary struct {
	Category    string `json:"category"`
	Name        string `json:"name"`
	Vehicle     string `json:"vehicle,omitempty"`
	FileCount   int    `json:"file_count"`
	StashedOnly bool   `json:"stashed_only"`
	TargetPath  string `json:"target_path"`
	Message     string `json:"message"`
}

// InstallMeta carries gallery origin metadata and optional cover preview image bytes into ArchiveInstaller.
type InstallMeta struct {
	Source      string
	ItemID      string
	Title       string
	Vehicle     string
	Category    string
	PageURL     string
	ThumbURL    string
	PreviewData []byte
	PreviewCT   string
}

// InstallJob tracks background download and installation progress for a gallery item.
type InstallJob struct {
	JobID           string                `json:"job_id"`
	Source          string                `json:"source"`
	ItemID          string                `json:"item_id,omitempty"`
	Title           string                `json:"title"`
	Category        string                `json:"category"`
	Stage           string                `json:"stage"` // "queued" | "resolving" | "downloading" | "installing" | "done" | "failed"
	ProgressPct     int                   `json:"progress_pct"`
	DownloadedBytes int64                 `json:"downloaded_bytes"`
	TotalBytes      int64                 `json:"total_bytes"`
	Message         string                `json:"message"`
	Error           string                `json:"error,omitempty"`
	Result          *InstallResultSummary `json:"result,omitempty"`
	Done            bool                  `json:"done"`
	CreatedAt       string                `json:"created_at"`
	UpdatedAt       string                `json:"updated_at"`
}
