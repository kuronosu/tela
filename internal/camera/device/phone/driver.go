package phone

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/kuronosu/tela/internal/camera/device"
	"github.com/kuronosu/tela/internal/video/media"
	"github.com/kuronosu/tela/internal/video/planes"
)

const (
	// most is how many pictures the app may hold before the next ones are
	// dropped: the texture's, one that waits to be drawn, the last one for a
	// photo and the one that OnFrame reads.
	most = 6
	// patience is how long the end of a camera that the system took waits to
	// know why: an app that opens the camera takes it from this one a moment
	// before this one goes to the background.
	patience = time.Second
	// closing is how long Close waits for the system, on the UI thread. It
	// needs some tenths of a second.
	closing = 700 * time.Millisecond
)

// System is the cameras of a phone. The methods may block, and Start and the
// Stop of what it returns are called one at a time.
type System interface {
	// Devices lists the cameras, the main one of each side before the others of
	// it, without the permission.
	Devices() ([]device.Info, error)
	// Allow returns nil when the app may use the camera, once the user
	// answered, or until ctx is done.
	Allow(ctx context.Context) error
	// Start turns a camera on. Its pictures go to feed, on a thread of the
	// system. The error wraps one of package device when one fits.
	Start(camera device.Info, cfg device.Config, feed *Feed) (Running, error)
	// Follow has the system call the driver's Changed when a camera comes or
	// goes, from now on. It is called once.
	Follow()
}

// Running is a camera that is on.
type Running interface{ Stop() }

// Driver is the device.Driver of a System.
type Driver struct {
	sys  System
	work sync.Mutex // held while a camera starts or stops

	mu       sync.Mutex
	away     chan struct{} // closed when the app is back, nil while it is in front
	streams  []*stream
	watchers map[*byte]func()
	follows  bool
}

var _ device.Driver = (*Driver)(nil)

// New returns the driver of sys. hidden is whether the app is in the background.
func New(sys System, hidden bool) *Driver {
	d := &Driver{sys: sys, watchers: map[*byte]func(){}}
	if hidden {
		d.away = make(chan struct{})
	}
	return d
}

// Hide is called when the app goes to the background, on any thread, where no
// phone lets it have the camera.
func (d *Driver) Hide() {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.away == nil {
		d.away = make(chan struct{})
	}
	for _, s := range d.streams {
		s.halt()
	}
}

// Show is called when the app is back: what was open is to be opened again.
func (d *Driver) Show() {
	d.mu.Lock()
	if d.away == nil {
		d.mu.Unlock()
		return
	}
	close(d.away)
	d.away = nil
	all := slices.Clone(d.streams)
	d.mu.Unlock()
	for _, s := range all {
		go s.feed.Fail(device.ErrSuspended)
	}
}

// Changed is called when a camera came or went.
func (d *Driver) Changed() {
	d.mu.Lock()
	var all []func()
	for _, f := range d.watchers {
		all = append(all, f)
	}
	d.mu.Unlock()
	for _, f := range all {
		f()
	}
}

// Devices implements device.Driver. A phone tells the names and the IDs without
// the permission. Those of the back come first: the first one is what an app
// gets that asks for none.
func (d *Driver) Devices() ([]device.Info, error) {
	all, err := d.sys.Devices()
	order := []device.Side{device.Back, device.Front, device.AnySide}
	slices.SortStableFunc(all, func(a, b device.Info) int { return slices.Index(order, a.Side) - slices.Index(order, b.Side) })
	return all, err
}

// Watch implements device.Driver.
func (d *Driver) Watch(changed func()) (stop func()) {
	k := new(byte)
	d.mu.Lock()
	d.watchers[k] = changed
	first := !d.follows
	d.follows = true
	d.mu.Unlock()
	if first {
		d.sys.Follow()
	}
	return func() {
		d.mu.Lock()
		defer d.mu.Unlock()
		delete(d.watchers, k)
	}
}

// Open implements device.Driver.
func (d *Driver) Open(ctx context.Context, cfg device.Config) (device.Stream, error) {
	if err := d.sys.Allow(ctx); err != nil {
		return nil, err
	}
	all, err := d.Devices()
	if err != nil {
		return nil, err
	}
	camera, ok := pick(all, cfg)
	if !ok {
		return nil, fmt.Errorf("%w: %q", device.ErrNoCamera, cfg.Device)
	}
	for {
		s, err := d.start(ctx, camera, cfg)
		if s != nil || err != nil {
			return s, err // s is not a nil *stream in the interface: see start
		}
	}
}

