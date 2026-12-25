//go:build linux

package x11

import (
	"slices"
	"strings"

	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/platform/x11/internal/xgb/xproto"
)

// What the user points with, by the rule of Chromium
// (ui/events/platform/x11/x11_hotplug_event_handler.cc, which finds the mice and
// the touch screens, and ui/base/pointer/pointer_device_linux.cc, which looks at
// them): the slave devices that are enabled, without the server's own (XTEST).
// A mouse is a slave pointer whose type, an atom of XInput 1, is one of
// mouseTypes: a pen has another. A touch screen may be floating, and here is one
// by its class alone, as its fingers are (touch.go).
//
// Xwayland is apart: it gives all its devices the type of the first it made,
// which may be the keyboard (KWin), so there the name tells.

const (
	xiOpListDevices = 2 // of XInput 1

	xiSlavePointer  = 3
	xiFloatingSlave = 5

	xiReasonDevice = 2 // of an XI_DeviceChanged: not another slave's turn
)

var mouseTypes = []string{"MOUSE", "TOUCHPAD"}

// readPointers asks the server for the devices.
func (b *Backend) readPointers() (platform.PointerDevices, bool) {
	devs, err := b.xiDevices(xiAllDevices)
	if err != nil {
		return 0, false
	}
	var types map[uint16]xproto.Atom
	if r, err := b.roundTrip(newRequest(b.xi.opcode, xiOpListDevices, 4), 32); err == nil {
		types = parseDeviceTypes(r)
	}
	var mice []xproto.Atom
	for _, name := range mouseTypes {
		if r, err := xproto.InternAtom(b.conn, true, uint16(len(name)), name).Reply(); err == nil && r != nil && r.Atom != 0 {
			mice = append(mice, r.Atom)
		}
	}
	return pointersOf(devs, types, mice), true
}

// parseDeviceTypes returns the type of each device of a ListInputDevices reply.
func parseDeviceTypes(r []byte) map[uint16]xproto.Atom {
	types := map[uint16]xproto.Atom{}
	for i := range int(r[8]) {
		if o := 32 + 8*i; o+8 <= len(r) {
			types[uint16(r[o+4])] = xproto.Atom(le.Uint32(r[o:]))
		}
	}
	return types
}

// pointersOf is the rule. Without types every slave pointer that is no touch
// screen is a mouse.
func pointersOf(devs []*xiDevice, types map[uint16]xproto.Atom, mice []xproto.Atom) platform.PointerDevices {
	var mouse, touchscreen bool
	for _, d := range devs {
		if !d.enabled || strings.Contains(d.name, "XTEST") {
			continue
		}
		switch {
		case d.touchscreen:
			touchscreen = touchscreen || d.use == xiSlavePointer || d.use == xiFloatingSlave
		case strings.HasPrefix(d.name, "xwayland-"):
			mouse = mouse || strings.HasPrefix(d.name, "xwayland-pointer:")
		case d.use == xiSlavePointer:
			mouse = mouse || types == nil || slices.Contains(mice, types[d.id])
		}
	}
	return platform.PointerDevicesOf(mouse, touchscreen)
}

// pointersChanged reads the devices again after one came, went or changed, and
// tells the app, if it asked for the settings already.
func (b *Backend) pointersChanged() {
	if b.xi.pointers == nil {
		return
	}
	p, ok := b.xi.pointers()
	if !ok {
		return
	}
	b.pointers = p
	if b.desktop != nil {
		b.desktop.SetPointers(p)
	}
}
