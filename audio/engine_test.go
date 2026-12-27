package audio

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"math/rand/v2"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/internal/audio/device"
	"github.com/kuronosu/tela/internal/audio/system"
	"github.com/kuronosu/tela/internal/core"
	"github.com/kuronosu/tela/internal/platform/headless"
)

// rig is an app with one player, on devices that a test makes as awkward as the
// system's: telatest's are always the same.
type rig struct {
	t     testing.TB
	f     *device.Fake
	sys   *system.System
	b     *headless.Backend
	host  *core.Host
	p     *Player
	ended int
	errs  []error

	setSrc  tela.Setter[Source]
	setOpts tela.Setter[[]PlayerOption]
	free    atomic.Bool // the time does not wait for the goroutines
}

// newRig mounts a player. wrap, if it is not nil, changes the driver.
func newRig(t testing.TB, src Source, opts []PlayerOption, wrap func(*device.Fake) device.Driver) *rig {
	t.Helper()
	r := &rig{t: t, f: device.NewFake(), b: headless.New(headless.Options{})}
	var drv device.Driver = r.f
	if wrap != nil {
		drv = wrap(r.f)
	}
	r.sys = system.New(func(string, string) (device.Driver, error) { return drv, nil })
	r.f.Processed(r.wait)
	host, err := core.NewHost(r.b, core.Options{
		Services: map[any]any{system.Key: r.sys},
		Root: tela.C(func() tela.Node {
			src, setSrc := tela.UseState(src)
			opts, setOpts := tela.UseState(opts)
			r.setSrc, r.setOpts = setSrc, setOpts
			p := UsePlayer(src, append([]PlayerOption{
				OnEnded(func() { r.ended++ }), OnError(func(err error) { r.errs = append(r.errs, err) }),
			}, opts...)...)
			if r.p == nil {
				r.p = p
			} else if r.p != p {
				t.Error("another build gives another player")
			}
			return nil
		}),
	})
	if err != nil {
		t.Fatal(err)
	}
	r.host = host
	r.settle()
	return r
}

// wait waits until the goroutines of the sound have nothing to do.
func (r *rig) wait() {
	for end := time.Now().Add(20 * time.Second); r.sys.Busy() && !r.free.Load(); {
		if time.Now().After(end) {
			panic("the goroutines of the player do not stop")
		}
		time.Sleep(10 * time.Microsecond)
	}
}

// settle brings the app and its sounds up to date. Frames pass in the window,
// and no time on the devices.
func (r *rig) settle() {
	for range 3 {
		r.wait()
		r.b.Advance(r.b.FrameInterval())
		r.b.Wake()
		r.b.Drain(r.host)
	}
	r.wait()
}

func (r *rig) pass(d time.Duration) {
	for end := r.f.Now().Add(d); ; {
		r.settle()
		left := min(end.Sub(r.f.Now()), 5*time.Millisecond)
		if left <= 0 {
			return
		}
		r.f.Advance(left)
	}
}

// end unmounts the app, and checks that nothing is left of the player.
func (r *rig) end() {
	r.t.Helper()
	r.host.Tree().Unmount()
	for range 60 {
		r.wait()
		r.f.Advance(5 * time.Millisecond)
	}
	r.wait()
	if n := len(r.sys.Members()); n != 0 {
		r.t.Errorf("%d players are left after the end", n)
	}
	if n := len(r.f.Streams()); n != 0 {
		r.t.Errorf("%d streams are open after the end", n)
	}
	for _, w := range []*system.Worker{r.p.t.Load().filler, r.p.t.Load().helm} {
		if w.Alive() {
			r.t.Error("a goroutine is left after the end")
		}
	}
}

// heard is what was played on the last stream.
func (r *rig) heard() []float32 {
	all := r.f.Opened()
	if len(all) == 0 {
		return nil
	}
	return all[len(all)-1].Heard()
}

const rigRate = 48000

// sound is a WAV of n frames made by f.
func sound(t testing.TB, n int, f func(i int) float64) []byte {
	t.Helper()
	s := make([]float32, n)
	for i := range s {
		s[i] = float32(f(i))
	}
	var file bytes.Buffer
	e, err := NewEncoder(&file, WAV, Format{Rate: rigRate, Channels: 1}, Bits(32))
	if err == nil {
		err = errors.Join(e.Write(s), e.Close())
	}
	if err != nil {
		t.Fatal(err)
	}
	return file.Bytes()
}

