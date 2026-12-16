package gpu

import (
	"bytes"
	"image"
	"testing"

	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/gfx/gfxtest"
)

// graphFrame encodes dl at scale 2 into a 720x400 target and returns how
// many images it uploads and how many graph layers it drew from the cache.
func graphFrame(t *testing.T, e *Encoder, dl *gfx.DisplayList, region image.Rectangle) (uploads, hits int) {
	t.Helper()
	before := 0
	if e.res != nil {
		before = e.res.graphs.hits
	}
	f := e.Encode(dl, image.Pt(720, 400), Options{Scale: 2, Region: region, Clear: &gfx.White})
	if len(f.Unsupported) > 0 {
		t.Fatalf("not drawn: %v", f.Unsupported)
	}
	e.EndFrame()
	return len(f.Images), e.res.graphs.hits - before
}

// TestGraphCache checks that the layers of filter graphs a frame drew are
// drawn by the frames after from the images it kept: nothing is
// rasterized or uploaded again while the content, its transform and its
// clips stay, whatever list holds them and whatever region is rendered;
// a change renders the layer again in its entry, and the entries go when
// no frame draws them.
func TestGraphCache(t *testing.T) {
	scene := gfxtest.Build(filterGraphs)
	const layers = 5
	var e Encoder
	up, hits := graphFrame(t, &e, scene, image.Rectangle{})
	if hits != 0 || up == 0 {
		t.Fatalf("first frame: %d hits, %d uploads", hits, up)
	}
	entries := func() (n int) {
		for _, l := range e.res.graphs.byGraph {
			n += len(l)
		}
		return n
	}
	if n := entries(); n != layers {
		t.Fatalf("%d entries, want %d", n, layers)
	}
	firstBytes := e.res.graphs.bytes

	// The same list, a list composed again from it (as core composes the
	// frame from its layers' lists), and regions: from the cache.
	composed := gfxtest.Build(func(b *gfx.Builder) { b.AppendList(scene, nil) })
	for _, c := range []struct {
		name   string
		dl     *gfx.DisplayList
		region image.Rectangle
		layers int
	}{
		{"same", scene, image.Rectangle{}, layers},
		{"composed", composed, image.Rectangle{}, layers},
		{"region", composed, image.Rect(10, 10, 100, 90), 1},
		{"region across", scene, image.Rect(200, 150, 520, 260), 5},
	} {
		up, hits := graphFrame(t, &e, c.dl, c.region)
		if up != 0 || hits != c.layers {
			t.Errorf("%s: %d uploads, %d hits; want 0 and %d", c.name, up, hits, c.layers)
		}
	}
	if e.res.graphs.stores != layers || e.res.graphs.bytes != firstBytes {
		t.Errorf("%d stores, %d bytes; want %d and %d", e.res.graphs.stores, e.res.graphs.bytes, layers, firstBytes)
	}

	// Moved by a pixel: every layer is rendered again, in its entry.
	moved := gfxtest.Build(func(b *gfx.Builder) {
		b.PushTransform(gfx.Translate(0.5, 0))
		b.AppendList(scene, nil)
		b.PopTransform()
	})
	if up, hits := graphFrame(t, &e, moved, image.Rectangle{}); hits != 0 || up < layers {
		t.Errorf("moved: %d uploads, %d hits", up, hits)
	}
	if n := entries(); n != layers {
		t.Errorf("moved: %d entries, want %d (replaced)", n, layers)
	}
	if up, hits := graphFrame(t, &e, moved, image.Rectangle{}); up != 0 || hits != layers {
		t.Errorf("moved, again: %d uploads, %d hits", up, hits)
	}

	// The images of the entries survive a rest.
	e.Rest(moved)
	if up, hits := graphFrame(t, &e, moved, image.Rectangle{}); up != 0 || hits != layers {
		t.Errorf("after a rest: %d uploads, %d hits", up, hits)
	}

	// Frames without them: the entries go after idleFrames.
	for range idleFrames + 1 {
		graphFrame(t, &e, gfxtest.Build(func(b *gfx.Builder) { b.FillRect(gfx.RectXYWH(0, 0, 10, 10), gfx.Black) }), image.Rectangle{})
	}
	if n := entries(); n != 0 || e.res.graphs.bytes != 0 {
		t.Errorf("after %d idle frames: %d entries, %d bytes", idleFrames+1, n, e.res.graphs.bytes)
	}
}

