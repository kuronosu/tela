//go:build goexperiment.simd && wasm && !go1.28

package raster

import (
	"encoding/binary"
	"simd/archsimd"
)

// The kernels of the shadows on 128-bit vectors; see kernels_simd.go. The
// lanes round as scalars do, and nothing is fused.

func scaleRow(dst, a []float64, k float64) {
	n := len(dst)
	a = a[:n]
	kv := archsimd.BroadcastFloat64x2(k)
	i := 0
	for ; i+4 <= n; i += 4 {
		archsimd.LoadFloat64x2(a[i:]).Mul(kv).Store(dst[i:])
		archsimd.LoadFloat64x2(a[i+2:]).Mul(kv).Store(dst[i+2:])
	}
	scaleRowGo(dst[i:], a[i:], k)
}

func addRowTimes(dst, a []float64, k float64) {
	n := len(dst)
	a = a[:n]
	kv := archsimd.BroadcastFloat64x2(k)
	i := 0
	for ; i+4 <= n; i += 4 {
		archsimd.LoadFloat64x2(dst[i:]).Add(archsimd.LoadFloat64x2(a[i:]).Mul(kv)).Store(dst[i:])
		archsimd.LoadFloat64x2(dst[i+2:]).Add(archsimd.LoadFloat64x2(a[i+2:]).Mul(kv)).Store(dst[i+2:])
	}
	addRowTimesGo(dst[i:], a[i:], k)
}

func addRowDiff(dst, a, b []float64, k float64) {
	n := len(dst)
	a, b = a[:n], b[:n]
	kv := archsimd.BroadcastFloat64x2(k)
	i := 0
	for ; i+4 <= n; i += 4 {
		d0 := archsimd.LoadFloat64x2(a[i:]).Sub(archsimd.LoadFloat64x2(b[i:]))
		d1 := archsimd.LoadFloat64x2(a[i+2:]).Sub(archsimd.LoadFloat64x2(b[i+2:]))
		archsimd.LoadFloat64x2(dst[i:]).Add(kv.Mul(d0)).Store(dst[i:])
		archsimd.LoadFloat64x2(dst[i+2:]).Add(kv.Mul(d1)).Store(dst[i+2:])
	}
	addRowDiffGo(dst[i:], a[i:], b[i:], k)
}

func addRowMinus(dst, a []float64, c, k float64) {
	n := len(dst)
	a = a[:n]
	cv, kv := archsimd.BroadcastFloat64x2(c), archsimd.BroadcastFloat64x2(k)
	i := 0
	for ; i+4 <= n; i += 4 {
		archsimd.LoadFloat64x2(dst[i:]).Add(kv.Mul(archsimd.LoadFloat64x2(a[i:]).Sub(cv))).Store(dst[i:])
		archsimd.LoadFloat64x2(dst[i+2:]).Add(kv.Mul(archsimd.LoadFloat64x2(a[i+2:]).Sub(cv))).Store(dst[i+2:])
	}
	addRowMinusGo(dst[i:], a[i:], c, k)
}

func subRow(dst, a []float64) {
	n := len(dst)
	a = a[:n]
	i := 0
	for ; i+4 <= n; i += 4 {
		archsimd.LoadFloat64x2(dst[i:]).Sub(archsimd.LoadFloat64x2(a[i:])).Store(dst[i:])
		archsimd.LoadFloat64x2(dst[i+2:]).Sub(archsimd.LoadFloat64x2(a[i+2:])).Store(dst[i+2:])
	}
	subRowGo(dst[i:], a[i:])
}

// Bytes 0, 8, 1, 9, ... 3, 11 to 0 ... 7.
var pairBytes = [16]int8{0, 8, 1, 9, 2, 10, 3, 11, -1, -1, -1, -1, -1, -1, -1, -1}

func shadowCov(cov, want []uint8, v []float64, inset bool) {
	n := len(cov)
	want, v = want[:n], v[:n]
	zero, one, half := archsimd.BroadcastFloat64x2(0), archsimd.BroadcastFloat64x2(1), archsimd.BroadcastFloat64x2(0.5)
	// A number below 2^52 added to it is the low bits of the sum.
	big := archsimd.BroadcastFloat64x2(1 << 52)
	flip, sign := zero, one
	if inset {
		flip, sign = one, archsimd.BroadcastFloat64x2(-1)
	}
	bits := big.ToBits()
	cover := func(v archsimd.Float64x2, w u64x2) u64x2 {
		s := flip.Add(sign.Mul(v.Max(zero).Min(one)))
		return s.Mul(w.Or(bits).BitsToFloat64().Sub(big)).Add(half).Floor().Add(big).ToBits()
	}
	low := archsimd.BroadcastUint64x2(0xff)
	order := archsimd.LoadInt8x16Array(&pairBytes)
	i := 0
	for ; i+8 <= n; i += 8 {
		w := archsimd.BroadcastUint64x2(binary.LittleEndian.Uint64(want[i:])).ReshapeToUint8s().ExtendLo8ToUint16()
		w0, w1 := w.ExtendLo4ToUint32(), w.ExtendHi4ToUint32()
		v := v[i:][:8]
		p0 := cover(archsimd.LoadFloat64x2(v), w0.ExtendLo2ToUint64()).And(low)
		p1 := cover(archsimd.LoadFloat64x2(v[2:]), w0.ExtendHi2ToUint64()).And(low)
		p2 := cover(archsimd.LoadFloat64x2(v[4:]), w1.ExtendLo2ToUint64()).And(low)
		p3 := cover(archsimd.LoadFloat64x2(v[6:]), w1.ExtendHi2ToUint64()).And(low)
		p := p0.Or(p1.ShiftAllLeft(8)).Or(p2.ShiftAllLeft(16)).Or(p3.ShiftAllLeft(24))
		binary.LittleEndian.PutUint64(cov[i:], p.ReshapeToUint8s().BitsToInt8().LookupOrZero(order).ToBits().ReshapeToUint64s().GetElem(0))
	}
	shadowCovGo(cov[i:], want[i:], v[i:], inset)
}
