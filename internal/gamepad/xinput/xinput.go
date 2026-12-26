// Package xinput is the gamepad driver of Windows for the pads of XInput (ADR-407):
// xinput1_4.dll, or xinput9_1_0.dll where it is missing. SDL's XInput driver
// was the reference.
//
// XInput has four slots and only answers when it is asked. While somebody
// listens, one goroutine asks for the connected pads every [pollEvery], and for
// one empty slot every [lookEvery], since that is slow; it sleeps on Go's
// timers, which are of high resolution since Windows 10 1803 and leave the
// system's own resolution alone. Otherwise it waits for a call, without a timer.
//
// The rules are in this file, over a small [system]; system_windows.go has the
// calls.
package xinput

import (
	"sync"
	"sync/atomic"
	"time"

	"github.com/kuronosu/tela/internal/gamepad"
)

const (
	slots = 4 // XUSER_MAX_COUNT

	// pollEvery is several times a frame, for a quick press and an even motion.
	pollEvery = 4 * time.Millisecond
	// lookEvery is how often one slot is looked at for a new pad: each one's
	// turn comes every two seconds.
	lookEvery = 500 * time.Millisecond
)

// system is the part of XInput that the driver uses.
type system interface {
	// state reads a slot, and reports whether it has a pad.
	state(slot int, s *rawState) bool
	// subtype returns a pad's XINPUT_DEVSUBTYPE.
	subtype(slot int) uint8
	// vibrate sets the speed of the motors: low is the left one.
	vibrate(slot int, low, high uint16)
}

// rawState is XINPUT_STATE, with the reserved word that XInputGetStateEx may
// write after it.
type rawState struct {
	packet uint32
	pad    rawPad
	_      uint32
}

// rawPad is XINPUT_GAMEPAD. Its Y axes go up.
type rawPad struct {
	buttons                      uint16
	leftTrigger, rightTrigger    uint8
	leftX, leftY, rightX, rightY int16
}

// buttons are the bits of XINPUT_GAMEPAD.wButtons in their order. 0x0800 is
// none, and 0x0400, Guide, comes only from XInputGetStateEx.
var buttons = [16]gamepad.Button{
	gamepad.DPadUp, gamepad.DPadDown, gamepad.DPadLeft, gamepad.DPadRight,
	gamepad.Start, gamepad.Back, gamepad.LeftStick, gamepad.RightStick,
	gamepad.LeftShoulder, gamepad.RightShoulder, gamepad.Guide, gamepad.NumButtons,
	gamepad.South, gamepad.East, gamepad.West, gamepad.North,
}

func (p rawPad) state() gamepad.State {
	s := gamepad.State{
		LeftX: axis(int(p.leftX)), LeftY: axis(-int(p.leftY)),
		RightX: axis(int(p.rightX)), RightY: axis(-int(p.rightY)),
		LeftTrigger: float32(p.leftTrigger) / 255, RightTrigger: float32(p.rightTrigger) / 255,
	}
	for i, b := range buttons {
		if p.buttons&(1<<i) != 0 && b != gamepad.NumButtons {
			s.Buttons |= b.Mask()
		}
	}
	return s
}

// axis takes a value from -32768 to 32768.
func axis(v int) float32 { return float32(max(-32767, min(v, 32767))) / 32767 }

// name names a pad by its subtype, all that XInput tells of it.
func name(subtype uint8) string {
	switch subtype {
	case 0x02:
		return "Xbox racing wheel"
	case 0x03, 0x13: // arcade stick, arcade pad
		return "Xbox arcade controller"
	case 0x04:
		return "Xbox flight stick"
	case 0x05:
		return "Xbox dance pad"
	case 0x06, 0x07, 0x0B: // guitar, its alternate, bass
		return "Xbox guitar"
	case 0x08:
		return "Xbox drum kit"
	}
	return "Xbox controller"
}

// connections counts the pads of every driver, as an ID is never used again.
var connections atomic.Uint64

// driver is a gamepad.Driver. Its methods leave word for run, which makes every
// call to the system and to the sink.
type driver struct {
	sys  system
	sink gamepad.Sink
	wake chan struct{} // for run: something changed
	done chan struct{} // run ended

	mu     sync.Mutex
	active bool
	closed bool
	orders [slots]order
	ready  chan struct{} // closed when run has read the pads, for SetActive

	// run's.
	on     bool // it follows the pads
	pads   [slots]pad
	look   int // the next slot to look at for a new pad
	lookAt time.Time
	raw    rawState // here, as a local one would be allocated at each poll
}

// order is a rumble for run. Its id tells the slot, and is 0 without one.
type order struct {
	id        gamepad.ID
	low, high uint16
	until     time.Time
}

