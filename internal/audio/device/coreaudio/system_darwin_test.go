//go:build darwin && !ios

package coreaudio

import (
	"errors"
	"math"
	"os"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
	"unsafe"

	"github.com/kuronosu/tela/internal/audio/device"
	"github.com/kuronosu/tela/internal/audio/pcm"
)

// These tests run on the Mac's own devices, and skip without them. What they
// play is below -60 dB, they do not ask for the microphone and change nothing
// but this process's cycles. No Mac is at hand to look, so they log all that
// the system says: run them with -v.

func needSystem(t *testing.T) {
	t.Helper()
	if err := load(); err != nil {
		t.Fatalf("loading CoreAudio: %v", err)
	}
	if notifyErr != nil {
		t.Errorf("the system will not tell of changes: %v", notifyErr)
	}
}

func TestSystemBasics(t *testing.T) {
	needSystem(t)
	m := mac{}
	t.Logf("%s/%s, timebase %d/%d, AudioUnitRender at %#x, signal at %#x, responsible process known: %v",
		runtime.GOOS, runtime.GOARCH, ticks[0], ticks[1], audioUnitRenderAddr, signalAddr, responsiblePid != nil)
	for _, c := range []struct {
		name      string
		got, want uintptr
	}{
		{"AudioTimeStamp", unsafe.Sizeof(timeStamp{}), 64},
		{"AudioBufferList", unsafe.Sizeof(bufferList{}), 24},
		{"AudioStreamBasicDescription", unsafe.Sizeof(streamFormat{}), 40},
		{"AudioComponentDescription", unsafe.Sizeof(componentDescription{}), 20},
		{"AURenderCallbackStruct", unsafe.Sizeof(renderCallback{}), 16},
		{"AudioObjectPropertyAddress", unsafe.Sizeof(propertyAddress{}), 12},
	} {
		if c.got != c.want {
			t.Errorf("%s has %d bytes, want %d", c.name, c.got, c.want)
		}
	}
	before := time.Now()
	at := m.timeOf(machAbsoluteTime())
	if after := time.Now(); at.Before(before.Add(-time.Millisecond)) || at.After(after.Add(time.Millisecond)) {
		t.Errorf("now is %v off", at.Sub(before))
	}
	second := uint64(float64(time.Second) * float64(ticks[1]) / float64(ticks[0]))
	if d := time.Until(m.timeOf(machAbsoluteTime() + second)); d < 990*time.Millisecond || d > 1010*time.Millisecond {
		t.Errorf("a second from now is in %v", d)
	}

	s := m.semaphore()
	start := time.Now()
	s.wait(50 * time.Millisecond)
	if d := time.Since(start); d < 40*time.Millisecond || d > 5*time.Second {
		t.Errorf("a wait of 50 ms took %v", d)
	}
	time.AfterFunc(20*time.Millisecond, s.wake)
	start = time.Now()
	s.wait(10 * time.Second)
	t.Logf("woken after %v", time.Since(start))
	if time.Since(start) > 5*time.Second {
		t.Error("the semaphore did not wake")
	}
	// As the proc signals it.
	r := newRing(1, 16, 0)
	s.attach(r)
	if r.signal == 0 || r.sem == 0 {
		t.Fatal("no semaphore")
	}
	s.wake()
	s.wait(0)
	s.close()
}

