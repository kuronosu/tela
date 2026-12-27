package main

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"slices"
	"sync"
	"time"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/camera"
	. "github.com/kuronosu/tela/h"
)

// mustSee ends the check for an error of package camera, as skipped when there
// is no camera that this app may use.
func (t *T) mustSee(err error) {
	switch {
	case err == nil:
	case errors.Is(err, camera.ErrNoCamera), errors.Is(err, camera.ErrPermission), errors.Is(err, camera.ErrUnsupported),
		errors.Is(err, camera.ErrInUse), errors.Is(err, camera.ErrInsecure):
		t.skipf("%v", err)
	default:
		t.fatalf("%v", err)
	}
}

// pictures is what a camera gave: how many, the size of the last one, and what
// was wrong with one.
type pictures struct {
	mu          sync.Mutex
	n           int
	size, image image.Point
	gray        image.Point
}

func (p *pictures) take(f *camera.Frame) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.n++
	if size := image.Pt(f.Width, f.Height); size != p.size {
		// A copy of each size is enough to look at.
		p.size, p.image, p.gray = size, f.Image().Bounds().Size(), f.Gray().Bounds().Size()
	}
}

func (p *pictures) count() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.n
}

func (p *pictures) last() (size, img, gray image.Point) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.size, p.image, p.gray
}

// openCamera mounts a camera, opens it and waits for its first picture.
func (t *T) openCamera(opts ...camera.Option) (cam *camera.Camera, got *pictures) {
	got = &pictures{}
	opts = append(opts, camera.StartClosed(), camera.OnFrame(got.take))
	t.show(tela.C(func() tela.Node {
		cam = camera.UseCamera(opts...)
		return Div(Class("p-4"), cam.View(TestID("view"), Class("w-[320px] bg-black")))
	}))
	cam.Open()
	t.sees(cam, got)
	return cam, got
}

// sees waits for one more picture of a camera.
func (t *T) sees(cam *camera.Camera, got *pictures) {
	before := got.count()
	for end := time.Now().Add(10 * time.Second); got.count() == before || !cam.Live.Latest(); time.Sleep(10 * time.Millisecond) {
		t.mustSee(cam.Err.Latest())
		if time.Now().After(end) {
			if cam.Waiting.Latest() && asks() {
				t.skipf("still waiting after 10 s: nobody answered the question for the camera")
			}
			t.fatalf("no picture in 10 s, waiting %v", cam.Waiting.Latest())
		}
	}
}

// declared waits until Width and Height are the size of the pictures.
func (t *T) declared(cam *camera.Camera, got *pictures) image.Point {
	var size, img, gray, says image.Point
	t.wait("Width and Height say the size of the pictures", func() bool {
		size, img, gray = got.last()
		says = image.Pt(cam.Width.Latest(), cam.Height.Latest())
		return size == says
	})
	equal(t, "the size of the image of a frame", img, size)
	equal(t, "the size of its gray image", gray, size)
	return says
}

// cameraChecks are of the cameras of the device.
var cameraChecks = []check{
	{name: "the cameras are listed", run: func(t *T) {
		all, err := camera.Devices()
		t.mustSee(err)
		if len(all) == 0 {
			t.skipf("no camera")
		}
		seen := map[string]bool{}
		for _, d := range all {
			t.notef("%q, %v", d.Name, d.Side)
			// A browser says neither before the permission.
			if d.ID != "" && seen[d.ID] {
				t.errorf("two cameras have the ID %q", d.ID)
			}
			seen[d.ID] = true
		}
	}},
	{name: "gives pictures of the size it says", limit: 20 * time.Second, run: func(t *T) {
		cam, got := t.openCamera()
		size := t.declared(cam, got)
		from, start := got.count(), time.Now()
		t.waitFor("15 more pictures", 10*time.Second, func() bool { return got.count() >= from+15 })
		t.notef("%q gives %dx%d at %.0f a second", cam.Device.Latest().Name, size.X, size.Y,
			float64(got.count()-from)/time.Since(start).Seconds())
		t.wait("the view shows them", func() bool { return cam.Texture().Stats().Shown > 1 })
	}},
	{name: "pictures are upright on a phone", limit: 20 * time.Second, run: func(t *T) {
		if !phone() {
			t.skipf("only a phone turns them")
		}
		cam, got := t.openCamera()
		size := t.declared(cam, got)
		window := t.metrics().Size
		if (size.Y > size.X) != (window.H > window.W) {
			t.errorf("pictures of %dx%d in a window of %.0fx%.0f", size.X, size.Y, window.W, window.H)
		}
	}},
	{name: "another size", limit: 30 * time.Second, run: func(t *T) {
		at := func(w, h int) image.Point {
			cam, got := t.openCamera(camera.Size(w, h))
			return t.declared(cam, got)
		}
		small, large := at(320, 240), at(1280, 720)
		t.notef("%dx%d asked for 320x240, %dx%d for 1280x720", small.X, small.Y, large.X, large.Y)
		if small.X*small.Y > large.X*large.Y {
			t.errorf("the smaller size gives the larger pictures")
		}
	}},
	{name: "Facing picks a side", limit: 30 * time.Second, run: func(t *T) {
		// The names and sides may be hidden until a camera was opened.
		t.openCamera()
		all, err := camera.Devices()
		t.mustSee(err)
		tried := 0
		for _, side := range []camera.Side{camera.Front, camera.Back} {
			if !slices.ContainsFunc(all, func(d camera.Device) bool { return d.Side == side }) {
				t.notef("no camera looks %v", side)
				continue
			}
			cam, _ := t.openCamera(camera.Facing(side))
			equal(t, fmt.Sprintf("Facing(%v) opens %q, side", side, cam.Device.Latest().Name), cam.Device.Latest().Side, side)
			tried++
		}
		if tried == 0 {
			t.skipf("no camera says its side")
		}
	}},
	{name: "takes a photo", limit: 20 * time.Second, run: func(t *T) {
		cam, got := t.openCamera()
		size := t.declared(cam, got)
		photo, err := cam.Photo()
		t.mustSee(err)
		equal(t, "the size of the photo", photo.Bounds().Size(), size)
		data, err := cam.JPEG(85)
		t.mustSee(err)
		c, err := jpeg.DecodeConfig(bytes.NewReader(data))
		if err != nil {
			t.fatalf("the JPEG: %v", err)
		}
		equal(t, "the size of the JPEG", image.Pt(c.Width, c.Height), size)
	}},
	{name: "closes and opens again", limit: 30 * time.Second, run: func(t *T) {
		cam, got := t.openCamera()
		cam.Close()
		t.wait("it is not live", func() bool { return !cam.Live.Latest() })
		n := got.count()
		time.Sleep(300 * time.Millisecond) // time has to pass to see that no picture comes
		equal(t, "pictures after Close", got.count()-n, 0)
		if _, err := cam.Photo(); !errors.Is(err, camera.ErrNotOpen) {
			t.errorf("a photo of a closed camera: %v, want ErrNotOpen", err)
		}
		cam.Open()
		t.sees(cam, got)
	}},
}
