package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"

	"github.com/wailsapp/wails/v3/pkg/application"

	"pctemp/internal/dash"
	"pctemp/internal/lhm"
	"pctemp/internal/sensors"
	"pctemp/internal/update"
	"pctemp/internal/widget"
)

const (
	// eventView carries a View to the page.
	eventView = "pctemp:view"
	// eventReady is sent by the page once it listens for views.
	eventReady = "pctemp:ready"
	// eventDrag is sent by the page when the left button goes down on it.
	eventDrag = "pctemp:drag"
	// eventOpenDash is sent by the page on a double-click.
	eventOpenDash = "pctemp:open-dashboard"
	// menuName is the page's --custom-contextmenu.
	menuName = "pctemp"
	appTitle = "PC Temp"
)

// App is the app's state, its two windows (the mini bar and the dashboard)
// and the mini bar's menu.
type App struct {
	app *application.App
	// win is the mini bar.
	win       *application.WebviewWindow
	dash      *application.WebviewWindow
	shared    *sensors.Shared
	collector *dash.Collector
	wins      openWindows
	// quitting lets the windows close for real rather than hide.
	quitting atomic.Bool

	mu      sync.Mutex
	topmost bool
	style   widget.Style
	shown   uint32
	// openSettingsAtStart opens the settings panel once the dashboard loads.
	openSettingsAtStart bool
	// zones are the extra clocks, after the other readings.
	zones []widget.Zone
	// placed is set once the window is where it should be, so the moves made
	// while placing it are not saved.
	placed bool
	// saved is the position read at start, if any.
	saved *widget.Settings

	updating   atomic.Bool
	menu       *application.ContextMenu
	updateItem *application.MenuItem
	// The menu's setting items, kept in step with the dashboard's settings.
	topItem    *application.MenuItem
	showItems  []*application.MenuItem
	styleItems map[widget.Style]*application.MenuItem
}

// newApp opens on the dashboard, or on the mini bar if mini is set.
func newApp(mini bool) *App {
	a := &App{shared: sensors.NewShared(), collector: dash.NewCollector(), topmost: true, style: widget.Row, shown: widget.DefaultShown}
	if s, ok := loadSettings(); ok {
		a.topmost, a.style, a.shown = s.Topmost, s.Style, s.Shown
		a.saved = &s
	}
	if b, err := os.ReadFile(settingsFile("clocks.txt")); err == nil {
		a.zones = widget.ParseZones(string(b))
	}
	// One view at a time, chosen by mini rather than by the last run; only the
	// dashboard's saved bounds are used from dash.txt.
	a.wins.dash, a.wins.bar, a.wins.dashSaved = !mini, mini, loadDashSettings()
	return a
}

// ---------- settings ----------

// settingsDir is %APPDATA%\PcTemp, shared with the Rust version.
func settingsDir() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "PcTemp"), nil
}

func settingsFile(name string) string {
	dir, err := settingsDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, name)
}

func loadSettings() (widget.Settings, bool) {
	b, err := os.ReadFile(settingsFile("pos.txt"))
	if err != nil {
		return widget.Settings{}, false
	}
	return widget.ParseSettings(string(b))
}

func writeSetting(name, text string) {
	path := settingsFile(name)
	if path == "" {
		return
	}
	_ = os.MkdirAll(filepath.Dir(path), 0o755)
	_ = os.WriteFile(path, []byte(text), 0o644)
}

// offScreen is the position saved before the mini bar has ever been placed:
// no screen has it, so the next start puts the bar in its default spot.
const offScreen = -32000

// save writes the position (physical pixels, like the Rust version) and
// choices, and the time zones. Until the mini bar has been placed, its
// position is the one read at start, if any, so settings changed from the
// dashboard are kept too.
func (a *App) save() {
	a.mu.Lock()
	s := widget.Settings{X: offScreen, Y: offScreen, Topmost: a.topmost, Style: a.style, Shown: a.shown}
	placed, saved := a.placed, a.saved
	zones := widget.ZonesString(a.zones)
	a.mu.Unlock()
	if placed {
		b := a.win.PhysicalBounds()
		s.X, s.Y = b.X, b.Y
	} else if saved != nil {
		s.X, s.Y = saved.X, saved.Y
	}
	writeSetting("pos.txt", s.String())
	writeSetting("clocks.txt", zones)
}

