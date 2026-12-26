// The reports of Sony's pads are ported from SDL (src/joystick/hidapi/
// SDL_hidapi_ps4.c and SDL_hidapi_ps5.c, https://github.com/libsdl-org/SDL), and
// altered: rewritten in Go, without lights, sensors, touchpads and other makes.
//
//	Simple DirectMedia Layer
//	Copyright (C) 1997-2026 Sam Lantinga <slouken@libsdl.org>
//
//	This software is provided 'as-is', without any express or implied
//	warranty.  In no event will the authors be held liable for any damages
//	arising from the use of this software.
//
//	Permission is granted to anyone to use this software for any purpose,
//	including commercial applications, and to alter it and redistribute it
//	freely, subject to the following restrictions:
//
//	1. The origin of this software must not be misrepresented; you must not
//	   claim that you wrote the original software. If you use this software
//	   in a product, an acknowledgment in the product documentation would be
//	   appreciated but is not required.
//	2. Altered source versions must be plainly marked as such, and must not be
//	   misrepresented as being the original software.
//	3. This notice may not be removed or altered from any source distribution.

package hid

import (
	"encoding/binary"
	"hash/crc32"
	"sync/atomic"
	"time"

	"github.com/kuronosu/tela/internal/gamepad"
)

// sony is what its pads share. By Bluetooth they begin with a simple report, of
// the sticks and the buttons, which is enough. The long one, which other programs
// may not read, comes once a program asks for some feature reports, as they need
// for the motors, and lasts until the pad is turned off.
type sony struct {
	bluetooth bool
	long      atomic.Bool // the last report was not a simple one
}

func (p *sony) stop(device) {}

// again is SDL's: a pad stops its motors by itself after some seconds.
func (p *sony) again() time.Duration { return 2 * time.Second }

// lengthen asks for the long reports, without which the motors do nothing.
func (p *sony) lengthen(d device, feature byte) {
	if !p.long.Load() {
		d.feature(feature)
		time.Sleep(10 * time.Millisecond)
	}
}

// address returns the address of a pad in one of its feature reports.
func address(report []byte) string {
	if len(report) < 7 {
		return ""
	}
	var a [6]byte
	for i := range a {
		a[i] = report[6-i]
	}
	return hexAddress(a)
}

// hexAddress returns an address as Windows writes it in a serial number, or ""
// for zeros.
func hexAddress(a [6]byte) string {
	if a == ([6]byte{}) {
		return ""
	}
	const digits = "0123456789abcdef"
	var s [12]byte
	for i, b := range a {
		s[2*i], s[2*i+1] = digits[b>>4], digits[b&15]
	}
	return string(s[:])
}

// hat are the buttons of a D-pad that tells its direction, from up and clockwise.
var hat = [8]gamepad.Buttons{
	gamepad.DPadUp.Mask(), gamepad.DPadUp.Mask() | gamepad.DPadRight.Mask(),
	gamepad.DPadRight.Mask(), gamepad.DPadRight.Mask() | gamepad.DPadDown.Mask(),
	gamepad.DPadDown.Mask(), gamepad.DPadDown.Mask() | gamepad.DPadLeft.Mask(),
	gamepad.DPadLeft.Mask(), gamepad.DPadLeft.Mask() | gamepad.DPadUp.Mask(),
}

// The bits of the buttons, from the lowest; NumButtons is none.
var (
	none = gamepad.NumButtons
	// sonyButtons are of the three bytes of every report. The low half of the
	// first is the D-pad, and L2 and R2 are also axes. The last has the touchpad
	// and, on some, the microphone and the paddles.
	sonyButtons = [3][8]gamepad.Button{
		{none, none, none, none, gamepad.West, gamepad.South, gamepad.East, gamepad.North},
		{gamepad.LeftShoulder, gamepad.RightShoulder, none, none, gamepad.Back, gamepad.Start, gamepad.LeftStick, gamepad.RightStick},
		{gamepad.Guide, none, none, none, none, none, none, none},
	}
)

// pressed returns the buttons whose bits are set in b.
func pressed(names *[8]gamepad.Button, b byte) (s gamepad.Buttons) {
	for i, n := range names {
		if b&(1<<i) != 0 && n != none {
			s |= n.Mask()
		}
	}
	return s
}

// sonyState returns the state of the sticks, left and right, the triggers, and
// the three bytes of buttons.
func sonyState(sticks, triggers, buttons []byte) gamepad.State {
	axis := func(v byte) float32 { return (float32(v) - 127.5) / 127.5 }
	s := gamepad.State{
		LeftX: axis(sticks[0]), LeftY: axis(sticks[1]), RightX: axis(sticks[2]), RightY: axis(sticks[3]),
		LeftTrigger: float32(triggers[0]) / 255, RightTrigger: float32(triggers[1]) / 255,
	}
	// Some arcade sticks have only the buttons.
	if triggers[0] == 0 && buttons[1]&0x04 != 0 {
		s.LeftTrigger = 1
	}
	if triggers[1] == 0 && buttons[1]&0x08 != 0 {
		s.RightTrigger = 1
	}
	if h := buttons[0] & 0x0f; h < 8 {
		s.Buttons = hat[h]
	}
	for i := range sonyButtons {
		s.Buttons |= pressed(&sonyButtons[i], buttons[i])
	}
	return s
}

