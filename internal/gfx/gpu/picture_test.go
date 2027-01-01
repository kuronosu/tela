//go:build js || (!telacpu && (amd64 || arm64) && (linux || windows || ios))

package gpu

import (
	"image"
	"slices"
	"testing"

	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/gfx/raster"
)

// TestPictures draws a picture whose tiles change from frame to frame, moved
// and scaled: the target that keeps them keeps those that did not change.
func TestPictures(t *testing.T) {
	list := func(c gfx.Color) *gfx.DisplayList {
		b := gfx.NewBuilder()
		for i := range 20 {
			var p gfx.Path
			p.MoveTo(gfx.Pt(float32(10*i), 4))
			p.LineTo(gfx.Pt(float32(10*i)+30, 140))
			b.StrokePath(p, gfx.StrokeStyle{Width: 3}, c)
		}
		return b.Finish()
	}
	red, blue := list(gfx.RGB8(200, 0, 0)), list(gfx.RGB8(0, 0, 200).WithAlpha(.5))
	rect := image.Rect(5, 9, 230, 160)
	cols, rows := raster.PictureGrid(rect.Size())
	eachDevice(t, func(t *testing.T, dev Device) {
		const w, h = 260, 200
		target, err := dev.NewTarget(w, h)
		if err != nil {
			t.Fatal(err)
		}
		defer target.Close()
		r := Renderer{}
		s := raster.NewPictureSurface()
		tiles := slices.Repeat([]raster.PictureTile{{List: red, Ver: 1}}, cols*rows)
		draw := func(what string, m gfx.Affine) {
			t.Helper()
			img := raster.NewPictureImage(&raster.Picture{Surface: s, Scale: 1, Rect: rect, Tiles: slices.Clone(tiles)})
			b := gfx.NewBuilder()
			b.FillRect(gfx.RectXYWH(0, 0, w, 90), gfx.RGB8(230, 230, 120))
			b.PushTransform(m)
			at := gfx.RectXYWH(0, 0, float32(rect.Dx()), float32(rect.Dy()))
			b.DrawImage(img, at, at, gfx.SampleLinear)
			b.PopTransform()
			dl := b.Finish()
			clear := gfx.RGB8(255, 255, 255)
			res, err := r.Render(target, dl, Options{Scale: 1, Clear: &clear})
			if err != nil {
				t.Fatal(err)
			}
			if res.Unsupported != nil {
				t.Fatalf("%s: not drawn: %v", what, res.Unsupported)
			}
			r.EndFrame()
			within(t, what, readAll(t, target), renderCPU(w, h, dl, 1, clear))
		}
		draw("the first", gfx.Translate(5, 9))
		tiles[1], tiles[cols+2] = raster.PictureTile{List: blue, Ver: 2}, raster.PictureTile{List: blue, Ver: 2}
		draw("two tiles", gfx.Translate(5, 9))
		tiles[0] = raster.PictureTile{}
		draw("a tile less", gfx.Translate(12, 9).Mul(gfx.Scale(1.1, 1.1)))
		draw("moved", gfx.Translate(-40, 20).Mul(gfx.Scale(.7, .7)))
		if n := len(r.enc.res.pictures); n != 1 {
			t.Errorf("%d pictures kept, want 1", n)
		}
		s.Release()
		b := gfx.NewBuilder()
		b.FillRect(gfx.RectXYWH(0, 0, 9, 9), gfx.RGB8(1, 2, 3))
		if _, err := r.Render(target, b.Finish(), Options{Scale: 1}); err != nil {
			t.Fatal(err)
		}
		r.EndFrame()
		if n := len(r.enc.res.pictures); n != 0 {
			t.Errorf("%d pictures kept after the release, want none", n)
		}
	})
}
