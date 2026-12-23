package raster

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math"
	"math/bits"
	"math/rand/v2"
	"reflect"
	"slices"
	"testing"
)

// The kernels of this build give the bits of the reference ones. (They are
// the same functions but for GOEXPERIMENT=simd on wasm, where TestKernelsWasm
// runs these tests in node.)

// randBytes is n bytes where 0 and 255 are frequent, alone and in runs.
func randBytes(r *rand.Rand, n int) []uint8 {
	b := make([]uint8, n)
	for i := 0; i < n; {
		k, v := 1, uint8(r.Uint32())
		switch r.IntN(6) {
		case 0:
			k, v = 1+r.IntN(20), 0
		case 1:
			k, v = 1+r.IntN(20), 255
		}
		for ; k > 0 && i < n; k-- {
			b[i] = v
			i++
		}
	}
	return b
}

// randPixels is n valid premultiplied pixels.
func randPixels(r *rand.Rand, n int) []uint8 {
	b := randBytes(r, 4*n)
	alpha := randBytes(r, n)
	for i := range n {
		a := alpha[i]
		for c := range 3 {
			b[4*i+c] = min(b[4*i+c], a)
		}
		b[4*i+3] = a
	}
	return b
}

// inside returns a copy of b, exact or in a larger array whose other bytes
// a kernel must leave alone; check reports whether it did.
func inside(r *rand.Rand, b []uint8) (in []uint8, check func() bool) {
	pre, post := 4*r.IntN(4), 4*r.IntN(6)
	all := randBytes(r, pre+len(b)+post)
	copy(all[pre:], b)
	before := bytes.Clone(all)
	return all[pre : pre+len(b)], func() bool {
		return bytes.Equal(all[:pre], before[:pre]) && bytes.Equal(all[pre+len(b):], before[pre+len(b):])
	}
}

func TestKernels(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	rounds := 20000
	if testing.Short() {
		rounds = 4000
	}
	for range rounds {
		n := r.IntN(40)
		op, mask, other := randBytes(r, 1)[0], randBytes(r, n), randBytes(r, n)
		src, dst := randPixels(r, n), randPixels(r, n)
		if r.IntN(2) == 0 { // destinations need not be valid colors
			dst = randBytes(r, 4*n)
		}
		c := [4]uint8(randPixels(r, 1))
		check := func(name string, size int, ref, kernel func(out []uint8)) {
			t.Helper()
			want := bytes.Clone(dst[:size])
			got, untouched := inside(r, want)
			ref(want)
			kernel(got)
			if !bytes.Equal(got, want) {
				t.Fatalf("%s, %d pixels, op %d, color %v:\ndst  %v\nsrc  %v\nmask %v\ngot  %v\nwant %v", name, n, op, c, dst, src, mask, got, want)
			}
			if !untouched() {
				t.Fatalf("%s, %d pixels: it writes outside the row", name, n)
			}
		}
		check("blendSolid", 4*n, func(o []uint8) { blendSolidGo(o, c, mask) }, func(o []uint8) { blendSolid(o, c, mask) })
		check("blendPixels", 4*n, func(o []uint8) { blendPixelsGo(o, src, op, nil) }, func(o []uint8) { blendPixels(o, src, op, nil) })
		check("blendPixels masked", 4*n, func(o []uint8) { blendPixelsGo(o, src, op, mask) }, func(o []uint8) { blendPixels(o, src, op, mask) })
		var b1, b2 blitter
		check("blendColor", 4*n, func(o []uint8) { b1.blendColorGo(o, c, op) }, func(o []uint8) { b2.blendColor(o, c, op) })
		check("mulCov", n, func(o []uint8) { mulCovGo(o, mask, other) }, func(o []uint8) { mulCov(o, mask, other) })
		check("scaleCov", n, func(o []uint8) { scaleCovGo(o, mask, op) }, func(o []uint8) { scaleCov(o, mask, op) })
		check("reversePixels", 4*n, func(o []uint8) { reversePixelsGo(o, src) }, func(o []uint8) { reversePixels(o, src) })
	}
}

// Every source value, coverage and alpha over every destination.
func TestBlendKernelsExhaustive(t *testing.T) {
	step := 1
	if testing.Short() {
		step = 13
	}
	row, src := make([]uint8, 4*256), make([]uint8, 4*256)
	want := make([]uint8, 4*256)
	for a := 0; a <= 255; a += step {
		for cov := 0; cov <= 255; cov += 5 {
			for i := range 256 {
				d, s := uint8(i), uint8(i*a/255)
				copy(row[4*i:], []uint8{d, 255 - d, d ^ 0x55, 255 - d})
				copy(src[4*i:], []uint8{s, uint8(a), uint8(a) - s, uint8(a)})
			}
			copy(want, row)
			blendPixelsGo(want, src, uint8(cov), nil)
			blendPixels(row, src, uint8(cov), nil)
			if !bytes.Equal(row, want) {
				t.Fatalf("alpha %d, coverage %d", a, cov)
			}
		}
	}
}

