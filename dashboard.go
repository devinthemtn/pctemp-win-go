package main

import (
	"context"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"pctemp/internal/dash"
)

const (
	// eventDashView carries a dash.View to the dashboard page.
	eventDashView = "dash:view"
	// eventDashAction is sent by the dashboard page: ready, mini-bar, start-lhm,
	// settings, proc-info:<pid> and proc-kill:<pid>.
	eventDashAction = "dash:action"
	// eventProcInfo answers proc-info with a dash.ProcInfo.
	eventProcInfo = "dash:proc-info"
	// eventProcKilled answers proc-kill with a procKilled.
	eventProcKilled = "dash:proc-killed"
	// dashTick is how often the dashboard's graphs move.
	dashTick = time.Second
)

// openWindows says which view is showing, the dashboard or the mini bar
// (exactly one of dash and bar is set), and which pages have loaded. A window
// can only be placed and shown once its page has loaded; until then, wanting
// it shown is remembered and acted on when it is ready.
type openWindows struct {
	mu        sync.Mutex
	dash, bar bool
	dashReady bool
	barReady  bool
	// dashPlaced is set once the dashboard has been put at its saved bounds.
	dashPlaced bool
	dashSaved  dash.Settings
	saveTimer  *time.Timer
}

func loadDashSettings() dash.Settings {
	b, err := os.ReadFile(settingsFile("dash.txt"))
	if err != nil {
		return dash.DefaultSettings
	}
	return dash.ParseSettings(string(b))
}

// newDashWindow makes the dashboard: an ordinary window, resizable and on the
// taskbar, hidden until its page asks for its first view.
func (a *App) newDashWindow() {
	a.dash = a.app.Window.NewWithOptions(application.WebviewWindowOptions{
		Name:             "dashboard",
		Title:            appTitle,
		Width:            1040,
		Height:           700,
		MinWidth:         640,
		MinHeight:        440,
		Hidden:           true,
		BackgroundColour: application.NewRGB(14, 15, 21),
		URL:              "/dashboard.html",
	})
	// Closing the dashboard quits; quit() saves first and lets the window go.
	a.dash.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
		if a.quitting.Load() {
			return
		}
		e.Cancel()
		a.quit()
	})
	a.dash.OnWindowEvent(events.Common.WindowDidMove, func(*application.WindowEvent) { a.saveDashSoon() })
	a.dash.OnWindowEvent(events.Common.WindowDidResize, func(*application.WindowEvent) { a.saveDashSoon() })

	a.app.Event.On(eventDashAction, func(e *application.CustomEvent) {
		switch e.Data {
		case "ready":
			a.dashReady()
		case "mini-bar":
			a.switchTo(true)
		case "start-lhm":
			a.startLHM()
		case "settings":
			a.sendSettings()
		default:
			a.procAction(e.Data)
		}
	})
}

// procKilled says how ending a process went; Error is empty on success.
type procKilled struct {
	PID   int32  `json:"pid"`
	Error string `json:"error"`
}

// procAction handles the process table's requests: proc-info:<pid> for a
// process's detail and proc-kill:<pid> to end it.
func (a *App) procAction(data any) {
	s, _ := data.(string)
	verb, arg, ok := strings.Cut(s, ":")
	if !ok {
		return
	}
	n, err := strconv.ParseInt(arg, 10, 32)
	if err != nil {
		return
	}
	pid := int32(n)
	switch verb {
	case "proc-info":
		go a.app.Event.Emit(eventProcInfo, dash.Info(pid))
	case "proc-kill":
		go func() {
			res := procKilled{PID: pid}
			if err := dash.Kill(pid); err != nil {
				res.Error = err.Error()
			}
			a.app.Event.Emit(eventProcKilled, res)
		}()
	}
}

// dashReady runs each time the dashboard page loads (once, unless it reloads).
func (a *App) dashReady() {
	w := &a.wins
	w.mu.Lock()
	first := !w.dashReady
	w.dashReady = true
	open := w.dash
	w.mu.Unlock()
	if first && open {
		a.showDash()
	}
	a.app.Event.Emit(eventDashView, a.collector.View(a.shared.Get()))
	if first && a.openSettingsAtStart {
		a.app.Event.Emit(eventOpenSettings, "")
	}
}

// placeDash puts the dashboard where it was last time, if that is still on a
// screen; otherwise it stays where Windows put it.
func (a *App) placeDash() {
	s := a.wins.dashSaved
	if s.HasBounds && onScreen(a.app.Screen.GetAll(), s.X+40, s.Y+10) {
		a.dash.SetPhysicalBounds(application.Rect{X: s.X, Y: s.Y, Width: s.W, Height: s.H})
	}
}

