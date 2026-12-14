package raster

import (
	"fmt"
	"image"
	"math/rand/v2"
	"testing"

	"github.com/kuronosu/tela/internal/gfx"
)

// polygons are contours of straight lines in device pixels.
type polygons [][]gfx.Point

func (ps polygons) path() gfx.Path {
	var p gfx.Path
	for _, c := range ps {
		p.MoveTo(c[0])
		for _, q := range c[1:] {
			p.LineTo(q)
		}
		p.Close()
	}
	return p
}

// sampledCoverage returns the coverage of pixel (x, y) by ps under rule,
// from the winding numbers of k x k points spread over the pixel: a
// reference that knows nothing of areas.
func sampledCoverage(ps polygons, rule gfx.FillRule, x, y, k int) float64 {
	in := 0
	for j := 0; j < k; j++ {
		py := float64(y) + (float64(j)+0.5)/float64(k)
		for i := 0; i < k; i++ {
			px := float64(x) + (float64(i)+0.5)/float64(k)
			w := 0
			for _, c := range ps {
				for n := range c {
					a, b := c[n], c[(n+1)%len(c)]
					ax, ay, bx, by := float64(a.X), float64(a.Y), float64(b.X), float64(b.Y)
					cross := (bx-ax)*(py-ay) - (px-ax)*(by-ay)
					if ay <= py && py < by && cross > 0 {
						w++
					} else if by <= py && py < ay && cross < 0 {
						w--
					}
				}
			}
			if rule == gfx.EvenOdd && w&1 != 0 || rule == gfx.NonZero && w != 0 {
				in++
			}
		}
	}
	return float64(in) / float64(k*k)
}

// overlapCases are polygons whose contours overlap: random ones, and the
// cases that break an accumulated integral.
func overlapCases() []polygons {
	rect := func(x0, y0, x1, y1 float32, ccw bool) []gfx.Point {
		c := []gfx.Point{{X: x0, Y: y0}, {X: x1, Y: y0}, {X: x1, Y: y1}, {X: x0, Y: y1}}
		if ccw {
			c[1], c[3] = c[3], c[1]
		}
		return c
	}
	cases := []polygons{
		// The same rectangle twice, at a fractional place: winding 2 meets 0
		// inside the edge pixels.
		{rect(3.3, 2.6, 17.5, 9.4, false), rect(3.3, 2.6, 17.5, 9.4, false)},
		// Opposite orientations side by side, meeting inside a pixel.
		{rect(2.25, 3, 10.5, 12, false), rect(10.5, 3, 18.75, 12, true)},
		// Overlapping, opposite orientations.
		{rect(2.25, 3, 12.6, 12, false), rect(8.3, 6.2, 18.75, 15.1, true)},
		// A bowtie: its crossing changes the sign.
		{{{X: 3, Y: 3}, {X: 20, Y: 18.5}, {X: 20, Y: 3}, {X: 3, Y: 18.5}}},
		// A pentagram (winding 2 in the middle), and a nearly flat crossing.
		{{{X: 12, Y: 1.2}, {X: 18.7, Y: 21.3}, {X: 1.4, Y: 8.6}, {X: 22.6, Y: 8.6}, {X: 5.3, Y: 21.3}}},
		{{{X: 1, Y: 5.1}, {X: 23, Y: 5.9}, {X: 23, Y: 5.2}, {X: 1, Y: 5.7}}},
		// A line that comes back on itself, slightly off.
		{{{X: 2, Y: 2}, {X: 20.3, Y: 17.1}, {X: 2.4, Y: 2}}},
	}
	rng := rand.New(rand.NewPCG(3, 25))
	f := func(lo, hi float32) float32 { return lo + rng.Float32()*(hi-lo) }
	for range 24 {
		var ps polygons
		for range 2 + rng.IntN(3) {
			var c []gfx.Point
			for range 3 + rng.IntN(6) {
				c = append(c, gfx.Pt(f(-3, 27), f(-3, 27)))
			}
			ps = append(ps, c)
		}
		cases = append(cases, ps)
	}
	return cases
}

