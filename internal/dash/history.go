// Package dash holds the dashboard's readings: CPU load per core, network
// throughput and the busiest processes, with a short history of each for the
// graphs. The maths is in small pure functions so it is testable anywhere;
// only collect.go talks to the OS (through gopsutil).
package dash

// HistoryLen is how many samples each graph keeps: two minutes at one a second.
const HistoryLen = 120

// Ring is a fixed-size history of samples; the oldest drops off when full.
type Ring struct {
	buf  []float64
	next int
	full bool
}

// NewRing makes a ring holding up to n samples.
func NewRing(n int) *Ring { return &Ring{buf: make([]float64, n)} }

// Push adds a sample, dropping the oldest if the ring is full.
func (r *Ring) Push(v float64) {
	if len(r.buf) == 0 {
		return
	}
	r.buf[r.next] = v
	r.next++
	if r.next == len(r.buf) {
		r.next, r.full = 0, true
	}
}

// Len is the number of samples held.
func (r *Ring) Len() int {
	if r.full {
		return len(r.buf)
	}
	return r.next
}

// Values returns a copy of the samples, oldest first.
func (r *Ring) Values() []float64 {
	if !r.full {
		return append([]float64(nil), r.buf[:r.next]...)
	}
	out := make([]float64, 0, len(r.buf))
	out = append(out, r.buf[r.next:]...)
	return append(out, r.buf[:r.next]...)
}

// Max is the largest sample, or 0 when empty.
func (r *Ring) Max() float64 {
	m := 0.0
	for i := 0; i < r.Len(); i++ {
		if r.buf[i] > m {
			m = r.buf[i]
		}
	}
	return m
}
