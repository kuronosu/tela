package raster

import (
	"bytes"
	"fmt"
	"hash/fnv"
	"image"
	"runtime"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/gfx"
)

// renderGraph renders a w x h list built by draw.
func renderGraph(w, h int, draw func(b *gfx.Builder)) *image.RGBA {
	b := gfx.NewBuilder()
	draw(b)
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	Render(img, b.Finish(), Options{Scale: 1, Workers: 1})
	return img
}

func gpx(img *image.RGBA, x, y int) [4]uint8 {
	i := img.PixOffset(x, y)
	return [4]uint8(img.Pix[i : i+4])
}

func TestGraphFlood(t *testing.T) {
	g := &gfx.FilterGraph{Region: gfx.Rect{X0: 10, Y0: 10, X1: 50, Y1: 40}, Prims: []gfx.FilterPrim{
		{Op: gfx.FeFlood{Color: gfx.Color{R: 1, A: 1}}, Subregion: gfx.Rect{X0: 10, Y0: 10, X1: 50, Y1: 40}},
	}}
	img := renderGraph(64, 64, func(b *gfx.Builder) {
		b.PushLayer(1, gfx.SrcOver, g)
		b.PopLayer()
	})
	if got := gpx(img, 20, 20); got != [4]uint8{255, 0, 0, 255} {
		t.Errorf("inside: %v", got)
	}
	if got := gpx(img, 5, 20); got != [4]uint8{} {
		t.Errorf("outside: %v", got)
	}
	if got := gpx(img, 50, 20); got != [4]uint8{} {
		t.Errorf("right edge: %v", got)
	}
}

func TestGraphOffsetRotated(t *testing.T) {
	g := &gfx.FilterGraph{Region: gfx.Rect{X0: 0, Y0: 0, X1: 40, Y1: 40}, Prims: []gfx.FilterPrim{
		{Op: gfx.FeOffset{DX: 10}, In: []gfx.FilterInput{gfx.SourceGraphic}, Subregion: gfx.Rect{X0: 0, Y0: 0, X1: 40, Y1: 40}},
	}}
	img := renderGraph(64, 64, func(b *gfx.Builder) {
		// A quarter turn about (32, 32): local x goes down.
		b.PushTransform(gfx.Affine{0, 1, -1, 0, 32, 0})
		b.PushLayer(1, gfx.SrcOver, g)
		b.FillRect(gfx.Rect{X0: 0, Y0: 0, X1: 10, Y1: 10}, gfx.Color{G: 1, A: 1})
		b.PopLayer()
		b.PopTransform()
	})
	// Local (10..20, 0..10) maps to device x in (22..32), y in (10..20).
	if got := gpx(img, 27, 15); got != [4]uint8{0, 255, 0, 255} {
		t.Errorf("moved: %v", got)
	}
	if got := gpx(img, 27, 5); got != [4]uint8{} {
		t.Errorf("original: %v", got)
	}
}

// graphOf returns a one-primitive graph over r (sRGB unless lin).
func graphOf(r gfx.Rect, lin bool, op gfx.FilterOp, in ...gfx.FilterInput) *gfx.FilterGraph {
	return &gfx.FilterGraph{Region: r, Prims: []gfx.FilterPrim{{Op: op, In: in, Subregion: r, LinearRGB: lin}}}
}

var (
	sg   = gfx.SourceGraphic
	full = gfx.Rect{X1: 16, Y1: 16}
)

// renderLayer renders a 16x16 list: the graphs over content.
func renderLayer(content func(b *gfx.Builder), gs ...*gfx.FilterGraph) *image.RGBA {
	return renderGraph(16, 16, func(b *gfx.Builder) {
		fs := make([]gfx.Filter, len(gs))
		for i, g := range gs {
			fs[i] = g
		}
		b.PushLayer(1, gfx.SrcOver, fs...)
		if content != nil {
			content(b)
		}
		b.PopLayer()
	})
}

func fill(r gfx.Rect, c gfx.Color) func(b *gfx.Builder) {
	return func(b *gfx.Builder) { b.FillRect(r, c) }
}

