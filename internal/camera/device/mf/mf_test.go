package mf

import (
	"bytes"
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
	"github.com/kuronosu/tela/internal/mfapi"
	"github.com/kuronosu/tela/internal/video/media"
)

func driver(cams ...*fakeCam) *Driver { return newDriver(&fakeSystem{cams: cams}) }

func next[T any](t *testing.T, c <-chan T) (v T) {
	t.Helper()
	select {
	case v = <-c:
	case <-time.After(10 * time.Second):
		t.Fatal("nothing came")
	}
	return v
}

func has(err error, s string) bool { return err != nil && strings.Contains(err.Error(), s) }

func TestDevices(t *testing.T) {
	list, err := driver(webcam("Brio 100"), webcam("Another")).Devices()
	want := []device.Info{{ID: `\\?\usb#Brio 100`, Name: "Brio 100"}, {ID: `\\?\usb#Another`, Name: "Another"}}
	if err != nil || !slices.Equal(list, want) {
		t.Errorf("%+v, %v", list, err)
	}
	if list, err := driver().Devices(); err != nil || len(list) != 0 {
		t.Errorf("none: %+v, %v", list, err)
	}
	d := newDriver(&fakeSystem{err: mfapi.ErrMissing})
	if _, err := d.Devices(); !errors.Is(err, device.ErrUnsupported) || !has(err, "Media Feature Pack") {
		t.Errorf("an N edition: %v", err)
	}
	if _, err := d.Open(t.Context(), device.Config{}); !errors.Is(err, device.ErrUnsupported) || !has(err, "Media Feature Pack") {
		t.Errorf("an N edition: %v", err)
	}
}

// opened is a camera that is on, and what it gives.
type opened struct {
	device.Stream
	frames chan device.Frame
	failed chan error
}

// open turns a camera on, with a first picture, which it takes.
func open(t *testing.T, c *fakeCam, w, h int) *opened {
	t.Helper()
	o := &opened{frames: make(chan device.Frame, 1000), failed: make(chan error, 100)}
	go c.shoot(yuyv(w, h, 0), 0)
	s, err := driver(c).Open(t.Context(), device.Config{Width: w, Height: h, Rate: 30,
		Frame: func(f device.Frame) {
			select {
			case o.frames <- f:
			default: // a camera without a pause gave more than the test took: Close waits for this function
				f.Done()
			}
		}, Failed: func(err error) { o.failed <- err }})
	if err != nil {
		t.Fatal(err)
	}
	o.Stream = s
	t.Cleanup(s.Close)
	f := next(t, o.frames)
	f.Done()
	return o
}

func TestStream(t *testing.T) {
	c := webcam("Brio 100")
	c.now.stride, c.now.Matrix = 2*64, media.MatrixBT709
	o := open(t, c, 64, 16)
	if i := o.Info(); i != c.info {
		t.Errorf("%+v", i)
	}
	if c.chosen != c.list[1] {
		t.Errorf("the mode is %+v", c.chosen)
	}
	for i := range 20 {
		mem, stride := yuyv(64, 16, byte(i)), 0
		if i%2 == 1 { // rows with padding, and one of its own
			mem, stride = yuyv(72, 16, byte(i)), 144
		}
		c.shoot(mem, stride)
		f := next(t, o.frames)
		if f.RGBA != nil || f.Width != 64 || f.Height != 16 || f.Chroma != media.Chroma422 || f.Matrix != media.MatrixBT709 || f.FullRange {
			t.Fatalf("%+v", f)
		}
		for p, want := range []byte{byte(i), 1, 2} {
			if n := bytes.Count(f.Planes[p], []byte{want}); n != len(f.Planes[p]) || n != 64*16>>min(p, 1) {
				t.Errorf("frame %d: %d of the %d samples of plane %d are %d", i, n, len(f.Planes[p]), p, want)
			}
		}
		f.Done()
	}
	c.tell(answer{}) // nothing yet, as a gap
	c.shoot(yuyv(64, 16, 9), 0)
	next(t, o.frames)

	// The camera changes its pictures.
	c.mu.Lock()
	c.now = layout{Picture: convert.Picture{Format: convert.NV12, Width: 32, Height: 8, FullRange: true}, stride: 48}
	c.mu.Unlock()
	c.tell(answer{changed: true, picture: &fakePicture{c: c, mem: bytes.Repeat([]byte{7}, 48*12)}})
	if f := next(t, o.frames); f.Width != 32 || f.Height != 8 || f.Chroma != media.Chroma420 || !f.FullRange || f.Planes[1][0] != 7 {
		t.Errorf("after a change: %+v", f)
	}
	o.Close()
	o.Close()
	c.isFree(t)
	if c.starts != 1 || len(o.failed) != 0 || len(o.frames) != 0 {
		t.Errorf("%d starts, %d errors, %d more frames", c.starts, len(o.failed), len(o.frames))
	}
}

