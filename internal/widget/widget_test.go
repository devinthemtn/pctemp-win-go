package widget

import (
	"reflect"
	"testing"

	"pctemp/internal/sensors"
)

func f(v float64) *float64 { return &v }

func readings() *sensors.Readings {
	return &sensors.Readings{
		CPUTemp:  f(54),
		CPULoad:  f(8.5),
		MemUsed:  f(77.3),
		DiskFree: f(34),
		DiskUsed: f(93.4),
		DiskTemp: f(43),
		Battery:  f(30.1),
		NetDown:  f(796_949),
	}
}

func TestCPUAnchorColors(t *testing.T) {
	for _, c := range []struct {
		t    float64
		want RGB
	}{{30, OK}, {60, OK}, {70, Warm}, {85, Hot}, {105, Hot}} {
		if got := TempColor(c.t, CPULimits); got != c.want {
			t.Errorf("TempColor(%v) = %v, want %v", c.t, got, c.want)
		}
	}
}

func TestGPUAnchorsAreLower(t *testing.T) {
	if TempColor(55, GPULimits) != OK || TempColor(65, GPULimits) != Warm || TempColor(80, GPULimits) != Hot {
		t.Error("GPU anchors")
	}
	// The same reading is still fading on the CPU but fully red on the GPU.
	if TempColor(82, CPULimits) == Hot || TempColor(82, GPULimits) != Hot {
		t.Error("82 °C")
	}
}

func TestFadesBetweenAnchors(t *testing.T) {
	if TempColor(65, CPULimits) != Blend(OK, Warm, 0.5) {
		t.Error("green to amber")
	}
	if TempColor(77.5, CPULimits) != Blend(Warm, Hot, 0.5) {
		t.Error("amber to red")
	}
	if c := TempColor(65, CPULimits); c == OK || c == Warm {
		t.Error("65 °C should be in between")
	}
}

func TestBlendEndpointsAndMidpoint(t *testing.T) {
	if Blend(OK, Hot, 0) != OK || Blend(OK, Hot, 1) != Hot {
		t.Error("endpoints")
	}
	if got := Blend(RGB{0, 100, 200}, RGB{100, 200, 0}, 0.5); got != (RGB{50, 150, 100}) {
		t.Errorf("midpoint = %v", got)
	}
	if (RGB{110, 220, 140}).String() != "#6edc8c" {
		t.Error("hex")
	}
}

func TestSettingsParseOldAndNewFormats(t *testing.T) {
	row := Settings{X: 10, Y: 20, Topmost: true, Style: Row, Shown: DefaultShown}
	with := func(f func(*Settings)) Settings { s := row; f(&s); return s }
	for _, c := range []struct {
		text string
		want Settings
	}{
		{"10 20", row},
		{"10 20 0", with(func(s *Settings) { s.Topmost = false })},
		// "1" was the old cat on/off flag; it still means Cat.
		{"-5 20 1 1", with(func(s *Settings) { s.X = -5; s.Style = Cat })},
		{"10 20 1 3", with(func(s *Settings) { s.Style = Flame })},
		{"10 20 1 99", row},
		{"10 20 1 0 5", with(func(s *Settings) { s.Shown = 5 })},
		// An empty selection falls back to the default.
		{"10 20 1 0 0", row},
	} {
		got, ok := ParseSettings(c.text)
		if !ok || got != c.want {
			t.Errorf("ParseSettings(%q) = %+v %v, want %+v", c.text, got, ok, c.want)
		}
	}
	if _, ok := ParseSettings("junk"); ok {
		t.Error("junk parsed")
	}
	s := Settings{X: -5, Y: 20, Topmost: false, Style: Skunk, Shown: 7}
	if back, _ := ParseSettings(s.String()); back != s {
		t.Errorf("round trip %q gave %+v", s.String(), back)
	}
}

func TestStyleIDsRoundTrip(t *testing.T) {
	for _, s := range AllStyles {
		if StyleFromID(s.ID()) != s {
			t.Errorf("%v", s)
		}
	}
	if Cat.ID() != 1 || len(AllStyles) != int(styleCount) {
		t.Error("ids")
	}
}

