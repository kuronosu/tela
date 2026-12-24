// Package devicetest checks that a driver does what package device says: each
// driver's tests run it on their scripted system.
package devicetest

import (
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/audio/device"
	"github.com/kuronosu/tela/internal/audio/pcm"
)

// Bench is a driver on a system that the test moves. It has a stereo speaker of
// 48 kHz, and may have a microphone.
type Bench struct {
	device.Driver
	// Pass lets d pass: the devices play and capture.
	Pass func(d time.Duration)
	// Heard is the samples that the last output played, over all its devices,
	// silence included.
	Heard func() []float32
	// Plug adds an output, which becomes the default one. Unplug takes every
	// output away.
	Plug, Unplug func()
	// Microphone adds one.
	Microphone func()
	// Latency is the most that an output for cuts tells when it asks for none:
	// 300 ms if it is 0.
	Latency time.Duration
}

const ms = time.Millisecond

// player gives the number of each frame, from 1, and checks how it is called.
type player struct {
	t        testing.TB
	channels int

	running sync.Mutex
	mu      sync.Mutex
	allowed bool
	given   int64
	// told is the last position.
	told   int64
	toldAt time.Time
}

func (p *player) process(b []float32) {
	if !p.running.TryLock() {
		p.t.Error("Process runs twice at once")
		return
	}
	defer p.running.Unlock()
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.allowed {
		p.t.Error("Process runs on a stopped stream")
	}
	if len(b) == 0 || len(b)%p.channels != 0 {
		p.t.Errorf("Process has %d samples of %d channels", len(b), p.channels)
	}
	for i := range b {
		if b[i] != 0 {
			p.t.Fatalf("sample %d is %v before Process", i, b[i])
		}
		if i%p.channels == 0 {
			p.given++
		}
		b[i] = float32(p.given)
	}
}

func (p *player) frames() int64 {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.given
}

func (p *player) allow(yes bool) {
	p.mu.Lock()
	p.allowed = yes
	p.mu.Unlock()
}

// start and stop are those of the stream, between which Process may run.
func (p *player) start(s device.Stream) {
	p.t.Helper()
	p.allow(true)
	if err := s.Start(); err != nil {
		p.t.Fatalf("Start: %v", err)
	}
}

func (p *player) stop(s device.Stream) {
	p.t.Helper()
	if err := s.Stop(); err != nil {
		p.t.Fatalf("Stop: %v", err)
	}
	p.allow(false)
}

// position checks that it goes on, and not past what was given.
func (p *player) position(s device.Stream) int64 {
	p.t.Helper()
	frame, at, ok := s.Position()
	given := p.frames()
	if !ok {
		p.t.Fatal("it has no position")
	}
	if frame < p.told || at.Before(p.toldAt) {
		p.t.Errorf("the position went from %d at %v to %d at %v", p.told, p.toldAt, frame, at)
	}
	if frame > given {
		p.t.Errorf("the position is %d, of %d frames given", frame, given)
	}
	p.told, p.toldAt = frame, at
	return frame
}

// pass lets d pass, looking at the position on the way.
func (p *player) pass(b *Bench, s device.Stream, d time.Duration) {
	p.t.Helper()
	for ; d > 0; d -= 10 * ms {
		b.Pass(10 * ms)
		if _, _, ok := s.Position(); ok {
			p.position(s)
		}
	}
}

func eventually(t testing.TB, b *Bench, what string, ok func() bool) {
	t.Helper()
	for range 1000 {
		if ok() {
			return
		}
		b.Pass(10 * ms)
	}
	t.Fatalf("waited 10 s for %s", what)
}

