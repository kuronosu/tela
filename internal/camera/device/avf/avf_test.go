package avf

import (
	"context"
	"errors"
	"runtime"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/kuronosu/tela/internal/camera/device"
	"github.com/kuronosu/tela/internal/camera/device/convert"
	"github.com/kuronosu/tela/internal/darwin/privacy"
	"github.com/kuronosu/tela/internal/video/media"
)

func driver(cams ...*fakeCam) *Driver { return newDriver(&fakeSystem{cams: cams}) }

func has(err error, s string) bool { return err != nil && strings.Contains(err.Error(), s) }

func TestDevices(t *testing.T) {
	mac, phone, usb, shut := webcam("FaceTime"), webcam("iPhone"), webcam("Brio"), webcam("")
	mac.builtIn = true
	phone.builtIn, phone.phone, phone.Side = true, true, device.Back
	shut.closed = true
	d := driver(phone, shut, mac, usb)
	list, err := d.Devices()
	want := []device.Info{{ID: "id of FaceTime", Name: "FaceTime", Side: device.Front}, {ID: "id of Brio", Name: "Brio"},
		{ID: "id of iPhone", Name: "iPhone", Side: device.Back}, {ID: "id of ", Name: "Camera"}}
	if err != nil || !slices.Equal(list, want) {
		t.Errorf("%+v, %v", list, err)
	}
	for _, c := range []struct {
		cfg  device.Config
		name string
	}{
		{device.Config{}, "FaceTime"},
		{device.Config{Side: device.Back}, "iPhone"},
		{device.Config{Side: device.Front}, "FaceTime"},
		{device.Config{Device: "id of Brio", Side: device.Front}, "Brio"},
	} {
		if i, err := device.Find(list, &c.cfg); err != nil || list[i].Name != c.name {
			t.Errorf("%+v: %d, %v", c.cfg, i, err)
		}
	}
	if i, err := device.Find(list[1:], &device.Config{Side: device.Front}); err != nil || i != 0 {
		t.Errorf("a side that no camera has: %d, %v", i, err)
	}
}

func TestChoose(t *testing.T) {
	list := webcam("").list
	list = append(list, format{fullRange, 1920, 1080, []rates{{15, 15}, {30.00003, 30.00003}}}, format{0, 0, 0, usual}, format{yuvs, 320, 240, nil})
	for _, c := range []struct {
		w, h   int
		rate   float64
		want   choice
		end    int
		pixels string
	}{
		{640, 480, 30, choice{0, 0, 30, 640, 480, twoVuy}, atHigh, "2vuy"},
		{640, 480, 15, choice{0, 0, 15, 640, 480, twoVuy}, between, "2vuy"},
		{640, 480, 0.5, choice{0, 0, 1, 640, 480, twoVuy}, atLow, "2vuy"},
		{0, 0, 0, choice{3, 0, 30, 1280, 720, videoRange}, atHigh, "a JPEG, decoded"},
		{1920, 1080, 30, choice{4, 1, 30.00003, 1920, 1080, fullRange}, atHigh, "420f"},
	} {
		got, ok := choose(list, convert.Wish(c.w, c.h, c.rate))
		if !ok || got != c.want {
			t.Errorf("%dx%d at %v: %+v, not %+v, %s", c.w, c.h, c.rate, got, c.want, c.pixels)
			continue
		}
		if end := list[got.format].rates[got.rates].end(got.rate); end != c.end {
			t.Errorf("%dx%d at %v: the end is %d", c.w, c.h, c.rate, end)
		}
	}
	if _, ok := choose(list[5:], convert.Wish(0, 0, 0)); ok {
		t.Error("something of nothing")
	}
	c := choice{pixels: yuvs}
	for _, a := range []struct {
		has  []uint32
		want uint32
	}{{[]uint32{twoVuy, videoRange, yuvs}, yuvs}, {[]uint32{0, twoVuy, videoRange}, videoRange}, {[]uint32{fullRange}, fullRange}, {[]uint32{32}, 0}} {
		if got := c.available(a.has); got != a.want {
			t.Errorf("of %x: %x", a.has, got)
		}
	}
	if d := durationOf(29.97); d != (cmTime{1000, 29970, 1, 0}) {
		t.Errorf("%+v", d)
	}
}

