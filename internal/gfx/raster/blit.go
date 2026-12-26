package raster

import (
	"bytes"
	"encoding/binary"
	"image"
	"math"

	"github.com/kuronosu/tela/internal/gfx"
)

// shader produces the premultiplied source colors of a paint, in device
// space. A paint is a shader returned by Renderer.shaderFor (solid colors,
// gradients and images); the blitter and the coverage producers do not
// depend on the paint.
//
// Shaders are owned by one Renderer, never shared between goroutines, and
// may keep mutable scratch state.
type shader interface {
	// shadeSpan writes the premultiplied sRGB RGBA8 colors of the device
	// pixels (x, y), (x+1, y), ..., one per 4 bytes of dst (len(dst)/4
	// pixels), each sampled at its center (x+i+0.5, y+0.5). The result must
	// depend only on the pixel coordinates, never on the span boundaries,
	// so that region rendering stays bit-identical. Colors are valid
	// premultiplied values: R, G, B <= A.
	shadeSpan(x, y int, dst []uint8)
	// opaque reports whether every color the shader produces has alpha 255,
	// which lets the blitter copy instead of blend at full coverage.
	opaque() bool
}

// solidShader paints one color. The blitter recognizes it and skips
// shadeSpan.
type solidShader struct {
	c [4]uint8 // premultiplied RGBA
}

func (s *solidShader) shadeSpan(x, y int, dst []uint8) {
	for i := 0; i+3 < len(dst); i += 4 {
		dst[i], dst[i+1], dst[i+2], dst[i+3] = s.c[0], s.c[1], s.c[2], s.c[3]
	}
}

func (s *solidShader) opaque() bool { return s.c[3] == 255 }

// premul8 returns the premultiplied 8-bit color, each channel rounded to
// nearest from the exact float value (gfx.Color.Premul8, which rounds every
// product explicitly and is therefore the same on every architecture).
func premul8(c gfx.Color) [4]uint8 {
	p := c.Premul8()
	return [4]uint8{p.R, p.G, p.B, p.A}
}

// unit8 converts a value in [0, 1] (clamped; NaN gives 0) to 8 bits,
// rounding to nearest, with the product rounded explicitly.
func unit8(v float64) uint8 {
	v = math.Floor(float64(v*255) + 0.5)
	switch {
	case !(v > 0):
		return 0
	case v >= 255:
		return 255
	}
	return uint8(v)
}

// mul8 returns round(a*b/255) exactly, for a, b in 0..255.
func mul8(a, b uint8) uint8 {
	t := uint32(a)*uint32(b) + 128
	return uint8((t + t>>8) >> 8)
}

// clipMask is an 8-bit coverage mask of the active clip, in device pixels.
// A pixel's drawing coverage is multiplied by the mask value. Masks are
// computed from the clip geometry and the absolute pixel coordinates only,
// so a region render sees exactly the values of a full render.
type clipMask struct {
	data   []uint8 // nil: no mask (everything inside the blitter clip is in)
	stride int
	rect   image.Rectangle // the pixels data covers
	// inner is a rectangle where the mask is known to be 255 everywhere,
	// so spans inside it skip the multiplication; data holds nothing valid
	// there (split). It may be empty.
	inner image.Rectangle
}

func (m *clipMask) row(y, x, n int) []uint8 {
	i := (y-m.rect.Min.Y)*m.stride + x - m.rect.Min.X
	return m.data[i : i+n : i+n]
}

// split returns the part [lo, hi) of the n pixels of row y starting at x
// that lies in m.inner, where the coverage is 255 and data must not be
// read; lo = hi = n when there is none.
func (m *clipMask) split(y, x, n int) (lo, hi int) {
	in := &m.inner
	if y < in.Min.Y || y >= in.Max.Y || x >= in.Max.X || x+n <= in.Min.X {
		return n, n
	}
	return max(in.Min.X-x, 0), min(in.Max.X-x, n)
}

// blitter composites shaded, coverage-weighted spans onto a surface with
// source-over. Coverage producers (rect, rrect and path fills) call run and
// mask with spans that they have already clipped to clip.
//
// The surface is the destination image or an offscreen layer (another
// pix/stride/origin). When a clip mask is active (cm.data != nil), the
// coverage is multiplied by it. In mask mode (toMask), the coverage is not
// composited at all: it is written, multiplied by the active clip mask, into
// the 8-bit buffer a8 (this is how clip masks are rasterized with the same
// coverage producers).
type blitter struct {
	pix    []uint8
	stride int
	origin image.Point     // device coordinates of pix[0]
	clip   image.Rectangle // device pixels that may be written

	cm clipMask // active clip mask

	toMask   bool
	a8       []uint8
	a8Stride int
	a8Origin image.Point
	a8Inner  image.Rectangle // left out: the inner of the mask in a8

	sh       shader
	solid    *solidShader // sh, when it is a solid color
	surf     *surfShader  // sh, when it is a buffer of pixels
	scratch  []uint8      // shadeSpan output for non-solid shaders
	cmBuf    []uint8      // coverage times clip mask
	blendBuf []uint8      // blended layer row before the clip interpolates it

	// Cached lookup tables of blendLUT.
	lut      [4][256]uint8
	lutColor [4]uint8
	lutCov   uint8
	lutValid bool
}

