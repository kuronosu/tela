package gpu

import (
	"image"
	"slices"
	"testing"

	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/gfx/gfxtest"
)

// tilePicture returns a w x h image of noise over a gradient, partly
// transparent.
func tilePicture(w, h int) *gfx.Image {
	pix := make([]byte, 4*w*h)
	seed := uint32(1)
	for y := range h {
		for x := range w {
			seed = seed*1664525 + 1013904223
			a := 128 + 127*(x&31)/31
			p := pix[4*(y*w+x):]
			p[0], p[1], p[2], p[3] = uint8(int(seed>>24)*a/255), uint8(255*x/w*a/255), uint8(255*y/h*a/255), uint8(a)
		}
	}
	return gfx.NewImagePremul(w, h, pix)
}

// TestEncodeTiles draws an image larger than the textures: the frame uploads
// the tiles in view and no others, a tile once, and gives them up as it
// does the images: when the list no longer draws the image, and before that,
// the tiles out of view, when there is no room.
func TestEncodeTiles(t *testing.T) {
	const lim, step = 256, 256 - 256/8
	img := tilePicture(300, 2000)
	size := image.Pt(300, 200)
	at := func(y float32) *gfx.DisplayList {
		return gfxtest.Build(func(b *gfx.Builder) {
			b.DrawImage(img, gfx.Rect{}, gfx.RectXYWH(0, -y, 300, 2000), gfx.SampleLinear)
			b.FillRect(gfx.RectXYWH(0, 0, 5, 5), gfx.Black)
		})
	}
	var e Encoder
	e.Limits = Limits{MaxTextureSize: lim}
	encode := func(what string, dl *gfx.DisplayList, opts Options, want int) *Frame {
		t.Helper()
		f := e.Encode(dl, size, opts)
		if len(f.Unsupported) > 0 {
			t.Fatalf("%s: not drawn: %v", what, f.Unsupported)
		}
		for _, up := range f.Images {
			if up.Width > lim || up.Height > lim || len(up.Pix) != 4*up.Width*up.Height {
				t.Errorf("%s: an upload of %dx%d, %d bytes", what, up.Width, up.Height, len(up.Pix))
			}
		}
		if len(f.Images) != want {
			t.Errorf("%s: %d tiles uploaded, want %d", what, len(f.Images), want)
		}
		return f
	}
	encode("the top", at(0), Options{}, 2)
	encode("the top again", at(0), Options{}, 0)
	encode("a little further", at(20), Options{}, 0)
	f := encode("in the next tiles", at(step+10), Options{}, 2)
	draws := 0
	for _, p := range f.Passes {
		for _, b := range p.Batches {
			if b.Image != 0 {
				draws++
			}
		}
	}
	if draws != 2 {
		t.Errorf("%d draw calls for 2 tiles", draws)
	}
	// The copies of their pixels were for that frame.
	f = encode("the same tiles", at(step+10), Options{}, 0)
	for _, up := range f.Images[:cap(f.Images)] {
		if up.Pix != nil {
			t.Errorf("the encoder still holds the %d bytes of a tile uploaded before", len(up.Pix))
		}
	}
	// While the list draws the image its tiles stay, whatever the frames
	// draw of them.
	for range 2 * idleFrames {
		encode("a region without it", at(step+10), Options{Region: image.Rect(0, 0, 5, 5)}, 0)
		e.EndFrame()
	}
	encode("the top after long", at(0), Options{}, 0)
	e.res.limits.ImageBytes = e.res.imageBytes
	if f := encode("without room", at(3*step+10), Options{}, 2); len(f.Releases) != 2 {
		t.Errorf("without room: %d textures given up, want the 2 used for longest", len(f.Releases))
	}
	var gone []uint64
	for range idleFrames + 3 {
		gone = append(gone, encode("without the image", nil, Options{}, 0).Releases...)
		e.EndFrame()
	}
	if len(gone) != 4 || len(e.res.images) != 0 || len(e.res.levels) != 0 || e.res.imageBytes != 0 {
		t.Errorf("without the image: %d textures given up, %d left with %d bytes", len(gone), len(e.res.images), e.res.imageBytes)
	}

	// A stream holds the tiles of its last frame.
	frame := func() *gfx.DisplayList {
		im := gfx.NewStreamImage(300, 200, tilePicture(300, 200).Pix(), false, 77)
		return gfxtest.Build(func(b *gfx.Builder) {
			b.DrawImage(im, gfx.Rect{}, gfx.RectXYWH(0, 0, 300, 200), gfx.SampleLinear)
		})
	}
	encode("a stream", frame(), Options{}, 2)
	if f := encode("its next frame", frame(), Options{}, 2); len(f.Releases) != 2 || slices.Max(f.Releases)&tileID == 0 {
		t.Errorf("the next frame of a stream gives up %x", f.Releases)
	}
}
