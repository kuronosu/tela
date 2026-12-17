package wasapi

import (
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/kuronosu/tela/internal/audio/device"
	"github.com/kuronosu/tela/internal/audio/pcm"
)

// maxBlock is the most frames of a call of Process.
const maxBlock = 4096

// stream is an output or an input. Its locks, in the order they are taken:
//
//   - calling is held while Process runs, so that Stop and Close can wait for
//     it. They wait for nothing else.
//   - mu guards what the methods and the thread share, for moments only: the
//     system's events and Position take it.
//
// What is under "the thread's" has no lock: it belongs to the thread, which
// runs from a Start to a Stop, and between two of them to nobody.
type stream struct {
	d               *Driver
	cfg             device.Config
	input, loopback bool
	format          pcm.Format

	calling sync.Mutex

	mu sync.Mutex
	// want tells that the stream should run, working that its thread does.
	want, working bool
	closed        bool
	err           error // why it ended
	bell          bell  // nil once released
	// flush asks the thread to drop the buffer, and gen changes when it has
	// to drop what a Process under way gives.
	flush bool
	gen   uint32
	// look asks the thread to see whether the default device is another.
	look bool
	// since is the last Start: what the device says of before it is old.
	since time.Time
	// given is the frames of Process, dropped ones included, but for those that
	// a Cut took back, which are taken: the device never knew of them. cut is the
	// function of a Cut that the thread has to do.
	given, taken int64
	cut          func(frame int64)

	clock   device.Clock
	latency time.Duration
	stats   device.Stats

	// The thread's.
	ep      endpoint // nil while the stream is on no device
	on      about
	astray  bool          // its own device went away
	ask     time.Duration // the latency asked of the device
	target  int64         // the frames an output keeps waiting
	depth   int64         // and how many of them in the device's buffer
	raised  int64         // the periods that depth has gone up by
	held    queue         // the others
	started bool
	placed  bool // it told its position since it started
	// base is the frame that the endpoint's first one was.
	base int64
	// primed is set while a lack of samples is an underrun: for an output,
	// when it finds none lasts after from. woke is when the last wait ended.
	primed bool
	from   time.Time
	lasts  time.Duration
	woke   time.Time
	buf    []float32
	lostAt time.Time // when it lost its device, zero while it has one
	tries  int       // since then
}

// newStream opens a stream, stopped.
func newStream(d *Driver, cfg device.Config, input, loopback bool) (*stream, error) {
	s := &stream{d: d, cfg: cfg, input: input, loopback: loopback, ask: min(cfg.Latency, maxLatency)}
	if s.ask <= 0 {
		s.ask = lowLatency
	}
	b, err := d.sys.newBell()
	if err != nil {
		return nil, err
	}
	s.bell = b
	ep, err := d.sys.open(s.request(cfg.Device))
	if err != nil {
		b.close()
		err = explain(err, input)
		if cfg.Device != "" && errors.Is(err, device.ErrNoDevice) {
			return nil, fmt.Errorf("%w (%q)", err, cfg.Device)
		}
		return nil, err
	}
	s.format = ep.about().format
	s.clock = device.NewClock(s.format.Rate)
	if !input {
		s.buf = make([]float32, maxBlock*s.format.Channels)
	}
	s.settle(ep)
	if err := d.listen(); err != nil {
		ep.close()
		b.close()
		return nil, err
	}
	return s, nil
}

func (s *stream) request(id string) request {
	app := s.cfg.App
	if app == "" {
		app = s.d.app
	}
	format := s.cfg.Resolve
	if s.format.Rate != 0 {
		format = func(pcm.Format) (pcm.Format, error) { return s.format, nil }
	}
	return request{
		device: id, app: app, input: s.input, loopback: s.loopback,
		format: format, ask: s.ask, grows: s.cfg.Latency <= 0, bell: s.bell,
	}
}

