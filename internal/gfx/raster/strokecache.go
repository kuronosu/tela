package raster

import (
	"math"
	"slices"
	"sync"
	"unsafe"

	"github.com/kuronosu/tela/internal/gfx"
)

// Stroke outlines across bands and frames.
//
// A StrokePath is filled as the outline gfx.Path.Stroke computes from the
// path, the stroke style and the flattening tolerance (which follows the
// transform's largest scale). Computing it flattens the path, cuts the
// dashes and offsets every piece, and allocates all of it: an icon set of
// strokes or a dashed border did that again in every band of every frame
// that rasterized it. The outline depends on nothing else, so a Renderer
// keeps the outlines it computed, keyed by that content, for its worker
// Renderers and for the next frames: the pixels are those of an outline
// computed again, bit for bit (the stroker is fusion-safe, ADR-041).
//
// An outline is kept from the second time it is computed within
// maxIdleFrames frames, not the first: an animated canvas strokes hundreds
// of lines a frame that it never draws again (the links of a particle
// field, a cursor), and keeping each of them cost an entry, a lookup in a
// table of thousands and its aging, every frame, for nothing. The first
// computation goes into the calling Renderer's scratch (strokeScratch, a
// gfx.Stroker that keeps its memory) and only notes the stroke's hash in a
// table of recent strokes (seen: buckets of slots, the oldest overwritten,
// never aged), which is all a stroke drawn once costs; one drawn again (an
// icon, a border, an icon of a list drawn twenty times) is kept, as a
// copy, the second time. The bands of a parallel Render draw every stroke
// that crosses them, but that is not a stroke drawn again: while bands
// share the cache, an outline computed the first time is kept for the
// other bands of the frame only (young), and EndFrame drops them all at
// once.
//
// The cache is shared by the bands of a parallel Render (the owner's
// Renderer and its workers), so it has a mutex; an outline is computed
// outside the lock, and two bands that miss at once compute the same one.
// Outlines are read-only once stored. An entry no Render used in the last
// maxIdleFrames frames goes at EndFrame, and Trim empties the cache; a
// Renderer that sees neither (the pooled ones of the package's Render)
// keeps at most strokeCacheBytes of outlines, dropping what the frame does
// not use first. The entries are kept in the order of their last use, so
// that EndFrame looks only at those it drops.

// strokeCacheBytes bounds the outlines one cache keeps, in bytes of verbs
// and points: far more than a page of icons and dashed borders needs (the
// dashboard's keep about 0.1 MiB), small next to the raster's buffers.
const strokeCacheBytes = 4 << 20

// seenSlots is the number of slots of the table of recent strokes (8 bytes
// each), in buckets of seenWays: a stroke drawn every frame among a
// thousand drawn once keeps its slot from one frame to the next but for
// one time in a hundred.
const (
	seenSlots = 4096
	seenWays  = 4
)

// strokeCache maps stroke inputs to their outlines.
type strokeCache struct {
	mu      sync.Mutex
	entries map[uint64]*strokeEntry // by hash; collisions are chained
	bytes   int                     // verbs and points of the outlines kept
	// newest and oldest are the ends of the list of the entries in the
	// order of their last use, the most recent first.
	newest, oldest *strokeEntry
	// frame counts the calls of endFrame: the frame the Renders are in.
	frame uint64
	// seen holds the strokes computed and not kept, by their hash (see
	// the top of the file); seenAge releases it with the scratch memory.
	seen    []seenSlot
	seenAge useAge
	// young holds the outlines computed once in this frame while the
	// bands of a parallel Render share the cache (bands), and youngBytes
	// their verbs and points.
	young      map[uint64]*strokeEntry
	youngBytes int
	bands      bool
}

// seenSlot is a stroke of the table of recent strokes: the high bits of
// its hash (never 0) and the frame it was computed in.
type seenSlot struct{ tag, frame uint32 }

// strokeEntry is a stroke's inputs and its outline.
type strokeEntry struct {
	hash  uint64
	chain *strokeEntry // the next entry with the same hash
	// newer and older are its neighbors in the list of last uses.
	newer, older *strokeEntry
	path         gfx.Path // shares the list's storage (lists are immutable)
	style        gfx.StrokeStyle
	tol          float32
	outline      gfx.Path
	size         int
	last         uint64 // the frame of its last use
}

// strokeScratch is the memory a Renderer computes the outlines of strokes
// in (each band its own): an outline the cache does not keep, a line of a
// canvas drawn once, costs no allocation.
type strokeScratch struct {
	sk  gfx.Stroker
	out gfx.Path
	age useAge
}

// stroke computes an outline into the scratch memory: it is valid until
// the next call.
func (s *strokeScratch) stroke(path gfx.Path, style gfx.StrokeStyle, tol float32) gfx.Path {
	s.age.use()
	s.sk.Stroke(&s.out, path, style, tol)
	return s.out
}

// endFrame releases the memory when no Render used it in the last
// maxIdleFrames frames, or with all.
func (s *strokeScratch) endFrame(all bool) {
	if s.age.end(all) {
		*s = strokeScratch{age: s.age}
	}
}

