//go:build darwin || linux

package coreaudio

import (
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/kuronosu/tela/internal/audio/device"
	"github.com/kuronosu/tela/internal/audio/pcm"
)

const (
	// maxBlock is the most frames of a call of Process, but for what a rate
	// conversion makes of them.
	maxBlock = 4096
	// maxSlice is the most frames of a cycle that a unit is made for.
	maxSlice = 4096
	// tick is how often the position is reported at least.
	tick = 100 * time.Millisecond
	// inputRing is how long an input keeps what Process does not take.
	inputRing = 500 * time.Millisecond
)

// stream is an output or an input. Three goroutines, none of them always
// there: the worker runs Process between Start and Stop; the keeper asks
// CoreAudio, which may take its time, to be as the stream should, and ends
// when it is; the ring's proc, on the device's thread, moves the samples.
//
// The locks, in the order they are taken: ctl serializes Start, Stop, Flush
// and Close and may be held while the worker ends, so while Process runs; mu
// guards the state, for moments only.
type stream struct {
	d      *Driver
	cfg    device.Config
	out    bool
	format pcm.Format
	wake   semaphore

	ctl    sync.Mutex
	stop   chan struct{} // ends the worker; nil while there is none
	ended  chan struct{} // closed by the worker at its end
	closed bool

	// The worker's.
	conv     converter
	convRate int

	// The keeper's, and before it of first.
	unit    unit
	on      hardware // what unit is on, or the last one was
	holds   hardware // whose cycle the stream has asked for
	started bool
	freed   bool

	mu      sync.Mutex
	opened  bool // first has ended, with a unit or not: the keeper may run
	keeping bool // it runs
	dirty   bool // there is something for it
	running bool
	closing bool // the unit must go, for good
	err     error
	held    bool      // it runs, but the system keeps the sound for a while
	yields  uint64    // system.yields when it was started
	lostAt  time.Time // since when there is no device
	tries   int       // since then
	retry   *time.Timer

	ring *ring
	gen  uint32 // changes when what waits is dropped
	// given is the frames of Process. For an output, those that a Cut took back,
	// which are taken, do not count, and the dropped ones do: it is a frame of the
	// ring, ring.written but after a cut, until Process has given again what was
	// from there on. cutAt is the place of the last one, and cut the function of one
	// that the worker has to do.
	given, taken, cutAt int64
	cut                 func(frame int64)

	mix *downmix
	hw  hardware // what Latency and the position count with
	levels
	slack   time.Duration
	doubled int // times the lowest cycle was raised

	clock  device.Clock
	stats  device.Stats
	live   bool      // the unit was started
	seen   cycle     // the last one looked at
	seenAt time.Time // when it came, or the unit started
	stuck  int       // times in a row that no cycle came
	code   int32     // the OSStatus of why, 0 if not known
	reopen bool      // because of that
	base   mark
}

// mark is the cycle from which the times of the following ones are counted.
type mark struct {
	valid bool
	after time.Time // none before this: the device is getting under way
	host  time.Time
	asked uint64
}

func newStream(d *Driver, cfg device.Config, out bool, f pcm.Format) *stream {
	s := &stream{
		d: d, cfg: cfg, out: out, format: f,
		clock: device.NewClock(f.Rate),
		slack: lowSlack,
		wake:  d.sys.semaphore(),
	}
	s.cfg.Latency = min(max(cfg.Latency, 0), maxLatency)
	if out {
		// Twice the most it keeps, so that there is room after a flush.
		most := max(s.cfg.Latency, lowSlackMax+lowCycleMax) + maxCycle
		s.ring = newRing(f.Channels, 2*int(f.Frames(most)), 0)
	} else {
		// In the device's rate, which may be the highest there is.
		fast := pcm.Format{Rate: max(f.Rate, 96000)}
		s.ring = newRing(f.Channels, int(fast.Frames(max(inputRing, 2*s.cfg.Latency))), maxSlice)
	}
	s.wake.attach(s.ring)
	return s
}

// ---- The keeper ----

// first opens the stream's unit, for the driver's caller.
func (s *stream) first() error {
	err := s.adjust()
	s.mu.Lock()
	s.opened = true
	if s.dirty && (err == nil || s.closing) {
		s.keepLocked()
	}
	s.mu.Unlock()
	return err
}

// poke has the keeper see to what changed.
func (s *stream) poke() {
	s.mu.Lock()
	s.pokeLocked()
	s.mu.Unlock()
}

func (s *stream) pokeLocked() {
	s.dirty = true
	s.keepLocked()
}

