// Package sensors reads hardware readings from LibreHardwareMonitor's built-in
// web server (Options → Remote Web Server → Run), which serves /data.json.
package sensors

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Readings is everything the widget can show. A nil field means LHM has no
// such sensor on this PC.
type Readings struct {
	// °C
	CPUTemp, GPUTemp, DiskTemp *float64
	// Percent.
	CPULoad, GPULoad, MemUsed, DiskUsed, Battery *float64
	// GB free on the first drive LHM lists.
	DiskFree *float64
	// Bytes per second, busiest network adapter.
	NetDown *float64
	// The fastest fan, in RPM.
	FanRPM *float64
}

// Shared holds the latest readings; nil means LHM is not reachable.
type Shared struct {
	mu sync.Mutex
	r  *Readings
}

// NewShared starts with empty readings, so the first frame shows "--" rather
// than "LHM: no data" before the first fetch.
func NewShared() *Shared { return &Shared{r: &Readings{}} }

// Get returns a copy of the latest readings, or nil when LHM is unreachable.
func (s *Shared) Get() *Readings {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.r == nil {
		return nil
	}
	c := *s.r
	return &c
}

func (s *Shared) set(r *Readings) {
	s.mu.Lock()
	s.r = r
	s.mu.Unlock()
}

type sensor struct {
	name       string
	identifier string
	// LHM's sensor type: Temperature, Load, Data, Throughput, Level, ...
	kind string
	// Data in GB and Throughput in bytes/s, whatever unit LHM used.
	value float64
}

func (s sensor) is(kind string) bool {
	return s.kind == kind || strings.Contains(s.identifier, "/"+strings.ToLower(kind)+"/")
}

var cpuPreferred = []string{"CPU Package", "Core (Tctl/Tdie)", "Core (Tctl)", "Core Max", "CPU Core"}

func isCPU(id string) bool {
	return strings.HasPrefix(id, "/intelcpu/") || strings.HasPrefix(id, "/amdcpu/") || strings.HasPrefix(id, "/cpu/")
}

// isGPU matches /gpu-nvidia/0, /gpu-amd/0, /gpu-intel-integrated/...
func isGPU(id string) bool { return strings.HasPrefix(id, "/gpu-") }

func isDisk(id string) bool {
	for _, p := range []string{"/nvme/", "/hdd/", "/ssd/", "/ata/", "/storage/"} {
		if strings.HasPrefix(id, p) {
			return true
		}
	}
	return false
}

func isRAM(id string) bool     { return strings.HasPrefix(id, "/ram/") }
func isBattery(id string) bool { return strings.HasPrefix(id, "/battery/") }

// device turns "/nvme/0/data/31" into "/nvme/0/".
func device(id string) string {
	parts := strings.Split(id, "/")
	at := func(i int) string {
		if i < len(parts) {
			return parts[i]
		}
		return ""
	}
	return "/" + at(1) + "/" + at(2) + "/"
}

func ptr(v float64) *float64 { return &v }

