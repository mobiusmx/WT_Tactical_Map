package modmgr

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"wt-tactical-map/internal/crashlog"
)

const maxRefreshLogLines = 200

func findPythonExecutable() (string, bool) {
	candidates := []string{
		`D:\Python\python.exe`,
		`C:\Python313\python.exe`,
		`C:\Python312\python.exe`,
		`C:\Python311\python.exe`,
	}
	for _, c := range candidates {
		if isFile(c) {
			return c, true
		}
	}
	for _, name := range []string{"python", "python3"} {
		if p, err := exec.LookPath(name); err == nil {
			return p, true
		}
	}
	return "", false
}

// GetOfflineOverview inspects local data/ files, counts, timestamps, WT version, and Python readiness.
func (m *Manager) GetOfflineOverview() OfflineOverview {
	dataDir := filepath.Join(m.baseDir, "data")
	if m.offlineStore != nil && m.offlineStore.DataDir() != "" {
		dataDir = m.offlineStore.DataDir()
	}

	var statsLoadCount struct {
		aircraft, missiles, acMissiles, bombs, acBombs, terrain, canopy int
	}
	if m.offlineStore != nil {
		st := m.offlineStore.Stats()
		statsLoadCount.aircraft = st.AircraftSpecs.Count
		statsLoadCount.missiles = st.MissilesIndex.Count
		statsLoadCount.acMissiles = st.AircraftMissiles.Count
		statsLoadCount.bombs = st.BombsPhysics.Count
		statsLoadCount.acBombs = st.AircraftBombs.Count
		statsLoadCount.terrain = st.TerrainIndex.Count
		statsLoadCount.canopy = st.CanopyIndex.Count
	}

	inspectAsset := func(key, label, relFile string, fallbackCount int) OfflineAssetInfo {
		full := filepath.Join(dataDir, filepath.FromSlash(relFile))
		info := OfflineAssetInfo{
			Key:      key,
			Label:    label,
			FileName: relFile,
			Count:    fallbackCount,
		}
		fi, err := os.Stat(full)
		if err != nil || fi.IsDir() {
			return info
		}
		info.Exists = true
		info.SizeBytes = fi.Size()
		info.UpdatedAt = fi.ModTime().Format(time.RFC3339)

		if raw, errRead := os.ReadFile(full); errRead == nil {
			var doc struct {
				WTVersion       string         `json:"wt_version"`
				TotalAircraft   int            `json:"total_aircraft"`
				TotalMissiles   int            `json:"total_missiles"`
				TotalBombs      int            `json:"total_bombs"`
				TotalExported   int            `json:"total_exported"`
				CanopyOKCount   int            `json:"canopy_ok_count"`
				TotalCanopyGz   int64          `json:"total_canopy_gz_bytes"`
				Aircraft        map[string]any `json:"aircraft"`
				Bombs           map[string]any `json:"bombs"`
				Missiles        []any          `json:"missiles"`
				Maps            []any          `json:"maps"`
			}
			if json.Unmarshal(raw, &doc) == nil {
				info.WTVersion = strings.TrimSpace(doc.WTVersion)
				switch key {
				case "aircraft_specs", "aircraft_missiles", "aircraft_bombs":
					if doc.TotalAircraft > 0 {
						info.Count = doc.TotalAircraft
					} else if len(doc.Aircraft) > 0 {
						info.Count = len(doc.Aircraft)
					}
				case "missiles_index":
					if doc.TotalMissiles > 0 {
						info.Count = doc.TotalMissiles
					} else if len(doc.Missiles) > 0 {
						info.Count = len(doc.Missiles)
					}
				case "bombs_physics":
					if doc.TotalBombs > 0 {
						info.Count = doc.TotalBombs
					} else if len(doc.Bombs) > 0 {
						info.Count = len(doc.Bombs)
					}
				case "terrain_index":
					if doc.TotalExported > 0 {
						info.Count = doc.TotalExported
					} else if len(doc.Maps) > 0 {
						info.Count = len(doc.Maps)
					}
				case "canopy_index":
					if doc.CanopyOKCount > 0 {
						info.Count = doc.CanopyOKCount
					}
					if doc.TotalCanopyGz > 0 {
						info.SizeBytes = doc.TotalCanopyGz
					}
					info.Exists = info.Count > 0
				}
			}
		}
		return info
	}

	assets := []OfflineAssetInfo{
		inspectAsset("aircraft_specs", "载机战术元数据", "aircraft_specs.json", statsLoadCount.aircraft),
		inspectAsset("missiles_index", "空空导弹 24 扇区包线索引", "missiles_index.json", statsLoadCount.missiles),
		inspectAsset("aircraft_missiles", "载机-导弹合法挂载映射", "aircraft_missiles_map.json", statsLoadCount.acMissiles),
		inspectAsset("bombs_physics", "炸弹/航弹物理参数", "bombs_physics.json", statsLoadCount.bombs),
		inspectAsset("aircraft_bombs", "载机-炸弹合法挂载映射", "aircraft_bombs_map.json", statsLoadCount.acBombs),
		inspectAsset("terrain_index", "2D 地形高程网格索引", "terrain/terrain_index.json", statsLoadCount.terrain),
		inspectAsset("canopy_index", "2D 森林树冠高度网格 (仅拉起告警)", "terrain/terrain_index.json", statsLoadCount.canopy),
	}

	dataWTVer := ""
	for _, a := range assets {
		if a.WTVersion != "" {
			dataWTVer = a.WTVersion
			break
		}
	}

	gd := m.GetGameDirStatus()
	pyPath, pyFound := findPythonExecutable()

	reqScripts := []string{
		filepath.Join("tools", "missile_sim", "run_pipeline.py"),
		filepath.Join("tools", "terrain_extract", "export_all.py"),
	}
	var missing []string
	for _, rel := range reqScripts {
		if !isFile(filepath.Join(m.baseDir, rel)) {
			missing = append(missing, filepath.ToSlash(rel))
		}
	}

	return OfflineOverview{
		DataDir:         dataDir,
		DataWTVersion:   dataWTVer,
		ClientVersion:   gd.ClientVersion,
		VersionMismatch: gd.ClientVersion != "" && dataWTVer != "" && gd.ClientVersion != dataWTVer,
		PythonFound:     pyFound,
		PythonPath:      pyPath,
		ScriptsReady:    len(missing) == 0,
		MissingScripts:  missing,
		Assets:          assets,
		Refresh:         m.GetRefreshStatus(),
	}
}

