package gpu

import (
	"fmt"
	"image"
	"math"
	"math/rand"
	"testing"

	"github.com/kuronosu/tela/internal/gfx"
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

// convexCase is a shape of TestEdgeCoverage: a path filled, or stroked with
// style, under a transform.
type convexCase struct {
	name  string
	path  gfx.Path
	style *gfx.StrokeStyle
	m     gfx.Affine
}

// randomConvex returns n convex shapes: polygons, circles and ellipses,
// rectangles, and lines stroked with every cap, from a pixel to hundreds of
// pixels, at fractional positions, under scales, rotations and skews.
func randomConvex(rng *rand.Rand, n int) []convexCase {
	var out []convexCase
	transforms := func(c gfx.Point) gfx.Affine {
		switch rng.Intn(5) {
		case 0:
			return gfx.Identity
		case 1:
			s := 1 + float32(rng.Intn(3))*0.5
			return gfx.Scale(s, s)
		case 2:
			return gfx.RotateAbout(rng.Float32()*6.3, c)
		case 3:
			return gfx.Affine{1, 0.2 * rng.Float32(), 0.4*rng.Float32() - 0.2, 1, 0, 0}
		}
		return gfx.Scale(1+rng.Float32(), 0.5+rng.Float32())
	}
	for i := range n {
		size := float32(math.Pow(2, rng.Float64()*8.5)) // 1 to 360 px
		cx, cy := 20+rng.Float32()*400, 20+rng.Float32()*300
		var c convexCase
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
		c.m = gfx.Translate(rng.Float32()*3, rng.Float32()*3).Mul(transforms(gfx.Point{X: cx, Y: cy}))
		out = append(out, c)
	}
	return out
}

// TestEdgeCoverage compares the coverage the shader computes from edges
// with the rasterizer's own, for convex shapes of every kind: within a level
// but for a few pixels, and never more than two.
func TestEdgeCoverage(t *testing.T) {
	rng := rand.New(rand.NewSource(7))
	var total, over1, worst, drawn, oriented int
	for i, c := range randomConvex(rng, 400) {
		b := gfx.NewBuilder()
		b.PushTransform(c.m)
		if c.style != nil {
			b.StrokePath(c.path, *c.style, gfx.Black)
		} else {
			b.FillPath(c.path, gfx.NonZero, gfx.Black)
		}
		b.PopTransform()
		dl := b.Finish()
		size := image.Pt(1400, 1100)
		var e Encoder
		f := e.Encode(dl, size, Options{})
		rect := image.Rectangle{Max: size}
		got, edges, atlas, _ := edgeCoverageOf(t, f, rect)
		if edges == 0 && atlas == 0 {
			continue // a rectangle drawn as one, or nothing that shows
		}
		if edges == 0 || atlas != 0 {
			t.Errorf("%d %s: %d instances from edges, %d from the atlas", i, c.name, edges, atlas)
			continue
		}
		drawn++
		for i := range instances(f) {
			bd, a := floats(f, i, SlotBounds), floats(f, i, SlotShape)
			if head(f, i)[0]&FlagCoverEdges == FlagCoverEdges && (a[0] != bd[0] || a[1] != bd[1]) {
				oriented++
			}
		}
		want := make([]uint8, len(got))
		var k raster.Masker
		path := c.path
		if c.style != nil {
			path = k.StrokeOutline(c.path, *c.style, c.m)
		}
		k.Fill(want, rect, c.m, path, gfx.NonZero)
		for j := range got {
			d := int(got[j]) - int(want[j])
			if d < 0 {
				d = -d
			}
			if want[j] != 0 || got[j] != 0 {
				total++
			}
			if d > 1 {
				over1++
			}
			if d > worst {
				worst = d
				if d > 2 {
					t.Errorf("%d %s: pixel %d,%d: %d from edges, %d by the rasterizer", i, c.name, j%rect.Dx(), j/rect.Dx(), got[j], want[j])
				}
			}
		}
	}
	t.Logf("%d shapes from edges (%d in a parallelogram of their own), %d pixels covered: %d differ by more than a level, the largest difference is %d", drawn, oriented, total, over1, worst)
	if drawn < 300 {
		t.Errorf("only %d shapes of 400 drawn from edges", drawn)
	}
	if oriented < 50 {
		t.Errorf("only %d shapes in a parallelogram of their own", oriented)
	}
	if share := float64(over1) / float64(total); share > 1e-4 {
		t.Errorf("%.4f%% of the pixels differ by more than a level", 100*share)
	}
}

// TestEdgeShapes checks which paths are drawn from their edges: convex
// polygons, curves and lines, and not what can overlap itself or has holes.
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
	var circle, two, arc, polyline, dot gfx.Path
	circle.AddCircle(gfx.Point{X: 50, Y: 50}, 30)
	two.AddCircle(gfx.Point{X: 30, Y: 30}, 10)
	two.AddCircle(gfx.Point{X: 70, Y: 30}, 10)
	arc.AddArc(gfx.Arc{Center: gfx.Point{X: 50, Y: 50}, Radii: gfx.Point{X: 20, Y: 20}, StartAngle: 0, SweepAngle: 4}, 0)
	polyline.MoveTo(gfx.Point{X: 10, Y: 10})
	polyline.LineTo(gfx.Point{X: 50, Y: 60})
	polyline.LineTo(gfx.Point{X: 90, Y: 10})
	dot.MoveTo(gfx.Point{X: 20, Y: 20})
	dot.LineTo(gfx.Point{X: 20, Y: 20})
	var line gfx.Path
	line.MoveTo(gfx.Point{X: 10, Y: 10})
	line.LineTo(gfx.Point{X: 80, Y: 50})
	round, dashed := gfx.NewStrokeStyle(4), gfx.NewStrokeStyle(4)
	round.Cap = gfx.CapRound
	dashed.Dashes = []float32{5, 5}
	for _, c := range []struct {
		name  string
		path  gfx.Path
		style *gfx.StrokeStyle
		edges bool
	}{
		{"triangle", poly(10, 10, 90, 20, 40, 80), nil, true},
		{"triangle, the other way", poly(10, 10, 40, 80, 90, 20), nil, true},
		{"circle", circle, nil, true},
		{"open arc (filled: its chord closes it)", arc, nil, true},
		{"line", line, &round, true},
		{"line with butt caps", line, &gfx.StrokeStyle{Width: 3}, true},
		{"a dot (a line of no length, round caps)", dot, &round, true},
		{"the area under a curve (monotone along x)", poly(5, 90, 5, 40, 20, 60, 35, 20, 50, 55, 65, 30, 80, 70, 95, 45, 95, 90), nil, true},
		{"a zigzag band (monotone along y)", poly(20, 5, 40, 30, 15, 60, 45, 95, 70, 95, 40, 60, 65, 30, 45, 5), nil, true},
		{"a bow tie (monotone along x, its runs cross)", poly(10, 10, 90, 90, 90, 10, 10, 90), nil, false},
		{"L shape (steps across inside a run)", poly(10, 10, 50, 10, 50, 40, 90, 40, 90, 80, 10, 80), nil, false},
		{"U shape", poly(10, 10, 30, 10, 30, 70, 70, 70, 70, 10, 90, 10, 90, 90, 10, 90), nil, false},
		{"star", poly(50, 5, 61, 40, 98, 40, 68, 62, 79, 96, 50, 75, 21, 96, 32, 62, 2, 40, 39, 40), nil, false},
		{"pentagram (turns one way, twice around)", poly(50, 5, 79, 96, 2, 40, 98, 40, 21, 96), nil, false},
		{"two circles", two, nil, false},
		{"circle, stroked (a ring)", circle, &round, false},
		{"polyline, stroked", polyline, &round, false},
		{"dashed line", line, &dashed, false},
	} {
		b := gfx.NewBuilder()
		if c.style != nil {
			b.StrokePath(c.path, *c.style, gfx.Black)
		} else {
			b.FillPath(c.path, gfx.NonZero, gfx.Black)
		}
		var e Encoder
		f := e.Encode(b.Finish(), image.Pt(100, 100), Options{})
		_, edges, atlas, _ := edgeCoverageOf(t, f, image.Rect(0, 0, 100, 100))
		if got := edges > 0; got != c.edges || (got && atlas > 0) || (!got && atlas == 0) {
			t.Errorf("%s: %d instances from edges, %d from the atlas; want edges: %v", c.name, edges, atlas, c.edges)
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
