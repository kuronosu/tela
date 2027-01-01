//go:build js || (!telacpu && (amd64 || arm64) && (linux || windows || ios))

package gpu

import (
	"bytes"
	"fmt"
	"image"
	"testing"

	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/gfx/gfxtest"
)

// TestLargeImage draws images larger than the device's textures: with a
// small limit, under every kind of transform, and with the device's own.
// The pixels are the rasterizer's within the general rule, and those of a
// renderer whose textures hold the image, but for the last bit of a
// coordinate; a render of a region has the pixels of the full one.
func TestLargeImage(t *testing.T) {
	img := tilePicture(700, 531)
	src := gfx.Rect{X0: 33, Y0: 20.5, X1: 650.25, Y1: 500}
	scene := func(m gfx.Affine, sampling gfx.Sampling, layer bool) *gfx.DisplayList {
		return gfxtest.Build(func(b *gfx.Builder) {
			b.FillRect(gfx.RectXYWH(0, 0, 400, 300), gfx.RGB8(230, 240, 250))
			b.PushTransform(m)
			b.PushClipRRect(gfx.NewRRect(gfx.RectXYWH(4, 3, 640, 500), 24))
			b.DrawImage(img, gfx.Rect{}, gfx.RectXYWH(0.3, 0.7, 700, 531), sampling)
			b.PopClip()
			if layer {
				b.PushLayer(0.7, gfx.Multiply, gfx.Blur{StdDev: 2})
			}
			b.DrawImage(img, src, gfx.RectXYWH(20, 30, 90, 80), sampling)
			if layer {
				b.PopLayer()
			}
			b.PopTransform()
		})
	}
	transforms := map[string]gfx.Affine{
		"as it is":     gfx.Identity,
		"moved":        gfx.Translate(-290.4, -210.3),
		"enlarged":     gfx.Translate(-900, -700).Mul(gfx.Scale(3.3, 2.7)),
		"reduced":      gfx.Scale(0.537, 0.553),
		"much reduced": gfx.Scale(0.031, 0.027),
		"mirrored":     gfx.Affine{-0.9, 0, 0, 1.1, 500, -20},
		"turned":       gfx.Translate(120, -200).Mul(gfx.Rotate(0.7)),
		"skewed":       gfx.Affine{0.8, 0.3, -0.5, 0.9, 100, -60},
	}
	eachDevice(t, func(t *testing.T, dev Device) {
		const w, h = 400, 300
		target, err := dev.NewTarget(w, h)
		if err != nil {
			t.Fatal(err)
		}
		defer target.Close()
		for _, lim := range []int{minImageTile, 512} {
			var r Renderer
			r.enc.Limits.MaxTextureSize = lim
			for name, m := range transforms {
				for _, sampling := range []gfx.Sampling{gfx.SampleLinear, gfx.SampleNearest} {
					what := fmt.Sprintf("%s, sampling %d, textures of %d", name, sampling, lim)
					dl := scene(m, sampling, lim > w) // a layer needs a texture of its size
					res, err := r.Render(target, dl, Options{Clear: &gfx.White})
					if err != nil {
						t.Fatal(err)
					}
					if res.Unsupported != nil {
						t.Fatalf("%s: not drawn: %v", what, res.Unsupported)
					}
					full := readAll(t, target)
					roomy, _ := renderGPU(t, dev, w, h, dl, Options{Clear: &gfx.White})
					if sampling == gfx.SampleLinear {
						within(t, what, full, renderCPU(w, h, dl, 1, gfx.White))
						// A weight may round the other way along each axis.
						if m := compare(full, roomy); m.Max > 2 {
							t.Errorf("%s: %d levels from one texture at %v", what, m.Max, m.Worst)
						}
					} else {
						// So may a center on the boundary of two pixels,
						// which then takes the color of the other one.
						for _, ref := range []*image.RGBA{roomy, renderCPU(w, h, dl, 1, gfx.White)} {
							if m := compare(full, ref); m.Over2 > 1e-4 {
								t.Errorf("%s: %.4f%% of the pixels are others, by %d levels at %v", what, 100*m.Over2, m.Max, m.Worst)
							}
						}
					}
					if _, err := r.Render(target, nil, Options{Clear: &gfx.Black}); err != nil {
						t.Fatal(err)
					}
					for _, region := range []image.Rectangle{image.Rect(0, 0, 137, h), image.Rect(137, 0, w, 111), image.Rect(137, 111, w, h)} {
						if _, err := r.Render(target, dl, Options{Clear: &gfx.White, Region: region}); err != nil {
							t.Fatal(err)
						}
					}
					if got := readAll(t, target); !bytes.Equal(got.Pix, full.Pix) {
						p := firstDifference(got, full)
						t.Errorf("%s: drawn by regions, the pixel at %v is %v, want %v", what, p, got.RGBAAt(p.X, p.Y), full.RGBAAt(p.X, p.Y))
					}
					r.EndFrame()
				}
			}
		}

		// The device's own limit.
		long := tilePicture(dev.MaxTargetSize()+60, 40)
		dl := gfxtest.Build(func(b *gfx.Builder) {
			b.DrawImage(long, gfx.Rect{}, gfx.RectXYWH(float32(w-long.Width()), 10, float32(long.Width()), 40), gfx.SampleLinear)
			b.DrawImage(long, gfx.Rect{}, gfx.RectXYWH(0, 60, float32(long.Width()), 40), gfx.SampleLinear)
		})
		got, res := renderGPU(t, dev, w, h, dl, Options{Clear: &gfx.White})
		if res.Unsupported != nil {
			t.Fatalf("an image of %d pixels: not drawn: %v", long.Width(), res.Unsupported)
		}
		dump(t, "large_"+deviceLabel(dev.Name()), got, renderCPU(w, h, dl, 1, gfx.White))
		within(t, "an image longer than the device's textures", got, renderCPU(w, h, dl, 1, gfx.White))
	})
}

// firstDifference returns the first pixel where two images of a size differ.
func firstDifference(a, b *image.RGBA) image.Point {
	i := 0
	for a.Pix[i] == b.Pix[i] {
		i++
	}
	return image.Pt(i%a.Stride/4, i/a.Stride)
}
