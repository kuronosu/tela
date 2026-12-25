package main

import (
	"context"
	"image"
	"time"

	"github.com/kuronosu/tela"
)

// choice is what the controls of the window have chosen.
type choice struct {
	pic    picture
	mode   Mode
	paused bool
	speed  float64
	// still is a picture that no loop draws: a snapshot, or reduced motion,
	// until Play or the camera turns.
	still bool
}

// useFrames has tex show what is chosen, as the camera that in moves sees it, and
// returns what to say of its frames.
// It is a hook. A still is drawn here, in software, when the size or the choice
// changes; else a loop (stream) draws into tex until the component unmounts or
// another renderer is chosen.
func useFrames(tex *tela.Texture, in *tela.GameInput, ctl *controls, d Demo, c choice) *tela.Value[Status] {
	status := tela.UseValue(Status{Still: d.Still, Device: deviceName(tela.TextureDevice{})})

	drawn := func(size tela.TextureSize) {
		if w, h, ok := drawStill(tex, size, ctl.picture(), d.At); ok {
			status.Update(func(s Status) Status {
				return Status{Still: d.Still, Device: s.Device, Painter: softwareName, Size: size, Width: w, Height: h}
			})
		}
	}
	tela.UseLayoutEffect(func() func() {
		tex.OnResize(func(size tela.TextureSize) {
			if c.still {
				drawn(size)
				return
			}
			ctl.changed()
		})
		return nil
	}, c.still)
	tela.UseEffect(func() func() {
		if c.pic != ctl.picture() {
			ctl.show(c.pic)
			if c.still {
				drawn(tex.Size())
			}
		}
		return nil
	}, c.pic)
	tela.UseEffect(func() func() {
		ctl.set(c.paused, c.speed)
		return nil
	}, c.paused, c.speed)
	// The loop draws with one renderer; another choice starts another.
	tela.UseGo(func(ctx context.Context) {
		if !c.still {
			stream(ctx, tex, in, ctl, c.mode, status.Set)
			return
		}
		// Not where the still is drawn, on the UI thread: Device waits for
		// the GPU to open.
		name := deviceName(tex.Device())
		status.Update(func(s Status) Status { s.Device = name; return s })
	}, c.mode, c.still)
	return status
}

// drawStill shows the scene at a time, drawn in software before the frame
// that shows it is painted (Texture.OnResize).
func drawStill(tex *tela.Texture, size tela.TextureSize, pic picture, at time.Duration) (w, h int, ok bool) {
	if size.Width == 0 {
		return 0, 0, false
	}
	w, h = frameSize(size, pic.percent, frameLimit)
	u := sceneAt(pic.scene, at, camera{}, w, h)
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	drawScene(img, &u)
	tex.SubmitImage(img, func() {})
	return w, h, true
}
