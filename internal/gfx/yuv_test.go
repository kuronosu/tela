package gfx

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math"
	"math/rand/v2"
	"runtime"
	"strings"
	"testing"
)

// The tests of the YUV conversion compute what it should give from the
// standards, with float64 code of their own: the forward matrix of H.273 for
// the samples of known colors, its inverse for the colors of any samples,
// and the bilinear, centred upsampling of chroma from sample positions.

// spec is a matrix as the standards write it.
type spec struct {
	m      YUVMatrix
	kr, kb float64
}

var specs = []spec{{BT601, 0.299, 0.114}, {BT709, 0.2126, 0.0722}, {BT2020, 0.2627, 0.0593}}

// quantize returns the n-bit samples of R'G'B' in [0, 1] (H.273, equations 23
// to 25 and 38 to 43).
func (s spec) quantize(r, g, b float64, n int, full bool) (y, cb, cr int) {
	ey := s.kr*r + (1-s.kr-s.kb)*g + s.kb*b
	pb := (b - ey) / (2 * (1 - s.kb))
	pr := (r - ey) / (2 * (1 - s.kr))
	if full {
		scale := float64(int(1)<<n - 1)
		mid := float64(int(1) << (n - 1))
		return int(math.Round(scale * ey)), int(math.Round(scale*pb + mid)), int(math.Round(scale*pr + mid))
	}
	k := float64(int(1) << (n - 8))
	return int(math.Round((219*ey + 16) * k)), int(math.Round((224*pb + 128) * k)), int(math.Round((224*pr + 128) * k))
}

// decode returns 255 times R', G' and B' of samples, whose chroma may be a
// fraction (an upsampled value), unrounded and unclamped.
func (s spec) decode(y, cb, cr float64, n int, full bool) [3]float64 {
	var ey, pb, pr float64
	if full {
		scale := float64(int(1)<<n - 1)
		mid := float64(int(1) << (n - 1))
		ey, pb, pr = y/scale, (cb-mid)/scale, (cr-mid)/scale
	} else {
		k := float64(int(1) << (n - 8))
		ey, pb, pr = (y/k-16)/219, (cb/k-128)/224, (cr/k-128)/224
	}
	r := ey + 2*(1-s.kr)*pr
	b := ey + 2*(1-s.kb)*pb
	g := (ey - s.kr*r - s.kb*b) / (1 - s.kr - s.kb)
	return [3]float64{255 * r, 255 * g, 255 * b}
}

// yuvSlack is how far from the exact value the conversion may be: it is
// stated in the package's documentation.
const yuvSlack = 0.06

// agrees reports whether an 8-bit result is the exact value e (255 times a
// channel) rounded and clamped, or, where e is within yuvSlack of a half, the
// value on the other side.
func agrees(got uint8, e float64) bool {
	e = min(max(e, 0), 255)
	if int(got) == int(math.Floor(e+0.5)) {
		return true
	}
	frac := e - math.Floor(e)
	return math.Abs(frac-0.5) <= yuvSlack && math.Abs(float64(got)-e) < 0.5+yuvSlack
}

// planes returns a picture of the layout chroma of n-bit samples given per
// pixel, with rows padded beyond their samples to test strides.
func planes(w, h int, chroma YUVChroma, n int, sample func(plane, x, y int) int) *YUV {
	p := &YUV{Width: w, Height: h, Chroma: chroma, Depth: n}
	bps := p.SampleBytes()
	for i := range p.NumPlanes() {
		pw, ph := p.PlaneSize(i)
		stride := pw*bps + 3 + i
		buf := make([]byte, ph*stride)
		for k := range buf {
			buf[k] = 0xa5 // padding that must not be read
		}
		for y := range ph {
			for x := range pw {
				v := sample(i, x, y)
				if bps == 1 {
					buf[y*stride+x] = byte(v)
				} else {
					// The bits above n are garbage, which must be ignored.
					binary.LittleEndian.PutUint16(buf[y*stride+2*x:], uint16(v)|0xa000)
				}
			}
		}
		p.Planes[i], p.Stride[i] = buf, stride
	}
	return p
}

