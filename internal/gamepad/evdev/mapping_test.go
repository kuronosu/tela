//go:build linux

package evdev

import (
	"math"
	"slices"
	"testing"

	"github.com/kuronosu/tela/internal/gamepad"
)

// device is what a driver of the kernel registers.
type device struct {
	bus, vendor, product uint16
	props, keys, rels    []int
	abs                  map[int]axisRange
}

func set(n int, codes []int) bitset {
	b := newBitset(n)
	for _, c := range codes {
		b.set(c, true)
	}
	return b
}

func (d device) caps() *caps {
	c := &caps{
		bus: d.bus, vendor: d.vendor, product: d.product,
		props: set(numProps, d.props), keys: set(numKeys, d.keys), rels: set(numRels, d.rels), abs: newBitset(numAxes),
	}
	for a, r := range d.abs {
		c.abs.set(a, true)
		c.ranges[a] = r
	}
	return c
}

func (d device) with(f func(*device)) device { f(&d); return d }

func span(from, to int) (codes []int) {
	for c := from; c <= to; c++ {
		codes = append(codes, c)
	}
	return codes
}

var (
	s16     = axisRange{-32768, 32767}
	sym16   = axisRange{-32767, 32767}
	u8      = axisRange{0, 255}
	hatUnit = axisRange{-1, 1}

	// drivers/input/joystick/xpad.c: xpad_common_btn, xpad360_btn, xpad_abs,
	// xpad_abs_pad, xpad_abs_triggers and xpad_set_up_abs.
	xbox360 = device{
		bus: 3, vendor: 0x045e, product: 0x028e,
		keys: []int{btnSouth, btnEast, btnNorth, btnWest, btnStart, btnSelect, btnThumbL, btnThumbR, btnTL, btnTR, btnMode},
		abs: map[int]axisRange{
			absX: s16, absY: s16, absRX: s16, absRY: s16, absZ: u8, absRZ: u8, absHat0X: hatUnit, absHat0Y: hatUnit,
		},
	}
	xboxOne = xbox360.with(func(d *device) {
		d.product = 0x02ea
		d.abs = map[int]axisRange{
			absX: s16, absY: s16, absRX: s16, absRY: s16, absZ: {0, 1023}, absRZ: {0, 1023}, absHat0X: hatUnit, absHat0Y: hatUnit,
		}
	})
	// The same file with MAP_TRIGGERS_TO_BUTTONS and MAP_DPAD_TO_BUTTONS, as its
	// module options set them.
	xpadButtons = xbox360.with(func(d *device) {
		d.keys = append(slices.Clone(d.keys), btnTL2, btnTR2, btnDPadUp, btnDPadDown, btnDPadLeft, btnDPadRight)
		d.abs = map[int]axisRange{absX: s16, absY: s16, absRX: s16, absRY: s16}
	})
	// drivers/hid/hid-playstation.c: ps_gamepad_buttons and ps_gamepad_create.
	dualShock4 = device{
		bus: 5, vendor: 0x054c, product: 0x09cc,
		keys: []int{
			btnWest, btnNorth, btnEast, btnSouth, btnTL, btnTR, btnTL2, btnTR2, btnSelect, btnStart, btnThumbL, btnThumbR, btnMode,
		},
		abs: map[int]axisRange{
			absX: u8, absY: u8, absZ: u8, absRX: u8, absRY: u8, absRZ: u8, absHat0X: hatUnit, absHat0Y: hatUnit,
		},
	}
	dualSense = dualShock4.with(func(d *device) { d.product = 0x0ce6 })
	// The same file: ps_sensors_create and ps_touchpad_create, with what
	// input_mt_init_slots adds for INPUT_MT_POINTER.
	dualSenseMotion = device{
		vendor: 0x054c, props: []int{propAccelerometer},
		abs: map[int]axisRange{absX: s16, absY: s16, absZ: s16, absRX: s16, absRY: s16, absRZ: s16},
	}
	dualSenseTouchpad = device{
		vendor: 0x054c, props: []int{propPointer, 0x02},
		keys: []int{btnMouse, 0x145, 0x14a, 0x14d, 0x14e},
		abs:  map[int]axisRange{absX: {0, 1919}, absY: {0, 1079}, 0x2f: {0, 1}, 0x35: {0, 1919}, 0x36: {0, 1079}, 0x39: {0, 65535}},
	}
	// drivers/hid/hid-nintendo.c: procon_button_mappings, joycon_config_*. BTN_Z
	// is the capture button.
	switchPro = device{
		bus: 5, vendor: 0x057e, product: 0x2009,
		keys: []int{
			btnEast, btnSouth, btnNorth, btnWest, btnTL, btnTR, btnTL2, btnTR2, btnSelect, btnStart, btnThumbL, btnThumbR, btnMode, 0x135,
		},
		abs: map[int]axisRange{absX: sym16, absY: sym16, absRX: sym16, absRY: sym16, absHat0X: hatUnit, absHat0Y: hatUnit},
	}
	// The same file: left_joycon_button_mappings. It has no BTN_SOUTH.
	leftJoyCon = device{
		vendor: 0x057e,
		keys:   []int{btnTL, btnTL2, btnSelect, btnThumbL, btnDPadUp, btnDPadDown, btnDPadLeft, btnDPadRight, 0x135},
		abs:    map[int]axisRange{absX: sym16, absY: sym16},
	}
	// drivers/hid/hid-steam.c: steam_input_register, a Steam Deck. The hats are
	// its touchpads, and BTN_TL2 and TR2 the ends of its triggers.
	steamDeck = device{
		bus: 3, vendor: 0x28de, product: 0x1205,
		keys: append([]int{
			btnTR2, btnTL2, btnTR, btnTL, btnWest, btnEast, btnNorth, btnSouth, btnDPadUp, btnDPadRight, btnDPadLeft, btnDPadDown,
			btnSelect, btnMode, btnStart, btnThumbR, btnThumbL, 0x121, 0x122, 0x126,
		}, span(0x224, 0x227)...),
		abs: map[int]axisRange{
			absX: sym16, absY: sym16, absRX: sym16, absRY: sym16, absHat0X: sym16, absHat0Y: sym16,
			absHat1X: sym16, absHat1Y: sym16, absHat2X: {0, 32767}, absHat2Y: {0, 32767},
		},
	}
	// drivers/hid/hid-input.c: a pad of Android's order (a Stadia, most of
	// Bluetooth). Its buttons 1 to 15 are BTN_GAMEPAD and up, its sticks X, Y, Z
	// and RZ, and the usages Accelerator and Brake ABS_GAS and ABS_BRAKE.
	generic = device{
		bus: 5, vendor: 0x18d1, product: 0x9400,
		keys: span(btnSouth, btnThumbR),
		abs: map[int]axisRange{
			absX: u8, absY: u8, absZ: u8, absRZ: u8, absGas: u8, absBrake: u8, absHat0X: hatUnit, absHat0Y: hatUnit,
		},
	}
	// The axes that Documentation/input/gamepad.rst names for shoulders and
	// triggers.
	specAxes = device{
		keys: []int{btnSouth, btnEast},
		abs: map[int]axisRange{
			absX: u8, absY: u8, absHat1X: u8, absHat1Y: u8, absHat2X: u8, absHat2Y: u8,
		},
	}
)

