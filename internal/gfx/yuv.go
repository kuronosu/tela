package gfx

import (
	"encoding/binary"
	"errors"
	"fmt"
	"runtime"
	"sync"
)

// Pictures in Y'CbCr planes (ADR-342): the frames of a video, which a
// texture shows without converting them first. YUV describes the planes;
// their conversion to RGBA is specified here, in integers, and computed by
// ToRGBA for the CPU rasterizer and by the GPU's quad shader
// (internal/gfx/gpu, shaders/quad.frag) for the pixels it samples: the two
// give the same values on every machine.
//
// # The conversion
//
// The picture has Width x Height luma samples Y. The chroma planes Cb and Cr
// have half the width (YUV420, YUV422), half the height (YUV420, YUV440) or
// the full size (YUV444), halves rounded up; YUV400 has none. Samples have
// Depth bits, n from 8 to 12; above 8 each is two bytes, little-endian, and
// the bits above n are ignored.
//
// Chroma is sited at the centre of the luma samples it covers (MPEG-1 and
// JPEG siting) and upsampled bilinearly: along a halved axis, the luma
// sample x lies at chroma coordinate (2x-1)/4, between the chroma samples
// floor((2x-1)/4) and the next, which get the weights 4-f and f in quarters,
// f = (2x-1) mod 4 (1 for an odd x, 3 for an even one); an index outside the
// plane is clamped to its edge. Along a full axis, the sample x has the
// weight 4. So each luma sample gets, per chroma plane, a sum S of chroma
// samples with weights that total 16.
//
// The matrix is ITU-T H.273's (equations 38 to 40 for limited range, 41 to 43
// for full), with Kr and Kb as written in the standards:
//
//	BT.601  Kr = 0.299   Kb = 0.114
//	BT.709  Kr = 0.2126  Kb = 0.0722
//	BT.2020 Kr = 0.2627  Kb = 0.0593 (non-constant luminance)
//
// and Kg = 1 - Kr - Kb. With the luma range Ys and the chroma range Cs (219
// and 224 times 2^(n-8) in limited range, 2^n - 1 for both in full range), the
// coefficients are those of 8-bit output, rounded (half up) to integers:
//
//	cY = round(2^20 * 255 / Ys)
//	cRV = round(2^16 * 255 * 2(1-Kr) / Cs)
//	cGU = round(2^16 * 255 * 2Kb(1-Kb)/Kg / Cs)
//	cGV = round(2^16 * 255 * 2Kr(1-Kr)/Kg / Cs)
//	cBU = round(2^16 * 255 * 2(1-Kb) / Cs)
//
// computed exactly, in integers, from the decimals above. With
// dY = Y - 16*2^(n-8) (limited range) or Y (full range), and
// U = S(Cb) - 16*2^(n-1), V = S(Cr) - 16*2^(n-1):
//
//	R = clamp((cY*dY + cRV*V + 2^19) >> 20)
//	G = clamp((cY*dY - cGU*U - cGV*V + 2^19) >> 20)
//	B = clamp((cY*dY + cBU*U + 2^19) >> 20)
//
// where >> is an arithmetic shift (a floor) and clamp keeps 0 to 255; YUV400
// gives R = G = B = clamp((cY*dY + 2^19) >> 20). Every pixel is opaque: alpha
// is 255, so the colors are premultiplied as they are. Every term fits a
// signed 32-bit integer for any input (below 2^30), so the GPU computes the
// same values.
//
// The result is within 0.06 of a level of the exact real formula (the
// coefficients' rounding, at 12 bits), so it is the rounded exact value but
// where that is within 0.06 of a half (TestYUVPrecision). The R'G'B' values
// are shown as sRGB's: no transfer function or primaries are converted,
// as most players do for BT.601 and BT.709 (BT.2020 is not gamut mapped).

// YUVChroma is the layout of the chroma planes of a YUV picture.
type YUVChroma uint8

// The chroma layouts.
const (
	YUV420 YUVChroma = iota // half the width and the height
	YUV422                  // half the width, the full height
	YUV440                  // the full width, half the height
	YUV444                  // the full size
	YUV400                  // no chroma: monochrome
)

