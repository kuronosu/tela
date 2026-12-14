package pdf

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kuronosu/tela/internal/gfx/gfxtest"
	"github.com/kuronosu/tela/internal/gfx/pdf/pdftest"
)

// The viewer test (ADR-324): poppler (pdftoppm) and Ghostscript render
// the document of every scene of the shared rasterizer suite, and of a
// kit-like card, at 96 dpi (one logical pixel per device pixel), and the
// three renderings (poppler, Ghostscript, Tela's CPU rasterizer of the
// same list) are compared two by two with pdftest.NearDiff, which forgives the
// renderers' different anti-aliasing and pixel snapping. It is skipped
// when a renderer is not installed.
//
// The general rule: at most viewerShare of the pixels differ by more than
// 24 levels, and the mean difference is at most viewerMean levels. The
// measures with poppler 26.11 and Ghostscript 10.08 are at most 0.035
// and 2.4 (strokes and clips: renderers place thin and rotated edges
// differently); the bounds leave room for other versions.
const (
	viewerShare = 0.06
	viewerMean  = 4
)

// viewerExceptions are the scenes the general rule does not hold for,
// with the bounds they meet and why.
var viewerExceptions = map[string]struct {
	share, mean float64
	why         string
}{
	// Measured 0.14 and 13.9.
	"rects": {0.25, 24, "fills thinner than a pixel: poppler and Ghostscript give every fill at least one pixel"},
	// Measured up to 0.23 and 14.3.
	"images": {0.35, 24, "image sampling is the viewer's: smoothing, and pixel snapping of upscaled images"},
	// Measured up to 0.26 and 19.4.
	"pattern": {0.4, 30, "tiled images are resampled by the viewer, at its own tile resolution"},
	// Measured up to 0.12 and 7.6.
	"pattern_more": {0.25, 15, "tiled images are resampled by the viewer, at its own tile resolution"},
	// Measured up to 0.071 and 9.7.
	"composite_more": {0.15, 16, "operators that erase at the page's root cannot erase the page"},
}

func TestViewers(t *testing.T) {
	pdftest.SkipWithoutViewers(t)
	for _, s := range append(gfxtest.Scenes(), cardScene) {
		t.Run(s.Name, func(t *testing.T) {
			t.Parallel()
			pg := scenePage(s)
			doc := writeDoc(t, Options{}, pg)
			tela := renderTela(pg.List, s.W, s.H, 1)
			share, mean := viewerShare, float64(viewerMean)
			if e, ok := viewerExceptions[s.Name]; ok {
				share, mean = e.share, e.mean
			}
			c := pdftest.Compare(t, doc, 1, 96, tela)
			if bad := c.Within(share, mean); len(bad) > 0 {
				// Kept after the test, for a look.
				name := filepath.Join(os.TempDir(), "tela-pdf-"+s.Name+".png")
				pdftest.SideBySide(name, c.Tela, c.Poppler, c.Ghostscript)
				t.Errorf("%s differ beyond %.3f / %.1f; tela, poppler and Ghostscript side by side in %s", strings.Join(bad, ", "), share, mean, name)
			}
		})
	}
}

// pdftotext finds the text of the runs that carry it.
func TestViewerText(t *testing.T) {
	doc := writeDoc(t, Options{}, scenePage(cardScene))
	text := pdftest.Text(t, doc)
	for _, s := range []string{"SoliA", "AoS li Sol", "Sail oil soil", "Ali", "Soil"} {
		if !strings.Contains(text, s) {
			t.Errorf("pdftotext: no %q in %q", s, text)
		}
	}
}
