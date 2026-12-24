package webaudio

import (
	"fmt"
	"slices"
	"sync"
	"syscall/js"
	"time"
	"unsafe"

	"github.com/kuronosu/tela/internal/audio/device"
	"github.com/kuronosu/tela/internal/audio/pcm"
)

// input captures a microphone with a ScriptProcessorNode. An AudioWorklet
// would keep what comes during a frame of the app that is longer than its
// buffer, which this loses and counts; but its script has to come from an
// address that the page's Content-Security-Policy allows, and web.Handler's
// allows only the site's own files.
type input struct {
	g      *graph
	cfg    device.Config
	format pcm.Format
	size   int      // the frames of an event
	tracks js.Value // the MediaStream
	source js.Value
	proc   js.Value
	got    js.Func
	gone   js.Func

	ctl    sync.Mutex
	stop   chan struct{}
	done   chan struct{}
	closed bool
	err    error

	wake chan struct{}

	mu      sync.Mutex
	running bool
	known   bool
	queue   [][]float32
	given   int64
	due     float64 // when the next event should be, on the context's clock
	clock   device.Clock
	stats   device.Stats
}

// queued is how many events may wait for Process.
const queued = 32

// eventSize is the frames of an event: a power of two that the browser takes.
// Without a latency asked for it is what a page of an app keeps up with.
func eventSize(f pcm.Format, latency time.Duration) int {
	want := int64(4096)
	if latency > 0 {
		want = f.Frames(latency)
	}
	n := 256
	for int64(n) < want && n < 16384 {
		n *= 2
	}
	return n
}

// OpenInput implements device.Driver. It waits for the user to allow the
// microphone, so not on the page's own events.
func (d *Driver) OpenInput(cfg device.Config) (device.Stream, error) {
	if err := d.check(); err != nil {
		return nil, err
	}
	f, err := cfg.Resolve(pcm.Format{Rate: d.main.rate, Channels: 1})
	if err != nil {
		return nil, err
	}
	m := media()
	if !m.Truthy() || m.Get("getUserMedia").Type() != js.TypeFunction {
		if !global.Get("isSecureContext").Truthy() {
			return nil, device.ErrInsecure
		}
		return nil, fmt.Errorf("%w: this browser gives pages no microphone", device.ErrNoDevice)
	}
	g, err := d.graph(f.Rate)
	if err != nil {
		return nil, err
	}
	// The samples as they are: a browser cleans a voice for a call.
	audio := global.Get("Object").New()
	for _, name := range [...]string{"echoCancellation", "noiseSuppression", "autoGainControl"} {
		audio.Set(name, false)
	}
	audio.Set("channelCount", f.Channels)
	if cfg.Device != "" {
		id := global.Get("Object").New()
		id.Set("exact", cfg.Device)
		audio.Set("deviceId", id)
	}
	what := global.Get("Object").New()
	what.Set("audio", audio)
	type answer struct {
		v  js.Value
		ok bool
	}
	answers := make(chan answer, 1)
	if err := try(func() {
		settle(m.Call("getUserMedia", what), func(v js.Value, ok bool) { answers <- answer{v, ok} })
	}); err != nil {
		return nil, fmt.Errorf("%w: %w", device.ErrNoDevice, err)
	}
	a := <-answers
	if !a.ok {
		return nil, refusal(a.v, cfg.Device)
	}
	d.findMicrophones() // they have names now
	s := &input{g: g, cfg: cfg, format: f, size: eventSize(f, cfg.Latency), tracks: a.v, wake: make(chan struct{}, 1), clock: device.NewClock(f.Rate)}
	if err := try(func() {
		s.source = g.ctx.Call("createMediaStreamSource", a.v)
		s.proc = g.ctx.Call("createScriptProcessor", s.size, f.Channels, 1)
	}); err != nil {
		s.release()
		return nil, fmt.Errorf("%w: this browser does not capture at %d Hz: %w", pcm.ErrUnsupported, f.Rate, err)
	}
	s.got = js.FuncOf(func(_ js.Value, args []js.Value) any { s.captured(args[0]); return nil })
	s.gone = js.FuncOf(func(js.Value, []js.Value) any {
		go s.fail(fmt.Errorf("%w: the microphone went away, or the user took back the permission", device.ErrNoDevice))
		return nil
	})
	s.track().Call("addEventListener", "ended", s.gone)
	if err := d.join(s); err != nil {
		s.Close()
		return nil, err
	}
	return s, nil
}

// refusal is the error of a getUserMedia that failed.
func refusal(v js.Value, id string) error {
	switch name := errorName(v); name {
	case "NotAllowedError", "SecurityError":
		return fmt.Errorf("%w: %w", device.ErrPermission, js.Error{Value: v})
	case "OverconstrainedError":
		return fmt.Errorf("%w: %q", device.ErrNoDevice, id)
	default: // NotFoundError, NotReadableError: another program has it
		return fmt.Errorf("%w: %w", device.ErrNoDevice, js.Error{Value: v})
	}
}

func (s *input) track() js.Value { return s.tracks.Call("getAudioTracks").Index(0) }