func (s *stream) keepLocked() {
	if s.opened && !s.keeping {
		s.keeping = true
		s.d.spawn(s.keep)
	}
}

func (s *stream) keep() {
	for {
		s.mu.Lock()
		if !s.dirty {
			s.keeping = false
			s.mu.Unlock()
			return
		}
		s.dirty = false
		closing := s.closing
		s.mu.Unlock()
		if closing {
			s.shut()
			if !s.freed {
				s.freed = true
				s.d.want(s, &s.holds, 0)
				s.wake.close()
			}
			continue
		}
		if err := s.adjust(); err != nil {
			s.shut()
			s.orphan(err)
		}
	}
}

// adjust makes the unit what the stream needs: on its device, running or not.
func (s *stream) adjust() error {
	s.mu.Lock()
	running, reopen, stuck, code, doubled := s.running, s.reopen, s.stuck, s.code, s.doubled
	s.reopen = false
	yielded := running && s.cfg.Yields && s.yields != s.d.sys.yields()
	s.mu.Unlock()
	if yielded {
		return device.ErrYielded
	}
	held := running && s.d.sys.held()
	running = running && !held
	if stuck > stalls {
		return fmt.Errorf("%w: %q does not run (status %d)", device.ErrNoDevice, s.on.name, code)
	}
	h, err := s.d.pick(s.cfg.Device, s.out, false)
	if err != nil {
		return err
	}
	as := s.as(h)
	if s.unit != nil && (reopen || !s.on.same(&as)) {
		s.shut()
	}
	if s.holds.id != 0 && s.holds.id != h.id {
		s.d.want(s, &s.holds, 0)
	}
	s.holds = h
	was := h.buffer
	ask := s.cfg.Latency
	if s.cfg.Cuts {
		ask = min(ask, 4*cutCycle)
	}
	h.buffer = s.d.want(s, &h, cycleFrames(&h, ask, doubled))
	changed := was != h.buffer
	h = s.as(h)
	if s.unit == nil {
		if err := s.fit(h); err != nil {
			return err
		}
	}
	s.mu.Lock()
	s.hw = h
	s.level()
	if changed {
		s.base = mark{after: time.Now().Add(stall / 6)}
	}
	if !s.lostAt.IsZero() && !running {
		s.lostAt, s.tries = time.Time{}, 0
	}
	s.mu.Unlock()
	switch {
	case running && !s.started:
		if err := s.unit.start(); err != nil {
			return fmt.Errorf("starting %q: %w", h.name, err)
		}
		s.started = true
		s.mu.Lock()
		s.live, s.held, s.lostAt, s.tries = true, false, time.Time{}, 0
		s.seenAt = time.Now()
		s.base = mark{after: s.seenAt.Add(stall / 6)}
		s.mu.Unlock()
	case !running && s.started:
		s.halted()
	}
	s.mu.Lock()
	s.held = held
	if held {
		s.clock.Hold(time.Now())
	}
	s.mu.Unlock()
	return nil
}

// as is h as this stream's unit sees it.
func (s *stream) as(h hardware) hardware {
	if s.out {
		return h
	}
	return h.in(s.format.Rate)
}

// fit opens the unit on h.
func (s *stream) fit(h hardware) error {
	var routes []int32
	var mix *downmix
	rate := s.format.Rate
	if s.out {
		routes, mix = outputRoutes(s.format.Channels, &h)
	} else {
		routes, rate = inputRoutes(s.format.Channels, &h), h.rate
	}
	s.mu.Lock()
	switch {
	case s.out && s.on.id != 0 && !mix.equal(s.mix) && s.ring.level() > 0:
		// What waits was mixed for other speakers.
		s.flushLocked(time.Now())
	case !s.out && s.hw.rate != h.rate:
		// What waits has another rate.
		s.ring.drop(atomic.LoadUint64(&s.ring.written))
	}
	s.mix = mix
	r := s.ring
	s.mu.Unlock()
	u, err := s.d.sys.open(unitConfig{
		device: h.id, input: !s.out, rate: rate, channels: s.format.Channels,
		routes: routes, frames: max(maxSlice, h.buffer), ring: r,
	})
	if err != nil {
		return fmt.Errorf("opening %q: %w", h.name, err)
	}
	s.unit = u
	s.mu.Lock()
	if s.on.uid != "" && s.on.uid != h.uid {
		s.stats.Moves++
	}
	s.mu.Unlock()
	s.on = h
	return nil
}

