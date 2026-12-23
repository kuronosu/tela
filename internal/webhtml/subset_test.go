package webhtml

import (
	"bytes"
	"testing"

	"github.com/go-text/typesetting/font"
	ot "github.com/go-text/typesetting/font/opentype"
	"github.com/go-text/typesetting/harfbuzz"

	"github.com/kuronosu/tela/internal/assets/fonts/inter"
	"github.com/kuronosu/tela/internal/assets/fonts/jetbrainsmono"
	"github.com/kuronosu/tela/internal/assets/fonts/notocoloremoji"
	"github.com/kuronosu/tela/internal/assets/fonts/notosansarabic"
	"github.com/kuronosu/tela/internal/assets/fonts/sourceserif4"
)

// TestSubset: text of the characters of a slice is set in it exactly as in
// the whole font, whatever ligatures and alternates it has, at any weight.
func TestSubset(t *testing.T) {
	const sample = "The quick brown fox jumps over the lazy dog. 0123456789 -> => != 1/2 (A) x2 «¿Qué?» fi ffl “Tr” ÀÉÎ œ ß €10 10:30 ©"
	for _, f := range []struct {
		name string
		data []byte
	}{
		{"Inter", inter.Upright}, {"Inter Italic", inter.Italic}, {"JetBrains Mono", jetbrainsmono.Upright},
		{"Noto Sans Arabic", notosansarabic.Data}, {"Source Serif", sourceserif4.Upright},
	} {
		small, has, err := subset(f.data, latin)
		if err != nil {
			t.Fatal(f.name, err)
		}
		t.Logf("%s: %d of %d bytes, %d characters", f.name, len(small), len(f.data), len(has))
		if len(small) > len(f.data)*2/3 {
			t.Errorf("%s: %d of %d bytes", f.name, len(small), len(f.data))
		}
		a, b := faceOf(t, f.data), faceOf(t, small)
		for _, weight := range []float32{100, 400, 730} {
			a.SetVariations([]font.Variation{{Tag: ot.MustNewTag("wght"), Value: weight}})
			b.SetVariations([]font.Variation{{Tag: ot.MustNewTag("wght"), Value: weight}})
			ga, gb := shape(a, sample), shape(b, sample)
			if len(ga) != len(gb) {
				t.Fatalf("%s %g: %d glyphs, want %d", f.name, weight, len(gb), len(ga))
			}
			for i := range ga {
				if ga[i] != gb[i] {
					t.Fatalf("%s %g: glyph %d is %+v, want %+v", f.name, weight, i, gb[i], ga[i])
				}
				x, _ := a.GlyphData(ga[i].ID).(font.GlyphOutline)
				y, _ := b.GlyphData(ga[i].ID).(font.GlyphOutline)
				if len(x.Segments) != len(y.Segments) {
					t.Fatalf("%s %g: glyph %d has another outline", f.name, weight, ga[i].ID)
				}
				for j := range x.Segments {
					if x.Segments[j] != y.Segments[j] {
						t.Fatalf("%s %g: glyph %d has another outline", f.name, weight, ga[i].ID)
					}
				}
			}
		}
		if _, ok := b.NominalGlyph('Ж'); ok {
			t.Errorf("%s has a character that it was asked to leave out", f.name)
		}
	}
	if _, _, err := subset(notocoloremoji.Data, latin); err == nil {
		t.Error("a font with colors has no error")
	}
	// A damaged font is an error, not a panic.
	for n := 0; n < len(inter.Upright); n += 9973 {
		subset(inter.Upright[:n], latin)
	}
	bad := bytes.Clone(inter.Upright)
	for i := 200; i < len(bad); i += 97 {
		bad[i] ^= 0xff
	}
	subset(bad, latin)
}

func faceOf(t *testing.T, data []byte) *font.Face {
	t.Helper()
	f, err := font.ParseTTF(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	return f
}

type shaped struct {
	ID   font.GID
	X, Y harfbuzz.Position // the advance and the offset
	W    harfbuzz.Position
}

func shape(f *font.Face, s string) (out []shaped) {
	b := harfbuzz.NewBuffer()
	b.AddRunes([]rune(s), 0, -1)
	b.GuessSegmentProperties()
	b.Shape(harfbuzz.NewFont(f), nil)
	for i, g := range b.Info {
		out = append(out, shaped{g.Glyph, b.Pos[i].XOffset, b.Pos[i].YOffset, b.Pos[i].XAdvance})
	}
	return out
}
