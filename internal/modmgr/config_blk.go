package modmgr

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

const configBlkBackupSuffix = ".wt_tactical_map.bak"

var enableModLineRe = regexp.MustCompile(`(?im)^([ \t]*enable_mod\s*:\s*b\s*=\s*)(yes|no|true|false)([ \t]*(?://[^\r\n]*)?)$`)

type blkSpan struct {
	openBrace  int
	closeBrace int
}

// findTopLevelBlock locates the byte offsets of '{' and matching '}' for a top-level blk block like "sound{".
func findTopLevelBlock(src []byte, blockName string) (blkSpan, bool) {
	n := len(src)
	depth := 0
	inStr := false
	var strQuote byte

	for i := 0; i < n; i++ {
		c := src[i]
		if inStr {
			if c == '\\' && i+1 < n {
				i++
				continue
			}
			if c == strQuote {
				inStr = false
			}
			continue
		}
		if c == '"' || c == '\'' {
			inStr = true
			strQuote = c
			continue
		}
		if c == '/' && i+1 < n && src[i+1] == '/' {
			for i < n && src[i] != '\n' {
				i++
			}
			continue
		}
		if c == '/' && i+1 < n && src[i+1] == '*' {
			i += 2
			for i+1 < n && !(src[i] == '*' && src[i+1] == '/') {
				i++
			}
			i++
			continue
		}
		if c == '{' {
			if depth == 0 {
				// Look backward from '{' on the same line to check identifier name.
				j := i - 1
				for j >= 0 && (src[j] == ' ' || src[j] == '\t' || src[j] == '\r' || src[j] == '\n') {
					j--
				}
				endIdent := j + 1
				for j >= 0 && (src[j] == '_' || (src[j] >= 'a' && src[j] <= 'z') || (src[j] >= 'A' && src[j] <= 'Z') || (src[j] >= '0' && src[j] <= '9')) {
					j--
				}
				ident := string(src[j+1 : endIdent])
				// Verify nothing else precedes ident on its line.
				lineOk := true
				for k := j; k >= 0 && src[k] != '\n'; k-- {
					if src[k] != ' ' && src[k] != '\t' && src[k] != '\r' {
						lineOk = false
						break
					}
				}
				if lineOk && strings.EqualFold(ident, blockName) {
					openIdx := i
					innerDepth := 1
					i++
					for i < n && innerDepth > 0 {
						ch := src[i]
						if inStr {
							if ch == '\\' && i+1 < n {
								i++
								continue
							}
							if ch == strQuote {
								inStr = false
							}
							i++
							continue
						}
						if ch == '"' || ch == '\'' {
							inStr = true
							strQuote = ch
							i++
							continue
						}
						if ch == '/' && i+1 < n && src[i+1] == '/' {
							for i < n && src[i] != '\n' {
								i++
							}
							continue
						}
						if ch == '/' && i+1 < n && src[i+1] == '*' {
							i += 2
							for i+1 < n && !(src[i] == '*' && src[i+1] == '/') {
								i++
							}
							i += 2
							continue
						}
						if ch == '{' {
							innerDepth++
						} else if ch == '}' {
							innerDepth--
							if innerDepth == 0 {
								return blkSpan{openBrace: openIdx, closeBrace: i}, true
							}
						}
						i++
					}
					return blkSpan{}, false
				}
			}
			depth++
		} else if c == '}' {
			if depth > 0 {
				depth--
			}
		}
	}
	return blkSpan{}, false
}

// ReadSoundModConfig reads sound{ enable_mod:b=yes/no } from <wtDir>/config.blk strictly read-only.
func ReadSoundModConfig(wtDir string) SoundConfigStatus {
	var st SoundConfigStatus
	if strings.TrimSpace(wtDir) == "" {
		st.Error = ErrInvalidGameDir.Error()
		return st
	}
	cfgPath, err := SafeResolveWithin(wtDir, "config.blk")
	if err != nil {
		st.Error = err.Error()
		return st
	}
	bakPath := cfgPath + configBlkBackupSuffix
	if fi, errBak := os.Stat(bakPath); errBak == nil && !fi.IsDir() {
		st.HasBackup = true
		st.BackupPath = bakPath
	}

	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		st.Error = fmt.Sprintf("读取 config.blk 失败: %v", err)
		return st
	}
	st.Exists = true

	span, found := findTopLevelBlock(raw, "sound")
	if !found {
		val := false
		st.EnableMod = &val
		return st
	}
	blockBody := string(raw[span.openBrace+1 : span.closeBrace])
	for _, line := range strings.Split(strings.ReplaceAll(blockBody, "\r\n", "\n"), "\n") {
		if m := enableModLineRe.FindStringSubmatch(line); len(m) >= 3 {
			v := strings.EqualFold(m[2], "yes") || strings.EqualFold(m[2], "true")
			st.EnableMod = &v
			return st
		}
	}
	val := false
	st.EnableMod = &val
	return st
}