// The reports by Bluetooth end with a CRC-32, which counts the header of the
// transaction too: these are the ones of 0xA1, for what comes, and of 0xA2, for
// what goes.
const (
	comes = 0x73d37cf3
	goes  = 0xeada2d49
)

func intact(report []byte) bool {
	n := len(report) - 4
	return crc32.Update(comes, crc32.IEEETable, report[:n]) == binary.LittleEndian.Uint32(report[n:])
}

func sign(report []byte) {
	n := len(report) - 4
	binary.LittleEndian.PutUint32(report[n:], crc32.Update(goes, crc32.IEEETable, report[:n]))
}

// dualShock is a DualShock 4.
type dualShock struct {
	sony
	adapter bool
	signed  uint16 // how many reports had a good checksum, less the bad ones
}

func newDualShock(m model, bluetooth bool) protocol {
	return &dualShock{sony: sony{bluetooth: bluetooth}, adapter: m.adapter}
}

func (p *dualShock) start(d device) (string, bool) {
	if p.bluetooth || p.adapter {
		return "", true
	}
	return address(d.feature(0x12)), true
}

// steady: SDL knows pads of other makes that send the simple report only when
// something changes.
func (p *dualShock) steady() bool { return !p.bluetooth || p.long.Load() }

const longReport = 78 // the length that is signed, by Bluetooth

func (p *dualShock) parse(r []byte) (gamepad.State, bool) {
	switch {
	case len(r) >= 10 && r[0] == 0x01:
		if !p.bluetooth && len(r) > 31 && r[31]&0x04 != 0 {
			return gamepad.State{}, false // the adapter has no pad
		}
		p.long.Store(false)
		r = r[1:]
	case p.bluetooth && len(r) >= longReport && r[0] >= 0x11 && r[0] <= 0x19 && r[1]&0x80 != 0:
		// Some pads do not sign.
		if intact(r[:longReport]) {
			p.signed = min(p.signed+1, 1000)
		} else {
			if p.signed > 0 {
				p.signed--
			}
			if p.signed >= 3 {
				return gamepad.State{}, false
			}
		}
		p.long.Store(true)
		r = r[3:]
	default:
		return gamepad.State{}, false
	}
	return sonyState(r[0:4], r[7:9], r[4:7]), true
}

func (p *dualShock) rumble(d device, low, high uint8) {
	const motors = 0x01 // what the report sets: not the light
	if !p.bluetooth {
		d.write([]byte{0: 0x05, 1: motors, 4: high, 5: low, 31: 0})
		return
	}
	p.lengthen(d, 0x02)
	r := []byte{0: 0x11, 1: 0xC0 | 4, 3: motors, 6: high, 7: low, longReport - 1: 0} // 4 ms from a report to the next
	sign(r)
	d.write(r)
}

// dualSense is a DualSense or a DualSense Edge.
type dualSense struct {
	sony
	edge bool
	old  bool // its firmware has the first way to rumble alone
}

func newDualSense(m model, bluetooth bool) protocol {
	return &dualSense{sony: sony{bluetooth: bluetooth}, edge: m.edge}
}

func (p *dualSense) start(d device) (string, bool) {
	if p.bluetooth {
		return "", true
	}
	if r := d.feature(0x20); len(r) >= 46 && !p.edge {
		p.old = binary.LittleEndian.Uint16(r[44:]) < 0x0224
	}
	return address(d.feature(0x09)), true
}

func (p *dualSense) steady() bool { return true }

func (p *dualSense) parse(r []byte) (gamepad.State, bool) {
	switch {
	case p.bluetooth && len(r) >= 10 && r[0] == 0x01:
		p.long.Store(false)
		return sonyState(r[1:5], r[8:10], r[5:8]), true
	case !p.bluetooth && len(r) >= 12 && r[0] == 0x01:
		r = r[1:]
	case p.bluetooth && len(r) >= longReport && r[0] == 0x31 && intact(r[:longReport]):
		p.long.Store(true)
		r = r[2:]
	default:
		return gamepad.State{}, false
	}
	return sonyState(r[0:4], r[4:6], r[7:10]), true
}

func (p *dualSense) rumble(d device, low, high uint8) {
	var r []byte
	var e []byte // the effects
	if p.bluetooth {
		p.lengthen(d, 0x20)
		r = []byte{0: 0x31, 2: 0x10, longReport - 1: 0}
		e = r[3:]
	} else {
		r = []byte{0: 0x02, 47: 0}
		e = r[1:]
	}
	// Without these bits the pad goes back to the haptics of its sound.
	if low != 0 || high != 0 {
		e[0] = 0x02
		if p.old {
			e[0] |= 0x01
			low, high = low>>1, high>>1 // as strong as the others
		} else {
			e[38] = 0x04
		}
		e[2], e[3] = high, low
	}
	if p.bluetooth {
		sign(r)
	}
	d.write(r)
}
