// Ported in part from filtra 0.1.1 (https://github.com/LaurenzV/filtra,
// crate filtra_kernels), resvg's filter engine.
// Copyright 2026 the filtra Authors. Licensed under Apache-2.0 OR MIT.
// See THIRD_PARTY.md.

package raster

import (
	"image"
	"math"
	"sync"

	"github.com/kuronosu/tela/internal/fmath"
	"github.com/kuronosu/tela/internal/gfx"
)

// The kernels of the filter primitives, on premultiplied RGBA8 planes.
// Float code is fusion-safe (ADR-041): every product that feeds a sum is
// rounded explicitly, and powers come from internal/fmath.

// roundAway rounds half away from zero (Rust's round, which filtra uses
// for offsets).
func roundAway(v float64) int {
	if !(math.Abs(v) < coordLimit) {
		if v < 0 {
			return -coordLimit
		}
		if v > 0 {
			return coordLimit
		}
		return 0
	}
	if v < 0 {
		return -int(math.Floor(-v + 0.5))
	}
	return int(math.Floor(v + 0.5))
}

// pack8 converts a value in [0, 255] (clamped) to 8 bits, rounding half
// up, as filtra's pack.
func pack8(v float64) uint8 {
	v += 0.5
	switch {
	case !(v > 0):
		return 0
	case v >= 255:
		return 255
	}
	return uint8(v)
}

// offsetPlane writes src (rectangle srect) moved by (dx, dy) over dst
// (rectangle rect).
func offsetPlane(dst []uint8, rect image.Rectangle, src []uint8, srect image.Rectangle, dx, dy int) {
	copyPlane(dst, rect, src, srect.Add(image.Pt(dx, dy)))
}

// tilePlane writes over dst (rectangle rect) the pixels of src (rectangle
// srect, transparent around it) inside cell, repeated.
func tilePlane(dst []uint8, rect image.Rectangle, src []uint8, srect, cell image.Rectangle) {
	if cell.Empty() {
		return
	}
	wrap := func(v, start, n int) int {
		m := (v - start) % n
		if m < 0 {
			m += n
		}
		return start + m
	}
	w := rect.Dx()
	for y := rect.Min.Y; y < rect.Max.Y; y++ {
		sy := wrap(y, cell.Min.Y, cell.Dy())
		if sy < srect.Min.Y || sy >= srect.Max.Y {
			continue
		}
		row := dst[4*(y-rect.Min.Y)*w : 4*(y-rect.Min.Y+1)*w]
		srow := src[4*(sy-srect.Min.Y)*srect.Dx() : 4*(sy-srect.Min.Y+1)*srect.Dx()]
		for x := rect.Min.X; x < rect.Max.X; x++ {
			sx := wrap(x, cell.Min.X, cell.Dx())
			if sx < srect.Min.X || sx >= srect.Max.X {
				continue
			}
			i, j := 4*(x-rect.Min.X), 4*(sx-srect.Min.X)
			copy(row[i:i+4], srow[j:j+4])
		}
	}
}

// mergeOver composites src over dst in place (source-over).
func mergeOver(dst, src []uint8) {
	for i := 0; i+3 < len(src); i += 4 {
		sa := uint32(src[i+3])
		if sa == 0 {
			continue
		}
		if sa == 255 {
			copy(dst[i:i+4], src[i:i+4])
			continue
		}
		k := 255 - sa
		for c := range 4 {
			dst[i+c] = src[i+c] + div255(uint32(dst[i+c])*k)
		}
	}
}

// compositePlane writes feComposite of s onto b.
func compositePlane(out, s, b []uint8, op gfx.FeComposite) {
	if op.Op == gfx.CompositeArithmetic {
		arithmeticPlane(out, s, b, op.K)
		return
	}
	for i := 0; i+3 < len(out); i += 4 {
		sa, ba := uint32(s[i+3]), uint32(b[i+3])
		for c := range 4 {
			cs, cb := uint32(s[i+c]), uint32(b[i+c])
			var v uint32
			switch op.Op {
			case gfx.CompositeIn:
				v = uint32(div255(cs * ba))
			case gfx.CompositeOut:
				v = uint32(div255(cs * (255 - ba)))
			case gfx.CompositeAtop:
				v = uint32(div255(cs*ba + cb*(255-sa)))
			case gfx.CompositeXor:
				v = uint32(div255(cs*(255-ba) + cb*(255-sa)))
			case gfx.CompositeLighter:
				v = min(cs+cb, 255)
			default:
				v = cs + uint32(div255(cb*(255-sa)))
			}
			out[i+c] = uint8(v)
		}
	}
}

