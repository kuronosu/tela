package raster

import (
	"image"
	"runtime"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/gfx"
)

// filterCase is a list of filter layers whose reaches add up to far more
// than filterCut: size is the half-width of the far content.
type filterCase struct {
	name string
	list func(size float32) *gfx.DisplayList
}

// filterCases are layers with dozens of absurd blurs and drop shadows, and
// filter layers nested deep, alone, under transforms, around masks and
// backdrop filters, and inside a layer of filter graphs.
func filterCases() []filterCase {
	far := func(s float32) gfx.Rect { return gfx.Rect{X0: -s, Y0: -s, X1: s, Y1: s} }
	content := func(b *gfx.Builder, s float32) {
		b.FillRect(far(s), gfx.LinearGradient{Start: gfx.Pt(-s, -s/3), End: gfx.Pt(s, s/2), Stops: stops(rose, sky.WithAlpha(0.3), amber, indigo.WithAlpha(0.6))})
		for k := range 9 {
			x := float32(k)*14 - 30
			b.FillRect(gfx.Rect{X0: x, Y0: -s, X1: x + 5, Y1: s}, gfx.White.WithAlpha(float32(k%3+1)/3))
		}
		b.FillRRect(gfx.NewRRect(gfx.RectXYWH(10, 12, 30, 20), 6), slate)
	}
	blurs := func(n int) []gfx.Filter {
		fs := make([]gfx.Filter, n)
		for k := range fs {
			fs[k] = gfx.Blur{StdDev: 1e9}
		}
		return fs
	}
	shadows := func(n int) []gfx.Filter {
		fs := make([]gfx.Filter, n)
		for k := range fs {
			d := float32(1e9)
			if k%2 == 1 {
				d = -d
			}
			fs[k] = gfx.DropShadow{Offset: gfx.Pt(d, -d/2), StdDev: 1e9, Color: sky.WithAlpha(0.5)}
		}
		return fs
	}
	nested := func(b *gfx.Builder, s float32, depth int, fs ...gfx.Filter) {
		for range depth {
			b.PushLayer(0.9, gfx.SrcOver, fs...)
		}
		content(b, s)
		for range depth {
			b.PopLayer()
		}
	}
	return []filterCase{
		{"many blurs", func(s float32) *gfx.DisplayList {
			return build(func(b *gfx.Builder) { nested(b, s, 1, blurs(24)...) })
		}},
		{"many drop shadows", func(s float32) *gfx.DisplayList {
			return build(func(b *gfx.Builder) { nested(b, s, 1, shadows(10)...) })
		}},
		{"nested", func(s float32) *gfx.DisplayList {
			return build(func(b *gfx.Builder) {
				nested(b, s, 6, gfx.Blur{StdDev: 1e9}, gfx.DropShadow{Offset: gfx.Pt(1e9, 1e9), StdDev: 3, Color: rose})
			})
		}},
		{"transformed", func(s float32) *gfx.DisplayList {
			return build(func(b *gfx.Builder) {
				b.PushTransform(gfx.Affine{1.2, 0.7, -0.7, 1.2, 30, 10})
				b.PushLayer(1, gfx.SrcOver, blurs(3)...)
				b.PushTransform(gfx.Affine{1.5, 0.2, -0.4, 0.8, 3, -2})
				nested(b, s, 3, shadows(2)...)
				b.PopTransform()
				b.PopLayer()
				b.PopTransform()
			})
		}},
		{"masks and backdrops", func(s float32) *gfx.DisplayList {
			mask := build(func(b *gfx.Builder) { nested(b, s, 2, blurs(2)...) })
			return build(func(b *gfx.Builder) {
				b.PushLayer(1, gfx.SrcOver, blurs(4)...)
				content(b, s)
				b.BackdropFilter(gfx.NewRRect(far(s), 0), gfx.Blur{StdDev: 4})
				b.PushMaskLayer(gfx.Mask{List: mask, Mode: gfx.MaskLuminance}, 1, gfx.SrcOver, shadows(3)...)
				content(b, s)
				b.PopLayer()
				b.PopLayer()
			})
		}},
		{"in a graph", func(s float32) *gfx.DisplayList {
			// The graph's surface is the destination grown by twice its
			// size (graphCutMargin), a feOffset brings its far side in.
			r := far(s)
			g := &gfx.FilterGraph{Region: r, Prims: []gfx.FilterPrim{
				{Op: gfx.FeOffset{DX: 50, DY: -40}, In: []gfx.FilterInput{gfx.SourceGraphic}, Subregion: r},
			}}
			return build(func(b *gfx.Builder) {
				b.PushLayer(1, gfx.SrcOver, g)
				nested(b, s, 2, blurs(4)...)
				b.PopLayer()
			})
		}},
	}
}