// halted stops the unit, which keeps what waits in the ring.
func (s *stream) halted() {
	s.unit.stop()
	s.started = false
	s.mu.Lock()
	s.live = false
	s.mu.Unlock()
}

// shut closes the unit.
func (s *stream) shut() {
	if s.unit == nil {
		return
	}
	if s.started {
		s.halted()
	}
	// A cycle may still come (hal.close), which must not capture from a unit
	// that is gone: the old ring does not run.
	s.mu.Lock()
	old := s.ring
	s.ring = old.next()
	s.seen = cycle{}
	s.clock.Hold(time.Now())
	s.mu.Unlock()
	old.setRun(false)
	s.unit.close()
	s.unit = nil
}

// orphan is a stream that has no device: it tries again now and then, and
// when the devices change, and ends with err after a while.
func (s *stream) orphan(err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closing || s.err != nil {
		return
	}
	if errors.Is(err, device.ErrYielded) {
		go s.fail(err)
		return
	}
	now := time.Now()
	if s.lostAt.IsZero() {
		s.lostAt = now
	}
	if now.Sub(s.lostAt) >= s.d.patience || s.stuck > stalls {
		go s.fail(noDevice(err))
		return
	}
	s.tries++
	if s.retry != nil {
		s.retry.Stop()
	}
	s.retry = time.AfterFunc(min(20*time.Millisecond<<min(s.tries, 6), 500*time.Millisecond), s.poke)
}

// level counts how full to keep the ring. mu is held.
func (s *stream) level() {
	if s.out {
		s.levels = outputLevels(&s.hw, s.format.Rate, s.cfg.Latency, s.slack)
		s.target = min(s.target, int(s.ring.mask+1)/2)
	} else {
		s.levels = inputLevels(&s.hw, s.cfg.Latency)
		s.low = min(s.low, int(s.ring.mask+1)/2)
	}
	atomic.StoreUint64(&s.ring.low, uint64(max(s.low, 0)))
}

// ---- The worker ----

// work runs Process while the stream runs. It sleeps until the ring's proc
// wakes it.
func (s *stream) work(stop, ended chan struct{}) {
	defer close(ended)
	buf := make([]float32, maxBlock*s.format.Channels)
	for {
		select {
		case <-stop:
			return
		default:
		}
		s.takeBack()
		more := false
		if s.out {
			more = s.fill(buf)
		} else {
			more = s.take(buf)
		}
		if !more {
			s.wake.wait(tick)
		}
	}
}

// takeBack does a Cut. What waits in the ring from its place on stays there
// until fill writes over it, at once.
func (s *stream) takeBack() {
	s.mu.Lock()
	change := s.cut
	s.cut = nil
	if change == nil || !s.running {
		s.mu.Unlock()
		return
	}
	dev := pcm.Format{Rate: s.hw.rate}
	cycle := int(s.format.Frames(dev.Duration(int64(s.hw.buffer)))) + 1
	if s.format.Rate != s.hw.rate {
		cycle += 32 // as in outputLevels
	}
	from := min(max(int64(s.ring.reach(cycle)), s.cutAt), s.given)
	n := s.given - from
	frame := from + s.taken
	s.given, s.cutAt = from, from
	s.taken += n
	s.clock.Cut(from, n)
	s.mu.Unlock()
	change(frame)
}