func toRGBA(t *testing.T, p *YUV) []byte {
	t.Helper()
	if err := p.Check(); err != nil {
		t.Fatal(err)
	}
	dst := make([]byte, 4*p.Width*p.Height)
	if err := p.ToRGBA(dst); err != nil {
		t.Fatal(err)
	}
	return dst
}

// TestYUVBars converts the 75% color bars (ITU-R BT.801's, as every test
// pattern generator draws them) for each matrix, range and depth, and
// expects the colors the standards give their samples. The bars are 8
// pixels wide in 4:2:0, so that the chroma of their insides is their own.
func TestYUVBars(t *testing.T) {
	bars := [8][3]float64{
		{0.75, 0.75, 0.75}, {0.75, 0.75, 0}, {0, 0.75, 0.75}, {0, 0.75, 0},
		{0.75, 0, 0.75}, {0.75, 0, 0}, {0, 0, 0.75}, {0, 0, 0},
	}
	for _, s := range specs {
		for _, full := range []bool{false, true} {
			for _, n := range []int{8, 10, 12} {
				t.Run(fmt.Sprintf("%v_full=%v_%d", s.m, full, n), func(t *testing.T) {
					const bw, h = 8, 4
					var ys, cbs, crs [8]int
					for i, c := range bars {
						ys[i], cbs[i], crs[i] = s.quantize(c[0], c[1], c[2], n, full)
					}
					p := planes(8*bw, h, YUV420, n, func(plane, x, y int) int {
						if plane == 0 {
							return ys[x/bw]
						}
						return [3][8]int{{}, cbs, crs}[plane][2*x/bw]
					})
					p.Matrix, p.Full = s.m, full
					got := toRGBA(t, p)
					for i := range bars {
						e := s.decode(float64(ys[i]), float64(cbs[i]), float64(crs[i]), n, full)
						for _, x := range []int{i*bw + 2, i*bw + 5} { // inside the bar
							for y := range h {
								px := got[4*(y*p.Width+x):]
								for c := range 3 {
									if !agrees(px[c], e[c]) {
										t.Errorf("bar %d (samples %d %d %d) at %d,%d: channel %d = %d, the standard gives %.3f", i, ys[i], cbs[i], crs[i], x, y, c, px[c], e[c])
									}
								}
								if px[3] != 255 {
									t.Errorf("bar %d: alpha %d", i, px[3])
								}
							}
						}
						// 75% of 255 is 191.25; the quantized samples land on 191 or
						// next to it.
						for c := range 3 {
							if v := got[4*(i*bw+2)+c]; bars[i][c] == 0.75 && (v < 189 || v > 193) || bars[i][c] == 0 && v > 2 {
								t.Errorf("bar %d: channel %d = %d, far from %g", i, c, v, 255*bars[i][c])
							}
						}
					}
				})
			}
		}
	}
}

// upsample returns the chroma of a plane of size cw x ch at the luma sample
// (x, y) of a picture of w x h: bilinear between the chroma samples whose
// centres are about it, the centre of chroma sample c being the centre of the
// luma samples it covers.
func upsample(c func(x, y int) int, x, y, w, h, cw, ch int) float64 {
	pos := func(v, n, cn int) (int, int, float64) {
		if cn == n {
			return v, v, 0
		}
		// Chroma sample k covers luma samples 2k and 2k+1, centred at 2k+0.5
		// (in luma sample units, from the first sample's centre).
		f := (float64(v) - 0.5) / 2
		i := math.Floor(f)
		lo, hi := int(i), int(i)+1
		return max(lo, 0), min(hi, cn-1), f - i
	}
	x0, x1, fx := pos(x, w, cw)
	y0, y1, fy := pos(y, h, ch)
	top := (1-fx)*float64(c(x0, y0)) + fx*float64(c(x1, y0))
	bot := (1-fx)*float64(c(x0, y1)) + fx*float64(c(x1, y1))
	return (1-fy)*top + fy*bot
}

