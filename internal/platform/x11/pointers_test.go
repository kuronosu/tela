//go:build linux

package x11

import (
	"testing"

	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/platform/x11/internal/xgb/xproto"
)

func TestPointersOf(t *testing.T) {
	const mouse, touchpad, touch, pen = 90, 91, 92, 93
	mice := []xproto.Atom{mouse, touchpad}
	dev := func(id uint16, name string, use uint16) *xiDevice {
		return &xiDevice{id: id, name: name, use: use, enabled: true}
	}
	screen := func(use uint16) *xiDevice {
		d := dev(20, "ELAN Touchscreen", use)
		d.touchscreen = true
		return d
	}
	off := func(d *xiDevice) *xiDevice { d.enabled = false; return d }
	server := []*xiDevice{dev(2, "Virtual core pointer", 1), dev(3, "Virtual core keyboard", 2),
		dev(4, "Virtual core XTEST pointer", xiSlavePointer), dev(5, "Virtual core XTEST keyboard", 4)}
	xwayland := func(names ...string) (devs []*xiDevice) {
		for i, name := range names {
			d := dev(uint16(30+i), "xwayland-"+name+":12", xiSlavePointer)
			d.touchscreen = name == "touch"
			devs = append(devs, d)
		}
		return devs
	}
	types := map[uint16]xproto.Atom{4: mouse, 10: mouse, 11: touchpad, 12: pen, 20: touch}
	for _, tc := range []struct {
		name  string
		devs  []*xiDevice
		types map[uint16]xproto.Atom
		want  platform.PointerDevices
	}{
		{"the server's own", nil, types, platform.PointersFine},
		{"a mouse", []*xiDevice{dev(10, "Mouse", xiSlavePointer)}, types, platform.PointersFine},
		{"a touch screen", []*xiDevice{screen(xiSlavePointer)}, types, platform.PointersCoarse},
		{"a floating one", []*xiDevice{screen(xiFloatingSlave)}, types, platform.PointersCoarse},
		{"one that is off", []*xiDevice{off(screen(xiSlavePointer))}, types, platform.PointersFine},
		{"a laptop", []*xiDevice{screen(xiSlavePointer), dev(11, "Touchpad", xiSlavePointer)}, types, platform.PointersFineAndCoarse},
		{"its touchpad is off", []*xiDevice{screen(xiSlavePointer), off(dev(11, "Touchpad", xiSlavePointer))}, types, platform.PointersCoarse},
		{"a pen is no mouse", []*xiDevice{screen(xiSlavePointer), dev(12, "Pen", xiSlavePointer)}, types, platform.PointersCoarse},
		{"Xwayland", xwayland("pointer", "relative-pointer", "touch"), types, platform.PointersFineAndCoarse},
		{"Xwayland, a pen and no mouse", xwayland("tablet stylus", "touch"), map[uint16]xproto.Atom{30: mouse, 31: mouse}, platform.PointersCoarse},
		{"Xwayland, the mouse is off", append(xwayland("touch"), off(xwayland("pointer")[0])), types, platform.PointersCoarse},
		{"without types", []*xiDevice{screen(xiSlavePointer), dev(12, "Pen", xiSlavePointer)}, nil, platform.PointersFineAndCoarse},
	} {
		if got := pointersOf(append(server[:4:4], tc.devs...), tc.types, mice); got != tc.want {
			t.Errorf("%s: %d, want %d", tc.name, got, tc.want)
		}
	}
}

func TestParseDeviceTypes(t *testing.T) {
	r := make([]byte, 32+2*8)
	r[8] = 3 // one more than there is room for
	le.PutUint32(r[32:], 70)
	r[36] = 4
	le.PutUint32(r[40:], 0x1234)
	r[44] = 20
	if types := parseDeviceTypes(r); len(types) != 2 || types[4] != 70 || types[20] != 0x1234 {
		t.Errorf("types %v", types)
	}
	devs := parseXIDevices(queryDeviceReply(devSpec{20, "Touchscreen", nil}))
	if len(devs) != 1 || devs[0].use != xiSlavePointer || !devs[0].enabled {
		t.Errorf("devices %+v", devs[0])
	}
}

// A device that comes, goes or changes.
func TestPointersChange(t *testing.T) {
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", "")
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	b := fakeEmpty(1)
	withTouch(b)
	now, reads := platform.PointersFine, 0
	b.xi.pointers = func() (platform.PointerDevices, bool) { reads++; return now, true }
	if p := b.Settings().Pointers; p != platform.PointersFine {
		t.Fatalf("pointers %d at the start", p)
	}
	var got []platform.PointerDevices
	h := handlerFunc(func(_ platform.Window, e platform.Event) {
		if e, ok := e.(platform.SettingsEvent); ok {
			got = append(got, e.Settings.Pointers)
		}
	})
	now = platform.PointersCoarse
	b.translate(xevent{ev: hierarchyChanged(aMouse)})
	b.dispatch(h)
	other := deviceChanged(aMouse) // another slave's turn
	b.translate(xevent{ev: other})
	now = platform.PointersFineAndCoarse
	changed := deviceChanged(aMouse)
	changed[20] = xiReasonDevice
	b.translate(xevent{ev: changed})
	b.dispatch(h)
	if len(got) != 2 || got[0] != platform.PointersCoarse || got[1] != platform.PointersFineAndCoarse || reads != 2 {
		t.Errorf("settings events with %v after %d reads", got, reads)
	}
	if p := b.Settings().Pointers; p != platform.PointersFineAndCoarse {
		t.Errorf("pointers %d at the end", p)
	}
}
