package main

import (
	"encoding/json"

	"github.com/wailsapp/wails/v3/pkg/application"

	"pctemp/internal/widget"
)

const (
	// eventSettings carries a settingsView to the dashboard's settings panel.
	eventSettings = "dash:settings"
	// eventSettingsSet is sent by the settings panel: a barSettings as JSON.
	eventSettingsSet = "dash:settings-set"
	// eventOpenSettings asks the dashboard page to open its settings panel.
	eventOpenSettings = "dash:open-settings"
)

// barSettings are the mini bar's choices that the settings panel and the
// right-click menu both change.
type barSettings struct {
	Topmost bool          `json:"topmost"`
	Style   int           `json:"style"`
	Shown   uint32        `json:"shown"`
	Zones   []widget.Zone `json:"zones"`
}

type styleOption struct {
	ID    int    `json:"id"`
	Name  string `json:"name"`
	Fancy bool   `json:"fancy"`
}

type metricOption struct {
	Bit  uint32 `json:"bit"`
	Name string `json:"name"`
}

// settingsView is what the settings panel shows: the choices and the options.
type settingsView struct {
	barSettings
	Styles   []styleOption  `json:"styles"`
	Metrics  []metricOption `json:"metrics"`
	MaxLabel int            `json:"maxLabel"`
}

func (a *App) barSettings() barSettings {
	a.mu.Lock()
	defer a.mu.Unlock()
	// Never nil, so the page gets an empty list rather than null.
	return barSettings{Topmost: a.topmost, Style: a.style.ID(), Shown: a.shown, Zones: append([]widget.Zone{}, a.zones...)}
}

func (a *App) settingsView() settingsView {
	v := settingsView{barSettings: a.barSettings(), MaxLabel: widget.MaxZoneLabel}
	for _, s := range widget.AllStyles {
		v.Styles = append(v.Styles, styleOption{s.ID(), s.MenuName(), s.Fancy()})
	}
	for _, m := range widget.AllMetrics {
		v.Metrics = append(v.Metrics, metricOption{m.Bit(), m.MenuName()})
	}
	return v
}

func (a *App) sendSettings() {
	a.app.Event.Emit(eventSettings, a.settingsView())
}

// setSettings applies the settings panel's choices (JSON from the page).
func (a *App) setSettings(data any) {
	text, _ := data.(string)
	var in barSettings
	if json.Unmarshal([]byte(text), &in) != nil {
		return
	}
	a.updateSettings(func(s *barSettings) { *s = in })
}

// updateSettings changes the mini bar's settings with change, tidies the
// result, then applies it to the mini bar, the menu and the settings panel,
// and saves it.
func (a *App) updateSettings(change func(*barSettings)) {
	s := a.barSettings()
	change(&s)
	var all uint32
	for _, m := range widget.AllMetrics {
		all |= m.Bit()
	}
	s.Zones = widget.CleanZones(s.Zones)

	a.mu.Lock()
	// At least one reading or clock, so the widget never goes blank.
	if s.Shown&all != 0 || len(s.Zones) > 0 {
		a.shown = s.Shown & all
	}
	if a.shown == 0 && len(s.Zones) == 0 {
		a.shown = widget.DefaultShown
	}
	topChanged := a.topmost != s.Topmost
	a.topmost, a.style, a.zones = s.Topmost, widget.StyleFromID(s.Style), s.Zones
	a.mu.Unlock()

	if topChanged {
		a.win.SetAlwaysOnTop(s.Topmost)
		a.applyOverride()
	}
	a.syncMenu()
	a.refresh()
	a.save()
	a.sendSettings()
}

// syncMenu ticks the menu's items to match the settings. SetChecked hands its
// work to the GTK thread; Menu.Update must not be called here, because it
// rebuilds the native menu on the calling goroutine (crashes GTK).
func (a *App) syncMenu() {
	s := a.barSettings()
	if a.topItem != nil {
		a.topItem.SetChecked(s.Topmost)
	}
	for i, item := range a.showItems {
		item.SetChecked(s.Shown&widget.AllMetrics[i].Bit() != 0)
	}
	for style, item := range a.styleItems {
		item.SetChecked(style.ID() == s.Style)
	}
}

// openSettings shows the dashboard with its settings panel open.
func (a *App) openSettings() {
	a.switchTo(false)
	a.app.Event.Emit(eventOpenSettings, "")
}

func registerSettingsEvents() {
	application.RegisterEvent[settingsView](eventSettings)
	application.RegisterEvent[string](eventSettingsSet)
	application.RegisterEvent[string](eventOpenSettings)
}
