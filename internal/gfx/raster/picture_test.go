package raster

import (
	"image"
	"slices"
	"testing"

	"github.com/kuronosu/tela/internal/gfx"
)

// stripes draws lines across 200 by 150, over nothing.
func stripes(c gfx.Color) *gfx.DisplayList {
	b := gfx.NewBuilder()
	for i := range 20 {
		b.FillRRect(gfx.RRect{Rect: gfx.RectXYWH(float32(10*i)+.3, 5, 6, 140)}, c)
	}
	return b.Finish()
}

func pictureTiles(rect image.Rectangle, list *gfx.DisplayList, ver uint64) []PictureTile {
	cols, rows := PictureGrid(rect.Size())
	return slices.Repeat([]PictureTile{{List: list, Ver: ver}}, cols*rows)
}

// TestPicturePixels: a picture has the pixels that its lists draw, tile by
// tile, whatever its surface held before.
func TestPicturePixels(t *testing.T) {
	const scale = 1.5
	rect := image.Rect(7, 3, 290, 210)
	red, blue := stripes(gfx.RGB8(200, 0, 0)), stripes(gfx.RGB8(0, 0, 200).WithAlpha(.5))
	whole := func(l *gfx.DisplayList) *image.RGBA {
		m := image.NewRGBA(rect)
		Render(m, l, Options{Scale: scale})
		return m
	}
	a, b := whole(red), whole(blue)
	s := NewPictureSurface()
	first := &Picture{Surface: s, Scale: scale, Rect: rect, Tiles: pictureTiles(rect, red, 1)}
	next := &Picture{Surface: s, Scale: scale, Rect: rect, Tiles: slices.Clone(first.Tiles)}
	next.Tiles[2] = PictureTile{List: blue, Ver: 2}
	next.Tiles[7] = PictureTile{}
	check := func(what string, p *Picture) {
		t.Helper()
		got := &image.RGBA{Pix: NewPictureImage(p).Pix(), Stride: 4 * rect.Dx(), Rect: rect}
		cols, _ := PictureGrid(rect.Size())
		for y := rect.Min.Y; y < rect.Max.Y; y++ {
			for x := rect.Min.X; x < rect.Max.X; x++ {
				i := (y-rect.Min.Y)/PictureTileSize*cols + (x-rect.Min.X)/PictureTileSize
				want := image.NewRGBA(image.Rectangle{}).RGBAAt(0, 0)
				switch p.Tiles[i].List {
				case red:
					want = a.RGBAAt(x, y)
				case blue:
					want = b.RGBAAt(x, y)
				}
				if c := got.RGBAAt(x, y); c != want {
					t.Fatalf("%s: %v at %d,%d (tile %d), want %v", what, c, x, y, i, want)
				}
			}
		}
	}
	check("the first", first)
	check("the next", next)
	check("the first again", first)
	s.Release()
	if !s.Released() {
		t.Error("the surface is not released")
	}
	check("after the release", next)
}

// TestPictureStale: the tiles to draw are given once each, in rectangles as
// large as their runs allow.
func TestPictureStale(t *testing.T) {
	const n = PictureTileSize
	rect := image.Rect(0, 0, 4*n, 3*n-10)
	l := stripes(gfx.RGB8(1, 2, 3))
	p := &Picture{Surface: NewPictureSurface(), Scale: 1, Rect: rect, Tiles: pictureTiles(rect, l, 1)}
	stale := func(vers []uint64) (out []image.Rectangle) {
		p.Stale(vers, func(r image.Rectangle, _ *gfx.DisplayList) { out = append(out, r) })
		return out
	}
	if got := stale(nil); !slices.Equal(got, []image.Rectangle{rect}) {
		t.Errorf("of a new surface: %v, want all at once", got)
	}
	vers := p.Versions(nil)
	if got := stale(vers); got != nil {
		t.Errorf("of its own versions: %v, want none", got)
	}
	// The middle two columns, and the first of the last row.
	for _, i := range []int{1, 2, 5, 6, 8, 9, 10} {
		vers[i] = 9
	}
	got := stale(vers)
	area := 0
	for i, r := range got {
		area += r.Dx() * r.Dy()
		for _, q := range got[:i] {
			if r.Overlaps(q) {
				t.Errorf("%v and %v overlap", r, q)
			}
		}
	}
	if want := 4*n*n + 3*n*(n-10); area != want || len(got) != 2 {
		t.Errorf("%v: %d pixels, want 2 rectangles of %d", got, area, want)
	}
}
