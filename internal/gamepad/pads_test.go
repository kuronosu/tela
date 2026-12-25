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
	for b := range NumButtons {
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
	r := p.NewReader()
	hold := func(b ...Button) {
		var s State
		for _, b := range b {
			s.Buttons |= b.Mask()
		}
		p.State(7, s)
	}
	expect := func(when string, down, pressed Buttons) {
		t.Helper()
		if got := r.Read()[0]; got.State.Buttons != down || got.Pressed != pressed {
			t.Errorf("%s: down %b pressed %b, want %b and %b", when, got.State.Buttons, got.Pressed, down, pressed)
		}
	}
	p.Connected(7, "Pad")
	hold(South)
	if got := r.Read()[0]; !got.Connected || got.Name != "Pad" || got.State != (State{}) {
		t.Errorf("off: %+v", got)
	}
	r.SetOn(true)
	expect("a button from before it came on", 0, 0)
	hold(South, East)
	expect("another", East.Mask(), East.Mask())
	hold()
	hold(South)
	hold()
	expect("a quick press", 0, South.Mask())
	expect("the same, read again", 0, 0)
	hold(West)
	r.SetOn(false)
	r.SetOn(true)
	expect("off and on", 0, 0)
	hold(West, North)
	p.Disconnected(7)
	if got := r.Read()[0]; got != (Pad{}) {
		t.Errorf("gone: %+v", got)
	}
}

func TestNumbers(t *testing.T) {
	p := New(nil)
	r := p.NewReader()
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
		r := p.NewReader()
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
		r := p.NewReader()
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
		r = p.NewReader()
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
