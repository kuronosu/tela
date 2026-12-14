package raster

import (
	"fmt"
	"image"
	"runtime"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/gfx"
)

// maskCase is a masked layer whose mask list (or content) reaches far
// beyond the destination: size is the half-width of the far geometry.
type maskCase struct {
	name string
	list func(size float32) *gfx.DisplayList
}

// maskCases are masks that read or paint far outside the pixels they
// mask: backdrop filters with huge shapes (alone, inside filter layers,
// with absurd blurs, under transforms), huge content, and masks nested in
// masks.
func maskCases() []maskCase {
	far := func(s float32) gfx.Rect { return gfx.Rect{X0: -s, Y0: -s, X1: s, Y1: s} }
	grad := func(s float32) gfx.Paint {
		return gfx.LinearGradient{Start: gfx.Pt(-s, -s/3), End: gfx.Pt(s, s/2), Stops: stops(rose, sky.WithAlpha(0.3), amber, indigo.WithAlpha(0.6))}
	}
	stripes := func(b *gfx.Builder, s float32) {
		for k := range 9 {
			x := float32(k)*14 - 30
			b.FillRect(gfx.Rect{X0: x, Y0: -s, X1: x + 5, Y1: s}, gfx.White.WithAlpha(float32(k%3+1)/3))
		}
	}
	// glass is a mask list: a huge gradient and stripes, blurred through a
	// huge backdrop shape, with a small shape on top.
	glass := func(s float32, fs ...gfx.Filter) *gfx.DisplayList {
		return build(func(b *gfx.Builder) {
			b.FillRect(far(s), grad(s))
			stripes(b, s)
			b.BackdropFilter(gfx.NewRRect(far(s), 0), fs...)
			b.FillRRect(gfx.NewRRect(gfx.RectXYWH(10, 12, 30, 20), 6), gfx.Black.WithAlpha(0.7))
		})
	}
	// masked records a layer masked by mask whose content is huge too, so
	// that a destination that holds the mask's bounds composites all of
	// it.
	masked := func(b *gfx.Builder, s float32, mask *gfx.DisplayList, mode gfx.MaskMode) {
		b.PushMaskLayer(gfx.Mask{List: mask, Mode: mode}, 1, gfx.SrcOver)
		b.FillRect(far(s), grad(-s))
		b.FillRRect(gfx.NewRRect(gfx.RectXYWH(4, 30, 50, 24), 8), slate)
		b.PopLayer()
	}
	return []maskCase{
		{"backdrop", func(s float32) *gfx.DisplayList {
			return build(func(b *gfx.Builder) { masked(b, s, glass(s, gfx.Blur{StdDev: 4}), gfx.MaskAlpha) })
		}},
		{"backdrop luminance", func(s float32) *gfx.DisplayList {
			return build(func(b *gfx.Builder) {
				masked(b, s, glass(s, gfx.Blur{StdDev: 3}, gfx.DropShadow{Offset: gfx.Pt(5, -3), StdDev: 2, Color: rose}), gfx.MaskLuminance)
			})
		}},
		{"absurd blur", func(s float32) *gfx.DisplayList {
			return build(func(b *gfx.Builder) { masked(b, s, glass(s, gfx.Blur{StdDev: 1e9}), gfx.MaskAlpha) })
		}},
		{"many absurd blurs", func(s float32) *gfx.DisplayList {
			// Filters whose reaches add up to more than maskCut: the
			// surface is cut at maskCut beyond the destination.
			mask := glass(s, gfx.Blur{StdDev: 1e9}, gfx.DropShadow{Offset: gfx.Pt(1e9, -1e9), StdDev: 1e9, Color: sky})
			return build(func(b *gfx.Builder) { masked(b, s, mask, gfx.MaskLuminance) })
		}},
		{"content", func(s float32) *gfx.DisplayList {
			mask := build(func(b *gfx.Builder) {
				b.FillRect(far(s), grad(s))
				b.FillPath(gfx.CirclePath(gfx.Pt(0, 0), s), gfx.NonZero, gfx.Black.WithAlpha(0.5))
				b.PushLayer(0.8, gfx.SrcOver, gfx.Blur{StdDev: 3})
				stripes(b, s)
				b.PopLayer()
			})
			return build(func(b *gfx.Builder) { masked(b, s, mask, gfx.MaskAlpha) })
		}},
		{"filter layer", func(s float32) *gfx.DisplayList {
			// A backdrop filter inside a layer with filters: it reads the
			// layer's surface.
			mask := build(func(b *gfx.Builder) {
				b.PushLayer(1, gfx.SrcOver, gfx.Blur{StdDev: 2}, gfx.DropShadow{Offset: gfx.Pt(-4, 6), StdDev: 3, Color: sky})
				b.FillRect(far(s), grad(s))
				stripes(b, s)
				b.BackdropFilter(gfx.NewRRect(far(s), 0), gfx.Blur{StdDev: 5})
				b.FillRRect(gfx.NewRRect(gfx.RectXYWH(20, 8, 20, 40), 6), gfx.Black)
				b.PopLayer()
			})
			return build(func(b *gfx.Builder) { masked(b, s, mask, gfx.MaskAlpha) })
		}},
		{"nested", func(s float32) *gfx.DisplayList {
			// A mask whose list holds a masked layer whose mask holds a
			// backdrop filter, and a backdrop filter of its own after it.
			mask := build(func(b *gfx.Builder) {
				b.FillRect(far(s), gfx.Black.WithAlpha(0.3))
				masked(b, s, glass(s, gfx.Blur{StdDev: 3}), gfx.MaskLuminance)
				stripes(b, s)
				b.BackdropFilter(gfx.NewRRect(far(s), 0), gfx.Blur{StdDev: 4})
			})
			return build(func(b *gfx.Builder) { masked(b, s, mask, gfx.MaskAlpha) })
		}},
		{"transformed", func(s float32) *gfx.DisplayList {
			// The masked layer under a rotation and a scale, its mask list
			// under a skew of its own around the backdrop filter.
			mask := build(func(b *gfx.Builder) {
				b.FillRect(far(s), grad(s))
				stripes(b, s)
				b.PushTransform(gfx.Affine{1.5, 0.2, -0.4, 0.8, 3, -2})
				b.BackdropFilter(gfx.NewRRect(far(s/2), 0), gfx.Blur{StdDev: 3})
				b.PopTransform()
				b.FillRRect(gfx.NewRRect(gfx.RectXYWH(10, 12, 30, 20), 6), gfx.Black.WithAlpha(0.7))
			})
			return build(func(b *gfx.Builder) {
				b.PushTransform(gfx.Affine{1.2, 0.7, -0.7, 1.2, 30, 10})
				masked(b, s, mask, gfx.MaskAlpha)
				b.PopTransform()
			})
		}},
	}
}

