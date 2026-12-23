//go:build goexperiment.simd && wasm && !go1.28

package raster

import (
	"encoding/binary"
	"simd/archsimd"
)

// The kernels of the blurs and of the images on 128-bit vectors; see
// kernels_simd.go.

type u64x2 = archsimd.Uint64x2

// Products of 32 bits by 32 come in pairs of 64-bit lanes. Shifted down to
// 16 bits they are put together, interleaved, by ors, and then in order by
// one shuffle.
var (
	// 16-bit lanes: 0, 2, 4, 6, 1, 3, 5, 7 to 0 ... 7.
	order8 = [16]int8{0, 1, 8, 9, 2, 3, 10, 11, 4, 5, 12, 13, 6, 7, 14, 15}
	// 16-bit lanes: 0, 4, 1, 5, 2, 6, 3, 7 to 0 ... 7.
	orderPairs = [16]int8{0, 1, 4, 5, 8, 9, 12, 13, 2, 3, 6, 7, 10, 11, 14, 15}
	// Bytes: a 4x4 matrix to its transpose.
	transpose = [16]int8{0, 4, 8, 12, 1, 5, 9, 13, 2, 6, 10, 14, 3, 7, 11, 15}
	// Pixels 0, 2, 1, 3.
	pairPixels = [16]int8{0, 1, 2, 3, 8, 9, 10, 11, 4, 5, 6, 7, 12, 13, 14, 15}
)

func u16x4(s []uint16) (lo, hi u32x4) {
	v := archsimd.LoadUint16x8(s)
	return v.ExtendLo4ToUint32(), v.ExtendHi4ToUint32()
}

func shuffle(v u64x2, lanes archsimd.Int8x16) u16x8 {
	return v.ReshapeToUint8s().BitsToInt8().LookupOrZero(lanes).ToBits().ReshapeToUint16s()
}

func fracRow(out []uint16, acc []uint32, lo, hi, top []uint16, a, b uint64) {
	n := len(out)
	acc, lo, hi, top = acc[:n], lo[:n], hi[:n], top[:n]
	av, bv := archsimd.BroadcastUint32x4(uint32(a)), archsimd.BroadcastUint32x4(uint32(b))
	half, order := archsimd.BroadcastUint64x2(boxFracOne/2), archsimd.LoadInt8x16Array(&order8)
	x := 0
	for ; x+8 <= n; x += 8 {
		s0, s1 := archsimd.LoadUint32x4(acc[x:]), archsimd.LoadUint32x4(acc[x+4:])
		h0, h1 := u16x4(hi[x:])
		l0, l1 := u16x4(lo[x:])
		t0, t1 := u16x4(top[x:])
		e0, e1 := l0.Add(h0), l1.Add(h1)
		p0 := s0.MulWidenLo(av).Add(e0.MulWidenLo(bv)).Add(half).ShiftAllRight(boxFracBits)
		p1 := s0.MulWidenHi(av).Add(e0.MulWidenHi(bv)).Add(half).ShiftAllRight(boxFracBits)
		p2 := s1.MulWidenLo(av).Add(e1.MulWidenLo(bv)).Add(half).ShiftAllRight(boxFracBits)
		p3 := s1.MulWidenHi(av).Add(e1.MulWidenHi(bv)).Add(half).ShiftAllRight(boxFracBits)
		p := p0.Or(p1.ShiftAllLeft(16)).Or(p2.ShiftAllLeft(32)).Or(p3.ShiftAllLeft(48))
		shuffle(p, order).Store(out[x:])
		s0.Add(h0).Sub(t0).Store(acc[x:])
		s1.Add(h1).Sub(t1).Store(acc[x+4:])
	}
	fracRowGo(out[x:], acc[x:], lo[x:], hi[x:], top[x:], a, b)
}

