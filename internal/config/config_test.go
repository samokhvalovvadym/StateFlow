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

func TestStoreRepairsMissingRequiredSections(t *testing.T) {
	path := filepath.Join(t.TempDir(), "StateFlow", "config.yaml")
	content := `modes:
  coding:
    keep: [" code.exe "]
`
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := NewStore(path, nil).LoadOrRepair()
	if err != nil {
		t.Fatalf("LoadOrRepair() error = %v", err)
	}
	if cfg.CheckInterval != Defaults().CheckInterval {
		t.Errorf("repaired interval = %q, want %q", cfg.CheckInterval, Defaults().CheckInterval)
	}
	for _, mode := range Modes {
		if _, ok := cfg.Modes[mode]; !ok {
			t.Errorf("repaired config missing %q mode", mode)
		}
	}
	if got := cfg.Modes[Coding].Keep[0]; got != "code.exe" {
		t.Errorf("trimmed process name = %q, want code.exe", got)
	}
	if backup, err := os.ReadFile(path + ".bak"); err != nil || string(backup) != content {
		t.Errorf("incomplete config backup = %q, err=%v", backup, err)
	}
}

func TestStoreBacksUpCorruptConfigAndRestoresDefaults(t *testing.T) {
	path := filepath.Join(t.TempDir(), "StateFlow", "config.yaml")
	corrupt := []byte("check_interval: [this is broken\nmodes: ")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, corrupt, 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := NewStore(path, nil).LoadOrRepair()
	if err != nil {
		t.Fatalf("LoadOrRepair() error = %v", err)
	}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("recovered config invalid: %v", err)
	}
	backup, err := os.ReadFile(path + ".bak")
	if err != nil {
		t.Fatalf("backup not created: %v", err)
	}
	if string(backup) != string(corrupt) {
		t.Errorf("backup contents = %q, want original %q", backup, corrupt)
	}
}

func TestStoreSavesAndReloadsYAML(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	store := NewStore(path, nil)
	if _, err := store.LoadOrRepair(); err != nil {
		t.Fatal(err)
	}
	cfg := Defaults()
	settings := cfg.Modes[Work]
	settings.Keep = []string{"editor.exe"}
	cfg.Modes[Work] = settings
	if err := store.Save(cfg); err != nil {
		t.Fatalf("Save() error = %v", err)
	}
	loaded, err := store.LoadOrRepair()
	if err != nil {
		t.Fatalf("LoadOrRepair() error = %v", err)
	}
	if got := loaded.Modes[Work].Keep; len(got) != 1 || got[0] != "editor.exe" {
		t.Fatalf("saved keep list = %v", got)
	}
}

func TestStoreRejectsInvalidDashboardSaveWithoutOverwriting(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	store := NewStore(path, nil)
	if _, err := store.LoadOrRepair(); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.SaveYAML([]byte("check_interval: 0s\n")); err == nil {
		t.Fatal("SaveYAML accepted an invalid config")
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(before) {
		t.Fatal("invalid save changed the existing config")
	}
}
