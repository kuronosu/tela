package raster

import (
	"encoding/binary"
)

// The loops over pixels that take most of a frame. The functions here are
// the reference, in portable Go: kernels_simd.go has versions of them for
// WebAssembly's 128-bit vectors, and the names without the suffix Go are
// the ones that this build uses (ADR-356).

// div65025 returns round(v / 65025) for the blend numerators below. 65025
// is odd, so v/65025 is never exactly halfway between two integers.
func div65025(v uint32) uint32 { return (v + 32512) / 65025 }

// blendPixel composites the premultiplied color s at coverage cov (0-255)
// over d: d = s*cov/255 + d*(1 - s.a*cov/255²), each channel computed
// exactly over the common denominator 255² and rounded once.
func blendPixel(d []uint8, s0, s1, s2, s3 uint32, cov uint32) {
	k := 65025 - s3*cov
	c := cov * 255
	d[0] = uint8(div65025(s0*c + uint32(d[0])*k))
	d[1] = uint8(div65025(s1*c + uint32(d[1])*k))
	d[2] = uint8(div65025(s2*c + uint32(d[2])*k))
	d[3] = uint8(div65025(s3*c + uint32(d[3])*k))
}

// blendSolidGo composites the color c over each pixel i of row at the
// coverage mask[i].
func blendSolidGo(row []uint8, c [4]uint8, mask []uint8) {
	row = row[:4*len(mask)]
	s0, s1, s2, s3 := uint32(c[0]), uint32(c[1]), uint32(c[2]), uint32(c[3])
	t0, t1, t2, t3 := s0*255, s1*255, s2*255, s3*255
	opaque := s3 == 255
	for i, m := range mask {
		switch {
		case m == 0:
			continue
		case m == 255 && opaque:
			d := row[4*i : 4*i+4 : 4*i+4]
			d[0], d[1], d[2], d[3] = c[0], c[1], c[2], c[3]
		default:
			// blendPixel, which is too large to be inlined: text is mostly
			// this.
			d, cov := row[4*i:4*i+4:4*i+4], uint32(m)
			k := 65025 - s3*cov
			d[0] = uint8(div65025(t0*cov + uint32(d[0])*k))
			d[1] = uint8(div65025(t1*cov + uint32(d[1])*k))
			d[2] = uint8(div65025(t2*cov + uint32(d[2])*k))
			d[3] = uint8(div65025(t3*cov + uint32(d[3])*k))
		}
	}
}

// blendPixelsGo composites the premultiplied pixels src over row at the
// coverage op, times mask[i] for pixel i if mask is not nil.
func blendPixelsGo(row, src []uint8, op uint8, mask []uint8) {
	n := len(row) / 4
	row, src = row[:4*n], src[:4*n]
	for i := 0; i < n; i++ {
		s := src[4*i : 4*i+4 : 4*i+4]
		if s[3] == 0 { // premultiplied: R, G, B are 0 too
			continue
		}
		cov := op
		if mask != nil {
			cov = mul8(op, mask[i])
		}
		d := row[4*i : 4*i+4 : 4*i+4]
		switch {
		case cov == 0:
		case cov == 255 && s[3] == 255:
			d[0], d[1], d[2], d[3] = s[0], s[1], s[2], s[3]
		default:
			blendPixel(d, uint32(s[0]), uint32(s[1]), uint32(s[2]), uint32(s[3]), uint32(cov))
		}
	}
}

// lutMinRun is the run length from which a translucent solid run is blended
// through lookup tables: building them costs about 1024 divisions, which
// pays off when they are reused (the rows of a rectangle share them).
const lutMinRun = 64

