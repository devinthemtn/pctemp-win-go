// Package widget holds what the widget shows and how it is laid out: the
// readings, their colours and text, the shapes, window sizes and the saved
// settings. It has no GUI code, so all of it is testable anywhere.
package widget

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"pctemp/internal/sensors"
)

// ---------- colours ----------

// RGB is a colour; String gives #rrggbb for the frontend.
type RGB struct{ R, G, B uint8 }

func (c RGB) String() string { return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B) }

var (
	FgDim = RGB{150, 150, 160}
	// FgPlain is for values that have no good or bad, like network speed.
	FgPlain = RGB{205, 205, 215}
	OK      = RGB{110, 220, 140}
	Warm    = RGB{245, 185, 70}
	Hot     = RGB{245, 90, 80}
)

// Thresholds are the warm and hot points. GPUs throttle sooner than CPUs, so
// theirs are lower.
type Thresholds struct{ Warm, Hot float64 }

var (
	CPULimits = Thresholds{70, 85}
	GPULimits = Thresholds{65, 80}
	// NVMe drives start throttling around 70 °C.
	DiskLimits = Thresholds{55, 70}
	// Percent busy (CPU and GPU load).
	LoadLimits = Thresholds{75, 95}
	// Percent full (memory and disk).
	FullLimits = Thresholds{85, 95}
	// Percent of battery *used*, so 20% charge is full amber and 10% full red.
	BatteryLimits = Thresholds{80, 90}
)

// FadeIn is how far (°C, or percentage points) below Warm the green starts
// fading towards amber.
const FadeIn = 10.0

// Blend mixes two colours: f = 0 gives a, 1 gives b.
func Blend(a, b RGB, f float64) RGB {
	f = math.Max(0, math.Min(1, f))
	mix := func(x, y uint8) uint8 { return uint8(math.Round(float64(x) + (float64(y)-float64(x))*f)) }
	return RGB{mix(a.R, b.R), mix(a.G, b.G), mix(a.B, b.B)}
}

// TempColor is green until Warm-FadeIn, fades to full amber at Warm, then to
// full red at Hot.
func TempColor(t float64, l Thresholds) RGB {
	if t >= l.Warm {
		return Blend(Warm, Hot, (t-l.Warm)/(l.Hot-l.Warm))
	}
	return Blend(OK, Warm, (t-(l.Warm-FadeIn))/FadeIn)
}

// ---------- readings ----------

// Metric is a reading the Show menu offers.
type Metric int

// In column order. The order is saved in pos.txt as bits, so it must not change.
const (
	CPUTemp Metric = iota
	GPUTemp
	CPULoad
	GPULoad
	MemUsed
	DiskFree
	DiskTemp
	Battery
	NetDown
	LocalTime
	UTCTime
	// DateMetric shows the weekday as its label and the day of the month.
	DateMetric
	FanSpeed
	metricCount
)

// AllMetrics lists every metric in column order.
var AllMetrics = func() []Metric {
	out := make([]Metric, metricCount)
	for i := range out {
		out[i] = Metric(i)
	}
	return out
}()

// DefaultShown is CPU and GPU temperature, as before the Show menu existed.
const DefaultShown uint32 = 0b11

// Bit is the metric's bit in the Show mask saved in pos.txt.
func (m Metric) Bit() uint32 { return 1 << uint(m) }

// Label is short, so it fits in the smallest shape.
func (m Metric) Label() string {
	return [...]string{"CPU", "GPU", "LOAD", "GPU%", "RAM", "FREE", "DISK", "BAT", "NET", "TIME", "UTC", "DATE", "FAN"}[m]
}

// MenuName is the Show menu's text for the metric.
func (m Metric) MenuName() string {
	return [...]string{
		"CPU temperature", "GPU temperature", "CPU load", "GPU load", "Memory used",
		"Disk free space", "Disk temperature", "Battery charge", "Network download",
		"Current time", "UTC time", "Date", "Fan speed",
	}[m]
}

func (m Metric) reading(r *sensors.Readings) *float64 {
	switch m {
	case CPUTemp:
		return r.CPUTemp
	case GPUTemp:
		return r.GPUTemp
	case CPULoad:
		return r.CPULoad
	case GPULoad:
		return r.GPULoad
	case MemUsed:
		return r.MemUsed
	case DiskFree:
		return r.DiskFree
	case DiskTemp:
		return r.DiskTemp
	case Battery:
		return r.Battery
	case NetDown:
		return r.NetDown
	case FanSpeed:
		return r.FanRPM
	}
	return nil
}

// Clock is the time of day, local and UTC, in minutes since midnight, the
// local date for the Date reading (weekday as THU, day of the month), and the
// extra time zones' times, which come after every other reading.
type Clock struct {
	Local, UTC int
	Weekday    string
	Day        int
	Zones      []ZoneTime
}

// minutes is the time for the clocks, which don't come from LHM.
func (m Metric) minutes(c Clock) (int, bool) {
	switch m {
	case LocalTime:
		return c.Local, true
	case UTCTime:
		return c.UTC, true
	}
	return 0, false
}