func (c YUVChroma) String() string {
	switch c {
	case YUV420:
		return "4:2:0"
	case YUV422:
		return "4:2:2"
	case YUV440:
		return "4:4:0"
	case YUV444:
		return "4:4:4"
	case YUV400:
		return "4:0:0"
	}
	return fmt.Sprintf("YUVChroma(%d)", uint8(c))
}

// halves reports whether the chroma planes have half the width (x) and half
// the height (y) of the luma plane.
func (c YUVChroma) halves() (x, y bool) {
	return c == YUV420 || c == YUV422, c == YUV420 || c == YUV440
}

// YUVMatrix is the matrix of a conversion from Y'CbCr to R'G'B'.
type YUVMatrix uint8

// The matrices.
const (
	BT601  YUVMatrix = iota + 1 // ITU-R BT.601 (SMPTE 170M)
	BT709                       // ITU-R BT.709
	BT2020                      // ITU-R BT.2020, non-constant luminance
)

func (m YUVMatrix) String() string {
	switch m {
	case BT601:
		return "BT.601"
	case BT709:
		return "BT.709"
	case BT2020:
		return "BT.2020"
	}
	return fmt.Sprintf("YUVMatrix(%d)", uint8(m))
}

// kr and kb return the matrix's Kr and Kb in ten thousandths.
func (m YUVMatrix) krkb() (kr, kb int64) {
	switch m {
	case BT709:
		return 2126, 722
	case BT2020:
		return 2627, 593
	}
	return 2990, 1140
}

// YUV is a picture in Y'CbCr planes. The planes are the owner's memory:
// nothing here writes them, and ToRGBA and the GPU read them while they draw
// an image of the picture.
type YUV struct {
	// Width and Height are the size in luma samples, at least 1.
	Width, Height int
	Chroma        YUVChroma
	// Depth is the bits of a sample, 8 to 12.
	Depth int
	// Planes are Y, Cb and Cr (only Y for YUV400), and Stride the bytes from a
	// row of a plane to the next.
	Planes [3][]byte
	Stride [3]int
	Matrix YUVMatrix
	// Full is full range: the samples span 0 to 2^n - 1, instead of the
	// limited range of studio video (16 to 235, and 240 for chroma, at 8
	// bits).
	Full bool
}

// ChromaSize returns the size of the chroma planes in samples; zero for
// YUV400.
func (p *YUV) ChromaSize() (w, h int) {
	if p.Chroma == YUV400 {
		return 0, 0
	}
	w, h = p.Width, p.Height
	hx, hy := p.Chroma.halves()
	if hx {
		w = (w + 1) / 2
	}
	if hy {
		h = (h + 1) / 2
	}
	return w, h
}

// PlaneSize returns the size of plane i (0 for Y, 1 and 2 for Cb and Cr) in
// samples.
func (p *YUV) PlaneSize(i int) (w, h int) {
	if i == 0 {
		return p.Width, p.Height
	}
	return p.ChromaSize()
}

// NumPlanes returns how many planes the picture has: 1 for YUV400, else 3.
func (p *YUV) NumPlanes() int {
	if p.Chroma == YUV400 {
		return 1
	}
	return 3
}

// SampleBytes returns the bytes of a sample: 1 at 8 bits, else 2.
func (p *YUV) SampleBytes() int {
	if p.Depth > 8 {
		return 2
	}
	return 1
}

