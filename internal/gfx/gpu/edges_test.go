package gpu

import (
	"bytes"
	"fmt"
	"image"
	"math"
	"math/rand"
	"slices"
	"testing"

	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"

	"github.com/kuronosu/tela/internal/assets/fonts/inter"
	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/gfx/gfxtest"
	"github.com/kuronosu/tela/internal/gfx/raster"
)

// The shader's arithmetic of edges.go, in float32 as quad.frag computes it:
// edgeArea, clampAvg and to8.
func clampAvg32(a, b float32) float32 {
	lo, hi := min(a, b), max(a, b)
	switch {
	case hi <= 0:
		return 0
	case lo >= 1:
		return 1
	case hi-lo < 1e-4:
		return min(max(float32(0.5)*(lo+hi), 0), 1)
	}
	var gl float32
	if lo > 0 {
		gl = float32(0.5 * lo * lo)
	}
	gh := float32(0.5 * hi * hi)
	if hi >= 1 {
		gh = hi - 0.5
	}
	return (gh - gl) / (hi - lo)
}

func edgeArea32(ax, ay, bx, by float32) float32 {
	ya, yb := min(max(ay, 0), 1), min(max(by, 0), 1)
	if ya == yb {
		return 0
	}
	slope := (bx - ax) / (by - ay)
	xa, xb := ax+float32((ya-ay)*slope), ax+float32((yb-ay)*slope)
	return float32((yb - ya) * clampAvg32(1-xa, 1-xb))
}

// edgeCover32 is the shader's coverage of the device pixel p by instance i of
// f, which has FlagCoverEdges.
func edgeCover32(f *Frame, i int, p image.Point) uint8 {
	org, tex := floats(f, i, SlotOrigin), slotInts(f, i, SlotTex)
	px, py := float32(p.X)-org[0], float32(p.Y)-org[1] // the pixel's corner
	var a float32
	for k := tex[0]; k < tex[0]+tex[1]; k++ {
		e := f.Edges[EdgeSize*int(k):]
		a += edgeArea32(e[0]-px, e[1]-py, e[2]-px, e[3]-py)
	}
	c := min(float32(math.Abs(float64(a))), 1)
	return uint8(math.Floor(float64(c*255) + 0.5))
}

// inBox reports whether the center of the pixel p lies in the
// parallelogram that instance i of f (FlagCoverEdges) is drawn in.
func inBox(f *Frame, i int, p image.Point) bool {
	a, b := floats(f, i, SlotShape), floats(f, i, SlotShape+1)
	ux, uy := float64(a[2]-a[0]), float64(a[3]-a[1])
	vx, vy := float64(b[0]-a[0]), float64(b[1]-a[1])
	qx, qy := float64(p.X)+0.5-float64(a[0]), float64(p.Y)+0.5-float64(a[1])
	det := ux*vy - uy*vx
	s, t := (qx*vy-qy*vx)/det, (ux*qy-uy*qx)/det
	return s > 0 && s < 1 && t > 0 && t < 1
}

// edgeCoverageOf returns the coverage the instances of a frame of one shape
// give the pixels of rect, row by row, and how many of them are computed
// from edges, read from the atlas and filled. It fails the test where two
// instances draw the same pixel.
func edgeCoverageOf(t *testing.T, f *Frame, rect image.Rectangle) (cov []uint8, edges, atlas, fills int) {
	t.Helper()
	cov = make([]uint8, rect.Dx()*rect.Dy())
	seen := make([]bool, len(cov))
	for pi := range f.Passes {
		for _, b := range f.Passes[pi].Batches {
			for i := b.First; i < b.First+b.Count; i++ {
				flags := head(f, i)[0]
				bd := floats(f, i, SlotBounds)
				q := image.Rect(int(bd[0]), int(bd[1]), int(bd[2]), int(bd[3])).Intersect(b.Scissor)
				switch {
				case flags&FlagKindMask == FlagCoverEdges&FlagKindMask && flags&FlagShapeLocal != 0:
					edges++
				case flags&FlagKindMask == FlagCoverAtlas:
					atlas++
					continue
				default:
					fills++
				}
				for y := q.Min.Y; y < q.Max.Y; y++ {
					for x := q.Min.X; x < q.Max.X; x++ {
						if !(image.Point{x, y}).In(rect) {
							continue
						}
						if flags&FlagKindMask != 0 && !inBox(f, i, image.Pt(x, y)) {
							// Not drawn: then nothing covers it.
							if c := edgeCover32(f, i, image.Pt(x, y)); c != 0 {
								t.Fatalf("instance %d: the pixel %d,%d is covered (%d) outside the parallelogram", i, x, y, c)
							}
							continue
						}
						k := (y-rect.Min.Y)*rect.Dx() + x - rect.Min.X
						if seen[k] {
							t.Fatalf("two instances draw the pixel %d,%d", x, y)
						}
						seen[k] = true
						if flags&FlagKindMask == 0 {
							cov[k] = 255 // a piece covered entirely: its rectangle
						} else {
							cov[k] = edgeCover32(f, i, image.Pt(x, y))
						}
					}
				}
			}
		}
	}
	return cov, edges, atlas, fills
}

// edgeCase is a shape of TestEdgeCoverage: a path filled with rule, or
// stroked with style, under a transform; class names its kind.
type edgeCase struct {
	name, class string
	path        gfx.Path
	rule        gfx.FillRule
	style       *gfx.StrokeStyle
	m           gfx.Affine
}

// randomTransform returns one of the transforms of the shapes of
// TestEdgeCoverage around c: none, scales, rotations, skews, plus a
// fractional translation.
func randomTransform(rng *rand.Rand, c gfx.Point) gfx.Affine {
	t := gfx.Translate(rng.Float32()*3, rng.Float32()*3)
	var m gfx.Affine
	switch rng.Intn(5) {
	case 0:
		m = gfx.Identity
	case 1:
		s := 1 + float32(rng.Intn(3))*0.5
		m = gfx.Scale(s, s)
	case 2:
		m = gfx.RotateAbout(rng.Float32()*6.3, c)
	case 3:
		m = gfx.Affine{1, 0.2 * rng.Float32(), 0.4*rng.Float32() - 0.2, 1, 0, 0}
	default:
		m = gfx.Scale(1+rng.Float32(), 0.5+rng.Float32())
	}
	return t.Mul(m)
}

// randomConvex returns n convex shapes: polygons, circles and ellipses,
// rectangles, and lines stroked with every cap, from a pixel to hundreds of
// pixels, at fractional positions, under scales, rotations and skews.
func randomConvex(rng *rand.Rand, n int) []edgeCase {
	var out []edgeCase
	for i := range n {
		size := float32(math.Pow(2, rng.Float64()*8.5)) // 1 to 360 px
		cx, cy := 20+rng.Float32()*400, 20+rng.Float32()*300
		c := edgeCase{class: "convex"}
		switch i % 5 {
		case 0: // a regular polygon, with a random start
			k := 3 + rng.Intn(10)
			a0 := rng.Float64() * 6.3
			for j := range k {
				a := a0 + 2*math.Pi*float64(j)/float64(k)
				pt := gfx.Point{X: cx + size*float32(math.Cos(a)), Y: cy + size*float32(math.Sin(a))}
				if j == 0 {
					c.path.MoveTo(pt)
				} else {
					c.path.LineTo(pt)
				}
			}
			if rng.Intn(2) == 0 {
				c.path.Close()
			}
			c.name = fmt.Sprintf("polygon%d", k)
		case 1:
			c.path.AddEllipse(gfx.Point{X: cx, Y: cy}, size, size*(0.3+rng.Float32()))
			c.name = "ellipse"
		case 2:
			c.path.AddRect(gfx.Rect{X0: cx, Y0: cy, X1: cx + size, Y1: cy + size*rng.Float32() + 0.3})
			c.name = "rect"
		default: // a line, stroked
			a := rng.Float64() * 6.3
			c.path.MoveTo(gfx.Point{X: cx, Y: cy})
			c.path.LineTo(gfx.Point{X: cx + size*float32(math.Cos(a)), Y: cy + size*float32(math.Sin(a))})
			st := gfx.NewStrokeStyle(0.2 + rng.Float32()*float32(1+rng.Intn(12)))
			st.Cap = gfx.LineCap(rng.Intn(3))
			c.style = &st
			c.name = fmt.Sprintf("line(%v)", st.Cap)
		}
		c.m = randomTransform(rng, gfx.Point{X: cx, Y: cy})
		out = append(out, c)
	}
	return out
}