func TestIsPad(t *testing.T) {
	for _, c := range []struct {
		name string
		dev  device
		want bool
	}{
		{"Xbox 360", xbox360, true},
		{"Xbox One", xboxOne, true},
		{"xpad with buttons", xpadButtons, true},
		{"DualShock 4", dualShock4, true},
		{"DualSense", dualSense, true},
		{"Switch Pro", switchPro, true},
		{"Steam Deck", steamDeck, true},
		{"generic", generic, true},
		{"spec", specAxes, true},
		{"NES", device{keys: []int{btnSouth, btnEast, btnStart}, abs: map[int]axisRange{absHat0X: hatUnit, absHat0Y: hatUnit}}, true},

		{"DualSense's motion", dualSenseMotion, false},
		{"DualSense's touchpad", dualSenseTouchpad, false},
		{"left Joy-Con", leftJoyCon, false},
		{"mouse", device{keys: span(btnMouse, 0x117), rels: []int{0, 1, 8}}, false},
		{"keyboard", device{keys: span(1, 0xff)}, false},
		{"a receiver with every code", device{keys: span(1, numKeys-1), rels: []int{0, 1}, abs: map[int]axisRange{absX: u8, absY: u8}}, false},
		{"power button", device{keys: []int{116}}, false},
		// hid-input.c: HID_GD_JOYSTICK's buttons are BTN_JOYSTICK and up.
		{"joystick", device{keys: span(btnTrigger, 0x12b), abs: map[int]axisRange{absX: u8, absY: u8, absRZ: u8, absHat0X: hatUnit, absHat0Y: hatUnit}}, false},
		{"wheel", device{keys: append(span(btnSouth, btnThumbR), 0x150, btnGearUp), abs: map[int]axisRange{absX: s16, absY: u8, absWheel: s16}}, false},
		// drivers/hid/wacom_wac.c: wacom_setup_pad_input_capabilities.
		{"Wacom's buttons", device{keys: append(span(0x100, 0x109), btnSouth, btnEast, 0x14b), abs: map[int]axisRange{absX: {0, 1}, absY: {0, 1}}}, false},
		// drivers/hid/hid-wiimote-modules.c.
		{"Wii remote", device{vendor: 0x057e, keys: []int{103, 105, 106, 108, btnSouth, btnEast, btnMode}}, false},
		{"Wii balance board", device{vendor: 0x057e, keys: []int{btnSouth}, abs: map[int]axisRange{absHat0X: {0, 65535}, absHat0Y: {0, 65535}, absHat1X: {0, 65535}, absHat1Y: {0, 65535}}}, false},
	} {
		if got := isPad(c.dev.caps()); got != c.want {
			t.Errorf("%s: pad %v, want %v", c.name, got, c.want)
		}
	}
}