// Check returns an error that says what is wrong with p: a size, a layout, a
// depth or a matrix out of range, or a plane too short for its size and
// stride.
func (p *YUV) Check() error {
	switch {
	case p.Width < 1 || p.Height < 1:
		return fmt.Errorf("a picture of %dx%d pixels has nothing to show", p.Width, p.Height)
	case p.Width > 1<<16 || p.Height > 1<<16:
		return fmt.Errorf("a picture of %dx%d pixels is larger than 65536 along a side", p.Width, p.Height)
	case p.Chroma > YUV400:
		return fmt.Errorf("the chroma layout %v is not one of 4:2:0, 4:2:2, 4:4:0, 4:4:4 and mono", p.Chroma)
	case p.Depth < 8 || p.Depth > 12:
		return fmt.Errorf("a depth of %d bits: it is 8 to 12", p.Depth)
	case p.Matrix < BT601 || p.Matrix > BT2020:
		return fmt.Errorf("the matrix %v is not BT.601, BT.709 or BT.2020", p.Matrix)
	}
	names := [3]string{"Y", "Cb", "Cr"}
	for i := range p.NumPlanes() {
		w, h := p.PlaneSize(i)
		row := w * p.SampleBytes()
		switch s := p.Stride[i]; {
		case s < row:
			return fmt.Errorf("the %s plane has a stride of %d bytes, less than its rows of %d samples of %d bytes", names[i], s, w, p.SampleBytes())
		// Not (h-1)*s+row > len: a huge stride overflows it and passes.
		case len(p.Planes[i]) < row || (h > 1 && s > (len(p.Planes[i])-row)/(h-1)):
			return fmt.Errorf("the %s plane has %d bytes, fewer than its %d rows of %d bytes with a stride of %d take", names[i], len(p.Planes[i]), h, row, s)
		}
	}
	return nil
}

// errYUV is returned by ToRGBA for a destination of the wrong size.
var errYUV = errors.New("gfx: YUV.ToRGBA: the destination does not hold 4*Width*Height bytes")

// YUVCoefficients are the integers of a conversion (see "The conversion"):
// with dY = Y - YOffset, U = S(Cb) - 16*COffset and V = S(Cr) - 16*COffset,
//
//	R = clamp((Y*dY + RV*V + 1<<19) >> 20)
//	G = clamp((Y*dY - GU*U - GV*V + 1<<19) >> 20)
//	B = clamp((Y*dY + BU*U + 1<<19) >> 20)
//
// Mask keeps the Depth low bits of a sample.
type YUVCoefficients struct {
	Y, RV, GU, GV, BU int32
	YOffset, COffset  int32
	Mask              int32
}

// Coefficients returns the integers of p's conversion.
func (p *YUV) Coefficients() YUVCoefficients {
	return yuvCoefficients(p.Matrix, p.Full, p.Depth)
}

func yuvCoefficients(m YUVMatrix, full bool, depth int) YUVCoefficients {
	const d = 10000
	kr, kb := m.krkb()
	kg := d - kr - kb
	var ys, cs int64
	if full {
		ys = 1<<depth - 1
		cs = ys
	} else {
		ys = 219 << (depth - 8)
		cs = 224 << (depth - 8)
	}
	// round returns num/den rounded half up, for positive values.
	round := func(num, den int64) int32 { return int32((2*num + den) / (2 * den)) }
	k := YUVCoefficients{
		Y:       round(255<<20, ys),
		RV:      round(255<<16*2*(d-kr), d*cs),
		GU:      round(255<<16*2*kb*(d-kb), d*kg*cs),
		GV:      round(255<<16*2*kr*(d-kr), d*kg*cs),
		BU:      round(255<<16*2*(d-kb), d*cs),
		COffset: 1 << (depth - 1),
		Mask:    1<<depth - 1,
	}
	if !full {
		k.YOffset = 16 << (depth - 8)
	}
	return k
}

// yuvBandRows is the fewest rows a goroutine of ToRGBA converts.
const yuvBandRows = 16

// ToRGBA converts the picture into dst, premultiplied RGBA8 with 4*Width bytes
// per row, in bands of rows converted in parallel by up to GOMAXPROCS
// goroutines. p must be valid (Check). It returns an error, and writes
// nothing, when dst is not 4*Width*Height bytes long.
//
// A 1920x1080 4:2:0 frame at 8 bits takes 12.5 ms on one core of an
// i5-10400 and 3.3 ms on four, a 3840x2160 one 50 and 13 ms; 10 bits take
// a third more (BenchmarkYUV).
func (p *YUV) ToRGBA(dst []byte) error {
	if len(dst) != 4*p.Width*p.Height {
		return errYUV
	}
	k := p.Coefficients()
	n := min(runtime.GOMAXPROCS(0), (p.Height+yuvBandRows-1)/yuvBandRows)
	if n <= 1 {
		p.convertRows(dst, 0, p.Height, &k)
		return nil
	}
	var wg sync.WaitGroup
	for i := range n {
		y0, y1 := p.Height*i/n, p.Height*(i+1)/n
		wg.Go(func() { p.convertRows(dst, y0, y1, &k) })
	}
	wg.Wait()
	return nil
}

