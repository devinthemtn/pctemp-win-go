# PC Temp: Rust vs Go + Wails

Two builds of the same widget, which look and behave the same:

- **Rust** ([pctemp-win](https://github.com/devinthemtn/pctemp-win), v0.8.0) calls Win32 directly and paints with GDI.
- **Go** (pctemp-win-go, v0.1.0) is built with Wails v3, with an HTML/SVG frontend in WebView2.

**In short:** the Rust version is the better *widget*: it is about 20× smaller on disk, uses about 20× less memory and about 10× less CPU. The Go version is easier to *change*: its UI is HTML/CSS and its logic is plain Go with no `unsafe` window code. For something that sits on screen all day, the Rust version's lightness matters most, so it should stay the one you run. The Go version is the better base if the widget grows a richer UI.

## Measured side by side

Both were running on the same Windows 11 machine at 150% scaling, showing the same four readings (CPU, LOAD, NET, UTC) from the same LibreHardwareMonitor.

| | Rust | Go + Wails | Ratio |
|---|---|---|---|
| Program size | 0.50 MB | 11.5 MB | 23× |
| Processes | 1 | 7 (the app plus 6 WebView2 helpers) | |
| Working set, whole process tree | 19 MB | 434 MB | 23× |
| Private memory, whole process tree | 4 MB | 239 MB | 60× |
| CPU at rest (one LHM poll and redraw every 2 s) | 0.08 s/min (0.13% of a core) | 0.77 s/min (1.3% of a core) | 10× |
| Runtime the program needs | none (Windows itself) | WebView2 runtime (part of Windows 10/11) | |

Notes:
- **Memory:** the WebView2 numbers include helper processes (GPU, renderer, utility), some of which other WebView2 apps can share. Even so, a browser engine dominates the Go version's footprint; the Go code itself is a small part of it.
- **CPU:** both are well under 2% of one core. The Go version's extra cost is mostly Chromium: re-layout, compositing, and IPC between the Go process and the renderer on each update.

## Code

| | Rust | Go + Wails |
|---|---|---|
| Lines of source (including tests) | 2,132 in 3 files | 2,644 across Go, TS and CSS in 18 files |
| Unit tests | 28 | 29 (ported, plus SVG path and LHM locator tests) |
| Third-party dependencies (transitive) | 45 crates | 51 Go packages + Vite/TypeScript for the frontend |
| `unsafe` / raw Win32 | Most of `main.rs`: window class, message loop, GDI painting, regions, menus, WinHTTP, BCrypt | One 40-line file (`frame_windows.go`) and `ShellExecute` for UAC |
| Where layout lives | Pixel maths in `paint_row` / `paint_shapes` | CSS flexbox and SVG `viewBox` |
| Build | `cargo build --release` (mingw-w64 cross-linker) | `wails3 build GOOS=windows` (Go + Node/npm + wails3 CLI) |

The Go code is split into packages that need no GUI (`sensors`, `widget`, `update`, `lhm`), so all the logic is testable on Linux without WSL interop. The Rust tests run the Windows test binary through WSL interop because everything is in one Windows-only crate. The Go project carries more scaffolding (Taskfiles, `build/` for platforms it never targets, a frontend toolchain) for a similar amount of real code.

## Look and feel

| | Rust | Go + Wails |
|---|---|---|
| Shape edges | Jagged (a GDI window region is 1-bit) | Smooth (anti-aliased SVG on a transparent window) |
| Clicks in the gaps between shapes | Pass through to the window behind (the region really removes them) | Caught by the widget (transparent, but still part of the window) |
| Row border and corners | Windows 11's own DWM border and small rounding | Drawn in CSS to match |
| Fonts | GDI ClearType Segoe UI | Chromium-rendered Segoe UI, a little softer |
| DPI changes | Handled by hand (`WM_DPICHANGED`, `scale()`) | WebView2 scales CSS pixels; Go only resizes the window |
| Start-up | Instant | About 0.5–1 s while WebView2 starts; the window stays hidden until the page is ready |

Side by side the two are hard to tell apart in row style. In the shape styles the Go version looks clearly better.

## Fighting the platform

**Rust:** every feature is written by hand: the message loop, double-buffered painting, path-to-region conversion, the popup menu, the HTTPS client, SHA-256. That is more code, but there are no surprises. The window is exactly a `WS_POPUP` with `WS_EX_TOOLWINDOW | WS_EX_LAYERED`, and nothing else touches it.

**Go + Wails:** most features are one-liners: native context menu, file dialog, message boxes, transparency, `net/http`, `crypto/sha256`. The costs show where the framework's idea of a window differs from a 26 px desktop widget:
- Wails keeps `WS_CAPTION` on frameless windows, so Windows enforced a ~37 px minimum height until `frame_windows.go` stripped it. Its own `MinHeight` option didn't help.
- `ApplicationStarted` can fire before the native window exists, so start-up had to move to "page is ready".
- DIP↔physical rounding made the window creep 1 px per resize until sizing moved to physical pixels.
- The framework ships ~40 files of scaffolding for macOS, iOS, Android and Linux that this app will never use.

## Where each is best

**The Rust version is best for:**
- **Running all day:** the footprint is tiny (19 MB, 0.1% CPU), which is what you want from something always on screen.
- **Low-end or battery-powered machines:** no browser engine to start or keep alive.
- **Exact OS behaviour:** real click-through regions, the native DWM frame, no framework quirks to work around.
- **Distribution:** a 0.5 MB single file, fast to download through the built-in updater, with nothing else needed.
- **Long-term stability:** it depends only on Win32 APIs that don't change, not on a young framework (Wails v3).

**The Go + Wails version is best for:**
- **Changing the look:** new shapes, fonts, animations, charts or themes are CSS/SVG edits with instant feedback, not GDI code.
- **A richer UI:** a settings window, history sparklines, tooltips or a pop-out detail view would be natural here and a lot of work in GDI.
- **Contributors:** plain Go and web tech, no `unsafe` Win32, logic testable on any OS.
- **Going cross-platform later:** the sensor source would need replacing (LHM is Windows-only), but the UI and app shell would carry over to Linux and macOS.
- **Smooth shapes:** anti-aliased outlines that the GDI region can't match.

## Recommendation

- **For daily use, keep the Rust version.** For an always-on indicator, 20× the memory and 10× the CPU buys nothing you see in row style.
- **Keep the Go version as the playground** for UI ideas such as new shapes, a settings panel or sparklines. Port the good ones back if they are cheap in GDI, or switch to Go when the UI really outgrows GDI.
- **If you switch to the Go version, do these first:**
  - **Separate settings:** use its own settings folder, so it can run next to the Rust one without both writing `pos.txt`.
  - **Click-through:** add a window region for the shape styles, to get clicks passing through the gaps again.
  - **Publish a release:** put one in `devinthemtn/pctemp-win-go` so *Check for updates…* has something to find.
