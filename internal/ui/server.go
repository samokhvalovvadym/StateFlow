package ui

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/samokhvalovvadym/StateFlow/internal/config"
	"github.com/samokhvalovvadym/StateFlow/internal/process"
	"github.com/samokhvalovvadym/StateFlow/internal/switcher"
)

//go:embed web/*
var assets embed.FS

type backend interface {
	Snapshot(time.Time) switcher.Snapshot
	ChangeMode(context.Context, config.Mode) error
}

type Options struct {
	Restart       func()
	PreferredPort string
}

type Server struct {
	server *http.Server
	url    string
	port   string
	log    *slog.Logger
}

type dashboard struct {
	engine     backend
	store      *config.Store
	processes  *process.Manager
	log        *slog.Logger
	restartApp func()
	instanceID string
}

type stateResponse struct {
	Mode                 config.Mode      `json:"mode"`
	InstanceID           string           `json:"instanceId"`
	ElapsedMilliseconds  int64            `json:"elapsedMilliseconds"`
	SnapshotAtUnixMillis int64            `json:"snapshotAtUnixMillis"`
	TodaySeconds         map[string]int64 `json:"todaySeconds"`
	Processes            []process.Status `json:"processes"`
	Warnings             []string         `json:"warnings"`
}

func Start(engine backend, store *config.Store, processes *process.Manager, log *slog.Logger, options Options) (*Server, error) {
	if options.Restart == nil {
		return nil, errors.New("dashboard restart callback is required")
	}
	listener, err := listen(options.PreferredPort, log)
	if err != nil {
		return nil, fmt.Errorf("listen for dashboard: %w", err)
	}
	d := &dashboard{
		engine:     engine,
		store:      store,
		processes:  processes,
		log:        log,
		restartApp: options.Restart,
		instanceID: fmt.Sprintf("%d-%d", os.Getpid(), time.Now().UnixNano()),
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/", d.index)
	mux.HandleFunc("/api/state", d.state)
	mux.HandleFunc("/api/mode", d.mode)
	mux.HandleFunc("/api/config", d.config)
	mux.HandleFunc("/api/restart", d.restart)
	server := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	port := strconv.Itoa(listener.Addr().(*net.TCPAddr).Port)
	s := &Server{server: server, url: "http://" + listener.Addr().String(), port: port, log: log}
	go func() {
		if err := server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Error("dashboard stopped", "error", err)
		}
	}()
	return s, nil
}

func (s *Server) URL() string { return s.url }

func (s *Server) RestartPort() string { return s.port }

func listen(preferredPort string, log *slog.Logger) (net.Listener, error) {
	if preferredPort != "" {
		port, err := strconv.Atoi(preferredPort)
		if err == nil && port > 0 && port <= 65535 {
			listener, listenErr := net.Listen("tcp", net.JoinHostPort("127.0.0.1", preferredPort))
			if listenErr == nil {
				return listener, nil
			}
			log.Warn("preferred dashboard port unavailable; selecting another", "port", preferredPort, "error", listenErr)
		} else {
			log.Warn("ignoring invalid preferred dashboard port", "port", preferredPort)
		}
	}
	return net.Listen("tcp", "127.0.0.1:0")
}

func (s *Server) Open() error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("rundll32.exe", "url.dll,FileProtocolHandler", s.url)
	case "darwin":
		cmd = exec.Command("open", s.url)
	default:
		cmd = exec.Command("xdg-open", s.url)
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("open dashboard in browser: %w", err)
	}
	go func() { _ = cmd.Wait() }()
	return nil
}

func (s *Server) Close(ctx context.Context) error {
	if err := s.server.Shutdown(ctx); err != nil {
		closeErr := s.server.Close()
		if closeErr != nil {
			return errors.Join(fmt.Errorf("stop dashboard: %w", err), fmt.Errorf("force close dashboard: %w", closeErr))
		}
		s.log.Warn("dashboard required forced shutdown", "error", err)
		return nil
	}
	return nil
}

func (d *dashboard) index(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	http.ServeFileFS(w, r, assets, "web/index.html")
}

func (d *dashboard) state(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	now := time.Now()
	snapshot := d.engine.Snapshot(now)
	statuses, err := d.processes.Statuses(r.Context(), snapshot.Config.Modes[snapshot.Mode])
	if err != nil {
		d.log.Error("read dashboard process status", "error", err)
		http.Error(w, "could not read process status", http.StatusInternalServerError)
		return
	}
	today := make(map[string]int64, len(snapshot.Today))
	for mode, duration := range snapshot.Today {
		today[string(mode)] = int64(duration.Seconds())
	}
	writeJSON(w, stateResponse{
		Mode:                 snapshot.Mode,
		InstanceID:           d.instanceID,
		ElapsedMilliseconds:  snapshot.Elapsed.Milliseconds(),
		SnapshotAtUnixMillis: now.UnixMilli(),
		TodaySeconds:         today,
		Processes:            statuses,
		Warnings:             snapshot.Warnings,
	})
}

func (d *dashboard) mode(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost || !validLocalMutation(r) {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	var request struct {
		Mode config.Mode `json:"mode"`
	}
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&request); err != nil {
		http.Error(w, "invalid mode request", http.StatusBadRequest)
		return
	}
	if !containsMode(request.Mode) {
		http.Error(w, "unknown mode", http.StatusBadRequest)
		return
	}
	if err := d.engine.ChangeMode(r.Context(), request.Mode); err != nil {
		d.log.Error("dashboard mode change failed", "mode", request.Mode, "error", err)
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (d *dashboard) config(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		data, err := d.store.YAML()
		if err != nil {
			d.log.Error("load dashboard config", "error", err)
			http.Error(w, "could not load config", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/yaml; charset=utf-8")
		_, _ = w.Write(data)
	case http.MethodPut:
		if !validLocalMutation(r) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
		data, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, "config is too large or could not be read", http.StatusBadRequest)
			return
		}
		cfg, err := d.store.SaveYAML(data)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		for _, warning := range cfg.Warnings() {
			d.log.Warn("configuration warning", "detail", warning)
		}
		d.queueRestart(w)
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (d *dashboard) restart(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost || !validLocalMutation(r) {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	d.queueRestart(w)
}

func (d *dashboard) queueRestart(w http.ResponseWriter) {
	w.WriteHeader(http.StatusAccepted)
	if flusher, ok := w.(http.Flusher); ok {
		flusher.Flush()
	}
	d.restartApp()
}

func validLocalMutation(r *http.Request) bool {
	if r.Header.Get("X-StateFlow-Request") != "1" {
		return false
	}
	host, _, err := net.SplitHostPort(r.Host)
	if err != nil {
		host = r.Host
	}
	if ip := net.ParseIP(strings.Trim(host, "[]")); ip == nil || !ip.IsLoopback() {
		return false
	}
	if origin := r.Header.Get("Origin"); origin != "" {
		parsed, err := url.Parse(origin)
		if err != nil || parsed.Scheme != "http" || parsed.Host != r.Host {
			return false
		}
	}
	return true
}

func containsMode(mode config.Mode) bool {
	for _, supported := range config.Modes {
		if mode == supported {
			return true
		}
	}
	return false
}

func writeJSON(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if err := json.NewEncoder(w).Encode(value); err != nil {
		http.Error(w, "could not encode response", http.StatusInternalServerError)
	}
}
