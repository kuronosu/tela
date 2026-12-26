package core

import (
	"math"
	"weak"

	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/gfx/cssimage"
	"github.com/kuronosu/tela/internal/style"
	"github.com/kuronosu/tela/internal/svg"
)

// Backgrounds of many tiles.
//
// A background layer of up to maxBgTiles tiles is painted tile by tile
// (eachTile). Of a larger one, a block of a few tiles is recorded once and
// repeated by one command (gfx.ListPattern), so that a page of dots costs
// the same however many it has. The pixels are those of the tiles painted one
// by one, unless a transform scales or turns them: the block is then
// resampled, as Skia resamples a picture shader in Chromium.
//
// The block spans whole device pixels, so that the rasterizers copy it
// without resampling: tiles of 9.125 device pixels are repeated by blocks of
// eight, 73 pixels wide. A period that no block of maxBlockTiles tiles brings
// to whole pixels is rounded, by so little that the last tile of the painting
// area moves under blockDrift; past that, the block is one tile, resampled.
// A period under one device pixel is drawn as one, as in Chromium: a tile is
// then the color of its center.

// maxBgTiles is the most tiles of a background layer that are painted one by
// one. Tests change it.
var maxBgTiles = 4096

const (
	// maxBlockTiles and maxBlockSize bound a block along each axis: its
	// tiles, and its device pixels when it has more than one.
	maxBlockTiles = 32
	maxBlockSize  = 1024
	// maxBand is the most device pixels that a block spans along an axis it
	// does not repeat along; what is larger is painted in bands. It is a
	// texture's size on every device.
	maxBand = 4096
	// blockDrift is how far, in device pixels, a rounded period may move a
	// tile.
	blockDrift = 1.0 / 4
)

// bgBlock is a block of tiles along one axis, in device pixels: its tiles
// have size, the first starts at first from the block's edge, and the next
// ones every period.
type bgBlock struct {
	n                   float64 // the block's size
	first, period, size float64
}

// blockOf returns the block that paints the tiles of ax over [c0, c1), where
// the first block starts, in device pixels, and whether it repeats; one that
// does not covers what is to be painted.
func (p *painter) blockOf(ax cssimage.Axis, c0, c1 float32) (b bgBlock, at float64, repeats bool) {
	k := p.scale
	b = bgBlock{first: float64(ax.Start) * k, period: float64(ax.Period) * k, size: float64(ax.Size) * k}
	if ax.To-ax.From > 1 && b.period < 1 {
		b.first, b.period, b.size = math.Floor(float64(c0)*k), 1, 1
	}
	lo, hi := math.Floor(float64(c0)*k), math.Ceil(float64(c1)*k)
	if ax.To-ax.From <= maxBlockTiles {
		if ax.To-ax.From <= 1 {
			b.first += float64(ax.From) * b.period
			lo, hi = max(lo, math.Floor(b.first)), min(hi, math.Ceil(b.first+b.size))
			b.period = 2 * (b.size + max(hi-lo, 1)) // no other tile in the block
		}
		b.n = hi - lo
		b.first -= lo
		return b, lo, false
	}
	// The tile at the start of the painting area.
	b.first += math.Floor((lo-b.first)/b.period) * b.period
	if at = math.Round(b.first); math.Abs(b.first-at) > 1.0/512 {
		at = math.Floor(b.first)
	}
	most := min(maxBlockTiles, max(1, int(maxBlockSize/b.period)))
	best, tiles := math.Inf(1), 0
	for i := 1; i <= most; i++ {
		w := float64(i) * b.period
		drift := math.Abs(w-math.Round(w)) / w * (hi - lo)
		if drift < best {
			best, tiles = drift, i
		}
		if drift < 1.0/64 {
			break
		}
	}
	if best > blockDrift {
		// The tile is resampled, from where it is.
		b.n, at, b.first = b.period, b.first, 0
		return b, at, true
	}
	b.first -= at
	if math.Abs(b.first) <= 1.0/512 {
		b.first = 0
	}
	b.n = math.Round(float64(tiles) * b.period)
	period := b.n / float64(tiles)
	b.size *= period / b.period
	b.period = period
	return b, at, true
}

