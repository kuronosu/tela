package mf

import (
	"flag"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/camera/device"
)

// TestLiveCamera turns on the first camera of the computer, with its light, for a
// second at each size. It looks at the size, the rate and the average lightness of the
// pictures, and keeps none. It has to be asked for by its name: nobody expects the
// camera from all the live tests. In PowerShell:
//
//	$env:TELA_LIVE=1; $env:CGO_ENABLED=0; go test -count=1 -v -run LiveCamera ./internal/camera/device/mf
func TestLiveCamera(t *testing.T) {
	if os.Getenv("TELA_LIVE") != "1" || !strings.Contains(flag.Lookup("test.run").Value.String(), "LiveCamera") {
		t.Skip("set TELA_LIVE=1 and -run LiveCamera to turn on the camera of this computer")
	}
	d := Get()
	list, err := d.Devices()
	if err != nil || len(list) == 0 {
		t.Fatalf("no camera: %v", err)
	}
	for _, c := range list {
		t.Logf("%s, %s", c.Name, c.ID)
	}
	if src, err := (computer{}).open(list[0].ID); err != nil {
		t.Errorf("the first one: %v", err)
	} else {
		modes, err := src.modes()
		t.Logf("its modes: %+v, %v", modes, err)
		src.shut()
		src.free()
	}
	for _, size := range [][2]int{{640, 480}, {1280, 720}, {1920, 1080}} {
		type seen struct{ w, h, light int }
		frames := make(chan seen, 1000)
		began := time.Now()
		s, err := d.Open(limited(t), device.Config{Width: size[0], Height: size[1], Rate: 30,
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
		first := next(t, frames)
		t.Logf("%v: %dx%d, the first picture after %v, its lightness %d", size, first.w, first.h, time.Since(began).Round(time.Millisecond), first.light)
		time.Sleep(time.Second)
		n := len(frames)
		began = time.Now()
		s.Close()
		t.Logf("%d pictures in a second, off in %v", n, time.Since(began).Round(time.Millisecond))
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
