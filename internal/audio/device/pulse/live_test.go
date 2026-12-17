//go:build linux

package pulse

import (
	"fmt"
	"math"
	"os"
	"runtime"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/audio/device"
	"github.com/kuronosu/tela/internal/audio/pcm"
)

// The live tests (TELA_LIVE=1) play on a null sink of their own, which they
// load and unload, and record its monitor. They never open the machine's
// speakers or microphones and never change its default devices.

const (
	cmdLoadModule   = 51
	cmdUnloadModule = 52
)

var liveSinks int

var liveStereo = pcm.Format{Rate: 48000, Channels: 2}

// liveSink connects to the running server and returns a null sink's ID.
func liveSink(t testing.TB) (*Driver, string) {
	if os.Getenv("TELA_LIVE") == "" {
		t.Skip("a live test: set TELA_LIVE=1 on a machine with PipeWire or PulseAudio")
	}
	d, err := Open("Tela tests", "dev.telaui.tests")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	return d, loadSink(t, d)
}

// loadNullSink loads a null sink and returns its module's index.
func loadNullSink(c *conn, name string) (module uint32, err error) {
	err = c.call(cmdLoadModule, callTimeout, func(p *packet) {
		p.string("module-null-sink")
		// PulseAudio's takes back samples to write over them when a stream
		// starts, and a monitor never gives those again: no rewinds. A frame
		// number survives in float samples only. The lowest priority, so that
		// no session manager ever prefers it.
		p.string("sink_name=" + name + " norewinds=1 format=float32le rate=48000 channels=2" +
			" sink_properties='device.description=\"Tela test\" priority.session=1 priority.driver=1'")
	}, func(m *message) { module = m.u32() })
	return module, err
}

func loadSink(t testing.TB, d *Driver) string {
	before := liveDefaults(t, d)
	liveSinks++
	name := fmt.Sprintf("tela_test_%d_%d", os.Getpid(), liveSinks)
	c, err := d.connect()
	if err != nil {
		t.Fatal(err)
	}
	module, err := loadNullSink(c, name)
	if err != nil {
		t.Skipf("this server does not load a null sink: %v", err)
	}
	t.Cleanup(func() {
		// Without its sink a stream would move to the speakers: no stream is
		// left by then.
		d.mu.Lock()
		streams := slices.Clone(d.streams)
		d.mu.Unlock()
		for _, s := range streams {
			s.Close()
		}
		if err := c.call(cmdUnloadModule, callTimeout, func(p *packet) { p.u32(module) }, nil); err != nil {
			t.Errorf("unloading the null sink: %v (pactl unload-module %d)", err, module)
		}
		if after := liveDefaults(t, d); after != before {
			t.Errorf("the default devices were %q and are %q", before, after)
		}
	})
	waitFor(t, "the null sink in the list", func() bool {
		list, err := d.Devices()
		return err == nil && slices.ContainsFunc(list, func(i device.Info) bool { return i.ID == name })
	})
	if now := liveDefaults(t, d); now != before {
		t.Fatalf("the null sink changed the default devices: %q, %q", before, now)
	}
	return name
}

// livePlayer opens an output on a null sink, and checks that it is on it
// before anything can play.
func livePlayer(t testing.TB, d *Driver, cfg device.Config) device.Stream {
	t.Helper()
	s, err := d.OpenOutput(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if on := s.(*stream).device; on != cfg.Device {
		s.Close()
		t.Fatalf("the server put the stream on %q, not on %q", on, cfg.Device)
	}
	return s
}

func liveDefaults(t testing.TB, d *Driver) (ids [2]string) {
	list, err := d.Devices()
	if err != nil {
		t.Fatal(err)
	}
	for _, i := range list {
		if i.Default && i.Input {
			ids[1] = i.ID
		} else if i.Default {
			ids[0] = i.ID
		}
	}
	return ids
}

func waitFor(t testing.TB, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); !ok(); time.Sleep(2 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("waited 5 s for %s", what)
		}
	}
}

// counter plays the number of each frame, which float32 holds exactly to
// 2^24, scaled to below full scale: what a monitor gives back tells which
// frames were heard.
type counter struct {
	mu    sync.Mutex
	next  int64
	calls int
	late  time.Duration // sleep in Process
}

const counterScale = 1 << 24

func (c *counter) process(b []float32) {
	c.mu.Lock()
	late := c.late
	for i := 0; i < len(b); i += 2 {
		c.next++
		v := float32(c.next) / counterScale
		b[i], b[i+1] = v, -v
	}
	c.calls++
	c.mu.Unlock()
	time.Sleep(late)
}

// recorder keeps what an input gives.
type recorder struct {
	mu sync.Mutex
	b  []float32
}

func (r *recorder) process(b []float32) {
	r.mu.Lock()
	r.b = append(r.b, b...)
	r.mu.Unlock()
}