// arithmeticPlane is feComposite's arithmetic operator on premultiplied
// values: k1·i1·i2 + k2·i1 + k3·i2 + k4, alpha clamped to [0, 1], colors to
// [0, alpha].
func arithmeticPlane(out, s, b []uint8, k [4]float32) {
	k1, k2, k3, k4 := float64(k[0])/255, float64(k[1]), float64(k[2]), float64(k[3])*255
	f := func(i1, i2 float64) float64 {
		return float64(float64(k1*i1)*i2) + float64(k2*i1) + float64(k3*i2) + k4
	}
	for i := 0; i+3 < len(out); i += 4 {
		a := min(max(f(float64(s[i+3]), float64(b[i+3])), 0), 255)
		for c := range 3 {
			out[i+c] = pack8(min(max(f(float64(s[i+c]), float64(b[i+c])), 0), a))
		}
		out[i+3] = pack8(a)
	}
}

// blendPlane writes feBlend of s onto b with mode.
func blendPlane(out, s, b []uint8, mode gfx.BlendMode) {
	if mode == gfx.SrcOver || mode == gfx.PlusLighter || mode > gfx.Luminosity {
		copy(out, b)
		mergeOver(out, s)
		return
	}
	blendRow(mode, out, b, s)
}

// unpremul returns the unpremultiplied channels of a pixel in [0, 1]:
// colors divided by max(alpha, 1), alpha over 255 (filtra's unpremultiply).
func unpremul(p []uint8) [4]float64 {
	a := float64(p[3])
	inv := 1 / max(a, 1)
	return [4]float64{float64(p[0]) * inv, float64(p[1]) * inv, float64(p[2]) * inv, a / 255}
}

// premulPack writes unpremultiplied values, clamped to [0, 1], as a
// premultiplied pixel.
func premulPack(o []uint8, v [4]float64) {
	a := float64(clamp01(v[3]) * 255)
	o[0] = pack8(float64(clamp01(v[0]) * a))
	o[1] = pack8(float64(clamp01(v[1]) * a))
	o[2] = pack8(float64(clamp01(v[2]) * a))
	o[3] = pack8(a)
}

// opPlane writes the bytes lo to hi, whole rows, of the result over rect of
// a primitive whose pixels depend on those of its only input, in.
func opPlane(out, in []uint8, rect image.Rectangle, lo, hi int, op gfx.FilterOp) {
	switch op := op.(type) {
	case gfx.FeColorMatrix:
		var m [20]float64
		for i, v := range op.M {
			m[i] = float64(v)
		}
		matrixPlane(out, in, lo, hi, &m)
	case gfx.FeComponentTransfer:
		transferPlane(out, in, lo, hi, &op)
	case gfx.FeConvolveMatrix:
		convolvePlane(out, in, rect, lo, hi, &op)
	}
}

// matrixPlane applies a 4x5 color matrix to the unpremultiplied colors of
// the bytes lo to hi of in; out may be in.
func matrixPlane(out, in []uint8, lo, hi int, m *[20]float64) {
	var last, res [4]uint8
	valid := false
	for i := lo; i < hi; i += 4 {
		p := [4]uint8{in[i], in[i+1], in[i+2], in[i+3]}
		if valid && p == last {
			copy(out[i:i+4], res[:])
			continue
		}
		c := unpremul(p[:])
		var v [4]float64
		for row := range 4 {
			k := m[row*5 : row*5+5 : row*5+5]
			v[row] = float64(k[0]*c[0]) + float64(k[1]*c[1]) + float64(k[2]*c[2]) + float64(k[3]*c[3]) + k[4]
		}
		premulPack(res[:], v)
		copy(out[i:i+4], res[:])
		last, valid = p, true
	}
}

// transferRegions returns a feComponentTransfer function as the values at
// the start and end of equal regions of [0, 1] (filtra's regions).
func transferRegions(f *gfx.TransferFunc) [][2]float64 {
	switch f.Kind {
	case gfx.TransferTable:
		switch len(f.Values) {
		case 0:
			return [][2]float64{{0, 1}}
		case 1:
			v := float64(f.Values[0])
			return [][2]float64{{v, v}}
		}
		out := make([][2]float64, len(f.Values)-1)
		for i := range out {
			out[i] = [2]float64{float64(f.Values[i]), float64(f.Values[i+1])}
		}
		return out
	case gfx.TransferDiscrete:
		if len(f.Values) == 0 {
			return [][2]float64{{0, 1}}
		}
		out := make([][2]float64, len(f.Values))
		for i, v := range f.Values {
			out[i] = [2]float64{float64(v), float64(v)}
		}
		return out
	case gfx.TransferLinear:
		s, b := float64(f.Slope), float64(f.Intercept)
		return [][2]float64{{b, s + b}}
	case gfx.TransferGamma:
		amp, exp, off := float64(f.Amplitude), float64(f.Exponent), float64(f.Offset)
		g := func(i int) float64 {
			x := float64(i) / 255
			p := 1.0
			if exp != 0 {
				p = fmath.Pow(x, exp)
			}
			return float64(amp*p) + off
		}
		out := make([][2]float64, 255)
		for i := range out {
			out[i] = [2]float64{g(i), g(i + 1)}
		}
		return out
	}
	return [][2]float64{{0, 1}}
}