// randomOverlapping returns n shapes that are not one monotone polygon,
// whose contours cross, nest or touch: star polygons and concave stars,
// rings of two ellipses of either turn (some crossing), strokes of closed
// shapes, of polylines with every join and cap (sharp turns, crossings),
// of dashed paths and of curves that loop, and closed curves that cross
// themselves; with either rule, from a few pixels to hundreds, under the
// transforms of randomTransform.
func randomOverlapping(rng *rand.Rand, n int) []edgeCase {
	var out []edgeCase
	pt := func(x, y float64) gfx.Point { return gfx.Point{X: float32(x), Y: float32(y)} }
	randomStyle := func(size float32) *gfx.StrokeStyle {
		st := gfx.NewStrokeStyle(0.3 + rng.Float32()*size*float32(0.02+0.3*rng.Float64()))
		st.Join, st.Cap = gfx.LineJoin(rng.Intn(3)), gfx.LineCap(rng.Intn(3))
		if rng.Intn(4) == 0 {
			st.MiterLimit = 1 + 9*rng.Float32()
		}
		return &st
	}
	for i := range n {
		size := float32(math.Pow(2, 2+rng.Float64()*6.5)) // 4 to 360 px
		cx, cy := 20+rng.Float64()*400, 20+rng.Float64()*300
		sz := float64(size)
		c := edgeCase{rule: gfx.FillRule(rng.Intn(2))}
		switch i % 7 {
		case 0: // a star polygon {k/j}, or a concave star of 2k points
			k := 5 + rng.Intn(8)
			a0 := rng.Float64() * 6.3
			var js []int // the steps that trace one loop through every point
			for j := 2; 2*j < k; j++ {
				if a, b := k, j; func() bool {
					for b != 0 {
						a, b = b, a%b
					}
					return a == 1
				}() {
					js = append(js, j)
				}
			}
			if rng.Intn(2) == 0 && len(js) > 0 {
				j := js[rng.Intn(len(js))]
				for v := range k {
					a := a0 + 2*math.Pi*float64(v*j)/float64(k)
					if p := pt(cx+sz*math.Cos(a), cy+sz*math.Sin(a)); v == 0 {
						c.path.MoveTo(p)
					} else {
						c.path.LineTo(p)
					}
				}
				c.name = fmt.Sprintf("star{%d/%d}", k, j)
			} else {
				inner := 0.2 + 0.6*rng.Float64()
				for v := range 2 * k {
					r := sz
					if v%2 == 1 {
						r *= inner
					}
					a := a0 + math.Pi*float64(v)/float64(k)
					if p := pt(cx+r*math.Cos(a), cy+r*math.Sin(a)); v == 0 {
						c.path.MoveTo(p)
					} else {
						c.path.LineTo(p)
					}
				}
				c.name = fmt.Sprintf("star%d", k)
			}
			c.path.Close()
			c.class = "star"
		case 1: // two ellipses, the inner one either way, maybe off center
			c.path.AddEllipse(pt(cx, cy), size, size*(0.4+0.6*rng.Float32()))
			off := 0.0
			if rng.Intn(3) == 0 {
				off = sz * rng.Float64() // crossing the outer one, at times
			}
			r := sz * (0.2 + 0.75*rng.Float64())
			sweep := 2 * math.Pi
			if rng.Intn(2) == 0 {
				sweep = -sweep
			}
			c.path.AddArc(gfx.Arc{Center: pt(cx+off, cy), Radii: pt(r, r*(0.5+0.5*rng.Float64())), SweepAngle: float32(sweep)}, 0)
			c.path.Close()
			c.name, c.class = fmt.Sprintf("ring(%v, %+.0f)", c.rule, sweep), "ring"
		case 2: // a closed shape stroked: a ring of its own
			switch rng.Intn(3) {
			case 0:
				c.path.AddEllipse(pt(cx, cy), size, size*(0.3+0.7*rng.Float32()))
			case 1:
				c.path.AddRRect(gfx.NewRRect(gfx.RectXYWH(float32(cx), float32(cy), size, size*(0.3+rng.Float32())), size*0.3*rng.Float32()))
			default:
				k := 3 + rng.Intn(6)
				for v := range k {
					a := 2 * math.Pi * float64(v) / float64(k)
					if p := pt(cx+sz*math.Cos(a), cy+sz*math.Sin(a)); v == 0 {
						c.path.MoveTo(p)
					} else {
						c.path.LineTo(p)
					}
				}
				c.path.Close()
			}
			c.style, c.class, c.name = randomStyle(size), "stroked ring", "closed stroke"
		case 3: // a polyline stroked: sharp turns, crossings
			k := 3 + rng.Intn(10)
			for v := range k {
				if p := pt(cx+sz*rng.Float64(), cy+sz*rng.Float64()); v == 0 {
					c.path.MoveTo(p)
				} else {
					c.path.LineTo(p)
				}
			}
			c.style, c.class = randomStyle(size), "polyline"
			c.name = fmt.Sprintf("polyline%d(%v, %v)", k, c.style.Join, c.style.Cap)
		case 4: // dashes of a line, a polyline, an ellipse or a curve
			switch rng.Intn(4) {
			case 0:
				c.path.MoveTo(pt(cx, cy))
				a := rng.Float64() * 6.3
				c.path.LineTo(pt(cx+sz*math.Cos(a), cy+sz*math.Sin(a)))
			case 1:
				c.path.MoveTo(pt(cx, cy))
				for range 2 + rng.Intn(4) {
					c.path.LineTo(pt(cx+sz*rng.Float64(), cy+sz*rng.Float64()))
				}
			case 2:
				c.path.AddEllipse(pt(cx, cy), size, size*(0.3+0.7*rng.Float32()))
			default:
				c.path.MoveTo(pt(cx, cy))
				c.path.CubicTo(pt(cx+sz*rng.Float64(), cy-sz*rng.Float64()), pt(cx-sz*rng.Float64(), cy+sz*rng.Float64()), pt(cx+sz*rng.Float64(), cy+sz*rng.Float64()))
			}
			c.style = randomStyle(size)
			d := 0.5 + 8*rng.Float32()
			c.style.Dashes = []float32{d, 0.5 + 6*rng.Float32()}
			if rng.Intn(3) == 0 {
				c.style.Dashes = append(c.style.Dashes, d*rng.Float32(), 1+3*rng.Float32())
			}
			c.style.DashOffset = 10 * rng.Float32()
			c.class, c.name = "dashes", fmt.Sprintf("dashes%v", c.style.Dashes)
		case 5: // a curve stroked, which may loop
			c.path.MoveTo(pt(cx, cy))
			c.path.CubicTo(pt(cx+sz*rng.Float64(), cy-sz*rng.Float64()), pt(cx-sz*rng.Float64(), cy+sz*rng.Float64()), pt(cx+sz*rng.Float64(), cy+0.5*sz*rng.Float64()))
			if rng.Intn(2) == 0 {
				c.path.QuadTo(pt(cx+sz*rng.Float64(), cy+sz*rng.Float64()), pt(cx, cy+sz*rng.Float64()))
			}
			c.style, c.class, c.name = randomStyle(size), "curve", "curve stroked"
		default: // closed curves that cross themselves, one or two loops
			for range 1 + rng.Intn(2) {
				c.path.MoveTo(pt(cx+sz*rng.Float64(), cy+sz*rng.Float64()))
				for range 2 + rng.Intn(3) {
					c.path.CubicTo(pt(cx+sz*rng.Float64(), cy+sz*rng.Float64()), pt(cx+sz*rng.Float64(), cy+sz*rng.Float64()), pt(cx+sz*rng.Float64(), cy+sz*rng.Float64()))
				}
				c.path.Close()
			}
			c.class, c.name = "blob", fmt.Sprintf("blob(%v)", c.rule)
		}
		c.m = randomTransform(rng, pt(cx, cy))
		out = append(out, c)
	}
	return out
}

// edgeStats counts what checkEdgeCases found for a class of shapes.
type edgeStats struct {
	shapes, drawn, atlas, oriented int
	pixels, partial, over1, worst  int
	zero                           int // empty on one side only
}

