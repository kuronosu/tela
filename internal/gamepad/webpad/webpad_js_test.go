package webpad

import (
	"fmt"
	"slices"
	"strings"
	"sync"
	"syscall/js"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/gamepad"
)

// fake puts pads of the test's in the place of the browser's:
//
//	plug(1, "id", "standard"), hold(1, [0, 9], [0, -1], [0.5, 0]), pull(1)
//
// where hold takes the buttons down, the axes and the triggers.
func fake(t *testing.T) {
	t.Helper()
	js.Global().Call("eval", `
		window.pads = [null, null, null, null]; window.asked = 0; window.refuse = false; window.played = []
		const motors = i => ({
			playEffect(type, p) { played.push([i, type, p.duration, p.strongMagnitude, p.weakMagnitude].join(" ")); return Promise.reject(new Error("busy")) },
			reset() { played.push(i + " reset"); return Promise.resolve("complete") } })
		let now = 1
		const pad = (i, id, mapping, down, axes, triggers) => ({ index: i, id, mapping, connected: true, timestamp: now++, axes: [0, 0, 0, 0].map((x, k) => axes[k] ?? x),
			buttons: Array.from({ length: 18 }, (_, k) => k == 6 || k == 7 ? { pressed: triggers[k - 6] > 0, value: triggers[k - 6] ?? 0 } : { pressed: down.includes(k), value: +down.includes(k) }),
			vibrationActuator: i == 3 ? null : motors(i) })
		const tell = (type, gamepad) => dispatchEvent(Object.assign(new Event(type), { gamepad }))
		window.plug = (i, id, mapping, down = []) => { pads[i] = pad(i, id, mapping, down, [], []); tell("gamepadconnected", pads[i]) }
		window.hold = (i, down, axes = [], triggers = []) => { pads[i] = pad(i, pads[i].id, pads[i].mapping, down, axes, triggers) }
		window.pull = i => { const p = pads[i]; pads[i] = null; p.connected = false; tell("gamepaddisconnected", p) }
		Object.defineProperty(navigator, "getGamepads", { configurable: true, writable: true,
			value() { asked++; if (refuse) throw new DOMException("no", "SecurityError"); return [...pads] } })`)
	t.Cleanup(func() { js.Global().Call("eval", `delete navigator.getGamepads`) })
}

func eval(expr string) string { return js.Global().Call("eval", "String("+expr+")").String() }

// heard is a sink that keeps what it is told, with the pads numbered from the
// first.
type heard struct {
	mu  sync.Mutex
	log []string
	ids []gamepad.ID
}

func (h *heard) add(id gamepad.ID, f string, a ...any) {
	h.mu.Lock()
	defer h.mu.Unlock()
	n := slices.Index(h.ids, id)
	if n < 0 {
		n = len(h.ids)
		h.ids = append(h.ids, id)
	}
	h.log = append(h.log, fmt.Sprint(n, " ", fmt.Sprintf(f, a...)))
}
func (h *heard) Connected(id gamepad.ID, name string) { h.add(id, "is %s", name) }
func (h *heard) Disconnected(id gamepad.ID)           { h.add(id, "went") }
func (h *heard) State(id gamepad.ID, s gamepad.State) {
	var down []string
	for b := range gamepad.NumButtons {
		if s.Buttons.Has(b) {
			down = append(down, b.String())
		}
	}
	h.add(id, "holds %s, %g %g %g %g, %g %g", strings.Join(down, "+"), s.LeftX, s.LeftY, s.RightX, s.RightY, s.LeftTrigger, s.RightTrigger)
}

// expect waits until exactly want was told since the last expect.
func (h *heard) expect(t *testing.T, when string, want ...string) {
	t.Helper()
	got := func() []string {
		h.mu.Lock()
		defer h.mu.Unlock()
		return slices.Clone(h.log)
	}
	for start := time.Now(); len(got()) < len(want) && time.Since(start) < 5*time.Second; {
		time.Sleep(time.Millisecond)
	}
	time.Sleep(5 * period * time.Millisecond) // nothing else comes
	if g := got(); !slices.Equal(g, want) {
		t.Errorf("%s: told %q, want %q", when, g, want)
	}
	h.mu.Lock()
	h.log = nil
	h.mu.Unlock()
}