func TestGraphPrimitives(t *testing.T) {
	red := gfx.Color{R: 1, A: 1}
	white := gfx.Color{R: 1, G: 1, B: 1, A: 1}
	seagreen := gfx.Color{R: 46.0 / 255, G: 139.0 / 255, B: 87.0 / 255, A: 1}
	two := func(a, b gfx.FilterPrim) *gfx.FilterGraph {
		return &gfx.FilterGraph{Region: full, Prims: []gfx.FilterPrim{a, b}}
	}
	for _, tc := range []struct {
		name    string
		content func(b *gfx.Builder)
		g       *gfx.FilterGraph
		at      [2]int
		want    [4]uint8
	}{
		// filtra's arithmetic: k1/255·i1·i2 + k2·i1 + k3·i2 + 255·k4,
		// rounded; inside 239.7 -> 240, outside 142.8 -> 143.
		{"arithmetic", fill(gfx.Rect{X0: 4, Y0: 4, X1: 12, Y1: 12}, seagreen), two(
			gfx.FilterPrim{Op: gfx.FeFlood{Color: gfx.Color{B: 1, A: 0.8}}, Subregion: full},
			gfx.FilterPrim{Op: gfx.FeComposite{Op: gfx.CompositeArithmetic, K: [4]float32{0.1, 0.2, 0.3, 0.4}},
				In: []gfx.FilterInput{0, sg}, Subregion: full}), [2]int{8, 8}, [4]uint8{116, 144, 176, 240}},
		{"arithmetic outside", fill(gfx.Rect{X0: 4, Y0: 4, X1: 12, Y1: 12}, seagreen), two(
			gfx.FilterPrim{Op: gfx.FeFlood{Color: gfx.Color{B: 1, A: 0.8}}, Subregion: full},
			gfx.FilterPrim{Op: gfx.FeComposite{Op: gfx.CompositeArithmetic, K: [4]float32{0.1, 0.2, 0.3, 0.4}},
				In: []gfx.FilterInput{0, sg}, Subregion: full}), [2]int{1, 1}, [4]uint8{102, 102, 143, 143}},
		// Source-over of a half red flood onto the green source:
		// 128 + div255(255·127) = 255 alpha, green 127.
		{"merge", fill(full, gfx.Color{G: 1, A: 1}), two(
			gfx.FilterPrim{Op: gfx.FeFlood{Color: gfx.Color{R: 1, A: 0.5}}, Subregion: full},
			gfx.FilterPrim{Op: gfx.FeMerge{}, In: []gfx.FilterInput{sg, 0}, Subregion: full}),
			[2]int{3, 3}, [4]uint8{128, 127, 0, 255}},
		{"composite in", fill(gfx.Rect{X1: 8, Y1: 16}, red), two(
			gfx.FilterPrim{Op: gfx.FeFlood{Color: gfx.Color{B: 1, A: 1}}, Subregion: full},
			gfx.FilterPrim{Op: gfx.FeComposite{Op: gfx.CompositeIn}, In: []gfx.FilterInput{0, sg}, Subregion: full}),
			[2]int{12, 3}, [4]uint8{}},
		{"luminanceToAlpha", fill(full, white), graphOf(full, false,
			gfx.FeColorMatrix{M: [20]float32{15: 0.2126, 16: 0.7152, 17: 0.0722}}, sg), [2]int{5, 5}, [4]uint8{0, 0, 0, 255}},
		{"invert table", fill(full, red), graphOf(full, false, gfx.FeComponentTransfer{Funcs: [4]gfx.TransferFunc{
			{Kind: gfx.TransferTable, Values: []float32{1, 0}}, {Kind: gfx.TransferTable, Values: []float32{1, 0}},
			{Kind: gfx.TransferTable, Values: []float32{1, 0}}, {}}}, sg), [2]int{5, 5}, [4]uint8{0, 255, 255, 255}},
		{"blend multiply", fill(full, red), two(
			gfx.FilterPrim{Op: gfx.FeFlood{Color: white}, Subregion: full},
			gfx.FilterPrim{Op: gfx.FeBlend{Mode: gfx.Multiply}, In: []gfx.FilterInput{sg, 0}, Subregion: full}),
			[2]int{5, 5}, [4]uint8{255, 0, 0, 255}},
		{"convolve identity", fill(gfx.Rect{X0: 5, Y0: 5, X1: 6, Y1: 6}, red), graphOf(full, false, gfx.FeConvolveMatrix{
			OrderX: 3, OrderY: 3, Kernel: []float32{0, 0, 0, 0, 1, 0, 0, 0, 0}, TargetX: -1, TargetY: -1}, sg),
			[2]int{5, 5}, [4]uint8{255, 0, 0, 255}},
		// The kernel is rotated: a weight at the top left reads the pixel
		// down and to the right, which moves pixels up and to the left.
		{"convolve rotated", fill(gfx.Rect{X0: 5, Y0: 5, X1: 6, Y1: 6}, red), graphOf(full, false, gfx.FeConvolveMatrix{
			OrderX: 3, OrderY: 3, Kernel: []float32{1, 0, 0, 0, 0, 0, 0, 0, 0}, TargetX: -1, TargetY: -1, Edge: gfx.EdgeNone}, sg),
			[2]int{4, 4}, [4]uint8{255, 0, 0, 255}},
		{"dilate", fill(gfx.Rect{X0: 5, Y0: 5, X1: 6, Y1: 6}, red), graphOf(full, false,
			gfx.FeMorphology{Dilate: true, RX: 1, RY: 2}, sg), [2]int{6, 7}, [4]uint8{255, 0, 0, 255}},
		{"dilate edge", fill(gfx.Rect{X0: 5, Y0: 5, X1: 6, Y1: 6}, red), graphOf(full, false,
			gfx.FeMorphology{Dilate: true, RX: 1, RY: 2}, sg), [2]int{7, 7}, [4]uint8{}},
		{"erode", fill(gfx.Rect{X0: 4, Y0: 4, X1: 7, Y1: 7}, red), graphOf(full, false,
			gfx.FeMorphology{RX: 1, RY: 1}, sg), [2]int{5, 5}, [4]uint8{255, 0, 0, 255}},
		{"erode edge", fill(gfx.Rect{X0: 4, Y0: 4, X1: 7, Y1: 7}, red), graphOf(full, false,
			gfx.FeMorphology{RX: 1, RY: 1}, sg), [2]int{4, 5}, [4]uint8{}},
		// The tile cell is the input's subregion, 2x2 at (2, 2).
		{"tile", fill(gfx.Rect{X0: 2, Y0: 2, X1: 3, Y1: 3}, red), &gfx.FilterGraph{Region: full, Prims: []gfx.FilterPrim{
			{Op: gfx.FeOffset{}, In: []gfx.FilterInput{sg}, Subregion: gfx.Rect{X0: 2, Y0: 2, X1: 4, Y1: 4}},
			{Op: gfx.FeTile{}, In: []gfx.FilterInput{0}, Subregion: full}}}, [2]int{12, 14}, [4]uint8{255, 0, 0, 255}},
		// A light straight above a flat surface: N·L = 1.
		{"diffuse", nil, graphOf(full, false, gfx.FeLighting{SurfaceScale: 1, Constant: 1, Color: gfx.Color{G: 1, A: 1},
			Light: gfx.LightSource{Kind: gfx.LightDistant, Elevation: 90}}, sg), [2]int{5, 5}, [4]uint8{0, 255, 0, 255}},
		{"displacement zero", fill(full, red), &gfx.FilterGraph{Region: full, Prims: []gfx.FilterPrim{
			{Op: gfx.FeDisplacementMap{Scale: 0, XChannel: 3, YChannel: 3}, In: []gfx.FilterInput{sg, sg}, Subregion: full}}},
			[2]int{5, 5}, [4]uint8{255, 0, 0, 255}},
		{"drop shadow", fill(gfx.Rect{X0: 2, Y0: 2, X1: 6, Y1: 6}, red), graphOf(full, false,
			gfx.FeDropShadow{DX: 6, DY: 6, Color: gfx.Color{B: 1, A: 1}}, sg), [2]int{10, 10}, [4]uint8{0, 0, 255, 255}},
		{"image", nil, graphOf(full, false, gfx.FeImage{List: listOf(fill(gfx.Rect{X0: 1, Y0: 1, X1: 3, Y1: 3}, red))}),
			[2]int{2, 2}, [4]uint8{255, 0, 0, 255}},
		// A blur in linearRGB keeps an opaque color, but for the 8-bit
		// round trip through linear light (87 -> 24 -> 86).
		{"blur linear", fill(full, seagreen), graphOf(full, true, gfx.FeGaussianBlur{StdDevX: 2, StdDevY: 2}, sg),
			[2]int{8, 8}, [4]uint8{46, 139, 86, 255}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			img := renderLayer(tc.content, tc.g)
			if got := gpx(img, tc.at[0], tc.at[1]); got != tc.want {
				t.Errorf("pixel %v = %v, want %v", tc.at, got, tc.want)
			}
		})
	}
}

