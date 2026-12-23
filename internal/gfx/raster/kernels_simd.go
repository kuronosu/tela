//go:build goexperiment.simd && wasm && !go1.28

package raster

import (
	"encoding/binary"
	"simd/archsimd"
)

// The kernels on WebAssembly's 128-bit vectors (ADR-356). They give the bits
// of the functions of kernels.go, which finish what is shorter than a vector.
//
// package simd/archsimd is an experiment of Go 1.27, so this file is left
// out of a build without GOEXPERIMENT=simd, and of any later Go until the
// file is checked against it: kernels_go.go takes its place.
//
// Four pixels are handled as two vectors of eight 16-bit lanes, the even
// bytes of the pixels (R and B, "rb") and the odd ones (G and A, "ga"), or as
// four of 32 bits, one per channel: neither needs a shuffle.

type (
	u8x16 = archsimd.Uint8x16
	u16x8 = archsimd.Uint16x8
	u32x4 = archsimd.Uint32x4
)

func pix4(b []uint8) u8x16 { return archsimd.LoadUint8x16(b) }

// tailLanes[r] selects the last r of four pixels.
var tailLanes = [4][16]uint8{
	1: {12: 255, 13: 255, 14: 255, 15: 255},
	2: {8: 255, 9: 255, 10: 255, 11: 255, 12: 255, 13: 255, 14: 255, 15: 255},
	3: {4: 255, 5: 255, 6: 255, 7: 255, 8: 255, 9: 255, 10: 255, 11: 255, 12: 255, 13: 255, 14: 255, 15: 255},
}

// maskLanes spreads four coverage bytes over four 32-bit lanes.
var maskLanes = [16]int8{0, -1, -1, -1, 1, -1, -1, -1, 2, -1, -1, -1, 3, -1, -1, -1}

func spreadMask(m uint32, lanes archsimd.Int8x16) u32x4 {
	return archsimd.BroadcastUint32x4(m).ReshapeToUint8s().BitsToInt8().LookupOrZero(lanes).ToBits().ReshapeToUint32s()
}

// by255 is mul8's division: round(x/255) for the lanes x+128, x <= 65025,
// or floor(x/255) for the lanes x+1.
func by255(v u16x8) u16x8 { return v.Add(v.ShiftAllRight(8)).ShiftAllRight(8) }

// over255 divides by 255 in 32 bits; see blendCov.
func over255(v u32x4) u32x4 {
	return v.Add(v.Add(v.ShiftAllRight(8)).ShiftAllRight(8)).ShiftAllRight(8)
}

// pixels joins the even and the odd bytes.
func pixels(rb, ga u16x8) u8x16 { return rb.Or(ga.ShiftAllLeft(8)).ReshapeToUint8s() }

// blendOver composites the pixels src over row at full coverage: then
// blendPixel's fraction is (s*255 + d*(255-s.a))/255, in 16 bits.
func blendOver(row, src []uint8) {
	low, c255, c128 := archsimd.BroadcastUint16x8(0xff), archsimd.BroadcastUint16x8(255), archsimd.BroadcastUint16x8(128)
	n := len(row)
	for i := 0; i < n; i += 16 {
		r := 0
		if i+16 > n {
			r = (n - i) / 4
			i = n - 16
		}
		sv, dv := pix4(src[i:]), pix4(row[i:])
		s, d := sv.ReshapeToUint16s(), dv.ReshapeToUint16s()
		a := sv.ReshapeToUint32s().ShiftAllRight(24)
		ia := c255.Sub(a.Or(a.ShiftAllLeft(16)).ReshapeToUint16s())
		rb := s.And(low).Mul(c255).Add(d.And(low).Mul(ia)).Add(c128)
		ga := s.ShiftAllRight(8).Mul(c255).Add(d.ShiftAllRight(8).Mul(ia)).Add(c128)
		out := pixels(by255(rb), by255(ga))
		if r != 0 {
			out = out.BitSelect(dv, archsimd.LoadUint8x16Array(&tailLanes[r]))
		}
		out.Store(row[i:])
	}
}

