package modmgr

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
)

const (
	defaultMaxZipTotalBytes int64 = 2 << 30 // 2 GiB
	defaultMaxZipFiles      int   = 5000
	maxSingleZipFileBytes   int64 = 512 << 20 // 512 MiB
)

var dangerousExtensions = map[string]bool{
	".exe": true,
	".dll": true,
	".bat": true,
	".cmd": true,
	".ps1": true,
	".vbs": true,
	".scr": true,
	".msi": true,
	".com": true,
	".pif": true,
}

// ValidateSingleName verifies that name is a single safe path segment (no slashes, "..", drive letters, or control chars).
func ValidateSingleName(name string) (string, error) {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" || trimmed == "." || trimmed == ".." {
		return "", fmt.Errorf("%w: 非法名称 %q", ErrPathViolation, name)
	}
	if strings.ContainsRune(trimmed, 0) {
		return "", fmt.Errorf("%w: 名称包含空字节", ErrPathViolation)
	}
	if strings.ContainsAny(trimmed, `/\`) {
		return "", fmt.Errorf("%w: 名称不得包含路径分隔符", ErrPathViolation)
	}
	if strings.ContainsAny(trimmed, `<>:"|?*`) {
		return "", fmt.Errorf("%w: 名称包含非法字符", ErrPathViolation)
	}
	for _, r := range trimmed {
		if r < 32 {
			return "", fmt.Errorf("%w: 名称包含控制字符", ErrPathViolation)
		}
	}
	return trimmed, nil
}

// SanitizeFolderName cleans an arbitrary string (like a ZIP filename) into a safe single directory name.
func SanitizeFolderName(raw string) string {
	s := strings.TrimSpace(raw)
	s = strings.Map(func(r rune) rune {
		if r < 32 || strings.ContainsRune(`/\<>:"|?*`, r) {
			return '_'
		}
		return r
	}, s)
	s = strings.Trim(s, ". ")
	if s == "" || s == "." || s == ".." {
		return "imported_mod"
	}
	return s
}

func isPathWithin(absRoot, absTarget string) bool {
	rel, err := filepath.Rel(absRoot, absTarget)
	if err != nil {
		return false
	}
	if rel == "." {
		return true
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return false
	}
	if filepath.IsAbs(rel) {
		return false
	}
	return true
}

func rejectSymlinksBetween(absRoot, absTarget string) error {
	rel, err := filepath.Rel(absRoot, absTarget)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrPathViolation, err)
	}
	if rel == "." {
		info, err := os.Lstat(absRoot)
		if err == nil && info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("%w: 根目录不得为符号链接", ErrPathViolation)
		}
		return nil
	}
	if !isPathWithin(absRoot, absTarget) {
		return fmt.Errorf("%w: 目标路径越界", ErrPathViolation)
	}
	if info, err := os.Lstat(absRoot); err == nil && info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("%w: 根目录不得为符号链接", ErrPathViolation)
	}
	parts := strings.Split(rel, string(filepath.Separator))
	cur := absRoot
	for _, part := range parts {
		if part == "" || part == "." {
			continue
		}
		cur = filepath.Join(cur, part)
		info, err := os.Lstat(cur)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				break
			}
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("%w: 拒绝符号链接逃逸 (%s)", ErrPathViolation, cur)
		}
	}

	// Verify EvalSymlinks on root and deepest existing directory agree on prefix.
	evalRoot, errRoot := filepath.EvalSymlinks(absRoot)
	if errRoot == nil {
		probe := absTarget
		for {
			if _, err := os.Lstat(probe); err == nil {
				evalProbe, errP := filepath.EvalSymlinks(probe)
				if errP != nil {
					return fmt.Errorf("%w: %v", ErrPathViolation, errP)
				}
				if !isPathWithin(evalRoot, evalProbe) {
					return fmt.Errorf("%w: 符号链接目标逃逸出白名单目录", ErrPathViolation)
				}
				break
			}
			parent := filepath.Dir(probe)
			if parent == probe {
				break
			}
			probe = parent
		}
	}
	return nil
}

