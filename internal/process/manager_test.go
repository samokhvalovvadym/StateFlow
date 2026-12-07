package process

import (
	"path/filepath"
	"testing"

	"github.com/samokhvalovvadym/StateFlow/internal/config"
)

func TestIsInWindowsDirectory(t *testing.T) {
	windowsDir := filepath.Join(t.TempDir(), "Windows")
	t.Setenv("SystemRoot", windowsDir)
	t.Setenv("WINDIR", "")

	tests := []struct {
		path string
		want bool
	}{
		{path: filepath.Join(windowsDir, "System32", "svchost.exe"), want: true},
		{path: windowsDir, want: true},
		{path: filepath.Join(filepath.Dir(windowsDir), "Apps", "game.exe"), want: false},
	}
	for _, tt := range tests {
		if got := isInWindowsDirectory(tt.path); got != tt.want {
			t.Errorf("isInWindowsDirectory(%q) = %t, want %t", tt.path, got, tt.want)
		}
	}
}

func TestProtectedProcessName(t *testing.T) {
	for _, name := range []string{"svchost.exe", "explorer.exe", "CSRSS.EXE"} {
		if !config.IsProtectedProcessName(name) {
			t.Errorf("IsProtectedProcessName(%q) = false, want true", name)
		}
	}
	if config.IsProtectedProcessName("game.exe") {
		t.Fatal("IsProtectedProcessName(game.exe) = true, want false")
	}
}
