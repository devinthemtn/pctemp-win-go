//go:build !windows

package lhm

import (
	"errors"
	"os/exec"
)

// ErrCancelled means the user said no to the UAC prompt.
var ErrCancelled = errors.New("cancelled")

// Start runs LHM. Outside Windows there is no UAC, so it is just started
// (this is only for trying the widget out; LHM is a Windows program).
func Start(path string) error {
	return exec.Command(path).Start()
}
