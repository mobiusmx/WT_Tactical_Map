package crashlog

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime/debug"
	"sync"
	"time"
)

const maxCrashLogBytes = 2 * 1024 * 1024

var (
	mu      sync.Mutex
	logFile *os.File
	logPath string
)

// Init initializes logs/crash.log under baseDir, rotates oversized logs (>2 MiB),
// and binds Go's runtime/debug.SetCrashOutput so fatal runtime crashes are persisted.
func Init(baseDir string) (string, error) {
	if baseDir == "" {
		baseDir = "."
	}
	target := filepath.Join(baseDir, "logs", "crash.log")
	return InitPath(target)
}

// InitPath initializes a specific crash log file path (useful for deterministic tests).
func InitPath(target string) (string, error) {
	mu.Lock()
	defer mu.Unlock()

	if target == "" {
		return "", fmt.Errorf("empty crash log path")
	}
	dir := filepath.Dir(target)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}

	if st, err := os.Stat(target); err == nil && st.Size() >= maxCrashLogBytes {
		backup := target + ".1"
		_ = os.Remove(backup)
		_ = os.Rename(target, backup)
	}

	f, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return "", err
	}

	if err := debug.SetCrashOutput(f, debug.CrashOptions{}); err != nil {
		_ = f.Close()
		return "", err
	}

	if logFile != nil && logFile != f {
		_ = logFile.Close()
	}
	logFile = f
	logPath = target
	return target, nil
}

// Close closes the active crash log file (primarily for tests).
func Close() {
	mu.Lock()
	defer mu.Unlock()
	_ = debug.SetCrashOutput(nil, debug.CrashOptions{})
	if logFile != nil {
		_ = logFile.Close()
		logFile = nil
	}
	logPath = ""
}

// Path returns the currently active crash log path.
func Path() string {
	mu.Lock()
	defer mu.Unlock()
	return logPath
}

func writeEntry(entry string) {
	mu.Lock()
	f := logFile
	if f != nil {
		_, _ = f.WriteString(entry)
		_ = f.Sync()
	}
	mu.Unlock()
}

// LogPanic records a recovered panic and full goroutine stack trace to crash.log and stderr.
func LogPanic(scope string, r any) {
	if r == nil {
		return
	}
	ts := time.Now().Format(time.RFC3339)
	stack := debug.Stack()
	entry := fmt.Sprintf("\n=== [%s] PANIC in %s: %v ===\n%s\n", ts, scope, r, string(stack))
	writeEntry(entry)
	_, _ = fmt.Fprint(os.Stderr, entry)
}

// Recover is designed to be called via `defer crashlog.Recover("scope")` at goroutine/callback boundaries.
func Recover(scope string) bool {
	if r := recover(); r != nil {
		LogPanic(scope, r)
		return true
	}
	return false
}

// LogError records a fatal or critical error message to crash.log and stderr.
func LogError(scope, format string, args ...any) {
	ts := time.Now().Format(time.RFC3339)
	msg := fmt.Sprintf(format, args...)
	entry := fmt.Sprintf("\n=== [%s] ERROR in %s: %s ===\n", ts, scope, msg)
	writeEntry(entry)
	_, _ = fmt.Fprint(os.Stderr, entry)
}
