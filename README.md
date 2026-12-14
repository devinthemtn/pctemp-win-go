# PC Temp (Go + Wails)

<img src="assets/pctemp.png" width="96" alt="PC Temp icon">

A tiny borderless Windows widget that shows CPU and GPU temperatures, and optionally load, memory, disk, battery and network readings and the local and UTC time.

This is a Go port of [pctemp-win](https://github.com/devinthemtn/pctemp-win) (Rust, Win32/GDI), built with [Wails v3](https://v3.wails.io). It looks and behaves the same, and reads and writes the same settings file, so you can switch between the two.

Readings come from [LibreHardwareMonitor](https://github.com/LibreHardwareMonitor/LibreHardwareMonitor) (LHM) through its built-in web server (`http://localhost:8085/data.json`), so the widget doesn't need admin rights or drivers.

## How it's put together

| Part | What it does | Rust original |
|---|---|---|
| `internal/sensors` | Fetches and parses LHM's `data.json`, picks the CPU/GPU/disk/… sensors | `sensors.rs` |
| `internal/widget` | Metrics, colours, cell list, settings file, shape outlines, window sizes | `main.rs` (logic) |
| `internal/update` | *Check for updates…*: GitHub release lookup, SHA-256 check, swap-in | `update.rs` |
| `internal/lhm` | Finds `LibreHardwareMonitor.exe` and starts it elevated | `main.rs` (LHM) |
| `app.go`, `main.go` | Wails window, context menu, dialogs, refresh loop | `main.rs` (Win32) |
| `frame_windows.go` | Makes Wails' frameless window a plain popup so it can be 26 px high | – |
| `frontend/` | Draws the row or the shapes (HTML + SVG) from the view Go sends | `paint_*` (GDI) |

Go decides everything (what to show, colours, window size); the page only lays it out. The window is transparent, so the shapes are drawn with anti-aliased SVG instead of a GDI window region.

## Build

From WSL or Linux, cross-compiled for Windows. Needs Go (1.26, fetched automatically by the `go` command), Node.js/npm and the Wails v3 CLI (`go install github.com/wailsapp/wails/v3/cmd/wails3@latest`).

```sh
wails3 build GOOS=windows
```

The program is `bin/pctemp.exe`, a single file. It needs the WebView2 runtime, which Windows 10 and 11 already have.

Tests (pure Go, run anywhere): `go test ./internal/...`

## Install

`./install.sh` builds it, copies it to `%LOCALAPPDATA%\Programs\PcTempGo` and starts it; `./install.sh --startup` also adds a Startup shortcut. If LHM uses a port other than 8085, add it after the path in the shortcut: `...\pctemp.exe 9000`.

To uninstall, delete the `PcTempGo` folder, its startup shortcut, `%APPDATA%\PcTemp` (the saved settings, shared with the Rust version) and `%APPDATA%\pctemp.exe` (WebView2's cache).

## Set up LibreHardwareMonitor

1. Download [LibreHardwareMonitor](https://github.com/LibreHardwareMonitor/LibreHardwareMonitor/releases) and run it once as administrator.
2. Turn on **Options → Remote Web Server → Run** (default port 8085, leave authentication off).
3. Turn on **Options → Run On Windows Startup** and, if you like, **Start Minimized** and **Minimize To Tray**.

## Using it

Everything works as in the Rust version:

- A single row 26 px high, 78 px wide per reading plus 8 px (CPU and GPU: 164 px), scaled with your display. When it grows it slides left rather than run off the screen.
- **Drag** anywhere to move it; the position is saved in `%APPDATA%\PcTemp\pos.txt`.
- **Right-click** for *Start LibreHardwareMonitor*, *Locate LibreHardwareMonitor…*, *Always on top*, *Show*, *Shape*, *Check for updates…* and *Exit*.
- **Show** picks the readings (CPU/GPU temperature, CPU/GPU load, memory, disk free, disk temperature, battery, network download, local time, UTC), with the same labels, thresholds and colours. A reading your PC doesn't have is skipped; the last ticked one can't be unticked.
- **Shape**: *Single row*, *Cat*, *Oval*, *Flame*, *Heart*, *Skunk*, *Rounded rectangle*.
- Temperature colours fade green → amber → red: CPU 60/70/85 °C, GPU 55/65/80 °C.
- `LHM: no data` when LHM's web server can't be reached, `--` for a sensor it can't find. The clocks keep going without LHM.

### Differences from the Rust version

- **Check for updates…** looks at this repository's releases (`devinthemtn/pctemp-win-go`, asset `pctemp.exe` with GitHub's SHA-256 digest), not the Rust one's.
- The program is about 11 MB instead of about 0.5 MB (Go runtime and WebView2 glue).
- In the shape styles the gaps between and around the outlines are transparent but still part of the window, so clicks there go to the widget rather than to what is behind it.
