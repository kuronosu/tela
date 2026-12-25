package camera_test

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"testing"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/camera"
	"github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/telatest"
)

var (
	red  = color.RGBA{255, 0, 0, 255}
	blue = color.RGBA{0, 0, 255, 255}
)

// halves is a picture whose left half is red and the right one blue.
func halves(w, ht int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, ht))
	for y := range ht {
		for x := range w {
			if x < w/2 {
				img.SetRGBA(x, y, red)
			} else {
				img.SetRGBA(x, y, blue)
			}
		}
	}
	return img
}

// booth is a component with a camera.
type booth struct {
	*telatest.App
	cam   *camera.Camera
	opts  *tela.Value[[]camera.Option]
	shown *tela.Value[bool]
}

func mount(t *testing.T, opts []camera.Option, topts ...telatest.Option) *booth {
	t.Helper()
	b := &booth{}
	b.App = telatest.MountFunc(t, func() tela.Node {
		b.opts, b.shown = tela.UseValue(opts), tela.UseValue(true)
		if !b.shown.Get() {
			return h.Div()
		}
		return tela.C(func() tela.Node {
			b.cam = camera.UseCamera(b.opts.Get()...)
			return b.cam.View(h.Class("w-[100px]"))
		})
	}, append([]telatest.Option{telatest.Size(100, 80)}, topts...)...)
	return b
}

// at is a pixel of the window.
func (b *booth) at(x, y int) color.RGBA {
	r, g, bl, a := b.Screenshot().At(x, y).RGBA()
	return color.RGBA{uint8(r >> 8), uint8(g >> 8), uint8(bl >> 8), uint8(a >> 8)}
}

func (b *booth) light(t *testing.T, ids ...string) {
	t.Helper()
	on := b.Camera().On()
	if len(on) != len(ids) {
		t.Fatalf("on: %v, want %v", on, ids)
	}
	for i, d := range on {
		if d.ID != ids[i] {
			t.Fatalf("on: %v, want %v", on, ids)
		}
	}
}

func TestView(t *testing.T) {
	b := mount(t, []camera.Option{camera.Facing(camera.Back)})
	b.light(t, "back")
	b.Camera().Show(halves(200, 100))
	if w, ht := b.cam.Width.Get(), b.cam.Height.Get(); w != 200 || ht != 100 || !b.cam.Live.Get() || b.cam.Waiting.Get() {
		t.Errorf("%dx%d, live %v, waiting %v", w, ht, b.cam.Live.Get(), b.cam.Waiting.Get())
	}
	if d := b.cam.Device.Get(); d.Name != "Back camera" || d.Side != camera.Back {
		t.Errorf("the device is %v", d)
	}
	if l, r := b.at(10, 25), b.at(90, 25); l != red || r != blue {
		t.Errorf("left %v, right %v", l, r)
	}
	b.opts.Set([]camera.Option{camera.Facing(camera.Back), camera.Mirror(true)})
	if l, r := b.at(10, 25), b.at(90, 25); l != blue || r != red {
		t.Errorf("mirrored: left %v, right %v", l, r)
	}
	p, err := b.cam.Photo()
	if err != nil || !bytes.Equal(p.Pix, halves(200, 100).Pix) {
		t.Errorf("the photo is mirrored too, or %v", err)
	}
	b.ExpectIdle()
}

// Two components show one camera, which is opened once.
func TestTwoViews(t *testing.T) {
	app := telatest.MountFunc(t, func() tela.Node {
		cam := camera.UseCamera()
		view := tela.C(func() tela.Node { return cam.View(h.Class("w-[50px]")) })
		return h.Div(h.Class("flex"), view, view)
	}, telatest.Size(100, 80))
	app.Camera().Show(halves(200, 100))
	b := booth{App: app}
	for x, want := range map[int]color.RGBA{10: red, 40: blue, 60: red, 90: blue} {
		if got := b.at(x, 12); got != want {
			t.Errorf("at %d: %v, want %v", x, got, want)
		}
	}
	b.light(t, "front")
}

func TestLightGoesOut(t *testing.T) {
	b := mount(t, nil)
	b.light(t, "front")
	b.Camera().Show(halves(200, 100))
	b.cam.Close()
	b.light(t)
	if b.cam.Live.Get() || b.cam.Err.Get() != nil {
		t.Errorf("closed: live %v, %v", b.cam.Live.Get(), b.cam.Err.Get())
	}
	if c := b.at(10, 25); c == red {
		t.Error("the picture stays in the view of a closed camera")
	}
	if _, err := b.cam.Photo(); !errors.Is(err, camera.ErrNotOpen) {
		t.Errorf("a photo of a closed camera: %v", err)
	}
	b.cam.Open()
	b.light(t, "front")
	b.shown.Set(false)
	b.light(t)
	b.cam.Open() // of a component that is gone
	b.light(t)
}

