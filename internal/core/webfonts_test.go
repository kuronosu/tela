package core

import (
	"strings"
	"testing"

	"github.com/kuronosu/tela/internal/assets/fonts/inter"
	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/stdfonts"
	"github.com/kuronosu/tela/internal/text"
	"github.com/kuronosu/tela/internal/webfont"
)

// What the program knows of the fonts of a page before they are here holds
// for the files: the names and roles of internal/stdfonts, and the
// characters, near enough.
func TestWebFamilies(t *testing.T) {
	std := stdfonts.Sources()
	if len(std) != len(webFamilies) {
		t.Fatalf("%d families, internal/stdfonts has %d", len(webFamilies), len(std))
	}
	var have []*text.Typeface
	for i, f := range webFamilies {
		s := std[i]
		if f.name != s.Family || strings.Join(f.generics, " ") != strings.Join(s.Generics, " ") || len(f.scripts) != len(s.Scripts) {
			t.Errorf("%s %q %v, internal/stdfonts has %s %q %v", f.name, f.generics, f.scripts, s.Family, s.Generics, s.Scripts)
		}
		tfs, err := s.Typefaces()
		if err != nil {
			t.Fatal(err)
		}
		missed, idle := 0, 0
		for r := rune(0x20); r < 0x20000; r++ {
			// A character an earlier family has never reaches this one.
			early := false
			for _, tf := range have {
				early = early || tf.HasRune(r)
			}
			switch has := tfs[0].HasRune(r); {
			case early || r == 0xFEFF:
			case has && !f.covers(r):
				missed++
			case !has && f.covers(r) && r >= 0x530 && i > 0:
				idle++
			}
		}
		if missed > 60 || idle > 700 {
			t.Errorf("%s: %d characters of the font are never fetched for, and %d would fetch it in vain", f.name, missed, idle)
		}
		t.Logf("%s: %d missed, %d in vain", f.name, missed, idle)
		have = append(have, tfs[0])
	}
}

// The program's table of the characters of a small file is the one the files
// are cut with.
func TestWebLatin(t *testing.T) {
	for r := rune(0); r < 0x30000; r++ {
		if a, b := inRanges(webLatin, r), webfont.InRanges(webfont.Latin, r); a != b {
			t.Fatalf("%U: webLatin says %v, webfont.Latin %v", r, a, b)
		}
	}
}

func TestFontURL(t *testing.T) {
	for want, f := range map[string]Font{
		"give the font a family name": FontURL("", "a.ttf"),
		"at least one font file":      FontURL("Lora"),
		"tela.FontURL is for web":     FontURL("Lora", "a.ttf"),
	} {
		if err := f.Check(); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("the error is %v, want %q in it", err, want)
		}
	}
}

// The first frame waits for the font its text asked for, and the text is
// laid out again when it arrives; it does not wait forever.
func TestFirstFrameAwaitsFonts(t *testing.T) {
	for _, late := range []bool{false, true} {
		var arrive func([]byte, error)
		fonts := text.NewCollection()
		if err := fonts.AddSource(&text.FontSource{Family: "Inter", Generics: []string{"sans-serif"},
			Remote: []*text.RemoteFile{{Fetch: func(done func([]byte, error)) { arrive = done }}}}); err != nil {
			t.Fatal(err)
		}
		x := desktopFontsHost(t, platform.SystemSettings{}, fonts)
		if arrive == nil {
			t.Fatal("the text did not ask for its font")
		}
		if n := x.h.Presents(); n != 0 {
			t.Errorf("%d frames before the font, want none", n)
		}
		tr := x.h.Tree()
		width := func() float32 { return tr.elemBounds(keyed(tr, "sans")).Width() }
		waiting := width()
		if late {
			x.h.main.fontsLate = true // as after fontHold
			x.h.Window().RequestFrame()
			x.drain()
			if n := x.h.Presents(); n != 1 {
				t.Errorf("%d frames when the wait is over, want 1", n)
			}
		}
		before := x.h.Presents()
		arrive(inter.Upright, nil)
		x.drain()
		if n := x.h.Presents(); n != before+1 {
			t.Errorf("%d frames when the font arrived, want 1", n-before)
		}
		if w := width(); w == waiting || w == 0 {
			t.Errorf("the text is %v wide before and after its font arrived", w)
		}
	}
}
