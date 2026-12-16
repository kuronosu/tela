package pdf

import (
	"bytes"
	"errors"
	"math"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/gfx/gfxtest"
)

// page wraps a list drawn by draw in a 200x200 px page.
func page(draw func(b *gfx.Builder)) Page {
	return Page{Size: gfx.Size{W: 150, H: 150}, List: gfxtest.Build(draw)}
}

// one writes a one-page document of draw and returns it with the content
// it draws with (page and forms, decompressed).
func one(t *testing.T, draw func(b *gfx.Builder)) (doc []byte, ops string) {
	t.Helper()
	doc = writeDoc(t, Options{}, page(draw))
	qpdfCheck(t, doc)
	return doc, content(t, doc)
}

func wants(t *testing.T, what, s string, subs ...string) {
	t.Helper()
	for _, sub := range subs {
		if !strings.Contains(s, sub) {
			t.Errorf("%s: no %q in\n%s", what, sub, clip(s))
		}
	}
}

func wantsNot(t *testing.T, what, s string, subs ...string) {
	t.Helper()
	for _, sub := range subs {
		if strings.Contains(s, sub) {
			t.Errorf("%s: unexpected %q in\n%s", what, sub, clip(s))
		}
	}
}

func clip(s string) string {
	if len(s) > 3000 {
		return s[:3000] + "..."
	}
	return s
}

func TestShapes(t *testing.T) {
	_, ops := one(t, func(b *gfx.Builder) {
		b.FillRect(gfx.RectXYWH(10, 10, 50, 20), gfxtest.Indigo)
		b.FillRRect(gfx.NewRRect(gfx.RectXYWH(10, 40, 50, 30), 8), gfxtest.Rose)
		b.FillPath(gfxtest.StarPath(100, 50, 30), gfx.EvenOdd, gfxtest.Emerald)
		var p gfx.Path
		p.MoveTo(gfx.Pt(10, 100))
		p.QuadTo(gfx.Pt(40, 80), gfx.Pt(70, 100))
		p.Close()
		b.FillPath(p, gfx.NonZero, gfxtest.Amber.WithAlpha(0.5))
	})
	wants(t, "shapes", ops,
		"10 10 50 20 re", // the rectangle
		" c\n",           // the rounded corners and the quad, as cubics
		"f*",             // even-odd
		"\nf\n",          // nonzero
		"0.3882353 0.4 0.945098 rg",
	)
}

func TestSolidAlpha(t *testing.T) {
	doc, ops := one(t, func(b *gfx.Builder) {
		b.FillRect(gfx.RectXYWH(10, 10, 50, 20), gfxtest.Indigo.WithAlpha(0.25))
	})
	wants(t, "alpha", ops, " gs\n")
	wants(t, "alpha", string(doc), "/ca 0.25")
}

func TestStrokes(t *testing.T) {
	_, ops := one(t, func(b *gfx.Builder) {
		var p gfx.Path
		p.MoveTo(gfx.Pt(10, 10))
		p.LineTo(gfx.Pt(60, 40))
		p.LineTo(gfx.Pt(110, 10))
		b.StrokePath(p, gfx.StrokeStyle{Width: 6, Join: gfx.JoinRound, Cap: gfx.CapSquare}, gfxtest.Sky)
	})
	wants(t, "native stroke", ops, "6 w", "2 J", "1 j", "\nS\n")

	_, ops = one(t, func(b *gfx.Builder) {
		var p gfx.Path
		p.MoveTo(gfx.Pt(10, 10))
		p.LineTo(gfx.Pt(110, 10))
		b.StrokePath(p, gfx.StrokeStyle{Width: 4, Dashes: []float32{8, 4}}, gfxtest.Sky)
	})
	// Dashes are Tela's own (SVG's rules): the outline is filled.
	wantsNot(t, "dashed stroke", ops, "\nS\n", " d\n")
	wants(t, "dashed stroke", ops, "\nf\n")
}