func near(a, b gamepad.State) bool {
	f := func(x, y float32) bool { return math.Abs(float64(x-y)) < 0.01 }
	return a.Buttons == b.Buttons && f(a.LeftX, b.LeftX) && f(a.LeftY, b.LeftY) && f(a.RightX, b.RightX) && f(a.RightY, b.RightY) &&
		f(a.LeftTrigger, b.LeftTrigger) && f(a.RightTrigger, b.RightTrigger)
}

func mask(buttons ...gamepad.Button) (m gamepad.Buttons) {
	for _, b := range buttons {
		m |= b.Mask()
	}
	return m
}

// rest are the values of the axes that nobody touches: those that go both ways,
// and the sticks, in their middle.
func (d device) rest() (v [numAxes]int32) {
	sticks := []int{absX, absY, absRX, absRY}
	if _, ok := d.abs[absRX]; !ok {
		sticks = append(sticks, absZ, absRZ)
	}
	for a, r := range d.abs {
		if r.min >= 0 && slices.Contains(sticks, a) {
			v[a] = (r.max + 1) / 2
		}
	}
	return v
}

func TestLayout(t *testing.T) {
	type held struct {
		keys []int
		axes map[int]int32
		want gamepad.State
	}
	common := []held{
		{want: gamepad.State{}},
		{keys: []int{btnSouth, btnEast}, want: gamepad.State{Buttons: mask(gamepad.South, gamepad.East)}},
	}
	letters := []held{
		{keys: []int{btnNorth}, want: gamepad.State{Buttons: mask(gamepad.West)}},
		{keys: []int{btnWest}, want: gamepad.State{Buttons: mask(gamepad.North)}},
	}
	places := []held{
		{keys: []int{btnNorth}, want: gamepad.State{Buttons: mask(gamepad.North)}},
		{keys: []int{btnWest}, want: gamepad.State{Buttons: mask(gamepad.West)}},
	}
	menu := []held{
		{keys: []int{btnTL, btnTR}, want: gamepad.State{Buttons: mask(gamepad.LeftShoulder, gamepad.RightShoulder)}},
		{keys: []int{btnSelect, btnStart, btnMode}, want: gamepad.State{Buttons: mask(gamepad.Back, gamepad.Start, gamepad.Guide)}},
		{keys: []int{btnThumbL}, want: gamepad.State{Buttons: mask(gamepad.LeftStick)}},
		{keys: []int{btnThumbR}, want: gamepad.State{Buttons: mask(gamepad.RightStick)}},
	}
	hats := []held{
		{axes: map[int]int32{absHat0X: -1, absHat0Y: 1}, want: gamepad.State{Buttons: mask(gamepad.DPadLeft, gamepad.DPadDown)}},
		{axes: map[int]int32{absHat0X: 1, absHat0Y: -1}, want: gamepad.State{Buttons: mask(gamepad.DPadRight, gamepad.DPadUp)}},
	}
	dpad := []held{
		{keys: []int{btnDPadLeft, btnDPadDown}, want: gamepad.State{Buttons: mask(gamepad.DPadLeft, gamepad.DPadDown)}},
		{keys: []int{btnDPadRight, btnDPadUp}, want: gamepad.State{Buttons: mask(gamepad.DPadRight, gamepad.DPadUp)}},
	}
	digital := []held{
		{keys: []int{btnTL2}, want: gamepad.State{Buttons: mask(gamepad.LeftTrigger), LeftTrigger: 1}},
		{keys: []int{btnTR2}, want: gamepad.State{Buttons: mask(gamepad.RightTrigger), RightTrigger: 1}},
	}
	for _, c := range []struct {
		name  string
		dev   device
		helds [][]held
	}{
		{"Xbox 360", xbox360, [][]held{common, letters, menu, hats, {
			{axes: map[int]int32{absX: -32768, absY: 32767}, want: gamepad.State{LeftX: -1, LeftY: 1}},
			{axes: map[int]int32{absRX: 16384, absRY: -32768}, want: gamepad.State{RightX: 0.5, RightY: -1}},
			{axes: map[int]int32{absZ: 255, absRZ: 51}, want: gamepad.State{LeftTrigger: 1, RightTrigger: 0.2}},
		}}},
		{"Xbox One", xboxOne, [][]held{common, letters, menu, hats, {
			{axes: map[int]int32{absZ: 1023, absRZ: 512}, want: gamepad.State{LeftTrigger: 1, RightTrigger: 0.5}},
		}}},
		{"xpad with buttons", xpadButtons, [][]held{common, letters, menu, dpad, digital}},
		{"DualShock 4", dualShock4, [][]held{common, places, menu, hats, {
			{axes: map[int]int32{absX: 0, absY: 255, absRX: 255, absRY: 0}, want: gamepad.State{LeftX: -1, LeftY: 1, RightX: 1, RightY: -1}},
			// L2 is a button too, from the first touch.
			{keys: []int{btnTL2}, axes: map[int]int32{absZ: 51}, want: gamepad.State{LeftTrigger: 0.2}},
		}}},
		{"DualSense", dualSense, [][]held{common, places, menu, hats}},
		{"Switch Pro", switchPro, [][]held{common, places, menu, hats, digital, {
			{axes: map[int]int32{absRX: 32767, absRY: 32767}, want: gamepad.State{RightX: 1, RightY: 1}},
			{keys: []int{0x135}, want: gamepad.State{}},
		}}},
		{"Steam Deck", steamDeck, [][]held{common, letters, menu, dpad, {
			{axes: map[int]int32{absHat0X: 32767, absHat1Y: 32767}, want: gamepad.State{}},
			{keys: []int{btnTR2}, axes: map[int]int32{absHat2X: 32767}, want: gamepad.State{RightTrigger: 1}},
			{axes: map[int]int32{absHat2Y: 32767}, want: gamepad.State{LeftTrigger: 1}},
		}}},
		{"generic", generic, [][]held{common, letters, menu, hats, {
			{axes: map[int]int32{absZ: 255, absRZ: 0}, want: gamepad.State{RightX: 1, RightY: -1}},
			{keys: []int{btnTL2}, axes: map[int]int32{absGas: 255, absBrake: 51}, want: gamepad.State{RightTrigger: 1, LeftTrigger: 0.2}},
		}}},
		{"spec", specAxes, [][]held{common, {
			{axes: map[int]int32{absHat1X: 255}, want: gamepad.State{Buttons: mask(gamepad.RightShoulder)}},
			{axes: map[int]int32{absHat1Y: 255}, want: gamepad.State{Buttons: mask(gamepad.LeftShoulder)}},
			{axes: map[int]int32{absHat2X: 255}, want: gamepad.State{RightTrigger: 1}},
			{axes: map[int]int32{absHat2Y: 255}, want: gamepad.State{LeftTrigger: 1}},
		}}},
	} {
		l := newLayout(c.dev.caps())
		for _, h := range slices.Concat(c.helds...) {
			v := c.dev.rest()
			for a, x := range h.axes {
				v[a] = x
			}
			if got := l.state(set(numKeys, h.keys), &v); !near(got, h.want) {
				t.Errorf("%s: keys %#x axes %v: %+v, want %+v", c.name, h.keys, h.axes, got, h.want)
			}
		}
	}
}

