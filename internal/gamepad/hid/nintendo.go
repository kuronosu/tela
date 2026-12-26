// The reports of the Switch Pro Controller, and the table of its rumble, are
// ported from SDL (src/joystick/hidapi/SDL_hidapi_switch.c,
// https://github.com/libsdl-org/SDL), and altered: rewritten in Go, without
// lights, sensors, Joy-Cons and other makes.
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
	"time"

	"github.com/kuronosu/tela/internal/gamepad"
)

// The IDs of the reports that a Switch Pro sends, and of those that it takes.
const (
	proReply  = 0x21 // to a command
	proFull   = 0x30
	proSimple = 0x3F // by Bluetooth at the start: only on a change, and without calibration
	proUSBAck = 0x81

	proCommand = 0x01 // with the rumble
	proRumble  = 0x10
	proUSB     = 0x80
)

// Its commands.
const (
	cmdMode    = 0x03
	cmdMemory  = 0x10
	cmdVibrate = 0x48

	usbStatus    = 0x01
	usbHandshake = 0x02
	usbSpeed     = 0x03
	usbOnly      = 0x04 // it stays with USB, and begins to send
)

// Where its memory has the calibration of the sticks: the user's and the
// factory's.
const (
	userSticks, userLen       = 0x8010, 22
	factorySticks, factoryLen = 0x603D, 18
)

const (
	tries     = 5
	replyTime = 100 * time.Millisecond // it takes some 30 ms
)

type switchPro struct {
	bluetooth bool
	full      bool // the last report was a full one
	wasFull   bool // the first one was: another program uses it
	began     bool // a first one came
	count     byte
	motors    [8]byte
	sticks    [2]stick
}

// stick is the calibration of a stick: its center, and its way to each side.
type stick struct{ x, y axis }

type axis struct{ center, below, above int }

func newSwitchPro(_ model, bluetooth bool) protocol {
	return &switchPro{bluetooth: bluetooth, motors: vibration(0, 0), sticks: [2]stick{defaultStick, defaultStick}}
}

// defaultStick is for a pad that does not tell its own.
var defaultStick = stick{axis{2048, 1433, 1433}, axis{2048, 1433, 1433}}

func (p *switchPro) start(d device) (address string, ok bool) {
	if !p.bluetooth {
		r := p.askUSB(d, usbStatus)
		if len(r) < 10 {
			return "", false
		}
		var a [6]byte
		for i := range a {
			a[i] = r[9-i]
		}
		address = hexAddress(a)
		p.askUSB(d, usbHandshake)
		p.askUSB(d, usbSpeed)
		p.askUSB(d, usbHandshake)
		d.write([]byte{proUSB, usbOnly}) // it has no reply
	}
	user := p.memory(d, userSticks, userLen)
	if user == nil {
		return address, false
	}
	p.calibrate(user, p.memory(d, factorySticks, factoryLen))
	p.ask(d, cmdVibrate, 1)
	p.ask(d, cmdMode, proFull)
	if !p.bluetooth {
		d.write([]byte{proUSB, usbOnly})
	}
	return address, true
}

// stop goes back to the reports that other programs know, those of a pad that has
// just been connected.
func (p *switchPro) stop(d device) {
	if p.bluetooth && !p.wasFull {
		d.write(p.command(cmdMode, proSimple))
	}
}

// askUSB sends a command of the cable and returns its reply, or nil.
func (p *switchPro) askUSB(d device, id byte) []byte {
	return p.await(d, func() []byte { return []byte{proUSB, id} }, func(r []byte) bool {
		return len(r) > 1 && r[0] == proUSBAck && r[1] == id
	})
}

// ask sends a command and returns the data of its reply, or nil.
func (p *switchPro) ask(d device, id byte, args ...byte) []byte {
	r := p.await(d, func() []byte { return p.command(id, args...) }, func(r []byte) bool {
		// The reply to a read of the memory has its place and its length.
		return len(r) >= 15+len(args) && r[0] == proReply && r[13]&0x80 != 0 && r[14] == id &&
			(id != cmdMemory || string(r[15:15+len(args)]) == string(args))
	})
	if r == nil {
		return nil
	}
	return r[15:]
}

