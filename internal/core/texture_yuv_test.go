package core

import (
	"bytes"
	"errors"
	"image"
	"strings"
	"testing"

	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/gfx/gfxtest"
)

// yuvFrameOf returns the YUVFrame of a picture of gfxtest.
func yuvFrameOf(p *gfx.YUV) YUVFrame {
	return YUVFrame{
		Width: p.Width, Height: p.Height, Chroma: Chroma(p.Chroma), BitDepth: p.Depth,
		Planes: p.Planes, Stride: p.Stride, Matrix: YUVMatrix(p.Matrix), FullRange: p.Full,
	}
}

// region returns the pixels of r in img, rows packed.
func region(img *image.RGBA, r image.Rectangle) []byte {
	var out []byte
	for y := r.Min.Y; y < r.Max.Y; y++ {
		out = append(out, img.Pix[img.PixOffset(r.Min.X, y):img.PixOffset(r.Max.X, y)]...)
	}
	return out
}

// TestTextureYUV shows YUV frames pixel for pixel: the window has the
// conversion's pixels, the planes are read where they lie and never written,
// the frames are released once, and the converted pixels go to the spares.
func TestTextureYUV(t *testing.T) {
	var a texApp
	var rel texReleases
	x := newWinHarness(t, Options{Root: a.root()})
	box := image.Rect(16, 48, 16+160, 48+80) // the content box, 160x80
	var last *byte
	for i, cfg := range []struct {
		chroma gfx.YUVChroma
		depth  int
		m      gfx.YUVMatrix
		full   bool
	}{
		{gfx.YUV420, 8, gfx.BT709, false},
		{gfx.YUV422, 10, gfx.BT601, true},
		{gfx.YUV444, 12, gfx.BT2020, false},
		{gfx.YUV400, 8, gfx.BT709, true},
	} {
		p := gfxtest.YUVBars(160, 80, cfg.chroma, cfg.depth, cfg.m, cfg.full)
		var before [3][]byte
		for k := range before {
			before[k] = bytes.Clone(p.Planes[k])
		}
		name := p.Chroma.String()
		if err := a.tex.SubmitYUV(yuvFrameOf(p), rel.fn(name)); err != nil {
			t.Fatal(err)
		}
		x.drain()
		want := gfx.NewYUVImage(p, 0).Pix()
		if got := region(x.windows()[0].Frame(), box); !bytes.Equal(got, want) {
			t.Errorf("%s: the window does not show the conversion's pixels", name)
		}
		for k := range before {
			if !bytes.Equal(before[k], p.Planes[k]) {
				t.Errorf("%s: plane %d was written", name, k)
			}
		}
		if i > 0 {
			if got := rel.got(t, a.tex); got == "" || strings.Contains(got, " ") {
				t.Errorf("%s: released %q, want the frame before alone", name, got)
			}
		}
		// The frame was converted into the pixels of the frame before, which
		// went back to the spares when it was let go, before the window drew
		// this one.
		a.tex.mu.Lock()
		pix := a.tex.mb.shown.pix
		a.tex.mu.Unlock()
		if len(pix) != len(want) {
			t.Fatalf("%s: the frame holds %d bytes of pixels", name, len(pix))
		}
		if i > 0 && &pix[0] != last {
			t.Errorf("%s: converted into new pixels, not those of the frame before", name)
		}
		last = &pix[0]
	}
	if st := a.tex.Stats(); st.Submitted != 4 || st.Shown != 4 || st.Dropped != 0 {
		t.Errorf("stats %+v", st)
	}
	expectFullRender(t, x.windows()[0], x.h.Tree())
	a.closed.Set(true)
	x.drain()
	if got := rel.got(t, a.tex); got != "4:0:0" {
		t.Errorf("released %q at unmount, want the last frame", got)
	}
}

