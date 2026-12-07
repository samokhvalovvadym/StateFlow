package session

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/samokhvalovvadym/StateFlow/internal/config"
)

type Snapshot struct {
	Mode      config.Mode                   `json:"mode"`
	StartedAt time.Time                     `json:"startedAt"`
	Elapsed   time.Duration                 `json:"elapsed"`
	Today     map[config.Mode]time.Duration `json:"today"`
}

type diskStats struct {
	Mode          config.Mode                      `json:"mode,omitempty"`
	ModeStartedAt time.Time                        `json:"mode_started_at,omitempty"`
	TotalsNS      map[string]map[config.Mode]int64 `json:"totals_ns"`
}

type Tracker struct {
	mu             sync.Mutex
	path           string
	mode           config.Mode
	modeStartedAt  time.Time
	accountedUntil time.Time
	totalsNS       map[string]map[config.Mode]int64
}

func NewTracker(path string, initialMode config.Mode, now time.Time) (*Tracker, error) {
	t := &Tracker{
		path:           path,
		mode:           initialMode,
		modeStartedAt:  now,
		accountedUntil: now,
		totalsNS:       make(map[string]map[config.Mode]int64),
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return t, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read session stats: %w", err)
	}
	var persisted diskStats
	if err := json.Unmarshal(data, &persisted); err != nil {
		return nil, fmt.Errorf("decode session stats: %w", err)
	}
	if isMode(persisted.Mode) {
		t.mode = persisted.Mode
	}
	if !persisted.ModeStartedAt.IsZero() {
		t.modeStartedAt = persisted.ModeStartedAt
	}
	if persisted.TotalsNS != nil {
		t.totalsNS = persisted.TotalsNS
	}
	return t, nil
}

func (t *Tracker) Mode() config.Mode {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.mode
}

func (t *Tracker) Switch(mode config.Mode, now time.Time) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.accumulateLocked(t.accountedUntil, now)
	t.mode = mode
	t.modeStartedAt = now
	t.accountedUntil = now
	return t.persistLocked()
}

func (t *Tracker) Flush(now time.Time) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.accumulateLocked(t.accountedUntil, now)
	t.accountedUntil = now
	return t.persistLocked()
}

func (t *Tracker) Snapshot(now time.Time) Snapshot {
	t.mu.Lock()
	defer t.mu.Unlock()

	totals := make(map[config.Mode]time.Duration)
	preview := cloneTotals(t.totalsNS)
	accumulate(preview, t.mode, t.accountedUntil, now)
	today := dayKey(now)
	for mode, total := range preview[today] {
		totals[mode] = time.Duration(total)
	}
	elapsed := now.Sub(t.modeStartedAt)
	if elapsed < 0 {
		elapsed = 0
	}
	return Snapshot{Mode: t.mode, StartedAt: t.modeStartedAt, Elapsed: elapsed, Today: totals}
}

func (t *Tracker) accumulateLocked(from, until time.Time) {
	accumulate(t.totalsNS, t.mode, from, until)
}

func accumulate(totals map[string]map[config.Mode]int64, mode config.Mode, from, until time.Time) {
	if until.Before(from) {
		return
	}
	for cursor := from; cursor.Before(until); {
		date := dayKey(cursor)
		nextDate := time.Date(cursor.Year(), cursor.Month(), cursor.Day()+1, 0, 0, 0, 0, cursor.Location())
		end := until
		if nextDate.Before(end) {
			end = nextDate
		}
		if totals[date] == nil {
			totals[date] = make(map[config.Mode]int64)
		}
		totals[date][mode] += end.Sub(cursor).Nanoseconds()
		cursor = end
	}
}

func dayKey(t time.Time) string {
	return t.Format("2006-01-02")
}

func cloneTotals(totals map[string]map[config.Mode]int64) map[string]map[config.Mode]int64 {
	cloned := make(map[string]map[config.Mode]int64, len(totals))
	for date, modes := range totals {
		cloned[date] = make(map[config.Mode]int64, len(modes))
		for mode, duration := range modes {
			cloned[date][mode] = duration
		}
	}
	return cloned
}

func (t *Tracker) persistLocked() error {
	if err := os.MkdirAll(filepath.Dir(t.path), 0700); err != nil {
		return fmt.Errorf("create stats directory: %w", err)
	}
	data, err := json.MarshalIndent(diskStats{
		Mode:          t.mode,
		ModeStartedAt: t.modeStartedAt,
		TotalsNS:      t.totalsNS,
	}, "", "  ")
	if err != nil {
		return fmt.Errorf("encode session stats: %w", err)
	}
	file, err := os.CreateTemp(filepath.Dir(t.path), ".stateflow-stats-*")
	if err != nil {
		return fmt.Errorf("create stats temp file: %w", err)
	}
	tempPath := file.Name()
	defer os.Remove(tempPath)
	if err := file.Chmod(0600); err != nil {
		file.Close()
		return fmt.Errorf("set stats permissions: %w", err)
	}
	if _, err := file.Write(data); err != nil {
		file.Close()
		return fmt.Errorf("write session stats: %w", err)
	}
	if err := file.Sync(); err != nil {
		file.Close()
		return fmt.Errorf("sync session stats: %w", err)
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("close session stats: %w", err)
	}
	if err := os.Rename(tempPath, t.path); err != nil {
		return fmt.Errorf("replace session stats: %w", err)
	}
	return nil
}

func isMode(mode config.Mode) bool {
	for _, supported := range config.Modes {
		if mode == supported {
			return true
		}
	}
	return false
}
