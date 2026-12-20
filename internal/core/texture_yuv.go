package core

import (
	"fmt"

	"github.com/kuronosu/tela/internal/gfx"
)

// Frames of Y'CbCr planes (ADR-342): what video decoders give, shown without
// a conversion pass of their own. The image of such a frame has a content
// (yuvFrame) that is both a gfx.YUVExternal, whose planes the GPU uploads and
// converts in its shader, and a gfx.External, whose pixels the rasterizer
// converts with gfx.YUV.ToRGBA the first time it draws the frame, into a
// buffer of the texture's spares that goes back to them with the frame.

// Chroma is the layout of the chroma planes of a YUVFrame.
type Chroma uint8

// The chroma layouts, as the decoders of video/vp8, vp9 and av1 give them.
const (
	// Chroma420 has Cb and Cr at half the width and half the height of the
	// picture, rounded up: almost every video. It is the zero Chroma.
	Chroma420 Chroma = iota
	// Chroma422 has them at half the width and the full height.
	Chroma422
	// Chroma440 has them at the full width and half the height.
	Chroma440
	// Chroma444 has them at the full size.
	Chroma444
	// ChromaMono has no chroma: a picture in grays, of the Y plane alone.
	ChromaMono
)

// YUVMatrix is the matrix that turns the Y'CbCr samples of a YUVFrame into
// R'G'B' (the "matrix coefficients" of ITU-T H.273, which a stream tells).
type YUVMatrix uint8

// The matrices.
const (
	// MatrixAuto, the zero YUVMatrix, is for a stream that does not say:
	// BT709 for a picture at least 1280 pixels wide or more than 576 tall,
	// else BT601, as players guess.
	MatrixAuto YUVMatrix = iota
	// BT601 is the matrix of standard definition (ITU-R BT.601, SMPTE 170M).
	BT601
	// BT709 is the matrix of high definition (ITU-R BT.709).
	BT709
	// BT2020 is the non-constant luminance matrix of ITU-R BT.2020.
	BT2020
)

// YUVFrame is a picture in Y'CbCr planes, the frame of a video decoder, to
// show with Texture.SubmitYUV.
type YUVFrame struct {
	// Width and Height are the size of the picture in pixels (luma samples).
	Width, Height int
	// Chroma is the layout of the Cb and Cr planes; the zero value is 4:2:0.
	Chroma Chroma
	// BitDepth is the bits of a sample, 8 to 12; 0 means 8. Above 8 bits a
	// sample takes two bytes, little-endian, its value in the low BitDepth
	// bits (the bits above are ignored), as decoders give them.
	BitDepth int
	// Planes are the Y, Cb and Cr planes (Cb and Cr nil for ChromaMono), and
	// Stride the bytes from a row of a plane to the next; a Stride of 0 means
	// rows that follow each other without padding.
	Planes [3][]byte
	Stride [3]int
	// Matrix is the matrix of the conversion to RGB.
	Matrix YUVMatrix
	// FullRange says the samples span their whole range (0 to 255 at 8 bits),
	// as JPEG's do, instead of the limited range of video (16 to 235 for Y,
	// 16 to 240 for Cb and Cr).
	FullRange bool
}

// SubmitYUV shows the picture of f, from the next frame of the window on,
// with the rules of SubmitImage and Submit: it never blocks, the latest
// finished frame wins, and release, when not nil, is called exactly once,
// also when SubmitYUV returns an error (see TextureFrame.Release).
//
// With a release the planes are not copied: Tela reads them, and the
// application must not write to them, until release is called. They are
// read where they lie: by the GPU, which uploads them and converts each
// pixel it samples, and by the CPU rasterizer, which converts the frame
// into pixels of its own the first time it draws it. Without a release the
// planes are copied before SubmitYUV returns, and f is the application's
// again.
//
// The conversion is the same on every machine and renderer: chroma
// upsampled bilinearly from the centre of the pixels it covers, the matrix
// of ITU-T H.273 in integers, rounded to 8 bits. The R'G'B' values are shown
// as sRGB, as players do: BT.2020's colors are not mapped to the display's
// gamut, and no transfer function is converted (no HDR). The frame is
// opaque.
//
// It returns ErrTextureClosed once the component unmounted, and an error
// that says what is wrong with a frame of no pixels, a layout, depth or
// matrix out of range, or a plane too short for its size and stride.
func (x *Texture) SubmitYUV(f YUVFrame, release func()) error {
	release = x.hookRelease(release) // tests only
	p, err := f.picture()
	if err == nil && x.isClosed() {
		err = ErrTextureClosed // before a copy for nothing
	}
	if err != nil {
		x.reject(release, nil)
		return err
	}
	fr := &texFrame{w: p.Width, h: p.Height, opaque: true, release: release}
	if release == nil {
		fr.planes = x.copyPlanes(&p)
	}
	c := &yuvFrame{x: x, f: fr, p: p}
	fr.img = gfx.NewExternalStreamImage(p.Width, p.Height, true, c, x.stream)
	return x.submit(fr, nil)
}

