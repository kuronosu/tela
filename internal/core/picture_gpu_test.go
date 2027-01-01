//go:build !telacpu && (linux || windows) && (amd64 || arm64)

package core

import (
	"fmt"
	"testing"

	"github.com/kuronosu/tela/internal/canvas"
	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/gfx/gpu"
	"github.com/kuronosu/tela/internal/gfx/gpu/gputest"
)

// TestGPUPicture: every frame of a zoom drawn by the GPU, with a board that
// changes too, is the CPU rasterizer's; its sharp frame comes after some that
// draw nothing new on the screen, and the pictures go with it.
func TestGPUPicture(t *testing.T) {
	gputest.EachDevice(t, func(t *testing.T, dev gpu.Device) {
		for _, scale := range []float64{1, 2} {
			t.Run(fmt.Sprint(scale), func(t *testing.T) {
				in := zoomAppState{draws: func(c *canvas.Canvas, more int) {
					pictureBoard(c)
					for i := range more {
						c.FillStyle = gfx.RGB8(255, 0, 0)
						c.FillRect(1000+float64(20*i), 1020, 16, 16)
					}
				}}
				x := newGPURig(t, dev, Options{Root: zoomApp{&in, "will-change-transform"}}, 400, 300, scale)
				x.drain()
				x.check("mount")
				tr := x.h.Tree()
				shown, warm := 0, 0
				for i := range 120 {
					if i < 60 {
						in.more.Set(i / 10)
						in.view.Set(zoomed(i))
					}
					x.step(fmt.Sprintf("frame %d", i))
					if now := x.b.Now(); i >= 60 {
						if at, ok := tr.NextDeadline(); ok && at <= now {
							tr.TickGestures(now)
						}
					}
					if l := tr.lay.pics; len(l) > 0 && l[0].shown {
						shown++
						if l[0].atRest {
							warm++
						}
					}
				}
				if shown < 60 || warm == 0 {
					t.Errorf("%d frames with pictures, %d of them at rest; want 60 or more, and some", shown, warm)
				}
				if n := len(tr.lay.pics); n != 0 {
					t.Errorf("%d boxes with pictures at rest", n)
				}
				x.settle("rest")
				x.c.finish(x.h)
				t.Log(x.c.summary())
			})
		}
	})
}
