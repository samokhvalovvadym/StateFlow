package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/samokhvalovvadym/StateFlow/internal/config"
	"github.com/samokhvalovvadym/StateFlow/internal/logger"
	"github.com/samokhvalovvadym/StateFlow/internal/process"
	"github.com/samokhvalovvadym/StateFlow/internal/session"
	"github.com/samokhvalovvadym/StateFlow/internal/switcher"
	"github.com/samokhvalovvadym/StateFlow/internal/tray"
	"github.com/samokhvalovvadym/StateFlow/internal/ui"
	"github.com/samokhvalovvadym/StateFlow/internal/version"
)

const dashboardPortEnv = "STATEFLOW_DASHBOARD_PORT"

func main() {
	restartPort, err := run()
	if err != nil {
		reportError("StateFlow", err)
		os.Exit(1)
	}
	if restartPort != "" {
		if err := launchReplacement(restartPort); err != nil {
			reportError("StateFlow restart", err)
			os.Exit(1)
		}
	}
}

func reportError(operation string, err error) {
	log, file, logErr := logger.New()
	if logErr == nil {
		log.Error(operation, "error", err)
		_ = file.Close()
	}
	fmt.Fprintf(os.Stderr, "%s: %v\n", operation, err)
}

func run() (restartPort string, runErr error) {
	log, logFile, err := logger.New()
	if err != nil {
		return "", fmt.Errorf("initialize logger: %w", err)
	}
	defer logFile.Close()
	log.Info("starting StateFlow", "version", version.Current)

	cfgPath, err := configPath()
	if err != nil {
		return "", err
	}
	store := config.NewStore(cfgPath, log)
	cfg, err := store.LoadOrRepair()
	if err != nil {
		return "", fmt.Errorf("load config: %w", err)
	}
	log.Info("using config", "path", cfgPath)
	for _, warning := range cfg.Warnings() {
		log.Warn("configuration warning", "detail", warning)
	}

	processManager := process.NewManager(log)
	statsPath := filepath.Join(filepath.Dir(cfgPath), "stats.json")
	tracker, err := session.NewTracker(statsPath, config.Work, time.Now())
	if err != nil {
		return "", fmt.Errorf("load session stats: %w", err)
	}
	engine := switcher.New(store, processManager, tracker, log)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	restartRequested := make(chan struct{})
	var restartOnce sync.Once
	requestRestart := func() {
		restartOnce.Do(func() { close(restartRequested) })
	}

	engineDone := make(chan error, 1)
	trayReady := make(chan struct{})
	go func() {
		<-trayReady
		engineErr := engine.Run(ctx)
		engineDone <- engineErr
		if engineErr != nil {
			cancel()
			tray.Quit()
		}
	}()

	dashboard, err := ui.Start(engine, store, processManager, log, ui.Options{
		Restart:       requestRestart,
		PreferredPort: os.Getenv(dashboardPortEnv),
	})
	if err != nil {
		cancel()
		close(trayReady)
		<-engineDone
		return "", fmt.Errorf("start dashboard: %w", err)
	}

	go func() {
		select {
		case <-restartRequested:
			tray.Quit()
		case <-ctx.Done():
		}
	}()

	tray.Run(tray.Actions{
		OpenDashboard: func() {
			if err := dashboard.Open(); err != nil {
				log.Error("open dashboard", "error", err)
			}
		},
		ChangeMode: func(mode config.Mode) {
			actionCtx, actionCancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer actionCancel()
			if err := engine.ChangeMode(actionCtx, mode); err != nil {
				log.Error("change mode", "mode", mode, "error", err)
			}
		},
		Restart: requestRestart,
		Status: func() (config.Mode, time.Duration) {
			state := engine.Snapshot(time.Now())
			return state.Mode, state.Elapsed
		},
		Quit: cancel,
	}, trayReady)

	cancel()
	if err := <-engineDone; err != nil {
		log.Error("mode switcher stopped", "error", err)
		runErr = err
	}
	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 5*time.Second)
	if err := dashboard.Close(shutdownCtx); err != nil {
		shutdownCancel()
		return "", err
	}
	shutdownCancel()

	select {
	case <-restartRequested:
		return dashboard.RestartPort(), runErr
	default:
		return "", runErr
	}
}

func launchReplacement(port string) error {
	executable, err := os.Executable()
	if err != nil {
		return fmt.Errorf("locate current executable: %w", err)
	}
	command := exec.Command(executable, os.Args[1:]...)
	command.Env = make([]string, 0, len(os.Environ())+1)
	for _, variable := range os.Environ() {
		if !strings.HasPrefix(variable, dashboardPortEnv+"=") {
			command.Env = append(command.Env, variable)
		}
	}
	command.Env = append(command.Env, dashboardPortEnv+"="+port)
	if err := command.Start(); err != nil {
		return fmt.Errorf("start replacement process: %w", err)
	}
	if err := command.Process.Release(); err != nil {
		return fmt.Errorf("release replacement process handle: %w", err)
	}
	return nil
}

func configPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("get user config directory: %w", err)
	}
	return filepath.Join(dir, "StateFlow", "config.yaml"), nil
}