// SetSoundModEnabled updates only sound{ enable_mod:b=... } in <wtDir>/config.blk.
// Creates <wtDir>/config.blk.wt_tactical_map.bak only once (preserving the original untouched backup).
func SetSoundModEnabled(wtDir string, enable bool) (SoundConfigStatus, error) {
	cfgPath, err := SafeResolveWithin(wtDir, "config.blk")
	if err != nil {
		return SoundConfigStatus{}, err
	}
	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		return SoundConfigStatus{}, fmt.Errorf("读取 config.blk 失败: %w", err)
	}

	// Preserve the very first original backup and never overwrite it on subsequent toggles.
	bakPath := cfgPath + configBlkBackupSuffix
	if _, errBak := os.Stat(bakPath); os.IsNotExist(errBak) {
		if errWrite := os.WriteFile(bakPath, raw, 0o644); errWrite != nil {
			return SoundConfigStatus{}, fmt.Errorf("创建 config.blk 原始备份失败: %w", errWrite)
		}
	}

	nl := "\n"
	if bytes.Contains(raw, []byte("\r\n")) {
		nl = "\r\n"
	}
	targetVal := "no"
	if enable {
		targetVal = "yes"
	}

	var updated []byte
	span, found := findTopLevelBlock(raw, "sound")
	if found {
		prefix := raw[:span.openBrace+1]
		body := string(raw[span.openBrace+1 : span.closeBrace])
		suffix := raw[span.closeBrace:]

		lines := strings.Split(body, "\n")
		replaced := false
		detectedIndent := "  "
		for i, line := range lines {
			noCR := strings.TrimSuffix(line, "\r")
			trimmed := strings.TrimSpace(noCR)
			if trimmed != "" && detectedIndent == "  " {
				wsLen := len(noCR) - len(strings.TrimLeft(noCR, " \t"))
				if wsLen > 0 {
					detectedIndent = noCR[:wsLen]
				}
			}
			if m := enableModLineRe.FindStringSubmatch(noCR); len(m) >= 4 {
				newLine := m[1] + targetVal + m[3]
				if strings.HasSuffix(line, "\r") {
					newLine += "\r"
				}
				lines[i] = newLine
				replaced = true
				break
			}
		}
		if !replaced {
			insertLine := detectedIndent + "enable_mod:b=" + targetVal
			// Insert right before the closing brace line (the last element in lines).
			if len(lines) > 0 {
				last := lines[len(lines)-1]
				newLines := make([]string, 0, len(lines)+1)
				newLines = append(newLines, lines[:len(lines)-1]...)
				if nl == "\r\n" {
					newLines = append(newLines, insertLine+"\r")
				} else {
					newLines = append(newLines, insertLine)
				}
				newLines = append(newLines, last)
				lines = newLines
			} else {
				lines = []string{"", insertLine, ""}
			}
		}
		newBody := strings.Join(lines, "\n")
		updated = make([]byte, 0, len(prefix)+len(newBody)+len(suffix))
		updated = append(updated, prefix...)
		updated = append(updated, newBody...)
		updated = append(updated, suffix...)
	} else {
		var buf bytes.Buffer
		buf.Write(raw)
		if len(raw) > 0 && !bytes.HasSuffix(raw, []byte("\n")) {
			buf.WriteString(nl)
		}
		if len(raw) > 0 {
			buf.WriteString(nl)
		}
		buf.WriteString("sound{" + nl)
		buf.WriteString("  enable_mod:b=" + targetVal + nl)
		buf.WriteString("}" + nl)
		updated = buf.Bytes()
	}

	tmpPath := filepath.Join(filepath.Dir(cfgPath), "config.blk.wt_tactical_map.tmp")
	if err := os.WriteFile(tmpPath, updated, 0o644); err != nil {
		return SoundConfigStatus{}, fmt.Errorf("写入 config.blk 临时文件失败: %w", err)
	}
	if err := os.Rename(tmpPath, cfgPath); err != nil {
		_ = os.Remove(tmpPath)
		return SoundConfigStatus{}, fmt.Errorf("替换 config.blk 失败: %w", err)
	}

	return ReadSoundModConfig(wtDir), nil
}