// checkEdgeCases draws every case alone and compares the coverage of those
// drawn from edges with the rasterizer's own, failing the test for any
// pixel more than two levels off. It returns the counts by class.
func checkEdgeCases(t *testing.T, cases []edgeCase) map[string]*edgeStats {
	t.Helper()
	stats := map[string]*edgeStats{}
	size := image.Pt(1400, 1100)
	var e Encoder
	var k raster.Masker
	for i, c := range cases {
		sc := stats[c.class]
		if sc == nil {
			sc = &edgeStats{}
			stats[c.class] = sc
		}
		sc.shapes++
		b := gfx.NewBuilder()
		b.PushTransform(c.m)
		if c.style != nil {
			b.StrokePath(c.path, *c.style, gfx.Black)
		} else {
			b.FillPath(c.path, c.rule, gfx.Black)
		}
		b.PopTransform()
		f := e.Encode(b.Finish(), size, Options{})
		// The pixels the shape may touch.
		path, rule := c.path, c.rule
		if c.style != nil {
			path, rule = k.StrokeOutline(c.path, *c.style, c.m), gfx.NonZero
		}
		rect := pathPixels(&c.m, path).Inset(-2).Intersect(image.Rectangle{Max: size})
		got, edges, atlas, _ := edgeCoverageOf(t, f, rect)
		e.EndFrame()
		if edges == 0 && atlas == 0 {
			continue // a rectangle drawn as one, or nothing that shows
		}
		if atlas != 0 {
			if edges != 0 {
				t.Errorf("%d %s: %d instances from edges, %d from the atlas", i, c.name, edges, atlas)
			}
			sc.atlas++
			continue
		}
		sc.drawn++
		for j := range instances(f) {
			bd, a := floats(f, j, SlotBounds), floats(f, j, SlotShape)
			if head(f, j)[0]&FlagCoverEdges == FlagCoverEdges && (a[0] != bd[0] || a[1] != bd[1]) {
				sc.oriented++
				break
			}
		}
		want := make([]uint8, len(got))
		k.Fill(want, rect, c.m, path, rule)
		k.EndFrame()
		bad := 0
		for j := range got {
			d := int(got[j]) - int(want[j])
			if d < 0 {
				d = -d
			}
			if want[j] != 0 || got[j] != 0 {
				sc.pixels++
			}
			if (want[j] != 0 && want[j] != 255) || (got[j] != 0 && got[j] != 255) {
				sc.partial++
			}
			if d > 1 {
				sc.over1++
			}
			if (want[j] == 0) != (got[j] == 0) {
				sc.zero++
			}
			sc.worst = max(sc.worst, d)
			if d > 2 && bad < 3 {
				bad++
				t.Errorf("%d %s: pixel %d,%d: %d from edges, %d by the rasterizer", i, c.name, j%rect.Dx(), j/rect.Dx(), got[j], want[j])
			}
		}
	}
	return stats
}

// TestEdgeCoverage compares the coverage the shader computes from edges
// with the rasterizer's own, for convex shapes of every kind and for shapes
// whose contours cross, nest or touch (ADR-333): within a level but for a
// few pixels, and never more than two.
func TestEdgeCoverage(t *testing.T) {
	rng := rand.New(rand.NewSource(7))
	convex := checkEdgeCases(t, randomConvex(rng, 400))["convex"]
	if convex.drawn < 300 || convex.atlas != 0 {
		t.Errorf("only %d shapes of 400 drawn from edges, %d through the atlas", convex.drawn, convex.atlas)
	}
	if convex.oriented < 50 {
		t.Errorf("only %d shapes in a parallelogram of their own", convex.oriented)
	}
	stats := checkEdgeCases(t, randomOverlapping(rng, 700))
	for _, class := range []string{"convex", "star", "ring", "stroked ring", "polyline", "dashes", "curve", "blob"} {
		sc := stats[class]
		if class == "convex" {
			sc = convex
		}
		t.Logf("%-12s %3d of %3d from edges (%2d through the atlas, %3d in a parallelogram), %7d pixels covered, %6d in part: %3d differ by more than a level, %3d are empty on one side only, the largest difference is %d",
			class, sc.drawn, sc.shapes, sc.atlas, sc.oriented, sc.pixels, sc.partial, sc.over1, sc.zero, sc.worst)
		// Dense dashes found past maxShapeEdges points and many apart on a
		// thin line (thinPixels) go through the atlas: 5 of the 100 dashes.
		if sc.drawn < sc.shapes*90/100 {
			t.Errorf("%s: only %d of %d shapes drawn from edges", class, sc.drawn, sc.shapes)
		}
		// Convex shapes have 0.18% of their pixels in part (neither empty
		// nor full) more than a level off.
		if share := float64(sc.over1) / float64(sc.partial); share > 0.003 {
			t.Errorf("%s: %.3f%% of the pixels in part differ by more than a level", class, 100*share)
		}
	}
	if share := float64(convex.over1) / float64(convex.pixels); share > 1e-4 {
		t.Errorf("convex: %.4f%% of the pixels differ by more than a level", 100*share)
	}
}

// randomDots returns n small closed shapes stroked about as wide as they
// are, or wider: circles (the dots of an icon), ellipses, rounded
// rectangles, polygons, concave ones among them, and lines there and back,
// with every join, whose strokes leave no hole, and some just narrow enough
// to leave one.
func randomDots(rng *rand.Rand, n int) []edgeCase {
	var out []edgeCase
	pt := func(x, y float64) gfx.Point { return gfx.Point{X: float32(x), Y: float32(y)} }
	for i := range n {
		r := math.Pow(2, rng.Float64()*6-2) // 0.25 to 16 px
		cx, cy := 60+rng.Float64()*100, 60+rng.Float64()*100
		ry := r * (0.3 + 0.7*rng.Float64())
		c := edgeCase{class: "dot"}
		least := 2 * ry // the smaller side of the shape's box
		switch i % 6 {
		case 0:
			c.path.AddCircle(pt(cx, cy), float32(r))
			c.name, least = "circle", 2*r
		case 1:
			c.path.AddEllipse(pt(cx, cy), float32(r), float32(ry))
			c.name = "ellipse"
		case 2:
			c.path.AddRRect(gfx.NewRRect(gfx.RectXYWH(float32(cx), float32(cy), float32(2*r), float32(2*ry)), float32(0.8*ry*rng.Float64())))
			c.name = "rounded rectangle"
		case 3: // a triangle of any shape
			x0, y0, x1, y1 := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
			for j := range 3 {
				x, y := cx+2*r*rng.Float64(), cy+2*r*rng.Float64()
				x0, y0, x1, y1 = min(x0, x), min(y0, y), max(x1, x), max(y1, y)
				if j == 0 {
					c.path.MoveTo(pt(x, y))
				} else {
					c.path.LineTo(pt(x, y))
				}
			}
			c.path.Close()
			c.name, least = "triangle", min(x1-x0, y1-y0)
		case 4: // a line there and back
			a := rng.Float64() * 6.3
			c.path.MoveTo(pt(cx, cy))
			c.path.LineTo(pt(cx+2*r*math.Cos(a), cy+2*r*math.Sin(a)))
			c.path.Close()
			c.name, least = "line", r
		default: // a star of four points
			for j := range 8 {
				q := r
				if j%2 == 1 {
					q *= 0.4
				}
				a := math.Pi * float64(j) / 4
				if p := pt(cx+q*math.Cos(a), cy+q*math.Sin(a)); j == 0 {
					c.path.MoveTo(p)
				} else {
					c.path.LineTo(p)
				}
			}
			c.path.Close()
			c.name, least = "star", 2*r
		}
		st := gfx.NewStrokeStyle(float32(least * []float64{0.8, 0.98, 1, 1.02, 1.5, 4}[rng.Intn(6)]))
		st.Join = gfx.LineJoin(rng.Intn(3))
		c.style = &st
		c.name = fmt.Sprintf("%s (%.2f px, stroke %.2f, %v)", c.name, least, st.Width, st.Join)
		c.m = randomTransform(rng, pt(cx, cy))
		out = append(out, c)
	}
	return out
}

// TestEdgeDots compares the coverage of closed shapes stroked about as wide
// as they are, whose inner contour is all crossings, with the
// rasterizer's: those that leave no hole are their outer contour, without
// an analysis (filledIn), and none of the others costs the atlas a picture.
func TestEdgeDots(t *testing.T) {
	cases := randomDots(rand.New(rand.NewSource(5)), 600)
	sc := checkEdgeCases(t, cases)["dot"]
	t.Logf("%d of %d from edges (%d through the atlas), %d pixels covered, %d in part: %d differ by more than a level, %d are empty on one side only, the largest difference is %d",
		sc.drawn, sc.shapes, sc.atlas, sc.pixels, sc.partial, sc.over1, sc.zero, sc.worst)
	if sc.drawn != sc.shapes {
		t.Errorf("%d of %d drawn from edges", sc.drawn, sc.shapes)
	}
	if share := float64(sc.over1) / float64(sc.partial); share > 0.003 {
		t.Errorf("%.3f%% of the pixels in part differ by more than a level", 100*share)
	}
}

