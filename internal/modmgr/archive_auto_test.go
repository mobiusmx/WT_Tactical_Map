package modmgr

import (
	"archive/zip"
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeZipFile(t *testing.T, path string, entries map[string]string) {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range entries {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestImportArchiveAutoClassificationAndGameRunningStash(t *testing.T) {
	mgr, baseDir, wtDir, _ := setupTestManager(t, "sound{\n  enable_mod:b=yes\n}\n")
	tmpSrc := t.TempDir()

	// 1. Game stopped: Skin (.dds + .blk) -> UserSkins
	skinZip := filepath.Join(tmpSrc, "f18_jolly.zip")
	writeZipFile(t, skinZip, map[string]string{
		"f18_jolly/f_18c.blk": "replace_tex{}",
		"f18_jolly/body.dds":  "DDS",
	})
	resSkin, err := mgr.ImportArchiveAuto(skinZip, AutoImportOptions{OrigFilename: "f18_jolly.zip"})
	if err != nil {
		t.Fatalf("ImportArchiveAuto skin failed: %v", err)
	}
	if resSkin.Category != "skin" || resSkin.StashedOnly {
		t.Fatalf("unexpected skin result: %+v", resSkin)
	}
	if _, err := os.Stat(filepath.Join(wtDir, "UserSkins", "f18_jolly", "body.dds")); err != nil {
		t.Fatalf("expected skin in UserSkins: %v", err)
	}

	// 2. Game stopped: Sight (.blk only) -> UserSights
	sightZip := filepath.Join(tmpSrc, "m1a1_sight.zip")
	writeZipFile(t, sightZip, map[string]string{
		"us_m1a1_hc/rangefinder.blk": "crosshair_hor_ranges{}",
	})
	resSight, err := mgr.ImportArchiveAuto(sightZip, AutoImportOptions{OrigFilename: "m1a1_sight.zip"})
	if err != nil {
		t.Fatalf("ImportArchiveAuto sight failed: %v", err)
	}
	if resSight.Category != "sight" || resSight.Vehicle != "us_m1a1_hc" || resSight.StashedOnly {
		t.Fatalf("unexpected sight result: %+v", resSight)
	}
	if _, err := os.Stat(filepath.Join(wtDir, "UserSights", "us_m1a1_hc", "rangefinder.blk")); err != nil {
		t.Fatalf("expected sight in UserSights: %v", err)
	}

	// 3. Game stopped: Sound (.bank) -> mod_vault/sounds
	soundZip := filepath.Join(tmpSrc, "iwsm_sound.zip")
	writeZipFile(t, soundZip, map[string]string{
		"sound/mod/engines.bank": "RIFF",
	})
	resSound, err := mgr.ImportArchiveAuto(soundZip, AutoImportOptions{OrigFilename: "iwsm_sound.zip"})
	if err != nil {
		t.Fatalf("ImportArchiveAuto sound failed: %v", err)
	}
	if resSound.Category != "sound" {
		t.Fatalf("unexpected sound result: %+v", resSound)
	}
	if _, err := os.Stat(filepath.Join(baseDir, "mod_vault", "sounds", "iwsm_sound", "engines.bank")); err != nil {
		t.Fatalf("expected sound pack in mod_vault/sounds: %v", err)
	}

	// 4. Game RUNNING: Skin must NOT touch UserSkins, must stash into mod_vault/skins
	mgr.SetIsGameRunningFn(func() bool { return true })
	runningSkinZip := filepath.Join(tmpSrc, "j10_running.zip")
	writeZipFile(t, runningSkinZip, map[string]string{
		"j10_running/j10.blk": "replace_tex{}",
		"j10_running/wing.tga": "TGA",
	})
	resStash, err := mgr.ImportArchiveAuto(runningSkinZip, AutoImportOptions{OrigFilename: "j10_running.zip"})
	if err != nil {
		t.Fatalf("ImportArchiveAuto while game running failed: %v", err)
	}
	if !resStash.StashedOnly || resStash.Category != "skin" {
		t.Fatalf("expected StashedOnly=true when game running, got %+v", resStash)
	}
	if _, err := os.Stat(filepath.Join(wtDir, "UserSkins", "j10_running")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("game running must NEVER write to UserSkins")
	}
	if _, err := os.Stat(filepath.Join(baseDir, "mod_vault", "skins", "j10_running", "wing.tga")); err != nil {
		t.Fatalf("expected stashed skin in mod_vault/skins: %v", err)
	}
}

func TestImportArchiveAutoBlocksDangerousAndMissing7zExtractor(t *testing.T) {
	mgr, _, _, _ := setupTestManager(t, "")
	tmpSrc := t.TempDir()

	// Dangerous .exe inside zip must be blocked
	evilZip := filepath.Join(tmpSrc, "evil.zip")
	writeZipFile(t, evilZip, map[string]string{
		"payload.exe": "MZ",
		"skin.blk":    "x",
		"tex.dds":     "DDS",
	})
	if _, err := mgr.ImportArchiveAuto(evilZip, AutoImportOptions{OrigFilename: "evil.zip"}); !errors.Is(err, ErrPathViolation) {
		t.Fatalf("expected ErrPathViolation for .exe inside zip, got %v", err)
	}

	// Missing 7z/rar extractor returns friendly Chinese error without crashing
	mgr.SetExternalExtractor(func(archivePath, ext, destDir string) error {
		return errors.New("未检测到可用的 7-Zip 或 WinRAR")
	})
	fake7z := filepath.Join(tmpSrc, "demo.7z")
	_ = os.WriteFile(fake7z, []byte("7z"), 0o644)
	_, err := mgr.ImportArchiveAuto(fake7z, AutoImportOptions{OrigFilename: "demo.7z"})
	if err == nil || !strings.Contains(err.Error(), "7-Zip") {
		t.Fatalf("expected clear missing-extractor message, got %v", err)
	}
}

func TestImportArchiveAutoGalleryMetaCoverPreviewAndDeleteRestore(t *testing.T) {
	mgr, _, wtDir, _ := setupTestManager(t, "")
	tmpSrc := t.TempDir()

	skinZip := filepath.Join(tmpSrc, "fa18_cover_skin.zip")
	writeZipFile(t, skinZip, map[string]string{
		"fa18_cover_skin/fa18.blk": "replace_tex{}",
		"fa18_cover_skin/body.dds": "DDS",
	})

	fakeJpg := []byte("\xff\xd8\xff\xe0\x00\x10JFIF\x00\x01\x01\x00\x00\x01\x00\x01\x00\x00\xff\xd9")
	res, err := mgr.ImportArchiveAuto(skinZip, AutoImportOptions{
		OrigFilename:  "fa18_cover_skin.zip",
		Source:        "wtlive",
		SourceItemID:  "998877",
		SourceTitle:   "F/A-18C Cover Skin",
		SourcePageURL: "https://live.warthunder.com/post/998877/en/",
		ThumbURL:      "https://cdn-live.warthunder.com/uploads/cover.jpg",
		PreviewData:   fakeJpg,
		PreviewCT:     "image/jpeg",
	})
	if err != nil {
		t.Fatalf("ImportArchiveAuto with cover preview failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(wtDir, "UserSkins", res.Name, ".wt_preview.jpg")); err != nil {
		t.Fatalf("expected .wt_preview.jpg written inside skin folder: %v", err)
	}
	if _, err := os.Stat(filepath.Join(wtDir, "UserSkins", res.Name, ".wt_gallery_meta.json")); err != nil {
		t.Fatalf("expected .wt_gallery_meta.json written inside skin folder: %v", err)
	}

	skins, err := mgr.ListSkins()
	if err != nil || len(skins) != 1 {
		t.Fatalf("ListSkins failed: len=%d err=%v", len(skins), err)
	}
	if !skins[0].HasPreview || skins[0].GallerySource != "wtlive" || skins[0].GalleryItemID != "998877" || skins[0].FileCount != 2 {
		t.Fatalf("unexpected SkinItem metadata/preview: %+v", skins[0])
	}
	prevBytes, prevCT, err := mgr.ReadSkinPreview(res.Name, "enabled")
	if err != nil || prevCT != "image/jpeg" || !bytes.Equal(prevBytes, fakeJpg) {
		t.Fatalf("ReadSkinPreview mismatch: ct=%q len=%d err=%v", prevCT, len(prevBytes), err)
	}

	installed := mgr.ListInstalledGalleryItems()
	rec, ok := installed["wtlive:998877"]
	if !ok || rec.State != "installed" || rec.Category != "skin" {
		t.Fatalf("expected wtlive:998877 in ListInstalledGalleryItems as installed, got %+v", installed)
	}

	// Deleting skin must remove it from installed gallery index so user can reinstall
	if err := mgr.DeleteSkin(res.Name, "enabled", true); err != nil {
		t.Fatalf("DeleteSkin failed: %v", err)
	}
	if installedAfter := mgr.ListInstalledGalleryItems(); len(installedAfter) != 0 {
		t.Fatalf("expected empty installed gallery index after delete, got %+v", installedAfter)
	}
}