// fill gives the ring a block, if it lacks one.
func (s *stream) fill(buf []float32) bool {
	s.mu.Lock()
	s.observe(time.Now())
	n := min(s.target-s.ring.level(), s.ring.room())
	if old := int64(s.ring.written) - s.given; old > 0 {
		n = int(old)
	}
	n = min(n, maxBlock)
	gen, mix := s.gen, s.mix
	s.mu.Unlock()
	if n <= 0 {
		return false
	}
	buf = buf[:n*s.format.Channels]
	clear(buf)
	s.cfg.Process(buf)
	if mix != nil {
		mix.apply(buf)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if gen == s.gen {
		again := int64(s.ring.written) > s.given
		s.ring.put(uint64(s.given), buf)
		if again && s.given == s.cutAt && atomic.LoadUint64(&s.ring.read) > uint64(s.given) {
			s.stats.Underruns++ // what was cut has played
		}
		s.given += int64(n)
		s.clock.Limit(s.given)
	} else {
		s.ring.skip(n)
		s.given = int64(s.ring.written)
		s.clock.Jump(s.given, time.Now())
	}
	return true
}

// take gives Process a block of the ring, if there is one.
func (s *stream) take(buf []float32) bool {
	s.mu.Lock()
	s.observe(time.Now())
	from := atomic.LoadUint64(&s.ring.read)
	n := s.ring.peek(buf)
	gen, rate := s.gen, s.hw.rate
	s.mu.Unlock()
	if n == 0 {
		return false
	}
	samples, err := s.convert(buf[:n*s.format.Channels], rate)
	if err != nil {
		go s.fail(fmt.Errorf("converting from %d Hz: %w", rate, err))
		samples = nil
	}
	s.mu.Lock()
	s.ring.drop(from + uint64(n))
	s.given += int64(len(samples) / s.format.Channels)
	current := gen == s.gen
	s.mu.Unlock()
	if len(samples) > 0 && current {
		s.cfg.Process(samples)
	} else if !current && s.conv != nil {
		s.conv.reset()
	}
	return err == nil
}

// convert turns what the device captured into the stream's rate: an AUHAL
// does not for an input (TN2091).
func (s *stream) convert(samples []float32, rate int) ([]float32, error) {
	if rate == s.format.Rate {
		s.convRate = rate
		return samples, nil
	}
	if s.conv == nil || s.convRate != rate {
		if s.conv != nil {
			s.conv.close()
			s.conv = nil
		}
		c, err := s.d.sys.convert(rate, s.format.Rate, s.format.Channels)
		if err != nil {
			return nil, err
		}
		s.conv, s.convRate = c, rate
	}
	return s.conv.convert(samples)
}

// observe reads what the device did since the last time. mu is held.
func (s *stream) observe(now time.Time) {
	c, ok := s.ring.last()
	if !ok || c.seq == s.seen.seq {
		if s.live && now.Sub(s.seenAt) > s.d.stall {
			s.seenAt = now
			s.stuck++
			s.code = int32(atomic.LoadUint64(&s.ring.lastErr))
			s.reopen = true
			s.pokeLocked()
		}
		return
	}
	old := s.seen
	s.seen, s.seenAt, s.stuck = c, now, 0
	if s.held || !s.running {
		// The last cycle before the system held it, or halt did and the worker
		// has not ended yet: the position stays.
		return
	}
	dev := pcm.Format{Rate: s.hw.rate}
	// When the first frame of the cycle is at the device. The proc runs a
	// cycle and the safety offset before it, for an output.
	at := now
	if s.out {
		at = now.Add(dev.Duration(int64(s.hw.buffer) + int64(s.hw.safety)))
	}
	timed := c.host != 0
	if timed {
		if t := s.d.sys.timeOf(c.host); t.Sub(now).Abs() < time.Second {
			at = t
		} else {
			timed = false // a device was seen to give nonsense (Chromium)
		}
	}
	late := dev.Duration(int64(s.hw.latency)) // between the device and the air
	if timed && s.hw.heard {
		late = 0
	}
	if s.out {
		if c.got > 0 {
			s.clock.Report(int64(c.frame), at.Add(late), true)
		}
	} else {
		// The frames that wait have the numbers after those given.
		waits := int64(c.frame - atomic.LoadUint64(&s.ring.read))
		s.clock.Report(s.given+waits*int64(s.format.Rate)/int64(s.hw.rate), at.Add(-late), true)
	}
	if c.lacks != old.lacks {
		s.stats.Underruns += int64(c.lacks - old.lacks)
		if s.out {
			if c.got < c.want {
				s.clock.Hold(now)
			}
			if s.cfg.Latency <= 0 && s.slack < lowSlackMax {
				s.slack = min(s.slack*3/2, lowSlackMax)
				s.level()
			}
		}
	}
	if timed && !s.hw.heard {
		s.skipped(c, at, now)
	}
}

// skipped looks for cycles the device did not make: the times of the cycles go
// on by more than the frames they asked for. mu is held.
func (s *stream) skipped(c cycle, at, now time.Time) {
	if now.Before(s.base.after) {
		return
	}
	rate := s.format.Rate
	if !s.out {
		rate = s.hw.rate
	}
	if s.base.valid {
		passed := at.Sub(s.base.host)
		hole := passed - (pcm.Format{Rate: rate}).Duration(int64(c.asked-s.base.asked))
		cycle := (pcm.Format{Rate: s.hw.rate}).Duration(int64(s.hw.buffer))
		most := cycle * 3 / 4
		if rate != s.hw.rate {
			most += cycle // the converter does not ask for the same each time
		}
		switch {
		case hole > most && hole < s.d.stall:
			s.stats.Underruns++
			if s.cfg.Latency <= 0 && lowCycle<<s.doubled < lowCycleMax {
				s.doubled++
				s.pokeLocked()
			}
		case hole.Abs() <= most && passed < time.Second:
			return // the mark is still good
		}
	}
	s.base = mark{valid: true, after: s.base.after, host: at, asked: c.asked}
}

// ---- device.Stream ----

func (s *stream) Format() pcm.Format { return s.format }

func (s *stream) Start() error {
	s.ctl.Lock()
	defer s.ctl.Unlock()
	if err := s.check(); err != nil || s.stop != nil {
		return err
	}
	s.d.sys.wanted()
	s.mu.Lock()
	s.running, s.yields = true, s.d.sys.yields()
	if c, ok := s.ring.last(); ok {
		s.seen = c // it is of before
	}
	now := time.Now()
	s.seenAt = now
	s.base = mark{after: now.Add(stall / 6)}
	// To wait for the first samples is no lack of them.
	if read := atomic.LoadUint64(&s.ring.read); read > atomic.LoadUint64(&s.ring.floor) {
		atomic.StoreUint64(&s.ring.floor, read)
	}
	s.ring.setRun(true)
	s.pokeLocked()
	s.mu.Unlock()
	s.stop, s.ended = make(chan struct{}), make(chan struct{})
	go s.work(s.stop, s.ended)
	return nil
}

func (s *stream) Stop() error {
	s.ctl.Lock()
	defer s.ctl.Unlock()
	if err := s.check(); err != nil || s.stop == nil {
		return err
	}
	s.halt()
	s.poke()
	return nil
}

func (s *stream) Flush() error {
	s.ctl.Lock()
	defer s.ctl.Unlock()
	if err := s.check(); err != nil {
		return err
	}
	s.mu.Lock()
	s.flushLocked(time.Now())
	s.mu.Unlock()
	s.wake.wake()
	return nil
}

// flushLocked drops what waits in the ring. mu is held.
func (s *stream) flushLocked(now time.Time) {
	s.gen++
	if !s.out {
		s.ring.drop(atomic.LoadUint64(&s.ring.written))
		return
	}
	s.ring.skip(0)
	if !s.running {
		s.ring.stale.Store(true)
	}
	if !s.live {
		s.ring.drop(s.ring.written) // no cycle will
	}
	if old := int64(s.ring.written) - s.given; old > 0 {
		// Of a cut that Process had not made up for: it never gave these.
		s.given += old
		s.taken -= old
		s.clock.Cut(s.given, -old)
	}
	s.clock.Jump(s.given, now)
}

// Cut implements device.Cutter. The worker does it, between two calls of
// Process.
func (s *stream) Cut(change func(frame int64)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.running && s.out {
		s.cut = change
		s.wake.wake()
	}
}

func (s *stream) Position() (int64, time.Time, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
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
	s.ctl.Lock()
	defer s.ctl.Unlock()
	if s.closed {
		return nil
	}
	s.closed = true
	s.mu.Lock()
	ended := s.err != nil
	s.mu.Unlock()
	if !ended {
		s.leave()
	}
	return nil
}

// check tells whether the stream can still be used. ctl is held.
func (s *stream) check() error {
	if s.closed {
		return device.ErrClosed
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.err
}

// halt silences the stream, ends the worker and waits for it. ctl is held.
func (s *stream) halt() {
	s.mu.Lock()
	s.running = false
	s.ring.setRun(false)
	s.clock.Hold(time.Now())
	s.mu.Unlock()
	if s.stop != nil {
		close(s.stop)
		s.wake.wake()
		<-s.ended
		s.stop, s.ended = nil, nil
		s.mu.Lock()
		s.cut = nil
		s.mu.Unlock()
	}
}

// leave ends the stream, but for the unit, which the keeper closes. ctl is
// held.
func (s *stream) leave() {
	s.halt()
	if s.conv != nil {
		s.conv.close()
		s.conv = nil
	}
	s.mu.Lock()
	s.closing = true // the keeper waits for first to end
	if s.retry != nil {
		s.retry.Stop()
	}
	s.pokeLocked()
	s.mu.Unlock()
	s.d.forget(s)
}

// fail ends the stream by itself.
func (s *stream) fail(err error) {
	s.ctl.Lock()
	if s.check() != nil {
		s.ctl.Unlock()
		return
	}
	s.mu.Lock()
	s.err = err
	s.mu.Unlock()
	s.leave()
	s.ctl.Unlock()
	if s.cfg.Failed != nil {
		s.cfg.Failed(err)
	}
}