// heard returns the numbers of the frames recorded, without the silence
// before and after them; gaps is how many times a frame was not the one after
// the frame before it, silence included.
func (r *recorder) heard(t testing.TB) (first, last int64, gaps int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for i := 0; i+1 < len(r.b); i += 2 {
		n := int64(math.Round(float64(r.b[i]) * counterScale))
		if r.b[i+1] != -r.b[i] {
			t.Fatalf("frame %d has %v and %v", i/2, r.b[i], r.b[i+1])
		}
		if n == 0 {
			continue
		}
		if first == 0 {
			first = n
		} else if n != last+1 {
			gaps++
		}
		last = n
	}
	return first, last, gaps
}

func TestLivePlay(t *testing.T) {
	d, sink := liveSink(t)
	checkPlay(t, d, sink, 50*time.Millisecond)
}

// checkPlay plays on a null sink and records its monitor: the samples heard,
// the position, pauses and flushes.
func checkPlay(t *testing.T, d *Driver, sink string, latency time.Duration) {
	lag := latency + 100*time.Millisecond // of the sound, at most
	var rec recorder
	in, err := d.OpenInput(device.Config{Device: sink + ".monitor", Format: liveStereo, Latency: 20 * time.Millisecond, Name: "monitor", Process: rec.process})
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	if err := in.Start(); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the monitor", func() bool { rec.mu.Lock(); defer rec.mu.Unlock(); return len(rec.b) > 0 })

	var src counter
	out := livePlayer(t, d, device.Config{Device: sink, Latency: latency, Name: "counter", Process: src.process})
	defer out.Close()
	if out.Format() != liveStereo {
		t.Fatalf("the format is %v", out.Format())
	}
	if _, _, ok := out.Position(); ok {
		t.Error("a stream that never ran has a position")
	}
	if err := out.Start(); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	last := int64(0)
	type moment struct{ in, out int64 }
	var moments []moment
	for time.Since(start) < 2*time.Second {
		p, at, ok := out.Position()
		if ok && p < last {
			t.Fatalf("the position went back from %d to %d", last, p)
		}
		last = p
		// Both at the same time: the machine may stop between them.
		if q, then, ok := in.Position(); ok && then.Sub(at) < time.Millisecond && time.Since(start) > 500*time.Millisecond {
			moments = append(moments, moment{q, p})
		}
		time.Sleep(time.Millisecond)
	}
	elapsed := liveStereo.Frames(time.Since(start))
	// A null sink tells of no delay, and it has the cycle it plays: the
	// position is ahead by that.
	const cycle = 25 * time.Millisecond
	if last < elapsed-liveStereo.Frames(lag) || last > elapsed+liveStereo.Frames(cycle) {
		t.Errorf("after %d frames of time the position is %d", elapsed, last)
	}

	// What the monitor captured at the time of a position is the frame of that
	// number, give or take that cycle: most of the time, since a machine that
	// stops between the server's clock and its answer puts a report off.
	var off []time.Duration
	rec.mu.Lock()
	for _, m := range moments {
		if i := int(m.in) * 2; i < len(rec.b) && rec.b[i] > 0 {
			off = append(off, liveStereo.Duration(m.out+48000-int64(rec.b[i]*counterScale))-time.Second)
		}
	}
	rec.mu.Unlock()
	if len(off) == 0 {
		t.Fatal("no position to compare with what is heard")
	}
	slices.Sort(off)
	median := off[len(off)/2]
	t.Logf("the position is %v off what is heard, from %v to %v", median, off[0], off[len(off)-1])
	if median < -cycle || median > cycle {
		t.Error("the position is not what is heard")
	}

	// Stopped, it holds; what was buffered comes first after Start.
	if err := out.Stop(); err != nil {
		t.Fatal(err)
	}
	src.mu.Lock()
	calls := src.calls
	src.mu.Unlock()
	p0, _, _ := out.Position()
	time.Sleep(200 * time.Millisecond)
	if p, _, _ := out.Position(); p != p0 {
		t.Errorf("stopped at %d, the position is %d", p0, p)
	}
	src.mu.Lock()
	if src.calls != calls {
		t.Error("Process ran while the stream was stopped")
	}
	src.mu.Unlock()
	if err := out.Start(); err != nil {
		t.Fatal(err)
	}
	time.Sleep(500 * time.Millisecond)
	if s := out.Stats(); s.Underruns != 0 || s.Moves != 0 {
		t.Errorf("stats %+v", s)
	}
	out.Stop()
	time.Sleep(100 * time.Millisecond)
	first, end, gaps := rec.heard(t)
	// The pause cuts the monitor's samples, not their order.
	if first != 1 || gaps != 0 || end < liveStereo.Frames(2450*time.Millisecond-lag) {
		t.Errorf("heard from %d to %d with %d gaps", first, end, gaps)
	}
	t.Logf("heard frames %d to %d, latency %v", first, end, out.Latency())

	// A flush drops what waited: the next frame heard is the next given.
	if err := out.Flush(); err != nil {
		t.Fatal(err)
	}
	src.mu.Lock()
	want := src.next + 1
	src.mu.Unlock()
	rec.mu.Lock()
	rec.b = rec.b[:0]
	rec.mu.Unlock()
	out.Start()
	time.Sleep(300 * time.Millisecond)
	first, _, gaps = rec.heard(t)
	// The device may still have a cycle of the old samples.
	if gaps > 1 || gaps == 0 && first != want {
		t.Errorf("after the flush heard from %d with %d gaps, want %d", first, gaps, want)
	}
	if p, _, _ := out.Position(); p < want {
		t.Errorf("after the flush the position is %d, want %d or more", p, want)
	}
	if s := in.Stats(); s.Underruns != 0 {
		t.Errorf("the input lost samples: %+v", s)
	}
}

