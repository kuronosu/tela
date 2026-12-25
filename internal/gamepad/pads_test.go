package gamepad

import (
	"fmt"
	"math"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

func TestButtonNames(t *testing.T) {
	for b := range numNames {
		if got, ok := ParseButton(b.String()); !ok || got != b {
			t.Errorf("ParseButton(%q) = %v, %v", b, got, ok)
		}
	}
	if _, ok := ParseButton("A"); ok {
		t.Error("A is not a place")
	}
}

func TestFilter(t *testing.T) {
	near := func(a, b float32) bool { return math.Abs(float64(a-b)) < 1e-3 }
	for _, c := range []struct{ x, y, wantX, wantY float32 }{
		{0.1, -0.2, 0, 0},
		{1, 0, 1, 0},
		{0, -1, 0, -1},
		{1, 1, 0.7071, 0.7071}, // a corner beyond the circle
		{0.62, 0, 0.5003, 0},   // the middle of what the dead zone leaves
		{float32(math.NaN()), 1, 0, 1},
	} {
		s := filter(State{LeftX: c.x, LeftY: c.y})
		if !near(s.LeftX, c.wantX) || !near(s.LeftY, c.wantY) {
			t.Errorf("stick (%g, %g) = (%g, %g), want (%g, %g)", c.x, c.y, s.LeftX, s.LeftY, c.wantX, c.wantY)
		}
	}
	if s := filter(State{LeftTrigger: 0.1, RightTrigger: 1}); s.LeftTrigger != 0 || s.RightTrigger != 1 || s.Buttons != RightTrigger.Mask() {
		t.Errorf("triggers: %+v", s)
	}
}

func TestReader(t *testing.T) {
	p := New(nil)
	news := 0
	r := p.NewReader(func() { news++ })
	hold := func(b ...Button) {
		var s State
		for _, b := range b {
			s.Buttons |= b.Mask()
		}
		p.State(7, s)
	}
	expect := func(when string, down, pressed, released Buttons) {
		t.Helper()
		if got := r.Read()[0]; got.State.Buttons != down || got.Pressed != pressed || got.Released != released {
			t.Errorf("%s: down %b pressed %b released %b, want %b, %b and %b", when, got.State.Buttons, got.Pressed, got.Released, down, pressed, released)
		}
		if r.Fresh() {
			t.Errorf("%s: something new after the Read", when)
		}
	}
	const s, e, w = 1 << South, 1 << East, 1 << West
	p.Connected(7, "Pad")
	hold(South)
	if got := r.Read()[0]; !got.Connected || got.Name != "Pad" || got.State != (State{}) {
		t.Errorf("off: %+v", got)
	}
	r.SetOn(true)
	expect("a button from before it came on", 0, 0, 0)
	hold(South, East)
	expect("another", e, e, 0)
	hold()
	expect("up", 0, 0, e)
	hold(South)
	hold()
	expect("a quick press", 0, s, s)
	expect("the same, read again", 0, 0, 0)
	hold(West)
	expect("held", w, w, 0)
	r.SetOn(false)
	expect("off", 0, 0, 0)
	r.SetOn(true)
	expect("and on", 0, 0, 0)
	hold()
	hold(West)
	expect("pressed again", w, w, 0)

	r.Start()
	if !r.Fresh() || news != 1 {
		t.Errorf("started with a pad there: fresh %v, told %d times", r.Fresh(), news)
	}
	r.Read()
	news = 0
	hold(West)
	if r.Fresh() || news != 0 {
		t.Error("the same state is new")
	}
	hold(West, North)
	hold(West, North, East)
	if !r.Fresh() || news != 1 {
		t.Errorf("a change: fresh %v, told %d times, want once until the Read", r.Fresh(), news)
	}
	r.Read()
	p.Disconnected(7)
	if got := r.Read()[0]; got != (Pad{}) || news != 2 {
		t.Errorf("gone: %+v, told %d times", got, news)
	}
}

func TestSticksAsButtons(t *testing.T) {
	p := New(nil)
	r := p.NewReader(nil)
	r.SetOn(true)
	p.Connected(1, "Pad")
	for _, c := range []struct {
		x, y float32
		want Buttons
	}{
		{0, -0.49, 0},
		{0, -0.5, LeftStickUp.Mask()},
		{0, -0.45, LeftStickUp.Mask()}, // held there
		{0, -0.39, 0},
		{0, -0.45, 0},
		{0.7, -0.7, LeftStickUp.Mask() | LeftStickRight.Mask()},
		{-1, 0, LeftStickLeft.Mask()},
		{0, 1, LeftStickDown.Mask()},
	} {
		p.SetState(1, State{LeftX: c.x, LeftY: c.y})
		if got := r.Read()[0].State.Buttons; got != c.want {
			t.Errorf("(%g, %g): %b, want %b", c.x, c.y, got, c.want)
		}
	}
	p.SetState(1, State{RightX: 1, RightY: -0.6})
	pad := r.Read()[0]
	if pad.State.Buttons != RightStickRight.Mask()|RightStickUp.Mask() || pad.Pressed != pad.State.Buttons || pad.Released != LeftStickDown.Mask() {
		t.Errorf("the right one: %+v", pad)
	}
}

func TestNumbers(t *testing.T) {
	p := New(nil)
	r := p.NewReader(nil)
	for id := range ID(Max + 1) {
		p.Connected(id, fmt.Sprint(id))
	}
	p.Disconnected(2)
	p.Disconnected(0)
	p.Connected(20, "20")
	var got []string
	for _, pad := range r.Read() {
		got = append(got, pad.Name)
	}
	if want := []string{"20", "1", "", "3", "4", "5", "6", "7"}; !slices.Equal(got, want) {
		t.Errorf("pads %q, want %q", got, want)
	}
}

// heldDriver has a pad whose South was held before it became active.
type heldDriver struct {
	logDriver
	sink Sink
}

func (d *heldDriver) SetActive(on bool) {
	if on {
		d.sink.State(1, State{Buttons: South.Mask(), LeftTrigger: 1})
	}
}

func TestHeldBeforeActive(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var sink Sink
		p := New(func(s Sink) Driver { sink = s; s.Connected(1, "Pad"); return &heldDriver{sink: s} })
		r := p.NewReader(nil)
		r.Start()
		r.SetOn(true)
		synctest.Wait()
		if got := r.Read()[0]; got.State.Buttons != 0 || got.Pressed != 0 {
			t.Errorf("held from before: down %b pressed %b", got.State.Buttons, got.Pressed)
		}
		sink.State(1, State{})
		sink.State(1, State{Buttons: South.Mask()})
		if got := r.Read()[0]; got.Pressed != South.Mask() {
			t.Errorf("pressed again: %b", got.Pressed)
		}
		r.Close()
		synctest.Wait()
	})
}