func boxRow(out []uint16, acc []uint32, add, sub []uint16, m uint64, half uint32) {
	n := len(out)
	acc, add, sub = acc[:n], add[:n], sub[:n]
	x := 0
	if m>>32 == 0 {
		mv, hv := archsimd.BroadcastUint32x4(uint32(m)), archsimd.BroadcastUint32x4(half)
		order := archsimd.LoadInt8x16Array(&order8)
		for ; x+8 <= n; x += 8 {
			s0, s1 := archsimd.LoadUint32x4(acc[x:]), archsimd.LoadUint32x4(acc[x+4:])
			a0, a1 := u16x4(add[x:])
			b0, b1 := u16x4(sub[x:])
			r0, r1 := s0.Add(hv), s1.Add(hv)
			p0 := r0.MulWidenLo(mv).ShiftAllRight(32)
			p1 := r0.MulWidenHi(mv).ShiftAllRight(32)
			p2 := r1.MulWidenLo(mv).ShiftAllRight(32)
			p3 := r1.MulWidenHi(mv).ShiftAllRight(32)
			p := p0.Or(p1.ShiftAllLeft(16)).Or(p2.ShiftAllLeft(32)).Or(p3.ShiftAllLeft(48))
			shuffle(p, order).Store(out[x:])
			s0.Add(a0).Sub(b0).Store(acc[x:])
			s1.Add(a1).Sub(b1).Store(acc[x+4:])
		}
	}
	boxRowGo(out[x:], acc[x:], add[x:], sub[x:], m, half)
}

func boxLine(src, dst []uint16, n, nch, p, l, r int) {
	m, half := boxRecip(l + r + 1)
	if nch != 4 || n < 2 || m>>32 != 0 {
		boxLineGo(src, dst, n, nch, p, l, r)
		return
	}
	var sum u32x4
	for t := -l; t <= r; t++ {
		sum = sum.Add(lowU32(src, 4*(p+t)))
	}
	mv, hv := archsimd.BroadcastUint32x4(uint32(m)), archsimd.BroadcastUint32x4(half)
	order := archsimd.LoadInt8x16Array(&order8)
	add, sub := src[4*(p+r+1):][:4*n], src[4*(p-l):][:4*n]
	dst = dst[:4*n]
	i := 0
	for ; i+8 <= 4*n; i += 8 {
		a0, a1 := u16x4(add[i:])
		b0, b1 := u16x4(sub[i:])
		r0 := sum.Add(hv)
		sum = sum.Add(a0).Sub(b0)
		r1 := sum.Add(hv)
		sum = sum.Add(a1).Sub(b1)
		p0 := r0.MulWidenLo(mv).ShiftAllRight(32)
		p1 := r0.MulWidenHi(mv).ShiftAllRight(32)
		p2 := r1.MulWidenLo(mv).ShiftAllRight(32)
		p3 := r1.MulWidenHi(mv).ShiftAllRight(32)
		v := p0.Or(p1.ShiftAllLeft(16)).Or(p2.ShiftAllLeft(32)).Or(p3.ShiftAllLeft(48))
		shuffle(v, order).Store(dst[i:])
	}
	if i < 4*n {
		r0 := sum.Add(hv)
		p0, p1 := r0.MulWidenLo(mv).ShiftAllRight(32), r0.MulWidenHi(mv).ShiftAllRight(32)
		d := dst[i : i+4 : i+4]
		d[0], d[1], d[2], d[3] = uint16(p0.GetElem(0)), uint16(p0.GetElem(1)), uint16(p1.GetElem(0)), uint16(p1.GetElem(1))
	}
}

// lowU32 is the four values of s from i on, as 32-bit lanes.
func lowU32(s []uint16, i int) u32x4 {
	q := s[i : i+4 : i+4]
	return archsimd.BroadcastUint64x2(uint64(q[0]) | uint64(q[1])<<16 | uint64(q[2])<<32 | uint64(q[3])<<48).ReshapeToUint16s().ExtendLo4ToUint32()
}