// transferPlane applies feComponentTransfer: each channel, unpremultiplied,
// is remapped by the piecewise linear function of its regions. It writes the
// bytes lo to hi.
func transferPlane(out, in []uint8, lo, hi int, op *gfx.FeComponentTransfer) {
	var regs [4][][2]float64
	for c := range 4 {
		regs[c] = transferRegions(&op.Funcs[c])
	}
	remap := func(value, alpha float64, rs [][2]float64) float64 {
		n := float64(len(rs))
		pos := value * n / alpha
		reg := math.Floor(min(pos, n-1))
		if reg < 0 {
			reg = 0
		}
		r := rs[int(reg)]
		return float64((pos-reg)*(r[1]-r[0])) + r[0]
	}
	var alphaMap [256]float64
	for a := range 256 {
		alphaMap[a] = remap(float64(a), 255, regs[3])
	}
	// Colors depend on their alpha: tabulate per pixel value pair lazily.
	var last, res [4]uint8
	valid := false
	for i := lo; i < hi; i += 4 {
		p := [4]uint8{in[i], in[i+1], in[i+2], in[i+3]}
		if valid && p == last {
			copy(out[i:i+4], res[:])
			continue
		}
		div := max(float64(p[3]), 1)
		v := [4]float64{remap(float64(p[0]), div, regs[0]), remap(float64(p[1]), div, regs[1]),
			remap(float64(p[2]), div, regs[2]), alphaMap[p[3]]}
		premulPack(res[:], v)
		copy(out[i:i+4], res[:])
		last, valid = p, true
	}
}

// convolvePlane is feConvolveMatrix over the pixels in (rectangle rect, the
// image the edge modes extend). It writes the bytes lo to hi, which are
// whole rows; with an invalid kernel they are a copy of the input.
func convolvePlane(out, in []uint8, rect image.Rectangle, lo, hi int, op *gfx.FeConvolveMatrix) {
	cols, rows := op.OrderX, op.OrderY
	if cols <= 0 || rows <= 0 {
		cols, rows = 3, 3
	}
	if cols > maxKernel || rows > maxKernel || cols*rows > maxKernel || len(op.Kernel) != cols*rows {
		copy(out[lo:hi], in[lo:hi])
		return
	}
	tx, ty := op.TargetX, op.TargetY
	if tx < 0 || tx >= cols {
		tx = cols / 2
	}
	if ty < 0 || ty >= rows {
		ty = rows / 2
	}
	var sum float64
	for _, w := range op.Kernel {
		sum += float64(w)
	}
	div := float64(op.Divisor)
	if div == 0 || math.IsInf(div, 0) || math.IsNaN(div) {
		div = sum
		if sum == 0 {
			div = 1
		}
	}
	// The kernel is rotated by 180 degrees relative to the pixels it
	// covers.
	ws := make([]float64, cols*rows)
	for r := range rows {
		for c := range cols {
			ws[r*cols+c] = float64(op.Kernel[(rows-1-r)*cols+(cols-1-c)]) / div
		}
	}
	w, h := rect.Dx(), rect.Dy()
	extend := func(i, n int) (int, bool) {
		if i >= 0 && i < n {
			return i, true
		}
		switch op.Edge {
		case gfx.EdgeDuplicate:
			return min(max(i, 0), n-1), true
		case gfx.EdgeWrap:
			return tile(int64(i), n, true), true
		case gfx.EdgeMirror:
			return mirror(i, n), true
		}
		return 0, false
	}
	bias := float64(op.Bias)
	var unit [256]float64 // of 8-bit values in [0, 1]
	for i := range unit {
		unit[i] = float64(i) / 255
	}
	for y := lo / (4 * w); y < hi/(4*w); y++ {
		for x := range w {
			var s [4]float64
			for r := range rows {
				sy, ok := extend(y+r-ty, h)
				if !ok {
					continue
				}
				for c := range cols {
					wt := ws[r*cols+c]
					if wt == 0 {
						continue
					}
					sx, ok := extend(x+c-tx, w)
					if !ok {
						continue
					}
					p := in[4*(sy*w+sx):]
					if op.PreserveAlpha {
						v := unpremul(p[:4])
						s[0] += float64(wt * v[0])
						s[1] += float64(wt * v[1])
						s[2] += float64(wt * v[2])
					} else {
						for ch := range 4 {
							s[ch] += float64(wt * unit[p[ch]])
						}
					}
				}
			}
			o := out[4*(y*w+x) : 4*(y*w+x)+4]
			if op.PreserveAlpha {
				a := unit[in[4*(y*w+x)+3]]
				premulPack(o, [4]float64{s[0] + bias, s[1] + bias, s[2] + bias, a})
				continue
			}
			a := clamp01(s[3] + bias)
			ba := float64(bias * a)
			for ch := range 3 {
				o[ch] = pack8(float64(min(max(s[ch]+ba, 0), a) * 255))
			}
			o[3] = pack8(float64(a * 255))
		}
	}
}