// GetRefreshStatus returns a copy of the current async offline refresh job state.
func (m *Manager) GetRefreshStatus() RefreshStatus {
	m.refreshMu.Lock()
	defer m.refreshMu.Unlock()
	cp := m.refresh
	cp.Logs = append([]string(nil), m.refresh.Logs...)
	return cp
}

func (m *Manager) appendRefreshLog(stage string, pct int, line string) {
	m.refreshMu.Lock()
	defer m.refreshMu.Unlock()
	if stage != "" {
		m.refresh.Stage = stage
	}
	if pct >= 0 {
		if pct > 100 {
			pct = 100
		}
		m.refresh.ProgressPct = pct
	}
	trimmed := strings.TrimSpace(line)
	if trimmed != "" {
		m.refresh.Message = trimmed
		m.refresh.Logs = append(m.refresh.Logs, fmt.Sprintf("[%s] %s", time.Now().Format("15:04:05"), trimmed))
		if len(m.refresh.Logs) > maxRefreshLogLines {
			m.refresh.Logs = m.refresh.Logs[len(m.refresh.Logs)-maxRefreshLogLines:]
		}
	}
}

// StartRefresh starts an asynchronous offline .blk data extraction and atomic hot-reload job.
func (m *Manager) StartRefresh(scope string) (RefreshStatus, error) {
	normScope := strings.ToLower(strings.TrimSpace(scope))
	if normScope != "full" {
		normScope = "fast"
	}

	m.mu.Lock()
	gameDir, err := m.requireValidGameDirLocked()
	m.mu.Unlock()
	if err != nil {
		return m.GetRefreshStatus(), err
	}
	if !isFile(filepath.Join(gameDir, "aces.vromfs.bin")) {
		return m.GetRefreshStatus(), fmt.Errorf("%w: 游戏目录缺少 aces.vromfs.bin", ErrInvalidGameDir)
	}

	m.refreshMu.Lock()
	if m.refresh.Running {
		cp := m.refresh
		cp.Logs = append([]string(nil), m.refresh.Logs...)
		m.refreshMu.Unlock()
		return cp, ErrRefreshRunning
	}
	runner := m.refreshRunner
	if runner == nil {
		runner = m.defaultRefreshRunner
	}
	now := time.Now()
	m.refresh = RefreshStatus{
		Running:     true,
		Scope:       normScope,
		Stage:       "preflight",
		ProgressPct: 5,
		Message:     "正在初始化只读离线提取环境...",
		StartedAt:   now.Format(time.RFC3339),
		Logs:        []string{fmt.Sprintf("[%s] 启动离线数据刷新 (scope=%s)", now.Format("15:04:05"), normScope)},
	}
	snap := m.refresh
	snap.Logs = append([]string(nil), m.refresh.Logs...)
	m.refreshMu.Unlock()

	go func() {
		defer crashlog.Recover("modmgr.StartRefresh")
		m.executeRefreshJob(gameDir, normScope, now, runner)
	}()

	return snap, nil
}

