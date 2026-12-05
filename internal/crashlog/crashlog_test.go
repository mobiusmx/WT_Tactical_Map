package crashlog

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInitCreatesLogAndRotatesOversized(t *testing.T) {
	dir := t.TempDir()
	logsDir := filepath.Join(dir, "logs")
	if err := os.MkdirAll(logsDir, 0o755); err != nil {
		t.Fatalf("mkdir failed: %v", err)
	}
	target := filepath.Join(logsDir, "crash.log")
	oversized := make([]byte, maxCrashLogBytes+128)
	for i := range oversized {
		oversized[i] = 'A'
	}
	if err := os.WriteFile(target, oversized, 0o644); err != nil {
		t.Fatalf("write oversized failed: %v", err)
	}

	got, err := Init(dir)
	if err != nil {
		t.Fatalf("Init failed: %v", err)
	}
	defer Close()

	if got != target {
		t.Fatalf("Init path = %q, want %q", got, target)
	}
	if _, err := os.Stat(target + ".1"); err != nil {
		t.Fatalf("expected rotated backup crash.log.1, got err=%v", err)
	}
	st, err := os.Stat(target)
	if err != nil {
		t.Fatalf("stat fresh crash.log failed: %v", err)
	}
	if st.Size() != 0 {
		t.Fatalf("expected fresh crash.log after rotation, got size=%d", st.Size())
	}
}

func TestRecoverWritesStackToCrashLog(t *testing.T) {
	dir := t.TempDir()
	target, err := Init(dir)
	if err != nil {
		t.Fatalf("Init failed: %v", err)
	}
	defer Close()

	func() {
		defer Recover("unit_test_scope")
		panic("boom_test_panic")
	}()

	LogError("unit_test_err", "fatal code=%d", 42)

	raw, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("read crash.log failed: %v", err)
	}
	text := string(raw)
	if !strings.Contains(text, "PANIC in unit_test_scope: boom_test_panic") {
		t.Fatalf("expected panic entry in crash.log, got:\n%s", text)
	}
	if !strings.Contains(text, "ERROR in unit_test_err: fatal code=42") {
		t.Fatalf("expected error entry in crash.log, got:\n%s", text)
	}
}
