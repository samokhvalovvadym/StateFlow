# StateFlow v0.2.0

StateFlow is a small Windows system-tray utility for switching between **work**,
**coding**, and **gaming** modes. Open the **Open Control Panel** tray menu item for
the compact dark control panel in your default browser. It listens only on
`127.0.0.1` using an available local port; no external C/CGO GUI toolkit is
required.

## Requirements

- Windows 10 or later
- Go 1.23 or later

## Build and run

```powershell
go test ./...
go build -ldflags="-H=windowsgui" -o stateflow.exe ./cmd/stateflow
.\stateflow.exe
```

The first launch writes a default configuration to
`%AppData%\StateFlow\config.yaml`. `config.example.yaml` shows its format.
Daily mode totals are stored in `%AppData%\StateFlow\stats.json`; logs are
appended to `%AppData%\StateFlow\stateflow.log`.

The dashboard shows active mode and its live session timer, today's time split
by mode, and running/stopped status for processes configured in that mode.
Edit the YAML in the dashboard and choose **Save & apply** to validate it,
persist it, and restart StateFlow with the active mode reapplied. The dashboard's
**Restart** button and the tray's **Restart** item perform the same clean
application restart. The app closes the old tray, monitor, and web server before
starting the replacement, restores the active mode and its timer from
`stats.json`, and requests the same loopback port so an open dashboard tab
reconnects. The tray header also shows the active mode and elapsed time.

On startup and before each mode is applied, StateFlow verifies the config. A
missing config is populated with defaults; valid YAML missing a mode or
`check_interval` is completed and the original saved as `config.yaml.bak`.
Malformed or invalid YAML is backed up as `config.yaml.bak` and replaced with a
valid default config. Launch paths that do not exist are retained but surfaced
as warnings in the dashboard and log.

```yaml
check_interval: 5s
modes:
  work:
    launch:
      - path: 'C:\Program Files\Microsoft VS Code\Code.exe'
        args: []
    keep: [Code.exe, WindowsTerminal.exe]
    terminate: [Steam.exe, EpicGamesLauncher.exe]
  coding:
    launch: []
    keep: [Code.exe, WindowsTerminal.exe]
    terminate: [Steam.exe]
  gaming:
    launch: []
    keep: [Steam.exe]
    terminate: []
```

`launch` entries are executable paths with optional arguments. They run when
entering that mode. `keep` documents the applications associated with a mode;
StateFlow does not currently relaunch or otherwise manage these entries.
`terminate` is checked at the configured interval and matches executable names
case-insensitively. Only names explicitly configured for the active mode can be
targeted. Unknown, inaccessible, or Windows-directory processes are left alone,
and critical Windows process names are rejected during config validation.

Termination is forced and may cause unsaved work to be lost. Configure only
applications you intentionally want StateFlow to close. The application does
not elevate itself; run it as your normal user. Avoid configuring system
processes or applications containing unsaved work.

The process monitor and mode switcher run under a cancellable context. Mode
requests are delivered to a single switcher goroutine, which owns the active
mode and configuration state so the UI and monitor do not race over mutable
state. The dashboard is local-only; keep it bound to loopback.
