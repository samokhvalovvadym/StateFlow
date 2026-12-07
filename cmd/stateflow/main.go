package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/samokhvalovvadym/StateFlow/internal/config"
	"github.com/samokhvalovvadym/StateFlow/internal/logger"
	"github.com/samokhvalovvadym/StateFlow/internal/process"
	"github.com/samokhvalovvadym/StateFlow/internal/switcher"
	"github.com/samokhvalovvadym/StateFlow/internal/tray"
)

func main() {
	log, logFile, err := logger.New()
	if err != nil {
		fmt.Fprintf(os.Stderr, "initialize logger: %v\n", err)
		os.Exit(1)
	}
	defer logFile.Close()

	cfgPath, err := configPath()
	if err != nil {
		log.Error("resolve config path", "error", err)
		os.Exit(1)
	}

	cfg, err := config.LoadOrCreate(cfgPath)
	if err != nil {
		log.Error("load config", "error", err)
		os.Exit(1)
	}
	log.Info("using config", "path", cfgPath)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	requests := make(chan config.Mode, 1)
	trayReady := make(chan struct{})
	engine := switcher.New(cfg, process.NewManager(log), log)
	engineDone := make(chan error, 1)
	go func() {
		<-trayReady
		err := engine.Run(ctx, requests)
		engineDone <- err
		if err != nil {
			tray.Quit()
		}
	}()

	tray.Run(requests, cancel, trayReady)
	cancel()
	if err := <-engineDone; err != nil {
		log.Error("mode switcher stopped", "error", err)
	}
}

func configPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("get user config directory: %w", err)
	}
	return filepath.Join(dir, "StateFlow", "config.yaml"), nil
}