// reference converts p with float64 code of its own (the upsampling of
// upsample, the matrix of decode).
func reference(p *YUV) [][3]float64 {
	s := specs[p.Matrix-1]
	read := func(i, x, y int) int {
		row := p.Planes[i][y*p.Stride[i]:]
		if p.Depth == 8 {
			return int(row[x])
		}
		return int(binary.LittleEndian.Uint16(row[2*x:])) & (1<<p.Depth - 1)
	}
	cw, ch := p.ChromaSize()
	out := make([][3]float64, p.Width*p.Height)
	for y := range p.Height {
		for x := range p.Width {
			yv := float64(read(0, x, y))
			cb, cr := float64(int(1)<<(p.Depth-1)), float64(int(1)<<(p.Depth-1))
			if p.Chroma != YUV400 {
				cb = upsample(func(x, y int) int { return read(1, x, y) }, x, y, p.Width, p.Height, cw, ch)
				cr = upsample(func(x, y int) int { return read(2, x, y) }, x, y, p.Width, p.Height, cw, ch)
			}
			e := s.decode(yv, cb, cr, p.Depth, p.Full)
			if p.Chroma == YUV400 {
				g := e[0] // the neutral chroma: R = G = B
				e = [3]float64{g, g, g}
			}
			out[y*p.Width+x] = e
		}
	}
	return out
}

// checkReference compares a conversion with reference.
func checkReference(t *testing.T, p *YUV) {
	t.Helper()
	got := toRGBA(t, p)
	want := reference(p)
	bad := 0
	for i, e := range want {
		for c := range 3 {
			if !agrees(got[4*i+c], e[c]) && bad < 5 {
				bad++
				t.Errorf("%v %v full=%v %d bits %dx%d: pixel %d,%d channel %d = %d, the reference gives %.3f",
					p.Chroma, p.Matrix, p.Full, p.Depth, p.Width, p.Height, i%p.Width, i/p.Width, c, got[4*i+c], e[c])
			}
		}
		if got[4*i+3] != 255 {
			t.Fatalf("pixel %d: alpha %d", i, got[4*i+3])
		}
	}
}

// TestYUVLayouts converts random pictures of every layout, odd and tiny sizes
// included, at every depth, matrix and range, and compares them with the
// reference: the upsampling and its clamping at the edges.
func TestYUVLayouts(t *testing.T) {
	rng := rand.New(rand.NewPCG(3, 4))
	sizes := [][2]int{{1, 1}, {2, 1}, {1, 2}, {3, 3}, {5, 2}, {2, 7}, {17, 9}, {64, 33}}
	for chroma := YUV420; chroma <= YUV400; chroma++ {
		for _, n := range []int{8, 9, 10, 12} {
			for _, sz := range sizes {
				for _, s := range specs {
					full := rng.IntN(2) == 0
					p := planes(sz[0], sz[1], chroma, n, func(int, int, int) int { return rng.IntN(1 << n) })
					p.Matrix, p.Full = s.m, full
					checkReference(t, p)
				}
			}
		}
	}
}

// TestYUVUpsampling checks the weights with a picture whose chroma is one
// sample apart from a neutral field: its neighbours get a quarter, three
// quarters and the products of those.
func TestYUVUpsampling(t *testing.T) {
	// Full-range BT.601 at 8 bits, luma 128: B - 128 is cBU times the chroma
	// difference, so the weights show in blue.
	p := planes(8, 8, YUV420, 8, func(plane, x, y int) int {
		switch {
		case plane == 0:
			return 128
		case plane == 1 && x == 1 && y == 1:
			return 128 + 64
		}
		return 128
	})
	p.Matrix, p.Full = BT601, true
	got := toRGBA(t, p)
	// The chroma sample (1, 1) covers luma 2..3; luma 1 and 4 get a quarter of
	// it along each axis.
	w := [8]float64{0, 0.25, 0.75, 0.75, 0.25, 0, 0, 0}
	for y := range 8 {
		for x := range 8 {
			e := 128 + 64*w[x]*w[y]*2*(1-0.114)
			if b := got[4*(y*8+x)+2]; !agrees(b, e) {
				t.Errorf("blue at %d,%d = %d, want %.3f", x, y, b, e)
			}
		}
	}
}

