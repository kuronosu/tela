package phone

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/kuronosu/tela/internal/camera/device"
	"github.com/kuronosu/tela/internal/video/media"
	"github.com/kuronosu/tela/internal/video/planes"
)

// fake is a phone with three cameras.
type fake struct {
	allow   func(ctx context.Context) error
	refuse  error
	slow    time.Duration // what a start and a stop take
	mu      sync.Mutex
	feeds   []*Feed
	on, all int
	follows int
}

func (f *fake) Devices() ([]device.Info, error) {
	return []device.Info{{ID: "1", Name: "Front", Side: device.Front}, {ID: "0", Name: "Back", Side: device.Back}, {ID: "2", Name: "Wide", Side: device.Back}}, nil
}

func (f *fake) Allow(ctx context.Context) error {
	if f.allow != nil {
		return f.allow(ctx)
	}
	return nil
}

func (f *fake) Start(_ device.Info, _ device.Config, feed *Feed) (Running, error) {
	time.Sleep(f.slow)
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.refuse != nil {
		return nil, f.refuse
	}
	f.on++
	f.all++
	if f.on > 1 {
		panic("two cameras at once")
	}
	f.feeds = append(f.feeds, feed)
	return f, nil
}

func (f *fake) Stop() {
	time.Sleep(f.slow)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.on--
}

func (f *fake) Follow() { f.follows++ }

// state is how many are on, and how many were turned on.
func (f *fake) state() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return fmt.Sprint(f.on, " ", f.all)
}

// app is who opens a camera: it opens it again as package camera does.
type app struct {
	d      *Driver
	mu     sync.Mutex
	s      device.Stream
	frames []device.Frame
	errs   []error
}

func (a *app) config() device.Config {
	return device.Config{Frame: func(f device.Frame) { a.frames = append(a.frames, f) }, Failed: func(err error) {
		a.mu.Lock()
		s := a.s
		a.errs = append(a.errs, err)
		a.mu.Unlock()
		s.Close()
		if errors.Is(err, device.ErrSuspended) {
			_ = a.open()
		}
	}}
}

func (a *app) open() error {
	s, err := a.d.Open(context.Background(), a.config())
	a.mu.Lock()
	defer a.mu.Unlock()
	a.s = s
	return err
}

func shot(m *media.Frame, pool *planes.Pool) error {
	r := planes.Raw{Depth: 8, Y: make([]byte, 16), U: make([]byte, 8), YStride: 4, UStride: 4}
	m.Width, m.Height = 4, 4
	if !r.Copy(m, pool) {
		return errors.New("no copy")
	}
	return nil
}

func TestOpen(t *testing.T) {
	f := &fake{}
	d := New(f, false)
	for _, c := range []struct {
		cfg  device.Config
		want string
	}{
		{device.Config{}, "Back"}, {device.Config{Side: device.Front}, "Front"}, {device.Config{Device: "1", Side: device.Back}, "Front"},
	} {
		s, err := d.Open(t.Context(), c.cfg)
		if err != nil || s.Info().Name != c.want {
			t.Fatalf("%+v: %v, %v", c.cfg, s, err)
		}
		s.Close()
		s.Close()
	}
	if _, err := d.Open(t.Context(), device.Config{Device: "7"}); !errors.Is(err, device.ErrNoCamera) {
		t.Errorf("a camera that is not there: %v", err)
	}
	f.refuse = device.ErrInUse
	if s, err := d.Open(t.Context(), device.Config{}); s != nil || err != device.ErrInUse {
		t.Errorf("one that is taken: %v, %v", s, err)
	}
	f.refuse, f.allow = nil, func(context.Context) error { return device.ErrPermission }
	if s, err := d.Open(t.Context(), device.Config{}); s != nil || err != device.ErrPermission {
		t.Errorf("without the permission: %v, %v", s, err)
	}
	// The user answers after the app gave up.
	ctx, cancel := context.WithCancel(t.Context())
	f.allow = func(context.Context) error { cancel(); return nil }
	if s, err := d.Open(ctx, device.Config{}); s != nil || err != context.Canceled {
		t.Errorf("canceled: %v, %v", s, err)
	}
	if got := f.state(); got != "0 3" {
		t.Errorf("on, and turned on: %s, want 0 3", got)
	}
}

