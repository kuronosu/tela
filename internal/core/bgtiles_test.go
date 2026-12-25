package core

import (
	"fmt"
	"image"
	"testing"

	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/gfx/raster"
	"github.com/kuronosu/tela/internal/style"
)

// The stops are not at a distance that some pixel center has.
const (
	dotted    = "bg-[radial-gradient(#000_1.15px,transparent_1.15px)] "
	gridLines = "bg-[linear-gradient(#0f08_0.9px,transparent_0.9px),linear-gradient(90deg,#f008_0.9px,transparent_0.9px)] "
)

// drawTiles renders root in a window of w x h at a scale, with backgrounds of
// up to limit tiles painted tile by tile.
func drawTiles(t *testing.T, root Node, w, h int, scale float64, limit int) (*image.RGBA, *Tree) {
	t.Helper()
	defer func(n int) { maxBgTiles = n }(maxBgTiles)
	maxBgTiles = limit
	tr := newTestTree(t, float32(w), float32(h), root, nil)
	tr.SetScale(float32(scale))
	tr.Frame()
	img := image.NewRGBA(image.Rect(0, 0, int(float64(w)*scale), int(float64(h)*scale)))
	raster.Render(img, tr.LastFrame(), raster.Options{Scale: float32(scale), Clear: &gfx.White})
	return img, tr
}

// compareTiles returns the pixels of a that b has otherwise, and the largest
// difference of a channel.
func compareTiles(a, b *image.RGBA) (n, most int) {
	for i := 0; i < len(a.Pix); i += 4 {
		d := 0
		for c := range 4 {
			v := int(a.Pix[i+c]) - int(b.Pix[i+c])
			d = max(d, v, -v)
		}
		if d > 0 {
			n++
		}
		most = max(most, d)
	}
	return n, most
}

// dark returns how dark each quarter of the height of img is.
func dark(img *image.RGBA) (q [4]int) {
	h := img.Rect.Dy()
	for i, v := range img.Pix {
		q[4*(i/img.Stride)/h] += 255 - int(v)
	}
	return q
}

// Every tile of a background is painted, and as if one by one.
func TestManyBackgroundTiles(t *testing.T) {
	registerMediaAssets(t)
	const any = 255
	for _, tt := range []struct {
		name, classes string
		levels        int // the largest difference allowed
	}{
		{"dots", dotted + "bg-[size:4px_4px]", 0},
		{"grid", gridLines + "bg-[size:5px_4px]", 1},
		{"rounded clip", dotted + "bg-[size:4px_4px] rounded-[40px] border border-black/50", 1},
		{"fractional size", dotted + "bg-[size:4.3px_3.75px]", 1},
		{"position", dotted + "bg-[size:4px_5px] bg-[position:1.3px_50%]", 1},
		{"one row", dotted + "bg-[size:0.3px_7px] bg-repeat-x", any},
		{"tall tiles", "bg-[linear-gradient(90deg,#000_0.45px,transparent_0.45px)] bg-[size:3px_100%] h-[6000px]", 1},
		{"conic", "bg-[conic-gradient(#ccc_25%,#fff_0_50%,#ccc_0_75%,#fff_0)] bg-[size:8px_8px]", 1},
		{"image", "bg-[url(img/tile.png)] bg-[size:5px_4px]", 1},
		{"document", "bg-[url(img/star.svg)] bg-[size:7px_9px]", 1},
		{"mask", "bg-blue-500 mask-[radial-gradient(#000_1.15px,transparent_1.15px)] mask-size-[4px_4px]", 1},
		{"blend", "bg-amber-200 bg-blend-multiply " + gridLines + "bg-[size:5px_4px]", 1},
		// The period is rounded: a tile may be some hundredths of a pixel
		// from its place.
		{"round", dotted + "bg-[size:4.1px_4.1px] bg-repeat-round", any},
		{"space", dotted + "bg-[size:4.1px_4.1px] bg-repeat-space", any},
		{"image round", "bg-[url(img/tile.png)] bg-[size:4.1px_4.1px] bg-repeat-round", any},
		{"image space", "bg-[url(img/tile.png)] bg-[size:4.1px_4.1px] bg-repeat-space", any},
	} {
		for _, scale := range []float64{1, 1.25, 1.5, 2} {
			t.Run(fmt.Sprintf("%s/%g", tt.name, scale), func(t *testing.T) {
				root := div(Class("relative h-screen bg-white"), div(Class("absolute inset-x-[7px] top-[3px] h-[390px] "+tt.classes)))
				want, _ := drawTiles(t, root, 400, 400, scale, 1<<40)
				got, tr := drawTiles(t, root, 400, 400, scale, 100)
				if n := tr.LastFrame().Len(); n > 20 {
					t.Errorf("%d commands", n)
				}
				if n, most := compareTiles(got, want); most > tt.levels {
					t.Errorf("%d pixels differ, by up to %d; want %d", n, most, tt.levels)
				}
				if tt.name == "one row" {
					return // under a pixel wide: TestTinyBackgroundTiles
				}
				g, w := dark(got), dark(want)
				for i := range g {
					if d := g[i] - w[i]; max(d, -d) > w[i]/20 {
						t.Errorf("quarter %d of the height: darkness %d, want %d", i+1, g[i], w[i])
					}
				}
			})
		}
	}
}