// settle installs an endpoint.
func (s *stream) settle(ep endpoint) {
	s.ep, s.on = ep, ep.about()
	s.started, s.primed = false, false
	s.resize()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.flush {
		s.held.clear()
	}
	s.base = s.given - s.held.frames(s.format)
	s.flush = false
}

// resize sets what depends on the latency asked for.
func (s *stream) resize() {
	asked := s.format.Frames(s.ask)
	s.target = fill(asked, s.on.period, s.on.buffer)
	if s.input {
		// It captures without its Process having to answer in time.
		s.target = max(min(asked, s.on.buffer/2), s.on.period)
	}
	s.dig()
	// Two periods may be more than was asked for: growing starts there.
	s.ask = max(s.ask, s.format.Duration(s.target))
	s.mu.Lock()
	s.latency = s.format.Duration(s.target) + s.on.latency
	s.mu.Unlock()
}

// dig sets how much of what waits the device has: all, but for a stream that is
// cut, where it is what a cut cannot take back.
func (s *stream) dig() {
	s.depth = s.target
	if s.cfg.Cuts && !s.input {
		s.depth = min(s.target, (cutPeriods+s.raised)*s.on.period)
	}
}

// ---- The thread ----

// run is the thread: it lives while the stream should run. wake starts it.
func (s *stream) run() {
	var err error
	s.d.sys.work(func() { err = s.loop() })
	s.d.users.Done()
	if err != nil && s.cfg.Failed != nil {
		s.cfg.Failed(err)
	}
}

// loop serves the stream until it is stopped or closed, or ends by itself with
// the error it returns. What it leaves belongs to the next thread.
func (s *stream) loop() error {
	s.lostAt, s.tries = time.Time{}, 0
	for {
		s.mu.Lock()
		if s.closed {
			s.mu.Unlock()
			s.release()
			return nil
		}
		if !s.want {
			s.mu.Unlock()
			s.halt()
			s.mu.Lock()
			if !s.want && !s.closed {
				s.working = false
				s.mu.Unlock()
				return nil
			}
			s.mu.Unlock()
			continue
		}
		flush, look, cut := s.flush, s.look, s.cut != nil
		s.flush, s.look = false, false
		s.mu.Unlock()
		if flush {
			s.held.clear()
		}
		if cut {
			s.takeBack() // before it looks for a device, which may take long
		}
		if look {
			s.follow()
		}
		if s.ep == nil {
			if err := s.reopen(); err != nil {
				if s.fail(err) {
					return err
				}
				continue
			}
			if s.ep == nil {
				continue // not yet
			}
			flush = false
		}
		err := error(nil)
		if flush {
			err = s.empty()
		}
		if err == nil {
			err = s.turn()
		}
		if err != nil {
			s.lose()
			err = lastGone(explain(err, s.input))
			if s.d.sys.now().Sub(s.lostAt) >= patience && s.fail(err) {
				return err
			}
		}
	}
}

// turn serves the device once and waits until it needs it again.
func (s *stream) turn() error {
	var err error
	if s.input {
		err = s.take()
	} else {
		err = s.feed()
	}
	if err != nil || s.ep == nil {
		return err
	}
	if _, ok := s.wanted(); !ok {
		return nil // what it has must not be heard
	}
	if !s.started {
		if err := s.ep.start(); err != nil {
			return err
		}
		s.started = true
		s.from = s.d.sys.now() // it may have taken long
	}
	s.lostAt, s.tries = time.Time{}, 0
	limit := s.format.Duration(s.depth) + 2*minNap // a device whose event is lost
	s.ep.wait(nap(s.format, s.input, s.depth, s.on.period), limit)
	s.woke = s.d.sys.now()
	return nil
}

// halt stops the device, which keeps its buffer.
func (s *stream) halt() {
	if s.started {
		s.ep.stop() // it fails with the device, and then the next use does
		s.started = false
	}
	s.placed = false
	s.primed = false
}

