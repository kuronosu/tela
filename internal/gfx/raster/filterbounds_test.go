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

// filterCases are layers with a dozen absurd blurs or drop shadows, and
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
			return build(func(b *gfx.Builder) { nested(b, s, 1, blurs(12)...) })
		}},
		{"many drop shadows", func(s float32) *gfx.DisplayList {
			return build(func(b *gfx.Builder) { nested(b, s, 1, shadows(6)...) })
		}},
		{"nested", func(s float32) *gfx.DisplayList {
			return build(func(b *gfx.Builder) {
				nested(b, s, 4, gfx.Blur{StdDev: 1e9}, gfx.DropShadow{Offset: gfx.Pt(1e9, 1e9), StdDev: 3, Color: rose})
			})
		}},
		{"transformed", func(s float32) *gfx.DisplayList {
			return build(func(b *gfx.Builder) {
				b.PushTransform(gfx.Affine{1.2, 0.7, -0.7, 1.2, 30, 10})
				b.PushLayer(1, gfx.SrcOver, blurs(2)...)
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
				b.PushLayer(1, gfx.SrcOver, blurs(2)...)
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
				nested(b, s, 2, blurs(2)...)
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
		// surface. Uncut, the layer of 12 absurd blurs was 30,900 px
		// square (3.6 GiB).
		layers := map[string]uint64{"nested": 4, "transformed": 4, "masks and backdrops": 5, "in a graph": 3}[c.name]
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

// A surface cut by FilterSurface is transparent beyond the cut through
// every pass of every filter, as the GPU's single pass per axis reads it:
// the pixels are those of surfaces that are not cut (a destination so
// large that nothing is), where the content and each filter's result are
// clipped at the cut. The passes of a box blur spread values beyond the
// plane that the next pass reads; along a cut side the plane is padded
// with transparency for them.
func TestFilterCutTransparent(t *testing.T) {
	// Three shifts of 512 px (maxOffset) bring what the first computes at
	// the cut 1281 px beyond the destination about 255 px inside it.
	wide, tall := image.Rect(0, 0, 320, 24), image.Rect(0, 0, 24, 320)
	// Bars across the cut along x (or y), dense enough that the passes
	// at the cut see content on both sides of it.
	content := func(b *gfx.Builder, cut image.Rectangle, vertical bool) {
		colors := []gfx.Color{rose, sky, amber, indigo}
		lo, hi := cut.Min.X, cut.Max.X
		if vertical {
			lo, hi = cut.Min.Y, cut.Max.Y
		}
		for _, c := range []float32{float32(lo), float32(hi)} {
			for k := range 8 {
				p := c + float32(k)*7 - 27
				r := gfx.Rect{X0: p, Y0: -40, X1: p + 4, Y1: 80}
				if vertical {
					r = gfx.Rect{X0: -40, Y0: p, X1: 80, Y1: p + 4}
				}
				b.FillRect(r, colors[k%4].WithAlpha(float32(k%3+2)/4))
			}
		}
	}
	shadows := func(dx, dy, s float32) []gfx.Filter {
		return []gfx.Filter{
			gfx.DropShadow{Offset: gfx.Pt(dx, dy), StdDev: s, Color: rose.WithAlpha(0.8)},
			gfx.DropShadow{Offset: gfx.Pt(dx, dy), StdDev: s + 2, Color: sky.WithAlpha(0.7)},
			gfx.DropShadow{Offset: gfx.Pt(dx, dy), StdDev: s / 2, Color: indigo},
		}
	}
	for _, c := range []struct {
		name     string
		fs       []gfx.Filter
		vertical bool
	}{
		{"shadows right", shadows(1e4, 0, 6), false},
		{"shadows left", shadows(-1e4, 0, 4), false},
		{"shadows down", shadows(0, 1e4, 5), true},
		{"shadows up", shadows(0, -1e4, 8), true},
		{"blur before shifts", append([]gfx.Filter{gfx.Blur{StdDev: 9}}, shadows(1e4, 0, 0)...), false},
		{"shifts before a blur", append(shadows(-1e4, 0, 0), gfx.Blur{StdDev: 12}), false},
		// Downsampled kernels, which already read transparent blocks
		// beyond the plane.
		{"downsampled blur before shifts", append([]gfx.Filter{gfx.Blur{StdDev: 60}}, shadows(1e4, 0, 0)...), false},
		{"shifts before a downsampled blur", append(shadows(0, -1e4, 30), gfx.Blur{StdDev: 40}), true},
	} {
		small := wide
		if c.vertical {
			small = tall
		}
		cut := growXY(small, filterCut, filterCut)
		got := image.NewRGBA(small)
		NewRenderer().Render(got, build(func(b *gfx.Builder) {
			b.PushLayer(1, gfx.SrcOver, c.fs...)
			content(b, cut, c.vertical)
			b.PopLayer()
		}), Options{Workers: 1})
		// The same filters, each in a layer of its own whose content and
		// result are clipped at the cut, on a destination large enough
		// that nothing is cut: its cut lies beyond the filters' reach of
		// small.
		want := image.NewRGBA(growXY(small, 600, 600))
		NewRenderer().Render(want, build(func(b *gfx.Builder) {
			clip := gfx.Rect{X0: float32(cut.Min.X), Y0: float32(cut.Min.Y), X1: float32(cut.Max.X), Y1: float32(cut.Max.Y)}
			for k := len(c.fs) - 1; k >= 0; k-- {
				b.PushClipRect(clip)
				b.PushLayer(1, gfx.SrcOver, c.fs[k])
			}
			b.PushClipRect(clip)
			content(b, cut, c.vertical)
			b.PopClip()
			for range c.fs {
				b.PopLayer()
				b.PopClip()
			}
		}), Options{Workers: 1, Region: small})
		// The largest difference, and where.
		worst, at, changed := 0, image.Point{}, false
		for y := small.Min.Y; y < small.Max.Y; y++ {
			for x := small.Min.X; x < small.Max.X; x++ {
				g, w := pixel(got, x, y), pixel(want, x, y)
				if d := int(max(absDiff(g.R, w.R), absDiff(g.G, w.G), absDiff(g.B, w.B), absDiff(g.A, w.A))); d > worst {
					worst, at = d, image.Pt(x, y)
				}
				changed = changed || g.A != 0
			}
		}
		if worst > 0 {
			t.Errorf("%s: up to %d levels from the pixels uncut, at %v: %v, want %v", c.name, worst, at, pixel(got, at.X, at.Y), pixel(want, at.X, at.Y))
		}
		if !changed {
			t.Errorf("%s: nothing reaches the destination", c.name)
		}
	}
}
