package device

import (
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/kuronosu/tela/internal/audio/pcm"
)

// Fake is a driver for tests whose time only passes in [Fake.Advance]. It has
// a speaker ("speakers", stereo) and a microphone ("microphone", mono), both
// of 48 kHz, and what its streams play is kept for the test ([FakeStream]).
//
// Process runs only inside Advance, on its goroutine, in blocks of 10 ms (or
// of the latency, if it is shorter): as many as fill the latency at the start
// and after a flush, then one each time a block has been heard. The same
// steps give the same calls, and so does the same time in other steps.
//
// It is a [Pacer] too: the functions of AfterFunc run inside Advance, on its
// goroutine, at their time, after the Process calls due then.
//
// The other methods are safe from any goroutine, with Advance running too.
// Failed and the functions of Watch run on the goroutine that caused them:
// that of RemoveDevice, AddDevice or SetDefault.
type Fake struct {
	step sync.Mutex // held by Advance

	mu        sync.Mutex
	now       time.Time
	latency   time.Duration
	devices   []Info
	streams   []*FakeStream
	watchers  []*fakeWatcher
	denied    bool
	stalled   time.Time // the devices stand still until then
	late      time.Time // Process does not run until then
	closed    bool
	callbacks []func() // to run once mu is free
	opened    []*FakeStream
	keep      time.Duration
	feed      []float32 // for the first input
	processed func()
	timers    []*fakeTimer // of AfterFunc, in the order they were made
}

type fakeTimer struct {
	at time.Time
	f  func()
}

type fakeWatcher struct {
	mu      sync.Mutex
	stopped bool
	changed func()
}

// NewFake returns a fake driver with a latency of 20 ms.
func NewFake() *Fake {
	return &Fake{
		now:     time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC),
		latency: 20 * time.Millisecond,
		devices: []Info{
			{ID: "speakers", Name: "Speakers", Default: true, Format: pcm.Format{Rate: 48000, Channels: 2}},
			{ID: "microphone", Name: "Microphone", Input: true, Default: true, Format: pcm.Format{Rate: 48000, Channels: 1}},
		},
	}
}

// unlock frees mu and runs the app's functions that were due.
func (f *Fake) unlock() {
	calls := f.callbacks
	f.callbacks = nil
	f.mu.Unlock()
	for _, c := range calls {
		c()
	}
}

// ---- What the test does ----

// Now is the time of the fake, which [Stream].Position tells too.
func (f *Fake) Now() time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.now
}

// Advance passes time: the devices play and capture for d, and Process runs
// where it is due, streams in the order they were opened. Advance(0) runs
// what is due now.
func (f *Fake) Advance(d time.Duration) {
	f.step.Lock()
	defer f.step.Unlock()
	f.mu.Lock()
	end := f.now.Add(max(d, 0))
	for {
		// Everything due now, and then the first moment something else is.
		next, ran := end, false
		for _, s := range slices.Clone(f.streams) {
			for n := s.due(); n > 0; n = s.due() {
				s.call(n)
				ran = true
			}
		}
		if ran {
			continue // it may have opened or started another
		}
		if t := f.dueTimer(); t != nil {
			fn := f.processed
			f.mu.Unlock()
			t.f()
			if fn != nil {
				fn()
			}
			f.mu.Lock()
			continue
		}
		for _, t := range f.timers {
			if t.at.Before(next) {
				next = t.at
			}
		}
		for _, s := range f.streams {
			if at, ok := s.next(); ok && at.Before(next) {
				next = at
			}
		}
		for _, t := range []time.Time{f.stalled, f.late} {
			if t.After(f.now) && t.Before(next) {
				next = t
			}
		}
		if !next.After(f.now) {
			f.unlock()
			return
		}
		for _, s := range f.streams {
			s.pass(next)
		}
		f.now = next
	}
}

// dueTimer takes the first timer that is due away, nil if none. f.mu is held.
func (f *Fake) dueTimer() *fakeTimer {
	first := -1
	for i, t := range f.timers {
		if !t.at.After(f.now) && (first < 0 || t.at.Before(f.timers[first].at)) {
			first = i
		}
	}
	if first < 0 {
		return nil
	}
	t := f.timers[first]
	f.timers = slices.Delete(f.timers, first, first+1)
	return t
}

