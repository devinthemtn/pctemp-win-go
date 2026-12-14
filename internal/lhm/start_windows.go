package lhm

import (
	"errors"
	"path/filepath"

	"golang.org/x/sys/windows"
)

// ErrCancelled means the user said no to the UAC prompt.
var ErrCancelled = errors.New("cancelled")

// Start runs LHM elevated (it needs admin to read the sensors); Windows shows
// the UAC prompt.
func Start(path string) error {
	verb, _ := windows.UTF16PtrFromString("runas")
	file, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	dir, _ := windows.UTF16PtrFromString(filepath.Dir(path))
	err = windows.ShellExecute(0, verb, file, nil, dir, windows.SW_SHOWNORMAL)
	if errors.Is(err, windows.ERROR_CANCELLED) {
		return ErrCancelled
	}
	return err
}