// empty drops the buffer of the device.
func (s *stream) empty() error {
	s.halt()
	dropped, err := s.ep.queued()
	if err == nil {
		err = s.ep.reset()
	}
	s.mu.Lock()
	if s.input {
		s.given += dropped
	}
	s.base = s.given
	s.mu.Unlock()
	return err
}

// process runs the function on samples. calling is held.
func (s *stream) process(b []float32) {
	for len(b) > 0 {
		n := min(len(b), maxBlock*s.format.Channels)
		s.cfg.Process(b[:n])
		b = b[n:]
	}
}

// wanted tells whether Process can run, and the generation of what it gives.
func (s *stream) wanted() (gen uint32, ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.gen, s.want && !s.flush && !s.closed
}

// takeBack does a Cut: the device keeps what it has, and what is held for it
// will not be heard.
func (s *stream) takeBack() {
	s.calling.Lock()
	defer s.calling.Unlock()
	s.mu.Lock()
	change := s.cut
	if change == nil || !s.want || s.flush || s.closed {
		s.mu.Unlock()
		return // it was stopped, or the loop does it after the flush
	}
	s.cut = nil
	n := s.held.frames(s.format)
	s.given -= n
	frame := s.given + s.taken
	s.taken += n
	s.clock.Cut(s.given, n)
	s.mu.Unlock()
	s.held.clear()
	change(frame)
}

// feed gives the device what it lacks of its depth, and has Process fill what
// waits behind. A stream whose device does not have it all lets it go down to
// half: it wakes for the device each period, and Process needs not.
func (s *stream) feed() error {
	least := s.target
	if s.depth < s.target {
		least = min(s.target, max(s.target/2, s.depth+s.on.period))
	}
	queued, err := s.left()
	tell := !s.placed
	for err == nil && s.ep != nil {
		if room := s.depth - queued; room > 0 && s.held.n > 0 {
			b := s.held.next(int(room) * s.format.Channels)
			if err := s.ep.write(b); err != nil {
				return err
			}
			queued += int64(len(b) / s.format.Channels)
			s.held.drop(len(b))
			s.lastsFor(queued)
			continue
		}
		waits := queued + s.held.frames(s.format)
		if waits >= least {
			break
		}
		n := min(s.target-waits, maxBlock)
		b := s.buf[:int(n)*s.format.Channels]
		clear(b)
		s.calling.Lock()
		gen, ok := s.wanted()
		if ok {
			s.process(b)
		}
		s.calling.Unlock()
		if !ok {
			return nil // the loop sees why
		}
		s.mu.Lock()
		s.given += n
		ok = s.gen == gen
		if ok {
			s.clock.Limit(s.given)
		} else {
			s.clock.Jump(s.given, s.d.sys.now())
		}
		s.mu.Unlock()
		if !ok {
			return nil
		}
		s.held.push(b)
		tell = true
		queued, err = s.left() // Process may have taken its time
	}
	if err != nil || s.ep == nil || !tell {
		return err
	}
	return s.report()
}

// lastsFor sets how long the samples in the buffer will do. The engine takes a
// period at a time and then signals, so an empty buffer is no underrun until
// the next time it comes: one period after it took the last samples, which it
// does one after the other from its last signal on. When that is not known,
// or long ago, the next one may be a whole period away.
func (s *stream) lastsFor(queued int64) {
	period := s.format.Duration(s.on.period)
	s.primed = true
	s.from = s.d.sys.now()
	if s.started && s.from.Sub(s.woke) < period/2 {
		s.from = s.woke
	}
	s.lasts = time.Duration((queued+s.on.period-1)/s.on.period+1)*period + period/16
}

// left is how many frames an output has in its buffer. None, for longer than
// the last ones lasted, is an underrun.
func (s *stream) left() (int64, error) {
	queued, err := s.ep.queued()
	if err == nil && s.primed && queued == 0 && s.d.sys.now().Sub(s.from) > s.lasts {
		s.primed = false
		s.late()
	}
	return queued, err
}

