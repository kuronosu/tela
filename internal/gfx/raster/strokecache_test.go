package raster

import (
	"bytes"
	"fmt"
	"image"
	"math/rand/v2"
	"testing"
	"unsafe"

	"github.com/kuronosu/tela/internal/gfx"
)

// strokeScene strokes dashed and solid paths: a dashed border around a
// rounded rectangle, an icon-like polyline with round joins, and a dashed
// circle under a rotation, so that bands cross every stroke.
func strokeScene(w, h float32) *gfx.DisplayList {
	b := gfx.NewBuilder()
	b.FillRect(gfx.Rect{X1: w, Y1: h}, gfx.White)
	var border gfx.Path
	border.AddRRect(gfx.NewRRect(gfx.RectXYWH(10.5, 10.5, w-21, h-21), 12))
	dashed := gfx.NewStrokeStyle(2)
	dashed.Dashes = []float32{6, 3}
	b.StrokePath(border, dashed, slate)
	var icon gfx.Path
	icon.MoveTo(gfx.Pt(30, h-30))
	icon.LineTo(gfx.Pt(w/3, 40))
	icon.LineTo(gfx.Pt(w/2, h-50))
	icon.CubicTo(gfx.Pt(w*2/3, 20), gfx.Pt(w*3/4, h), gfx.Pt(w-30, 40))
	round := gfx.NewStrokeStyle(3)
	round.Join, round.Cap = gfx.JoinRound, gfx.CapRound
	b.StrokePath(icon, round, rose)
	b.PushTransform(gfx.RotateAbout(0.4, gfx.Pt(w/2, h/2)))
	dotted := gfx.NewStrokeStyle(4)
	dotted.Dashes, dotted.Cap, dotted.DashOffset = []float32{0.1, 7}, gfx.CapRound, 2
	b.StrokePath(gfx.CirclePath(gfx.Pt(w/2, h/2), h/3), dotted, indigo)
	b.PopTransform()
	return b.Finish()
}

// TestStrokeCacheAllocs: a Renderer that renders a list of strokes again
// (the next frames, or other bands of a parallel render) reuses the
// outlines it computed instead of flattening, dashing and offsetting the
// paths again: from the third render on (the second keeps the outlines,
// see strokecache.go), a render does not allocate.
func TestStrokeCacheAllocs(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 200, 120))
	dl := strokeScene(200, 120)
	r := NewRenderer()
	r.Render(img, dl, Options{Workers: 1})
	if n := testing.AllocsPerRun(10, func() { r.Render(img, dl, Options{Workers: 1}) }); n > 0 {
		t.Errorf("%v allocations per Render of strokes already rendered", n)
	}
	// A list recorded again holds copies of the paths: equal content is
	// a hit too.
	again := strokeScene(200, 120)
	if n := testing.AllocsPerRun(10, func() { r.Render(img, again, Options{Workers: 1}) }); n > 0 {
		t.Errorf("%v allocations per Render of the same strokes recorded again", n)
	}
}

// TestStrokeCachePixels: renders that hit the cache (the same list again,
// at another scale, in parallel bands, after EndFrame and Trim) give the
// pixels of a Renderer that computes every outline.
func TestStrokeCachePixels(t *testing.T) {
	const w, h = 300, 180
	dl := strokeScene(w, h)
	for _, scale := range []float32{1, 1.5, 2} {
		for _, workers := range []int{1, 4} {
			t.Run(fmt.Sprintf("x%g/w%d", scale, workers), func(t *testing.T) {
				rect := image.Rect(0, 0, int(w*scale), int(h*scale))
				want := image.NewRGBA(rect)
				fresh := NewRenderer()
				fresh.strk = nil
				fresh.render(want, dl, gfx.Scale(scale, scale), rect)

				var r Renderer
				r.tune.minPixels, r.tune.bandRows = 1, 16
				for i := range 4 {
					got := image.NewRGBA(rect)
					r.Render(got, dl, Options{Scale: scale, Workers: workers})
					if !bytes.Equal(got.Pix, want.Pix) {
						t.Fatalf("render %d differs from outlines computed anew", i)
					}
					switch i {
					case 1:
						r.EndFrame()
					case 2:
						r.Trim()
						if n := r.strokes.size(); n != 0 {
							t.Errorf("after Trim the cache keeps %d bytes", n)
						}
					}
				}
			})
		}
	}
}

