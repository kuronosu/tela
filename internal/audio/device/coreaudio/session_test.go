//go:build (darwin || linux) && (amd64 || arm64)

package coreaudio

import (
	"fmt"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/kuronosu/tela/internal/audio/device"
)

// fakeClaim writes down what a session asks for.
type fakeClaim struct {
	mu      sync.Mutex
	calls   []string
	refuse  bool
	slow    time.Duration
	running func() int // units, when the session is given back
}

func (c *fakeClaim) note(format string, args ...any) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.calls = append(c.calls, fmt.Sprintf(format, args...))
}

func (c *fakeClaim) take() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	calls := c.calls
	c.calls = nil
	return calls
}

func (c *fakeClaim) category(record bool) error { c.note("record %v", record); return nil }

func (c *fakeClaim) activate() error {
	time.Sleep(c.slow)
	c.mu.Lock()
	refuse := c.refuse
	c.mu.Unlock()
	if refuse {
		c.note("refused")
		return errRefused
	}
	c.note("on")
	return nil
}

func (c *fakeClaim) deactivate() { c.note("off, %d units", c.running()) }

// fakePhone is a scripted system whose units run in a session.
type fakePhone struct {
	*fakeMac
	s *session
}

type phoneUnit struct {
	unit
	s     *session
	input bool
}

func (u phoneUnit) start() error {
	if err := u.s.begin(); err != nil {
		return err
	}
	return u.unit.start()
}

func (u phoneUnit) stop() { u.unit.stop(); u.s.end() }

func (u phoneUnit) close() {
	u.unit.close()
	if u.input {
		u.s.input(false)
	}
}

func (p *fakePhone) open(cfg unitConfig) (unit, error) {
	if cfg.input {
		p.s.input(true)
	}
	// The era, which system_ios.go has in the ID of the device.
	cfg.device -= 100 * p.s.current()
	u, err := p.fakeMac.open(cfg)
	return phoneUnit{u, p.s, cfg.input}, err
}

func (p *fakePhone) held() bool     { return p.s.held() }
func (p *fakePhone) yields() uint64 { return p.s.yields() }
func (p *fakePhone) wanted()        { p.s.wanted() }
func (p *fakePhone) byDefault(input bool) uint32 {
	return p.fakeMac.byDefault(input) + 100*p.s.current()
}
func (p *fakePhone) describe(id uint32, input bool) (hardware, error) {
	h, err := p.fakeMac.describe(id-100*p.s.current(), input)
	h.id = id
	return h, err
}
func (p *fakePhone) setBuffer(id, frames uint32) uint32 {
	return p.fakeMac.setBuffer(id-100*p.s.current(), frames)
}
func (p *fakePhone) listen(object uint32, changed func()) func() {
	if object != 0 {
		return func() {}
	}
	return p.s.listen(changed)
}

func onPhoneScript(t *testing.T, f func(t *testing.T, p *fakePhone, c *fakeClaim, d *Driver)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		m := newMac(t)
		m.withSpeakers()
		c := &fakeClaim{running: func() int { return len(m.running()) }}
		p := &fakePhone{m, &session{claim: c}}
		d := newDriver(p)
		f(t, p, c, d)
		if err := d.Close(); err != nil {
			t.Error(err)
		}
		time.Sleep(restful + time.Millisecond)
		synctest.Wait()
		if l := m.leaks(); l != "" || len(p.s.listeners) != 0 || p.s.running != 0 || p.s.inputs != 0 {
			t.Errorf("after Close: %s, %+v", l, p.s)
		}
	})
}

func want(t *testing.T, c *fakeClaim, calls ...string) {
	t.Helper()
	synctest.Wait()
	if got := c.take(); !slices.Equal(got, calls) {
		t.Errorf("it asked for %q, want %q", got, calls)
	}
}

// going checks that a stream plays, or stands still.
func going(t *testing.T, s device.Stream, yes bool) {
	t.Helper()
	time.Sleep(300 * time.Millisecond)
	a := position(t, s)
	time.Sleep(300 * time.Millisecond)
	if b := position(t, s); yes && b < a+12000 || !yes && b != a {
		t.Errorf("in 300 ms it went from %d to %d", a, b)
	}
}

func TestSessionWhilePlaying(t *testing.T) {
	onPhoneScript(t, func(t *testing.T, p *fakePhone, c *fakeClaim, d *Driver) {
		s, _ := play(t, d, device.Config{})
		time.Sleep(time.Second)
		want(t, c) // an open stream does not stop what another app plays
		s.Start()
		going(t, s, true)
		want(t, c, "record false", "on")
		s.Stop()
		time.Sleep(restful / 2)
		s.Start() // a short pause keeps it
		going(t, s, true)
		want(t, c)
		s.Stop()
		time.Sleep(restful + time.Second)
		want(t, c, "off, 0 units")

		s.Start()
		going(t, s, true)
		want(t, c, "on")
		in, err := d.OpenInput(device.Config{Process: func([]float32) {}})
		if err != nil {
			t.Fatal(err)
		}
		want(t, c, "record true")
		in.Start()
		time.Sleep(300 * time.Millisecond)
		in.Close()
		want(t, c, "record false")
		going(t, s, true)
		s.Close()
		time.Sleep(restful + time.Second)
		want(t, c, "off, 0 units")
	})
}