func (m *Manager) executeRefreshJob(wtDir, scope string, started time.Time, runner RefreshRunner) {
	failJob := func(err error) {
		m.refreshMu.Lock()
		m.refresh.Running = false
		m.refresh.Stage = "failed"
		m.refresh.Error = err.Error()
		m.refresh.FinishedAt = time.Now().Format(time.RFC3339)
		m.refresh.ElapsedMs = time.Since(started).Milliseconds()
		m.refresh.Message = "刷新失败（已保留原有 data/ 数据）: " + err.Error()
		m.refresh.Logs = append(m.refresh.Logs, fmt.Sprintf("[%s] [ERROR] %s", time.Now().Format("15:04:05"), err.Error()))
		if len(m.refresh.Logs) > maxRefreshLogLines {
			m.refresh.Logs = m.refresh.Logs[len(m.refresh.Logs)-maxRefreshLogLines:]
		}
		m.refreshMu.Unlock()
	}

	backupRoot := filepath.Join(m.baseDir, "_backup")
	if err := os.MkdirAll(backupRoot, 0o755); err != nil {
		failJob(err)
		return
	}
	stagingDir := filepath.Join(backupRoot, fmt.Sprintf("staging_offline_%d", time.Now().UnixNano()))
	if err := os.MkdirAll(stagingDir, 0o755); err != nil {
		failJob(err)
		return
	}
	defer os.RemoveAll(stagingDir)

	m.appendRefreshLog("extract_core", 10, "开始只读提取机型 / 导弹 / 炸弹物理数据...")
	if err := runner(wtDir, stagingDir, scope, m.appendRefreshLog); err != nil {
		failJob(err)
		return
	}

	m.appendRefreshLog("validate", 85, "正在校验临时目录生成的数据结构与完整性...")
	if err := validateStagedOfflineData(stagingDir, scope); err != nil {
		failJob(fmt.Errorf("产物校验失败: %w", err))
		return
	}

	dataDir := filepath.Join(m.baseDir, "data")
	if m.offlineStore != nil && m.offlineStore.DataDir() != "" {
		dataDir = m.offlineStore.DataDir()
	}

	m.appendRefreshLog("swap", 92, "校验通过，正在备份旧 data/ 并执行原子替换...")
	backupDir, err := atomicSwapOfflineData(dataDir, stagingDir, backupRoot, scope)
	if err != nil {
		failJob(fmt.Errorf("原子替换失败: %w", err))
		return
	}

	m.appendRefreshLog("reload", 96, "正在触发内存热重载...")
	if m.onOfflineLoad != nil {
		m.onOfflineLoad()
	} else if m.offlineStore != nil {
		m.offlineStore.Reload()
	}

	summary := "热重载完成"
	if m.offlineStore != nil {
		st := m.offlineStore.Stats()
		summary = fmt.Sprintf("载机=%d · 导弹=%d · 炸弹=%d · 地形=%d · 树冠=%d/%d",
			st.AircraftSpecs.Count, st.MissilesIndex.Count, st.BombsPhysics.Count, st.TerrainIndex.Count, st.CanopyIndex.Count, st.TerrainIndex.Count)
	}

	m.refreshMu.Lock()
	m.refresh.Running = false
	m.refresh.Stage = "done"
	m.refresh.ProgressPct = 100
	m.refresh.BackupDir = backupDir
	m.refresh.ReloadedSummary = summary
	m.refresh.FinishedAt = time.Now().Format(time.RFC3339)
	m.refresh.ElapsedMs = time.Since(started).Milliseconds()
	m.refresh.Message = "离线数据刷新并热重载成功：" + summary
	m.refresh.Logs = append(m.refresh.Logs, fmt.Sprintf("[%s] 完成：%s", time.Now().Format("15:04:05"), summary))
	if len(m.refresh.Logs) > maxRefreshLogLines {
		m.refresh.Logs = m.refresh.Logs[len(m.refresh.Logs)-maxRefreshLogLines:]
	}
	m.refreshMu.Unlock()
}