func fracLine4(src, dst []uint16, n, p, m int, a, b uint64) {
	var sum u32x4
	for t := -m; t <= m; t++ {
		sum = sum.Add(lowU32(src, 4*(p+t)))
	}
	av, bv := archsimd.BroadcastUint32x4(uint32(a)), archsimd.BroadcastUint32x4(uint32(b))
	half, order := archsimd.BroadcastUint64x2(boxFracOne/2), archsimd.LoadInt8x16Array(&order8)
	// Two pixels at a time: lo holds their left ends, hi their right ends,
	// and the left end of a pixel is what leaves the window before it. The
	// source has a padding of more than the box around the line.
	lo, hi := src[4*(p-m-1):], src[4*(p+m+1):]
	dst = dst[:4*n]
	i := 0
	l0, l1 := u16x4(lo)
	for ; i+8 <= 4*n; i += 8 {
		h0, h1 := u16x4(hi[i:])
		l2, l3 := u16x4(lo[i+8:])
		e0, e1 := l0.Add(h0), l1.Add(h1)
		p0 := sum.MulWidenLo(av).Add(e0.MulWidenLo(bv)).Add(half).ShiftAllRight(boxFracBits)
		p1 := sum.MulWidenHi(av).Add(e0.MulWidenHi(bv)).Add(half).ShiftAllRight(boxFracBits)
		sum = sum.Add(h0).Sub(l1)
		p2 := sum.MulWidenLo(av).Add(e1.MulWidenLo(bv)).Add(half).ShiftAllRight(boxFracBits)
		p3 := sum.MulWidenHi(av).Add(e1.MulWidenHi(bv)).Add(half).ShiftAllRight(boxFracBits)
		sum = sum.Add(h1).Sub(l2)
		l0, l1 = l2, l3
		v := p0.Or(p1.ShiftAllLeft(16)).Or(p2.ShiftAllLeft(32)).Or(p3.ShiftAllLeft(48))
		shuffle(v, order).Store(dst[i:])
	}
	if i < 4*n {
		e0 := l0.Add(lowU32(hi, i))
		p0 := sum.MulWidenLo(av).Add(e0.MulWidenLo(bv)).Add(half).ShiftAllRight(boxFracBits)
		p1 := sum.MulWidenHi(av).Add(e0.MulWidenHi(bv)).Add(half).ShiftAllRight(boxFracBits)
		d := dst[i : i+4 : i+4]
		d[0], d[1], d[2], d[3] = uint16(p0.GetElem(0)), uint16(p0.GetElem(1)), uint16(p1.GetElem(0)), uint16(p1.GetElem(1))
	}
}

func tapsRow(out, src []uint16, stride int, ws []int64) {
	half := archsimd.BroadcastUint32x4(weightOne / 2)
	order := archsimd.LoadInt8x16Array(&orderPairs)
	x := 0
	for ; x+8 <= len(out); x += 8 {
		s0, s1 := half, half
		j := x
		for _, w := range ws {
			wv := archsimd.BroadcastUint32x4(uint32(w))
			a, b := u16x4(src[j:])
			s0, s1 = s0.Add(a.Mul(wv)), s1.Add(b.Mul(wv))
			j += stride
		}
		pack16(s0, s1, order).Store(out[x:])
	}
	if x < len(out) {
		tapsRowGo(out[x:], src[x:], stride, ws)
	}
}

// pack16 is the high halves of the lanes of a, then those of b.
func pack16(a, b u32x4, order archsimd.Int8x16) u16x8 {
	v := a.ShiftAllRight(16).Or(b.And(archsimd.BroadcastUint32x4(0xffff0000)))
	return shuffle(v.ReshapeToUint64s(), order)
}

func widen8(dst []uint16, src []uint8) {
	n := len(dst)
	src = src[:n]
	i := 0
	for ; i+16 <= n; i += 16 {
		v := archsimd.LoadUint8x16(src[i:])
		v.ExtendLo8ToUint16().ShiftAllLeft(8).Store(dst[i:])
		v.ExtendHi8ToUint16().ShiftAllLeft(8).Store(dst[i+8:])
	}
	widen8Go(dst[i:], src[i:])
}

