package config

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"gopkg.in/yaml.v3"
)

type Mode string

const (
	Work   Mode = "work"
	Coding Mode = "coding"
	Gaming Mode = "gaming"
)

var Modes = []Mode{Work, Coding, Gaming}

type Config struct {
	CheckInterval string                `yaml:"check_interval"`
	Modes         map[Mode]ModeSettings `yaml:"modes"`
}

type ModeSettings struct {
	Launch    []LaunchSpec `yaml:"launch,omitempty"`
	Keep      []string     `yaml:"keep,omitempty"`
	Terminate []string     `yaml:"terminate,omitempty"`
}

type LaunchSpec struct {
	Path string   `yaml:"path"`
	Args []string `yaml:"args,omitempty"`
}

func Defaults() Config {
	return Config{
		CheckInterval: "5s",
		Modes: map[Mode]ModeSettings{
			Work:   {},
			Coding: {},
			Gaming: {},
		},
	}
}

func (c Config) Interval() (time.Duration, error) {
	d, err := time.ParseDuration(c.CheckInterval)
	if err != nil {
		return 0, fmt.Errorf("invalid check_interval %q: %w", c.CheckInterval, err)
	}
	return d, nil
}

func (c Config) Validate() error {
	interval, err := c.Interval()
	if err != nil {
		return err
	}
	if interval <= 0 || interval > 24*time.Hour {
		return errors.New("check_interval must be greater than 0 and no more than 24h")
	}
	for _, mode := range Modes {
		settings, ok := c.Modes[mode]
		if !ok {
			return fmt.Errorf("missing required mode %q", mode)
		}
		for i, launch := range settings.Launch {
			if strings.TrimSpace(launch.Path) == "" {
				return fmt.Errorf("mode %q launch[%d] requires a path", mode, i)
			}
		}
		for _, group := range []struct {
			name  string
			names []string
		}{
			{name: "keep", names: settings.Keep},
			{name: "terminate", names: settings.Terminate},
		} {
			for i, name := range group.names {
				if err := validateProcessName(name); err != nil {
					return fmt.Errorf("mode %q %s[%d]: %w", mode, group.name, i, err)
				}
			}
		}
	}
	for mode := range c.Modes {
		if mode != Work && mode != Coding && mode != Gaming {
			return fmt.Errorf("unknown mode %q", mode)
		}
	}
	return nil
}

