//go:build (darwin || linux) && (amd64 || arm64)

package coreaudio

import (
	"errors"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/kuronosu/tela/internal/audio/device"
	"github.com/kuronosu/tela/internal/audio/pcm"
)

// script runs a test on a scripted Mac, whose time is the test's, and checks
// that nothing is left once the driver is closed.
func script(t *testing.T, f func(t *testing.T, m *fakeMac, d *Driver)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		m := newMac(t)
		d := newDriver(m)
		defer func() {
			if err := d.Close(); err != nil {
				t.Error(err)
			}
			synctest.Wait()
			if l := m.leaks(); l != "" {
				t.Errorf("after Close: %s", l)
			}
		}()
		f(t, m, d)
	})
}

func (m *fakeMac) withSpeakers() {
	m.add(speakers, false, true)
	m.add(mic, true, true)
}

func play(t testing.TB, d *Driver, cfg device.Config) (device.Stream, *source) {
	t.Helper()
	src := &source{}
	if cfg.Process == nil {
		cfg.Process = src.process
	}
	s, err := d.OpenOutput(cfg)
	if err != nil {
		t.Fatal(err)
	}
	src.channels = s.Format().Channels
	return s, src
}

func position(t testing.TB, s device.Stream) int {
	t.Helper()
	p, _, ok := s.Position()
	if !ok {
		t.Fatal("no position")
	}
	return int(p)
}

// heardAt is the frame that the device plays now, as the script knows it.
func heardAt(m *fakeMac, u *macUnit) int {
	frames, at := u.played(2)
	now := time.Since(m.epoch)
	last := 0
	for i, f := range frames {
		if at[i] <= now && f > 0 {
			last = f
		}
	}
	return last
}

func TestPlay(t *testing.T) {
	script(t, func(t *testing.T, m *fakeMac, d *Driver) {
		m.withSpeakers()
		s, src := play(t, d, device.Config{})
		if s.Format() != (pcm.Format{Rate: 48000, Channels: 2}) {
			t.Errorf("the format is %v", s.Format())
		}
		if _, _, ok := s.Position(); ok {
			t.Error("a stream that never ran has a position")
		}
		synctest.Wait()
		if _, calls := src.given(); calls != 0 || len(m.running()) != 0 {
			t.Error("it runs before Start")
		}
		if err := s.Start(); err != nil {
			t.Fatal(err)
		}
		last := 0
		for range 2000 {
			time.Sleep(time.Millisecond)
			p, _, ok := s.Position()
			if !ok {
				continue
			}
			if int(p) < last {
				t.Fatalf("the position went back from %d to %d", last, p)
			}
			last = int(p)
			if want := heardAt(m, m.onlyUnit(t)); want > 0 && (last < want-100 || last > want+100) {
				t.Fatalf("the position is %d, and %d is heard", last, want)
			}
		}
		u := m.onlyUnit(t)
		frames, _ := u.played(2)
		end, holes := inOrder(t, frames, 1)
		if holes != 0 || end < 90000 {
			t.Errorf("heard up to %d with %d holes", end, holes)
		}
		if st := s.Stats(); st != (device.Stats{}) {
			t.Errorf("%+v", st)
		}
		// 256 frames and 6 ms in the ring, 256 of the cycle, 100 and 50 after.
		if l := s.Latency(); l < 19*time.Millisecond || l > 21*time.Millisecond {
			t.Errorf("the latency is %v", l)
		}
		// That is for the first frame of a block: the others wait for it.
		given, _ := src.given()
		if d := time.Duration(given-last) * time.Second / 48000; d > s.Latency()+6*time.Millisecond || d < s.Latency()-time.Millisecond {
			t.Errorf("%v between what was given and what is heard, and the latency is %v", d, s.Latency())
		}
		if got := m.cycle(speakers.id); got != 256 {
			t.Errorf("the cycle is %d frames", got)
		}
	})
}