// TestStrokeCacheKey: outlines are told apart by every input: the path's
// points, the width, the dashes and their offset, and the tolerance.
func TestStrokeCacheKey(t *testing.T) {
	var c strokeCache
	var p gfx.Path
	p.MoveTo(gfx.Pt(0, 0))
	p.LineTo(gfx.Pt(40, 0))
	p.LineTo(gfx.Pt(40, 30))
	st := gfx.NewStrokeStyle(2)
	st.Dashes = []float32{5, 3}
	// An outline is kept from its second computation on: the third comes
	// from the cache.
	stroke := func(p gfx.Path, st gfx.StrokeStyle, tol float32) gfx.Path {
		c.stroke1(p, st, tol)
		c.stroke1(p.Clone(), st, tol)
		return c.stroke1(p.Clone(), st, tol)
	}
	base := stroke(p, st, 0.25)
	if again := c.stroke1(p.Clone(), st, 0.25); !samePath(again, base) {
		t.Fatal("equal inputs gave another outline")
	}
	q := p.Clone()
	q.LineTo(gfx.Pt(0, 30))
	wider := st
	wider.Width = 3
	shifted := st
	shifted.DashOffset = 1
	other := st
	other.Dashes = []float32{5, 4}
	for name, out := range map[string]gfx.Path{
		"path":      stroke(q, st, 0.25),
		"width":     stroke(p, wider, 0.25),
		"offset":    stroke(p, shifted, 0.25),
		"dashes":    stroke(p, other, 0.25),
		"tolerance": stroke(p, st, 0.1),
	} {
		want := map[string]gfx.Path{
			"path":      q.Stroke(st, 0.25),
			"width":     p.Stroke(wider, 0.25),
			"offset":    p.Stroke(shifted, 0.25),
			"dashes":    p.Stroke(other, 0.25),
			"tolerance": p.Stroke(st, 0.1),
		}[name]
		if !samePath(out, want) {
			t.Errorf("another %s: the cache gave a wrong outline", name)
		}
	}
	if len(c.entries) != 6 {
		t.Errorf("%d entries, want 6", len(c.entries))
	}
	// Aging: entries no frame uses go after maxIdleFrames frames.
	for range maxIdleFrames + 2 {
		c.endFrame(false)
	}
	if len(c.entries) != 0 || c.bytes != 0 {
		t.Errorf("after %d idle frames: %d entries, %d bytes", maxIdleFrames+2, len(c.entries), c.bytes)
	}
}