// TestEdgeShapes checks which paths are drawn from their edges: every
// kind (ADR-326, ADR-333), outlines that run twice along a line included,
// but for paths whose edges meet too often, and many contours apart on a
// thin line (thinPixels), which the rasterizer covers for less.
func TestEdgeShapes(t *testing.T) {
	poly := func(pts ...float32) gfx.Path {
		var p gfx.Path
		for i := 0; i < len(pts); i += 2 {
			if i == 0 {
				p.MoveTo(gfx.Point{X: pts[0], Y: pts[1]})
			} else {
				p.LineTo(gfx.Point{X: pts[i], Y: pts[i+1]})
			}
		}
		p.Close()
		return p
	}
	var circle, two, arc, polyline, dot, ring, seam, doubled, hatch gfx.Path
	circle.AddCircle(gfx.Point{X: 50, Y: 50}, 30)
	two.AddCircle(gfx.Point{X: 30, Y: 30}, 10)
	two.AddCircle(gfx.Point{X: 70, Y: 30}, 10)
	arc.AddArc(gfx.Arc{Center: gfx.Point{X: 50, Y: 50}, Radii: gfx.Point{X: 20, Y: 20}, StartAngle: 0, SweepAngle: 4}, 0)
	polyline.MoveTo(gfx.Point{X: 10, Y: 10})
	polyline.LineTo(gfx.Point{X: 50, Y: 60})
	polyline.LineTo(gfx.Point{X: 90, Y: 10})
	dot.MoveTo(gfx.Point{X: 20, Y: 20})
	dot.LineTo(gfx.Point{X: 20, Y: 20})
	ring.AddCircle(gfx.Point{X: 50, Y: 50}, 40)
	ring.AddCircle(gfx.Point{X: 50, Y: 50}, 20) // the same way round
	// A canvas ring: arc(), then arc() the other way, no moveTo between.
	seam.AddArc(gfx.Arc{Center: gfx.Point{X: 50, Y: 50}, Radii: gfx.Point{X: 40, Y: 40}, SweepAngle: 2 * math.Pi}, 0)
	seam.AddArc(gfx.Arc{Center: gfx.Point{X: 50, Y: 50}, Radii: gfx.Point{X: 20, Y: 20}, SweepAngle: -2 * math.Pi}, 0)
	seam.Close()
	for range 2 {
		doubled.MoveTo(gfx.Point{X: 10, Y: 10})
		doubled.LineTo(gfx.Point{X: 90, Y: 20})
		doubled.LineTo(gfx.Point{X: 40, Y: 80})
		doubled.Close()
	}
	hatch.MoveTo(gfx.Point{X: 2, Y: 2})
	for k := range 40 {
		y := 2 + float32(k)*2.4
		hatch.LineTo(gfx.Point{X: 98, Y: y})
		hatch.LineTo(gfx.Point{X: 2, Y: y + 1.2})
	}
	for k := range 40 {
		x := 2 + float32(k)*2.4
		hatch.LineTo(gfx.Point{X: x, Y: 98})
		hatch.LineTo(gfx.Point{X: x + 1.2, Y: 2})
	}
	var line, grid, wave, small gfx.Path
	line.MoveTo(gfx.Point{X: 10, Y: 10})
	line.LineTo(gfx.Point{X: 80, Y: 50})
	grid.MoveTo(gfx.Point{X: 2, Y: 50.5})
	grid.LineTo(gfx.Point{X: 98, Y: 50.5})
	// Wider than tall: the sweep runs along x.
	wave.MoveTo(gfx.Point{X: 5, Y: 50})
	for k := range 12 {
		wave.LineTo(gfx.Point{X: 12 + 7*float32(k), Y: 50 + 6*float32(1-2*(k%2))})
	}
	small.AddCircle(gfx.Point{X: 50.3, Y: 50.7}, 1.5)
	round, dashed, dense := gfx.NewStrokeStyle(4), gfx.NewStrokeStyle(4), gfx.NewStrokeStyle(1)
	round.Cap = gfx.CapRound
	dashed.Dashes = []float32{5, 5}
	dense.Dashes = []float32{0.3, 0.3}
	for _, c := range []struct {
		name  string
		path  gfx.Path
		rule  gfx.FillRule
		style *gfx.StrokeStyle
		edges bool
	}{
		{"triangle", poly(10, 10, 90, 20, 40, 80), gfx.NonZero, nil, true},
		{"triangle, the other way", poly(10, 10, 40, 80, 90, 20), gfx.NonZero, nil, true},
		{"circle", circle, gfx.NonZero, nil, true},
		{"open arc (filled: its chord closes it)", arc, gfx.NonZero, nil, true},
		{"line", line, gfx.NonZero, &round, true},
		{"line with butt caps", line, gfx.NonZero, &gfx.StrokeStyle{Width: 3}, true},
		{"a dot (a line of no length, round caps)", dot, gfx.NonZero, &round, true},
		{"the area under a curve (monotone along x)", poly(5, 90, 5, 40, 20, 60, 35, 20, 50, 55, 65, 30, 80, 70, 95, 45, 95, 90), gfx.NonZero, nil, true},
		{"a zigzag band (monotone along y)", poly(20, 5, 40, 30, 15, 60, 45, 95, 70, 95, 40, 60, 65, 30, 45, 5), gfx.NonZero, nil, true},
		{"a bow tie (its runs cross)", poly(10, 10, 90, 90, 90, 10, 10, 90), gfx.NonZero, nil, true},
		{"L shape", poly(10, 10, 50, 10, 50, 40, 90, 40, 90, 80, 10, 80), gfx.NonZero, nil, true},
		{"U shape", poly(10, 10, 30, 10, 30, 70, 70, 70, 70, 10, 90, 10, 90, 90, 10, 90), gfx.NonZero, nil, true},
		{"star", poly(50, 5, 61, 40, 98, 40, 68, 62, 79, 96, 50, 75, 21, 96, 32, 62, 2, 40, 39, 40), gfx.NonZero, nil, true},
		{"pentagram", poly(50, 5, 79, 96, 2, 40, 98, 40, 21, 96), gfx.NonZero, nil, true},
		{"pentagram, even-odd", poly(50, 5, 79, 96, 2, 40, 98, 40, 21, 96), gfx.EvenOdd, nil, true},
		{"two circles", two, gfx.NonZero, nil, true},
		{"a ring, even-odd", ring, gfx.EvenOdd, nil, true},
		{"a ring filled in (nonzero, both the same way)", ring, gfx.NonZero, nil, true},
		{"a ring with a seam", seam, gfx.NonZero, nil, true},
		{"circle, stroked (a ring)", circle, gfx.NonZero, &round, true},
		{"polyline, stroked", polyline, gfx.NonZero, &round, true},
		{"dashed line", line, gfx.NonZero, &dashed, true},
		{"a zigzag stroked, wider than tall", wave, gfx.NonZero, &gfx.StrokeStyle{Width: 3}, true},
		{"a triangle twice (its edges doubled, kept once)", doubled, gfx.NonZero, nil, true},
		{"a hatch stroked (thousands of crossings)", hatch, gfx.NonZero, &gfx.StrokeStyle{Width: 0.8}, false},
		{"a line of 160 dashes (thin, and apart)", grid, gfx.NonZero, &dense, false},
		{"a dot stroked wider than its radius (its inner joins all cross)", small, gfx.NonZero, &gfx.StrokeStyle{Width: 3}, true},
	} {
		b := gfx.NewBuilder()
		if c.style != nil {
			b.StrokePath(c.path, *c.style, gfx.Black)
		} else {
			b.FillPath(c.path, c.rule, gfx.Black)
		}
		var e Encoder
		f := e.Encode(b.Finish(), image.Pt(100, 100), Options{})
		_, edges, atlas, _ := edgeCoverageOf(t, f, image.Rect(0, 0, 100, 100))
		if got := edges > 0; got != c.edges || (got && atlas > 0) || (!got && atlas == 0) {
			t.Errorf("%s: %d instances from edges, %d from the atlas; want edges: %v", c.name, edges, atlas, c.edges)
		}
	}
}

