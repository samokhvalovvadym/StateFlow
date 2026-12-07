package logger

import (
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
)

func New() (*slog.Logger, *os.File, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return nil, nil, fmt.Errorf("get user config directory: %w", err)
	}
	dir = filepath.Join(dir, "StateFlow")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, nil, fmt.Errorf("create log directory: %w", err)
	}
	file, err := os.OpenFile(filepath.Join(dir, "stateflow.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return nil, nil, fmt.Errorf("open log file: %w", err)
	}
	log := slog.New(slog.NewTextHandler(file, &slog.HandlerOptions{Level: slog.LevelInfo}))
	return log, file, nil
}
