package gpu

import (
	"image"

	"github.com/kuronosu/tela/internal/gfx"
)

// Results of layers of filter graphs, kept between frames.
//
// The rasterizer evaluates a layer of filter graphs (drawGraph), and the
// result is drawn as an image. What it renders is a function of the
// layer's content (the commands after its PushLayer, before its PopLayer,
// with its filters), of the transform at PushLayer and of the destination
// of the render (the clips around the layer, in the target, where the
// rasterizer cuts the filter regions): its pixels do not depend on the
// region rendered. So the image a frame drew is drawn again when a later
// frame has a layer with the same three, and covers the pixels it
// composites: nothing is rasterized and nothing uploaded. Lists are
// immutable and share their values, so comparing the content is comparing
// the commands with gfx.Equal (the graphs by identity), most of which
// share their slices.
//
// A frame that renders a layer again renders all the pixels it can
// composite (the clips, without the region), so that the damage of later
// frames finds them. An entry that a frame does not find is replaced by
// the next layer of the same graph that misses (an animation keeps one
// entry and one texture: a stream per entry). Entries hold at most
// graphCacheTargets targets' worth of pixels, the least recently used are
// dropped to make room, and an entry no frame used for idleFrames frames
// is dropped (resources.endFrame); Rest keeps them, and their textures.

// graphCacheTargets bounds the pixels of the entries, in targets.
const graphCacheTargets = 2

// graphCacheStream is where the streams of the entries start, above those
// of the images rendered for one frame (graphStream).
const graphCacheStream = graphStream | 1<<62

// graphEntry is the result of a layer of filter graphs.
type graphEntry struct {
	filters []gfx.Filter
	content []gfx.Command
	ctm     gfx.Affine
	dst     image.Rectangle // the rasterizer's destination
	rect    image.Rectangle // the pixels of img
	img     *gfx.Image
	stream  uint64
	used    uint64
	idle    uint16
}

func (en *graphEntry) bytes() int64 { return 4 * int64(en.rect.Dx()) * int64(en.rect.Dy()) }

// graphCache holds the entries by the layer's first graph.
type graphCache struct {
	byGraph map[*gfx.FilterGraph][]*graphEntry
	bytes   int64
	streams uint64
	// Hits and Stores count the layers drawn from an entry and the
	// entries made (tests).
	hits, stores int
}

// matches reports whether en holds the result of the layer of the
// PushLayer c at index i of dl drawn under ctm into dst.
func (en *graphEntry) matches(dl *gfx.DisplayList, i int, c *gfx.PushLayer, ctm *gfx.Affine, dst image.Rectangle) bool {
	end := dl.Match(i)
	if en.ctm != *ctm || en.dst != dst || len(en.content) != end-i-1 || !sameFilters(en.filters, c.Filters) {
		return false
	}
	for k := i + 1; k < end; k++ {
		if !gfx.Equal(en.content[k-i-1], dl.At(k)) {
			return false
		}
	}
	return true
}

func sameFilters(a, b []gfx.Filter) bool {
	if len(a) != len(b) {
		return false
	}
	for k := range a {
		if a[k] != b[k] {
			return false
		}
	}
	return true
}

// find returns the entry that holds the pixels comp of the layer, or nil.
func (g *graphCache) find(dl *gfx.DisplayList, i int, c *gfx.PushLayer, ctm *gfx.Affine, dst, comp image.Rectangle) *graphEntry {
	for _, en := range g.byGraph[c.Filters[0].(*gfx.FilterGraph)] {
		if comp.In(en.rect) && en.matches(dl, i, c, ctm, dst) {
			return en
		}
	}
	return nil
}

// store keeps img, the result of the layer over rect, and returns its
// entry, or nil when the entries the frame uses fill the budget (bytes).
// It replaces an entry of the same graph that the frame has not used, or
// drops the least recently used entries to make room. newImage makes the
// image of the entry's stream.
func (g *graphCache) store(r *resources, dl *gfx.DisplayList, i int, c *gfx.PushLayer, ctm *gfx.Affine, dst, rect image.Rectangle, budget int64,
	newImage func(stream uint64) *gfx.Image) *graphEntry {
	if g.byGraph == nil {
		g.byGraph = map[*gfx.FilterGraph][]*graphEntry{}
	}
	key := c.Filters[0].(*gfx.FilterGraph)
	var en *graphEntry
	for _, o := range g.byGraph[key] {
		if o.used != r.frame {
			en = o // replaced: its stream gives its texture to the new image
			break
		}
	}
	need := 4 * int64(rect.Dx()) * int64(rect.Dy())
	if en != nil {
		g.bytes -= en.bytes()
		en.rect = image.Rectangle{}
	}
	for g.bytes+need > budget {
		var old *graphEntry
		for _, list := range g.byGraph {
			for _, o := range list {
				if o != en && o.used != r.frame && (old == nil || o.used < old.used) {
					old = o
				}
			}
		}
		if old == nil {
			break
		}
		g.drop(r, old)
	}
	if g.bytes+need > budget {
		if en != nil {
			g.drop(r, en)
		}
		return nil
	}
	if en == nil {
		g.streams++
		en = &graphEntry{stream: graphCacheStream + g.streams}
		g.byGraph[key] = append(g.byGraph[key], en)
	}
	end := dl.Match(i)
	en.filters = append(en.filters[:0], c.Filters...)
	en.content = en.content[:0]
	for k := i + 1; k < end; k++ {
		en.content = append(en.content, dl.At(k))
	}
	en.ctm, en.dst, en.rect, en.used, en.idle = *ctm, dst, rect, r.frame, 0
	en.img = newImage(en.stream)
	g.bytes += need
	g.stores++
	return en
}

// drop removes an entry; the texture of its image goes with it unless a
// frame draws it yet.
func (g *graphCache) drop(r *resources, en *graphEntry) {
	if en.img != nil {
		if im := r.images[en.img.ID()]; im != nil && im.used != r.frame {
			r.releaseImage(en.img.ID(), im)
		}
	}
	g.bytes -= en.bytes()
	key := en.filters[0].(*gfx.FilterGraph)
	list := g.byGraph[key]
	for k, o := range list {
		if o == en {
			list = append(list[:k], list[k+1:]...)
			break
		}
	}
	clear(list[len(list):cap(list)])
	if len(list) == 0 {
		delete(g.byGraph, key)
	} else {
		g.byGraph[key] = list
	}
	*en = graphEntry{}
}

// endFrame drops the entries no frame used for idleFrames frames.
func (g *graphCache) endFrame(r *resources, mark uint64) {
	var old []*graphEntry
	for _, list := range g.byGraph {
		for _, en := range list {
			if en.used > mark {
				en.idle = 0
			} else if en.idle++; en.idle > idleFrames {
				old = append(old, en)
			}
		}
	}
	for _, en := range old {
		g.drop(r, en)
	}
}

// markImages marks the images of the entries as used by the frame being
// encoded (Rest keeps them).
func (g *graphCache) markImages(r *resources) {
	for _, list := range g.byGraph {
		for _, en := range list {
			r.markImage(en.img.ID())
		}
	}
}
