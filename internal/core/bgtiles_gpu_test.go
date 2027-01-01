//go:build !telacpu && (linux || windows) && (amd64 || arm64)

package core

import (
	"fmt"
	"image"
	"testing"

	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/gfx/gpu"
	"github.com/kuronosu/tela/internal/gfx/gpu/gputest"
	"github.com/kuronosu/tela/internal/vk"
)

// TestGPUManyBackgroundTiles: the frames of a page of tiles that is scrolled,
// drawn by the GPU, are the CPU rasterizer's.
func TestGPUManyBackgroundTiles(t *testing.T) {
	registerMediaAssets(t)
	gputest.EachDevice(t, func(t *testing.T, dev gpu.Device) {
		for _, scale := range []float64{1, 1.25, 2} {
			for i, classes := range []string{
				dotted + "bg-[size:4px_4px]",
				gridLines + "bg-[size:7.3px_5px] rounded-[30px]",
				dotted + "bg-[size:4.1px_4.1px] bg-repeat-round",
				"bg-[url(img/tile.png)] bg-[size:5px_4px]",
				"bg-blue-500 mask-[radial-gradient(#000_1.15px,transparent_1.15px)] mask-size-[4px_4px]",
				"bg-[linear-gradient(90deg,#000_0.45px,transparent_0.45px)] bg-[size:3px_100%] h-[20000px]",
				dotted + "bg-[size:4px_4px] rotate-3",
			} {
				t.Run(fmt.Sprintf("%d/%g", i, scale), func(t *testing.T) {
					x := newGPURig(t, dev, Options{Root: Component(func() Node {
						return div(Key("list"), Class("h-screen overflow-y-auto bg-white"), div(Class("h-[1200px] "+classes)))
					})}, 400, 300, scale)
					x.drain()
					x.check("mount")
					s := keyed(x.h.Tree(), "list").box.scr
					for _, dy := range []float32{5, 131, -7} {
						x.h.Tree().setScroll(s, s.pos.Add(gfx.Point{Y: dy}))
						x.step(fmt.Sprintf("scroll by %g", dy))
					}
					x.c.finish(x.h)
					t.Log(x.c.summary())
				})
			}
		}
	})
}

// BenchmarkDotsGPU renders a page of dots on every device: the whole window
// and the strip a scroll of 5 px exposes.
func BenchmarkDotsGPU(b *testing.B) {
	gputest.Need(b)
	inst, err := vk.NewInstance(vk.InstanceConfig{AppName: "tela gpu benchmarks"})
	if err != nil {
		b.Fatal(err)
	}
	defer inst.Destroy()
	devices, err := inst.Devices()
	if err != nil {
		b.Fatal(err)
	}
	for _, info := range devices {
		dev, err := gpu.OpenVulkan(inst, info)
		if err != nil {
			b.Fatal(err)
		}
		b.Run(gputest.Label(info.Name), func(b *testing.B) {
			eachDots(b, func(b *testing.B, size int, w, h float32) {
				tr := newTestTree(b, w, h, dots(size), nil)
				dl, _ := tr.Frame()
				target, err := dev.NewTarget(int(w), int(h))
				if err != nil {
					b.Fatal(err)
				}
				defer target.Close()
				all := image.Rect(0, 0, int(w), int(h))
				strip := all
				strip.Min.Y = strip.Max.Y - 5
				for _, r := range []struct {
					name string
					rect image.Rectangle
				}{{"whole", all}, {"scroll", strip}} {
					b.Run(r.name, func(b *testing.B) {
						var rd gpu.Renderer
						defer rd.Trim()
						for b.Loop() {
							if _, err := rd.Render(target, dl, gpu.Options{Region: r.rect, Clear: &gfx.White}); err != nil {
								b.Fatal(err)
							}
						}
					})
				}
			})
		})
		dev.Close()
	}
}