func TestGradients(t *testing.T) {
	cases := []struct {
		name  string
		paint gfx.Paint
		want  []string
	}{
		{"linear", gfx.LinearGradient{Start: gfx.Pt(0, 0), End: gfx.Pt(100, 0), Stops: gfxtest.Stops(gfxtest.Red, gfxtest.Sky), Interp: gfx.InterpSRGB}, []string{"/ShadingType 2", "/FunctionType 2"}},
		{"oklab", gfx.LinearGradient{Start: gfx.Pt(0, 0), End: gfx.Pt(100, 0), Stops: gfxtest.Stops(gfxtest.Red, gfxtest.Sky)}, []string{"/ShadingType 2", "/FunctionType 0"}},
		{"radial", gfx.RadialGradient{Center: gfx.Pt(50, 50), Radius: gfx.Pt(40, 20), Stops: gfxtest.Stops(gfxtest.Red, gfxtest.Sky)}, []string{"/ShadingType 3"}},
		{"focal", gfx.FocalGradient{Focal: gfx.Pt(40, 40), Center: gfx.Pt(50, 50), Radius: 40, Stops: gfxtest.Stops(gfxtest.Red, gfxtest.Sky)}, []string{"/ShadingType 3"}},
		{"conic", gfx.ConicGradient{Center: gfx.Pt(50, 50), Stops: gfxtest.Stops(gfxtest.Red, gfxtest.Sky)}, []string{"/ShadingType 4"}},
		{"alpha", gfx.LinearGradient{End: gfx.Pt(100, 0), Stops: gfxtest.Stops(gfxtest.Red, gfxtest.Sky.WithAlpha(0))}, []string{"/S/Luminosity", "/ColorSpace/DeviceGray"}},
		{"conic alpha", gfx.ConicGradient{Center: gfx.Pt(50, 50), Stops: gfxtest.Stops(gfxtest.Red, gfxtest.Red.WithAlpha(0))}, []string{"/S/Luminosity", "/PatternType 1"}},
		{"repeat", gfx.LinearGradient{End: gfx.Pt(10, 0), Spread: gfx.SpreadRepeat, Stops: gfxtest.Stops(gfxtest.Red, gfxtest.Sky)}, []string{"/FunctionType 3/Domain[0 10]"}},
		{"reflect", gfx.LinearGradient{End: gfx.Pt(10, 0), Spread: gfx.SpreadReflect, Stops: gfxtest.Stops(gfxtest.Red, gfxtest.Sky)}, []string{"1 0 0 1"}},
	}
	for _, c := range cases {
		doc, ops := one(t, func(b *gfx.Builder) { b.FillRect(gfx.RectXYWH(0, 0, 100, 100), c.paint) })
		wants(t, c.name, ops, "/Pattern cs")
		wantsNot(t, c.name, string(doc), "/Subtype/Image")
		dicts, _ := streams(t, doc)
		wants(t, c.name, string(doc)+strings.Join(dicts, "\n"), c.want...)
	}
	// Too many repetitions: rasterized.
	doc, _ := one(t, func(b *gfx.Builder) {
		b.FillRect(gfx.RectXYWH(0, 0, 200, 200), gfx.LinearGradient{End: gfx.Pt(0.01, 0), Spread: gfx.SpreadRepeat, Stops: gfxtest.Stops(gfxtest.Red, gfxtest.Sky)})
	})
	wants(t, "many periods", string(doc), "/Subtype/Image")
}