// TestEdgesAlongOneLine compares the coverage of shapes whose edges lie
// along one line, the same way or not, with the rasterizer's: contours
// drawn twice or three times, rectangles stacked over each other, square
// caps of dashes that overlap, and dashes whose rays share a height
// (rayRow). All are drawn from edges; a contour twice under even-odd is
// nothing at all.
func TestEdgesAlongOneLine(t *testing.T) {
	tri := func(p *gfx.Path, reverse bool) {
		pts := []gfx.Point{{X: 10.3, Y: 10.6}, {X: 90.2, Y: 20.1}, {X: 40.7, Y: 80.4}}
		if reverse {
			pts[1], pts[2] = pts[2], pts[1]
		}
		p.MoveTo(pts[0])
		p.LineTo(pts[1])
		p.LineTo(pts[2])
		p.Close()
	}
	var twice, thrice, back, stack, line gfx.Path
	tri(&twice, false)
	tri(&twice, false)
	for range 3 {
		tri(&thrice, false)
	}
	tri(&back, false)
	tri(&back, false)
	tri(&back, true)
	stack.AddRect(gfx.RectXYWH(10.3, 10.2, 40.4, 39.9))
	stack.AddRect(gfx.RectXYWH(10.3, 30.4, 40.4, 40.5))
	line.MoveTo(gfx.Point{X: 20.3, Y: 40.5})
	line.LineTo(gfx.Point{X: 380.2, Y: 40.5})
	square := gfx.StrokeStyle{Width: 4, Cap: gfx.CapSquare, Dashes: []float32{2, 1}}
	wide := gfx.StrokeStyle{Width: 6, Dashes: []float32{3, 3}}
	turn := func(a float32) gfx.Affine {
		return gfx.RotateAbout(a, gfx.Point{X: 200, Y: 40}).Mul(gfx.Translate(0, 100))
	}
	cases := []edgeCase{
		{name: "a triangle twice", path: twice, rule: gfx.NonZero, m: gfx.Translate(0.3, 0.6)},
		{name: "a triangle twice, scaled", path: twice, rule: gfx.NonZero, m: gfx.Scale(3.7, 3.7)},
		{name: "a triangle three times, even-odd", path: thrice, rule: gfx.EvenOdd, m: gfx.Identity},
		{name: "a triangle twice, and once the other way", path: back, rule: gfx.NonZero, m: gfx.Identity},
		{name: "rectangles stacked, the same way round", path: stack, rule: gfx.NonZero, m: gfx.Identity},
		{name: "rectangles stacked, even-odd", path: stack, rule: gfx.EvenOdd, m: gfx.Translate(0.5, 0.25)},
		{name: "rectangles stacked, turned", path: stack, rule: gfx.NonZero, m: gfx.RotateAbout(0.4, gfx.Point{X: 30, Y: 40})},
		{name: "square caps that overlap, along x", path: line, style: &square, m: gfx.Identity},
		{name: "square caps that overlap, along y", path: line, style: &square, m: turn(math.Pi / 2)},
		{name: "square caps that overlap, turned", path: line, style: &square, m: turn(0.4)},
		{name: "wide dashes along x", path: line, style: &wide, m: gfx.Translate(0.2, 0.7)},
	}
	for i := range cases {
		cases[i].class = "along"
	}
	sc := checkEdgeCases(t, cases)["along"]
	t.Logf("%d of %d from edges, %d pixels covered, %d in part: %d differ by more than a level, the largest difference is %d",
		sc.drawn, sc.shapes, sc.pixels, sc.partial, sc.over1, sc.worst)
	if sc.drawn != sc.shapes {
		t.Errorf("%d of %d drawn from edges", sc.drawn, sc.shapes)
	}
	var e Encoder
	f := e.Encode(gfxtest.Build(func(b *gfx.Builder) { b.FillPath(twice, gfx.EvenOdd, gfx.Black) }), image.Pt(100, 100), Options{})
	if _, edges, atlas, _ := edgeCoverageOf(t, f, image.Rect(0, 0, 100, 100)); edges != 0 || atlas != 0 {
		t.Errorf("a triangle twice, even-odd: %d instances from edges, %d from the atlas; want none", edges, atlas)
	}
}

// TestEdgeBorders: a panel's border (a ring of two rounded rectangles) is
// drawn from its edges in the rows and columns they reach, each side
// between the corners by one instance, with the rasterizer's coverage
// (checkEdgeCases): a pixel no edge reaches is not drawn at all.
func TestEdgeBorders(t *testing.T) {
	rng := rand.New(rand.NewSource(11))
	var cases []edgeCase
	var sizes []struct{ r, th float32 }
	for i := range 60 {
		s := []float32{1, 1.25, 1.5, 2}[i%4]
		w, h := 240+rng.Float32()*400, 60+rng.Float32()*300
		x, y := 10+rng.Float32()*40, 10+rng.Float32()*40
		r, th := rng.Float32()*16, 0.5+rng.Float32()*2.5
		var p gfx.Path
		p.AddRRect(gfx.NewRRect(gfx.RectXYWH(x, y, w, h), r))
		inner := gfx.NewRRect(gfx.RectXYWH(x+th, y+th, w-2*th, h-2*th), max(r-th, 0))
		rule := gfx.EvenOdd
		if i%3 == 0 {
			// The other way round, under nonzero: a border as core draws it.
			var q gfx.Path
			q.AddRRect(inner)
			p = appendPath(p, reversed(q))
			rule = gfx.NonZero
		} else {
			p.AddRRect(inner)
		}
		cases = append(cases, edgeCase{name: fmt.Sprintf("border %d (%.0fx%.0f, radius %.1f, %.2f px, x%v)", i, w, h, r, th, s), class: "border", path: p, rule: rule, m: gfx.Scale(s, s)})
		sizes = append(sizes, struct{ r, th float32 }{r, th})
	}
	sc := checkEdgeCases(t, cases)["border"]
	if sc.drawn != sc.shapes {
		t.Errorf("%d of %d borders drawn from edges", sc.drawn, sc.shapes)
	}
	var e Encoder
	for i, c := range cases {
		b := gfx.NewBuilder()
		b.PushTransform(c.m)
		b.FillPath(c.path, c.rule, gfx.Black)
		b.PopTransform()
		f := e.Encode(b.Finish(), image.Pt(1400, 1100), Options{})
		bounds := pathPixels(&c.m, c.path)
		// The rows and columns of the sides, and the cells of the corners.
		sc, th, r := float64(c.m.MaxScale()), float64(sizes[i].th), float64(sizes[i].r)
		corner := int(math.Ceil(sc*(r+th))) + 2*coverCell
		want := 2*(bounds.Dx()+bounds.Dy())*int(math.Ceil(sc*th)+3) + 4*corner*corner
		px, long, tall := 0, 0, 0
		for j := range instances(f) {
			if head(f, j)[0]&FlagCoverEdges != FlagCoverEdges {
				continue
			}
			bd := floats(f, j, SlotBounds)
			w, h := int(bd[2]-bd[0]), int(bd[3]-bd[1])
			px += w * h
			if w > bounds.Dx()/2 {
				long++
			}
			if h > bounds.Dy()/2 && w <= edgePieceSize {
				tall++
			}
		}
		e.EndFrame()
		if px > want {
			t.Errorf("%s: %d pixels drawn from edges, want at most %d", c.name, px, want)
		}
		if long != 2 {
			t.Errorf("%s: %d instances span half its width, want 2 (its top and bottom)", c.name, long)
		}
		// A side shorter than its corners and their cells is several.
		if bounds.Dy() > 4*corner && tall != 2 {
			t.Errorf("%s: %d instances span half its height, want 2 (its left and right)", c.name, tall)
		}
	}
}

// reversed returns the polygon p, flattened and run the other way.
func reversed(p gfx.Path) gfx.Path {
	var pts []gfx.Point
	var f gfx.Flattener
	f.Flatten(p, 0.05, func(v gfx.Verb, q gfx.Point) {
		if v == gfx.MoveTo || v == gfx.LineTo {
			pts = append(pts, q)
		}
	})
	var out gfx.Path
	for i := len(pts) - 1; i >= 0; i-- {
		if i == len(pts)-1 {
			out.MoveTo(pts[i])
		} else {
			out.LineTo(pts[i])
		}
	}
	out.Close()
	return out
}

// chartLine returns the points of a chart n points long over w x h pixels,
// each at a height of its own: open, or with the area under it.
func chartLine(rng *rand.Rand, n int, w, h float64, area bool) (p gfx.Path) {
	for i := range n {
		if q := gfx.Pt(float32(w*float64(i)/float64(n-1)), float32(h*rng.Float64())); i == 0 {
			p.MoveTo(q)
		} else {
			p.LineTo(q)
		}
	}
	if area {
		p.LineTo(gfx.Pt(float32(w), float32(1.2*h)))
		p.LineTo(gfx.Pt(0, float32(1.2*h)))
		p.Close()
	}
	return p
}