func TestInterruption(t *testing.T) {
	onPhoneScript(t, func(t *testing.T, p *fakePhone, c *fakeClaim, d *Driver) {
		failed := make(chan error, 10)
		music, _ := play(t, d, device.Config{Yields: true, Failed: func(err error) { failed <- err }})
		game, _ := play(t, d, device.Config{Failed: func(err error) { t.Errorf("it failed: %v", err) }})
		music.Start()
		game.Start()
		going(t, game, true)
		want(t, c, "record false", "on")

		// A call, and then the system says that they may go on.
		p.s.interrupt()
		going(t, music, false)
		going(t, game, false)
		time.Sleep(time.Minute)
		want(t, c)
		p.s.resume(true)
		going(t, music, true)
		going(t, game, true)
		want(t, c, "on")

		// One so short that nobody saw it: the units were stopped all the same.
		p.s.interrupt()
		p.s.resume(true)
		going(t, music, true)
		want(t, c, "on")

		// Another app's music, which has no end.
		p.s.interrupt()
		time.Sleep(time.Minute)
		p.s.front()
		time.Sleep(regret + 100*time.Millisecond)
		going(t, game, true)
		if len(failed) != 1 || <-failed != device.ErrYielded {
			t.Error("the music goes on by itself")
		}
		want(t, c, "on")

		// A call that ends as the app comes to the front does not count as one.
		music, _ = play(t, d, device.Config{Yields: true, Failed: func(err error) { failed <- err }})
		music.Start()
		going(t, music, true)
		p.s.interrupt()
		time.Sleep(time.Second)
		p.s.front()
		p.s.resume(true)
		going(t, music, true)
		time.Sleep(2 * regret)
		going(t, music, true)

		// The headphones.
		p.s.unplug(true)
		going(t, game, true)
		if len(failed) != 1 || <-failed != device.ErrYielded {
			t.Error("the music sounds out loud")
		}
	})
}

func TestBackground(t *testing.T) {
	onPhoneScript(t, func(t *testing.T, p *fakePhone, c *fakeClaim, d *Driver) {
		s, _ := play(t, d, device.Config{Yields: true, Failed: func(err error) { t.Errorf("it failed: %v", err) }})
		s.Start()
		going(t, s, true)
		c.take()
		p.s.hide()
		if n := len(p.running()); n != 0 {
			t.Errorf("%d units run after hide", n)
		}
		if got := c.take(); !slices.Equal(got, []string{"off, 0 units"}) {
			t.Errorf("hide asked for %q", got)
		}
		going(t, s, false)
		p.s.show()
		going(t, s, true)
		want(t, c, "on")

		p.s.background = true
		p.s.hide()
		going(t, s, true)
		p.s.show()
		want(t, c)
	})
}

func TestRefusedAndReset(t *testing.T) {
	onPhoneScript(t, func(t *testing.T, p *fakePhone, c *fakeClaim, d *Driver) {
		s, _ := play(t, d, device.Config{Failed: func(err error) { t.Errorf("it failed: %v", err) }})
		c.refuse = true
		s.Start()
		time.Sleep(time.Minute) // a call
		if n := len(c.take()); n < 10 || n > 40 {
			t.Errorf("it asked %d times in a minute", n)
		}
		c.mu.Lock()
		c.refuse = false
		c.mu.Unlock()
		time.Sleep(again)
		going(t, s, true)
		want(t, c, "on")

		p.s.die()
		going(t, s, false)
		p.s.revive()
		going(t, s, true)
		want(t, c, "record false", "on")
		if s.Stats().Moves != 0 {
			t.Error("it did not go to another device")
		}
	})
}

// TestTaken is Android's loss of the audio focus, which nobody gives back.
func TestTaken(t *testing.T) {
	onPhoneScript(t, func(t *testing.T, p *fakePhone, c *fakeClaim, d *Driver) {
		failed := make(chan error, 10)
		music := device.Config{Yields: true, Failed: func(err error) { failed <- err }}
		s, _ := play(t, d, music)
		game, _ := play(t, d, device.Config{Failed: func(err error) { t.Errorf("it failed: %v", err) }})
		s.Start()
		game.Start()
		going(t, game, true)
		c.take()
		p.s.take()
		going(t, game, false)
		if len(failed) != 1 || <-failed != device.ErrYielded {
			t.Error("the music did not pause")
		}
		time.Sleep(time.Minute)
		want(t, c)
		// The user plays it again, and with it all the app sounds.
		s, _ = play(t, d, music)
		s.Start()
		going(t, s, true)
		going(t, game, true)
		want(t, c, "on")
		p.s.take()
		p.s.front()
		time.Sleep(2 * regret)
		going(t, game, true)
		if len(failed) != 1 {
			t.Error("the music did not pause the second time")
		}
	})
}