func listOf(draw func(b *gfx.Builder)) *gfx.DisplayList {
	b := gfx.NewBuilder()
	draw(b)
	return b.Finish()
}

// The space conversions round trip every opaque value, and premultiplied
// values stay within their alpha.
func TestGraphColorSpace(t *testing.T) {
	src := make([]uint8, 4*256*256)
	for a := range 256 {
		for c := range 256 {
			i := 4 * (a*256 + c)
			src[i], src[i+1], src[i+2], src[i+3] = uint8(min(c, a)), uint8(min(c, a)), uint8(min(c, a)), uint8(a)
		}
	}
	lin := make([]uint8, len(src))
	back := make([]uint8, len(src))
	convertSpace(lin, src, true)
	convertSpace(back, lin, false)
	for i := 0; i < len(src); i += 4 {
		if lin[i] > lin[i+3] {
			t.Fatalf("linear %v beyond its alpha", lin[i:i+4])
		}
		if src[i+3] == 255 && absDiff(back[i], src[i]) > 13 {
			t.Errorf("sRGB %d -> linear %d -> %d", src[i], lin[i], back[i])
		}
	}
	// Exact values: 50% gray is 21.4% in linear light.
	if lin[4*(255*256+128)] != 55 {
		t.Errorf("sRGB 128 -> linear %d, want 55", lin[4*(255*256+128)])
	}
}

func absDiff(a, b uint8) uint8 {
	if a > b {
		return a - b
	}
	return b - a
}

// The pixels of a graph layer do not depend on the region rendered nor on
// the bands: the graph is evaluated whole.
func TestGraphRegionIndependent(t *testing.T) {
	g := &gfx.FilterGraph{Region: gfx.Rect{X0: -10, Y0: -10, X1: 90, Y1: 90}, Prims: []gfx.FilterPrim{
		{Op: gfx.FeTurbulence{BaseFreqX: 0.05, BaseFreqY: 0.08, Octaves: 3, Seed: 7}, Subregion: gfx.Rect{X0: -10, Y0: -10, X1: 90, Y1: 90}},
		{Op: gfx.FeOffset{DX: 13, DY: -7}, In: []gfx.FilterInput{gfx.SourceGraphic}, Subregion: gfx.Rect{X0: -10, Y0: -10, X1: 90, Y1: 90}},
		{Op: gfx.FeGaussianBlur{StdDevX: 3, StdDevY: 1}, In: []gfx.FilterInput{1}, Subregion: gfx.Rect{X0: -10, Y0: -10, X1: 90, Y1: 90}},
		{Op: gfx.FeComposite{Op: gfx.CompositeAtop}, In: []gfx.FilterInput{0, 2}, Subregion: gfx.Rect{X0: -10, Y0: -10, X1: 90, Y1: 90}, LinearRGB: true},
	}}
	// Content far outside the destination that an offset brings in, cut
	// where a full render cuts it also when a backdrop filter makes the
	// render use a scratch copy of a grown region.
	far := gfx.Rect{X0: -400, Y0: -400, X1: 500, Y1: 500}
	moved := &gfx.FilterGraph{Region: far, Prims: []gfx.FilterPrim{
		{Op: gfx.FeOffset{DX: 160}, In: []gfx.FilterInput{gfx.SourceGraphic}, Subregion: far},
	}}
	for k := range 2 {
		b := gfx.NewBuilder()
		b.PushTransform(gfx.Affine{0.9, 0.3, -0.3, 0.9, 20, 5})
		b.PushLayer(0.8, gfx.SrcOver, g)
		b.FillRect(gfx.Rect{X0: 10, Y0: 10, X1: 50, Y1: 40}, gfx.Color{R: 1, G: 0.5, A: 1})
		b.PopLayer()
		b.PopTransform()
		if k == 1 {
			b.PushLayer(1, gfx.SrcOver, moved)
			b.FillRect(gfx.Rect{X0: -140, Y0: 20, X1: -100, Y1: 80}, gfx.Color{B: 1, A: 1})
			b.PopLayer()
			b.BackdropFilter(gfx.RRect{Rect: gfx.Rect{X0: 40, Y0: 30, X1: 70, Y1: 60}}, gfx.Blur{StdDev: 3})
		}
		dl := b.Finish()
		ref := image.NewRGBA(image.Rect(0, 0, 100, 100))
		Render(ref, dl, Options{Scale: 1, Workers: 1})
		if k == 1 && gpx(ref, 35, 50) != [4]uint8{0, 0, 255, 255} {
			t.Fatalf("the moved rectangle: %v", gpx(ref, 35, 50))
		}
		for _, opts := range []Options{
			{Scale: 1, Workers: 4},
			{Scale: 1, Workers: 1, Region: image.Rect(30, 20, 70, 60)},
			{Scale: 1, Workers: 1, Region: image.Rect(0, 50, 100, 51)},
		} {
			got := image.NewRGBA(ref.Rect)
			Render(got, dl, opts)
			r := opts.Region
			if r.Empty() {
				r = ref.Rect
			}
			for y := r.Min.Y; y < r.Max.Y; y++ {
				for x := r.Min.X; x < r.Max.X; x++ {
					if gpx(got, x, y) != gpx(ref, x, y) {
						t.Fatalf("list %d, %+v: pixel (%d, %d) = %v, full render %v", k, opts, x, y, gpx(got, x, y), gpx(ref, x, y))
					}
				}
			}
		}
	}
}