func (b *blitter) offset(x, y int) int {
	return (y-b.origin.Y)*b.stride + (x-b.origin.X)*4
}

// setShader selects the paint for the following spans.
func (b *blitter) setShader(sh shader) {
	b.sh = sh
	b.solid, _ = sh.(*solidShader)
	b.surf, _ = sh.(*surfShader)
}

// masked returns the coverage cov (or the per-pixel coverages cv, if not
// nil) multiplied by the clip mask, for n pixels of row y starting at x,
// outside the mask's inner rectangle.
func (b *blitter) masked(y, x, n int, cov uint8, cv []uint8) []uint8 {
	m := b.cm.row(y, x, n)
	if cv == nil && cov == 255 {
		return m
	}
	out := grow(&b.cmBuf, n)
	if cv == nil {
		scaleCov(out, m, cov)
	} else {
		mulCov(out, cv, m)
	}
	return out
}

// run composites n pixels of row y starting at x, all with coverage cov.
func (b *blitter) run(y, x, n int, cov uint8) {
	if cov == 0 || n <= 0 {
		return
	}
	if b.toMask {
		if in := &b.a8Inner; cov == 255 && y >= in.Min.Y && y < in.Max.Y && x < in.Max.X && x+n > in.Min.X {
			b.maskWrite(y, x, in.Min.X-x, cov, nil)
			b.maskWrite(y, in.Max.X, x+n-in.Max.X, cov, nil)
			return
		}
		b.maskWrite(y, x, n, cov, nil)
		return
	}
	if b.cm.data != nil {
		lo, hi := b.cm.split(y, x, n)
		if lo > 0 {
			b.blend(y, x, b.masked(y, x, lo, cov, nil))
		}
		if lo < hi {
			b.runDirect(y, x+lo, hi-lo, cov)
		}
		if hi < n {
			b.blend(y, x+hi, b.masked(y, x+hi, n-hi, cov, nil))
		}
		return
	}
	b.runDirect(y, x, n, cov)
}

// mask composites len(mask) pixels of row y starting at x, pixel i with
// coverage mask[i].
func (b *blitter) mask(y, x int, mask []uint8) {
	n := len(mask)
	if n == 0 {
		return
	}
	if b.toMask {
		b.maskWrite(y, x, n, 0, mask)
		return
	}
	if b.cm.data != nil {
		lo, hi := b.cm.split(y, x, n)
		if lo > 0 {
			b.blend(y, x, b.masked(y, x, lo, 0, mask[:lo]))
		}
		if lo < hi {
			b.blend(y, x+lo, mask[lo:hi])
		}
		if hi < n {
			b.blend(y, x+hi, b.masked(y, x+hi, n-hi, 0, mask[hi:]))
		}
		return
	}
	b.blend(y, x, mask)
}

// maskWrite stores coverage (cov, or cv if not nil) multiplied by the active
// clip mask into the mask being rasterized.
func (b *blitter) maskWrite(y, x, n int, cov uint8, cv []uint8) {
	if n <= 0 {
		return
	}
	i := (y-b.a8Origin.Y)*b.a8Stride + x - b.a8Origin.X
	dst := b.a8[i : i+n : i+n]
	if b.cm.data != nil {
		lo, hi := b.cm.split(y, x, n)
		if hi < n {
			copy(dst[hi:], b.masked(y, x+hi, n-hi, cov, tail(cv, hi)))
		}
		if lo > 0 {
			copy(dst[:lo], b.masked(y, x, lo, cov, head(cv, lo)))
		}
		if dst = dst[lo:hi]; len(dst) == 0 {
			return
		}
		cv = tail(cv, lo)
	}
	if cv != nil {
		copy(dst, cv)
		return
	}
	fillCov(dst, cov)
}

// head and tail are s[:i] and s[i:] of a slice that may be nil.
func head(s []uint8, i int) []uint8 {
	if s == nil {
		return nil
	}
	return s[:i]
}

func tail(s []uint8, i int) []uint8 {
	if s == nil {
		return nil
	}
	return s[i:]
}

// fillCov sets every byte of dst to cov.
func fillCov(dst []uint8, cov uint8) {
	if len(dst) < 8 {
		for i := range dst {
			dst[i] = cov
		}
		return
	}
	fillWords(dst, uint64(cov)*0x0101010101010101)
}

// runDirect composites a run without the clip mask.
func (b *blitter) runDirect(y, x, n int, cov uint8) {
	if n <= 0 {
		return
	}
	row := b.pix[b.offset(x, y):]
	row = row[:4*n]
	if s := b.solid; s != nil {
		if cov == 255 && s.c[3] == 255 {
			fillColor(row, s.c)
			return
		}
		b.blendColor(row, s.c, cov)
		return
	}
	if cov == 255 && b.sh.opaque() {
		b.sh.shadeSpan(x, y, row)
		return
	}
	blendPixels(row, b.shade(x, y, n), cov, nil)
}

