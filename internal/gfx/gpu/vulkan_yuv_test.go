//go:build telagpu && (linux || windows)

package gpu

import (
	"bytes"
	"fmt"
	"image"
	"math/rand/v2"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/gfx/gfxtest"
	"github.com/kuronosu/tela/internal/vk"
)

// noisePicture returns a picture of random samples, most of them out of the
// gamut, with garbage above the samples' bits and padded rows: what
// stresses the integers of the conversion most.
func noisePicture(w, h int, chroma gfx.YUVChroma, depth int, m gfx.YUVMatrix, full bool, seed uint64) *gfx.YUV {
	rng := rand.New(rand.NewPCG(seed, 1))
	p := &gfx.YUV{Width: w, Height: h, Chroma: chroma, Depth: depth, Matrix: m, Full: full}
	for i := range p.NumPlanes() {
		pw, ph := p.PlaneSize(i)
		p.Stride[i] = pw*p.SampleBytes() + 3
		p.Planes[i] = make([]byte, (ph-1)*p.Stride[i]+pw*p.SampleBytes())
		for k := range p.Planes[i] {
			p.Planes[i][k] = byte(rng.Uint32())
		}
	}
	return p
}

// yuvPictures are pictures of every layout, depth, matrix and range, of odd
// and even sizes, as bars and as noise.
func yuvPictures() []*gfx.YUV {
	var out []*gfx.YUV
	n := uint64(0)
	for _, chroma := range []gfx.YUVChroma{gfx.YUV420, gfx.YUV422, gfx.YUV440, gfx.YUV444, gfx.YUV400} {
		for _, depth := range []int{8, 10, 12} {
			for _, m := range []gfx.YUVMatrix{gfx.BT601, gfx.BT709, gfx.BT2020} {
				for _, full := range []bool{false, true} {
					n++
					w, h := 61+int(n%4), 37+int(n/4%3)
					out = append(out, gfxtest.YUVBars(w, h, chroma, depth, m, full), noisePicture(w, h, chroma, depth, m, full, n))
				}
			}
		}
	}
	return append(out, noisePicture(1, 1, gfx.YUV420, 8, gfx.BT709, false, 1), noisePicture(3, 2, gfx.YUV420, 10, gfx.BT601, true, 2))
}

// TestYUVExact draws pictures of every kind pixel for pixel, with the
// bilinear filter and with the nearest pixel: the GPU's conversion is the
// rasterizer's, to the bit.
func TestYUVExact(t *testing.T) {
	pics := yuvPictures()
	eachDevice(t, func(t *testing.T, dev Device) {
		var r Renderer
		target, err := dev.NewTarget(70, 45)
		if err != nil {
			t.Fatal(err)
		}
		defer target.Close()
		for i, p := range pics {
			want := gfx.NewYUVImage(p, 0).Pix()
			for _, s := range []gfx.Sampling{gfx.SampleLinear, gfx.SampleNearest} {
				img := gfx.NewYUVImage(p, 0)
				dl := gfxtest.Build(func(b *gfx.Builder) {
					b.DrawImage(img, gfx.Rect{}, gfx.RectXYWH(0, 0, float32(p.Width), float32(p.Height)), s)
				})
				res, err := r.Render(target, dl, Options{Clear: &gfx.White})
				if err != nil {
					t.Fatal(err)
				}
				if len(res.Unsupported) > 0 {
					t.Fatalf("not drawn: %v", res.Unsupported)
				}
				got := image.NewRGBA(image.Rect(0, 0, p.Width, p.Height))
				if err := target.ReadPixels(got, got.Rect); err != nil {
					t.Fatal(err)
				}
				if !bytes.Equal(got.Pix, want) {
					m := compare(got, &image.RGBA{Pix: want, Stride: 4 * p.Width, Rect: got.Rect})
					t.Errorf("picture %d (%dx%d %v, %d bits, %v, full %v), %v: differs by up to %d at %v",
						i, p.Width, p.Height, p.Chroma, p.Depth, p.Matrix, p.Full, s, m.Max, m.Worst)
				}
			}
		}
	})
}

// TestYUVScene compares the YUV scene with the rasterizer's at scale 1: the
// panels drawn pixel for pixel are its pixels to the bit. (TestCompare
// compares it at every scale with the tolerance of every scene.)
func TestYUVScene(t *testing.T) {
	s := testScene{Scene: gfxtest.YUVScene, clear: gfx.White}
	dl := s.displayList()
	eachDevice(t, func(t *testing.T, dev Device) {
		gpu, res := renderGPU(t, dev, s.W, s.H, dl, Options{Clear: &s.clear})
		if len(res.Unsupported) > 0 {
			t.Fatalf("not drawn: %v", res.Unsupported)
		}
		cpu := renderCPU(s.W, s.H, dl, 1, s.clear)
		dump(t, "yuv_exact_"+deviceLabel(dev.Name()), gpu, cpu)
		for i, r := range gfxtest.YUVExact() {
			rect := image.Rect(int(r.X0), int(r.Y0), int(r.X1), int(r.Y1))
			if m := compare(gpu.SubImage(rect).(*image.RGBA), cpu.SubImage(rect).(*image.RGBA)); m.Max != 0 {
				t.Errorf("panel %d differs by up to %d at %v", i, m.Max, m.Worst)
			}
		}
		m := compare(gpu, cpu)
		t.Logf("the whole scene: largest difference %d, %.3f%% of the pixels by more than 1 level", m.Max, 100*m.Over1)
	})
}

