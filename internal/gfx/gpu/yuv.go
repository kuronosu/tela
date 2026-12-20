package gpu

import (
	"github.com/kuronosu/tela/internal/gfx"
)

// Pictures in Y'CbCr planes (gfx.YUV, ADR-342): the frames of a video, drawn
// by a DrawImage. Their planes are uploaded as they are, and the quad shader
// converts each texel it samples with the integers of gfx.YUV's conversion
// before its bilinear filter, so it gives the rasterizer's pixels: a frame
// drawn at its size is the same to the bit.
//
// The planes make one texture, of one 8-bit channel (R8) for 8-bit samples
// or two (R8G8) for the two bytes of the others, little-endian as they come:
// Y at the top, then Cb and Cr below it, side by side when they are halved
// horizontally, else one below the other. Every Vulkan device samples both
// formats. The texture has the image's ID with yuvID, a stream's like any
// image's (one texture per stream, reused between its frames when they have
// the same size), and the budget counts its bytes. A picture whose texture
// would be larger than the device's goes the CPU's way: the image's pixels,
// converted by gfx.YUV.ToRGBA, are uploaded instead.
//
// A 1920x1080 4:2:0 frame drawn at its size takes 0.23 ms on an RTX 3060 Ti
// and 5.5 ms on a UHD 630, against 0.20 and 3.6 ms for its pixels as an
// image; uploading a new one adds 0.6 ms (BenchmarkYUV, with 3840x2160).
//
// perf: a frame drawn scaled converts four pixels of nine fetches for each
// pixel it shows, and one drawn again converts them again: a 3840x2160
// frame shown at half its size takes 14.5 ms on the UHD 630, against 3.9 ms
// for its pixels. Sharing the chroma fetches of the four taps would save
// two fifths; converting such a frame once into an RGBA texture, the cost
// of the image path.

// yuvID marks the IDs of the textures of the planes of images.
const yuvID = 1 << 62

// yuvSlots is the slots of SlotYUV:
//
//	0: the picture's width and height, the chroma planes' width and height
//	1: the position of Cr in the texture (x, y), the layout (1: halved
//	   horizontally, 2: vertically, 4: no chroma), the mask of a sample
//	2: the coefficients Y, RV, GU, GV (gfx.YUVCoefficients)
//	3: BU, YOffset, COffset, 0
//
// as floats, all whole numbers below 2^24, exact in float32.
const yuvSlots = 4

// YUVTexture returns the size of the texture of p's planes, and the
// position of its Cr plane; Cb is at (0, p.Height).
func YUVTexture(p *gfx.YUV) (w, h, crX, crY int) {
	cw, ch := p.ChromaSize()
	if p.Chroma == gfx.YUV400 {
		return p.Width, p.Height, 0, 0
	}
	if hx := p.Chroma == gfx.YUV420 || p.Chroma == gfx.YUV422; hx {
		return max(p.Width, 2*cw), p.Height + ch, cw, p.Height
	}
	return p.Width, p.Height + 2*ch, 0, p.Height + ch
}

// yuvOf returns the picture of img when the device converts it: an image of
// gfx.YUVExternal whose texture fits the device's.
func (e *Encoder) yuvOf(img *gfx.Image) *gfx.YUV {
	c, ok := img.External().(gfx.YUVExternal)
	if !ok {
		return nil
	}
	p := c.YUV()
	if p == nil || p.Width != img.Width() || p.Height != img.Height() {
		return nil
	}
	w, h, _, _ := YUVTexture(p)
	if lim := e.res.limits.MaxTextureSize; w > lim || h > lim {
		return nil // the CPU converts it
	}
	return p
}

// putYUV writes SlotYUV for the picture p.
func putYUV(in *instance, p *gfx.YUV) {
	cw, ch := p.ChromaSize()
	_, _, crX, crY := YUVTexture(p)
	layout := 0
	switch p.Chroma {
	case gfx.YUV420:
		layout = 3
	case gfx.YUV422:
		layout = 1
	case gfx.YUV440:
		layout = 2
	case gfx.YUV400:
		layout = 4
	}
	k := p.Coefficients()
	in.floats(SlotYUV, float64(p.Width), float64(p.Height), float64(cw), float64(ch))
	in.floats(SlotYUV+1, float64(crX), float64(crY), float64(layout), float64(k.Mask))
	in.floats(SlotYUV+2, float64(k.Y), float64(k.RV), float64(k.GU), float64(k.GV))
	in.floats(SlotYUV+3, float64(k.BU), float64(k.YOffset), float64(k.COffset), 0)
}

// useYUV is useImage for the texture of the planes of img, the picture p.
func (e *Encoder) useYUV(img *gfx.Image, p *gfx.YUV) uint64 {
	r := e.res
	id := img.ID() | yuvID
	if im := r.images[id]; im != nil {
		im.used = r.frame
		return id
	}
	w, h, _, _ := YUVTexture(p)
	e.addImage(ImageUpload{ID: id, Width: w, Height: h, YUV: p},
		&imageTex{bytes: int64(p.SampleBytes()) * int64(w) * int64(h), used: r.frame, stream: img.Stream()})
	return id
}

// yuvStaged returns the bytes the planes of p take in a buffer of uploads,
// each plane's rows packed, at offsets that are multiples of 4.
func yuvStaged(p *gfx.YUV) int {
	n := 0
	for i := range p.NumPlanes() {
		w, h := p.PlaneSize(i)
		n += (w*h*p.SampleBytes() + 3) &^ 3
	}
	return n
}

// stageYUV copies the planes of p into dst, as yuvStaged lays them out,
// and returns where each plane starts in it.
func stageYUV(dst []byte, p *gfx.YUV) (off [3]int) {
	n := 0
	for i := range p.NumPlanes() {
		w, h := p.PlaneSize(i)
		row := w * p.SampleBytes()
		off[i] = n
		if p.Stride[i] == row {
			copy(dst[n:n+row*h], p.Planes[i])
		} else {
			for y := range h {
				copy(dst[n+y*row:n+(y+1)*row], p.Planes[i][y*p.Stride[i]:])
			}
		}
		n += (row*h + 3) &^ 3
	}
	return off
}