func TestConverter(t *testing.T) {
	needSystem(t)
	for _, c := range []struct{ from, to, channels int }{{44100, 48000, 2}, {16000, 48000, 1}, {96000, 44100, 2}, {48000, 8000, 6}} {
		conv, err := mac{}.convert(c.from, c.to, c.channels)
		if err != nil {
			t.Errorf("%+v: %v", c, err)
			continue
		}
		for round := range 2 {
			var out []float32
			const hz, gain = 440, 0.5
			block := make([]float32, 480*c.channels)
			n := 0
			for n < c.from {
				for i := range 480 {
					v := float32(gain * math.Sin(2*math.Pi*hz*float64(n)/float64(c.from)))
					for ch := range c.channels {
						block[i*c.channels+ch] = v
					}
					n++
				}
				got, err := conv.convert(block)
				if err != nil {
					t.Fatalf("%+v: %v", c, err)
				}
				out = append(out, got...)
			}
			frames := len(out) / c.channels
			want := n * c.to / c.from
			// The offset that fits the tone best, and the error then.
			best, shift := math.Inf(1), 0
			for d := -200; d <= 200; d++ {
				sum, count := 0.0, 0
				for i := frames / 4; i < frames*3/4; i += 7 {
					e := float64(out[i*c.channels]) - gain*math.Sin(2*math.Pi*hz*float64(i+d)/float64(c.to))
					sum += e * e
					count++
				}
				if e := math.Sqrt(sum / float64(count)); e < best {
					best, shift = e, d
				}
			}
			t.Logf("%+v round %d: %d frames gave %d of %d; the tone is %d frames off with an error of %.5f", c, round, n, frames, want, shift, best)
			if frames < want-want/50-200 || frames > want+200 || best > 0.05 {
				t.Errorf("%+v: not the tone", c)
			}
			conv.reset()
		}
		conv.close()
	}
	if len(converters.all) != 0 {
		t.Error("a converter is left")
	}
}

func TestSystemDevices(t *testing.T) {
	needSystem(t)
	m := mac{}
	ids, err := m.devices()
	t.Logf("devices %v, %v; default output %d, input %d", ids, err, m.byDefault(false), m.byDefault(true))
	for _, id := range ids {
		for _, input := range []bool{false, true} {
			h, err := m.describe(id, input)
			t.Logf("device %d, input %v: %+v, %v", id, input, h, err)
			if err == nil {
				if got := m.find(h.uid); got != id {
					t.Errorf("the device %q is %d, and found as %d", h.uid, id, got)
				}
			}
			scope := uint32(scopeOutput)
			if input {
				scope = scopeInput
			}
			if b, st := getBytes(id, propSpeakers, scope); len(b) >= 12 {
				t.Logf("  layout %v", b)
			} else {
				t.Logf("  no layout: %d bytes, status %d", len(b), st)
			}
		}
	}
	if id := m.find("no such device"); id != 0 {
		t.Errorf("a device that is not there is %d", id)
	}
	_, err = m.describe(0xFFFFFFF0, false)
	t.Logf("describing what is no device: %v", err)
	if err == nil {
		t.Error("a device that is not there was described")
	}

	d, err := Open("Tela tests", "dev.telaui.tests")
	if err != nil {
		t.Fatal(err)
	}
	list, err := d.Devices()
	if err != nil {
		t.Error(err)
	}
	for _, i := range list {
		t.Logf("%+v", i)
	}
	stop, err := d.Watch(func() { t.Log("the devices changed") })
	if err != nil {
		t.Fatal(err)
	}
	listeners.Lock()
	n := len(listeners.calls)
	listeners.Unlock()
	t.Logf("%d listeners", n)
	if n < 1 {
		t.Error("nothing is listened to")
	}
	time.Sleep(200 * time.Millisecond)
	stop()
	d.Close()
	noListeners(t)
}

func noListeners(t *testing.T) {
	t.Helper()
	listeners.Lock()
	defer listeners.Unlock()
	if n := len(listeners.calls); n != 0 {
		t.Errorf("%d listeners are left", n)
	}
}

// TestPrivacy tells what OpenInput would do, without asking the user.
func TestPrivacy(t *testing.T) {
	needSystem(t)
	mediaType, err := avFoundation()
	if err != nil {
		t.Fatal(err)
	}
	p := &macPrivacy{mediaType}
	app, usage, other, ok := p.responsible()
	program, _ := os.Executable()
	t.Logf("%s: status %d, bundled %v, usage %q; responsible: app %q, usage %q, other process %v, known %v",
		program, p.status(), p.bundled(), p.usage(), app, usage, other, ok)
	if s := p.status(); s < micNotDetermined || s > micAuthorized {
		t.Errorf("the status is %d", s)
	}
	if p.bundled() {
		t.Error("a test binary is no bundle")
	}
	quiet := &noQuestion{macPrivacy: p}
	err = askMicrophone(quiet)
	t.Logf("OpenInput would ask: %v; %v", quiet.asked, err)
	if err != nil && !errors.Is(err, device.ErrPermission) {
		t.Error(err)
	}
}

type noQuestion struct {
	*macPrivacy
	asked bool
}

