package gpu

import (
	"image"
	"math"
	"slices"

	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/gfx/raster"
)

// Images: DrawImage, with the geometry of raster/image.go. The covered
// area is the destination rectangle, a shape like any fill; the paint maps
// each pixel center to image coordinates with an affine function and the
// shader samples the image's texture as the rasterizer samples its pixels:
// the nearest pixel, or the four around the point with weights quantized
// to 1/256, clamped to the source rectangle.
//
// An image has a texture of its own on the device, named by its ID (a mip
// level is an image with its own ID, chosen by whoever draws, or for an image
// pattern, which is a paint, by patternPaint). The texture
// is created by the first frame that draws the image and released when no
// frame has drawn it for a while, when the textures exceed their budget
// and it is the one unused for longest, or when a frame draws a later image
// of the same stream. The memory of an imported buffer is a texture already
// (import.go).
//
// An image larger than the device's textures is drawn in blocks of pixels,
// each from a texture that holds a tile of it (drawTiles).

// drawImage encodes a DrawImage.
func (e *Encoder) drawImage(c gfx.DrawImage) {
	img := c.Image
	var pic *poolTarget
	if p := raster.PictureOf(img); p != nil {
		// Its missing tiles are passes of their own, before this one goes on.
		if pic = e.pictureTarget(p); pic == nil {
			e.unsupported("DrawImage (a picture larger than the device's textures)")
			return
		}
	}
	st := e.top()
	src := c.Src.Intersect(img.Bounds())
	if src.Empty() {
		return
	}
	inv, ok := invert(&st.ctm)
	if !ok {
		return
	}
	// Src -> Dst scale factors, and the part of Dst that shows src.
	ku := float64(c.Src.Width()) / float64(c.Dst.Width())
	kv := float64(c.Src.Height()) / float64(c.Dst.Height())
	dst := gfx.Rect{
		X0: float32(float64(c.Dst.X0) + (float64(src.X0)-float64(c.Src.X0))/ku),
		Y0: float32(float64(c.Dst.Y0) + (float64(src.Y0)-float64(c.Src.Y0))/kv),
		X1: float32(float64(c.Dst.X0) + (float64(src.X1)-float64(c.Src.X0))/ku),
		Y1: float32(float64(c.Dst.Y0) + (float64(src.Y1)-float64(c.Src.Y0))/kv),
	}
	if c.Src == src {
		dst = c.Dst
	}
	if dst.Empty() || !(ku > 0 && kv > 0) || math.IsInf(ku, 0) || math.IsInf(kv, 0) {
		return
	}
	sh, bounds, ok := shapeFor(&st.ctm, gfx.RRect{Rect: dst})
	if !ok || !bounds.Overlaps(st.scissor) {
		return
	}
	lim := e.res.limits.MaxTextureSize
	large := pic == nil && (img.Width() > lim || img.Height() > lim)
	if large && lim < minImageTile {
		e.unsupported("DrawImage (an image larger than the device's textures)")
		return
	}

	// u = Src.X0 + (x - Dst.X0) * ku with x the local point.
	ua, ub, uc := inv.compose(ku, 0, float64(c.Src.X0)-float64(float64(c.Dst.X0)*ku))
	va, vb, vc := inv.compose(0, kv, float64(c.Src.Y0)-float64(float64(c.Dst.Y0)*kv))
	w, h := float64(img.Width()), float64(img.Height())
	sx0, sy0, sx1, sy1 := float64(src.X0), float64(src.Y0), float64(src.X1), float64(src.Y1)

	m := imageMap{ua: ua, ub: ub, uc: uc, va: va, vb: vb, vc: vc}
	if c.Sampling == gfx.SampleNearest {
		m.kind = PaintImageNearest
		// The range of the pixel indices.
		ilo, ihi := math.Floor(sx0), min(math.Ceil(sx1)-1, w-1)
		jlo, jhi := math.Floor(sy0), min(math.Ceil(sy1)-1, h-1)
		m.ulo, m.uhi = max(min(ilo, ihi), 0), ihi
		m.vlo, m.vhi = max(min(jlo, jhi), 0), jhi
	} else {
		m.kind = PaintImageLinear
		// The range of u-0.5 and v-0.5: the pixel centers of src.
		centers := func(lo, hi, size float64) (float64, float64) {
			a, b := lo, hi-1
			if b < a { // narrower than a pixel: sample its middle
				a = (lo+hi)/2 - 0.5
				b = a
			}
			return min(max(a, 0), size-1), min(max(b, 0), size-1)
		}
		m.ulo, m.uhi = centers(sx0, sx1, w)
		m.vlo, m.vhi = centers(sy0, sy1, h)
	}
	if large {
		e.drawTiles(img, &m, &sh, st, bounds)
		return
	}
	var in instance
	quad := e.begin(&in, bounds)
	flags := m.put(&in, quad, image.Rect(0, 0, img.Width(), img.Height()))
	if pic != nil {
		e.sources = [3]Source{Source(pic.id)}
	} else if p := e.yuvOf(img); p != nil {
		putYUV(&in, p)
		flags |= FlagYUV
		e.image = e.useYUV(img, p)
	} else {
		e.image = e.useImage(img, img)
	}
	e.emitImage(&in, flags, &sh, st, quad)
	e.image, e.sources = 0, [3]Source{}
}