func TestImages(t *testing.T) {
	doc, ops := one(t, func(b *gfx.Builder) {
		img := gfxtest.TestImage
		b.DrawImage(img, gfx.RectXYWH(0, 0, 6, 6), gfx.RectXYWH(10, 10, 60, 60), gfx.SampleNearest)
		b.DrawImage(img, gfx.RectXYWH(0, 0, 6, 6), gfx.RectXYWH(80, 10, 60, 60), gfx.SampleNearest) // the same image object
		b.FillRect(gfx.RectXYWH(0, 80, 150, 60), gfx.ImagePattern{Image: img, Transform: gfx.Scale(4, 4), Repeat: gfx.RepeatBoth, Sampling: gfx.SampleNearest})
	})
	if n := strings.Count(string(doc), "/Subtype/Image"); n != 2 { // the image and its soft mask
		t.Errorf("%d images, want 2 (one image, one soft mask, shared)", n)
	}
	wants(t, "images", string(doc), "/SMask ", "/PatternType 1", "/Predictor 15")
	wants(t, "images", ops, " Do")
}

func TestClipsTransforms(t *testing.T) {
	_, ops := one(t, func(b *gfx.Builder) {
		b.PushClipRRect(gfx.NewRRect(gfx.RectXYWH(10, 10, 100, 100), 20))
		b.PushTransform(gfx.RotateAbout(0.5, gfx.Pt(60, 60)))
		b.PushClipPath(gfxtest.StarPath(60, 60, 50), gfx.EvenOdd)
		b.FillRect(gfx.RectXYWH(0, 0, 150, 150), gfxtest.Indigo)
		b.PopClip()
		b.PopTransform()
		b.PopClip()
	})
	wants(t, "clips", ops, "W n", "W* n", " cm\n", "\nq\n", "\nQ\n")
}

func TestLayers(t *testing.T) {
	doc, _ := one(t, func(b *gfx.Builder) {
		b.PushLayer(0.5, gfx.Multiply)
		b.FillRect(gfx.RectXYWH(10, 10, 50, 50), gfxtest.Indigo)
		b.FillRect(gfx.RectXYWH(30, 30, 50, 50), gfxtest.Rose)
		b.PopLayer()
		mask := gfxtest.Build(func(b *gfx.Builder) {
			b.FillRect(gfx.RectXYWH(0, 0, 150, 150), gfx.LinearGradient{End: gfx.Pt(150, 0), Stops: gfxtest.Stops(gfx.White, gfx.Black)})
		})
		b.PushMaskLayer(gfx.Mask{List: mask, Mode: gfx.MaskLuminance}, 1, gfx.SrcOver)
		b.FillRect(gfx.RectXYWH(0, 80, 150, 60), gfxtest.Emerald)
		b.PopLayer()
		b.PushMaskLayer(gfx.Mask{List: mask, Mode: gfx.MaskAlpha}, 1, gfx.SrcOver)
		b.FillRect(gfx.RectXYWH(0, 80, 150, 60), gfxtest.Emerald)
		b.PopLayer()
	})
	wants(t, "layers", string(doc), "/S/Transparency/I true", "/BM/Multiply", "/ca 0.5", "/S/Luminosity", "/S/Alpha")
	wantsNot(t, "layers", string(doc), "/Subtype/Image")
}