// AfterFunc implements [Pacer]: fn runs inside the Advance that passes d, on
// its goroutine, and then the function of Processed. Of two that are due at
// once, the one made first runs first.
func (f *Fake) AfterFunc(d time.Duration, fn func()) (stop func() bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	t := &fakeTimer{at: f.now.Add(max(d, 0)), f: fn}
	f.timers = append(f.timers, t)
	return func() bool {
		f.mu.Lock()
		defer f.mu.Unlock()
		i := slices.Index(f.timers, t)
		if i < 0 {
			return false
		}
		f.timers = slices.Delete(f.timers, i, i+1)
		return true
	}
}

// SetLatency sets the latency of the streams opened after it, whatever they
// ask for.
func (f *Fake) SetLatency(d time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.latency = d
}

// Stall makes the devices stand still for the next d: nothing is heard or
// captured, and the positions hold.
func (f *Fake) Stall(d time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stalled = f.now.Add(d)
}

// Late keeps Process from running for the next d, as a busy machine does: a
// stream that runs dry meanwhile plays silence and counts an underrun.
func (f *Fake) Late(d time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.late = f.now.Add(d)
}

// Keep limits what Heard returns to the last d of each stream, or a little
// more; 0 is all of it.
func (f *Fake) Keep(d time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.keep = d
}

// Processed sets a function that Advance calls after each Process and each
// function of AfterFunc, on its goroutine: it waits for what the Process woke, so that nothing it does
// depends on how fast the goroutines run. It may call the streams' methods.
func (f *Fake) Processed(fn func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.processed = fn
}

// Feed gives samples to the open inputs, as [FakeStream.Feed], or if there is
// none to the next one that opens.
func (f *Fake) Feed(samples []float32) {
	f.mu.Lock()
	defer f.mu.Unlock()
	open := false
	for _, s := range f.streams {
		if s.input {
			s.feed = append(s.feed, samples...)
			open = true
		}
	}
	if !open {
		f.feed = append(f.feed, samples...)
	}
}

// Deny makes OpenInput fail with ErrPermission, or not any more.
func (f *Fake) Deny(yes bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.denied = yes
}

// AddDevice plugs a device in. One with Default set becomes the default.
func (f *Fake) AddDevice(i Info) {
	f.mu.Lock()
	defer f.unlock()
	first := f.byDefault(i.Input) == nil
	makeDefault := i.Default || first
	i.Default = false
	f.devices = append(f.devices, i)
	if makeDefault {
		f.setDefault(i.ID)
	}
	f.tell()
}

// RemoveDevice unplugs a device: its streams move to the default one, or
// fail with ErrNoDevice if there is none.
func (f *Fake) RemoveDevice(id string) {
	f.mu.Lock()
	defer f.unlock()
	i := slices.IndexFunc(f.devices, func(d Info) bool { return d.ID == id })
	if i < 0 {
		return
	}
	gone := f.devices[i]
	f.devices = slices.Delete(f.devices, i, i+1)
	if gone.Default {
		for _, d := range f.devices {
			if d.Input == gone.Input {
				f.setDefault(d.ID)
				break
			}
		}
	}
	to := f.byDefault(gone.Input)
	for _, s := range slices.Clone(f.streams) {
		switch {
		case s.device != id:
		case to != nil:
			s.move(to.ID)
		default:
			s.end(fmt.Errorf("%w: the last one went away", ErrNoDevice))
			if s.cfg.Failed != nil {
				err := s.err
				f.callbacks = append(f.callbacks, func() { s.cfg.Failed(err) })
			}
		}
	}
	f.tell()
}

// Yield pauses what the user started, as a phone does when its headphones go
// away (Config.Yields).
func (f *Fake) Yield() {
	f.mu.Lock()
	defer f.unlock()
	for _, s := range slices.Clone(f.streams) {
		if s.cfg.Yields && s.running {
			s.end(ErrYielded)
			if s.cfg.Failed != nil {
				f.callbacks = append(f.callbacks, func() { s.cfg.Failed(ErrYielded) })
			}
		}
	}
}

// SetDefault makes a device the default one: the streams that name none move
// to it.
func (f *Fake) SetDefault(id string) {
	f.mu.Lock()
	defer f.unlock()
	f.setDefault(id)
	f.tell()
}

func (f *Fake) setDefault(id string) {
	d := f.device(id)
	if d == nil {
		panic(fmt.Sprintf("device.Fake has no device %q", id))
	}
	for i := range f.devices {
		if f.devices[i].Input == d.Input {
			f.devices[i].Default = f.devices[i].ID == id
		}
	}
	for _, s := range f.streams {
		if s.cfg.Device == "" && s.input == d.Input && s.device != id {
			s.move(id)
		}
	}
}

