// Package lhm finds and starts LibreHardwareMonitor.
package lhm

import (
	"os"
	"path/filepath"
	"strings"
)

// Exe is LibreHardwareMonitor's program name.
const Exe = "LibreHardwareMonitor.exe"

func isFile(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.Mode().IsRegular()
}

// Candidates are the usual places LHM ends up in, saved path first.
func Candidates(saved, exeDir string, env func(string) string) []string {
	var out []string
	if saved = strings.TrimSpace(saved); saved != "" {
		out = append(out, saved)
	}
	if exeDir != "" {
		out = append(out, filepath.Join(exeDir, Exe), filepath.Join(exeDir, "LibreHardwareMonitor", Exe))
	}
	for _, v := range []string{"ProgramFiles", "ProgramFiles(x86)", "LOCALAPPDATA"} {
		if base := env(v); base != "" {
			out = append(out,
				filepath.Join(base, "LibreHardwareMonitor", Exe),
				filepath.Join(base, "Programs", "LibreHardwareMonitor", Exe))
		}
	}
	return out
}

// Find looks in the saved path, next to this program, under Program Files and
// %LOCALAPPDATA%\Programs, then in winget's package folder.
func Find(saved string) (string, bool) {
	exeDir := ""
	if exe, err := os.Executable(); err == nil {
		exeDir = filepath.Dir(exe)
	}
	for _, p := range Candidates(saved, exeDir, os.Getenv) {
		if isFile(p) {
			return p, true
		}
	}
	// winget: %LOCALAPPDATA%\Microsoft\WinGet\Packages\LibreHardwareMonitor.LibreHardwareMonitor_*\
	local := os.Getenv("LOCALAPPDATA")
	if local == "" {
		return "", false
	}
	packages := filepath.Join(local, "Microsoft", "WinGet", "Packages")
	entries, _ := os.ReadDir(packages)
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "LibreHardwareMonitor") {
			if p := filepath.Join(packages, e.Name(), Exe); isFile(p) {
				return p, true
			}
		}
	}
	return "", false
}