// The division of blendCov: over every numerator, two steps of 255.
func TestDiv65025Lanes(t *testing.T) {
	for n := uint32(0); n <= 65025*255+32512; n++ {
		x := n + 1
		q := (x + (x+x>>8)>>8) >> 8
		if q > 65535 || (q+1+q>>8)>>8 != n/65025 {
			t.Fatalf("n = %d", n)
		}
	}
}

// rand16 is n values in 8.8 fixed point.
func rand16(r *rand.Rand, n int) []uint16 {
	out := make([]uint16, n)
	for i, v := range randBytes(r, n) {
		out[i] = uint16(v) << 8
		if v < 255 && r.IntN(3) > 0 {
			out[i] |= uint16(r.IntN(256))
		}
	}
	return out
}

func TestBlurKernels(t *testing.T) {
	r := rand.New(rand.NewPCG(5, 6))
	rounds := 20000
	if testing.Short() {
		rounds = 4000
	}
	same := func(name string, a, b any) {
		t.Helper()
		if !reflect.DeepEqual(a, b) {
			t.Fatalf("%s:\ngot  %v\nwant %v", name, b, a)
		}
	}
	for range rounds {
		n := 1 + r.IntN(40)
		// Rows of a vertical pass: the running sums hold box rows.
		m, a, b := fracBox(float64(r.IntN(200))/7 + 0.1)
		box := 4 + r.IntN(200)
		for k, name := range []string{"fracRow", "boxRow"} {
			size := box
			if k == 0 {
				size = 2*m + 1
			}
			sums := make([]uint32, n)
			lo, hi, top := rand16(r, n), rand16(r, n), rand16(r, n)
			for i := range sums {
				sums[i] = uint32(top[i]) + uint32(r.IntN(65281))*uint32(size-1)
				if r.IntN(4) == 0 {
					sums[i], top[i], lo[i], hi[i] = uint32(size)*65280, 65280, 65280, 65280
				}
			}
			s2, o1, o2 := slices.Clone(sums), make([]uint16, n), make([]uint16, n)
			if k == 0 {
				fracRowGo(o1, sums, lo, hi, top, a, b)
				fracRow(o2, s2, lo, hi, top, a, b)
			} else {
				rm, half := boxRecip(size)
				boxRowGo(o1, sums, hi, top, rm, half)
				boxRow(o2, s2, hi, top, rm, half)
			}
			same(name, o1, o2)
			same(name+" sums", sums, s2)
		}
		// Lines, with the padding that blurScratch.line gives.
		nch := 1 + 3*r.IntN(2)
		l, rr := r.IntN(20), 3+r.IntN(20)
		p := max(l, rr, m) + 2
		pad := rand16(r, (n+2*p)*nch)
		o1, o2 := make([]uint16, n*nch), make([]uint16, n*nch)
		boxLineGo(pad, o1, n, nch, p, l, rr)
		boxLine(pad, o2, n, nch, p, l, rr)
		same("boxLine", o1, o2)
		if nch == 4 {
			fracLine4Go(pad, o1, n, p, m, a, b)
			fracLine4(pad, o2, n, p, m, a, b)
			same("fracLine4", o1, o2)
		}
		ws, ok := appendTaps(nil, 0.3+r.Float64()*2, r.Float64(), -6, 6)
		if !ok {
			t.Fatal("no taps")
		}
		stride := n + r.IntN(9)
		rows := rand16(r, len(ws)*stride)
		t1, t2 := make([]uint16, n), make([]uint16, n)
		tapsRowGo(t1, rows, stride, ws)
		tapsRow(t2, rows, stride, ws)
		same("tapsRow", t1, t2)
		// Conversions.
		bytes8 := randBytes(r, n)
		w1, w2 := make([]uint16, n), make([]uint16, n)
		widen8Go(w1, bytes8)
		widen8(w2, bytes8)
		same("widen8", w1, w2)
		n1, n2 := make([]uint8, n), make([]uint8, n)
		narrow8Go(n1, t1)
		narrow8(n2, t1)
		same("narrow8", n1, n2)
		// Downsampling and interpolation.
		s1 := make([]uint64, n)
		for i := range s1 {
			s1[i] = spread16(r.Uint32()) * 63
		}
		s2, px := slices.Clone(s1), randBytes(r, 4*n)
		addRowGo(s1, px)
		addRow(s2, px)
		same("addRow", s1, s2)
		fx, fy := uint32(1)<<r.IntN(7), uint32(1)<<r.IntN(7)
		blocks := rand16(r, 4*(n+2))
		ux, wx := make([]uint32, n), make([]uint32, n)
		for i := range ux {
			ux[i], wx[i] = uint32(4*r.IntN(n+1)), uint32(r.IntN(int(2*fx)))
		}
		h1, h2, h3 := make([]uint64, 2*n), make([]uint64, 2*n), make([]uint64, 2*n)
		lerpBlocksGo(h1, blocks, ux, wx, 2*fx)
		lerpBlocks(h2, blocks, ux, wx, 2*fx)
		same("lerpBlocks", h1, h2)
		lerpBlocksGo(h3, rand16(r, len(blocks)), ux, wx, 2*fx)
		w := uint32(r.IntN(int(2 * fy)))
		shift := uint(bits.TrailingZeros32(2*fx) + bits.TrailingZeros32(2*fy) + 8)
		d1, d2 := make([]uint8, 4*n), make([]uint8, 4*n)
		lerpRowsGo(d1, h1, h3, 2*fy-w, w, shift)
		lerpRows(d2, h1, h3, 2*fy-w, w, shift)
		same("lerpRows", d1, d2)
		// Images.
		taps, img := make([]imageTap, n), randBytes(r, 4*(2+r.IntN(9)))
		for i := range taps {
			last := len(img)/4 - 1
			taps[i] = imageTap{off: int32(4 * r.IntN(last+1)), dx: 4, wx: uint32(r.IntN(256))}
			if int(taps[i].off) == 4*last {
				taps[i].dx, taps[i].wx = 0, 0
			}
		}
		v1, v2, v3 := make([]uint64, n), make([]uint64, n), make([]uint64, n)
		blendTapsGo(v1, img, taps)
		blendTaps(v2, img, taps)
		same("blendTaps", v1, v2)
		blendTapsGo(v3, randBytes(r, len(img)), taps)
		wy := uint64(r.IntN(256))
		lerpSourceGo(d1, v1, v3, wy)
		lerpSource(d2, v1, v3, wy)
		same("lerpSource", d1, d2)
	}
}

