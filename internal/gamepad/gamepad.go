// Package gamepad reads the game controllers of the system (ADR-407). One
// [Driver] per system tells a [Sink] what is connected and how it is held;
// [Pads] is that sink: it numbers the pads, filters their sticks and gives each
// [Reader], a tela.UseGameInput, what happened since it last asked. It imports
// only leaf packages.
//
// Nothing is opened until a Reader starts, and nothing polls while no Reader is
// on, as when no window has the focus.
package gamepad

import (
	"math"
	"time"
)

// Button is a button by its place, in the order of the W3C's standard gamepad.
// A place has another letter on another make: South is A on an Xbox pad, the
// cross on a PlayStation's and B on a Nintendo's.
type Button uint8

const (
	South Button = iota
	East
	West
	North
	LeftShoulder
	RightShoulder
	LeftTrigger
	RightTrigger
	Back
	Start
	LeftStick
	RightStick
	DPadUp
	DPadDown
	DPadLeft
	DPadRight
	Guide
	NumButtons // of a driver
)

// The sticks as buttons, which filter and hold tell from the axes.
const (
	LeftStickUp Button = NumButtons + iota
	LeftStickDown
	LeftStickLeft
	LeftStickRight
	RightStickUp
	RightStickDown
	RightStickLeft
	RightStickRight
	numNames
)

var buttonNames = [numNames]string{
	"South", "East", "West", "North", "LeftShoulder", "RightShoulder", "LeftTrigger", "RightTrigger", "Back", "Start",
	"LeftStick", "RightStick", "DPadUp", "DPadDown", "DPadLeft", "DPadRight", "Guide",
	"LeftStickUp", "LeftStickDown", "LeftStickLeft", "LeftStickRight",
	"RightStickUp", "RightStickDown", "RightStickLeft", "RightStickRight",
}

func (b Button) String() string {
	if b < numNames {
		return buttonNames[b]
	}
	return "Unknown"
}

// ParseButton returns the button of a name: "South", "LeftShoulder".
func ParseButton(name string) (Button, bool) {
	for b, n := range buttonNames {
		if n == name {
			return Button(b), true
		}
	}
	return numNames, false
}

// Buttons is a set of buttons.
type Buttons uint32

// Mask returns the set of b alone.
func (b Button) Mask() Buttons { return 1 << b }

// Has reports whether b is in the set.
func (s Buttons) Has(b Button) bool { return b < numNames && s&b.Mask() != 0 }

// State is how a pad is held. The sticks go from -1 to 1, right and down
// positive, as the mouse's motion; the triggers from 0 to 1.
//
// A driver gives the hardware's values over their whole range, without a dead
// zone. It leaves LeftTrigger and RightTrigger out of Buttons, unless the pad
// has no analog ones: then the value is 1 while they are down.
type State struct {
	Buttons                      Buttons
	LeftX, LeftY, RightX, RightY float32
	LeftTrigger, RightTrigger    float32
}

// ID is a driver's name for a connected pad. It is never used again for
// another connection.
type ID uint64

// Sink is what a driver tells. Its methods are safe from any goroutine and call
// nothing of the driver's.
type Sink interface {
	// Connected tells a pad, with its name for the user. Its State follows if it
	// is not at rest.
	Connected(id ID, name string)
	Disconnected(id ID)
	// State tells the whole state of a pad after a change. A driver may join
	// the motion of the axes, but never a press with its release.
	State(id ID, s State)
}

// Driver reads the pads of a system. Its methods are called from one goroutine
// at a time, which is not the UI thread, and must not wait for the sink's.
type Driver interface {
	// SetActive says whether anybody listens. A driver starts inactive. While
	// it is it need not follow the pads, and must not poll them; when it is
	// active again it tells what changed, before it returns if it can: a button
	// that it tells down by then was held from before, and is not a press.
	SetActive(active bool)
	// Rumble sets the speed of the motors, low (the heavy one) and high, from 0
	// to 1, until the next call or, at most, for d. Both are 0 to stop. A pad
	// without motors does nothing.
	Rumble(id ID, low, high float32, d time.Duration)
	// Close ends the driver and stops the motors. No method of the sink's runs
	// after it returns.
	Close()
}

// The dead zones, of the whole range of an axis: what XInput advises
// (XINPUT_GAMEPAD_LEFT_THUMB_DEADZONE and its kin).
const (
	leftDeadZone    = 7849.0 / 32767
	rightDeadZone   = 8689.0 / 32767
	triggerDeadZone = 30.0 / 255
)

// filter returns s without the noise of the sticks and the triggers at rest,
// and the triggers among the buttons.
func filter(s State) State { return deadZones(s, leftDeadZone, rightDeadZone, triggerDeadZone) }

func deadZones(s State, left, right, triggers float64) State {
	s.LeftX, s.LeftY = stick(s.LeftX, s.LeftY, left)
	s.RightX, s.RightY = stick(s.RightX, s.RightY, right)
	s.LeftTrigger, s.RightTrigger = trigger(s.LeftTrigger, triggers), trigger(s.RightTrigger, triggers)
	if s.LeftTrigger > 0 {
		s.Buttons |= LeftTrigger.Mask()
	}
	if s.RightTrigger > 0 {
		s.Buttons |= RightTrigger.Mask()
	}
	return s
}

// A stick is down in a direction from stickDown of its way, after the dead zone,
// and up again below stickUp: one that is held between does not chatter. On a
// diagonal it is down in two.
const (
	stickDown = 0.5
	stickUp   = 0.4
)

// hold adds the sticks to the buttons of s, which were was before it.
func hold(s State, was Buttons) State {
	for i, v := range [...]float32{
		-s.LeftY, s.LeftY, -s.LeftX, s.LeftX, -s.RightY, s.RightY, -s.RightX, s.RightX,
	} {
		b := LeftStickUp + Button(i)
		if v >= stickDown || v >= stickUp && was.Has(b) {
			s.Buttons |= b.Mask()
		}
	}
	return s
}

// stick applies a round dead zone: the direction stays, and the length goes on
// from 0 at its edge, so that a slow turn is possible and nothing jumps. The
// corners that some sticks reach beyond the circle are cut to it.
func stick(x, y float32, dead float64) (float32, float32) {
	fx, fy := finite(x), finite(y)
	l := math.Hypot(fx, fy)
	if l <= dead {
		return 0, 0
	}
	k := min((l-dead)/(1-dead), 1) / l
	return float32(fx * k), float32(fy * k)
}

func trigger(v float32, dead float64) float32 {
	return float32(max(0, min((finite(v)-dead)/(1-dead), 1)))
}

func finite(v float32) float64 {
	if f := float64(v); !math.IsNaN(f) && !math.IsInf(f, 0) {
		return f
	}
	return 0
}
