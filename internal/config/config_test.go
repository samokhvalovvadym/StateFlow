package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDefaultsValidate(t *testing.T) {
	cfg := Defaults()
	if err := cfg.Validate(); err != nil {
		t.Fatalf("Defaults().Validate() error = %v", err)
	}
	if cfg.CheckInterval != "5s" {
		t.Fatalf("default interval = %q, want 5s", cfg.CheckInterval)
	}
}

func TestValidateRejectsUnsafeOrIncompleteConfig(t *testing.T) {
	tests := []struct {
		name string
		edit func(*Config)
		want string
	}{
		{
			name: "missing preset",
			edit: func(cfg *Config) { delete(cfg.Modes, Gaming) },
			want: `missing required mode "gaming"`,
		},
		{
			name: "path in terminate list",
			edit: func(cfg *Config) {
				settings := cfg.Modes[Work]
				settings.Terminate = []string{`C:\Games\game.exe`}
				cfg.Modes[Work] = settings
			},
			want: "must be an executable name",
		},
		{
			name: "protected process",
			edit: func(cfg *Config) {
				settings := cfg.Modes[Work]
				settings.Terminate = []string{"svchost.exe"}
				cfg.Modes[Work] = settings
			},
			want: "protected Windows process",
		},
		{
			name: "invalid interval",
			edit: func(cfg *Config) { cfg.CheckInterval = "0s" },
			want: "must be greater than 0",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := Defaults()
			tt.edit(&cfg)
			err := cfg.Validate()
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("Validate() error = %v, want containing %q", err, tt.want)
			}
		})
	}
}

func TestLoadOrCreateCreatesValidatedDefault(t *testing.T) {
	path := filepath.Join(t.TempDir(), "StateFlow", "config.yaml")
	cfg, err := LoadOrCreate(path)
	if err != nil {
		t.Fatalf("LoadOrCreate() error = %v", err)
	}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("created config invalid: %v", err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("default config was not written: %v", err)
	}
}

func TestLoadRejectsUnknownFields(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	content := `check_interval: 5s
unexpected: true
modes:
  work: {}
  coding: {}
  gaming: {}
`
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); err == nil {
		t.Fatal("Load() accepted an unknown field")
	}
}