// A mask that holds backdrop filters, huge content or masks of its own
// renders in memory and time proportional to the pixels it masks, not to
// the bounds of its list: a 64 px square costs megabytes, however far the
// mask's geometry reaches.
func TestMaskHostileBounds(t *testing.T) {
	for _, c := range maskCases() {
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
		// An absurd blur reaches 1281 device pixels (filterSupportMax):
		// the mask's surface is then about 2,600 px square, and the window
		// its backdrop filter blurs (mirrored at the shape's edges) that
		// grown by the reach, 5,200 px; two such filters, cut at maskCut,
		// 2,600 and 7,800 px. A backdrop filter of the main list with the
		// same filters on this destination blurs a window of 5,200 px.
		limit := uint64(8 << 20)
		switch c.name {
		case "absurd blur":
			limit = 128 << 20
		case "many absurd blurs":
			limit = 320 << 20
		}
		if alloc > limit {
			t.Errorf("%s: %.1f MiB allocated, want at most %d MiB", c.name, float64(alloc)/(1<<20), limit>>20)
		}
		if d > 20*time.Second {
			t.Errorf("%s: rendering took %v", c.name, d)
		}
		// The surface is cut around the destination, not the region: a
		// region gives the pixels of the whole destination.
		for _, region := range []image.Rectangle{image.Rect(40, 50, 41, 51)} {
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

// The pixels of a mask do not depend on the region: a region rendered
// alone, or a small destination at an offset, gives the pixels of a render
// whose destination holds the whole mask (whose surface then covers all
// of the mask's bounds, as it always did before masks were cut to the
// pixels they mask).
func TestMaskRegionExact(t *testing.T) {
	for _, c := range maskCases() {
		if c.name == "many absurd blurs" {
			continue // cut around the destination: see TestMaskHostileBounds
		}
		for _, scale := range []float32{1, 1.5} {
			t.Run(fmt.Sprintf("%s x%v", c.name, scale), func(t *testing.T) {
				dl := c.list(120)
				bounds := image.Rect(-400, -400, 400, 400)
				bg := image.NewRGBA(bounds)
				background(bg)
				want := cloneRGBA(bg)
				NewRenderer().Render(want, dl, Options{Scale: scale, Workers: 1})
				for _, region := range []image.Rectangle{
					image.Rect(0, 0, 64, 64),
					image.Rect(-7, 33, 21, 90),
					image.Rect(-190, -185, -100, -96), // across an edge of the mask
					image.Rect(40, 50, 41, 51),
				} {
					got := cloneRGBA(bg)
					NewRenderer().Render(got, dl, Options{Scale: scale, Region: region, Workers: 1})
					// A destination of the region's size.
					small := image.NewRGBA(region)
					copyRect(small, bg, region)
					NewRenderer().Render(small, dl, Options{Scale: scale, Workers: 1})
					for y := region.Min.Y; y < region.Max.Y; y++ {
						for x := region.Min.X; x < region.Max.X; x++ {
							w := pixel(want, x, y)
							if g := pixel(got, x, y); g != w {
								t.Fatalf("region %v differs at (%d, %d): %v, want %v", region, x, y, g, w)
							}
							if g := pixel(small, x, y); g != w {
								t.Fatalf("destination %v differs at (%d, %d): %v, want %v", region, x, y, g, w)
							}
						}
					}
				}
			})
		}
	}
}

// A mask with backdrop filters inside a layer of filter graphs under a
// rotation is drawn in filter space, where its surface is cut around the
// graph's surface (filterBase), not the destination, whose pixels are
// device space: under a half turn about a point far from the origin, the
// two are thousands of pixels apart. The half turn maps pixel centers to
// pixel centers, so the layer gives the pixels of the same list without
// it, turned.
func TestMaskInRotatedGraph(t *testing.T) {
	const c = 1432 // the center of the content, in local space
	far := gfx.Rect{X0: c - 900, Y0: c - 900, X1: c + 900, Y1: c + 900}
	mask := build(func(b *gfx.Builder) {
		b.FillRect(far, gfx.LinearGradient{Start: gfx.Pt(c-40, c-30), End: gfx.Pt(c+40, c+20), Stops: stops(rose, sky.WithAlpha(0.3), amber, indigo.WithAlpha(0.6))})
		for k := range 9 {
			x := float32(c + k*14 - 60)
			b.FillRect(gfx.Rect{X0: x, Y0: c - 900, X1: x + 5, Y1: c + 900}, gfx.White.WithAlpha(float32(k%3+1)/3))
		}
		b.BackdropFilter(gfx.NewRRect(far, 0), gfx.Blur{StdDev: 4})
		b.FillRRect(gfx.NewRRect(gfx.RectXYWH(c-20, c-18, 30, 20), 6), gfx.Black.WithAlpha(0.7))
	})
	region := gfx.Rect{X0: c - 32, Y0: c - 32, X1: c + 32, Y1: c + 32}
	graph := &gfx.FilterGraph{Region: region, Prims: []gfx.FilterPrim{
		{Op: gfx.FeOffset{DX: 3, DY: -2}, In: []gfx.FilterInput{gfx.SourceGraphic}, Subregion: region},
	}}
	list := func(m gfx.Affine) *gfx.DisplayList {
		return build(func(b *gfx.Builder) {
			b.PushTransform(m)
			b.PushLayer(1, gfx.SrcOver, graph)
			b.PushMaskLayer(gfx.Mask{List: mask, Mode: gfx.MaskLuminance}, 1, gfx.SrcOver)
			b.FillRect(far, gfx.LinearGradient{Start: gfx.Pt(c-50, c), End: gfx.Pt(c+50, c), Stops: stops(indigo, amber)})
			b.FillRRect(gfx.NewRRect(gfx.RectXYWH(c-28, c+4, 50, 24), 8), slate)
			b.PopLayer()
			b.PopLayer()
			b.PopTransform()
		})
	}
	// Device = 2c - local: the content's center is device pixel c, and
	// filter space is local - 2c, so device pixel (x, y) is filter pixel
	// (-1-x, -1-y).
	turned := list(gfx.Affine{-1, 0, 0, -1, 2 * c, 2 * c})
	dest := image.Rect(c-32, c-32, c+32, c+32)
	got := image.NewRGBA(dest)
	NewRenderer().Render(got, turned, Options{Workers: 1})
	// Without the half turn, on the destination turned.
	plain := image.NewRGBA(image.Rect(-dest.Max.X, -dest.Max.Y, -dest.Min.X, -dest.Min.Y))
	NewRenderer().Render(plain, list(gfx.Translate(-2*c, -2*c)), Options{Workers: 1})
	changed := false
	for y := dest.Min.Y; y < dest.Max.Y; y++ {
		for x := dest.Min.X; x < dest.Max.X; x++ {
			g, w := pixel(got, x, y), pixel(plain, -1-x, -1-y)
			if g != w {
				t.Fatalf("(%d, %d) is %v, unturned %v", x, y, g, w)
			}
			changed = changed || g.A != 0
		}
	}
	if !changed {
		t.Fatal("nothing drawn")
	}
	// A region, and a larger destination, give the same pixels.
	for _, opts := range []struct {
		bounds, region image.Rectangle
	}{
		{dest, image.Rect(c-5, c+3, c+20, c+9)},
		{image.Rect(c-300, c-200, c+100, c+300), dest},
	} {
		img := image.NewRGBA(opts.bounds)
		NewRenderer().Render(img, turned, Options{Workers: 1, Region: opts.region})
		r := opts.region.Intersect(dest)
		for y := r.Min.Y; y < r.Max.Y; y++ {
			for x := r.Min.X; x < r.Max.X; x++ {
				if g, w := pixel(img, x, y), pixel(got, x, y); g != w {
					t.Fatalf("destination %v, region %v: (%d, %d) is %v, want %v", opts.bounds, opts.region, x, y, g, w)
				}
			}
		}
	}
}