// The primitives whose rows the pool splits give the same pixels for any
// number of goroutines.
func TestGraphWorkers(t *testing.T) {
	const size = 300 // chunks of 55 rows at least (graphRun.rows)
	r := gfx.Rect{X1: size, Y1: size}
	kernel := []float32{1, -2, 1, 0.5, 3, -0.5, 1, 2, -1, 0.3, 0, 0.7, 1, -1, 2}
	ops := []gfx.FilterOp{
		gfx.FeColorMatrix{M: [20]float32{0.3, 0.6, 0.1, 0, 0.05, 0.2, 0.7, 0.1, 0, 0, 0.1, 0.2, 0.7, 0, 0.1, 0, 0, 0, 0.9, 0}},
		gfx.FeComponentTransfer{Funcs: [4]gfx.TransferFunc{{Kind: gfx.TransferGamma, Amplitude: 1.3, Exponent: 0.45, Offset: 0.02},
			{Kind: gfx.TransferTable, Values: []float32{0, 0.8, 0.3, 1}}, {Kind: gfx.TransferDiscrete, Values: []float32{0.2, 0.9, 0.5}},
			{Kind: gfx.TransferLinear, Slope: 0.8, Intercept: 0.1}}},
		gfx.FeDisplacementMap{Scale: 60, XChannel: 0, YChannel: 2},
		gfx.FeDropShadow{DX: 5, DY: 3, StdDevX: 2, StdDevY: 2, Color: gfx.Color{B: 0.6, A: 0.7}},
	}
	for _, edge := range []gfx.EdgeMode{gfx.EdgeDuplicate, gfx.EdgeWrap, gfx.EdgeMirror, gfx.EdgeNone} {
		for _, alpha := range []bool{false, true} {
			ops = append(ops, gfx.FeConvolveMatrix{OrderX: 5, OrderY: 3, Kernel: kernel, Bias: 0.1, TargetX: 4, TargetY: -1, Edge: edge, PreserveAlpha: alpha})
		}
	}
	for _, op := range ops {
		in := []gfx.FilterInput{sg, sg}
		if _, ok := op.(gfx.FeDisplacementMap); !ok {
			in = in[:1]
		}
		b := gfx.NewBuilder()
		b.PushLayer(1, gfx.SrcOver, graphOf(r, false, op, in...))
		b.FillRect(r, gfx.LinearGradient{End: gfx.Pt(size, 2*size), Stops: []gfx.GradientStop{
			{Color: gfx.Color{R: 0.9, G: 0.2, B: 0.4, A: 1}}, {Offset: 1, Color: gfx.Color{G: 0.5, B: 0.9, A: 0.2}}}})
		b.FillPath(gfx.CirclePath(gfx.Pt(150, 160), 90), gfx.EvenOdd, gfx.Color{R: 0.2, G: 1, B: 0.3, A: 0.7})
		b.PopLayer()
		dl := b.Finish()
		ref := image.NewRGBA(image.Rect(0, 0, size, size))
		Render(ref, dl, Options{Workers: 1})
		for _, n := range []int{2, 3, 5, 12} {
			got := image.NewRGBA(ref.Rect)
			Render(got, dl, Options{Workers: n})
			if !bytes.Equal(got.Pix, ref.Pix) {
				t.Errorf("%+v: %d goroutines give other pixels than one", op, n)
			}
		}
	}
}

