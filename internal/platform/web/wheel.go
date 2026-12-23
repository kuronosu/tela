package web

import (
	"math"

	"github.com/kuronosu/tela/internal/platform"
)

// domWheel is what a WheelEvent says: deltas in the unit of Mode (0 pixels, 1
// lines, 2 pages) and the legacy wheelDelta of the axes (NaN when the
// browser has none).
type domWheel struct {
	DX, DY           float64
	Mode             int
	LegacyX, LegacyY float64
	Ctrl             bool
	// PageW and PageH are the window's size, for Mode 2.
	PageW, PageH float32
}

// wheelNotch is a notch of a wheel in the legacy wheelDelta, WHEEL_DELTA of
// Windows, and linesPerNotch in lines, as Firefox counts.
const (
	wheelNotch    = 120
	linesPerNotch = 3
	// pinchPixels is more than an event of a pinch has, and less than a
	// notch: see split.
	pinchPixels = 40
)

// split returns the scroll as wheel notches or as a distance in pixels; one
// of the two is zero.
//
// The DOM does not say which device scrolled. Chromium and Safari derive the
// legacy wheelDelta of a touchpad, and of a wheel with macOS's acceleration,
// from the pixels (three times them), and give a wheel notch its own 120,
// whatever pixels the system's settings make of it (100, 53 on some Linux
// desktops). Firefox reports lines when nothing read the pixels first, which
// is why Mode must be read before the deltas.
//
// A touchpad's pinch comes with Ctrl, in pixels (platform.PinchScroll), and
// Chromium gives each of its events the wheelDelta of a whole notch. The pixels
// tell them apart: a pinch grows by less than half between two events.
func (w domWheel) split() (steps, delta platform.Point) {
	switch w.Mode {
	case 1:
		return platform.Point{X: float32(w.DX / linesPerNotch), Y: float32(w.DY / linesPerNotch)}, platform.Point{}
	case 2:
		return platform.Point{}, platform.Point{X: float32(w.DX) * w.PageW, Y: float32(w.DY) * w.PageH}
	}
	x, okX := notches(w.DX, w.LegacyX)
	y, okY := notches(w.DY, w.LegacyY)
	pinch := w.Ctrl && math.Abs(w.LegacyY) == wheelNotch && math.Abs(w.DY) < pinchPixels
	if okX && okY && !pinch && (x != 0 || y != 0) {
		return platform.Point{X: float32(x), Y: float32(y)}, platform.Point{}
	}
	return platform.Point{}, platform.Point{X: float32(w.DX), Y: float32(w.DY)}
}

// notches returns the wheel notches of an axis with d pixels, and whether it
// is a wheel's (an axis that did not move is).
func notches(d, legacy float64) (float64, bool) {
	if d == 0 {
		return 0, true
	}
	if math.IsNaN(legacy) || legacy == 0 || math.Mod(legacy, wheelNotch) != 0 || math.Abs(legacy+3*d) < 1 {
		return 0, false
	}
	return -legacy / wheelNotch, true
}
