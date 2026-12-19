//go:build darwin || linux

package coreaudio

import (
	"math/bits"
	"time"

	"github.com/kuronosu/tela/internal/audio/pcm"
)

const (
	// The lowest latency: the time of a cycle of the device, and what waits
	// in the ring besides the next cycle. The second one goes up by half each
	// time the samples are late, the first one doubles each time the device
	// skips a cycle, up to the two others.
	lowCycle    = 5333 * time.Microsecond // 256 frames at 48 kHz
	lowSlack    = 6 * time.Millisecond
	lowCycleMax = 43 * time.Millisecond
	lowSlackMax = 200 * time.Millisecond
	// The cycle of a stream that asks for a latency is a fourth of it,
	// between these, and the ring has at least minSlack more than a cycle.
	minCycle = 2666 * time.Microsecond
	maxCycle = 22 * time.Millisecond
	// cutCycle is the longest one of a stream that is cut, since a cut is heard
	// some two cycles later. Only the device's thread wakes more for it.
	cutCycle = 11 * time.Millisecond
	minSlack = 4 * time.Millisecond
	// maxLatency bounds the ring.
	maxLatency = 2 * time.Second
)

// cycleFrames is the frames of a cycle that a stream wants of a device.
// doubled is how many times the lowest one was raised.
func cycleFrames(h *hardware, ask time.Duration, doubled int) uint32 {
	d := min(max(ask/4, minCycle), maxCycle)
	if ask <= 0 {
		d = min(lowCycle<<doubled, lowCycleMax)
	}
	// The nearest power of two: drivers are made for those.
	n := uint32(1) << bits.Len64(uint64((pcm.Format{Rate: h.rate}).Frames(d)*2/3))
	if h.bufferMax > 0 {
		n = min(n, h.bufferMax)
	}
	return max(n, h.bufferMin, 1)
}

// levels is how full a stream keeps its ring, or lets it become.
type levels struct {
	target  int // of an output
	low     int // ring.low
	latency time.Duration
}

// outputLevels spreads the latency of an output of that rate on a device: the
// ring, the cycle, what the device keeps safe and what is after it.
func outputLevels(h *hardware, rate int, ask, slack time.Duration) levels {
	dev, f := pcm.Format{Rate: h.rate}, pcm.Format{Rate: rate}
	after := dev.Duration(int64(h.buffer) + int64(h.safety) + int64(h.latency))
	cycle := dev.Duration(int64(h.buffer))
	wait := cycle + slack
	if ask > 0 {
		wait = max(ask-after, cycle+minSlack)
	}
	l := levels{target: int(f.Frames(wait)) + 1, latency: wait + after}
	c := int(f.Frames(cycle)) + 1
	if rate != h.rate {
		l.target += 32 // the unit's converter takes more than it needs at first
	}
	// Each cycle wakes the goroutine, or each fourth of a large ring.
	l.low = max(l.target-max(c*7/8, l.target/4), c)
	return l
}

// inputLevels is that of an input, whose ring has the device's rate.
func inputLevels(h *hardware, ask time.Duration) levels {
	dev := pcm.Format{Rate: h.rate}
	before := dev.Duration(int64(h.buffer) + int64(h.safety) + int64(h.latency))
	wait := max(ask-before, 0)
	if wait < dev.Duration(int64(h.buffer)) {
		wait = 0 // each cycle as it comes
	}
	return levels{low: int(dev.Frames(wait)) + 1, latency: before + wait}
}