// bytes returns the bytes the scratch keeps.
func (s *strokeScratch) bytes() int {
	return s.sk.Bytes() + cap(s.out.Verbs()) + int(unsafe.Sizeof(gfx.Point{}))*cap(s.out.Points())
}

// stroke returns the outline of path stroked with style at tolerance tol,
// from the cache when it has it, otherwise computed in scr (the calling
// Renderer's): an outline the cache keeps is its own copy, which stays
// valid, one it does not keep is valid until scr computes the next one. A
// nil cache computes every outline in scr.
func (c *strokeCache) stroke(path gfx.Path, style gfx.StrokeStyle, tol float32, scr *strokeScratch) gfx.Path {
	if c == nil {
		return scr.stroke(path, style, tol)
	}
	h := strokeHash(path, style, tol)
	c.mu.Lock()
	if e := c.find(h, path, style, tol); e != nil {
		c.touch(e)
		out := e.outline
		c.mu.Unlock()
		return out
	}
	if e := findIn(c.young, h, path, style, tol); e != nil {
		out := e.outline
		c.mu.Unlock()
		return out
	}
	again, bands := c.seenAgain(h), c.bands
	c.mu.Unlock()

	out := scr.stroke(path, style, tol)
	size := len(out.Verbs()) + int(unsafe.Sizeof(gfx.Point{}))*len(out.Points())
	if !(again || bands) || size > strokeCacheBytes/4 {
		return out // drawn once so far, or one outline that would crowd out the others
	}
	out = out.Clone()
	e := &strokeEntry{hash: h, path: path, style: style, tol: tol, outline: out, size: size}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.find(h, path, style, tol) != nil || findIn(c.young, h, path, style, tol) != nil {
		return out // another band stored it meanwhile
	}
	if !again {
		// For the other bands of this frame.
		if c.youngBytes+size <= strokeCacheBytes {
			if c.young == nil {
				c.young = make(map[uint64]*strokeEntry)
			}
			e.chain = c.young[h]
			c.young[h] = e
			c.youngBytes += size
		}
		return out
	}
	if c.bytes+size > strokeCacheBytes {
		c.evict(false)
		if c.bytes+size > strokeCacheBytes {
			c.evict(true)
		}
	}
	if c.entries == nil {
		c.entries = make(map[uint64]*strokeEntry)
	}
	e.chain = c.entries[h]
	c.entries[h] = e
	c.bytes += size
	c.touch(e)
	return out
}

// find returns the entry of a stroke, nil if there is none. The caller
// holds mu.
func (c *strokeCache) find(h uint64, path gfx.Path, style gfx.StrokeStyle, tol float32) *strokeEntry {
	return findIn(c.entries, h, path, style, tol)
}

// findIn returns the entry of a stroke in entries, nil if there is none.
func findIn(entries map[uint64]*strokeEntry, h uint64, path gfx.Path, style gfx.StrokeStyle, tol float32) *strokeEntry {
	for e := entries[h]; e != nil; e = e.chain {
		if e.tol == tol && sameStyle(e.style, style) && samePath(e.path, path) {
			return e
		}
	}
	return nil
}

// shareBands tells the cache whether bands of a parallel Render share it
// from now on. It must not be called while a Render uses the cache.
func (c *strokeCache) shareBands(on bool) {
	if c != nil {
		c.bands = on
	}
}

// seenAgain reports whether the stroke of hash h was computed in the last
// maxIdleFrames frames and not kept, and otherwise notes it. The caller
// holds mu.
func (c *strokeCache) seenAgain(h uint64) bool {
	if c.seen == nil {
		c.seen = make([]seenSlot, seenSlots)
	}
	c.seenAge.use()
	// FNV-1a leaves the low bits of the hash to the low bits of its last
	// words (the style and the tolerance): mixed first (MurmurHash3's
	// finalizer), every bit picks the bucket.
	x := h ^ h>>33
	x *= 0xff51afd7ed558ccd
	x ^= x >> 33
	// A bucket of seenWays slots, so that strokes drawn every frame whose
	// hashes pick the same bucket do not take each other's slot turn by
	// turn: the oldest slot is taken.
	b := c.seen[x%(seenSlots/seenWays)*seenWays:][:seenWays]
	tag, now := uint32(x>>32)|1, uint32(c.frame)
	victim := 0
	for i := range b {
		age := now - b[i].frame
		if b[i].tag == tag && age <= maxIdleFrames {
			return true
		}
		if b[i].tag == 0 || (b[victim].tag != 0 && age > now-b[victim].frame) {
			victim = i
		}
	}
	b[victim] = seenSlot{tag: tag, frame: now}
	return false
}

// touch records that a Render of the current frame uses e: it moves to the
// front of the list of last uses. The caller holds mu.
func (c *strokeCache) touch(e *strokeEntry) {
	if e.last == c.frame && c.newest != nil && (e == c.newest || e.newer != nil) {
		// Already used in this frame: among the first, in any order.
		return
	}
	e.last = c.frame
	c.unlink(e)
	e.older = c.newest
	if c.newest != nil {
		c.newest.newer = e
	} else {
		c.oldest = e
	}
	c.newest = e
}

