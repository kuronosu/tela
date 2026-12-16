package raster

import (
	"cmp"
	"fmt"
	"image"
	"math/rand/v2"
	"slices"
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

// TestSimpleRowsUnchanged checks that the groups that are not swept give what
// the sweep gives, and that it changes only the pixels where the integral is
// not exact: every row swept gives the same pixels, for the overlapping
// cases and for paths without overlaps (a circle, an outline with a hole,
// glyphs, strokes) under transforms.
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

// rowReference covers the row y of edges (sorted as rasterize leaves them)
// on the columns from x0 on as union.go defines it, without its shortcuts:
// the integral if no chains overlap, or else the sweep of all the pieces of
// the row, strip by strip, with the windings of every pixel.
func rowReference(edges []edge, rule gfx.FillRule, y, x0, w int) []uint8 {
	top := int64(y) << fracBits
	bot := top + one
	var ps []piece
	acc := make([]int64, w+1)
	for i := range edges {
		if e := &edges[i]; e.y0 < bot && e.y1 > top {
			ya, yb := max(e.y0, top), min(e.y1, bot)
			xa, xb := int32(e.xAt(ya)), int32(e.xAt(yb))
			ps = append(ps, piece{min(xa, xb), max(xa, xb), xa, xb, int32(ya), int32(yb), int32(i), e.dir, e.chain})
			accumulatePiece(acc, &ps[len(ps)-1], int64(e.dir), int64(x0), w)
		}
	}
	cov := make([]uint8, w)
	coverRow(acc[:w], cov, rule)
	levels := []int64{top, bot}
	for _, p := range ps {
		levels = append(levels, int64(p.ya), int64(p.yb))
	}
	slices.Sort(levels)
	levels = slices.Compact(levels)
	if chainsApart(ps, levels) {
		return cov
	}

	at := func(k int, y int64) int64 { return edges[ps[k].i].xAt(y) }
	union := make([]int64, w+1)
	seen := make([]int, w) // the winding categories of each column
	type run struct{ st, from int64 }
	runs := make([]run, len(ps))
	end := func(k int, y int64) {
		if r := runs[k]; r.st != 0 && y > r.from {
			accumulatePart(union, &ps[k], r.from, y, r.st, int64(x0), w)
		}
		runs[k].st = 0
	}
	var s []int
	for li, L := range levels[:len(levels)-1] {
		target := levels[li+1]
		for first := true; L < target; first = false {
			// The pieces that start here (at a level, not at a crossing),
			// and the strip where those that end go on into them.
			var starts, on []int
			for k := range ps {
				if first && int64(ps[k].ya) == L {
					starts = append(starts, k)
				}
			}
			follows := L > top
			var ends int
			for _, k := range s {
				if int64(ps[k].yb) > L {
					on = append(on, k)
					continue
				}
				ends++
				j := slices.IndexFunc(starts, func(j int) bool { return ps[j].chain == ps[k].chain && ps[j].xa == ps[k].xb })
				if j < 0 {
					follows = false
					continue
				}
				on = append(on, starts[j])
			}
			follows = follows && ends == len(starts) &&
				slices.IsSortedFunc(on, func(a, b int) int { return cmp.Compare(at(a, target), at(b, target)) })
			var rest []int
			for _, k := range s {
				if int64(ps[k].yb) <= L {
					end(k, L)
				} else {
					rest = append(rest, k)
				}
			}
			L2 := target
			if follows {
				s = on
			} else {
				s = append(rest, starts...)
				for {
					slices.SortStableFunc(s, func(a, b int) int {
						ea, eb := &edges[ps[a].i], &edges[ps[b].i]
						return cmp.Or(cmp.Compare(at(a, L)+at(a, L2), at(b, L)+at(b, L2)), cmp.Compare(at(a, L), at(b, L)),
							cmp.Compare(ea.x0, eb.x0), cmp.Compare(ea.y0, eb.y0), cmp.Compare(ea.x1, eb.x1), cmp.Compare(ea.y1, eb.y1), cmp.Compare(ea.dir, eb.dir))
					})
					c := L2
					for i := 1; i < len(s) && L2-L > 1; i++ {
						dt, db := at(s[i-1], L)-at(s[i], L), at(s[i-1], L2)-at(s[i], L2)
						if dt < 0 && db > 0 || dt > 0 && db < 0 {
							c = min(c, max(L+(L2-L)*dt/(dt-db), L+1))
						}
					}
					if c == L2 {
						break
					}
					L2 = c
				}
			}
			// The windings between the pieces, and where the rule's inside
			// starts and ends.
			see := func(wn, lo, hi int64) {
				for c := range w {
					if l := int64(x0+c) << fracBits; l+one > lo && l < hi {
						seen[c] |= 1 << category(wn)
					}
				}
			}
			const far = 1 << 40
			var wn int64
			lo := int64(-far)
			for _, k := range s {
				see(wn, lo, max(at(k, L), at(k, L2)))
				lo = min(at(k, L), at(k, L2))
				was := inside(wn, rule)
				wn += int64(ps[k].dir)
				var st int64
				if now := inside(wn, rule); now != was {
					st = map[bool]int64{true: 1, false: -1}[now]
				}
				if st != runs[k].st {
					end(k, L)
					runs[k] = run{st, L}
				}
			}
			see(wn, lo, far)
			L = L2
		}
	}
	for _, k := range s {
		end(k, bot)
	}
	var sum int64
	for c := range cov {
		if sum += union[c]; !exact[rule][seen[c]] {
			cov[c] = coverage(sum, gfx.NonZero)
		}
	}
	return cov
}

// chainsApart reports whether the x ranges of the chains of ps do not
// overlap and the windings between them are 0 and one of magnitude 1.
func chainsApart(ps []piece, levels []int64) bool {
	var cs []piece // a chain as a piece: its ranges, i and dir
	for _, p := range ps {
		i := slices.IndexFunc(cs, func(c piece) bool { return c.chain == p.chain })
		if i < 0 {
			cs = append(cs, p)
			continue
		}
		c := &cs[i]
		c.xl, c.xr, c.ya, c.yb = min(c.xl, p.xl), max(c.xr, p.xr), min(c.ya, p.ya), max(c.yb, p.yb)
	}
	slices.SortStableFunc(cs, func(a, b piece) int { return cmp.Or(cmp.Compare(a.xl, b.xl), cmp.Compare(a.xr, b.xr)) })
	for i := 1; i < len(cs); i++ {
		if cs[i-1].xr > cs[i].xl {
			return false
		}
	}
	var sign int32
	for i, y := range levels[:len(levels)-1] {
		var w int32
		for _, c := range cs {
			if int64(c.ya) <= y && int64(c.yb) >= levels[i+1] {
				w += c.dir
			}
			if w != 0 && sign == 0 {
				sign = w
			}
			if w != 0 && w != sign {
				return false
			}
		}
	}
	return true
}

// tangledPath returns a random path of contours that overlap, cross, touch
// and share lines, on a grid that may be coarse, in [0, w] x [0, h].
func tangledPath(rng *rand.Rand, w, h float32) gfx.Path {
	snap := []float32{1, 4, 8, 16, 256, 4096}[rng.IntN(6)]
	f := func(lo, hi float32) float32 { return float32(int((lo+rng.Float32()*(hi-lo))*snap)) / snap }
	var p gfx.Path
	for range 1 + rng.IntN(6) {
		x, y, d := f(0, w), f(0, h), 2+rng.Float32()*[]float32{4, 24}[rng.IntN(2)]
		p.MoveTo(gfx.Pt(x, y))
		switch rng.IntN(4) {
		case 0: // a rectangle, of either orientation
			x1, y1 := x+f(-d, d), y+f(0, d)
			p.LineTo(gfx.Pt(x1, y))
			p.LineTo(gfx.Pt(x1, y1))
			p.LineTo(gfx.Pt(x, y1))
		case 1: // a polygon that crosses itself
			for range 2 + rng.IntN(7) {
				p.LineTo(gfx.Pt(x+f(-d, d), y+f(-d, d)))
			}
		case 2: // short steps, many of them flat or upright
			for range 3 + rng.IntN(20) {
				switch rng.IntN(4) {
				case 0:
					x += f(-d, d)
				case 1:
					y += f(-1, 1)
				default:
					x, y = x+f(-2, 2), y+f(-1, 1)
				}
				p.LineTo(gfx.Pt(x, y))
			}
		case 3:
			p.CubicTo(gfx.Pt(x+f(-d, d), y+f(-d, d)), gfx.Pt(x+f(-d, d), y+f(-d, d)), gfx.Pt(x+f(-d, d), y+f(-d, d)))
		}
		p.Close()
	}
	return p
}

// TestUnionReference compares the coverage of random paths and strokes, with
// both rules, whole, in bands and in regions, with rowReference, bit for
// bit: what union.go leaves out of the sweep changes nothing.
func TestUnionReference(t *testing.T) {
	const W, H = 56, 14
	cases := 6000
	if testing.Short() {
		cases = 1200
	}
	rng := rand.New(rand.NewPCG(3, 38))
	var r Renderer
	for n := range cases {
		p := tangledPath(rng, W, H)
		rule := gfx.FillRule(rng.IntN(2))
		stroke := rng.IntN(3) == 0
		st := gfx.NewStrokeStyle(0.3 + 4*rng.Float32())
		st.Join, st.Cap = gfx.LineJoin(rng.IntN(3)), gfx.LineCap(rng.IntN(3))
		if rng.IntN(4) == 0 {
			st.Dashes = []float32{3, 2}
		}
		m := gfx.Identity
		if rng.IntN(2) == 0 {
			m = gfx.RotateAbout(6*rng.Float32(), gfx.Pt(W/2, H/2))
		}
		dl := build(func(b *gfx.Builder) {
			b.PushTransform(m)
			if stroke {
				b.StrokePath(p, st, gfx.Black)
			} else {
				b.FillPath(p, rule, gfx.Black)
			}
			b.PopTransform()
		})
		if stroke {
			rule = gfx.NonZero
		}
		img := image.NewRGBA(image.Rect(0, 0, W, H))
		r.fill.reset()
		r.Render(img, dl, Options{Workers: 1})
		want := image.NewRGBA(img.Rect)
		for y := range H {
			for x, c := range rowReference(r.fill.edges, rule, y, 0, W) {
				want.Pix[want.PixOffset(x, y)+3] = c
			}
		}
		what := fmt.Sprintf("case %d, rule %v, stroke %v", n, rule, stroke)
		sameImages(t, what, img, want)
		region := image.Rect(rng.IntN(W/2), rng.IntN(H/2), W/2+rng.IntN(W/2)+1, H/2+rng.IntN(H/2)+1)
		part := image.NewRGBA(img.Rect)
		for _, b := range []image.Rectangle{{region.Min, image.Pt(region.Max.X, H/2)}, {image.Pt(region.Min.X, H/2), region.Max}} {
			r.Render(part, dl, Options{Region: b, Workers: 1})
		}
		cut := image.NewRGBA(img.Rect)
		for y := region.Min.Y; y < region.Max.Y; y++ {
			i, j := img.PixOffset(region.Min.X, y), img.PixOffset(region.Max.X, y)
			copy(cut.Pix[i:j], img.Pix[i:j])
		}
		sameImages(t, what+", in two regions", part, cut)
	}
}
