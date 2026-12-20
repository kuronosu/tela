package gfxtest

import (
	"encoding/binary"

	"github.com/kuronosu/tela/internal/gfx"
)

// YUV pictures (ADR-342), for the goldens of the rasterizer and the GPU's
// comparison: color bars and ramps, in every layout, depth, matrix and range.
// Their samples are computed in integers, so they are the same everywhere.

// YUVBars returns a picture of w x h luma samples: the 75% color bars (white,
// yellow, cyan, green, magenta, red, blue, black) over the top two thirds,
// and below them a ramp of luma along x, of Cb along x and of Cr along y,
// over the whole range. Rows are padded beyond their samples by a few bytes.
func YUVBars(w, h int, chroma gfx.YUVChroma, depth int, m gfx.YUVMatrix, full bool) *gfx.YUV {
	p := &gfx.YUV{Width: w, Height: h, Chroma: chroma, Depth: depth, Matrix: m, Full: full}
	bars := [8][3]int64{{3, 3, 3}, {3, 3, 0}, {0, 3, 3}, {0, 3, 0}, {3, 0, 3}, {3, 0, 0}, {0, 0, 3}, {0, 0, 0}}
	var samples [8][3]int
	for i, c := range bars {
		samples[i] = YUVSamples(m, full, depth, c[0], c[1], c[2], 4)
	}
	lo, hi, clo, chi := 0, 1<<depth-1, 0, 1<<depth-1
	if !full {
		lo, hi, clo, chi = 16<<(depth-8), 235<<(depth-8), 16<<(depth-8), 240<<(depth-8)
	}
	split := h * 2 / 3
	bps := p.SampleBytes()
	for i := range p.NumPlanes() {
		pw, ph := p.PlaneSize(i)
		stride := pw*bps + 5
		buf := make([]byte, ph*stride)
		for y := range ph {
			for x := range pw {
				lx, ly := x*w/pw, y*h/ph // the luma coordinates of the sample
				var v int
				switch {
				case ly < split:
					v = samples[min(8*lx/w, 7)][i]
				case i == 0:
					v = lo + (hi-lo)*lx/max(w-1, 1)
				case i == 1:
					v = clo + (chi-clo)*lx/max(w-1, 1)
				default:
					v = clo + (chi-clo)*(ly-split)/max(h-1-split, 1)
				}
				if bps == 1 {
					buf[y*stride+x] = byte(v)
				} else {
					binary.LittleEndian.PutUint16(buf[y*stride+2*x:], uint16(v))
				}
			}
		}
		p.Planes[i], p.Stride[i] = buf, stride
	}
	return p
}

// YUVSamples returns the n-bit Y, Cb and Cr of the color whose R', G' and B'
// are r/q, g/q and b/q, by the equations of ITU-T H.273, in exact integers,
// rounded half up.
func YUVSamples(m gfx.YUVMatrix, full bool, n int, r, g, b, q int64) [3]int {
	const d = 10000
	var kr, kb int64
	switch m {
	case gfx.BT709:
		kr, kb = 2126, 722
	case gfx.BT2020:
		kr, kb = 2627, 593
	default:
		kr, kb = 2990, 1140
	}
	kg := d - kr - kb
	// E'Y = l/(q*d); E'Pb = (b*d - l)/(2*q*(d-kb)); E'Pr likewise.
	l := kr*r + kg*g + kb*b
	round := func(num, den int64) int {
		num, den = 2*num+den, 2*den
		v := num / den
		if num%den != 0 && num < 0 {
			v--
		}
		return int(v)
	}
	if full {
		top := int64(1)<<n - 1
		mid := int64(1) << (n - 1)
		return [3]int{
			round(top*l, q*d),
			round(top*(b*d-l)+mid*2*q*(d-kb), 2*q*(d-kb)),
			round(top*(r*d-l)+mid*2*q*(d-kr), 2*q*(d-kr)),
		}
	}
	k := int64(1) << (n - 8)
	return [3]int{
		round(k*(219*l+16*q*d), q*d),
		round(k*(224*(b*d-l)+128*2*q*(d-kb)), 2*q*(d-kb)),
		round(k*(224*(r*d-l)+128*2*q*(d-kr)), 2*q*(d-kr)),
	}
}

// yuvPanel is a picture of the YUV scene and how it is drawn.
type yuvPanel struct {
	w, h   int
	chroma gfx.YUVChroma
	depth  int
	m      gfx.YUVMatrix
	full   bool
	dst    gfx.Rect
	angle  float32 // a rotation about the center of dst
}

// YUVPanels are the pictures of YUVScene: those of the first two rows drawn
// pixel for pixel at scale 1 (whole positions, their own size), those of the
// third scaled up, rotated and scaled down.
var yuvPanels = []yuvPanel{
	{120, 68, gfx.YUV420, 8, gfx.BT601, false, gfx.RectXYWH(10, 10, 120, 68), 0},
	{121, 67, gfx.YUV422, 10, gfx.BT709, false, gfx.RectXYWH(140, 10, 121, 67), 0},
	{120, 68, gfx.YUV444, 12, gfx.BT2020, false, gfx.RectXYWH(270, 10, 120, 68), 0},
	{119, 69, gfx.YUV440, 8, gfx.BT709, true, gfx.RectXYWH(10, 95, 119, 69), 0},
	{117, 65, gfx.YUV420, 12, gfx.BT601, true, gfx.RectXYWH(140, 95, 117, 65), 0},
	{120, 68, gfx.YUV400, 10, gfx.BT709, false, gfx.RectXYWH(270, 95, 120, 68), 0},
	{49, 27, gfx.YUV420, 8, gfx.BT709, false, gfx.RectXYWH(10, 180, 120, 68), 0},
	{120, 68, gfx.YUV420, 10, gfx.BT2020, true, gfx.RectXYWH(150, 185, 100, 57), 0.2},
	{240, 136, gfx.YUV422, 8, gfx.BT601, true, gfx.RectXYWH(270, 180, 120, 68), 0},
}

// YUVScene draws YUV pictures of every layout, depth, matrix and range: the
// first six pixel for pixel at scale 1, then one scaled up, one rotated and
// one scaled down. Each call makes images of its own, of one stream per
// picture.
var YUVScene = Scene{Name: "yuv", W: 400, H: 260, Draw: func(b *gfx.Builder) {
	for i, pn := range yuvPanels {
		img := gfx.NewYUVImage(YUVBars(pn.w, pn.h, pn.chroma, pn.depth, pn.m, pn.full), uint64(1000+i))
		if pn.angle != 0 {
			c := pn.dst.Center()
			b.PushTransform(gfx.RotateAbout(pn.angle, c))
		}
		b.DrawImage(img, gfx.Rect{}, pn.dst, gfx.SampleLinear)
		if pn.angle != 0 {
			b.PopTransform()
		}
	}
}}

// YUVPanel returns an image of the picture of panel i of YUVScene.
func YUVPanel(i int) *gfx.Image {
	pn := yuvPanels[i]
	return gfx.NewYUVImage(YUVBars(pn.w, pn.h, pn.chroma, pn.depth, pn.m, pn.full), 0)
}

// YUVExact returns the rectangles of the panels of YUVScene drawn pixel for
// pixel at scale 1: panels 0 to 5.
func YUVExact() []gfx.Rect {
	var out []gfx.Rect
	for _, pn := range yuvPanels[:6] {
		out = append(out, pn.dst)
	}
	return out
}
