package overlay

import (
	"encoding/json"
	"path/filepath"
	"sync"
	"testing"
)

func TestManagerConcurrentSnapshotMarshalAndProfileWrites(t *testing.T) {
	dir := t.TempDir()
	mgr := NewManager(dir, filepath.Join(dir, "routes"))
	defer mgr.Close()

	var wg sync.WaitGroup
	errCh := make(chan error, 16)

	// Writer goroutine 1: UpdateConfig mutating MonitorProfiles & TargetMonitorMode
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 40; i++ {
			mode := "auto_game"
			if i%2 == 0 {
				mode = "manual"
			}
			_, err := mgr.UpdateConfig(map[string]any{
				"target_monitor_mode": mode,
				"target_monitor_key":  "PRIMARY@1920x1080",
				"minimap_size":        280 + (i % 80),
			})
			if err != nil {
				errCh <- err
				return
			}
		}
	}()

	// Writer goroutine 2: SetBounds + FitTargetMonitor + RefreshMonitors
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 40; i++ {
			mgr.SetBounds(OverlayBounds{X: 0, Y: 0, Width: 1920, Height: 1080}, i%3 == 0)
			if i%5 == 0 {
				mgr.FitTargetMonitor()
			} else {
				mgr.RefreshMonitors()
			}
		}
	}()

	// Reader goroutines: simulate 20Hz SSE extraState json.Marshal(Snapshot())
	for r := 0; r < 3; r++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 120; i++ {
				snap := mgr.Snapshot()
				if _, err := json.Marshal(snap); err != nil {
					errCh <- err
					return
				}
			}
		}()
	}

	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatalf("concurrent snapshot/write error: %v", err)
	}
}
