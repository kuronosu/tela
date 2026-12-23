package style

import "strings"

// TouchAction is the CSS touch-action property: which movements of a finger
// that comes down on the element scroll what is around it, or zoom the page in
// a browser. The element has the others for itself. The zero value is auto. Not
// inherited, but the values of the ancestors count too (core's touchaction.go).
type TouchAction uint8

// The values. A pan is named after where the view goes, as in CSS: PanDown
// is a finger that goes up. They combine, but for TouchNone and
// TouchManipulation.
const (
	TouchPanLeft TouchAction = 1 << iota
	TouchPanRight
	TouchPanUp
	TouchPanDown
	TouchPinchZoom
	// TouchManipulation is all of them, without the zoom of a double tap,
	// which nothing in Tela has.
	TouchManipulation
	TouchNone

	TouchAuto TouchAction = 0
	TouchPanX             = TouchPanLeft | TouchPanRight
	TouchPanY             = TouchPanUp | TouchPanDown
	touchAll              = TouchPanX | TouchPanY | TouchPinchZoom
)

// Allowed returns the pans and the zoom that the value lets happen.
func (a TouchAction) Allowed() TouchAction {
	if a == TouchAuto || a == TouchManipulation {
		return touchAll
	}
	return a & touchAll
}

func (a TouchAction) String() string {
	switch a {
	case TouchAuto:
		return "auto"
	case TouchManipulation:
		return "manipulation"
	}
	var s []string
	for _, v := range []struct {
		bits TouchAction
		name string
	}{
		{TouchPanX, "pan-x"}, {TouchPanLeft, "pan-left"}, {TouchPanRight, "pan-right"},
		{TouchPanY, "pan-y"}, {TouchPanUp, "pan-up"}, {TouchPanDown, "pan-down"}, {TouchPinchZoom, "pinch-zoom"},
	} {
		if a&v.bits == v.bits {
			s, a = append(s, v.name), a&^v.bits
		}
	}
	if s == nil {
		return "none"
	}
	return strings.Join(s, " ")
}

// touchClasses are Tailwind's touch-* utilities. touch-pan-x, -left and -right
// replace each other, so do the vertical ones, and touch-pinch-zoom adds to
// both; the others replace all of them.
func touchClasses() map[string]Op {
	set := func(v, group TouchAction) Op {
		return op(func(e *env) { e.s.TouchAction = e.s.TouchAction&^(group|TouchNone|TouchManipulation) | v })
	}
	return map[string]Op{
		"auto": set(TouchAuto, touchAll), "none": set(TouchNone, touchAll), "manipulation": set(TouchManipulation, touchAll),
		"pan-x": set(TouchPanX, TouchPanX), "pan-left": set(TouchPanLeft, TouchPanX), "pan-right": set(TouchPanRight, TouchPanX),
		"pan-y": set(TouchPanY, TouchPanY), "pan-up": set(TouchPanUp, TouchPanY), "pan-down": set(TouchPanDown, TouchPanY),
		"pinch-zoom": set(TouchPinchZoom, TouchPinchZoom),
	}
}
