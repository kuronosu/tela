package pdf

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/gfx/gfxtest"
	"github.com/kuronosu/tela/internal/gfx/pdf/pdftest"
)

// listPatternScene fills shapes with a list pattern: a tile of vector
// content, rotated, scaled and as a stroke, which the writer keeps as
// the vector cell of a tiling pattern (ADR-323).
var listPatternScene = gfxtest.Scene{Name: "listpattern", W: 200, H: 150, Draw: func(b *gfx.Builder) {
	tile := gfx.NewTile(gfxtest.Build(func(b *gfx.Builder) {
		b.FillRect(gfx.RectXYWH(0, 0, 10, 10), gfxtest.Indigo)
		b.FillPath(gfxtest.StarPath(15, 15, 5), gfx.NonZero, gfxtest.Rose)
	}), 20, 20)
	b.FillRRect(gfx.NewRRect(gfx.RectXYWH(10, 10, 80, 80), 12), gfx.ListPattern{Tile: tile, Transform: gfx.Translate(10, 10)})
	b.FillRect(gfx.RectXYWH(110, 10, 80, 80), gfx.ListPattern{Tile: tile, Transform: gfx.RotateAbout(0.5, gfx.Pt(150, 50)).Mul(gfx.Scale(1.5, 1.5))})
	b.StrokePath(gfxtest.StarPath(100, 120, 25), gfx.StrokeStyle{Width: 8, MiterLimit: 4}, gfx.ListPattern{Tile: tile, Transform: gfx.Identity})
}}

func TestListPattern(t *testing.T) {
	doc, ops := one(t, listPatternScene.Draw)
	wants(t, "list pattern", ops, "/Pattern cs")
	wants(t, "list pattern", string(doc), "/PatternType 1", "/XStep 20")
	wantsNot(t, "list pattern", string(doc), "/Subtype/Image")
	if n := strings.Count(string(doc), "/PatternType 1"); n != 3 {
		t.Errorf("%d tiling patterns, want 3", n)
	}
}

func TestViewerListPattern(t *testing.T) {
	pdftest.SkipWithoutViewers(t)
	s := listPatternScene
	pg := scenePage(s)
	doc := writeDoc(t, Options{}, pg)
	c := pdftest.Compare(t, doc, 1, 96, renderTela(pg.List, s.W, s.H, 1))
	if bad := c.Within(viewerShare, viewerMean); len(bad) > 0 {
		name := filepath.Join(os.TempDir(), "tela-pdf-"+s.Name+".png")
		pdftest.SideBySide(name, c.Tela, c.Poppler, c.Ghostscript)
		t.Errorf("%s differ beyond the bounds; side by side in %s", strings.Join(bad, ", "), name)
	}
}
