package webpad

import (
	"math"
	"sync"
	"sync/atomic"
	"syscall/js"
	"time"

	"github.com/kuronosu/tela/internal/gamepad"
)

// period is the milliseconds between two looks at the pads. The API has no
// event for a button: a page asks. Chromium itself reads the pads every 4 ms
// (kPollingIntervalMilliseconds of its GamepadProvider), and 4 ms is the
// shortest timer of a page in front, which Chromium keeps to: 250 looks a
// second, of some 14 µs. Once a frame would lose a press that begins and ends
// between two of them.
const period = 4

// maxEffect is the longest effect that Chromium plays, in milliseconds; it
// refuses a longer one.
const maxEffect = 5000

var lastID atomic.Uint64

// Driver reads the pads of the page.
//
// A call of getGamepads or addEventListener may run the listeners before it
// returns, so none is made with mu held.
type Driver struct {
	sink          gamepad.Sink
	changed, gone js.Func // a pad came, or went
	tick          js.Func

	mu     sync.Mutex
	active bool
	timer  js.Value     // of setInterval, undefined without one
	pads   map[int]*pad // by index
}

type pad struct {
	id      gamepad.ID
	name    string  // the browser's id of it
	at      float64 // its timestamp when it was last read
	state   gamepad.State
	shaking bool
}

// Open returns the page's driver, or nil if the browser gives it no pads.
func Open(sink gamepad.Sink) gamepad.Driver {
	nav := js.Global().Get("navigator")
	if !nav.Truthy() || nav.Get("getGamepads").Type() != js.TypeFunction {
		return nil
	}
	d := &Driver{sink: sink, pads: map[int]*pad{}}
	d.changed = js.FuncOf(func(js.Value, []js.Value) any { d.look(); return nil })
	d.tick = js.FuncOf(func(js.Value, []js.Value) any { d.look(); return nil })
	d.gone = js.FuncOf(func(_ js.Value, args []js.Value) any {
		// Another pad may have its index already.
		if gp := args[0].Get("gamepad"); gp.Truthy() {
			d.mu.Lock()
			d.drop(gp.Get("index").Int())
			d.mu.Unlock()
		}
		d.look()
		return nil
	})
	return d
}

// try runs f and drops what it throws.
func try(f func()) {
	defer func() {
		switch x := recover().(type) {
		case nil, js.Error:
		default:
			panic(x)
		}
	}()
	f()
}

// gamepads returns what the browser has at each index, null for none. A
// permissions policy makes it throw: then there are none.
func gamepads() (list []js.Value) {
	try(func() {
		v := js.Global().Get("navigator").Call("getGamepads")
		for i := range v.Length() {
			list = append(list, v.Index(i))
		}
	})
	return list
}

// SetActive implements gamepad.Driver. Without listeners Chromium stops
// reading the pads too.
func (d *Driver) SetActive(active bool) {
	d.mu.Lock()
	same := d.active == active
	d.active = active
	d.schedule()
	d.mu.Unlock()
	if same {
		return
	}
	method := "removeEventListener"
	if active {
		method = "addEventListener"
	}
	js.Global().Call(method, "gamepadconnected", d.changed)
	js.Global().Call(method, "gamepaddisconnected", d.gone)
	if active {
		d.look() // before returning: what is held now is no press
	}
}

// schedule keeps the timer while there is a pad to look at; d.mu is held.
func (d *Driver) schedule() {
	need := d.active && len(d.pads) > 0
	switch {
	case need && d.timer.IsUndefined():
		d.timer = js.Global().Call("setInterval", d.tick, period)
	case !need && !d.timer.IsUndefined():
		js.Global().Call("clearInterval", d.timer)
		d.timer = js.Undefined()
	}
}

// look tells what changed since the last one.
func (d *Driver) look() {
	d.mu.Lock()
	active := d.active
	d.mu.Unlock()
	if !active {
		return
	}
	list := gamepads()
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.active {
		return
	}
	for i := range d.pads {
		if i >= len(list) {
			d.drop(i)
		}
	}
	for i, gp := range list {
		d.read(i, gp)
	}
	d.schedule()
}

