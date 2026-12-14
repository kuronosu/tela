package pdf

import (
	"fmt"
	"image"

	"github.com/kuronosu/tela/internal/gfx"
)

// imageKey identifies an image XObject: a region of a gfx.Image and its
// sampling.
type imageKey struct {
	img    *gfx.Image
	crop   image.Rectangle
	interp bool
}

// image returns the image XObject of the crop region of img (in pixels),
// one per image, region and sampling; 0 when nothing of it shows (an empty
// region, or no pixel with any alpha). The pixels of an external image are
// its current frame (gfx.Image.Pix).
func (w *Writer) image(img *gfx.Image, crop image.Rectangle, s gfx.Sampling) int {
	crop = crop.Intersect(image.Rect(0, 0, img.Width(), img.Height()))
	if crop.Empty() {
		return 0
	}
	k := imageKey{img, crop, s != gfx.SampleNearest}
	if n, ok := w.images[k]; ok {
		return n
	}
	n := w.encodeImage(img.Pix(), img.Stride(), crop, k.interp)
	w.images[k] = n
	return n
}

// encodeImage writes premultiplied RGBA8 pixels (the rectangle r of a
// buffer whose rows are stride bytes apart, starting at pixel (0, 0)) as an
// image XObject: the colors unpremultiplied, the alpha as a soft mask
// unless every pixel is opaque. It returns 0 when every pixel is
// transparent.
func (w *Writer) encodeImage(pix []byte, stride int, r image.Rectangle, interp bool) int {
	iw, ih := r.Dx(), r.Dy()
	if iw <= 0 || ih <= 0 || len(pix) < (r.Max.Y-1)*stride+4*r.Max.X {
		return 0
	}
	rgb := make([]byte, 0, ih*(1+3*iw))
	alpha := make([]byte, 0, ih*(1+iw))
	opaque, visible := true, false
	for y := r.Min.Y; y < r.Max.Y; y++ {
		row := pix[y*stride+4*r.Min.X : y*stride+4*r.Max.X]
		rgb = append(rgb, 0)
		alpha = append(alpha, 0)
		for x := 0; x < iw; x++ {
			c := row[4*x : 4*x+4]
			a := uint32(c[3])
			opaque = opaque && a == 255
			visible = visible || a > 0
			alpha = append(alpha, c[3])
			if a == 0 || a == 255 {
				rgb = append(rgb, c[0], c[1], c[2])
				continue
			}
			for ch := 0; ch < 3; ch++ {
				rgb = append(rgb, byte(min(255, (uint32(c[ch])*255+a/2)/a)))
			}
		}
	}
	if !visible {
		return 0
	}
	upFilter(rgb, 1+3*iw)
	n := w.o.alloc()
	var d []byte
	d = fmt.Appendf(d, "/Type/XObject/Subtype/Image/Width %d/Height %d/ColorSpace/DeviceRGB/BitsPerComponent 8", iw, ih)
	if interp {
		d = append(d, "/Interpolate true"...)
	}
	if !opaque {
		upFilter(alpha, 1+iw)
		m := w.o.alloc()
		var md []byte
		md = fmt.Appendf(md, "/Type/XObject/Subtype/Image/Width %d/Height %d/ColorSpace/DeviceGray/BitsPerComponent 8", iw, ih)
		if interp {
			md = append(md, "/Interpolate true"...)
		}
		md = fmt.Appendf(md, "/DecodeParms<</Predictor 15/Colors 1/BitsPerComponent 8/Columns %d>>", iw)
		w.o.stream(m, md, alpha, false)
		d = fmt.Appendf(d, "/SMask %d 0 R", m)
	}
	d = fmt.Appendf(d, "/DecodeParms<</Predictor 15/Colors 3/BitsPerComponent 8/Columns %d>>", iw)
	w.o.stream(n, d, rgb, false)
	return n
}

// upFilter applies the PNG Up filter (type 2) to rows of n bytes whose
// first byte is the filter type, from the last row up, in place.
func upFilter(b []byte, n int) {
	for off := len(b) - n; off > 0; off -= n {
		b[off] = 2
		for i := 1; i < n; i++ {
			b[off+i] -= b[off-n+i]
		}
	}
	if len(b) >= n {
		b[0] = 2 // the first row is filtered against zeros: unchanged
	}
}