func (p *switchPro) await(d device, command func() []byte, is func([]byte) bool) []byte {
	for range tries {
		if d.write(command()) != nil {
			return nil
		}
		for end := time.Now().Add(replyTime); ; {
			r, err := d.read(max(0, time.Until(end)))
			if err != nil {
				return nil
			}
			if is(r) {
				return r
			}
			if len(r) > 0 && !p.began && (r[0] == proFull || r[0] == proSimple) {
				p.began, p.wasFull = true, r[0] == proFull
			}
			if !time.Now().Before(end) {
				break
			}
		}
	}
	return nil
}

func (p *switchPro) command(id byte, args ...byte) []byte {
	r := append([]byte{proCommand, p.next()}, p.motors[:]...)
	return append(append(r, id), args...)
}

// next numbers a report, from 0 to 15.
func (p *switchPro) next() byte {
	n := p.count
	p.count = (n + 1) & 15
	return n
}

// memory returns a copy of n bytes of the pad's memory, or nil.
func (p *switchPro) memory(d device, at uint32, n byte) []byte {
	r := p.ask(d, cmdMemory, append(binary.LittleEndian.AppendUint32(nil, at), n)...)
	if len(r) < 5+int(n) {
		return nil
	}
	return append([]byte(nil), r[5:5+int(n)]...)
}

// calibrate takes the calibration that the user made in a console, whose sticks
// have a mark each, or else the factory's. A stick is six numbers of 12 bits, in
// another order in each.
func (p *switchPro) calibrate(user, factory []byte) {
	for i := range p.sticks {
		var c []byte
		if u := user[11*i:]; u[0] == 0xB2 && u[1] == 0xA1 {
			c = u[2:11]
		} else if factory != nil {
			c = factory[9*i:][:9]
		} else {
			continue
		}
		x0, y0 := pair(c[0:])
		x1, y1 := pair(c[3:])
		x2, y2 := pair(c[6:])
		if i == 0 {
			p.sticks[i] = stick{newAxis(x1, x2, x0), newAxis(y1, y2, y0)}
		} else {
			p.sticks[i] = stick{newAxis(x0, x1, x2), newAxis(y0, y1, y2)}
		}
	}
}

// pair returns the two numbers of 12 bits in three bytes.
func pair(b []byte) (x, y int) {
	return int(b[0]) | int(b[1]&15)<<8, int(b[1]>>4) | int(b[2])<<4
}

// newAxis returns the calibration of an axis, without the numbers that were never
// written, or that make no sense.
func newAxis(center, below, above int) axis {
	a := axis{center, below, above}
	if a.center == 0xFFF || a.center == 0 {
		a.center = 2048
	}
	if a.below == 0xFFF || a.below == 0 {
		a.below = max(1, a.center*7/10)
	}
	if a.above == 0xFFF || a.above == 0 {
		a.above = max(1, a.center*7/10)
	}
	return a
}

func (a axis) value(v int) float32 {
	if v -= a.center; v < 0 {
		return max(-1, float32(v)/float32(a.below))
	}
	return min(1, float32(v)/float32(a.above))
}

// The bits of its buttons, by their place: B is the lowest of the four, and A is
// on the right. ZL and ZR, the triggers, have no axis.
var (
	proButtons = [3][8]gamepad.Button{
		{gamepad.West, gamepad.North, gamepad.South, gamepad.East, none, none, gamepad.RightShoulder, gamepad.RightTrigger},
		{gamepad.Back, gamepad.Start, gamepad.RightStick, gamepad.LeftStick, gamepad.Guide, none, none, none},
		{gamepad.DPadDown, gamepad.DPadUp, gamepad.DPadRight, gamepad.DPadLeft, none, none, gamepad.LeftShoulder, gamepad.LeftTrigger},
	}
	proSimpleButtons = [2][8]gamepad.Button{
		{gamepad.South, gamepad.East, gamepad.West, gamepad.North, gamepad.LeftShoulder, gamepad.RightShoulder, gamepad.LeftTrigger, gamepad.RightTrigger},
		{gamepad.Back, gamepad.Start, gamepad.LeftStick, gamepad.RightStick, gamepad.Guide, none, none, none},
	}
)

