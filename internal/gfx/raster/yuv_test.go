package raster

import (
	"fmt"
	"testing"

	"github.com/kuronosu/tela/internal/gfx/gfxtest"
	"github.com/kuronosu/tela/internal/testutil/golden"
)

// TestGoldenYUV renders the YUV scene (ADR-342): color bars and ramps of
// every layout, depth, matrix and range, pixel for pixel, scaled and
// rotated.
func TestGoldenYUV(t *testing.T) {
	s := fromGfxtest([]gfxtest.Scene{gfxtest.YUVScene})[0]
	for _, scale := range []float32{1, 2} {
		name := fmt.Sprintf("yuv_x%g", scale)
		t.Run(name, func(t *testing.T) {
			golden.Image(t, name, renderScene(s, scale))
		})
	}
}

// TestYUVPixelForPixel checks that a YUV image drawn at its size on whole
// pixels shows the conversion's pixels unchanged.
func TestYUVPixelForPixel(t *testing.T) {
	img := renderScene(fromGfxtest([]gfxtest.Scene{gfxtest.YUVScene})[0], 1)
	for i, r := range gfxtest.YUVExact() {
		want := gfxtest.YUVPanel(i).Pix()
		w := int(r.Width())
		for y := range int(r.Height()) {
			for x := range w {
				o := img.PixOffset(int(r.X0)+x, int(r.Y0)+y)
				for c := range 4 {
					if got, want := img.Pix[o+c], want[4*(y*w+x)+c]; got != want {
						t.Fatalf("panel %d, pixel %d,%d channel %d: %d, the conversion gives %d", i, x, y, c, got, want)
					}
				}
			}
		}
	}
}