// opened is a camera that is on, and what it gives.
type opened struct {
	device.Stream
	frames chan device.Frame
	failed chan error
}

func open(t *testing.T, c *fakeCam) *opened {
	t.Helper()
	o := &opened{frames: make(chan device.Frame, 1000), failed: make(chan error, 100)}
	s, err := driver(c).Open(t.Context(), device.Config{Width: 64, Height: 16, Rate: 30,
		Frame: func(f device.Frame) {
			select {
			case o.frames <- f:
			default: // a camera without a pause gave more than the test took: Close waits for this function
				f.Done()
			}
		}, Failed: func(err error) { o.Close(); o.failed <- err }}) // as package camera does
	if err != nil {
		t.Fatal(err)
	}
	o.Stream = s
	return o
}

func TestStream(t *testing.T) {
	c := webcam("Brio")
	o := open(t, c)
	if o.Info() != c.Info || c.chosen.format != 1 {
		t.Errorf("%+v, %+v", o.Info(), c.chosen)
	}
	for i := range 5 {
		c.shoot(64, 16, byte(i))
		f := <-o.frames
		if f.RGBA != nil || f.Width != 64 || f.Height != 16 || f.Chroma != media.Chroma422 || f.Planes[0][9] != byte(i) || f.Planes[1][9] != 1 || f.Planes[2][9] != 2 {
			t.Fatalf("%+v", f)
		}
		f.Done()
	}
	o.Close()
	o.Close()
	c.isFree(t)
	c.shoot(64, 16, 1)
	c.to.failed(errors.New("late"))
	if len(o.frames) != 0 || c.starts != 1 {
		t.Errorf("%d frames after Close, %d starts", len(o.frames), c.starts)
	}
}

func TestUnreadable(t *testing.T) {
	c := webcam("Brio")
	o := open(t, c)
	for range device.MaxBad - 1 {
		c.to.picture(nil, errors.New("no memory"))
	}
	c.shoot(64, 16, 5)
	f := <-o.frames
	f.Done()
	for range device.MaxBad {
		c.to.picture(&convert.Picture{Format: convert.NV12, Width: 64, Height: 16}, nil) // cut
	}
	if err := <-o.failed; !errors.Is(err, device.ErrUnsupported) || !has(err, "Brio cannot be read") {
		t.Errorf("%v", err)
	}
	c.isFree(t)
	if len(o.frames) != 0 {
		t.Error("a cut picture was given")
	}
}

func avError(code int) error { return &failure{"AVFoundationErrorDomain", code, "what macOS says"} }

func TestEnds(t *testing.T) {
	for _, c := range []struct {
		err  error
		is   error
		says string
	}{
		{avError(wasDisconnected), device.ErrNoCamera, "Brio was unplugged"},
		{avError(notConnected), device.ErrNoCamera, "Brio was unplugged"},
		{avError(inUseByAnotherApp), device.ErrInUse, "Brio"},
		{avError(usedByAnotherSession), device.ErrInUse, "Brio"},
		{avError(lockedByAnotherProcess), device.ErrInUse, "Brio"},
		{avError(appMayNotUseDevice), device.ErrPermission, "System Settings, Privacy & Security, Camera"},
		{avError(-11800), nil, "what macOS says (AVFoundationErrorDomain -11800): open it again"},
		{&failure{"NSOSStatusErrorDomain", notConnected, "another"}, nil, "camera: Brio: another"},
	} {
		cam := webcam("Brio")
		o := open(t, cam)
		cam.to.failed(c.err)
		err := <-o.failed
		cam.to.failed(errors.New("a second one"))
		if c.is != nil && !errors.Is(err, c.is) || c.is == nil && errors.Is(err, device.ErrNoCamera) || !has(err, c.says) {
			t.Errorf("%v: %v", c.err, err)
		}
		o.Close()
		cam.isFree(t)
		if len(o.failed) != 0 {
			t.Errorf("%v: it failed twice", c.err)
		}
	}
}

