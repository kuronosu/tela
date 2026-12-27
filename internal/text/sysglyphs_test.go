package text

import (
	"fmt"
	"image"
	"path/filepath"
	"testing"

	"github.com/kuronosu/tela/internal/gfx"
)

// fakeGlyphs is a system that draws glyph 1 as a red box over a blue one,
// and nothing for the others.
type fakeGlyphs struct{ calls []string }

func (f *fakeGlyphs) Box(g, ppem uint16) image.Rectangle {
	f.calls = append(f.calls, fmt.Sprintf("box %d at %d", g, ppem))
	if g == 3 {
		return image.Rectangle{}
	}
	p := int(ppem)
	return image.Rect(0, -p*3/4, p, p/4)
}

func (f *fakeGlyphs) Draw(g, ppem uint16, box image.Rectangle) []byte {
	f.calls = append(f.calls, fmt.Sprintf("draw %d at %d", g, ppem))
	w, h := box.Dx(), box.Dy()
	pix := make([]byte, 0, 4*w*h)
	for y := range h {
		for range w {
			if y < h/2 {
				pix = append(pix, 255, 0, 0, 255)
			} else {
				pix = append(pix, 0, 0, 255, 255)
			}
		}
	}
	return pix
}

// TestSystemGlyphs draws an emoji font like an iPhone's, whose images only
// the system reads (ADR-455): the glyphs come from the system where it draws
// them, only in the fonts of the system, and only for what is not PNG.
func TestSystemGlyphs(t *testing.T) {
	record := func(tag string, data []byte) []byte { return append(append(be(uint16(0), uint16(0)), tag...), data...) }
	strike := func(ppem uint16) sbixTestStrike {
		g := make([][]byte, 14)
		g[1] = record("emjc", []byte("emj1 one"))
		g[2] = record("dupe", be(uint16(1)))
		g[3] = record("emjc", []byte("emj1 that the system does not draw"))
		g[4] = record("png ", pngOf(square2(int(ppem), int(ppem))))
		return sbixTestStrike{ppem: ppem, glyphs: g}
	}
	data := bitmapBaseFont(t, map[string][]byte{"sbix": sbixTable(1, []sbixTestStrike{strike(20), strike(64)})})
	dir := fontDir(t, map[string][]byte{"Emoji.ttf": data})

	var fake *fakeGlyphs
	open := func(works bool) {
		old := systemGlyph
		t.Cleanup(func() { systemGlyph = old })
		useSystemGlyphs(func(file string, index int) systemGlyphs {
			if file != filepath.Join(dir, "Emoji.ttf") || index != 0 {
				t.Errorf("the system opens %s (%d)", file, index)
			}
			if !works {
				return nil
			}
			fake = &fakeGlyphs{}
			return fake
		})
	}
	system := func() *Face {
		c := withSystemDir(t, NewCollection(), dir)
		tf := c.Match("Tela Bitmap Stub Test", Query{})
		if tf == nil {
			t.Fatal("the font is not found")
		}
		return tf.Face(Instance{})
	}

	open(true)
	f := system()
	if fake != nil {
		t.Error("the system opens the font before a glyph needs it")
	}
	want := gfx.Rect{X0: 0, Y0: -0.75, X1: 1, Y1: 0.25}
	if b := f.GlyphBounds(1); b != want {
		t.Errorf("the glyph is at %v, want %v", b, want)
	}
	img, dst := imageOf(t, f.ColorGlyphAt(1, gfx.Black, 40))
	if img.Width() != 64 || dst != want {
		t.Errorf("drawn from %d px at %v, want the strike of 64 at %v", img.Width(), dst, want)
	}
	if p := img.Pix(); p[0] != 255 || p[2] != 0 || p[len(p)-4] != 0 || p[len(p)-2] != 255 {
		t.Errorf("the image starts with %v and ends with %v, want red and blue", p[:4], p[len(p)-4:])
	}
	if again, _ := imageOf(t, f.ColorGlyphAt(2, gfx.Black, 40)); again != img {
		t.Error("a dupe is drawn again")
	}
	if f.ColorGlyphAt(3, gfx.Black, 40) != nil {
		t.Error("a glyph that the system does not draw has an image")
	}
	n := len(fake.calls)
	if img, _ := imageOf(t, f.ColorGlyphAt(4, gfx.Black, 64)); img.Width() != 64 || len(fake.calls) != n {
		t.Errorf("the system is asked for a PNG: %v", fake.calls[n:])
	}

	// A font of the app is the same everywhere.
	tfs, err := ParseTypefaces(data, "App")
	if err != nil {
		t.Fatal(err)
	}
	if tfs[0].Face(Instance{}).ColorGlyphAt(1, gfx.Black, 40) != nil {
		t.Error("the system draws a font of the app")
	}
	// Without CoreText the glyph draws nothing, as before.
	open(false)
	if f := system(); f.ColorGlyphAt(1, gfx.Black, 40) != nil || !f.GlyphBounds(1).Empty() {
		t.Error("a glyph is drawn by no one")
	}
}