func TestRasterFallbacks(t *testing.T) {
	cases := []struct {
		name string
		draw func(b *gfx.Builder)
	}{
		{"blur filter", func(b *gfx.Builder) {
			b.PushLayer(1, gfx.SrcOver, gfx.Blur{StdDev: 4})
			b.FillRect(gfx.RectXYWH(20, 20, 50, 50), gfxtest.Indigo)
			b.PopLayer()
		}},
		{"blurred shadow", func(b *gfx.Builder) {
			b.DrawShadow(gfx.DrawShadow{RRect: gfx.NewRRect(gfx.RectXYWH(20, 20, 60, 60), 8), Offset: gfx.Pt(0, 4), Blur: 12, Color: gfx.Black.WithAlpha(0.3)})
		}},
		{"backdrop filter", func(b *gfx.Builder) {
			gfxtest.Checker(b, gfx.RectXYWH(0, 0, 150, 150), 10)
			b.BackdropFilter(gfx.NewRRect(gfx.RectXYWH(20, 20, 80, 80), 10), gfx.Blur{StdDev: 3})
		}},
		{"filter graph", func(b *gfx.Builder) {
			r := gfx.RectXYWH(10, 10, 90, 90)
			b.PushLayer(0.8, gfx.SrcOver, &gfx.FilterGraph{Region: r, Prims: []gfx.FilterPrim{
				{Op: gfx.FeTurbulence{BaseFreqX: 0.05, BaseFreqY: 0.05, Octaves: 2}, Subregion: r},
				{Op: gfx.FeComposite{Op: gfx.CompositeIn}, In: []gfx.FilterInput{0, gfx.SourceGraphic}, Subregion: r},
			}})
			b.FillRect(gfx.RectXYWH(20, 20, 50, 50), gfxtest.Indigo)
			b.PopLayer()
		}},
		{"plus-lighter", func(b *gfx.Builder) {
			b.FillRect(gfx.RectXYWH(10, 10, 50, 50), gfxtest.Indigo)
			b.PushLayer(1, gfx.PlusLighter)
			b.FillRect(gfx.RectXYWH(30, 30, 50, 50), gfxtest.Rose)
			b.PopLayer()
		}},
	}
	for _, c := range cases {
		doc, _ := one(t, c.draw)
		wants(t, c.name, string(doc), "/Subtype/Image")
	}
	// A sharp shadow stays vector.
	doc, _ := one(t, func(b *gfx.Builder) {
		b.DrawShadow(gfx.DrawShadow{RRect: gfx.NewRRect(gfx.RectXYWH(20, 20, 60, 60), 8), Offset: gfx.Pt(4, 4), Color: gfx.Black.WithAlpha(0.3)})
		b.DrawShadow(gfx.DrawShadow{RRect: gfx.NewRRect(gfx.RectXYWH(20, 90, 60, 40), 8), Spread: 2, Color: gfx.Black.WithAlpha(0.3), Inset: true})
	})
	wantsNot(t, "sharp shadow", string(doc), "/Subtype/Image")
}

// The resolution of a fallback follows Options.RasterDPI.
func TestRasterDPI(t *testing.T) {
	draw := func(b *gfx.Builder) {
		b.PushLayer(1, gfx.SrcOver, gfx.Blur{StdDev: 2})
		b.FillRect(gfx.RectXYWH(20, 20, 40, 40), gfxtest.Indigo)
		b.PopLayer()
	}
	width := func(dpi float32) string {
		doc := writeDoc(t, Options{RasterDPI: dpi}, page(draw))
		dicts, _ := streams(t, doc)
		for _, d := range dicts {
			if strings.Contains(d, "/Subtype/Image") && strings.Contains(d, "/DeviceRGB") {
				i := strings.Index(d, "/Width ")
				return strings.Fields(d[i+7:])[0][:strings.IndexAny(strings.Fields(d[i+7:])[0]+"/", "/")]
			}
		}
		return ""
	}
	lo, hi := width(72), width(288)
	if lo == "" || hi == "" || len(hi) < len(lo) || lo == hi {
		t.Errorf("fallback widths at 72 and 288 dpi: %q, %q", lo, hi)
	}
}

func TestText(t *testing.T) {
	f := gfxtest.FontA
	doc, ops := one(t, func(b *gfx.Builder) {
		run := f.Run("AoS li", 20, 10, 40, gfxtest.Slate)
		run.Text = "AoS li"
		for i := range run.Glyphs {
			run.Glyphs[i].Cluster = int32(i)
		}
		b.DrawGlyphRun(run)
		// A color glyph: drawn as a form, under invisible text.
		b.DrawGlyphRun(f.Run("*%", 30, 10, 100, gfxtest.Rose))
	})
	wants(t, "text", ops, "BT", " Tf", " TJ", "ET", "3 Tr")
	wants(t, "text", string(doc), "/Subtype/Type0", "/Encoding/Identity-H", "/CIDFontType2", "/FontFile2", "/ToUnicode", "/CIDToGIDMap/Identity")
	_, data := streams(t, doc)
	found := false
	for _, d := range data {
		if bytes.Contains(d, []byte("begincmap")) {
			found = true
			wants(t, "ToUnicode", string(d), "<0041>", "<006F>", "<0053>")
		}
	}
	if !found {
		t.Error("no ToUnicode CMap")
	}
}