func tone440(i int) float64 { return 0.5 * math.Sin(2*math.Pi*440*float64(i)/rigRate) }

// smoothTone fails if the samples jump, by more than tone440 and a fade do.
func smoothTone(t testing.TB, heard []float32) {
	t.Helper()
	for i := 1; i < len(heard); i++ {
		if d := math.Abs(float64(heard[i] - heard[i-1])); d > 0.5*2*math.Pi*440/rigRate+0.5/240+0.001 {
			t.Errorf("a click of %.3f at sample %d of %d", d, i, len(heard))
		}
	}
}

// ---- Awkward devices ----

// driver is the fake with other streams.
type driver struct {
	*device.Fake
	open func(device.Config) (device.Stream, error)
}

func (d driver) OpenOutput(c device.Config) (device.Stream, error) { return d.open(c) }

// plain makes streams that cannot take back what they were given
// (device.Cutter), which no system's are: the contract allows it.
func plain(f *device.Fake) device.Driver {
	return driver{f, func(c device.Config) (device.Stream, error) {
		s, err := f.OpenOutput(c)
		return struct{ device.Stream }{s}, err
	}}
}

// late makes streams that do not tell their position until some time after they
// start, as a sound server's, which is asked for it.
func late(f *device.Fake) device.Driver {
	return driver{f, func(c device.Config) (device.Stream, error) {
		s, err := f.OpenOutput(c)
		if err != nil {
			return nil, err
		}
		return &lateStream{FakeStream: s.(*device.FakeStream), f: f}, nil
	}}
}

type lateStream struct {
	*device.FakeStream
	f  *device.Fake
	mu sync.Mutex
	at time.Time
}

func (s *lateStream) Start() error {
	s.mu.Lock()
	s.at = s.f.Now().Add(15 * time.Millisecond)
	s.mu.Unlock()
	return s.FakeStream.Start()
}

func (s *lateStream) Position() (int64, time.Time, bool) {
	s.mu.Lock()
	at := s.at
	s.mu.Unlock()
	if s.f.Now().Before(at) {
		return 0, s.f.Now(), false
	}
	return s.FakeStream.Position()
}

// Without a Cutter the fades come after what was given: later, as silent.
func TestPlayerWithoutCuts(t *testing.T) {
	const latency = 100 * time.Millisecond
	r := newRig(t, Bytes(sound(t, 3*rigRate, tone440)), nil, plain)
	r.f.SetLatency(latency)
	p := r.p
	r.pass(50 * time.Millisecond)
	p.Play()
	r.pass(500 * time.Millisecond)
	for range 3 { // seeks, faster than the latency
		p.Seek(1)
		r.pass(30 * time.Millisecond)
	}
	r.pass(200 * time.Millisecond)
	if now := p.Time(); now < 1100*time.Millisecond || now > 1250*time.Millisecond {
		t.Errorf("at %v after the seeks", now)
	}
	before := p.Time()
	p.Pause()
	if !p.Paused.Latest() {
		t.Error("not paused at once")
	}
	r.pass(200 * time.Millisecond)
	paused := p.Time()
	if paused < before || paused > before+latency+20*time.Millisecond {
		t.Errorf("paused at %v, and the place is %v", before, paused)
	}
	if r.f.Opened()[0].Running() {
		t.Error("the stream runs while the player is paused")
	}
	p.Play()
	r.pass(300 * time.Millisecond)
	if now := p.Time(); now < paused+290*time.Millisecond || now > paused+300*time.Millisecond {
		t.Errorf("from %v to %v in 300 ms", paused, now)
	}
	heard := r.heard()
	at := int(int64(p.Time()) * rigRate / int64(time.Second))
	for i := range 4800 {
		if a, b := float64(heard[len(heard)-1-i]), tone440(at-1-i); math.Abs(a-b) > 0.04 {
			t.Fatalf("another place is heard: %v and %v", a, b)
		}
	}
	smoothTone(t, heard)
	r.end()
}

// A sound that ends before the device says where it is, such as the click of a
// button, is heard, each time.
func TestShortSoundOnALateDevice(t *testing.T) {
	const n = 480 // 10 ms
	r := newRig(t, Bytes(sound(t, n, func(i int) float64 { return 0.5 })), nil, late)
	for i := range 3 {
		before := len(r.heard())
		r.p.Seek(0)
		r.p.Play()
		r.pass(100 * time.Millisecond)
		loud := 0
		for _, v := range r.heard()[before:] {
			if v == 0.5 {
				loud++
			}
		}
		if loud < n || r.ended != i+1 {
			t.Errorf("time %d: %d samples of %d were heard, ended %d times", i+1, loud, n, r.ended)
		}
	}
	r.end()
}