// convertRows converts the rows y0 to y1-1 into dst.
//
// The chroma terms are computed per chroma sample of the row, after the
// vertical weights (4 in total), as the products of the coefficients; the
// horizontal weights (4 in total) then sum them per pixel. The integers are
// exact, so the order of the sums does not change the result.
//
// perf: 8 bytes at a time, or the assembly of a SIMD port, would be several
// times faster; the scratch rows could be pooled.
func (p *YUV) convertRows(dst []byte, y0, y1 int, k *YUVCoefficients) {
	w := p.Width
	cw, _ := p.ChromaSize()
	yt := make([]int32, w)
	var tr, tg, tb []int32
	if p.Chroma != YUV400 {
		tr, tg, tb = make([]int32, cw), make([]int32, cw), make([]int32, cw)
	}
	hx, _ := p.Chroma.halves()
	for y := y0; y < y1; y++ {
		p.lumaTerms(yt, y, k)
		out := dst[4*w*y : 4*w*(y+1)]
		switch {
		case p.Chroma == YUV400:
			for x, t := range yt {
				v := uint32(sat8[(t>>20)&satMask])
				binary.LittleEndian.PutUint32(out[4*x:], v|v<<8|v<<16|0xff000000)
			}
		case hx:
			p.chromaTerms(tr, tg, tb, y, k)
			pairRow(out, yt, tr, tg, tb)
		default:
			p.chromaTerms(tr, tg, tb, y, k)
			tr, tg, tb := tr[:w], tg[:w], tb[:w]
			for x, t := range yt {
				binary.LittleEndian.PutUint32(out[4*x:], pixel(t+4*tr[x], t-4*tg[x], t+4*tb[x]))
			}
		}
	}
}

// pairRow writes a row whose chroma is halved horizontally: luma sample 2c
// takes a quarter of chroma sample c-1 and three of c, luma sample 2c+1 three
// quarters of c and one of c+1, the samples beyond the row clamped to it.
func pairRow(out []byte, yt, tr, tg, tb []int32) {
	n := len(tr)
	tg, tb = tg[:n], tb[:n]
	w := len(yt)
	pr, pg, pb := tr[0], tg[0], tb[0] // chroma sample c-1
	cr, cg, cb := pr, pg, pb          // chroma sample c
	for c := range n {
		nr, ng, nb := cr, cg, cb // chroma sample c+1
		if c+1 < n {
			nr, ng, nb = tr[c+1], tg[c+1], tb[c+1]
		}
		mr, mg, mb := 3*cr, 3*cg, 3*cb
		x := 2 * c
		t := yt[x]
		binary.LittleEndian.PutUint32(out[4*x:], pixel(t+pr+mr, t-pg-mg, t+pb+mb))
		if x+1 < w {
			t = yt[x+1]
			binary.LittleEndian.PutUint32(out[4*x+4:], pixel(t+mr+nr, t-mg-ng, t+mb+nb))
		}
		pr, pg, pb, cr, cg, cb = cr, cg, cb, nr, ng, nb
	}
}

// pixel returns the opaque RGBA pixel, R in the low byte, of the sums of R, G
// and B before the shift by 20 bits.
func pixel(r, g, b int32) uint32 {
	return uint32(sat8[(r>>20)&satMask]) | uint32(sat8[(g>>20)&satMask])<<8 | uint32(sat8[(b>>20)&satMask])<<16 | 0xff000000
}

// sat8 clamps a value v of -1024 to 1023 to 0 to 255, at v&satMask: a table,
// since branches would be unpredictable on colors out of the gamut, which
// noise and saturated content make frequent (a fourfold cost, measured), and
// a few operations more otherwise. The sums of the conversion are below 2^30,
// so a value shifted by 20 bits is in its range.
var sat8 = func() (t [2048]uint8) {
	for i := range 2048 {
		switch {
		case i < 256:
			t[i] = uint8(i)
		case i < 1024:
			t[i] = 255
		}
	}
	return t
}()

