package modmgr

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"wt-tactical-map/internal/offlinedata"
)

func makeFakeWTDir(t *testing.T, configBlk string) string {
	t.Helper()
	wtDir := filepath.Join(t.TempDir(), "War Thunder")
	for _, sub := range []string{"UserSkins", "UserSights", filepath.Join("sound", "mod"), "win64"} {
		if err := os.MkdirAll(filepath.Join(wtDir, sub), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(wtDir, "win64", "aces.exe"), []byte("MZ"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Minimal VRFx header encoding version 2.61.0.60:
	// v1 = (2<<8)|61 = 0x023D, v0 = 60
	var vrfx [24]byte
	copy(vrfx[:4], "VRFx")
	binary.LittleEndian.PutUint32(vrfx[16:20], 8)
	binary.LittleEndian.PutUint16(vrfx[20:22], 60)
	binary.LittleEndian.PutUint16(vrfx[22:24], (2<<8)|61)
	if err := os.WriteFile(filepath.Join(wtDir, "aces.vromfs.bin"), vrfx[:], 0o644); err != nil {
		t.Fatal(err)
	}
	if configBlk != "" {
		if err := os.WriteFile(filepath.Join(wtDir, "config.blk"), []byte(configBlk), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return wtDir
}

func makeZipReader(t *testing.T, entries map[string]string) *zip.Reader {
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
	b := buf.Bytes()
	zr, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		t.Fatal(err)
	}
	return zr
}

func setupTestManager(t *testing.T, configBlk string) (*Manager, string, string, *offlinedata.Store) {
	t.Helper()
	baseDir := t.TempDir()
	routesDir := filepath.Join(baseDir, "routes")
	dataDir := filepath.Join(baseDir, "data")
	if err := os.MkdirAll(routesDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		t.Fatal(err)
	}
	wtDir := makeFakeWTDir(t, configBlk)
	offStore := offlinedata.NewStore(baseDir)
	mgr := NewManager(baseDir, routesDir, offStore, func() {
		offStore.Reload()
	})
	mgr.SetIsGameRunningFn(func() bool { return false })
	if _, err := mgr.SetGameDir(wtDir); err != nil {
		t.Fatalf("SetGameDir: %v", err)
	}
	return mgr, baseDir, wtDir, offStore
}

func TestSafeResolveAndZipSlipBlocked(t *testing.T) {
	root := filepath.Join(t.TempDir(), "sandbox")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}

	if _, err := SafeResolveWithin(root, "..", "outside"); !errors.Is(err, ErrPathViolation) {
		t.Fatalf("expected ErrPathViolation for .., got %v", err)
	}
	if _, err := SafeResolveWithin(root, `..\evil`); !errors.Is(err, ErrPathViolation) {
		t.Fatalf("expected ErrPathViolation for backslash traversal, got %v", err)
	}
	if _, err := SafeResolveWithin(root, `C:\Windows\System32`); !errors.Is(err, ErrPathViolation) {
		t.Fatalf("expected ErrPathViolation for drive path, got %v", err)
	}
	okPath, err := SafeResolveWithin(root, "valid_dir", "file.blk")
	if err != nil || !strings.HasPrefix(okPath, root) {
		t.Fatalf("expected valid path inside root, got %q err=%v", okPath, err)
	}

	// Zip-Slip traversal
	zrSlip := makeZipReader(t, map[string]string{
		"../../evil.txt": "pwn",
	})
	if _, err := SafeExtractZip(zrSlip, filepath.Join(root, "out1"), ZipExtractOptions{}); !errors.Is(err, ErrPathViolation) {
		t.Fatalf("expected ErrPathViolation for Zip-Slip, got %v", err)
	}

	// Dangerous executable inside zip
	zrExe := makeZipReader(t, map[string]string{
		"skin/payload.exe": "MZ",
	})
	if _, err := SafeExtractZip(zrExe, filepath.Join(root, "out2"), ZipExtractOptions{}); !errors.Is(err, ErrPathViolation) {
		t.Fatalf("expected ErrPathViolation for .exe in zip, got %v", err)
	}
}

func TestGameRunningWriteLock(t *testing.T) {
	cfg := "sound{\r\n  speakerMode:t=\"stereo\"\r\n}\r\n"
	mgr, _, wtDir, _ := setupTestManager(t, cfg)

	skinDir := filepath.Join(wtDir, "UserSkins", "j10c_camo")
	if err := os.MkdirAll(skinDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skinDir, "j10.blk"), []byte("a"), 0o644); err != nil {
		t.Fatal(err)
	}

	mgr.SetIsGameRunningFn(func() bool { return true })

	// Read-only listing must still succeed while running
	skins, err := mgr.ListSkins()
	if err != nil || len(skins) != 1 {
		t.Fatalf("expected read-only ListSkins to succeed while running, got len=%d err=%v", len(skins), err)
	}

	// All write operations must be rejected with ErrGameRunning
	if err := mgr.ToggleSkin("j10c_camo", false); !errors.Is(err, ErrGameRunning) {
		t.Fatalf("ToggleSkin expected ErrGameRunning, got %v", err)
	}
	if _, _, err := mgr.ImportSightFile("all_tanks", "s.blk", []byte("x")); !errors.Is(err, ErrGameRunning) {
		t.Fatalf("ImportSightFile expected ErrGameRunning, got %v", err)
	}
	if err := mgr.DeactivateSoundMod(); !errors.Is(err, ErrGameRunning) {
		t.Fatalf("DeactivateSoundMod expected ErrGameRunning, got %v", err)
	}
	if _, err := mgr.SetSoundConfigEnabled(true); !errors.Is(err, ErrGameRunning) {
		t.Fatalf("SetSoundConfigEnabled expected ErrGameRunning, got %v", err)
	}
	// Verify disk untouched
	if _, err := os.Stat(filepath.Join(skinDir, "j10.blk")); err != nil {
		t.Fatalf("skin should remain untouched when game is running: %v", err)
	}
}

func TestSkinsLifecycleAndZipImport(t *testing.T) {
	mgr, baseDir, wtDir, _ := setupTestManager(t, "")

	// Nested zip import
	zrNested := makeZipReader(t, map[string]string{
		"f16_tiger/f16.blk":     "name:t=\"f16\"",
		"f16_tiger/preview.png": "PNGDATA",
	})
	name, cnt, err := mgr.ImportSkinZip("ignored_name.zip", zrNested)
	if err != nil || name != "f16_tiger" || cnt != 2 {
		t.Fatalf("ImportSkinZip nested failed: name=%q cnt=%d err=%v", name, cnt, err)
	}

	// Flat zip import (wrapped by zip filename)
	zrFlat := makeZipReader(t, map[string]string{
		"su27.blk": "name:t=\"su27\"",
	})
	name2, _, err := mgr.ImportSkinZip("su27_flanker.zip", zrFlat)
	if err != nil || name2 != "su27_flanker" {
		t.Fatalf("ImportSkinZip flat failed: name=%q err=%v", name2, err)
	}

	// Preview read
	imgBytes, ct, err := mgr.ReadSkinPreview("f16_tiger", "enabled")
	if err != nil || ct != "image/png" || string(imgBytes) != "PNGDATA" {
		t.Fatalf("ReadSkinPreview failed: ct=%q data=%q err=%v", ct, string(imgBytes), err)
	}

	// Disable losslessly -> moves to mod_vault/skins/f16_tiger
	if err := mgr.ToggleSkin("f16_tiger", false); err != nil {
		t.Fatalf("ToggleSkin disable: %v", err)
	}
	if _, err := os.Stat(filepath.Join(wtDir, "UserSkins", "f16_tiger")); !os.IsNotExist(err) {
		t.Fatalf("expected f16_tiger removed from UserSkins")
	}
	if _, err := os.Stat(filepath.Join(baseDir, "mod_vault", "skins", "f16_tiger", "f16.blk")); err != nil {
		t.Fatalf("expected f16.blk in mod_vault/skins: %v", err)
	}

	// Re-enable
	if err := mgr.ToggleSkin("f16_tiger", true); err != nil {
		t.Fatalf("ToggleSkin enable: %v", err)
	}
	if _, err := os.Stat(filepath.Join(wtDir, "UserSkins", "f16_tiger", "f16.blk")); err != nil {
		t.Fatalf("expected f16.blk back in UserSkins: %v", err)
	}

	// Delete requires confirm=true
	if err := mgr.DeleteSkin("f16_tiger", "enabled", false); err == nil {
		t.Fatalf("expected DeleteSkin without confirm to fail")
	}
	if err := mgr.DeleteSkin("f16_tiger", "enabled", true); err != nil {
		t.Fatalf("DeleteSkin confirm=true failed: %v", err)
	}
}

func TestSightsGroupingAndToggle(t *testing.T) {
	mgr, baseDir, wtDir, _ := setupTestManager(t, "")

	veh, fn, err := mgr.ImportSightFile("", "universal.blk", []byte("crosshair:b=yes"))
	if err != nil || veh != "all_tanks" || fn != "universal.blk" {
		t.Fatalf("ImportSightFile failed: veh=%q fn=%q err=%v", veh, fn, err)
	}
	zr := makeZipReader(t, map[string]string{
		"us_m1a2_abrams/abrams.blk": "sight:t=\"abrams\"",
		"us_m1a2_abrams/readme.txt": "ignored",
	})
	imported, err := mgr.ImportSightZip("", zr)
	if err != nil || imported != 1 {
		t.Fatalf("ImportSightZip failed: imported=%d err=%v", imported, err)
	}

	groups, err := mgr.ListSights()
	if err != nil || len(groups) != 2 || groups[0].Vehicle != "all_tanks" {
		t.Fatalf("ListSights unexpected: %+v err=%v", groups, err)
	}

	if err := mgr.ToggleSight("us_m1a2_abrams", "abrams.blk", false); err != nil {
		t.Fatalf("ToggleSight disable: %v", err)
	}
	if _, err := os.Stat(filepath.Join(baseDir, "mod_vault", "sights", "us_m1a2_abrams", "abrams.blk")); err != nil {
		t.Fatalf("expected disabled sight in vault: %v", err)
	}
	if err := mgr.ToggleSight("us_m1a2_abrams", "abrams.blk", true); err != nil {
		t.Fatalf("ToggleSight enable: %v", err)
	}
	if _, err := os.Stat(filepath.Join(wtDir, "UserSights", "us_m1a2_abrams", "abrams.blk")); err != nil {
		t.Fatalf("expected re-enabled sight in UserSights: %v", err)
	}
}

func TestSoundPacksExclusiveSwitchAndConfigBlkPreserve(t *testing.T) {
	origCfg := "graphicsQuality:t=\"custom\"\r\n\r\nvideo{\r\n  mode:t=\"fullscreen\"\r\n}\r\n\r\nsound{\r\n  speakerMode:t=\"stereo\"\r\n  fmod_sound_enable:b=yes\r\n}\r\n\r\nyunetwork{\r\n  curCircuit:t=\"production\"\r\n}\r\n"
	mgr, baseDir, wtDir, _ := setupTestManager(t, origCfg)

	// Unmanaged file already in sound/mod before import
	if err := os.WriteFile(filepath.Join(wtDir, "sound", "mod", "legacy.bank"), []byte("OLD"), 0o644); err != nil {
		t.Fatal(err)
	}

	zrA := makeZipReader(t, map[string]string{
		"packA/sound/mod/a1.bank": "A1",
		"packA/sound/mod/a2.bank": "A2",
	})
	if name, cnt, err := mgr.ImportSoundZip("PackA", "packA.zip", zrA); err != nil || name != "PackA" || cnt != 2 {
		t.Fatalf("ImportSoundZip PackA failed: name=%q cnt=%d err=%v", name, cnt, err)
	}

	zrB := makeZipReader(t, map[string]string{
		"b1.bank": "B1",
	})
	if _, _, err := mgr.ImportSoundZip("PackB", "packB.zip", zrB); err != nil {
		t.Fatalf("ImportSoundZip PackB failed: %v", err)
	}

	// Activate PackA -> must auto-archive legacy.bank instead of deleting it
	if err := mgr.ActivateSoundPack("PackA"); err != nil {
		t.Fatalf("ActivateSoundPack PackA: %v", err)
	}
	ov, err := mgr.ListSounds()
	if err != nil || ov.ActivePack != "PackA" || ov.ActiveBankCount != 2 {
		t.Fatalf("unexpected SoundsOverview after PackA: %+v err=%v", ov, err)
	}
	// Verify legacy.bank preserved in mod_vault/sounds/原有音效包_*
	archivedLegacy, _ := filepath.Glob(filepath.Join(baseDir, "mod_vault", "sounds", "原有音效包_*", "legacy.bank"))
	if len(archivedLegacy) != 1 {
		t.Fatalf("expected legacy.bank auto-archived, got %v", archivedLegacy)
	}

	// Switch to PackB -> PackA files must leave sound/mod cleanly (no mixing)
	if err := mgr.ActivateSoundPack("PackB"); err != nil {
		t.Fatalf("ActivateSoundPack PackB: %v", err)
	}
	if _, err := os.Stat(filepath.Join(wtDir, "sound", "mod", "a1.bank")); !os.IsNotExist(err) {
		t.Fatalf("expected PackA a1.bank removed from sound/mod after switching to PackB")
	}
	if _, err := os.Stat(filepath.Join(wtDir, "sound", "mod", "b1.bank")); err != nil {
		t.Fatalf("expected PackB b1.bank active in sound/mod: %v", err)
	}
	if _, err := os.Stat(filepath.Join(baseDir, "mod_vault", "sounds", "PackA", "a1.bank")); err != nil {
		t.Fatalf("expected PackA restored to vault: %v", err)
	}

	// config.blk enable_mod:b=yes then no, preserving CRLF, other blocks, and untouched first backup
	st1, err := mgr.SetSoundConfigEnabled(true)
	if err != nil || st1.EnableMod == nil || !*st1.EnableMod || !st1.HasBackup {
		t.Fatalf("SetSoundConfigEnabled(true) failed: %+v err=%v", st1, err)
	}
	bakBytes1, err := os.ReadFile(filepath.Join(wtDir, "config.blk.wt_tactical_map.bak"))
	if err != nil || string(bakBytes1) != origCfg {
		t.Fatalf("backup must match original config.blk byte-for-byte")
	}
	modBytes1, _ := os.ReadFile(filepath.Join(wtDir, "config.blk"))
	if !strings.Contains(string(modBytes1), "  enable_mod:b=yes\r\n}") {
		t.Fatalf("expected CRLF enable_mod:b=yes inside sound block, got:\n%s", string(modBytes1))
	}
	if !strings.Contains(string(modBytes1), "video{\r\n  mode:t=\"fullscreen\"\r\n}") ||
		!strings.Contains(string(modBytes1), "yunetwork{\r\n  curCircuit:t=\"production\"\r\n}") {
		t.Fatalf("other blocks were unexpectedly altered")
	}

	st2, err := mgr.SetSoundConfigEnabled(false)
	if err != nil || st2.EnableMod == nil || *st2.EnableMod {
		t.Fatalf("SetSoundConfigEnabled(false) failed: %+v err=%v", st2, err)
	}
	bakBytes2, _ := os.ReadFile(filepath.Join(wtDir, "config.blk.wt_tactical_map.bak"))
	if string(bakBytes2) != origCfg {
		t.Fatalf("subsequent toggle must NEVER overwrite original backup")
	}
}

func TestOfflineRefreshStateMachineRollbackAndHotReload(t *testing.T) {
	mgr, baseDir, _, offStore := setupTestManager(t, "")
	dataDir := filepath.Join(baseDir, "data")
	terrainDir := filepath.Join(dataDir, "terrain")
	if err := os.MkdirAll(terrainDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeValidCore := func(dir, acName string) {
		_ = os.WriteFile(filepath.Join(dir, "aircraft_specs.json"), []byte(`{"aircraft":{"f_16c":{"model_key":"f_16c","name_en":"`+acName+`","category":"fixed_wing","br_rb":13.7}}}`), 0o644)
		_ = os.WriteFile(filepath.Join(dir, "missiles_index.json"), []byte(`{"missiles":[{"missile_id":"us_aim9m","name_en":"AIM-9M","guidance_type":"IR"}]}`), 0o644)
		_ = os.WriteFile(filepath.Join(dir, "aircraft_missiles_map.json"), []byte(`{"aircraft":{"f_16c":{"model_key":"f_16c","missiles":[]}}}`), 0o644)
		_ = os.WriteFile(filepath.Join(dir, "bombs_physics.json"), []byte(`{"bombs":{"mk82":{"bomb_id":"mk82","name_en":"Mk 82","category":"conventional","mass_kg":227}}}`), 0o644)
		_ = os.WriteFile(filepath.Join(dir, "aircraft_bombs_map.json"), []byte(`{"aircraft":{"f_16c":{"model_key":"f_16c","bombs":[]}}}`), 0o644)
		_ = os.WriteFile(filepath.Join(dir, "envelope_us_aim9m.json"), []byte(`{"missile_id":"us_aim9m","envelopes":[{"alt_m":0,"launch_mach":0.9,"sectors":[]}]}`), 0o644)
	}
	writeValidCore(dataDir, "F-16C Old")
	_ = os.WriteFile(filepath.Join(terrainDir, "terrain_index.json"), []byte(`{"maps":[{"level_id":"berlin","name_en":"Berlin"}]}`), 0o644)
	offStore.Reload()

	// 1. Concurrency guard + failure keeps old data intact
	gate := make(chan struct{})
	var once sync.Once
	mgr.SetRefreshRunner(func(wtDir, stagingDir, scope string, logf func(stage string, pct int, msg string)) error {
		logf("extract_core", 30, "mock running")
		<-gate
		return errors.New("mock python failure")
	})

	if _, err := mgr.StartRefresh("fast"); err != nil {
		t.Fatalf("StartRefresh 1 failed: %v", err)
	}
	if _, err := mgr.StartRefresh("fast"); !errors.Is(err, ErrRefreshRunning) {
		t.Fatalf("expected ErrRefreshRunning on concurrent StartRefresh, got %v", err)
	}
	once.Do(func() { close(gate) })

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if !mgr.GetRefreshStatus().Running {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	stFail := mgr.GetRefreshStatus()
	if stFail.Running || stFail.Stage != "failed" {
		t.Fatalf("expected failed stage, got %+v", stFail)
	}
	if spec, ok := offStore.LookupAircraft("f_16c"); !ok || spec.NameEn != "F-16C Old" {
		t.Fatalf("old data must stay intact after failed refresh, got ok=%v spec=%+v", ok, spec)
	}

	// 2. Success atomic swap (fast preserves terrain/) + triggers Reload()
	mgr.SetRefreshRunner(func(wtDir, stagingDir, scope string, logf func(stage string, pct int, msg string)) error {
		writeValidCore(stagingDir, "F-16C New")
		return nil
	})
	if _, err := mgr.StartRefresh("fast"); err != nil {
		t.Fatalf("StartRefresh 2 failed: %v", err)
	}
	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if !mgr.GetRefreshStatus().Running {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	stOk := mgr.GetRefreshStatus()
	if stOk.Running || stOk.Stage != "done" || stOk.ProgressPct != 100 {
		t.Fatalf("expected done stage, got %+v", stOk)
	}
	if spec, ok := offStore.LookupAircraft("f_16c"); !ok || spec.NameEn != "F-16C New" {
		t.Fatalf("expected hot-reloaded F-16C New, got ok=%v spec=%+v", ok, spec)
	}
	if st := offStore.Stats(); !st.TerrainIndex.Loaded || st.TerrainIndex.Count != 1 {
		t.Fatalf("expected fast mode to preserve terrain_index.json, got %+v", st.TerrainIndex)
	}
}
