package raster

import (
	"image"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/kuronosu/tela/internal/gfx"
)

// Pictures of display lists (ADR-359).
//
// A Picture is the content of an image that display lists draw: the pixels
// of a rectangle of the device, drawn over nothing. It is cut into tiles,
// each drawn by a list of its own, so that one picture can follow another
// with only some of its tiles drawn again. An image of a picture is drawn
// like any other, under any transform: what a list draws, kept, and shown
// moved or scaled at the cost of an image.
//
// Pictures that follow one another share a PictureSurface, which stands
// for the memory that holds their pixels: here for the rasterizer, a
// texture for package gpu. A renderer finds there the tiles whose version
// (PictureTile.Ver) is the one it wants, and draws the others. A picture is
// a value: what it shows does not depend on what the surface holds.

// PictureTile is a tile of a Picture.
type PictureTile struct {
	// List draws the tile, as a part of a frame drawn at Picture.Scale.
	List *gfx.DisplayList
	// Ver numbers the pixels of the tile among those the surface had: an
	// equal number means equal pixels, whatever the list. 0 is a tile of
	// transparent pixels, which no list draws.
	Ver uint64
}

// PictureTileSize is the width and height of a tile, in pixels. Those of
// the last column and row are what is left.
const PictureTileSize = 64

// Picture is the content of an image that display lists draw.
type Picture struct {
	Surface *PictureSurface
	// Scale is the display scale of the lists, as Options.Scale.
	Scale float32
	// Rect holds the device pixels of the lists that the picture shows. All
	// the pictures of a surface have the same.
	Rect image.Rectangle
	// Tiles are the tiles, in rows from the top left.
	Tiles []PictureTile
}

// PictureSurface stands for the memory of a series of pictures.
type PictureSurface struct {
	id   uint64
	dead atomic.Bool

	mu   sync.Mutex
	pix  []byte
	vers []uint64 // the versions of the tiles that pix holds
	r    Renderer // keeps the outlines from one part to the next
}

var nextSurface atomic.Uint64

// NewPictureSurface returns a surface that holds nothing yet.
func NewPictureSurface() *PictureSurface { return &PictureSurface{id: nextSurface.Add(1)} }

// ID identifies the surface.
func (s *PictureSurface) ID() uint64 { return s.id }

// Release gives up the memory: no frame will draw a picture of the surface.
// (One that does all the same costs drawing it whole.)
func (s *PictureSurface) Release() {
	s.dead.Store(true)
	s.mu.Lock()
	s.pix, s.vers, s.r = nil, nil, Renderer{}
	s.mu.Unlock()
}

// Released reports whether Release was called.
func (s *PictureSurface) Released() bool { return s.dead.Load() }

// NewPictureImage returns an image that shows p.
func NewPictureImage(p *Picture) *gfx.Image {
	return gfx.NewExternalImage(p.Rect.Dx(), p.Rect.Dy(), false, p)
}

// PictureOf returns the picture that img shows, or nil.
func PictureOf(img *gfx.Image) *Picture {
	p, _ := img.External().(*Picture)
	return p
}

// PictureGrid returns the columns and rows of the tiles of a picture of
// size pixels.
func PictureGrid(size image.Point) (cols, rows int) {
	return (size.X + PictureTileSize - 1) / PictureTileSize, (size.Y + PictureTileSize - 1) / PictureTileSize
}

// TileRect returns the device pixels of tile i.
func (p *Picture) TileRect(i int) image.Rectangle { return PictureTileRect(p.Rect, i) }

// PictureTileRect returns the device pixels of tile i of a picture of rect.
func PictureTileRect(rect image.Rectangle, i int) image.Rectangle {
	cols, _ := PictureGrid(rect.Size())
	o := rect.Min.Add(image.Pt(i%cols*PictureTileSize, i/cols*PictureTileSize))
	return image.Rectangle{Min: o, Max: o.Add(image.Pt(PictureTileSize, PictureTileSize))}.Intersect(rect)
}

// Stale calls draw for the parts of the picture that a surface with the
// versions vers of its tiles does not hold, each with the list that draws
// it (nil: transparent pixels): rectangles of tiles, each as large as runs
// with the same columns in one row after the other make it. A surface that
// holds nothing has no versions.
func (p *Picture) Stale(vers []uint64, draw func(rect image.Rectangle, list *gfx.DisplayList)) {
	type part struct {
		rect image.Rectangle
		list *gfx.DisplayList
	}
	cols, rows := PictureGrid(p.Rect.Size())
	var above, row []part // the runs that the row above ended with, and those of this one
	for y := range rows {
		row = row[:0]
		for x := 0; x < cols; x++ {
			i := y*cols + x
			t := p.Tiles[i]
			if vers != nil && vers[i] == t.Ver {
				continue
			}
			if t.Ver == 0 {
				t.List = nil
			}
			r := p.TileRect(i)
			if n := len(row) - 1; n >= 0 && row[n].list == t.List && row[n].rect.Max.X == r.Min.X {
				row[n].rect.Max.X = r.Max.X
			} else {
				row = append(row, part{r, t.List})
			}
		}
		for _, a := range above {
			i := slices.IndexFunc(row, func(b part) bool {
				return a.list == b.list && a.rect.Min.X == b.rect.Min.X && a.rect.Max.X == b.rect.Max.X
			})
			if i >= 0 {
				row[i].rect.Min.Y = a.rect.Min.Y
			} else {
				draw(a.rect, a.list)
			}
		}
		above, row = row, above
	}
	for _, a := range above {
		draw(a.rect, a.list)
	}
}

// Versions appends the versions of the tiles to vers.
func (p *Picture) Versions(vers []uint64) []uint64 {
	for i := range p.Tiles {
		vers = append(vers, p.Tiles[i].Ver)
	}
	return vers
}

// Reused implements gfx.Reused: a later picture of the surface takes the
// pixels over.
func (p *Picture) Reused() {}

// Pixels returns the pixels of the picture, drawing the tiles that the
// surface's memory does not hold. They stay until a picture of the same
// surface with other tiles is asked for its own.
func (p *Picture) Pixels() []byte {
	s := p.Surface
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.vers != nil && slices.EqualFunc(s.vers, p.Tiles, func(v uint64, t PictureTile) bool { return v == t.Ver }) {
		return s.pix
	}
	if s.pix == nil {
		s.pix, s.vers = make([]byte, 4*p.Rect.Dx()*p.Rect.Dy()), nil
	}
	dst := &image.RGBA{Pix: s.pix, Stride: 4 * p.Rect.Dx(), Rect: p.Rect}
	p.Stale(s.vers, func(rect image.Rectangle, list *gfx.DisplayList) {
		s.r.Render(dst, list, Options{Scale: p.Scale, Region: rect, Clear: &gfx.Transparent})
	})
	s.r.EndFrame()
	s.vers = p.Versions(s.vers[:0])
	return s.pix
}
