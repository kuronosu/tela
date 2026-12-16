package pdf

import (
	"image"

	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/gfx/raster"
)

// The viewer test's renderings (pdftest renders with poppler and
// Ghostscript): Tela's CPU rasterizer renders the lists the documents
// hold, on white at the same resolution.

// renderTela renders a list on white at scale, over w x h logical pixels.
func renderTela(dl *gfx.DisplayList, w, h int, scale float32) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, int(float32(w)*scale+0.5), int(float32(h)*scale+0.5)))
	white := gfx.White
	raster.Render(img, dl, raster.Options{Scale: scale, Clear: &white})
	return img
}
