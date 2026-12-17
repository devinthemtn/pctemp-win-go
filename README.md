# PC Temp (Go + Wails)

<img src="assets/pctemp.png" width="96" alt="PC Temp icon">

A Windows system monitor with two views, one showing at a time:

- **Dashboard** (opens by default): an ordinary window with live graphs in the spirit of [btop](https://github.com/aristocratos/btop): CPU load (total and per core), network download and upload, and the busiest processes.
- **Mini bar**: a tiny borderless widget that shows CPU and GPU temperatures, and optionally load, memory, disk, battery and network readings and the local and UTC time.

The mini bar is a Go port of [pctemp-win](https://github.com/devinthemtn/pctemp-win) (Rust, Win32/GDI), built with [Wails v3](https://v3.wails.io). It looks and behaves the same, and reads and writes the same settings file, so you can switch between the two.

Temperatures come from [LibreHardwareMonitor](https://github.com/LibreHardwareMonitor/LibreHardwareMonitor) (LHM) through its built-in web server (`http://localhost:8085/data.json`), so the app doesn't need admin rights or drivers. The dashboard's CPU, network and process figures come straight from Windows (through [gopsutil](https://github.com/shirou/gopsutil)), so they work without LHM.

## How it's put together

| Part | What it does | Rust original |
|---|---|---|
| `internal/sensors` | Fetches and parses LHM's `data.json`, picks the CPU/GPU/disk/… sensors | `sensors.rs` |
| `internal/dash` | Dashboard figures: CPU per core, network rates, top processes, 2-minute histories, `dash.txt` | – |
| `internal/widget` | Metrics, colours, cell list, settings file, shape outlines, window sizes | `main.rs` (logic) |
| `internal/update` | *Check for updates…*: GitHub release lookup, SHA-256 check, swap-in | `update.rs` |
| `internal/lhm` | Finds `LibreHardwareMonitor.exe` and starts it elevated | `main.rs` (LHM) |
| `app.go`, `main.go` | Wails windows, context menu, dialogs, refresh loop | `main.rs` (Win32) |
| `dashboard.go` | The dashboard window, switching between it and the mini bar, the 1 s sampling loop | – |
| `frame_windows.go` | Makes Wails' frameless window a plain popup so it can be 26 px high | – |
| `frontend/` | `index.html` draws the mini bar's row or shapes (HTML + SVG); `dashboard.html` draws the dashboard (HTML + canvas) | `paint_*` (GDI) |

Go decides everything (what to show, colours, window size); the page only lays it out. The window is transparent, so the shapes are drawn with anti-aliased SVG instead of a GDI window region.

## Build

From WSL or Linux, cross-compiled for Windows. Needs Go (1.26, fetched automatically by the `go` command), Node.js/npm and the Wails v3 CLI (`go install github.com/wailsapp/wails/v3/cmd/wails3@latest`).

```sh
wails3 build GOOS=windows
```

The program is `bin/pctemp.exe`, a single file. It needs the WebView2 runtime, which Windows 10 and 11 already have.

Tests (pure Go, run anywhere): `go test ./internal/...`

## Install

`./install.sh` builds it, copies it to `%LOCALAPPDATA%\Programs\PcTempGo`, adds *PC Temp (Go)* shortcuts to the Start Menu and Desktop, and starts it; `./install.sh --startup` also adds a Startup shortcut. If LHM uses a port other than 8085, add it after the path in the shortcut: `...\pctemp.exe 9000`.

PC Temp opens on the dashboard. To open on the mini bar instead, add `--mini` the same way: `...\pctemp.exe --mini` (or `...\pctemp.exe 9000 --mini`).

To uninstall, delete the `PcTempGo` folder, its *PC Temp (Go)* shortcuts (Start Menu, Desktop, Startup), `%APPDATA%\PcTemp` (the saved settings, shared with the Rust version) and `%APPDATA%\pctemp.exe` (WebView2's cache).

## Set up LibreHardwareMonitor

1. Download [LibreHardwareMonitor](https://github.com/LibreHardwareMonitor/LibreHardwareMonitor/releases) and run it once as administrator.
2. Turn on **Options → Remote Web Server → Run** (default port 8085, leave authentication off).
3. Turn on **Options → Run On Windows Startup** and, if you like, **Start Minimized** and **Minimize To Tray**.

## Using it

### Dashboard

- Opens by default, at its last size and position.
- **CPU**: total load over the last 2 minutes (green, then amber from 75%, red from 95%), every core's load, and LHM's CPU/GPU temperature, GPU load, memory, disk temperature and battery when LHM is running (otherwise a *Start LHM* button).
- **Net**: download (blue) and upload (orange) of the busiest network adapter, on one scale, with current, peak and session totals.
- **Proc**: the 60 busiest processes; click a column heading to sort. CPU% is a share of the whole machine, like btop.
- Point at a graph to see the value at that moment.
- **Mini bar** in the top-right collapses the dashboard into the mini bar.

### Mini bar


Everything works as in the Rust version:

- A single row 26 px high, 78 px wide per reading plus 8 px (CPU and GPU: 164 px), scaled with your display. When it grows it slides left rather than run off the screen.
- **Drag** anywhere to move it; the position is saved in `%APPDATA%\PcTemp\pos.txt`.
- **Right-click** for *Open dashboard* (expands back into the dashboard), *Start LibreHardwareMonitor*, *Locate LibreHardwareMonitor…*, *Always on top*, *Show*, *Shape*, *Check for updates…* and *Exit*.
- **Show** picks the readings (CPU/GPU temperature, CPU/GPU load, memory, disk free, disk temperature, battery, network download, local time, UTC), with the same labels, thresholds and colours. A reading your PC doesn't have is skipped; the last ticked one can't be unticked.
- **Shape**: *Single row*, *Cat*, *Oval*, *Flame*, *Heart*, *Skunk*, *Rounded rectangle*.
- Temperature colours fade green → amber → red: CPU 60/70/85 °C, GPU 55/65/80 °C.
- `LHM: no data` when LHM's web server can't be reached, `--` for a sensor it can't find. The clocks keep going without LHM.

### Switching views

Only one view shows at a time: the dashboard collapses into the mini bar, and the mini bar's *Open dashboard* expands it back. Closing either one quits PC Temp. It opens on the dashboard (or the mini bar with `--mini`), and the dashboard comes back where you left it. Its bounds are saved in `%APPDATA%\PcTemp\dash.txt` (`pos.txt` keeps the Rust version's format).

### Differences from the Rust version

- **Check for updates…** looks at this repository's releases (`devinthemtn/pctemp-win-go`, asset `pctemp.exe` with GitHub's SHA-256 digest), not the Rust one's.
- The program is about 11 MB instead of about 0.5 MB (Go runtime and WebView2 glue).
- In the shape styles the gaps between and around the outlines are transparent but still part of the window, so clicks there go to the widget rather than to what is behind it.
