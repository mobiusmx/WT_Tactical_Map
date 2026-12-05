package main

import (
	"archive/zip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"wt-tactical-map/internal/modmgr"
)

const maxModUploadBytes int64 = 512 << 20 // 512 MiB

func (s *serverCtx) writeModError(w http.ResponseWriter, r *http.Request, err error) {
	if err == nil {
		return
	}
	code := "mod_error"
	status := http.StatusBadRequest
	switch {
	case errors.Is(err, modmgr.ErrGameRunning):
		code = "game_running"
		status = http.StatusLocked
	case errors.Is(err, modmgr.ErrRefreshRunning):
		code = "refresh_running"
		status = http.StatusConflict
	case errors.Is(err, modmgr.ErrInvalidGameDir):
		code = "invalid_game_dir"
		status = http.StatusBadRequest
	case errors.Is(err, modmgr.ErrPathViolation):
		code = "path_violation"
		status = http.StatusBadRequest
	}
	writeJSON(w, r, status, map[string]any{
		"ok":         false,
		"error_code": code,
		"error":      err.Error(),
	})
}

func readSmallJSONBody(r *http.Request) (map[string]any, error) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	if len(strings.TrimSpace(string(raw))) == 0 {
		return map[string]any{}, nil
	}
	var body map[string]any
	if err := json.Unmarshal(raw, &body); err != nil || body == nil {
		return nil, errors.New("Invalid JSON body")
	}
	return body, nil
}

func (s *serverCtx) saveMultipartToTemp(fh *multipart.FileHeader) (string, error) {
	src, err := fh.Open()
	if err != nil {
		return "", err
	}
	defer src.Close()

	tmpDir := filepath.Join(s.baseDir, "_backup")
	_ = os.MkdirAll(tmpDir, 0o755)
	f, err := os.CreateTemp(tmpDir, "mod_upload_*.tmp")
	if err != nil {
		return "", err
	}
	tmpPath := f.Name()

	n, copyErr := io.Copy(f, io.LimitReader(src, maxModUploadBytes+1))
	closeErr := f.Close()
	if copyErr != nil {
		_ = os.Remove(tmpPath)
		return "", copyErr
	}
	if closeErr != nil {
		_ = os.Remove(tmpPath)
		return "", closeErr
	}
	if n > maxModUploadBytes {
		_ = os.Remove(tmpPath)
		return "", fmt.Errorf("上传文件超过大小限制 (%d MB)", maxModUploadBytes>>20)
	}
	return tmpPath, nil
}

func (s *serverCtx) handleModAndOfflineGET(w http.ResponseWriter, r *http.Request) bool {
	if s.modMgr == nil {
		return false
	}
	path := r.URL.Path
	switch path {
	case "/api/mods/status":
		writeJSON(w, r, http.StatusOK, s.modMgr.GetGameDirStatus())
		return true

	case "/api/mods/skins":
		items, err := s.modMgr.ListSkins()
		if err != nil {
			s.writeModError(w, r, err)
			return true
		}
		if items == nil {
			items = []modmgr.SkinItem{}
		}
		writeJSON(w, r, http.StatusOK, map[string]any{
			"ok":           true,
			"game_running": s.modMgr.IsGameRunning(),
			"skins":        items,
		})
		return true

	case "/api/mods/skins/preview":
		name := r.URL.Query().Get("name")
		state := r.URL.Query().Get("state")
		data, ct, err := s.modMgr.ReadSkinPreview(name, state)
		if err != nil {
			status := http.StatusNotFound
			if errors.Is(err, modmgr.ErrPathViolation) {
				status = http.StatusBadRequest
			}
			writeJSON(w, r, status, map[string]string{"error": err.Error()})
			return true
		}
		writeCachedBytes(w, r, http.StatusOK, ct, data, nil, makeStrongETag(data), "private, max-age=300", false)
		return true

	case "/api/mods/sights":
		groups, err := s.modMgr.ListSights()
		if err != nil {
			s.writeModError(w, r, err)
			return true
		}
		if groups == nil {
			groups = []modmgr.SightVehicleGroup{}
		}
		writeJSON(w, r, http.StatusOK, map[string]any{
			"ok":           true,
			"game_running": s.modMgr.IsGameRunning(),
			"groups":       groups,
		})
		return true

	case "/api/mods/sounds":
		ov, err := s.modMgr.ListSounds()
		if err != nil {
			s.writeModError(w, r, err)
			return true
		}
		writeJSON(w, r, http.StatusOK, map[string]any{
			"ok":           true,
			"overview":     ov,
			"game_running": ov.GameRunning,
		})
		return true

	case "/api/offline/overview":
		writeJSON(w, r, http.StatusOK, s.modMgr.GetOfflineOverview())
		return true

	case "/api/offline/refresh/status":
		writeJSON(w, r, http.StatusOK, s.modMgr.GetRefreshStatus())
		return true
	}
	return false
}

