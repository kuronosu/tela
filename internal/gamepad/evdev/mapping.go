//go:build linux

package evdev

import (
	"math/bits"

	"github.com/kuronosu/tela/internal/gamepad"
)

// Codes of linux/input-event-codes.h.
const (
	evSyn = 0x00
	evKey = 0x01
	evRel = 0x02
	evAbs = 0x03
	evFF  = 0x15

	synReport  = 0
	synDropped = 3

	propPointer       = 0x00 // up to propAccelerometer: touchpads, screens, tablets, pointing sticks
	propAccelerometer = 0x06

	btnMouse     = 0x110
	btnTrigger   = 0x120 // the first of a joystick
	btnSouth     = 0x130 // BTN_GAMEPAD, BTN_A
	btnEast      = 0x131
	btnNorth     = 0x133 // and BTN_X
	btnWest      = 0x134 // and BTN_Y
	btnTL        = 0x136
	btnTR        = 0x137
	btnTL2       = 0x138
	btnTR2       = 0x139
	btnSelect    = 0x13a
	btnStart     = 0x13b
	btnMode      = 0x13c
	btnThumbL    = 0x13d
	btnThumbR    = 0x13e
	btnDigi      = 0x140 // the tools of tablets and touchpads, up to btnGearUp of a wheel
	btnGearUp    = 0x151
	btnDPadUp    = 0x220
	btnDPadDown  = 0x221
	btnDPadLeft  = 0x222
	btnDPadRight = 0x223

	absX     = 0x00
	absY     = 0x01
	absZ     = 0x02
	absRX    = 0x03
	absRY    = 0x04
	absRZ    = 0x05
	absWheel = 0x08
	absGas   = 0x09
	absBrake = 0x0a
	absHat0X = 0x10
	absHat0Y = 0x11
	absHat1X = 0x12
	absHat1Y = 0x13
	absHat2X = 0x14
	absHat2Y = 0x15
	absHat3Y = 0x17 // the last that a pad may have

	ffRumble = 0x50

	numProps = 0x20
	numKeys  = 0x300
	numRels  = 0x10
	numAxes  = 0x40
	numFF    = 0x80
)

// bitset is a set of codes as the kernel writes it, in longs.
type bitset []uint

func newBitset(n int) bitset { return make(bitset, (n+bits.UintSize-1)/bits.UintSize) }

func (b bitset) has(i int) bool {
	return i/bits.UintSize < len(b) && b[i/bits.UintSize]>>(i%bits.UintSize)&1 != 0
}

func (b bitset) set(i int, on bool) {
	if i/bits.UintSize >= len(b) {
		return
	}
	if bit := uint(1) << (i % bits.UintSize); on {
		b[i/bits.UintSize] |= bit
	} else {
		b[i/bits.UintSize] &^= bit
	}
}

func (b bitset) hasAny(from, to int) bool {
	for i := from; i <= to; i++ {
		if b.has(i) {
			return true
		}
	}
	return false
}

// caps is what a node says of its device.
type caps struct {
	name                   string
	bus, vendor, product   uint16
	props, keys, rels, abs bitset
	ranges                 [numAxes]axisRange
}

type axisRange struct{ min, max int32 }

// axis returns an axis, if the device has it with a range.
func (c *caps) axis(code int) (axis, bool) {
	r := c.ranges[code]
	return axis{code, r}, c.abs.has(code) && r.max > r.min
}

// axes returns two, if the device has both.
func (c *caps) axes(x, y int) (axis, axis, bool) {
	ax, okX := c.axis(x)
	ay, okY := c.axis(y)
	return ax, ay, okX && okY
}

// hat returns a pair of axes that go both ways from 0. The Wii balance board
// has its four weights on hats, from 0 up.
func (c *caps) hat(x, y int) (axis, axis, bool) {
	ax, ay, ok := c.axes(x, y)
	return ax, ay, ok && ax.min < 0 && ay.min < 0
}

// isPad reports whether a device is a gamepad by the kernel's specification
// (Documentation/input/gamepad.rst): it has BTN_GAMEPAD, and here a stick or a
// D-pad too, which leaves out a Wii remote. The rest of the test is for devices
// with stray codes, after udev's input_id and SDL_evdev_capabilities.c: the
// buttons pad of a Wacom tablet has BTN_A, ABS_X, ABS_Y and BTN_STYLUS.
func isPad(c *caps) bool {
	if !c.keys.has(btnSouth) {
		return false
	}
	if c.props.hasAny(propPointer, propAccelerometer) ||
		c.rels.has(0) && c.rels.has(1) || // REL_X, REL_Y
		c.keys.has(btnMouse) || c.keys.has(btnTrigger) || c.keys.hasAny(btnDigi, btnGearUp) || c.abs.has(absWheel) {
		return false
	}
	keyboard := true // Esc, the digits and Q to D, as udev looks for
	for k := 1; k < 32; k++ {
		keyboard = keyboard && c.keys.has(k)
	}
	if keyboard {
		return false
	}
	_, _, stick := c.axes(absX, absY)
	_, _, hat := c.hat(absHat0X, absHat0Y)
	return stick || hat || hasDPadKeys(c)
}

