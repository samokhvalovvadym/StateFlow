package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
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
	cfg, err := Load(path)
	if err == nil {
		return cfg, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return Config{}, err
	}
	cfg = Defaults()
	if err := cfg.Validate(); err != nil {
		return Config{}, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return Config{}, fmt.Errorf("create config directory: %w", err)
	}
	data, err := yaml.Marshal(cfg)
	if err != nil {
		return Config{}, fmt.Errorf("encode default config: %w", err)
	}
	if err := os.WriteFile(path, data, 0600); err != nil {
		return Config{}, fmt.Errorf("write default config: %w", err)
	}
	return cfg, nil
}