// imageMap maps the center of a device pixel to the coordinates of an image,
// u = ua*x + ub*y + uc and v likewise, and says how the image is sampled
// there: within the range of pixels ulo to uhi and vlo to vhi.
type imageMap struct {
	ua, ub, uc, va, vb, vc float64
	ulo, uhi, vlo, vhi     float64
	kind                   uint32
}

// put writes the paint of an instance over quad whose texture holds the
// pixels of the image in tile, and returns its flags.
func (m *imageMap) put(in *instance, quad, tile image.Rectangle) uint32 {
	// The functions of the pixel center, for centers relative to the origin.
	ox, oy := float64(quad.Min.X), float64(quad.Min.Y)
	tx, ty := float64(tile.Min.X), float64(tile.Min.Y)
	in.floats(SlotPaint, m.ua, m.ub, m.uc+float64(m.ua*ox)+float64(m.ub*oy)-tx, 0)
	in.floats(SlotPaint+1, m.va, m.vb, m.vc+float64(m.va*ox)+float64(m.vb*oy)-ty, 0)
	in.floats(SlotPaint+2,
		max(m.ulo-tx, 0), min(m.uhi-tx, float64(tile.Dx()-1)),
		max(m.vlo-ty, 0), min(m.vhi-ty, float64(tile.Dy()-1)))
	return m.kind << FlagPaintShift
}

// emitImage emits an instance that paints a DrawImage's shape over quad.
func (e *Encoder) emitImage(in *instance, flags uint32, sh *shape, st *state, quad image.Rectangle) {
	if sh.local {
		flags |= FlagShapeLocal
	}
	sh.put(in, SlotShape, float64(quad.Min.X), float64(quad.Min.Y))
	e.emitShape(in, flags, st, quad, sh.inside(), false)
}

// The tiles of an image larger than the device's textures: squares of
// maxImageTile pixels, or of the largest texture. Each has an eighth in
// common with the next one, so that whatever a small block of the screen
// samples lies in one tile.
const (
	maxImageTile = 1024
	minImageTile = 128
)

// tileID marks the IDs of the textures of tiles, which have the ID of the
// image and the number of the tile, from tileShift on.
const (
	tileID    = 1 << 61
	tileShift = 40
	imageMask = 1<<tileShift - 1
)

// drawTiles draws an image larger than the device's textures, whose shape sh
// covers bounds. The bounds are cut into blocks so small that the pixels of
// the image one shows lie in one tile, whose texture it samples. A pixel of
// the screen is in one block, and is what one texture would give. The blocks
// do not depend on the region, as begin's quads.
func (e *Encoder) drawTiles(img *gfx.Image, m *imageMap, sh *shape, st *state, bounds image.Rectangle) {
	side := min(maxImageTile, e.res.limits.MaxTextureSize)
	common := side / 8
	step := side - common
	// A block of n pixels samples within (n-1)*scale of its first one, and
	// two pixels around that on each side.
	scale := max(math.Abs(m.ua)+math.Abs(m.ub), math.Abs(m.va)+math.Abs(m.vb))
	n := 1 + int(min(float64(common-8)/scale, 1<<20))
	bounds = bounds.Intersect(e.lim)
	vis := bounds.Intersect(st.scissor)
	if vis.Empty() {
		return
	}
	type piece struct{ tile, quad image.Rectangle }
	var pieces []piece
	// tile returns the start of the tile for a block whose first coordinate
	// is u.
	tile := func(u, lo, hi float64) int {
		first := int(min(max(u-0.5, lo), hi)) - 2
		return max(first, 0) / step * step
	}
	for y := bounds.Min.Y + (vis.Min.Y-bounds.Min.Y)/n*n; y < vis.Max.Y; y += n {
		for x := bounds.Min.X + (vis.Min.X-bounds.Min.X)/n*n; x < vis.Max.X; x += n {
			quad := image.Rect(x, y, x+n, y+n).Intersect(bounds)
			// The coordinates at the block's middle, and the smallest.
			cx, cy := float64(quad.Min.X+quad.Max.X)/2, float64(quad.Min.Y+quad.Max.Y)/2
			dx, dy := float64(quad.Dx()-1)/2, float64(quad.Dy()-1)/2
			u, v := m.ua*cx+m.ub*cy+m.uc, m.va*cx+m.vb*cy+m.vc
			du, dv := math.Abs(m.ua)*dx+math.Abs(m.ub)*dy, math.Abs(m.va)*dx+math.Abs(m.vb)*dy
			tx, ty := tile(u-du, m.ulo, m.uhi), tile(v-dv, m.vlo, m.vhi)
			pieces = append(pieces, piece{image.Rect(tx, ty, min(tx+side, img.Width()), min(ty+side, img.Height())), quad})
		}
	}
	// One draw call for each tile: the blocks share no pixel.
	sortFunc(pieces, func(a, b *piece) bool {
		return a.tile.Min.Y < b.tile.Min.Y || a.tile.Min.Y == b.tile.Min.Y && a.tile.Min.X < b.tile.Min.X
	})
	cols := (img.Width() + step - 1) / step
	for _, p := range pieces {
		var in instance
		quad := e.begin(&in, p.quad)
		flags := m.put(&in, quad, p.tile)
		e.image = e.useTile(img, p.tile, p.tile.Min.Y/step*cols+p.tile.Min.X/step)
		e.emitImage(&in, flags, sh, st, quad)
	}
	e.image = 0
}

