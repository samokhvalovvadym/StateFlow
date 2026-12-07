package switcher

import (
	"context"
	"io"
	"log/slog"
	"reflect"
	"testing"

	"github.com/samokhvalovvadym/StateFlow/internal/config"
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
	cfg := config.Defaults()
	cfg.Modes[config.Coding] = config.ModeSettings{Keep: []string{"code.exe"}}
	controller := &recordingController{}
	requests := make(chan config.Mode, 1)
	requests <- config.Coding
	close(requests)

	err := New(cfg, controller, slog.New(slog.NewTextHandler(io.Discard, nil))).Run(context.Background(), requests)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	want := []config.ModeSettings{cfg.Modes[config.Work], cfg.Modes[config.Coding]}
	if !reflect.DeepEqual(controller.applied, want) {
		t.Fatalf("applied modes = %#v, want %#v", controller.applied, want)
	}
}
