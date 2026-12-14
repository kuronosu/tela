package raster

import (
	"image"
	"testing"

	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/gfx/gfxtest"
)

// checkerTile is a 20 x 20 tile: an indigo square in its top-left
// quarter and a rose one in its bottom-right quarter.
func checkerTile() *gfx.Tile {
	return gfx.NewTile(gfxtest.Build(func(b *gfx.Builder) {
		b.FillRect(gfx.RectXYWH(0, 0, 10, 10), gfxtest.Indigo)
		b.FillRect(gfx.RectXYWH(10, 10, 10, 10), gfxtest.Rose)
	}), 20, 20)
}

// A list pattern draws what its tile's list draws, repeated: at scale 2,
// with the tile translated by whole pixels, the pixels are those of the
// squares drawn directly.
func TestListPatternMatchesContent(t *testing.T) {
	tile := checkerTile()
	got := image.NewRGBA(image.Rect(0, 0, 160, 160))
	b := gfx.NewBuilder()
	b.FillRect(gfx.RectXYWH(0, 0, 80, 80), gfx.ListPattern{Tile: tile, Transform: gfx.Translate(5, 5)})
	Render(got, b.Finish(), Options{Scale: 2})
	want := image.NewRGBA(image.Rect(0, 0, 160, 160))
	b = gfx.NewBuilder()
	for y := float32(-15); y < 80; y += 20 {
		for x := float32(-15); x < 80; x += 20 {
			b.FillRect(gfx.RectXYWH(x, y, 10, 10).Intersect(gfx.RectXYWH(0, 0, 80, 80)), gfxtest.Indigo)
			b.FillRect(gfx.RectXYWH(x+10, y+10, 10, 10).Intersect(gfx.RectXYWH(0, 0, 80, 80)), gfxtest.Rose)
		}
	}
	Render(want, b.Finish(), Options{Scale: 2})
	for i := range got.Pix {
		if d := int(got.Pix[i]) - int(want.Pix[i]); d > 1 || d < -1 {
			t.Fatalf("pixel %d: %d, want %d", i/4, got.Pix[i], want.Pix[i])
		}
	}
}

// The tile is rendered once per device size, at that size, and the image
// is kept.
func TestTileImage(t *testing.T) {
	tile := checkerTile()
	p := gfx.ListPattern{Tile: tile, Transform: gfx.Translate(3, 4)}
	a, ok := TileImage(p, gfx.Scale(1.5, 1.5))
	if !ok || a.Image.Width() != 30 || a.Image.Height() != 30 {
		t.Fatalf("TileImage at 1.5: %v, %dx%d; want a 30 x 30 image", ok, a.Image.Width(), a.Image.Height())
	}
	if a.Sampling != gfx.SampleNearest {
		t.Errorf("a translated tile is sampled with %v, want nearest", a.Sampling)
	}
	b, _ := TileImage(p, gfx.Translate(7, 9).Mul(gfx.Scale(1.5, 1.5)))
	if b.Image != a.Image {
		t.Error("the same device size rendered the tile again")
	}
	r, _ := TileImage(p, gfx.Rotate(0.3))
	if r.Image.Width() != 20 || r.Sampling != gfx.SampleLinear {
		t.Errorf("rotated: %d pixels wide, %v; want 20 and linear", r.Image.Width(), r.Sampling)
	}
	// A huge scale is capped.
	h, ok := TileImage(p, gfx.Scale(1e4, 1e4))
	if !ok || h.Image.Width()*h.Image.Height() > maxTilePixels {
		t.Errorf("scale 1e4: %v, %dx%d", ok, h.Image.Width(), h.Image.Height())
	}
	// Smaller than half a pixel: nothing.
	if _, ok := TileImage(p, gfx.Scale(0.01, 0.01)); ok {
		t.Error("a tile of 0.2 pixels was rendered")
	}
}