// blendCov composites the pixels src, or the color c in every pixel when src
// is nil, over row at the coverage op, times mask[i] when mask is not nil.
//
// blendPixel's numerator is 255*(s*cov) + d*k, k = 65025 - s.a*cov, and the
// division by 65025 is one by 255 in 32 bits and another in 16: with the
// rounding constant and 1, floor(x/255) is (x + (x + x>>8)>>8)>>8 for an
// error that the second division hides over the whole range (the test
// TestDiv65025Lanes tries every value).
func blendCov(row, src []uint8, c u8x16, opaque bool, op uint8, mask []uint8) {
	low, one := archsimd.BroadcastUint16x8(0xff), archsimd.BroadcastUint16x8(1)
	low32 := archsimd.BroadcastUint32x4(0xffff)
	k0, bias := archsimd.BroadcastUint32x4(65025), archsimd.BroadcastUint32x4(32513)
	lanes := archsimd.LoadInt8x16Array(&maskLanes)
	op16, half := archsimd.BroadcastUint16x8(uint16(op)), archsimd.BroadcastUint16x8(128)
	ops := uint32(op) * 0x01010101
	n := len(row) / 4
	sv := c
	for i := 0; i < n; i += 4 {
		m := ops
		if mask != nil {
			if i+4 <= n {
				m = binary.LittleEndian.Uint32(mask[i:])
			} else {
				m = tailBytes(mask[i:n])
			}
			if m == 0 {
				continue
			}
		}
		if i+4 > n {
			if mask == nil {
				m = ops << (8 * uint(i+4-n))
			}
			if n < 4 {
				// The pixels after the row keep their values: their
				// coverage is 0.
				m >>= 8 * uint(4-n)
				row, i = row[:16], 0
			} else {
				i = n - 4
			}
		}
		if src != nil {
			sv = pix4(src[4*i:])
		} else if m == 0xffffffff && opaque {
			c.Store(row[4*i:])
			continue
		}
		cov := spreadMask(m, lanes)
		c16 := cov.Or(cov.ShiftAllLeft(16)).ReshapeToUint16s()
		if mask != nil && op != 255 {
			c16 = by255(c16.Mul(op16).Add(half))
		}
		s, d := sv.ReshapeToUint16s(), pix4(row[4*i:]).ReshapeToUint16s()
		srb := s.And(low).Mul(c16).ReshapeToUint32s()
		sga := s.ShiftAllRight(8).Mul(c16).ReshapeToUint32s()
		drb, dga := d.And(low).ReshapeToUint32s(), d.ShiftAllRight(8).ReshapeToUint32s()
		sr, sb, sg, sa := srb.And(low32), srb.ShiftAllRight(16), sga.And(low32), sga.ShiftAllRight(16)
		k := k0.Sub(sa)
		r := sr.ShiftAllLeft(8).Sub(sr).Add(drb.And(low32).Mul(k)).Add(bias)
		g := sg.ShiftAllLeft(8).Sub(sg).Add(dga.And(low32).Mul(k)).Add(bias)
		b := sb.ShiftAllLeft(8).Sub(sb).Add(drb.ShiftAllRight(16).Mul(k)).Add(bias)
		a := sa.ShiftAllLeft(8).Sub(sa).Add(dga.ShiftAllRight(16).Mul(k)).Add(bias)
		rb := over255(r).Or(over255(b).ShiftAllLeft(16)).ReshapeToUint16s()
		ga := over255(g).Or(over255(a).ShiftAllLeft(16)).ReshapeToUint16s()
		pixels(by255(rb.Add(one)), by255(ga.Add(one))).Store(row[4*i:])
	}
}

// tailBytes returns the fewer than four coverages m, the last ones, in the
// high bytes.
func tailBytes(m []uint8) uint32 {
	var v uint32
	for _, c := range m {
		v = v>>8 | uint32(c)<<24
	}
	return v
}

func blendSolid(row []uint8, c [4]uint8, mask []uint8) {
	row = row[:4*len(mask)]
	if len(row) < 16 && cap(row) < 16 {
		blendSolidGo(row, c, mask)
		return
	}
	v := archsimd.BroadcastUint32x4(binary.LittleEndian.Uint32(c[:])).ReshapeToUint8s()
	blendCov(row, nil, v, c[3] == 255, 255, mask)
}