// Display is the value as shown, at most about five characters, and its colour.
func (m Metric) Display(v float64, r *sensors.Readings) (string, RGB) {
	temp := func(l Thresholds) (string, RGB) { return fmt.Sprintf("%.0f°C", v), TempColor(v, l) }
	pct := func(l Thresholds) (string, RGB) { return fmt.Sprintf("%.0f%%", v), TempColor(v, l) }
	switch m {
	case CPUTemp:
		return temp(CPULimits)
	case GPUTemp:
		return temp(GPULimits)
	case DiskTemp:
		return temp(DiskLimits)
	case CPULoad, GPULoad:
		return pct(LoadLimits)
	case MemUsed:
		return pct(FullLimits)
	case Battery:
		return fmt.Sprintf("%.0f%%", v), TempColor(100-v, BatteryLimits)
	case DiskFree:
		// Coloured by how full the drive is, not by the GB left.
		color := FgPlain
		if r != nil && r.DiskUsed != nil {
			color = TempColor(*r.DiskUsed, FullLimits)
		}
		return FormatGB(v), color
	case NetDown:
		return FormatSpeed(v), FgPlain
	case FanSpeed:
		return FormatRPM(v), FgPlain
	}
	return FormatClock(int(v)), FgPlain
}

// FormatClock gives a 24-hour 09:05.
func FormatClock(minutes int) string {
	return fmt.Sprintf("%02d:%02d", minutes/60%24, minutes%60)
}

// FormatRPM gives a fan speed as 850, 1234, 12k.
func FormatRPM(rpm float64) string {
	if rpm < 9999.5 {
		return fmt.Sprintf("%.0f", rpm)
	}
	return fmt.Sprintf("%.0fk", rpm/1000)
}

// FormatGB gives 3.4G, 34G, 1.2T.
func FormatGB(gb float64) string {
	switch {
	case gb < 10:
		return fmt.Sprintf("%.1fG", gb)
	case gb < 1000:
		return fmt.Sprintf("%.0fG", gb)
	}
	return fmt.Sprintf("%.1fT", gb/1024)
}

// FormatSpeed gives bytes per second as 0K, 778K, 1.2M, 35M.
func FormatSpeed(bps float64) string {
	k := bps / 1024
	switch {
	case k < 1000:
		return fmt.Sprintf("%.0fK", k)
	case k < 10*1024:
		return fmt.Sprintf("%.1fM", k/1024)
	}
	return fmt.Sprintf("%.0fM", k/1024)
}

// LHMLabel stands in for every LHM reading when LHM can't be reached.
const LHMLabel = "LHM"

// Cell is one column or outline: its label and, if there is a reading, the
// value and colour.
type Cell struct {
	Label    string
	HasValue bool
	Value    string
	Color    RGB
}

// Cells says what to draw for the ticked readings. A ticked reading this PC
// doesn't have (no GPU, no battery) is left out, except the CPU temperature,
// which shows "--" so the widget never ends up empty. Without LHM (state nil)
// a single "LHM" cell replaces the LHM readings; the clocks still show.
func Cells(shown uint32, state *sensors.Readings, clock Clock) []Cell {
	var ticked []Metric
	for _, m := range AllMetrics {
		if shown&m.Bit() != 0 {
			ticked = append(ticked, m)
		}
	}
	var out []Cell
	if state == nil {
		out = append(out, Cell{Label: LHMLabel})
	}
	for _, m := range ticked {
		if m == DateMetric {
			// Like the clocks, it needs no sensor.
			label := clock.Weekday
			if label == "" {
				label = m.Label()
			}
			out = append(out, Cell{label, true, fmt.Sprintf("%d", clock.Day), FgPlain})
			continue
		}
		if min, ok := m.minutes(clock); ok {
			text, color := m.Display(float64(min), state)
			out = append(out, Cell{m.Label(), true, text, color})
			continue
		}
		if state == nil {
			continue
		}
		if v := m.reading(state); v != nil {
			text, color := m.Display(*v, state)
			out = append(out, Cell{m.Label(), true, text, color})
		} else if m == CPUTemp {
			out = append(out, Cell{Label: m.Label()})
		}
	}
	for _, z := range clock.Zones {
		out = append(out, Cell{z.Label, true, FormatClock(z.Minutes), FgPlain})
	}
	if len(out) == 0 {
		first := CPUTemp
		if len(ticked) > 0 {
			first = ticked[0]
		}
		out = append(out, Cell{Label: first.Label()})
	}
	return out
}

// ---------- settings ----------

// Settings are saved in %APPDATA%\PcTemp\pos.txt as "x y topmost style shown"
// (the same file and format as the Rust version); older files may stop early.
// X and Y are physical pixels.
type Settings struct {
	X, Y    int
	Topmost bool
	Style   Style
	Shown   uint32
}

// ParseSettings reads pos.txt; ok is false if it has no position.
func ParseSettings(text string) (Settings, bool) {
	f := strings.Fields(text)
	if len(f) < 2 {
		return Settings{}, false
	}
	x, err1 := strconv.Atoi(f[0])
	y, err2 := strconv.Atoi(f[1])
	if err1 != nil || err2 != nil {
		return Settings{}, false
	}
	s := Settings{X: x, Y: y, Topmost: true, Style: Row, Shown: DefaultShown}
	if len(f) > 2 {
		s.Topmost = f[2] != "0"
	}
	if len(f) > 3 {
		if id, err := strconv.Atoi(f[3]); err == nil {
			s.Style = StyleFromID(id)
		}
	}
	if len(f) > 4 {
		if b, err := strconv.ParseUint(f[4], 10, 32); err == nil && b != 0 {
			s.Shown = uint32(b)
		}
	}
	return s, true
}

// String is the pos.txt form.
func (s Settings) String() string {
	top := 0
	if s.Topmost {
		top = 1
	}
	return fmt.Sprintf("%d %d %d %d %d", s.X, s.Y, top, s.Style.ID(), s.Shown)
}