func (f *Fake) device(id string) *Info {
	for i := range f.devices {
		if f.devices[i].ID == id {
			return &f.devices[i]
		}
	}
	return nil
}

func (f *Fake) byDefault(input bool) *Info {
	for i := range f.devices {
		if f.devices[i].Input == input && f.devices[i].Default {
			return &f.devices[i]
		}
	}
	return nil
}

// tell queues the calls of the watchers.
func (f *Fake) tell() {
	for _, w := range f.watchers {
		f.callbacks = append(f.callbacks, func() {
			w.mu.Lock()
			defer w.mu.Unlock()
			if !w.stopped {
				w.changed()
			}
		})
	}
}

// Streams returns the open streams, in the order they were opened.
func (f *Fake) Streams() []*FakeStream {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.streams)
}

// Opened returns every stream that was opened, the closed ones included.
func (f *Fake) Opened() []*FakeStream {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.opened)
}

// ---- Driver ----

// Name implements [Driver].
func (f *Fake) Name() string { return "fake" }

// OpenOutput implements [Driver]. The stream is a *[FakeStream].
func (f *Fake) OpenOutput(c Config) (Stream, error) { return f.open(c, false) }

// OpenInput implements [Driver]. The stream is a *[FakeStream], which
// captures silence but for what [FakeStream.Feed] gives it.
func (f *Fake) OpenInput(c Config) (Stream, error) { return f.open(c, true) }

func (f *Fake) open(c Config, input bool) (Stream, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closed {
		return nil, ErrClosed
	}
	if input && f.denied {
		return nil, ErrPermission
	}
	d := f.byDefault(input)
	if c.Device != "" {
		d = f.device(c.Device)
		if d == nil || d.Input != input {
			return nil, fmt.Errorf("%w %q", ErrNoDevice, c.Device)
		}
	}
	if d == nil {
		return nil, ErrNoDevice
	}
	format, err := c.Resolve(d.Format)
	if err != nil {
		return nil, err
	}
	s := &FakeStream{f: f, cfg: c, input: input, device: d.ID, format: format, latency: f.latency}
	s.block = max(format.Frames(min(f.latency, 10*time.Millisecond)), 1)
	s.buffer = max(format.Frames(f.latency), s.block)
	f.streams = append(f.streams, s)
	f.opened = append(f.opened, s)
	if input {
		s.feed, f.feed = f.feed, nil
	}
	return s, nil
}

// Devices implements [Driver].
func (f *Fake) Devices() ([]Info, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closed {
		return nil, ErrClosed
	}
	var first, rest []Info
	for _, d := range f.devices {
		if d.Default {
			first = append(first, d)
		} else {
			rest = append(rest, d)
		}
	}
	return append(first, rest...), nil
}

// Watch implements [Driver].
func (f *Fake) Watch(changed func()) (stop func(), err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closed {
		return nil, ErrClosed
	}
	w := &fakeWatcher{changed: changed}
	f.watchers = append(f.watchers, w)
	return func() {
		f.mu.Lock()
		f.watchers = slices.DeleteFunc(f.watchers, func(x *fakeWatcher) bool { return x == w })
		f.mu.Unlock()
		w.mu.Lock()
		w.stopped = true
		w.mu.Unlock()
	}, nil
}

// Close implements [Driver].
func (f *Fake) Close() error {
	f.mu.Lock()
	f.closed = true
	f.watchers = nil
	f.mu.Unlock()
	for _, s := range f.Streams() {
		s.Close()
	}
	return nil
}

// FakeStream is a stream of a [Fake]. Its position is exact, and the same as
// the number of frames in Heard but for what a flush dropped and the silence
// of underruns.
type FakeStream struct {
	f       *Fake
	cfg     Config
	input   bool
	format  pcm.Format
	latency time.Duration
	block   int64 // frames of a call of Process
	buffer  int64 // frames that the latency holds

	calling sync.Mutex // held while Process runs

	// The fields below are guarded by f.mu.
	device      string
	running     bool
	closed      bool
	err         error
	stats       Stats
	dry         bool
	given, done int64 // frames given by Process (or to it), and heard (or captured)
	// After the frame jumpFrom comes the frame jumpTo, after a Cut.
	jumping          bool
	jumpFrom, jumpTo int64
	told             bool // the device told a position
	since            time.Time
	run              int64     // frames passed since since
	buffered, kept   []float32 // an output's samples to hear, and those heard
	feed             []float32 // an input's samples to capture
	gen              int
}

