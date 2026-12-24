package gpu

import (
	"image"

	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/gfx/raster"
)

// Pictures of display lists (raster.Picture, ADR-359): images that a list
// draws. The device draws them too: the pixels of a surface's pictures are a
// target of the pool, kept while the surface is in use, into which a frame
// draws the tiles that changed before it draws with it. A quad samples it as
// it does the texture of an image.

// pictureTex is the target of a raster.PictureSurface.
type pictureTex struct {
	surf *raster.PictureSurface
	t    *poolTarget
	vers []uint64
	used uint64
	idle uint16
}

// pictureTarget returns the target that holds the picture p, whose first pixel is
// the picture's, after encoding what draws the tiles it lacks. nil when it is
// larger than the device's textures.
func (e *Encoder) pictureTarget(p *raster.Picture) *poolTarget {
	r := e.res
	id := p.Surface.ID()
	pt := r.pictures[id]
	if pt == nil {
		t, ok := e.acquireTarget(p.Rect.Size(), FormatRGBA8)
		if !ok {
			return nil
		}
		t.kept = true
		pt = &pictureTex{surf: p.Surface, t: t}
		if r.pictures == nil {
			r.pictures = map[uint64]*pictureTex{}
		}
		r.pictures[id] = pt
	}
	pt.used, pt.idle, pt.t.used = r.frame, 0, r.frame
	pass, first := e.pass, true
	pass.hasClear = false // done by the pass that ends here
	p.Stale(pt.vers, func(rect image.Rectangle, list *gfx.DisplayList) {
		first = false
		e.drawPicture(pt.t, p, rect, list)
	})
	if first {
		return pt.t
	}
	pt.vers = p.Versions(pt.vers[:0])
	r.dirty = true // the frames after this one draw with it
	e.setTarget(pass.target, pass.origin, nil)
	return pt.t
}

// drawPicture encodes the part rect of p, which list draws, into t.
func (e *Encoder) drawPicture(t *poolTarget, p *raster.Picture, rect image.Rectangle, list *gfx.DisplayList) {
	e.setTarget(t.id, p.Rect.Min, &Clear{Rect: rect, Part: true})
	if list == nil {
		return
	}
	dl, root, lim := e.dl, e.root, e.lim
	depth := len(e.stack)
	s := float64(p.Scale)
	e.dl, e.root, e.lim = list, gfx.Scale(p.Scale, p.Scale), p.Rect
	e.stack = append(e.stack, state{ctm: e.root, scissor: rect, bound: p.Rect, clip: -1, mask: -1, surf: p.Rect, layer: -1})
	list.Visit(gfx.Rect{
		X0: float32(float64(rect.Min.X-1) / s), Y0: float32(float64(rect.Min.Y-1) / s),
		X1: float32(float64(rect.Max.X+1) / s), Y1: float32(float64(rect.Max.Y+1) / s),
	}, e.visitFn)
	e.dl, e.root, e.lim = dl, root, lim
	e.stack = e.stack[:depth]
}

// dropPicture gives the target of a picture back to the pool.
func (r *resources) dropPicture(id uint64, pt *pictureTex) {
	pt.t.kept, pt.t.busy = false, false
	delete(r.pictures, id)
}

// endFramePictures drops the pictures whose surface was released, and those
// that no frame used for idleFrames frames.
func (r *resources) endFramePictures(mark uint64) {
	for id, pt := range r.pictures {
		if pt.used > mark {
			pt.idle = 0
		} else {
			pt.idle++
		}
		if pt.surf.Released() || pt.idle > idleFrames {
			r.dropPicture(id, pt)
		}
	}
}