// unlink takes e out of the list of last uses, if it is in it.
func (c *strokeCache) unlink(e *strokeEntry) {
	if e.newer != nil {
		e.newer.older = e.older
	} else if c.newest == e {
		c.newest = e.older
	}
	if e.older != nil {
		e.older.newer = e.newer
	} else if c.oldest == e {
		c.oldest = e.newer
	}
	e.newer, e.older = nil, nil
}

// remove drops the entry e from the cache.
func (c *strokeCache) remove(e *strokeEntry) {
	if first := c.entries[e.hash]; first == e {
		if e.chain == nil {
			delete(c.entries, e.hash)
		} else {
			c.entries[e.hash] = e.chain
		}
	} else {
		for p := first; p != nil; p = p.chain {
			if p.chain == e {
				p.chain = e.chain
				break
			}
		}
	}
	c.unlink(e)
	e.chain = nil
	c.bytes -= e.size
}

// evict drops the entries no Render used since the last EndFrame, or with
// all every entry. The caller holds mu.
func (c *strokeCache) evict(all bool) {
	if all {
		c.entries, c.bytes, c.newest, c.oldest = nil, 0, nil, nil
		return
	}
	for e := c.oldest; e != nil && e.last != c.frame; e = c.oldest {
		c.remove(e)
	}
}

// endFrame ends a frame and drops the entries no Render used in the last
// maxIdleFrames frames (those useAge would release): from the oldest use
// on, so that it costs what it drops. With all (Trim), every entry and the
// table of recent strokes go. It must not run while a Render uses the
// cache.
func (c *strokeCache) endFrame(all bool) {
	if all {
		c.evict(true)
		c.seen, c.seenAge = nil, useAge{}
		c.young, c.youngBytes = nil, 0
		return
	}
	if len(c.young) > 0 {
		clear(c.young)
		c.youngBytes = 0
	}
	c.frame++
	for e := c.oldest; e != nil && c.frame-e.last > maxIdleFrames+1; e = c.oldest {
		c.remove(e)
	}
	if c.seen != nil && c.seenAge.end(false) {
		c.seen, c.young = nil, nil
	}
}

// size returns the bytes the cache keeps, for ScratchBytes.
func (c *strokeCache) size() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.bytes + c.youngBytes + int(unsafe.Sizeof(seenSlot{}))*len(c.seen)
}

// strokeHash hashes the inputs of a stroke (FNV-1a over 32-bit words). It
// only picks the chain to search: entries are compared in full.
func strokeHash(p gfx.Path, s gfx.StrokeStyle, tol float32) uint64 {
	const prime = 1099511628211
	h := uint64(14695981039346656037)
	mix := func(v uint32) { h = (h ^ uint64(v)) * prime }
	for _, v := range p.Verbs() {
		mix(uint32(v))
	}
	for _, pt := range p.Points() {
		mix(math.Float32bits(pt.X))
		mix(math.Float32bits(pt.Y))
	}
	mix(math.Float32bits(s.Width))
	mix(math.Float32bits(s.MiterLimit))
	mix(uint32(s.Join))
	mix(uint32(s.Cap))
	for _, d := range s.Dashes {
		mix(math.Float32bits(d))
	}
	mix(math.Float32bits(s.DashOffset))
	mix(math.Float32bits(tol))
	return h
}

// samePath reports whether two paths have the same verbs and the same
// points, bit for bit (-0 and +0 differ, as they may for the stroker).
// Paths that share their storage are equal without a look at it.
func samePath(a, b gfx.Path) bool {
	av, bv := a.Verbs(), b.Verbs()
	ap, bp := a.Points(), b.Points()
	if len(av) != len(bv) || len(ap) != len(bp) {
		return false
	}
	if len(av) == 0 {
		return true
	}
	if unsafe.SliceData(av) == unsafe.SliceData(bv) && unsafe.SliceData(ap) == unsafe.SliceData(bp) {
		return true
	}
	if !slices.Equal(av, bv) {
		return false
	}
	for i := range ap {
		if math.Float32bits(ap[i].X) != math.Float32bits(bp[i].X) || math.Float32bits(ap[i].Y) != math.Float32bits(bp[i].Y) {
			return false
		}
	}
	return true
}

// sameStyle reports whether two stroke styles are equal, bit for bit.
func sameStyle(a, b gfx.StrokeStyle) bool {
	f := math.Float32bits
	if f(a.Width) != f(b.Width) || f(a.MiterLimit) != f(b.MiterLimit) || a.Join != b.Join || a.Cap != b.Cap ||
		f(a.DashOffset) != f(b.DashOffset) || len(a.Dashes) != len(b.Dashes) {
		return false
	}
	for i := range a.Dashes {
		if f(a.Dashes[i]) != f(b.Dashes[i]) {
			return false
		}
	}
	return true
}
