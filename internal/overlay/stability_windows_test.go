//go:build windows

package overlay

import "testing"

func TestEnumerateMonitorsAndFindWTWindow_NoCallbackExhaustion(t *testing.T) {
	const iterations = 3000
	for i := 0; i < iterations; i++ {
		mons := enumerateMonitors()
		if len(mons) == 0 {
			t.Fatalf("iteration %d: expected at least one monitor", i)
		}
		_, _, _, _, _ = findWarThunderWindow()
	}
}

func TestScreenCaptureErrorBranchesNoGDILeak(t *testing.T) {
	procGetCurrentProcess := kernel32.NewProc("GetCurrentProcess")
	procGetGuiResources := user32.NewProc("GetGuiResources")
	if err := procGetGuiResources.Find(); err != nil {
		t.Skip("GetGuiResources unavailable")
	}

	curProc, _, _ := procGetCurrentProcess.Call()
	const grGDIObjs = 0
	gdiCount := func() uint32 {
		r, _, _ := procGetGuiResources.Call(curProc, grGDIObjs)
		return uint32(r)
	}

	// Warm up once so lazy DLL procs / process DPI awareness are initialized before baseline.
	_, _ = CaptureScreenRectGray(0, 0, 16, 16)
	before := gdiCount()

	for i := 0; i < 200; i++ {
		if _, err := CaptureScreenRectGray(0, 0, 0, 100); err == nil {
			t.Fatalf("expected error for zero width")
		}
		if _, err := CaptureScreenRectGray(0, 0, 100, -5); err == nil {
			t.Fatalf("expected error for negative height")
		}
		if _, err := CaptureScreenRectGray(0, 0, 20000, 100); err == nil {
			t.Fatalf("expected error for oversized width")
		}
		if _, err := CaptureScreenRectGray(500000, 500000, 64, 64); err == nil {
			t.Fatalf("expected error for out-of-virtual-screen rect")
		}
	}

	for i := 0; i < 50; i++ {
		img, err := CaptureScreenRectGray(0, 0, 32, 32)
		if err == nil && (img == nil || img.Width != 32 || img.Height != 32) {
			t.Fatalf("unexpected captured image: %+v", img)
		}
	}

	after := gdiCount()
	if after > before+2 {
		t.Fatalf("GDI handle leak detected: before=%d after=%d (delta=%d)", before, after, int64(after)-int64(before))
	}
}
