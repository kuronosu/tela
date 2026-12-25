package xinput

import (
	"fmt"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"
	"unsafe"

	"github.com/kuronosu/tela/internal/gamepad"
)

func TestLayout(t *testing.T) {
	if n := unsafe.Sizeof(rawPad{}); n != 12 {
		t.Errorf("XINPUT_GAMEPAD has 12 bytes, not %d", n)
	}
	if n := unsafe.Offsetof(rawState{}.pad); n != 4 {
		t.Errorf("XINPUT_STATE.Gamepad is at 4, not %d", n)
	}
}

func TestState(t *testing.T) {
	// The values of XInput.h, and XInputGetStateEx's Guide.
	for bits, want := range map[uint16]gamepad.Buttons{
		0x0001: gamepad.DPadUp.Mask(), 0x0002: gamepad.DPadDown.Mask(), 0x0004: gamepad.DPadLeft.Mask(), 0x0008: gamepad.DPadRight.Mask(),
		0x0010: gamepad.Start.Mask(), 0x0020: gamepad.Back.Mask(), 0x0040: gamepad.LeftStick.Mask(), 0x0080: gamepad.RightStick.Mask(),
		0x0100: gamepad.LeftShoulder.Mask(), 0x0200: gamepad.RightShoulder.Mask(), 0x0400: gamepad.Guide.Mask(), 0x0800: 0,
		0x1000: gamepad.South.Mask(), 0x2000: gamepad.East.Mask(), 0x4000: gamepad.West.Mask(), 0x8000: gamepad.North.Mask(),
		0x9001: gamepad.South.Mask() | gamepad.North.Mask() | gamepad.DPadUp.Mask(),
	} {
		if got := (rawPad{buttons: bits}).state(); got != (gamepad.State{Buttons: want}) {
			t.Errorf("buttons %#04x = %+v, want %b", bits, got, want)
		}
	}
	for _, c := range []struct {
		raw  rawPad
		want gamepad.State
	}{
		{rawPad{leftX: -32768, leftY: 32767}, gamepad.State{LeftX: -1, LeftY: -1}},
		{rawPad{leftX: 32767, leftY: -32768}, gamepad.State{LeftX: 1, LeftY: 1}},
		{rawPad{rightX: 32767, rightY: 32767}, gamepad.State{RightX: 1, RightY: -1}},
		{rawPad{leftX: 1}, gamepad.State{LeftX: 1. / 32767}}, // the dead zone is not the driver's
		{rawPad{leftTrigger: 255, rightTrigger: 51}, gamepad.State{LeftTrigger: 1, RightTrigger: 0.2}},
	} {
		if got := c.raw.state(); got != c.want {
			t.Errorf("%+v = %+v, want %+v", c.raw, got, c.want)
		}
	}
}

// fake is an XInput and a sink that write down what they are told. The pads are
// numbered in the log in the order they came.
type fake struct {
	mu    sync.Mutex
	pads  [slots]*rawState
	asked [slots]int
	ids   []gamepad.ID
	log   []string
}

func (f *fake) add(format string, a ...any) { f.log = append(f.log, fmt.Sprintf(format, a...)) }

func (f *fake) state(slot int, s *rawState) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.asked[slot]++
	if f.pads[slot] == nil {
		return false
	}
	*s = *f.pads[slot]
	return true
}

func (f *fake) subtype(slot int) uint8 { return uint8(slot + 1) }

func (f *fake) vibrate(slot int, low, high uint16) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.add("vibrate %d %d %d", slot, low, high)
}

func (f *fake) Connected(id gamepad.ID, name string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ids = append(f.ids, id)
	f.add("%d is %s", len(f.ids), name)
}

func (f *fake) Disconnected(id gamepad.ID) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.add("%d went", slices.Index(f.ids, id)+1)
}

func (f *fake) State(id gamepad.ID, s gamepad.State) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.add("%d has %b %g", slices.Index(f.ids, id)+1, s.Buttons, s.LeftX)
}

// hold connects a pad to a slot, or changes how it is held.
func (f *fake) hold(slot int, buttons uint16) {
	f.mu.Lock()
	defer f.mu.Unlock()
	s := &rawState{pad: rawPad{buttons: buttons}}
	if old := f.pads[slot]; old != nil {
		s.packet = old.packet + 1
	}
	f.pads[slot] = s
}

func (f *fake) unplug(slot int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.pads[slot] = nil
}

func (f *fake) expect(t *testing.T, when string, want ...string) {
	t.Helper()
	synctest.Wait()
	f.mu.Lock()
	defer f.mu.Unlock()
	if !slices.Equal(f.log, want) {
		t.Errorf("%s: %q, want %q", when, f.log, want)
	}
	f.log = nil
}

// pass lets d go by, and the driver do what was due by then.
func pass(d time.Duration) {
	time.Sleep(d)
	synctest.Wait()
}

// polls returns how often each slot is asked for in d.
func (f *fake) polls(d time.Duration) [slots]int {
	synctest.Wait()
	f.mu.Lock()
	f.asked = [slots]int{}
	f.mu.Unlock()
	pass(d)
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.asked
}

const (
	bitStart = 0x0010
	bitA     = 0x1000
)

