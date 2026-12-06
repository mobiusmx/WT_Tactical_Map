package wtclient

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"wt-tactical-map/internal/offlinedata"
	"wt-tactical-map/internal/store"
)

func TestClientConcurrentPollAndFixedWingQueriesNoRace(t *testing.T) {
	var tick atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/map_info.json":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"valid":          true,
				"map_generation": 1,
				"map_min":        []float64{-32768, -32768},
				"map_max":        []float64{32768, 32768},
			})
		case "/map_obj.json":
			n := tick.Add(1)
			y := 0.65 - float64(n%20)*0.002
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"type": "aircraft", "icon": "Player", "color": "#FACC15", "x": 0.5, "y": y, "dx": 0.0, "dy": -1.0},
				{"type": "bombing_point", "color": "#FF2020", "x": 0.5, "y": 0.45},
				{"type": "airfield", "color": "#174DFF", "sx": 0.1, "sy": 0.9, "ex": 0.15, "ey": 0.9},
			})
		case "/indicators":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"valid":         true,
				"army":          "air",
				"type":          "fa_18c_late",
				"speed":         280.0,
				"altitude_hour": 4200.0,
				"vario":         0.5,
				"compass":       0.0,
			})
		case "/state":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"valid":     true,
				"H, m":      4200.0,
				"TAS, km/h": 1020.0,
				"IAS, km/h": 850.0,
				"Vy, m/s":   0.5,
				"M":         0.86,
			})
		case "/hudmsg":
			_ = json.NewEncoder(w).Encode(map[string]any{"events": []any{}, "damage": []any{}})
		case "/map.img":
			w.Header().Set("Content-Type", "image/jpeg")
			_, _ = w.Write([]byte{0xff, 0xd8, 0xff, 0xd9})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	cfg := DefaultAppConfig()
	cfg.WTHost = srv.URL
	cfg.PollHz = 40
	cfg.IndicatorsHz = 5
	cfg.MapInfoHz = 10

	baseDir := filepath.Clean(filepath.Join("..", ".."))
	rs, err := store.NewRouteStore(t.TempDir(), nil)
	if err != nil {
		t.Fatalf("NewRouteStore failed: %v", err)
	}
	c := NewClient(cfg, rs, false)
	c.SetOfflineStore(offlinedata.NewStore(baseDir))
	c.SetBombingConfigProvider(func() BombingConfig {
		lead := 280
		return BombingConfig{
			Enabled:        true,
			SelectedBombID: "us_2000lb_mk_84_ldgp",
			ReleaseLeadMs:  &lead,
		}
	})
	c.SetFlightConfigProvider(func() FlightConfig {
		return FlightConfig{PullupAlertMode: "combat", PullupMarginSec: 1.1}
	})
	c.SetAirEnvelopeResolver(func(model string, ias, tas, mach, altM float64) any {
		return map[string]any{"model": model, "tas": tas}
	})
	c.SetExtraStateProvider(func() map[string]any {
		return map[string]any{"ui_defaults": map[string]any{"poll_hz": 40}}
	})

	c.Start()
	defer c.Stop()

	done := make(chan struct{})
	var wg sync.WaitGroup
	// 4 hotkey-like readers polling IsFixedWingFlightActive() at high frequency
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-done:
					return
				default:
					_ = c.IsFixedWingFlightActive()
					time.Sleep(500 * time.Microsecond)
				}
			}
		}()
	}

	// Concurrent state readers + mutating callbacks
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			select {
			case <-done:
				return
			default:
				_ = c.GetState()
				_ = c.GetStateJSON()
				_ = c.GetProxyCheck()
				time.Sleep(1 * time.Millisecond)
			}
		}
	}()

	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			select {
			case <-done:
				return
			default:
				c.NotifyExtraStateChanged()
				c.RecordBombRelease("Space", time.Now())
				c.SetDangerConfig(100, "intersect")
				c.RefreshMatch()
				time.Sleep(4 * time.Millisecond)
			}
		}
	}()

	time.Sleep(350 * time.Millisecond)
	close(done)
	wg.Wait()
}