// TestTextureYUVCopy checks that without a release the planes are copied
// before SubmitYUV returns, into buffers that come back to the spares.
func TestTextureYUVCopy(t *testing.T) {
	var a texApp
	x := newWinHarness(t, Options{Root: a.root()})
	box := image.Rect(16, 48, 16+160, 48+80)
	for range 3 {
		p := gfxtest.YUVBars(160, 80, gfx.YUV420, 10, gfx.BT709, false)
		want := gfx.NewYUVImage(p, 0).Pix()
		if err := a.tex.SubmitYUV(yuvFrameOf(p), nil); err != nil {
			t.Fatal(err)
		}
		for k := range p.Planes {
			clear(p.Planes[k]) // the application's again
		}
		x.drain()
		if got := region(x.windows()[0].Frame(), box); !bytes.Equal(got, want) {
			t.Error("the window does not show the frame as it was submitted")
		}
	}
	a.tex.mu.Lock()
	spare := len(a.tex.spareP)
	a.tex.mu.Unlock()
	if spare == 0 || spare > texMaxSpare {
		t.Errorf("%d spare buffers of planes", spare)
	}
}

// TestTextureYUVMatrixAuto checks the guess of MatrixAuto: BT.709 from 1280
// pixels wide or 577 tall, BT.601 below.
func TestTextureYUVMatrixAuto(t *testing.T) {
	for _, c := range []struct {
		w, h int
		want gfx.YUVMatrix
	}{{720, 576, gfx.BT601}, {1279, 576, gfx.BT601}, {1280, 2, gfx.BT709}, {720, 577, gfx.BT709}} {
		f := YUVFrame{Width: c.w, Height: c.h, Chroma: ChromaMono, Planes: [3][]byte{make([]byte, c.w*c.h)}}
		p, err := f.picture()
		if err != nil || p.Matrix != c.want {
			t.Errorf("%dx%d: %v, %v; want %v", c.w, c.h, p.Matrix, err, c.want)
		}
	}
}

// TestTextureYUVErrors checks what SubmitYUV refuses, with the Release
// called once all the same.
func TestTextureYUVErrors(t *testing.T) {
	var a texApp
	var rel texReleases
	x := newWinHarness(t, Options{Root: a.root()})
	good := func() YUVFrame { return yuvFrameOf(gfxtest.YUVBars(16, 8, gfx.YUV420, 8, gfx.BT709, false)) }
	cases := []struct {
		edit func(f *YUVFrame)
		want string
	}{
		{func(f *YUVFrame) { f.Width = 0 }, "nothing to show"},
		{func(f *YUVFrame) { f.BitDepth = 16 }, "8 to 12"},
		{func(f *YUVFrame) { f.Chroma = 7 }, "Chroma420"},
		{func(f *YUVFrame) { f.Matrix = 9 }, "MatrixAuto"},
		{func(f *YUVFrame) { f.Planes[1], f.Planes[2] = nil, nil }, "ChromaMono"},
		{func(f *YUVFrame) { f.Planes[0] = f.Planes[0][:10] }, "the Y plane has 10 bytes"},
		{func(f *YUVFrame) { f.Stride[0] = 3 }, "a stride of 3"},
	}
	for _, c := range cases {
		f := good()
		c.edit(&f)
		err := a.tex.SubmitYUV(f, rel.fn("bad"))
		if err == nil || !strings.Contains(err.Error(), c.want) || !strings.HasPrefix(err.Error(), "tela: Texture.SubmitYUV: ") {
			t.Errorf("%q: %v", c.want, err)
		}
		if got := rel.got(t, a.tex); got != "bad" {
			t.Errorf("%q: released %q", c.want, got)
		}
	}
	// Strides of 0 are packed rows.
	f := good()
	f.Stride = [3]int{}
	p, err := f.picture()
	if err != nil || p.Stride != [3]int{16, 8, 8} {
		t.Errorf("packed rows: strides %v, %v", p.Stride, err)
	}
	if st := a.tex.Stats(); st.Submitted != 0 {
		t.Errorf("refused frames were counted: %+v", st)
	}
	a.closed.Set(true)
	x.drain()
	if err := a.tex.SubmitYUV(good(), rel.fn("closed")); !errors.Is(err, ErrTextureClosed) {
		t.Errorf("after unmount: %v", err)
	}
	if got := rel.got(t, a.tex); got != "closed" {
		t.Errorf("after unmount: released %q", got)
	}
}