// ---- What goes wrong in the middle ----

// gate is a file system of one file, whose reads wait while it is closed.
type gate struct {
	data   []byte
	closed atomic.Bool
	inside chan struct{} // a read waits
	open   chan struct{} // and goes on
}

func newGate(data []byte) *gate {
	return &gate{data: data, inside: make(chan struct{}), open: make(chan struct{})}
}

func (g *gate) Open(string) (fs.File, error) {
	return &gated{Reader: bytes.NewReader(g.data), g: g}, nil
}

type gated struct {
	*bytes.Reader
	g *gate
}

func (f *gated) Read(b []byte) (int, error) {
	if f.g.closed.Load() {
		f.g.inside <- struct{}{}
		<-f.g.open
	}
	return f.Reader.Read(b)
}
func (f *gated) Close() error               { return nil }
func (f *gated) Stat() (fs.FileInfo, error) { return nil, errors.New("no information") }

// Loop(false) while the decoder is reading what comes after the end: that is not
// played.
func TestLoopEndsWhileDecoding(t *testing.T) {
	const n = rigRate / 2
	g := newGate(sound(t, n, func(i int) float64 { return float64(i) / n }))
	r := newRig(t, FS(g, "x.wav"), []PlayerOption{Loop(true), Autoplay(true)}, nil)
	r.pass(100 * time.Millisecond)
	// It is decoded some 600 ms ahead, so past the end.
	r.free.Store(true)
	g.closed.Store(true)
	for {
		select {
		case <-g.inside:
		case <-time.After(time.Millisecond):
			r.f.Advance(5 * time.Millisecond)
			continue
		}
		break
	}
	r.p.t.Load().setLoop(false)
	g.closed.Store(false)
	g.open <- struct{}{}
	r.free.Store(false)
	r.pass(time.Second)
	if d := r.p.Duration.Get(); !r.p.Ended.Get() || r.ended != 1 || d != 0.5 || r.p.CurrentTime.Get() != d {
		t.Errorf("ended %v (%d times) at %v of %v, want 0.5", r.p.Ended.Get(), r.ended, r.p.CurrentTime.Get(), d)
	}
	heard := r.heard()
	falls := 0
	for i := 1; i < len(heard); i++ {
		if heard[i-1] > 0.9 && heard[i] < 0.1 {
			falls++
		}
	}
	if falls != 0 {
		t.Errorf("it went around %d times after the loop was off", falls)
	}
	r.end()
}

// A device that goes away just as its stream opens, or long after it was closed,
// is not lost, nor taken for the next one.
func TestFailuresOfAStreamAtOddTimes(t *testing.T) {
	gone := fmt.Errorf("%w: it went away", device.ErrNoDevice)
	var failed []func(error)
	early := true
	r := newRig(t, Bytes(sound(t, rigRate, tone440)), nil, func(f *device.Fake) device.Driver {
		return driver{f, func(c device.Config) (device.Stream, error) {
			s, err := f.OpenOutput(c)
			failed = append(failed, c.Failed)
			if early {
				s.Close()
				c.Failed(gone)
			}
			return s, err
		}}
	})
	r.p.Play()
	r.pass(50 * time.Millisecond)
	if err := r.p.Err.Get(); !errors.Is(err, ErrNoDevice) || !r.p.Paused.Get() || len(r.errs) != 1 {
		t.Errorf("gone as it opened: error %v, paused %v, OnError %d times", err, r.p.Paused.Get(), len(r.errs))
	}
	early = false
	r.p.Play()
	r.pass(100 * time.Millisecond)
	if len(failed) != 2 || r.p.Err.Get() != nil {
		t.Fatalf("%d streams, error %v", len(failed), r.p.Err.Get())
	}
	failed[0](gone) // of the one before
	r.pass(100 * time.Millisecond)
	if err := r.p.Err.Get(); err != nil || r.p.Paused.Get() || r.p.Time() != 200*time.Millisecond {
		t.Errorf("the failure of another stream: error %v, paused %v at %v", err, r.p.Paused.Get(), r.p.Time())
	}

	// A paused player does not need one: it is not a failure until it plays.
	r.p.Pause()
	r.pass(100 * time.Millisecond)
	at := r.p.Time()
	r.f.RemoveDevice("speakers")
	r.pass(100 * time.Millisecond)
	if err := r.p.Err.Get(); err != nil || len(r.errs) != 1 || r.p.Time() != at {
		t.Errorf("a paused player without a device: error %v, OnError %d times, at %v from %v", err, len(r.errs), r.p.Time(), at)
	}
	r.f.AddDevice(device.Info{ID: "usb", Format: Format{Rate: rigRate, Channels: 2}})
	r.p.Play()
	r.pass(100 * time.Millisecond)
	if err := r.p.Err.Get(); err != nil || r.p.Time() != at+100*time.Millisecond {
		t.Errorf("with a device again: error %v, at %v from %v", err, r.p.Time(), at)
	}
	r.end()
}