// read tells the pad of an index; d.mu is held.
func (d *Driver) read(i int, gp js.Value) {
	if !gp.Truthy() {
		d.drop(i)
		return
	}
	p, at := d.pads[i], gp.Get("timestamp").Float()
	if p != nil && p.at == at {
		return // most looks end here
	}
	name := gp.Get("id").String()
	if !gp.Get("connected").Bool() || gp.Get("mapping").String() != "standard" {
		d.drop(i)
		return
	}
	if p != nil && p.name != name {
		d.drop(i)
		p = nil
	}
	if p == nil {
		p = &pad{id: gamepad.ID(lastID.Add(1)), name: name}
		d.pads[i] = p
		d.sink.Connected(p.id, userName(name))
	}
	p.at = at
	if s := stateOf(gp); s != p.state {
		p.state = s
		d.sink.State(p.id, s)
	}
}

// drop tells that the pad of an index went; d.mu is held.
func (d *Driver) drop(i int) {
	if p := d.pads[i]; p != nil {
		delete(d.pads, i)
		d.sink.Disconnected(p.id)
	}
}

// stateOf reads a pad of the standard mapping, whose buttons have the order of
// gamepad.Button and whose sticks are positive down, as State's.
func stateOf(gp js.Value) (s gamepad.State) {
	buttons := gp.Get("buttons")
	for i := range gamepad.Button(min(int(gamepad.NumButtons), buttons.Length())) {
		b := buttons.Index(int(i))
		switch i {
		case gamepad.LeftTrigger:
			s.LeftTrigger = float32(b.Get("value").Float())
		case gamepad.RightTrigger:
			s.RightTrigger = float32(b.Get("value").Float())
		default:
			if b.Get("pressed").Bool() {
				s.Buttons |= i.Mask()
			}
		}
	}
	axes := gp.Get("axes")
	for i, to := range [...]*float32{&s.LeftX, &s.LeftY, &s.RightX, &s.RightY} {
		if i < axes.Length() {
			*to = float32(axes.Index(i).Float())
		}
	}
	return s
}

// Rumble implements gamepad.Driver. Chromium and Safari have playEffect;
// Firefox has nothing that a page can use without its settings changed.
func (d *Driver) Rumble(id gamepad.ID, low, high float32, dur time.Duration) {
	d.mu.Lock()
	index := -1
	for i, p := range d.pads {
		if p.id == id && (p.shaking || low > 0 || high > 0) {
			index, p.shaking = i, low > 0 || high > 0
		}
	}
	d.mu.Unlock()
	if index < 0 {
		return
	}
	list := gamepads()
	if index >= len(list) || !list[index].Truthy() {
		return
	}
	motors := list[index].Get("vibrationActuator")
	if !motors.Truthy() || motors.Get("playEffect").Type() != js.TypeFunction {
		return
	}
	try(func() {
		var p js.Value
		if low > 0 || high > 0 {
			ms := min(math.Ceil(float64(dur)/float64(time.Millisecond)), maxEffect)
			p = motors.Call("playEffect", "dual-rumble", map[string]any{"duration": ms, "strongMagnitude": low, "weakMagnitude": high})
		} else {
			p = motors.Call("reset")
		}
		if p.Truthy() {
			// Any function of the browser's: a refusal nobody takes is an
			// error in the console.
			p.Call("catch", js.Global().Get("Boolean"))
		}
	})
}

// Close implements gamepad.Driver.
func (d *Driver) Close() {
	d.mu.Lock()
	var shaking []gamepad.ID
	for _, p := range d.pads {
		if p.shaking {
			shaking = append(shaking, p.id)
		}
	}
	d.mu.Unlock()
	for _, id := range shaking {
		d.Rumble(id, 0, 0, 0)
	}
	d.SetActive(false)
	d.changed.Release()
	d.gone.Release()
	d.tick.Release()
}
