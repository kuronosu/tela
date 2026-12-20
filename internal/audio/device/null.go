package device

import (
	"sync"
	"time"

	"github.com/kuronosu/tela/internal/audio/pcm"
)

// nullBlock is how much a null stream's Process gives at a time; it keeps two
// blocks given ahead of what it plays.
const nullBlock = 10 * time.Millisecond

// NewNull returns an output that plays on no device: a video whose picture
// must go on without its sound (package video) runs on its position. What
// Process gives is dropped as the time of p passes, 10 ms at a time and 20 ms
// ahead, so the position runs at the stream's rate on p's clock, exactly.
// A zero Rate or Channels in the configuration is 48 kHz stereo. It is a
// [Cutter] whose cuts are heard at once; Failed is never called.
func NewNull(p Pacer, c Config) (Stream, error) {
	f, err := c.Resolve(pcm.Format{Rate: 48000, Channels: 2})
	if err != nil {
		return nil, err
	}
	s := &nullStream{p: p, cfg: c, format: f, block: max(f.Frames(nullBlock), 1)}
	s.buf = make([]float32, s.block*int64(f.Channels))
	return s, nil
}

type nullStream struct {
	p      Pacer
	cfg    Config
	format pcm.Format
	block  int64
	buf    []float32

	calling sync.Mutex // held while Process runs, and by Cut

	mu      sync.Mutex
	running bool
	closed  bool
	told    bool
	given   int64 // the frames Process gave, the dropped ones included
	// While it runs the position is from + the frames since since, up to
	// given; held is the position while it does not.
	from  int64
	since time.Time
	held  int64
	gen   int         // of the ticks: one of another generation does nothing
	stop  func() bool // the next tick's
}

// position is the frame heard at now. mu is held.
func (s *nullStream) position(now time.Time) int64 {
	if !s.running {
		return s.held
	}
	return min(s.from+s.format.Frames(now.Sub(s.since)), s.given)
}

// tick gives the frames that are due, and comes again when a block was heard.
func (s *nullStream) tick(gen int) {
	s.calling.Lock()
	defer s.calling.Unlock()
	s.mu.Lock()
	defer s.mu.Unlock()
	if gen != s.gen || !s.running {
		return
	}
	now := s.p.Now()
	for s.given-s.position(now) < 2*s.block {
		s.mu.Unlock()
		clear(s.buf)
		s.cfg.Process(s.buf)
		s.mu.Lock()
		if gen != s.gen || !s.running {
			return // stopped meanwhile: what it gave was not heard
		}
		s.given += s.block
		s.told = true
	}
	wait := timeFor(s.format, s.given-s.block-s.position(now))
	s.stop = s.p.AfterFunc(wait, func() { s.tick(gen) })
}

// restart replaces the ticks with one now. mu is held.
func (s *nullStream) restart() {
	if s.stop != nil {
		s.stop()
		s.stop = nil
	}
	s.gen++
	gen := s.gen
	s.stop = s.p.AfterFunc(0, func() { s.tick(gen) })
}

func (s *nullStream) Format() pcm.Format { return s.format }

func (s *nullStream) Start() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return ErrClosed
	}
	if !s.running {
		s.running = true
		s.from, s.since = s.held, s.p.Now()
		s.restart()
	}
	return nil
}

func (s *nullStream) Stop() error {
	s.calling.Lock() // after a Process under way
	defer s.calling.Unlock()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.running {
		s.held = s.position(s.p.Now())
		s.running = false
		s.gen++
		if s.stop != nil {
			s.stop()
			s.stop = nil
		}
	}
	if s.closed {
		return ErrClosed
	}
	return nil
}

// Flush drops what was given and not heard: the next frame heard is the next
// one given.
func (s *nullStream) Flush() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return ErrClosed
	}
	if s.running {
		s.from, s.since = s.given, s.p.Now()
	} else {
		s.held = s.given
	}
	return nil
}

// Cut implements [Cutter]: what was given and not heard is dropped at once,
// and the next frame heard is the next one given, which comes at once.
func (s *nullStream) Cut(change func(frame int64)) {
	s.calling.Lock()
	defer s.calling.Unlock()
	s.mu.Lock()
	if !s.running {
		s.mu.Unlock()
		return
	}
	now := s.p.Now()
	at := s.position(now)
	s.from, s.since = s.given, now
	s.restart()
	s.mu.Unlock()
	change(at)
}

func (s *nullStream) Position() (int64, time.Time, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.p.Now()
	return s.position(now), now, s.told
}

func (s *nullStream) Latency() time.Duration { return 2 * s.format.Duration(s.block) }

func (s *nullStream) Stats() Stats { return Stats{} }

func (s *nullStream) Close() error {
	s.Stop()
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
	return nil
}

var (
	_ Stream = (*nullStream)(nil)
	_ Cutter = (*nullStream)(nil)
)
