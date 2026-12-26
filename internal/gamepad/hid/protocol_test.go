package hid

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"hash/crc32"
	"math"
	"strings"
	"testing"

	"github.com/kuronosu/tela/internal/gamepad"
)

// bin returns the bytes of a text in hexadecimal, with zeros up to n.
func bin(t testing.TB, n int, text string) []byte {
	t.Helper()
	b, err := hex.DecodeString(strings.ReplaceAll(text, " ", ""))
	if err != nil || len(b) > n {
		t.Fatalf("%q, %d: %v", text, n, err)
	}
	return append(b, make([]byte, n-len(b))...)
}

// signed returns a report by Bluetooth, of 78 bytes, with the checksum of what a
// pad sends.
func signed(t testing.TB, text string) []byte {
	b := bin(t, 78, text)
	binary.LittleEndian.PutUint32(b[74:], crc32.ChecksumIEEE(append([]byte{0xA1}, b[:74]...)))
	return b
}

func names(s gamepad.Buttons) string {
	var n []string
	for b := range gamepad.NumButtons {
		if s.Has(b) {
			n = append(n, b.String())
		}
	}
	return strings.Join(n, " ")
}

const (
	ds4, ds4Adapter = 0x054c_05c4, 0x054c_0ba0
	ds5, ds5Edge    = 0x054c_0ce6, 0x054c_0df2
	switchPad       = 0x057e_2009
)

func newProtocol(id uint32, bluetooth bool) protocol {
	return models[id].protocol(models[id], bluetooth)
}

func TestReports(t *testing.T) {
	const usb, bluetooth = false, true
	for _, c := range []struct {
		name      string
		id        uint32
		bluetooth bool
		report    []byte
		buttons   string
		axes      [6]float32 // left x and y, right x and y, triggers
	}{
		{"DualShock 4 by USB: cross, up and right, L1, options, PS", ds4, usb,
			bin(t, 64, "01 ff 00 80 7f 21 21 01 00 ff"), "South LeftShoulder Start DPadUp DPadRight Guide", [6]float32{1, -1, 0, 0, 0, 1}},
		{"at rest", ds4, usb, bin(t, 64, "01 80 80 80 80 08 00 00 00 00"), "", [6]float32{}},
		{"the other half: square, circle, triangle, left, R1, share, L3, R3", ds4, usb,
			bin(t, 64, "01 80 80 00 ff d6 d2 02 80 00"), "East West North RightShoulder Back LeftStick RightStick DPadLeft", [6]float32{0, 0, -1, 1, .5, 0}},
		{"L2 and R2 without axes", ds4, usb, bin(t, 64, "01 80 80 80 80 08 0c 00 00 00"), "", [6]float32{0, 0, 0, 0, 1, 1}},
		{"the adapter with a pad", ds4Adapter, usb, bin(t, 64, "01 80 80 80 80 28 00 00 00 00"), "South", [6]float32{}},
		{"simple, by Bluetooth, after a long one", ds4, bluetooth, append(bin(t, 10, "01 80 80 80 80 48 00 00 00 40"), bytes.Repeat([]byte{0xff}, 537)...), "East", [6]float32{0, 0, 0, 0, 0, .25}},
		{"long, by Bluetooth", ds4, bluetooth, append(signed(t, "11 c0 00 00 80 80 80 84 00 01 ff 00"), make([]byte, 469)...), "North DPadDown Guide", [6]float32{-1, 0, 0, 0, 1, 0}},

		{"DualSense by USB: square, down and left, R1, create, mute and the paddles", ds5, usb,
			bin(t, 64, "01 80 80 ff ff 40 80 07 15 12 f6"), "West RightShoulder Back DPadDown DPadLeft", [6]float32{0, 0, 1, 1, .25, .5}},
		{"DualSense Edge, PS", ds5Edge, usb, bin(t, 64, "01 80 80 80 80 00 00 00 08 00 01"), "Guide", [6]float32{}},
		{"simple, by Bluetooth", ds5, bluetooth, bin(t, 78, "01 80 00 80 80 88 20 00 ff 00"), "North Start", [6]float32{0, -1, 0, 0, 1, 0}},
		{"long, by Bluetooth", ds5, bluetooth, signed(t, "31 01 80 80 80 00 00 ff 02 27 40"), "South LeftStick DPadUp DPadLeft", [6]float32{0, 0, 0, -1, 0, 1}},

		// Its B, the lowest, is South; its A, on the right, East.
		{"Switch Pro by USB: B, X, R, minus, L3, home, up, ZL", switchPad, usb,
			bin(t, 64, "30 01 91 46 19 82 00 08 80 00 08 80"), "South North RightShoulder LeftTrigger Back LeftStick DPadUp Guide", [6]float32{0, 0, 0, 0, 1, 0}},
		{"A, Y, ZR, plus, R3, down, right, L, and the left stick to its left and up", switchPad, usb,
			bin(t, 64, "30 02 91 89 06 45 67 92 d9 67 92 26"), "East West LeftShoulder RightTrigger Start RightStick DPadDown DPadRight", [6]float32{-1, -1, -1, 1, 0, 1}},
		{"simple, by Bluetooth: B, L, capture, home, down", switchPad, bluetooth,
			bin(t, 49, "3f 11 30 04 00 80 00 80 ff ff 00 00"), "South LeftShoulder DPadDown Guide", [6]float32{0, 0, 1, -1, 0, 0}},
	} {
		s, ok := newProtocol(c.id, c.bluetooth).parse(c.report)
		if !ok {
			t.Errorf("%s: not a report", c.name)
			continue
		}
		if got := names(s.Buttons); got != c.buttons {
			t.Errorf("%s: %s, want %s", c.name, got, c.buttons)
		}
		for i, v := range [6]float32{s.LeftX, s.LeftY, s.RightX, s.RightY, s.LeftTrigger, s.RightTrigger} {
			if math.Abs(float64(v-c.axes[i])) > .005 {
				t.Errorf("%s: axis %d is %g, want %g", c.name, i, v, c.axes[i])
			}
		}
	}
}

