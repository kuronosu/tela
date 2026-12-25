package avf

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/kuronosu/tela/internal/camera/device"
	"github.com/kuronosu/tela/internal/camera/device/convert"
	"github.com/kuronosu/tela/internal/video/media"
)

const (
	// maxBad is how many pictures that cannot be read come one after another before the
	// stream fails.
	maxBad = 100
	// closing is how long Close waits for macOS, on the window's thread: some tenths of
	// a second are usual.
	closing = time.Second
	// telling is how long the reason of a camera that does not start may take.
	telling = time.Second
	// back is how long a camera that macOS stopped, as when the Mac sleeps, has to give
	// pictures again.
	back = 3 * time.Second
)

// stream is a camera that is on. Its pictures are converted and given on the thread
// that brings them.
type stream struct {
	cfg  device.Config
	info device.Info
	src  source
	busy chan struct{} // of the camera: it has a value while one starts or stops it
	pool convert.Pool

	mu     sync.Mutex // held while a picture is given
	on     bool       // Open returns it, or did
	over   bool       // it ended: no picture is given any more
	closed bool       // by Close
	early  chan error // why it failed before it was on
	bad    int
	last   time.Time // when the last picture came

	once sync.Once
	off  chan struct{} // closed when the camera is off
}

// start asks the user, chooses the camera and what it gives, and turns it on.
func (s *stream) start(ctx context.Context, d *Driver) error {
	if err := d.sys.allow(); err != nil {
		return refusal("the cameras", err)
	}
	info, err := d.find(&s.cfg)
	if err != nil {
		return err
	}
	busy, _ := d.busy.LoadOrStore(info.ID, make(chan struct{}, 1))
	s.info, s.busy = info, busy.(chan struct{})
	select {
	case s.busy <- struct{}{}: // the one before may still be closing
	case <-ctx.Done():
		return ctx.Err()
	}
	defer func() { <-s.busy }()
	if err := ctx.Err(); err != nil {
		return err
	}
	src, err := d.sys.open(info.ID)
	if err != nil {
		return refusal(info.Name, err)
	}
	if err = s.turnOn(src); err != nil {
		s.quiet()
		src.stop()
		return refusal(info.Name, err)
	}
	return nil
}

func (s *stream) turnOn(src source) error {
	c, ok := choose(src.formats(), convert.Wish(s.cfg.Width, s.cfg.Height, s.cfg.Rate))
	if !ok {
		return fmt.Errorf("%w: %s gives no picture that Tela reads", device.ErrUnsupported, s.info.Name)
	}
	err := src.start(c, s)
	if errors.Is(err, errSilent) {
		select {
		case err = <-s.early:
		case <-time.After(telling):
			err = device.Advice{Err: fmt.Errorf("camera: %s: %w", s.info.Name, err), Do: "close the programs that use it, and open it again"}
		}
	}
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	select {
	case err := <-s.early:
		return err
	default:
	}
	s.src, s.on = src, true
	return nil
}

// picture implements sink.
func (s *stream) picture(p *convert.Picture, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.over {
		return
	}
	s.last = time.Now()
	var m media.Frame
	if err == nil {
		m, err = s.pool.Frame(p)
	}
	if err != nil {
		if s.bad++; s.bad == maxBad {
			s.failed(fmt.Errorf("%w: the pictures of %s cannot be read: %w", device.ErrUnsupported, s.info.Name, err))
		}
		return
	}
	s.bad = 0
	s.cfg.Frame(device.Frame{Frame: m})
}

// failed implements sink.
func (s *stream) failed(err error) { go s.fail(err) }

func (s *stream) fail(err error) {
	s.mu.Lock()
	if s.over || !s.on {
		if !s.over {
			select {
			case s.early <- err: // Open returns it
			default:
			}
		}
		s.mu.Unlock()
		return
	}
	s.over = true
	s.mu.Unlock()
	s.shut()
	s.wait()
	s.mu.Lock()
	closed := s.closed
	s.mu.Unlock()
	if !closed {
		s.cfg.Failed(refusal(s.info.Name, err))
	}
}

// halted implements sink. macOS may turn the camera on again by itself.
func (s *stream) halted() {
	time.AfterFunc(back, func() {
		s.mu.Lock()
		still := time.Since(s.last) > back/2 // one may have been on its way
		s.mu.Unlock()
		if still {
			s.fail(device.Advice{Err: fmt.Errorf("camera: macOS stopped %s", s.info.Name), Do: "open it again"})
		}
	})
}

// quiet ends what the stream tells. It waits for the one that is being given.
func (s *stream) quiet() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.over, s.closed = true, true
}

// shut turns the camera off, on a goroutine: macOS may take its time.
func (s *stream) shut() {
	s.once.Do(func() {
		go func() {
			s.busy <- struct{}{}
			s.src.stop()
			<-s.busy
			close(s.off)
		}()
	})
}

// wait waits until the camera is off, but not for long.
func (s *stream) wait() {
	t := time.NewTimer(closing)
	defer t.Stop()
	select {
	case <-s.off:
	case <-t.C:
	}
}

// Info implements device.Stream.
func (s *stream) Info() device.Info { return s.info }

// Close implements device.Stream. The light does not wait for the picture that is
// being used.
func (s *stream) Close() {
	s.shut()
	s.quiet()
	s.wait()
}