func TestStopKeepsFlushDrops(t *testing.T) {
	script(t, func(t *testing.T, m *fakeMac, d *Driver) {
		m.withSpeakers()
		s, src := play(t, d, device.Config{Latency: 100 * time.Millisecond})
		s.Start()
		time.Sleep(500 * time.Millisecond)
		u := m.onlyUnit(t)
		s.Stop()
		_, calls := src.given()
		p := position(t, s)
		time.Sleep(300 * time.Millisecond)
		if _, n := src.given(); n != calls || position(t, s) != p || len(m.running()) != 0 {
			t.Error("it goes on after Stop")
		}
		if s.Start(); s.Start() != nil {
			t.Error("a second Start")
		}
		time.Sleep(300 * time.Millisecond)
		if m.onlyUnit(t) != u || position(t, s) < p+9000 {
			t.Errorf("after the pause the position is %d, and was %d", position(t, s), p)
		}
		frames, _ := u.played(2)
		last, _ := inOrder(t, frames, 1)

		// Stop, Flush, change, Start.
		s.Stop()
		synctest.Wait()
		if err := s.Flush(); err != nil {
			t.Fatal(err)
		}
		given, _ := src.given()
		if given <= last {
			t.Fatal("nothing waited")
		}
		for range 50 { // it needs no cycle to have room
			s.Flush()
		}
		s.Start()
		time.Sleep(300 * time.Millisecond)
		frames, _ = u.played(2)
		i := slices.Index(frames, given+1)
		if i < 0 || slices.Contains(frames, given) || max(0, slices.Max(frames[:i])) > given {
			t.Fatalf("the frames %d to %d were to be dropped", last, given)
		}
		inOrder(t, frames[i:], given+1)
		if q := position(t, s); q < given+5000 {
			t.Errorf("after the flush the position is %d, and %d was dropped", q, given)
		}
		if st := s.Stats(); st != (device.Stats{}) {
			t.Errorf("%+v", st)
		}

		// While it plays, and while Process runs.
		src.setLate(20 * time.Millisecond)
		time.Sleep(55 * time.Millisecond)
		s.Flush()
		src.setLate(0)
		time.Sleep(200 * time.Millisecond)
		if st := s.Stats(); st.Underruns != 0 {
			t.Errorf("a flush is no underrun: %+v", st)
		}
		if p, want := position(t, s), heardAt(m, u); p < want-100 || p > want+100 {
			t.Errorf("the position is %d, and %d is heard", p, want)
		}
	})
}

// A worker that is past the check of its end when the stream stops still looks
// at the last cycle, which must not start the clock again.
func TestStopHoldsPastTheWorker(t *testing.T) {
	script(t, func(t *testing.T, m *fakeMac, d *Driver) {
		m.withSpeakers()
		out, _ := play(t, d, device.Config{Latency: 100 * time.Millisecond})
		out.Start()
		time.Sleep(500 * time.Millisecond)
		out.Stop()
		p := position(t, out)
		s := out.(*stream)
		s.mu.Lock()
		if c, _ := s.ring.last(); c.got == 0 {
			t.Error("the last cycle is not of before the stop")
		}
		s.seen = cycle{}
		s.observe(time.Now())
		s.mu.Unlock()
		time.Sleep(50 * time.Millisecond)
		if now := position(t, out); now != p {
			t.Errorf("stopped at %d, the position is %d", p, now)
		}
	})
}

// TestCut replaces what waits in the ring from the second cycle on, without a
// gap.
func TestCut(t *testing.T) {
	for _, f := range []pcm.Format{{Rate: 48000, Channels: 2}, {Rate: 44100, Channels: 2}} {
		script(t, func(t *testing.T, m *fakeMac, d *Driver) {
			m.withSpeakers()
			s, src := play(t, d, device.Config{Latency: 100 * time.Millisecond, Cuts: true, Format: f})
			c := s.(device.Cutter)
			c.Cut(func(int64) { t.Error("a stopped stream was cut") })
			s.Start()
			time.Sleep(503 * time.Millisecond)
			u := m.onlyUnit(t)
			if got := m.cycle(speakers.id); got != 512 {
				t.Errorf("the cycle is %d frames", got)
			}
			cut := func() (from, given int) {
				t.Helper()
				given, _ = src.given()
				from = -1
				c.Cut(func(frame int64) {
					if from = int(frame); from > given {
						t.Errorf("cut at %d of %d", from, given)
					}
				})
				synctest.Wait()
				if from < 0 {
					t.Fatal("it was not cut")
				}
				return from, given
			}
			// The cuts come at any moment of a cycle.
			next := 1
			at := 0 // of the next one heard
			for i := range 40 {
				now := time.Since(m.epoch)
				from, given := cut()
				time.Sleep(time.Duration(60+i%11) * time.Millisecond)
				frames, times := u.played(2)
				for frames[at] == 0 {
					at++
				}
				for ; frames[at] == next && next <= from; at++ {
					next++
				}
				if next != from+1 || frames[at] != given+1 {
					t.Fatalf("cut %d at %d of %d: after %d came %d", i, from, given, next-1, frames[at])
				}
				// Two cycles and what the device takes, at most three.
				if after := times[at] - now; after < 10*time.Millisecond || after > 37*time.Millisecond {
					t.Errorf("the cut was heard after %v", after)
				}
				next = given + 1
				if p, want := position(t, s), heardAt(m, u); p < want-100 || p > want+100 {
					t.Errorf("the position is %d, and %d is heard", p, want)
				}
			}
			// Twice at once: the second one is where the first was.
			from, given := cut()
			if again, all := cut(); again != given || all <= given {
				t.Errorf("cut at %d of %d, and then at %d of %d", from, given, again, all)
			}
			time.Sleep(100 * time.Millisecond)
			if p, want := position(t, s), heardAt(m, u); p < want-100 || p > want+100 {
				t.Errorf("the position is %d, and %d is heard", p, want)
			}

			// Process is late for what was cut: some of it plays, which counts.
			if n := s.Stats().Underruns; n != 0 {
				t.Errorf("%d underruns", n)
			}
			src.setLate(40 * time.Millisecond)
			cut()
			src.setLate(0)
			time.Sleep(300 * time.Millisecond)
			if n := s.Stats().Underruns; n != 1 {
				t.Errorf("a cut that came late made %d underruns", n)
			}
			src.setLate(40 * time.Millisecond)
			cut()
			src.setLate(0)
			time.Sleep(30 * time.Millisecond)
			s.Flush() // before all of it was given again
			time.Sleep(300 * time.Millisecond)
			if p, want := position(t, s), heardAt(m, u); p < want-100 || p > want+100 {
				t.Errorf("the position is %d, and %d is heard", p, want)
			}

			// A Stop before the worker did it forgets it.
			src.setLate(5 * time.Millisecond)
			for _, calls := src.given(); ; time.Sleep(100 * time.Microsecond) {
				if _, n := src.given(); n > calls {
					break
				}
			}
			c.Cut(func(int64) { t.Error("a cut ran after Stop") })
			s.Stop()
			s.Start()
			time.Sleep(100 * time.Millisecond)
		})
	}
}