// A font is asked for the list of a color glyph once to know that it is
// one, and once to draw it, however often a document shows it.
func TestColorGlyphOnce(t *testing.T) {
	before := gfxtest.FontA.Colors.Load()
	draw := func(b *gfx.Builder) { b.DrawGlyphRun(gfxtest.FontA.Run("%A%%", 20, 10, 40, gfxtest.Slate)) }
	writeDoc(t, Options{}, page(draw), page(draw))
	if n := gfxtest.FontA.Colors.Load() - before; n != 2 {
		t.Errorf("ColorGlyph called %d times, want 2", n)
	}
}

// Glyph runs that a page shows in a gradient fill with the gradient.
func TestTextGradient(t *testing.T) {
	_, ops := one(t, func(b *gfx.Builder) {
		b.DrawGlyphRun(gfxtest.FontA.Run("AoS", 40, 10, 60, gfx.LinearGradient{Start: gfx.Pt(10, 0), End: gfx.Pt(100, 0), Stops: gfxtest.Stops(gfxtest.Indigo, gfxtest.Rose)}))
	})
	wants(t, "gradient text", ops, "/Pattern cs", " TJ")
}

// TestTextOnly: glyphs drawn as paths keep their characters, invisible.
func TestTextOnly(t *testing.T) {
	run := gfxtest.FontA.Run("A", 30, 10, 50, gfx.Transparent)
	run.Text = "A"
	_, ops := one(t, func(b *gfx.Builder) { b.DrawGlyphRun(run) })
	wantsNot(t, "transparent", ops, "Tj", "TJ")
	run.TextOnly = true
	_, ops = one(t, func(b *gfx.Builder) { b.DrawGlyphRun(run) })
	wants(t, "text only", ops, "3 Tr", "TJ")
	wantsNot(t, "text only", ops, "0 Tr")
}

func TestMetadata(t *testing.T) {
	doc := writeDoc(t, Options{Title: "Report", Author: "Ünïcode"}, page(func(b *gfx.Builder) {}))
	wants(t, "info", string(doc), "/Title(Report)", "/Author<FEFF", "/Producer(Tela)")
	wantsNot(t, "info", string(doc), "/CreationDate", "/ID")
	doc = writeDoc(t, Options{Title: `A (b) \ (`, Subject: "x\ny"}, Page{Size: A4}, page(func(b *gfx.Builder) {}))
	qpdfCheck(t, doc) // pages without a list, and with an empty one
	wants(t, "info", string(doc), `/Title(A \(b\) \\ \()`, `/Subject(x\ny)`, "/Count 2")
}