func TestPads(t *testing.T) {
	fake(t)
	h := &heard{}
	d := Open(h)
	eval(`plug(0, "One", "standard")`)
	h.expect(t, "inactive")
	d.SetActive(true)
	h.expect(t, "a pad from before", "0 is One")
	eval(`plug(2, "045e-028e-Two", "standard", [0])`)
	h.expect(t, "a pad that comes with a button down", "1 is Two", "1 holds South, 0 0 0 0, 0 0")
	eval(`plug(1, "Odd", "")`)
	h.expect(t, "a pad of no known mapping")
	eval(`hold(2, [1, 2, 3, 4, 5, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17], [0.25, 1, -0.5, -1], [0.75, 1])`)
	h.expect(t, "everything", "1 holds East+West+North+LeftShoulder+RightShoulder+Back+Start+LeftStick+RightStick+DPadUp+DPadDown+DPadLeft+DPadRight+Guide, 0.25 1 -0.5 -1, 0.75 1")
	eval(`hold(2, []), setTimeout(() => hold(2, [9]), 40), setTimeout(() => hold(2, []), 60)`)
	h.expect(t, "a quick press", "1 holds , 0 0 0 0, 0 0", "1 holds Start, 0 0 0 0, 0 0", "1 holds , 0 0 0 0, 0 0")

	d.SetActive(false)
	eval(`(hold(2, [3]), pull(0), plug(0, "Three", "standard"))`)
	h.expect(t, "inactive again")
	d.SetActive(true)
	h.expect(t, "what changed meanwhile", "0 went", "2 is Three", "1 holds North, 0 0 0 0, 0 0")
	eval(`pull(2)`)
	h.expect(t, "a pad that goes", "1 went")
	eval(`plug(2, "045e-028e-Two", "standard")`)
	h.expect(t, "and comes back", "3 is Two")
	eval(`pull(0)`)
	h.expect(t, "the other one", "2 went")
	eval(`refuse = true`)
	h.expect(t, "a browser that refuses", "3 went")
	d.Close()
	eval(`(refuse = false, hold(2, [0]), pull(2))`)
	h.expect(t, "closed")
}

// Nothing asks the browser without a pad or without a reader.
func TestRest(t *testing.T) {
	fake(t)
	d := Open(&heard{})
	defer d.Close()
	asks := func() bool {
		time.Sleep(20 * time.Millisecond)
		before := eval("asked")
		time.Sleep(60 * time.Millisecond)
		return eval("asked") != before
	}
	d.SetActive(true)
	if asks() {
		t.Error("it polls without a pad")
	}
	eval(`plug(0, "One", "standard")`)
	if !asks() {
		t.Error("it does not poll a pad")
	}
	d.SetActive(false)
	if asks() {
		t.Error("it polls while inactive")
	}
	d.SetActive(true)
	if !asks() {
		t.Error("it does not poll again")
	}
	eval(`pull(0)`)
	if asks() {
		t.Error("it polls when the last pad went")
	}
}

func TestRumble(t *testing.T) {
	fake(t)
	h := &heard{}
	d := Open(h)
	d.SetActive(true)
	eval(`(plug(0, "One", "standard"), plug(3, "Without motors", "standard"))`)
	h.expect(t, "two pads", "0 is One", "1 is Without motors")
	expect := func(when, want string) {
		t.Helper()
		if got := eval(`played.splice(0).join(", ")`); got != want {
			t.Errorf("%s: played %q, want %q", when, got, want)
		}
	}
	d.Rumble(h.ids[0], 0, 0, 0)
	expect("a stop of nothing", "")
	d.Rumble(h.ids[0], 0.5, 1, 1500*time.Microsecond)
	expect("a rumble", "0 dual-rumble 2 0.5 1")
	d.Rumble(h.ids[0], 0, 0, 0)
	expect("a stop", "0 reset")
	d.Rumble(h.ids[1], 1, 1, time.Second)
	d.Rumble(99, 1, 1, time.Second)
	expect("a pad without motors, and none", "")
	d.Rumble(h.ids[0], 1, 0, 5*time.Second)
	d.Close()
	expect("the end", "0 dual-rumble 5000 1 0, 0 reset")
}

// A button that is held when the driver becomes active is told before SetActive
// returns, which is what makes it no press.
func TestHeldBefore(t *testing.T) {
	fake(t)
	h := &heard{}
	d := Open(h)
	defer d.Close()
	eval(`plug(0, "One", "standard", [0])`)
	check := func(when string, want ...string) {
		t.Helper()
		h.mu.Lock()
		defer h.mu.Unlock()
		if !slices.Equal(h.log, want) {
			t.Errorf("%s: SetActive returned after %q, want %q", when, h.log, want)
		}
		h.log = nil
	}
	d.SetActive(true)
	check("a new pad", "0 is One", "0 holds South, 0 0 0 0, 0 0")
	d.SetActive(false)
	eval(`hold(0, [1])`)
	d.SetActive(true)
	check("a known one", "0 holds East, 0 0 0 0, 0 0")
}

// The browser's own, which has no pad here.
func TestReal(t *testing.T) {
	h := &heard{}
	d := Open(h)
	if d == nil {
		t.Fatal("Chromium has the API")
	}
	d.SetActive(true)
	d.SetActive(false)
	d.Close()
	h.expect(t, "no pad")

	js.Global().Call("eval", `Object.defineProperty(navigator, "getGamepads", { value: undefined, configurable: true })`)
	defer js.Global().Call("eval", `delete navigator.getGamepads`)
	if Open(h) != nil {
		t.Error("a driver without the API")
	}
}

// A press reaches a reader of the pads.
func TestReader(t *testing.T) {
	fake(t)
	p := gamepad.New(Open)
	r := p.NewReader(nil)
	defer r.Close()
	r.Start()
	r.SetOn(true)
	eval(`(plug(0, "One", "standard"), setTimeout(() => hold(0, [0]), 50), setTimeout(() => hold(0, []), 70))`)
	for start := time.Now(); ; time.Sleep(time.Millisecond) {
		if pad := r.Read()[0]; pad.Pressed.Has(gamepad.South) {
			return
		}
		if time.Since(start) > 5*time.Second {
			t.Fatal("no press")
		}
	}
}
