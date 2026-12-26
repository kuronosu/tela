//go:build linux

package v4l2

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"golang.org/x/sys/unix"

	"github.com/kuronosu/tela/internal/camera/device"
	"github.com/kuronosu/tela/internal/video/media"
)

func TestDevices(t *testing.T) {
	meta := &fakeCam{caps: 0x04800000, all: cameraCaps | capDeviceCaps, card: "Brio 100", bus: "usb-1", usb: "usb-046d:094c-SERIAL-00", index: "1"}
	old := webcam("Old") // a kernel that has no device_caps
	old.all, old.caps, old.usb, old.bus, old.index = cameraCaps, 0, "", "platform:v4l2loopback-000", ""
	infrared := webcam("Infrared")
	infrared.formats = []fakeFormat{{code: "GREY"}}
	reader := webcam("No streaming")
	reader.caps = capCapture
	output := webcam("Output")
	output.caps = 0x2 | capStreaming
	locked := webcam("Locked")
	locked.errs = map[string]error{"open": unix.EACCES}
	d := newDriver(newFake(map[string]*fakeCam{"video0": webcam("Brio 100"), "video1": meta, "video2": infrared, "video3": reader, "video4": output, "video5": old, "video6": locked}))
	got, err := d.Devices()
	want := []device.Info{{ID: "usb-046d:094c-SERIAL-00-0", Name: "Brio 100"}, {ID: "platform:v4l2loopback-000-0", Name: "Old"}}
	if err != nil || !slices.Equal(got, want) {
		t.Errorf("%+v, %v\nwant %+v", got, err, want)
	}
	for _, n := range d.sys.nodes() {
		d.sys.(*fakeSystem).cam(n).free(t)
	}
}

func TestNoDevices(t *testing.T) {
	locked, sensor, mplane := webcam("Locked"), webcam("Sensor"), webcam("ISP")
	locked.errs = map[string]error{"open": unix.EACCES}
	sensor.formats = []fakeFormat{{code: "BA10"}}
	mplane.caps = capCaptureMplane | capStreaming
	for _, c := range []struct {
		name string
		snap bool
		cam  *fakeCam
		is   error
		says []string
	}{
		{name: "none"},
		{name: "locked", cam: locked, is: device.ErrPermission, says: []string{"/dev/video0", "usermod -aG video"}},
		{name: "a snap", snap: true, cam: locked, is: device.ErrPermission, says: []string{"snap connect"}},
		{name: "a sensor", cam: sensor, is: device.ErrNoCamera, says: []string{"Sensor (/dev/video0)", "libcamera"}},
		{name: "an ISP", cam: mplane, is: device.ErrNoCamera, says: []string{"libcamera"}},
	} {
		cams := map[string]*fakeCam{}
		if c.cam != nil {
			cams["video0"] = c.cam
		}
		sys := newFake(cams)
		sys.inSnap = c.snap
		d := newDriver(sys)
		list, err := d.Devices()
		if len(list) != 0 || !errors.Is(err, c.is) || c.is != nil && !has(err, c.says...) {
			t.Errorf("%s: %v, %v", c.name, list, err)
		}
		if _, ok := errors.AsType[device.Advice](err); err != nil && !ok {
			t.Errorf("%s: no advice", c.name)
		}
		want := c.is
		if want == nil {
			want = device.ErrNoCamera
		}
		for _, id := range []string{"", "gone"} {
			if _, err := d.Open(t.Context(), device.Config{Device: id}); !errors.Is(err, want) {
				t.Errorf("%s: Open(%q): %v", c.name, id, err)
			}
		}
	}
}