// TestEdgeSums bounds what the pixels of a shape sum, however many edges it
// has: the line of a chart of a thousand points summed 2.8 thousand million
// edges a frame when its pieces were those of the atlas, about half a second
// on the UHD 630. No shape takes the atlas, and the coverage is the
// rasterizer's.
func TestEdgeSums(t *testing.T) {
	st := gfx.StrokeStyle{Width: 2}
	size := image.Pt(2880, 1800)
	rng := rand.New(rand.NewSource(3))
	for _, n := range []int{30, 100, 300, 1000} {
		for _, area := range []bool{false, true} {
			b := gfx.NewBuilder()
			b.PushTransform(gfx.Translate(20.3, 20.4))
			if p := chartLine(rng, n, 2700, 1000, area); area {
				b.FillPath(p, gfx.NonZero, gfx.Black)
			} else {
				b.StrokePath(p, st, gfx.Black)
			}
			b.PopTransform()
			var e Encoder
			f := e.Encode(b.Finish(), size, Options{})
			pieces, px, sums := 0, 0, 0
			for j := range instances(f) {
				if head(f, j)[0]&FlagCoverEdges == FlagCoverEdges {
					bd := floats(f, j, SlotBounds)
					a := int(bd[2]-bd[0]) * int(bd[3]-bd[1])
					pieces, px, sums = pieces+1, px+a, sums+a*int(slotInts(f, j, SlotTex)[1])
				}
			}
			t.Logf("%4d points, area %-5v: %4d pieces, %.1f million pixels, %4.1f million sums", n, area, pieces, float64(px)/1e6, float64(sums)/1e6)
			if pieces == 0 || uploads(f) != 0 {
				t.Errorf("%d points, area %v: %d pieces from edges, %d uploads", n, area, pieces, uploads(f))
			}
			if sums > 10*px {
				t.Errorf("%d points, area %v: %d sums at %d pixels, want at most 10 each", n, area, sums, px)
			}
		}
	}
	var cases []edgeCase
	for i := range 12 {
		c := edgeCase{class: "chart", name: "chart", path: chartLine(rng, 20+40*i, 900, 500, i%2 == 0), m: gfx.Translate(20.3, 20.4)}
		if i%2 == 1 {
			c.style = &st
		}
		cases = append(cases, c)
	}
	sc := checkEdgeCases(t, cases)["chart"]
	t.Logf("%d of %d from edges, %d pixels in part: %d differ by more than a level, the largest difference is %d", sc.drawn, sc.shapes, sc.partial, sc.over1, sc.worst)
	if sc.drawn != sc.shapes {
		t.Errorf("%d of %d charts drawn from edges", sc.drawn, sc.shapes)
	}
	// Several edges cross most of these pixels, each truncated to the grid
	// by the rasterizer: 0.45%, however the shape is cut into pieces.
	if share := float64(sc.over1) / float64(sc.partial); share > 0.006 {
		t.Errorf("%.3f%% of the pixels in part differ by more than a level", 100*share)
	}
}

// TestEdgeBoxSums bounds what the pixels of a turned shape sum: one of few
// edges whose bounding box is mostly empty is one piece along its longest
// edge, and a panel of 2400 x 1200 px with small corners summed 92 million
// edges in it, 14 ms a frame on the UHD 630. A long line stays one piece.
func TestEdgeBoxSums(t *testing.T) {
	for _, c := range []struct {
		name   string
		w, h   float32
		radius float32
		one    bool
	}{
		{"a line", 2400, 3, 0, true},
		{"a wide line", 2400, 40, 0, true},
		{"a panel", 2400, 1200, 0, false},
		{"a panel with corners", 2400, 1200, 8, false},
		{"a card with corners", 600, 400, 8, false},
	} {
		for _, turn := range []float32{0.2, 0.5, 0.8} { // radians
			var p gfx.Path
			p.AddRRect(gfx.NewRRect(gfx.RectXYWH(1440-c.w/2, 900-c.h/2, c.w, c.h), c.radius))
			b := gfx.NewBuilder()
			b.FillPath(p.Transform(gfx.RotateAbout(turn, gfx.Pt(1440, 900))), gfx.NonZero, gfx.Black)
			var e Encoder
			f := e.Encode(b.Finish(), image.Pt(2880, 1800), Options{})
			pieces, sums := 0, 0.0
			for j := range instances(f) {
				if head(f, j)[0]&FlagCoverEdges == FlagCoverEdges {
					// The parallelogram the instance is drawn in.
					x, y := floats(f, j, SlotShape), floats(f, j, SlotShape+1)
					area := math.Abs(float64((x[2]-x[0])*(y[1]-x[1]) - (x[3]-x[1])*(y[0]-x[0])))
					pieces, sums = pieces+1, sums+area*float64(slotInts(f, j, SlotTex)[1])
				}
			}
			t.Logf("%-20s turned %.1f: %3d pieces, %6.0f thousand sums", c.name, turn, pieces, sums/1e3)
			if uploads(f) != 0 || (pieces == 1) != c.one || sums > 1e6 {
				t.Errorf("%s turned %v: %d pieces from edges sum %.0f edges, %d uploads; want one piece: %v, and at most a million sums", c.name, turn, pieces, sums, uploads(f), c.one)
			}
		}
	}
}

// TestEdgesKept: a shape drawn from the boundary of its union keeps it, and
// so does a monotone one of many edges; one the atlas draws stays there:
// the frames after give the same instances
// and edges, upload nothing, and the shape drawn twice a frame, whole
// pixels apart, is one.
func TestEdgesKept(t *testing.T) {
	var ring, grid, smooth gfx.Path
	smooth.MoveTo(gfx.Point{X: 3, Y: 40})
	for x := float32(3); x < 90; x += 20 {
		smooth.CubicTo(gfx.Point{X: x + 8, Y: 0}, gfx.Point{X: x + 12, Y: 50}, gfx.Point{X: x + 20, Y: 25})
	}
	ring.AddCircle(gfx.Point{X: 30.3, Y: 25.6}, 15)
	grid.MoveTo(gfx.Point{X: 2, Y: 30.5})
	grid.LineTo(gfx.Point{X: 98, Y: 30.5})
	for _, c := range []struct {
		name  string
		path  gfx.Path
		style gfx.StrokeStyle
		edges bool
	}{
		{"a ring stroked", ring, gfx.StrokeStyle{Width: 4}, true},
		{"a smooth line", smooth, gfx.StrokeStyle{Width: 1.5}, true},
		{"a line of 160 dashes", grid, gfx.StrokeStyle{Width: 1, Dashes: []float32{0.3, 0.3}}, false},
	} {
		var e Encoder
		var first frameCopy
		for frame := range 3 {
			b := gfx.NewBuilder()
			for _, dy := range []float32{0, 50} {
				b.PushTransform(gfx.Translate(0, dy))
				b.StrokePath(c.path, c.style, gfx.Black)
				b.PopTransform()
			}
			f := e.Encode(b.Finish(), image.Pt(100, 100), Options{})
			_, edges, atlas, _ := edgeCoverageOf(t, f, image.Rect(0, 0, 100, 100))
			if got := edges > 0; got != c.edges || (got && atlas > 0) || (!got && atlas == 0) {
				t.Errorf("%s, frame %d: %d instances from edges, %d from the atlas; want edges: %v", c.name, frame, edges, atlas, c.edges)
			}
			if frame == 0 {
				first = copyFrame(f)
			} else if n := uploads(f); n != 0 || !bytes.Equal(f.Instances, first.instances) || !slices.Equal(f.Edges, first.edges) {
				t.Errorf("%s, frame %d: %d uploads, or other instances or edges than the first frame's", c.name, frame, n)
			}
			e.EndFrame()
		}
		if n := len(e.res.shapes); n != 1 {
			t.Errorf("%s: %d shapes kept, want 1", c.name, n)
		}
	}
}

