package dash

import (
	"os"
	"reflect"
	"runtime"
	"testing"
	"time"

	"pctemp/internal/sensors"
)

func TestRing(t *testing.T) {
	r := NewRing(3)
	if got := r.Values(); len(got) != 0 || r.Max() != 0 {
		t.Fatalf("empty ring: %v max %v", got, r.Max())
	}
	r.Push(1)
	r.Push(5)
	if got := r.Values(); !reflect.DeepEqual(got, []float64{1, 5}) {
		t.Fatalf("partly full: %v", got)
	}
	r.Push(2)
	r.Push(4)
	if got := r.Values(); !reflect.DeepEqual(got, []float64{5, 2, 4}) {
		t.Fatalf("wrapped: %v", got)
	}
	if r.Len() != 3 || r.Max() != 5 {
		t.Fatalf("len %d max %v", r.Len(), r.Max())
	}
	// Values is a copy.
	r.Values()[0] = 99
	if r.Values()[0] != 5 {
		t.Fatal("Values shares the buffer")
	}
}

func TestRate(t *testing.T) {
	if got := Rate(1000, 3048, 2); got != 1024 {
		t.Errorf("Rate = %v, want 1024", got)
	}
	if got := Rate(5000, 100, 1); got != 0 {
		t.Errorf("counter reset gave %v, want 0", got)
	}
	if got := Rate(0, 100, 0); got != 0 {
		t.Errorf("zero interval gave %v, want 0", got)
	}
}

func TestProcCPU(t *testing.T) {
	// One core busy for the whole second on a 4-core machine is 25%.
	if got := ProcCPU(10, 11, 1, 4); got != 25 {
		t.Errorf("ProcCPU = %v, want 25", got)
	}
	if got := ProcCPU(10, 30, 1, 4); got != 100 {
		t.Errorf("capped ProcCPU = %v, want 100", got)
	}
	for _, c := range [][4]float64{{11, 10, 1, 4}, {10, 11, 0, 4}, {10, 11, 1, 0}} {
		if got := ProcCPU(c[0], c[1], c[2], int(c[3])); got != 0 {
			t.Errorf("ProcCPU%v = %v, want 0", c, got)
		}
	}
}

func TestPickInterface(t *testing.T) {
	ifs := []IfCounters{
		{"Loopback Pseudo-Interface 1", 1 << 40, 1 << 40},
		{"vEthernet (WSL)", 100, 100},
		{"Wi-Fi", 5000, 1000},
		{"lo", 1 << 40, 0},
	}
	if got := PickInterface(ifs); got != 2 {
		t.Errorf("PickInterface = %d, want 2 (Wi-Fi)", got)
	}
	if got := PickInterface(ifs[:1]); got != -1 {
		t.Errorf("only loopback: %d, want -1", got)
	}
	if got := PickInterface(nil); got != -1 {
		t.Errorf("none: %d, want -1", got)
	}
}

func TestFormat(t *testing.T) {
	cases := map[float64]string{
		0:                 "0 B/s",
		812:               "812 B/s",
		1000:              "0.98 KB/s",
		12.3 * 1024:       "12.3 KB/s",
		512 * 1024:        "512 KB/s",
		1.2 * 1024 * 1024: "1.20 MB/s",
	}
	for in, want := range cases {
		if got := FormatRate(in); got != want {
			t.Errorf("FormatRate(%v) = %q, want %q", in, got, want)
		}
	}
	if got := FormatBytes(4.56 * 1024 * 1024 * 1024); got != "4.56 GB" {
		t.Errorf("FormatBytes = %q", got)
	}
}

func TestNiceCeil(t *testing.T) {
	const k, m = 1024.0, 1024.0 * 1024
	cases := map[float64]float64{0: 10 * k, 10 * k: 10 * k, 10*k + 1: 20 * k, 30 * k: 50 * k, 600 * k: 1 * m, 999 * k: 1 * m, 1.5 * m: 2 * m}
	for in, want := range cases {
		if got := NiceCeil(in); got != want {
			t.Errorf("NiceCeil(%v) = %v, want %v", in, got, want)
		}
	}
}

func TestTop(t *testing.T) {
	procs := []Proc{
		{PID: 3, CPU: 1, Mem: 10},
		{PID: 1, CPU: 5, Mem: 10},
		{PID: 4, CPU: 1, Mem: 50},
		{PID: 2, CPU: 1, Mem: 10},
	}
	var got []int32
	for _, p := range Top(procs, 3) {
		got = append(got, p.PID)
	}
	if want := []int32{1, 4, 2}; !reflect.DeepEqual(got, want) {
		t.Errorf("Top = %v, want %v", got, want)
	}
	if procs[0].PID != 3 {
		t.Error("Top reordered its input")
	}
}

