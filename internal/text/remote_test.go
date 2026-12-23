package text

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/go-text/typesetting/language"
	"github.com/kuronosu/tela/internal/assets/fonts/inter"
	"github.com/kuronosu/tela/internal/assets/fonts/jetbrainsmono"
	"github.com/kuronosu/tela/internal/assets/fonts/notosansarabic"
)

// fetcher records the files asked for and answers when the test says.
type fetcher struct {
	asked map[string]func([]byte, error)
}

func (f *fetcher) file(name string) *RemoteFile {
	return &RemoteFile{Italic: strings.Contains(name, "italic"), Fetch: func(done func([]byte, error)) {
		if f.asked[name] != nil {
			panic("asked twice: " + name)
		}
		f.asked[name] = done
	}}
}

func (f *fetcher) names() []string {
	var out []string
	for n := range f.asked {
		out = append(out, n)
	}
	slices.Sort(out)
	return out
}

func remoteCollection(t *testing.T) (*Collection, *fetcher) {
	f := &fetcher{asked: map[string]func([]byte, error){}}
	c := NewCollection()
	c.SetNoFontHandler(func() { t.Error("no font, while one is on its way") })
	latin := func(r rune) bool { return r < 0x250 || r >= 0x2000 && r < 0x2C00 }
	for _, s := range []*FontSource{
		{Family: "Inter", Remote: []*RemoteFile{f.file("inter"), f.file("inter-italic")}, Generics: []string{"sans-serif"}},
		{Family: "Mono", Remote: []*RemoteFile{f.file("mono")}, Covers: latin, Generics: []string{"monospace"}},
		{Family: "Arabic", Remote: []*RemoteFile{f.file("arabic")}, Scripts: []language.Script{language.Arabic},
			Covers: func(r rune) bool { return r >= 0x600 && r < 0x700 }},
	} {
		if err := c.AddSource(s); err != nil {
			t.Fatal(err)
		}
	}
	return c, f
}

func TestRemoteFonts(t *testing.T) {
	c, f := remoteCollection(t)
	arrived := 0
	c.OnFontsArrived(func() { arrived++ })
	want := func(when string, names ...string) {
		t.Helper()
		if got := f.names(); !slices.Equal(got, names) {
			t.Errorf("%s: asked for %q, want %q", when, got, names)
		}
	}
	lay := func(s string, st TextStyle) *Layout {
		st.Size = 20
		l := NewLayout(c, &Paragraph{Text: s, Default: st})
		l.BreakLines(1000)
		return l
	}
	glyphs := func(l *Layout) (n, missing int) {
		for _, r := range l.runs {
			for _, cl := range l.clusters[r.c0:r.c1] {
				for _, g := range l.glyphs[cl.g0:cl.g1] {
					n++
					if g.id == 0 {
						missing++
					}
				}
			}
		}
		return n, missing
	}

	if !c.HasRemoteFonts() || c.WaitingForFonts() {
		t.Error("a collection nobody used: want remote fonts and nothing awaited")
	}
	l := lay("Hello", TextStyle{})
	if n, _ := glyphs(l); n != 0 || l.Width() < 30 || l.Height() == 0 {
		t.Errorf("before the font: %d glyphs in %v x %v, want none and room for them", n, l.Width(), l.Height())
	}
	want("Latin text", "inter")
	if !c.WaitingForFonts() {
		t.Error("nothing awaited after text asked for Inter")
	}

	f.asked["inter"](inter.Upright, nil)
	if arrived != 1 || c.WaitingForFonts() {
		t.Errorf("Inter arrived: the handler ran %d times, waiting %v", arrived, c.WaitingForFonts())
	}
	l = lay("Hello", TextStyle{})
	if n, missing := glyphs(l); n != 5 || missing != 0 {
		t.Errorf("with Inter: %d glyphs, %d missing", n, missing)
	}
	height := l.Height()
	want("Latin text again", "inter")

	// Another family stands in until the one asked for arrives.
	l = lay("code", TextStyle{Families: []string{"monospace"}})
	if n, _ := glyphs(l); n != 4 || l.runs[0].face.Typeface().Family() != "Inter" {
		t.Errorf("monospace text on its way: %d glyphs of %v", n, l.runs[0].face)
	}
	want("monospace text", "inter", "mono")
	f.asked["mono"](jetbrainsmono.Upright, nil)
	if l = lay("code", TextStyle{Families: []string{"monospace"}}); l.runs[0].face.Typeface().Family() != "Mono" {
		t.Errorf("monospace text is drawn with %v", l.runs[0].face)
	}

	// The upright, slanted, stands in for the italic.
	l = lay("Hello", TextStyle{Style: StyleItalic})
	if n, _ := glyphs(l); n != 5 {
		t.Errorf("italic text on its way: %d glyphs", n)
	}
	want("italic text", "inter", "inter-italic", "mono")
	f.asked["inter-italic"](inter.Italic, nil)
	if l = lay("Hello", TextStyle{Style: StyleItalic}); l.runs[0].face.Typeface().Style() != StyleItalic {
		t.Error("italic text is not drawn with the italic")
	}

	// Text no family at hand can draw keeps its place, in the lines of the
	// default font, and nothing is fetched that cannot draw it either.
	l = lay("سلام", TextStyle{})
	if n, _ := glyphs(l); n != 0 || l.Width() < 20 || l.Height() != height {
		t.Errorf("Arabic on its way: %d glyphs in %v, want none in lines of %v", n, l.Height(), height)
	}
	want("Arabic", "arabic", "inter", "inter-italic", "mono")
	f.asked["arabic"](notosansarabic.Data, nil)
	if n, missing := glyphs(lay("سلام", TextStyle{})); n == 0 || missing != 0 {
		t.Errorf("Arabic: %d glyphs, %d missing", n, missing)
	}
	if n, missing := glyphs(lay("語", TextStyle{})); n != 1 || missing != 1 {
		t.Errorf("text without a font: %d glyphs, %d of them the missing glyph; want 1", n, missing)
	}
}

// A file that cannot be had is left out, and the next family is asked for.
func TestRemoteFontFails(t *testing.T) {
	c, f := remoteCollection(t)
	var log logRecorder
	c.SetLogger(&log)
	c.Face(Query{}, 16)
	f.asked["inter"](nil, errors.New("404"))
	f.asked["inter"](inter.Upright, nil) // a second answer is not heard
	if !strings.Contains(log.all(), `"Inter": 404`) {
		t.Errorf("the log says %q", log.all())
	}
	if c.Face(Query{}, 16); f.asked["mono"] == nil {
		t.Errorf("asked for %q, want the next family too", f.names())
	}
	f.asked["mono"](jetbrainsmono.Upright, nil)
	if face := c.Face(Query{}, 16); face == nil || face.Typeface().Family() != "Mono" {
		t.Errorf("the default face is %v", face)
	}
}
