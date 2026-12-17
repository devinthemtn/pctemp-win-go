package sensors

import (
	"testing"
	"testing/fstest"
)

func file(s string) *fstest.MapFile { return &fstest.MapFile{Data: []byte(s + "\n")} }

func val(p *float64) any {
	if p == nil {
		return nil
	}
	return *p
}

func TestReadSysfsAMD(t *testing.T) {
	fsys := fstest.MapFS{
		// Board sensor listed first: must not win over k10temp's Tctl.
		"class/hwmon/hwmon0/name":        file("acpitz"),
		"class/hwmon/hwmon0/temp1_input": file("27800"),
		"class/hwmon/hwmon1/name":        file("k10temp"),
		"class/hwmon/hwmon1/temp1_input": file("61250"),
		"class/hwmon/hwmon1/temp1_label": file("Tctl"),
		"class/hwmon/hwmon1/temp3_input": file("70000"),
		"class/hwmon/hwmon1/temp3_label": file("Tccd1"),
		"class/hwmon/hwmon2/name":        file("nvme"),
		"class/hwmon/hwmon2/temp1_input": file("38850"),
		"class/hwmon/hwmon2/temp1_label": file("Composite"),
		"class/hwmon/hwmon2/temp2_input": file("44850"),
		"class/hwmon/hwmon2/temp2_label": file("Sensor 1"),
		"class/hwmon/hwmon3/name":        file("amdgpu"),
		"class/hwmon/hwmon3/temp1_input": file("52000"),
		"class/hwmon/hwmon3/temp1_label": file("edge"),
		"class/hwmon/hwmon3/temp2_input": file("60000"),
		"class/hwmon/hwmon3/temp2_label": file("junction"),
		// An unplugged sensor reads 0 and is ignored.
		"class/hwmon/hwmon3/temp3_input":              file("0"),
		"class/drm/card1/device/gpu_busy_percent":     file("37"),
		"class/drm/card1-DP-1/status":                 file("connected"),
		"class/power_supply/hidpp_battery_0/type":     file("Battery"),
		"class/power_supply/hidpp_battery_0/scope":    file("Device"),
		"class/power_supply/hidpp_battery_0/capacity": file("5"),
		"class/power_supply/BAT0/type":                file("Battery"),
		"class/power_supply/BAT0/capacity":            file("88"),
		"class/power_supply/AC/type":                  file("Mains"),
	}
	r := readSysfs(fsys)
	for name, c := range map[string][2]any{
		"CPUTemp":  {val(r.CPUTemp), 61.25},
		"DiskTemp": {val(r.DiskTemp), 38.85},
		"GPUTemp":  {val(r.GPUTemp), 52.0},
		"GPULoad":  {val(r.GPULoad), 37.0},
		"Battery":  {val(r.Battery), 88.0},
	} {
		if c[0] != c[1] {
			t.Errorf("%s = %v, want %v", name, c[0], c[1])
		}
	}
}

func TestReadSysfsIntel(t *testing.T) {
	fsys := fstest.MapFS{
		"class/hwmon/hwmon4/name":        file("coretemp"),
		"class/hwmon/hwmon4/temp2_input": file("48000"),
		"class/hwmon/hwmon4/temp2_label": file("Core 0"),
		"class/hwmon/hwmon4/temp1_input": file("55000"),
		"class/hwmon/hwmon4/temp1_label": file("Package id 0"),
		"class/hwmon/hwmon5/name":        file("drivetemp"),
		"class/hwmon/hwmon5/temp1_input": file("33000"),
	}
	r := readSysfs(fsys)
	if val(r.CPUTemp) != 55.0 || val(r.DiskTemp) != 33.0 {
		t.Errorf("CPU %v disk %v, want 55 and 33", val(r.CPUTemp), val(r.DiskTemp))
	}
	if r.GPUTemp != nil || r.GPULoad != nil || r.Battery != nil {
		t.Errorf("no GPU or battery expected: %+v", r)
	}
}

func TestReadSysfsFallbacks(t *testing.T) {
	// A Raspberry Pi: only cpu_thermal, unlabelled; the hottest is taken.
	fsys := fstest.MapFS{
		"class/hwmon/hwmon0/name":        file("cpu_thermal"),
		"class/hwmon/hwmon0/temp1_input": file("47236"),
		"class/hwmon/hwmon0/temp2_input": file("49000"),
	}
	if r := readSysfs(fsys); val(r.CPUTemp) != 49.0 {
		t.Errorf("CPUTemp = %v, want 49", val(r.CPUTemp))
	}
	// Nothing at all (as in WSL or a container).
	if r := readSysfs(fstest.MapFS{}); r != (Readings{}) {
		t.Errorf("empty sysfs gave %+v", r)
	}
}

func TestParseNvidiaSMI(t *testing.T) {
	temp, load := parseNvidiaSMI("45, 12\n50, 3\n")
	if val(temp) != 45.0 || val(load) != 12.0 {
		t.Errorf("got %v %v, want 45 12", val(temp), val(load))
	}
	temp, load = parseNvidiaSMI("61, [N/A]")
	if val(temp) != 61.0 || load != nil {
		t.Errorf("got %v %v, want 61 nil", val(temp), val(load))
	}
	if temp, load = parseNvidiaSMI(""); temp != nil || load != nil {
		t.Errorf("empty output gave %v %v", temp, load)
	}
}

func TestFanRPM(t *testing.T) {
	fsys := fstest.MapFS{
		"class/hwmon/hwmon0/name":       file("nct6798"),
		"class/hwmon/hwmon0/fan1_input": file("0"), // header with nothing plugged in
		"class/hwmon/hwmon0/fan2_input": file("1180"),
		"class/hwmon/hwmon1/name":       file("amdgpu"),
		"class/hwmon/hwmon1/fan1_input": file("1650"),
		"class/hwmon/hwmon1/fan1_max":   file("3500"),
	}
	if got := readSysfs(fsys).FanRPM; got == nil || *got != 1650 {
		t.Errorf("fan = %v, want 1650", val(got))
	}
	stopped := fstest.MapFS{
		"class/hwmon/hwmon0/name":       file("nct6798"),
		"class/hwmon/hwmon0/fan1_input": file("0"),
	}
	if got := fanRPM(stopped); got != nil {
		t.Errorf("stopped fan = %v, want none", *got)
	}
}