func pick(sensors []sensor) Readings {
	find := func(kind string, id func(string) bool, names ...string) *float64 {
		for _, want := range names {
			for _, s := range sensors {
				if s.is(kind) && id(s.identifier) && s.name == want {
					return ptr(s.value)
				}
			}
		}
		return nil
	}
	temps := func(id func(string) bool) []sensor {
		var out []sensor
		for _, s := range sensors {
			if s.is("Temperature") && id(s.identifier) && s.value > 0 {
				out = append(out, s)
			}
		}
		return out
	}

	var r Readings

	cpuTemps := temps(isCPU)
cpu:
	for _, want := range cpuPreferred {
		for _, s := range cpuTemps {
			if s.name == want {
				r.CPUTemp = ptr(s.value)
				break cpu
			}
		}
	}
	if r.CPUTemp == nil {
		for _, s := range cpuTemps {
			if r.CPUTemp == nil || s.value > *r.CPUTemp {
				r.CPUTemp = ptr(s.value)
			}
		}
	}

	gpuTemps := temps(isGPU)
	for _, s := range gpuTemps {
		if s.name == "GPU Core" {
			r.GPUTemp = ptr(s.value)
			break
		}
	}
	if r.GPUTemp == nil && len(gpuTemps) > 0 {
		r.GPUTemp = ptr(gpuTemps[0].value)
	}

	// Disk: the first drive LHM lists that reports its free space.
	dev := ""
	for _, s := range sensors {
		if s.is("Data") && isDisk(s.identifier) && s.name == "Free Space" {
			r.DiskFree = ptr(s.value)
			dev = device(s.identifier)
			break
		}
	}
	onDisk := func(s sensor) bool { return dev == "" || strings.HasPrefix(s.identifier, dev) }
	var diskTotal *float64
	for _, s := range sensors {
		if onDisk(s) && s.is("Data") && s.name == "Total Space" {
			diskTotal = ptr(s.value)
			break
		}
	}
	if r.DiskFree != nil && diskTotal != nil && *diskTotal > 0 {
		r.DiskUsed = ptr((1 - *r.DiskFree / *diskTotal) * 100)
	} else {
		for _, s := range sensors {
			if onDisk(s) && s.is("Load") && isDisk(s.identifier) && s.name == "Used Space" {
				r.DiskUsed = ptr(s.value)
				break
			}
		}
	}
	var diskTemps []sensor
	for _, s := range temps(isDisk) {
		if onDisk(s) && !strings.Contains(s.name, "Warning") && !strings.Contains(s.name, "Critical") {
			diskTemps = append(diskTemps, s)
		}
	}
	for _, s := range diskTemps {
		if s.name == "Composite Temperature" || s.name == "Temperature" {
			r.DiskTemp = ptr(s.value)
			break
		}
	}
	if r.DiskTemp == nil && len(diskTemps) > 0 {
		r.DiskTemp = ptr(diskTemps[0].value)
	}

	r.CPULoad = find("Load", isCPU, "CPU Total")
	// Dedicated GPUs report "GPU Core"; Intel integrated graphics only has D3D engines.
	r.GPULoad = find("Load", isGPU, "GPU Core", "D3D 3D")
	r.MemUsed = find("Load", isRAM, "Memory")
	r.Battery = find("Level", isBattery, "Charge Level")
	// Busiest adapter, not the sum (a VPN repeats the Wi-Fi traffic).
	for _, s := range sensors {
		if s.is("Throughput") && strings.HasPrefix(s.identifier, "/nic/") && s.name == "Download Speed" {
			if r.NetDown == nil || s.value > *r.NetDown {
				r.NetDown = ptr(s.value)
			}
		}
	}
	for _, s := range sensors {
		if s.is("Fan") && s.value > 0 && (r.FanRPM == nil || s.value > *r.FanRPM) {
			r.FanRPM = ptr(s.value)
		}
	}
	return r
}

// parseValue splits strings like "45.3 °C", "45,3 °C", "864.2 KB/s" or "45.3"
// into number and unit. JSON numbers are accepted too.
func parseValue(v any) (float64, string, bool) {
	switch v := v.(type) {
	case float64:
		return v, "", true
	case string:
		s := strings.TrimSpace(v)
		end := strings.IndexFunc(s, func(c rune) bool {
			return !(c >= '0' && c <= '9' || c == '.' || c == ',' || c == '-')
		})
		if end < 0 {
			end = len(s)
		}
		n, err := strconv.ParseFloat(strings.ReplaceAll(s[:end], ",", "."), 64)
		if err != nil {
			return 0, "", false
		}
		return n, strings.TrimSpace(s[end:]), true
	}
	return 0, "", false
}

// normalize brings Data to GB and Throughput to bytes/s.
func normalize(value float64, unit string) float64 {
	const k = 1024.0
	switch unit {
	case "KB":
		return value / k / k
	case "MB":
		return value / k
	case "TB":
		return value * k
	case "KB/s":
		return value * k
	case "MB/s":
		return value * k * k
	case "GB/s":
		return value * k * k * k
	}
	return value
}

// collect walks LHM's sensor tree collecting every sensor with a value.
func collect(node map[string]any, out *[]sensor) {
	if id, ok := node["SensorId"].(string); ok {
		value, unit, ok := parseValue(node["RawValue"])
		if !ok {
			value, unit, ok = parseValue(node["Value"])
		}
		name, _ := node["Text"].(string)
		kind, _ := node["Type"].(string)
		// "Distance to TjMax" is reported as a temperature but is headroom, not a reading.
		if ok && !strings.Contains(name, "Distance to TjMax") {
			*out = append(*out, sensor{name: name, identifier: id, kind: kind, value: normalize(value, unit)})
		}
	}
	if children, ok := node["Children"].([]any); ok {
		for _, c := range children {
			if m, ok := c.(map[string]any); ok {
				collect(m, out)
			}
		}
	}
}

// Parse turns LHM's data.json into readings; nil if it holds no sensors.
func Parse(body []byte) *Readings {
	var root map[string]any
	if json.Unmarshal(body, &root) != nil {
		return nil
	}
	var sensors []sensor
	collect(root, &sensors)
	if len(sensors) == 0 {
		return nil
	}
	r := pick(sensors)
	return &r
}

var client = &http.Client{Timeout: 4 * time.Second}

func fetch(ctx context.Context, port int) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("http://127.0.0.1:%d/data.json", port), nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 16<<20))
}

// Poll refreshes shared every interval until ctx ends, calling changed after
// each refresh.
func Poll(ctx context.Context, shared *Shared, port int, interval time.Duration, changed func()) {
	for {
		var r *Readings
		if body, err := fetch(ctx, port); err == nil {
			r = Parse(body)
		}
		shared.set(r)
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