func TestByPlace(t *testing.T) {
	// hid-nintendo has two pads of others by Bluetooth, and xpad others by USB.
	for _, c := range []struct {
		bus, vendor, product uint16
		want                 bool
	}{
		{5, 0x0f0d, 0x00f6, true}, {3, 0x0f0d, 0x0067, false}, {5, 0x0e6f, 0x018c, true}, {3, 0x0e6f, 0x018c, false}, {5, 0x045e, 0x0b13, false},
	} {
		if got := byPlace(&caps{bus: c.bus, vendor: c.vendor, product: c.product}); got != c.want {
			t.Errorf("%04x:%04x on %d: %v", c.vendor, c.product, c.bus, got)
		}
	}
}

func key(code, value int) event { return event{Type: evKey, Code: uint16(code), Value: int32(value)} }
func abs(code, value int) event { return event{Type: evAbs, Code: uint16(code), Value: int32(value)} }

var (
	syn     = event{Type: evSyn, Code: synReport}
	dropped = event{Type: evSyn, Code: synDropped}
)

func TestStream(t *testing.T) {
	s := &stream{layout: newLayout(xbox360.caps()), keys: newBitset(numKeys)}
	s.last = s.layout.state(s.keys, &s.axes)
	var got []gamepad.State
	feed := func(events ...event) []gamepad.State {
		got = nil
		s.feed(events, func() {
			s.keys = set(numKeys, []int{btnEast})
			s.axes = [numAxes]int32{absZ: 255}
		}, func(st gamepad.State) { got = append(got, st) })
		return got
	}
	expect := func(when string, want ...gamepad.State) {
		t.Helper()
		if !slices.EqualFunc(got, want, near) {
			t.Errorf("%s: %+v, want %+v", when, got, want)
		}
	}
	south := gamepad.State{Buttons: mask(gamepad.South)}
	feed(key(btnSouth, 1), syn, key(btnSouth, 0), syn)
	expect("a press and its release", south, gamepad.State{})
	feed(key(btnSouth, 1), abs(absX, 32767))
	expect("half a report")
	feed(abs(absY, 32767), syn)
	expect("the rest", gamepad.State{Buttons: south.Buttons, LeftX: 1, LeftY: 1})
	feed(event{Type: 4, Code: 4, Value: 1}, syn, key(0x2f0, 1), syn, abs(0xffff, 1), key(0xffff, 1), syn)
	expect("nothing of a pad")
	feed(abs(absZ, 1), dropped, key(btnSouth, 0), syn)
	expect("after a loss", gamepad.State{Buttons: mask(gamepad.East), LeftTrigger: 1})
}