// TestEdgesKeptBounded: the edges kept take at most maxEdgeBytes, whatever
// the frames draw, and the count of them is right. Lines that change every
// frame, some 2 MiB of them, do not push out the one that stays; and a page
// of more lines than fit, the same every frame, gives the same instances and
// edges every time, those kept and those cut again.
func TestEdgesKeptBounded(t *testing.T) {
	rng := rand.New(rand.NewSource(5))
	style := gfx.StrokeStyle{Width: 2}
	lines := func(n int) []gfx.Path {
		ps := make([]gfx.Path, n)
		for i := range ps {
			ps[i] = chartLine(rng, 1000, 2700, 1000, false)
		}
		return ps
	}
	encode := func(e *Encoder, ps ...gfx.Path) *Frame {
		b := gfx.NewBuilder()
		for _, p := range ps {
			b.StrokePath(p, style, gfx.Black)
		}
		f := e.Encode(b.Finish(), image.Pt(2880, 1800), Options{})
		if uploads(f) != 0 {
			t.Fatalf("%d uploads: a line takes the atlas", uploads(f))
		}
		var sum int64
		for _, sh := range e.res.shapes {
			sum += sh.edgeBytes()
		}
		if sum != e.res.edgeBytes || sum > maxEdgeBytes {
			t.Fatalf("frame %d: %d bytes of edges kept, counted as %d; the limit is %d", e.res.frame, sum, e.res.edgeBytes, maxEdgeBytes)
		}
		return f
	}

	var e Encoder
	stays := lines(1)[0]
	encode(&e, stays)
	var kept *edgeShape
	for _, sh := range e.res.shapes {
		kept = sh.edge
	}
	for range 15 {
		e.EndFrame()
		encode(&e, append(lines(2), stays)...)
		found := false
		for _, sh := range e.res.shapes {
			found = found || sh.edge == kept
		}
		if !found {
			t.Fatalf("frame %d: the line that stays was cut again", e.res.frame)
		}
	}

	e = Encoder{}
	page := lines(24)
	first := copyFrame(encode(&e, page...))
	if n := len(e.res.shapes); n == 0 || n == len(page) {
		t.Fatalf("%d of %d lines kept, want some", n, len(page))
	}
	e.EndFrame()
	if f := encode(&e, page...); !bytes.Equal(f.Instances, first.instances) || !slices.Equal(f.Edges, first.edges) {
		t.Error("the second frame of the page has other instances or edges than the first")
	}
	for range idleFrames + 2 {
		e.EndFrame()
	}
	if e.res.edgeBytes != 0 || len(e.res.shapes) != 0 {
		t.Errorf("idle: %d bytes of %d shapes kept", e.res.edgeBytes, len(e.res.shapes))
	}
}

// TestEdgesUnderFilters: under a color matrix that gives transparent pixels
// a color, where a level of coverage the rasterizer does not give would
// show, shapes take the atlas; under other filters, their edges.
func TestEdgesUnderFilters(t *testing.T) {
	shows := gfx.ColorMatrix{M: [20]float32{1, 0, 0, 0, 0, 0, 1, 0, 0, 0, 0, 0, 1, 0, 0, 0, 0, 0, 0.8, 0.2}}
	lum := gfx.ColorMatrix{M: [20]float32{15: 0.2125, 16: 0.7154, 17: 0.0721}}
	for _, c := range []struct {
		name    string
		filters []gfx.Filter
		edges   bool
	}{
		{"no filter", nil, true},
		{"a blur and a grayscale", []gfx.Filter{gfx.Blur{StdDev: 2}, gfx.Grayscale(1)}, true},
		{"a drop shadow", []gfx.Filter{gfx.DropShadow{Offset: gfx.Pt(2, 2), StdDev: 1, Color: gfx.Black}}, true},
		{"an alpha that does not vanish", []gfx.Filter{gfx.Blur{StdDev: 1}, shows}, false},
		{"the luminance to alpha", []gfx.Filter{lum}, false},
	} {
		for _, nested := range []bool{false, true} {
			b := gfx.NewBuilder()
			b.PushLayer(1, gfx.SrcOver, c.filters...)
			if nested {
				b.PushLayer(0.5, gfx.SrcOver)
			}
			b.FillPath(gfxtest.StarPath(50, 50, 40), gfx.NonZero, gfx.Black)
			if nested {
				b.PopLayer()
			}
			b.PopLayer()
			var e Encoder
			f := e.Encode(b.Finish(), image.Pt(100, 100), Options{})
			edges := 0
			for j := range instances(f) {
				if head(f, j)[0]&FlagCoverEdges == FlagCoverEdges {
					edges++
				}
			}
			if got := edges > 0; got != c.edges || (!got && uploads(f) == 0) {
				t.Errorf("%s (nested %v): %d instances from edges, %d uploads; want edges: %v", c.name, nested, edges, uploads(f), c.edges)
			}
		}
	}
}

// TestEdgesBesideFilters: a shape drawn under a filter that takes the atlas
// for it is drawn from its edges elsewhere, before and after it, on this
// frame and the next ones. Taking the atlas's picture where it has one, a
// region drawn again was a level apart from the full frame before it.
func TestEdgesBesideFilters(t *testing.T) {
	shows := gfx.ColorMatrix{M: [20]float32{1, 0, 0, 0, 0, 0, 1, 0, 0, 0, 0, 0, 1, 0, 0, 0, 0, 0, 0.8, 0.2}}
	var line gfx.Path
	line.MoveTo(gfx.Pt(5, 5))
	line.LineTo(gfx.Pt(90, 40))
	curve := chartLine(rand.New(rand.NewSource(1)), 40, 90, 45, false)
	for _, c := range []struct {
		name string
		draw func(b *gfx.Builder)
	}{
		{"a line", func(b *gfx.Builder) { b.StrokePath(line, gfx.StrokeStyle{Width: 3}, gfx.Black) }},
		{"a polyline", func(b *gfx.Builder) { b.StrokePath(curve, gfx.StrokeStyle{Width: 2}, gfx.Black) }},
		{"a star", func(b *gfx.Builder) { b.FillPath(gfxtest.StarPath(50, 25, 20), gfx.NonZero, gfx.Black) }},
	} {
		for _, first := range []bool{false, true} {
			b := gfx.NewBuilder()
			for k := range 2 {
				if (k == 0) == first {
					b.PushTransform(gfx.Translate(0, 100))
					b.PushLayer(1, gfx.SrcOver, shows)
					c.draw(b)
					b.PopLayer()
					b.PopTransform()
				} else {
					c.draw(b)
				}
			}
			dl := b.Finish()
			var e Encoder
			for frame, region := range []image.Rectangle{{}, image.Rect(0, 0, 100, 50), {}} {
				f := e.Encode(dl, image.Pt(100, 200), Options{Region: region})
				edges := 0
				for j := range instances(f) {
					if head(f, j)[0]&FlagCoverEdges == FlagCoverEdges {
						edges++
					}
				}
				if edges == 0 {
					t.Errorf("%s (the filter first: %v), frame %d: drawn from the atlas", c.name, first, frame)
				}
				e.EndFrame()
			}
		}
	}
}

// TestEdgesKeepNothing: frames of convex paths that move upload nothing and
// keep nothing to find them again, and a large one is cut into pieces whose
// insides are plain fills.
func TestEdgesKeepNothing(t *testing.T) {
	var e Encoder
	size := image.Pt(800, 600)
	for frame := range 5 {
		b := gfx.NewBuilder()
		for i := range 300 {
			x, y := float32(i%30)*25+float32(frame)*0.37, float32(i/30)*50+float32(frame)*0.21
			var p gfx.Path
			p.AddCircle(gfx.Point{X: x + 10, Y: y + 10}, 3.3)
			b.FillPath(p, gfx.NonZero, gfx.RGBA8(80, 70, 230, 200))
			var l gfx.Path
			l.MoveTo(gfx.Point{X: x, Y: y})
			l.LineTo(gfx.Point{X: x + 60, Y: y + 33})
			b.StrokePath(l, gfx.StrokeStyle{Width: 1}, gfx.RGBA8(20, 160, 220, 120))
		}
		f := e.Encode(b.Finish(), size, Options{})
		if n := uploads(f); n != 0 {
			t.Errorf("frame %d uploads %d pictures", frame, n)
		}
		e.EndFrame()
	}
	if r := e.res; len(r.shapes) != 0 || len(r.paths.byHash) != 0 || len(r.atlas[AtlasCoverage].entries) != 0 {
		t.Errorf("kept %d shapes, %d paths, %d pictures", len(r.shapes), len(r.paths.byHash), len(r.atlas[AtlasCoverage].entries))
	}
	// A large disk: pieces along its edge, its inside filled.
	b := gfx.NewBuilder()
	var p gfx.Path
	p.AddCircle(gfx.Point{X: 400, Y: 300}, 250.3)
	b.FillPath(p, gfx.NonZero, gfx.Black)
	f := e.Encode(b.Finish(), size, Options{})
	got, edges, atlas, fills := edgeCoverageOf(t, f, image.Rectangle{Max: size})
	if edges < 8 || fills == 0 || atlas != 0 {
		t.Errorf("a large disk: %d pieces from edges, %d filled, %d from the atlas", edges, fills, atlas)
	}
	want := make([]uint8, len(got))
	var k raster.Masker
	k.Fill(want, image.Rectangle{Max: size}, gfx.Identity, p, gfx.NonZero)
	for j := range got {
		if d := int(got[j]) - int(want[j]); d > 2 || d < -2 {
			t.Fatalf("a large disk: pixel %d,%d is %d, the rasterizer's %d", j%size.X, j/size.X, got[j], want[j])
		}
	}
}