// TestYUVPrecision compares random 4:4:4 samples, the extremes included, with
// the exact formula, and the coefficients with their real values: the
// documented bound, and no overflow of 32-bit integers.
func TestYUVPrecision(t *testing.T) {
	rng := rand.New(rand.NewPCG(5, 6))
	for _, s := range specs {
		for _, full := range []bool{false, true} {
			for n := 8; n <= 12; n++ {
				top := 1<<n - 1
				vals := func(i int) int {
					switch i % 7 {
					case 0:
						return 0
					case 1:
						return top
					}
					return rng.IntN(top + 1)
				}
				p := planes(97, 61, YUV444, n, func(_, _, _ int) int { return vals(rng.IntN(1 << 20)) })
				p.Matrix, p.Full = s.m, full
				checkReference(t, p)

				// The largest error of the coefficients over the range of the
				// samples, in levels, and the largest sum before the shift.
				k := p.Coefficients()
				var ys, cs float64
				if full {
					ys, cs = float64(top), float64(top)
				} else {
					ys, cs = float64(int(219)<<(n-8)), float64(int(224)<<(n-8))
				}
				kg := 1 - s.kr - s.kb
				exact := [5]float64{
					255 / ys,
					255 * 2 * (1 - s.kr) / cs / 16,
					255 * 2 * s.kb * (1 - s.kb) / kg / cs / 16,
					255 * 2 * s.kr * (1 - s.kr) / kg / cs / 16,
					255 * 2 * (1 - s.kb) / cs / 16,
				}
				coef := [5]int32{k.Y, k.RV, k.GU, k.GV, k.BU}
				maxDY := float64(top)
				maxDC := float64(int(16) << (n - 1))
				var errs [5]float64
				for i := range coef {
					errs[i] = math.Abs(float64(coef[i])/(1<<20) - exact[i])
				}
				worst := errs[0]*maxDY + max(errs[1]*maxDC, errs[2]*maxDC+errs[3]*maxDC, errs[4]*maxDC)
				if worst > yuvSlack {
					t.Errorf("%v full=%v %d bits: the coefficients are up to %.4f levels off, more than the documented %g", s.m, full, n, worst, yuvSlack)
				}
				big := int64(k.Y)*int64(top) + int64(max(k.RV, k.BU, k.GU+k.GV))*int64(16<<(n-1)) + 1<<19
				if big >= 1<<30 {
					t.Errorf("%v full=%v %d bits: a sum reaches %d, beyond 2^30", s.m, full, n, big)
				}
			}
		}
	}
}

// TestYUVBands checks that the bands converted in parallel give the pixels of
// one band.
func TestYUVBands(t *testing.T) {
	rng := rand.New(rand.NewPCG(7, 8))
	p := planes(321, 203, YUV420, 10, func(int, int, int) int { return rng.IntN(1 << 10) })
	p.Matrix = BT709
	old := runtime.GOMAXPROCS(1)
	one := toRGBA(t, p)
	runtime.GOMAXPROCS(7)
	seven := toRGBA(t, p)
	runtime.GOMAXPROCS(old)
	if !bytes.Equal(one, seven) {
		t.Error("the conversion in 7 bands differs from the one in 1")
	}
}