func (m *Manager) defaultRefreshRunner(wtDir, stagingDir, scope string, logf func(stage string, pct int, msg string)) error {
	pyExe, ok := findPythonExecutable()
	if !ok {
		return fmt.Errorf("未找到 Python 可执行文件（需要 D:\\Python\\python.exe 或 PATH 中的 python），请先安装依赖 zstandard/wt_blk_pybindings")
	}

	coreScript := filepath.Join(m.baseDir, "tools", "missile_sim", "run_pipeline.py")
	if !isFile(coreScript) {
		return fmt.Errorf("未找到离线提取脚本: %s", coreScript)
	}

	if err := runStreamingPython(pyExe, []string{coreScript, "--wt-dir", wtDir, "--out-dir", stagingDir, "--report"}, m.baseDir, "extract_core", 15, 75, logf); err != nil {
		return fmt.Errorf("核心武器/机型提取失败: %w", err)
	}

	if scope == "full" {
		terrainScript := filepath.Join(m.baseDir, "tools", "terrain_extract", "export_all.py")
		if !isFile(terrainScript) {
			return fmt.Errorf("未找到地形提取脚本: %s", terrainScript)
		}
		terrainOut := filepath.Join(stagingDir, "terrain")
		if err := os.MkdirAll(terrainOut, 0o755); err != nil {
			return err
		}
		logf("extract_terrain", 76, "开始只读提取全量 2D 地形高程网格...")
		if err := runStreamingPython(pyExe, []string{terrainScript, "--wt-dir", wtDir, "--out-dir", terrainOut}, m.baseDir, "extract_terrain", 76, 84, logf); err != nil {
			return fmt.Errorf("地形高程提取失败: %w", err)
		}
	}
	return nil
}

func runStreamingPython(pyExe string, args []string, workDir, stage string, minPct, maxPct int, logf func(stage string, pct int, msg string)) error {
	cmd := exec.Command(pyExe, args...)
	cmd.Dir = workDir
	cmd.Env = append(os.Environ(), "PYTHONIOENCODING=utf-8", "PYTHONUNBUFFERED=1")

	pr, pw, err := os.Pipe()
	if err != nil {
		return err
	}
	cmd.Stdout = pw
	cmd.Stderr = pw

	if err := cmd.Start(); err != nil {
		_ = pr.Close()
		_ = pw.Close()
		return err
	}
	_ = pw.Close()

	var wg sync.WaitGroup
	wg.Add(1)
	curPct := minPct
	go func() {
		defer wg.Done()
		sc := bufio.NewScanner(io.LimitReader(pr, 4<<20))
		sc.Buffer(make([]byte, 0, 16*1024), 256*1024)
		for sc.Scan() {
			line := sc.Text()
			if idx := strings.Index(line, "progress:"); idx >= 0 {
				rest := strings.TrimSpace(line[idx+len("progress:"):])
				fields := strings.Fields(rest)
				if len(fields) > 0 && strings.Contains(fields[0], "/") {
					parts := strings.SplitN(fields[0], "/", 2)
					curN, e1 := strconv.Atoi(parts[0])
					totN, e2 := strconv.Atoi(parts[1])
					if e1 == nil && e2 == nil && totN > 0 {
						curPct = minPct + ((maxPct-minPct)*curN)/totN
					}
				}
			} else if curPct < maxPct-1 {
				curPct++
			}
			logf(stage, curPct, line)
		}
		_ = pr.Close()
	}()

	waitErr := cmd.Wait()
	wg.Wait()
	return waitErr
}