// blendColorGo composites the color c over the pixels of row at the
// coverage cov.
func (b *blitter) blendColorGo(row []uint8, c [4]uint8, cov uint8) {
	if len(row) >= 4*lutMinRun {
		lut := b.blendLUT(c, cov)
		for i := 0; i < len(row); i += 4 {
			d := row[i : i+4 : i+4]
			d[0], d[1], d[2], d[3] = lut[0][d[0]], lut[1][d[1]], lut[2][d[2]], lut[3][d[3]]
		}
		return
	}
	// Constant source and coverage: hoist the source terms.
	cc := uint32(cov) * 255
	k := 65025 - uint32(c[3])*uint32(cov)
	t0, t1, t2, t3 := uint32(c[0])*cc+32512, uint32(c[1])*cc+32512, uint32(c[2])*cc+32512, uint32(c[3])*cc+32512
	for i := 0; i < len(row); i += 4 {
		d := row[i : i+4 : i+4]
		d[0] = uint8((t0 + uint32(d[0])*k) / 65025)
		d[1] = uint8((t1 + uint32(d[1])*k) / 65025)
		d[2] = uint8((t2 + uint32(d[2])*k) / 65025)
		d[3] = uint8((t3 + uint32(d[3])*k) / 65025)
	}
}

// blendLUT returns, for each channel, the table d -> the result of
// blendPixel for source color c at coverage cov over a destination channel
// value d. The last tables are cached, so consecutive rows of one shape
// build them once.
func (b *blitter) blendLUT(c [4]uint8, cov uint8) *[4][256]uint8 {
	if b.lutValid && b.lutColor == c && b.lutCov == cov {
		return &b.lut
	}
	cc := uint32(cov) * 255
	k := 65025 - uint32(c[3])*uint32(cov)
	for ch := 0; ch < 4; ch++ {
		t := uint32(c[ch])*cc + 32512
		tab := &b.lut[ch]
		for d := range tab {
			tab[d] = uint8((t + uint32(d)*k) / 65025)
		}
	}
	b.lutValid, b.lutColor, b.lutCov = true, c, cov
	return &b.lut
}

// mulCovGo sets out to the product of the coverages a and b.
func mulCovGo(out, a, b []uint8) {
	a, b = a[:len(out)], b[:len(out)]
	for i := range out {
		out[i] = mul8(a[i], b[i])
	}
}

// scaleCovGo sets out to the coverages a times k.
func scaleCovGo(out, a []uint8, k uint8) {
	a = a[:len(out)]
	for i := range out {
		out[i] = mul8(k, a[i])
	}
}

// reversePixelsGo sets dst to the pixels of src from the last to the first.
func reversePixelsGo(dst, src []uint8) {
	src = src[:len(dst)]
	for i := 0; i+4 <= len(dst); i += 4 {
		binary.LittleEndian.PutUint32(dst[i:], binary.LittleEndian.Uint32(src[len(src)-4-i:]))
	}
}

// The kernels of the blurs (blur.go).

// fracLine4Go is fracLine for 4 channels, summed together.
func fracLine4Go(src, dst []uint16, n, p, m int, a, b uint64) {
	var s0, s1, s2, s3 uint64
	for t := -m; t <= m; t++ {
		q := src[4*(p+t) : 4*(p+t)+4 : 4*(p+t)+4]
		s0 += uint64(q[0])
		s1 += uint64(q[1])
		s2 += uint64(q[2])
		s3 += uint64(q[3])
	}
	e := 4 * (m + 1)
	for i := 0; i < n; i++ {
		j := 4 * (p + i)
		lo := src[j-e : j-e+8 : j-e+8] // the left end, then the first pixel leaving the window
		hi := src[j+e : j+e+4 : j+e+4] // the right end, entering the window
		d := dst[4*i : 4*i+4 : 4*i+4]
		d[0] = uint16((a*s0 + b*(uint64(lo[0])+uint64(hi[0])) + boxFracOne/2) >> boxFracBits)
		d[1] = uint16((a*s1 + b*(uint64(lo[1])+uint64(hi[1])) + boxFracOne/2) >> boxFracBits)
		d[2] = uint16((a*s2 + b*(uint64(lo[2])+uint64(hi[2])) + boxFracOne/2) >> boxFracBits)
		d[3] = uint16((a*s3 + b*(uint64(lo[3])+uint64(hi[3])) + boxFracOne/2) >> boxFracBits)
		s0 += uint64(hi[0]) - uint64(lo[4])
		s1 += uint64(hi[1]) - uint64(lo[5])
		s2 += uint64(hi[2]) - uint64(lo[6])
		s3 += uint64(hi[3]) - uint64(lo[7])
	}
}

