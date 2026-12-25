package core

import (
	"testing"
	"time"
)

// The clock of the frame meter and the profiler moves in steps far finer than
// a phase of a frame, on Windows too, where Go's own moves in ticks of up to
// 15.6 ms.
func TestDebugClockResolution(t *testing.T) {
	best := time.Hour
	for range 20 {
		start := defaultDebugClock()
		now := start
		for now == start {
			now = defaultDebugClock()
		}
		if now < start {
			t.Fatalf("the clock went back, from %v to %v", start, now)
		}
		best = min(best, now-start)
	}
	if best > 100*time.Microsecond {
		t.Errorf("the finest step of 20 is %v, want under 100µs", best)
	}
}