var (
	oddLow  = [16]int8{1, 3, 5, 7, 9, 11, 13, 15, -1, -1, -1, -1, -1, -1, -1, -1}
	oddHigh = [16]int8{-1, -1, -1, -1, -1, -1, -1, -1, 1, 3, 5, 7, 9, 11, 13, 15}
)

func narrow8(dst []uint8, src []uint16) {
	n := len(src)
	dst = dst[:n]
	half := archsimd.BroadcastUint16x8(128)
	lo, hi := archsimd.LoadInt8x16Array(&oddLow), archsimd.LoadInt8x16Array(&oddHigh)
	i := 0
	for ; i+16 <= n; i += 16 {
		// Values of 8.8 fixed point are at most 0xff00.
		a := archsimd.LoadUint16x8(src[i:]).Add(half).ReshapeToUint8s().BitsToInt8().LookupOrZero(lo)
		b := archsimd.LoadUint16x8(src[i+8:]).Add(half).ReshapeToUint8s().BitsToInt8().LookupOrZero(hi)
		a.Or(b).ToBits().Store(dst[i:])
	}
	narrow8Go(dst[i:], src[i:])
}

func addRow(sums []uint64, row []uint8) {
	n := len(sums)
	row = row[:4*n]
	i := 0
	for ; i+4 <= n; i += 4 {
		v := archsimd.LoadUint8x16(row[4*i:])
		a, b := archsimd.LoadUint64x2(sums[i:]).ReshapeToUint16s(), archsimd.LoadUint64x2(sums[i+2:]).ReshapeToUint16s()
		a.Add(v.ExtendLo8ToUint16()).ReshapeToUint64s().Store(sums[i:])
		b.Add(v.ExtendHi8ToUint16()).ReshapeToUint64s().Store(sums[i+2:])
	}
	addRowGo(sums[i:], row[4*i:])
}

func lerpBlocks(dst []uint64, row []uint16, ux, wx []uint32, f2 uint32) {
	wx, dst = wx[:len(ux)], dst[:2*len(ux)]
	fv := archsimd.BroadcastUint16x8(uint16(f2))
	for x, i := range ux {
		v := archsimd.LoadUint16x8(row[i:])
		w := archsimd.BroadcastUint16x8(uint16(wx[x]))
		v.MulWidenLo(fv.Sub(w)).Add(v.MulWidenHi(w)).ReshapeToUint64s().Store(dst[2*x:])
	}
}

func lerpRows(dst []uint8, a, b []uint64, w0, w1 uint32, shift uint) {
	n := len(dst) / 4
	dst, a, b = dst[:4*n], a[:2*n], b[:2*n]
	v0, v1 := archsimd.BroadcastUint32x4(w0), archsimd.BroadcastUint32x4(w1)
	half := archsimd.BroadcastUint32x4(1 << (shift - 1))
	order := archsimd.LoadInt8x16Array(&transpose)
	x := 0
	for ; x+4 <= n; x += 4 {
		a, b := a[2*x:][:8], b[2*x:][:8]
		p0 := archsimd.LoadUint64x2(a).ReshapeToUint32s().Mul(v0).Add(archsimd.LoadUint64x2(b).ReshapeToUint32s().Mul(v1))
		p1 := archsimd.LoadUint64x2(a[2:]).ReshapeToUint32s().Mul(v0).Add(archsimd.LoadUint64x2(b[2:]).ReshapeToUint32s().Mul(v1))
		p2 := archsimd.LoadUint64x2(a[4:]).ReshapeToUint32s().Mul(v0).Add(archsimd.LoadUint64x2(b[4:]).ReshapeToUint32s().Mul(v1))
		p3 := archsimd.LoadUint64x2(a[6:]).ReshapeToUint32s().Mul(v0).Add(archsimd.LoadUint64x2(b[6:]).ReshapeToUint32s().Mul(v1))
		p0, p1 = p0.Add(half).ShiftAllRight(uint64(shift)), p1.Add(half).ShiftAllRight(uint64(shift))
		p2, p3 = p2.Add(half).ShiftAllRight(uint64(shift)), p3.Add(half).ShiftAllRight(uint64(shift))
		v := p0.Or(p1.ShiftAllLeft(8)).Or(p2.ShiftAllLeft(16)).Or(p3.ShiftAllLeft(24))
		shuffle(v.ReshapeToUint64s(), order).ReshapeToUint8s().Store(dst[4*x:])
	}
	lerpRowsGo(dst[4*x:], a[2*x:], b[2*x:], w0, w1, shift)
}

