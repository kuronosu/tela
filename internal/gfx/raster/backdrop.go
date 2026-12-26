package raster

import (
	"image"
	"math"
	"slices"

	"github.com/kuronosu/tela/internal/gfx"
)

// Backdrop filters (CSS backdrop-filter).
//
// A BackdropFilter reads the pixels already painted on the current surface
// (the destination image, or the buffer of the innermost layer: a layer is a
// backdrop root) inside the device bounds of its shape, extends them beyond
// those bounds by mirroring them (Skia's kMirror: the pixel at -1 repeats
// the pixel at 0) as far as the filters reach, runs the filters, and paints
// the result over the surface through the shape (anti-aliased, through the
// active clip) with source-over. This is what Chromium does: its backdrop
// blur never pulls in colors from outside the element, and its edges
// mirror the inside (measured with Chromium 152: a box whose left edge sits
// on a red/blue boundary stays pure blue at its first column).
//
// The filters therefore read every pixel of the shape's bounds, which can
// lie outside the region being rendered. Render renders lists with
// backdrop filters that reach beyond a pixel (DisplayList.BackdropReach > 0)
// on one goroutine and over the whole destination, so that region and band
// rendering keep giving the pixels of a full render (see Renderer.Render).

// surfShader paints the pixels of a premultiplied buffer that covers rect
// in device space: the filtered backdrop.
type surfShader struct {
	pix  []uint8
	rect image.Rectangle
}

func (s *surfShader) shadeSpan(x, y int, dst []uint8) { copy(dst, s.span(x, y, len(dst)/4)) }

// span returns the n pixels of row y starting at x.
func (s *surfShader) span(x, y, n int) []uint8 {
	i := 4 * ((y-s.rect.Min.Y)*s.rect.Dx() + x - s.rect.Min.X)
	return s.pix[i : i+4*n]
}

func (s *surfShader) opaque() bool { return false }

// backdropFilter executes the BackdropFilter command c at index i of the
// list.
func (r *Renderer) backdropFilter(i int, c gfx.BackdropFilter) {
	b := &r.blit
	op := unit8(float64(c.Opacity))
	in := r.backdropBounds(c.Shape.Rect).Intersect(r.surfBounds)
	if op == 0 || in.Empty() || !in.Overlaps(b.clip) {
		return
	}
	first := len(r.dfs)
	r.prepareFilters(c.Filters)
	fs := r.dfs[first:]
	defer func() {
		clear(fs)
		r.dfs = r.dfs[:first]
	}()
	spread := false
	for k := range fs {
		x, y := fs[k].reach()
		spread = spread || x > 0 || y > 0
	}
	if !spread {
		// Per-pixel filters only: read the pixels this render draws and no
		// others. Bands rendered in parallel (BackdropReach is 0) must not
		// read rows that other bands are writing.
		if in = in.Intersect(b.clip); in.Empty() {
			return
		}
	}
	out := in.Intersect(b.clip)
	if out.Empty() {
		return
	}
	var e *bdEntry
	var k int
	var full, keep image.Rectangle
	if bc := r.bdc; bc != nil && r.dl == bc.dl {
		e, k = bc.entry(i)
		full = r.backdropBounds(c.Shape.Rect).Intersect(bc.full)
		if pix, rect, ok := e.lookup(c, r.dl.BoundsAt(i), r.ctm, full, bc.need(k, out)); ok {
			// Only the pixels of out that the cache holds: the others are
			// not needed (BackdropCache.plan).
			bc.hits++
			r.drawBackdrop(c.Shape, pix, rect, out.Intersect(rect), op)
			return
		}
		keep = bc.keep(k, in)
		w := out.Union(keep)
		bc.computed += w.Dx() * w.Dy()
	}
	buf, win, _ := r.filterBackdrop(b, in, out.Union(keep), fs)
	r.drawBackdrop(c.Shape, buf, win, out, op)
	if e != nil {
		r.bdc.store(e, k, c, r.ctm, full, keep, buf, win)
	}
	r.putBuf(buf)
}

