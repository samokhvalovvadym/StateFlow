package process

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/samokhvalovvadym/StateFlow/internal/config"
	"github.com/shirou/gopsutil/v4/process"
)

type Manager struct {
	log *slog.Logger
}

type Status struct {
	Role    string `json:"role"`
	Name    string `json:"name"`
	Running bool   `json:"running"`
}

func NewManager(log *slog.Logger) *Manager {
	return &Manager{log: log}
}

func (m *Manager) Apply(ctx context.Context, settings config.ModeSettings) error {
	for _, spec := range settings.Launch {
		if err := ctx.Err(); err != nil {
			return err
		}
		cmd := exec.Command(spec.Path, spec.Args...)
		if err := cmd.Start(); err != nil {
			return fmt.Errorf("start %q: %w", spec.Path, err)
		}
		go func(command *exec.Cmd, path string) {
			if err := command.Wait(); err != nil {
				m.log.Debug("launched process exited", "path", path, "error", err)
			}
		}(cmd, spec.Path)
		m.log.Info("launched configured process", "path", spec.Path)
	}
	return m.Enforce(ctx, settings)
}

func (m *Manager) Enforce(ctx context.Context, settings config.ModeSettings) error {
	if len(settings.Terminate) == 0 {
		return nil
	}
	targets := make(map[string]struct{}, len(settings.Terminate))
	for _, name := range settings.Terminate {
		targets[strings.ToLower(name)] = struct{}{}
	}
	processes, err := process.Processes()
	if err != nil {
		return fmt.Errorf("enumerate processes: %w", err)
	}
	currentPID := int32(os.Getpid())
	var failures []error
	for _, candidate := range processes {
		if err := ctx.Err(); err != nil {
			return err
		}
		if candidate.Pid == currentPID {
			continue
		}
		name, err := candidate.Name()
		if err != nil {
			m.log.Debug("cannot read process name; leaving process untouched", "pid", candidate.Pid, "error", err)
			continue
		}
		if _, ok := targets[strings.ToLower(name)]; !ok || config.IsProtectedProcessName(name) {
			continue
		}
		executable, err := candidate.Exe()
		if err != nil || executable == "" {
			m.log.Debug("cannot verify process executable; leaving process untouched", "name", name, "pid", candidate.Pid)
			continue
		}
		if isInWindowsDirectory(executable) {
			m.log.Warn("refusing to terminate process with unverified Windows path", "name", name, "pid", candidate.Pid)
			continue
		}
		if err := candidate.Terminate(); err != nil {
			failures = append(failures, fmt.Errorf("terminate %s (pid %d): %w", name, candidate.Pid, err))
			continue
		}
		m.log.Warn("terminated configured process; unsaved work may be lost", "name", name, "pid", candidate.Pid)
	}
	return errors.Join(failures...)
}

func (m *Manager) Statuses(ctx context.Context, settings config.ModeSettings) ([]Status, error) {
	var statuses []Status
	index := make(map[string]int)
	add := func(role, name string) {
		key := role + "\x00" + strings.ToLower(name)
		if _, exists := index[key]; exists {
			return
		}
		index[key] = len(statuses)
		statuses = append(statuses, Status{Role: role, Name: name})
	}
	for _, spec := range settings.Launch {
		add("launch", filepath.Base(spec.Path))
	}
	for _, name := range settings.Keep {
		add("keep", name)
	}
	for _, name := range settings.Terminate {
		add("terminate", name)
	}
	if len(statuses) == 0 {
		return statuses, nil
	}
	targets := make(map[string]struct{})
	for _, status := range statuses {
		targets[strings.ToLower(status.Name)] = struct{}{}
	}
	running := make(map[string]bool)
	items, err := process.Processes()
	if err != nil {
		return nil, fmt.Errorf("enumerate processes: %w", err)
	}
	for _, item := range items {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		name, err := item.Name()
		if err != nil {
			continue
		}
		if _, ok := targets[strings.ToLower(name)]; ok {
			running[strings.ToLower(name)] = true
		}
	}
	for i := range statuses {
		statuses[i].Running = running[strings.ToLower(statuses[i].Name)]
	}
	return statuses, nil
}

func isInWindowsDirectory(executable string) bool {
	windowsDir := os.Getenv("SystemRoot")
	if windowsDir == "" {
		windowsDir = os.Getenv("WINDIR")
	}
	if windowsDir == "" {
		return true
	}
	relative, err := filepath.Rel(filepath.Clean(windowsDir), filepath.Clean(executable))
	if err != nil {
		return true
	}
	return relative == "." || (relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator)))
}
