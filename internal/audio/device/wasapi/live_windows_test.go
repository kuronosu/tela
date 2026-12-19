//go:build windows

package wasapi

import (
	"errors"
	"math"
	"os"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/kuronosu/tela/internal/audio/device"
	"github.com/kuronosu/tela/internal/audio/pcm"
)

// The live tests (TELA_LIVE=1) play on the default device, at -60 dB or less,
// and capture what it plays (AUDCLNT_STREAMFLAGS_LOOPBACK). The microphone is
// opened for less than a second, and only its timing is looked at. They need
// a session with sound: over ssh there is none.

func live(t testing.TB) *Driver {
	if os.Getenv("TELA_LIVE") == "" {
		t.Skip("a live test: set TELA_LIVE=1 in a Windows session with sound")
	}
	return openTest(t)
}

// liveScale makes the number of a frame a sample that float32 holds exactly,
// below 0.001 for the first two million.
const liveScale = 1 << 31

// source plays the number of each frame.
type source struct {
	mu    sync.Mutex
	next  int64
	calls int
	late  time.Duration // sleep in Process, once
	ch    int
}

func (c *source) process(b []float32) {
	c.mu.Lock()
	late := c.late
	c.late = 0
	for i := 0; i < len(b); i += c.ch {
		c.next++
		v := float32(min(c.next, 1<<21)) / liveScale
		for j := range c.ch {
			b[i+j] = v
		}
	}
	c.calls++
	c.mu.Unlock()
	time.Sleep(late)
}

func (c *source) given() int64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.next
}

// sink keeps what a loopback gives.
type sink struct {
	mu sync.Mutex
	b  []float32
	ch int
}

func (r *sink) process(b []float32) {
	r.mu.Lock()
	r.b = append(r.b, b...)
	r.mu.Unlock()
}

func (r *sink) clear() {
	r.mu.Lock()
	r.b = r.b[:0]
	r.mu.Unlock()
}

// heard is what a loopback got.
type heard struct {
	first, last int64 // the numbers of the first and the last frame
	jumps       int   // frames lost, or not in their place
	off         int64 // by how many, the last time
	silent      int   // frames of silence between the first and the last
	holes       int   // how many times there was silence
	faded       int   // frames that Windows played softer
}

// heard reads what came of a stream whose device has that period. Windows
// fades a stream out over the period after Stop, and after Start it plays the
// same period again, fading in: those frames count by their place, and what
// comes after them tells whether one was lost.
func (r *sink) heard(period int64) (h heard) {
	r.mu.Lock()
	defer r.mu.Unlock()
	quiet, fading, steps := 0, 0, 0
	before := 0.0
	for i := 0; i < len(r.b); i += r.ch {
		n := float64(r.b[i]) * liveScale
		steps++
		if n != before+1 {
			steps = 0
		}
		before = n
		switch {
		case n == 0:
			if h.first != 0 {
				quiet++
			}
			continue
		case h.first == 0:
			h.first = int64(n)
			h.last = h.first - 1
		}
		h.silent += quiet
		if quiet > 0 {
			h.holes++
		}
		quiet = 0
		h.last++
		switch {
		case n == float64(h.last):
			fading = 0
		case steps >= 3:
			// The frames at the ends of a fade are silent.
			if off := int64(n) - h.last; fading == 0 || (off < 0 || off > 4) && (off < -period || off > 4-period) {
				h.jumps++
				h.off = off
			}
			h.last = int64(n)
			fading = 0
		default:
			fading++
			h.faded++
		}
	}
	return h
}

func waitFor(t testing.TB, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); !ok(); time.Sleep(2 * ms) {
		if time.Now().After(end) {
			t.Fatalf("waited 5 s for %s", what)
		}
	}
}