// A camera that macOS stops may go on by itself. If it does not, the stream ends.
func TestHalted(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := webcam("Brio")
		o := open(t, c)
		c.shoot(64, 16, 1)
		c.to.halted()
		time.Sleep(back - time.Second)
		c.shoot(64, 16, 2)
		time.Sleep(time.Minute)
		if len(o.failed) != 0 {
			t.Fatalf("it went on, and %v", <-o.failed)
		}
		c.to.halted()
		time.Sleep(back + time.Millisecond)
		synctest.Wait()
		if len(o.failed) != 1 {
			t.Fatal("it is still on")
		}
		if err := <-o.failed; !has(err, "macOS stopped Brio: open it again") {
			t.Error(err)
		}
		c.isFree(t)

		o = open(t, c)
		c.to.halted()
		o.Close()
		time.Sleep(time.Minute)
		if len(o.failed) != 0 {
			t.Error("it fails after Close")
		}
	})
}

// Close turns the light off while a picture is being used, and returns after it.
func TestCloseInFrame(t *testing.T) {
	c := webcam("")
	in, out := make(chan bool), make(chan bool)
	s, err := driver(c).Open(t.Context(), device.Config{Frame: func(f device.Frame) { in <- true; <-out; f.Done() }})
	if err != nil {
		t.Fatal(err)
	}
	go c.shoot(64, 16, 1)
	<-in
	closed := make(chan bool)
	go func() { s.Close(); close(closed) }()
	for c.isOn() {
		time.Sleep(time.Millisecond)
	}
	select {
	case <-closed:
		t.Error("Close returned before the function that has the picture")
	default:
	}
	close(out)
	<-closed
	c.isFree(t)
}

// macOS may take long to stop: Close does not wait for it, and the next Open does.
func TestSlowStop(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := webcam("Brio")
		c.slow = make(chan struct{})
		d := driver(c)
		cfg := device.Config{Frame: func(device.Frame) { t.Error("a frame") }}
		s, err := d.Open(t.Context(), cfg)
		if err != nil {
			t.Fatal(err)
		}
		began := time.Now()
		s.Close()
		if took := time.Since(began); took != closing {
			t.Errorf("Close took %v", took)
		}
		c.shoot(64, 16, 1)
		again := make(chan device.Stream)
		go func() {
			s, err := d.Open(t.Context(), device.Config{})
			if err != nil {
				t.Error(err)
			}
			again <- s
		}()
		synctest.Wait()
		if c.starts != 1 {
			t.Error("it started before it stopped")
		}
		close(c.slow)
		(<-again).Close()
		c.isFree(t)

		// Failed is not called after Close, if macOS was still stopping it.
		c.slow = make(chan struct{})
		o := open(t, c)
		c.to.failed(avError(wasDisconnected))
		synctest.Wait()
		go func() { time.Sleep(closing / 2); close(c.slow) }()
		o.Close()
		time.Sleep(time.Minute)
		if len(o.failed) != 0 {
			t.Error("it fails after Close")
		}
	})
}

// Closing, unplugging and frames at the same time, for the race detector.
func TestCloseRace(t *testing.T) {
	for i := range 200 {
		c := webcam("")
		o := open(t, c)
		stop, stopped := make(chan bool), make(chan bool)
		go func() {
			defer close(stopped)
			for {
				select {
				case <-stop:
					return
				default:
					c.shoot(64, 16, 1)
					runtime.Gosched() // on one processor the camera and the driver would run alone
				}
			}
		}()
		if i%2 == 0 {
			<-o.frames
		}
		if i%3 == 0 {
			go c.to.failed(avError(wasDisconnected))
		}
		go func() {
			for range o.frames { // a full channel would hold the camera
			}
		}()
		o.Close()
		c.isFree(t)
		close(stop)
		<-stopped
		close(o.frames)
		if len(o.failed) > 1 {
			t.Fatalf("%d errors", len(o.failed))
		}
	}
}