// SafeResolveWithin cleans and verifies that root + relParts stays strictly inside root without symlink escape.
func SafeResolveWithin(root string, relParts ...string) (string, error) {
	if strings.TrimSpace(root) == "" {
		return "", fmt.Errorf("%w: 根目录为空", ErrPathViolation)
	}
	absRoot, err := filepath.Abs(filepath.Clean(root))
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrPathViolation, err)
	}
	cur := absRoot
	for _, raw := range relParts {
		if strings.ContainsRune(raw, 0) {
			return "", fmt.Errorf("%w: 路径包含空字节", ErrPathViolation)
		}
		slash := strings.ReplaceAll(raw, `\`, `/`)
		if strings.HasPrefix(slash, "/") || (len(slash) >= 2 && slash[1] == ':') {
			return "", fmt.Errorf("%w: 禁止绝对路径段 %q", ErrPathViolation, raw)
		}
		for _, seg := range strings.Split(slash, "/") {
			if seg == "" || seg == "." {
				continue
			}
			if seg == ".." {
				return "", fmt.Errorf("%w: 禁止上级目录穿越 %q", ErrPathViolation, raw)
			}
			if _, err := ValidateSingleName(seg); err != nil {
				return "", err
			}
			cur = filepath.Join(cur, seg)
		}
	}
	cleanTarget := filepath.Clean(cur)
	if !isPathWithin(absRoot, cleanTarget) {
		return "", fmt.Errorf("%w: 路径越界 %q", ErrPathViolation, cleanTarget)
	}
	if err := rejectSymlinksBetween(absRoot, cleanTarget); err != nil {
		return "", err
	}
	return cleanTarget, nil
}

// ZipExtractOptions configures Zip-Slip safe extraction.
type ZipExtractOptions struct {
	AllowedExts   map[string]bool
	StripPrefix   string
	MaxTotalBytes int64
	MaxFiles      int
}

func normalizeZipRelPath(rawName string) (string, error) {
	if strings.ContainsRune(rawName, 0) {
		return "", fmt.Errorf("%w: ZIP 项包含空字节", ErrPathViolation)
	}
	slashed := strings.ReplaceAll(rawName, `\`, `/`)
	if strings.HasPrefix(slashed, "/") || (len(slashed) >= 2 && slashed[1] == ':') {
		return "", fmt.Errorf("%w: ZIP 包含绝对路径 %q", ErrPathViolation, rawName)
	}
	for _, seg := range strings.Split(slashed, "/") {
		if seg == ".." {
			return "", fmt.Errorf("%w: ZIP 包含路径穿越 %q", ErrPathViolation, rawName)
		}
	}
	cleaned := path.Clean(slashed)
	if cleaned == "." || cleaned == "" {
		return "", nil
	}
	if cleaned == ".." || strings.HasPrefix(cleaned, "../") || strings.HasPrefix(cleaned, "/") {
		return "", fmt.Errorf("%w: ZIP 路径越界 %q", ErrPathViolation, rawName)
	}
	return cleaned, nil
}

func isIgnoredZipJunk(rel string) bool {
	if rel == "" {
		return true
	}
	low := strings.ToLower(rel)
	if low == "__macosx" || strings.HasPrefix(low, "__macosx/") {
		return true
	}
	base := path.Base(low)
	return base == "thumbs.db" || base == ".ds_store" || base == "desktop.ini"
}

// SafeExtractZip extracts zip entries into destDir while blocking Zip-Slip, symlinks, and dangerous executables.
func SafeExtractZip(zr *zip.Reader, destDir string, opts ZipExtractOptions) ([]string, error) {
	if zr == nil {
		return nil, errors.New("ZIP 读取器为空")
	}
	maxBytes := opts.MaxTotalBytes
	if maxBytes <= 0 {
		maxBytes = defaultMaxZipTotalBytes
	}
	maxFiles := opts.MaxFiles
	if maxFiles <= 0 {
		maxFiles = defaultMaxZipFiles
	}
	absDest, err := filepath.Abs(filepath.Clean(destDir))
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(absDest, 0o755); err != nil {
		return nil, err
	}
	if err := rejectSymlinksBetween(absDest, absDest); err != nil {
		return nil, err
	}

	stripPrefix := strings.Trim(strings.ReplaceAll(opts.StripPrefix, `\`, `/`), "/")
	var totalWritten int64
	var extracted []string

	for _, f := range zr.File {
		if f.Mode()&os.ModeSymlink != 0 {
			return nil, fmt.Errorf("%w: ZIP 内禁止包含符号链接 %q", ErrPathViolation, f.Name)
		}
		norm, err := normalizeZipRelPath(f.Name)
		if err != nil {
			return nil, err
		}
		if isIgnoredZipJunk(norm) {
			continue
		}
		if stripPrefix != "" {
			if norm == stripPrefix {
				continue
			}
			if strings.HasPrefix(strings.ToLower(norm), strings.ToLower(stripPrefix)+"/") {
				norm = norm[len(stripPrefix)+1:]
			}
		}
		if norm == "" {
			continue
		}
		if f.FileInfo().IsDir() {
			continue
		}
		ext := strings.ToLower(path.Ext(norm))
		if dangerousExtensions[ext] {
			return nil, fmt.Errorf("%w: 拒绝危险可执行文件 %q", ErrPathViolation, norm)
		}
		if len(opts.AllowedExts) > 0 && !opts.AllowedExts[ext] {
			continue
		}
		if len(extracted) >= maxFiles {
			return nil, fmt.Errorf("ZIP 文件数量超过上限 (%d)", maxFiles)
		}
		if f.UncompressedSize64 > uint64(maxSingleZipFileBytes) {
			return nil, fmt.Errorf("ZIP 单文件 %q 体积超过上限", norm)
		}

		target, err := SafeResolveWithin(absDest, norm)
		if err != nil {
			return nil, err
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return nil, err
		}

		rc, err := f.Open()
		if err != nil {
			return nil, err
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
		if err != nil {
			_ = rc.Close()
			return nil, err
		}
		limited := io.LimitReader(rc, maxSingleZipFileBytes+1)
		n, copyErr := io.Copy(out, limited)
		closeErr := out.Close()
		_ = rc.Close()
		if copyErr != nil {
			return nil, copyErr
		}
		if closeErr != nil {
			return nil, closeErr
		}
		if n > maxSingleZipFileBytes {
			return nil, fmt.Errorf("ZIP 单文件 %q 解压体积超过上限", norm)
		}
		totalWritten += n
		if totalWritten > maxBytes {
			return nil, fmt.Errorf("ZIP 解压总大小超过上限")
		}
		extracted = append(extracted, norm)
	}
	return extracted, nil
}

func copyDirRecursive(src, dst string) error {
	return filepath.WalkDir(src, func(p string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("%w: 拒绝复制符号链接 %s", ErrPathViolation, p)
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		target := dst
		if rel != "." {
			target = filepath.Join(dst, rel)
		}
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		return copySingleFile(p, target)
	})
}

func copySingleFile(src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

// safeMoveDir moves a directory across same or different drives atomically where possible.
func safeMoveDir(src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	if err := os.Rename(src, dst); err == nil {
		return nil
	}
	tmpDst := dst + ".moving.tmp"
	_ = os.RemoveAll(tmpDst)
	if err := copyDirRecursive(src, tmpDst); err != nil {
		_ = os.RemoveAll(tmpDst)
		return err
	}
	if err := os.Rename(tmpDst, dst); err != nil {
		_ = os.RemoveAll(tmpDst)
		return err
	}
	return os.RemoveAll(src)
}

// safeMoveFile moves a single file across same or different drives safely.
func safeMoveFile(src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	if err := os.Rename(src, dst); err == nil {
		return nil
	}
	tmpDst := dst + ".moving.tmp"
	_ = os.Remove(tmpDst)
	if err := copySingleFile(src, tmpDst); err != nil {
		_ = os.Remove(tmpDst)
		return err
	}
	if err := os.Rename(tmpDst, dst); err != nil {
		_ = os.Remove(tmpDst)
		return err
	}
	return os.Remove(src)
}
