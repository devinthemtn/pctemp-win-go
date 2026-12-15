package dash

import (
	"fmt"
	"math"
	"sort"
	"strings"
)

// Rate is bytes per second between two counter readings dt seconds apart. A
// counter that went backwards (adapter reset, wrap) gives 0, not a spike.
func Rate(prev, cur uint64, dt float64) float64 {
	if dt <= 0 || cur < prev {
		return 0
	}
	return float64(cur-prev) / dt
}

// ProcCPU is a process's share of the whole machine, in percent, from its CPU
// seconds at two moments dt seconds apart on ncpu logical processors. Like
// btop's default, 100% means every core busy, not one.
func ProcCPU(prev, cur, dt float64, ncpu int) float64 {
	if dt <= 0 || cur < prev || ncpu < 1 {
		return 0
	}
	return math.Min(100, (cur-prev)/dt/float64(ncpu)*100)
}

// IfCounters is one network adapter's byte counters since boot.
type IfCounters struct {
	Name       string
	Recv, Sent uint64
}

func isLoopback(name string) bool {
	n := strings.ToLower(name)
	return n == "lo" || strings.Contains(n, "loopback")
}

// PickInterface chooses the adapter to graph: the one that has moved the most
// bytes since boot, which is the main connection and stays put from second to
// second. Summing adapters would count VPN traffic twice. -1 if none.
func PickInterface(ifs []IfCounters) int {
	best, most := -1, uint64(0)
	for i, c := range ifs {
		if isLoopback(c.Name) {
			continue
		}
		if t := c.Recv + c.Sent; best < 0 || t > most {
			best, most = i, t
		}
	}
	return best
}

// FormatRate gives bytes per second as "0 B/s", "812 B/s", "12.3 KB/s", "1.20 MB/s".
func FormatRate(bps float64) string { return formatUnits(bps) + "/s" }

// FormatBytes gives "812 B", "12.3 KB", "4.56 GB".
func FormatBytes(b float64) string { return formatUnits(b) }

func formatUnits(v float64) string {
	units := []string{"B", "KB", "MB", "GB", "TB"}
	i := 0
	for v >= 1000 && i < len(units)-1 {
		v /= 1024
		i++
	}
	switch {
	case i == 0:
		return fmt.Sprintf("%.0f %s", v, units[i])
	case v < 10:
		return fmt.Sprintf("%.2f %s", v, units[i])
	case v < 100:
		return fmt.Sprintf("%.1f %s", v, units[i])
	}
	return fmt.Sprintf("%.0f %s", v, units[i])
}

// MinNetScale is the smallest top of the network graphs, so an idle link
// doesn't turn a few bytes into a full-height graph.
const MinNetScale = 10 * 1024

// NiceCeil rounds v up to a tidy top for a graph's axis: 1, 2 or 5 times a
// power of ten of KB, MB or GB (at least MinNetScale), so the label reads
// "20 KB/s" or "5 MB/s".
func NiceCeil(v float64) float64 {
	v = math.Max(v, MinNetScale)
	unit := 1.0
	for v/unit >= 1000 {
		unit *= 1024
	}
	m := v / unit
	p := math.Pow(10, math.Floor(math.Log10(m)))
	for _, k := range []float64{1, 2, 5} {
		if m <= k*p {
			return k * p * unit
		}
	}
	if 10*p >= 1000 {
		return unit * 1024
	}
	return 10 * p * unit
}

// Proc is one row of the process table.
type Proc struct {
	PID  int32  `json:"pid"`
	Name string `json:"name"`
	// Percent of the whole machine.
	CPU float64 `json:"cpu"`
	// Working set in bytes, its share of RAM and as text.
	Mem     uint64  `json:"mem"`
	MemPct  float64 `json:"memPct"`
	MemText string  `json:"memText"`
}

// Top returns the n busiest processes: by CPU, then by memory, then by PID so
// the order is stable between samples.
func Top(procs []Proc, n int) []Proc {
	out := append([]Proc(nil), procs...)
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.CPU != b.CPU {
			return a.CPU > b.CPU
		}
		if a.Mem != b.Mem {
			return a.Mem > b.Mem
		}
		return a.PID < b.PID
	})
	if len(out) > n {
		out = out[:n]
	}
	return out
}
