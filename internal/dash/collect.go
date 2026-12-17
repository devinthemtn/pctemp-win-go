package dash

import (
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/mem"
	"github.com/shirou/gopsutil/v4/net"
	"github.com/shirou/gopsutil/v4/process"
)

// TopN is how many processes the table gets.
const TopN = 60

// procEvery is how often the process list is refreshed: it opens every
// process, which costs more than the CPU and network counters.
const procEvery = 1900 * time.Millisecond

// Collector samples the OS and keeps the histories the dashboard draws.
type Collector struct {
	mu sync.Mutex

	cpuName  string
	memTotal uint64
	total    *Ring
	cores    []*Ring
	coreNow  []float64

	netName          string
	netPrev          map[string]IfCounters
	netAt            time.Time
	down, up         *Ring
	downNow, upNow   float64
	sumDown, sumUp   float64
	peakDown, peakUp float64

	procsOn  bool
	procAt   time.Time
	procPrev map[int32]float64
	names    map[int32]string
	procs    []Proc
}

// NewCollector reads what doesn't change (CPU model, RAM size) and primes the
// counters, so the first sample already has something to compare with.
func NewCollector() *Collector {
	c := &Collector{
		total:    NewRing(HistoryLen),
		down:     NewRing(HistoryLen),
		up:       NewRing(HistoryLen),
		procPrev: map[int32]float64{},
		names:    map[int32]string{},
	}
	if info, err := cpu.Info(); err == nil && len(info) > 0 {
		c.cpuName = strings.Join(strings.Fields(info[0].ModelName), " ")
	}
	if vm, err := mem.VirtualMemory(); err == nil {
		c.memTotal = vm.Total
	}
	_, _ = cpu.Percent(0, true)
	c.netPrev, c.netAt = readNet(), time.Now()
	return c
}

// SetProcesses turns the process list on or off; it is only worth its cost
// while the dashboard is on screen.
func (c *Collector) SetProcesses(on bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if on == c.procsOn {
		return
	}
	c.procsOn = on
	// Start afresh next time, rather than averaging over the time it was off.
	c.procPrev, c.procAt, c.procs = map[int32]float64{}, time.Time{}, nil
}

// Sample reads the counters once; call it about once a second.
func (c *Collector) Sample() {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := time.Now()
	c.sampleCPU()
	c.sampleNet(now)
	if c.procsOn && now.Sub(c.procAt) >= procEvery {
		c.sampleProcs(now)
	}
}

func (c *Collector) sampleCPU() {
	cores, err := cpu.Percent(0, true)
	if err != nil || len(cores) == 0 {
		return
	}
	if len(cores) != len(c.cores) {
		c.cores = make([]*Ring, len(cores))
		for i := range c.cores {
			c.cores[i] = NewRing(HistoryLen)
		}
	}
	sum := 0.0
	for i, v := range cores {
		c.cores[i].Push(v)
		sum += v
	}
	c.coreNow = cores
	c.total.Push(sum / float64(len(cores)))
}

func readNet() map[string]IfCounters {
	stats, err := net.IOCounters(true)
	if err != nil {
		return nil
	}
	out := make(map[string]IfCounters, len(stats))
	for _, s := range stats {
		out[s.Name] = IfCounters{Name: s.Name, Recv: s.BytesRecv, Sent: s.BytesSent}
	}
	return out
}

func (c *Collector) sampleNet(now time.Time) {
	cur := readNet()
	dt := now.Sub(c.netAt).Seconds()
	list := make([]IfCounters, 0, len(cur))
	for _, v := range cur {
		list = append(list, v)
	}
	down, up := 0.0, 0.0
	if i := PickInterface(list); i >= 0 {
		pick := list[i]
		c.netName = pick.Name
		if prev, ok := c.netPrev[pick.Name]; ok {
			down, up = Rate(prev.Recv, pick.Recv, dt), Rate(prev.Sent, pick.Sent, dt)
		}
	}
	c.netPrev, c.netAt = cur, now
	c.downNow, c.upNow = down, up
	c.sumDown += down * dt
	c.sumUp += up * dt
	c.peakDown, c.peakUp = max(c.peakDown, down), max(c.peakUp, up)
	c.down.Push(down)
	c.up.Push(up)
}

func (c *Collector) sampleProcs(now time.Time) {
	pids, err := process.Pids()
	if err != nil {
		return
	}
	dt := now.Sub(c.procAt).Seconds()
	first := c.procAt.IsZero()
	ncpu := max(len(c.coreNow), 1)
	seen := make(map[int32]float64, len(pids))
	list := make([]Proc, 0, len(pids))
	for _, pid := range pids {
		if pid == 0 {
			continue // the idle "process" is just the free CPU
		}
		p := &process.Process{Pid: pid}
		t, err := p.Times()
		if err != nil {
			continue // gone, or not ours to look at
		}
		secs := t.User + t.System
		seen[pid] = secs
		pr := Proc{PID: pid, Name: c.names[pid]}
		if pr.Name == "" {
			if n, err := p.Name(); err == nil && n != "" {
				pr.Name = n
			} else {
				pr.Name = fmt.Sprintf("pid %d", pid)
			}
			c.names[pid] = pr.Name
		}
		if prev, ok := c.procPrev[pid]; ok && !first {
			pr.CPU = ProcCPU(prev, secs, dt, ncpu)
		}
		if m, err := p.MemoryInfo(); err == nil {
			pr.Mem = m.RSS
			if c.memTotal > 0 {
				pr.MemPct = float64(m.RSS) / float64(c.memTotal) * 100
			}
		}
		pr.MemText = FormatBytes(float64(pr.Mem))
		list = append(list, pr)
	}
	for pid := range c.names {
		if _, ok := seen[pid]; !ok {
			delete(c.names, pid)
		}
	}
	c.procPrev, c.procAt = seen, now
	c.procs = Top(list, TopN)
}