func f(v float64) *float64 { return &v }

func TestSensors(t *testing.T) {
	if got := Sensors(nil); got != nil {
		t.Errorf("no LHM: %v", got)
	}
	// No CPU temperature sensor still lists it; no GPU or battery leaves them out.
	got := Sensors(&sensors.Readings{MemUsed: f(42), DiskTemp: f(40)})
	var labels, values []string
	for _, s := range got {
		labels = append(labels, s.Label)
		values = append(values, s.Value)
	}
	if want := []string{"CPU temperature", "Memory used", "Disk temperature"}; !reflect.DeepEqual(labels, want) {
		t.Errorf("labels = %v, want %v", labels, want)
	}
	if want := []string{"--", "42%", "40°C"}; !reflect.DeepEqual(values, want) {
		t.Errorf("values = %v, want %v", values, want)
	}
}

func TestViewFromSamples(t *testing.T) {
	c := &Collector{total: NewRing(HistoryLen), down: NewRing(HistoryLen), up: NewRing(HistoryLen)}
	c.cores = []*Ring{NewRing(HistoryLen), NewRing(HistoryLen)}
	for i := 0; i < 50; i++ {
		c.cores[0].Push(10)
		c.cores[1].Push(30)
		c.total.Push(20)
	}
	c.coreNow = []float64{10, 30}
	c.down.Push(30000)
	c.downNow, c.peakDown = 30000, 30000

	v := c.View(nil)
	if v.LHM || v.Sensors != nil {
		t.Errorf("LHM %v sensors %v, want none", v.LHM, v.Sensors)
	}
	if v.CPU.Total != 20 || len(v.CPU.History) != 50 || len(v.CPU.Cores) != 2 {
		t.Fatalf("cpu = %+v", v.CPU)
	}
	if n := len(v.CPU.Cores[1].History); n != coreHistory {
		t.Errorf("core history %d, want %d", n, coreHistory)
	}
	if v.Net.Down.Scale != 50*1024 || v.Net.Up.Scale != 10*1024 {
		t.Errorf("scales %v / %v", v.Net.Down.Scale, v.Net.Up.Scale)
	}
	if v.Procs == nil {
		t.Error("Procs should be an empty list, not null")
	}
}

func TestSettings(t *testing.T) {
	cases := map[string]Settings{
		"":                    DefaultSettings,
		"junk":                DefaultSettings,
		"0 0":                 DefaultSettings,
		"0 1":                 {Bar: true},
		"1 1 -10 20 1000 700": {Dash: true, Bar: true, HasBounds: true, X: -10, Y: 20, W: 1000, H: 700},
		"1 0 10 20 x 700":     {Dash: true},
		"1 0 10 20 0 700":     {Dash: true},
	}
	for in, want := range cases {
		got := ParseSettings(in)
		if got != want {
			t.Errorf("ParseSettings(%q) = %+v, want %+v", in, got, want)
		}
		if again := ParseSettings(got.String()); again != got {
			t.Errorf("round trip of %+v gave %+v", got, again)
		}
	}
}

func TestFormatDuration(t *testing.T) {
	for d, want := range map[time.Duration]string{
		-time.Second:                      "0s",
		12 * time.Second:                  "12s",
		4*time.Minute + 10*time.Second:    "4m 10s",
		2*time.Hour + 5*time.Minute:       "2h 5m",
		3*24*time.Hour + 4*time.Hour + 59: "3d 4h",
	} {
		if got := FormatDuration(d); got != want {
			t.Errorf("FormatDuration(%v) = %q, want %q", d, got, want)
		}
	}
}

func TestKillable(t *testing.T) {
	never := []int32{0, 1, int32(os.Getpid())}
	if runtime.GOOS == "windows" {
		never = append(never, 4) // System
	}
	for _, pid := range never {
		if Killable(pid) {
			t.Errorf("Killable(%d) = true", pid)
		}
	}
	if err := Kill(int32(os.Getpid())); err != ErrNotKillable {
		t.Errorf("Kill(self) = %v, want ErrNotKillable", err)
	}
	if info := Info(int32(os.Getpid())); info.Gone || info.Killable || info.Name == "" {
		t.Errorf("Info(self) = %+v", info)
	}
}
