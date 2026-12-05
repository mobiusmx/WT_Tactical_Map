package wtclient

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"

	"wt-tactical-map/internal/crashlog"
)

const maxBombDropLogBytes = 2 * 1024 * 1024

// BombDropLogEntry records a single CCRP-guided bomb release snapshot to logs/bomb_drops.log.
type BombDropLogEntry struct {
	TS                   string   `json:"ts"`
	Vehicle              string   `json:"vehicle"`
	BombID               string   `json:"bomb_id"`
	BombName             string   `json:"bomb_name"`
	Key                  string   `json:"key,omitempty"`
	CdaM2                float64  `json:"cda_m2"`
	DragCx               float64  `json:"drag_cx"`
	GroundSpeedMps       float64  `json:"ground_speed_mps"`
	TasMps               float64  `json:"tas_mps"`
	AltMslM              float64  `json:"alt_msl_m"`
	TargetElevM          float64  `json:"target_elev_m"`
	ElevSource           string   `json:"elev_source"`
	TargetSource         string   `json:"target_source"`
	PitchAngleDeg        float64  `json:"pitch_angle_deg"`
	VyMps                float64  `json:"vy_mps"`
	SmoothLongAccelMps2  float64  `json:"smooth_long_accel_mps2"`
	ReleaseLeadMs        int      `json:"release_lead_ms"`
	ReleaseDelaySec      float64  `json:"release_delay_sec"`
	DropRangeM           float64  `json:"drop_range_m"`
	ReleaseRangeM        float64  `json:"release_range_m"`
	DistToTargetM        *float64 `json:"dist_to_target_m,omitempty"`
	DistToReleaseM       *float64 `json:"dist_to_release_m,omitempty"`
	TimeToReleaseS       *float64 `json:"time_to_release_s,omitempty"`
}

// BombDropLogger writes JSONL drop snapshots asynchronously on a background goroutine
// with 2 MiB automatic rotation, never blocking the main polling loop.
type BombDropLogger struct {
	path   string
	ch     chan []byte
	done   chan struct{}
	once   sync.Once
	mu     sync.Mutex
	closed bool
}

// NewBombDropLogger starts a background JSONL writer for the given log file path.
func NewBombDropLogger(path string) *BombDropLogger {
	if path == "" {
		return nil
	}
	l := &BombDropLogger{
		path: path,
		ch:   make(chan []byte, 64),
		done: make(chan struct{}),
	}
	go l.run()
	return l
}

// Enqueue marshals and queues one entry without blocking. Drops if queue is full or closed.
func (l *BombDropLogger) Enqueue(entry BombDropLogEntry) {
	if l == nil {
		return
	}
	line, err := json.Marshal(entry)
	if err != nil {
		return
	}
	line = append(line, '\n')

	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return
	}
	select {
	case l.ch <- line:
	default:
	}
}

// Close drains queued entries and stops the background writer.
func (l *BombDropLogger) Close() {
	if l == nil {
		return
	}
	l.once.Do(func() {
		l.mu.Lock()
		l.closed = true
		close(l.ch)
		l.mu.Unlock()
		<-l.done
	})
}

func (l *BombDropLogger) run() {
	defer close(l.done)
	defer crashlog.Recover("wtclient.bombDropLogger")

	dir := filepath.Dir(l.path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return
	}

	var f *os.File
	openAppend := func() (*os.File, error) {
		if st, err := os.Stat(l.path); err == nil && st.Size() >= maxBombDropLogBytes {
			backup := l.path + ".1"
			_ = os.Remove(backup)
			_ = os.Rename(l.path, backup)
		}
		return os.OpenFile(l.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	}

	defer func() {
		if f != nil {
			_ = f.Close()
		}
	}()

	for line := range l.ch {
		if f != nil {
			if st, err := f.Stat(); err == nil && st.Size() >= maxBombDropLogBytes {
				_ = f.Close()
				f = nil
			}
		}
		if f == nil {
			opened, err := openAppend()
			if err != nil {
				continue
			}
			f = opened
		}
		_, _ = f.Write(line)
	}
}