func (s *serverCtx) handleModAndOfflinePOST(w http.ResponseWriter, r *http.Request) bool {
	if s.modMgr == nil {
		return false
	}
	path := r.URL.Path

	switch path {
	case "/api/mods/skins/import":
		if err := r.ParseMultipartForm(32 << 20); err != nil {
			writeJSON(w, r, http.StatusBadRequest, map[string]string{"error": "解析上传表单失败: " + err.Error()})
			return true
		}
		_, fh, err := r.FormFile("file")
		if err != nil {
			writeJSON(w, r, http.StatusBadRequest, map[string]string{"error": "缺少压缩包文件 (file)"})
			return true
		}
		tmpPath, err := s.saveMultipartToTemp(fh)
		if err != nil {
			writeJSON(w, r, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return true
		}
		defer os.Remove(tmpPath)

		zr, err := zip.OpenReader(tmpPath)
		if err != nil {
			writeJSON(w, r, http.StatusBadRequest, map[string]string{"error": "无效的 ZIP 压缩包: " + err.Error()})
			return true
		}
		defer zr.Close()

		name, cnt, err := s.modMgr.ImportSkinZip(fh.Filename, &zr.Reader)
		if err != nil {
			s.writeModError(w, r, err)
			return true
		}
		writeJSON(w, r, http.StatusOK, map[string]any{"ok": true, "name": name, "files": cnt})
		return true

	case "/api/mods/sights/import":
		if err := r.ParseMultipartForm(32 << 20); err != nil {
			writeJSON(w, r, http.StatusBadRequest, map[string]string{"error": "解析上传表单失败: " + err.Error()})
			return true
		}
		vehicle := strings.TrimSpace(r.FormValue("vehicle"))
		_, fh, err := r.FormFile("file")
		if err != nil {
			writeJSON(w, r, http.StatusBadRequest, map[string]string{"error": "缺少瞄具文件 (file)"})
			return true
		}
		ext := strings.ToLower(filepath.Ext(fh.Filename))
		if ext == ".blk" {
			f, errOpen := fh.Open()
			if errOpen != nil {
				writeJSON(w, r, http.StatusBadRequest, map[string]string{"error": errOpen.Error()})
				return true
			}
			data, errRead := io.ReadAll(io.LimitReader(f, 8<<20))
			_ = f.Close()
			if errRead != nil {
				writeJSON(w, r, http.StatusBadRequest, map[string]string{"error": errRead.Error()})
				return true
			}
			veh, fn, errImp := s.modMgr.ImportSightFile(vehicle, fh.Filename, data)
			if errImp != nil {
				s.writeModError(w, r, errImp)
				return true
			}
			writeJSON(w, r, http.StatusOK, map[string]any{"ok": true, "vehicle": veh, "file_name": fn, "imported": 1})
			return true
		}
		if ext == ".zip" {
			tmpPath, errTmp := s.saveMultipartToTemp(fh)
			if errTmp != nil {
				writeJSON(w, r, http.StatusBadRequest, map[string]string{"error": errTmp.Error()})
				return true
			}
			defer os.Remove(tmpPath)

			zr, errZip := zip.OpenReader(tmpPath)
			if errZip != nil {
				writeJSON(w, r, http.StatusBadRequest, map[string]string{"error": "无效的 ZIP 压缩包: " + errZip.Error()})
				return true
			}
			defer zr.Close()

			cnt, errImp := s.modMgr.ImportSightZip(vehicle, &zr.Reader)
			if errImp != nil {
				s.writeModError(w, r, errImp)
				return true
			}
			writeJSON(w, r, http.StatusOK, map[string]any{"ok": true, "imported": cnt})
			return true
		}
		writeJSON(w, r, http.StatusBadRequest, map[string]string{"error": "仅支持导入 .blk 瞄具或 .zip 压缩包"})
		return true

	case "/api/mods/sounds/import":
		if err := r.ParseMultipartForm(32 << 20); err != nil {
			writeJSON(w, r, http.StatusBadRequest, map[string]string{"error": "解析上传表单失败: " + err.Error()})
			return true
		}
		packName := strings.TrimSpace(r.FormValue("pack_name"))
		_, fh, err := r.FormFile("file")
		if err != nil {
			writeJSON(w, r, http.StatusBadRequest, map[string]string{"error": "缺少音效压缩包文件 (file)"})
			return true
		}
		tmpPath, err := s.saveMultipartToTemp(fh)
		if err != nil {
			writeJSON(w, r, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return true
		}
		defer os.Remove(tmpPath)

		zr, err := zip.OpenReader(tmpPath)
		if err != nil {
			writeJSON(w, r, http.StatusBadRequest, map[string]string{"error": "无效的 ZIP 压缩包: " + err.Error()})
			return true
		}
		defer zr.Close()

		name, banks, err := s.modMgr.ImportSoundZip(packName, fh.Filename, &zr.Reader)
		if err != nil {
			s.writeModError(w, r, err)
			return true
		}
		writeJSON(w, r, http.StatusOK, map[string]any{"ok": true, "name": name, "bank_count": banks})
		return true
	}

	if !strings.HasPrefix(path, "/api/mods/") && path != "/api/offline/refresh" {
		return false
	}

	body, err := readSmallJSONBody(r)
	if err != nil {
		writeJSON(w, r, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return true
	}

	switch path {
	case "/api/mods/config":
		if autoDetect, _ := body["auto_detect"].(bool); autoDetect {
			st, errDet := s.modMgr.AutoDetectAndSaveGameDir()
			if errDet != nil {
				s.writeModError(w, r, errDet)
				return true
			}
			writeJSON(w, r, http.StatusOK, map[string]any{"ok": true, "status": st})
			return true
		}
		dir, _ := body["wt_game_dir"].(string)
		st, errSet := s.modMgr.SetGameDir(dir)
		if errSet != nil {
			s.writeModError(w, r, errSet)
			return true
		}
		writeJSON(w, r, http.StatusOK, map[string]any{"ok": true, "status": st})
		return true

	case "/api/mods/open-folder":
		kind, _ := body["kind"].(string)
		sub, _ := body["sub"].(string)
		if errOpen := s.modMgr.OpenSafeFolder(kind, sub); errOpen != nil {
			s.writeModError(w, r, errOpen)
			return true
		}
		writeJSON(w, r, http.StatusOK, map[string]any{"ok": true})
		return true

	case "/api/mods/skins/toggle":
		name, _ := body["name"].(string)
		enable, _ := body["enable"].(bool)
		if errTog := s.modMgr.ToggleSkin(name, enable); errTog != nil {
			s.writeModError(w, r, errTog)
			return true
		}
		writeJSON(w, r, http.StatusOK, map[string]any{"ok": true})
		return true

	case "/api/mods/skins/delete":
		name, _ := body["name"].(string)
		state, _ := body["state"].(string)
		confirm, _ := body["confirm"].(bool)
		if errDel := s.modMgr.DeleteSkin(name, state, confirm); errDel != nil {
			s.writeModError(w, r, errDel)
			return true
		}
		writeJSON(w, r, http.StatusOK, map[string]any{"ok": true})
		return true

	case "/api/mods/sights/toggle":
		vehicle, _ := body["vehicle"].(string)
		fileName, _ := body["file_name"].(string)
		enable, _ := body["enable"].(bool)
		if errTog := s.modMgr.ToggleSight(vehicle, fileName, enable); errTog != nil {
			s.writeModError(w, r, errTog)
			return true
		}
		writeJSON(w, r, http.StatusOK, map[string]any{"ok": true})
		return true

	case "/api/mods/sights/delete":
		vehicle, _ := body["vehicle"].(string)
		fileName, _ := body["file_name"].(string)
		state, _ := body["state"].(string)
		confirm, _ := body["confirm"].(bool)
		if errDel := s.modMgr.DeleteSight(vehicle, fileName, state, confirm); errDel != nil {
			s.writeModError(w, r, errDel)
			return true
		}
		writeJSON(w, r, http.StatusOK, map[string]any{"ok": true})
		return true

	case "/api/mods/sounds/activate":
		name, _ := body["name"].(string)
		if errAct := s.modMgr.ActivateSoundPack(name); errAct != nil {
			s.writeModError(w, r, errAct)
			return true
		}
		writeJSON(w, r, http.StatusOK, map[string]any{"ok": true})
		return true

	case "/api/mods/sounds/deactivate":
		if errDeact := s.modMgr.DeactivateSoundMod(); errDeact != nil {
			s.writeModError(w, r, errDeact)
			return true
		}
		writeJSON(w, r, http.StatusOK, map[string]any{"ok": true})
		return true

	case "/api/mods/sounds/archive":
		name, _ := body["name"].(string)
		saved, errArc := s.modMgr.ArchiveCurrentSoundMod(name)
		if errArc != nil {
			s.writeModError(w, r, errArc)
			return true
		}
		writeJSON(w, r, http.StatusOK, map[string]any{"ok": true, "name": saved})
		return true

	case "/api/mods/sounds/delete":
		name, _ := body["name"].(string)
		confirm, _ := body["confirm"].(bool)
		if errDel := s.modMgr.DeleteSoundPack(name, confirm); errDel != nil {
			s.writeModError(w, r, errDel)
			return true
		}
		writeJSON(w, r, http.StatusOK, map[string]any{"ok": true})
		return true

	case "/api/mods/sounds/config-toggle":
		enable, _ := body["enable"].(bool)
		cfgSt, errCfg := s.modMgr.SetSoundConfigEnabled(enable)
		if errCfg != nil {
			s.writeModError(w, r, errCfg)
			return true
		}
		writeJSON(w, r, http.StatusOK, map[string]any{"ok": true, "sound_config": cfgSt})
		return true

	case "/api/offline/refresh":
		scope, _ := body["scope"].(string)
		st, errRef := s.modMgr.StartRefresh(scope)
		if errRef != nil {
			s.writeModError(w, r, errRef)
			return true
		}
		writeJSON(w, r, http.StatusAccepted, map[string]any{"ok": true, "status": st})
		return true
	}

	return false
}