func hasDPadKeys(c *caps) bool {
	return c.keys.has(btnDPadUp) && c.keys.has(btnDPadDown) && c.keys.has(btnDPadLeft) && c.keys.has(btnDPadRight)
}

// byPlace reports whether BTN_NORTH and BTN_WEST are the places they say, as in
// the specification. The kernel gave BTN_X and BTN_Y the same codes, and xpad,
// hid-steam and what hid-input maps in Android's order send the letters: X, on
// the left, is BTN_NORTH. By place are hid-playstation and hid-sony,
// hid-nintendo and hid-wiimote. SDL tells Sony's apart by the vendor too.
func byPlace(c *caps) bool {
	const busBluetooth = 0x05
	switch c.vendor {
	case 0x054c, 0x057e: // Sony, Nintendo
		return true
	case 0x0f0d: // Hori; hid-nintendo has this one, xpad others
		return c.bus == busBluetooth && c.product == 0x00f6
	case 0x0e6f: // PDP, the same
		return c.bus == busBluetooth && c.product == 0x018c
	}
	return false
}

// layout is where the parts of a pad are among the codes of its device.
type layout struct {
	keys                         []keyButton
	hats                         []hatButton
	leftX, leftY, rightX, rightY axis // the zero one is always at rest
	leftTrigger, rightTrigger    axis
	abs                          []int // the axes of the device
}

type keyButton struct {
	code   int
	button gamepad.Button
}

// hatButton is a button that is down while its axis is beyond half its way.
type hatButton struct {
	axis   axis
	button gamepad.Button
	sign   float32
}

func newLayout(c *caps) *layout {
	l := &layout{}
	for i := range absHat3Y + 1 {
		if c.abs.has(i) {
			l.abs = append(l.abs, i)
		}
	}
	key := func(code int, b gamepad.Button) bool {
		if !c.keys.has(code) {
			return false
		}
		l.keys = append(l.keys, keyButton{code, b})
		return true
	}
	key(btnSouth, gamepad.South)
	key(btnEast, gamepad.East)
	if byPlace(c) {
		key(btnNorth, gamepad.North)
		key(btnWest, gamepad.West)
	} else {
		key(btnNorth, gamepad.West)
		key(btnWest, gamepad.North)
	}
	key(btnSelect, gamepad.Back)
	key(btnStart, gamepad.Start)
	key(btnMode, gamepad.Guide)
	key(btnThumbL, gamepad.LeftStick)
	key(btnThumbR, gamepad.RightStick)

	// Shoulders: buttons, or as the specification has it ABS_HAT1Y and X. A
	// Steam Deck has its right touchpad there.
	if a, ok := c.axis(absHat1Y); !key(btnTL, gamepad.LeftShoulder) && ok && a.min >= 0 {
		l.hats = append(l.hats, hatButton{a, gamepad.LeftShoulder, 1})
	}
	if a, ok := c.axis(absHat1X); !key(btnTR, gamepad.RightShoulder) && ok && a.min >= 0 {
		l.hats = append(l.hats, hatButton{a, gamepad.RightShoulder, 1})
	}

	// The buttons first: the hat of a Steam controller is its left touchpad.
	if hasDPadKeys(c) {
		key(btnDPadUp, gamepad.DPadUp)
		key(btnDPadDown, gamepad.DPadDown)
		key(btnDPadLeft, gamepad.DPadLeft)
		key(btnDPadRight, gamepad.DPadRight)
	} else if x, y, ok := c.hat(absHat0X, absHat0Y); ok {
		l.hats = append(l.hats,
			hatButton{y, gamepad.DPadUp, -1}, hatButton{y, gamepad.DPadDown, 1},
			hatButton{x, gamepad.DPadLeft, -1}, hatButton{x, gamepad.DPadRight, 1})
	}

	if x, y, ok := c.axes(absX, absY); ok {
		l.leftX, l.leftY = x, y
	}
	// The right stick is on RX and RY, and Z and RZ are the triggers; or, in
	// Android's order, it is on Z and RZ.
	zStick := false
	if x, y, ok := c.axes(absRX, absRY); ok {
		l.rightX, l.rightY = x, y
	} else if x, y, ok := c.axes(absZ, absRZ); ok {
		l.rightX, l.rightY, zStick = x, y, true
	}
	// Triggers, in SDL's order: the specification's, Android's, and those of
	// xpad and hid-playstation. The buttons that some have besides say little.
	trigger := func(hat, android, z, code int, b gamepad.Button) axis {
		if a, ok := c.axis(hat); ok && a.min >= 0 {
			return a
		}
		if a, ok := c.axis(android); ok {
			return a
		}
		if a, ok := c.axis(z); ok && !zStick {
			return a
		}
		key(code, b)
		return axis{}
	}
	l.leftTrigger = trigger(absHat2Y, absBrake, absZ, btnTL2, gamepad.LeftTrigger)
	l.rightTrigger = trigger(absHat2X, absGas, absRZ, btnTR2, gamepad.RightTrigger)
	return l
}