func TestLatencyAsked(t *testing.T) {
	for _, ask := range []time.Duration{0, 5, 30, 50, 100, 200, 1000, 5000} {
		ask *= time.Millisecond
		for _, f := range []pcm.Format{{Rate: 48000, Channels: 2}, {Rate: 44100, Channels: 2}, {Rate: 8000, Channels: 2}, {Rate: 192000, Channels: 2}} {
			script(t, func(t *testing.T, m *fakeMac, d *Driver) {
				m.withSpeakers()
				s, src := play(t, d, device.Config{Latency: ask, Format: f})
				s.Start()
				time.Sleep(2500 * time.Millisecond)
				l := s.Latency()
				if want := min(ask, maxLatency); l > max(want, 25*time.Millisecond) || l < want-2*time.Millisecond {
					t.Errorf("%v at %v: got %v", ask, f, l)
				}
				given, calls := src.given()
				if d := f.Duration(int64(given - position(t, s))); d > l+maxCycle+time.Millisecond || d < l/2-5*time.Millisecond {
					t.Errorf("%v at %v: %v waits, and the latency is %v", ask, f, d, l)
				}
				if st := s.Stats(); st != (device.Stats{}) {
					t.Errorf("%v at %v: %+v", ask, f, st)
				}
				frames, _ := m.onlyUnit(t).played(2)
				if _, holes := inOrder(t, frames, 1); holes != 0 {
					t.Errorf("%v at %v: %d holes", ask, f, holes)
				}
				if ask >= 200*time.Millisecond && calls > 60+4*f.Rate/maxBlock {
					t.Errorf("%v at %v: %d calls in 2.5 s", ask, f, calls)
				}
			})
		}
	}
}

func TestUnderrun(t *testing.T) {
	script(t, func(t *testing.T, m *fakeMac, d *Driver) {
		m.withSpeakers()
		s, src := play(t, d, device.Config{})
		s.Start()
		time.Sleep(100 * time.Millisecond)
		l := s.Latency()
		for i := range 3 {
			src.setLate(60 * time.Millisecond)
			time.Sleep(65 * time.Millisecond)
			src.setLate(0)
			time.Sleep(500 * time.Millisecond)
			if n := s.Stats().Underruns; n < int64(i+1) || n > int64(3*i+3) {
				t.Errorf("%d underruns", n)
			}
			if s.Latency() <= l {
				t.Errorf("the latency is still %v", l)
			}
			l = s.Latency()
		}
		if l > lowSlackMax+lowCycleMax {
			t.Errorf("the latency grew to %v", l)
		}
		u := m.onlyUnit(t)
		frames, _ := u.played(2)
		if _, holes := inOrder(t, frames, 1); holes == 0 {
			t.Error("no silence")
		}
		if p, want := position(t, s), heardAt(m, u); p < want-100 || p > want+100 {
			t.Errorf("the position is %d, and %d is heard", p, want)
		}
	})
}

