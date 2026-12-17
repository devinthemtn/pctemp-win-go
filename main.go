// PC Temp: a dashboard of CPU, network and process graphs (in the spirit of
// btop), and a tiny borderless "mini bar" that shows CPU and GPU temperatures
// and optionally load, memory, disk, battery and network readings and the
// local and UTC time. Temperatures come from LibreHardwareMonitor's web
// server; CPU, network and processes from the OS.
package main

import (
	"context"
	"embed"
	"log"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"pctemp/internal/dash"
	"pctemp/internal/sensors"
	"pctemp/internal/update"
	"pctemp/internal/widget"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "0.1.1"

//go:embed all:frontend/dist
var assets embed.FS

//go:embed build/appicon.png
var icon []byte

// refresh is how often LHM is asked for new readings.
const refresh = 2 * time.Second

func init() {
	application.RegisterEvent[View](eventView)
	application.RegisterEvent[string](eventReady)
	application.RegisterEvent[string](eventDrag)
	application.RegisterEvent[string](eventOpenDash)
	registerSettingsEvents()
	application.RegisterEvent[dash.View](eventDashView)
	application.RegisterEvent[string](eventDashAction)
}

func main() {
	logToFile()
	// Optional arguments, in any order: the LHM web server port (default
	// 8085), --mini to open on the mini bar instead of the dashboard, and
	// --settings to open the dashboard with its settings panel open.
	port, mini, settings := 8085, false, false
	for _, arg := range os.Args[1:] {
		switch strings.ToLower(strings.TrimLeft(arg, "-/")) {
		case "mini", "m":
			mini = true
		case "settings":
			settings = true
		default:
			if p, err := strconv.Atoi(arg); err == nil {
				port = p
			}
		}
	}
	update.CleanUpOld()

	a := newApp(mini && !settings)
	a.openSettingsAtStart = settings
	a.app = application.New(application.Options{
		Name:        "PC Temp",
		Description: "CPU, network and process monitor with a temperature mini bar",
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

	// Closing the mini bar (Alt+F4) quits, like its Exit.
	a.win.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
		if a.quitting.Load() {
			return
		}
		e.Cancel()
		a.quit()
	})
	a.newDashWindow()
	a.buildMenu()

	ctx, cancel := context.WithCancel(context.Background())
	a.app.OnShutdown(func() {
		a.quitting.Store(true)
		cancel()
	})
	go sensors.Run(ctx, a.shared, port, refresh, a.refresh)
	go a.runDashboard(ctx)
	// The mini bar's page asks for the view once it is listening. The first
	// time, the native window surely exists (ApplicationStarted can come
	// before it), so that is when it can be placed and shown, if it is open.
	var start sync.Once
	a.app.Event.On(eventReady, func(*application.CustomEvent) {
		start.Do(a.barReady)
		a.refresh()
	})
	a.app.Event.On(eventDrag, func(*application.CustomEvent) { startBarDrag(a.win, a.save) })
	a.app.Event.On(eventSettingsSet, func(e *application.CustomEvent) { a.setSettings(e.Data) })
	a.app.Event.On(eventOpenDash, func(*application.CustomEvent) { a.switchTo(false) })
	a.win.OnWindowEvent(events.Common.WindowDidMove, func(*application.WindowEvent) { a.save() })
	a.win.OnWindowEvent(events.Common.WindowDPIChanged, func(*application.WindowEvent) { a.refresh() })

	if err := a.app.Run(); err != nil {
		log.Fatal(err)
	}
}
