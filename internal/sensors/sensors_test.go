package sensors

import (
	"math"
	"strings"
	"testing"
)

// s builds a sensor, taking its kind from the identifier like LHM does.
func s(name, id string, value float64) sensor {
	parts := strings.Split(id, "/")
	kind := parts[len(parts)-2]
	kind = strings.ToUpper(kind[:1]) + kind[1:]
	return sensor{name: name, identifier: id, kind: kind, value: value}
}

func eq(t *testing.T, what string, got *float64, want float64) {
	t.Helper()
	if got == nil || math.Abs(*got-want) > 0.01 {
		t.Errorf("%s = %v, want %v", what, show(got), want)
	}
}

func none(t *testing.T, what string, got *float64) {
	t.Helper()
	if got != nil {
		t.Errorf("%s = %v, want none", what, *got)
	}
}

func show(p *float64) any {
	if p == nil {
		return "none"
	}
	return *p
}

func TestPrefersPackageAndGPUCore(t *testing.T) {
	r := pick([]sensor{
		s("CPU Core #1", "/intelcpu/0/temperature/0", 60),
		s("CPU Package", "/intelcpu/0/temperature/8", 55),
		s("GPU Hot Spot", "/gpu-nvidia/0/temperature/2", 70),
		s("GPU Core", "/gpu-nvidia/0/temperature/0", 48),
		s("Temperature #1", "/lpc/nct6798d/0/temperature/0", 35),
	})
	eq(t, "cpu", r.CPUTemp, 55)
	eq(t, "gpu", r.GPUTemp, 48)
}

func TestAMDTctlAndFallbackMax(t *testing.T) {
	r := pick([]sensor{s("Core (Tctl/Tdie)", "/amdcpu/0/temperature/2", 66)})
	eq(t, "cpu", r.CPUTemp, 66)
	none(t, "gpu", r.GPUTemp)

	r = pick([]sensor{
		s("Weird A", "/amdcpu/0/temperature/0", 40),
		s("Weird B", "/amdcpu/0/temperature/1", 52),
	})
	eq(t, "cpu", r.CPUTemp, 52)
}

func TestLoadsMemoryBatteryNetwork(t *testing.T) {
	r := pick([]sensor{
		s("CPU Core Max", "/intelcpu/0/load/1", 42.7),
		s("CPU Total", "/intelcpu/0/load/0", 8.5),
		s("Memory", "/vram/load/1", 72.6),
		s("Memory", "/ram/load/0", 77.3),
		s("D3D 3D", "/gpu-intel-integrated/x/load/7", 7.2),
		s("Charge Level", "/battery/Primary_1/level/0", 30.1),
		s("Download Speed", "/nic/a/throughput/8", 775_743),
		s("Download Speed", "/nic/b/throughput/8", 796_949),
	})
	eq(t, "cpu load", r.CPULoad, 8.5)
	eq(t, "mem", r.MemUsed, 77.3)
	eq(t, "gpu load", r.GPULoad, 7.2)
	eq(t, "battery", r.Battery, 30.1)
	// Busiest adapter, not the sum.
	eq(t, "net", r.NetDown, 796_949)
}

func TestFirstDiskSpaceAndTemperature(t *testing.T) {
	r := pick([]sensor{
		s("Composite Temperature", "/nvme/0/temperature/0", 43),
		s("Warning Temperature", "/nvme/0/temperature/10", 84),
		s("Free Space", "/nvme/0/data/31", 34),
		s("Total Space", "/nvme/0/data/32", 512),
		s("Free Space", "/hdd/1/data/31", 900),
		s("Total Space", "/hdd/1/data/32", 1000),
	})
	eq(t, "free", r.DiskFree, 34)
	eq(t, "used", r.DiskUsed, 93.36)
	eq(t, "disk temp", r.DiskTemp, 43)
}