// TestStrokeCacheKeepsWhatComesBack: an outline computed once is not kept
// (an animated canvas strokes hundreds of lines a frame that it never draws
// again); one computed again within maxIdleFrames frames is, and goes at
// the EndFrame where useAge would release it, whatever the order the
// entries were used in.
func TestStrokeCacheKeepsWhatComesBack(t *testing.T) {
	var c strokeCache
	st := gfx.NewStrokeStyle(1)
	line := func(i int) gfx.Path {
		var p gfx.Path
		p.MoveTo(gfx.Pt(float32(i), 0))
		p.LineTo(gfx.Pt(float32(i)+10, 7))
		return p
	}
	const n = 300
	for i := range n {
		c.stroke1(line(i), st, 0.25)
	}
	if len(c.entries) != 0 || c.bytes != 0 {
		t.Fatalf("lines stroked once: %d entries, %d bytes kept", len(c.entries), c.bytes)
	}
	c.endFrame(false)
	for i := range n {
		c.stroke1(line(i), st, 0.25)
	}
	if len(c.entries) != n {
		t.Fatalf("lines stroked again a frame later: %d entries, want %d", len(c.entries), n)
	}
	// The reference: a useAge per line, used when the cache is.
	ages := make([]useAge, n)
	gone := make([]bool, n)
	for i := range ages {
		ages[i].use()
	}
	rng := rand.New(rand.NewPCG(5, 9))
	for f := range 4 * maxIdleFrames {
		for i := range n {
			// The lines of 0 mod 3 every frame, those of 1 mod 3 now and
			// then for a while, the others never again.
			if gone[i] || !(i%3 == 0 || (i%3 == 1 && f < 2*maxIdleFrames && rng.IntN(maxIdleFrames) == 0)) {
				continue
			}
			c.stroke1(line(i), st, 0.25)
			ages[i].use()
		}
		c.endFrame(false)
		for i := range ages {
			if !gone[i] && ages[i].end(false) {
				gone[i] = true
			}
			e := c.find(strokeHash(line(i), st, 0.25), line(i), st, 0.25)
			if (e == nil) != gone[i] {
				t.Fatalf("end of frame %d: line %d kept %v, want %v", f, i, e != nil, !gone[i])
			}
		}
		checkStrokeList(t, &c)
	}
	// A frame that needs room drops what it does not use.
	for i := 0; i < n; i += 6 {
		c.stroke1(line(i), st, 0.25)
	}
	c.mu.Lock()
	c.evict(false)
	c.mu.Unlock()
	if want := (n + 5) / 6; len(c.entries) != want {
		t.Errorf("evict kept %d entries, want the %d the frame used", len(c.entries), want)
	}
	checkStrokeList(t, &c)
	// A line computed again after more than maxIdleFrames frames is not
	// kept: it was not seen recently.
	c.endFrame(true)
	c.stroke1(line(1000), st, 0.25)
	for range maxIdleFrames + 1 {
		c.endFrame(false)
	}
	if c.stroke1(line(1000), st, 0.25); len(c.entries) != 0 {
		t.Errorf("a line stroked %d frames apart was kept", maxIdleFrames+1)
	}
	if c.stroke1(line(1000), st, 0.25); len(c.entries) != 1 {
		t.Errorf("a line stroked twice in a frame was not kept")
	}
	// The bands of a parallel Render share an outline computed once for
	// the frame only; drawn in a later frame, it is kept.
	c.endFrame(true)
	c.shareBands(true)
	first := c.stroke1(line(2000), st, 0.25)
	for range 3 {
		if again := c.stroke1(line(2000), st, 0.25); unsafe.SliceData(again.Points()) != unsafe.SliceData(first.Points()) {
			t.Fatal("another band computed the outline again")
		}
	}
	if len(c.entries) != 0 || len(c.young) != 1 {
		t.Errorf("a line the bands of a frame stroke: %d entries kept, %d for the frame", len(c.entries), len(c.young))
	}
	c.shareBands(false)
	c.endFrame(false)
	if c.youngBytes != 0 || len(c.young) != 0 {
		t.Errorf("EndFrame kept %d outlines of the frame (%d bytes)", len(c.young), c.youngBytes)
	}
	if c.stroke1(line(2000), st, 0.25); len(c.entries) != 1 {
		t.Errorf("a line the bands stroked, stroked in the next frame: %d entries, want 1", len(c.entries))
	}
}

// checkStrokeList checks the list of last uses of c: every entry once, from
// the most recent use to the oldest, and the bytes the entries hold.
func checkStrokeList(t *testing.T, c *strokeCache) {
	t.Helper()
	n, bytes := 0, 0
	var newer *strokeEntry
	for e := c.newest; e != nil; e = e.older {
		if e.newer != newer || (newer != nil && newer.last < e.last) {
			t.Fatalf("the list of last uses is out of order at entry %d", n)
		}
		if c.find(e.hash, e.path, e.style, e.tol) != e {
			t.Fatalf("entry %d of the list is not in the table", n)
		}
		newer = e
		n++
		bytes += e.size
	}
	entries := 0
	for _, e := range c.entries {
		for ; e != nil; e = e.chain {
			entries++
		}
	}
	if c.oldest != newer || n != entries || bytes != c.bytes {
		t.Fatalf("the list holds %d entries (%d bytes), the table %d (%d bytes)", n, bytes, entries, c.bytes)
	}
}

// stroke1 is stroke with a scratch of its own, whose outline stays valid.
func (c *strokeCache) stroke1(path gfx.Path, style gfx.StrokeStyle, tol float32) gfx.Path {
	var scr strokeScratch
	return c.stroke(path, style, tol, &scr)
}
