//go:build linux

package sensors

import (
	"context"
	"io/fs"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/disk"
	"github.com/shirou/gopsutil/v4/mem"
	"github.com/shirou/gopsutil/v4/net"
)

// UsesLHM is false on Linux: readings come from the kernel (sysfs) and, for
// NVIDIA cards, nvidia-smi.
const UsesLHM = false

// Run keeps shared up to date until ctx ends, calling changed after each
// refresh. port is LHM's and isn't used here.
func Run(ctx context.Context, shared *Shared, _ int, interval time.Duration, changed func()) {
	l := &local{sys: os.DirFS("/sys")}
	l.nvidiaSMI, _ = exec.LookPath("nvidia-smi")
	for {
		r := l.read(ctx)
		// Never nil: a missing sensor shows "--" rather than "LHM: no data".
		shared.set(&r)
		if changed != nil {
			changed()
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(interval):
		}
	}
}

// local holds what the next reading is compared with.
type local struct {
	sys       fs.FS
	nvidiaSMI string

	cpuBusy, cpuTotal float64
	netRecv           map[string]uint64
	netAt             time.Time
}

func (l *local) read(ctx context.Context) Readings {
	r := readSysfs(l.sys)
	if r.GPUTemp == nil && l.nvidiaSMI != "" {
		ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
		out, err := exec.CommandContext(ctx, l.nvidiaSMI,
			"--query-gpu=temperature.gpu,utilization.gpu", "--format=csv,noheader,nounits").Output()
		cancel()
		if err == nil {
			r.GPUTemp, r.GPULoad = parseNvidiaSMI(string(out))
		}
	}
	r.CPULoad = l.cpuLoad()
	if vm, err := mem.VirtualMemory(); err == nil {
		r.MemUsed = ptr(vm.UsedPercent)
	}
	if u, err := disk.Usage("/"); err == nil && u.Total > 0 {
		r.DiskFree = ptr(float64(u.Free) / (1 << 30))
		r.DiskUsed = ptr(u.UsedPercent)
	}
	r.NetDown = l.netDown()
	return r
}

// cpuLoad is the whole CPU's load since the last reading; nil the first time.
// It keeps its own counters rather than use cpu.Percent, whose saved state the
// dashboard's per-core sampling shares.
func (l *local) cpuLoad() *float64 {
	t, err := cpu.Times(false)
	if err != nil || len(t) == 0 {
		return nil
	}
	c := t[0]
	// Guest time is already counted in user time.
	total := c.User + c.Nice + c.System + c.Idle + c.Iowait + c.Irq + c.Softirq + c.Steal
	busy := total - c.Idle - c.Iowait
	dBusy, dTotal := busy-l.cpuBusy, total-l.cpuTotal
	first := l.cpuTotal == 0
	l.cpuBusy, l.cpuTotal = busy, total
	if first || dTotal <= 0 {
		return nil
	}
	return ptr(min(max(dBusy/dTotal*100, 0), 100))
}

// netDown is the download rate of the adapter that has received the most
// since boot (the main connection; a VPN would repeat its traffic), in bytes/s.
func (l *local) netDown() *float64 {
	stats, err := net.IOCounters(true)
	if err != nil {
		return nil
	}
	now := time.Now()
	cur := make(map[string]uint64, len(stats))
	best, most := "", uint64(0)
	for _, s := range stats {
		cur[s.Name] = s.BytesRecv
		if s.Name == "lo" || strings.HasPrefix(s.Name, "lo:") {
			continue
		}
		if t := s.BytesRecv + s.BytesSent; best == "" || t > most {
			best, most = s.Name, t
		}
	}
	prev, dt := l.netRecv, now.Sub(l.netAt).Seconds()
	l.netRecv, l.netAt = cur, now
	p, ok := prev[best]
	if best == "" || !ok || dt <= 0 || cur[best] < p {
		return nil
	}
	return ptr(float64(cur[best]-p) / dt)
}
