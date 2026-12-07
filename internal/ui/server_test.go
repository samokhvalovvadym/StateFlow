package ui

import (
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/samokhvalovvadym/StateFlow/internal/config"
	"github.com/samokhvalovvadym/StateFlow/internal/process"
	"github.com/samokhvalovvadym/StateFlow/internal/switcher"
)

type testBackend struct{}

func (testBackend) Snapshot(time.Time) switcher.Snapshot {
	return switcher.Snapshot{Mode: config.Work, Config: config.Defaults()}
}
func (testBackend) ChangeMode(context.Context, config.Mode) error { return nil }

func TestDashboardBindsToLoopbackAndServesEmbeddedPage(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	store := config.NewStore(filepath.Join(t.TempDir(), "config.yaml"), log)
	requested, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	_, port, err := net.SplitHostPort(requested.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	if err := requested.Close(); err != nil {
		t.Fatal(err)
	}
	restarts := make(chan struct{}, 1)
	server, err := Start(testBackend{}, store, process.NewManager(log), log, Options{
		PreferredPort: port,
		Restart:       func() { restarts <- struct{}{} },
	})
	if err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		if err := server.Close(ctx); err != nil {
			t.Errorf("Close() error = %v", err)
		}
	}()

	parsed, err := url.Parse(server.URL())
	if err != nil {
		t.Fatal(err)
	}
	host, _, err := net.SplitHostPort(parsed.Host)
	if err != nil {
		t.Fatal(err)
	}
	if ip := net.ParseIP(host); ip == nil || !ip.IsLoopback() {
		t.Fatalf("dashboard bound to non-loopback address %q", host)
	}
	if server.RestartPort() != port {
		t.Fatalf("dashboard port = %s, want restored port %s", server.RestartPort(), port)
	}
	response, err := http.Get(server.URL())
	if err != nil {
		t.Fatalf("GET dashboard: %v", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("dashboard status = %d, want 200", response.StatusCode)
	}
	page, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(page), "Current session") || !strings.Contains(string(page), "Save &amp; apply") {
		t.Fatal("embedded page is missing dashboard controls")
	}

	request, err := http.NewRequest(http.MethodPost, server.URL()+"/api/restart", nil)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("X-StateFlow-Request", "1")
	restartResponse, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatalf("POST restart: %v", err)
	}
	restartResponse.Body.Close()
	if restartResponse.StatusCode != http.StatusAccepted {
		t.Fatalf("restart status = %d, want 202", restartResponse.StatusCode)
	}
	select {
	case <-restarts:
	case <-time.After(time.Second):
		t.Fatal("dashboard restart callback was not invoked")
	}
}

func TestValidLocalMutationRejectsRemoteAndMismatchedOrigins(t *testing.T) {
	tests := []struct {
		name   string
		host   string
		origin string
		want   bool
	}{
		{name: "loopback", host: "127.0.0.1:8000", origin: "http://127.0.0.1:8000", want: true},
		{name: "remote host", host: "192.0.2.1:8000", origin: "http://192.0.2.1:8000"},
		{name: "mismatched origin", host: "127.0.0.1:8000", origin: "http://evil.example"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			request, _ := http.NewRequest(http.MethodPost, "/", nil)
			request.Host = tt.host
			request.Header.Set("X-StateFlow-Request", "1")
			request.Header.Set("Origin", tt.origin)
			if got := validLocalMutation(request); got != tt.want {
				t.Errorf("validLocalMutation() = %t, want %t", got, tt.want)
			}
		})
	}
}