func TestMetricBitsAreStable(t *testing.T) {
	// Saved in pos.txt: CPU and GPU temperature must stay the two lowest bits.
	if CPUTemp.Bit()|GPUTemp.Bit() != DefaultShown || NetDown.Bit() != 1<<8 ||
		UTCTime.Bit() != 1<<10 || DateMetric.Bit() != 1<<11 || FanSpeed.Bit() != 1<<12 {
		t.Error("bits moved")
	}
}

func labels(cells []Cell) []string {
	out := []string{}
	for _, c := range cells {
		out = append(out, c.Label)
	}
	return out
}

func TestCellsFollowTheTicksAndSkipMissingReadings(t *testing.T) {
	r := readings()
	var clock Clock
	check := func(got []Cell, want ...string) {
		t.Helper()
		if l := labels(got); !reflect.DeepEqual(l, want) {
			t.Errorf("labels = %v, want %v", l, want)
		}
	}
	// No GPU on this PC: the GPU column is left out, CPU stays.
	check(Cells(DefaultShown, r, clock), "CPU")
	all := uint32(1)<<len(AllMetrics) - 1
	// No fan either; the date (empty clock: no weekday yet) labels itself DATE.
	check(Cells(all, r, clock), "CPU", "LOAD", "RAM", "FREE", "DISK", "BAT", "NET", "TIME", "UTC", "DATE")
	// CPU temperature shows "--" without a reading; others disappear.
	empty := &sensors.Readings{}
	if got := Cells(DefaultShown, empty, clock); !reflect.DeepEqual(got, []Cell{{Label: "CPU"}}) {
		t.Errorf("empty = %+v", got)
	}
	// Only missing readings ticked: still one cell, never an empty widget.
	check(Cells(GPULoad.Bit(), empty, clock), "GPU%")
	// Without LHM the clocks still show, after the LHM cell.
	check(Cells(all, nil, clock), "LHM", "TIME", "UTC", "DATE")
	check(Cells(DefaultShown, nil, clock), "LHM")
}

func TestClocksShowHoursAndMinutes(t *testing.T) {
	clock := Clock{Local: 9*60 + 5, UTC: 23*60 + 59}
	both := LocalTime.Bit() | UTCTime.Bit()
	want := []Cell{{"TIME", true, "09:05", FgPlain}, {"UTC", true, "23:59", FgPlain}}
	if got := Cells(both, nil, clock)[1:]; !reflect.DeepEqual(got, want) {
		t.Errorf("clocks = %+v", got)
	}
	if FormatClock(0) != "00:00" {
		t.Error("midnight")
	}
	// Clocks alone, with LHM: no "--" CPU cell is added.
	if n := len(Cells(both, readings(), clock)); n != 2 {
		t.Errorf("%d cells", n)
	}
}