func TestOverload(t *testing.T) {
	script(t, func(t *testing.T, m *fakeMac, d *Driver) {
		m.withSpeakers()
		s, _ := play(t, d, device.Config{})
		fixed, _ := play(t, d, device.Config{Latency: 50 * time.Millisecond})
		s.Start()
		time.Sleep(2 * time.Second)
		if st := s.Stats(); st.Underruns != 0 {
			t.Errorf("%+v", st)
		}
		for i, want := range []uint32{512, 1024, 1024} {
			m.mu.Lock()
			m.skip = 2
			m.mu.Unlock()
			time.Sleep(2 * time.Second)
			if n := s.Stats().Underruns; n != int64(i+1) {
				t.Errorf("%d underruns after %d overloads", n, i+1)
			}
			// The other stream wants a cycle of 512, so that is the most.
			want = min(want, 512)
			if got := m.cycle(speakers.id); got != want {
				t.Errorf("the cycle is %d, want %d", got, want)
			}
		}
		l := s.Latency()
		fixed.Close()
		time.Sleep(time.Second)
		if got := m.cycle(speakers.id); got != 1024 && got != 2048 {
			t.Errorf("the cycle is %d without the other stream", got)
		}
		if s.Latency() <= l {
			t.Errorf("the latency is still %v", l)
		}
	})
}

func TestNoHostTime(t *testing.T) {
	script(t, func(t *testing.T, m *fakeMac, d *Driver) {
		m.withSpeakers()
		m.noHost = true
		s, _ := play(t, d, device.Config{})
		s.Start()
		time.Sleep(time.Second)
		if p := position(t, s); p < 46000 || p > 48000 {
			t.Errorf("the position is %d", p)
		}
	})
}

func TestMoves(t *testing.T) {
	script(t, func(t *testing.T, m *fakeMac, d *Driver) {
		m.withSpeakers()
		m.add(usb, false, false)
		s, _ := play(t, d, device.Config{})
		named, _ := play(t, d, device.Config{Device: usb.uid})
		if named.Format().Rate != 44100 {
			t.Errorf("the format is %v", named.Format())
		}
		s.Start()
		time.Sleep(500 * time.Millisecond)
		first := m.onlyUnit(t)
		p := position(t, s)

		m.setDefault(usb.id, false)
		time.Sleep(500 * time.Millisecond)
		second := m.onlyUnit(t)
		if second.cfg.device != usb.id || second.cfg.rate != 48000 || s.Stats().Moves != 1 || named.Stats().Moves != 0 {
			t.Errorf("on device %d, %+v", second.cfg.device, s.Stats())
		}
		// Nothing is lost: what waited plays on the other one.
		a, _ := first.played(2)
		b, _ := second.played(2)
		last, _ := inOrder(t, a, 1)
		if i := slices.IndexFunc(b, func(f int) bool { return f != 0 }); i < 0 || b[i] != last+1 {
			t.Errorf("after frame %d came %d", last, b[max(i, 0)])
		}
		if q := position(t, s); q < p+18000 || q > p+24000 {
			t.Errorf("the position went from %d to %d in half a second", p, q)
		}
		if st := s.Stats(); st.Underruns != 0 {
			t.Errorf("%+v", st)
		}

		// The device goes away: both go to the default one, and the named one
		// back when it is there again.
		m.remove(usb.id)
		time.Sleep(200 * time.Millisecond)
		if u := m.onlyUnit(t); u.cfg.device != speakers.id {
			t.Errorf("on device %d", u.cfg.device)
		}
		if s.Stats().Moves != 2 || named.Stats().Moves != 1 {
			t.Errorf("%+v, %+v", s.Stats(), named.Stats())
		}
		m.add(usb, false, false)
		time.Sleep(200 * time.Millisecond)
		if s.Stats().Moves != 2 || named.Stats().Moves != 2 {
			t.Errorf("%+v, %+v", s.Stats(), named.Stats())
		}

		// Another rate of the same device is no move, but another unit.
		opened := m.everOpened()
		m.change(speakers.id, func(h *hardware) { h.rate = 96000 })
		time.Sleep(200 * time.Millisecond)
		if n := m.everOpened(); n == opened || s.Stats().Moves != 2 {
			t.Errorf("%d units, %+v", n-opened, s.Stats())
		}
		if got := m.cycle(speakers.id); got != 512 {
			t.Errorf("the cycle is %d frames", got)
		}
	})
}

