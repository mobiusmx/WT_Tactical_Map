package modmgr

import (
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const DefaultWTGameDir = `D:\steam\steamapps\common\War Thunder`

var vdfPathRegex = regexp.MustCompile(`"path"\s+"([^"]+)"`)
var yupVerRegex = regexp.MustCompile(`7:version(\d+):`)

func defaultSteamRootCandidates() []string {
	roots := []string{
		`D:\steam`,
		`D:\Steam`,
		`C:\Program Files (x86)\Steam`,
		`C:\Program Files\Steam`,
		`E:\Steam`,
		`F:\Steam`,
	}
	if pf86 := os.Getenv("ProgramFiles(x86)"); pf86 != "" {
		roots = append(roots, filepath.Join(pf86, "Steam"))
	}
	if pf := os.Getenv("ProgramFiles"); pf != "" {
		roots = append(roots, filepath.Join(pf, "Steam"))
	}
	return roots
}

// DiscoverCandidateDirs returns deduplicated candidate War Thunder installation directories (read-only).
func DiscoverCandidateDirs() []string {
	raw := []string{
		DefaultWTGameDir,
		`C:\Program Files (x86)\Steam\steamapps\common\War Thunder`,
		`D:\Steam\steamapps\common\War Thunder`,
		`D:\SteamLibrary\steamapps\common\War Thunder`,
		`E:\SteamLibrary\steamapps\common\War Thunder`,
		`F:\SteamLibrary\steamapps\common\War Thunder`,
		`C:\WarThunder`,
		`D:\WarThunder`,
		`D:\Games\War Thunder`,
		`E:\Games\War Thunder`,
	}

	for _, steamRoot := range defaultSteamRootCandidates() {
		raw = append(raw, filepath.Join(steamRoot, "steamapps", "common", "War Thunder"))
		vdfPath := filepath.Join(steamRoot, "steamapps", "libraryfolders.vdf")
		if data, err := os.ReadFile(vdfPath); err == nil {
			matches := vdfPathRegex.FindAllSubmatch(data, -1)
			for _, m := range matches {
				if len(m) >= 2 {
					lib := strings.ReplaceAll(string(m[1]), `\\`, `\`)
					raw = append(raw, filepath.Join(lib, "steamapps", "common", "War Thunder"))
				}
			}
		}
	}

	seen := make(map[string]bool, len(raw))
	out := make([]string, 0, len(raw))
	for _, c := range raw {
		clean := filepath.Clean(strings.TrimSpace(c))
		if clean == "" || clean == "." {
			continue
		}
		key := strings.ToLower(clean)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, clean)
	}
	return out
}

func isFile(p string) bool {
	info, err := os.Stat(p)
	return err == nil && !info.IsDir()
}

// InspectGameDir checks a War Thunder installation directory strictly read-only.
func InspectGameDir(dir string) GameDirStatus {
	clean := strings.TrimSpace(dir)
	if clean != "" {
		clean = filepath.Clean(clean)
	}
	st := GameDirStatus{
		Path: clean,
	}
	if clean == "" {
		st.Message = "未设置游戏目录"
		return st
	}
	info, err := os.Stat(clean)
	if err != nil || !info.IsDir() {
		st.Message = "目录不存在或不可访问"
		return st
	}

	st.HasConfigBlk = isFile(filepath.Join(clean, "config.blk"))
	st.HasAcesExe = isFile(filepath.Join(clean, "win64", "aces.exe")) ||
		isFile(filepath.Join(clean, "win32", "aces.exe")) ||
		isFile(filepath.Join(clean, "aces.exe"))
	st.HasAcesVromfs = isFile(filepath.Join(clean, "aces.vromfs.bin"))

	st.Valid = st.HasConfigBlk || st.HasAcesExe || st.HasAcesVromfs
	if !st.Valid {
		st.Message = "未检测到 config.blk、win64/aces.exe 或 aces.vromfs.bin"
		return st
	}

	ver, src, modTime := DetectClientVersion(clean)
	st.ClientVersion = ver
	st.VersionSource = src
	st.LastModified = modTime
	st.Message = "游戏目录校验通过"
	return st
}

// DetectClientVersion reads War Thunder client version strictly read-only from aces.vromfs.bin header,
// warthunder.yup, or file modification timestamp.
func DetectClientVersion(wtDir string) (version, source, modTime string) {
	vromPath := filepath.Join(wtDir, "aces.vromfs.bin")
	if f, err := os.Open(vromPath); err == nil {
		var hdr [24]byte
		n, _ := io.ReadFull(f, hdr[:])
		_ = f.Close()
		if fi, errStat := os.Stat(vromPath); errStat == nil {
			modTime = fi.ModTime().Format(time.RFC3339)
		}
		if n >= 24 && string(hdr[:4]) == "VRFx" {
			extSz := binary.LittleEndian.Uint32(hdr[16:20])
			if extSz >= 8 {
				v0 := binary.LittleEndian.Uint16(hdr[20:22])
				v1 := binary.LittleEndian.Uint16(hdr[22:24])
				return fmt.Sprintf("%d.%d.0.%d", v1>>8, v1&0xFF, v0), "aces.vromfs.bin", modTime
			}
		}
	}

	yupPath := filepath.Join(wtDir, "warthunder.yup")
	if f, err := os.Open(yupPath); err == nil {
		buf := make([]byte, 4096)
		n, _ := f.Read(buf)
		_ = f.Close()
		if fi, errStat := os.Stat(yupPath); errStat == nil && modTime == "" {
			modTime = fi.ModTime().Format(time.RFC3339)
		}
		if n > 0 {
			chunk := buf[:n]
			if loc := yupVerRegex.FindSubmatchIndex(chunk); len(loc) >= 4 {
				if strLen, errLen := strconv.Atoi(string(chunk[loc[2]:loc[3]])); errLen == nil && strLen > 0 && strLen <= 32 {
					start := loc[1]
					if start+strLen <= len(chunk) {
						return string(chunk[start : start+strLen]), "warthunder.yup", modTime
					}
				}
			}
		}
	}

	for _, rel := range []string{filepath.Join("win64", "aces.exe"), filepath.Join("win32", "aces.exe"), "config.blk"} {
		p := filepath.Join(wtDir, rel)
		if fi, err := os.Stat(p); err == nil {
			if modTime == "" {
				modTime = fi.ModTime().Format(time.RFC3339)
			}
			return "", rel, modTime
		}
	}
	return "", "", modTime
}

func AutoDetectGameDir() (string, []string) {
	cands := DiscoverCandidateDirs()
	var valid []string
	for _, c := range cands {
		if InspectGameDir(c).Valid {
			valid = append(valid, c)
		}
	}
	if len(valid) > 0 {
		return valid[0], valid
	}
	return "", nil
}