// Without a wish it is 1280x720 at 30, which this camera has as MJPEG.
func TestUsualMode(t *testing.T) {
	c := webcam("")
	go c.shoot(make([]byte, 1280*720*3/2), 1280)
	frames := make(chan device.Frame, 1)
	s, err := driver(c).Open(t.Context(), device.Config{Frame: func(f device.Frame) { frames <- f }})
	if err != nil {
		t.Fatal(err)
	}
	if f := next(t, frames); f.Width != 1280 || c.chosen != c.list[3] {
		t.Errorf("%dx%d, of %+v", f.Width, f.Height, c.chosen)
	}
	s.Close()
	c.isFree(t)
}

// Pictures in RGB, whose rows are from the bottom up as they are in Windows.
func TestRGB(t *testing.T) {
	c := webcam("")
	c.list = []convert.Mode{{Format: convert.BGR, Width: 2, Height: 2, Rate: 30}}
	c.now.stride = -8
	go c.shoot([]byte{1, 2, 3, 4, 5, 6, 0, 0, 7, 8, 9, 10, 11, 12, 0, 0}, 0)
	frames := make(chan device.Frame, 1)
	s, err := driver(c).Open(t.Context(), device.Config{Frame: func(f device.Frame) { frames <- f }})
	if err != nil {
		t.Fatal(err)
	}
	f := next(t, frames)
	want := []byte{9, 8, 7, 255, 12, 11, 10, 255, 3, 2, 1, 255, 6, 5, 4, 255}
	if w, h := f.Size(); w != 2 || h != 2 || f.RGBA == nil || !bytes.Equal(f.RGBA.Pix, want) {
		t.Errorf("%+v", f)
	}
	f.Done()
	s.Close()
	c.isFree(t)
}

// H.264 is taken from a camera that gives nothing else, and the rows that its decoder
// adds are not shown.
func TestH264(t *testing.T) {
	c := webcam("")
	h264 := convert.Mode{Format: convert.H264, Width: 1280, Height: 720, Rate: 30}
	c.list = []convert.Mode{h264, {Format: convert.YUYV, Width: 160, Height: 120, Rate: 5}}
	o := open(t, c, 160, 120)
	o.Close()
	if c.chosen != c.list[1] {
		t.Errorf("the mode is %+v", c.chosen)
	}

	c = webcam("")
	c.list = []convert.Mode{h264}
	const tall = 736
	go c.tell(answer{changed: true, picture: &fakePicture{c: c, mem: slices.Concat(bytes.Repeat([]byte{1}, 1280*tall), bytes.Repeat([]byte{2}, 1280*tall/2))}})
	c.now.shownWide, c.now.shownTall = 1280, 720
	c.decoded = tall
	frames := make(chan device.Frame, 1)
	s, err := driver(c).Open(t.Context(), device.Config{Frame: func(f device.Frame) { frames <- f }})
	if err != nil {
		t.Fatal(err)
	}
	f := next(t, frames)
	if f.Width != 1280 || f.Height != 720 || f.Chroma != media.Chroma420 || f.Planes[0][1280*720-1] != 1 || f.Planes[1][0] != 2 {
		t.Errorf("%dx%d, %v", f.Width, f.Height, f.Chroma)
	}
	f.Done()
	s.Close()
	c.isFree(t)
}