// A phone pauses a player when its headphones go away: it is where it was, with
// no error, and plays on when it is asked to.
func TestYield(t *testing.T) {
	r := newRig(t, Bytes(sound(t, rigRate, tone440)), nil, nil)
	r.p.Play()
	r.pass(300 * time.Millisecond)
	r.f.Yield()
	r.pass(100 * time.Millisecond)
	at := r.p.Time()
	if err := r.p.Err.Get(); err != nil || !r.p.Paused.Get() || len(r.errs) != 0 || at < 250*time.Millisecond || at > 300*time.Millisecond {
		t.Errorf("error %v, paused %v at %v, OnError %d times", err, r.p.Paused.Get(), at, len(r.errs))
	}
	r.p.Play()
	r.pass(200 * time.Millisecond)
	if err := r.p.Err.Get(); err != nil || r.p.Paused.Get() || r.p.Time() != at+200*time.Millisecond {
		t.Errorf("played again: error %v, paused %v at %v from %v", err, r.p.Paused.Get(), r.p.Time(), at)
	}
	r.end()
}

// A fade that begins while that of an end is heard, with little between them.
func TestFadeOverAFade(t *testing.T) {
	f := Format{Rate: rigRate, Channels: 1}
	tr := &track{shape: f, format: f, volume: 1, gain: 1, fade: 1, on: true, play: true, conf: outConf{name: "x"}}
	tr.past = make([]float32, 4800)
	for i := range tr.tails {
		tr.tails[i] = make([]float32, f.Frames(fadeTime))
	}
	tr.cur = newRing(f, 4800, 4800)
	tr.cur.write(slicesRepeat(0.5, 400))
	tr.cur.eof = true
	heard := make([]float32, 480)
	tr.sys = system.None
	tr.helm, tr.filler = tr.sys.Worker(nil), tr.sys.Worker(nil)
	tr.process(heard) // 400 samples, and 80 of the 240 of the fade
	tr.cutting = true
	tr.cutAt(tr.given - 100) // the last 100 are taken back
	next := make([]float32, 480)
	tr.process(next)
	all := append(heard[:380:380], next...)
	for i := 1; i < len(all); i++ {
		if d := math.Abs(float64(all[i] - all[i-1])); d > 2*0.5/240 {
			t.Fatalf("a click: from %v to %v at %d", all[i-1], all[i], i)
		}
	}
}

func slicesRepeat(v float32, n int) []float32 {
	s := make([]float32, n)
	for i := range s {
		s[i] = v
	}
	return s
}

// The app ends with a sound: its fade is waited for, and not more.
func TestRestAtTheEnd(t *testing.T) {
	r := newRig(t, Bytes(sound(t, rigRate, tone440)), []PlayerOption{Autoplay(true)}, nil)
	r.pass(200 * time.Millisecond)
	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Go(func() { // the device goes on by itself
		for {
			select {
			case <-stop:
				return
			default:
				r.f.Advance(time.Millisecond)
				time.Sleep(100 * time.Microsecond)
			}
		}
	})
	r.host.End()
	r.sys.Rest()
	heard := r.heard()
	close(stop)
	wg.Wait()
	if n := len(r.f.Streams()); n != 0 {
		t.Errorf("%d streams are open: what they play is cut", n)
	}
	smoothTone(t, heard)
	if len(heard) == 0 || heard[len(heard)-1] != 0 {
		t.Error("it does not end in silence")
	}
	start := time.Now()
	r.sys.Rest()
	if d := time.Since(start); d > 50*time.Millisecond {
		t.Errorf("with nothing to wait for it waited %v", d)
	}
}

// slowly is a disk that takes its time.
type slowly struct{ bytes.Buffer }