// TestLiveLatency tells what the server gives for each latency asked for, and
// checks that the lowest one goes up when the app cannot keep up with it.
func TestLiveLatency(t *testing.T) {
	d, sink := liveSink(t)
	checkLatency(t, d, sink)
}

func checkLatency(t *testing.T, d *Driver, sink string) {
	for _, ask := range []time.Duration{0, 5, 10, 20, 50, 100, 200} {
		ask *= time.Millisecond
		var src counter
		s := livePlayer(t, d, device.Config{Device: sink, Latency: ask, Process: src.process})
		s.Start()
		// PulseAudio's null sink, with nothing playing, has 2 s of silence
		// ahead that the stream waits for (or 50 ms, without rewinds).
		waitFor(t, "the sound", func() bool { p, _, _ := s.Position(); return p > 0 })
		time.Sleep(300 * time.Millisecond)
		l, n := s.Latency(), s.Stats().Underruns
		t.Logf("asked for %v: got %v, %d underruns", ask, l, n)
		st := s.(*stream)
		st.mu.Lock()
		asks := st.ask // more than the lowest, if the machine was late
		st.mu.Unlock()
		if l <= 0 || l > asks+50*time.Millisecond {
			t.Errorf("asked for %v, the stream for %v, got %v", ask, asks, l)
		}
		if ask == 0 {
			src.mu.Lock()
			src.late = 60 * time.Millisecond
			src.mu.Unlock()
			waitFor(t, "an underrun and a higher latency", func() bool { return s.Stats().Underruns > n && s.Latency() > l })
			t.Logf("late by 60 ms: got %v, %d underruns", s.Latency(), s.Stats().Underruns)
		}
		s.Close()
	}
}

func TestLiveWatch(t *testing.T) {
	d, _ := liveSink(t)
	calls := make(chan struct{}, 10)
	stop, err := d.Watch(func() { calls <- struct{}{} })
	if err != nil {
		t.Fatal(err)
	}
	loadSink(t, d)
	select {
	case <-calls:
	case <-time.After(5 * time.Second):
		t.Error("no call for a new device")
	}
	stop()
	list, _ := d.Devices()
	for _, i := range list {
		t.Logf("%+v", i)
	}
}

func TestLiveCycle(t *testing.T) {
	d, sink := liveSink(t)
	checkCycle(t, d, sink)
}

// checkCycle opens and closes many streams, and lets go of them all.
func checkCycle(t *testing.T, d *Driver, sink string) {
	files := func() int { list, _ := os.ReadDir("/proc/self/fd"); return len(list) }
	once := func(i int) {
		var src counter
		s := livePlayer(t, d, device.Config{Device: sink, Format: liveStereo, Cuts: i%2 == 0, Process: src.process})
		if i%3 > 0 {
			s.Start()
		}
		if i%50 == 0 {
			time.Sleep(20 * time.Millisecond)
		}
		if i%5 == 0 {
			s.Stop()
			s.Flush()
		}
		s.Close()
	}
	once(0)
	goroutines, open := runtime.NumGoroutine(), files()
	start := time.Now()
	for i := range 1000 {
		once(i)
	}
	t.Logf("%v a stream", time.Since(start)/1000)
	waitFor(t, "the end of the goroutines", func() bool { return runtime.NumGoroutine() <= goroutines })
	if n := files(); n > open {
		t.Errorf("%d files are open, after %d", n, open)
	}
	// The server has none of them.
	c, err := d.connect()
	if err != nil {
		t.Fatal(err)
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(d.streams) != 0 {
		t.Errorf("%d streams are left", len(d.streams))
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.outputs)+len(c.pending) != 0 {
		t.Errorf("%d streams and %d requests are left", len(c.outputs), len(c.pending))
	}
}