// Config is what the stream was opened with.
func (s *FakeStream) Config() Config { return s.cfg }

// Input tells a capture from an output.
func (s *FakeStream) Input() bool { return s.input }

// Device is the ID of the device that the stream is on now.
func (s *FakeStream) Device() string {
	s.f.mu.Lock()
	defer s.f.mu.Unlock()
	return s.device
}

// Closed tells whether the stream is closed, or ended by itself.
func (s *FakeStream) Closed() bool {
	s.f.mu.Lock()
	defer s.f.mu.Unlock()
	return s.err != nil
}

// Running tells whether the stream is started.
func (s *FakeStream) Running() bool {
	s.f.mu.Lock()
	defer s.f.mu.Unlock()
	return s.running
}

// Heard returns every sample that an output played since it was opened, the
// silence of its underruns included, but for [Fake.Keep].
func (s *FakeStream) Heard() []float32 {
	s.f.mu.Lock()
	defer s.f.mu.Unlock()
	return slices.Clone(s.kept)
}

// Feed gives samples, in the stream's format, for an input to capture as the
// time passes, after those it was given before. It captures silence when it
// has none left.
func (s *FakeStream) Feed(samples []float32) {
	s.f.mu.Lock()
	defer s.f.mu.Unlock()
	s.feed = append(s.feed, samples...)
}

// due is how many frames Process should get or give now. f.mu is held, here
// and below.
func (s *FakeStream) due() int64 {
	if !s.running || s.f.now.Before(s.f.late) {
		return 0
	}
	if s.input {
		if s.done-s.given >= s.buffer {
			return s.block
		}
		return 0
	}
	if free := s.buffer - s.queued(); free >= s.block {
		return s.block
	}
	return 0
}

// queued is how many frames an output has to play.
func (s *FakeStream) queued() int64 { return int64(len(s.buffered) / s.format.Channels) }

// call runs Process for n frames.
func (s *FakeStream) call(n int64) {
	b := make([]float32, n*int64(s.format.Channels))
	if s.input {
		copy(b, s.buffered)
		s.buffered = s.buffered[len(b):]
	}
	gen := s.gen
	s.f.mu.Unlock()
	s.calling.Lock()
	// Stopped or flushed since it was due? Then it does not run.
	s.f.mu.Lock()
	ok := s.running && s.gen == gen
	s.f.mu.Unlock()
	if ok {
		s.cfg.Process(b)
	}
	s.calling.Unlock()
	s.f.mu.Lock()
	flushed := s.gen != gen
	switch {
	case s.input && flushed: // what it captured is forgotten
	case s.input && ok:
		s.given += n
	case s.input:
		s.buffered = append(b, s.buffered...)
	case ok:
		s.given += n
		s.told = true
		s.dry = false
		if flushed {
			s.done = s.given
		} else {
			s.buffered = append(s.buffered, b...)
		}
	}
	if fn := s.f.processed; ok && fn != nil {
		s.f.mu.Unlock()
		fn()
		s.f.mu.Lock()
	}
}

// next is when the stream needs something again.
func (s *FakeStream) next() (time.Time, bool) {
	if !s.running {
		return time.Time{}, false
	}
	var frames int64 // to pass until then
	if s.input {
		frames = s.buffer - (s.done - s.given)
	} else {
		left := s.queued()
		frames = left - (s.buffer - s.block)
		if frames <= 0 {
			frames = left // late: until it runs dry
		}
	}
	if frames <= 0 {
		return time.Time{}, false
	}
	if s.f.stalled.After(s.f.now) {
		return time.Time{}, false // looked at again when it ends
	}
	// The first moment by which so many frames have passed.
	n := s.run + frames
	at := s.format.Duration(n)
	if s.format.Frames(at) < n {
		at++
	}
	return s.since.Add(at), true
}

