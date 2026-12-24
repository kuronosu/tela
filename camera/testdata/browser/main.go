//go:build js

// The app of TestLiveCamera, which the page drives with the functions of
// window.cam.
package main

import (
	"errors"
	"fmt"
	"image"
	"syscall/js"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/camera"
	"github.com/kuronosu/tela/h"
)

var errorNames = map[error]string{
	camera.ErrPermission: "permission", camera.ErrInsecure: "insecure", camera.ErrNoCamera: "none",
	camera.ErrInUse: "in use", camera.ErrUnsupported: "unsupported", camera.ErrNotOpen: "not open",
}

func nameOf(err error) string {
	for e, name := range errorNames {
		if errors.Is(err, e) {
			return name
		}
	}
	return ""
}

func app() tela.Node {
	shown := tela.UseValue(false)
	devices := camera.UseDevices()
	page := js.Global().Get("Object").New()
	set := func(name string, f func(a []js.Value) any) {
		page.Set(name, js.FuncOf(func(_ js.Value, a []js.Value) any { return f(a) }))
	}
	set("show", func(a []js.Value) any { shown.Set(a[0].Bool()); return nil })
	set("devices", func([]js.Value) any {
		s := ""
		for _, d := range devices {
			s += fmt.Sprintf("%q %v;", d.Name, d.ID != "")
		}
		return s
	})
	js.Global().Set("cam", page)
	if !shown.Get() {
		return h.Div()
	}
	return tela.C(viewer)
}

var frames, grayLeft, grayRight int

func viewer() tela.Node {
	mirror := tela.UseValue(false)
	read := tela.UseValue(false)
	size := tela.UseValue(image.Pt(1280, 720))
	opts := []camera.Option{camera.Size(size.Get().X, size.Get().Y), camera.Mirror(mirror.Get()), camera.FrameRate(30)}
	if read.Get() {
		opts = append(opts, camera.OnFrame(func(f *camera.Frame) {
			g := f.Gray()
			frames++
			grayLeft, grayRight = int(g.GrayAt(f.Width/4, f.Height/2).Y), int(g.GrayAt(3*f.Width/4, f.Height/2).Y)
		}))
	}
	c := camera.UseCamera(opts...)
	page := js.Global().Get("cam")
	set := func(name string, f func(a []js.Value) any) {
		page.Set(name, js.FuncOf(func(_ js.Value, a []js.Value) any { return f(a) }))
	}
	set("mirror", func(a []js.Value) any { mirror.Set(a[0].Bool()); return nil })
	set("size", func(a []js.Value) any { size.Set(image.Pt(a[0].Int(), a[1].Int())); return nil })
	set("read", func(a []js.Value) any { read.Set(a[0].Bool()); return nil })
	set("gray", func([]js.Value) any { return fmt.Sprint(frames > 0, " ", grayLeft, " ", grayRight) })
	set("open", func([]js.Value) any { c.Open(); return nil })
	set("close", func([]js.Value) any { c.Close(); return nil })
	set("live", func([]js.Value) any { return c.Live.Latest() })
	set("err", func([]js.Value) any {
		if err := c.Err.Latest(); err != nil {
			return nameOf(err) + ": " + err.Error()
		}
		return ""
	})
	set("submitted", func([]js.Value) any { return int(c.Texture().Stats().Submitted) })
	set("photo", func([]js.Value) any { // its size, and two pixels
		img, err := c.Photo()
		if err != nil {
			return nameOf(err)
		}
		return fmt.Sprint(img.Rect.Dx(), " ", img.Rect.Dy(), " ", color(img, 1), " ", color(img, 3))
	})
	set("jpeg", func([]js.Value) any {
		b, err := c.JPEG(85)
		if err != nil {
			return nil
		}
		a := js.Global().Get("Uint8Array").New(len(b))
		js.CopyBytesToJS(a, b)
		return a
	})
	return c.View(h.Class("w-full h-full object-contain"))
}

// color names the pixel at a quarter of the width.
func color(img *image.RGBA, quarter int) string {
	p := img.RGBAAt(img.Rect.Dx()*quarter/4, img.Rect.Dy()/2)
	switch {
	case p.R > 200 && p.G < 60 && p.B < 60:
		return "red"
	case p.B > 200 && p.G < 60 && p.R < 60:
		return "blue"
	}
	return fmt.Sprint(p)
}

func main() {
	tela.Run(tela.App{Title: "camera", Root: tela.C(app)})
}