const satMask = 2047

// lumaTerms sets t[x] to cY*dY + 2^19 for the luma samples of row y.
func (p *YUV) lumaTerms(t []int32, y int, k *YUVCoefficients) {
	row := p.Planes[0][y*p.Stride[0]:]
	half := int32(1 << 19)
	if p.Depth == 8 {
		row = row[:len(t)]
		for x := range t {
			t[x] = k.Y*(int32(row[x])-k.YOffset) + half
		}
		return
	}
	row = row[:2*len(t)]
	for x := range t {
		s := int32(binary.LittleEndian.Uint16(row[2*x:])) & k.Mask
		t[x] = k.Y*(s-k.YOffset) + half
	}
}

// chromaTerms sets, for the chroma samples of the row of luma row y, after
// the vertical weights: tr to cRV*V, tg to cGU*U + cGV*V and tb to cBU*U,
// with U and V weighted by 4 in total.
func (p *YUV) chromaTerms(tr, tg, tb []int32, y int, k *YUVCoefficients) {
	_, ch := p.ChromaSize()
	_, hy := p.Chroma.halves()
	c0, c1, w0, w1 := y, y, int32(4), int32(0)
	if hy {
		q := 2*y - 1
		c0, w1 = q>>2, int32(q&3)
		w0 = 4 - w1
		c1 = min(c0+1, ch-1)
		c0 = max(c0, 0)
	}
	off := 4 * k.COffset
	cb0, cb1 := p.Planes[1][c0*p.Stride[1]:], p.Planes[1][c1*p.Stride[1]:]
	cr0, cr1 := p.Planes[2][c0*p.Stride[2]:], p.Planes[2][c1*p.Stride[2]:]
	if p.Depth == 8 {
		n := len(tr)
		cb0, cb1, cr0, cr1 = cb0[:n], cb1[:n], cr0[:n], cr1[:n]
		for c := range tr {
			u := w0*int32(cb0[c]) + w1*int32(cb1[c]) - off
			v := w0*int32(cr0[c]) + w1*int32(cr1[c]) - off
			tr[c], tg[c], tb[c] = k.RV*v, k.GU*u+k.GV*v, k.BU*u
		}
		return
	}
	n := 2 * len(tr)
	cb0, cb1, cr0, cr1 = cb0[:n], cb1[:n], cr0[:n], cr1[:n]
	sample := func(row []byte, c int) int32 { return int32(binary.LittleEndian.Uint16(row[2*c:])) & k.Mask }
	for c := range tr {
		u := w0*sample(cb0, c) + w1*sample(cb1, c) - off
		v := w0*sample(cr0, c) + w1*sample(cr1, c) - off
		tr[c], tg[c], tb[c] = k.RV*v, k.GU*u+k.GV*v, k.BU*u
	}
}

// YUVExternal is the External of an image whose content is a YUV picture
// (NewYUVImage): a renderer that converts the planes itself (the GPU) reads
// them, the others the pixels of Pixels, converted by ToRGBA.
type YUVExternal interface {
	External
	// YUV returns the picture, which must not change while an image of it
	// is drawn.
	YUV() *YUV
}

// NewYUVImage creates an opaque Image of the picture p, which must be valid
// (Check), a frame of stream (0 for none; see NewStreamImage). Its pixels are
// converted the first time a renderer reads them.
func NewYUVImage(p *YUV, stream uint64) *Image {
	img := NewExternalImage(p.Width, p.Height, true, yuvContent{p})
	img.stream = stream
	return img
}

// NewExternalStreamImage is NewExternalImage for a frame of a stream
// (NewStreamImage): stream, not 0, names it.
func NewExternalStreamImage(w, h int, opaque bool, ext External, stream uint64) *Image {
	img := NewExternalImage(w, h, opaque, ext)
	img.stream = stream
	return img
}

// yuvContent is the External of NewYUVImage.
type yuvContent struct{ p *YUV }

func (c yuvContent) YUV() *YUV { return c.p }

func (c yuvContent) Pixels() []byte {
	pix := make([]byte, 4*c.p.Width*c.p.Height)
	if c.p.ToRGBA(pix) != nil {
		return nil
	}
	return pix
}
