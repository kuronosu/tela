package gamecontroller

import (
	"fmt"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/kuronosu/tela/internal/gamepad"
)

// fakeMac is a scripted framework.
type fakeMac struct {
	mu    sync.Mutex
	pads  []*fakePad // by key, from 1; nil once unplugged
	looks int
	on    bool
}

type fakePad struct {
	mac     *fakeMac
	remote  bool // no gamepad
	held    gamepad.State
	change  func(func(*gamepad.State))
	rumbled []string
	opened  int
}

func (m *fakeMac) start() { m.on = true }
func (m *fakeMac) stop()  { m.on = false }
func (m *fakeMac) look(f func([]uintptr)) {
	m.mu.Lock()
	m.looks++
	var keys []uintptr
	for i, p := range m.pads {
		if p != nil {
			keys = append(keys, uintptr(i+1))
		}
	}
	m.mu.Unlock()
	f(keys)
}
func (m *fakeMac) open(key uintptr) controller {
	m.mu.Lock()
	defer m.mu.Unlock()
	p := m.pads[key-1]
	if p.remote {
		return nil
	}
	p.opened++
	return p
}
func (m *fakeMac) plug(p *fakePad) *fakePad {
	m.mu.Lock()
	defer m.mu.Unlock()
	p.mac = m
	m.pads = append(m.pads, p)
	return p
}
func (m *fakeMac) unplug(p *fakePad) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.pads[slices.Index(m.pads, p)] = nil
}

func (p *fakePad) name() string { return "Pad" }
func (p *fakePad) state() gamepad.State {
	p.mac.mu.Lock()
	defer p.mac.mu.Unlock()
	return p.held
}
func (p *fakePad) listen(change func(func(*gamepad.State))) {
	p.mac.mu.Lock()
	defer p.mac.mu.Unlock()
	p.change = change
}
func (p *fakePad) quiet() { p.listen(nil) }
func (p *fakePad) rumble(low, high float32, d time.Duration) {
	p.rumbled = append(p.rumbled, fmt.Sprint(low, high, d))
}
func (p *fakePad) close() { p.opened-- }

// edit changes the pad, and calls the handler if there is one.
func (p *fakePad) edit(f func(*gamepad.State)) {
	p.mac.mu.Lock()
	f(&p.held)
	change := p.change
	p.mac.mu.Unlock()
	if change != nil {
		change(f)
	}
}

// heard is a sink that keeps what it is told, with the pads numbered from the
// first.
type heard struct {
	mu  sync.Mutex
	ids []gamepad.ID
	log []string
}

func (h *heard) add(id gamepad.ID, what string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	n := slices.Index(h.ids, id)
	if n < 0 {
		n = len(h.ids)
		h.ids = append(h.ids, id)
	}
	h.log = append(h.log, fmt.Sprint(n, " ", what))
}
func (h *heard) Connected(id gamepad.ID, name string) { h.add(id, "is "+name) }
func (h *heard) Disconnected(id gamepad.ID)           { h.add(id, "went") }
func (h *heard) State(id gamepad.ID, s gamepad.State) {
	h.add(id, fmt.Sprintf("%b %g %g %g", s.Buttons, s.LeftX, s.LeftY, s.RightTrigger))
}

func (h *heard) expect(t *testing.T, when string, want ...string) {
	t.Helper()
	h.mu.Lock()
	defer h.mu.Unlock()
	if !slices.Equal(h.log, want) {
		t.Errorf("%s: told %q, want %q", when, h.log, want)
	}
	h.log = nil
}

func TestDriver(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, h := &fakeMac{}, &heard{}
		one := m.plug(&fakePad{held: gamepad.State{RightTrigger: 1}})
		remote := m.plug(&fakePad{remote: true})
		d := newDriver(m, h)
		later := func() { time.Sleep(period + time.Millisecond) }
		later()
		h.expect(t, "inactive")
		d.SetActive(true)
		h.expect(t, "active", "0 is Pad", "0 0 0 0 1")

		one.edit(setButton(gamepad.South, true))
		one.edit(setButton(gamepad.South, true))
		one.edit(setButton(gamepad.South, false))
		one.edit(setSticks(0.5, 1, 0, 0))
		one.edit(setTrigger(gamepad.RightTrigger, 0))
		h.expect(t, "changes", "0 1 0 0 1", "0 0 0 0 1", "0 0 0.5 -1 1", "0 0 0.5 -1 0")

		two := m.plug(&fakePad{})
		m.unplug(remote)
		later()
		h.expect(t, "another", "1 is Pad")
		d.Rumble(h.ids[1], 0.5, 1, time.Second)
		if len(one.rumbled) != 0 || !slices.Equal(two.rumbled, []string{"0.5 1 1s"}) {
			t.Errorf("rumbled %q and %q", one.rumbled, two.rumbled)
		}

		late := one.change
		d.SetActive(false)
		late(setButton(gamepad.East, true))
		if one.change != nil || two.change != nil {
			t.Error("inactive, it listens")
		}
		one.edit(setButton(gamepad.West, true))
		m.unplug(two)
		looks := m.looks
		later()
		if m.looks != looks {
			t.Error("inactive, it looks")
		}
		h.expect(t, "inactive again")
		d.SetActive(true)
		h.expect(t, "what changed meanwhile", "0 100 0.5 -1 0", "1 went")
		if two.opened != 0 {
			t.Error("a pad that went stays open")
		}

		late = one.change
		d.Close()
		late(setButton(gamepad.East, true))
		later()
		h.expect(t, "closed")
		if one.opened != 0 || m.on {
			t.Error("closed, it holds a pad or the framework")
		}
	})
}

// A button that is held when the driver becomes active is told before SetActive
// returns, which is what makes it no press.
func TestHeldBefore(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, h := &fakeMac{}, &heard{}
		pad := m.plug(&fakePad{held: gamepad.State{Buttons: gamepad.South.Mask()}})
		d := newDriver(m, h)
		defer d.Close()
		d.SetActive(true)
		h.expect(t, "a new pad", "0 is Pad", "0 1 0 0 0")
		d.SetActive(false)
		pad.edit(func(s *gamepad.State) { s.Buttons = gamepad.East.Mask() })
		d.SetActive(true)
		h.expect(t, "a known one", "0 10 0 0 0")
	})
}

// The letters of a Nintendo pad are elsewhere than an Xbox's.
func TestFaces(t *testing.T) {
	for product, want := range map[string]string{
		"Xbox One":                      "[South East West North]",
		"DualSense":                     "[South East West North]",
		"Switch Pro Controller":         "[East South North West]",
		"Nintendo Switch Joy-Con (L/R)": "[East South North West]",
		"Nintendo Switch Joy-Con (R)":   "[South West East North]",
	} {
		if got := fmt.Sprint(faces(product)); got != want {
			t.Errorf("%s: A, B, X and Y are %s, want %s", product, got, want)
		}
	}
}