// report takes the position of an output whose buffer is full.
func (s *stream) report() error {
	if !s.started {
		return nil
	}
	heard, at, err := s.ep.heard()
	if err != nil || heard <= 0 {
		return err
	}
	now := s.d.sys.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.want || s.flush || at.Before(s.since) {
		return nil
	}
	s.placed = true
	frame := min(s.base+heard, s.given)
	s.clock.Report(frame, at, true)
	// What a Process now gives comes after all that waits.
	if queued := s.format.Duration(s.given-frame) - now.Sub(at); queued > 0 {
		s.latency += (queued - s.latency) / 8
	}
	return nil
}

// late counts an underrun, gives the device more of what waits, and asks for more
// latency if the app left that to the driver. The stream is on no device after it
// if it has to open it again.
func (s *stream) late() {
	s.mu.Lock()
	s.stats.Underruns++
	s.mu.Unlock()
	if s.depth < s.target {
		s.raised++
		s.dig()
	}
	if s.cfg.Latency > 0 || s.ask >= lowLatencyMax {
		return
	}
	s.ask = min(s.ask*3/2, lowLatencyMax)
	if s.format.Frames(s.ask) <= s.on.buffer {
		s.resize()
		return
	}
	// The buffer of a low-latency period is as large as Windows says.
	s.leave()
}

// take gives Process what an input captured.
func (s *stream) take() error {
	for first := true; s.started; first = false {
		s.calling.Lock()
		if _, ok := s.wanted(); !ok {
			s.calling.Unlock()
			return nil
		}
		b, c, err := s.ep.read(s.buf)
		if err != nil || len(b) == 0 {
			s.calling.Unlock()
			return err
		}
		s.buf = b[:cap(b)]
		now := s.d.sys.now()
		s.mu.Lock()
		// What was captured before a pause does not tell where it is now.
		fresh := c.at.IsZero() || !c.at.Before(s.since)
		if !c.at.IsZero() {
			s.clock.Report(s.given, c.at, fresh)
			if waited := now.Sub(c.at); first && fresh && waited > 0 {
				s.latency += (waited - s.latency) / 8
			}
		}
		// The first samples after a start come after missing ones.
		missed := c.missed && s.primed
		s.primed = fresh
		s.given += int64(len(b) / s.format.Channels)
		s.mu.Unlock()
		s.process(b)
		s.calling.Unlock()
		if missed {
			if s.late(); s.ep == nil {
				return nil
			}
		}
	}
	return nil
}

// ---- Going from a device to another ----

// follows tells whether the stream goes where the default device is.
func (s *stream) follows() bool { return s.cfg.Device == "" || s.astray }

// follow leaves the device if it is not the default one any more.
func (s *stream) follow() {
	if s.ep == nil || !s.follows() {
		return
	}
	id, err := s.d.sys.defaultID(s.input && !s.loopback)
	if err == nil && id != s.on.id {
		s.leave()
	}
}

// leave closes the endpoint.
func (s *stream) leave() {
	s.halt()
	s.ep.close()
	s.ep = nil
	s.mu.Lock()
	s.clock.Hold(s.d.sys.now())
	s.mu.Unlock()
}

// lose leaves a device that gave an error.
func (s *stream) lose() {
	s.leave()
	if s.lostAt.IsZero() {
		s.lostAt = s.d.sys.now()
	}
}

// reopen looks for a device. An error ends the stream; with none, ep may be
// nil still.
func (s *stream) reopen() error {
	if s.tries > 0 {
		s.bell.wait(min(10*time.Millisecond<<min(s.tries, 6), 500*time.Millisecond))
		if _, ok := s.wanted(); !ok {
			return s.unflush()
		}
	}
	s.tries++
	name := s.cfg.Device
	if s.astray {
		name = ""
	}
	last := s.on.id
	ep, err := s.d.sys.open(s.request(name))
	if err != nil {
		err = explain(err, s.input)
		now := s.d.sys.now()
		if s.lostAt.IsZero() {
			s.lostAt = now
		}
		switch {
		case errors.Is(err, device.ErrPermission):
			return err
		case name != "" && errors.Is(err, device.ErrNoDevice):
			s.astray = true
			s.tries = 0
		case now.Sub(s.lostAt) >= patience:
			return lastGone(err)
		}
		return nil
	}
	s.mu.Lock()
	if !s.input {
		// What was held for the old device plays on this one.
		s.clock.Jump(s.given-s.held.frames(s.format), s.d.sys.now())
	}
	if ep.about().id != last {
		s.stats.Moves++
	}
	s.mu.Unlock()
	s.settle(ep)
	return nil
}