// TestYUVStream shows frames of a stream of pictures: each frame's pixels,
// in the texture of the frame before (no image is created after the
// second), and with the CPU's conversion when the planes would not fit the
// device's textures.
func TestYUVStream(t *testing.T) {
	const w, h = 641, 361
	eachDevice(t, func(t *testing.T, dev Device) {
		d := dev.(*vkDevice)
		target, err := dev.NewTarget(w, h)
		if err != nil {
			t.Fatal(err)
		}
		defer target.Close()
		var r Renderer
		made := 0
		for n := range 6 {
			if n == 2 {
				made = d.made
			}
			p := noisePicture(w, h, gfx.YUV420, 10, gfx.BT709, false, uint64(n))
			img := gfx.NewYUVImage(p, 9)
			if _, err := r.Render(target, drawFull(img, w, h), Options{}); err != nil {
				t.Fatal(err)
			}
			r.EndFrame()
			if got := readAll(t, target); !bytes.Equal(got.Pix, gfx.NewYUVImage(p, 0).Pix()) {
				t.Fatalf("frame %d: the pixels are not its", n)
			}
			if tw, th, _, _ := YUVTexture(p); r.Memory().Images != int64(2*tw*th) {
				t.Fatalf("frame %d: %d bytes of images, want one texture of planes", n, r.Memory().Images)
			}
		}
		if d.made != made {
			t.Errorf("%d images created after the second frame of the stream", d.made-made)
		}
		// Planes taller than the textures: the pixels converted by the CPU.
		var small Renderer
		small.enc.Limits.MaxTextureSize = 700
		p := noisePicture(w, h, gfx.YUV444, 8, gfx.BT601, true, 7) // 641x1083
		res, err := small.Render(target, drawFull(gfx.NewYUVImage(p, 0), w, h), Options{})
		if err != nil || len(res.Unsupported) > 0 {
			t.Fatalf("%v, not drawn: %v", err, res.Unsupported)
		}
		if got := readAll(t, target); !bytes.Equal(got.Pix, gfx.NewYUVImage(p, 0).Pix()) {
			t.Error("the pixels of a picture too tall for the planes' texture are not its")
		}
	})
}

// drawFull draws img over a w x h target.
func drawFull(img *gfx.Image, w, h int) *gfx.DisplayList {
	return gfxtest.Build(func(b *gfx.Builder) {
		b.DrawImage(img, gfx.Rect{}, gfx.RectXYWH(0, 0, float32(w), float32(h)), gfx.SampleLinear)
	})
}

// BenchmarkYUV measures a window frame that shows a new frame of a video,
// 4:2:0 at 8 bits: at its size, its planes uploaded and converted (upload)
// and the same frame drawn again (draw: the conversion alone); at half its
// size, drawn again (half: four pixels converted per pixel shown). And, to
// compare, the frame's pixels drawn again as an image (rgba, rgba_half).
// The time is the device's, the wait for the GPU included; the
// rasterizer's conversion is gfx's BenchmarkYUV.
func BenchmarkYUV(b *testing.B) {
	if err := vk.Load(); err != nil {
		b.Skipf("Vulkan is not available: %v", err)
	}
	inst, err := vk.NewInstance(vk.InstanceConfig{AppName: "tela gpu benchmarks"})
	if err != nil {
		b.Skipf("no Vulkan instance: %v", err)
	}
	defer inst.Destroy()
	devices, err := inst.Devices()
	if err != nil {
		b.Fatal(err)
	}
	modes := []struct {
		name               string
		upload, rgba, half bool
	}{{"upload", true, false, false}, {"draw", false, false, false}, {"half", false, false, true},
		{"rgba", false, true, false}, {"rgba_half", false, true, true}}
	for _, info := range devices {
		dev, err := OpenVulkan(inst, info)
		if err != nil {
			b.Fatal(err)
		}
		for _, size := range []struct {
			name string
			w, h int
		}{{"1080p", 1920, 1080}, {"4K", 3840, 2160}} {
			pics := [2]*gfx.YUV{
				gfxtest.YUVBars(size.w, size.h, gfx.YUV420, 8, gfx.BT709, false),
				noisePicture(size.w, size.h, gfx.YUV420, 8, gfx.BT709, false, 1),
			}
			rgba := gfx.NewStreamImage(size.w, size.h, gfx.NewYUVImage(pics[0], 0).Pix(), true, 6)
			for _, mode := range modes {
				b.Run(fmt.Sprintf("%s/%s/%s", deviceLabel(info.Name), size.name, mode.name), func(b *testing.B) {
					w, h := size.w, size.h
					if mode.half {
						w, h = w/2, h/2
					}
					target, err := dev.NewTarget(w, h)
					if err != nil {
						b.Fatal(err)
					}
					defer target.Close()
					var r Renderer
					img := gfx.NewYUVImage(pics[0], 5)
					if mode.rgba {
						img = rgba
					}
					var draw time.Duration
					n := 0
					for b.Loop() {
						if mode.upload {
							img = gfx.NewYUVImage(pics[n%2], 5)
						}
						res, err := r.Render(target, drawFull(img, w, h), Options{})
						if err != nil {
							b.Fatal(err)
						}
						r.EndFrame()
						draw += res.Draw
						n++
					}
					b.ReportMetric(float64(draw.Microseconds())/1000/float64(n), "draw-ms/op")
				})
			}
		}
		dev.Close()
	}
}
