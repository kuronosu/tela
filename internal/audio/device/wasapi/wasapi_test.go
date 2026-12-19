package wasapi

import (
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/audio/device"
	"github.com/kuronosu/tela/internal/audio/pcm"
)

var stereo = pcm.Format{Rate: 48000, Channels: 2}

const ms = time.Millisecond

// counter plays the number of each frame, from 1.
type counter struct {
	mu   sync.Mutex
	next int64
	hook func() // called in Process
}

func (c *counter) process(b []float32) {
	c.mu.Lock()
	hook := c.hook
	for i := 0; i < len(b); i += 2 {
		if b[i] != 0 || b[i+1] != 0 {
			panic("the samples to fill are not zeros")
		}
		c.next++
		b[i], b[i+1] = float32(c.next), -float32(c.next)
	}
	c.mu.Unlock()
	if hook != nil {
		hook()
	}
}

func (c *counter) given() int64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.next
}

func (c *counter) setHook(f func()) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.hook = f
}

func (c *counter) hooked() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.hook != nil
}

func play(t *testing.T, d *Driver, cfg device.Config) *stream {
	t.Helper()
	s, err := d.OpenOutput(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return s.(*stream)
}

// inOrder checks that the frames played are from first on, one after the
// other, and returns the last one.
func inOrder(t *testing.T, played []float32, first int64) int64 {
	t.Helper()
	for i := 0; i < len(played); i += 2 {
		if want := float32(first + int64(i/2)); played[i] != want || played[i+1] != -want {
			t.Fatalf("frame %d is %v, want %v", i/2, played[i], want)
		}
	}
	return first + int64(len(played)/2) - 1
}

func position(t *testing.T, s *stream) int64 {
	t.Helper()
	p, _, ok := s.Position()
	if !ok {
		t.Fatal("there is no position")
	}
	return p
}

func TestPlayStopFlush(t *testing.T) {
	w, d := newWorld(t)
	var src counter
	s := play(t, d, device.Config{Latency: 50 * ms, Process: src.process})
	if s.Format() != stereo {
		t.Errorf("the format is %v", s.Format())
	}
	w.advance(t, d, 30*ms)
	if _, _, ok := s.Position(); ok || src.given() != 0 {
		t.Error("it ran before Start")
	}
	s.Start()
	s.Start()
	w.advance(t, d, 200*ms)
	e := w.eps[0]
	if end := inOrder(t, e.played, 1); end != 9600 {
		t.Errorf("played %d frames in 200 ms", end)
	}
	if p := position(t, s); p != 9600 {
		t.Errorf("the position is %d", p)
	}
	if l := s.Latency(); l < 40*ms || l > 55*ms {
		t.Errorf("the latency is %v", l)
	}

	// Stopped: no thread, no Process, and the position holds.
	s.Stop()
	s.Stop()
	w.settle(t, d)
	given := src.given()
	w.advance(t, d, 100*ms)
	if src.given() != given || position(t, s) != 9600 || w.threads != 0 || e.running {
		t.Errorf("stopped: %d frames given of %d, at %d, %d threads", src.given(), given, position(t, s), w.threads)
	}
	// What waited is heard first.
	s.Start()
	w.advance(t, d, 100*ms)
	if end := inOrder(t, e.played, 1); end != 14400 || position(t, s) != 14400 {
		t.Errorf("played to %d, at %d", end, position(t, s))
	}

	// A seek: nothing of before is heard.
	s.Stop()
	s.Flush()
	src.mu.Lock()
	src.next = 100_000
	src.mu.Unlock()
	given = s.given
	w.mu.Lock()
	e.played = nil
	w.mu.Unlock()
	if p := position(t, s); p != 14400 {
		t.Errorf("the flush took the position to %d", p)
	}
	s.Start()
	w.advance(t, d, 50*ms)
	inOrder(t, e.played, 100_001)
	if p := position(t, s); p != given+2400 {
		t.Errorf("after the flush at %d, want %d", p, given+2400)
	}

	// A flush while Process runs drops what it gives too.
	in, out := make(chan struct{}), make(chan struct{})
	src.setHook(func() { in <- struct{}{}; <-out })
	go w.step(10 * ms)
	<-in
	src.setHook(nil)
	s.Flush()
	w.mu.Lock()
	e.played = nil
	w.mu.Unlock()
	next := src.given() + 1
	close(out)
	w.advance(t, d, 50*ms)
	inOrder(t, e.played, next)
	if n := s.Stats(); n != (device.Stats{}) {
		t.Errorf("stats %+v", n)
	}
}

// TestWaits checks that Stop and Close wait for a Process under way, and that
// it does not run after them.
func TestWaits(t *testing.T) {
	for _, end := range []string{"Stop", "Close"} {
		_, d := newWorld(t)
		var src counter
		in, out := make(chan struct{}), make(chan struct{})
		src.setHook(func() { in <- struct{}{}; <-out })
		s := play(t, d, device.Config{Process: src.process})
		s.Start()
		<-in
		src.setHook(func() { t.Error("Process ran after " + end) })
		done := make(chan struct{})
		go func() {
			if end == "Stop" {
				s.Stop()
			} else {
				s.Close()
			}
			close(done)
		}()
		select {
		case <-done:
			t.Errorf("%s did not wait", end)
		case <-time.After(20 * ms):
		}
		close(out)
		<-done
		time.Sleep(5 * ms)
		if end == "Close" && (s.Start() != device.ErrClosed || s.Flush() != device.ErrClosed || s.Close() != nil) {
			t.Error("a closed stream can be used")
		}
	}
}

func TestUnderruns(t *testing.T) {
	for _, short := range []int64{0, 128} {
		w, d := newWorld(t)
		w.list[0].short = short
		var src counter
		lowest := play(t, d, device.Config{Process: src.process})
		lowest.Start()
		w.advance(t, d, 300*ms)
		before := lowest.Latency()
		want := 20 * ms
		if short > 0 {
			want = 10 * ms
		}
		if before > want+2*ms || lowest.Stats().Underruns != 0 {
			t.Errorf("the lowest latency is %v, with %+v", before, lowest.Stats())
		}
		late := func(by time.Duration) {
			in, out := make(chan struct{}), make(chan struct{})
			src.setHook(func() { in <- struct{}{}; <-out })
			go func() {
				<-in
				src.setHook(nil)
				w.step(by)
				close(out)
			}()
			w.step(fakePeriod)
			w.advance(t, d, 100*ms)
		}
		for range 3 {
			late(60 * ms)
		}
		if n := lowest.Stats(); n.Underruns != 3 || n.Moves != 0 {
			t.Errorf("stats %+v", n)
		}
		w.advance(t, d, 500*ms)
		if l := lowest.Latency(); l < before*5/2 || l > before*4 {
			t.Errorf("the latency went from %v to %v", before, l)
		}
		for range 12 {
			late(250 * ms)
		}
		w.advance(t, d, 2*time.Second)
		if l := lowest.Latency(); l > lowLatencyMax+ms || l < lowLatencyMax*9/10 {
			t.Errorf("the latency went up to %v", l)
		}
		lowest.Close()
		w.settle(t, d)

		// One that was asked for is kept.
		src.setHook(nil)
		s := play(t, d, device.Config{Latency: 30 * ms, Process: src.process})
		s.Start()
		w.advance(t, d, 100*ms)
		late(60 * ms)
		w.advance(t, d, 500*ms)
		if l, n := s.Latency(), s.Stats().Underruns; l > 35*ms || n != 1 {
			t.Errorf("the latency asked for went to %v after %d underruns", l, n)
		}
	}
}

func TestMoves(t *testing.T) {
	w, d := newWorld(t)
	w.add("headphones", false)
	var a, b counter
	follows := play(t, d, device.Config{Latency: 40 * ms, Process: a.process})
	stays := play(t, d, device.Config{Device: "speakers", Latency: 40 * ms, Process: b.process})
	paused := play(t, d, device.Config{Latency: 40 * ms, Process: new(counter).process})
	follows.Start()
	stays.Start()
	w.advance(t, d, 100*ms)
	p := position(t, follows)
	w.makeDefault("headphones", false)
	w.advance(t, d, 100*ms)
	if follows.on.id != "headphones" || follows.Stats().Moves != 1 || stays.on.id != "speakers" || stays.Stats().Moves != 0 {
		t.Errorf("on %s after %+v, and on %s after %+v", follows.on.id, follows.Stats(), stays.on.id, stays.Stats())
	}
	// It went on after what the old device had.
	if now := position(t, follows); now < p+stereo.Frames(100*ms) || now > p+stereo.Frames(140*ms) {
		t.Errorf("the position went from %d to %d", p, now)
	}
	paused.Start()
	w.advance(t, d, 10*ms)
	if paused.on.id != "headphones" || paused.Stats().Moves != 1 {
		t.Errorf("the stopped one is on %s", paused.on.id)
	}

	// Its own device goes away: from then on it goes with the default one.
	w.unplug("speakers")
	w.advance(t, d, 50*ms)
	if stays.on.id != "headphones" || stays.Stats().Moves != 1 {
		t.Errorf("on %s after %+v", stays.on.id, stays.Stats())
	}
	w.add("speakers", false)
	w.makeDefault("speakers", false)
	w.advance(t, d, 50*ms)
	if stays.on.id != "speakers" || follows.on.id != "speakers" {
		t.Errorf("on %s and %s", stays.on.id, follows.on.id)
	}

	// With no device the position holds, until there is one.
	w.unplug("headphones")
	w.unplug("speakers")
	w.advance(t, d, 100*ms)
	p = position(t, follows)
	w.advance(t, d, 2*time.Second)
	if position(t, follows) != p {
		t.Error("the position moves with no device")
	}
	w.add("dock", false)
	w.advance(t, d, 600*ms)
	if follows.on.id != "dock" || position(t, follows) <= p {
		t.Errorf("on %s at %d, after %d", follows.on.id, position(t, follows), p)
	}
}

func TestNoDevice(t *testing.T) {
	w, d := newWorld(t)
	ends := make(chan error, 2)
	var s *stream
	s = play(t, d, device.Config{Process: new(counter).process, Failed: func(err error) {
		s.Close() // it may
		ends <- err
	}})
	idle := play(t, d, device.Config{Process: new(counter).process})
	s.Start()
	w.advance(t, d, 100*ms)
	w.unplug("speakers")
	w.advance(t, d, patience-200*ms)
	if len(ends) != 0 {
		t.Fatalf("it ended already: %v", <-ends)
	}
	w.settle(t, d)
	w.step(time.Second)
	if err := <-ends; !errors.Is(err, device.ErrNoDevice) {
		t.Errorf("it ended with %v", err)
	}
	if err := s.Start(); err == nil {
		t.Error("it can be started again")
	}
	if _, err := d.OpenOutput(device.Config{Process: new(counter).process}); !errors.Is(err, device.ErrNoDevice) {
		t.Errorf("opening with no device: %v", err)
	}
	if _, err := d.OpenOutput(device.Config{Device: "nothing", Process: new(counter).process}); !errors.Is(err, device.ErrNoDevice) {
		t.Errorf("opening a device that is not there: %v", err)
	}
	if _, err := d.OpenOutput(device.Config{}); err == nil || errors.Is(err, device.ErrNoDevice) {
		t.Errorf("opening without Process: %v", err)
	}
	// A stopped stream hears of it when it starts.
	idle.Start()
	w.advance(t, d, 100*ms)
	idle.Close()
}

func TestCapture(t *testing.T) {
	w, d := newWorld(t)
	w.add("microphone", true)
	var mu sync.Mutex
	var got []float32
	s, err := d.OpenInput(device.Config{Process: func(b []float32) {
		mu.Lock()
		defer mu.Unlock()
		for i := 0; i < len(b); i += 2 {
			got = append(got, b[i])
		}
	}})
	if err != nil {
		t.Fatal(err)
	}
	in := s.(*stream)
	count := func() int64 {
		mu.Lock()
		defer mu.Unlock()
		for i, v := range got {
			if v != float32(i+1) {
				t.Fatalf("sample %d is %v", i, v)
			}
		}
		return int64(len(got))
	}
	in.Start()
	w.advance(t, d, 205*ms)
	// 195 ms were captured 5 ms ago, with 10 in the making.
	if n, p := count(), position(t, in); n != stereo.Frames(200*ms) || p != stereo.Frames(205*ms) {
		t.Errorf("%d frames, at %d", n, p)
	}
	if l := in.Latency(); l < 9*ms || l > 12*ms {
		t.Errorf("the latency is %v", l)
	}
	in.Stop()
	w.settle(t, d)
	p := position(t, in)
	w.advance(t, d, time.Second)
	if position(t, in) != p {
		t.Error("the position moves while it is stopped")
	}
	in.Start()
	w.advance(t, d, 100*ms)
	// The fake's device starts a period again: what was in it is not counted.
	if now := position(t, in); now < p || now > p+stereo.Frames(101*ms) {
		t.Errorf("after a pause at %d, from %d", now, p)
	}
	if n := in.Stats(); n != (device.Stats{}) {
		t.Errorf("stats %+v", n)
	}
	w.mu.Lock()
	w.eps[0].missed = true
	w.mu.Unlock()
	w.advance(t, d, 20*ms)
	if n := in.Stats().Underruns; n != 1 {
		t.Errorf("%d underruns", n)
	}
	count()

	w.denied = true
	if _, err := d.OpenInput(device.Config{Process: func([]float32) {}}); !errors.Is(err, device.ErrPermission) {
		t.Errorf("opening without permission: %v", err)
	}
}

func TestWatch(t *testing.T) {
	w, d := newWorld(t)
	calls := make(chan struct{}, 10)
	stop, err := d.Watch(func() { calls <- struct{}{} })
	if err != nil {
		t.Fatal(err)
	}
	w.tell(change{}) // nothing that the list has
	time.Sleep(2 * settle)
	if len(calls) != 0 {
		t.Error("a call without a change")
	}
	w.add("headphones", false)
	w.makeDefault("headphones", false)
	<-calls
	list, err := d.Devices()
	if err != nil || len(list) != 2 || list[0].ID != "headphones" || !list[0].Default {
		t.Errorf("%+v, %v", list, err)
	}
	stop()
	stop()
	w.unplug("headphones")
	time.Sleep(2 * settle)
	if len(calls) != 0 {
		t.Error("a call after stop")
	}
	d.Close()
	if _, err := d.Devices(); err != device.ErrClosed {
		t.Errorf("the devices of a closed driver: %v", err)
	}
}

// TestCut replaces what the device was not given yet, three periods ahead of
// what it plays, without a gap.
func TestCut(t *testing.T) {
	w, d := newWorld(t)
	var src counter
	s := play(t, d, device.Config{Latency: 100 * ms, Cuts: true, Process: src.process})
	s.Cut(func(int64) { t.Error("a stopped stream was cut") })
	s.Start()
	w.advance(t, d, 203*ms)
	e := w.eps[0]
	queued := func() int64 { n, _ := e.queued(); return n }
	if n := queued(); n != 1440 {
		t.Errorf("the device has %d frames", n)
	}
	var from int64
	cut := func() {
		t.Helper()
		from = -1
		s.Cut(func(frame int64) {
			from = frame
			if src.given() != s.given+s.taken { // the thread's, as this is
				t.Errorf("%d frames given of %d", s.given+s.taken, src.given())
			}
		})
		w.settle(t, d)
	}
	given := src.given()
	if given < 9600+2400 || given > 9600+4800 {
		t.Errorf("%d frames were given", given)
	}
	cut()
	if from != 9600+1440 {
		t.Errorf("cut at %d, want 11040", from)
	}
	w.advance(t, d, 27*ms)
	if p := position(t, s); p < 10700 || p >= 11040 {
		t.Errorf("before the cut at %d", p)
	}
	w.advance(t, d, 30*ms)
	near := func(p, want int64) bool { return p > want-48 && p <= want } // the clock goes to it in parts
	if p := position(t, s); !near(p, given+1440) {
		t.Errorf("after the cut at %d, want %d", p, given+1440)
	}
	inOrder(t, e.played[:2*11040], 1)
	inOrder(t, e.played[2*11040:], given+1)

	// Twice at once: the second one has nothing to take but what came after.
	given = src.given()
	cut()
	first, again := from, src.given()
	cut()
	if from != given && from != first || src.given() < again {
		t.Errorf("cut at %d and then at %d, with %d given", first, from, given)
	}
	w.advance(t, d, 100*ms)
	heard := e.played[2*11040:]
	inOrder(t, heard[len(heard)-2*2400:], int64(heard[len(heard)-2*2400]))
	if p := position(t, s); !near(p, int64(heard[len(heard)-2])) {
		t.Errorf("at %d, and %v is heard", p, heard[len(heard)-2])
	}

	// What is held goes with the stream to another device, and the place too.
	w.add("headphones", false)
	w.makeDefault("headphones", false)
	w.advance(t, d, 100*ms)
	last, next := int64(heard[len(heard)-2]), w.eps[0]
	if n := int64(next.played[0]); next == e || n <= last || n > last+1440+480+1 {
		t.Errorf("after %d the other device began with %d", last, n)
	}
	end := inOrder(t, next.played, int64(next.played[0]))
	if p := position(t, s); !near(p, end) {
		t.Errorf("at %d, and %d is heard", p, end)
	}

	// A flush drops it.
	given = src.given()
	s.Flush()
	w.settle(t, d)
	n := len(next.played)
	w.advance(t, d, 50*ms)
	if inOrder(t, next.played[n:], given+1); position(t, s) < given {
		t.Errorf("after the flush at %d, want %d or more", position(t, s), given)
	}
	if st := s.Stats(); st.Underruns != 0 {
		t.Errorf("stats %+v", st)
	}

	// A Stop before the thread did it forgets it. Samples that come late raise
	// what the device has.
	in, out := make(chan struct{}), make(chan struct{})
	src.setHook(func() { in <- struct{}{}; <-out })
	go func() {
		for range 60 {
			w.step(ms)
			time.Sleep(100 * time.Microsecond)
		}
	}()
	<-in
	src.setHook(nil)
	s.Cut(func(int64) { t.Error("a cut ran after Stop") })
	stopped := make(chan struct{})
	go func() { s.Stop(); close(stopped) }()
	for s.mu.Lock(); s.want; s.mu.Lock() {
		s.mu.Unlock()
		time.Sleep(50 * time.Microsecond)
	}
	s.mu.Unlock()
	close(out)
	<-stopped
	w.settle(t, d)
	s.Start()
	w.advance(t, d, 50*ms)
}

// TestCutDepth gives the device more each time it ran out.
func TestCutDepth(t *testing.T) {
	w, d := newWorld(t)
	var src counter
	s := play(t, d, device.Config{Latency: 60 * ms, Cuts: true, Process: src.process})
	s.Start()
	w.advance(t, d, 100*ms)
	for i, want := range []int64{1920, 2400, 2880, 2880} {
		in, out := make(chan struct{}), make(chan struct{})
		src.setHook(func() { in <- struct{}{}; <-out })
		go func() {
			<-in
			src.setHook(nil)
			w.step(120 * ms)
			close(out)
		}()
		for len(in) == 0 && src.hooked() {
			w.step(ms)
			time.Sleep(100 * time.Microsecond)
		}
		w.advance(t, d, 100*ms)
		if n := s.Stats().Underruns; n != int64(i+1) || s.depth != want {
			t.Errorf("after %d underruns the device has %d frames, want %d", n, s.depth, want)
		}
	}
	// With all in the device a cut is after what was given.
	given := src.given()
	at := make(chan int64, 1)
	s.Cut(func(frame int64) { at <- frame })
	w.settle(t, d)
	if from := <-at; from != given {
		t.Errorf("cut at %d of %d", from, given)
	}
}

func TestQueue(t *testing.T) {
	f := pcm.Format{Rate: 8000, Channels: 2}
	var q queue
	next, want := float32(0), float32(0)
	for step := range 2000 {
		b := make([]float32, step*7%11*2)
		for i := range b {
			next++
			b[i] = next
		}
		q.push(b)
		for q.frames(f) > int64(step%23) {
			b := q.next(2 * (1 + step%5))
			for _, v := range b {
				if want++; v != want {
					t.Fatalf("step %d: %v, want %v", step, v, want)
				}
			}
			q.drop(len(b))
		}
	}
	if len(q.buf) > 2*64 {
		t.Errorf("it grew to %d", len(q.buf))
	}
}