func TestReportsWithoutState(t *testing.T) {
	broken := func(b []byte) []byte { b[20] ^= 1; return b }
	for _, c := range []struct {
		name      string
		id        uint32
		bluetooth bool
		report    []byte
	}{
		{"none", ds4, false, nil},
		{"a short one", ds4, false, bin(t, 9, "01 80")},
		{"another ID", ds4, false, bin(t, 64, "02 80")},
		{"the adapter without a pad", ds4Adapter, false, append(bin(t, 31, "01 80 80 80 80 08"), bin(t, 33, "04")...)},
		{"one by Bluetooth without the state", ds4, true, signed(t, "11 40")},
		{"a long one, short", ds4, true, bin(t, 77, "11 c0")},
		{"a long one by USB", ds4, false, bin(t, 78, "11 c0")},
		{"a short one", ds5, false, bin(t, 11, "01")},
		{"the simple one, short", ds5, true, bin(t, 9, "01")},
		{"another ID", ds5, false, bin(t, 64, "31")},
		{"a bad checksum", ds5, true, broken(signed(t, "31 01"))},
		{"a long one, short", ds5, true, bin(t, 40, "31 01")},
		{"a short one", switchPad, false, bin(t, 11, "30")},
		{"the simple one, short", switchPad, true, bin(t, 11, "3f")},
		{"a reply", switchPad, false, bin(t, 64, "21 01 91 04")},
	} {
		if s, ok := newProtocol(c.id, c.bluetooth).parse(c.report); ok {
			t.Errorf("%s, %s: %+v", models[c.id].name, c.name, s)
		}
	}
	for id := range models {
		for _, bluetooth := range []bool{false, true} {
			for first := range 256 {
				for _, n := range []int{1, 2, 10, 12, 49, 64, 78, 547} {
					r := bytes.Repeat([]byte{0xff}, n)
					r[0] = byte(first)
					newProtocol(id, bluetooth).parse(r) // does not panic
				}
			}
		}
	}
}

// TestDualShockChecksum: a pad that signs has its broken reports left out, and one
// that does not is a pad.
func TestDualShockChecksum(t *testing.T) {
	p := newProtocol(ds4, true)
	bad := bin(t, 78, "11 c0 00 80 80 80 80 28")
	if _, ok := p.parse(bad); !ok {
		t.Error("a pad that does not sign is not one")
	}
	for range 5 {
		if _, ok := p.parse(signed(t, "11 c0 00 80 80 80 80 08")); !ok {
			t.Fatal("a good report is left out")
		}
	}
	if _, ok := p.parse(bad); ok {
		t.Error("a broken report counts")
	}
}

func TestIdentify(t *testing.T) {
	const class = "#{4d1e55b2-f16f-11cf-88cb-001111000030}"
	for _, c := range []struct {
		path      string
		id        uint32
		bluetooth bool
		xinput    bool
	}{
		{`\\?\HID#VID_054C&PID_05C4#6&35da1ee3&0&0000` + class, ds4, false, false},
		{`\\?\hid#vid_054c&pid_0ce6&mi_03#7&1f&0&0000` + class, ds5, false, false},
		{`\\?\HID#{00001124-0000-1000-8000-00805f9b34fb}_VID&0002054c_PID&05c4#8&2e&0&0000` + class, ds4, true, false},
		{`\\?\HID#{00001124-0000-1000-8000-00805f9b34fb}_VID&0002057e_PID&2009#8&2e&0&0000` + class, switchPad, true, false},
		{`\\?\HID#VID_045E&PID_028E&IG_00#8&1&0&0000` + class, 0x045e_028e, false, true},
		{`\\?\HID#INTC816&Col01#3&1&0&0000` + class, 0, false, false},
		{``, 0, false, false},
	} {
		if id, bluetooth := identify(c.path); id != c.id || bluetooth != c.bluetooth || ofXInput(c.path) != c.xinput {
			t.Errorf("%s: %08x, Bluetooth %t, XInput %t", c.path, id, bluetooth, ofXInput(c.path))
		}
	}
}

func TestParseIgnored(t *testing.T) {
	got := parseIgnored("0x054c/0x05c4, 0x057E/0x2009,@file,0x1/,/,0x99999/1")
	if len(got) != 2 || !got[ds4] || !got[switchPad] {
		t.Errorf("%v", got)
	}
}