func TestChanges(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := &fake{}
		f.hold(0, 0)
		f.hold(1, bitA)
		d := newDriver(f, f)
		f.expect(t, "inactive")
		d.SetActive(true)
		f.expect(t, "active", "1 is Xbox controller", "2 is Xbox racing wheel", "2 has 1 0")
		pass(time.Second)
		f.expect(t, "nothing new")
		f.hold(0, bitA)
		pass(pollEvery)
		f.hold(0, 0)
		pass(pollEvery)
		f.expect(t, "a quick press", "1 has 1 0", "1 has 0 0")
		f.hold(0, 0)
		f.hold(1, bitA|0x0800)
		pass(pollEvery)
		f.expect(t, "another packet with the same")
		f.mu.Lock()
		f.pads[0].pad.leftX = -32768
		f.mu.Unlock()
		pass(pollEvery)
		f.expect(t, "a change without another packet", "1 has 0 -1")
		f.unplug(1)
		pass(pollEvery)
		f.expect(t, "unplugged", "2 went")
		f.hold(1, bitStart)
		pass(slots * lookEvery)
		f.expect(t, "plugged in again", "3 is Xbox racing wheel", "3 has 1000000000 0")
		d.Close()
		f.expect(t, "closed")
	})
}

func TestInactive(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := &fake{}
		f.hold(0, bitA)
		f.hold(3, 0)
		d := newDriver(f, f)
		d.SetActive(true)
		f.expect(t, "active", "1 is Xbox controller", "1 has 1 0", "2 is Xbox flight stick")
		d.SetActive(false)
		f.hold(0, bitStart)
		pass(time.Minute)
		f.hold(0, bitA)
		f.unplug(3)
		f.hold(2, 0)
		f.expect(t, "inactive")
		d.SetActive(true)
		f.expect(t, "a press and a release between, a pad for another", "3 is Xbox arcade controller", "2 went")
		d.SetActive(false)
		f.hold(0, 0)
		f.expect(t, "inactive again")
		d.SetActive(true)
		f.expect(t, "a release", "1 has 0 0")
		d.Close()
	})
}

func TestPolling(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := &fake{}
		d := newDriver(f, f)
		if got := f.polls(time.Hour); got != [slots]int{} {
			t.Errorf("before it is active: %v", got)
		}
		d.SetActive(true)
		if got := f.polls(8 * time.Second); got != [slots]int{4, 4, 4, 4} {
			t.Errorf("8 s without a pad: %v", got)
		}
		f.hold(1, 0)
		pass(slots * lookEvery)
		if got := f.polls(8 * time.Second); got != [slots]int{4, 2000, 4, 4} {
			t.Errorf("8 s with a pad: %v", got)
		}
		d.SetActive(false)
		if got := f.polls(time.Hour); got != [slots]int{} {
			t.Errorf("inactive: %v", got)
		}
		d.Close()
	})
}

func TestRumble(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := &fake{}
		f.hold(2, 0)
		d := newDriver(f, f)
		d.SetActive(true)
		f.expect(t, "active", "1 is Xbox arcade controller")
		id := f.ids[0]
		d.Rumble(id, 1, 0.5, time.Second)
		f.expect(t, "a rumble", "vibrate 2 65535 32768")
		pass(time.Second - 1)
		d.Rumble(id, 1, 0.5, time.Second)
		pass(time.Second - 1)
		f.expect(t, "the same for longer")
		pass(1)
		f.expect(t, "its end", "vibrate 2 0 0")
		d.Rumble(id, 0, 1, time.Second)
		f.expect(t, "another", "vibrate 2 0 65535")
		d.Rumble(id, 0, 0, 0)
		f.expect(t, "stopped", "vibrate 2 0 0")
		d.Rumble(id+slots, 1, 1, time.Second)
		f.expect(t, "a pad that is not there")
		d.SetActive(false)
		d.Rumble(id, 1, 1, time.Second)
		f.expect(t, "inactive", "vibrate 2 65535 65535")
		pass(time.Second)
		f.expect(t, "its end, inactive", "vibrate 2 0 0")
		d.Rumble(id, 1, 1, time.Second)
		f.expect(t, "and at the end", "vibrate 2 65535 65535")
		d.Close()
		f.expect(t, "closed", "vibrate 2 0 0")
	})
}

// TestPads runs the driver under its user.
func TestPads(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := &fake{}
		p := gamepad.New(func(s gamepad.Sink) gamepad.Driver { return newDriver(f, s) })
		r := p.NewReader(nil)
		r.Start()
		r.SetOn(true)
		synctest.Wait()
		f.hold(0, 0)
		pass(slots * lookEvery)
		f.hold(0, bitA)
		pass(pollEvery)
		f.hold(0, 0)
		pass(pollEvery)
		if got := r.Read()[0]; got.Name != "Xbox controller" || got.State != (gamepad.State{}) || got.Pressed != gamepad.South.Mask() {
			t.Errorf("a quick press: %+v", got)
		}
		r.Rumble(r.Read()[0], 1, 0, time.Minute)
		f.expect(t, "a rumble", "vibrate 0 65535 0")
		r.Close()
		f.expect(t, "closed", "vibrate 0 0 0")
	})
}

func TestPollAllocates(t *testing.T) {
	f := &fake{}
	f.hold(0, 0)
	d := &driver{sys: f, sink: f}
	now := time.Now()
	d.follow(now)
	d.on = true
	if n := testing.AllocsPerRun(1000, func() {
		now = now.Add(pollEvery)
		f.pads[0].packet++
		d.follow(now)
		d.next(now)
	}); n != 0 {
		t.Errorf("a poll allocates %g times", n)
	}
}

// What is held when the driver becomes active is told before SetActive returns,
// so that gamepad.Pads does not take it for a press.
func TestHeldBefore(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := &fake{}
		f.hold(0, 0x1000)
		d := newDriver(f, f)
		d.SetActive(true)
		f.mu.Lock()
		got := slices.Clone(f.log)
		f.mu.Unlock()
		if want := []string{"1 is Xbox controller", "1 has 1 0"}; !slices.Equal(got, want) {
			t.Errorf("SetActive returned after %q, want %q", got, want)
		}
		d.SetActive(true) // does not wait: nothing to look at
		d.SetActive(false)
		d.Close()
	})
}