func TestValuesAreShortAndColoured(t *testing.T) {
	r := readings()
	show := func(m Metric) (string, RGB) { return m.Display(*m.reading(r), r) }
	if s, _ := show(CPUTemp); s != "54°C" {
		t.Error(s)
	}
	if s, c := show(CPULoad); s != "8%" || c != OK {
		t.Error(s, c)
	}
	// 93% full disk is past amber.
	if s, c := show(DiskFree); s != "34G" || c == OK {
		t.Error(s, c)
	}
	if s, c := show(NetDown); s != "778K" || c != FgPlain {
		t.Error(s, c)
	}
	for _, c := range []struct {
		v    float64
		want RGB
	}{{80, OK}, {20, Warm}, {5, Hot}} {
		if _, got := Battery.Display(c.v, r); got != c.want {
			t.Errorf("battery %v = %v", c.v, got)
		}
	}
	for got, want := range map[string]string{
		FormatGB(3.42):                 "3.4G",
		FormatGB(2048):                 "2.0T",
		FormatSpeed(0):                 "0K",
		FormatSpeed(5.5 * 1024 * 1024): "5.5M",
		FormatSpeed(35 * 1024 * 1024):  "35M",
	} {
		if got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}

func TestWindowSizes(t *testing.T) {
	size := func(s Style, n int) [2]int { w, h := WindowSize(s, n); return [2]int{w, h} }
	if size(Row, 2) != [2]int{2*RowPad + 2*RowColW + RowGap, RowH} || size(Row, 1) != [2]int{2*RowPad + RowColW, RowH} {
		t.Error("row")
	}
	// The default CPU+GPU row is 164 wide, as the README says.
	if size(Row, 2)[0] != 164 {
		t.Error("164")
	}
	// Rounded is the row with other corners: same size.
	if size(Rounded, 3) != size(Row, 3) {
		t.Error("rounded")
	}
	for _, s := range AllStyles {
		o := s.Outline()
		if o == nil {
			continue
		}
		if size(s, 2) != [2]int{2*o.W + ShapeGap, o.H} || size(s, 1) != [2]int{o.W, o.H} {
			t.Errorf("%v", s.MenuName())
		}
	}
	// "LHM: no data" needs two row columns, but a single shape.
	lhm := Cells(DefaultShown, nil, Clock{})
	if CellCount(Row, lhm) != 2 || CellCount(Cat, lhm) != 1 {
		t.Error("lhm span")
	}
	if CellCount(Row, Cells(LocalTime.Bit(), nil, Clock{})) != 3 {
		t.Error("lhm + time")
	}
}

func TestOutlinesFillTheirBoxesAndClose(t *testing.T) {
	for _, s := range AllStyles {
		o := s.Outline()
		if o == nil {
			continue
		}
		name := s.MenuName()
		x0, y0, bw, bh := o.BBox[0], o.BBox[1], o.BBox[2], o.BBox[3]
		// Aspect ratio of the cell matches the path to within a pixel.
		if d := o.H*bw - o.W*bh; d > max(bw, bh) || -d > max(bw, bh) {
			t.Errorf("%s ratio", name)
		}
		pts := o.points()
		var left, right, top, bottom bool
		for _, p := range pts {
			if p.X < x0 || p.X > x0+bw || p.Y < y0 || p.Y > y0+bh {
				t.Errorf("%s point %v outside", name, p)
			}
			left, right = left || p.X == x0, right || p.X == x0+bw
			top, bottom = top || p.Y == y0, bottom || p.Y == y0+bh
		}
		if pts[len(pts)-1] != o.Start {
			t.Errorf("%s doesn't close", name)
		}
		// The box is tight: something touches each edge.
		if !(left && right && top && bottom) {
			t.Errorf("%s box not tight", name)
		}
		// Text boxes are inside the cell and the label sits above the value.
		for _, b := range []Box{o.Label, o.Value} {
			if !(0 <= b.L && b.L < b.R && b.R <= 100 && 0 <= b.T && b.T < b.B && b.B <= 100) {
				t.Errorf("%s bands", name)
			}
		}
		if o.Label.T >= o.Value.T {
			t.Errorf("%s label below value", name)
		}
	}
}

func TestPathIsSVG(t *testing.T) {
	want := "M50 64C22 64 0 50 0 32C0 14 22 0 50 0C78 0 100 14 100 32C100 50 78 64 50 64Z"
	if got := OvalOutline.Path(); got != want {
		t.Errorf("oval path = %s", got)
	}
	if p := CatOutline.Path(); p[:11] != "M512 846C33" || p[len(p)-1] != 'Z' {
		t.Errorf("cat path = %s", p)
	}
}

func TestDateAndFan(t *testing.T) {
	clock := Clock{UTC: 8 * 60, Weekday: "THU", Day: 17, Zones: []ZoneTime{{"NY", 3 * 60}}}
	want := []string{"UTC", "THU", "NY"}
	// The date needs no sensor, so it shows without LHM too; zones stay last.
	if got := labels(Cells(UTCTime.Bit()|DateMetric.Bit(), nil, clock))[1:]; !reflect.DeepEqual(got, want) {
		t.Errorf("no LHM: %v", got)
	}
	cells := Cells(DateMetric.Bit(), readings(), clock)
	if cells[0] != (Cell{"THU", true, "17", FgPlain}) {
		t.Errorf("%+v", cells[0])
	}

	r := readings()
	if got := labels(Cells(FanSpeed.Bit()|CPUTemp.Bit(), r, clock)); !reflect.DeepEqual(got, []string{"CPU", "NY"}) {
		t.Errorf("no fan: %v", got)
	}
	rpm := 1234.0
	r.FanRPM = &rpm
	if got := Cells(FanSpeed.Bit(), r, Clock{}); got[0] != (Cell{"FAN", true, "1234", FgPlain}) {
		t.Errorf("%+v", got)
	}
	for v, want := range map[float64]string{850: "850", 1234: "1234", 9999: "9999", 12345: "12k"} {
		if got := FormatRPM(v); got != want {
			t.Errorf("FormatRPM(%v) = %q, want %q", v, got, want)
		}
	}
}
