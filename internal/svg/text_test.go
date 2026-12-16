package svg

import (
	"math"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/stdfonts"
	"github.com/kuronosu/tela/internal/text"
)

// The tests of text that do not need resvg's suite (TestResvg measures the
// rendering against it): the collection of text content, positions, the
// layout invariants, the conversion per font collection and the limits.
// They use the deterministic fonts of internal/stdfonts.

var (
	testFontsOnce sync.Once
	testFonts     *text.Collection
)

func stdFonts() *text.Collection {
	testFontsOnce.Do(func() { testFonts = stdfonts.NewCollection() })
	return testFonts
}

// chunksOf returns the texts of the chunks of the first text element of
// src.
func chunksOf(t *testing.T, src string) []string {
	t.Helper()
	root, err := decode([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	c := &conv{ids: map[string]*element{}, active: map[*element]bool{}}
	indexIDs(root, c.ids)
	var find func(e *element) *element
	find = func(e *element) *element {
		if e.tag == "text" {
			return e
		}
		for _, ch := range e.children {
			if f := find(ch); f != nil {
				return f
			}
		}
		return nil
	}
	e := find(root)
	if e == nil {
		t.Fatal("no text element")
	}
	d := c.describeText(e, c.styleOf(e), c.ancestry(e)[1:], viewport{100, 100})
	var out []string
	for _, ch := range d.chunks {
		out = append(out, ch.text)
	}
	return out
}

func TestTextContent(t *testing.T) {
	for _, tt := range []struct {
		name, body string
		want       []string
	}{
		{"collapse", "<text>\n   Some \t text\n  </text>", []string{"Some text"}},
		{"preserve", `<text xml:space="preserve">  a  b </text>`, []string{"  a  b "}},
		{"preserve newlines", "<text xml:space=\"preserve\">a\nb</text>", []string{"a b"}},
		{"tspan spaces", "<text>a <tspan> b</tspan> c</text>", []string{"a b c"}},
		{"nested", "<text>\n  A<tspan>B<tspan>C</tspan></tspan>D\n</text>", []string{"ABCD"}},
		{"x list", `<text x="1 2 3">abcd</text>`, []string{"a", "b", "cd"}},
		{"absolute tspan", `<text>A<tspan x="9">B</tspan>C</text>`, []string{"A", "BC"}},
		{"unknown element", "<text>a<foo>b</foo>c</text>", []string{"ac"}},
		{"display none", `<text>a<tspan display="none">b</tspan>c</text>`, []string{"ac"}},
		{"tref", `<text>[<tref href="#t"/>]</text><defs><text id="t">Re<tspan>f</tspan></text></defs>`, []string{"[Ref]"}},
		{"tref to unknown", `<foo id="t">x</foo><text>a<tref href="#t"/></text>`, []string{"a"}},
		{"a is a tspan", `<text><a href="#x">link</a></text>`, []string{"link"}},
		{"astral", "<text>a\U0001F600b</text>", []string{"a\U0001F600b"}},
		{"empty", "<text>   </text>", nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := chunksOf(t, `<svg xmlns="http://www.w3.org/2000/svg">`+tt.body+`</svg>`)
			if strings.Join(got, "|") != strings.Join(tt.want, "|") || len(got) != len(tt.want) {
				t.Errorf("chunks %q, want %q", got, tt.want)
			}
		})
	}
}

// glyphRuns records doc with the standard fonts and returns its glyph runs.
func glyphRuns(t *testing.T, doc *Doc, opts Options) []gfx.DrawGlyphRun {
	t.Helper()
	l := doc.Record(opts)
	var out []gfx.DrawGlyphRun
	if l == nil {
		return nil
	}
	for i := 0; i < l.Len(); i++ {
		if r, ok := l.At(i).(gfx.DrawGlyphRun); ok {
			out = append(out, r)
		}
	}
	return out
}

func parseText(t *testing.T, body string) *Doc {
	t.Helper()
	d, err := Parse([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="200" height="100" font-family="sans-serif">` + body + `</svg>`))
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestTextNeedsFonts(t *testing.T) {
	d := parseText(t, `<text x="10" y="50">Hello</text>`)
	if runs := glyphRuns(t, d, Options{CurrentColor: gfx.Black}); len(runs) != 0 {
		t.Errorf("without fonts: %d glyph runs, want none", len(runs))
	}
	runs := glyphRuns(t, d, Options{CurrentColor: gfx.Black, Fonts: stdFonts()})
	if len(runs) != 1 || len(runs[0].Glyphs) != 5 {
		t.Fatalf("with fonts: %+v, want one run of 5 glyphs", runs)
	}
	if g := runs[0].Glyphs[0]; g.X != 10 || g.Y != 50 {
		t.Errorf("first glyph at %v,%v, want 10,50", g.X, g.Y)
	}
}

func TestTextAnchor(t *testing.T) {
	x := func(anchor string) (first, last float32) {
		d := parseText(t, `<text x="100" y="50" text-anchor="`+anchor+`">Hello</text>`)
		runs := glyphRuns(t, d, Options{Fonts: stdFonts()})
		if len(runs) != 1 {
			t.Fatalf("%s: %d runs", anchor, len(runs))
		}
		g := runs[0].Glyphs
		return g[0].X, g[len(g)-1].X
	}
	s0, s1 := x("start")
	m0, m1 := x("middle")
	e0, e1 := x("end")
	if s0 != 100 {
		t.Errorf("start: first glyph at %v, want 100", s0)
	}
	w := 100 - e0 // the text's advance
	if !(w > 10) || math.Abs(float64(m0-(100-w/2))) > 1e-3 || s1-s0 != m1-m0 || s1-s0 != e1-e0 {
		t.Errorf("start %v..%v, middle %v..%v, end %v..%v: not one width apart", s0, s1, m0, m1, e0, e1)
	}
}

func TestTextCurrentColor(t *testing.T) {
	if d := parseText(t, `<text fill="currentColor">a</text>`); !d.UsesCurrentColor() {
		t.Error("text filled with currentColor: UsesCurrentColor is false")
	}
	if d := parseText(t, `<text fill="red">a</text>`); d.UsesCurrentColor() {
		t.Error("red text: UsesCurrentColor is true")
	}
	if d := parseText(t, `<text fill="red" text-decoration="underline">a<tspan fill="currentColor">b</tspan></text>`); !d.UsesCurrentColor() {
		t.Error("tspan with currentColor: UsesCurrentColor is false")
	}
}

func TestTextTreeCache(t *testing.T) {
	d := parseText(t, `<text x="10" y="50">Hello</text>`)
	f := stdFonts()
	a := d.tree(&Options{Fonts: f})
	if b := d.tree(&Options{Fonts: f}); a != b {
		t.Error("the same fonts converted the document again")
	}
	if b := d.tree(&Options{Fonts: f, FontsGen: 1}); a == b {
		t.Error("a new FontsGen reused the old tree")
	}
	if b := d.tree(&Options{}); b != &d.root {
		t.Error("no fonts: not the parsed tree")
	}
	plain := parseText(t, `<rect width="10" height="10"/>`)
	if plain.src != nil || plain.tree(&Options{Fonts: f}) != &plain.root {
		t.Error("a document without text keeps a source or converts again")
	}
}

// TestTextLimits: the text beyond the limits is not drawn; the rest of the
// document is.
func TestTextLimits(t *testing.T) {
	for _, c := range []struct{ name, big string }{
		{"one text", `<text>` + strings.Repeat("ab ", maxTextChars/3+1) + `</text>`},
		{"trefs", `<defs><text id="t">` + strings.Repeat("ab ", 1000) + `</text></defs><text>` + strings.Repeat(`<tref href="#t"/>`, 5000) + `</text>`},
		{"chunks", `<text x="` + strings.Repeat("1 ", maxTextChars/8) + `">` + strings.Repeat("ab ", maxTextChars/20) + `</text>`},
	} {
		d, err := Parse([]byte(svgDoc(`<text y="20">first</text>` + c.big + `<rect width="5" height="5"/>`)))
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		l := d.Record(Options{Fonts: stdFonts()})
		if got := l.String(); l.Len() != 2 || !strings.Contains(got, "DrawGlyphRun") || !strings.Contains(got, "FillPath") {
			t.Errorf("%s: %d commands, want the first text and the rectangle", c.name, l.Len())
		}
	}
}

// TestTextLinear: laying out a long text allocates in proportion to it.
func TestTextLinear(t *testing.T) {
	const n = 20000
	for _, c := range []struct{ name, body string }{
		{"one chunk", `<text font-size="1">` + strings.Repeat("hello wor ", n/10) + `</text>`},
		{"spans", `<text font-size="1">` + strings.Repeat(`<tspan fill="red">hello wor </tspan>`, n/10) + `</text>`},
	} {
		d := parseText(t, c.body)
		fonts := stdFonts()
		d.Record(Options{Fonts: fonts, FontsGen: 1})
		var m0, m1 runtime.MemStats
		runtime.ReadMemStats(&m0)
		d.Record(Options{Fonts: fonts, FontsGen: 2})
		runtime.ReadMemStats(&m1)
		if per := (m1.TotalAlloc - m0.TotalAlloc) / n; per > 4000 {
			t.Errorf("%s: %d bytes allocated per character", c.name, per)
		}
	}
}

// TestTextOfRuns: the glyph runs carry the text they show, also where the
// glyphs are placed one by one or drawn as paths.
func TestTextOfRuns(t *testing.T) {
	for _, c := range []struct {
		body string
		want []string
	}{
		{`<text y="20">Total revenue 2024</text>`, []string{"Total revenue 2024"}},
		{`<text y="20">ab<tspan fill="red">cd</tspan></text>`, []string{"ab", "cd"}},
		{`<text y="20" rotate="10">ab</text>`, []string{"a", "b"}},
		{`<text y="20">שלום</text>`, []string{"שלום"}},
		{`<text y="20" stroke="red">ab</text>`, []string{"ab"}},
		{`<linearGradient id="g"><stop stop-color="red"/><stop offset="1"/></linearGradient><text y="20" fill="url(#g)">ab</text>`, []string{"ab"}},
	} {
		var got []string
		for _, r := range glyphRuns(t, parseText(t, c.body), Options{Fonts: stdFonts()}) {
			got = append(got, r.Text)
			for i, g := range r.Glyphs {
				// The clusters of these texts are characters.
				if rs := []rune(r.Text); len(rs) == len(r.Glyphs) && g.Cluster != int32(len(string(rs[:i]))) && !strings.HasPrefix(r.Text, "ש") {
					t.Errorf("%s: glyph %d has cluster %d", c.body, i, g.Cluster)
				}
			}
			if pathed := strings.Contains(c.body, "stroke=") || strings.Contains(c.body, "url("); r.TextOnly != pathed || pathed != (r.Paint == gfx.Paint(gfx.Transparent)) {
				t.Errorf("%s: TextOnly %v, paint %v", c.body, r.TextOnly, r.Paint)
			}
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: texts %q, want %q", c.body, got, c.want)
		}
	}
}

func TestTextPathMeasure(t *testing.T) {
	var line gfx.Path
	line.MoveTo(gfx.Pt(0, 0))
	line.LineTo(gfx.Pt(3, 4))
	if l := pathLength(line); math.Abs(float64(l)-5) > 1e-5 {
		t.Errorf("line length %v, want 5", l)
	}
	// A circle of radius 100 as four cubics.
	var circle gfx.Path
	circle.AddCircle(gfx.Pt(0, 0), 100)
	if l := pathLength(circle); math.Abs(float64(l)-200*math.Pi) > 0.2 {
		t.Errorf("circle length %v, want %v", l, 200*math.Pi)
	}
	m := measure(line)
	x, y, a, ok := m.at(2.5)
	if !ok || math.Abs(float64(x)-1.5) > 1e-5 || math.Abs(float64(y)-2) > 1e-5 || math.Abs(float64(a)-53.130102) > 1e-3 {
		t.Errorf("midpoint %v,%v at %v degrees (%v), want 1.5,2 at 53.13", x, y, a, ok)
	}
	if _, _, _, ok := m.at(5.1); ok {
		t.Error("past the end: ok")
	}
}

func TestTextPath(t *testing.T) {
	d := parseText(t, `<path id="p" d="M10 50 H190"/><text><textPath href="#p" startOffset="20">ab</textPath></text>`)
	runs := glyphRuns(t, d, Options{Fonts: stdFonts()})
	if len(runs) == 0 {
		t.Fatal("no glyphs on the path")
	}
	// Along a horizontal line, the glyphs are only moved.
	if g := runs[0].Glyphs[0]; math.Abs(float64(g.X)-30) > 1e-3 || math.Abs(float64(g.Y)-50) > 1e-3 {
		t.Errorf("first glyph at %v,%v, want 30,50", g.X, g.Y)
	}
}

func TestSVGGlyph(t *testing.T) {
	doc := []byte(`<svg xmlns="http://www.w3.org/2000/svg" id="glyph3"><rect y="-800" width="500" height="800" fill="currentColor"/>` +
		`<defs><g id="glyph5" transform="translate(100 0)"><rect y="-100" width="100" height="100"/></g></defs></svg>`)
	l := drawSVGGlyph(doc, 3, 1000, gfx.White)
	if l == nil {
		t.Fatal("glyph 3: no list")
	}
	if b := l.Bounds(); math.Abs(float64(b.X1)-0.5) > 1e-4 || math.Abs(float64(b.Y0)+0.8) > 1e-4 {
		t.Errorf("glyph 3 bounds %v, want 0,-0.8 to 0.5,0 in em", b)
	}
	if fp, ok := l.At(1).(gfx.FillPath); !ok || fp.Paint != gfx.Paint(gfx.White) {
		t.Errorf("glyph 3 does not paint with the foreground: %v", l.At(1))
	}
	if l := drawSVGGlyph(doc, 5, 1000, gfx.Black); l == nil || math.Abs(float64(l.Bounds().X0)-0.1) > 1e-4 {
		t.Errorf("glyph 5 (an element of the document): %v", l)
	}
	if l := drawSVGGlyph(doc, 4, 1000, gfx.Black); l != nil {
		t.Error("glyph 4 is not in the document")
	}
}

// visualText lays out the first text element of src with the standard
// fonts and returns the first character of each cluster of each chunk, in
// visual order (left to right).
func visualText(t *testing.T, src string) []string {
	t.Helper()
	root, err := decode([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	c := &conv{ids: map[string]*element{}, active: map[*element]bool{}, fonts: stdFonts()}
	indexIDs(root, c.ids)
	var find func(e *element) *element
	find = func(e *element) *element {
		if e.tag == "text" {
			return e
		}
		for _, ch := range e.children {
			if f := find(ch); f != nil {
				return f
			}
		}
		return nil
	}
	e := find(root)
	d := c.describeText(e, c.styleOf(e), c.ancestry(e)[1:], viewport{100, 100})
	var out []string
	for i := range d.chunks {
		var b strings.Builder
		for _, cl := range c.shapeChunk(d, &d.chunks[i]) {
			b.WriteRune(cl.r)
		}
		out = append(out, b.String())
	}
	return out
}

// TestTextUnicodeBidi checks unicode-bidi on text and tspan elements as
// Chromium 159 shows them (ADR-332; usvg ignores the property): the text
// element applies an override to all of its content, a tspan brackets its
// own characters, a plaintext text element takes the direction of its
// first strong character, and unicode-bidi is not inherited.
func TestTextUnicodeBidi(t *testing.T) {
	for _, tt := range []struct {
		name, body string
		want       []string
	}{
		{"override rtl", `<text direction="rtl" unicode-bidi="bidi-override">abc def</text>`, []string{"fed cba"}},
		{"isolate-override rtl", `<text direction="rtl" unicode-bidi="isolate-override">abc def</text>`, []string{"fed cba"}},
		{"override ltr", `<text direction="ltr" unicode-bidi="bidi-override">abc def</text>`, []string{"abc def"}},
		{"isolate on text does nothing", `<text direction="rtl" unicode-bidi="isolate">abc def</text>`, []string{"abc def"}},
		{"override in CSS", `<text style="direction: rtl; unicode-bidi: bidi-override">abc</text>`, []string{"cba"}},
		{"tspan override", `<text>abc <tspan direction="rtl" unicode-bidi="bidi-override">def ghi</tspan> xyz</text>`, []string{"abc ihg fed xyz"}},
		{"tspan embed", `<text>abc <tspan direction="rtl" unicode-bidi="embed">def ghi</tspan> xyz</text>`, []string{"abc def ghi xyz"}},
		{"nested", `<text>ab<tspan unicode-bidi="bidi-override" direction="rtl">cd<tspan unicode-bidi="bidi-override" direction="ltr">ef</tspan>gh</tspan>ij</text>`,
			[]string{"abhgefdcij"}},
		{"embed inside override", `<text direction="rtl" unicode-bidi="bidi-override">ab<tspan unicode-bidi="embed" direction="ltr">cd</tspan>ef</text>`,
			[]string{"fecdba"}},
		{"not inherited", `<text>ab<tspan direction="rtl" unicode-bidi="bidi-override">cd<tspan unicode-bidi="normal">ef</tspan></tspan>gh</text>`,
			[]string{"abfedcgh"}},
		// Each chunk brackets its part of the element.
		{"across chunks", `<text>ab<tspan direction="rtl" unicode-bidi="bidi-override">cd<tspan x="50">ef</tspan>gh</tspan></text>`,
			[]string{"abdc", "hgfe"}},
		{"plaintext text", `<text unicode-bidi="plaintext">مرحبا abc!</text>`, []string{"!abc ابحرم"}},
		{"plaintext tspan", `<text>abc <tspan unicode-bidi="plaintext">مرحبا!</tspan> def</text>`, []string{"abc !ابحرم def"}},
		{"display none inside", `<text>a<tspan direction="rtl" unicode-bidi="bidi-override">b<tspan display="none">x</tspan>cd</tspan>e</text>`,
			[]string{"adcbe"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := visualText(t, `<svg xmlns="http://www.w3.org/2000/svg" font-family="sans-serif">`+tt.body+`</svg>`)
			if strings.Join(got, "|") != strings.Join(tt.want, "|") {
				t.Errorf("visual %q, want %q", got, tt.want)
			}
		})
	}
}

func TestParseSizeAdjust(t *testing.T) {
	for _, tt := range []struct {
		v    string
		want sizeAdjust
		ok   bool
	}{
		{"none", sizeAdjust{}, true},
		{"0.5", sizeAdjust{set: true, value: 0.5}, true},
		{"0", sizeAdjust{set: true}, true},
		{"from-font", sizeAdjust{set: true, fromFont: true}, true},
		{"cap-height 0.7", sizeAdjust{set: true, metric: capHeight, value: 0.7}, true},
		{"ch-width from-font", sizeAdjust{set: true, metric: chWidth, fromFont: true}, true},
		{"ic-width 1", sizeAdjust{set: true, metric: icWidth, value: 1}, true},
		{"ic-height 1", sizeAdjust{set: true, metric: icHeight, value: 1}, true},
		{"ex-height 2", sizeAdjust{set: true, value: 2}, true},
		{"-1", sizeAdjust{}, false},
		{"bogus", sizeAdjust{}, false},
		{"cap-height", sizeAdjust{}, false},
		{"0.5 cap-height", sizeAdjust{}, false},
		{"cap-height 1 2", sizeAdjust{}, false},
		{"", sizeAdjust{}, false},
	} {
		got, ok := parseSizeAdjust(tt.v)
		if got != tt.want || ok != tt.ok {
			t.Errorf("%q: %+v %v, want %+v %v", tt.v, got, ok, tt.want, tt.ok)
		}
	}
}

// TestTextFontSizeAdjust checks that font-size-adjust in CSS scales the
// glyphs so that the metric is the given multiple of the computed size,
// that em lengths keep the computed size, and that the attribute is
// ignored, as Chromium 159 does.
func TestTextFontSizeAdjust(t *testing.T) {
	size := func(body string) (float32, *text.Face) {
		t.Helper()
		runs := glyphRuns(t, parseText(t, body), Options{CurrentColor: gfx.Black, Fonts: stdFonts()})
		if len(runs) == 0 {
			t.Fatalf("%s: no glyph runs", body)
		}
		return runs[0].Size, runs[0].Font.(*text.Face)
	}
	near := func(a, b float32) bool { return math.Abs(float64(a-b)) < 1e-3 }
	if s, f := size(`<text x="10" y="50" font-size="64" style="font-size-adjust: 0.3">Text</text>`); !near(s*f.Metrics().XHeight, 0.3*64) {
		t.Errorf("ex-height 0.3: size %g, x-height %g px, want %g", s, s*f.Metrics().XHeight, 0.3*64)
	}
	if s, f := size(`<text x="10" y="50" font-size="64" style="font-size-adjust: cap-height 0.5">Text</text>`); !near(s*f.Metrics().CapHeight, 0.5*64) {
		t.Errorf("cap-height 0.5: size %g, cap height %g px, want %g", s, s*f.Metrics().CapHeight, 0.5*64)
	}
	for _, body := range []string{
		`<text x="10" y="50" font-size="64" font-size-adjust="0.3">Text</text>`,
		`<text x="10" y="50" font-size="64" style="font-size-adjust: from-font">Text</text>`,
		`<g style="font-size-adjust: 0.3"><text x="10" y="50" font-size="64" style="font: 64px sans-serif">Text</text></g>`,
	} {
		if s, _ := size(body); s != 64 {
			t.Errorf("%s: size %g, want 64", body, s)
		}
	}
	// Inherited; 0 draws nothing.
	if s, f := size(`<g style="font-size-adjust: 0.3"><text x="10" y="50" font-size="64">Te<tspan style="font-size-adjust: 0">x</tspan>t</text></g>`); !near(s*f.Metrics().XHeight, 0.3*64) {
		t.Errorf("inherited: size %g", s)
	}
	runs := glyphRuns(t, parseText(t, `<text x="10" y="50" font-size="64" style="font-size-adjust: 0">Text</text>`), Options{CurrentColor: gfx.Black, Fonts: stdFonts()})
	if len(runs) != 0 {
		t.Errorf("font-size-adjust 0: %d glyph runs, want none", len(runs))
	}
	// letter-spacing in em keeps the computed size: the second glyph is
	// one em (64) right of where it is without spacing.
	pos := func(body string) float32 {
		runs := glyphRuns(t, parseText(t, body), Options{CurrentColor: gfx.Black, Fonts: stdFonts()})
		return runs[0].Glyphs[1].X
	}
	a := pos(`<text x="10" y="50" font-size="64" style="font-size-adjust: 0.3">II</text>`)
	b := pos(`<text x="10" y="50" font-size="64" style="font-size-adjust: 0.3" letter-spacing="1em">II</text>`)
	if !near(b-a, 64) {
		t.Errorf("letter-spacing 1em: moves the glyph by %g, want 64", b-a)
	}
}

// TestTextOpticalSizing checks font-optical-sizing: auto sets opsz to the
// font size, none leaves the axis at its default; CSS only, inherited, as
// in Chromium 159.
func TestTextOpticalSizing(t *testing.T) {
	for _, tt := range []struct {
		body string
		opsz bool
	}{
		{`<text x="10" y="50" font-family="Inter" font-size="32">Text</text>`, true},
		{`<text x="10" y="50" font-family="Inter" font-size="32" style="font-optical-sizing: none">Text</text>`, false},
		{`<g style="font-optical-sizing: none"><text x="10" y="50" font-family="Inter" font-size="32">Text</text></g>`, false},
		{`<text x="10" y="50" font-family="Inter" font-size="32" font-optical-sizing="none">Text</text>`, true},
	} {
		runs := glyphRuns(t, parseText(t, tt.body), Options{CurrentColor: gfx.Black, Fonts: stdFonts()})
		if len(runs) == 0 {
			t.Fatalf("%s: no glyph runs", tt.body)
		}
		name := runs[0].Font.(*text.Face).FontName()
		if strings.Contains(name, "opsz 32") != tt.opsz {
			t.Errorf("%s: face %s, want opsz 32: %v", tt.body, name, tt.opsz)
		}
	}
}

// TestTextIgnoredProps checks that glyph-orientation-vertical,
// glyph-orientation-horizontal and text-rendering draw as without them, as
// in Chromium 159 (ADR-332), as attributes and in CSS.
func TestTextIgnoredProps(t *testing.T) {
	draw := func(body string) []gfx.DrawGlyphRun {
		return glyphRuns(t, parseText(t, body), Options{CurrentColor: gfx.Black, Fonts: stdFonts()})
	}
	for _, tt := range []struct{ plain, with string }{
		{`<text x="50" y="10" writing-mode="tb">Text 日本</text>`, `<text x="50" y="10" writing-mode="tb" glyph-orientation-vertical="0">Text 日本</text>`},
		{`<text x="50" y="10" writing-mode="tb">Text 日本</text>`, `<text x="50" y="10" writing-mode="tb" style="glyph-orientation-vertical: 90deg">Text 日本</text>`},
		{`<text x="10" y="50">Text</text>`, `<text x="10" y="50" glyph-orientation-horizontal="-90">Text</text>`},
		{`<text x="10" y="50">Text ffi</text>`, `<text x="10" y="50" text-rendering="optimizeSpeed">Text ffi</text>`},
		{`<text x="10" y="50">Text ffi</text>`, `<text x="10" y="50" style="text-rendering: optimizeSpeed">Text ffi</text>`},
	} {
		a, b := draw(tt.plain), draw(tt.with)
		if len(a) == 0 || len(a) != len(b) {
			t.Errorf("%s: %d glyph runs, without the property %d", tt.with, len(b), len(a))
			continue
		}
		for i := range a {
			if a[i].Font != b[i].Font || a[i].Size != b[i].Size || len(a[i].Glyphs) != len(b[i].Glyphs) {
				t.Errorf("%s: run %d differs", tt.with, i)
				continue
			}
			for k := range a[i].Glyphs {
				if a[i].Glyphs[k] != b[i].Glyphs[k] {
					t.Errorf("%s: run %d glyph %d is %+v, without the property %+v", tt.with, i, k, b[i].Glyphs[k], a[i].Glyphs[k])
				}
			}
		}
	}
}