// pass plays or captures until the time t, at most the next event's.
func (s *FakeStream) pass(t time.Time) {
	if !s.running {
		return
	}
	if s.f.now.Before(s.f.stalled) {
		s.since, s.run = t, 0
		return
	}
	total := s.format.Frames(t.Sub(s.since))
	n := total - s.run
	s.run = total
	ch := int64(s.format.Channels)
	if s.input {
		b := make([]float32, n*ch)
		s.feed = s.feed[copy(b, s.feed):]
		s.buffered = append(s.buffered, b...)
		s.done += n
		s.told = true
		// It keeps a second; the oldest samples are lost after it.
		lost := s.done - s.given - s.buffer - s.format.Frames(time.Second)
		if lost > 0 {
			s.buffered = s.buffered[lost*ch:]
			s.given += lost
			if !s.dry {
				s.stats.Underruns++
			}
		}
		s.dry = lost > 0
		return
	}
	k := min(n, s.queued())
	s.kept = append(s.kept, s.buffered[:k*ch]...)
	s.buffered = s.buffered[k*ch:]
	s.done += k
	if s.jumping && s.done >= s.jumpFrom {
		s.done += s.jumpTo - s.jumpFrom
		s.jumping = false
	}
	if k < n && s.told {
		s.kept = append(s.kept, make([]float32, (n-k)*ch)...)
		if !s.dry {
			s.dry = true
			s.stats.Underruns++
		}
	}
	if keep := int(s.format.Frames(s.f.keep) * ch); keep > 0 && len(s.kept) > 2*keep {
		s.kept = append([]float32(nil), s.kept[len(s.kept)-keep:]...)
	}
}

func (s *FakeStream) move(id string) {
	s.device = id
	s.stats.Moves++
}

func (s *FakeStream) end(err error) {
	s.running, s.err = false, err
	s.buffered = nil
	s.f.streams = slices.DeleteFunc(s.f.streams, func(x *FakeStream) bool { return x == s })
}

// ---- Stream ----

// Format implements [Stream].
func (s *FakeStream) Format() pcm.Format { return s.format }

// Start implements [Stream]. Process runs first in the next Advance.
func (s *FakeStream) Start() error {
	s.f.mu.Lock()
	defer s.f.mu.Unlock()
	if s.err == nil && !s.running {
		s.running = true
		s.since, s.run = s.f.now, 0
	}
	return s.err
}

// Stop implements [Stream].
func (s *FakeStream) Stop() error {
	s.f.mu.Lock()
	s.running = false
	err := s.err
	s.f.mu.Unlock()
	s.wait()
	return err
}

// wait waits for a Process under way.
func (s *FakeStream) wait() {
	s.calling.Lock()
	defer s.calling.Unlock()
}

// Flush implements [Stream].
func (s *FakeStream) Flush() error {
	s.f.mu.Lock()
	defer s.f.mu.Unlock()
	if s.err != nil {
		return s.err
	}
	s.gen++
	s.buffered = nil
	s.jumping = false
	if s.input {
		s.given = s.done
	} else {
		s.done = s.given
	}
	return nil
}

// fakeCut is how far ahead of the speaker a Cut is.
const fakeCut = 5 * time.Millisecond

// Cut implements [Cutter]: what is heard changes 5 ms later.
func (s *FakeStream) Cut(change func(frame int64)) {
	s.calling.Lock()
	defer s.calling.Unlock()
	s.f.mu.Lock()
	if !s.running || s.input {
		s.f.mu.Unlock()
		return
	}
	from := min(s.done+s.format.Frames(fakeCut), s.given)
	if s.jumping {
		from = s.jumpTo // no nearer than the last one
	} else if from < s.given {
		s.jumping, s.jumpFrom = true, from
	}
	s.jumpTo = s.given
	s.buffered = s.buffered[:len(s.buffered)-int(s.given-from)*s.format.Channels]
	s.gen++
	s.f.mu.Unlock()
	change(from)
}

// Position implements [Stream]. The time is that of the fake.
func (s *FakeStream) Position() (frame int64, at time.Time, ok bool) {
	s.f.mu.Lock()
	defer s.f.mu.Unlock()
	return s.done, s.f.now, s.told
}

// Latency implements [Stream].
func (s *FakeStream) Latency() time.Duration { return s.latency }

// Stats implements [Stream].
func (s *FakeStream) Stats() Stats {
	s.f.mu.Lock()
	defer s.f.mu.Unlock()
	return s.stats
}

// Close implements [Stream].
func (s *FakeStream) Close() error {
	s.f.mu.Lock()
	if !s.closed {
		s.closed = true
		s.end(ErrClosed)
	}
	s.f.mu.Unlock()
	s.wait()
	return nil
}

var (
	_ Driver = (*Fake)(nil)
	_ Stream = (*FakeStream)(nil)
	_ Cutter = (*FakeStream)(nil)
)
