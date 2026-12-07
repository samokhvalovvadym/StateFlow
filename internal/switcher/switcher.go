package switcher

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/samokhvalovvadym/StateFlow/internal/config"
)

type ProcessController interface {
	Apply(context.Context, config.ModeSettings) error
	Enforce(context.Context, config.ModeSettings) error
}

type Switcher struct {
	cfg        config.Config
	controller ProcessController
	log        *slog.Logger
}

func New(cfg config.Config, controller ProcessController, log *slog.Logger) *Switcher {
	return &Switcher{cfg: cfg, controller: controller, log: log}
}

func (s *Switcher) Run(ctx context.Context, requests <-chan config.Mode) error {
	interval, err := s.cfg.Interval()
	if err != nil {
		return err
	}
	active := config.Work
	s.log.Info("mode selected", "mode", active)
	if err := s.controller.Apply(ctx, s.cfg.Modes[active]); err != nil {
		return fmt.Errorf("apply initial %s mode: %w", active, err)
	}

	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case requested, ok := <-requests:
			if !ok {
				return nil
			}
			settings, exists := s.cfg.Modes[requested]
			if !exists {
				s.log.Warn("ignoring unknown mode request", "mode", requested)
				continue
			}
			if requested == active {
				continue
			}
			if err := s.controller.Apply(ctx, settings); err != nil {
				s.log.Error("apply mode failed", "mode", requested, "error", err)
				continue
			}
			active = requested
			s.log.Info("mode selected", "mode", active)
		case <-ticker.C:
			if err := s.controller.Enforce(ctx, s.cfg.Modes[active]); err != nil {
				s.log.Error("process monitoring pass failed", "mode", active, "error", err)
			}
		}
	}
}