func (p *noQuestion) ask() bool { p.asked = true; return false }

func openReal(t *testing.T) *Driver {
	t.Helper()
	needSystem(t)
	d, err := Open("Tela tests", "dev.telaui.tests")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		d.Close()
		noListeners(t)
	})
	return d
}

// tell logs what a stream's device does.
func tell(t *testing.T, s device.Stream) {
	t.Helper()
	st := s.(*stream)
	p, at, ok := s.Position()
	st.mu.Lock()
	defer st.mu.Unlock()
	c, cycles := st.ring.last()
	var host time.Duration
	if c.host != 0 {
		host = mac{}.timeOf(c.host).Sub(at)
	}
	t.Logf("position %d %v, latency %v, %+v; level %d, target %d, low %d; last cycle (%v) %+v, its time is in %v; errors %d, the last %d; stuck %d, buffer %d",
		p, ok, st.latency, st.stats, st.ring.level(), st.target, st.low, cycles, c, host, st.ring.errs, int32(st.ring.lastErr), st.stuck, st.hw.buffer)
}

// quiet plays a tone at -66 dB.
type quiet struct {
	mu     sync.Mutex
	f      pcm.Format
	frames int
	calls  int
}

func (q *quiet) process(b []float32) {
	q.mu.Lock()
	defer q.mu.Unlock()
	for i := 0; i < len(b); i += q.f.Channels {
		v := float32(0.0005 * math.Sin(2*math.Pi*220*float64(q.frames)/float64(q.f.Rate)))
		for c := range q.f.Channels {
			b[i+c] = v
		}
		q.frames++
	}
	q.calls++
}

func TestRealPlay(t *testing.T) {
	d := openReal(t)
	for _, cfg := range []device.Config{
		{},
		{Latency: 50 * time.Millisecond},
		{Latency: 300 * time.Millisecond, Format: pcm.Format{Rate: 44100, Channels: 2}},
		{Format: pcm.Format{Rate: 8000, Channels: 1}},
		{Latency: 100 * time.Millisecond, Format: pcm.Format{Rate: 48000, Channels: 6}},
	} {
		q := &quiet{}
		failed := make(chan error, 1)
		// The format is known only once it is open; Process runs after Start.
		cfg.Process, cfg.Failed = q.process, func(err error) { failed <- err }
		s, err := d.OpenOutput(cfg)
		if errors.Is(err, device.ErrNoDevice) {
			t.Skipf("no device to play on: %v", err)
		}
		if err != nil {
			t.Errorf("%v at %v: %v", cfg.Format, cfg.Latency, err)
			continue
		}
		q.f = s.Format()
		t.Logf("asked %v at %v, got %v at %v", cfg.Format, cfg.Latency, s.Format(), s.Latency())
		if u, ok := s.(*stream).unit.(*hal); ok {
			var says float64
			size := uint32(8)
			code := audioUnitGetProperty(u.unit, unitLatency, unitGlobal, 0, unsafe.Pointer(&says), &size)
			t.Logf("kAudioUnitProperty_Latency: %v s, status %d", says, code)
		}
		if err := s.Start(); err != nil {
			t.Fatal(err)
		}
		start := time.Now()
		for time.Since(start) < 3*time.Second {
			if _, _, ok := s.Position(); ok {
				break
			}
			time.Sleep(time.Millisecond)
		}
		t.Logf("the first position came after %v", time.Since(start))
		a, at, ok := s.Position()
		for range 5 {
			time.Sleep(200 * time.Millisecond)
			tell(t, s)
		}
		b, bt, _ := s.Position()
		want := q.f.Frames(bt.Sub(at))
		if !ok || b-a < want*3/4 || b-a > want*5/4 {
			t.Errorf("the position went from %d to %d (%v) in %v", a, b, ok, bt.Sub(at))
		}
		// Stopped, it holds, and Process does not run.
		s.Stop()
		q.mu.Lock()
		calls := q.calls
		q.mu.Unlock()
		p, _, _ := s.Position()
		time.Sleep(100 * time.Millisecond)
		tell(t, s)
		q.mu.Lock()
		if q.calls != calls {
			t.Error("Process ran after Stop")
		}
		given := int64(q.frames)
		q.mu.Unlock()
		if now, _, _ := s.Position(); now != p {
			t.Errorf("stopped at %d, the position is %d", p, now)
		}
		s.Flush()
		s.Start()
		time.Sleep(500 * time.Millisecond)
		tell(t, s)
		if now, _, _ := s.Position(); now < given {
			t.Errorf("%d frames were given before the flush, and after it the position is %d", given, now)
		}
		s.Close()
		select {
		case err := <-failed:
			t.Errorf("the stream failed: %v", err)
		default:
		}
	}
}