func (a *App) showDash() {
	a.wins.mu.Lock()
	place := !a.wins.dashPlaced
	a.wins.dashPlaced = true
	a.wins.mu.Unlock()
	if place {
		a.placeDash()
	}
	a.collector.SetProcesses(true)
	a.dash.Show()
	if a.dash.IsMinimised() {
		a.dash.Restore()
	}
	a.dash.Focus()
}

// switchTo shows one view and hides the other: the dashboard collapses into
// the mini bar (toBar), and the mini bar expands back into the dashboard.
func (a *App) switchTo(toBar bool) {
	w := &a.wins
	w.mu.Lock()
	same := w.bar == toBar
	w.mu.Unlock()
	if same {
		return
	}
	// Keep the dashboard's bounds while it is still showing.
	a.saveDashBounds()
	w.mu.Lock()
	w.bar, w.dash = toBar, !toBar
	dashReady, barReady := w.dashReady, w.barReady
	w.mu.Unlock()
	// Show the new view before hiding the old, so nothing flickers in between.
	if toBar {
		if barReady {
			a.showBar()
		}
		a.collector.SetProcesses(false)
		a.dash.Hide()
	} else {
		if dashReady {
			a.showDash()
		}
		a.win.Hide()
	}
	a.saveDash()
}

// barReady runs when the mini bar's page first asks for a view.
func (a *App) barReady() {
	clearBackground(a.win)
	a.applyOverride()
	w := &a.wins
	w.mu.Lock()
	w.barReady = true
	open := w.bar
	w.mu.Unlock()
	if open {
		a.showBar()
	}
}

// applyOverride makes the mini bar an override-redirect window on Linux/X11
// while it is always on top, so it can sit over GNOME's top bar, and a normal
// window otherwise. Elsewhere it does nothing. The window is hidden for the
// change and shown again where it was.
func (a *App) applyOverride() {
	a.mu.Lock()
	on := a.topmost
	a.mu.Unlock()
	shown := a.win.IsVisible()
	b := a.win.PhysicalBounds()
	if shown {
		a.win.Hide()
	}
	setOverride(a.win, on)
	if shown {
		a.win.Show()
		a.win.SetPhysicalBounds(b)
	}
}

// showBar places the mini bar the first time it is shown, then shows it.
func (a *App) showBar() {
	a.mu.Lock()
	placed := a.placed
	a.mu.Unlock()
	if !placed {
		a.place()
	}
	a.win.Show()
	a.refresh()
}

func (a *App) barVisible() bool {
	a.wins.mu.Lock()
	defer a.wins.mu.Unlock()
	return a.wins.bar && a.wins.barReady
}

// saveDashBounds remembers the dashboard's bounds while it is showing. A
// minimised or maximised window's bounds aren't kept, so it comes back at its
// normal size.
func (a *App) saveDashBounds() {
	w := &a.wins
	w.mu.Lock()
	showing := w.dash && w.dashPlaced
	w.mu.Unlock()
	if !showing || a.dash.IsMinimised() || a.dash.IsMaximised() {
		return
	}
	b := a.dash.PhysicalBounds()
	if b.Width <= 0 || b.Height <= 0 {
		return
	}
	w.mu.Lock()
	w.dashSaved.X, w.dashSaved.Y, w.dashSaved.W, w.dashSaved.H = b.X, b.Y, b.Width, b.Height
	w.dashSaved.HasBounds = true
	w.mu.Unlock()
}

// saveDash writes which view is showing and the dashboard's bounds.
func (a *App) saveDash() {
	a.saveDashBounds()
	w := &a.wins
	w.mu.Lock()
	w.dashSaved.Dash, w.dashSaved.Bar = w.dash, w.bar
	text := w.dashSaved.String()
	w.mu.Unlock()
	writeSetting("dash.txt", text)
}

// saveDashSoon saves once a move or resize has settled.
func (a *App) saveDashSoon() {
	w := &a.wins
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.saveTimer != nil {
		w.saveTimer.Stop()
	}
	w.saveTimer = time.AfterFunc(500*time.Millisecond, a.saveDash)
}

// runDashboard samples the CPU and network every tick, so the graphs have a
// history when the dashboard opens, and sends a view while it is open.
func (a *App) runDashboard(ctx context.Context) {
	t := time.NewTicker(dashTick)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		a.collector.Sample()
		a.wins.mu.Lock()
		visible := a.wins.dash && a.wins.dashReady
		a.wins.mu.Unlock()
		if visible && !a.dash.IsMinimised() {
			a.app.Event.Emit(eventDashView, a.collector.View(a.shared.Get()))
		}
	}
}

// quit saves everything and ends the app, without the close hooks stopping it.
func (a *App) quit() {
	a.quitting.Store(true)
	a.save()
	a.saveDash()
	a.app.Quit()
}
