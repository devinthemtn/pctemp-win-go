package lhm

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCandidatesOrder(t *testing.T) {
	env := map[string]string{"ProgramFiles": "/pf", "LOCALAPPDATA": "/local"}
	got := Candidates(" /saved/LHM.exe\n", "/app", func(k string) string { return env[k] })
	want := []string{
		"/saved/LHM.exe",
		filepath.Join("/app", Exe),
		filepath.Join("/app", "LibreHardwareMonitor", Exe),
		filepath.Join("/pf", "LibreHardwareMonitor", Exe),
		filepath.Join("/pf", "Programs", "LibreHardwareMonitor", Exe),
		filepath.Join("/local", "LibreHardwareMonitor", Exe),
		filepath.Join("/local", "Programs", "LibreHardwareMonitor", Exe),
	}
	if len(got) != len(want) {
		t.Fatalf("got %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("[%d] = %s, want %s", i, got[i], want[i])
		}
	}
}

func TestFindsWingetPackage(t *testing.T) {
	local := t.TempDir()
	t.Setenv("LOCALAPPDATA", local)
	t.Setenv("ProgramFiles", "")
	t.Setenv("ProgramFiles(x86)", "")
	if _, ok := Find(""); ok {
		t.Fatal("found something in an empty folder")
	}
	dir := filepath.Join(local, "Microsoft", "WinGet", "Packages", "LibreHardwareMonitor.LibreHardwareMonitor_abc")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(dir, Exe)
	if err := os.WriteFile(exe, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if got, ok := Find(""); !ok || got != exe {
		t.Errorf("Find = %q %v", got, ok)
	}
}