// bgTileKey is what a block of tiles is made from, but for its gradient.
type bgTileKey struct {
	x, y     bgBlock
	scale    float64
	img      uint64 // gfx.Image.ID
	doc      weak.Pointer[svg.Doc]
	fontsGen uint64
}

// bgTile is a block recorded before, while a list holds it: a list recorded
// again with the same background is then equal to the one before, and the
// rasterizers have the block's pixels.
type bgTile struct {
	key  bgTileKey
	grad *style.Gradient
	tile weak.Pointer[gfx.Tile]
}

// repeatTiles paints, in clip, the tiles of tilings ax × ay, which draw
// records one by one as in eachTile; draw paints nothing out of a tile. The
// key and the gradient say what the tiles are.
func (p *painter) repeatTiles(ax, ay cssimage.Axis, clip gfx.RRect, snapped bool, key bgTileKey, grad *style.Gradient, draw func(tile gfx.Rect)) {
	cb := clip.Rect
	bx, x0, repX := p.blockOf(ax, cb.X0, cb.X1)
	by, y0, repY := p.blockOf(ay, cb.Y0, cb.Y1)
	paint := func(x, y bgBlock, x0, y0 float64) {
		if !(x.n > 0 && y.n > 0) {
			return
		}
		key.x, key.y, key.scale = x, y, p.scale
		px := func(v float64) float32 { return float32(v / p.scale) }
		tile := p.blockTile(key, grad, func() {
			area := gfx.Rect{X1: px(x.n), Y1: px(y.n)}
			p.eachTile(x.axis(p.scale), y.axis(p.scale), area, snapped, draw)
		})
		fill := gfx.ListPattern{Tile: tile, Transform: gfx.Translate(px(x0), px(y0))}
		if repX && repY {
			p.fillRRect(clip, fill)
			return
		}
		band := cb
		if !repX {
			band.X0, band.X1 = px(x0), px(x0+x.n)
		}
		if !repY {
			band.Y0, band.Y1 = px(y0), px(y0+y.n)
		}
		p.b.PushClipRect(band)
		p.fillRRect(clip, fill)
		p.b.PopClip()
	}
	eachBand(bx, x0, repX, func(x bgBlock, x0 float64) {
		eachBand(by, y0, repY, func(y bgBlock, y0 float64) { paint(x, y, x0, y0) })
	})
}

// eachBand calls f with block b, which starts at at, or, when it does not
// repeat, with the parts of it that a texture holds.
func eachBand(b bgBlock, at float64, repeats bool, f func(b bgBlock, at float64)) {
	if repeats {
		f(b, at)
		return
	}
	for end := at + b.n; at < end; at += maxBand {
		part := b
		part.n = min(end-at, maxBand)
		f(part, at)
		b.first -= maxBand
	}
}

// axis returns the tiling of the tiles that meet the block, in logical
// pixels from its edge.
func (b *bgBlock) axis(scale float64) cssimage.Axis {
	return cssimage.Axis{Size: float32(b.size / scale), Start: float32(b.first / scale), Period: float32(b.period / scale),
		From: int(math.Floor((-b.first - b.size) / b.period)), To: int(math.Ceil((b.n - b.first) / b.period))}
}

// blockTile returns the tile that key and grad name: the one a list already
// holds, or a new one of what record records.
func (p *painter) blockTile(key bgTileKey, grad *style.Gradient, record func()) *gfx.Tile {
	kept := p.t.bgTiles[:0]
	var tile *gfx.Tile
	for _, c := range p.t.bgTiles {
		t := c.tile.Value()
		if t == nil {
			continue
		}
		kept = append(kept, c)
		if c.key == key && sameGradient(c.grad, grad) {
			tile = t
		}
	}
	clear(p.t.bgTiles[len(kept):])
	p.t.bgTiles = kept
	if tile != nil {
		return tile
	}
	saved := p.b
	p.b = p.t.lay.builder()
	record()
	list := p.b.Finish()
	p.t.lay.free = append(p.t.lay.free, p.b)
	p.b = saved
	tile = gfx.NewTile(list, float32(key.x.n/p.scale), float32(key.y.n/p.scale))
	p.t.bgTiles = append(p.t.bgTiles, bgTile{key, grad, weak.Make(tile)})
	return tile
}
