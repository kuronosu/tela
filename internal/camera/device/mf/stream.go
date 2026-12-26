package mf

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/kuronosu/tela/internal/camera/device"
	"github.com/kuronosu/tela/internal/camera/device/convert"
	"github.com/kuronosu/tela/internal/mfapi"
)

// stream is a camera that is on. One goroutine opens it, asks for the pictures as
// they come and closes it: it never waits for a picture to be used, so the light goes
// out at once. Another converts the newest and gives it.
type stream struct {
	cfg     device.Config
	info    device.Info
	opened  chan error    // the answer to Open, once
	closing chan struct{} // closed by Close
	once    sync.Once
	done    chan struct{} // closed when the camera is free

	mu     sync.Mutex
	cond   *sync.Cond
	newest shot
	over   bool
}

// shot is a picture with its layout.
type shot struct {
	picture picture
	layout  layout
}

func newStream(cfg device.Config) *stream {
	s := &stream{cfg: cfg, opened: make(chan error), closing: make(chan struct{}), done: make(chan struct{})}
	s.cond = sync.NewCond(&s.mu)
	return s
}

// run is the life of the camera.
func (s *stream) run(ctx context.Context, d *Driver) {
	on, err := s.live(ctx, d)
	if !on && err != nil {
		select {
		case s.opened <- err:
		case <-s.closing:
		}
	}
	close(s.done)
	// After done, as Failed may call Close.
	if on && err != nil && !s.isClosing() {
		s.cfg.Failed(err)
	}
}

// live opens the camera, gives its pictures until Close or until it fails, and frees
// it. on tells whether Open returned it. ctx is that of Open.
func (s *stream) live(ctx context.Context, d *Driver) (on bool, err error) {
	list, err := d.Devices()
	if err != nil {
		return false, err
	}
	i, err := device.Find(list, &s.cfg)
	if err != nil {
		return false, err
	}
	s.info = list[i]
	// One whose context ended may still wait for Windows or for the user, and has the
	// camera then.
	turn := d.turns.Of(s.info.ID)
	if err := turn.Take(ctx); err != nil {
		return false, err
	}
	opened := sync.OnceFunc(turn.Give)
	defer opened()
	src, err := d.sys.open(s.info.ID)
	if err != nil {
		return false, refusal(s.info.Name, err)
	}
	defer src.free()
	defer src.shut()
	l, err := s.choose(src)
	if err != nil || s.isClosing() {
		return false, err
	}
	// The camera starts here, and what keeps it from it, as another program, is
	// told by the first answer.
	first, err := s.next(src, &l)
	if err != nil || first.picture == nil {
		return false, refusal(s.info.Name, err)
	}
	select {
	case s.opened <- nil:
	case <-s.closing:
		first.picture.free()
		return false, nil
	}
	opened()

	unread := make(chan error, 1)
	s.newest = first
	go func() { unread <- s.give() }()
	for {
		var next shot
		if next, err = s.next(src, &l); err != nil {
			err = s.gone(err)
			break
		}
		if next.picture == nil || s.put(next) {
			break
		}
	}
	src.shut() // before the picture that is being used ends
	s.mu.Lock()
	s.over = true
	s.cond.Signal()
	s.mu.Unlock()
	err = cmp.Or(<-unread, err)
	if s.newest.picture != nil {
		s.newest.picture.free()
	}
	return true, err
}

// choose sets the mode that is nearest to what the app asked for.
func (s *stream) choose(src source) (layout, error) {
	list, err := src.modes()
	if err != nil {
		return layout{}, refusal(s.info.Name, err)
	}
	i := convert.Nearest(list, convert.Wish(s.cfg.Width, s.cfg.Height, s.cfg.Rate))
	if i < 0 {
		return layout{}, fmt.Errorf("%w: %s gives no picture that Tela reads", device.ErrUnsupported, s.info.Name)
	}
	l, err := src.choose(i)
	return l, refusal(s.info.Name, err)
}

// next asks for a picture and waits for it. It returns none when the stream closes.
func (s *stream) next(src source, l *layout) (shot, error) {
	for {
		if err := src.ask(); err != nil {
			return shot{}, err
		}
		select {
		case a := <-src.arrived():
			var err error
			if a.err != nil {
				err = a.err
			} else if a.changed {
				*l, err = src.layout()
			}
			if err != nil {
				if a.picture != nil {
					a.picture.free()
				}
				return shot{}, err
			}
			if a.picture != nil {
				return shot{a.picture, *l}, nil
			}
		case <-s.closing:
			return shot{}, nil
		}
	}
}

// gone is the error of a camera that ended by itself.
func (s *stream) gone(err error) error {
	err = refusal(s.info.Name, err)
	for _, known := range []error{device.ErrPermission, device.ErrInUse, device.ErrNoCamera, device.ErrUnsupported} {
		if errors.Is(err, known) {
			return err
		}
	}
	var hr mfapi.HRESULT
	errors.As(err, &hr)
	if hr == mfapi.EShutdown {
		return fmt.Errorf("%w: %s was unplugged", device.ErrNoCamera, s.info.Name)
	}
	return fmt.Errorf("%w: %w", device.ErrNoCamera, err)
}

// put leaves a picture for give, in place of one that it did not take. It reports
// whether give ended.
func (s *stream) put(p shot) (over bool) {
	s.mu.Lock()
	old := s.newest.picture
	s.newest = p
	over = s.over
	s.cond.Signal()
	s.mu.Unlock()
	if old != nil {
		old.free()
	}
	return over
}

// take waits for a picture. It returns none when the stream ends.
func (s *stream) take() (p shot) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for s.newest.picture == nil && !s.over {
		s.cond.Wait()
	}
	if s.over {
		return shot{}
	}
	p, s.newest = s.newest, shot{}
	return p
}

// give converts the pictures and gives them, until the stream ends or none can be
// read any more.
func (s *stream) give() error {
	var pool convert.Pool
	bad := 0
	for {
		p := s.take()
		if p.picture == nil {
			return nil
		}
		mem, stride, err := p.picture.lock(&p.layout)
		m := device.Frame{}
		if err == nil {
			p.layout.SetPlanes(mem, stride)
			if p.layout.Format.RGB() {
				m.RGBA, m.Release, err = pool.RGBA(&p.layout.Picture)
			} else if m.Frame, err = pool.Frame(&p.layout.Picture); p.layout.shownWide > 0 && p.layout.shownTall > 0 {
				m.Width, m.Height = min(m.Width, p.layout.shownWide), min(m.Height, p.layout.shownTall)
			}
		}
		p.picture.free()
		if err != nil {
			if bad++; bad == device.MaxBad {
				s.mu.Lock()
				s.over = true
				s.mu.Unlock()
				return device.Unreadable(s.info.Name, err)
			}
			continue
		}
		bad = 0
		if s.isClosing() {
			m.Done()
			return nil
		}
		s.cfg.Frame(m)
	}
}

func (s *stream) isClosing() bool {
	select {
	case <-s.closing:
		return true
	default:
		return false
	}
}

func (s *stream) stop() { s.once.Do(func() { close(s.closing) }) }

// Info implements device.Stream.
func (s *stream) Info() device.Info { return s.info }

// Close implements device.Stream. The light goes out at once; then it waits for the
// picture that is being used, some milliseconds.
func (s *stream) Close() {
	s.stop()
	<-s.done
}