func validateStagedOfflineData(stagingDir, scope string) error {
	checkJSONNonEmpty := func(rel string, field string) error {
		p := filepath.Join(stagingDir, filepath.FromSlash(rel))
		raw, err := os.ReadFile(p)
		if err != nil {
			return fmt.Errorf("缺少 %s: %w", rel, err)
		}
		if len(raw) < 16 {
			return fmt.Errorf("%s 内容过小", rel)
		}
		var m map[string]any
		if err := json.Unmarshal(raw, &m); err != nil {
			return fmt.Errorf("%s JSON 解析失败: %w", rel, err)
		}
		val, ok := m[field]
		if !ok {
			return fmt.Errorf("%s 缺少字段 %s", rel, field)
		}
		switch t := val.(type) {
		case map[string]any:
			if len(t) == 0 {
				return fmt.Errorf("%s 字段 %s 为空", rel, field)
			}
		case []any:
			if len(t) == 0 {
				return fmt.Errorf("%s 字段 %s 为空", rel, field)
			}
		default:
			return fmt.Errorf("%s 字段 %s 类型异常", rel, field)
		}
		return nil
	}

	if err := checkJSONNonEmpty("aircraft_specs.json", "aircraft"); err != nil {
		return err
	}
	if err := checkJSONNonEmpty("missiles_index.json", "missiles"); err != nil {
		return err
	}
	if err := checkJSONNonEmpty("aircraft_missiles_map.json", "aircraft"); err != nil {
		return err
	}
	if err := checkJSONNonEmpty("bombs_physics.json", "bombs"); err != nil {
		return err
	}
	if err := checkJSONNonEmpty("aircraft_bombs_map.json", "aircraft"); err != nil {
		return err
	}

	envs, _ := filepath.Glob(filepath.Join(stagingDir, "envelope_*.json"))
	if len(envs) == 0 {
		return fmt.Errorf("未生成任何 envelope_*.json 导弹包线文件")
	}

	if scope == "full" {
		if err := checkJSONNonEmpty("terrain/terrain_index.json", "maps"); err != nil {
			return err
		}
	}
	return nil
}

func atomicSwapOfflineData(dataDir, stagingDir, backupRoot, scope string) (string, error) {
	backupDir := filepath.Join(backupRoot, "offline_data_"+time.Now().Format("20060102_150405"))
	hasOldData := false
	if _, err := os.Stat(dataDir); err == nil {
		hasOldData = true
	}

	if scope == "fast" && hasOldData {
		oldTerrain := filepath.Join(dataDir, "terrain")
		if fi, err := os.Stat(oldTerrain); err == nil && fi.IsDir() {
			stagedTerrain := filepath.Join(stagingDir, "terrain")
			_ = os.RemoveAll(stagedTerrain)
			if err := safeMoveDir(oldTerrain, stagedTerrain); err != nil {
				return "", fmt.Errorf("保留现有 terrain/ 失败: %w", err)
			}
		}
	}

	if hasOldData {
		if err := safeMoveDir(dataDir, backupDir); err != nil {
			// Rollback terrain if fast mode moved it into stagingDir
			if scope == "fast" {
				stagedTerrain := filepath.Join(stagingDir, "terrain")
				if _, errSt := os.Stat(stagedTerrain); errSt == nil {
					_ = safeMoveDir(stagedTerrain, filepath.Join(dataDir, "terrain"))
				}
			}
			return "", fmt.Errorf("备份旧 data/ 失败: %w", err)
		}
	}

	if err := safeMoveDir(stagingDir, dataDir); err != nil {
		// Rollback backup -> dataDir
		if hasOldData {
			_ = safeMoveDir(backupDir, dataDir)
			if scope == "fast" {
				stagedTerrain := filepath.Join(stagingDir, "terrain")
				if _, errSt := os.Stat(stagedTerrain); errSt == nil {
					_ = safeMoveDir(stagedTerrain, filepath.Join(dataDir, "terrain"))
				}
			}
		}
		return "", fmt.Errorf("替换新 data/ 失败: %w", err)
	}
	return backupDir, nil
}