// TestYUVCheck checks what Check refuses, and what ToRGBA does with a
// destination of the wrong size.
func TestYUVCheck(t *testing.T) {
	ok := func() *YUV {
		p := planes(5, 3, YUV420, 10, func(int, int, int) int { return 512 })
		p.Matrix = BT709
		return p
	}
	if err := ok().Check(); err != nil {
		t.Fatalf("a valid picture: %v", err)
	}
	cases := []struct {
		edit func(p *YUV)
		want string
	}{
		{func(p *YUV) { p.Width = 0 }, "nothing to show"},
		{func(p *YUV) { p.Height = 1 << 17 }, "larger than 65536"},
		{func(p *YUV) { p.Chroma = 9 }, "chroma layout"},
		{func(p *YUV) { p.Depth = 16 }, "8 to 12"},
		{func(p *YUV) { p.Depth = 7 }, "8 to 12"},
		{func(p *YUV) { p.Matrix = 0 }, "matrix"},
		{func(p *YUV) { p.Stride[0] = 9 }, "the Y plane has a stride of 9"},
		{func(p *YUV) { p.Planes[2] = p.Planes[2][:5] }, "the Cr plane has 5 bytes"},
		{func(p *YUV) { p.Planes[1] = nil }, "the Cb plane has 0 bytes"},
		// (h-1)*stride overflows int: the plane must still be refused.
		{func(p *YUV) { p.Stride[0] = 1 << 62 }, "the Y plane has"},
		{func(p *YUV) { p.Stride[0] = math.MaxInt }, "the Y plane has"},
	}
	for _, c := range cases {
		p := ok()
		c.edit(p)
		if err := p.Check(); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%q: Check = %v", c.want, err)
		}
	}
	// A monochrome picture needs no chroma planes.
	p := ok()
	p.Chroma, p.Planes[1], p.Planes[2] = YUV400, nil, nil
	if err := p.Check(); err != nil {
		t.Errorf("mono: %v", err)
	}
	if err := ok().ToRGBA(make([]byte, 4)); err == nil {
		t.Error("ToRGBA into 4 bytes: no error")
	}
}

// TestYUVImage checks the Image of NewYUVImage: opaque, of its stream, its
// pixels converted once.
func TestYUVImage(t *testing.T) {
	p := planes(4, 2, YUV444, 8, func(plane, x, y int) int { return [3]int{235, 128, 128}[plane] })
	p.Matrix = BT709
	img := NewYUVImage(p, 7)
	if opaque, known := img.KnownOpaque(); !opaque || !known {
		t.Error("a YUV image is not known to be opaque")
	}
	if img.Stream() != 7 || img.Width() != 4 || img.Height() != 2 {
		t.Errorf("stream %d, size %dx%d", img.Stream(), img.Width(), img.Height())
	}
	if ext, ok := img.External().(YUVExternal); !ok || ext.YUV() != p {
		t.Error("the image's content does not give its picture")
	}
	for i, v := range img.Pix() {
		if v != 255 {
			t.Fatalf("byte %d of limited-range white is %d", i, v)
		}
	}
}

// BenchmarkYUV measures ToRGBA on frames of 1080p and 4K in 4:2:0 at 8 and 10
// bits; run with -cpu 1,4 for one goroutine and four.
func BenchmarkYUV(b *testing.B) {
	for _, sz := range [][2]int{{1920, 1080}, {3840, 2160}} {
		for _, n := range []int{8, 10} {
			b.Run(fmt.Sprintf("%dx%d_%dbit", sz[0], sz[1], n), func(b *testing.B) {
				rng := rand.New(rand.NewPCG(1, 2))
				p := planes(sz[0], sz[1], YUV420, n, func(int, int, int) int { return 16 + rng.IntN(200)<<(n-8) })
				p.Matrix = BT709
				dst := make([]byte, 4*sz[0]*sz[1])
				b.SetBytes(int64(len(dst)))
				b.ResetTimer()
				for b.Loop() {
					if err := p.ToRGBA(dst); err != nil {
						b.Fatal(err)
					}
				}
			})
		}
	}
}