// displacePlane is feDisplacementMap: the pixel of src (rectangle srect) at
// each pixel of rect moved by the channels xc and yc of m (over rect,
// unpremultiplied, minus 0.5) times the scales, rounded half away from
// zero. It writes the bytes lo to hi, which are whole rows.
func displacePlane(out []uint8, rect image.Rectangle, lo, hi int, src []uint8, srect image.Rectangle, m []uint8, scx, scy float64, xc, yc uint8) {
	lim := math.MaxFloat32
	scx, scy = min(max(scx, -lim), lim), min(max(scy, -lim), lim)
	w := rect.Dx()
	for y := rect.Min.Y + lo/(4*w); y < rect.Min.Y+hi/(4*w); y++ {
		for x := rect.Min.X; x < rect.Max.X; x++ {
			i := 4 * ((y-rect.Min.Y)*w + x - rect.Min.X)
			c := unpremul(m[i : i+4])
			sx := x + roundAway(float64(scx*(c[xc]-0.5)))
			sy := y + roundAway(float64(scy*(c[yc]-0.5)))
			if sx < srect.Min.X || sy < srect.Min.Y || sx >= srect.Max.X || sy >= srect.Max.Y {
				continue
			}
			j := 4 * ((sy-srect.Min.Y)*srect.Dx() + sx - srect.Min.X)
			copy(out[i:i+4], src[j:j+4])
		}
	}
}

// morphology is feMorphology: the minimum (erode) or maximum (dilate) of
// every channel over a window of (2rx+1) x (2ry+1) pixels, with
// transparent pixels around the input, by van Herk/Gil-Werman passes whose
// cost does not depend on the radii.
func (e *graphRun) morphology(p *gfx.FilterPrim, out *fimg, space bool, op *gfx.FeMorphology) {
	im := e.input(p.In[0])
	src := e.read(p.In[0], space)
	dst := out.rect
	if !(op.RX > 0 && op.RY > 0) {
		// A radius that is not positive disables the primitive.
		copyPlane(out.pix, dst, src, im.rect)
		return
	}
	rx := roundAway(float64(op.RX) * e.sx)
	ry := roundAway(float64(op.RY) * e.sy)
	// The columns the horizontal pass reads, then the rows the vertical one
	// reads, of the input; beyond the input everything is transparent.
	cols := image.Rect(dst.Min.X-rx, dst.Min.Y, dst.Max.X+rx, dst.Max.Y)
	cols = cols.Intersect(image.Rect(im.rect.Min.X, dst.Min.Y, im.rect.Max.X, dst.Max.Y))
	r := e.r
	mid := r.getBuf(4 * cols.Dx() * cols.Dy())
	if !cols.Empty() {
		// Vertical: the input's rows around each row of dst.
		span := image.Rect(cols.Min.X, dst.Min.Y-ry, cols.Max.X, dst.Max.Y+ry).Intersect(im.rect)
		morphLines(mid, cols, src, im.rect, span, ry, op.Dilate, false, &r.gmorph)
	}
	morphLines(out.pix, dst, mid, cols, cols, rx, op.Dilate, true, &r.gmorph)
	r.putBuf(mid)
}