// TestRealCut cuts a stream like a player's at any moment of a cycle, and logs
// how far ahead of the speaker, and what the ring had then.
func TestRealCut(t *testing.T) {
	d := openReal(t)
	for _, f := range []pcm.Format{{}, {Rate: 44100, Channels: 2}, {Rate: 48000, Channels: 1}} {
		q := &quiet{}
		s, err := d.OpenOutput(device.Config{Latency: 100 * time.Millisecond, Cuts: true, Format: f, Process: q.process})
		if errors.Is(err, device.ErrNoDevice) {
			t.Skipf("no device to play on: %v", err)
		}
		if err != nil {
			t.Errorf("%v: %v", f, err)
			continue
		}
		q.f = s.Format()
		s.Start()
		for start := time.Now(); time.Since(start) < 3*time.Second; time.Sleep(time.Millisecond) {
			if p, _, ok := s.Position(); ok && p > 0 {
				break
			}
		}
		time.Sleep(200 * time.Millisecond)
		tell(t, s)
		type cut struct{ from, given int64 }
		done := make(chan cut, 1)
		late := 0
		for i := range 20 {
			p, _, _ := s.Position()
			start := time.Now()
			s.(device.Cutter).Cut(func(frame int64) {
				q.mu.Lock()
				defer q.mu.Unlock()
				done <- cut{frame, int64(q.frames)}
			})
			var c cut
			select {
			case c = <-done:
			case <-time.After(5 * time.Second):
				t.Fatal("the cut was not done")
			}
			took := time.Since(start)
			time.Sleep(time.Duration(100+i%11) * time.Millisecond)
			now, _, _ := s.Position()
			t.Logf("at %d of %d, %v ahead of the speaker, after %v; %v later at %d", c.from, c.given, q.f.Duration(c.from-p), took, time.Since(start), now)
			if c.from > c.given || c.from < p || now < p {
				t.Errorf("cut at %+v, from %d to %d", c, p, now)
			}
			if now < c.given {
				late++
			}
		}
		tell(t, s)
		if late > 5 {
			t.Errorf("%d cuts of 20 were not heard in 100 ms", late)
		}
		s.Close()
	}
}

func TestRealCapture(t *testing.T) {
	d := openReal(t)
	mediaType, err := avFoundation()
	if err != nil {
		t.Fatal(err)
	}
	if s := (&macPrivacy{mediaType}).status(); s != micAuthorized {
		t.Skipf("the microphone is not allowed here: status %d", s)
	}
	for _, f := range []pcm.Format{{}, {Rate: 16000, Channels: 1}, {Rate: 44100, Channels: 2}} {
		var mu sync.Mutex
		values, peak := 0, 0.0
		s, err := d.OpenInput(device.Config{Format: f, Process: func(b []float32) {
			mu.Lock()
			defer mu.Unlock()
			values += len(b)
			for _, v := range b {
				peak = max(peak, math.Abs(float64(v)))
			}
		}})
		if errors.Is(err, device.ErrNoDevice) {
			t.Skipf("no device to capture from: %v", err)
		}
		if err != nil {
			if strings.Contains(err.Error(), micUsage) {
				t.Skip(err)
			}
			t.Errorf("%v: %v", f, err)
			continue
		}
		s.Start()
		for range 5 {
			time.Sleep(200 * time.Millisecond)
			tell(t, s)
		}
		s.Close()
		mu.Lock()
		frames := values / s.Format().Channels
		t.Logf("asked %v, got %v: %d frames in a second, peak %v", f, s.Format(), frames, peak)
		if frames < s.Format().Rate/4 {
			t.Errorf("%v: %d frames in a second", f, frames)
		}
		mu.Unlock()
	}
}