// findMicrophones asks the browser for them, and tells the watchers when it
// answers something new.
func (d *Driver) findMicrophones() {
	m := media()
	if !m.Truthy() || m.Get("enumerateDevices").Type() != js.TypeFunction {
		return
	}
	_ = try(func() {
		settle(m.Call("enumerateDevices"), func(v js.Value, ok bool) {
			if !ok {
				return
			}
			var list []device.Info
			for i := range v.Length() {
				x := v.Index(i)
				if x.Get("kind").String() != "audioinput" {
					continue
				}
				info := device.Info{ID: x.Get("deviceId").String(), Name: x.Get("label").String(), Input: true,
					Default: len(list) == 0, Format: pcm.Format{Rate: d.main.rate, Channels: 1}}
				if info.Name == "" {
					info.Name = "Microphone"
				}
				list = append(list, info)
			}
			d.mu.Lock()
			same := slices.Equal(list, d.mics)
			d.mics = list
			d.mu.Unlock()
			if !same {
				d.tellWatchers()
			}
		})
	})
}

// captured takes the samples of an event.
func (s *input) captured(e js.Value) {
	b := e.Get("inputBuffer")
	at := e.Get("playbackTime").Float()
	n, ch := s.size, s.format.Channels
	samples := make([]float32, n*ch)
	one := make([]float32, n)
	raw := unsafe.Slice((*byte)(unsafe.Pointer(&one[0])), n*4)
	for c := range ch {
		data := b.Call("getChannelData", c)
		js.CopyBytesToGo(raw, global.Get("Uint8Array").New(data.Get("buffer"), data.Get("byteOffset"), n*4))
		for i, v := range one {
			samples[i*ch+c] = v
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.running {
		return
	}
	size := float64(n) / float64(s.format.Rate)
	if s.due > 0 && at > s.due+size/2 || len(s.queue) >= queued {
		s.stats.Underruns++ // the page was late for some, which are lost
	}
	s.due = at + size
	if len(s.queue) >= queued {
		return
	}
	s.queue = append(s.queue, samples)
	s.given += int64(n)
	s.known = true
	s.clock.Report(s.given, time.Now(), true)
	s.signal()
}

func (s *input) signal() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// moved implements member: without a context that runs nothing is captured.
func (s *input) moved() {
	if !s.g.running() {
		s.mu.Lock()
		s.clock.Hold(time.Now())
		s.due = 0
		s.mu.Unlock()
	}
}

func (s *input) work(stop, done chan struct{}) {
	defer close(done)
	for {
		select {
		case <-stop:
			return
		default:
		}
		s.mu.Lock()
		var samples []float32
		if len(s.queue) > 0 {
			samples = s.queue[0]
			s.queue = s.queue[1:]
		}
		s.mu.Unlock()
		if samples != nil {
			s.cfg.Process(samples)
			continue
		}
		select {
		case <-stop:
			return
		case <-s.wake:
		}
	}
}

// Format implements device.Stream.
func (s *input) Format() pcm.Format { return s.format }

// check tells whether the stream can still be used. ctl is held.
func (s *input) check() error {
	if s.closed {
		return device.ErrClosed
	}
	return s.err
}

// Start implements device.Stream.
func (s *input) Start() error {
	s.ctl.Lock()
	defer s.ctl.Unlock()
	if err := s.check(); err != nil || s.stop != nil {
		return err
	}
	s.mu.Lock()
	s.running, s.due = true, 0
	s.mu.Unlock()
	s.stop, s.done = make(chan struct{}), make(chan struct{})
	go s.work(s.stop, s.done)
	s.proc.Set("onaudioprocess", s.got)
	s.source.Call("connect", s.proc)
	s.proc.Call("connect", s.g.ctx.Get("destination")) // silence: else it does not run
	s.g.join(s)
	return nil
}

// Stop implements device.Stream.
func (s *input) Stop() error {
	s.ctl.Lock()
	defer s.ctl.Unlock()
	if err := s.check(); err != nil {
		return err
	}
	s.halt()
	return nil
}

// halt stops the stream and waits for the worker. ctl is held.
func (s *input) halt() {
	if s.stop == nil {
		return
	}
	s.proc.Set("onaudioprocess", nil)
	s.source.Call("disconnect")
	s.proc.Call("disconnect")
	s.mu.Lock()
	s.running = false
	s.clock.Hold(time.Now())
	s.mu.Unlock()
	close(s.stop)
	<-s.done
	s.stop, s.done = nil, nil
	s.g.leave(s)
}

// Flush implements device.Stream.
func (s *input) Flush() error {
	s.ctl.Lock()
	defer s.ctl.Unlock()
	if err := s.check(); err != nil {
		return err
	}
	s.mu.Lock()
	s.queue = nil
	s.mu.Unlock()
	return nil
}

// Position implements device.Stream.
func (s *input) Position() (int64, time.Time, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	frame, ok := s.clock.Position(now)
	return frame, now, ok && s.known
}

// Latency implements device.Stream.
func (s *input) Latency() time.Duration { return 2 * s.format.Duration(int64(s.size)) }

// Stats implements device.Stream.
func (s *input) Stats() device.Stats {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.stats
}

// fail ends the stream by itself.
func (s *input) fail(err error) {
	s.ctl.Lock()
	if s.check() != nil {
		s.ctl.Unlock()
		return
	}
	s.err = err
	s.halt()
	s.ctl.Unlock()
	if s.cfg.Failed != nil {
		s.cfg.Failed(err)
	}
}

// release gives the microphone back: the browser shows that a page has it.
func (s *input) release() {
	tracks := s.tracks.Call("getTracks")
	for i := range tracks.Length() {
		tracks.Index(i).Call("stop")
	}
}

// Close implements device.Stream.
func (s *input) Close() error {
	s.ctl.Lock()
	defer s.ctl.Unlock()
	if s.closed {
		return nil
	}
	s.closed = true
	s.halt()
	s.track().Call("removeEventListener", "ended", s.gone)
	s.release()
	s.got.Release()
	s.gone.Release()
	s.g.d.forget(s)
	return nil
}