// Tiles under a device pixel give the color of their center, as in Chromium.
func TestTinyBackgroundTiles(t *testing.T) {
	const at = "absolute inset-x-[7px] top-[3px] h-[390px] "
	for _, tt := range []struct {
		classes string
		want    uint8
	}{
		{"bg-[linear-gradient(90deg,#000_80%,#fff_80%)] bg-[size:0.8px_0.8px]", 0},
		{"bg-[linear-gradient(90deg,#000_20%,#fff_20%)] bg-[size:0.8px_0.8px]", 255},
		{"bg-[linear-gradient(#000,#000)] bg-[size:0.000001px_0.000001px]", 0},
	} {
		img, _ := drawTiles(t, div(Class("relative h-screen"), div(Class(at+tt.classes))), 400, 400, 1, 4096)
		for _, p := range []image.Point{{7, 3}, {200, 200}, {392, 392}} {
			if got := img.RGBAAt(p.X, p.Y).R; got != tt.want {
				t.Errorf("%s: %d at %v, want %d", tt.classes, got, p, tt.want)
			}
		}
	}
}

// A region of a page of tiles, and what the damage brings after a scroll or
// a change, are the pixels of the whole one.
func TestManyBackgroundTilesDamage(t *testing.T) {
	for _, tt := range []struct {
		classes string
		scale   float64
		whole   bool // blocks of whole pixels, which a scroll moves
	}{
		{dotted + "bg-[size:4px_4px]", 1, true},
		{gridLines + "bg-[size:7.3px_5px]", 1.25, true},
		{dotted + "bg-[size:4.1px_4.1px] bg-repeat-round", 1.5, false},
	} {
		var set Setter[int]
		app := func() Node {
			n, s := UseState(0)
			set = s
			return div(Key("list"), Class("h-screen overflow-y-auto bg-white"),
				div(Class("h-[3000px] pt-[60px] "+tt.classes),
					div(Class("ml-[31px] h-[20px] bg-sky-500/50"), Style(style.Width(float32(40+n))))))
		}
		tr := newTestTree(t, 400, 400, Component(app), nil)
		tr.SetScale(float32(tt.scale))
		tr.Frame()
		side := int(400 * tt.scale)
		fb := image.NewRGBA(image.Rect(0, 0, side, side))
		var r raster.Renderer
		tr.RasterizeFrame(fb, &r, true)
		s := keyed(tr, "list").box.scr
		for i, dy := range []float32{5, 3, 0, 40, -7, 0, 900, 1} {
			if dy == 0 {
				set.Set(i)
			}
			tr.setScroll(s, s.pos.Add(gfx.Point{Y: dy}))
			tr.Frame()
			d := tr.RasterizeFrame(fb, &r, false)
			checkFull(t, tr, fb, float32(tt.scale), fmt.Sprintf("%s: step %d", tt.classes, i), d)
			if tt.whole && dy != 0 && dy < 10 && len(d.Shifts) == 0 {
				t.Errorf("%s: scrolled by %g: the tiles are drawn again", tt.classes, dy)
			}
			if dy == 0 && d.Full {
				t.Errorf("%s: a small box moved: the whole window is drawn", tt.classes)
			}
		}
		for _, rc := range []image.Rectangle{image.Rect(13, 27, 101, 64), image.Rect(200, 199, 201, 400)} {
			part := image.NewRGBA(fb.Rect)
			raster.Clear(part, rc, tr.CanvasColor())
			raster.Render(part, tr.LastFrame(), raster.Options{Scale: float32(tt.scale), Region: rc})
			for y := rc.Min.Y; y < rc.Max.Y; y++ {
				for x := rc.Min.X; x < rc.Max.X; x++ {
					if part.RGBAAt(x, y) != fb.RGBAAt(x, y) {
						t.Fatalf("%s: the region %v has other pixels at %d,%d", tt.classes, rc, x, y)
					}
				}
			}
		}
	}
}

// A box recorded again with the same tiles repeats the same block, which the
// rasterizers have drawn.
func TestBackgroundTilesKeepTheirBlock(t *testing.T) {
	var set Setter[int]
	app := func() Node {
		n, s := UseState(0)
		set = s
		return div(Class("h-screen "+dotted+"bg-[size:4px_4px]"), Style(style.Padding(float32(n))), Textf("%d", n))
	}
	tr := newTestTree(t, 400, 400, Component(app), nil)
	tiles := func() (out []*gfx.Tile) {
		tr.Frame()
		for _, c := range tr.LastFrame().All() {
			if f, ok := c.(gfx.FillRect); ok {
				if p, ok := f.Paint.(gfx.ListPattern); ok {
					out = append(out, p.Tile)
				}
			}
		}
		return out
	}
	a := tiles()
	set.Set(3)
	b := tiles()
	if len(a) != 1 || len(b) != 1 || a[0] != b[0] {
		t.Errorf("tiles %v, then %v", a, b)
	}
	if n := len(tr.bgTiles); n != 1 {
		t.Errorf("%d blocks kept", n)
	}
}

// The pages of a document have all of its tiles, in a pattern of the page.
func TestPrintManyBackgroundTiles(t *testing.T) {
	root := div(Class("h-[1100px] " + dotted + "bg-[size:4px_4px]"))
	defer func(n int) { maxBgTiles = n }(maxBgTiles)
	maxBgTiles = 1 << 40
	want := paginate(t, 400, 600, root)
	maxBgTiles = 4096
	got := paginate(t, 400, 600, root)
	if len(got) != 2 || len(want) != 2 {
		t.Fatalf("%d and %d pages, want 2", len(got), len(want))
	}
	for i := range got {
		if n, _ := compareTiles(rasterPage(got[i], 400, 600), rasterPage(want[i], 400, 600)); n > 0 {
			t.Errorf("page %d: %d pixels differ", i+1, n)
		}
		if n := got[i].List.Len(); n > 20 {
			t.Errorf("page %d: %d commands", i+1, n)
		}
	}
}