// unflush forgets a flush: there is nothing to drop on no device.
func (s *stream) unflush() error {
	s.mu.Lock()
	if s.flush {
		s.held.clear()
	}
	s.flush = false
	s.mu.Unlock()
	return nil
}

// fail ends the stream with err. It is false if it was closed meanwhile.
func (s *stream) fail(err error) bool {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return false
	}
	s.err = err
	s.want = false
	s.clock.Hold(s.d.sys.now())
	s.mu.Unlock()
	s.release()
	s.d.forget(s)
	return true
}

// release lets go of the system's side. Nobody has the stream any more but for
// its state.
func (s *stream) release() {
	if s.ep != nil {
		s.halt()
		s.ep.close()
		s.ep = nil
	}
	s.mu.Lock()
	b := s.bell
	s.bell = nil
	s.mu.Unlock()
	b.close()
	s.d.unlisten()
	s.d.users.Done()
}

// ---- What the system says ----

func (s *stream) changed(c change) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if c.input && s.input && !s.loopback || c.output && (!s.input || s.loopback) {
		s.look = true
	}
	// A device that went away does not signal any more.
	s.wake()
}

// wake makes the thread look at the state. mu is held.
func (s *stream) wake() {
	if s.working && s.bell != nil {
		s.bell.ring()
	}
}

// ---- device.Stream ----

func (s *stream) Format() pcm.Format { return s.format }

// check tells whether the stream can still be used. mu is held.
func (s *stream) check() error {
	if s.closed {
		return device.ErrClosed
	}
	return s.err
}

func (s *stream) Start() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.check(); err != nil || s.want {
		return err
	}
	s.want = true
	s.since = s.d.sys.now()
	if s.working {
		s.wake()
		return nil
	}
	s.working = true
	s.d.users.Add(1) // the stream is one too, so it is not zero
	go s.run()
	return nil
}

func (s *stream) Stop() error {
	s.mu.Lock()
	err := s.check()
	if err == nil && s.want {
		s.want = false
		s.cut = nil
		s.clock.Hold(s.d.sys.now())
		s.wake()
	}
	s.mu.Unlock()
	s.settled()
	return err
}

// settled waits for a Process under way.
func (s *stream) settled() {
	s.calling.Lock()
	defer s.calling.Unlock()
}

func (s *stream) Flush() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.check(); err != nil {
		return err
	}
	s.flush = true
	s.gen++
	if !s.input {
		s.clock.Jump(s.given, s.d.sys.now())
	}
	s.wake()
	return nil
}

// Cut implements device.Cutter. The thread does it, between two calls of Process.
func (s *stream) Cut(change func(frame int64)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.want && !s.input {
		s.cut = change
		s.wake()
	}
}

func (s *stream) Position() (int64, time.Time, bool) {
	now := s.d.sys.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	frame, ok := s.clock.Position(now)
	return frame, now, ok
}

func (s *stream) Latency() time.Duration {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.latency
}

func (s *stream) Stats() device.Stats {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.stats
}

func (s *stream) Close() error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.closed = true
	s.clock.Hold(s.d.sys.now())
	failed := s.err != nil
	idle := !s.working
	s.want = false
	s.wake()
	s.mu.Unlock()
	s.settled()
	if !failed {
		s.d.forget(s)
		if idle {
			go s.release()
		}
	}
	return nil
}