func validateProcessName(name string) error {
	name = strings.TrimSpace(name)
	if name == "" || filepath.Base(name) != name || strings.ContainsAny(name, `/\`) {
		return errors.New("must be an executable name, not a path")
	}
	if IsProtectedProcessName(name) {
		return fmt.Errorf("%q is a protected Windows process", name)
	}
	return nil
}

func IsProtectedProcessName(name string) bool {
	switch strings.ToLower(name) {
	case "system", "system idle process", "registry", "smss.exe", "csrss.exe",
		"wininit.exe", "winlogon.exe", "services.exe", "lsass.exe",
		"svchost.exe", "fontdrvhost.exe", "dwm.exe", "explorer.exe":
		return true
	default:
		return false
	}
}

func Load(path string) (Config, error) {
	f, err := os.Open(path)
	if err != nil {
		return Config{}, fmt.Errorf("open config: %w", err)
	}
	defer f.Close()

	var cfg Config
	decoder := yaml.NewDecoder(f)
	decoder.KnownFields(true)
	if err := decoder.Decode(&cfg); err != nil {
		return Config{}, fmt.Errorf("decode config: %w", err)
	}
	if err := cfg.Validate(); err != nil {
		return Config{}, fmt.Errorf("validate config: %w", err)
	}
	return cfg, nil
}

func LoadOrCreate(path string) (Config, error) {
	return NewStore(path, nil).LoadOrRepair()
}

type Store struct {
	mu   sync.Mutex
	path string
	log  *slog.Logger
}

func NewStore(path string, log *slog.Logger) *Store {
	return &Store{path: path, log: log}
}

func (s *Store) Path() string { return s.path }

func (s *Store) LoadOrRepair() (Config, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := os.MkdirAll(filepath.Dir(s.path), 0700); err != nil {
		return Config{}, fmt.Errorf("create config directory: %w", err)
	}
	data, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		cfg := Defaults()
		if err := s.writeLocked(cfg); err != nil {
			return Config{}, err
		}
		return cfg, nil
	}
	if err != nil {
		return Config{}, fmt.Errorf("read config: %w", err)
	}

	cfg, err := decode(data)
	if err != nil {
		s.warn("configuration could not be decoded; restoring defaults", "error", err)
		if err := s.backupAndWriteDefaultsLocked(data); err != nil {
			return Config{}, err
		}
		return Defaults(), nil
	}

	repaired := cfg.mergeDefaults()
	cfg.Normalize()
	if err := cfg.Validate(); err != nil {
		s.warn("configuration is invalid; restoring defaults", "error", err)
		if err := s.backupAndWriteDefaultsLocked(data); err != nil {
			return Config{}, err
		}
		return Defaults(), nil
	}
	if repaired {
		s.warn("configuration was missing required settings; defaults were added")
		if err := atomicWrite(s.path+".bak", data, 0600); err != nil {
			return Config{}, fmt.Errorf("back up incomplete config: %w", err)
		}
		if err := s.writeLocked(cfg); err != nil {
			return Config{}, err
		}
	}
	for _, warning := range cfg.Warnings() {
		s.warn("configuration warning", "detail", warning)
	}
	return cfg, nil
}

func (s *Store) SaveYAML(data []byte) (Config, error) {
	cfg, err := decode(data)
	if err != nil {
		return Config{}, fmt.Errorf("decode config: %w", err)
	}
	cfg.Normalize()
	if err := cfg.Validate(); err != nil {
		return Config{}, fmt.Errorf("validate config: %w", err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := os.MkdirAll(filepath.Dir(s.path), 0700); err != nil {
		return Config{}, fmt.Errorf("create config directory: %w", err)
	}
	if err := s.writeLocked(cfg); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

func (s *Store) Save(cfg Config) error {
	cfg.Normalize()
	if err := cfg.Validate(); err != nil {
		return fmt.Errorf("validate config: %w", err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := os.MkdirAll(filepath.Dir(s.path), 0700); err != nil {
		return fmt.Errorf("create config directory: %w", err)
	}
	return s.writeLocked(cfg)
}

func (s *Store) YAML() ([]byte, error) {
	cfg, err := s.LoadOrRepair()
	if err != nil {
		return nil, err
	}
	data, err := yaml.Marshal(cfg)
	if err != nil {
		return nil, fmt.Errorf("encode config: %w", err)
	}
	return data, nil
}

func decode(data []byte) (Config, error) {
	var cfg Config
	decoder := yaml.NewDecoder(strings.NewReader(string(data)))
	decoder.KnownFields(true)
	if err := decoder.Decode(&cfg); err != nil {
		return Config{}, err
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		if err == nil {
			return Config{}, errors.New("multiple YAML documents are not supported")
		}
		return Config{}, err
	}
	return cfg, nil
}

func (c *Config) mergeDefaults() bool {
	defaults := Defaults()
	repaired := false
	if strings.TrimSpace(c.CheckInterval) == "" {
		c.CheckInterval = defaults.CheckInterval
		repaired = true
	}
	if c.Modes == nil {
		c.Modes = make(map[Mode]ModeSettings, len(defaults.Modes))
		repaired = true
	}
	for mode, settings := range defaults.Modes {
		if _, ok := c.Modes[mode]; !ok {
			c.Modes[mode] = settings
			repaired = true
		}
	}
	return repaired
}

func (c *Config) Normalize() {
	c.CheckInterval = strings.TrimSpace(c.CheckInterval)
	for mode, settings := range c.Modes {
		for i := range settings.Launch {
			settings.Launch[i].Path = strings.TrimSpace(settings.Launch[i].Path)
			for j := range settings.Launch[i].Args {
				settings.Launch[i].Args[j] = strings.TrimSpace(settings.Launch[i].Args[j])
			}
		}
		for i := range settings.Keep {
			settings.Keep[i] = strings.TrimSpace(settings.Keep[i])
		}
		for i := range settings.Terminate {
			settings.Terminate[i] = strings.TrimSpace(settings.Terminate[i])
		}
		c.Modes[mode] = settings
	}
}

func (c Config) Warnings() []string {
	var warnings []string
	for _, mode := range Modes {
		for _, launch := range c.Modes[mode].Launch {
			if _, err := os.Stat(launch.Path); err != nil {
				warnings = append(warnings, fmt.Sprintf("%s launch path does not exist: %s", mode, launch.Path))
			}
		}
	}
	return warnings
}

func (s *Store) backupAndWriteDefaultsLocked(original []byte) error {
	backupPath := s.path + ".bak"
	if err := atomicWrite(backupPath, original, 0600); err != nil {
		return fmt.Errorf("back up invalid config: %w", err)
	}
	return s.writeLocked(Defaults())
}

func (s *Store) writeLocked(cfg Config) error {
	data, err := yaml.Marshal(cfg)
	if err != nil {
		return fmt.Errorf("encode config: %w", err)
	}
	if err := atomicWrite(s.path, data, 0600); err != nil {
		return fmt.Errorf("write config: %w", err)
	}
	return nil
}

func atomicWrite(path string, data []byte, mode os.FileMode) error {
	file, err := os.CreateTemp(filepath.Dir(path), ".stateflow-config-*")
	if err != nil {
		return err
	}
	tempPath := file.Name()
	defer os.Remove(tempPath)
	if err := file.Chmod(mode); err != nil {
		file.Close()
		return err
	}
	if _, err := file.Write(data); err != nil {
		file.Close()
		return err
	}
	if err := file.Sync(); err != nil {
		file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	return os.Rename(tempPath, path)
}

func (s *Store) warn(message string, args ...any) {
	if s.log != nil {
		s.log.Warn(message, args...)
	}
}