// loopback captures what the default device plays. Windows gives nothing
// while nothing plays.
func loopback(t testing.TB, d *Driver, f pcm.Format) (*stream, *sink) {
	rec := &sink{ch: f.Channels}
	in, err := d.open(device.Config{Format: f, Latency: 20 * ms, Process: rec.process}, true, true)
	if errors.Is(err, errWrongEndpoint) {
		t.Skipf("this system has no loopback, as Wine over ALSA: %v", err)
	}
	if err != nil {
		t.Fatal(err)
	}
	if err := in.Start(); err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * ms)
	return in.(*stream), rec
}

// own is the default device's format.
func own(t testing.TB, d *Driver) pcm.Format {
	list, err := d.Devices()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) == 0 || list[0].Input {
		t.Skip("there is no device to play on")
	}
	t.Logf("on %q, %v", list[0].Name, list[0].Format)
	return list[0].Format
}

func livePlayer(t testing.TB, d *Driver, cfg device.Config) *stream {
	t.Helper()
	s, err := d.OpenOutput(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return s.(*stream)
}

func TestLivePlay(t *testing.T) {
	d := live(t)
	f := own(t, d)
	in, rec := loopback(t, d, f)
	src := source{ch: f.Channels}
	out := livePlayer(t, d, device.Config{Latency: 50 * ms, Name: "numbers", Process: src.process})
	t.Logf("%+v", out.on)
	if _, _, ok := out.Position(); ok {
		t.Error("a stream that never ran has a position")
	}
	if name := sessionName(t, out); name != "Tela tests" {
		t.Errorf("the mixer calls the app %q", name)
	}
	start := time.Now()
	out.Start()
	last, lo, hi := int64(0), time.Hour, -time.Hour
	type moment struct{ in, out int64 }
	var moments []moment
	for time.Since(start) < 2*time.Second {
		p, at, ok := out.Position()
		if ok && p < last {
			t.Fatalf("the position went back from %d to %d", last, p)
		}
		if ok && time.Since(start) > 500*ms {
			// How far the positions are from a line.
			off := f.Duration(p) - at.Sub(start)
			lo, hi = min(lo, off), max(hi, off)
			if q, _, ok := in.Position(); ok {
				moments = append(moments, moment{q, p})
			}
		}
		last = p
		time.Sleep(ms)
	}
	t.Logf("after %v the position is %v; between %v and %v off a line", time.Since(start), f.Duration(last), lo, hi)
	if hi-lo > 20*ms || lo < -250*ms || hi > 10*ms {
		t.Error("the position does not go with the time")
	}
	lo, hi = time.Hour, -time.Hour
	rec.mu.Lock()
	for _, m := range moments {
		if i := int(m.in) * f.Channels; i < len(rec.b) && rec.b[i] > 0 {
			n := int64(math.Round(float64(rec.b[i]) * liveScale))
			off := time.Duration(m.out-n) * time.Second / time.Duration(f.Rate)
			lo, hi = min(lo, off), max(hi, off)
		}
	}
	rec.mu.Unlock()
	t.Logf("the position is from %v to %v ahead of what the loopback gets at the time", lo, hi)

	out.Stop()
	calls, p0 := src.given(), int64(0)
	p0, _, _ = out.Position()
	time.Sleep(200 * ms)
	if p, _, _ := out.Position(); p != p0 || src.given() != calls {
		t.Errorf("stopped at %d with %d frames, it is at %d with %d", p0, calls, p, src.given())
	}
	out.mu.Lock()
	if out.working {
		t.Error("a stopped stream has a thread")
	}
	out.mu.Unlock()
	out.Start()
	time.Sleep(500 * ms)
	out.Stop()
	time.Sleep(100 * ms)
	if s := out.Stats(); s != (device.Stats{}) {
		t.Errorf("stats %+v", s)
	}
	h := rec.heard(out.on.period)
	t.Logf("heard %+v; latency %v", h, out.Latency())
	if h.first != 1 || h.jumps != 0 || h.faded > int(4*out.on.period) || h.last < f.Frames(2300*ms) {
		t.Error("what was heard is not what was played")
	}

	// A flush drops what waited: the next frame heard is the next given.
	out.Flush()
	want := src.given() + 1
	rec.clear()
	out.Start()
	time.Sleep(300 * ms)
	p, _, _ := out.Position()
	out.Close()
	if h = rec.heard(out.on.period); h.first != want || h.jumps != 0 {
		t.Errorf("after the flush heard %+v, want from %d on", h, want)
	}
	if p < want {
		t.Errorf("after the flush the position is %d, want %d or more", p, want)
	}
	if s := in.Stats(); s.Underruns != 0 {
		t.Errorf("the loopback lost samples: %+v", s)
	}
}

// TestLiveCut cuts at any moment of a period: after the last frame that the
// device had comes the first one given after the cut. The live test of package
// audio listens to the player's, also in a format that Windows converts.
func TestLiveCut(t *testing.T) {
	d := live(t)
	f := own(t, d)
	in, rec := loopback(t, d, f)
	defer in.Close()
	src := source{ch: f.Channels}
	s := livePlayer(t, d, device.Config{Latency: 100 * ms, Cuts: true, Process: src.process})
	type cut struct{ from, given int64 }
	var cuts []cut
	done := make(chan cut, 1)
	s.Start()
	lo, hi := time.Hour, -time.Hour
	for i := range 40 {
		time.Sleep(100*ms + time.Duration(i%10)*ms) // the last one was heard
		p, _, _ := s.Position()
		s.Cut(func(frame int64) { done <- cut{frame, src.given()} })
		c := <-done
		cuts = append(cuts, c)
		if c.from >= c.given {
			t.Errorf("nothing was taken back: cut at %d of %d", c.from, c.given)
		}
		ahead := f.Duration(c.from - p)
		lo, hi = min(lo, ahead), max(hi, ahead)
	}
	time.Sleep(200 * ms)
	p, _, _ := s.Position()
	end := src.given()
	s.Close()
	device := s.Latency() - 100*ms
	t.Logf("a cut is heard from %v to %v after the call, %v of it of the device's; %+v", lo, hi, device, s.Stats())
	if lo < 20*ms || hi > device+45*ms {
		t.Error("the cuts are not where they can be")
	}
	if p < cuts[39].given || p > end {
		t.Errorf("the position is %d, after a cut at %+v and with %d given", p, cuts[39], end)
	}
	rec.mu.Lock()
	defer rec.mu.Unlock()
	last := int64(0)
	for i := 0; i < len(rec.b); i += f.Channels {
		n := int64(math.Round(float64(rec.b[i]) * liveScale))
		if n == 0 && last == 0 {
			continue
		}
		if n != last+1 {
			if len(cuts) == 0 || last != cuts[0].from || n != cuts[0].given+1 {
				if len(cuts) > 0 {
					t.Errorf("%d was heard after %d, with a cut at %+v", n, last, cuts[0])
				}
				break // the end
			}
			cuts = cuts[1:]
		}
		last = n
	}
	if len(cuts) != 0 {
		t.Errorf("%d cuts were not heard", len(cuts))
	}
}

// sessionName is the name of a stream's session in the volume mixer.
func sessionName(t *testing.T, s *stream) string {
	var session object
	if err := s.ep.(*client).client.call(cliGetService, uintptr(unsafe.Pointer(&iidAudioSessionControl)), uintptr(unsafe.Pointer(&session))).check("GetService"); err != nil {
		t.Fatal(err)
	}
	defer session.release()
	const getDisplayName = 4
	var p uintptr
	session.call(getDisplayName, uintptr(unsafe.Pointer(&p)))
	return taskString(p)
}

// TestLiveFormats plays what the device has to convert.
func TestLiveFormats(t *testing.T) {
	d := live(t)
	own(t, d)
	for _, f := range []pcm.Format{{Rate: 44100, Channels: 2}, {Rate: 48000, Channels: 1}, {Rate: 22050, Channels: 1}, {Rate: 96000, Channels: 2}, {Rate: 48000, Channels: 6}, {Rate: 8000, Channels: 8}} {
		src := source{ch: f.Channels}
		s := livePlayer(t, d, device.Config{Format: f, Latency: 40 * ms, Process: src.process})
		s.Start()
		time.Sleep(700 * ms)
		p, _, ok := s.Position()
		t.Logf("%v: at %v after 700 ms, latency %v, %+v, %+v", f, f.Duration(p), s.Latency(), s.Stats(), s.on)
		if !ok || f.Duration(p) < 400*ms || f.Duration(p) > 710*ms || s.Stats().Underruns != 0 {
			t.Error("it did not play")
		}
		s.Close()
	}
}

func TestLiveUnderrun(t *testing.T) {
	d := live(t)
	f := own(t, d)
	in, rec := loopback(t, d, f)
	defer in.Close()
	src := source{ch: f.Channels}
	s := livePlayer(t, d, device.Config{Process: src.process})
	s.Start()
	time.Sleep(time.Second)
	before := s.Latency()
	if n := s.Stats(); n.Underruns != 0 {
		t.Logf("%+v while it was on time", n)
	}
	for range 3 {
		src.mu.Lock()
		src.late = 120 * ms
		src.mu.Unlock()
		time.Sleep(500 * ms)
	}
	p, _, _ := s.Position()
	h := rec.heard(s.on.period)
	t.Logf("the latency went from %v to %v after %+v; heard %+v; at %d", before, s.Latency(), s.Stats(), h, p)
	if n := s.Stats().Underruns; n < 3 || n != int64(h.holes) || s.Latency() <= before || h.jumps != 0 {
		t.Error("late samples did not raise the latency")
	}
	if d := p - h.last; d > f.Frames(60*ms) || d < -f.Frames(60*ms) {
		t.Error("the position is not that of what is heard")
	}
	s.Close()
}

// cpu is the time the process has used.
func cpu() time.Duration {
	var start, end, kernel, user windows.Filetime
	windows.GetProcessTimes(windows.CurrentProcess(), &start, &end, &kernel, &user)
	return time.Duration(int64(kernel.HighDateTime)<<32+int64(kernel.LowDateTime)+int64(user.HighDateTime)<<32+int64(user.LowDateTime)) * 100
}

// TestLiveLatency tells what each latency asked for gives. -v shows it.
func TestLiveLatency(t *testing.T) {
	d := live(t)
	f := own(t, d)
	for _, ask := range []time.Duration{0, 3, 5, 10, 20, 30, 50, 100, 200} {
		ask *= ms
		src := source{ch: f.Channels}
		s := livePlayer(t, d, device.Config{Latency: ask, Process: src.process})
		s.Start()
		time.Sleep(500 * ms)
		src.mu.Lock()
		calls := src.calls
		src.mu.Unlock()
		used, start := cpu(), time.Now()
		var m0, m1 runtime.MemStats
		runtime.ReadMemStats(&m0)
		time.Sleep(time.Second)
		runtime.ReadMemStats(&m1)
		took := time.Since(start)
		src.mu.Lock()
		calls = src.calls - calls
		src.mu.Unlock()
		t.Logf("asked for %v: got %v, %d underruns in %v, %.2f%% of a core, %.0f calls/s, %d allocations, period %d, buffer %d, device %v",
			ask, s.Latency(), s.Stats().Underruns, took.Round(time.Second), 100*float64(cpu()-used)/float64(took), float64(calls)/took.Seconds(),
			m1.Mallocs-m0.Mallocs, s.on.period, s.on.buffer, s.on.latency)
		if l := s.Latency(); l <= 0 || l > max(ask, 20*ms)+50*ms {
			t.Errorf("asked for %v, got %v", ask, l)
		}
		s.Close()
	}
}

// TestLiveSteady checks that a running stream does not allocate.
func TestLiveSteady(t *testing.T) {
	d := live(t)
	f := own(t, d)
	in, rec := loopback(t, d, f)
	rec.mu.Lock()
	rec.b = make([]float32, 0, 4*f.Rate*f.Channels) // it does not grow
	rec.mu.Unlock()
	defer in.Close()
	src := source{ch: f.Channels}
	out := livePlayer(t, d, device.Config{Latency: 20 * ms, Process: src.process})
	out.Start()
	time.Sleep(500 * ms)
	var m0, m1 runtime.MemStats
	runtime.ReadMemStats(&m0)
	time.Sleep(2 * time.Second)
	runtime.ReadMemStats(&m1)
	// The runtime's own, now and then.
	if n := m1.Mallocs - m0.Mallocs; n > 40 {
		t.Errorf("%d allocations in 2 s of a stream each way", n)
	} else {
		t.Logf("%d allocations in 2 s", n)
	}
}

// TestLiveIdle checks that streams that are stopped, and a driver that
// watches, use nothing.
func TestLiveIdle(t *testing.T) {
	d := live(t)
	f := own(t, d)
	stop, err := d.Watch(func() {})
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	src := source{ch: f.Channels}
	s := livePlayer(t, d, device.Config{Process: src.process})
	s.Start()
	time.Sleep(200 * ms)
	s.Stop()
	time.Sleep(500 * ms)
	used := cpu()
	time.Sleep(3 * time.Second)
	if used = cpu() - used; used > 20*ms {
		t.Errorf("idle, it used %v in 3 s", used)
	}
}

func TestLiveMicrophone(t *testing.T) {
	d := live(t)
	var mu sync.Mutex
	frames, calls := 0, 0
	s, err := d.OpenInput(device.Config{Latency: 20 * ms, Process: func(b []float32) {
		mu.Lock()
		frames += len(b)
		calls++
		mu.Unlock()
	}})
	if errors.Is(err, device.ErrNoDevice) || errors.Is(err, device.ErrPermission) {
		t.Skip(err)
	}
	if err != nil {
		t.Fatal(err)
	}
	f := s.Format()
	start := time.Now()
	s.Start()
	waitFor(t, "samples", func() bool { mu.Lock(); defer mu.Unlock(); return frames > 0 })
	first := time.Since(start)
	time.Sleep(800 * ms)
	p, _, ok := s.Position()
	s.Stop()
	mu.Lock()
	defer mu.Unlock()
	got := f.Duration(int64(frames / f.Channels))
	t.Logf("%v: the first samples after %v, %v of them in %d calls, at %v, latency %v, %+v, %+v", f, first, got, calls, f.Duration(p), s.Latency(), s.Stats(), s.(*stream).on)
	// What is on its way is a lot over RDP.
	off := f.Duration(p) - got - s.Latency()
	if !ok || got < 600*ms || got > 1200*ms || off < -40*ms || off > 40*ms {
		t.Error("the samples do not come with the time")
	}
}

// breakable is the system with endpoints that can be made to fail as those of
// a device that went away do: the tests do not touch the machine's devices.
type breakable struct {
	*core
	mu   sync.Mutex
	last *breakableEndpoint
}

type breakableEndpoint struct {
	endpoint
	broken atomic.Bool
}

func (b *breakable) open(r request) (endpoint, error) {
	e, err := b.core.open(r)
	if err != nil {
		return nil, err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.last = &breakableEndpoint{endpoint: e}
	return b.last, nil
}

func (e *breakableEndpoint) queued() (int64, error) {
	if e.broken.Load() {
		return 0, errDeviceInvalidated.check("GetCurrentPadding")
	}
	return e.endpoint.queued()
}

func TestLiveReopen(t *testing.T) {
	d := live(t)
	sys := &breakable{core: d.sys.(*core)}
	d.sys = sys // nothing uses it yet
	f := own(t, d)
	in, rec := loopback(t, d, f)
	defer in.Close()
	src := source{ch: f.Channels}
	s := livePlayer(t, d, device.Config{Latency: 50 * ms, Process: src.process})
	defer s.Close()
	s.Start()
	for range 3 {
		time.Sleep(400 * ms)
		sys.mu.Lock()
		sys.last.broken.Store(true)
		sys.mu.Unlock()
	}
	time.Sleep(600 * ms)
	p, _, _ := s.Position()
	h := rec.heard(0)
	t.Logf("heard %+v; at %d; %+v", h, p, s.Stats())
	// Each time what the old one had is lost.
	if h.jumps != 3 || s.Stats() != (device.Stats{}) || p > h.last || p < h.last-f.Frames(60*ms) {
		t.Error("it did not go on")
	}
}

// TestLiveEnginePeriod opens a client as openShort does, with the only
// period that every device has.
func TestLiveEnginePeriod(t *testing.T) {
	d := live(t)
	own(t, d)
	c := d.sys.(*core)
	dev, err := c.find("", false)
	if err != nil {
		t.Fatal(err)
	}
	defer dev.release()
	cl, hr := activate(dev, &iidAudioClient3)
	if hr == eNoInterface {
		t.Skip("this Windows has no IAudioClient3")
	}
	defer cl.release()
	_, mix, err := mixOf(cl)
	if err != nil {
		t.Fatal(err)
	}
	mask, native := mix.native(mix.Format)
	w := floatFormat(mix.Format, mask)
	var p [4]uint32
	hr = cl.call(cli3GetEnginePeriod, uintptr(unsafe.Pointer(&w)), uintptr(unsafe.Pointer(&p[0])), uintptr(unsafe.Pointer(&p[1])), uintptr(unsafe.Pointer(&p[2])), uintptr(unsafe.Pointer(&p[3])))
	t.Logf("%+v, its own: %v; the periods (usual, fundamental, least, most): %v, %v", mix, native, p, hr)
	if hr == 0x80004001 { // E_NOTIMPL
		t.Skip("Wine has no such periods")
	}
	if hr.failed() {
		t.Fatal(hr)
	}
	if hr := cl.call(cli3InitializeSharedAudio, flagEvent, uintptr(p[0]), uintptr(unsafe.Pointer(&w)), 0); hr.failed() {
		t.Fatal(hr)
	}
	var size uint32
	cl.call(cliGetBufferSize, uintptr(unsafe.Pointer(&size)))
	t.Logf("a buffer of %d", size)
}

// TestLiveCycle opens and closes many streams, and lets go of them all. The
// caller is on a thread like that of a window, whose COM is single-threaded.
func TestLiveCycle(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED); err != nil {
		t.Fatal(err)
	}
	defer windows.CoUninitialize()
	d := live(t)
	f := own(t, d)
	handles := func() (n uint32) {
		getHandles.Call(uintptr(windows.CurrentProcess()), uintptr(unsafe.Pointer(&n)))
		return n
	}
	once := func() {
		src := source{ch: f.Channels}
		s := livePlayer(t, d, device.Config{Process: src.process})
		s.Start()
		time.Sleep(20 * ms)
		s.Stop()
		s.Flush()
		s.Start()
		s.Close()
		if err := s.Start(); err != device.ErrClosed {
			t.Error(err)
		}
	}
	for range 10 {
		once()
	}
	time.Sleep(200 * ms)
	before := handles()
	start := time.Now()
	for range 50 {
		once()
	}
	took := time.Since(start) / 50
	time.Sleep(200 * ms)
	after := handles()
	t.Logf("%v a stream; %d handles, then %d", took, before, after)
	if after > before+10 {
		t.Errorf("the streams left %d handles", after-before)
	}
}

var getHandles = kernel32.NewProc("GetProcessHandleCount")