// fracRowGo is a row of blurScratch.fracRows: out from the running sums acc
// and the rows lo and hi at the ends of the box, and acc moved a row down,
// top leaving it.
func fracRowGo(out []uint16, acc []uint32, lo, hi, top []uint16, a, b uint64) {
	acc, lo, hi, top = acc[:len(out)], lo[:len(out)], hi[:len(out)], top[:len(out)]
	for x := range out {
		sum := acc[x]
		ends := uint64(lo[x]) + uint64(hi[x])
		out[x] = uint16((a*uint64(sum) + b*ends + boxFracOne/2) >> boxFracBits)
		acc[x] = sum + uint32(hi[x]) - uint32(top[x])
	}
}

// boxRowGo is a row of blurScratch.boxRows: out from the running sums acc,
// which then take the row add and lose the row sub.
func boxRowGo(out []uint16, acc []uint32, add, sub []uint16, m uint64, half uint32) {
	acc, add, sub = acc[:len(out)], add[:len(out)], sub[:len(out)]
	for x := range out {
		a := acc[x]
		out[x] = uint16((uint64(a+half) * m) >> 32)
		acc[x] = a + uint32(add[x]) - uint32(sub[x])
	}
}

// tapsRowGo sets out to the sum of the rows of src, stride values apart,
// weighted by ws.
func tapsRowGo(out, src []uint16, stride int, ws []int64) {
	x := 0
	for ; x+1 < len(out); x += 2 {
		var sum uint64
		j := x
		for _, w := range ws {
			sum += uint64(w) * (uint64(src[j]) | uint64(src[j+1])<<32)
			j += stride
		}
		sum += pairHalf
		out[x], out[x+1] = uint16(sum>>16), uint16(sum>>48)
	}
	for ; x < len(out); x++ {
		var sum uint64
		j := x
		for _, w := range ws {
			sum += uint64(w) * uint64(src[j])
			j += stride
		}
		out[x] = uint16((sum + weightOne/2) >> 16)
	}
}

// widen8Go sets dst to src in 8.8 fixed point; narrow8Go rounds it back.
func widen8Go(dst []uint16, src []uint8) {
	src = src[:len(dst)]
	for i := range dst {
		dst[i] = uint16(src[i]) << 8
	}
}

func narrow8Go(dst []uint8, src []uint16) {
	dst = dst[:len(src)]
	for i, v := range src {
		dst[i] = uint8((uint32(v) + 128) >> 8)
	}
}

// addRowGo adds the pixels of row to sums, four 16-bit lanes each.
func addRowGo(sums []uint64, row []uint8) {
	row = row[:4*len(sums)]
	for i := range sums {
		sums[i] += spread16(binary.LittleEndian.Uint32(row[4*i : 4*i+4]))
	}
}

// lerpBlocksGo interpolates along x the blocks of row: pixel x lies between
// the ones at ux[x] and ux[x]+4, with the weights f2-wx[x] and wx[x]. dst
// has two 32-bit lanes a value, two values a pixel.
func lerpBlocksGo(dst []uint64, row []uint16, ux, wx []uint32, f2 uint32) {
	wx = wx[:len(ux)]
	for x := range ux {
		i, n := int(ux[x]), wx[x]
		m := f2 - n
		p := row[i : i+8 : i+8]
		v0 := m*uint32(p[0]) + n*uint32(p[4])
		v1 := m*uint32(p[1]) + n*uint32(p[5])
		v2 := m*uint32(p[2]) + n*uint32(p[6])
		v3 := m*uint32(p[3]) + n*uint32(p[7])
		dst[2*x] = uint64(v0) | uint64(v1)<<32
		dst[2*x+1] = uint64(v2) | uint64(v3)<<32
	}
}