// start waits until the app is in front and turns the camera on. It returns
// neither a stream nor an error if the app left meanwhile.
func (d *Driver) start(ctx context.Context, camera device.Info, cfg device.Config) (device.Stream, error) {
	d.mu.Lock()
	away := d.away
	d.mu.Unlock()
	if away != nil {
		select {
		case <-away:
		case <-ctx.Done():
		}
	}
	d.work.Lock()
	defer d.work.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s := &stream{d: d, info: camera, feed: &Feed{d: d, cfg: cfg}, done: make(chan struct{})}
	run, err := d.sys.Start(camera, cfg, s.feed)
	d.mu.Lock()
	left := d.away != nil
	if err == nil && !left && ctx.Err() == nil {
		s.run = run
		d.streams = append(d.streams, s)
		d.mu.Unlock()
		return s, nil
	}
	d.mu.Unlock()
	s.feed.close()
	if err == nil {
		run.Stop()
	}
	switch {
	case ctx.Err() != nil:
		return nil, ctx.Err()
	case left:
		return nil, nil // whatever the error was
	}
	return nil, err
}

// stream is a device.Stream.
type stream struct {
	d    *Driver
	info device.Info
	feed *Feed
	run  Running
	once sync.Once
	done chan struct{} // closed when the camera is off
}

func (s *stream) Info() device.Info { return s.info }

// halt turns the camera off, in a goroutine: the system may take its time.
func (s *stream) halt() {
	s.once.Do(func() {
		s.feed.pause()
		go func() {
			s.d.work.Lock()
			defer s.d.work.Unlock()
			s.run.Stop()
			close(s.done)
		}()
	})
}

// Close implements device.Stream.
func (s *stream) Close() {
	s.feed.close()
	s.halt()
	s.d.mu.Lock()
	if i := slices.Index(s.d.streams, s); i >= 0 {
		s.d.streams = slices.Delete(s.d.streams, i, i+1)
	}
	s.d.mu.Unlock()
	t := time.NewTimer(closing)
	defer t.Stop()
	select {
	case <-s.done:
	case <-t.C:
	}
}

// Feed gives the pictures of a camera to who opened it.
type Feed struct {
	d    *Driver
	cfg  device.Config
	pool planes.Pool
	held atomic.Int32

	mu     sync.Mutex // held while a picture is given
	paused bool
	over   bool // closed, or it told an error
}

// Picture gives a picture, which fill copies to the memory of a pool. The thread
// of the system that has it calls it, once it dropped those before. It is
// dropped too if the app still holds the last ones.
func (f *Feed) Picture(fill func(m *media.Frame, pool *planes.Pool) error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.over || f.paused || f.held.Load() >= most {
		return
	}
	var m media.Frame
	if err := fill(&m, &f.pool); err != nil {
		go f.Fail(fmt.Errorf("%w: its pictures cannot be read: %w", device.ErrUnsupported, err))
		f.paused = true
		return
	}
	back := m.Release
	f.held.Add(1)
	m.Release = func() {
		back()
		f.held.Add(-1)
	}
	f.cfg.Frame(device.Frame{Frame: m})
}

// Fail tells that the camera ended by itself, not on the UI thread.
func (f *Feed) Fail(err error) {
	f.mu.Lock()
	over := f.over
	f.over = true
	f.mu.Unlock()
	if !over {
		f.cfg.Failed(err)
	}
}

// Lost is Fail for a camera that the system took, which is no error if it did
// because the app goes to the background: it comes back with the app. It
// returns at once.
func (f *Feed) Lost(err error) {
	if err == nil {
		err = errors.New("camera: the system stopped it")
	}
	time.AfterFunc(patience, func() {
		f.d.mu.Lock()
		away := f.d.away != nil
		f.d.mu.Unlock()
		if !away {
			f.Fail(err)
		}
	})
}

func (f *Feed) pause() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.paused = true
}

// close waits for the picture that is being given.
func (f *Feed) close() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.over = true
}
