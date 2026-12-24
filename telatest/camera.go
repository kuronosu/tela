package telatest

import (
	"image"
	"image/draw"

	camera "github.com/kuronosu/tela/internal/camera/device"
)

// Cameras (ADR-372): each app has its own fake ones. They give a picture when the
// app opens them and when the test shows one, never by themselves, so an app with
// an open camera is idle.

func newCameras(cfg config) *camera.Fake {
	f := camera.NewFake()
	if cfg.cameras != nil {
		f.SetDevices(*cfg.cameras)
	}
	return f
}

// CameraDevice is camera.Device: a camera, and where it looks.
type CameraDevice = camera.Info

// Camera is the cameras of an app under test ([App.Camera]): what they see, whether
// the user allows them, and which there are.
type Camera struct{ a *App }

// Camera returns the app's cameras. They are the app's own, and no camera of the
// machine is ever turned on.
//
//	app.Click(telatest.ByRole("button", "Scan"))
//	app.Camera().Show(ticket)
//	app.Click(telatest.ByRole("button", "Take a photo"))
func (a *App) Camera() *Camera { return &Camera{a} }

// Show puts img in front of the cameras: those that are on give one picture of it,
// with its size and its pixels whatever size the app asked for, and one that is
// opened later starts with it. Before the first Show they see a gray of 640 by 480.
func (c *Camera) Show(img image.Image) {
	c.a.tb.Helper()
	b := img.Bounds()
	if b.Empty() {
		c.a.tb.Fatalf("telatest: Camera.Show: the picture is empty")
	}
	p := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(p, p.Rect, image.Black, image.Point{}, draw.Src) // a camera gives opaque pixels
	draw.Draw(p, p.Rect, img, b.Min, draw.Over)
	c.change(func() { c.a.sh.cams.Show(p) })
}

// Refuse makes opening a camera fail with err, one of package camera's:
// camera.ErrPermission, for a user who says no, camera.ErrInUse,
// camera.ErrInsecure or camera.ErrUnsupported. ErrPermission also turns off those
// that are on, as when the user takes it back. nil allows them again.
func (c *Camera) Refuse(err error) {
	c.a.tb.Helper()
	c.change(func() { c.a.sh.cams.Refuse(err) })
}

// On settles the app and returns the cameras whose light is on: none after the app
// closed them, nor after [App.Close].
func (c *Camera) On() []CameraDevice {
	c.a.tb.Helper()
	if !c.a.sh.closed {
		c.a.settleAfter()
	}
	return c.a.sh.cams.On()
}

// Devices returns the cameras of the computer: at first a front one ("front") and a
// back one ("back"), or those of [WithCameras]. The app sees their names and IDs
// once it opened one, as in a browser.
func (c *Camera) Devices() []CameraDevice { return c.a.sh.cams.List() }

// Plug replaces the cameras of the computer. One that is on and not among them is
// unplugged: the app gets camera.ErrNoCamera.
func (c *Camera) Plug(devices ...CameraDevice) {
	c.a.tb.Helper()
	c.change(func() { c.a.sh.cams.SetDevices(devices) })
}

func (c *Camera) change(f func()) {
	c.a.tb.Helper()
	c.a.mustRun()
	f()
	c.a.settleAfter()
}

// WithCameras mounts the app in a computer with these cameras instead of a front
// and a back one: with none, one without a camera.
func WithCameras(devices ...CameraDevice) Option {
	return func(c *config) { c.cameras = &devices }
}