// TestClusterTexts: the glyphs that advance share the characters of their
// cluster, or the first shows them at the cluster's width; a glyph shows
// each text it stands for with a CID of its own.
func TestClusterTexts(t *testing.T) {
	const o, a, i = gfxtest.GlyphO, gfxtest.GlyphA, gfxtest.GlyphI
	adv := gfxtest.FontA.Advance
	mark := gfxtest.GlyphLoop // no advance
	if adv(mark) != 0 {
		mark = 1000
		gfxtest.FontA.Glyphs[mark] = &gfxtest.TestGlyph{}
		defer delete(gfxtest.FontA.Glyphs, mark)
	}
	type g = gfx.Glyph
	w := New(nil, Options{})
	for _, c := range []struct {
		name, text string
		gs         []gfx.Glyph
		want       []string
		wide       int // the glyph as wide as its cluster, or -1
	}{
		{"one each", "ab", []g{{ID: o}, {ID: a, Cluster: 1}}, []string{"a", "b"}, -1},
		{"two glyphs, two characters", "xyz", []g{{ID: o}, {ID: a}, {ID: i, Cluster: 2}}, []string{"x", "y", "z"}, -1},
		{"two glyphs, three characters", "xyz", []g{{ID: o}, {ID: a}}, []string{"x", "yz"}, -1},
		{"two glyphs, one character", "ำข", []g{{ID: o}, {ID: a}, {ID: i, Cluster: 3}}, []string{"ำ", "", "ข"}, 0},
		{"a mark", "xyz", []g{{ID: mark}, {ID: o}, {ID: i, Cluster: 2}}, []string{"", "xy", "z"}, -1},
		{"right to left", "لا", []g{{ID: o}, {ID: a}}, []string{"لا", ""}, 0},
	} {
		got, widths := w.clusterTexts(gfx.DrawGlyphRun{Font: gfxtest.FontA, Size: 10, Glyphs: c.gs, Text: c.text})
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
		for k, g := range c.gs {
			want := adv(g.ID)
			if k == c.wide {
				want = adv(o) + adv(a)
			}
			if widths[k] != want {
				t.Errorf("%s: glyph %d is %v wide, want %v", c.name, k, widths[k], want)
			}
		}
	}
	f := newFont(gfxtest.FontA)
	_, c1 := f.cidFor(f.src, o, "a", 1, false, false)
	_, c2 := f.cidFor(f.src, o, "b", 1, false, false)
	_, c3 := f.cidFor(f.src, o, "a", 1, false, false)
	_, c4 := f.cidFor(f.src, o, "", 1, false, true)
	if c1 == c2 || c1 != c3 || c4 != c1 {
		t.Errorf("CIDs %d %d %d %d", c1, c2, c3, c4)
	}
}

func TestEmptyAndErrors(t *testing.T) {
	var buf bytes.Buffer
	w := New(&buf, Options{})
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	qpdfCheck(t, buf.Bytes())
	wants(t, "empty", buf.String(), "/Count 1", "/MediaBox[0 0 595.27")
	if err := w.AddPage(Page{Size: A4}); !errors.Is(err, ErrClosed) {
		t.Errorf("AddPage after Close: %v", err)
	}
	if err := w.Close(); !errors.Is(err, ErrClosed) {
		t.Errorf("Close after Close: %v", err)
	}
	w = New(&buf, Options{})
	for _, s := range []gfx.Size{{}, {W: -1, H: 1}, {W: float32(math.Inf(1)), H: 1}, {W: float32(math.NaN()), H: 1}} {
		if err := w.AddPage(Page{Size: s}); err == nil {
			t.Errorf("AddPage(%v): no error", s)
		}
	}
	if err := w.AddPage(Page{Size: A4, Transform: gfx.Affine{0, 0, 0, 0, 1, 0}}); err == nil {
		t.Error("AddPage with a singular transform: no error")
	}
}

// failWriter fails after n bytes.
type failWriter struct{ n int }

var errWrite = errors.New("write failed")

func (f *failWriter) Write(p []byte) (int, error) {
	if len(p) > f.n {
		k := f.n
		f.n = 0
		return k, errWrite
	}
	f.n -= len(p)
	return len(p), nil
}

func TestWriteError(t *testing.T) {
	w := New(&failWriter{n: 100}, Options{})
	pg := scenePage(gfxtest.Scenes()[0])
	err := w.AddPage(pg)
	if err == nil {
		err = w.Close()
	}
	if !errors.Is(err, errWrite) {
		t.Errorf("err = %v, want the writer's error", err)
	}
}

