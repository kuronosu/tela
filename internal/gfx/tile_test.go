package gfx

import (
	"runtime"
	"testing"
)

func TestListPatternBuilder(t *testing.T) {
	content := NewBuilder()
	content.FillRect(RectXYWH(0, 0, 5, 5), Black)
	tile := NewTile(content.Finish(), 10, 10)
	empty := NewTile(NewBuilder().Finish(), 10, 10)
	b := NewBuilder()
	b.FillRect(RectXYWH(0, 0, 50, 50), ListPattern{Tile: tile, Transform: Identity})
	b.FillRect(RectXYWH(0, 0, 50, 50), ListPattern{Tile: empty, Transform: Identity})
	b.FillRect(RectXYWH(0, 0, 50, 50), ListPattern{Tile: tile, Transform: Scale(0, 1)})
	b.FillRect(RectXYWH(0, 0, 50, 50), ListPattern{Tile: NewTile(content.Finish(), 0, 10), Transform: Identity})
	dl := b.Finish()
	if dl.Len() != 1 {
		t.Fatalf("%d commands, want 1 (the others show nothing)", dl.Len())
	}
	p := dl.At(0).(FillRect).Paint
	if !PaintEqual(p, ListPattern{Tile: tile, Transform: Identity}) || PaintEqual(p, ListPattern{Tile: empty, Transform: Identity}) {
		t.Error("PaintEqual compares the tile and the transform")
	}
	defer func() {
		if recover() == nil {
			t.Error("a nil tile did not panic")
		}
	}()
	b.FillRect(RectXYWH(0, 0, 50, 50), ListPattern{Transform: Identity})
}

// TestTileMemory: the images of all tiles together stay within a limit,
// those used least recently dropped first.
func TestTileMemory(t *testing.T) {
	saved := tiles.limit
	tiles.limit = tiles.bytes + 10*400
	defer func() { tiles.limit = saved }()
	calls := 0
	render := func() *Image { calls++; return NewImagePremul(1, 1, make([]uint8, 4)) }
	ts := make([]*Tile, 100)
	for i := range ts {
		ts[i] = NewTile(nil, 1, 1)
		ts[i].TileImage(10, 10, render) // 400 bytes
		ts[0].TileImage(10, 10, render)
		if tiles.bytes > tiles.limit {
			t.Fatalf("%d bytes kept after %d tiles, limit %d", tiles.bytes, i+1, tiles.limit)
		}
	}
	if calls != 100 {
		t.Errorf("%d renders, want 100: the first tile was in use", calls)
	}
	ts[50].TileImage(10, 10, render)
	if calls != 101 {
		t.Errorf("%d renders, want 101: tile 50 had been dropped", calls)
	}
	for _, tl := range ts {
		for i := range tl.images {
			tl.TileImage(i+1, 1, render)
			tl.TileImage(5, 20, render)
		}
	}
	n := 0
	for e := tiles.use.Front(); e != nil; e = e.Next() {
		n += e.Value.(tileUse).bytes
	}
	if n != tiles.bytes {
		t.Errorf("%d bytes counted, %d listed", tiles.bytes, n)
	}
	runtime.KeepAlive(ts)
}

func TestTileImageCache(t *testing.T) {
	tile := NewTile(nil, 1, 1)
	calls := 0
	render := func() *Image { calls++; return NewImagePremul(1, 1, make([]uint8, 4)) }
	a := tile.TileImage(4, 4, render)
	tile.TileImage(8, 8, render)
	if tile.TileImage(4, 4, render) != a || calls != 2 {
		t.Errorf("%d renders, want 2 (the two last sizes are kept)", calls)
	}
	tile.TileImage(16, 16, render) // drops 8 x 8, the least recent
	tile.TileImage(4, 4, render)
	if calls != 3 {
		t.Errorf("%d renders, want 3", calls)
	}
}
