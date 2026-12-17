//go:build linux

package main

import (
	"os"
	"path/filepath"
	"syscall"
	"unsafe"
)

// logToFile sends stderr (Go panics, GTK and WebKit warnings) to
// ~/.cache/PcTemp/pctemp.log when PC Temp wasn't started from a terminal,
// as from its menu entry or install.sh, which would otherwise lose them.
// The log is started afresh each run.
func logToFile() {
	// A terminal answers TCGETS; /dev/null, a pipe or a file doesn't.
	var t syscall.Termios
	if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, 2, syscall.TCGETS, uintptr(unsafe.Pointer(&t))); e == 0 {
		return
	}
	dir, err := os.UserCacheDir()
	if err != nil {
		return
	}
	dir = filepath.Join(dir, "PcTemp")
	if os.MkdirAll(dir, 0o755) != nil {
		return
	}
	f, err := os.Create(filepath.Join(dir, "pctemp.log"))
	if err != nil {
		return
	}
	_ = syscall.Dup3(int(f.Fd()), 2, 0)
}
