package session

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/samokhvalovvadym/StateFlow/internal/config"
)

func TestTrackerPersistsDailyTotalsAcrossRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "stats.json")
	start := time.Date(2026, 12, 7, 9, 0, 0, 0, time.Local)
	tracker, err := NewTracker(path, config.Work, start)
	if err != nil {
		t.Fatal(err)
	}
	if err := tracker.Switch(config.Coding, start.Add(30*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := tracker.Flush(start.Add(90 * time.Minute)); err != nil {
		t.Fatal(err)
	}

	reloaded, err := NewTracker(path, config.Gaming, start.Add(2*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	snapshot := reloaded.Snapshot(start.Add(2 * time.Hour))
	if got := snapshot.Today[config.Work]; got != 30*time.Minute {
		t.Errorf("work total = %v, want 30m", got)
	}
	if got := snapshot.Today[config.Coding]; got != time.Hour {
		t.Errorf("coding total = %v, want 1h", got)
	}
	if snapshot.Mode != config.Coding {
		t.Errorf("active mode = %q, want coding restored from stats", snapshot.Mode)
	}
	if snapshot.Elapsed != 90*time.Minute {
		t.Errorf("restored session elapsed = %v, want 1h30m", snapshot.Elapsed)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("stats file not persisted: %v", err)
	}
}

func TestFlushDoesNotResetModeSessionTimer(t *testing.T) {
	start := time.Date(2026, 12, 7, 9, 0, 0, 0, time.Local)
	tracker, err := NewTracker(filepath.Join(t.TempDir(), "stats.json"), config.Work, start)
	if err != nil {
		t.Fatal(err)
	}
	if err := tracker.Flush(start.Add(20 * time.Minute)); err != nil {
		t.Fatal(err)
	}
	if got := tracker.Snapshot(start.Add(30 * time.Minute)).Elapsed; got != 30*time.Minute {
		t.Fatalf("session elapsed after periodic flush = %v, want 30m", got)
	}
}

func TestTrackerSplitsTimeAtMidnight(t *testing.T) {
	path := filepath.Join(t.TempDir(), "stats.json")
	start := time.Date(2026, 12, 7, 23, 30, 0, 0, time.Local)
	tracker, err := NewTracker(path, config.Work, start)
	if err != nil {
		t.Fatal(err)
	}
	now := start.Add(time.Hour)
	snapshot := tracker.Snapshot(now)
	if got := snapshot.Today[config.Work]; got != 30*time.Minute {
		t.Errorf("today total = %v, want 30m", got)
	}
	if snapshot.Elapsed != time.Hour {
		t.Errorf("session elapsed = %v, want 1h", snapshot.Elapsed)
	}
	if err := tracker.Flush(now); err != nil {
		t.Fatal(err)
	}
	reloaded, err := NewTracker(path, config.Work, now)
	if err != nil {
		t.Fatal(err)
	}
	if got := reloaded.Snapshot(now).Today[config.Work]; got != 30*time.Minute {
		t.Errorf("persisted today total = %v, want 30m", got)
	}
}
