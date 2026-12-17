//go:build !linux

package sensors

import (
	"context"
	"time"
)

// UsesLHM is true where readings come from LibreHardwareMonitor's web server.
const UsesLHM = true

// Run keeps shared up to date until ctx ends, calling changed after each
// refresh: here, from LHM's web server on port.
func Run(ctx context.Context, shared *Shared, port int, interval time.Duration, changed func()) {
	Poll(ctx, shared, port, interval, changed)
}
