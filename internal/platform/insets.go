package platform

import (
	"fmt"
	"image/color"
	"math"
)

// What a phone's system puts over a window (ADR-385): the window is the
// whole screen, and the status bar, the home indicator, the cutouts of the
// screen and the on-screen keyboard lie on it. [Metrics] tells where, the
// layers above keep the content out of there, and what they paint there
// shows behind the bars. A backend whose window has nothing over it leaves
// the insets at zero.

// Insets are widths along the edges of a window, in logical pixels.
type Insets struct {
	Top, Right, Bottom, Left float32
}

func (in Insets) String() string {
	return fmt.Sprintf("(top %g, right %g, bottom %g, left %g)", in.Top, in.Right, in.Bottom, in.Left)
}

// CheckInsets panics, naming the function what, when an inset is negative
// or not a number: a backend's or a test's mistake.
func CheckInsets(what string, safe Insets, keyboard float32) {
	for _, v := range [...]float32{safe.Top, safe.Right, safe.Bottom, safe.Left, keyboard} {
		if !(v >= 0) || math.IsInf(float64(v), 0) {
			panic(fmt.Sprintf("platform: %s: %v, keyboard %g: insets are finite and not negative", what, safe, keyboard))
		}
	}
}

// InsetsEvent reports new insets of a window whose size and scale stay: the
// keyboard on its way in or out, one event for each frame of its movement,
// or a bar that appears. [Window.Metrics] has them when it is delivered.
//
// Unlike a [ConfigureEvent], which brings the insets that go with its size
// (a rotation changes both), it leaves the pixels of the window as they are:
// a frame is requested, and its Present may tell a partial damage.
type InsetsEvent struct {
	Safe     Insets
	Keyboard float32
}

func (InsetsEvent) isEvent() {}

// BarColorer is an optional interface of a [Window] that lies under the
// bars of the system, whose texts and buttons are dark or light.
type BarColorer interface {
	// SetBarColors tells the window the opaque colors that its content has
	// under the bars at its top and at its bottom, for texts that can be
	// read on them ([LightColor]). It is called on the UI thread, after the
	// present of the first frame that has the colors.
	SetBarColors(top, bottom color.NRGBA)
}

// LightColor reports whether dark text is the one to read on c.
func LightColor(c color.NRGBA) bool {
	return 299*int(c.R)+587*int(c.G)+114*int(c.B) >= 128*1000
}