// Two equal cameras have two IDs, and none changes its own while it is plugged in.
func TestIDs(t *testing.T) {
	at := func(bus string) *fakeCam {
		c := webcam("Cheap")
		c.usb, c.bus = "usb-1234:5678-00", bus
		return c
	}
	sys := newFake(map[string]*fakeCam{"video0": at("usb-2"), "video1": at("usb-1")})
	d := newDriver(sys)
	ids := func(want ...string) {
		t.Helper()
		list, err := d.Devices()
		var got []string
		for _, i := range list {
			got = append(got, i.ID)
		}
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("%q, %v, want %q", got, err, want)
		}
	}
	const id = "usb-1234:5678-00-0"
	ids(id+"@usb-2", id) // by the port, whatever the kernel found first
	delete(sys.cams, "video1")
	ids(id + "@usb-2")
	sys.cams["video1"] = newFake(map[string]*fakeCam{"": at("usb-3")}).cams[""]
	ids(id+"@usb-2", id)
	delete(sys.cams, "video1")
	delete(sys.cams, "video0")
	ids()
	sys.cams["video4"] = newFake(map[string]*fakeCam{"": at("usb-9")}).cams[""]
	ids(id) // on another port
	sys.cams["video5"] = newFake(map[string]*fakeCam{"": at("usb-9")}).cams[""]
	sys.cams["video6"] = newFake(map[string]*fakeCam{"": at("usb-9")}).cams[""]
	ids(id, id+"@usb-9", id+"@usb-9@video6")
}

func TestBest(t *testing.T) {
	cam := webcam("").formats
	for _, c := range []struct {
		name    string
		formats []fakeFormat
		w, h    int
		rate    float64
		code    string
		gw, gh  int
		grate   float64
	}{
		{"small", cam, 640, 480, 30, "YUYV", 640, 480, 30},
		{"large", cam, 1280, 720, 30, "MJPG", 1280, 720, 30},
		{"large and slow", cam, 1280, 720, 10, "YUYV", 1280, 720, 10},
		{"large and slower", cam, 1920, 1080, 5, "YUYV", 1920, 1080, 5},
		{"fast", cam, 1280, 720, 60, "MJPG", 1280, 720, 60},
		{"nearly", cam, 1270, 710, 29.97, "MJPG", 1280, 720, 30},
		{"too large", cam, 3840, 2160, 30, "MJPG", 1920, 1080, 30},
		{"too fast", cam, 640, 480, 120, "YUYV", 640, 480, 30},
		{"the size counts more than a third of the rate", cam[:1], 1280, 720, 15, "YUYV", 1280, 720, 10},
		{"by cost", []fakeFormat{{code: "MJPG", sizes: cam[1].sizes}, {code: "UYVY", sizes: cam[1].sizes}, {code: "NV12", sizes: cam[1].sizes}, {code: "H264", sizes: cam[1].sizes}}, 1280, 720, 30, "NV12", 1280, 720, 30},
		{"by the rate when the cost is the same", []fakeFormat{{code: "NV12", sizes: []fakeSize{{640, 480, []uint32{28, 30, 32}}}}}, 640, 480, 30, "NV12", 640, 480, 30},
		{"any size", []fakeFormat{{code: "YUYV", fastest: 60, stepwise: &frmSize{MinWidth: 32, MaxWidth: 1920, StepWidth: 16, MinHeight: 32, MaxHeight: 1080, StepHeight: 8}}}, 1000, 2000, 24, "YUYV", 992, 1080, 24},
		{"any size, too fast", []fakeFormat{{code: "YUYV", fastest: 25, stepwise: &frmSize{MinWidth: 32, MaxWidth: 1920, MinHeight: 32, MaxHeight: 1080}}}, 10, 720, 100, "YUYV", 32, 720, 25},
		{"it tells the formats only", []fakeFormat{{code: "MJPG"}, {code: "YUYV"}}, 800, 600, 30, "YUYV", 800, 600, 0},
	} {
		f := &fakeFile{c: &fakeCam{formats: c.formats}}
		m, ok := best(modes(f, c.w, c.h, c.rate), c.w, c.h, c.rate)
		rate := 0.0
		if m.interval.Den != 0 {
			rate = m.rate()
		}
		if !ok || m.code != fourCC(c.code) || m.width != c.gw || m.height != c.gh || rate != c.grate {
			t.Errorf("%s: %+v at %v, want %s %dx%d at %v", c.name, m, rate, c.code, c.gw, c.gh, c.grate)
		}
	}
	if _, ok := best(nil, 1, 1, 1); ok {
		t.Error("the best of none")
	}
}