func (w *slowly) Write(b []byte) (int, error) {
	time.Sleep(20 * time.Millisecond)
	return w.Buffer.Write(b)
}

// An app that ends while it records waits for the file.
func TestRecordAtTheEnd(t *testing.T) {
	r := newRig(t, Source{}, nil, nil)
	defer r.host.Tree().ReceivePosts()() // it is the running app
	ctx, stop := context.WithCancel(context.Background())
	file := &slowly{}
	go func() {
		if err := Record(ctx, file, WAV, StreamOptions{}); err != nil {
			t.Error(err)
		}
	}()
	for end := time.Now().Add(10 * time.Second); len(r.f.Streams()) == 0 || !r.f.Streams()[0].Running(); time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("it does not record")
		}
	}
	r.free.Store(true) // the disk is behind
	r.f.Advance(500 * time.Millisecond)
	stop() // as the context of UseGo does
	r.host.End()
	r.sys.Rest()
	d, err := NewDecoder(bytes.NewReader(file.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	if got := d.Duration(); got < 0.45 || got > 0.5 {
		t.Errorf("the file has %v s", got)
	}
}

// ---- Anything, in any order ----

// model is what HTML's audio element does, as far as the player promises it.
type model struct {
	length        float64
	time          float64
	paused, ended bool
	loop          bool
	ends          int
}

func (m *model) play() {
	if !m.paused {
		return
	}
	if m.time > m.length-1e-6 && !m.loop {
		m.time = 0
	}
	m.paused, m.ended = false, false
}

func (m *model) end() {
	m.time, m.paused, m.ended = m.length, true, true
	m.ends++
}

func (m *model) seek(to float64) {
	m.time, m.ended = min(max(to, 0), m.length), false
}

// off is how far a place is from the model's: the end of a loop is its start.
func (m *model) off(time float64) float64 {
	d := math.Abs(time - m.time)
	if m.loop && m.length > 0 {
		d = min(d, m.length-d)
	}
	return d
}

// TestAgainstAModel does what a user and an app may do, at random, and compares
// the player with the model after each step.
func TestAgainstAModel(t *testing.T) {
	// What a step may move the place by: a fade, over the 5 ms that the device
	// has taken or all that it was given, and what a late one takes to tell.
	drivers := []struct {
		name string
		wrap func(*device.Fake) device.Driver
		cut  float64
	}{{"fake", nil, 0.012}, {"late", late, 0.027}, {"without cuts", plain, 0.027}}
	lengths := []int{rigRate * 2, rigRate / 3, rigRate / 40, 0}
	// Two sounds of each length, whose samples tell their place.
	var sources [][2]Source
	for _, n := range lengths {
		var two [2]Source
		for i := range two {
			two[i] = Bytes(sound(t, n, func(j int) float64 { return float64(j+1) / float64(n) * (1 - 0.1*float64(i)) }))
		}
		sources = append(sources, two)
	}
	seeds := 25
	if testing.Short() {
		seeds = 4
	}
	for _, d := range drivers {
		t.Run(d.name, func(t *testing.T) {
			t.Parallel()
			for seed := range seeds {
				if againstAModel(t, uint64(seed), d.wrap, d.cut, lengths, sources); t.Failed() {
					t.Fatalf("seed %d", seed)
				}
			}
		})
	}
}

func againstAModel(t *testing.T, seed uint64, wrap func(*device.Fake) device.Driver, cut float64, lengths []int, sources [][2]Source) {
	rnd := rand.New(rand.NewPCG(seed, 1))
	which, twin := rnd.IntN(len(lengths)), 0
	r := newRig(t, sources[which][twin], nil, wrap)
	m := &model{length: float64(lengths[which]) / rigRate, paused: true}
	autoplay := false
	var log []string
	fail := func(format string, args ...any) {
		t.Helper()
		t.Errorf("%s\nafter:\n%s", fmt.Sprintf(format, args...), strings.Join(log, "\n"))
	}
	options := func() {
		r.setOpts.Set([]PlayerOption{Loop(m.loop), Autoplay(autoplay)})
	}
	for range 60 {
		slack := cut // of the step before
		// Near the end, when it ends is the player's to say.
		about := func() {
			if !m.paused && (!m.loop || m.length == 0) && m.time > m.length-slack {
				r.wait() // it may end with no time passed, between two steps
				if r.p.Ended.Latest() {
					m.end()
				}
			}
		}
		passed := 0.0
		for range 1 + rnd.IntN(3) {
			switch rnd.IntN(12) {
			case 0, 1:
				log = append(log, "play")
				r.p.Play()
				m.play()
			case 2:
				log = append(log, "pause")
				r.p.Pause()
				m.paused = true
			case 3:
				log = append(log, "toggle")
				r.p.Toggle()
				if m.paused {
					m.play()
				} else {
					m.paused = true
				}
			case 4, 5:
				to := (rnd.Float64()*1.2 - 0.1) * m.length
				if rnd.IntN(4) == 0 {
					to = m.length
				}
				log = append(log, fmt.Sprintf("seek %.3f", to))
				r.p.Seek(to)
				m.seek(to)
			case 6:
				if m.loop && (m.time < slack || m.time > m.length-slack-0.02) {
					// It may be at the end or at the start, which were the same, or
					// the device has what comes after the end, and plays it.
					break
				}
				m.loop = !m.loop
				log = append(log, fmt.Sprintf("loop %v", m.loop))
				options()
				r.settle()
			case 7:
				before := sources[which][twin]
				which, twin = rnd.IntN(len(lengths)), 1-twin
				if sources[which][twin] == before {
					break // two sounds of nothing are the same one
				}
				log = append(log, fmt.Sprintf("source of %d frames, autoplay %v", lengths[which], autoplay))
				r.setSrc.Set(sources[which][twin])
				r.settle()
				*m = model{length: float64(lengths[which]) / rigRate, paused: !autoplay, loop: m.loop, ends: m.ends}
			case 8:
				autoplay = !autoplay
				log = append(log, fmt.Sprintf("autoplay %v", autoplay))
				options()
				slack -= cut
			default:
				slack -= cut
			}
			slack += cut
			about()
			if m.time > m.length-slack {
				m.time = r.p.Time().Seconds() // paused at the end it starts over, just before it goes on
			}
			if p, e := r.p.Paused.Latest(), r.p.Ended.Latest(); p != m.paused || e != m.ended {
				// Only the time may have passed it.
				fail("paused %v, ended %v; want %v, %v", p, e, m.paused, m.ended)
				return
			}
			if rnd.IntN(3) == 0 {
				continue
			}
			d := time.Duration(rnd.IntN(120)) * time.Millisecond
			if rnd.IntN(10) == 0 {
				d *= 10
			}
			log = append(log, fmt.Sprintf("pass %v", d))
			r.pass(d)
			if m.paused {
				continue
			}
			passed += d.Seconds()
			m.time += d.Seconds()
			if m.loop && m.length > 0 {
				m.time = math.Mod(m.time, m.length)
				continue
			}
			if about(); m.paused {
				continue
			}
			if over := m.time - m.length; over > slack+0.002 {
				m.end()
			} else if over > -slack {
				m.time = r.p.Time().Seconds() // about to
			}
		}
		r.settle()
		about()
		now := r.p.Time().Seconds()
		if m.off(now) > slack+0.002 {
			fail("at %.4f, want %.4f, give or take %.3f", now, m.time, slack)
			return
		}
		if r.ended != m.ends || len(r.errs) != 0 {
			fail("OnEnded ran %d times, want %d; errors %v", r.ended, m.ends, r.errs)
			return
		}
		if d := r.p.Duration.Get(); math.Abs(d-m.length) > 1e-9 {
			fail("it lasts %v, want %v", d, m.length)
			return
		}
		m.time = now
		// What is heard is the place that the player says, once the fades are over.
		if !m.paused && passed > 0.2 && m.time > 0.05 && m.time < m.length-0.08 {
			r.pass(60 * time.Millisecond)
			m.time += 0.06
			h := r.heard()
			place := float64(h[len(h)-1]) / (1 - 0.1*float64(twin)) * m.length
			if now := r.p.Time().Seconds(); math.Abs(place-now) > 0.0005 && math.Abs(place-now) < m.length-0.0005 {
				fail("at %.4f while %.4f is heard", now, place)
				return
			}
		}
		if m.paused {
			r.pass(50 * time.Millisecond)
			for _, s := range r.f.Streams() {
				if s.Running() {
					fail("a stream runs 50 ms after the pause")
					return
				}
			}
			m.time = r.p.Time().Seconds()
		}
	}
	r.end()
}

// TestFromManyGoroutines calls the methods at once from several goroutines,
// while devices come and go, and then the player works.
func TestFromManyGoroutines(t *testing.T) {
	for _, wrap := range []func(*device.Fake) device.Driver{nil, late, plain} {
		n := rigRate / 2
		r := newRig(t, Bytes(sound(t, n, func(i int) float64 { return 0.5 })), nil, wrap)
		r.free.Store(true)
		stop := make(chan struct{})
		var wg sync.WaitGroup
		for g := range 4 {
			wg.Go(func() {
				rnd := rand.New(rand.NewPCG(uint64(g), 2))
				for {
					select {
					case <-stop:
						return
					default:
					}
					switch rnd.IntN(8) {
					case 0, 1:
						r.p.Play()
					case 2:
						r.p.Pause()
					case 3:
						r.p.Toggle()
					case 4, 5:
						r.p.Seek(rnd.Float64() * 0.6)
					case 6:
						r.p.SetVolume(rnd.Float64())
					case 7:
						r.p.SetMuted(rnd.IntN(2) == 0)
					}
					r.p.Time()
					time.Sleep(time.Duration(rnd.IntN(100)) * time.Microsecond)
				}
			})
		}
		rnd := rand.New(rand.NewPCG(9, 9))
		for i := range 300 {
			switch {
			case i%30 == 10:
				r.f.RemoveDevice("speakers")
			case i%30 == 15:
				r.f.AddDevice(device.Info{ID: "speakers", Format: Format{Rate: rigRate, Channels: 2}})
			case i%7 == 0:
				r.setOpts.Set([]PlayerOption{Loop(rnd.IntN(2) == 0), Latency(time.Duration(50+rnd.IntN(2)*50) * time.Millisecond)})
			}
			r.b.Wake()
			r.b.Drain(r.host)
			r.f.Advance(time.Duration(rnd.IntN(20)) * time.Millisecond)
		}
		close(stop)
		wg.Wait()
		r.free.Store(false)
		r.setOpts.Set(nil)
		r.pass(time.Second)
		r.p.SetVolume(1)
		r.p.SetMuted(false)
		r.p.Pause()
		r.p.Seek(0)
		r.pass(100 * time.Millisecond)
		ended := r.ended
		r.p.Play()
		r.pass(time.Second)
		if r.ended != ended+1 || !r.p.Ended.Get() || r.p.Err.Get() != nil || r.p.Duration.Get() != 0.5 {
			t.Errorf("after it all: ended %d times more, %v at %v of %v, error %v", r.ended-ended, r.p.Ended.Get(), r.p.CurrentTime.Get(), r.p.Duration.Get(), r.p.Err.Get())
		}
		h := r.heard()
		loud := 0
		for _, v := range h[max(len(h)-rigRate, 0):] {
			if v == 0.5 {
				loud++
			}
		}
		if loud < n-1 {
			t.Errorf("%d samples were heard of %d", loud, n)
		}
		r.end()
	}
}

// gainDriver is a driver whose outputs have a volume of their own.
type gainDriver struct {
	*device.Fake
	gain atomic.Value
}

type gainStream struct {
	device.Stream
	d *gainDriver
}

func (d *gainDriver) OpenOutput(cfg device.Config) (device.Stream, error) {
	s, err := d.Fake.OpenOutput(cfg)
	if err != nil {
		return nil, err
	}
	return gainStream{s, d}, nil
}

func (s gainStream) SetGain(v float32)       { s.d.gain.Store(v) }
func (s gainStream) Cut(f func(frame int64)) { s.Stream.(device.Cutter).Cut(f) }

// The volume of an output that has one is not in its samples too.
func TestGainer(t *testing.T) {
	d := &gainDriver{}
	r := newRig(t, Bytes(sound(t, 2*rigRate, func(int) float64 { return 0.5 })), []PlayerOption{InitialVolume(0.5)}, func(f *device.Fake) device.Driver { d.Fake = f; return d })
	r.p.Play()
	r.pass(300 * time.Millisecond)
	if v := d.gain.Load(); v != float32(0.5) {
		t.Errorf("the output starts at %v", v)
	}
	r.p.SetMuted(true)
	r.pass(300 * time.Millisecond)
	if v := d.gain.Load(); v != float32(0) {
		t.Errorf("muted, the output is at %v", v)
	}
	heard := d.Opened()[0].Heard()
	if peak := slices.Max(heard); peak < 0.4 {
		t.Errorf("the samples have the volume: their peak is %v", peak)
	}
}

// askingDriver is a driver whose microphone waits for the user's answer.
type askingDriver struct {
	*device.Fake
	asked, answer chan struct{}
}

func (d *askingDriver) OpenInput(cfg device.Config) (device.Stream, error) {
	d.asked <- struct{}{}
	<-d.answer
	return d.Fake.OpenInput(cfg)
}

// A recording that is stopped while the user is asked for the microphone does not
// wait for the answer, and one that comes later leaves the microphone off.
func TestRecordWhileAsked(t *testing.T) {
	d := &askingDriver{asked: make(chan struct{}), answer: make(chan struct{})}
	r := newRig(t, Source{}, nil, func(f *device.Fake) device.Driver { d.Fake = f; return d })
	defer r.host.Tree().ReceivePosts()() // it is the running app
	for _, deny := range []bool{false, true} {
		d.Deny(deny)
		ctx, cancel := context.WithCancel(context.Background())
		var file bytes.Buffer
		done := make(chan error, 1)
		go func() { done <- Record(ctx, &file, WAV, StreamOptions{}) }()
		select {
		case <-d.asked:
		case err := <-done:
			t.Fatalf("Record does not ask: %v", err)
		}
		cancel()
		select {
		case err := <-done:
			if err != nil || file.Len() != 0 {
				t.Errorf("Record: %v, and %d bytes", err, file.Len())
			}
		case <-time.After(10 * time.Second):
			t.Fatal("Record waits for the answer")
		}
		d.answer <- struct{}{}
		for end := time.Now().Add(10 * time.Second); goroutines("audio.Record") > 0; time.Sleep(time.Millisecond) {
			if time.Now().After(end) {
				t.Fatal("a goroutine of Record stays after the answer")
			}
		}
	}
	opened := d.Opened()
	if len(opened) != 1 || !opened[0].Closed() {
		t.Errorf("%d microphones were opened, and not closed", len(opened))
	}
	r.end()
}

// goroutines counts those that a function started or runs.
func goroutines(f string) int {
	b := make([]byte, 1<<20)
	return strings.Count(string(b[:runtime.Stack(b, true)]), f)
}

// TestUseDevicesAwaits lists the devices when the sound server starts after the
// component mounted.
func TestUseDevicesAwaits(t *testing.T) {
	f := device.NewFake()
	var there, waiting atomic.Bool
	var changed func()
	sys := system.New(func(string, string) (device.Driver, error) {
		if !there.Load() {
			return nil, device.ErrNoDevice
		}
		return f, nil
	})
	sys.Await = func(c func()) func() {
		changed = c
		waiting.Store(true)
		return func() { waiting.Store(false) }
	}
	var list []Device
	r := &rig{t: t, f: f, sys: sys, b: headless.New(headless.Options{})}
	host, err := core.NewHost(r.b, core.Options{
		Services: map[any]any{system.Key: sys},
		Root:     tela.C(func() tela.Node { list = UseDevices(); return nil }),
	})
	if err != nil {
		t.Fatal(err)
	}
	r.host = host
	r.settle()
	if len(list) != 0 || !waiting.Load() {
		t.Fatalf("without a server: %v, waiting %v", list, waiting.Load())
	}
	changed() // but it does not answer yet
	r.settle()
	if len(list) != 0 || !waiting.Load() {
		t.Fatalf("with one that does not answer: %v, waiting %v", list, waiting.Load())
	}
	there.Store(true)
	changed()
	r.settle()
	if len(list) != 2 || waiting.Load() {
		t.Errorf("with a server: %v, waiting %v", list, waiting.Load())
	}
}

// A context that ends while a stream opens closes the reader once, without
// touching what open is still setting (go test -race).
func TestStreamEndsAsItOpens(t *testing.T) {
	for range 200 {
		var closed atomic.Int32
		ctx, cancel := context.WithCancel(t.Context())
		src := Stream(t.Name(), func(context.Context) (io.ReadCloser, error) {
			cancel()
			return closing{strings.NewReader(""), &closed}, nil
		})
		r, err := src.open(ctx, system.None)
		if err != nil {
			t.Fatal(err)
		}
		if err := r.Close(); !errors.Is(err, fs.ErrClosed) {
			t.Fatalf("Close = %v, want the reader's error", err)
		}
		if n := closed.Load(); n != 1 {
			t.Fatalf("the reader closed %d times", n)
		}
	}
}

// closing counts its closes, whose error is fs.ErrClosed.
type closing struct {
	io.Reader
	n *atomic.Int32
}

func (c closing) Close() error {
	c.n.Add(1)
	return fs.ErrClosed
}
