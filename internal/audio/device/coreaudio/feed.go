//go:build darwin || linux

package coreaudio

import "time"

// What system_android.go does with the samples and the times of a stream that a
// goroutine writes, or reads.

// remix copies frames of from channels to frames of to channels: routes has the
// source of each channel of dst, or -1 (unitConfig.routes).
func remix(dst []float32, to int, src []float32, from int, routes []int32) {
	for ; len(dst) >= to && len(src) >= from; dst, src = dst[to:], src[from:] {
		for c := range to {
			dst[c] = 0
			if c < len(routes) && routes[c] >= 0 && int(routes[c]) < from {
				dst[c] = src[routes[c]]
			}
		}
	}
}

// lateness watches how long the samples of a unit take to the speaker, or come
// from the microphone, and tells when others should know.
type lateness struct {
	mean  float64 // nanoseconds
	n     int
	told  time.Duration
	first bool // told was set
}

// see takes one measure. It returns true when a new value settled: after the
// first moments, and later only for a real change.
func (l *lateness) see(d time.Duration) (time.Duration, bool) {
	const settled = 24
	l.n++
	l.mean += (float64(d) - l.mean) / float64(min(l.n, settled))
	mean := time.Duration(l.mean)
	if l.n < settled || l.first && (mean-l.told).Abs() < 10*time.Millisecond {
		return 0, false
	}
	l.first, l.told, l.n = true, mean, 0
	return mean, true
}

// hostOf is the time of a frame, from the frame that the system says was heard,
// or captured, at a time; all in nanoseconds of the same clock. It is 0, not
// known, when what the system says cannot be: after a start it may tell of
// before for a while. A frame that is only now being written is heard later, and
// one that was read was captured before.
func hostOf(frame, known, at, now int64, rate int, input bool) uint64 {
	host := at + (frame-known)*int64(time.Second)/int64(rate)
	ahead := time.Duration(host - now)
	if input {
		ahead = -ahead
	}
	if ahead < 0 || ahead > 2*time.Second || host <= 0 {
		return 0
	}
	return uint64(host)
}
