package raster

import (
	"image"
	"testing"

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
