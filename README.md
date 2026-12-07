# StateFlow

StateFlow is a small Windows system-tray utility for switching between **work**,
**coding**, and **gaming** modes. Its first MVP uses a tray menu as the compact
control surface; choose a mode or quit from the icon's menu. It does not create
a separate window.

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
Logs are appended to `%AppData%\StateFlow\stateflow.log`. Restart StateFlow
after editing the config.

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
requests are delivered through a buffered channel, and the switcher owns its
active mode so UI and monitor code do not share mutable mode state.
