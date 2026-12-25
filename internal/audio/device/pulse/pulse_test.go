//go:build linux

package pulse

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/audio/device"
	"github.com/kuronosu/tela/internal/audio/pcm"
)

var mono = pcm.Format{Rate: 48000, Channels: 1}

func openTest(t *testing.T) *Driver {
	t.Helper()
	d, err := Open("App", "org.example.App")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	return d
}

// ones gives frames numbered from 1.
type ones struct{ n atomic.Int64 }

func (o *ones) process(b []float32) {
	for i := range b {
		b[i] = float32(o.n.Add(1))
	}
}

// ordered tells how many samples came, and fails unless they are the numbers
// from first on.
func ordered(t *testing.T, samples []float32, first int) int {
	t.Helper()
	for i, v := range samples {
		if v != float32(first+i) {
			t.Fatalf("sample %d is %v, want %d", i, v, first+i)
		}
	}
	return len(samples)
}

func TestHello(t *testing.T) {
	v := newTestServer(t)
	file := filepath.Join(t.TempDir(), "cookie")
	cookie := bytes.Repeat([]byte{3}, cookieSize)
	if err := os.WriteFile(file, cookie, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PULSE_COOKIE", file)
	d := openTest(t)
	if d.Name() != "pulse" {
		t.Errorf("name %q", d.Name())
	}
	v.with(func() {
		if !bytes.Equal(v.cookie, cookie) {
			t.Error("the cookie is not that of the file")
		}
		for k, want := range map[string]string{
			"application.name": "App", "application.id": "org.example.App", "application.icon_name": "org.example.App",
		} {
			if v.client[k] != want {
				t.Errorf("%s is %q, want %q", k, v.client[k], want)
			}
		}
	})
	var o ones
	s, err := d.OpenOutput(device.Config{Name: "Song", App: "Other", Process: o.process})
	if err != nil {
		t.Fatal(err)
	}
	ts := v.stream()
	v.with(func() {
		if ts.props["media.name"] != "Song" || ts.props["application.name"] != "Other" {
			t.Errorf("the stream's properties are %v", ts.props)
		}
	})
	if want := (pcm.Format{Rate: 48000, Channels: 2}); s.Format() != want {
		t.Errorf("format %v, want the device's, %v", s.Format(), want)
	}
}

func TestNoServer(t *testing.T) {
	check := func(what, text string) {
		t.Helper()
		_, err := Open("", "")
		if !errors.Is(err, device.ErrNoDevice) || !strings.Contains(err.Error(), text) {
			t.Errorf("%s: the error is %v", what, err)
		}
	}
	t.Setenv("PULSE_SERVER", filepath.Join(t.TempDir(), "none"))
	check("no server", "pipewire-pulse")
	v := newTestServer(t)
	v.with(func() { v.refuse[cmdAuth] = uint32(errAccess) })
	check("the server refuses the app", "cookie")
	v.with(func() { v.refuse[cmdAuth] = 0; v.version = 12 })
	check("an old server", "version 12")
}

func TestOutput(t *testing.T) {
	v := newTestServer(t)
	d := openTest(t)
	idle := runtime.NumGoroutine()
	var o ones
	s, err := d.OpenOutput(device.Config{Format: mono, Latency: 100 * time.Millisecond, Process: o.process})
	if err != nil {
		t.Fatal(err)
	}
	ts := v.stream()
	const target = 4800 * 4
	v.with(func() {
		if !ts.corked || ts.target != target {
			t.Errorf("opened corked %v with a target of %d bytes, want %d", ts.corked, ts.target, target)
		}
	})
	if got := s.Latency(); got != 110*time.Millisecond {
		t.Errorf("latency %v before it runs", got)
	}
	v.with(func() { ts.latency = 2 * time.Second })
	if _, _, ok := s.Position(); ok || o.n.Load() != 0 {
		t.Error("a stream that did not start has a position or asked for samples")
	}
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	v.wait("a full buffer", func() bool { return !ts.corked && len(ts.samples) == 4800 && ts.timings > 0 })
	// The device had 2 s of silence ahead of it, which is no latency.
	if got := s.Latency(); got != 110*time.Millisecond {
		t.Errorf("latency %v before it plays", got)
	}
	v.with(func() { ts.latency = 10 * time.Millisecond })
	v.play(ts, 1000*4)
	v.wait("what was asked", func() bool { return len(ts.samples) == 5800 })
	if err := s.Stop(); err != nil {
		t.Fatal(err)
	}
	v.wait("the cork", func() bool { return ts.corked })
	// Stop does not wait for its goroutine to be gone.
	waitFor(t, "as few goroutines as before the stream", func() bool { return runtime.NumGoroutine() <= idle })
	v.event(cmdRequest, ts, func(p *packet) { p.u32(400) }) // late
	time.Sleep(20 * time.Millisecond)
	if n := o.n.Load(); n != 5800 {
		t.Errorf("a stopped stream gave %d frames", n-5800)
	}
	s.Start()
	v.wait("the late request", func() bool { return len(ts.samples) == 5900 })
	v.with(func() { ordered(t, ts.samples, 1) })
	s.Close()
	v.wait("the end of the stream", func() bool { return ts.deleted })
	if err := s.Start(); !errors.Is(err, device.ErrClosed) {
		t.Errorf("Start of a closed stream: %v", err)
	}
	d.Close()
	if _, err := d.OpenOutput(device.Config{Process: o.process}); !errors.Is(err, device.ErrClosed) {
		t.Errorf("OpenOutput of a closed driver: %v", err)
	}
}

func TestOpenErrors(t *testing.T) {
	v := newTestServer(t)
	d := openTest(t)
	p := func([]float32) {}
	if _, err := d.OpenOutput(device.Config{}); err == nil {
		t.Error("no error without a Process")
	}
	if _, err := d.OpenOutput(device.Config{Process: p, Format: pcm.Format{Channels: 9}}); !errors.Is(err, pcm.ErrUnsupported) {
		t.Errorf("nine channels: %v", err)
	}
	if _, err := d.OpenOutput(device.Config{Process: p, Device: "gone"}); !errors.Is(err, device.ErrNoDevice) || !strings.Contains(err.Error(), "gone") {
		t.Errorf("a device that is not there: %v", err)
	}
	v.with(func() { v.refuse[cmdCreateRecord] = uint32(errAccess) })
	if _, err := d.OpenInput(device.Config{Process: p}); !errors.Is(err, device.ErrPermission) {
		t.Errorf("a sandbox: %v", err)
	}
	v.with(func() { v.defSrc = "speakers.monitor" })
	if _, err := d.OpenInput(device.Config{Process: p}); !errors.Is(err, device.ErrNoDevice) {
		t.Errorf("no microphone: %v", err)
	}
	v.with(func() { v.defSink = "" })
	if _, err := d.OpenOutput(device.Config{Process: p}); !errors.Is(err, device.ErrNoDevice) {
		t.Errorf("no speakers: %v", err)
	}
}

func TestPositionAndFlush(t *testing.T) {
	v := newTestServer(t)
	d := openTest(t)
	var o ones
	hold := make(chan struct{})
	var block atomic.Bool
	entered := make(chan struct{})
	s, err := d.OpenOutput(device.Config{Format: mono, Latency: 100 * time.Millisecond, Process: func(b []float32) {
		if block.Load() {
			entered <- struct{}{}
			<-hold
		}
		o.process(b)
	}})
	if err != nil {
		t.Fatal(err)
	}
	ts := v.stream()
	v.with(func() { ts.latency = 10 * time.Millisecond })
	s.Start()
	v.wait("a full buffer", func() bool { return len(ts.samples) == 4800 })
	v.play(ts, 2400*4)
	// 2400 frames left the buffer, the last 480 of them in the device.
	start := time.Now()
	waitFor(t, "the position", func() bool { p, _, _ := s.Position(); return p >= 1920 })
	if p, at, _ := s.Position(); p > 1920+mono.Frames(time.Since(start))+480 || at.Before(start) {
		t.Errorf("position %d at %v, want about 1920", p, at)
	}
	if l := s.Latency(); l != 110*time.Millisecond {
		t.Errorf("latency %v, want the 100 ms of the buffer and the 10 of the device", l)
	}
	// It never passes what was given.
	time.Sleep(150 * time.Millisecond)
	if p, _, _ := s.Position(); p != 7200 {
		t.Errorf("position %d, want to stay at 7200", p)
	}

	// Flush while Process runs: its block is dropped too.
	block.Store(true)
	v.play(ts, 480*4)
	<-entered
	block.Store(false)
	if err := s.Flush(); err != nil {
		t.Fatal(err)
	}
	close(hold)
	v.wait("the flush", func() bool { return ts.flushes == 1 })
	v.wait("a full buffer again", func() bool { return ts.written-ts.read == 4800*4 })
	v.with(func() {
		ordered(t, ts.samples[:7200], 1)
		ordered(t, ts.samples[7200:], 7200+480+1)
		ts.latency = 0
	})
	v.play(ts, 100*4)
	waitFor(t, "the position after the flush", func() bool { p, _, _ := s.Position(); return p >= 7680 })
	if st := s.Stats(); st != (device.Stats{}) {
		t.Errorf("stats %+v", st)
	}
}

// TestCut replaces what the server has and its device is not about to take,
// without stopping.
func TestCut(t *testing.T) {
	v := newTestServer(t)
	d := openTest(t)
	var o ones
	s, err := d.OpenOutput(device.Config{Format: mono, Latency: 200 * time.Millisecond, Process: o.process})
	if err != nil {
		t.Fatal(err)
	}
	ts := v.stream()
	cut := func() int64 {
		t.Helper()
		at := make(chan int64, 1)
		s.(device.Cutter).Cut(func(frame int64) { at <- frame })
		select {
		case f := <-at:
			return f
		case <-time.After(5 * time.Second):
			t.Fatal("the cut was not done")
			return 0
		}
	}
	s.(device.Cutter).Cut(func(int64) { t.Error("a stopped stream was cut") })
	s.Start()
	v.wait("a full buffer", func() bool { return len(ts.samples) == 9600 })
	v.play(ts, 480*4) // 10 ms
	waitFor(t, "the position", func() bool { p, _, _ := s.Position(); return p >= 480 })

	// A quarter of the buffer, 50 ms, and 5 more are left to the device, and
	// what passed since the server told its place.
	asked := time.Now()
	from := cut()
	if least := int64(480 + 55*48); from < least || from > least+mono.Frames(time.Since(asked)+150*time.Millisecond) {
		t.Errorf("cut at %d, want %d and a little more", from, least)
	}
	v.wait("the samples instead", func() bool { return len(ts.samples) == 480+9600 && ts.samples[10079] == float32(20160-from) })
	v.with(func() {
		ordered(t, ts.samples[:from], 1)
		ordered(t, ts.samples[from:], 10080+1)
		if ts.corks > 1 || ts.flushes != 0 {
			t.Errorf("%d corks and %d flushes", ts.corks, ts.flushes)
		}
	})
	given := 10080 + (10080 - from)
	// Again at once: the server has not told its place, or it is before the
	// last cut, and nothing of it is taken back.
	if again := cut(); again < 10080 || again > given {
		t.Errorf("cut again at %d, want 10080 to %d", again, given)
	}
	if st := s.Stats(); st != (device.Stats{}) {
		t.Errorf("stats %+v", st)
	}
}

func TestUnderruns(t *testing.T) {
	v := newTestServer(t)
	d := openTest(t)
	var o ones
	s, err := d.OpenOutput(device.Config{Format: mono, Process: o.process})
	if err != nil {
		t.Fatal(err)
	}
	ts := v.stream()
	s.Start()
	want := uint32(mono.Frames(lowLatency)) * 4
	v.wait("a full buffer", func() bool { return len(ts.samples)*4 == int(want) })
	v.event(cmdUnderflow, ts, func(p *packet) { p.s64(0) })
	v.play(ts, 400)
	waitFor(t, "the start", func() bool { _, _, ok := s.Position(); return ok })
	if n := s.Stats().Underruns; n != 0 {
		t.Errorf("%d underruns before anything played", n)
	}
	// Asked for the lowest latency, it goes up.
	v.event(cmdUnderflow, ts, func(p *packet) { p.s64(0) })
	v.wait("a larger buffer", func() bool { return ts.target == want*3/2 && len(ts.samples) == int(want)/4+100+int(want)/8 })
	if n := s.Stats().Underruns; n != 1 {
		t.Errorf("%d underruns, want 1", n)
	}
}

func TestMoved(t *testing.T) {
	v := newTestServer(t)
	d := openTest(t)
	var o ones
	s, err := d.OpenOutput(device.Config{Format: mono, Latency: 100 * time.Millisecond, Process: o.process})
	if err != nil {
		t.Fatal(err)
	}
	ts := v.stream()
	s.Start()
	// The user makes another one the default: the server moves the stream.
	v.event(cmdPlaybackMoved, ts, func(p *packet) {
		p.u32(6)
		p.string("hdmi")
		p.bool(false)
		p.u32(1 << 22)
		p.u32(9600 * 4)
		p.u32(9600 * 4)
		p.u32(100)
		p.usec(30 * time.Millisecond)
	})
	waitFor(t, "the move", func() bool { return s.Stats().Moves == 1 })
	// Its device goes away with nothing to move it to: the server ends it.
	v.wait("samples to play", func() bool { return len(ts.samples) >= 100 })
	v.play(ts, 400)
	v.with(func() { v.defSink = "hdmi" })
	v.event(cmdPlaybackKilled, ts, nil)
	v.with(func() { ts.deleted = true })
	ns := v.stream()
	v.wait("the sound on the other device", func() bool { return ns.device == "hdmi" && !ns.corked && len(ns.samples) > 0 })
	failed := make(chan error, 1)
	var rec recorder
	in, err := d.OpenInput(device.Config{Process: rec.process, Failed: func(err error) { failed <- err }})
	if err != nil {
		t.Fatal(err)
	}
	is := v.stream()
	v.event(cmdRecordMoved, is, func(p *packet) {
		p.u32(6)
		p.string("speakers.monitor")
		p.bool(false)
		p.u32(1 << 22)
		p.u32(400)
		p.usec(0)
	})
	if err := <-failed; !errors.Is(err, device.ErrNoDevice) {
		t.Errorf("the last microphone went away: %v", err)
	}
	if err := in.Start(); !errors.Is(err, device.ErrNoDevice) {
		t.Errorf("Start after it: %v", err)
	}
}

func TestServerRestarts(t *testing.T) {
	v := newTestServer(t)
	d := openTest(t)
	d.patience = 600 * time.Millisecond
	changed := make(chan struct{}, 10)
	if _, err := d.Watch(func() { changed <- struct{}{} }); err != nil {
		t.Fatal(err)
	}
	var o ones
	var fails atomic.Int32
	failed := make(chan error, 10)
	cfg := device.Config{Device: "hdmi", Format: mono, Latency: 100 * time.Millisecond, Process: o.process,
		Failed: func(err error) { fails.Add(1); failed <- err }}
	s, err := d.OpenOutput(cfg)
	if err != nil {
		t.Fatal(err)
	}
	ts := v.stream()
	s.Start()
	v.wait("a full buffer", func() bool { return len(ts.samples) == 4800 })
	v.play(ts, 2400*4)
	waitFor(t, "a position", func() bool { p, _, _ := s.Position(); return p > 2400 })
	v.wait("what was asked", func() bool { return len(ts.samples) == 7200 })

	v.die()
	before, _, _ := s.Position()
	time.Sleep(50 * time.Millisecond)
	if err := s.Stop(); err != nil { // the app goes on as if nothing happened
		t.Error(err)
	}
	if err := s.Start(); err != nil {
		t.Error(err)
	}
	v.with(func() { v.sinks = v.sinks[:1]; v.defSink = "hdmi" })
	v.listen()
	ts = v.stream()
	v.wait("the stream on the new server", func() bool { return !ts.corked && len(ts.samples) == 4800 && ts.device == "hdmi" })
	v.with(func() { ordered(t, ts.samples, 7201) })
	if p, _, ok := s.Position(); !ok || p < before {
		t.Errorf("the position went from %d to %d", before, p)
	}
	v.play(ts, 1000*4)
	waitFor(t, "the position on the new server", func() bool { p, _, _ := s.Position(); return p >= 8200 })
	<-changed
	if m := s.Stats().Moves; m != 0 {
		t.Errorf("%d moves", m)
	}

	// It does not come back.
	v.die()
	err = <-failed
	if !errors.Is(err, device.ErrNoDevice) || !strings.Contains(err.Error(), "pipewire-pulse") {
		t.Errorf("failed with %v", err)
	}
	if err := s.Stop(); !errors.Is(err, device.ErrNoDevice) {
		t.Errorf("Stop after it: %v", err)
	}
	waitFor(t, "the end of the search", func() bool { d.mu.Lock(); defer d.mu.Unlock(); return !d.recovering })
	if n := fails.Load(); n != 1 {
		t.Errorf("Failed was called %d times", n)
	}
	// Later on, the driver connects when it is used.
	v.listen()
	if _, err := d.OpenOutput(cfg); err != nil {
		t.Error(err)
	}
	v.wait("the watch", func() bool { return v.subscribed != 0 })
}

func TestInput(t *testing.T) {
	v := newTestServer(t)
	d := openTest(t)
	var rec recorder
	var late atomic.Bool
	hold := make(chan struct{})
	s, err := d.OpenInput(device.Config{Latency: 10 * time.Millisecond, Process: func(b []float32) {
		if late.Load() {
			<-hold
		}
		rec.process(b)
	}})
	if err != nil {
		t.Fatal(err)
	}
	if s.Format() != mono {
		t.Errorf("format %v", s.Format())
	}
	ts := v.stream()
	v.with(func() {
		if !ts.corked || ts.target != 480*4 || ts.device != "mic" {
			t.Errorf("opened %+v", ts)
		}
		ts.playing = true
		ts.latency = 5 * time.Millisecond
	})
	s.Start()
	v.wait("the start", func() bool { return !ts.corked })
	var o ones
	got := func() int { rec.mu.Lock(); defer rec.mu.Unlock(); return len(rec.b) }
	block := make([]float32, 480)
	for range 5 {
		o.process(block)
		v.capture(ts, block)
		time.Sleep(time.Millisecond)
	}
	waitFor(t, "the samples", func() bool { return got() == 2400 })
	ordered(t, rec.b, 1)
	v.with(func() { ts.latency = 5 * time.Millisecond })
	waitFor(t, "the position", func() bool {
		v.capture(ts, nil)
		p, _, ok := s.Position()
		return ok && p >= 240
	})

	// A monitor gives the samples before they are heard.
	ahead := newStream(d, device.Config{}, false, mono)
	ahead.running, ahead.given = true, 4800
	var p packet
	p.usec(50 * time.Millisecond)
	p.usec(10 * time.Millisecond)
	p.bool(false)
	p.time(time.Now())
	p.time(time.Now())
	p.s64(0)
	p.s64(0)
	ahead.onTiming(&message{b: p.b}, nil)
	if n, _, _ := ahead.Position(); n != 4800+480-2400 {
		t.Errorf("a monitor is at %d, want %d", n, 4800+480-2400)
	}

	// More than the stream keeps, while Process is late, is lost.
	late.Store(true)
	for range 100 {
		v.capture(ts, block)
	}
	waitFor(t, "the loss", func() bool { return s.Stats().Underruns > 0 })
	late.Store(false)
	close(hold)
	s.Stop()
	s.Flush()
	v.wait("the flush", func() bool { return ts.flushes == 1 && ts.corked })
	n := got()
	s.Start()
	v.capture(ts, []float32{7})
	waitFor(t, "the samples after the flush", func() bool { return got() > n })
	if rec.mu.Lock(); rec.b[n] != 7 {
		t.Errorf("after the flush came %v", rec.b[n])
	}
	rec.mu.Unlock()
}

func TestDevices(t *testing.T) {
	v := newTestServer(t)
	d := openTest(t)
	list, err := d.Devices()
	if err != nil {
		t.Fatal(err)
	}
	want := []device.Info{
		{ID: "speakers", Name: "Speakers", Default: true, Format: pcm.Format{Rate: 48000, Channels: 2}},
		{ID: "mic", Name: "Microphone", Input: true, Default: true, Format: mono},
		{ID: "hdmi", Name: "Television", Format: pcm.Format{Rate: 48000, Channels: 8}},
	}
	if !slices.Equal(list, want) {
		t.Errorf("got %+v\nwant %+v", list, want)
	}
	var calls atomic.Int32
	v.with(func() {
		if v.subscribed != 0 {
			t.Error("subscribed without a watch")
		}
	})
	stop, err := d.Watch(func() { calls.Add(1) })
	if err != nil {
		t.Fatal(err)
	}
	tell := func() {
		v.with(func() {
			for range 3 {
				v.send(cmdSubscribeEvent, undefined, func(p *packet) { p.u32(0x10); p.u32(1) })
			}
		})
	}
	tell() // a volume
	time.Sleep(3 * settle)
	if n := calls.Load(); n != 0 {
		t.Errorf("%d calls with the same devices", n)
	}
	v.with(func() { v.defSink = "hdmi" })
	tell()
	waitFor(t, "the change", func() bool { return calls.Load() > 0 })
	time.Sleep(2 * settle)
	if n := calls.Load(); n != 1 {
		t.Errorf("%d calls for a change", n)
	}
	stop()
	v.wait("the end of the watch", func() bool { return v.subscribed == 0 })
	v.with(func() { v.defSink = "speakers" })
	tell()
	time.Sleep(2 * settle)
	if n := calls.Load(); n != 1 {
		t.Error("called after stop")
	}
}

// TestAwait waits for a server whose folder does not exist yet either.
func TestAwait(t *testing.T) {
	run := t.TempDir()
	t.Setenv("PULSE_SERVER", "")
	t.Setenv("PULSE_RUNTIME_PATH", filepath.Join(run, "a", "pulse"))
	t.Setenv("XDG_RUNTIME_DIR", run)
	t.Setenv("PULSE_COOKIE", filepath.Join(run, "none"))
	calls := make(chan struct{}, 100)
	stop := Await(func() { calls <- struct{}{} })
	defer stop()
	v := newScript(t)
	v.path = filepath.Join(run, "a", "pulse", "native")
	for round := range 2 {
		if err := os.WriteFile(filepath.Join(run, "other"), []byte{byte(round)}, 0o600); err != nil {
			t.Fatal(err)
		}
		select {
		case <-calls:
			t.Fatal("called without a server")
		case <-time.After(200 * time.Millisecond):
		}
		if err := os.MkdirAll(filepath.Dir(v.path), 0o700); err != nil {
			t.Fatal(err)
		}
		v.listen()
		select {
		case <-calls:
		case <-time.After(10 * time.Second):
			t.Fatal("the server was not seen")
		}
		openTest(t).Close()
		// The folder goes away, and comes back.
		v.die()
		if err := os.RemoveAll(filepath.Join(run, "a")); err != nil {
			t.Fatal(err)
		}
		time.Sleep(200 * time.Millisecond)
		for len(calls) > 0 {
			<-calls
		}
	}
	t.Setenv("PULSE_SERVER", "tcp:example.org")
	Await(func() { t.Error("called for a server elsewhere") })()
}

// TestWatchAfterLongLoss goes on watching the devices with a server that starts
// after the time in which streams look for one.
func TestWatchAfterLongLoss(t *testing.T) {
	v := newTestServer(t)
	d := openTest(t)
	d.patience = 50 * time.Millisecond
	changed := make(chan struct{}, 10)
	stop, err := d.Watch(func() { changed <- struct{}{} })
	if err != nil {
		t.Fatal(err)
	}
	v.die()
	waitFor(t, "the end of the search", func() bool {
		d.mu.Lock()
		defer d.mu.Unlock()
		return !d.recovering && d.await != nil
	})
	time.Sleep(200 * time.Millisecond)
	v.with(func() { v.defSink = "hdmi" })
	v.listen()
	select {
	case <-changed:
	case <-time.After(10 * time.Second):
		t.Fatal("the devices of the new server were not told")
	}
	d.mu.Lock()
	if d.await != nil {
		t.Error("it still waits for a server")
	}
	d.mu.Unlock()
	v.die()
	waitFor(t, "another wait", func() bool { d.mu.Lock(); defer d.mu.Unlock(); return d.await != nil })
	stop()
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.await != nil {
		t.Error("it waits for a server without a watch")
	}
}

func TestSilentServer(t *testing.T) {
	v := newTestServer(t)
	d := openTest(t)
	v.with(func() { v.silent[cmdCreatePlayback] = true })
	s := newStream(d, device.Config{Process: func([]float32) {}}, true, mono)
	c, _ := d.connect()
	if err := s.open(c, "", 20*time.Millisecond); !errors.Is(err, errTimeout) {
		t.Errorf("no answer gives %v", err)
	}
}

// TestCloseWaits checks that Process does not run once Close returned.
func TestCloseWaits(t *testing.T) {
	newTestServer(t)
	d := openTest(t)
	var wg sync.WaitGroup
	for range 20 {
		var closed atomic.Bool
		s, err := d.OpenOutput(device.Config{Format: mono, Process: func([]float32) {
			time.Sleep(100 * time.Microsecond)
			if closed.Load() {
				t.Error("Process runs after Close")
			}
		}})
		if err != nil {
			t.Fatal(err)
		}
		s.Start()
		for _, f := range []func(){
			func() { s.Flush() }, func() { s.Stop(); s.Start() }, func() { s.Position(); s.Latency(); s.Stats() },
			func() { time.Sleep(300 * time.Microsecond); s.Close(); closed.Store(true) },
		} {
			wg.Add(1)
			go func() { defer wg.Done(); f() }()
		}
		wg.Wait()
	}
}

// TestSteadyState checks that a running stream does not allocate. The peer
// asks for each block again as it comes.
func TestSteadyState(t *testing.T) {
	ln, err := net.Listen("unix", filepath.Join(t.TempDir(), "s"))
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	a, err := net.Dial("unix", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	b, err := ln.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	const block = 256 * 4
	go func() {
		buf := make([]byte, 64<<10)
		var ask, timing packet
		ask.reset()
		ask.u32(cmdRequest)
		ask.u32(undefined)
		ask.u32(0)
		ask.u32(block)
		ask.finish(controlChannel)
		r := bufio.NewReaderSize(b, 64<<10)
		for {
			// One message at a time: two may come together.
			if _, err := io.ReadFull(r, buf[:headerSize]); err != nil {
				return
			}
			if _, err := io.ReadFull(r, buf[headerSize:headerSize+binary.BigEndian.Uint32(buf)]); err != nil {
				return
			}
			if buf[4] == 0xFF { // a request for the position
				timing.reset()
				timing.u32(cmdReply)
				timing.b = append(timing.b, buf[headerSize+5:headerSize+10]...) // its tag
				timing.usec(0)
				timing.usec(0)
				timing.bool(true)
				timing.time(time.Now())
				timing.time(time.Now())
				timing.s64(0)
				timing.s64(0)
				timing.finish(controlChannel)
				b.Write(timing.b)
				continue
			}
			b.Write(ask.b)
		}
	}()
	c := newConn(a)
	defer c.close(errLost)
	var calls atomic.Int64
	s := newStream(&Driver{}, device.Config{Latency: 10 * time.Millisecond, Process: func([]float32) { calls.Add(1) }}, true, mono)
	s.mu.Lock()
	s.conn, s.wants, s.running = c, block, true
	s.mu.Unlock()
	c.attach(s, 0)
	stop, ended := make(chan struct{}), make(chan struct{})
	go s.work(stop, ended)
	waitFor(t, "the stream to settle", func() bool { return calls.Load() > 100 })
	var m0, m1 runtime.MemStats
	runtime.ReadMemStats(&m0)
	from := calls.Load()
	time.Sleep(500 * time.Millisecond)
	blocks := calls.Load() - from
	runtime.ReadMemStats(&m1)
	if n := m1.Mallocs - m0.Mallocs; n > 50 || blocks < 100 {
		t.Errorf("%d allocations in %d blocks", n, blocks)
	}
	close(stop)
	<-ended
}

// TestRestartOnMonitor restarts the server with no microphone: its default
// source is then what the speakers play, which no follower asked for.
func TestRestartOnMonitor(t *testing.T) {
	v := newTestServer(t)
	d := openTest(t)
	d.patience = 600 * time.Millisecond
	var rec recorder
	failed := make(chan error, 2)
	in, err := d.OpenInput(device.Config{Process: rec.process, Failed: func(err error) { failed <- err }})
	if err != nil {
		t.Fatal(err)
	}
	in.Start()
	v.stream()
	v.die()
	mics := v.sources
	v.with(func() { v.sources, v.defSrc = mics[:1], "speakers.monitor" })
	v.listen()
	v.wait("a stream", func() bool { return len(v.streams) > 0 })
	v.wait("the end of those streams", func() bool {
		for _, s := range v.streams {
			if !s.corked {
				t.Fatalf("it records %s", s.device)
			}
			if !s.deleted {
				return false
			}
		}
		return true
	})
	// The microphone is there a moment later.
	v.with(func() { v.sources, v.defSrc = mics, "mic" })
	v.wait("the microphone", func() bool {
		for _, s := range v.streams {
			if !s.deleted && s.device == "mic" && !s.corked {
				return true
			}
		}
		return false
	})
	v.die()
	v.with(func() { v.sources, v.defSrc = mics[:1], "speakers.monitor" })
	v.listen()
	if err := <-failed; !errors.Is(err, device.ErrNoDevice) {
		t.Errorf("with no microphone: %v", err)
	}
	if err := in.Start(); !errors.Is(err, device.ErrNoDevice) {
		t.Errorf("Start after it: %v", err)
	}
	// One that asks for the monitor gets it.
	if _, err := d.OpenInput(device.Config{Device: "speakers.monitor", Process: rec.process}); err != nil {
		t.Error(err)
	}
}

// TestHostileRequests has the server ask for more than any buffer holds.
func TestHostileRequests(t *testing.T) {
	v := newTestServer(t)
	d := openTest(t)
	var o ones
	s, err := d.OpenOutput(device.Config{Format: mono, Latency: 100 * time.Millisecond, Process: o.process})
	if err != nil {
		t.Fatal(err)
	}
	ts := v.stream()
	s.Start()
	for _, n := range []uint32{1 << 31, 1<<32 - 1, 4} {
		v.event(cmdRequest, ts, func(p *packet) { p.u32(n) })
	}
	v.wait("samples", func() bool { return len(ts.samples) > 4800 })
	time.Sleep(200 * time.Millisecond)
	s.Stop()
	if n := o.n.Load(); n > 3*maxBuffer/sampleSize {
		t.Errorf("it gave %d samples", n)
	}
}

// TestOpenedTooLate has the answer about a stream come when it has failed, or
// when its driver is closed.
func TestOpenedTooLate(t *testing.T) {
	v := newTestServer(t)
	d := openTest(t)
	var o ones
	s, err := d.OpenOutput(device.Config{Format: mono, Process: o.process})
	if err != nil {
		t.Fatal(err)
	}
	st := s.(*stream)
	ts := v.stream()
	st.fail(device.ErrNoDevice)
	v.wait("the end of the stream", func() bool { return ts.deleted })
	if err := st.open(d.conn, "", time.Second); err != nil { // as recover does
		t.Fatal(err)
	}
	v.wait("the end of the late one", func() bool {
		for _, s := range v.streams {
			if !s.deleted {
				return false
			}
		}
		return len(v.streams) == 2
	})
}

// TestBadNames has names that would end the connection of every stream of the
// app.
func TestBadNames(t *testing.T) {
	v := newTestServer(t)
	d := openTest(t)
	var o ones
	if _, err := d.OpenOutput(device.Config{Device: "spea\x00kers", Process: o.process}); !errors.Is(err, device.ErrNoDevice) {
		t.Errorf("a device with a NUL in its name: %v", err)
	}
	s, err := d.OpenOutput(device.Config{Name: "a\x00b" + strings.Repeat("\u00e9", 10<<20), Process: o.process})
	if err != nil {
		t.Fatal(err)
	}
	ts := v.stream()
	s.Close()
	v.with(func() {
		if n := len(ts.props["media.name"]); n > maxProp || n < maxProp-1 {
			t.Errorf("a name of %d bytes", n)
		}
		if v.clients != 1 {
			t.Errorf("%d connections", v.clients)
		}
	})
}

// TestCloseWhileOpening closes the driver before the server answers.
func TestCloseWhileOpening(t *testing.T) {
	v := newTestServer(t)
	v.silent[cmdCreatePlayback] = true
	d := openTest(t)
	opened := make(chan error, 1)
	go func() {
		_, err := d.OpenOutput(device.Config{Process: func([]float32) {}})
		opened <- err
	}()
	waitFor(t, "the stream", func() bool { d.mu.Lock(); defer d.mu.Unlock(); return len(d.streams) == 1 })
	d.Close()
	if err := <-opened; err != device.ErrClosed {
		t.Errorf("it opened with %v", err)
	}
}
