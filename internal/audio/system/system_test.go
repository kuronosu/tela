package system

import (
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/audio/device"
)

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); !ok(); time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("waited 5 s for %s", what)
		}
	}
}

// The driver opens when something needs it, is shared, and closes a while
// after nothing does.
func TestDriverIsShared(t *testing.T) {
	var opened atomic.Int32
	var f *device.Fake
	s := New(func(app, id string) (device.Driver, error) {
		if opened.Add(1) == 2 {
			return nil, device.ErrNoDevice
		}
		f = device.NewFake()
		return f, nil
	})
	s.linger = 20 * time.Millisecond
	a, err := s.Acquire("app", "id")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := s.Acquire("app", "id")
	if a != b || opened.Load() != 1 {
		t.Errorf("opened %d times", opened.Load())
	}
	closed := func() bool { _, err := f.Devices(); return err != nil }
	s.Release()
	time.Sleep(50 * time.Millisecond)
	if closed() {
		t.Error("closed while something uses it")
	}
	s.Release()
	c, _ := s.Acquire("app", "id") // back before it closes
	s.Release()
	if c != a {
		t.Error("it did not linger")
	}
	waitFor(t, "the driver to close", closed)

	if _, err := s.Acquire("app", "id"); !errors.Is(err, device.ErrNoDevice) {
		t.Errorf("the error of the driver: %v", err)
	}
	if _, err := s.Acquire("app", "id"); err != nil || opened.Load() != 3 {
		t.Errorf("after a failure: %v", err)
	}
	s.End()
	if _, err := s.Acquire("app", "id"); !errors.Is(err, ErrEnded) {
		t.Errorf("after End: %v", err)
	}
}

// The process of a test reaches no device.
func TestProcessInATest(t *testing.T) {
	if _, err := Process().Acquire("app", "id"); !errors.Is(err, device.ErrNoDevice) {
		t.Errorf("a test opens the devices of the machine: %v", err)
	}
}

// A Worker never misses a call, never runs twice at once, and leaves nothing
// behind.
func TestWorker(t *testing.T) {
	s := New(nil)
	var pokes, done, inside atomic.Int32
	var stay atomic.Bool
	w := s.Worker(func() bool {
		if inside.Add(1) != 1 {
			t.Error("it runs twice at once")
		}
		done.Store(pokes.Load())
		inside.Add(-1)
		return stay.Load()
	})
	w.Ring() // nobody is there
	if s.Busy() {
		t.Error("busy before anything started")
	}
	for i := range 2000 {
		stay.Store(i%3 == 0)
		pokes.Add(1)
		w.Poke()
		if i%10 == 0 {
			waitFor(t, "the worker", func() bool { return !s.Busy() })
			if done.Load() != pokes.Load() {
				t.Fatalf("it did %d of %d", done.Load(), pokes.Load())
			}
		}
	}
	stay.Store(false)
	w.Poke()
	waitFor(t, "the worker to end", func() bool { w.mu.Lock(); defer w.mu.Unlock(); return !w.alive })
	if n := s.working.Load(); n != 0 {
		t.Errorf("%d are working after the end", n)
	}
}

func TestBell(t *testing.T) {
	s := New(nil)
	stop := make(chan struct{})
	var rings, seen atomic.Int32
	b := s.Bell()
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		defer b.End()
		for {
			seen.Store(rings.Load())
			select {
			case <-stop:
				return
			default:
			}
			b.Wait(stop)
		}
	}()
	for range 1000 {
		rings.Add(1)
		b.Ring()
	}
	waitFor(t, "the bell", func() bool { return !s.Busy() })
	if seen.Load() != 1000 {
		t.Errorf("seen %d of 1000", seen.Load())
	}
	close(stop)
	<-ended
	if n := s.working.Load(); n != 0 {
		t.Errorf("%d are working after the end", n)
	}
}

// A goroutine in code of the app's counts for a moment only.
func TestOutside(t *testing.T) {
	s := NewTest(device.NewFake())
	release := make(chan struct{})
	w := s.Worker(func() bool {
		back := s.Outside()
		<-release
		back()
		return false
	})
	w.Poke()
	if !s.Busy() {
		t.Error("not busy right after it went out")
	}
	waitFor(t, "the patience to end", func() bool { return !s.Busy() })
	s.Touch()
	if !s.Busy() {
		t.Error("Touch does not give it time")
	}
	close(release)
	waitFor(t, "its end", func() bool { return s.working.Load() == 0 })
}

type member struct{ state atomic.Int32 }

func (m *member) State() (State, string) { return State(m.state.Load()), "a sound" }
func (m *member) Refresh()               {}
func (m *member) End()                   {}

// What the end of the app waits for.
func TestRest(t *testing.T) {
	s := New(nil)
	rest := func() time.Duration {
		start := time.Now()
		s.Rest()
		return time.Since(start)
	}
	m := &member{}
	s.Join(m)
	var ending atomic.Bool
	done := s.Hold(ending.Load)
	for _, state := range []State{Idle, Waiting, Running} {
		m.state.Store(int32(state))
		if took := rest(); took >= fadeLimit {
			t.Errorf("state %v: waited %v", state, took)
		}
	}

	m.state.Store(int32(Ending))
	time.AfterFunc(20*time.Millisecond, func() { m.state.Store(int32(Idle)) })
	if took := rest(); took < 15*time.Millisecond {
		t.Errorf("cut a fade after %v", took)
	}
	m.state.Store(int32(Ending))
	if took := rest(); took < fadeLimit || took > holdLimit {
		t.Errorf("waited %v for a fade that does not end", took)
	}
	s.Leave(m)

	ending.Store(true)
	time.AfterFunc(fadeLimit+20*time.Millisecond, done)
	if took := rest(); took < fadeLimit || took > holdLimit {
		t.Errorf("waited %v for a recording", took)
	}
}