// TestOverlappingContours compares the coverage of paths whose contours
// overlap, and of paths that cross themselves, with the winding numbers of
// 32 x 32 points in every pixel: the union's coverage, as Skia's. Measured:
// within 6 levels (2 with 64 x 64 points); the integral alone was 255 away
// (two rectangles of opposite orientations meeting inside a pixel cancel),
// 127 for a rectangle drawn twice and 103 at the crossing of a bowtie.
func TestOverlappingContours(t *testing.T) {
	const W, H, k = 24, 24, 32
	worst := 0
	for n, ps := range overlapCases() {
		if testing.Short() && n > 6 && n%3 != 0 {
			continue
		}
		for _, rule := range []gfx.FillRule{gfx.NonZero, gfx.EvenOdd} {
			img := image.NewRGBA(image.Rect(0, 0, W, H))
			Render(img, build(func(b *gfx.Builder) { b.FillPath(ps.path(), rule, gfx.Black) }), Options{})
			// The same pixels where the coordinates are negative (glyph
			// masks are made above their baseline).
			moved := image.NewRGBA(image.Rect(-1000, -1000, W-1000, H-1000))
			Render(moved, build(func(b *gfx.Builder) {
				b.PushTransform(gfx.Translate(-1000, -1000))
				b.FillPath(ps.path(), rule, gfx.Black)
				b.PopTransform()
			}), Options{})
			sameImages(t, fmt.Sprintf("case %d, rule %v, moved", n, rule), &image.RGBA{Pix: moved.Pix, Stride: moved.Stride, Rect: img.Rect}, img)
			for y := 0; y < H; y++ {
				for x := 0; x < W; x++ {
					want := int(sampledCoverage(ps, rule, x, y, k)*255 + 0.5)
					d := int(img.Pix[img.PixOffset(x, y)+3]) - want
					d = max(d, -d)
					worst = max(worst, d)
					// The samples are 1/32 apart: an edge through a pixel
					// moves its count by up to 1/32 of the edge's length in
					// the pixel (8 levels), a few edges by more.
					if d > 12 {
						t.Errorf("case %d, rule %v: pixel (%d, %d) = %d, want %d", n, rule, x, y, img.Pix[img.PixOffset(x, y)+3], want)
					}
				}
			}
		}
	}
	t.Logf("largest difference: %d levels", worst)
}

// TestSimpleRowsUnchanged checks that the rows that simple lets through
// keep the integral, bit for bit, and that overlapRow changes only the
// pixels where it is not exact: every row swept gives the same pixels, for
// the overlapping cases and for paths without overlaps (a circle, an outline
// with a hole, glyphs, strokes) under transforms.
func TestSimpleRowsUnchanged(t *testing.T) {
	ring := polygons{
		{{X: 3, Y: 2.3}, {X: 20.6, Y: 3.1}, {X: 21.2, Y: 19.8}, {X: 2.7, Y: 20.2}},
		{{X: 7.1, Y: 6.4}, {X: 7.3, Y: 15.5}, {X: 16.2, Y: 15.9}, {X: 15.8, Y: 6.9}},
	}
	draws := []func(b *gfx.Builder){func(b *gfx.Builder) {
		b.FillPath(gfx.CirclePath(gfx.Pt(12, 12), 9.3), gfx.NonZero, gfx.Black)
	}, func(b *gfx.Builder) {
		b.FillPath(ring.path(), gfx.NonZero, gfx.Black)
	}, func(b *gfx.Builder) {
		b.FillPath(ring.path(), gfx.EvenOdd, gfx.Black)
	}, func(b *gfx.Builder) {
		b.DrawGlyphRun(testFontA.Run("SoAl", 14, 1.3, 16.6, gfx.Black))
	}, func(b *gfx.Builder) {
		b.StrokePath(tightCurve(2, 2), gfx.NewStrokeStyle(3), gfx.Black)
	}}
	for _, ps := range overlapCases() {
		draws = append(draws, func(b *gfx.Builder) { b.FillPath(ps.path(), gfx.NonZero, gfx.Black) })
		draws = append(draws, func(b *gfx.Builder) { b.FillPath(ps.path(), gfx.EvenOdd, gfx.Black) })
	}
	for _, m := range []gfx.Affine{gfx.Identity, gfx.RotateAbout(0.4, gfx.Pt(12, 12)), gfx.ScaleAbout(1.3, 0.8, gfx.Pt(12, 12))} {
		for n, draw := range draws {
			d := func(b *gfx.Builder) {
				b.PushTransform(m)
				draw(b)
				b.PopTransform()
			}
			got := coverageImage(24, 24, 1, d)
			sweepAll = true
			want := coverageImage(24, 24, 1, d)
			sweepAll = false
			sameImages(t, fmt.Sprintf("draw %d under %v", n, m), got, want)
		}
	}
}