// A layer whose filters, or the layers around it, add up to a reach of
// tens of thousands of pixels renders in memory and time bounded by the
// destination grown by filterCut, for each layer open at once, and a
// region gives the pixels of the whole destination.
func TestFilterHostileReach(t *testing.T) {
	for _, c := range filterCases() {
		dl := c.list(1 << 21)
		img := image.NewRGBA(image.Rect(0, 0, 64, 64))
		var before, after runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&before)
		start := time.Now()
		NewRenderer().Render(img, dl, Options{Scale: 2, Workers: 1})
		d := time.Since(start)
		runtime.ReadMemStats(&after)
		alloc := after.TotalAlloc - before.TotalAlloc
		t.Logf("%s: %v, %.1f MiB allocated", c.name, d, float64(alloc)/(1<<20))
		// A surface is at most 64 + 2*1281 px square, 27 MiB, and a blur
		// of it needs its planes once more; a nested layer holds one more
		// surface. Uncut, the layer of 24 absurd blurs was 61,600 px
		// square (14 GiB).
		layers := map[string]uint64{"nested": 6, "transformed": 4, "masks and backdrops": 5, "in a graph": 3}[c.name]
		limit := (2 + max(layers, 1)) * 28 << 20
		if alloc > limit {
			t.Errorf("%s: %.1f MiB allocated, want at most %d MiB", c.name, float64(alloc)/(1<<20), limit>>20)
		}
		if d > 30*time.Second {
			t.Errorf("%s: rendering took %v", c.name, d)
		}
		for _, region := range []image.Rectangle{image.Rect(0, 20, 64, 29)} {
			got := image.NewRGBA(img.Rect)
			NewRenderer().Render(got, dl, Options{Scale: 2, Region: region, Workers: 1})
			for y := region.Min.Y; y < region.Max.Y; y++ {
				for x := region.Min.X; x < region.Max.X; x++ {
					if g, w := pixel(got, x, y), pixel(img, x, y); g != w {
						t.Fatalf("%s: region %v differs at (%d, %d): %v, want %v", c.name, region, x, y, g, w)
					}
				}
			}
		}
	}
}

// Filters whose reaches, with those of the layers around them, add up to
// at most filterCut give the pixels of a surface that is not cut: a small
// destination, where the cut lies filterCut beyond it, gives the pixels of
// a destination so large that nothing is cut, and the cut only ever
// changes content beyond what such filters reach.
func TestFilterCutExact(t *testing.T) {
	// Device reaches at scale 1: a blur of standard deviation 100 reaches
	// 300 px or a little more, a drop shadow its blur plus its offset.
	content := func(b *gfx.Builder) {
		for k := range 12 {
			x := float32(k)*230 - 1300
			b.FillRect(gfx.Rect{X0: x, Y0: -1300, X1: x + 90, Y1: 1300}, []gfx.Color{rose, sky, amber, indigo}[k%4])
		}
	}
	for _, c := range []struct {
		name string
		dl   *gfx.DisplayList
	}{
		{"one layer", build(func(b *gfx.Builder) {
			b.PushLayer(1, gfx.SrcOver, gfx.Blur{StdDev: 100}, gfx.DropShadow{Offset: gfx.Pt(400, -300), StdDev: 60, Color: slate}, gfx.Blur{StdDev: 50})
			content(b)
			b.PopLayer()
		})},
		{"nested", build(func(b *gfx.Builder) {
			b.PushLayer(0.9, gfx.SrcOver, gfx.Blur{StdDev: 110})
			b.PushLayer(1, gfx.SrcOver, gfx.DropShadow{Offset: gfx.Pt(-350, 200), StdDev: 40, Color: rose})
			b.PushLayer(0.8, gfx.SrcOver, gfx.Blur{StdDev: 70})
			content(b)
			b.PopLayer()
			b.PopLayer()
			b.PopLayer()
		})},
	} {
		dl := c.dl
		small := image.Rect(0, 0, 64, 48)
		big := image.NewRGBA(image.Rect(-3000, -3000, 3000, 3000))
		NewRenderer().Render(big, dl, Options{Workers: 1, Region: small})
		got := image.NewRGBA(small)
		NewRenderer().Render(got, dl, Options{Workers: 1})
		changed := false
		for y := small.Min.Y; y < small.Max.Y; y++ {
			for x := small.Min.X; x < small.Max.X; x++ {
				if g, w := pixel(got, x, y), pixel(big, x, y); g != w {
					t.Fatalf("%s: (%d, %d) is %v, uncut %v", c.name, x, y, g, w)
				}
				changed = changed || pixel(got, x, y).A != 0
			}
		}
		if !changed {
			t.Fatalf("%s: nothing reaches the destination", c.name)
		}
	}
}