// fillColor sets every pixel of row to c.
func fillColor(row []uint8, c [4]uint8) {
	if len(row) < 8 {
		if len(row) >= 4 {
			row[0], row[1], row[2], row[3] = c[0], c[1], c[2], c[3]
		}
		return
	}
	v := uint64(binary.LittleEndian.Uint32(c[:]))
	fillWords(row, v|v<<32)
}

// fillWords fills dst, 8 bytes or more, with the bytes of v, the first and
// the last four alike: dst holds whole pixels, or equal bytes.
func fillWords(dst []uint8, v uint64) {
	n := len(dst)
	i := 0
	for ; i+8 <= min(n, 64); i += 8 {
		binary.LittleEndian.PutUint64(dst[i:], v)
	}
	if i == 64 {
		for ; i < n; i *= 2 {
			copy(dst[i:], dst[:i])
		}
		return
	}
	binary.LittleEndian.PutUint64(dst[n-8:], v)
}

// blend composites len(mask) pixels of row y starting at x, pixel i with
// coverage mask[i], without the clip mask.
func (b *blitter) blend(y, x int, mask []uint8) {
	if len(mask) == 0 {
		return
	}
	row := b.pix[b.offset(x, y):]
	row = row[:4*len(mask)]
	if s := b.solid; s != nil {
		blendSolid(row, s.c, mask)
		return
	}
	blendPixels(row, b.shade(x, y, len(mask)), 255, mask)
}

// composite blends n premultiplied source pixels (src, 4 bytes each) onto
// row y starting at x with coverage op, multiplied by the clip mask. It is
// how a layer is composited at PopLayer.
func (b *blitter) composite(y, x int, src []uint8, op uint8) {
	n := len(src) / 4
	if b.cm.data == nil {
		b.compositeRow(y, x, src, op, nil)
		return
	}
	lo, hi := b.cm.split(y, x, n)
	if lo > 0 {
		b.compositeRow(y, x, src[:4*lo], op, b.cm.row(y, x, lo))
	}
	if lo < hi {
		b.compositeRow(y, x+lo, src[4*lo:4*hi], op, nil)
	}
	if hi < n {
		b.compositeRow(y, x+hi, src[4*hi:], op, b.cm.row(y, x+hi, n-hi))
	}
}

// compositeRow is composite with the clip mask m of the pixels (nil for
// none).
func (b *blitter) compositeRow(y, x int, src []uint8, op uint8, m []uint8) {
	n := len(src) / 4
	row := b.pix[b.offset(x, y):]
	row = row[: 4*n : 4*n]
	if m == nil {
		// Runs of one color (the background of a dialog that fades) are
		// blended as a fill's are: the same bits, some four times sooner.
		from := 0
		for i := 0; i+flatRun <= n; i += flatRun {
			if !flat(src[4*i : 4*(i+flatRun)]) {
				continue
			}
			j := i + flatRun
			for j+flatRun <= n && flat(src[4*(j-1):4*(j+flatRun)]) {
				j += flatRun
			}
			blendPixels(row[4*from:4*i], src[4*from:4*i], op, nil)
			if c := [4]uint8(src[4*i:]); c[3] == 255 && op == 255 {
				fillColor(row[4*i:4*j], c)
			} else if c[3] != 0 {
				b.blendColor(row[4*i:4*j], c, op)
			}
			from, i = j, j-flatRun
		}
		row, src = row[4*from:], src[4*from:]
	}
	blendPixels(row, src, op, m)
}

// flatRun is the length of the runs of equal pixels that compositeRow
// looks for: some of them pay for the tables of blendColor.
const flatRun = 128

// flat reports whether the pixels of p, at least one, are all equal.
func flat(p []uint8) bool { return bytes.Equal(p[4:], p[:len(p)-4]) }

// shade returns the shader's colors of n pixels, to be read only: in the
// scratch buffer, or where they are.
func (b *blitter) shade(x, y, n int) []uint8 {
	if b.surf != nil {
		return b.surf.span(x, y, n)
	}
	if cap(b.scratch) < 4*n {
		b.scratch = make([]uint8, 4*n)
	}
	s := b.scratch[:4*n]
	b.sh.shadeSpan(x, y, s)
	return s
}

// Clear sets every pixel of dst inside r to the color c (premultiplied),
// replacing what was there. An empty r means all of dst.
func Clear(dst *image.RGBA, r image.Rectangle, c gfx.Color) {
	if r.Empty() {
		r = dst.Rect
	}
	r = r.Intersect(dst.Rect)
	if r.Empty() {
		return
	}
	p := premul8(c)
	for y := r.Min.Y; y < r.Max.Y; y++ {
		i := dst.PixOffset(r.Min.X, y)
		fillColor(dst.Pix[i:i+4*r.Dx()], p)
	}
}