// The camera is off while the app is away, and opens again with it.
func TestAway(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := &fake{slow: 300 * time.Millisecond}
		a := &app{d: New(f, false)}
		if err := a.open(); err != nil {
			t.Fatal(err)
		}
		check := func(what, want string, errs ...error) {
			t.Helper()
			time.Sleep(10 * time.Second)
			if got := f.state(); got != want {
				t.Errorf("%s: on, and turned on: %s, want %s", what, got, want)
			}
			a.mu.Lock()
			defer a.mu.Unlock()
			if !slices.Equal(a.errs, errs) {
				t.Errorf("%s: it was told %v, want %v", what, a.errs, errs)
			}
			a.errs = nil
		}
		a.d.Hide()
		f.feeds[0].Lost(device.ErrInUse) // the system takes it too
		check("hidden", "0 1")
		a.d.Show()
		check("back", "1 2", device.ErrSuspended)
		// Hidden and back before the camera stopped.
		a.d.Hide()
		a.d.Show()
		check("back at once", "1 3", device.ErrSuspended)
		// Another app takes it a moment before this one is hidden.
		f.feeds[2].Lost(device.ErrInUse)
		time.Sleep(patience / 2)
		a.d.Hide()
		check("taken and hidden", "0 3")
		a.d.Show()
		check("back after that", "1 4", device.ErrSuspended)
		// Another app takes it while this one stays in front.
		f.feeds[3].Lost(device.ErrInUse)
		check("taken", "0 4", device.ErrInUse)

		// It opens while the app is hidden: once it is back.
		a.d.Hide()
		go a.open()
		check("opened while hidden", "0 4")
		a.d.Show()
		check("and back", "1 5")
		// It leaves while the camera starts.
		a.s.Close()
		go a.open()
		time.Sleep(f.slow / 2)
		a.d.Hide()
		check("hidden while it starts", "0 6")
		a.d.Show()
		check("back from that", "1 7")
		a.s.Close()
	})
}

func TestFeed(t *testing.T) {
	f := &fake{}
	a := &app{d: New(f, false)}
	if err := a.open(); err != nil {
		t.Fatal(err)
	}
	feed := f.feeds[0]
	for range 2 * most {
		feed.Picture(shot)
	}
	if len(a.frames) != most {
		t.Errorf("an app that keeps them got %d pictures, want %d", len(a.frames), most)
	}
	a.frames[0].Done()
	feed.Picture(shot)
	if len(a.frames) != most+1 {
		t.Error("none after it gave one back")
	}
	for i := range a.frames {
		a.frames[i].Done()
	}
	if n := feed.held.Load(); n != 0 {
		t.Errorf("%d pictures are held, want none", n)
	}
	a.frames = nil
	a.s.Close()
	feed.Picture(shot)
	feed.Fail(device.ErrInUse)
	if len(a.frames) != 0 || len(a.errs) != 0 {
		t.Errorf("after Close: %d pictures, %v", len(a.frames), a.errs)
	}
}

// What cannot be read is an error, once.
func TestUnreadable(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := &fake{}
		a := &app{d: New(f, false)}
		if err := a.open(); err != nil {
			t.Fatal(err)
		}
		for range 3 {
			f.feeds[0].Picture(func(*media.Frame, *planes.Pool) error { return errors.New("strange pixels") })
		}
		time.Sleep(time.Second)
		a.mu.Lock()
		defer a.mu.Unlock()
		if len(a.errs) != 1 || !errors.Is(a.errs[0], device.ErrUnsupported) || f.state() != "0 1" {
			t.Errorf("told %v, on and turned on %s", a.errs, f.state())
		}
	})
}

func TestWatch(t *testing.T) {
	f := &fake{}
	d := New(f, false)
	n := 0
	stop := d.Watch(func() { n++ })
	defer d.Watch(func() {})()
	d.Changed()
	stop()
	d.Changed()
	if n != 1 || f.follows != 1 {
		t.Errorf("called %d times, followed %d; want 1 and 1", n, f.follows)
	}
}
