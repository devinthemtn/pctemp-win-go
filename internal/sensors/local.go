package sensors

// Reading the Linux kernel's own sensors from sysfs. This file has no build
// tag so its tests run anywhere: it reads from an fs.FS rooted at /sys, which
// the tests replace with a made-up tree. run_linux.go adds what needs the live
// system (CPU load, memory, disk, network, nvidia-smi).

import (
	"io/fs"
	"path"
	"sort"
	"strconv"
	"strings"
)

// hwTemp is one hwmon temperature: the chip's driver name, the sensor's
// label (empty if it has none) and the reading in °C.
type hwTemp struct {
	chip, label string
	celsius     float64
}

func readTrim(fsys fs.FS, name string) string {
	b, err := fs.ReadFile(fsys, name)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

func readNum(fsys fs.FS, name string) (float64, bool) {
	v, err := strconv.ParseFloat(readTrim(fsys, name), 64)
	return v, err == nil
}

// sortedDir lists a directory's entry names in order, so the first of several
// chips is always the same one.
func sortedDir(fsys fs.FS, dir string) []string {
	entries, err := fs.ReadDir(fsys, dir)
	if err != nil {
		return nil
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, e.Name())
	}
	sort.Strings(names)
	return names
}

// hwmonTemps reads every temperature under class/hwmon. Entries there are
// symlinks, so names are read rather than trusting IsDir.
func hwmonTemps(fsys fs.FS) []hwTemp {
	var out []hwTemp
	for _, mon := range sortedDir(fsys, "class/hwmon") {
		dir := path.Join("class/hwmon", mon)
		chip := readTrim(fsys, path.Join(dir, "name"))
		if chip == "" {
			continue
		}
		for _, f := range sortedDir(fsys, dir) {
			if !strings.HasPrefix(f, "temp") || !strings.HasSuffix(f, "_input") {
				continue
			}
			milli, ok := readNum(fsys, path.Join(dir, f))
			c := milli / 1000
			// Unplugged or absent sensors read 0 or nonsense.
			if !ok || c <= 0 || c > 150 {
				continue
			}
			label := readTrim(fsys, path.Join(dir, strings.TrimSuffix(f, "_input")+"_label"))
			out = append(out, hwTemp{chip: chip, label: label, celsius: c})
		}
	}
	return out
}

// tempRule picks a reading from one chip: the first wanted label it has, or,
// with no labels given, its hottest sensor.
type tempRule struct {
	chip   string
	labels []string
}

func pickTemp(temps []hwTemp, rules ...tempRule) *float64 {
	for _, r := range rules {
		var best *float64
		for _, want := range r.labels {
			for _, t := range temps {
				if t.chip == r.chip && strings.EqualFold(t.label, want) {
					return ptr(t.celsius)
				}
			}
		}
		if len(r.labels) > 0 {
			continue
		}
		for _, t := range temps {
			if t.chip == r.chip && (best == nil || t.celsius > *best) {
				best = ptr(t.celsius)
			}
		}
		if best != nil {
			return best
		}
	}
	return nil
}

var (
	// AMD (k10temp, or the zenpower module), then Intel (coretemp), then ARM
	// boards and, last, the ACPI thermal zone, which is often the board.
	cpuRules = []tempRule{
		{"k10temp", []string{"Tctl", "Tdie"}},
		{"zenpower", []string{"Tdie", "Tctl"}},
		{"coretemp", []string{"Package id 0"}},
		{"k10temp", nil}, {"zenpower", nil}, {"coretemp", nil},
		{"cpu_thermal", nil}, {"soc_thermal", nil}, {"acpitz", nil},
	}
	// NVMe drives report "Composite"; SATA drives need the drivetemp module.
	diskRules = []tempRule{{"nvme", []string{"Composite"}}, {"nvme", nil}, {"drivetemp", nil}}
	// NVIDIA's own driver has no hwmon; that comes from nvidia-smi.
	gpuRules = []tempRule{{"amdgpu", []string{"edge"}}, {"amdgpu", nil}, {"radeon", nil}, {"nouveau", nil}}
)

// gpuBusy is the first GPU's load from sysfs (amdgpu has it), or nil.
func gpuBusy(fsys fs.FS) *float64 {
	for _, card := range sortedDir(fsys, "class/drm") {
		// card0-DP-1 and the like are the card's outputs.
		if !strings.HasPrefix(card, "card") || strings.Contains(card, "-") {
			continue
		}
		if v, ok := readNum(fsys, path.Join("class/drm", card, "device/gpu_busy_percent")); ok {
			return ptr(v)
		}
	}
	return nil
}

// battery is the system battery's charge, or nil. A mouse's or headset's
// battery has scope "Device" and is skipped.
func battery(fsys fs.FS) *float64 {
	for _, ps := range sortedDir(fsys, "class/power_supply") {
		dir := path.Join("class/power_supply", ps)
		if readTrim(fsys, path.Join(dir, "type")) != "Battery" || readTrim(fsys, path.Join(dir, "scope")) == "Device" {
			continue
		}
		if v, ok := readNum(fsys, path.Join(dir, "capacity")); ok {
			return ptr(v)
		}
	}
	return nil
}

// readSysfs fills the readings sysfs has: CPU, disk and GPU temperatures, GPU
// load (AMD) and battery.
func readSysfs(fsys fs.FS) Readings {
	temps := hwmonTemps(fsys)
	return Readings{
		CPUTemp:  pickTemp(temps, cpuRules...),
		DiskTemp: pickTemp(temps, diskRules...),
		GPUTemp:  pickTemp(temps, gpuRules...),
		GPULoad:  gpuBusy(fsys),
		Battery:  battery(fsys),
		FanRPM:   fanRPM(fsys),
	}
}

// fanRPM is the fastest fan any hwmon chip reports, nil if none spins or
// none is exposed (many laptops).
func fanRPM(fsys fs.FS) *float64 {
	var best *float64
	for _, mon := range sortedDir(fsys, "class/hwmon") {
		dir := path.Join("class/hwmon", mon)
		for _, f := range sortedDir(fsys, dir) {
			if !strings.HasPrefix(f, "fan") || !strings.HasSuffix(f, "_input") {
				continue
			}
			if rpm, ok := readNum(fsys, path.Join(dir, f)); ok && rpm > 0 && (best == nil || rpm > *best) {
				best = ptr(rpm)
			}
		}
	}
	return best
}

// parseNvidiaSMI reads the first GPU's temperature and load from
// `nvidia-smi --query-gpu=temperature.gpu,utilization.gpu --format=csv,noheader,nounits`,
// for example "45, 12". A field nvidia-smi can't fill ("[N/A]") gives nil.
func parseNvidiaSMI(out string) (temp, load *float64) {
	line, _, _ := strings.Cut(strings.TrimSpace(out), "\n")
	fields := strings.Split(line, ",")
	num := func(i int) *float64 {
		if i >= len(fields) {
			return nil
		}
		v, err := strconv.ParseFloat(strings.TrimSpace(fields[i]), 64)
		if err != nil {
			return nil
		}
		return ptr(v)
	}
	return num(0), num(1)
}
