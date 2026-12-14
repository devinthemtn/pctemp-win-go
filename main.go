// PC Temp: a tiny borderless widget that shows CPU and GPU temperatures, and
// optionally load, memory, disk, battery and network readings and the local
// and UTC time, read from LibreHardwareMonitor's web server.
package main

import (
	"context"
	"embed"
	"log"
	"os"
	"strconv"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"pctemp/internal/sensors"
	"pctemp/internal/update"
	"pctemp/internal/widget"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "0.1.0"

//go:embed all:frontend/dist
var assets embed.FS

//go:embed build/appicon.png
var icon []byte

// refresh is how often LHM is asked for new readings.
const refresh = 2 * time.Second

func init() {
	application.RegisterEvent[View](eventView)
	application.RegisterEvent[string](eventReady)
}

func main() {
	// Optional first argument: LHM web server port (default 8085).
	port := 8085
	if len(os.Args) > 1 {
		if p, err := strconv.Atoi(os.Args[1]); err == nil {
			port = p
		}
	}
	update.CleanUpOld()

	a := newApp()
	a.app = application.New(application.Options{
		Name:        "PC Temp",
		Description: "CPU and GPU temperature widget",
		Icon:        icon,
		Assets: application.AssetOptions{
			Handler: application.AssetFileServerFS(assets),
		},
	})

	w, h := widget.WindowSize(a.style, 2)
	a.win = a.app.Window.NewWithOptions(application.WebviewWindowOptions{
		Name:                       "pctemp",
		Title:                      "PC Temp",
		Width:                      w,
		Height:                     h,
		Frameless:                  true,
		DisableResize:              true,
		AlwaysOnTop:                a.topmost,
		Hidden:                     true,
		BackgroundType:             application.BackgroundTypeTransparent,
		BackgroundColour:           application.NewRGBA(0, 0, 0, 0),
		DefaultContextMenuDisabled: true,
		MinimiseButtonState:        application.ButtonHidden,
		MaximiseButtonState:        application.ButtonHidden,
		Windows: application.WindowsWindow{
			// Like WS_EX_TOOLWINDOW in the Rust version: not on the taskbar or in Alt-Tab.
			HiddenOnTaskbar: true,
			// No DWM shadow or rounding round the transparent window; the page
			// draws its own edge, so the shapes show with nothing round them.
			DisableFramelessWindowDecorations: true,
			WindowDidMoveDebounceMS:           300,
		},
		URL: "/",
	})

	a.buildMenu()

	ctx, cancel := context.WithCancel(context.Background())
	a.app.OnShutdown(cancel)
	// The page asks for the view once it is listening. The first time, the
	// native window surely exists (ApplicationStarted can come before it), so
	// that is when the hidden window is placed, shown and fed readings.
	var start sync.Once
	a.app.Event.On(eventReady, func(*application.CustomEvent) {
		start.Do(func() {
			a.place()
			a.win.Show()
			go sensors.Poll(ctx, a.shared, port, refresh, a.refresh)
		})
		a.refresh()
	})
	a.win.OnWindowEvent(events.Common.WindowDidMove, func(*application.WindowEvent) { a.save() })
	a.win.OnWindowEvent(events.Common.WindowDPIChanged, func(*application.WindowEvent) { a.refresh() })

	if err := a.app.Run(); err != nil {
		log.Fatal(err)
	}
}