func TestStartClosed(t *testing.T) {
	b := mount(t, []camera.Option{camera.StartClosed()})
	b.light(t)
	if b.cam.Waiting.Get() {
		t.Error("it waits")
	}
	b.opts.Set([]camera.Option{camera.StartClosed(), camera.DeviceID("back")})
	b.light(t)
	b.cam.Open()
	b.light(t, "back")
	b.opts.Set([]camera.Option{camera.StartClosed(), camera.DeviceID("front")})
	b.light(t, "front")
}

func TestErrors(t *testing.T) {
	var got []error
	b := mount(t, []camera.Option{camera.DeviceID("back"), camera.OnError(func(err error) { got = append(got, err) })})
	c := b.Camera()
	c.Refuse(camera.ErrPermission) // taken back while it is on
	b.light(t)
	if err := b.cam.Err.Get(); !errors.Is(err, camera.ErrPermission) || b.cam.Live.Get() {
		t.Errorf("refused: %v, live %v", err, b.cam.Live.Get())
	}
	if _, err := b.cam.Photo(); !errors.Is(err, camera.ErrPermission) {
		t.Errorf("a photo: %v", err)
	}
	for _, want := range []error{camera.ErrInUse, camera.ErrInsecure, camera.ErrUnsupported} {
		c.Refuse(want)
		b.cam.Open()
		b.light(t)
		if err := b.cam.Err.Get(); !errors.Is(err, want) {
			t.Errorf("%v, want %v", err, want)
		}
	}
	c.Refuse(nil)
	b.cam.Open()
	b.light(t, "back")
	if err := b.cam.Err.Get(); err != nil {
		t.Error(err)
	}
	c.Plug(telatest.CameraDevice{ID: "front", Name: "Front camera"})
	b.light(t)
	if err := b.cam.Err.Get(); !errors.Is(err, camera.ErrNoCamera) {
		t.Errorf("unplugged: %v", err)
	}
	if len(got) != 5 {
		t.Errorf("OnError got %v", got)
	}
}

func TestNoCamera(t *testing.T) {
	b := mount(t, nil, telatest.WithCameras())
	if err := b.cam.Err.Get(); !errors.Is(err, camera.ErrNoCamera) {
		t.Error(err)
	}
	if _, err := camera.Devices(); err != nil {
		t.Errorf("Devices of a computer without one: %v", err)
	}
}

func TestDevices(t *testing.T) {
	var list []camera.Device
	var open *tela.Value[bool]
	app := telatest.MountFunc(t, func() tela.Node {
		open = tela.UseValue(false)
		list = camera.UseDevices()
		if !open.Get() {
			return h.Div()
		}
		return tela.C(func() tela.Node { return camera.UseCamera().View() })
	})
	if len(list) != 2 || list[0] != (camera.Device{}) || len(app.Camera().On()) != 0 {
		t.Errorf("before the permission: %v, on %v", list, app.Camera().On())
	}
	open.Set(true)
	if on := app.Camera().On(); len(on) != 1 {
		t.Errorf("on: %v", on)
	}
	if len(list) != 2 || list[1].ID != "back" {
		t.Errorf("after it: %v", list)
	}
	app.Camera().Plug(list[0])
	if len(list) != 1 {
		t.Errorf("after one is gone: %v", list)
	}
}

func TestOnFrame(t *testing.T) {
	var sizes []int
	var gray *image.Gray
	b := mount(t, []camera.Option{camera.OnFrame(func(f *camera.Frame) {
		sizes = append(sizes, f.Width)
		gray = f.Gray()
	})})
	b.Camera().Show(halves(20, 10))
	if len(sizes) != 2 || sizes[1] != 20 || gray.GrayAt(0, 0).Y != 77 || gray.GrayAt(19, 9).Y != 29 {
		t.Fatalf("read %v, gray %v", sizes, gray.Pix)
	}
}

func TestJPEG(t *testing.T) {
	b := mount(t, nil)
	b.Camera().Show(halves(64, 32))
	data, err := b.cam.JPEG(90)
	if err != nil {
		t.Fatal(err)
	}
	img, err := jpeg.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if r, _, bl, _ := img.At(8, 8).RGBA(); img.Bounds().Dx() != 64 || r < 0xf000 || bl > 0x1000 {
		t.Errorf("%v, red %x and blue %x", img.Bounds(), r, bl)
	}
}