// useTile is useImage for tile n of img, its pixels in r.
func (e *Encoder) useTile(img *gfx.Image, r image.Rectangle, n int) uint64 {
	res := e.res
	id := img.ID() | tileID | uint64(n)<<tileShift
	if im := res.images[id]; im != nil {
		im.used = res.frame
		return id
	}
	pix := make([]byte, 4*r.Dx()*r.Dy())
	src, stride := img.Pix(), img.Stride()
	for y := range r.Dy() {
		at := (r.Min.Y+y)*stride + 4*r.Min.X
		copy(pix[4*y*r.Dx():4*(y+1)*r.Dx()], src[at:])
	}
	im := &imageTex{bytes: int64(len(pix)), used: res.frame, stream: img.Stream(), tile: true}
	res.setBase(id, im, img.ID())
	e.addImage(ImageUpload{ID: id, Width: r.Dx(), Height: r.Dy(), Pix: pix}, im)
	return id
}

// useImage makes sure the device has the texture of img when the frame is
// drawn, and returns the ID batches name it by. The memory of an imported
// buffer the device samples is the texture. Any other new image is uploaded
// by the frame, gives up the textures of the images it replaces in its
// stream, and makes room in the budget by releasing the textures no frame
// used for longest.
//
// base is the image of which img is a mip level, or img itself. Whoever
// draws a DrawImage chose its level, and the list names that one; a pattern's
// is chosen here, and the list names the base (resources.markPattern). The
// levels of a frame of a stream replace those of the frames before it. Those
// of an imported buffer are computed on the CPU, as the rasterizer's are,
// from pixels that are read back.
func (e *Encoder) useImage(img, base *gfx.Image) uint64 {
	r := e.res
	f := &e.frame
	from := e.imported(img)
	if from != nil && !from.copied {
		if !slices.Contains(f.Imports, from) {
			f.Imports = append(f.Imports, from)
		}
		return from.id
	}
	id := img.ID()
	if im := r.images[id]; im != nil {
		im.used = r.frame
		if base != img && im.base == 0 { // so far drawn by a DrawImage
			r.setBase(id, im, base.ID())
		}
		return id
	}
	up := ImageUpload{ID: id, Width: img.Width(), Height: img.Height(), From: from}
	im := &imageTex{bytes: 4 * int64(img.Width()) * int64(img.Height()), used: r.frame, stream: base.Stream()}
	if from != nil {
		im.stream = from.stream
	} else {
		up.Pix = img.Pix()
	}
	if base != img {
		if m := e.imported(base); m != nil {
			im.stream = m.stream
		}
		r.setBase(id, im, base.ID())
	}
	e.addImage(up, im)
	return id
}

// addImage records the texture of a new image, im, which the frame uploads
// with up, and gives up those it replaces or that no longer fit the budget.
func (e *Encoder) addImage(up ImageUpload, im *imageTex) {
	r := e.res
	f := &e.frame
	id := up.ID
	r.images[id] = im
	r.imageBytes += im.bytes
	if i := slices.Index(f.Releases, id); i >= 0 {
		// Given up, and drawn again before the device was told: it still
		// has the texture.
		f.Releases = slices.Delete(f.Releases, i, i+1)
	} else {
		f.Images = append(f.Images, up)
	}
	if im.stream != 0 {
		// The frames of the stream before this one are not drawn again: a
		// stream holds one texture, not those of a second of frames. (The
		// textures of a frame's planes and tiles have the image's ID and
		// bits above it.)
		for k, o := range r.images {
			if o.stream == im.stream && k&imageMask < id&imageMask && o.used != r.frame {
				e.giveUp(k, o)
			}
		}
	}
	for r.imageBytes > r.limits.ImageBytes {
		var old *imageTex
		var oldID uint64
		for k, o := range r.images {
			if o.used != r.frame && (old == nil || o.used < old.used) {
				old, oldID = o, k
			}
		}
		if old == nil {
			break // the frame draws them all
		}
		e.giveUp(oldID, old)
	}
}

// giveUp releases the texture of an image that the frame being encoded has
// not drawn: the device may destroy it with this frame, unless the frame
// draws it yet (useImage).
func (e *Encoder) giveUp(id uint64, im *imageTex) {
	r := e.res
	r.releaseImage(id, im)
	e.frame.Releases = append(e.frame.Releases, id)
	r.released = r.released[:len(r.released)-1]
}