// ---------- placing and sizing ----------

// place puts the window where it was last time if that is still on a screen,
// otherwise near the top-right corner of the primary screen's work area.
func (a *App) place() {
	trimFrame(a.win)
	b := a.win.PhysicalBounds()
	if s := a.saved; s != nil && onScreen(a.app.Screen.GetAll(), s.X+10, s.Y+10) {
		b.X, b.Y = s.X, s.Y
	} else if p := a.app.Screen.GetPrimary(); p != nil {
		wa, margin := p.PhysicalWorkArea, int(20*p.ScaleFactor)
		b.X, b.Y = wa.X+wa.Width-b.Width-margin, wa.Y+margin
	}
	a.win.SetPhysicalBounds(b)
	// Sized after the move, so it slides left on the screen it ends up on.
	a.fitSize()
	a.mu.Lock()
	a.placed = true
	a.mu.Unlock()
}

func onScreen(screens []*application.Screen, x, y int) bool {
	for _, s := range screens {
		b := s.PhysicalBounds
		if x >= b.X && x < b.X+b.Width && y >= b.Y && y < b.Y+b.Height {
			return true
		}
	}
	return false
}

// fitSize sizes the window for the current style and readings (e.g. one column
// or outline fewer when there is no GPU), keeping the top-left corner in place
// but sliding left rather than running off the screen. It works in physical
// pixels, so repeated resizes don't creep through DIP rounding.
func (a *App) fitSize() {
	a.mu.Lock()
	style, shown := a.style, a.shown
	a.mu.Unlock()
	// The clocks only change the text, not the size.
	n := widget.CellCount(style, widget.Cells(shown, a.shared.Get(), a.clockNow()))
	w, h := widget.WindowSize(style, n)
	scale := 1.0
	scr, err := a.win.GetScreen()
	if err == nil && scr != nil && scr.ScaleFactor > 0 {
		scale = float64(scr.ScaleFactor)
	}
	// Rounded down, like the Rust version's v * dpi / 96.
	pw, ph := int(float64(w)*scale), int(float64(h)*scale)
	b := a.win.PhysicalBounds()
	if b.Width == pw && b.Height == ph {
		return
	}
	if scr != nil {
		if wa := scr.PhysicalWorkArea; b.X+pw > wa.X+wa.Width {
			b.X = max(wa.X+wa.Width-pw, wa.X)
		}
	}
	b.Width, b.Height = pw, ph
	a.win.SetPhysicalBounds(b)
}

// ---------- the view ----------

// View is everything the page needs to draw the widget.
type View struct {
	// row, rounded, edged or shape
	Style string     `json:"style"`
	Cells []CellView `json:"cells"`
	// Set for the edged style: which ends (arrows, chevron, slants, tab) and
	// how far they reach past the row, in pixels.
	Edge string `json:"edge,omitempty"`
	Cap  int    `json:"cap,omitempty"`
	// Set for the shape style.
	Shape *ShapeView `json:"shape,omitempty"`
}

// CellView is one column or outline.
type CellView struct {
	Label string `json:"label"`
	// "--" when there is no reading.
	Value string `json:"value"`
	Color string `json:"color"`
	// Row columns taken: 2 for "LHM: no data".
	Span int  `json:"span"`
	LHM  bool `json:"lhm"`
}

// ShapeView is the outline every cell is drawn in.
type ShapeView struct {
	Path    string     `json:"path"`
	ViewBox [4]int     `json:"viewBox"`
	Width   int        `json:"width"`
	Height  int        `json:"height"`
	Gap     int        `json:"gap"`
	Label   widget.Box `json:"label"`
	Value   widget.Box `json:"value"`
}