// writes is a device that only keeps what is written.
type writes struct {
	device
	sent     [][]byte
	features []byte
}

func (w *writes) write(b []byte) error { w.sent = append(w.sent, bytes.Clone(b)); return nil }
func (w *writes) feature(id byte) []byte {
	w.features = append(w.features, id)
	return nil
}

func TestRumbleReports(t *testing.T) {
	old := newProtocol(ds5, false).(*dualSense)
	old.old = true
	// toPad returns a report with the checksum of what goes to a pad.
	toPad := func(text string) []byte {
		b := bin(t, 78, text)
		binary.LittleEndian.PutUint32(b[74:], crc32.ChecksumIEEE(append([]byte{0xA2}, b[:74]...)))
		return b
	}
	for _, c := range []struct {
		name      string
		p         protocol
		low, high uint8
		want      []byte
		feature   []byte
	}{
		{"DualShock 4 by USB", newProtocol(ds4, false), 0x80, 0x40, bin(t, 32, "05 01 00 00 40 80"), nil},
		{"DualShock 4 by Bluetooth", newProtocol(ds4, true), 0x80, 0x40, toPad("11 c4 00 01 00 00 40 80"), []byte{0x02}},
		{"DualSense by USB", newProtocol(ds5, false), 0x80, 0x40,
			append(bin(t, 39, "02 02 00 40 80"), bin(t, 9, "04")...), nil},
		{"DualSense with an old firmware", old, 0x80, 0x40, bin(t, 48, "02 03 00 20 40"), nil},
		{"DualSense by Bluetooth", newProtocol(ds5, true), 0x80, 0x40,
			toPad("31 00 10 02 00 40 80" + strings.Repeat("00", 34) + "04"), []byte{0x20}},
		{"DualSense, still", newProtocol(ds5, false), 0, 0, bin(t, 48, "02"), nil},
		{"Switch Pro", newProtocol(switchPad, false), 0xff, 0, bin(t, 10, "10 00 74 00 3d 72 74 00 3d 72"), nil},
		{"Switch Pro, the high one", newProtocol(switchPad, false), 1, 0xff, bin(t, 10, "10 00 74 c8 bd 40 74 c8 bd 40"), nil},
		{"Switch Pro, still", newProtocol(switchPad, false), 0, 0, bin(t, 10, "10 00 00 01 40 40 00 01 40 40"), nil},
	} {
		w := &writes{}
		c.p.rumble(w, c.low, c.high)
		if len(w.sent) != 1 || !bytes.Equal(w.sent[0], c.want) {
			t.Errorf("%s:\n%x, want\n%x", c.name, w.sent, c.want)
		}
		if !bytes.Equal(w.features, c.feature) {
			t.Errorf("%s: feature reports %x, want %x", c.name, w.features, c.feature)
		}
	}
}

func TestSwitchCalibration(t *testing.T) {
	// The left stick: 1500 and 1400 above, 2000 and 2100 the center, 1300 and
	// 1200 below. The right one: the center, below, above.
	twelve := func(v ...int) (b []byte) {
		for i := 0; i < len(v); i += 2 {
			b = append(b, byte(v[i]), byte(v[i]>>8|v[i+1]<<4), byte(v[i+1]>>4))
		}
		return b
	}
	left, right := twelve(1500, 1400, 2000, 2100, 1300, 1200), twelve(2010, 2110, 1310, 1210, 1510, 1410)
	never := bytes.Repeat([]byte{0xff}, 11)
	marked := func(b []byte) []byte { return append([]byte{0xB2, 0xA1}, b...) }
	l, r := stick{axis{2000, 1300, 1500}, axis{2100, 1200, 1400}}, stick{axis{2010, 1310, 1510}, axis{2110, 1210, 1410}}
	d := stick{axis{2048, 1433, 1433}, axis{2048, 1433, 1433}}
	for _, c := range []struct {
		name          string
		user, factory []byte
		want          [2]stick
	}{
		{"the factory's", append(never, never...), append(left, right...), [2]stick{l, r}},
		{"the user's for one", append(marked(left), never...), append(never[:9:9], right...), [2]stick{l, r}},
		{"none", append(never, never...), nil, [2]stick{d, d}},
		{"never written", append(never, never...), append(never, never...)[:18], [2]stick{d, d}},
		{"zeros", make([]byte, 22), make([]byte, 18), [2]stick{d, d}},
	} {
		p := newProtocol(switchPad, false).(*switchPro)
		p.calibrate(c.user, c.factory)
		if p.sticks != c.want {
			t.Errorf("%s: %v, want %v", c.name, p.sticks, c.want)
		}
	}
	if v := l.x.value(2750); v != .5 {
		t.Errorf("half of the way is %g", v)
	}
	// Damaged: a center so near the end that a part of it is nothing.
	for v, want := range []float32{-1, 0, 1} {
		if got := newAxis(1, 0, 0xFFF).value(v); got != want {
			t.Errorf("%d around a center of 1 is %g, want %g", v, got, want)
		}
	}
}