// axis is an axis and its range.
type axis struct {
	code int
	axisRange
}

// stick returns the value from -1 to 1. Down is positive already.
func (a axis) stick(v *[numAxes]int32) float32 { return 2*a.trigger(v, 0.5) - 1 }

// trigger returns the value from 0 to 1, or none on an axis that is not there.
func (a axis) trigger(v *[numAxes]int32, none float32) float32 {
	if a.max <= a.min {
		return none
	}
	f := (float64(v[a.code]) - float64(a.min)) / (float64(a.max) - float64(a.min))
	return float32(max(0, min(f, 1)))
}

// rest returns the value of an axis at rest: the middle of a stick's, or 0.
func (l *layout) rest(code int) int32 {
	for _, a := range [...]axis{l.leftX, l.leftY, l.rightX, l.rightY} {
		if a.code == code && a.min >= 0 && a.max > a.min {
			return a.min + (a.max-a.min)/2
		}
	}
	return 0
}

// state is how the pad is held, from the keys that are down and the values of
// the axes.
func (l *layout) state(keys bitset, v *[numAxes]int32) gamepad.State {
	s := gamepad.State{
		LeftX: l.leftX.stick(v), LeftY: l.leftY.stick(v),
		RightX: l.rightX.stick(v), RightY: l.rightY.stick(v),
		LeftTrigger: l.leftTrigger.trigger(v, 0), RightTrigger: l.rightTrigger.trigger(v, 0),
	}
	for _, k := range l.keys {
		if keys.has(k.code) {
			s.Buttons |= k.button.Mask()
		}
	}
	for _, h := range l.hats {
		f := h.axis.trigger(v, 0)
		if h.axis.min < 0 {
			f = h.axis.stick(v)
		}
		if f*h.sign > 0.5 {
			s.Buttons |= h.button.Mask()
		}
	}
	// Only digital triggers are among the keys.
	if s.Buttons.Has(gamepad.LeftTrigger) {
		s.LeftTrigger = 1
	}
	if s.Buttons.Has(gamepad.RightTrigger) {
		s.RightTrigger = 1
	}
	return s
}

// stream turns the events of a pad into its states.
type stream struct {
	layout *layout
	keys   bitset
	axes   [numAxes]int32
	moved  [numAxes]bool // the axis had a value of its own (read)
	last   gamepad.State // told
}

// read takes the value of an axis that no event tells. The kernel has 0 for one
// that the device has not reported yet, which on a stick from 0 to 255 is full up
// or left: that is at rest until something comes from it. SDL too takes the first
// value of an axis for its rest (SDL_SendJoystickAxis).
func (s *stream) read(code int, v int32) {
	s.moved[code] = s.moved[code] || v != 0
	if !s.moved[code] {
		v = s.layout.rest(code)
	}
	s.axes[code] = v
}

// feed takes events as they were read. It tells a state at each SYN_REPORT, so
// that a press and its release in one read are two. After SYN_DROPPED, which
// says that the kernel's buffer ran over, it reads the state again with sync:
// what follows in events is older than that.
func (s *stream) feed(events []event, sync func(), tell func(gamepad.State)) {
	for _, e := range events {
		switch e.Type {
		case evKey:
			s.keys.set(int(e.Code), e.Value != 0)
		case evAbs:
			if e.Code < numAxes {
				s.axes[e.Code], s.moved[e.Code] = e.Value, true
			}
		case evSyn:
			switch e.Code {
			case synReport:
				s.tell(tell)
			case synDropped:
				sync()
				s.tell(tell)
				return
			}
		}
	}
}

// tell tells the state if it is another.
func (s *stream) tell(tell func(gamepad.State)) {
	if st := s.layout.state(s.keys, &s.axes); st != s.last {
		s.last = st
		tell(st)
	}
}
