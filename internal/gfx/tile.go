package gfx

import "sync"

// ListPattern paints a display list repeated over the plane: SVG's
// pattern. The tile (Tile) is the rectangle from (0, 0) to its size in the
// space of its list, cut to that rectangle, and repeats along both axes by
// its size; Transform maps that space to the local space of the command.
//
// A rasterizer renders the tile into an image of the device pixels it
// covers under the current transform (the lengths of the transformed axes
// of the tile, rounded) and samples that image as an ImagePattern, as
// resvg does: the pattern is as sharp as the device at every scale, and
// rotated or skewed tiles are resampled. The PDF writer writes the list as
// the cell of a tiling pattern: vector.
//
// The Builder drops commands whose pattern shows nothing: a nil or empty
// tile, a Transform that is not finite or is singular.
type ListPattern struct {
	Tile      *Tile
	Transform Affine
}

func (ListPattern) isPaint() {}

// Tile is the content of a ListPattern: an immutable display list and the
// size of the rectangle it repeats. It keeps the images rasterizers render
// it into, by size (TileImage), so it is safe for concurrent use.
type Tile struct {
	list *DisplayList
	w, h float32

	mu     sync.Mutex
	images [tileImages]tileImage // most recent first
}

type tileImage struct {
	w, h int
	img  *Image
}

// tileImages is how many rasterizations of a tile are kept.
const tileImages = 2

// NewTile returns the tile of list cut to (0, 0)-(w, h).
func NewTile(list *DisplayList, w, h float32) *Tile {
	return &Tile{list: list, w: w, h: h}
}

// List returns the tile's display list.
func (t *Tile) List() *DisplayList { return t.list }

// Size returns the width and height of the tile.
func (t *Tile) Size() (w, h float32) { return t.w, t.h }

// empty reports whether the tile shows nothing.
func (t *Tile) empty() bool {
	return t == nil || t.list == nil || t.list.Len() == 0 || !(t.w > 0 && t.h > 0) || !finite(t.w) || !finite(t.h)
}

// TileImage returns the tile rendered at w x h pixels: the image render
// returns for that size, made once and kept for the next calls (the last
// two sizes).
func (t *Tile) TileImage(w, h int, render func() *Image) *Image {
	t.mu.Lock()
	defer t.mu.Unlock()
	for i, e := range t.images {
		if e.img != nil && e.w == w && e.h == h {
			copy(t.images[1:i+1], t.images[:i])
			t.images[0] = e
			return e.img
		}
	}
	img := render()
	copy(t.images[1:], t.images[:tileImages-1])
	t.images[0] = tileImage{w, h, img}
	return img
}