func blendPixels(row, src []uint8, op uint8, mask []uint8) {
	row = row[:len(row)&^3]
	src = src[:len(row)]
	switch {
	case len(row) < 16:
		blendPixelsGo(row, src, op, mask)
	case op == 255 && mask == nil:
		blendOver(row, src)
	default:
		blendCov(row, src, u8x16{}, false, op, mask)
	}
}

func (b *blitter) blendColor(row []uint8, c [4]uint8, cov uint8) {
	if len(row) < 16 {
		b.blendColorGo(row, c, cov)
		return
	}
	v := archsimd.BroadcastUint32x4(binary.LittleEndian.Uint32(c[:])).ReshapeToUint8s()
	if cov != 255 {
		blendCov(row, nil, v, c[3] == 255, cov, nil)
		return
	}
	// blendOver with a constant source.
	low, c255, c128 := archsimd.BroadcastUint16x8(0xff), archsimd.BroadcastUint16x8(255), archsimd.BroadcastUint16x8(128)
	ia := archsimd.BroadcastUint16x8(255 - uint16(c[3]))
	srb := v.ReshapeToUint16s().And(low).Mul(c255).Add(c128)
	sga := v.ReshapeToUint16s().ShiftAllRight(8).Mul(c255).Add(c128)
	i, n := 0, len(row)
	for ; i+16 <= n; i += 16 {
		d := pix4(row[i:]).ReshapeToUint16s()
		rb := d.And(low).Mul(ia).Add(srb)
		ga := d.ShiftAllRight(8).Mul(ia).Add(sga)
		pixels(by255(rb), by255(ga)).Store(row[i:])
	}
	b.blendColorGo(row[i:], c, cov)
}

func mulCov(out, a, b []uint8) {
	n := len(out)
	if n < 16 {
		mulCovGo(out, a, b)
		return
	}
	a, b = a[:n], b[:n]
	low, high, half := archsimd.BroadcastUint16x8(0xff), archsimd.BroadcastUint16x8(0xff00), archsimd.BroadcastUint16x8(128)
	for i := 0; i < n; i += 16 {
		i := min(i, n-16)
		x, y := archsimd.LoadUint8x16(a[i:]).ReshapeToUint16s(), archsimd.LoadUint8x16(b[i:]).ReshapeToUint16s()
		e := x.And(low).Mul(y.And(low)).Add(half)
		o := x.ShiftAllRight(8).Mul(y.ShiftAllRight(8)).Add(half)
		e = e.Add(e.ShiftAllRight(8)).ShiftAllRight(8)
		o = o.Add(o.ShiftAllRight(8)).And(high)
		e.Or(o).ReshapeToUint8s().Store(out[i:])
	}
}

func scaleCov(out, a []uint8, k uint8) {
	n := len(out)
	if n < 16 {
		scaleCovGo(out, a, k)
		return
	}
	a = a[:n]
	low, high, half := archsimd.BroadcastUint16x8(0xff), archsimd.BroadcastUint16x8(0xff00), archsimd.BroadcastUint16x8(128)
	y := archsimd.BroadcastUint16x8(uint16(k))
	for i := 0; i < n; i += 16 {
		i := min(i, n-16)
		x := archsimd.LoadUint8x16(a[i:]).ReshapeToUint16s()
		e := x.And(low).Mul(y).Add(half)
		o := x.ShiftAllRight(8).Mul(y).Add(half)
		e = e.Add(e.ShiftAllRight(8)).ShiftAllRight(8)
		o = o.Add(o.ShiftAllRight(8)).And(high)
		e.Or(o).ReshapeToUint8s().Store(out[i:])
	}
}

var reverseLanes = [16]int8{12, 13, 14, 15, 8, 9, 10, 11, 4, 5, 6, 7, 0, 1, 2, 3}

func reversePixels(dst, src []uint8) {
	n := len(dst)
	src = src[:n]
	lanes := archsimd.LoadInt8x16Array(&reverseLanes)
	i := 0
	for ; i+16 <= n; i += 16 {
		pix4(src[n-16-i:]).BitsToInt8().LookupOrZero(lanes).ToBits().Store(dst[i:])
	}
	reversePixelsGo(dst[i:], src[:n-i])
}