func (a *App) clockNow() widget.Clock {
	a.mu.Lock()
	zones := a.zones
	a.mu.Unlock()
	now := time.Now()
	u := now.UTC()
	return widget.Clock{
		Local: now.Hour()*60 + now.Minute(), UTC: u.Hour()*60 + u.Minute(),
		Weekday: strings.ToUpper(now.Weekday().String()[:3]), Day: now.Day(),
		Zones: widget.ZoneTimes(zones, now),
	}
}

func (a *App) view() View {
	a.mu.Lock()
	style, shown := a.style, a.shown
	a.mu.Unlock()
	v := View{Style: "row"}
	if style == widget.Rounded {
		v.Style = "rounded"
	}
	if e := style.Edge(); e != "" {
		v.Style, v.Edge, v.Cap = "edged", e, style.RowCap()
	}
	if o := style.Outline(); o != nil {
		v.Style = "shape"
		v.Shape = &ShapeView{
			Path: o.Path(), ViewBox: o.BBox, Width: o.W, Height: o.H, Gap: widget.ShapeGap,
			Label: o.Label, Value: o.Value,
		}
	}
	for _, c := range widget.Cells(shown, a.shared.Get(), a.clockNow()) {
		cv := CellView{Label: c.Label, Value: "--", Color: widget.FgDim.String(), Span: widget.RowSpan(c), LHM: c.Label == widget.LHMLabel}
		if c.HasValue {
			cv.Value, cv.Color = c.Value, c.Color.String()
		}
		v.Cells = append(v.Cells, cv)
	}
	return v
}

// refresh resizes the mini bar if needed and sends its page a new view. A
// hidden mini bar is left alone; showing it refreshes it.
func (a *App) refresh() {
	if !a.barVisible() {
		return
	}
	a.fitSize()
	a.app.Event.Emit(eventView, a.view())
}

// ---------- menu ----------

func (a *App) buildMenu() {
	m := application.NewContextMenu(menuName)
	m.Add("Open dashboard").OnClick(func(*application.Context) { a.switchTo(false) })
	m.AddSeparator()
	// Linux reads its own sensors; LHM is a Windows program.
	if sensors.UsesLHM {
		m.Add("Start LibreHardwareMonitor").OnClick(func(*application.Context) { a.startLHM() })
		m.Add("Locate LibreHardwareMonitor...").OnClick(func(*application.Context) { a.pickLHM() })
		m.AddSeparator()
	}
	a.topItem = m.AddCheckbox("Always on top", a.topmost).OnClick(func(ctx *application.Context) {
		a.updateSettings(func(s *barSettings) { s.Topmost = ctx.IsChecked() })
	})

	show := m.AddSubmenu("Show")
	a.showItems = nil
	for _, metric := range widget.AllMetrics {
		item := show.AddCheckbox(metric.MenuName(), a.shown&metric.Bit() != 0)
		item.OnClick(func(*application.Context) {
			// Unticking the last reading is undone, so the widget never goes blank.
			a.updateSettings(func(s *barSettings) { s.Shown ^= metric.Bit() })
		})
		a.showItems = append(a.showItems, item)
	}

	// The single-row looks, then the fancy shapes in a submenu of their own.
	shapes := m.AddSubmenu("Shape")
	a.styleItems = map[widget.Style]*application.MenuItem{}
	addStyles := func(in *application.Menu, fancy bool) {
		for _, style := range widget.AllStyles {
			if style.Fancy() != fancy {
				continue
			}
			a.styleItems[style] = in.AddRadio(style.MenuName(), style == a.style).OnClick(func(*application.Context) {
				a.updateSettings(func(s *barSettings) { s.Style = style.ID() })
			})
		}
	}
	addStyles(shapes, false)
	shapes.AddSeparator()
	addStyles(shapes.AddSubmenu("Fancy shapes"), true)
	m.Add("Settings...").OnClick(func(*application.Context) { a.openSettings() })

	m.AddSeparator()
	// Releases carry only the Windows pctemp.exe.
	if sensors.UsesLHM {
		a.updateItem = m.Add("Check for updates...").OnClick(func(*application.Context) { a.checkForUpdates() })
	}
	m.Add("Exit").OnClick(func(*application.Context) { a.quit() })
	m.Update()
	a.menu = m
}