func blendTaps(dst []uint64, row []uint8, taps []imageTap) {
	dst = dst[:len(taps)]
	order, one := archsimd.LoadInt8x16Array(&pairPixels), archsimd.BroadcastUint16x8(256)
	i := 0
	for ; i+2 <= len(taps); i += 2 {
		t0, t1 := &taps[i], &taps[i+1]
		a, b := int(t0.off), int(t1.off)
		if a+8 > len(row) || b+8 > len(row) {
			break // the last pixel of the image: its weight is all
		}
		// The left and the right pixels of the two taps.
		v := archsimd.BroadcastUint64x2(binary.LittleEndian.Uint64(row[a:])).SetElem(1, binary.LittleEndian.Uint64(row[b:]))
		p := shuffle(v, order).ReshapeToUint8s()
		w := archsimd.BroadcastUint64x2(uint64(t0.wx)*0x0001000100010001).SetElem(1, uint64(t1.wx)*0x0001000100010001).ReshapeToUint16s()
		p.ExtendLo8ToUint16().Mul(one.Sub(w)).Add(p.ExtendHi8ToUint16().Mul(w)).ReshapeToUint64s().Store(dst[i:])
	}
	blendTapsGo(dst[i:], row, taps[i:])
}

func lerpSource(dst []uint8, h0, h1 []uint64, wy uint64) {
	n := len(dst) / 4
	dst, h0, h1 = dst[:4*n], h0[:n], h1[:n]
	w0, w1 := archsimd.BroadcastUint16x8(uint16(256-wy)), archsimd.BroadcastUint16x8(uint16(wy))
	half := archsimd.BroadcastUint32x4(1 << 15)
	order := archsimd.LoadInt8x16Array(&transpose)
	i := 0
	for ; i+4 <= n; i += 4 {
		a0, b0 := archsimd.LoadUint64x2(h0[i:]).ReshapeToUint16s(), archsimd.LoadUint64x2(h1[i:]).ReshapeToUint16s()
		a1, b1 := archsimd.LoadUint64x2(h0[i+2:]).ReshapeToUint16s(), archsimd.LoadUint64x2(h1[i+2:]).ReshapeToUint16s()
		p0 := a0.MulWidenLo(w0).Add(b0.MulWidenLo(w1)).Add(half).ShiftAllRight(16)
		p1 := a0.MulWidenHi(w0).Add(b0.MulWidenHi(w1)).Add(half).ShiftAllRight(16)
		p2 := a1.MulWidenLo(w0).Add(b1.MulWidenLo(w1)).Add(half).ShiftAllRight(16)
		p3 := a1.MulWidenHi(w0).Add(b1.MulWidenHi(w1)).Add(half).ShiftAllRight(16)
		v := p0.Or(p1.ShiftAllLeft(8)).Or(p2.ShiftAllLeft(16)).Or(p3.ShiftAllLeft(24))
		shuffle(v.ReshapeToUint64s(), order).ReshapeToUint8s().Store(dst[4*i:])
	}
	lerpSourceGo(dst[4*i:], h0[i:], h1[i:], wy)
}