// What came while a picture was being used is dropped, but for the last.
func TestLateFrames(t *testing.T) {
	c := webcam("")
	in, out := make(chan byte), make(chan bool)
	go c.shoot(yuyv(64, 16, 1), 0)
	s, err := driver(c).Open(t.Context(), device.Config{Width: 64, Height: 16, Frame: func(f device.Frame) { in <- f.Planes[0][0]; f.Done(); <-out }})
	if err != nil {
		t.Fatal(err)
	}
	if y := next(t, in); y != 1 {
		t.Errorf("the first is %d", y)
	}
	c.shoot(yuyv(64, 16, 2), 0)
	c.shoot(yuyv(64, 16, 3), 0)
	c.taken()
	out <- true
	if y := next(t, in); y != 3 {
		t.Errorf("after 2 and 3 came late, %d is next", y)
	}
	close(out)
	s.Close()
	c.isFree(t)
	if c.read != 2 {
		t.Errorf("%d pictures were read", c.read)
	}
}

func TestUnreadable(t *testing.T) {
	c := webcam("Brio 100")
	o := open(t, c, 64, 16)
	c.shoot(yuyv(64, 15, 1), 0) // cut
	for {                       // until it is read, as the next would take its place
		c.mu.Lock()
		read := c.read
		c.mu.Unlock()
		if read == 2 {
			break
		}
		time.Sleep(time.Millisecond)
	}
	c.shoot(yuyv(64, 16, 5), 0)
	if f := next(t, o.frames); f.Planes[0][0] != 5 {
		t.Errorf("after a cut picture: %d", f.Planes[0][0])
	}
	// A camera that gives nothing else ends.
	for c.shoot(nil, 0) {
	}
	if err := next(t, o.failed); !errors.Is(err, device.ErrUnsupported) || !has(err, "Brio 100 cannot be read") {
		t.Errorf("%v", err)
	}
	c.isFree(t)
	if len(o.frames) != 0 {
		t.Error("a cut picture was given")
	}
}

func TestEnds(t *testing.T) {
	for _, c := range []struct {
		name string
		end  func(*fakeCam)
		is   error
		says string
	}{
		{"unplugged", func(c *fakeCam) { c.tell(answer{err: mfapi.EDeviceInvalidated}) }, device.ErrNoCamera, "Brio 100 was unplugged"},
		{"the end", func(c *fakeCam) { c.tell(answer{err: mfapi.EShutdown}) }, device.ErrNoCamera, "Brio 100 was unplugged"},
		{"another program", func(c *fakeCam) { c.tell(answer{err: mfapi.EDevicePreempted}) }, device.ErrInUse, "Brio 100"},
		{"the settings", func(c *fakeCam) { c.tell(answer{err: mfapi.EAccessDenied}) }, device.ErrPermission, "ms-settings:privacy-webcam"},
		{"something else", func(c *fakeCam) { c.tell(answer{err: errOther}) }, device.ErrNoCamera, "0x8000FFFF"},
		{"it does not take an ask", func(c *fakeCam) {
			c.mu.Lock()
			c.errs = map[string]error{"ask": errOther}
			c.mu.Unlock()
			c.shoot(yuyv(64, 16, 1), 0)
		}, device.ErrNoCamera, "0x8000FFFF"},
		{"a change that cannot be read", func(c *fakeCam) {
			c.mu.Lock()
			c.errs = map[string]error{"layout": mfapi.EInvalidMediaType}
			c.mu.Unlock()
			c.tell(answer{changed: true, picture: &fakePicture{c: c}})
		}, device.ErrNoCamera, "MF_E_INVALIDMEDIATYPE"},
	} {
		cam := webcam("Brio 100")
		var s device.Stream
		failed, isOpen := make(chan error, 9), make(chan bool)
		go cam.shoot(yuyv(64, 16, 1), 0)
		s, err := driver(cam).Open(t.Context(), device.Config{Width: 64, Height: 16, Frame: func(f device.Frame) { f.Done() },
			Failed: func(err error) { <-isOpen; s.Close(); failed <- err }}) // as package camera does
		if err != nil {
			t.Fatal(err)
		}
		close(isOpen)
		cam.taken()
		c.end(cam)
		if err := next(t, failed); !errors.Is(err, c.is) || !has(err, c.says) {
			t.Errorf("%s: %v", c.name, err)
		}
		s.Close()
		cam.isFree(t)
		if len(failed) != 0 {
			t.Errorf("%s: it failed twice", c.name)
		}
	}
}

