package pdf

import (
	"image"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kuronosu/tela/internal/gfx/gfxtest"
)

// The viewer test (ADR-324): poppler (pdftoppm) and Ghostscript render
// the document of every scene of the shared rasterizer suite, and of a
// kit-like card, at 96 dpi (one logical pixel per device pixel), and the
// three renderings (poppler, Ghostscript, Tela's CPU rasterizer of the
// same list) are compared two by two with nearDiff, which forgives the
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
	poppler, gs := viewers()
	if !poppler || !gs {
		t.Skip("needs pdftoppm (poppler-utils) and gs (Ghostscript)")
	}
	for _, s := range append(gfxtest.Scenes(), cardScene) {
		t.Run(s.Name, func(t *testing.T) {
			t.Parallel()
			pg := scenePage(s)
			doc := writeDoc(t, Options{}, pg)
			tela := renderTela(pg.List, s.W, s.H, 1)
			pop := renderPoppler(t, doc, 96)
			ghost := renderGS(t, doc, 96)
			if pop.Rect != tela.Rect || ghost.Rect != tela.Rect {
				t.Fatalf("sizes: tela %v, poppler %v, Ghostscript %v", tela.Rect, pop.Rect, ghost.Rect)
			}
			share, mean := viewerShare, float64(viewerMean)
			if e, ok := viewerExceptions[s.Name]; ok {
				share, mean = e.share, e.mean
			}
			var bad []string
			for _, c := range []struct {
				name string
				a, b *image.RGBA
			}{{"poppler/tela", pop, tela}, {"ghostscript/tela", ghost, tela}, {"poppler/ghostscript", pop, ghost}} {
				d, m := nearDiff(c.a, c.b)
				t.Logf("%s: %.4f of the pixels over 24 levels, mean %.2f", c.name, d, m)
				if d > share || m > mean {
					bad = append(bad, c.name)
				}
			}
			if len(bad) > 0 {
				// Kept after the test, for a look.
				name := filepath.Join(os.TempDir(), "tela-pdf-"+s.Name+".png")
				sideBySide(name, tela, pop, ghost)
				t.Errorf("%s differ beyond %.3f / %.1f; tela, poppler and Ghostscript side by side in %s", strings.Join(bad, ", "), share, mean, name)
			}
		})
	}
}

// pdftotext finds the text of the runs that carry it.
func TestViewerText(t *testing.T) {
	if _, err := exec.LookPath("pdftotext"); err != nil {
		t.Skip("needs pdftotext (poppler-utils)")
	}
	doc := writeDoc(t, Options{}, scenePage(cardScene))
	dir := t.TempDir()
	in := filepath.Join(dir, "card.pdf")
	if err := os.WriteFile(in, doc, 0o644); err != nil {
		t.Fatal(err)
	}
	b, err := exec.Command("pdftotext", in, "-").CombinedOutput()
	if err != nil {
		t.Fatalf("pdftotext: %v\n%s", err, b)
	}
	for _, s := range []string{"SoliA", "AoS li Sol", "Sail oil soil", "Ali", "Soil"} {
		if !strings.Contains(string(b), s) {
			t.Errorf("pdftotext: no %q in %q", s, b)
		}
	}
}
