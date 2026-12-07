package switcher

import (
	"context"
	"io"
	"log/slog"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/samokhvalovvadym/StateFlow/internal/config"
	"github.com/samokhvalovvadym/StateFlow/internal/session"
)

type recordingController struct {
	applied  []config.ModeSettings
	enforced []config.ModeSettings
}

func (r *recordingController) Apply(_ context.Context, settings config.ModeSettings) error {
	r.applied = append(r.applied, settings)
	return nil
}

func (r *recordingController) Enforce(_ context.Context, settings config.ModeSettings) error {
	r.enforced = append(r.enforced, settings)
	return nil
}

func TestRunAppliesInitialModeAndRequestedMode(t *testing.T) {
	dir := t.TempDir()
	store := config.NewStore(filepath.Join(dir, "config.yaml"), nil)
	cfg := config.Defaults()
	cfg.Modes[config.Coding] = config.ModeSettings{Keep: []string{"code.exe"}}
	if err := store.Save(cfg); err != nil {
		t.Fatal(err)
	}
	controller := &recordingController{}
	tracker, err := session.NewTracker(filepath.Join(dir, "stats.json"), config.Work, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	engine := New(store, controller, tracker, slog.New(slog.NewTextHandler(io.Discard, nil)))
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- engine.Run(ctx) }()
	requestCtx, requestCancel := context.WithTimeout(context.Background(), time.Second)
	defer requestCancel()
	if err := engine.ChangeMode(requestCtx, config.Coding); err != nil {
		t.Fatalf("ChangeMode() error = %v", err)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	want := []config.ModeSettings{cfg.Modes[config.Work], cfg.Modes[config.Coding]}
	if !reflect.DeepEqual(controller.applied, want) {
		t.Fatalf("applied modes = %#v, want %#v", controller.applied, want)
	}
}

func TestRestartReloadsConfigAndReappliesCurrentMode(t *testing.T) {
	dir := t.TempDir()
	store := config.NewStore(filepath.Join(dir, "config.yaml"), nil)
	cfg := config.Defaults()
	if err := store.Save(cfg); err != nil {
		t.Fatal(err)
	}
	controller := &recordingController{}
	tracker, err := session.NewTracker(filepath.Join(dir, "stats.json"), config.Work, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	engine := New(store, controller, tracker, slog.New(slog.NewTextHandler(io.Discard, nil)))
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- engine.Run(ctx) }()
	requestCtx, requestCancel := context.WithTimeout(context.Background(), time.Second)
	defer requestCancel()
	if err := engine.ChangeMode(requestCtx, config.Coding); err != nil {
		t.Fatal(err)
	}
	cfg.Modes[config.Coding] = config.ModeSettings{Keep: []string{"new-editor.exe"}}
	if err := store.Save(cfg); err != nil {
		t.Fatal(err)
	}
	if err := engine.Restart(requestCtx); err != nil {
		t.Fatalf("Restart() error = %v", err)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	want := []config.ModeSettings{cfg.Modes[config.Work], config.ModeSettings{}, cfg.Modes[config.Coding]}
	if !reflect.DeepEqual(controller.applied, want) {
		t.Fatalf("applied settings = %#v, want %#v", controller.applied, want)
	}
}
