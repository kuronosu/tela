package web

import (
	"math"
	"slices"
	"time"

	"github.com/kuronosu/tela/internal/platform"
)

// displayRates are the refresh rates of displays, to which an estimate is
// rounded: browsers round the animation frames' times (to 0.1 ms, or to
// 1 ms in Firefox and Safari).
var displayRates = [...]float64{30, 48, 50, 60, 72, 75, 90, 100, 120, 144, 165, 180, 200, 240, 280, 300, 360, 480}

// refreshSamples is how many animation frames in a row an estimate needs.
const refreshSamples = 8

// refreshMeter estimates the display's refresh interval, which browsers do
// not tell, from the times of animation frames requested in a row. A frame
// that took longer than the interval skips one or more, so the estimate is
// that of the shorter ones.
type refreshMeter struct {
	last  float64 // the time of the frame before, ms; 0: the next is not in a row
	d     []float64
	value time.Duration
}

// frame notes the animation frame at ms. inRow: it was requested during the
// frame before.
func (m *refreshMeter) frame(ms float64, inRow bool) {
	d := ms - m.last
	m.last = ms
	if !inRow || d < 1 || d > 200 {
		return
	}
	if m.d = append(m.d, d); len(m.d) < refreshSamples {
		return
	}
	slices.Sort(m.d)
	// The mean of the lower half evens out the rounding of the times.
	var sum float64
	n := len(m.d) / 2
	for _, d := range m.d[:n] {
		sum += d
	}
	m.d = m.d[:0]
	hz := 1000 / (sum / float64(n))
	for _, r := range displayRates {
		if math.Abs(hz-r) <= r*0.04 {
			hz = r
			break
		}
	}
	m.value = platform.RefreshInterval(hz)
}