// BenchmarkEncodeMoving measures frames of an animated canvas at scale 2
// (examples/canvas's particle field): 400 lines stroked between dots that
// move every frame, and the dots, encoded and ended, as a window's frames
// are. Nothing of them is found again in a later frame.
func BenchmarkEncodeMoving(b *testing.B) {
	var e Encoder
	b.ReportAllocs()
	frame := 0
	for b.Loop() {
		bl := gfx.NewBuilder()
		bl.PushTransform(gfx.Scale(2, 2))
		f := float32(frame)
		for i := range 400 {
			x, y := float32(i%40)*28+f*0.37, float32(i/40)*30+f*0.21
			var l gfx.Path
			l.MoveTo(gfx.Point{X: x, Y: y})
			l.LineTo(gfx.Point{X: x + 40 + float32(i%7), Y: y + 25 - float32(i%5)})
			bl.StrokePath(l, gfx.StrokeStyle{Width: 1}, gfx.RGBA8(20, 160, 220, 120))
			if i%4 == 0 {
				var p gfx.Path
				p.AddCircle(gfx.Point{X: x, Y: y}, 2.5)
				bl.FillPath(p, gfx.NonZero, gfx.RGBA8(80, 70, 230, 255))
			}
		}
		bl.PopTransform()
		e.Encode(bl.Finish(), image.Pt(2400, 700), Options{Scale: 1})
		e.EndFrame()
		frame++
	}
}

// glyphCases returns the outlines of Inter's glyphs for the characters of s
// as paths in em units (y down), filled with NonZero as the rasterizer
// fills a glyph drawn as a path: large, turned or skewed, at fractional
// positions. Inter is a variable font: many of its outlines overlap
// themselves (the crossbar of an A, the stem and bowl of a b).
func glyphCases(t *testing.T, rng *rand.Rand, s string) []edgeCase {
	t.Helper()
	f, err := sfnt.Parse(inter.Upright)
	if err != nil {
		t.Fatal(err)
	}
	var buf sfnt.Buffer
	upem := float32(f.UnitsPerEm())
	var out []edgeCase
	for _, r := range s {
		gi, err := f.GlyphIndex(&buf, r)
		if err != nil || gi == 0 {
			t.Fatalf("no glyph for %q: %v", r, err)
		}
		segs, err := f.LoadGlyph(&buf, gi, fixed.I(int(f.UnitsPerEm())), nil)
		if err != nil {
			t.Fatal(err)
		}
		c := edgeCase{class: "glyph", name: fmt.Sprintf("glyph %q", r), rule: gfx.NonZero}
		pt := func(p fixed.Point26_6) gfx.Point {
			return gfx.Point{X: float32(p.X) / 64 / upem, Y: float32(p.Y) / 64 / upem}
		}
		for _, sg := range segs {
			switch sg.Op {
			case sfnt.SegmentOpMoveTo:
				c.path.MoveTo(pt(sg.Args[0]))
			case sfnt.SegmentOpLineTo:
				c.path.LineTo(pt(sg.Args[0]))
			case sfnt.SegmentOpQuadTo:
				c.path.QuadTo(pt(sg.Args[0]), pt(sg.Args[1]))
			case sfnt.SegmentOpCubeTo:
				c.path.CubicTo(pt(sg.Args[0]), pt(sg.Args[1]), pt(sg.Args[2]))
			}
		}
		if c.path.IsEmpty() {
			continue
		}
		em := 40 + 500*rng.Float32()
		x, y := 40+300*rng.Float32(), em+40*rng.Float32()
		m := gfx.Translate(x, y).Mul(gfx.Scale(em, em))
		switch rng.Intn(3) {
		case 1:
			m = gfx.RotateAbout(rng.Float32()-0.5, gfx.Point{X: x, Y: y}).Mul(m)
		case 2:
			m = m.Mul(gfx.Affine{1, 0, -0.2, 1, 0, 0}) // oblique
		}
		c.m = m
		out = append(out, c)
		// A quarter turn: vertical runs where the glyph has flat ones.
		c.class, c.m = "glyph turned", gfx.Translate(x+0.2*em, y-em).Mul(gfx.Rotate(math.Pi/2)).Mul(gfx.Scale(em, em))
		out = append(out, c)
	}
	return out
}

// TestEdgeGlyphs compares the coverage of glyphs drawn as paths, from their
// edges, with the rasterizer's.
func TestEdgeGlyphs(t *testing.T) {
	rng := rand.New(rand.NewSource(3))
	stats := checkEdgeCases(t, glyphCases(t, rng, "AaBbCcDdEeFfGgHhIiJjKkLlMmNnOoPpQqRrSsTtUuVvWwXxYyZz0123456789&@#$%?!ßéñøÅæœ€"))
	for _, class := range []string{"glyph", "glyph turned"} {
		sc := stats[class]
		t.Logf("%s: %d of %d from edges (%d through the atlas), %d pixels covered, %d in part: %d differ by more than a level, %d are empty on one side only, the largest difference is %d",
			class, sc.drawn, sc.shapes, sc.atlas, sc.pixels, sc.partial, sc.over1, sc.zero, sc.worst)
		// Contours that overlap along a line the same way (a stem of each,
		// turned) are drawn from edges too.
		if sc.drawn != sc.shapes {
			t.Errorf("%s: %d of %d through the atlas", class, sc.atlas, sc.shapes)
		}
		if share := float64(sc.over1) / float64(sc.partial); share > 0.003 {
			t.Errorf("%s: %.3f%% of the pixels in part differ by more than a level", class, 100*share)
		}
	}
}

// longDash returns a line or a curve about n pixels long, turned from both
// axes, stroked with short dashes.
func longDash(curve bool, n float32) (gfx.Path, gfx.StrokeStyle) {
	var p gfx.Path
	p.MoveTo(gfx.Pt(5.3, 7.2))
	if curve {
		p.CubicTo(gfx.Pt(0.3*n, 0.6*n), gfx.Pt(0.6*n, -0.2*n), gfx.Pt(0.94*n, 0.34*n))
	} else {
		p.LineTo(gfx.Pt(0.94*n, 0.34*n))
	}
	style := gfx.NewStrokeStyle(2)
	style.Dashes = []float32{4, 4}
	return p, style
}

// TestLongDashes bounds the work of a long dashed line and curve by their
// edges, drawn from them and, where they are longer than maxEdgeShape,
// through the atlas: each of their hundreds of pieces looks at the edges
// around it, not at all of them.
func TestLongDashes(t *testing.T) {
	for _, curve := range []bool{false, true} {
		for _, n := range []float32{1600, 4200, 6400, 12800} {
			path, style := longDash(curve, n)
			e := Encoder{noPlain: true}
			e.Encode(gfxtest.Build(func(b *gfx.Builder) { b.StrokePath(path, style, gfx.Black) }), image.Pt(1920, 1080), Options{})
			r := e.res
			if len(r.shapes) != 1 {
				t.Fatalf("%d shapes", len(r.shapes))
			}
			for _, sh := range r.shapes {
				edges := len(sh.path.Points())
				// Halving the pieces takes a look a level; the atlas, its
				// edges sorted, a few.
				most := 40.0
				if sh.edge == nil {
					most = 8
					if len(sh.pieces) < 50 {
						t.Errorf("curve %v, %g px: %d pieces of the atlas", curve, n, len(sh.pieces))
					}
				} else if n > maxEdgeShape/0.94 {
					t.Errorf("curve %v, %g px: drawn from its edges, not through the atlas", curve, n)
				}
				got := float64(r.edge.work+r.masker.Looked()) / float64(edges)
				t.Logf("curve %v, %g px, %d edges: %.1f looks each, %d pieces of the atlas", curve, n, edges, got, len(sh.pieces))
				if got > most {
					t.Errorf("curve %v, %g px: the pieces look at each of the %d edges %.1f times, want at most %g", curve, n, edges, got, most)
				}
			}
		}
	}
}

// BenchmarkEncodeDashes is the first frame of a long dashed line or curve.
func BenchmarkEncodeDashes(b *testing.B) {
	for _, curve := range []bool{false, true} {
		for _, n := range []float32{1600, 4200, 6400} {
			path, style := longDash(curve, n)
			dl := gfxtest.Build(func(b *gfx.Builder) { b.StrokePath(path, style, gfx.Black) })
			b.Run(fmt.Sprintf("curve=%v/%g", curve, n), func(b *testing.B) {
				for b.Loop() {
					e := Encoder{noPlain: true}
					e.Encode(dl, image.Pt(1920, 1080), Options{})
				}
			})
		}
	}
}