// picture returns the gfx.YUV of f, or an error that says what is wrong.
func (f *YUVFrame) picture() (gfx.YUV, error) {
	p := gfx.YUV{
		Width: f.Width, Height: f.Height, Chroma: gfx.YUVChroma(f.Chroma), Depth: f.BitDepth,
		Planes: f.Planes, Stride: f.Stride, Matrix: gfx.YUVMatrix(f.Matrix), Full: f.FullRange,
	}
	if p.Depth == 0 {
		p.Depth = 8
	}
	switch {
	case f.Matrix > BT2020:
		return p, fmt.Errorf("tela: Texture.SubmitYUV: the matrix %d is not one of MatrixAuto, BT601, BT709 and BT2020", f.Matrix)
	case f.Matrix == MatrixAuto && (f.Width >= 1280 || f.Height > 576):
		p.Matrix = gfx.BT709
	case f.Matrix == MatrixAuto:
		p.Matrix = gfx.BT601
	}
	if f.Chroma > ChromaMono {
		return p, fmt.Errorf("tela: Texture.SubmitYUV: the chroma layout %d is not one of Chroma420, Chroma422, Chroma440, Chroma444 and ChromaMono", f.Chroma)
	}
	if p.Chroma == gfx.YUV400 {
		p.Planes[1], p.Planes[2], p.Stride[1], p.Stride[2] = nil, nil, 0, 0
	}
	if p.Width > 0 && p.Height > 0 && p.Depth >= 8 && p.Depth <= 12 {
		for i := range p.NumPlanes() {
			if p.Stride[i] == 0 {
				w, _ := p.PlaneSize(i)
				p.Stride[i] = w * p.SampleBytes()
			}
		}
	}
	if err := p.Check(); err != nil {
		hint := ""
		if p.Chroma != gfx.YUV400 && (len(f.Planes[1]) == 0 || len(f.Planes[2]) == 0) {
			hint = " (a frame of the Y plane alone is ChromaMono)"
		}
		return p, fmt.Errorf("tela: Texture.SubmitYUV: a %dx%d frame in %v at %d bits: %w%s", f.Width, f.Height, p.Chroma, p.Depth, err, hint)
	}
	return p, nil
}

// copyPlanes copies the planes of p into a buffer of the texture's, rows
// without padding, and points p at it.
func (x *Texture) copyPlanes(p *gfx.YUV) []byte {
	n := 0
	for i := range p.NumPlanes() {
		w, h := p.PlaneSize(i)
		n += w * h * p.SampleBytes()
	}
	buf := x.spareOf(&x.spareP, n)
	off := 0
	for i := range p.NumPlanes() {
		w, h := p.PlaneSize(i)
		row := w * p.SampleBytes()
		dst := buf[off : off+row*h]
		for y := range h {
			copy(dst[y*row:(y+1)*row], p.Planes[i][y*p.Stride[i]:])
		}
		p.Planes[i], p.Stride[i] = dst, row
		off += row * h
	}
	return buf
}

// yuvFrame is the content of the image of a frame of SubmitYUV.
type yuvFrame struct {
	x *Texture
	f *texFrame
	p gfx.YUV
}

var _ gfx.YUVExternal = (*yuvFrame)(nil)

// YUV implements gfx.YUVExternal: the planes, for the GPU.
func (c *yuvFrame) YUV() *gfx.YUV { return &c.p }

// Pixels implements gfx.External: the frame converted, for the CPU
// rasterizer (and for a GPU that cannot sample the planes), into a buffer of
// the texture's spares, which the frame gives back when it is let go. A frame
// let go already draws nothing: its planes may be the application's again.
// The image calls it once, on the UI thread or a goroutine of the rasterizer
// while the UI thread waits for it, never while the frame is let go.
func (c *yuvFrame) Pixels() []byte {
	x := c.x
	x.mu.Lock()
	done := c.f.done
	x.mu.Unlock()
	if done {
		return nil
	}
	pix := x.pixels(4 * c.p.Width * c.p.Height)
	if c.p.ToRGBA(pix) != nil {
		return nil // not reached: the buffer has the size of the picture
	}
	x.mu.Lock()
	if !c.f.done {
		c.f.pix = pix
	}
	x.mu.Unlock()
	return pix
}