// pad is what a slot has.
type pad struct {
	id        gamepad.ID // slots*n + slot, or 0 without a pad
	raw       rawState
	told      gamepad.State
	low, high uint16
	until     time.Time // the motors stop; zero while they are still
}

func newDriver(sys system, sink gamepad.Sink) *driver {
	d := &driver{sys: sys, sink: sink, wake: make(chan struct{}, 1), done: make(chan struct{})}
	go d.run()
	return d
}

// SetActive implements gamepad.Driver. It waits for the first look at the pads,
// a few calls to the system, which tells what was held from before.
func (d *driver) SetActive(active bool) {
	var ready chan struct{}
	d.mu.Lock()
	if active && !d.active {
		ready = make(chan struct{})
	}
	d.active, d.ready = active, ready
	d.mu.Unlock()
	d.signal()
	if ready != nil {
		<-ready
	}
}

// Rumble implements gamepad.Driver.
func (d *driver) Rumble(id gamepad.ID, low, high float32, t time.Duration) {
	d.mu.Lock()
	d.orders[id%slots] = order{id: id, low: speed(low), high: speed(high), until: time.Now().Add(t)}
	d.mu.Unlock()
	d.signal()
}

func speed(v float32) uint16 { return uint16(v*65535 + 0.5) }

// Close implements gamepad.Driver.
func (d *driver) Close() {
	d.mu.Lock()
	d.closed = true
	d.mu.Unlock()
	d.signal()
	<-d.done
}

func (d *driver) signal() {
	select {
	case d.wake <- struct{}{}:
	default:
	}
}

func (d *driver) run() {
	defer close(d.done)
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		d.mu.Lock()
		active, closed, orders, ready := d.active, d.closed, d.orders, d.ready
		d.orders, d.ready = [slots]order{}, nil
		d.mu.Unlock()
		if closed {
			for i := range d.pads {
				d.motors(i, 0, 0)
			}
			return
		}
		now := time.Now()
		if active {
			d.follow(now)
		}
		if ready != nil {
			close(ready)
		}
		d.on = active
		d.rumble(now, &orders)
		if next := d.next(now); next.IsZero() {
			timer.Stop()
		} else {
			timer.Reset(time.Until(next))
		}
		select {
		case <-d.wake:
		case <-timer.C:
		}
	}
}

// follow reads the pads, and looks for a new one: in every slot when the driver
// has just become active, else in the one whose turn it is.
func (d *driver) follow(now time.Time) {
	turn := -1
	if !now.Before(d.lookAt) {
		turn = d.look
		d.look = (d.look + 1) % slots
		d.lookAt = now.Add(lookEvery)
	}
	for i := range d.pads {
		if d.pads[i].id != 0 || i == turn || !d.on {
			d.read(i)
		}
	}
}

// read asks for a slot and tells what changed.
func (d *driver) read(i int) {
	p := &d.pads[i]
	if !d.sys.state(i, &d.raw) {
		if p.id != 0 {
			d.sink.Disconnected(p.id)
			*p = pad{}
		}
		return
	}
	if p.id == 0 {
		p.id = gamepad.ID(connections.Add(1)*slots + uint64(i))
		d.sink.Connected(p.id, name(d.sys.subtype(i)))
	} else if d.raw == p.raw {
		// Not the packet number alone: XInput over GameInput never changes it (SDL).
		return
	}
	p.raw = d.raw
	if s := d.raw.pad.state(); s != p.told {
		p.told = s
		d.sink.State(p.id, s)
	}
}

// rumble does what was ordered, and stops the motors whose time is over.
func (d *driver) rumble(now time.Time, orders *[slots]order) {
	for i := range d.pads {
		p := &d.pads[i]
		if o := &orders[i]; o.id != 0 && o.id == p.id {
			p.until = o.until
			d.motors(i, o.low, o.high)
		}
		if !now.Before(p.until) {
			d.motors(i, 0, 0)
		}
	}
}

// motors sets the motors of a pad, if they do not go at that speed already: an
// app may ask for it in every frame.
func (d *driver) motors(i int, low, high uint16) {
	p := &d.pads[i]
	if p.low != low || p.high != high {
		p.low, p.high = low, high
		d.sys.vibrate(i, low, high)
	}
	if low == 0 && high == 0 {
		p.until = time.Time{}
	}
}

// next returns when run has something to do, or zero if it waits for a call.
func (d *driver) next(now time.Time) time.Time {
	var next time.Time
	if d.on {
		next = d.lookAt
	}
	for i := range d.pads {
		if d.on && d.pads[i].id != 0 {
			next = now.Add(pollEvery) // and a look that is due waits for it
		}
	}
	for i := range d.pads {
		if until := d.pads[i].until; !until.IsZero() && (next.IsZero() || until.Before(next)) {
			next = until
		}
	}
	return next
}