func TestUnitsAreNormalized(t *testing.T) {
	for _, c := range []struct {
		v    float64
		unit string
		want float64
	}{{2, "TB", 2048}, {512, "MB", 0.5}, {2, "KB/s", 2048}, {5, "B/s", 5}} {
		if got := normalize(c.v, c.unit); got != c.want {
			t.Errorf("normalize(%v, %q) = %v, want %v", c.v, c.unit, got, c.want)
		}
	}
	if v, u, ok := parseValue("864,5 KB/s"); !ok || v != 864.5 || u != "KB/s" {
		t.Errorf("parseValue comma = %v %q %v", v, u, ok)
	}
	if v, u, ok := parseValue("12"); !ok || v != 12 || u != "" {
		t.Errorf("parseValue plain = %v %q %v", v, u, ok)
	}
	if _, _, ok := parseValue("n/a"); ok {
		t.Error("parseValue accepted n/a")
	}
}

func TestParsesLHMTree(t *testing.T) {
	body := `{"id":0,"Text":"Sensor","Children":[{"id":1,"Text":"PC","Children":[
        {"id":2,"Text":"AMD Ryzen 7","Children":[{"id":3,"Text":"Temperatures","Children":[
            {"id":4,"Text":"Core (Tctl/Tdie)","Value":"61,5 °C","SensorId":"/amdcpu/0/temperature/2","Type":"Temperature","Children":[]}
        ]},{"id":5,"Text":"Load","Children":[
            {"id":6,"Text":"CPU Total","Value":"12.0 %","SensorId":"/amdcpu/0/load/0","Type":"Load","Children":[]}
        ]}]},
        {"id":7,"Text":"NVIDIA RTX","Children":[{"id":8,"Text":"Temperatures","Children":[
            {"id":9,"Text":"GPU Core","Value":"44.0 °C","SensorId":"/gpu-nvidia/0/temperature/0","Type":"Temperature","Children":[]}
        ]}]},
        {"id":10,"Text":"Wi-Fi","Children":[
            {"id":11,"Text":"Download Speed","Value":"778.3 KB/s","RawValue":"796949.4 B/s","SensorId":"/nic/x/throughput/8","Type":"Throughput","Children":[]}
        ]}
    ]}]}`
	r := Parse([]byte(body))
	if r == nil {
		t.Fatal("no readings")
	}
	eq(t, "cpu", r.CPUTemp, 61.5)
	eq(t, "gpu", r.GPUTemp, 44)
	eq(t, "cpu load", r.CPULoad, 12)
	if math.Abs(*r.NetDown-796_949.4) > 1 {
		t.Errorf("net = %v", *r.NetDown)
	}
}

func TestIgnoresTjMaxDistanceAndHandlesIGPUWithoutTemp(t *testing.T) {
	body := `{"Text":"Sensor","Children":[
        {"Text":"P-Core #1 Distance to TjMax","RawValue":"90.0 °C","SensorId":"/intelcpu/0/temperature/20","Type":"Temperature","Children":[]},
        {"Text":"P-Core #1","RawValue":"58.0 °C","SensorId":"/intelcpu/0/temperature/10","Type":"Temperature","Children":[]},
        {"Text":"GPU Core","RawValue":"800.0 MHz","SensorId":"/gpu-intel-integrated/x/clock/0","Type":"Clock","Children":[]}
    ]}`
	r := Parse([]byte(body))
	if r == nil {
		t.Fatal("no readings")
	}
	eq(t, "cpu", r.CPUTemp, 58)
	none(t, "gpu", r.GPUTemp)
}

func TestNotJSONOrEmptyIsNoData(t *testing.T) {
	if Parse([]byte("nope")) != nil || Parse([]byte(`{"Text":"Sensor","Children":[]}`)) != nil {
		t.Error("expected nil")
	}
}

func TestFastestFan(t *testing.T) {
	r := pick([]sensor{
		s("Fan #1", "/lpc/nct6798d/0/fan/0", 0),
		s("Fan #2", "/lpc/nct6798d/0/fan/1", 1123),
		s("GPU Fan", "/gpu-nvidia/0/fan/1", 1480),
		s("GPU Fan", "/gpu-nvidia/0/control/0", 40),
	})
	eq(t, "fan", r.FanRPM, 1480)
	none(t, "no fans", pick([]sensor{s("CPU Total", "/intelcpu/0/load/0", 8.5)}).FanRPM)
}
