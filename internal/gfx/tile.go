package gfx

import (
	"container/list"
	"sync"
	"weak"
)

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

	mu     sync.Mutex            // held while an image is rendered
	images [tileImages]tileImage // most recent first; guarded by tiles.mu
}

type tileImage struct {
	w, h int
	img  *Image
	use  *list.Element // its entry in tiles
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
// two sizes), while the images of all tiles fit tileMemory.
func (t *Tile) TileImage(w, h int, render func() *Image) *Image {
	t.mu.Lock()
	defer t.mu.Unlock()
	if img := t.cached(w, h); img != nil {
		return img
	}
	img := render()
	tiles.mu.Lock()
	defer tiles.mu.Unlock()
	tiles.drop(&t.images[tileImages-1])
	copy(t.images[1:], t.images[:tileImages-1])
	t.images[0] = tileImage{}
	t.images[0] = tileImage{w, h, img, tiles.add(t, w*h*4)}
	return img
}

// cached returns the image kept for w x h pixels, or nil.
func (t *Tile) cached(w, h int) *Image {
	tiles.mu.Lock()
	defer tiles.mu.Unlock()
	for i, e := range t.images {
		if e.img != nil && e.w == w && e.h == h {
			copy(t.images[1:i+1], t.images[:i])
			t.images[0] = e
			tiles.use.MoveToFront(e.use)
			return e.img
		}
	}
	return nil
}

// tileMemory bounds the images kept for all tiles, in bytes: four tiles of
// 8 million pixels, the most a rasterizer gives one. A document may hold
// hundreds of patterns as large as itself.
const tileMemory = 128 << 20

// tiles keeps count of the images that tiles hold, whose fields images it
// guards, and drops those used least recently.
var tiles = tileCache{limit: tileMemory}

type tileCache struct {
	mu    sync.Mutex
	use   list.List // of tileUse, most recent first
	bytes int
	limit int
}

// tileUse is an image of a tile. It does not keep the tile alive.
type tileUse struct {
	tile  weak.Pointer[Tile]
	bytes int
}

// add notes a new image of t, after making room for it.
func (c *tileCache) add(t *Tile, bytes int) *list.Element {
	if c.bytes+bytes > c.limit {
		for e := c.use.Front(); e != nil; { // the images of tiles that are gone
			next := e.Next()
			if u := e.Value.(tileUse); u.tile.Value() == nil {
				c.use.Remove(e)
				c.bytes -= u.bytes
			}
			e = next
		}
	}
	for e := c.use.Back(); e != nil && c.bytes+bytes > c.limit; e = c.use.Back() {
		u := e.Value.(tileUse)
		dropped := false
		if o := u.tile.Value(); o != nil {
			for i := range o.images {
				if o.images[i].use == e {
					c.drop(&o.images[i])
					dropped = true
				}
			}
		}
		if !dropped {
			c.use.Remove(e)
			c.bytes -= u.bytes
		}
	}
	c.bytes += bytes
	return c.use.PushFront(tileUse{weak.Make(t), bytes})
}

// drop forgets an image, if i holds one.
func (c *tileCache) drop(i *tileImage) {
	if i.use != nil {
		c.use.Remove(i.use)
		c.bytes -= i.w * i.h * 4
	}
	*i = tileImage{}
}