func TestShadowKernels(t *testing.T) {
	r := rand.New(rand.NewPCG(9, 10))
	for range 5000 {
		n := r.IntN(40)
		floats := func() []float64 {
			out := make([]float64, n)
			for i := range out {
				out[i] = r.Float64()*1.2 - 0.1
				if r.IntN(8) == 0 {
					out[i] = float64(r.IntN(3) - 1)
				}
			}
			return out
		}
		a, b, k, c := floats(), floats(), r.Float64()*2-1, float64(r.IntN(2))
		d1 := floats()
		d2 := slices.Clone(d1)
		same := func(name string) {
			t.Helper()
			for i := range d1 {
				if math.Float64bits(d1[i]) != math.Float64bits(d2[i]) {
					t.Fatalf("%s: value %d of %d is %v, want %v", name, i, n, d2[i], d1[i])
				}
			}
		}
		addRowTimesGo(d1, a, k)
		addRowTimes(d2, a, k)
		same("addRowTimes")
		addRowDiffGo(d1, a, b, k)
		addRowDiff(d2, a, b, k)
		same("addRowDiff")
		addRowMinusGo(d1, a, c, k)
		addRowMinus(d2, a, c, k)
		same("addRowMinus")
		subRowGo(d1, b)
		subRow(d2, b)
		same("subRow")
		scaleRowGo(d1, a, k)
		scaleRow(d2, a, k)
		same("scaleRow")
		want, c1, c2 := randBytes(r, n), make([]uint8, n), make([]uint8, n)
		for i, w := range want {
			// Halves, where rounding turns.
			if w != 0 && r.IntN(4) == 0 {
				a[i] = (float64(r.IntN(int(w))) + 0.5) / float64(w)
			}
		}
		inset := r.IntN(2) == 0
		shadowCovGo(c1, want, a, inset)
		shadowCov(c2, want, a, inset)
		if !bytes.Equal(c1, c2) {
			t.Fatalf("shadowCov(%v, %v, %v) = %v, want %v", want, a, inset, c2, c1)
		}
	}
}

func BenchmarkKernels(b *testing.B) {
	r := rand.New(rand.NewPCG(3, 4))
	for _, n := range []int{1, 6, 24, 400} {
		row, mask := randPixels(r, n), make([]uint8, n)
		src := make([]uint8, 4*n)
		for i := range n {
			mask[i] = uint8(1 + r.IntN(254))
			binary.LittleEndian.PutUint32(src[4*i:], 0x80402010)
		}
		c := [4]uint8{0x10, 0x20, 0x40, 0x80}
		var bl blitter
		for _, k := range []struct {
			name string
			f    func()
		}{
			{"blendSolid", func() { blendSolid(row, c, mask) }},
			{"blendPixels", func() { blendPixels(row, src, 255, nil) }},
			{"blendPixels_masked", func() { blendPixels(row, src, 255, mask) }},
			{"blendColor", func() { bl.blendColor(row, c, 255) }},
			{"mulCov", func() { mulCov(row[:n], mask, mask) }},
		} {
			b.Run(fmt.Sprintf("%s/%d", k.name, n), func(b *testing.B) {
				for b.Loop() {
					k.f()
				}
				b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N)/float64(n), "ns/px")
			})
		}
	}
}
