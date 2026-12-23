package platform

import (
	"math"
	"time"
)

// Pinch turns the pinch of two fingers on a touchpad into [ScrollEvent]s,
// for the systems that report its scale from where it began (Wayland, XInput
// 2.4). The zero value is a pinch that begins.
type Pinch struct {
	scale float64 // of the last update; 0 is 1
}

// Begin starts another pinch.
func (p *Pinch) Begin() { p.scale = 0 }

// To is after the scale, counted from the beginning, is scale. See
// [PinchScroll].
func (p *Pinch) To(pos Point, scale float64, mods Modifiers, at time.Duration) (e ScrollEvent, ok bool) {
	last := p.scale
	if last == 0 {
		last = 1
	}
	if e, ok = PinchScroll(pos, scale/last, mods, at); ok {
		p.scale = scale
	}
	return e, ok
}

// PinchScroll returns the event of a touchpad's pinch at pos that made what is
// under it scale times as large since the event before: a ScrollEvent with
// ModCtrl in its Mods, whatever keys are held, as browsers tell a page of a
// pinch (contract v21, ADR-358). ok is false when there is nothing to tell.
//
// Its Delta.Y is Chromium's: -100 times the natural logarithm of scale
// (CreateSyntheticWheelFromTouchpadPinchEvent in
// components/input/touchpad_pinch_event_queue.cc), so that the deltas of a
// pinch add up, going back undoes them, and exp(-Delta.Y/100) is the scale. It
// is outside the phases of a scroll: nothing flings after it.
func PinchScroll(pos Point, scale float64, mods Modifiers, at time.Duration) (e ScrollEvent, ok bool) {
	d := -100 * math.Log(scale)
	if d == 0 || math.IsNaN(d) || math.IsInf(d, 0) {
		return ScrollEvent{}, false
	}
	return ScrollEvent{Kind: PointerMouse, Pos: pos, Delta: Point{Y: float32(d)}, Mods: mods | ModCtrl, Time: at}, true
}