// A layer of filter graphs inside another under a rotation is cut around
// the outer layer's surface (filterBase), in its filter space, not the
// destination, whose pixels are device space: under a half turn about a
// point far from the origin, the two are thousands of pixels apart. The
// half turn maps pixel centers to pixel centers, so the layers give the
// pixels of the same list without it, turned.
func TestNestedGraphInRotatedGraph(t *testing.T) {
	const c = 1432 // the center of the content, in local space
	far := gfx.Rect{X0: c - 900, Y0: c - 900, X1: c + 900, Y1: c + 900}
	outer := gfx.Rect{X0: c - 32, Y0: c - 32, X1: c + 32, Y1: c + 32}
	inner := gfx.Rect{X0: c - 120, Y0: c - 120, X1: c + 120, Y1: c + 120}
	list := func(m gfx.Affine) *gfx.DisplayList {
		return build(func(b *gfx.Builder) {
			b.PushTransform(m)
			b.PushLayer(1, gfx.SrcOver, graphOf(outer, false, gfx.FeOffset{DX: 3, DY: -2}, sg))
			b.FillRRect(gfx.NewRRect(gfx.RectXYWH(c-28, c+4, 50, 24), 8), slate.WithAlpha(0.6))
			// Content the inner offset brings in from beyond the outer
			// region.
			b.PushLayer(1, gfx.SrcOver, graphOf(inner, false, gfx.FeOffset{DX: 40, DY: 25}, sg))
			b.FillRect(far, gfx.LinearGradient{Start: gfx.Pt(c-90, c-60), End: gfx.Pt(c+10, c), Stops: stops(indigo, amber.WithAlpha(0.5), rose)})
			b.FillRRect(gfx.NewRRect(gfx.RectXYWH(c-70, c-50, 40, 30), 6), sky)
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
	// A region, and a larger destination, give the same pixels, turned
	// or not.
	for _, l := range []struct {
		dl   *gfx.DisplayList
		want *image.RGBA
	}{{turned, got}, {list(gfx.Translate(-2*c, -2*c)), plain}} {
		d := l.want.Rect
		for _, opts := range []struct {
			bounds, region image.Rectangle
		}{
			{d, image.Rect(d.Min.X+27, d.Min.Y+35, d.Min.X+52, d.Min.Y+41)},
			{growXY(d, 300, 250), d},
		} {
			img := image.NewRGBA(opts.bounds)
			NewRenderer().Render(img, l.dl, Options{Workers: 1, Region: opts.region})
			r := opts.region.Intersect(d)
			for y := r.Min.Y; y < r.Max.Y; y++ {
				for x := r.Min.X; x < r.Max.X; x++ {
					if g, w := pixel(img, x, y), pixel(l.want, x, y); g != w {
						t.Fatalf("destination %v, region %v: (%d, %d) is %v, want %v", opts.bounds, opts.region, x, y, g, w)
					}
				}
			}
		}
	}
}

// TestGraphInMask checks that a graph in the list of a mask, or in the
// feImage list of a graph in one, at any depth, makes Render draw the list
// on one goroutine, which evaluates it once, as one of the list itself
// does: in bands, each would evaluate all of it. The pixels are those of
// every band split and region.
func TestGraphInMask(t *testing.T) {
	r := gfx.Rect{X1: 300, Y1: 300}
	noise := graphOf(r, false, gfx.FeTurbulence{BaseFreqX: 0.03, BaseFreqY: 0.05, Octaves: 2, Seed: 5})
	build := func(draw func(b *gfx.Builder)) *gfx.DisplayList {
		b := gfx.NewBuilder()
		draw(b)
		return b.Finish()
	}
	graphLayer := func(b *gfx.Builder) {
		b.PushLayer(1, gfx.SrcOver, noise)
		b.FillRect(r, gfx.Black)
		b.PopLayer()
	}
	plain := build(func(b *gfx.Builder) { b.FillRect(r, gfx.Black.WithAlpha(0.7)) })
	inMask := build(graphLayer)
	inImage := build(func(b *gfx.Builder) {
		b.PushLayer(1, gfx.SrcOver, graphOf(r, false, gfx.FeImage{List: inMask}))
		b.FillRect(r, gfx.Black)
		b.PopLayer()
	})
	nested := build(func(b *gfx.Builder) {
		b.PushMaskLayer(gfx.Mask{List: inMask}, 1, gfx.SrcOver)
		b.FillRect(r, gfx.Black)
		b.PopLayer()
	})
	masked := func(mask *gfx.DisplayList) *gfx.DisplayList {
		return build(func(b *gfx.Builder) {
			b.FillRect(gfx.Rect{X1: 400, Y1: 400}, gfx.Color{G: 0.4, B: 0.8, A: 1})
			b.PushTransform(gfx.Translate(30, 40))
			b.PushMaskLayer(gfx.Mask{List: mask, Mode: gfx.MaskLuminance}, 0.9, gfx.SrcOver)
			b.FillRect(r, gfx.Color{R: 1, G: 0.6, A: 1})
			b.PopLayer()
			b.PopTransform()
		})
	}
	for _, c := range []struct {
		name   string
		mask   *gfx.DisplayList
		graphs bool
	}{{"plain", plain, false}, {"graph", inMask, true}, {"feImage", inImage, true}, {"nested", nested, true}} {
		dl := masked(c.mask)
		if dl.HasGraphs() != c.graphs {
			t.Fatalf("%s: HasGraphs() = %v", c.name, dl.HasGraphs())
		}
		ref := image.NewRGBA(image.Rect(0, 0, 400, 400))
		Render(ref, dl, Options{Workers: 1})
		rd := NewRenderer()
		rd.tune.bandRows = 16
		got := image.NewRGBA(ref.Rect)
		rd.Render(got, dl, Options{Workers: 4})
		if banded := rd.par != nil; banded == c.graphs {
			t.Errorf("%s: rendered in bands: %v", c.name, banded)
		}
		region := image.Rect(50, 130, 320, 171)
		part := image.NewRGBA(ref.Rect)
		rd.Render(part, dl, Options{Workers: 4, Region: region})
		for y := range 400 {
			for x := range 400 {
				if gpx(got, x, y) != gpx(ref, x, y) {
					t.Fatalf("%s: pixel (%d, %d) = %v, one goroutine %v", c.name, x, y, gpx(got, x, y), gpx(ref, x, y))
				}
				if image.Pt(x, y).In(region) && gpx(part, x, y) != gpx(ref, x, y) {
					t.Fatalf("%s, region %v: pixel (%d, %d) = %v, full render %v", c.name, region, x, y, gpx(part, x, y), gpx(ref, x, y))
				}
			}
		}
	}
}

// A list is rendered in bands when the region shows no layer with graphs,
// wherever the list has one, and on one goroutine when it does: where the
// graph's region reaches, also when that is under a blur that spreads it.
// The pixels are those of the full render either way.
func TestGraphOutsideRegion(t *testing.T) {
	icon := gfx.Rect{X0: 10, Y0: 10, X1: 60, Y1: 60}
	noise := graphOf(icon, false, gfx.FeTurbulence{BaseFreqX: 0.1, BaseFreqY: 0.1, Octaves: 2, Seed: 3})
	list := func(blur float32, mask, backdrop bool) *gfx.DisplayList {
		b := gfx.NewBuilder()
		b.FillRect(gfx.Rect{X1: 400, Y1: 400}, gfx.Color{G: 0.4, B: 0.8, A: 1})
		if blur > 0 {
			b.PushLayer(1, gfx.SrcOver, gfx.Blur{StdDev: blur})
		}
		if mask {
			m := gfx.NewBuilder()
			m.PushLayer(1, gfx.SrcOver, noise)
			m.FillRect(icon, gfx.Black)
			m.PopLayer()
			b.PushMaskLayer(gfx.Mask{List: m.Finish()}, 1, gfx.SrcOver)
		} else {
			b.PushLayer(1, gfx.SrcOver, noise)
		}
		b.FillRect(icon, gfx.White)
		b.PopLayer()
		if blur > 0 {
			b.PopLayer()
		}
		b.FillRRect(gfx.NewRRect(gfx.Rect{X0: 90, Y0: 90, X1: 310, Y1: 310}, 40), gfx.White)
		if backdrop {
			b.BackdropFilter(gfx.NewRRect(gfx.Rect{X0: 150, Y0: 150, X1: 250, Y1: 250}, 8), gfx.Blur{StdDev: 3})
		}
		return b.Finish()
	}
	for _, c := range []struct {
		name   string
		dl     *gfx.DisplayList
		region image.Rectangle
		bands  bool
	}{
		{"the whole list", list(0, false, false), image.Rectangle{}, false},
		{"over the icon", list(0, false, false), image.Rect(50, 50, 300, 300), false},
		{"beside the icon", list(0, false, false), image.Rect(70, 0, 400, 400), true},
		{"beside a blurred icon", list(8, false, false), image.Rect(70, 0, 400, 400), false},
		{"over a masked icon", list(0, true, false), image.Rect(50, 50, 300, 300), false},
		{"beside a masked icon", list(0, true, false), image.Rect(70, 0, 400, 400), true},
		{"a backdrop beside the icon", list(0, false, true), image.Rect(70, 70, 400, 400), true},
		{"a backdrop and the icon", list(0, false, true), image.Rect(50, 50, 400, 400), false},
	} {
		ref := image.NewRGBA(image.Rect(0, 0, 400, 400))
		Render(ref, c.dl, Options{Workers: 1})
		rd := NewRenderer()
		rd.tune.bandRows = 16
		got := image.NewRGBA(ref.Rect)
		rd.Render(got, c.dl, Options{Workers: 4, Region: c.region})
		if banded := rd.par != nil; banded != c.bands {
			t.Errorf("%s: rendered in bands: %v, want %v", c.name, banded, c.bands)
		}
		in := c.region
		if in.Empty() {
			in = ref.Rect
		}
		for y := in.Min.Y; y < in.Max.Y; y++ {
			for x := in.Min.X; x < in.Max.X; x++ {
				if gpx(got, x, y) != gpx(ref, x, y) {
					t.Fatalf("%s: pixel (%d, %d) = %v, full render %v", c.name, x, y, gpx(got, x, y), gpx(ref, x, y))
				}
			}
		}
	}
}

// Hostile graphs (huge regions, kernels, radii, octaves, standard
// deviations) cost bounded memory and time: the resolution policy lowers
// the resolution of what would exceed its limits.
func TestGraphHostile(t *testing.T) {
	huge := gfx.Rect{X0: -1e7, Y0: -1e7, X1: 1e7, Y1: 1e7}
	kernel := make([]float32, 64*64)
	kernel[0] = 1
	prims := []gfx.FilterPrim{
		{Op: gfx.FeTurbulence{BaseFreqX: 1e30, BaseFreqY: 0.01, Octaves: 1 << 30, Seed: 3e38, Stitch: true}, Subregion: huge},
		{Op: gfx.FeMorphology{Dilate: true, RX: 1e30, RY: 1e6}, In: []gfx.FilterInput{0}, Subregion: huge},
		{Op: gfx.FeConvolveMatrix{OrderX: 64, OrderY: 64, Kernel: kernel, TargetX: -1, TargetY: -1}, In: []gfx.FilterInput{1}, Subregion: huge},
		{Op: gfx.FeGaussianBlur{StdDevX: 1e30, StdDevY: 1e5}, In: []gfx.FilterInput{2}, Subregion: huge},
		{Op: gfx.FeOffset{DX: 1e30, DY: -1e30}, In: []gfx.FilterInput{3}, Subregion: huge},
		{Op: gfx.FeDisplacementMap{Scale: 1e30, XChannel: 0, YChannel: 3}, In: []gfx.FilterInput{4, 0}, Subregion: huge},
		{Op: gfx.FeLighting{Specular: true, SurfaceScale: 1e30, Constant: 1e30, Exponent: 1e30, Color: gfx.White,
			Light: gfx.LightSource{Kind: gfx.LightSpot, Z: 1e30, SpecularExponent: -1e30, LimitingConeAngle: 1e30, HasCone: true}},
			In: []gfx.FilterInput{5}, Subregion: huge},
		{Op: gfx.FeTile{}, In: []gfx.FilterInput{6}, Subregion: huge},
	}
	graphs := []*gfx.FilterGraph{{Region: huge, Prims: prims}}
	for k, p := range prims {
		p.In = nil
		if k > 0 {
			p.In = []gfx.FilterInput{gfx.SourceGraphic}
			if k == 5 {
				p.In = append(p.In, gfx.SourceGraphic)
			}
		}
		graphs = append(graphs, &gfx.FilterGraph{Region: huge, Prims: []gfx.FilterPrim{p}})
	}
	for _, g := range graphs {
		for _, rot := range []bool{false, true} {
			b := gfx.NewBuilder()
			if rot {
				b.PushTransform(gfx.Affine{0.6, 0.8, -0.8, 0.6, 50, 0})
			}
			b.PushLayer(1, gfx.SrcOver, g)
			b.FillRect(gfx.Rect{X1: 100, Y1: 100}, gfx.Color{R: 1, A: 1})
			b.PopLayer()
			if rot {
				b.PopTransform()
			}
			img := image.NewRGBA(image.Rect(0, 0, 128, 128))
			var before, after runtime.MemStats
			runtime.ReadMemStats(&before)
			start := time.Now()
			Render(img, b.Finish(), Options{Scale: 1, Workers: 1})
			d := time.Since(start)
			runtime.ReadMemStats(&after)
			alloc := after.TotalAlloc - before.TotalAlloc
			t.Logf("%T rotated %v: %v, %d MiB allocated", g.Prims[len(g.Prims)-1].Op, rot, d, alloc>>20)
			if alloc > 2*graphMemory {
				t.Errorf("%T: %d MiB allocated", g.Prims[len(g.Prims)-1].Op, alloc>>20)
			}
		}
	}
}

// graphDigest hashes the pixels of every primitive, in both color spaces,
// under a scale with a fraction and under a rotation (filter space and the
// resampling back), with exponents, square roots and trigonometry in the
// lighting and the turbulence's float arithmetic: an operation fused into
// a multiply-add on some architecture changes it (ADR-027, ADR-041).
func graphDigest() uint64 {
	h := fnv.New64a()
	r := gfx.Rect{X0: 4, Y0: 4, X1: 60, Y1: 52}
	a := gfx.FilterInput(0)
	spot := gfx.LightSource{Kind: gfx.LightSpot, X: 10, Y: 8, Z: 30, PointsAtX: 40, PointsAtY: 40,
		SpecularExponent: 1.7, LimitingConeAngle: 35, HasCone: true}
	ops := []struct {
		op gfx.FilterOp
		in []gfx.FilterInput
	}{
		{gfx.FeGaussianBlur{StdDevX: 2.3, StdDevY: 0.7}, []gfx.FilterInput{sg}},
		{gfx.FeGaussianBlur{StdDevX: 24, StdDevY: 3}, []gfx.FilterInput{sg}},
		{gfx.FeDropShadow{DX: 3.5, DY: -2.25, StdDevX: 1.5, StdDevY: 1.5, Color: gfx.Color{B: 0.6, A: 0.7}}, []gfx.FilterInput{sg}},
		{gfx.FeOffset{DX: 5.5, DY: -3.25}, []gfx.FilterInput{sg}},
		{gfx.FeColorMatrix{M: [20]float32{0.3, 0.6, 0.1, 0, 0.05, 0.2, 0.7, 0.1, 0, 0, 0.1, 0.2, 0.7, 0, 0.1, 0, 0, 0, 0.9, 0}}, []gfx.FilterInput{sg}},
		{gfx.FeComponentTransfer{Funcs: [4]gfx.TransferFunc{{Kind: gfx.TransferGamma, Amplitude: 1.3, Exponent: 0.45, Offset: 0.02},
			{Kind: gfx.TransferTable, Values: []float32{0, 0.8, 0.3, 1}}, {Kind: gfx.TransferDiscrete, Values: []float32{0.2, 0.9, 0.5}},
			{Kind: gfx.TransferLinear, Slope: 0.8, Intercept: 0.1}}}, []gfx.FilterInput{sg}},
		{gfx.FeComposite{Op: gfx.CompositeArithmetic, K: [4]float32{0.4, 0.7, -0.3, 0.05}}, []gfx.FilterInput{sg, gfx.SourceAlpha}},
		{gfx.FeBlend{Mode: gfx.SoftLight}, []gfx.FilterInput{sg, gfx.SourceAlpha}},
		{gfx.FeConvolveMatrix{OrderX: 3, OrderY: 3, Kernel: []float32{1, -2, 1, 0.5, 3, -0.5, 1, 2, -1}, Divisor: 0, Bias: 0.1,
			TargetX: -1, TargetY: -1, Edge: gfx.EdgeWrap}, []gfx.FilterInput{sg}},
		{gfx.FeMorphology{Dilate: true, RX: 2.5, RY: 1}, []gfx.FilterInput{sg}},
		{gfx.FeMorphology{RX: 1, RY: 3}, []gfx.FilterInput{sg}},
		{gfx.FeDisplacementMap{Scale: 9.5, XChannel: 0, YChannel: 3}, []gfx.FilterInput{sg, sg}},
		{gfx.FeTurbulence{BaseFreqX: 0.07, BaseFreqY: 0.031, Octaves: 4, Seed: 7.6, Stitch: true}, nil},
		{gfx.FeTurbulence{BaseFreqX: 0.05, BaseFreqY: 0.05, Octaves: 3, Seed: -2, Fractal: true}, nil},
		{gfx.FeLighting{SurfaceScale: 3.3, Constant: 1.2, Color: gfx.Color{R: 1, G: 0.9, B: 0.6, A: 1},
			Light: gfx.LightSource{Kind: gfx.LightDistant, Azimuth: 37, Elevation: 41}}, []gfx.FilterInput{sg}},
		{gfx.FeLighting{Specular: true, SurfaceScale: 5, Constant: 0.9, Exponent: 13.5, Color: gfx.White,
			Light: gfx.LightSource{Kind: gfx.LightPoint, X: 20, Y: 12, Z: 18}}, []gfx.FilterInput{sg}},
		{gfx.FeLighting{SurfaceScale: 2, Constant: 1, Color: gfx.White, Light: spot}, []gfx.FilterInput{sg}},
		{gfx.FeTile{}, []gfx.FilterInput{a}},
	}
	for _, m := range []gfx.Affine{gfx.Scale(1.37, 1.37), gfx.RotateAbout(0.4, gfx.Pt(32, 32)).Mul(gfx.Scale(1.2, 0.9))} {
		for _, lin := range []bool{false, true} {
			for _, o := range ops {
				g := graphOf(r, lin, o.op, o.in...)
				if _, ok := o.op.(gfx.FeTile); ok {
					sub := gfx.Rect{X0: 10, Y0: 12, X1: 23, Y1: 21}
					g = &gfx.FilterGraph{Region: r, Prims: []gfx.FilterPrim{
						{Op: gfx.FeOffset{DX: 1}, In: []gfx.FilterInput{sg}, Subregion: sub, LinearRGB: lin},
						{Op: o.op, In: o.in, Subregion: r, LinearRGB: lin},
					}}
				}
				img := renderGraph(96, 96, func(b *gfx.Builder) {
					b.PushTransform(m)
					b.PushLayer(1, gfx.SrcOver, g)
					b.FillPath(gfx.CirclePath(gfx.Pt(30, 28), 17), gfx.NonZero, gfx.LinearGradient{Start: gfx.Pt(10, 10), End: gfx.Pt(50, 46),
						Stops: []gfx.GradientStop{{Offset: 0, Color: gfx.Color{R: 0.9, G: 0.2, B: 0.4, A: 1}}, {Offset: 1, Color: gfx.Color{G: 0.5, B: 0.9, A: 0.6}}}})
					b.PopLayer()
					b.PopTransform()
				})
				h.Write(img.Pix)
			}
		}
	}
	return h.Sum64()
}

// wantGraphDigest is graphDigest() recorded on amd64 (GOAMD64=v1). Every
// architecture must reproduce it; check with
//
//	GOARCH=arm64 go test -exec qemu-aarch64-static -run Deterministic ./internal/gfx/raster
const wantGraphDigest uint64 = 0x55013ea842dcf726

func TestGraphDeterministic(t *testing.T) {
	if got := graphDigest(); got != wantGraphDigest {
		t.Errorf("graphDigest = %#x, want %#x (the same on every architecture)", got, wantGraphDigest)
	}
}

// BenchmarkGraph measures a few primitives over a square layer.
func BenchmarkGraph(b *testing.B) {
	for _, size := range []int{300, 1000} {
		r := gfx.Rect{X1: float32(size), Y1: float32(size)}
		for _, tc := range []struct {
			name string
			op   gfx.FilterOp
			in   []gfx.FilterInput
		}{
			{"blur4", gfx.FeGaussianBlur{StdDevX: 4, StdDevY: 4}, []gfx.FilterInput{gfx.SourceGraphic}},
			{"blur32", gfx.FeGaussianBlur{StdDevX: 32, StdDevY: 32}, []gfx.FilterInput{gfx.SourceGraphic}},
			{"matrix", gfx.FeColorMatrix{M: [20]float32{0: 0.5, 1: 0.5, 6: 0.7, 12: 0.9, 18: 0.8}}, []gfx.FilterInput{gfx.SourceGraphic}},
			{"transfer", gfx.FeComponentTransfer{Funcs: [4]gfx.TransferFunc{{Kind: gfx.TransferGamma, Amplitude: 1, Exponent: 0.5}}}, []gfx.FilterInput{gfx.SourceGraphic}},
			{"convolve", gfx.FeConvolveMatrix{OrderX: 3, OrderY: 3, Kernel: []float32{1, 2, 1, 2, 4, 2, 1, 2, 1}, TargetX: -1, TargetY: -1}, []gfx.FilterInput{gfx.SourceGraphic}},
			{"displace", gfx.FeDisplacementMap{Scale: 20, XChannel: 0, YChannel: 3}, []gfx.FilterInput{gfx.SourceGraphic, gfx.SourceGraphic}},
			{"turbulence4", gfx.FeTurbulence{BaseFreqX: 0.02, BaseFreqY: 0.02, Octaves: 4}, nil},
			{"diffuse", gfx.FeLighting{SurfaceScale: 5, Constant: 1, Color: gfx.White,
				Light: gfx.LightSource{Kind: gfx.LightPoint, X: 150, Y: 60, Z: 200}}, []gfx.FilterInput{gfx.SourceGraphic}},
			{"specular", gfx.FeLighting{Specular: true, SurfaceScale: 5, Constant: 1, Exponent: 20, Color: gfx.White,
				Light: gfx.LightSource{Kind: gfx.LightSpot, X: 150, Y: 60, Z: 200, PointsAtX: 200, PointsAtY: 200,
					SpecularExponent: 1, LimitingConeAngle: 30, HasCone: true}}, []gfx.FilterInput{gfx.SourceGraphic}},
		} {
			bl := gfx.NewBuilder()
			bl.PushLayer(1, gfx.SrcOver, graphOf(r, true, tc.op, tc.in...))
			q := float32(size) / 4
			rad := gfx.Pt(q/2, q/2)
			bl.FillRRect(gfx.RRect{Rect: gfx.Rect{X0: q, Y0: q, X1: 3 * q, Y1: 3 * q}, Radii: [4]gfx.Point{rad, rad, rad, rad}}, gfx.Color{R: 1, A: 1})
			bl.PopLayer()
			dl := bl.Finish()
			img := image.NewRGBA(image.Rect(0, 0, size, size))
			rd := NewRenderer()
			for _, workers := range []int{1, 0} {
				b.Run(fmt.Sprintf("%s/%d/workers=%d", tc.name, size, workers), func(b *testing.B) {
					for b.Loop() {
						rd.Render(img, dl, Options{Scale: 1, Workers: workers})
					}
				})
			}
		}
	}
}
