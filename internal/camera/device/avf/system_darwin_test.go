package avf

import (
	"flag"
	"os"
	"strings"
	"testing"
	"time"
	"unsafe"

	"github.com/kuronosu/tela/internal/camera/device"
	"github.com/kuronosu/tela/internal/darwin"
)

// It loads AVFoundation and lists the cameras with their formats. It turns none on and
// asks the user for nothing.
func TestSystem(t *testing.T) {
	sys := Get().sys // the class of the delegate exists once in a process
	list, err := sys.cameras()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range list {
		t.Logf("%+v", c)
		src, err := sys.open(c.ID)
		if err != nil {
			t.Error(err)
			continue
		}
		for _, f := range src.formats() {
			t.Logf("%q %dx%d %v", []byte{byte(f.kind >> 24), byte(f.kind >> 16), byte(f.kind >> 8), byte(f.kind)}, f.width, f.height, f.rates)
		}
		src.stop()
	}
	if _, err := sys.open("none"); err == nil {
		t.Error("a camera that is not there")
	}
	// A CMTime goes to an NSValue and back.
	defer darwin.Pool()()
	want := durationOf(24)
	var got cmTime
	darwin.Send(valueOf(want), darwin.Sel("getValue:size:"), unsafe.Pointer(&got), uint(unsafe.Sizeof(got)))
	if got != want {
		t.Errorf("%+v, not %+v", got, want)
	}
}

// All that show a camera that is unplugged are told.
func TestFind(t *testing.T) {
	m := &mac{running: map[darwin.ID]*session{1: {id: "a"}, 2: {id: "b"}, 3: {id: "a"}}}
	if l := m.find(func(s *session) bool { return s.id == "a" }); len(l) != 2 || l[0] == l[1] {
		t.Errorf("%d sessions", len(l))
	}
	if l := m.find(func(s *session) bool { return s.id == "c" }); len(l) != 0 {
		t.Errorf("%d sessions of none", len(l))
	}
}

// TestLiveCamera turns on the first camera of the Mac, with its light, for a second at
// each size. It looks at the size, the rate and the average lightness of the pictures,
// and keeps none. It has to be asked for by its name: nobody expects the camera from all
// the live tests. macOS asks in the name of the terminal.
//
//	TELA_LIVE=1 CGO_ENABLED=0 go test -count=1 -v -run LiveCamera ./internal/camera/device/avf
func TestLiveCamera(t *testing.T) {
	if os.Getenv("TELA_LIVE") != "1" || !strings.Contains(flag.Lookup("test.run").Value.String(), "LiveCamera") {
		t.Skip("set TELA_LIVE=1 and -run LiveCamera to turn on the camera of this computer")
	}
	d := Get()
	list, err := d.Devices()
	if err != nil || len(list) == 0 {
		t.Fatalf("no camera: %v", err)
	}
	t.Logf("the cameras: %+v", list)
	for _, size := range [][2]int{{640, 480}, {1280, 720}, {1920, 1080}} {
		type seen struct{ w, h, light int }
		frames := make(chan seen, 1000)
		began := time.Now()
		s, err := d.Open(t.Context(), device.Config{Width: size[0], Height: size[1], Rate: 30,
			Frame: func(f device.Frame) {
				sum := 0
				for y := range f.Height {
					for _, v := range f.Planes[0][y*f.Stride[0]:][:f.Width] {
						sum += int(v)
					}
				}
				frames <- seen{f.Width, f.Height, sum / (f.Width * f.Height)}
				f.Done()
			},
			Failed: func(err error) { t.Error(err) }})
		if err != nil {
			t.Fatal(err)
		}
		select {
		case first := <-frames:
			t.Logf("%v: %dx%d, the first picture after %v, its lightness %d", size, first.w, first.h, time.Since(began).Round(time.Millisecond), first.light)
		case <-time.After(10 * time.Second):
			s.Close()
			t.Fatal("no picture came")
		}
		time.Sleep(time.Second)
		n, light := len(frames), 0
		for range n {
			light = (<-frames).light
		}
		began = time.Now()
		s.Close()
		t.Logf("%d pictures in a second, the last one's lightness %d, off in %v", n, light, time.Since(began).Round(time.Millisecond))
		after := len(frames)
		time.Sleep(200 * time.Millisecond)
		if len(frames) != after {
			t.Error("pictures come after Close")
		}
		if n == 0 {
			t.Error("it gave one picture")
		}
	}
}