func play(t testing.TB, b *Bench, cfg device.Config) (device.Stream, *player) {
	t.Helper()
	p := &player{t: t, channels: 2}
	cfg.Process = p.process
	s, err := b.OpenOutput(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if f := s.Format(); f != (pcm.Format{Rate: 48000, Channels: 2}) {
		t.Fatalf("the format is %v", f)
	}
	return s, p
}

// heard returns the frames that were heard, without the silence, and checks
// that only jumps of them do not follow the one before.
func heard(t testing.TB, b *Bench, jumps int) []int64 {
	t.Helper()
	var frames []int64
	samples := b.Heard()
	last := int64(0)
	for i := 0; i+1 < len(samples); i += 2 {
		n := int64(samples[i])
		if samples[i+1] != samples[i] {
			t.Fatalf("frame %d has %v and %v", i/2, samples[i], samples[i+1])
		}
		if n == 0 {
			continue
		}
		if n != last+1 {
			if jumps--; jumps < 0 || n <= last {
				t.Fatalf("the frame %d is heard after %d", n, last)
			}
		}
		last = n
		frames = append(frames, n)
	}
	return frames
}

// contract is what every driver does, by name.
var contract = []struct {
	name string
	f    func(t *testing.T, b *Bench)
}{
	{"refused", func(t *testing.T, b *Bench) {
		none := func([]float32) {}
		list, err := b.Devices()
		if err != nil || len(list) == 0 || !list[0].Default {
			t.Fatalf("the devices are %+v, %v", list, err)
		}
		for what, open := range map[string]func(device.Config) (device.Stream, error){"output": b.OpenOutput, "input": b.OpenInput} {
			if what == "input" {
				if _, err := open(device.Config{Process: none}); !errors.Is(err, device.ErrNoDevice) {
					t.Errorf("an input without a microphone: %v", err)
				}
				b.Microphone()
			}
			if s, err := open(device.Config{}); err == nil || s != nil || errors.Is(err, device.ErrNoDevice) {
				t.Errorf("an %s without Process: %v, %v", what, s, err)
			}
			if s, err := open(device.Config{Process: none, Device: "no such device"}); !errors.Is(err, device.ErrNoDevice) || s != nil {
				t.Errorf("an %s on a device that is not there: %v, %v", what, s, err)
			}
			for _, f := range []pcm.Format{{Channels: 9}, {Channels: -1}, {Rate: -1}, {Rate: 1}} {
				if s, err := open(device.Config{Process: none, Format: f}); !errors.Is(err, pcm.ErrUnsupported) || s != nil {
					t.Errorf("an %s of %v: %v, %v", what, f, s, err)
				}
			}
		}
		for range 2 {
			if err := b.Close(); err != nil {
				t.Errorf("Close: %v", err)
			}
		}
		if _, err := b.OpenOutput(device.Config{Process: none}); err != device.ErrClosed {
			t.Errorf("OpenOutput of a closed driver: %v", err)
		}
		if _, err := b.OpenInput(device.Config{Process: none}); err != device.ErrClosed {
			t.Errorf("OpenInput of a closed driver: %v", err)
		}
		if _, err := b.Devices(); err != device.ErrClosed {
			t.Errorf("Devices of a closed driver: %v", err)
		}
		if _, err := b.Watch(func() {}); err != device.ErrClosed {
			t.Errorf("Watch of a closed driver: %v", err)
		}
	}},
	{"before the start", func(t *testing.T, b *Bench) {
		s, p := play(t, b, device.Config{Cuts: true})
		for range 2 {
			if err := s.Stop(); err != nil {
				t.Errorf("Stop: %v", err)
			}
			if err := s.Flush(); err != nil {
				t.Errorf("Flush: %v", err)
			}
			s.(device.Cutter).Cut(func(int64) { t.Error("a stopped stream was cut") })
			b.Pass(100 * ms)
		}
		if f, _, ok := s.Position(); ok {
			t.Errorf("it is at %d", f)
		}
		p.start(s)
		p.start(s)
		p.pass(b, s, 300*ms)
		if f := p.position(s); f < 48*100 {
			t.Errorf("after 300 ms it is at %d", f)
		}
		if f := heard(t, b, 0); len(f) < 48*100 {
			t.Errorf("heard %d frames", len(f))
		}
		if st := s.Stats(); st != (device.Stats{}) {
			t.Errorf("stats %+v", st)
		}
		most := b.Latency
		if most == 0 {
			most = 300 * ms
		}
		if l := s.Latency(); l <= 0 || l > most {
			t.Errorf("latency %v", l)
		}
	}},
	{"stop keeps, flush drops", func(t *testing.T, b *Bench) {
		s, p := play(t, b, device.Config{Latency: 100 * ms})
		p.start(s)
		p.pass(b, s, 300*ms)
		p.stop(s)
		p.stop(s)
		b.Pass(20 * ms)
		at, n := p.position(s), len(heard(t, b, 0))
		b.Pass(200 * ms)
		if f := p.position(s); f != at {
			t.Errorf("stopped, it went from %d to %d", at, f)
		}
		if f := heard(t, b, 0); len(f) != n {
			t.Errorf("stopped, it was heard up to %d, and then %d", n, len(f))
		}
		p.start(s)
		p.pass(b, s, 300*ms)
		heard(t, b, 0) // nothing was lost
		p.stop(s)
		given := p.frames()
		if err := s.Flush(); err != nil {
			t.Errorf("Flush: %v", err)
		}
		p.start(s)
		p.pass(b, s, 300*ms)
		f := heard(t, b, 1)
		if !slices.Contains(f, given+1) || slices.Contains(f, given) {
			t.Errorf("after the flush of %d frames: the last is heard %v, the next %v", given, slices.Contains(f, given), slices.Contains(f, given+1))
		}
		if at := p.position(s); at <= given {
			t.Errorf("after the flush at %d, the position is %d", given, at)
		}
		if st := s.Stats(); st != (device.Stats{}) {
			t.Errorf("stats %+v", st)
		}
	}},
	{"cut", func(t *testing.T, b *Bench) {
		s, p := play(t, b, device.Config{Latency: 100 * ms, Cuts: true})
		p.start(s)
		p.pass(b, s, 300*ms)
		var mu sync.Mutex
		from, given, calls := int64(-1), int64(0), 0
		get := func() (int64, int64, int) { mu.Lock(); defer mu.Unlock(); return from, given, calls }
		at := p.position(s)
		s.(device.Cutter).Cut(func(frame int64) {
			mu.Lock()
			defer mu.Unlock()
			if !p.running.TryLock() {
				t.Error("a cut during Process")
			} else {
				p.running.Unlock()
			}
			from, given = frame, p.frames()
			calls++
		})
		eventually(t, b, "the cut", func() bool { _, _, n := get(); return n > 0 })
		p.pass(b, s, 400*ms)
		f, g, n := get()
		if n != 1 || f < at || f > g {
			t.Errorf("at %d, with %d frames given, %d cuts, at %d", at, g, n, f)
		}
		if g-f < 48*40 {
			t.Errorf("only %d frames of 100 ms were taken back", g-f)
		}
		all := heard(t, b, 1)
		i := slices.Index(all, f)
		if i < 0 || i+1 >= len(all) || all[i+1] != g+1 {
			t.Errorf("after %d comes not %d", f, g+1)
		}
		if at := p.position(s); at <= g {
			t.Errorf("the position is %d after a cut at %d", at, g)
		}
		if st := s.Stats(); st != (device.Stats{}) {
			t.Errorf("stats %+v", st)
		}
	}},
	{"another default device", func(t *testing.T, b *Bench) {
		s, p := play(t, b, device.Config{})
		p.start(s)
		p.pass(b, s, 200*ms)
		b.Plug()
		eventually(t, b, "the move", func() bool { return s.Stats().Moves == 1 })
		at := p.position(s)
		p.pass(b, s, 500*ms)
		if f := p.position(s); f < at+48*250 {
			t.Errorf("after the move it went from %d to %d in 500 ms", at, f)
		}
		if n := s.Stats().Moves; n != 1 {
			t.Errorf("%d moves", n)
		}
	}},
	{"no device left", func(t *testing.T, b *Bench) {
		failed := make(chan error, 10)
		var s device.Stream
		var p *player
		s, p = play(t, b, device.Config{Cuts: true, Failed: func(err error) {
			s.Stop()
			s.Close() // an app may
			failed <- err
		}})
		kept := make(chan error, 10)
		s2, p2 := play(t, b, device.Config{Cuts: true, Failed: func(err error) { kept <- err }})
		p.start(s)
		p2.start(s2)
		b.Pass(100 * ms)
		b.Unplug()
		// The app may pause meanwhile, and not wait for a device to do it.
		b.Pass(50 * ms)
		cut := make(chan int64, 10)
		s2.(device.Cutter).Cut(func(frame int64) { cut <- frame })
		b.Pass(100 * ms)
		if len(cut) == 0 && len(kept) == 0 {
			t.Error("a cut waits for a device")
		}
		eventually(t, b, "the end of the streams", func() bool { return len(failed) > 0 && len(kept) > 0 })
		if err := <-failed; !errors.Is(err, device.ErrNoDevice) {
			t.Errorf("it failed with %v", err)
		}
		if err := <-kept; !errors.Is(err, device.ErrNoDevice) {
			t.Errorf("it failed with %v", err)
		}
		p.allow(false)
		p2.allow(false)
		for what, f := range map[string]func() error{"Start": s2.Start, "Stop": s2.Stop, "Flush": s2.Flush} {
			if err := f(); !errors.Is(err, device.ErrNoDevice) {
				t.Errorf("%s of a stream that failed: %v", what, err)
			}
			if err := b.closed(s, what); err != device.ErrClosed {
				t.Errorf("%s of a closed stream that failed: %v", what, err)
			}
		}
		s2.(device.Cutter).Cut(func(int64) { t.Error("a stream that failed was cut") })
		b.Plug()
		b.Pass(300 * ms)
		if len(failed)+len(kept) != 0 {
			t.Error("Failed was called twice")
		}
		if err := s2.Close(); err != nil {
			t.Errorf("Close of a stream that failed: %v", err)
		}
	}},
	{"closed", func(t *testing.T, b *Bench) {
		failed := func(err error) { t.Errorf("a closed stream failed: %v", err) }
		s, p := play(t, b, device.Config{Cuts: true, Failed: failed})
		other, p2 := play(t, b, device.Config{Failed: failed})
		p.start(s)
		p2.start(other)
		p.pass(b, s, 200*ms)
		for range 2 {
			if err := s.Close(); err != nil {
				t.Errorf("Close: %v", err)
			}
			p.allow(false)
		}
		for _, what := range []string{"Start", "Stop", "Flush"} {
			if err := b.closed(s, what); err != device.ErrClosed {
				t.Errorf("%s of a closed stream: %v", what, err)
			}
		}
		s.(device.Cutter).Cut(func(int64) { t.Error("a closed stream was cut") })
		at := p.position(s)
		p2.pass(b, other, 200*ms) // it goes on
		if f := p.position(s); f != at {
			t.Errorf("closed, it went from %d to %d", at, f)
		}
		if err := b.Close(); err != nil {
			t.Errorf("Close of the driver: %v", err)
		}
		p2.allow(false)
		if err := other.Start(); err != device.ErrClosed {
			t.Errorf("Start after the driver's Close: %v", err)
		}
		b.Pass(100 * ms)
	}},
	{"input", func(t *testing.T, b *Bench) {
		b.Microphone()
		var mu sync.Mutex
		frames, allowed := int64(0), false
		got := func() int64 { mu.Lock(); defer mu.Unlock(); return frames }
		allow := func(yes bool) { mu.Lock(); allowed = yes; mu.Unlock() }
		var ch int
		s, err := b.OpenInput(device.Config{Process: func(b []float32) {
			mu.Lock()
			defer mu.Unlock()
			if !allowed || len(b) == 0 || len(b)%ch != 0 {
				t.Errorf("Process has %d samples; it may run: %v", len(b), allowed)
			}
			frames += int64(len(b) / ch)
		}})
		if err != nil {
			t.Fatal(err)
		}
		ch = s.Format().Channels
		b.Pass(50 * ms)
		if _, _, ok := s.Position(); ok {
			t.Error("it has a position before the start")
		}
		allow(true)
		if err := s.Start(); err != nil {
			t.Fatal(err)
		}
		last := int64(0)
		for range 30 {
			b.Pass(10 * ms)
			if f, _, ok := s.Position(); ok && f < last {
				t.Errorf("the position went from %d to %d", last, f)
			} else if ok {
				last = f
			}
		}
		if n := got(); n < 48*150 || last < 48*150 {
			t.Errorf("after 300 ms it got %d frames and is at %d", n, last)
		}
		if err := s.Stop(); err != nil {
			t.Errorf("Stop: %v", err)
		}
		allow(false)
		n := got()
		b.Pass(100 * ms)
		if c, ok := s.(device.Cutter); ok {
			c.Cut(func(int64) { t.Error("an input was cut") })
		}
		if err := s.Flush(); err != nil {
			t.Errorf("Flush: %v", err)
		}
		allow(true)
		if err := s.Start(); err != nil {
			t.Errorf("Start: %v", err)
		}
		eventually(t, b, "samples after the stop", func() bool { return got() > n })
		if err := s.Close(); err != nil {
			t.Errorf("Close: %v", err)
		}
		allow(false)
		b.Pass(50 * ms)
	}},
	{"watch", func(t *testing.T, b *Bench) {
		var mu sync.Mutex
		var calls [2]int
		get := func(i int) int { mu.Lock(); defer mu.Unlock(); return calls[i] }
		var stops [2]func()
		for i := range stops {
			stop, err := b.Watch(func() {
				// The new list is there.
				if list, err := b.Devices(); err != nil || len(list) == 0 && get(i) == 0 {
					t.Errorf("the devices are %v, %v", list, err)
				}
				mu.Lock()
				calls[i]++
				mu.Unlock()
			})
			if err != nil {
				t.Fatal(err)
			}
			stops[i] = stop
		}
		b.Pass(100 * ms)
		if get(0)+get(1) != 0 {
			t.Error("called for nothing")
		}
		b.Plug()
		eventually(t, b, "the new device", func() bool { return get(0) > 0 && get(1) > 0 })
		b.Pass(100 * ms)
		stops[0]()
		stops[0]()
		n, m := get(0), get(1)
		b.Unplug()
		eventually(t, b, "the end of the devices", func() bool { return get(1) > m })
		if get(0) != n {
			t.Error("a watcher that stopped was called")
		}
		stops[1]()
	}},
	{"a thousand streams", func(t *testing.T, b *Bench) {
		for i := range 1000 {
			s, p := play(t, b, device.Config{Cuts: i%2 == 0})
			if i%3 > 0 {
				p.start(s)
			}
			if i%100 == 0 {
				b.Pass(10 * ms)
			}
			if i%5 == 0 {
				p.stop(s)
				s.Flush()
			}
			if err := s.Close(); err != nil {
				t.Fatal(err)
			}
			p.allow(false)
		}
		b.Pass(50 * ms)
	}},
}

// closed calls a method by its name.
func (b *Bench) closed(s device.Stream, method string) error {
	switch method {
	case "Start":
		return s.Start()
	case "Stop":
		return s.Stop()
	}
	return s.Flush()
}

// Run runs the contract: run calls f in a subtest of that name, with a new
// driver that it closes, and checks that nothing is left of it.
func Run(t *testing.T, run func(t *testing.T, name string, f func(t *testing.T, b *Bench))) {
	for _, c := range contract {
		run(t, c.name, c.f)
	}
}