// TestGraphCacheContent checks that an entry is found only for the same
// content: another shape under the same graph, transform and clips is
// rendered, and drawn with its own pixels.
func TestGraphCacheContent(t *testing.T) {
	g := &gfx.FilterGraph{Region: gfx.RectXYWH(0, 0, 100, 100), Prims: []gfx.FilterPrim{
		{Op: gfx.FeGaussianBlur{StdDevX: 4, StdDevY: 4}, In: []gfx.FilterInput{gfx.SourceGraphic}, Subregion: gfx.RectXYWH(0, 0, 100, 100)},
	}}
	list := func(c gfx.Color) *gfx.DisplayList {
		return gfxtest.Build(func(b *gfx.Builder) {
			b.PushLayer(1, gfx.SrcOver, g)
			b.FillRect(gfx.RectXYWH(20, 20, 60, 60), c)
			b.PopLayer()
		})
	}
	var e Encoder
	pixels := func(dl *gfx.DisplayList) []byte {
		f := e.Encode(dl, image.Pt(200, 200), Options{Clear: &gfx.White})
		e.EndFrame()
		if len(f.Images) != 1 {
			t.Fatalf("%d uploads, want 1", len(f.Images))
		}
		return f.Images[0].Pix
	}
	red, blue := pixels(list(gfx.RGB8(255, 0, 0))), pixels(list(gfx.RGB8(0, 0, 255)))
	if bytes.Equal(red, blue) {
		t.Fatal("two contents drawn with the same pixels")
	}
	if n := len(e.res.graphs.byGraph[g]); n != 1 {
		t.Errorf("%d entries for the graph, want 1 (replaced)", n)
	}
}

// TestGraphCacheBudget checks that the entries hold at most
// graphCacheTargets targets' worth of pixels: layers past it in one frame
// are drawn without being kept, and a later frame drops the least recently
// used entries for its own.
func TestGraphCacheBudget(t *testing.T) {
	var gs [graphCacheTargets + 2]*gfx.FilterGraph
	for k := range gs {
		gs[k] = &gfx.FilterGraph{Region: gfx.RectXYWH(0, 0, 100, 100), Prims: []gfx.FilterPrim{
			{Op: gfx.FeOffset{DX: float32(k)}, In: []gfx.FilterInput{gfx.SourceGraphic}, Subregion: gfx.RectXYWH(0, 0, 100, 100)},
		}}
	}
	list := func(gs ...*gfx.FilterGraph) *gfx.DisplayList {
		return gfxtest.Build(func(b *gfx.Builder) {
			for _, g := range gs {
				b.PushLayer(1, gfx.SrcOver, g) // over the whole target
				b.FillRect(gfx.RectXYWH(0, 0, 100, 100), gfx.Black)
				b.PopLayer()
			}
		})
	}
	var e Encoder
	budget := int64(graphCacheTargets * 4 * 100 * 100)
	frame := func(dl *gfx.DisplayList) {
		e.Encode(dl, image.Pt(100, 100), Options{Clear: &gfx.White})
		e.EndFrame()
		if b := e.res.graphs.bytes; b > budget {
			t.Fatalf("%d bytes kept, over %d", b, budget)
		}
	}
	frame(list(gs[:]...))
	if s := e.res.graphs.stores; s != graphCacheTargets {
		t.Errorf("%d entries made, want %d", s, graphCacheTargets)
	}
	frame(list(gs[graphCacheTargets:]...))
	for k, g := range gs {
		if n, want := len(e.res.graphs.byGraph[g]), k/graphCacheTargets; n != want {
			t.Errorf("graph %d: %d entries, want %d", k, n, want)
		}
	}
}

// TestGraphPixKept checks that the frames of an animation of filter graphs
// render into one buffer, which the first frame that renders none, or a
// rest, gives up.
func TestGraphPixKept(t *testing.T) {
	scene := gfxtest.Build(filterGraphs)
	moved := func(k int) *gfx.DisplayList {
		return gfxtest.Build(func(b *gfx.Builder) {
			b.PushTransform(gfx.Translate(float32(k)/2, 0))
			b.AppendList(scene, nil)
			b.PopTransform()
		})
	}
	var e Encoder
	graphFrame(t, &e, moved(0), image.Rectangle{})
	if len(e.graphPix) == 0 {
		t.Fatal("no buffer kept after a frame that rendered graphs")
	}
	first := &e.graphPix[0]
	for k := 1; k < 4; k++ {
		graphFrame(t, &e, moved(k), image.Rectangle{})
		if len(e.graphPix) == 0 || &e.graphPix[0] != first {
			t.Errorf("frame %d: another buffer", k)
		}
	}
	graphFrame(t, &e, moved(3), image.Rectangle{}) // from the cache
	if e.graphPix != nil {
		t.Error("the buffer is kept after a frame that rendered no graph")
	}
	graphFrame(t, &e, moved(4), image.Rectangle{})
	if e.Rest(moved(4)); e.graphPix != nil {
		t.Error("the buffer is kept at rest")
	}
}