// Only what falls on the page is written: a long list paginates by
// translating it.
func TestPagination(t *testing.T) {
	dl := gfxtest.Build(func(b *gfx.Builder) {
		for i := range 10 {
			b.FillRect(gfx.RectXYWH(10, float32(i*100+10), 50, 50), gfxtest.Indigo)
		}
	})
	var pages []Page
	for k := range 5 {
		pages = append(pages, Page{Size: gfx.Size{W: 150, H: 150}, Transform: gfx.Scale(0.75, 0.75).Mul(gfx.Translate(0, -float32(k*200))), List: dl})
	}
	doc := writeDoc(t, Options{}, pages...)
	qpdfCheck(t, doc)
	wants(t, "pages", string(doc), "/Count 5")
	_, data := streams(t, doc)
	for _, d := range data {
		if n := strings.Count(string(d), " re\n"); n > 2+1 { // its two squares (and no clip of its own)
			t.Errorf("a page draws %d rectangles, want 2", n)
		}
	}
}

// The same pages give the same bytes, and every scene of the shared
// rasterizer suite gives a valid document. TestDocumentDeterministic
// checks that every architecture writes the same bytes.
func TestDeterministic(t *testing.T) {
	for _, s := range append(gfxtest.Scenes(), cardScene) {
		pg := scenePage(s)
		a := writeDoc(t, Options{Title: s.Name}, pg)
		b := writeDoc(t, Options{Title: s.Name}, pg)
		if !bytes.Equal(a, b) {
			t.Errorf("%s: two writes differ", s.Name)
		}
		qpdfCheck(t, a)
	}
}

// Lists of random commands, with degenerate and non-finite values, never
// make the Writer panic, and give documents qpdf accepts.
func TestRobust(t *testing.T) {
	n := 300
	if testing.Short() {
		n = 60
	}
	for seed := range n {
		r := rand.New(rand.NewPCG(uint64(seed), 7))
		dl := gfxtest.Build(func(b *gfx.Builder) { randomList(r, b, 0) })
		doc := func() (doc []byte) {
			defer func() {
				if e := recover(); e != nil {
					t.Fatalf("seed %d: panic %v", seed, e)
				}
			}()
			return writeDoc(t, Options{RasterDPI: 48}, Page{Size: gfx.Size{W: 100, H: 100}, List: dl})
		}()
		if seed%10 == 0 {
			qpdfCheck(t, doc)
		}
	}
}