// morphLines writes over dst (rectangle drect) the minimum or maximum over
// windows of 2r+1 pixels along x (horiz) or y of src (rectangle srect),
// whose pixels inside span are present and the others transparent.
func morphLines(dst []uint8, drect image.Rectangle, src []uint8, srect, span image.Rectangle, r int, dilate, horiz bool, scratch *[]uint8) {
	if drect.Empty() {
		return
	}
	span = span.Intersect(srect)
	// Positions along the line (x, or y): those of dst, extended by r;
	// values outside span are 0. sstep and dstep are the strides of src
	// and dst along the line.
	d0, d1, s0, s1, lines := drect.Min.X, drect.Max.X, span.Min.X, span.Max.X, drect.Dy()
	sstep, dstep := 4, 4
	base := func(l int) (si, di int) {
		y := drect.Min.Y + l
		return 4*(y-srect.Min.Y)*srect.Dx() - 4*srect.Min.X, 4 * l * drect.Dx()
	}
	if !horiz {
		d0, d1, s0, s1, lines = drect.Min.Y, drect.Max.Y, span.Min.Y, span.Max.Y, drect.Dx()
		sstep, dstep = 4*srect.Dx(), 4*drect.Dx()
		base = func(l int) (si, di int) {
			x := drect.Min.X + l
			return 4*(x-srect.Min.X) - 4*srect.Min.Y*srect.Dx(), 4 * l
		}
	}
	inLines := func(l int) bool {
		if horiz {
			y := drect.Min.Y + l
			return y >= span.Min.Y && y < span.Max.Y
		}
		x := drect.Min.X + l
		return x >= span.Min.X && x < span.Max.X
	}
	// A radius beyond the farthest pair of a dst and a span position
	// changes nothing more: every window then covers all of span and
	// something outside it.
	if s1 > s0 {
		r = min(r, max(d1-1-s0, s1-1-d0, 0)+1)
	} else {
		r = min(r, 1)
	}
	n := d1 - d0 + 2*r
	win := 2*r + 1
	buf := grow(scratch, 3*4*n)
	vals, g, h := buf[:4*n], buf[4*n:8*n], buf[8*n:12*n]
	for l := range lines {
		si, di := base(l)
		clear(vals)
		if inLines(l) {
			// The line's values at positions d0-r ... d1+r-1.
			p0, p1 := max(s0, d0-r), min(s1, d1+r)
			for p := p0; p < p1; p++ {
				o, t := si+p*sstep, 4*(p-d0+r)
				copy(vals[t:t+4], src[o:o+4])
			}
		}
		// g: running extremes from the start of each block of win
		// values; h: from the end.
		for t := 0; t < 4*n; t += 4 * win {
			e := min(t+4*win, 4*n)
			copy(g[t:t+4], vals[t:t+4])
			copy(h[e-4:e], vals[e-4:e])
			if dilate {
				for k := t + 4; k < e; k++ {
					g[k] = max(g[k-4], vals[k])
				}
				for k := e - 5; k >= t; k-- {
					h[k] = max(h[k+4], vals[k])
				}
			} else {
				for k := t + 4; k < e; k++ {
					g[k] = min(g[k-4], vals[k])
				}
				for k := e - 5; k >= t; k-- {
					h[k] = min(h[k+4], vals[k])
				}
			}
		}
		// The window [t, t+2r] of the extended line.
		for t := range d1 - d0 {
			o := di + t*dstep
			a, b := 4*t, 4*(t+2*r)
			for c := range 4 {
				if dilate {
					dst[o+c] = max(h[a+c], g[b+c])
				} else {
					dst[o+c] = min(h[a+c], g[b+c])
				}
			}
		}
	}
}

// The conversions between sRGB and linearRGB (color-interpolation-filters):
// one result for every alpha and premultiplied color value, exact to the
// rounding of the float values (filtra's tables).
var (
	toLinearOnce, toSRGBOnce sync.Once
	toLinearTab, toSRGBTab   *[256][256]uint8
)

func spaceTable(lin bool) *[256][256]uint8 {
	build := func(f func(float64) float64) *[256][256]uint8 {
		t := new([256][256]uint8)
		for a := 1; a < 256; a++ {
			fa := float64(a)
			for c := range 256 {
				if c >= a {
					t[a][c] = uint8(a)
					continue
				}
				t[a][c] = uint8(float64(f(float64(c)/fa)*fa) + 0.5)
			}
		}
		return t
	}
	if lin {
		toLinearOnce.Do(func() { toLinearTab = build(srgbToLinear) })
		return toLinearTab
	}
	toSRGBOnce.Do(func() { toSRGBTab = build(linearToSRGB) })
	return toSRGBTab
}

// convertSpace writes src converted to linearRGB (lin) or to sRGB.
func convertSpace(dst, src []uint8, lin bool) {
	t := spaceTable(lin)
	for i := 0; i+3 < len(src); i += 4 {
		a := src[i+3]
		row := &t[a]
		dst[i], dst[i+1], dst[i+2], dst[i+3] = row[src[i]], row[src[i+1]], row[src[i+2]], a
	}
}
