package dash

import (
	"pctemp/internal/sensors"
	"pctemp/internal/widget"
)

// coreHistory is how many samples each core's small graph shows.
const coreHistory = 40

// View is everything the dashboard page draws. Go picks the colours and the
// text; the page lays them out and draws the graphs.
type View struct {
	CPU   CPUView `json:"cpu"`
	Net   NetView `json:"net"`
	Procs []Proc  `json:"procs"`
	// LHM readings (temperatures, GPU, RAM, ...); empty when LHM is unreachable.
	Sensors []SensorView `json:"sensors"`
	// LHM is false when LHM's web server can't be reached.
	LHM bool `json:"lhm"`
}

// CPUView is the CPU panel.
type CPUView struct {
	Name       string     `json:"name"`
	Total      float64    `json:"total"`
	TotalColor string     `json:"totalColor"`
	History    []float64  `json:"history"`
	Cores      []CoreView `json:"cores"`
}

// CoreView is one logical processor.
type CoreView struct {
	Load    float64   `json:"load"`
	Color   string    `json:"color"`
	History []float64 `json:"history"`
}

// NetView is the network panel.
type NetView struct {
	Interface string  `json:"interface"`
	Down      NetSide `json:"down"`
	Up        NetSide `json:"up"`
}

// NetSide is download or upload.
type NetSide struct {
	Rate      float64 `json:"rate"`
	RateText  string  `json:"rateText"`
	PeakText  string  `json:"peakText"`
	TotalText string  `json:"totalText"`
	// Top of the graph, in bytes/s, and as text.
	Scale     float64   `json:"scale"`
	ScaleText string    `json:"scaleText"`
	History   []float64 `json:"history"`
}

// SensorView is one LHM reading.
type SensorView struct {
	Label string `json:"label"`
	Value string `json:"value"`
	Color string `json:"color"`
}

// sensorMetrics are the LHM readings the CPU panel lists, when the PC has them.
var sensorMetrics = []widget.Metric{
	widget.CPUTemp, widget.GPUTemp, widget.GPULoad, widget.MemUsed, widget.DiskTemp, widget.Battery, widget.FanSpeed,
}

// Sensors lists the LHM readings this PC has; the CPU temperature always shows,
// as "--" if LHM has no such sensor. Nil readings (LHM unreachable) give none.
func Sensors(r *sensors.Readings) []SensorView {
	if r == nil {
		return nil
	}
	var out []SensorView
	for _, m := range sensorMetrics {
		c := widget.Cells(m.Bit(), r, widget.Clock{})[0]
		switch {
		case c.HasValue:
			out = append(out, SensorView{m.MenuName(), c.Value, c.Color.String()})
		case m == widget.CPUTemp:
			out = append(out, SensorView{m.MenuName(), "--", widget.FgDim.String()})
		}
	}
	return out
}

func loadColor(v float64) string { return widget.TempColor(v, widget.LoadLimits).String() }

func netSide(now, peak, sum float64, hist *Ring) NetSide {
	scale := NiceCeil(hist.Max())
	return NetSide{
		Rate: now, RateText: FormatRate(now), PeakText: FormatRate(peak), TotalText: FormatBytes(sum),
		Scale: scale, ScaleText: FormatRate(scale), History: hist.Values(),
	}
}

// View builds what the page shows from the latest samples and LHM readings.
func (c *Collector) View(lhm *sensors.Readings) View {
	c.mu.Lock()
	defer c.mu.Unlock()
	hist := c.total.Values()
	total := 0.0
	if len(hist) > 0 {
		total = hist[len(hist)-1]
	}
	v := View{
		CPU: CPUView{Name: c.cpuName, Total: total, TotalColor: loadColor(total), History: hist},
		Net: NetView{
			Interface: c.netName,
			Down:      netSide(c.downNow, c.peakDown, c.sumDown, c.down),
			Up:        netSide(c.upNow, c.peakUp, c.sumUp, c.up),
		},
		Procs:   c.procs,
		Sensors: Sensors(lhm),
		LHM:     lhm != nil,
	}
	for i, load := range c.coreNow {
		h := c.cores[i].Values()
		if len(h) > coreHistory {
			h = h[len(h)-coreHistory:]
		}
		v.CPU.Cores = append(v.CPU.Cores, CoreView{Load: load, Color: loadColor(load), History: h})
	}
	if v.Procs == nil {
		v.Procs = []Proc{}
	}
	return v
}