// slowDriver takes a while to look at its pad.
type slowDriver struct {
	logDriver
	sink Sink
	held State
}

func (d *slowDriver) SetActive(on bool) {
	if on {
		time.Sleep(time.Millisecond)
		d.sink.State(1, d.held)
	}
}

// A stick that was let go while nobody listened is not pushed when somebody does.
func TestStickFromBefore(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := &slowDriver{held: State{LeftX: 1, RightTrigger: 1}}
		p := New(func(s Sink) Driver { d.sink = s; s.Connected(1, "Pad"); return d })
		news := 0
		r := p.NewReader(func() { news++ })
		told := func(when string) {
			t.Helper()
			synctest.Wait()
			if news != 1 {
				t.Errorf("%s: told %d times", when, news)
			}
			news = 0
		}
		r.SetOn(true)
		r.Start()
		time.Sleep(time.Second)
		told("started")
		if s := r.Read()[0].State; s.LeftX != 1 || s.RightTrigger != 1 {
			t.Errorf("held: %+v", s)
		}
		for _, held := range []State{{}, {LeftX: -1}, {LeftX: -1}} {
			r.SetOn(false)
			time.Sleep(time.Second)
			told("off")
			r.Read()
			d.held = held
			r.SetOn(true)
			told("on")
			if s := r.Read()[0].State; s != (State{}) {
				t.Errorf("before the driver has looked: %+v", s)
			}
			time.Sleep(time.Second)
			told("looked")
			if s := r.Read()[0].State; s.LeftX != held.LeftX || s.RightTrigger != 0 {
				t.Errorf("after it: %+v, want %+v", s, held)
			}
		}
		// Off and on before the driver hears of it.
		r.SetOn(false)
		r.SetOn(true)
		synctest.Wait()
		if s := r.Read()[0].State; s.LeftX != -1 {
			t.Errorf("off and on at once: %+v", s)
		}
		r.Close()
		synctest.Wait()
	})
}

