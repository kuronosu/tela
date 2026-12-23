package platform

import (
	"math"
	"testing"
	"time"
)

func TestPinchScroll(t *testing.T) {
	pos := Point{X: 3, Y: 4}
	e, ok := PinchScroll(pos, 1.1, ModShift, time.Second)
	want := ScrollEvent{Pos: pos, Delta: Point{Y: -9.531018}, Mods: ModShift | ModCtrl, Time: time.Second}
	if !ok || e != want {
		t.Errorf("a pinch that opens is %+v, %v; want %+v", e, ok, want)
	}
	for _, scale := range []float64{1, 0, -1, math.NaN(), math.Inf(1)} {
		if e, ok := PinchScroll(pos, scale, 0, 0); ok {
			t.Errorf("a scale of %v is %+v", scale, e)
		}
	}
}

// The deltas of a pinch add up to the scale from its beginning.
func TestPinch(t *testing.T) {
	var p Pinch
	for range 2 {
		p.Begin()
		sum := 0.
		for _, scale := range []float64{1, 1.2, 1.5, 1.5, 0, 1.1, 2} {
			if e, ok := p.To(Point{}, scale, 0, 0); ok {
				sum += float64(e.Delta.Y)
			}
		}
		if got := math.Exp(-sum / 100); math.Abs(got-2) > 1e-5 {
			t.Errorf("the deltas zoom by %v, want 2", got)
		}
	}
}