// lerpRowsGo interpolates between two rows of lerpBlocks into the pixels
// dst: (w0*a + w1*b) / 2^shift, rounded.
func lerpRowsGo(dst []uint8, a, b []uint64, w0, w1 uint32, shift uint) {
	half := uint64(1)<<(shift-1) | uint64(1)<<(shift-1+32)
	n := len(dst) / 4
	a, b = a[:2*n], b[:2*n]
	for x := range n {
		lo := uint64(w0)*a[2*x] + uint64(w1)*b[2*x] + half
		hi := uint64(w0)*a[2*x+1] + uint64(w1)*b[2*x+1] + half
		v := uint32(uint8(lo>>shift)) | uint32(uint8(lo>>(32+shift)))<<8 |
			uint32(uint8(hi>>shift))<<16 | uint32(uint8(hi>>(32+shift)))<<24
		binary.LittleEndian.PutUint32(dst[4*x:4*x+4], v)
	}
}

// The kernels of the images (image.go).

// blendTapsGo sets dst to the pixels of a source row blended along x at the
// taps: four 16-bit lanes a pixel, times 256.
func blendTapsGo(dst []uint64, row []uint8, taps []imageTap) {
	dst = dst[:len(taps)]
	for i, t := range taps {
		a, b := int(t.off), int(t.off)+int(t.dx)
		dst[i] = spread16(binary.LittleEndian.Uint32(row[a:a+4]))*uint64(256-t.wx) +
			spread16(binary.LittleEndian.Uint32(row[b:b+4]))*uint64(t.wx)
	}
}

// lerpSourceGo sets the pixels dst to the blend of two rows of blendTaps,
// h1 with the weight wy/256.
func lerpSourceGo(dst []uint8, h0, h1 []uint64, wy uint64) {
	n := len(dst) / 4
	h0, h1 = h0[:n], h1[:n]
	w0, w1 := 256-wy, wy
	const round = 1<<15 | 1<<15<<32
	const lanes = 0x000000ff000000ff
	const even = 0x0000ffff0000ffff
	for i := range n {
		e0, e1 := h0[i], h1[i]
		// Red and blue, then green and alpha.
		rb := ((e0&even)*w0 + (e1&even)*w1 + round) >> 16 & lanes
		ga := ((e0>>16&even)*w0 + (e1>>16&even)*w1 + round) >> 16 & lanes
		binary.LittleEndian.PutUint32(dst[4*i:4*i+4], uint32(rb)|uint32(ga)<<8|uint32(rb>>32)<<16|uint32(ga>>32)<<24)
	}
}

// The kernels of the shadows (shadow.go). Every product is rounded by
// itself (ADR-027).

// scaleRowGo sets dst to a times k.
func scaleRowGo(dst, a []float64, k float64) {
	a = a[:len(dst)]
	for i, v := range a {
		dst[i] = float64(v * k)
	}
}

// addRowTimesGo adds a times k to dst.
func addRowTimesGo(dst, a []float64, k float64) {
	a = a[:len(dst)]
	for i, v := range a {
		dst[i] += float64(v * k)
	}
}

// addRowDiffGo adds k times the difference of a and b to dst.
func addRowDiffGo(dst, a, b []float64, k float64) {
	a, b = a[:len(dst)], b[:len(dst)]
	for i, v := range a {
		dst[i] += float64(k * (v - b[i]))
	}
}

// addRowMinusGo is addRowDiffGo for a row of values c.
func addRowMinusGo(dst, a []float64, c, k float64) {
	a = a[:len(dst)]
	for i, v := range a {
		dst[i] += float64(k * (v - c))
	}
}

// subRowGo subtracts a from dst.
func subRowGo(dst, a []float64) {
	a = a[:len(dst)]
	for i, v := range a {
		dst[i] -= v
	}
}

// shadowCovGo sets cov[i] to the coverage of the shadow with the blurred
// shape's value v[i] over the part want[i] of the pixel.
func shadowCovGo(cov, want []uint8, v []float64, inset bool) {
	want, v = want[:len(cov)], v[:len(cov)]
	for i, w := range want {
		if w == 0 {
			cov[i] = 0
			continue
		}
		s := clamp01(v[i])
		if inset {
			s = 1 - s
		}
		// Rounded to nearest: the product is in [0, 255].
		cov[i] = uint8(int32(float64(s*float64(w)) + 0.5))
	}
}