// The process may end once the motors are still, but a driver that hangs does not
// hold it.
func TestWaitClosed(t *testing.T) {
	New(func(Sink) Driver { return nil }).WaitClosed(time.Hour) // nothing was opened
	synctest.Test(t, func(t *testing.T) {
		for _, c := range []struct{ takes, want time.Duration }{{50 * time.Millisecond, 50 * time.Millisecond}, {time.Hour, time.Second}} {
			p := New(func(s Sink) Driver { s.Connected(1, "Pad"); return &lazyDriver{takes: c.takes} })
			r := p.NewReader(nil)
			r.SetOn(true)
			r.Start()
			synctest.Wait()
			r.Close()
			start := time.Now()
			if p.WaitClosed(time.Second); time.Since(start) != c.want {
				t.Errorf("a driver that takes %v: waited %v, want %v", c.takes, time.Since(start), c.want)
			}
			time.Sleep(c.takes)
		}
	})
}

// lazyDriver takes its time to close.
type lazyDriver struct {
	logDriver
	takes time.Duration
}

func (d *lazyDriver) Close() { time.Sleep(d.takes) }

type logDriver struct {
	mu  sync.Mutex
	log []string
}

func (d *logDriver) add(f string, a ...any) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.log = append(d.log, fmt.Sprintf(f, a...))
}
func (d *logDriver) SetActive(on bool) { d.add("active %v", on) }
func (d *logDriver) Rumble(id ID, low, high float32, left time.Duration) {
	d.add("rumble %d %g %g for %v", id, low, high, left)
}
func (d *logDriver) Close() { d.add("close") }

func TestDriver(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := &logDriver{}
		p := New(func(s Sink) Driver { d.add("open"); s.Connected(1, "Pad"); return d })
		expect := func(when string, want ...string) {
			t.Helper()
			synctest.Wait()
			d.mu.Lock()
			defer d.mu.Unlock()
			if !slices.Equal(d.log, want) {
				t.Errorf("%s: %q, want %q", when, d.log, want)
			}
			d.log = nil
		}
		r := p.NewReader(nil)
		r.SetOn(true)
		expect("before anybody asks for a pad")
		r.Start()
		r.Start()
		expect("started", "open", "active true")
		pad := r.Read()[0]
		r.Rumble(pad, 0.5, 2, time.Second)
		expect("a rumble", "rumble 1 0.5 1 for 1s")
		time.Sleep(time.Second)
		expect("its end", "rumble 1 0 0 for 0s")
		r.Rumble(pad, 1, 0, time.Hour)
		expect("a long one", "rumble 1 1 0 for 5s")
		r.SetOn(false)
		expect("off", "rumble 1 0 0 for 0s", "active false")
		r.Rumble(pad, 1, 1, time.Second)
		expect("a rumble while off")
		r.Close()
		expect("closed", "close")
		r = p.NewReader(nil)
		r.Start()
		expect("again", "open")
		p.Disconnected(1)
		p.Connected(2, "Other")
		r.SetOn(true)
		r.Rumble(pad, 1, 1, time.Second)
		expect("a pad that went", "active true")
		r.Close()
		synctest.Wait()
	})
}
