package gfx

import (
	"image"
	"slices"
	"testing"

	"github.com/kuronosu/tela/internal/orient"
)

// A turned image has the pixels of the image, whatever its type and the place of
// its bounds.
func TestNewTurnedImage(t *testing.T) {
	r := image.Rect(3, 5, 3+70, 5+150)
	ycc := image.NewYCbCr(r, image.YCbCrSubsampleRatio420)
	nrgba := image.NewNRGBA(r)
	rgba := image.NewRGBA(r)
	for _, p := range [][]byte{ycc.Y, ycc.Cb, ycc.Cr, nrgba.Pix, rgba.Pix} {
		for i := range p {
			p[i] = byte(i * 7 / 3)
		}
	}
	for _, src := range []image.Image{ycc, nrgba, rgba} {
		plain := NewImage(src)
		for _, turn := range []orient.Turn{{}, {FlipX: true}, {FlipX: true, FlipY: true}, {Swap: true, FlipX: true}, {Swap: true, FlipY: true}} {
			got := NewTurnedImage(src, turn)
			w, h := turn.Size(70, 150)
			want := make([]byte, 4*w*h)
			turn.Copy(want, 4*w, plain.Pix(), plain.Stride(), 70, 150, 4)
			if got.Width() != w || got.Height() != h || !slices.Equal(got.Pix(), want) {
				t.Errorf("%T turned by %+v is not its pixels turned", src, turn)
			}
			_, known := plain.KnownOpaque()
			if _, k := got.KnownOpaque(); k != known {
				t.Errorf("%T turned by %+v: its opacity is known: %v, want %v", src, turn, k, known)
			}
		}
	}
}

func BenchmarkNewTurnedImage(b *testing.B) {
	src := image.NewYCbCr(image.Rect(0, 0, 4032, 3024), image.YCbCrSubsampleRatio420)
	for name, turn := range map[string]orient.Turn{"upright": {}, "quarter": {Swap: true, FlipX: true}, "half": {FlipX: true, FlipY: true}} {
		b.Run(name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				NewTurnedImage(src, turn)
			}
		})
	}
}
