// Package gamecontroller reads the gamepads of macOS (ADR-407), over Apple's
// GameController framework through purego. system_darwin.go is the framework;
// the rest runs anywhere, for the tests.
//
// The framework calls a block for each change of an element, on a queue of this
// package's: no app's main thread is waited for, and each block carries the
// value of its button, so a press that is over before the block runs is told all
// the same. The list of controllers is looked at twice a second instead of
// waiting for its notifications, which come through the main run loop: the child
// of tela dev has none. While the driver is inactive it has no blocks and looks
// at nothing.
package gamecontroller

import (
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/kuronosu/tela/internal/gamepad"
)

// period is the time between two looks at the list of controllers.
const period = 500 * time.Millisecond

// system is what the driver asks of the framework.
type system interface {
	// start makes the framework look for controllers and tell their changes
	// also while another app is in front; stop ends the second.
	start()
	stop()
	// look calls f with the controllers of now. A key names the same one while
	// it is open.
	look(f func(keys []uintptr))
	// open returns a controller of a look, during it, or nil for one that is
	// not a gamepad.
	open(key uintptr) controller
}

type controller interface {
	name() string
	state() gamepad.State
	// listen calls change with each change, in order, on a thread of the
	// system's, until quiet. One call may still be on its way then.
	listen(change func(edit func(*gamepad.State)))
	quiet()
	// rumble is gamepad.Driver's.
	rumble(low, high float32, d time.Duration)
	close()
}

var lastID atomic.Uint64

type driver struct {
	sys  system
	sink gamepad.Sink

	// mu guards the pads and is held in calls to the framework, so no block of
	// it takes mu.
	mu   sync.Mutex
	pads map[uintptr]*pad

	stop, stopped chan struct{} // of the goroutine that looks, nil while inactive
}

// pad is a connected gamepad.
type pad struct {
	id gamepad.ID
	controller

	mu   sync.Mutex // held while the sink is told, by blocks too
	on   bool
	held gamepad.State // as it was told
}

func newDriver(sys system, sink gamepad.Sink) *driver {
	sys.start()
	return &driver{sys: sys, sink: sink, pads: map[uintptr]*pad{}}
}

// SetActive implements gamepad.Driver.
func (d *driver) SetActive(active bool) {
	if active == (d.stop != nil) {
		return
	}
	if active {
		d.mu.Lock()
		for _, p := range d.pads {
			d.follow(p)
		}
		d.mu.Unlock()
		d.look() // before returning: what is held now is no press
		d.stop, d.stopped = make(chan struct{}), make(chan struct{})
		go d.run(d.stop, d.stopped)
		return
	}
	close(d.stop)
	<-d.stopped
	d.stop = nil
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, p := range d.pads {
		p.leave()
	}
}

func (d *driver) run(stop, stopped chan struct{}) {
	defer close(stopped)
	t := time.NewTicker(period)
	defer t.Stop()
	for {
		select {
		case <-t.C:
			d.look()
		case <-stop:
			return
		}
	}
}

// look tells the controllers that came and went.
func (d *driver) look() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.sys.look(func(keys []uintptr) {
		for key, p := range d.pads {
			if !slices.Contains(keys, key) {
				delete(d.pads, key)
				p.leave()
				p.close()
				d.sink.Disconnected(p.id)
			}
		}
		for _, key := range keys {
			if d.pads[key] != nil {
				continue
			}
			if c := d.sys.open(key); c != nil {
				p := &pad{id: gamepad.ID(lastID.Add(1)), controller: c}
				d.pads[key] = p
				d.sink.Connected(p.id, c.name())
				d.follow(p)
			}
		}
	})
}

// follow tells how p is held, now and at each change.
func (d *driver) follow(p *pad) {
	change := func(edit func(*gamepad.State)) {
		p.mu.Lock()
		defer p.mu.Unlock()
		if !p.on {
			return
		}
		s := p.held
		if edit(&s); s != p.held {
			p.held = s
			d.sink.State(p.id, s)
		}
	}
	p.mu.Lock()
	p.on = true
	p.mu.Unlock()
	p.listen(change) // before the state, so that nothing is missed between them
	change(func(s *gamepad.State) { *s = p.state() })
}

// leave ends follow: nothing is told of p after it returns.
func (p *pad) leave() {
	p.mu.Lock()
	p.on = false
	p.mu.Unlock()
	p.quiet()
}

// Rumble implements gamepad.Driver.
func (d *driver) Rumble(id gamepad.ID, low, high float32, dur time.Duration) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, p := range d.pads {
		if p.id == id {
			p.rumble(low, high, dur)
		}
	}
}

// Close implements gamepad.Driver.
func (d *driver) Close() {
	d.SetActive(false)
	d.mu.Lock()
	defer d.mu.Unlock()
	for key, p := range d.pads {
		p.close()
		delete(d.pads, key)
	}
	d.sys.stop()
}

// faces are the places of the framework's buttons A, B, X and Y. It names them
// by their place on an Xbox pad, but on Nintendo's by the letter that they have:
// SDL's findings (IOS_JoystickGetGamepadMapping), with its names of the products.
func faces(product string) [4]gamepad.Button {
	switch product {
	case "Switch Pro Controller", "Nintendo Switch Joy-Con (L/R)":
		return [...]gamepad.Button{gamepad.East, gamepad.South, gamepad.North, gamepad.West}
	case "Nintendo Switch Joy-Con (L)", "Nintendo Switch Joy-Con (R)": // held sideways
		return [...]gamepad.Button{gamepad.South, gamepad.West, gamepad.East, gamepad.North}
	}
	return [...]gamepad.Button{gamepad.South, gamepad.East, gamepad.West, gamepad.North}
}

// setButton and setTrigger are the edits of an element.
func setButton(b gamepad.Button, down bool) func(*gamepad.State) {
	return func(s *gamepad.State) {
		if down {
			s.Buttons |= b.Mask()
		} else {
			s.Buttons &^= b.Mask()
		}
	}
}

func setTrigger(b gamepad.Button, v float32) func(*gamepad.State) {
	return func(s *gamepad.State) {
		if b == gamepad.LeftTrigger {
			s.LeftTrigger = v
		} else {
			s.RightTrigger = v
		}
	}
}

// setSticks takes the axes of the framework, whose Y is up.
func setSticks(leftX, leftY, rightX, rightY float32) func(*gamepad.State) {
	return func(s *gamepad.State) {
		s.LeftX, s.LeftY, s.RightX, s.RightY = leftX, 0-leftY, rightX, 0-rightY // 0-y is never -0
	}
}