func TestNoDeviceLeft(t *testing.T) {
	script(t, func(t *testing.T, m *fakeMac, d *Driver) {
		m.withSpeakers()
		failed := make(chan error, 2)
		s, src := play(t, d, device.Config{Failed: func(err error) { failed <- err }})
		s.Start()
		time.Sleep(200 * time.Millisecond)
		m.remove(speakers.id)
		time.Sleep(2 * time.Second)
		p := position(t, s)
		_, calls := src.given()
		m.add(speakers, false, true) // in time
		time.Sleep(200 * time.Millisecond)
		if u := m.onlyUnit(t); u.cfg.device != speakers.id || position(t, s) < p+5000 || s.Stats().Moves != 0 {
			t.Errorf("after it came back: %d, %+v", position(t, s), s.Stats())
		}
		if _, n := src.given(); n == calls {
			t.Error("Process does not run")
		}
		m.remove(speakers.id)
		select {
		case err := <-failed:
			t.Fatalf("failed at once: %v", err)
		case <-time.After(patience - time.Second):
		}
		select {
		case err := <-failed:
			if !errors.Is(err, device.ErrNoDevice) {
				t.Error(err)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("it did not fail")
		}
		if err := s.Start(); !errors.Is(err, device.ErrNoDevice) {
			t.Errorf("Start: %v", err)
		}
		if err := s.Close(); err != nil {
			t.Error(err)
		}
		if err := s.Start(); err != device.ErrClosed {
			t.Errorf("Start after Close: %v", err)
		}
		synctest.Wait()
		if l := m.leaks(); l != "" {
			t.Errorf("with no stream: %s", l)
		}
	})
}

func TestStartFails(t *testing.T) {
	script(t, func(t *testing.T, m *fakeMac, d *Driver) {
		m.withSpeakers()
		failed := make(chan error, 1)
		s, _ := play(t, d, device.Config{Failed: func(err error) { failed <- err }})
		m.noStart = errors.New("'!hog'")
		if err := s.Start(); err != nil {
			t.Fatal(err)
		}
		err := <-failed
		if !errors.Is(err, device.ErrNoDevice) || !strings.Contains(err.Error(), "!hog") {
			t.Error(err)
		}
	})
}

// TestStuck is a unit that says it runs and makes no cycle, as after sleep.
func TestStuck(t *testing.T) {
	script(t, func(t *testing.T, m *fakeMac, d *Driver) {
		m.withSpeakers()
		failed := make(chan error, 1)
		s, _ := play(t, d, device.Config{Failed: func(err error) { failed <- err }})
		s.Start()
		time.Sleep(time.Second)
		u, p := m.onlyUnit(t), position(t, s)
		freeze := func(yes bool) { m.mu.Lock(); m.frozen = yes; m.mu.Unlock() }
		freeze(true)
		time.Sleep(stall / 2)
		if m.onlyUnit(t) != u {
			t.Error("opened again too soon")
		}
		time.Sleep(stall)
		freeze(false)
		time.Sleep(time.Second)
		if m.onlyUnit(t) == u || position(t, s) < p+20000 || s.Stats().Moves != 0 {
			t.Errorf("the position is %d, and was %d", position(t, s), p)
		}
		freeze(true)
		start := time.Now()
		if err := <-failed; !errors.Is(err, device.ErrNoDevice) {
			t.Error(err)
		}
		if d := time.Since(start); d > (stalls+2)*stall {
			t.Errorf("it took %v to fail", d)
		}
	})
}

func TestSlowStart(t *testing.T) {
	script(t, func(t *testing.T, m *fakeMac, d *Driver) {
		m.withSpeakers()
		m.slowStart = 2 * time.Second
		s, _ := play(t, d, device.Config{})
		now := time.Now()
		s.Start()
		s.Stop()
		s.Start()
		s.Flush()
		s.Stop()
		if d := time.Since(now); d != 0 {
			t.Errorf("the calls waited %v for the device", d)
		}
		time.Sleep(5 * time.Second)
		if len(m.running()) != 0 {
			t.Error("a stopped stream runs")
		}
		s.Start()
		time.Sleep(3 * time.Second)
		if position(t, s) < 40000 || s.Stats() != (device.Stats{}) {
			t.Errorf("the position is %d, %+v", position(t, s), s.Stats())
		}
		s.Stop()
		s.Start()
	})
}

func TestCapture(t *testing.T) {
	script(t, func(t *testing.T, m *fakeMac, d *Driver) {
		m.withSpeakers()
		rec := &recorder{}
		s, err := d.OpenInput(device.Config{Process: rec.process})
		if err != nil {
			t.Fatal(err)
		}
		if s.Format() != (pcm.Format{Rate: 48000, Channels: 1}) || m.asked != 1 {
			t.Errorf("the format is %v", s.Format())
		}
		time.Sleep(time.Second)
		s.Start()
		start := time.Now()
		last := 0
		for range 1000 {
			time.Sleep(time.Millisecond)
			p, _, ok := s.Position()
			// The first frame was at the microphone 100 frames, the offset
			// and the latency, before the start.
			if now := int(time.Since(start).Seconds()*48000) + 100; ok && (int(p) < last || int(p) < now-200 || int(p) > now+200) {
				t.Fatalf("the position is %d after %d, and it captures %d", p, last, now)
			}
			last = int(p)
		}
		got := rec.got()
		for i, v := range got {
			if v != uint32(i+1) {
				t.Fatalf("value %d is %d", i+1, v)
			}
		}
		if len(got) < 46000 || s.Stats() != (device.Stats{}) {
			t.Errorf("%d frames, %+v", len(got), s.Stats())
		}
		// 256 frames, and 100 of the offset and the latency.
		if l := s.Latency(); l < 7*time.Millisecond || l > 8*time.Millisecond {
			t.Errorf("the latency is %v", l)
		}
		s.Stop()
		time.Sleep(100 * time.Millisecond)
		if n := len(rec.got()); len(m.running()) != 0 {
			t.Errorf("it captures after Stop: %d", n)
		}
	})
}

func TestCaptureLate(t *testing.T) {
	script(t, func(t *testing.T, m *fakeMac, d *Driver) {
		m.withSpeakers()
		late := 2 * time.Second
		s, err := d.OpenInput(device.Config{Process: func([]float32) { time.Sleep(late); late = 0 }})
		if err != nil {
			t.Fatal(err)
		}
		s.Start()
		time.Sleep(3 * time.Second)
		if n := s.Stats().Underruns; n != 1 {
			t.Errorf("%d underruns", n)
		}
	})
}

func TestCaptureConverts(t *testing.T) {
	script(t, func(t *testing.T, m *fakeMac, d *Driver) {
		m.withSpeakers()
		m.add(headset, true, false)
		rec := &recorder{}
		s, err := d.OpenInput(device.Config{Format: pcm.Format{Rate: 24000, Channels: 2}, Latency: 50 * time.Millisecond, Process: rec.process})
		if err != nil {
			t.Fatal(err)
		}
		s.Start()
		time.Sleep(time.Second)
		if n := len(rec.got()) / 2; n < 22000 || n > 24000 {
			t.Errorf("%d frames in a second", n)
		}
		if p := position(t, s); p < 23000 || p > 24500 {
			t.Errorf("the position is %d", p)
		}
		if r := m.onlyUnit(t).cfg; r.rate != 48000 || !slices.Equal(r.routes, []int32{0, 0}) {
			t.Errorf("%+v", r)
		}
		m.setDefault(headset.id, true)
		time.Sleep(time.Second)
		if p := position(t, s); p < 46000 || p > 49000 {
			t.Errorf("after the move the position is %d", p)
		}
		if st := s.Stats(); st.Moves != 1 || st.Underruns != 0 {
			t.Errorf("%+v", st)
		}
		s.Flush()
		time.Sleep(100 * time.Millisecond)
	})
}

func TestMicrophoneDenied(t *testing.T) {
	script(t, func(t *testing.T, m *fakeMac, d *Driver) {
		m.withSpeakers()
		m.mic = device.ErrPermission
		if s, err := d.OpenInput(device.Config{Process: func([]float32) {}}); s != nil || !errors.Is(err, device.ErrPermission) {
			t.Errorf("%v, %v", s, err)
		}
		if m.everOpened() != 0 {
			t.Error("a unit was opened")
		}
	})
}

func TestOpenErrors(t *testing.T) {
	script(t, func(t *testing.T, m *fakeMac, d *Driver) {
		none := func([]float32) {}
		if _, err := d.OpenOutput(device.Config{Process: none}); !errors.Is(err, device.ErrNoDevice) {
			t.Errorf("without devices: %v", err)
		}
		m.withSpeakers()
		if _, err := d.OpenOutput(device.Config{}); err == nil {
			t.Error("without Process")
		}
		if _, err := d.OpenOutput(device.Config{Device: "none", Process: none}); !errors.Is(err, device.ErrNoDevice) || !strings.Contains(err.Error(), `"none"`) {
			t.Errorf("a device that is not there: %v", err)
		}
		if _, err := d.OpenOutput(device.Config{Device: mic.uid, Process: none}); !errors.Is(err, device.ErrNoDevice) {
			t.Errorf("playing on a microphone: %v", err)
		}
		if _, err := d.OpenOutput(device.Config{Format: pcm.Format{Channels: 9}, Process: none}); !errors.Is(err, pcm.ErrUnsupported) {
			t.Errorf("nine channels: %v", err)
		}
		d.Close()
		if _, err := d.OpenOutput(device.Config{Process: none}); err != device.ErrClosed {
			t.Errorf("after Close: %v", err)
		}
		if _, err := d.Devices(); err != device.ErrClosed {
			t.Errorf("after Close: %v", err)
		}
		if _, err := d.Watch(func() {}); err != device.ErrClosed {
			t.Errorf("after Close: %v", err)
		}
	})
}

func TestDevicesAndWatch(t *testing.T) {
	script(t, func(t *testing.T, m *fakeMac, d *Driver) {
		m.add(usb, false, false)
		m.withSpeakers()
		stereo := pcm.Format{Rate: 48000, Channels: 2}
		want := []device.Info{
			{ID: speakers.uid, Name: "Speakers", Default: true, Format: stereo},
			{ID: mic.uid, Name: "Microphone", Input: true, Default: true, Format: pcm.Format{Rate: 48000, Channels: 1}},
			{ID: usb.uid, Name: "Headphones", Format: pcm.Format{Rate: 44100, Channels: 2}},
		}
		if got, err := d.Devices(); err != nil || !slices.Equal(got, want) {
			t.Errorf("%+v, %v", got, err)
		}
		if l := m.leaks(); l != "" {
			t.Errorf("nobody watches: %s", l)
		}
		var calls, other atomic.Int32
		stop, err := d.Watch(func() { calls.Add(1) })
		if err != nil {
			t.Fatal(err)
		}
		step := func(what string, n int32, f func()) {
			t.Helper()
			before := calls.Load()
			f()
			time.Sleep(200 * time.Millisecond)
			if calls.Load() != before+n {
				t.Errorf("%s: %d calls, want %d", what, calls.Load()-before, n)
			}
		}
		step("nothing", 0, func() {})
		step("nothing new", 0, func() { m.tell(0); m.tell(usb.id) })
		step("a device", 1, func() { m.add(headset, true, false) })
		step("another default one", 1, func() { m.setDefault(usb.id, false) })
		step("another rate", 1, func() { m.change(headset.id, func(h *hardware) { h.rate = 24000 }) })
		step("a device that goes", 1, func() { m.remove(usb.id) })
		stop2, _ := d.Watch(func() { other.Add(1) })
		step("two watchers", 1, func() { m.remove(headset.id) })
		stop()
		step("one stopped", 0, func() { m.add(headset, true, false) })
		if other.Load() != 2 {
			t.Errorf("the other watcher had %d calls", other.Load())
		}
		stop2()
		synctest.Wait()
		if l := m.leaks(); l != "" {
			t.Errorf("nobody watches: %s", l)
		}
	})
}

// TestClose closes streams in all their states, from several goroutines.
func TestClose(t *testing.T) {
	script(t, func(t *testing.T, m *fakeMac, d *Driver) {
		m.withSpeakers()
		m.slowStart = 10 * time.Millisecond
		var wg sync.WaitGroup
		defer wg.Wait()
		for i := range 20 {
			s, _ := play(t, d, device.Config{Latency: time.Duration(i) * 10 * time.Millisecond})
			wg.Go(func() {
				for j := range 40 {
					switch (i + j) % 5 {
					case 0, 3:
						s.Start()
					case 1:
						s.Stop()
					case 2:
						s.Flush()
					case 4:
						s.Position()
					}
					time.Sleep(time.Duration(i*j%7) * 3 * time.Millisecond)
				}
				if i%2 == 0 {
					s.Close()
				}
			})
		}
		time.Sleep(200 * time.Millisecond)
		m.remove(speakers.id)
		time.Sleep(100 * time.Millisecond)
		m.add(speakers, false, true)
		time.Sleep(50 * time.Millisecond)
		d.Close()
	})
}

// TestFailedCloses closes the driver from Failed.
func TestFailedCloses(t *testing.T) {
	script(t, func(t *testing.T, m *fakeMac, d *Driver) {
		m.withSpeakers()
		closed := make(chan time.Duration)
		s, _ := play(t, d, device.Config{Failed: func(error) {
			now := time.Now()
			d.Close()
			closed <- time.Since(now)
		}})
		s.Start()
		m.remove(speakers.id)
		if d := <-closed; d > time.Second {
			t.Errorf("Close took %v", d)
		}
	})
}

// TestWatchWithoutDevices is a Mac mini with nothing plugged in, and then
// something.
func TestWatchWithoutDevices(t *testing.T) {
	script(t, func(t *testing.T, m *fakeMac, d *Driver) {
		var calls atomic.Int32
		stop, err := d.Watch(func() { calls.Add(1) })
		if err != nil {
			t.Fatal(err)
		}
		defer stop()
		for i, change := range []func(){
			func() { m.add(usb, false, true) },
			func() { m.remove(usb.id) },
			func() { m.add(usb, false, true) },
		} {
			change()
			time.Sleep(200 * time.Millisecond)
			if n := calls.Load(); n != int32(i+1) {
				t.Errorf("after the change %d: %d calls", i+1, n)
			}
		}
	})
}

// TestCloseWhileOpening closes the driver while the system opens a unit, which
// a Bluetooth device takes its time for.
func TestCloseWhileOpening(t *testing.T) {
	for _, fails := range []bool{false, true} {
		script(t, func(t *testing.T, m *fakeMac, d *Driver) {
			m.withSpeakers()
			m.slowOpen = time.Second
			opened := make(chan error, 1)
			go func() {
				_, err := d.OpenOutput(device.Config{Process: func([]float32) {}})
				opened <- err
			}()
			time.Sleep(500 * time.Millisecond)
			if fails {
				m.remove(speakers.id)
			}
			d.Close()
			if l := m.leaks(); l != "" {
				t.Errorf("Close did not wait: %s", l)
			}
			if err := <-opened; err != device.ErrClosed {
				t.Errorf("the stream opened with %v", err)
			}
		})
	}
}

// TestHeld keeps the sound from the app for longer than a stream looks for a
// device, as a call does on a phone.
func TestHeld(t *testing.T) {
	script(t, func(t *testing.T, m *fakeMac, d *Driver) {
		m.withSpeakers()
		s, _ := play(t, d, device.Config{Failed: func(err error) { t.Errorf("it failed: %v", err) }})
		s.Start()
		time.Sleep(300 * time.Millisecond)
		u := m.onlyUnit(t)
		m.keep(true)
		synctest.Wait()
		if len(m.running()) != 0 {
			t.Fatal("it plays while the sound is not its own")
		}
		at := position(t, s)
		time.Sleep(time.Minute)
		if p := position(t, s); p != at {
			t.Errorf("held, the position went from %d to %d", at, p)
		}
		m.keep(false)
		time.Sleep(300 * time.Millisecond)
		if p := position(t, s); p < at+12000 || m.onlyUnit(t) != u {
			t.Errorf("given back, the position is %d, and was %d", p, at)
		}
		frames, _ := u.played(2)
		inOrder(t, frames, 1) // nothing was lost
		if st := s.Stats(); st != (device.Stats{}) {
			t.Errorf("%+v", st)
		}

		// Stopped and started meanwhile, it waits too.
		m.keep(true)
		s.Stop()
		s.Start()
		time.Sleep(10 * time.Second)
		if len(m.running()) != 0 {
			t.Error("it plays while the sound is not its own")
		}
		s.Stop()
		m.keep(false)
		time.Sleep(100 * time.Millisecond)
		if len(m.running()) != 0 {
			t.Error("a stopped stream runs")
		}
	})
}

// TestYields ends the streams of what the user started, and those only.
func TestYields(t *testing.T) {
	script(t, func(t *testing.T, m *fakeMac, d *Driver) {
		m.withSpeakers()
		failed := make(chan error, 10)
		music, _ := play(t, d, device.Config{Yields: true, Failed: func(err error) { failed <- err }})
		paused, _ := play(t, d, device.Config{Yields: true, Failed: func(err error) { t.Errorf("a stopped stream failed: %v", err) }})
		game, _ := play(t, d, device.Config{Failed: func(err error) { t.Errorf("it failed: %v", err) }})
		music.Start()
		game.Start()
		time.Sleep(200 * time.Millisecond)
		m.keep(true) // also one that waits
		m.yield()
		synctest.Wait()
		if len(failed) != 1 || <-failed != device.ErrYielded || music.Start() != device.ErrYielded {
			t.Error("the music did not yield")
		}
		m.keep(false)
		time.Sleep(200 * time.Millisecond)
		m.onlyUnit(t)
		if err := paused.Start(); err != nil {
			t.Fatal(err)
		}
		time.Sleep(100 * time.Millisecond)
		if len(m.running()) != 2 {
			t.Error("what the user started after it does not play")
		}
	})
}