// filterBackdrop reads the pixels of the surface of b that the filters fs
// (with total reach rx, ry) read to compute their output over out, a part
// of in, the device bounds of the shape: only the pixels drawn are
// computed, each from the pixels within the filters' reach of it, mirrored
// at the edges of in (a mirrored pixel lies within the reach too), so the
// filters run over win, out grown by the reach. It returns the filtered
// window (a buffer from getBuf), win and out.
func (r *Renderer) filterBackdrop(b *blitter, in, out image.Rectangle, fs []devFilter) ([]uint8, image.Rectangle, image.Rectangle) {
	var rx, ry int
	for k := range fs {
		x, y := fs[k].reach()
		rx, ry = rx+x, ry+y
	}
	ext := image.Rect(in.Min.X-rx, in.Min.Y-ry, in.Max.X+rx, in.Max.Y+ry)
	win := image.Rect(out.Min.X-rx, out.Min.Y-ry, out.Max.X+rx, out.Max.Y+ry).Intersect(ext)
	w, h := win.Dx(), win.Dy()
	buf, _ := r.takeBuf(4 * w * h) // every pixel is written below
	iw, ih := in.Dx(), in.Dy()
	r.blurS.par.run(&r.blurS, h, rowGrain, func(_ *blurScratch, lo, hi int) {
		for y := lo; y < hi; y++ {
			sy := in.Min.Y + mirror(win.Min.Y+y-in.Min.Y, ih)
			src := b.pix[b.offset(in.Min.X, sy):]
			mirrorRow(buf[4*y*w:4*(y+1)*w], src[:4*iw], win.Min.X-in.Min.X)
		}
	})
	r.applyFiltersOut(buf, win, fs, out, 0)
	return buf, win, out
}

// mirrorRow sets the pixels of dst to those of src, a row of n pixels, from
// index i on, reflected beyond its ends as mirror does: pieces of src
// forwards and backwards.
func mirrorRow(dst, src []uint8, i int) {
	n := len(src) / 4
	for len(dst) > 0 {
		p := i % (2 * n)
		if p < 0 {
			p += 2 * n
		}
		var k int // the pixels of the piece
		if p < n {
			k = copy(dst, src[4*p:]) / 4
		} else {
			k = min(2*n-p, len(dst)/4)
			e := 2*n - p // the piece ends before pixel e of src
			reversePixels(dst[:4*k], src[4*(e-k):4*e])
		}
		dst, i = dst[4*k:], i+k
	}
}

// drawBackdrop paints a filtered backdrop, buf over win, through the
// shape, inside out, at opacity op (0-255).
func (r *Renderer) drawBackdrop(shape gfx.RRect, buf []uint8, win, out image.Rectangle, op uint8) {
	b := &r.blit
	saved := b.clip
	if b.clip = b.clip.Intersect(out); !b.clip.Empty() && op > 0 {
		sh := surfShader{pix: buf, rect: win}
		if op == 255 {
			b.setShader(&sh)
		} else {
			b.setShader(&fadedShader{surf: sh, op: op})
		}
		r.coverRRect(shape)
	}
	b.clip = saved
	b.sh, b.solid, b.surf = nil, nil, nil
}

// fadedShader is a surfShader whose colors are multiplied by an opacity:
// the filtered backdrop of a BackdropFilter with an Opacity below 1. It
// scales the shaded span, so buf, which the bands of a phased render
// share, is only read.
type fadedShader struct {
	surf surfShader
	op   uint8
}

func (s *fadedShader) shadeSpan(x, y int, dst []uint8) {
	s.surf.shadeSpan(x, y, dst)
	for i := range dst {
		dst[i] = mul8(dst[i], s.op)
	}
}

func (s *fadedShader) opaque() bool { return false }

// backdropBounds returns the device pixels that hold a local rectangle
// under the current transform: the pixels its bounding box touches,
// without the margin of pixelBounds.
func (r *Renderer) backdropBounds(rect gfx.Rect) image.Rectangle {
	return shapeBounds(&r.ctm, rect)
}