func (p *switchPro) steady() bool { return p.full }

func (p *switchPro) parse(r []byte) (s gamepad.State, ok bool) {
	switch {
	case len(r) >= 12 && r[0] == proFull:
		p.full = true
		for i := range proButtons {
			s.Buttons |= pressed(&proButtons[i], r[3+i])
		}
		x, y := pair(r[6:])
		s.LeftX, s.LeftY = p.sticks[0].x.value(x), -p.sticks[0].y.value(y)
		x, y = pair(r[9:])
		s.RightX, s.RightY = p.sticks[1].x.value(x), -p.sticks[1].y.value(y)
	case len(r) >= 12 && r[0] == proSimple:
		p.full = false
		for i := range proSimpleButtons {
			s.Buttons |= pressed(&proSimpleButtons[i], r[1+i])
		}
		if r[3] < 8 {
			s.Buttons |= hat[r[3]]
		}
		// 16 bits, and down is positive.
		v := func(i int) float32 { return defaultStick.x.value(int(binary.LittleEndian.Uint16(r[i:])) >> 4) }
		s.LeftX, s.LeftY, s.RightX, s.RightY = v(4), v(6), v(8), v(10)
	default:
		return s, false
	}
	// A trigger without an axis is an axis all the way (gamepad.State).
	if s.Buttons.Has(gamepad.LeftTrigger) {
		s.LeftTrigger = 1
	}
	if s.Buttons.Has(gamepad.RightTrigger) {
		s.RightTrigger = 1
	}
	return s, true
}

// again is SDL's: this pad stops its motors at once.
func (p *switchPro) again() time.Duration { return 50 * time.Millisecond }

func (p *switchPro) rumble(d device, low, high uint8) {
	p.motors = vibration(low, high)
	d.write(append([]byte{proRumble, p.next()}, p.motors[:]...))
}

// amplitudes are the steps of a motor, of 65535 (SDL, from
// https://github.com/dekuNukem/Nintendo_Switch_Reverse_Engineering).
var amplitudes = [101]uint16{
	0, 514, 775, 921, 1096, 1303, 1550, 1843, 2192, 2606, 3100, 3686, 4383, 5213, 6199,
	7372, 7698, 8039, 8395, 8767, 9155, 9560, 9984, 10426, 10887, 11369, 11873, 12398, 12947, 13520,
	14119, 14744, 15067, 15397, 15734, 16079, 16431, 16790, 17158, 17534, 17918, 18310, 18711, 19121, 19540,
	19967, 20405, 20851, 21308, 21775, 22251, 22739, 23236, 23745, 24265, 24797, 25340, 25894, 26462, 27041,
	27633, 28238, 28856, 29488, 30134, 30794, 31468, 32157, 32861, 33581, 34316, 35068, 35836, 36620, 37422,
	38242, 39079, 39935, 40809, 41703, 42616, 43549, 44503, 45477, 46473, 47491, 48531, 49593, 50679, 51789,
	52923, 54082, 55266, 56476, 57713, 58977, 60268, 61588, 62936, 64315, 65535,
}

// vibration returns the data of a rumble, the same for the left motor and the
// right: a high wave and a low one, at SDL's frequencies, each with its amplitude.
func vibration(low, high uint8) (v [8]byte) {
	step := func(speed uint8) uint16 {
		n := uint16(0)
		for amplitudes[n] < uint16(speed)*257 {
			n++
		}
		return n
	}
	b := [4]byte{0x00, 0x01, 0x40, 0x40} // at rest
	if low != 0 || high != 0 {
		h, l := step(high), step(low)
		b = [4]byte{0x74, byte(h * 2), 0x3D | byte(l&1)<<7, byte(0x40 + l/2)}
	}
	copy(v[:4], b[:])
	copy(v[4:], b[:])
	return v
}
