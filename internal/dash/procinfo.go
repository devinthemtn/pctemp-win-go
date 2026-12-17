package dash

import (
	"errors"
	"fmt"
	"os"
	"runtime"
	"strings"
	"time"

	"github.com/shirou/gopsutil/v4/process"
)

// ProcInfo is the detail shown for the process picked in the table. Fields
// the OS won't tell us (another user's process, say) are left empty.
type ProcInfo struct {
	PID     int32  `json:"pid"`
	Name    string `json:"name"`
	Exe     string `json:"exe"`
	Cmdline string `json:"cmdline"`
	User    string `json:"user"`
	// Parent is "name (pid)", or empty.
	Parent  string `json:"parent"`
	Threads int32  `json:"threads"`
	// Started is when the process began, and Uptime how long ago that was.
	Started string `json:"started"`
	Uptime  string `json:"uptime"`
	// Killable is false for this app and the system's own processes.
	Killable bool `json:"killable"`
	// Gone is set when the process no longer exists.
	Gone bool `json:"gone"`
}

// Info looks up one process's detail.
func Info(pid int32) ProcInfo {
	info := ProcInfo{PID: pid, Killable: Killable(pid)}
	p, err := process.NewProcess(pid)
	if err != nil {
		info.Gone = true
		info.Killable = false
		return info
	}
	info.Name, _ = p.Name()
	info.Exe, _ = p.Exe()
	info.Cmdline, _ = p.Cmdline()
	info.User, _ = p.Username()
	info.Threads, _ = p.NumThreads()
	if ppid, err := p.Ppid(); err == nil && ppid > 0 {
		name := ""
		if pp, err := process.NewProcess(ppid); err == nil {
			name, _ = pp.Name()
		}
		if name == "" {
			info.Parent = fmt.Sprintf("pid %d", ppid)
		} else {
			info.Parent = fmt.Sprintf("%s (%d)", name, ppid)
		}
	}
	if ms, err := p.CreateTime(); err == nil && ms > 0 {
		t := time.UnixMilli(ms)
		info.Started = t.Format("Jan 2 15:04:05")
		info.Uptime = FormatDuration(time.Since(t))
	}
	return info
}

// Killable says whether the dashboard offers to end a process: not this app,
// and not the system's own (PIDs 0 and 4 on Windows, init's 1 elsewhere).
func Killable(pid int32) bool {
	lowest := int32(2)
	if runtime.GOOS == "windows" {
		lowest = 5
	}
	return pid >= lowest && int(pid) != os.Getpid()
}

// ErrNotKillable is returned for a process Killable refuses.
var ErrNotKillable = errors.New("this process can't be ended from here")

// Kill ends a process at once, as Task Manager's End task does.
func Kill(pid int32) error {
	if !Killable(pid) {
		return ErrNotKillable
	}
	p, err := process.NewProcess(pid)
	if err != nil {
		return errors.New("the process has already exited")
	}
	if err := p.Kill(); err != nil {
		if errors.Is(err, os.ErrPermission) || strings.Contains(strings.ToLower(err.Error()), "access is denied") {
			if runtime.GOOS == "windows" {
				return errors.New("access denied: run PC Temp as administrator to end this process")
			}
			return errors.New("permission denied: it belongs to another user; run PC Temp as root to end it")
		}
		return err
	}
	return nil
}

// FormatDuration gives a duration as "3d 4h", "2h 5m", "4m 10s" or "12s".
func FormatDuration(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	s := int64(d / time.Second)
	days, h, m := s/86400, s%86400/3600, s%3600/60
	switch {
	case days > 0:
		return fmt.Sprintf("%dd %dh", days, h)
	case h > 0:
		return fmt.Sprintf("%dh %dm", h, m)
	case m > 0:
		return fmt.Sprintf("%dm %ds", m, s%60)
	}
	return fmt.Sprintf("%ds", s)
}
