package switcher

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/samokhvalovvadym/StateFlow/internal/config"
	"github.com/samokhvalovvadym/StateFlow/internal/session"
	"gopkg.in/yaml.v3"
)

type ProcessController interface {
	Apply(context.Context, config.ModeSettings) error
	Enforce(context.Context, config.ModeSettings) error
}

type RequestKind uint8

const (
	SetMode RequestKind = iota
	Restart
)

type Request struct {
	Kind  RequestKind
	Mode  config.Mode
	reply chan error
}

type Snapshot struct {
	Mode      config.Mode                   `json:"mode"`
	StartedAt time.Time                     `json:"startedAt"`
	Elapsed   time.Duration                 `json:"elapsed"`
	Today     map[config.Mode]time.Duration `json:"today"`
	Config    config.Config                 `json:"-"`
	Warnings  []string                      `json:"warnings"`
}

type Switcher struct {
	store      *config.Store
	controller ProcessController
	tracker    *session.Tracker
	log        *slog.Logger
	requests   chan Request

	mu       sync.RWMutex
	cfg      config.Config
	warnings []string
	active   config.Mode
	started  time.Time
}

func New(store *config.Store, controller ProcessController, tracker *session.Tracker, log *slog.Logger) *Switcher {
	return &Switcher{
		store:      store,
		controller: controller,
		tracker:    tracker,
		log:        log,
		requests:   make(chan Request, 16),
		active:     tracker.Mode(),
	}
}

func (s *Switcher) ChangeMode(ctx context.Context, mode config.Mode) error {
	return s.send(ctx, Request{Kind: SetMode, Mode: mode})
}

func (s *Switcher) Restart(ctx context.Context) error {
	return s.send(ctx, Request{Kind: Restart})
}

func (s *Switcher) send(ctx context.Context, request Request) error {
	request.reply = make(chan error, 1)
	select {
	case s.requests <- request:
	case <-ctx.Done():
		return ctx.Err()
	}
	select {
	case err := <-request.reply:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *Switcher) Snapshot(now time.Time) Snapshot {
	s.mu.RLock()
	cfg := cloneConfig(s.cfg)
	warnings := append([]string(nil), s.warnings...)
	mode, started := s.active, s.started
	timer := s.tracker.Snapshot(now)
	s.mu.RUnlock()
	if started.IsZero() {
		started = timer.StartedAt
	}
	return Snapshot{
		Mode:      mode,
		StartedAt: started,
		Elapsed:   timer.Elapsed,
		Today:     timer.Today,
		Config:    cfg,
		Warnings:  warnings,
	}
}

func (s *Switcher) Run(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return nil
	}
	cfg, err := s.store.LoadOrRepair()
	if err != nil {
		return fmt.Errorf("verify config: %w", err)
	}
	active := s.tracker.Mode()
	if _, ok := cfg.Modes[active]; !ok {
		active = config.Work
	}
	if err := s.controller.Apply(ctx, cfg.Modes[active]); err != nil {
		return fmt.Errorf("apply initial %s mode: %w", active, err)
	}
	now := time.Now()
	s.setState(cfg, active, now)

	interval, err := cfg.Interval()
	if err != nil {
		return err
	}
	ticker := time.NewTicker(interval)
	defer func() { ticker.Stop() }()
	statsTicker := time.NewTicker(15 * time.Second)
	defer statsTicker.Stop()

	for {
		select {
		case <-ctx.Done():
			_ = s.tracker.Flush(time.Now())
			return nil
		case request := <-s.requests:
			if request.Kind == Restart {
				ticker.Stop()
			}
			err := s.handleRequest(ctx, request)
			request.reply <- err
			if request.Kind == Restart {
				cfg = s.currentConfig()
				interval, intervalErr := cfg.Interval()
				if intervalErr != nil {
					return intervalErr
				}
				ticker = time.NewTicker(interval)
			}
		case <-ticker.C:
			s.mu.RLock()
			mode, settings := s.active, s.cfg.Modes[s.active]
			s.mu.RUnlock()
			if err := s.controller.Enforce(ctx, settings); err != nil {
				s.log.Error("process monitoring pass failed", "mode", mode, "error", err)
			}
			if err := s.tracker.Flush(time.Now()); err != nil {
				s.log.Error("persist session stats", "error", err)
			}
		case <-statsTicker.C:
			if err := s.tracker.Flush(time.Now()); err != nil {
				s.log.Error("persist session stats", "error", err)
			}
		}
	}
}

func (s *Switcher) handleRequest(ctx context.Context, request Request) error {
	cfg, err := s.store.LoadOrRepair()
	if err != nil {
		return fmt.Errorf("verify config: %w", err)
	}
	s.mu.RLock()
	active, started := s.active, s.started
	s.mu.RUnlock()

	mode := active
	if request.Kind == SetMode {
		if _, ok := cfg.Modes[request.Mode]; !ok {
			return fmt.Errorf("unknown mode %q", request.Mode)
		}
		mode = request.Mode
	} else if request.Kind != Restart {
		return errors.New("unknown switcher request")
	}
	if mode == active && request.Kind == SetMode {
		s.setState(cfg, active, started)
		return nil
	}
	if err := s.controller.Apply(ctx, cfg.Modes[mode]); err != nil {
		return fmt.Errorf("apply %s mode: %w", mode, err)
	}
	if mode != active {
		now := time.Now()
		warnings := cfg.Warnings()
		s.mu.Lock()
		if err := s.tracker.Switch(mode, now); err != nil {
			s.log.Error("persist mode session stats", "error", err)
		}
		started = now
		s.cfg = cloneConfig(cfg)
		s.warnings = warnings
		s.active = mode
		s.started = started
		s.mu.Unlock()
		s.log.Info("mode selected", "mode", mode)
	} else if request.Kind == Restart {
		warnings := cfg.Warnings()
		s.mu.Lock()
		s.cfg = cloneConfig(cfg)
		s.warnings = warnings
		s.active = mode
		s.started = started
		s.mu.Unlock()
		s.log.Info("active mode reapplied", "mode", mode)
		return nil
	}
	s.setState(cfg, mode, started)
	return nil
}

func (s *Switcher) setState(cfg config.Config, mode config.Mode, started time.Time) {
	cloned := cloneConfig(cfg)
	warnings := cfg.Warnings()
	s.mu.Lock()
	s.cfg = cloned
	s.warnings = warnings
	s.active = mode
	s.started = started
	s.mu.Unlock()
}

func (s *Switcher) currentConfig() config.Config {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return cloneConfig(s.cfg)
}

func cloneConfig(cfg config.Config) config.Config {
	data, err := yaml.Marshal(cfg)
	if err != nil {
		return cfg
	}
	var cloned config.Config
	if err := yaml.Unmarshal(data, &cloned); err != nil {
		return cfg
	}
	return cloned
}