func TestColors(t *testing.T) {
	for _, c := range []struct {
		space, enc, quantization uint32
		matrix                   media.Matrix
		full                     bool
	}{
		{0, 0, 0, media.MatrixBT601, false},
		{8, 0, 0, media.MatrixBT601, false}, // sRGB, a webcam's
		{8, 0, 1, media.MatrixBT601, true},
		{7, 0, 0, media.MatrixBT601, true}, // JPEG
		{7, 0, 2, media.MatrixBT601, false},
		{3, 0, 0, media.MatrixBT709, false},
		{3, 1, 0, media.MatrixBT601, false},
		{8, 2, 0, media.MatrixBT709, false},
		{10, 0, 0, media.MatrixBT2020, false},
	} {
		if m, full := colors(&pixFormat{Colorspace: c.space, YcbcrEnc: c.enc, Quantization: c.quantization}); m != c.matrix || full != c.full {
			t.Errorf("%+v: %v, %v", c, m, full)
		}
	}
}

// opened is a camera that is on, and what it gives.
type opened struct {
	device.Stream
	cam    *fakeCam
	frames chan device.Frame
	failed chan error
}

func open(t *testing.T, c *fakeCam, w, h int) *opened {
	t.Helper()
	o := &opened{cam: c, frames: make(chan device.Frame, 100), failed: make(chan error, 100)}
	d := newDriver(newFake(map[string]*fakeCam{"video0": c}))
	s, err := d.Open(t.Context(), device.Config{Width: w, Height: h, Rate: 30,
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
	return o
}

func next[T any](t *testing.T, c <-chan T) (v T) {
	t.Helper()
	select {
	case v = <-c:
	case <-time.After(10 * time.Second):
		t.Fatal("nothing came")
	}
	return v
}

func TestStream(t *testing.T) {
	c := webcam("Brio 100")
	c.colorspace, c.bytesPerLine = 3, 2*64+16
	o := open(t, c, 64, 16)
	if i := o.Info(); i.Name != "Brio 100" || i.ID != "usb-046d:094c-SERIAL-00-0" {
		t.Errorf("%+v", i)
	}
	if c.interval != (fract{1, 30}) || c.set.PixelFormat != fourCC("YUYV") || c.set.Field != fieldNone {
		t.Errorf("asked for %+v every %v", c.set, c.interval)
	}
	row := append(gray(64, 1, 0), bytes.Repeat([]byte{0xee}, 16)...) // its padding
	picture := bytes.Repeat(row, 16)
	for i := range 20 { // more than there are buffers
		for x := 0; x < len(picture); x += 2 {
			if x%144 < 128 {
				picture[x] = byte(i)
			}
		}
		if !c.shoot(picture, 0) {
			t.Fatal("it is off")
		}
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
	o.Close()
	o.Close()
	c.free(t)
	if c.starts != 1 || c.stops != 1 || len(o.failed) != 0 || len(o.frames) != 0 {
		t.Errorf("%d starts, %d stops, %d errors, %d more frames", c.starts, c.stops, len(o.failed), len(o.frames))
	}
}

// What came while a picture was being used is dropped, but for the last.
func TestLateFrames(t *testing.T) {
	c := webcam("")
	in, out := make(chan byte), make(chan bool)
	d := newDriver(newFake(map[string]*fakeCam{"video0": c}))
	s, err := d.Open(t.Context(), device.Config{Width: 64, Height: 16, Frame: func(f device.Frame) { in <- f.Planes[0][0]; f.Done(); <-out }})
	if err != nil {
		t.Fatal(err)
	}
	c.shoot(gray(64, 16, 1), 0)
	if y := next(t, in); y != 1 {
		t.Errorf("the first is %d", y)
	}
	c.shoot(gray(64, 16, 2), 0)
	c.shoot(gray(64, 16, 3), 0)
	c.shoot(gray(64, 16, 4), bufFlagError)
	out <- true
	if y := next(t, in); y != 3 {
		t.Errorf("after 2, 3 and a damaged 4 came late, %d is next", y)
	}
	out <- true
	c.shoot(gray(64, 16, 5), 0)
	if y := next(t, in); y != 5 {
		t.Errorf("then %d", y)
	}
	close(out)
	s.Close()
	c.free(t)
	if c.seen != 5 {
		t.Errorf("%d buffers were taken", c.seen)
	}
}

func TestMJPEG(t *testing.T) {
	c := webcam("")
	img := image.NewYCbCr(image.Rect(0, 0, 640, 480), image.YCbCrSubsampleRatio420)
	for i := range img.Y {
		img.Y[i] = 200
	}
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, nil); err != nil {
		t.Fatal(err)
	}
	c.formats = c.formats[1:]
	o := open(t, c, 640, 480)
	whole := b.Bytes()
	c.shoot(whole[:b.Len()/2], 0) // cut
	c.shoot(nil, 0)
	c.shoot(whole, 0)
	f := next(t, o.frames)
	if y := f.Planes[0][0]; f.Width != 640 || f.Height != 480 || !f.FullRange || f.Matrix != media.MatrixBT601 || y < 198 || y > 202 {
		t.Errorf("%dx%d, %v, a lightness of %d", f.Width, f.Height, f.Matrix, y)
	}
	f.Done()

	// A camera that gives nothing else ends.
	for range device.MaxBad + 5 {
		if !c.shoot(whole[:99], 0) {
			break
		}
		// Each is seen: those that wait are dropped. It has its buffer back then.
		c.mu.Lock()
		for len(c.queued) < len(c.mem) && c.on {
			c.cond.Wait()
		}
		c.mu.Unlock()
	}
	if err := next(t, o.failed); !errors.Is(err, device.ErrUnsupported) || !has(err, "cannot be read") {
		t.Errorf("%v", err)
	}
	c.free(t)
	if len(o.frames) != 0 {
		t.Error("a cut picture was given")
	}
}

func TestUnplug(t *testing.T) {
	for name, end := range map[string]func(*fakeCam){
		"unplugged": (*fakeCam).unplug,
		"an error of the kernel": func(c *fakeCam) {
			c.mu.Lock()
			defer c.mu.Unlock()
			c.broken = true
			c.cond.Broadcast()
		},
	} {
		c := webcam("Brio 100")
		var s device.Stream
		failed := make(chan error, 9)
		d := newDriver(newFake(map[string]*fakeCam{"video0": c}))
		opened := make(chan bool)
		s, err := d.Open(t.Context(), device.Config{Width: 64, Height: 16, Frame: func(f device.Frame) { f.Done() },
			Failed: func(err error) { <-opened; s.Close(); failed <- err }}) // as package camera does
		if err != nil {
			t.Fatal(err)
		}
		close(opened)
		c.shoot(gray(64, 16, 1), 0)
		end(c)
		if err := next(t, failed); !errors.Is(err, device.ErrNoCamera) || !has(err, "Brio 100") {
			t.Errorf("%s: %v", name, err)
		}
		s.Close()
		c.free(t)
		if len(failed) != 0 {
			t.Errorf("%s: it failed twice", name)
		}
	}
}

// A camera that gives nothing for a while, or only pictures that lost a part on their
// way, as through a hub without room for them, ends too.
func TestNoPictures(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := webcam("Brio 100")
		o := open(t, c, 64, 16)
		for range 3 {
			time.Sleep(silent - time.Second)
			c.shoot(gray(64, 16, 1), 0)
			f := <-o.frames
			f.Done()
		}
		time.Sleep(silent + time.Second)
		if err := next(t, o.failed); !has(err, "Brio 100 gives no pictures", "connect it again") {
			t.Errorf("a camera that gives nothing: %v", err)
		}
		c.free(t)

		o = open(t, c, 64, 16)
		for i := range 5 * device.MaxBad {
			flags := uint32(bufFlagError)
			if i%device.MaxBad == device.MaxBad-1 {
				flags = 0 // one in time
			}
			if !c.shoot(gray(64, 16, 1), flags) {
				t.Fatalf("it ended at %d", i)
			}
			synctest.Wait()
		}
		if len(o.frames) != 5 || len(o.failed) != 0 {
			t.Errorf("%d pictures, %d errors", len(o.frames), len(o.failed))
		}
		n := 0
		for c.shoot(gray(64, 16, 1), bufFlagError) {
			synctest.Wait()
			n++
		}
		if err := next(t, o.failed); n != device.MaxBad || !errors.Is(err, device.ErrUnsupported) || !has(err, "lost on their way") {
			t.Errorf("after %d: %v", n, err)
		}
		c.free(t)
	})
}

