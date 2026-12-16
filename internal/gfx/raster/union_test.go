package raster

import (
	"cmp"
	"fmt"
	"image"
	"math"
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

// TestSimpleRowsUnchanged checks that the groups whose pixels are not looked
// at (split) give what their pixels give, and that the union changes only the
// pixels where the integral is not exact: every pixel looked at gives the
// same image, for the overlapping cases and for paths without overlaps (a
// circle, an outline with a hole, glyphs, strokes) under transforms.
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
			allCells = true
			want := coverageImage(24, 24, 1, d)
			allCells = false
			sameImages(t, fmt.Sprintf("draw %d under %v", n, m), got, want)
		}
	}
}

// exactUnion returns the coverage of the pixel (x, y), from 0 to 255, by
// what edges cover under rule: the area of the union, in floating point. It
// shares nothing with union.go: the pixel is cut at every height where an
// edge ends, crosses another or crosses a side of the pixel, and between two
// of them the length covered is linear, so its middle gives the area.
func exactUnion(edges []edge, rule gfx.FillRule, x, y int) float64 {
	top, bot := float64(y), float64(y+1)
	left, right := float64(x), float64(x+1)
	type line struct{ x0, y0, x1, y1, w float64 }
	var ls []line
	at := func(l line, y float64) float64 { return l.x0 + (y-l.y0)*(l.x1-l.x0)/(l.y1-l.y0) }
	ys := []float64{top, bot}
	cut := func(y float64) {
		if y > top && y < bot {
			ys = append(ys, y)
		}
	}
	for _, e := range edges {
		l := line{float64(e.x0) / one, float64(e.y0) / one, float64(e.x1) / one, float64(e.y1) / one, float64(e.dir)}
		if l.y1 <= top || l.y0 >= bot || min(l.x0, l.x1) >= right {
			continue
		}
		cut(l.y0)
		cut(l.y1)
		for _, side := range []float64{left, right} {
			if (l.x0 < side) != (l.x1 < side) {
				cut(l.y0 + (side-l.x0)*(l.y1-l.y0)/(l.x1-l.x0))
			}
		}
		for _, m := range ls {
			// The two lines at the heights both have.
			y0, y1 := max(l.y0, m.y0), min(l.y1, m.y1)
			if d0, d1 := at(l, y0)-at(m, y0), at(l, y1)-at(m, y1); y0 < y1 && d0*d1 < 0 {
				cut(y0 + (y1-y0)*d0/(d0-d1))
			}
		}
		ls = append(ls, l)
	}
	slices.Sort(ys)
	area := 0.0
	type cross struct{ x, w float64 }
	var cs []cross
	for i := 1; i < len(ys); i++ {
		y := (ys[i-1] + ys[i]) / 2
		cs = cs[:0]
		for _, l := range ls {
			if l.y0 < y && y < l.y1 {
				cs = append(cs, cross{min(max(at(l, y), left), right), l.w})
			}
		}
		slices.SortFunc(cs, func(a, b cross) int { return cmp.Compare(a.x, b.x) })
		cs = append(cs, cross{right, 0})
		w, from := 0.0, left
		for _, c := range cs {
			if w != 0 && (rule == gfx.NonZero || int(w)&1 != 0) {
				area += (c.x - from) * (ys[i] - ys[i-1])
			}
			w, from = w+c.w, c.x
		}
	}
	return area * 255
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

// flatPath returns a random path of lines that are nearly horizontal and
// cross near their ends.
func flatPath(rng *rand.Rand, w, h float32) gfx.Path {
	f := func(lo, hi float32) float32 { return lo + rng.Float32()*(hi-lo) }
	var p gfx.Path
	y := f(1, h-1)
	p.MoveTo(gfx.Pt(f(0, w), y))
	for range 4 + rng.IntN(6) {
		p.LineTo(gfx.Pt(f(0, w), y+f(-1, 1)))
	}
	p.Close()
	return p
}

// unionCase returns a random path and a list that fills or strokes it.
func unionCase(rng *rand.Rand, w, h float32) (dl *gfx.DisplayList, rule gfx.FillRule, what string) {
	p := tangledPath(rng, w, h)
	if rng.IntN(4) == 0 {
		p = flatPath(rng, w, h)
	}
	rule = gfx.FillRule(rng.IntN(2))
	stroke := rng.IntN(3) == 0
	st := gfx.NewStrokeStyle(0.3 + 4*rng.Float32())
	st.Join, st.Cap = gfx.LineJoin(rng.IntN(3)), gfx.LineCap(rng.IntN(3))
	if rng.IntN(4) == 0 {
		st.Dashes = []float32{3, 2}
	}
	m := gfx.Identity
	if rng.IntN(2) == 0 {
		m = gfx.RotateAbout(6*rng.Float32(), gfx.Pt(w/2, h/2))
	}
	dl = build(func(b *gfx.Builder) {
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
	return dl, rule, fmt.Sprintf("rule %v, stroke %v", rule, stroke)
}

// TestUnionExact compares the coverage of random paths and strokes with
// exactUnion, from the same snapped edges, and checks that looking at every
// pixel changes none.
func TestUnionExact(t *testing.T) {
	const W, H = 56, 14
	cases := 3000
	if testing.Short() {
		cases = 600
	}
	rng := rand.New(rand.NewPCG(3, 38))
	var r Renderer
	worst := 0.0
	check := func(what string, dl *gfx.DisplayList, rule gfx.FillRule, most float64) {
		img := image.NewRGBA(image.Rect(0, 0, W, H))
		r.fill.reset()
		r.Render(img, dl, Options{Workers: 1})
		for y := range H {
			for x := range W {
				got, want := img.Pix[img.PixOffset(x, y)+3], exactUnion(r.fill.edges, rule, x, y)
				d := math.Abs(float64(got) - want)
				worst = max(worst, d)
				if d > most {
					t.Errorf("%s: pixel (%d, %d) = %d, want %.1f", what, x, y, got, want)
				}
			}
		}
		all := image.NewRGBA(img.Rect)
		allCells = true
		r.Render(all, dl, Options{Workers: 1})
		allCells = false
		sameImages(t, what+", every pixel looked at", all, img)
	}
	// Lines that cross within 1/256 pixel of a corner.
	flat := polygons{{{X: 5.255187, Y: 6.053863}, {X: 4.174091, Y: 5.2912564}, {X: 18.57174, Y: 5.4926977}, {X: 27.09729, Y: 5.277714}, {X: 18.608877, Y: 6.7199383}, {X: 18.97577, Y: 6.383193}, {X: 36.5929, Y: 6.3693438}}}
	for _, rule := range []gfx.FillRule{gfx.NonZero, gfx.EvenOdd} {
		check("the corner, rule "+fmt.Sprint(rule), build(func(b *gfx.Builder) { b.FillPath(flat.path(), rule, gfx.Black) }), rule, 4)
	}
	for n := range cases {
		dl, rule, what := unionCase(rng, W, H)
		check(fmt.Sprintf("case %d, %s", n, what), dl, rule, 4)
	}
	// A line of 8 points per pixel column, with up to 60 lines in a pixel:
	// each is cut at the sides of the pixel at 1/256 of its height.
	for n := range 6 {
		p := gfx.Path{}
		p.MoveTo(gfx.Pt(4, 7))
		for i := range 8 * 24 {
			p.LineTo(gfx.Pt(4+float32(i)/8, 7+3*rng.Float32()-1.5))
		}
		check(fmt.Sprintf("dense line %d", n), build(func(b *gfx.Builder) { b.StrokePath(p, gfx.NewStrokeStyle(1.5), gfx.Black) }), gfx.NonZero, 6)
	}
	t.Logf("largest difference: %.1f levels", worst)
}

// TestUnionRegion checks that a path gives the same pixels whole, in bands
// and in regions, with its curves outside the region flattened or replaced
// by their chords (flattenCulled): curves far from the region, whose lines
// end at heights of the rows where others cross inside it.
func TestUnionRegion(t *testing.T) {
	const W, H = 820, 14
	cases := 20000
	if testing.Short() {
		cases = 4000
	}
	rng := rand.New(rand.NewPCG(9, 10))
	f := func(lo, hi float32) float32 { return lo + rng.Float32()*(hi-lo) }
	var r Renderer
	for n := range cases {
		var p gfx.Path
		for range 1 + rng.IntN(3) {
			p.MoveTo(gfx.Pt(f(0, 50), f(0, H)))
			p.CubicTo(gfx.Pt(f(0, 50), f(0, H)), gfx.Pt(f(0, 50), f(0, H)), gfx.Pt(f(0, 50), f(0, H)))
			if n%2 == 1 { // lines from the curves to the region
				p.LineTo(gfx.Pt(f(760, 820), f(0, H)))
				p.LineTo(gfx.Pt(f(760, 820), f(0, H)))
			}
			p.Close()
		}
		p.MoveTo(gfx.Pt(f(760, 820), f(0, H)))
		for range 3 + rng.IntN(4) {
			p.LineTo(gfx.Pt(f(760, 820), f(0, H)))
		}
		p.Close()
		rule := gfx.FillRule(rng.IntN(2))
		dl := build(func(b *gfx.Builder) { b.FillPath(p, rule, gfx.Black) })
		full, part := image.NewRGBA(image.Rect(0, 0, W, H)), image.NewRGBA(image.Rect(0, 0, W, H))
		r.Render(full, dl, Options{Workers: 1})
		region := image.Rect(755+rng.IntN(40), 0, W, H)
		cut := 1 + rng.IntN(H-1)
		r.Render(part, dl, Options{Workers: 1, Region: image.Rect(region.Min.X, 0, W, cut)})
		r.Render(part, dl, Options{Workers: 1, Region: image.Rect(region.Min.X, cut, W, H)})
		for y := range H {
			clear(full.Pix[full.PixOffset(0, y):full.PixOffset(region.Min.X, y)])
		}
		sameImages(t, fmt.Sprintf("case %d, rule %v, region %v", n, rule, region), part, full)
	}
	// Near curves, every path culled.
	old := nearMargin
	nearMargin = -1 << 20
	defer func() { nearMargin = old }()
	for n := range cases / 5 {
		const W, H = 56, 14
		dl, _, what := unionCase(rng, W, H)
		full, part := image.NewRGBA(image.Rect(0, 0, W, H)), image.NewRGBA(image.Rect(0, 0, W, H))
		r.Render(full, dl, Options{Workers: 1})
		x, y := 1+rng.IntN(W-1), 1+rng.IntN(H-1)
		for _, b := range []image.Rectangle{{Max: image.Pt(x, y)}, image.Rect(x, 0, W, y), image.Rect(0, y, x, H), image.Rect(x, y, W, H)} {
			r.Render(part, dl, Options{Workers: 1, Region: b})
		}
		sameImages(t, fmt.Sprintf("case %d, %s, in four regions", n, what), part, full)
	}
}

// linePixels returns the number of pixels of a w x h image that each edge
// touches, summed: what accumulating them costs.
func linePixels(edges []edge, w, h int64) int {
	n := 0
	for i := range edges {
		e := &edges[i]
		for y := max(e.y0>>fracBits, 0); y <= min((e.y1-1)>>fracBits, h-1); y++ {
			xa, xb := e.xAt(max(e.y0, y<<fracBits)), e.xAt(min(e.y1, (y+1)<<fracBits))
			n += int(max(min(max(xa, xb)>>fracBits, w-1)-max(min(xa, xb)>>fracBits, 0)+1, 0))
		}
	}
	return n
}

// TestUnionWork bounds the work of the union by that of accumulating the
// same lines: for the lines and areas of charts of some thousand points, at
// any amplitude, for a tangle of lines that cross all over the image (an SVG
// of 6 KB that took seconds when the crossings of a row cut all its lines),
// and for thousands of lines in a narrow band: a pixel with more than fewLines
// has 64 strips at most, each walked twice at most (again if lines cross).
func TestUnionWork(t *testing.T) {
	rng := rand.New(rand.NewPCG(1, 2))
	line := func(n int, at func(i int) (x, y float64)) gfx.Path {
		var p gfx.Path
		for i := range n {
			x, y := at(i)
			if q := gfx.Pt(float32(x), float32(y)); i == 0 {
				p.MoveTo(q)
			} else {
				p.LineTo(q)
			}
		}
		return p
	}
	type work struct {
		name  string
		path  gfx.Path
		width float32 // 0: filled
		most  float64 // lines looked at per pixel of a line
	}
	var cases []work
	for _, n := range []int{600, 2000, 5000} {
		for _, amp := range []float64{2, 40, 280} {
			p := line(n, func(i int) (float64, float64) { return 600 * float64(i) / float64(n-1), 150 + amp*(rng.Float64()-0.5) })
			cases = append(cases, work{fmt.Sprintf("%d points, amplitude %g", n, amp), p, 2, 20})
			p = p.Clone()
			p.LineTo(gfx.Pt(600, 300))
			p.LineTo(gfx.Pt(0, 300))
			p.Close()
			cases = append(cases, work{fmt.Sprintf("area under %d points, amplitude %g", n, amp), p, 0, 20})
		}
	}
	cases = append(cases, work{"tangle", line(500, func(i int) (float64, float64) {
		return 6 * math.Mod(float64(i)*37.1, 100), 3 * math.Mod(float64(i)*61.7, 100)
	}), 1, 20})
	for _, w := range []float64{1, 12, 40} {
		cases = append(cases, work{fmt.Sprintf("2000 lines in %g pixels", w), line(2000, func(i int) (float64, float64) {
			return 300 + w*rng.Float64(), 300 * float64(i%2)
		}), 0.1, 128})
	}
	for _, c := range cases {
		dl := build(func(b *gfx.Builder) {
			if c.width > 0 {
				b.StrokePath(c.path, gfx.NewStrokeStyle(c.width), gfx.Black)
			} else {
				b.FillPath(c.path, gfx.NonZero, gfx.Black)
			}
		})
		var r Renderer
		r.Render(image.NewRGBA(image.Rect(0, 0, 600, 300)), dl, Options{Workers: 1})
		got := float64(r.fill.work) / float64(linePixels(r.fill.edges, 600, 300))
		t.Logf("%s: %.1f", c.name, got)
		if got > c.most {
			t.Errorf("%s: the union looks at %.1f lines for each pixel of a line, want at most %g", c.name, got, c.most)
		}
	}
}