// shapeBounds is backdropBounds under the transform m.
func shapeBounds(m *gfx.Affine, rect gfx.Rect) image.Rectangle {
	x0, y0 := math.Inf(1), math.Inf(1)
	x1, y1 := math.Inf(-1), math.Inf(-1)
	for _, p := range [4]gfx.Point{{X: rect.X0, Y: rect.Y0}, {X: rect.X1, Y: rect.Y0}, {X: rect.X1, Y: rect.Y1}, {X: rect.X0, Y: rect.Y1}} {
		x, y := apply(m, p)
		x0, y0, x1, y1 = min(x0, x), min(y0, y), max(x1, x), max(y1, y)
	}
	if !(x0 <= x1 && y0 <= y1) {
		return image.Rectangle{}
	}
	return image.Rect(int(math.Floor(clampLim(x0))), int(math.Floor(clampLim(y0))),
		int(math.Ceil(clampLim(x1))), int(math.Ceil(clampLim(y1))))
}

// mirror maps an index to [0, n) by reflecting at the ends with the edge
// pixel repeated (-1 -> 0, n -> n-1), any number of times.
func mirror(i, n int) int {
	p := 2 * n
	i %= p
	if i < 0 {
		i += p
	}
	if i >= n {
		i = p - 1 - i
	}
	return i
}

// copyRect copies the pixels of rect from src to dst (rect lies inside
// both).
func copyRect(dst, src *image.RGBA, rect image.Rectangle) {
	n := 4 * rect.Dx()
	for y := rect.Min.Y; y < rect.Max.Y; y++ {
		copy(dst.Pix[dst.PixOffset(rect.Min.X, y):][:n], src.Pix[src.PixOffset(rect.Min.X, y):][:n])
	}
}

// BackdropRegion returns the device pixels that a render of region (a
// rectangle inside bounds, the destination's pixels) must cover so that
// its backdrop filters read only pixels the same render paints: region
// grown by what every backdrop filter that spreads pixels (a blur, a drop
// shadow) reads to compute its output inside the grown region, the pixels
// of its read bounds within its reach of that output (BackdropReadRegion),
// from the last filter to the first, clipped to bounds. The pixels of the
// region rendered with Options.Region on the grown region are those of a
// full render (the grown region's other pixels need not be), and rendering
// it costs its area instead of the whole frame.
//
// A backdrop filter inside a layer with filters reads that layer's surface,
// whose extent depends on the region; when one can reach the region,
// BackdropRegion returns bounds (the whole frame), the previous behavior.
func BackdropRegion(dl *gfx.DisplayList, scale float32, region, bounds image.Rectangle) image.Rectangle {
	if scale == 0 {
		scale = 1
	}
	return backdropRegion(dl, scale, region, bounds, nil, false, 0)
}

// backdropRegion is BackdropRegion with the filters cached in c (nil:
// none; otherwise the cache of dl at scale, see BackdropCache.Region),
// for a render of the commands from index from on (Options.From): the
// backdrop filters before from are not drawn and do not grow the region.
// With record, it sets c.exact for the render of the grown region.
func backdropRegion(dl *gfx.DisplayList, scale float32, region, bounds image.Rectangle, c *BackdropCache, record bool, from int) image.Rectangle {
	region = region.Intersect(bounds)
	if record {
		c.exact = slices.Grow(c.exact[:0], len(c.idx))[:len(c.idx)]
		c.plan = slices.Grow(c.plan[:0], len(c.idx))[:len(c.idx)]
		clear(c.exact)
		clear(c.plan)
	}
	if dl == nil || dl.BackdropReach() <= 0 || region.Empty() {
		return region
	}
	// The pixels a backdrop filter reads must be exact when it reads them:
	// painted by this render, including the output of earlier backdrop
	// filters. Its own output is read only by later ones, so one pass
	// from the last filter to the first suffices. A filter found in the
	// cache is drawn from it inside the region it was checked against
	// (plan), even when an earlier filter grows the region across its
	// shape later: the render does not make exact what it reads, and its
	// output beyond that region is never presented nor read by the exact
	// output of a later filter (the region already holds what they read).
	for k := dl.NumBackdrops() - 1; k >= 0; k-- {
		i, _, reach, inFilter := dl.Backdrop(k)
		if i < from {
			break // the filters are in list order
		}
		if reach <= 0 || !BackdropReaches(dl, scale, k, region) {
			continue
		}
		if inFilter {
			return bounds
		}
		need := region
		if c != nil && c.top[k] {
			if o := devRootRect(dl.BoundsAt(i), scale).Intersect(region); c.hit(k, i, o, bounds) {
				if record {
					c.plan[k] = o
				}
				continue // drawn from the cache: it reads nothing
			}
			if e := &c.ents[k]; e.ok && e.stable {
				// Its input did not change since the previous frame:
				// compute all of its output, which the cache keeps.
				need = bounds
			}
			if record {
				// Its output is exact inside need only: what earlier
				// filters add to the region later is computed from
				// pixels the render does not make exact.
				c.exact[k] = need
			}
		}
		if rd := BackdropReadRegion(dl, scale, k, need).Intersect(bounds); !rd.Empty() {
			region = region.Union(rd)
		}
	}
	return region
}