// Close turns the light off at once, also while a picture is being used, and
// returns when nothing uses the camera any more.
func TestCloseInFrame(t *testing.T) {
	c := webcam("")
	in, out := make(chan bool), make(chan bool)
	d := newDriver(newFake(map[string]*fakeCam{"video0": c}))
	s, err := d.Open(t.Context(), device.Config{Width: 64, Height: 16, Frame: func(f device.Frame) { in <- true; <-out; f.Done() }})
	if err != nil {
		t.Fatal(err)
	}
	c.shoot(gray(64, 16, 1), 0)
	next(t, in)
	closed := make(chan bool)
	go func() { s.Close(); close(closed) }()
	c.mu.Lock()
	for c.on {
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
	c.free(t)
}

// Closing, unplugging and frames at the same time, for the race detector.
func TestCloseRace(t *testing.T) {
	for i := range 200 {
		c := webcam("")
		o := open(t, c, 64, 16)
		go func() {
			for c.shoot(gray(64, 16, 1), 0) {
				runtime.Gosched() // on one processor the camera and the driver would run alone
			}
		}()
		if i%2 == 0 {
			next(t, o.frames)
		}
		if i%3 == 0 {
			go c.unplug()
		}
		o.Close()
		n := len(o.frames)
		c.free(t)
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
		{"open", unix.EACCES, device.ErrPermission, "usermod"},
		{"open", unix.EBUSY, device.ErrInUse, "/dev/video0"},
		{"S_FMT", unix.EBUSY, device.ErrInUse, "Brio 100 (/dev/video0)"},
		{"REQBUFS", unix.EBUSY, device.ErrInUse, ""},
		{"STREAMON", unix.EBUSY, device.ErrInUse, ""},
		{"STREAMON", unix.ENOSPC, device.ErrInUse, "another port"},
		{"STREAMON", unix.ENODEV, device.ErrNoCamera, ""},
		{"STREAMON", unix.EIO, unix.EIO, "camera: Brio 100"},
		{"QUERYBUF", unix.EINVAL, unix.EINVAL, ""},
		{"QBUF", unix.EIO, unix.EIO, ""},
		{"mmap", unix.ENOMEM, unix.ENOMEM, ""},
		{"S_PARM", unix.ENOTTY, nil, ""}, // one with one rate
	} {
		cam := webcam("Brio 100")
		d := newDriver(newFake(map[string]*fakeCam{"video0": cam}))
		if c.op != "open" {
			cam.errs = map[string]error{c.op: c.err}
		} else if _, err := d.find(); err == nil { // it is there, and then not
			cam.errs = map[string]error{c.op: c.err}
		}
		s, err := d.Open(t.Context(), device.Config{Width: 640, Height: 480, Rate: 30})
		if !errors.Is(err, c.is) || c.says != "" && !has(err, c.says) {
			t.Errorf("%s, %v: %v", c.op, c.err, err)
		}
		if s != nil {
			s.Close()
		}
		cam.free(t)
	}
	cam := webcam("")
	d := newDriver(newFake(map[string]*fakeCam{"video0": cam}))
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := d.Open(ctx, device.Config{}); err != context.Canceled || cam.starts != 0 {
		t.Errorf("a canceled Open: %v, and the light was on %d times", err, cam.starts)
	}
	if _, err := d.Open(t.Context(), device.Config{Device: "another"}); !errors.Is(err, device.ErrNoCamera) || !has(err, "another") {
		t.Errorf("a camera that is not there: %v", err)
	}
}

// An Open whose context ended has the camera until the kernel answers it. The next one
// waits for that, and is not told that another program has the camera.
func TestReopen(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := webcam("Brio 100")
		c.slow = make(chan bool)
		d := newDriver(newFake(map[string]*fakeCam{"video0": c}))
		open := func() (cancel func(), answer chan error) {
			ctx, cancel := context.WithCancel(t.Context())
			answer = make(chan error, 1)
			go func() {
				s, err := d.Open(ctx, device.Config{Width: 640, Height: 480})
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
		if cancel(); <-second != context.Canceled {
			t.Error("one that waits does not end with its context")
		}
		if len(third) != 0 {
			t.Fatalf("it does not wait: %v", <-third)
		}
		close(c.slow)
		if err := <-first; err != context.Canceled {
			t.Errorf("the first: %v", err)
		}
		if err := <-third; err != nil {
			t.Errorf("the last: %v", err)
		}
		c.free(t)
	})
}

func TestWatchers(t *testing.T) {
	sys := newFake(nil)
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
	d.Watch(func() {})()
	if sys.watches != 0 {
		t.Error("it watches for nobody, the second time")
	}
}

// The rest is of the real system, in folders of the test.

func TestLinuxWatch(t *testing.T) {
	dir := t.TempDir()
	l := linux{dev: dir}
	calls := make(chan bool, 100)
	stop := l.watch(func() { calls <- true })
	if stop == nil {
		t.Fatal("no inotify")
	}
	defer stop()
	touch := func(name string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	touch("ttyUSB0")
	touch("videoX")
	touch("video10")
	next(t, calls)
	touch("video9")
	next(t, calls)
	if err := os.Chmod(filepath.Join(dir, "video9"), 0o644); err != nil {
		t.Fatal(err)
	}
	next(t, calls)
	os.Remove(filepath.Join(dir, "video10"))
	next(t, calls)
	touch("video0")
	if n := l.nodes(); !slices.Equal(n, []string{"video0", "video9"}) {
		t.Errorf("%q", n)
	}
	if stop := (linux{dev: filepath.Join(dir, "none")}).watch(func() {}); stop != nil {
		t.Error("it watches a folder that is not there")
	}
}

func TestIdentity(t *testing.T) {
	dir := t.TempDir()
	write := func(path, text string) {
		t.Helper()
		path = filepath.Join(dir, path)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	link := func(node, to string) {
		t.Helper()
		if err := os.Symlink(filepath.Join(dir, to), filepath.Join(dir, "class", node, "device")); err != nil {
			t.Fatal(err)
		}
	}
	write("usb1/1-7/idVendor", "046d")
	write("usb1/1-7/idProduct", "094c")
	write("usb1/1-7/serial", "2520A")
	write("usb1/1-7/1-7:1.2/bInterfaceNumber", "02")
	write("usb1/1-8/idVendor", "1234")
	write("usb1/1-8/idProduct", "5678")
	write("usb1/1-8/1-8:1.0/bInterfaceNumber", "00")
	write("platform/isp/uevent", "")
	for node, to := range map[string]string{"video0": "usb1/1-7/1-7:1.2", "video1": "usb1/1-8/1-8:1.0", "video2": "platform/isp"} {
		write("class/"+node+"/index", "0")
		link(node, to)
	}
	l := linux{sys: filepath.Join(dir, "class")}
	for node, want := range map[string][2]string{
		"video0": {"usb-046d:094c-2520A-02", "0"}, "video1": {"usb-1234:5678-00", "0"}, "video2": {"", "0"}, "video3": {"", ""},
	} {
		if id, index := l.identity(node); id != want[0] || index != want[1] {
			t.Errorf("%s: %q, %q", node, id, index)
		}
	}
}

// A node waits for its file and for wake, and tells the errors of the kernel.
func TestNode(t *testing.T) {
	dir := t.TempDir()
	if err := unix.Mkfifo(filepath.Join(dir, "video0"), 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := linux{dev: dir}.open("video0")
	if err != nil {
		t.Fatal(err)
	}
	defer f.close()
	go f.wake()
	if ev, err := f.wait(time.Minute); ev != 0 || err != nil {
		t.Errorf("woken: %#x, %v", ev, err)
	}
	n := f.(*node)
	if _, err := unix.Write(n.fd, []byte("x")); err != nil {
		t.Fatal(err)
	}
	if ev, err := f.wait(time.Minute); ev != unix.POLLIN || err != nil {
		t.Errorf("a frame: %#x, %v", ev, err)
	}
	unix.Read(n.fd, make([]byte, 1))
	if ev, err := f.wait(time.Millisecond); ev != 0 || err != nil {
		t.Errorf("nothing came: %#x, %v", ev, err)
	}
	var c camera
	if captures, reads := c.query(f); captures || reads {
		t.Error("a pipe is a camera")
	}
	if _, err := (linux{dev: dir}).open("video1"); err != unix.ENOENT {
		t.Errorf("%v", err)
	}
}