func TestOpenErrors(t *testing.T) {
	refused := &privacy.Refusal{Why: "the user said no"}
	for _, c := range []struct {
		name string
		set  func(*fakeSystem, *fakeCam)
		is   error
		says string
	}{
		{"refused", func(s *fakeSystem, _ *fakeCam) { s.err = refused }, device.ErrPermission, "the user said no: allow it there"},
		{"no text", func(s *fakeSystem, _ *fakeCam) { s.err = &privacy.Refusal{Why: "no text", Do: "write one"} }, device.ErrPermission, "no text: write one"},
		{"no AVFoundation", func(s *fakeSystem, _ *fakeCam) { s.err = device.ErrUnsupported }, device.ErrUnsupported, ""},
		{"open", func(_ *fakeSystem, c *fakeCam) { c.errOpen = device.ErrNoCamera }, device.ErrNoCamera, ""},
		{"start", func(_ *fakeSystem, c *fakeCam) { c.errStart = avError(inUseByAnotherApp) }, device.ErrInUse, "Brio"},
		{"told by a notification", func(_ *fakeSystem, c *fakeCam) { c.early = avError(appMayNotUseDevice) }, device.ErrPermission, "Brio"},
		{"nothing told", func(_ *fakeSystem, c *fakeCam) { c.errStart = errSilent }, errSilent, "close the programs that use it"},
		{"no format", func(_ *fakeSystem, c *fakeCam) { c.list = nil }, device.ErrUnsupported, "Brio"},
		{"no camera", func(s *fakeSystem, _ *fakeCam) { s.cams = nil }, device.ErrNoCamera, ""},
	} {
		synctest.Test(t, func(t *testing.T) {
			cam := webcam("Brio")
			sys := &fakeSystem{cams: []*fakeCam{cam}}
			c.set(sys, cam)
			s, err := newDriver(sys).Open(t.Context(), device.Config{Frame: func(device.Frame) { t.Error("a frame") }, Failed: func(err error) { t.Error(err) }})
			if s != nil || !errors.Is(err, c.is) || !has(err, c.says) {
				t.Errorf("%s: %v", c.name, err)
			}
			cam.isFree(t)
		})
	}
	if _, err := driver(webcam("")).Open(t.Context(), device.Config{Device: "another"}); !errors.Is(err, device.ErrNoCamera) || !has(err, "another") {
		t.Errorf("a camera that is not there: %v", err)
	}
}

// Open returns when its context ends, and a camera that the user allows later is not
// turned on.
func TestCanceled(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		cam := webcam("")
		sys := &fakeSystem{cams: []*fakeCam{cam}, question: make(chan bool)}
		ctx, cancel := context.WithCancel(t.Context())
		go func() { synctest.Wait(); cancel() }()
		if _, err := newDriver(sys).Open(ctx, device.Config{}); err != context.Canceled {
			t.Error(err)
		}
		close(sys.question)
		synctest.Wait()
		if cam.starts != 0 {
			t.Error("the light was on")
		}
		if _, err := driver(cam).Open(ctx, device.Config{}); err != context.Canceled || cam.starts != 0 {
			t.Errorf("a context that ended: %v", err)
		}
		cam.isFree(t)
	})
}

func TestWatchers(t *testing.T) {
	sys := &fakeSystem{followed: make(chan func(), 9)}
	d := newDriver(sys)
	if _, _ = d.Devices(); len(sys.followed) != 0 {
		t.Error("it watches before it is asked")
	}
	var a, b int
	stopA, stopB := d.Watch(func() { a++ }), d.Watch(func() { b++ })
	changed := <-sys.followed
	changed()
	stopA()
	stopA()
	changed()
	stopB()
	changed()
	d.Watch(func() {})()
	if a != 1 || b != 2 || len(sys.followed) != 0 {
		t.Errorf("called %d and %d times, and followed %d times more", a, b, len(sys.followed))
	}
}