// BackdropReaches reports whether the output of the k-th backdrop filter of
// dl, spread by the filters of the layers around it, can touch region.
func BackdropReaches(dl *gfx.DisplayList, scale float32, k int, region image.Rectangle) bool {
	i, _, _, _ := dl.Backdrop(k)
	n := deviceReach(dl.BackdropOutset(k), scale)
	return growXY(devRootRect(dl.BoundsAt(i), scale), n, n).Overlaps(region)
}

// BackdropReadRegion returns the device pixels that the k-th backdrop
// filter of dl (in list order, see gfx.DisplayList.Backdrop) reads to
// compute its output inside region: the part of its read bounds within its
// device reach of its output bounds in region. A blur or a drop shadow
// spreads a pixel no farther than the reach, and the mirrored pixels beyond
// the read bounds' edges reflect pixels within the reach too, so the output
// inside region depends on these pixels only; conversely, when pixels it
// reads change, its output changes only within the reach of them
// (BackdropOutputRegion).
func BackdropReadRegion(dl *gfx.DisplayList, scale float32, k int, region image.Rectangle) image.Rectangle {
	i, read, reach, _ := dl.Backdrop(k)
	o := devRootRect(dl.BoundsAt(i), scale).Intersect(region)
	if o.Empty() {
		return image.Rectangle{}
	}
	n := deviceReach(reach, scale)
	return growXY(o, n, n).Intersect(devRootRect(read, scale))
}

// BackdropOutputRegion returns the device pixels of the output of the k-th
// backdrop filter of dl that change when the pixels of changed that it
// reads change: its output bounds within its device reach of them.
func BackdropOutputRegion(dl *gfx.DisplayList, scale float32, k int, changed image.Rectangle) image.Rectangle {
	i, read, reach, _ := dl.Backdrop(k)
	in := devRootRect(read, scale).Intersect(changed)
	if in.Empty() {
		return image.Rectangle{}
	}
	n := deviceReach(reach, scale)
	return growXY(in, n, n).Intersect(devRootRect(dl.BoundsAt(i), scale))
}

// deviceReach returns a root-space filter reach in whole device pixels,
// with a pixel of margin for the float32 rounding of the reach: no kernel
// reads farther (newKernel keeps every kernel within the reach).
func deviceReach(reach, scale float32) int {
	if !(reach > 0) {
		return 0
	}
	return int(math.Ceil(float64(reach)*float64(scale))) + 1
}

// devRootRect returns the device pixels a root-space rectangle can touch
// at the display scale (pixelBounds' margin included).
func devRootRect(r gfx.Rect, scale float32) image.Rectangle {
	s := float64(scale)
	return pixelBounds(float64(r.X0)*s, float64(r.Y0)*s, float64(r.X1)*s, float64(r.Y1)*s)
}