// randomList records random commands, backdrop filters in masks included.
func randomList(r *rand.Rand, b *gfx.Builder, depth int) {
	num := func() float32 {
		switch r.IntN(20) {
		case 0:
			return float32(math.NaN())
		case 1:
			return float32(math.Inf(1 - 2*r.IntN(2)))
		case 2:
			return 0
		case 3:
			return float32(r.NormFloat64() * 1e9)
		}
		return float32(r.Float64()*180 - 20)
	}
	pt := func() gfx.Point { return gfx.Pt(num(), num()) }
	rect := func() gfx.Rect { return gfx.RectXYWH(num(), num(), num(), num()) }
	color := func() gfx.Color {
		return gfx.Color{R: r.Float32() * 1.2, G: r.Float32(), B: r.Float32(), A: r.Float32()*1.2 - 0.1}
	}
	stops := func() []gfx.GradientStop {
		var s []gfx.GradientStop
		for range r.IntN(5) {
			s = append(s, gfx.GradientStop{Offset: r.Float32()*1.4 - 0.2, Color: color()})
		}
		return s
	}
	paint := func() gfx.Paint {
		switch r.IntN(8) {
		case 0:
			return gfx.LinearGradient{Start: pt(), End: pt(), Stops: stops(), Spread: gfx.SpreadMode(r.IntN(3)), Interp: gfx.ColorSpace(r.IntN(3))}
		case 1:
			return gfx.RadialGradient{Center: pt(), Radius: pt(), Stops: stops(), Spread: gfx.SpreadMode(r.IntN(3))}
		case 2:
			return gfx.FocalGradient{Focal: pt(), Center: pt(), FocalRadius: num(), Radius: num(), Stops: stops(), Spread: gfx.SpreadMode(r.IntN(3))}
		case 3:
			return gfx.ConicGradient{Center: pt(), StartAngle: num(), Stops: stops()}
		case 4:
			return gfx.ImagePattern{Image: gfxtest.TestImage, Transform: gfx.Affine{num() / 20, 0, 0, num() / 20, num(), num()}, Repeat: gfx.PatternRepeat(r.IntN(4))}
		}
		return color()
	}
	path := func() gfx.Path {
		var p gfx.Path
		p.MoveTo(pt())
		for range r.IntN(8) {
			switch r.IntN(5) {
			case 0:
				p.MoveTo(pt())
			case 1:
				p.LineTo(pt())
			case 2:
				p.QuadTo(pt(), pt())
			case 3:
				p.CubicTo(pt(), pt(), pt())
			case 4:
				p.Close()
			}
		}
		return p
	}
	for range r.IntN(8) + 1 {
		switch r.IntN(14) {
		case 0:
			b.FillRect(rect(), paint())
		case 1:
			b.FillRRect(gfx.NewRRect(rect(), num()/4), paint())
		case 2:
			b.FillPath(path(), gfx.FillRule(r.IntN(2)), paint())
		case 3:
			var dashes []float32
			if r.IntN(3) == 0 {
				dashes = []float32{num(), num() / 2}
			}
			b.StrokePath(path(), gfx.StrokeStyle{Width: num() / 10, Join: gfx.LineJoin(r.IntN(3)), Cap: gfx.LineCap(r.IntN(3)), MiterLimit: num() / 20, Dashes: dashes}, paint())
		case 4:
			b.DrawImage(gfxtest.TestImage, gfx.RectXYWH(num()/30, num()/30, num()/30, num()/30), rect(), gfx.Sampling(r.IntN(2)))
		case 5:
			b.DrawShadow(gfx.DrawShadow{RRect: gfx.NewRRect(rect(), num()/4), Offset: pt(), Blur: num() / 10, Spread: num() / 10, Color: color(), Inset: r.IntN(2) == 0})
		case 6:
			run := gfxtest.FontA.Run("AoS*%@? li", num()/4, num(), num(), paint())
			run.Text = "AoS*%@? li"
			for i := range run.Glyphs {
				run.Glyphs[i].Cluster = int32(r.IntN(12) - 1)
			}
			b.DrawGlyphRun(run)
		case 7:
			b.BackdropFilterOpacity(gfx.NewRRect(rect(), num()/4), r.Float32(), gfx.Blur{StdDev: num() / 20})
		default:
			if depth > 3 {
				continue
			}
			switch r.IntN(5) {
			case 0:
				b.PushClipRect(rect())
				randomList(r, b, depth+1)
				b.PopClip()
			case 1:
				b.PushClipPath(path(), gfx.FillRule(r.IntN(2)))
				randomList(r, b, depth+1)
				b.PopClip()
			case 2:
				b.PushTransform(gfx.Affine{num() / 50, num() / 200, num() / 200, num() / 50, num(), num()})
				randomList(r, b, depth+1)
				b.PopTransform()
			case 3:
				var filters []gfx.Filter
				if r.IntN(3) == 0 {
					filters = append(filters, gfx.Blur{StdDev: num() / 20})
				}
				var mask gfx.Mask
				if r.IntN(3) == 0 {
					mask = gfx.Mask{List: gfxtest.Build(func(b *gfx.Builder) { randomList(r, b, depth+2) }), Mode: gfx.MaskMode(r.IntN(2))}
				}
				b.PushMaskLayer(mask, r.Float32()*1.2-0.1, gfx.BlendMode(r.IntN(int(gfx.Xor)+1)), filters...)
				randomList(r, b, depth+1)
				b.PopLayer()
			case 4:
				b.PushClipRRect(gfx.NewRRect(rect(), num()/4))
				randomList(r, b, depth+1)
				b.PopClip()
			}
		}
	}
}