// ---------- dialogs ----------

// sentence capitalises an error message for a dialog.
func sentence(err error) string {
	s := err.Error()
	for i, r := range s {
		return string(unicode.ToUpper(r)) + s[i+len(string(r)):] + "."
	}
	return s
}

// parent is the window dialogs belong to: whichever view is showing.
func (a *App) parent() *application.WebviewWindow {
	a.wins.mu.Lock()
	defer a.wins.mu.Unlock()
	if a.wins.dash || a.dash == nil {
		return a.dash
	}
	return a.win
}

func (a *App) message(d *application.MessageDialog, text string) {
	d.SetTitle(appTitle).SetMessage(text).AttachToWindow(a.parent()).Show()
}

func (a *App) warn(text string) { a.message(a.app.Dialog.Warning(), text) }

// ---------- LibreHardwareMonitor ----------

// pickLHM asks where LibreHardwareMonitor.exe is and remembers the answer.
func (a *App) pickLHM() (string, bool) {
	path, err := a.app.Dialog.OpenFile().
		SetTitle("Locate LibreHardwareMonitor.exe").
		AddFilter("LibreHardwareMonitor", lhm.Exe).
		AddFilter("Programs (*.exe)", "*.exe").
		AttachToWindow(a.parent()).
		PromptForSingleSelection()
	if err != nil || path == "" {
		return "", false
	}
	writeSetting("lhm.txt", path)
	return path, true
}

// startLHM starts LHM as administrator, asking where it is if it can't be found.
func (a *App) startLHM() {
	saved, _ := os.ReadFile(settingsFile("lhm.txt"))
	path, ok := lhm.Find(string(saved))
	if !ok {
		if path, ok = a.pickLHM(); !ok {
			return
		}
	}
	// A cancelled UAC prompt is not worth a message.
	if err := lhm.Start(path); err != nil && !errors.Is(err, lhm.ErrCancelled) {
		a.warn(fmt.Sprintf("Could not start %s\n(%v)", path, err))
	}
}

// ---------- updates ----------

func (a *App) checkForUpdates() {
	if !a.updating.CompareAndSwap(false, true) {
		return
	}
	a.updateItem.SetEnabled(false)
	defer func() {
		a.updating.Store(false)
		a.updateItem.SetEnabled(true)
	}()
	byHand := "\n\nYou can still update by hand from " + update.ReleasesPage

	ctx := context.Background()
	r, err := update.Check(ctx, version)
	switch {
	case err != nil:
		a.warn(sentence(err) + byHand)
		return
	case r == nil:
		a.message(a.app.Dialog.Info(), fmt.Sprintf("PC Temp %s is up to date.", version))
		return
	}

	install := false
	d := a.app.Dialog.Question()
	d.AddButton("Yes").OnClick(func() { install = true }).SetAsDefault()
	d.AddButton("No").SetAsCancel()
	a.message(d, fmt.Sprintf("PC Temp %s is available (you have %s).\n\nDownload it, replace this copy and restart?", r.Version, version))
	if !install {
		return
	}

	exe, err := update.DownloadAndInstall(ctx, *r, version)
	if err != nil {
		a.warn(sentence(err) + byHand)
		return
	}
	// Save first so the new copy starts where this one is.
	a.save()
	if err := exec.Command(exe, os.Args[1:]...).Start(); err != nil {
		a.warn(fmt.Sprintf("The update is installed, but it couldn't be started (%v). Start PC Temp again.", err))
		return
	}
	a.quit()
}
