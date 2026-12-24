package camera

import (
	"image"
	"sync"
	"sync/atomic"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/internal/camera/device"
	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/video/media"
)

// Frame is a picture of the camera, for the function of [OnFrame] and only while it
// runs: its memory goes back to the camera then. It is never mirrored.
type Frame struct {
	// Width and Height are its size in pixels. It may change while the camera is
	// on, as when a phone is turned.
	Width, Height int
	p             *picture
}

// Gray returns its lightness, which is what a reader of codes wants. Where the
// camera gives planes it is the picture's own memory, not a copy: read it, do not
// write to it, and do not keep it. The samples are the camera's, which may go from
// 16 to 235 instead of from 0 to 255.
func (f *Frame) Gray() *image.Gray {
	r := image.Rect(0, 0, f.Width, f.Height)
	if m := &f.p.Frame.Frame; f.p.RGBA == nil && m.BitDepth <= 8 {
		return &image.Gray{Pix: m.Planes[0], Stride: m.Stride[0], Rect: r}
	}
	src := f.p.rgba(false)
	g := image.NewGray(r)
	for i := range g.Pix {
		p := src.Pix[4*i:][:3]
		g.Pix[i] = uint8((77*int(p[0]) + 150*int(p[1]) + 29*int(p[2]) + 128) >> 8)
	}
	return g
}

// Image returns a copy of it, which the app may keep.
func (f *Frame) Image() *image.RGBA { return f.p.rgba(true) }

// picture is a device.Frame that several read: the texture, the last one for a
// photo, and OnFrame. Its memory goes back after the last.
type picture struct {
	device.Frame
	refs atomic.Int32
	once sync.Once
}

func (p *picture) done() {
	if p.refs.Add(-1) == 0 {
		p.once.Do(p.Done)
	}
}

// yuv is its planes.
func (p *picture) yuv() tela.YUVFrame {
	m := &p.Frame.Frame
	y := tela.YUVFrame{Width: m.Width, Height: m.Height, BitDepth: m.BitDepth, Planes: m.Planes, Stride: m.Stride, FullRange: m.FullRange}
	switch m.Chroma {
	case media.Chroma422:
		y.Chroma = tela.Chroma422
	case media.Chroma440:
		y.Chroma = tela.Chroma440
	case media.Chroma444:
		y.Chroma = tela.Chroma444
	case media.ChromaMono:
		y.Chroma = tela.ChromaMono
	}
	switch m.Matrix {
	case media.MatrixBT601:
		y.Matrix = tela.BT601
	case media.MatrixBT709:
		y.Matrix = tela.BT709
	case media.MatrixBT2020:
		y.Matrix = tela.BT2020
	}
	return y
}

// rgba is its pixels, those of p itself only if there are some and own is false.
func (p *picture) rgba(own bool) *image.RGBA {
	if p.RGBA != nil && !own {
		return p.RGBA
	}
	w, h := p.Size()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	if p.RGBA != nil {
		copy(img.Pix, p.RGBA.Pix)
		return img
	}
	y := p.yuv()
	m := y.Matrix
	if m == tela.MatrixAuto { // as SubmitYUV takes it
		if m = tela.BT601; w >= 1280 || h > 576 {
			m = tela.BT709
		}
	}
	g := gfx.YUV{Width: w, Height: h, Chroma: gfx.YUVChroma(y.Chroma), Depth: y.BitDepth, Planes: y.Planes, Stride: y.Stride,
		Matrix: gfx.YUVMatrix(m), Full: y.FullRange}
	if g.Check() == nil {
		_ = g.ToRGBA(img.Pix)
	}
	return img
}