// Close turns the light off at once, also while a picture is being used, and returns
// when nothing uses the camera any more.
func TestCloseInFrame(t *testing.T) {
	c := webcam("")
	in, out := make(chan bool), make(chan bool)
	go c.shoot(yuyv(64, 16, 1), 0)
	s, err := driver(c).Open(t.Context(), device.Config{Width: 64, Height: 16, Frame: func(f device.Frame) { in <- true; <-out; f.Done() }})
	if err != nil {
		t.Fatal(err)
	}
	next(t, in)
	closed := make(chan bool)
	go func() { s.Close(); close(closed) }()
	c.mu.Lock()
	for c.source != nil {
		c.cond.Wait()
	}
	c.mu.Unlock()
	select {
	case <-closed:
		t.Error("Close returned before the function that has the picture")
	default:
	}
	close(out)
	next(t, closed)
	c.isFree(t)
}

// Closing, unplugging and frames at the same time, for the race detector.
func TestCloseRace(t *testing.T) {
	for i := range 200 {
		c := webcam("")
		o := open(t, c, 64, 16)
		go func() {
			for c.shoot(yuyv(64, 16, 1), 0) {
				runtime.Gosched() // on one processor the camera and the driver would run alone
			}
		}()
		if i%2 == 0 {
			next(t, o.frames)
		}
		if i%3 == 0 {
			go c.tell(answer{err: mfapi.EDeviceInvalidated})
		}
		o.Close()
		n := len(o.frames)
		c.isFree(t)
		if len(o.failed) > 1 || len(o.failed) == 1 && i%3 != 0 || len(o.frames) != n {
			t.Fatalf("%d errors, and %d frames after Close", len(o.failed), len(o.frames)-n)
		}
	}
}

func TestOpenErrors(t *testing.T) {
	for _, c := range []struct {
		op   string
		err  error
		is   error
		says string
	}{
		{"open", mfapi.EAccessDenied, device.ErrPermission, "Let desktop apps access your camera"},
		{"open", mfapi.ENotConnected, device.ErrNoCamera, "Brio 100"},
		{"modes", errOther, errOther, "camera: Brio 100"},
		{"choose", mfapi.ECodecNotFound, mfapi.ECodecNotFound, "MF_E_TOPO_CODEC_NOT_FOUND"},
		{"ask", errOther, errOther, ""},
		{"start", mfapi.EAccessDenied, device.ErrPermission, "Camera access"},
		{"start", mfapi.EFailedStart, device.ErrInUse, "another port"},
		{"start", mfapi.ENoResources, device.ErrInUse, ""},
		{"start", mfapi.ESharingViolation, device.ErrInUse, "Brio 100"},
	} {
		cam := webcam("Brio 100")
		cam.errs = map[string]error{c.op: c.err}
		s, err := driver(cam).Open(t.Context(), device.Config{Width: 640, Height: 480, Rate: 30})
		if s != nil || !errors.Is(err, c.is) || !has(err, c.says) {
			t.Errorf("%s, %v: %v", c.op, c.err, err)
		}
		cam.isFree(t)
	}
	cam := webcam("Infrared")
	cam.list = nil
	if _, err := driver(cam).Open(t.Context(), device.Config{}); !errors.Is(err, device.ErrUnsupported) || !has(err, "Infrared") {
		t.Errorf("a camera without a format of Tela's: %v", err)
	}
	cam.isFree(t)
	if _, err := driver(cam).Open(t.Context(), device.Config{Device: "another"}); !errors.Is(err, device.ErrNoCamera) || !has(err, "another") {
		t.Errorf("a camera that is not there: %v", err)
	}
	if _, err := driver().Open(t.Context(), device.Config{}); err != device.ErrNoCamera {
		t.Errorf("no camera: %v", err)
	}
}

// Open returns when its context ends, and a camera that Windows gives later is not
// turned on.
func TestCanceled(t *testing.T) {
	cam := webcam("")
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := driver(cam).Open(ctx, device.Config{}); err != context.Canceled || cam.starts != 0 {
		t.Errorf("%v, and the light was on %d times", err, cam.starts)
	}
	never := func(device.Frame) { t.Error("a frame of a camera that was not opened") }
	for _, at := range []string{"the question", "the first picture"} {
		cam := webcam("")
		if at == "the question" {
			cam.question = make(chan bool)
		}
		ctx, cancel := context.WithCancel(t.Context())
		answered := make(chan error)
		go func() {
			_, err := driver(cam).Open(ctx, device.Config{Width: 64, Height: 16, Frame: never})
			answered <- err
		}()
		if at == "the first picture" {
			cam.mu.Lock()
			for cam.source == nil {
				cam.cond.Wait()
			}
			cam.mu.Unlock()
		}
		cancel()
		if err := next(t, answered); err != context.Canceled {
			t.Errorf("%s: %v", at, err)
		}
		if cam.question != nil {
			close(cam.question)
		}
		for end := time.Now().Add(10 * time.Second); ; time.Sleep(time.Millisecond) {
			cam.mu.Lock()
			free := cam.open == 0 && cam.source == nil
			cam.mu.Unlock()
			if free && (at == "the first picture" || cam.starts == 0) {
				break
			}
			if time.Now().After(end) {
				t.Fatalf("%s: it is still open", at)
			}
		}
	}
}

// The next Open waits for one whose context ended until Windows, or the user, answered
// it and the camera is free.
func TestReopen(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		cam := webcam("")
		cam.question = make(chan bool)
		d := driver(cam)
		open := func() (cancel func(), answer chan error) {
			ctx, cancel := context.WithCancel(t.Context())
			answer = make(chan error, 1)
			go func() {
				s, err := d.Open(ctx, device.Config{Width: 64, Height: 16, Frame: func(f device.Frame) { f.Done() }})
				if err == nil {
					s.Close()
				}
				answer <- err
			}()
			synctest.Wait()
			return cancel, answer
		}
		cancel, first := open()
		cancel()
		cancel, second := open()
		_, third := open()
		if cancel(); <-first != context.Canceled || <-second != context.Canceled {
			t.Error("one does not end with its context")
		}
		if cam.asked != 1 {
			t.Errorf("asked for %d times at once", cam.asked)
		}
		close(cam.question)
		cam.shoot(yuyv(64, 16, 1), 0)
		if err := <-third; err != nil || cam.asked != 2 || cam.starts != 1 {
			t.Errorf("the last: %v, asked for %d times, %d starts", err, cam.asked, cam.starts)
		}
		synctest.Wait()
		cam.isFree(t)
	})
}

func TestWatchers(t *testing.T) {
	sys := &fakeSystem{}
	d := newDriver(sys)
	if _, _ = d.Devices(); sys.watches != 0 {
		t.Error("it watches before it is asked")
	}
	var a, b int
	stopA, stopB := d.Watch(func() { a++ }), d.Watch(func() { b++ })
	sys.changed()
	stopA()
	stopA()
	sys.changed()
	if a != 1 || b != 2 || sys.watches != 1 {
		t.Errorf("called %d and %d times, with %d watches", a, b, sys.watches)
	}
	if stopB(); sys.watches != 0 {
		t.Error("it watches for nobody")
	}
}
