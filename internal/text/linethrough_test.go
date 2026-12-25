package text

import (
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/kuronosu/tela/internal/assets/fonts/sourceserif4"
	"github.com/kuronosu/tela/internal/gfx"
)

// TestLineThroughSnapped compares the device rows of a line-through, "first
// row+thickness" from the top of a paragraph with a line height of 1.5, with
// those of headless Chromium 159: one paragraph for each size, one under the
// other from y = 8.
func TestLineThroughSnapped(t *testing.T) {
	coll := testCollection(t)
	if _, err := coll.Register(sourceserif4.Upright, sourceserif4.Family); err != nil {
		t.Fatal(err)
	}
	sizes := []float32{10, 12, 14, 16, 18, 20, 24, 30, 36, 48, 60, 72}
	for _, c := range []struct {
		scale float32
		font  string
		want  string
	}{
		{1, "Inter", "7+1 8+1 11+1 12+1 13+1 15+2 17+2 22+3 27+3 35+4 45+6 53+7"},
		{1, "Source Serif 4", "7+1 8+1 9+1 12+1 13+1 14+2 16+2 21+3 25+3 34+4 42+6 50+7"},
		{1, "JetBrains Mono", "7+1 8+1 10+1 11+1 13+1 14+2 17+2 21+3 26+3 34+4 43+6 51+7"},
		{1.25, "Inter", "8+1 10+1 12+1 15+2 17+2 18+2 22+3 27+3 33+4 45+6 55+7 67+9"},
		{1.25, "Source Serif 4", "8+1 10+1 12+1 15+2 16+2 17+2 21+3 26+3 31+4 43+6 53+7 64+9"},
		{1.25, "JetBrains Mono", "8+1 10+1 12+1 14+2 15+2 17+2 21+3 26+3 31+4 43+6 54+7 65+9"},
		{1.5, "Inter", "10+1 14+1 15+2 17+2 19+2 22+3 28+3 34+4 40+5 53+7 67+9 80+10"},
		{1.5, "Source Serif 4", "10+1 14+1 15+2 16+2 18+2 21+3 26+3 32+4 38+5 50+7 64+9 76+10"},
		{1.5, "JetBrains Mono", "10+1 14+1 15+2 17+2 19+2 21+3 27+3 32+4 39+5 51+7 65+9 78+10"},
		{2, "Inter", "15+2 17+2 21+2 23+3 27+3 29+4 35+4 45+6 53+7 71+9 88+12 106+14"},
		{2, "Source Serif 4", "14+2 16+2 20+2 22+3 25+3 28+4 34+4 42+6 50+7 67+9 85+12 101+14"},
		{2, "JetBrains Mono", "14+2 17+2 20+2 22+3 26+3 28+4 34+4 43+6 51+7 69+9 86+12 104+14"},
	} {
		top := float32(8)
		if c.font != "Inter" {
			for _, s := range sizes {
				top += 1.5 * s
			}
		}
		if c.font == "JetBrains Mono" {
			top += top - 8
		}
		var got []string
		for _, size := range sizes {
			got = append(got, lineThroughRows(t, coll, c.font, size, top, c.scale, TextDecoration{}))
			top += 1.5 * size
		}
		if g := strings.Join(got, " "); g != c.want {
			t.Errorf("%s at x%g:\n got %s\nwant %s", c.font, c.scale, g, c.want)
		}
	}
	// A thickness of its own, an offset (which only moves underlines) and a
	// baseline between pixels.
	for _, c := range []struct {
		top  float32
		dec  TextDecoration
		want string
	}{
		{8, TextDecoration{Thickness: 4}, "11+4"},
		{8, TextDecoration{Thickness: 3}, "11+3"},
		{8, TextDecoration{Offset: 8, OffsetSet: true}, "12+1"},
		{8.3, TextDecoration{}, "12+1"},
		{8.5, TextDecoration{}, "13+1"},
		{8.7, TextDecoration{}, "13+1"},
	} {
		if got := lineThroughRows(t, coll, "Inter", 16, c.top, 1, c.dec); got != c.want {
			t.Errorf("%+v from %g: %s, want %s", c.dec, c.top, got, c.want)
		}
	}
}

// The thickness of the font (decoration-from-font), for the sizes 12, 16, 24, 48
// and 72: the rows of headless Chromium 159, one paragraph under the other from
// y = 8.
func TestLineThroughFromFont(t *testing.T) {
	coll := testCollection(t)
	if _, err := coll.Register(sourceserif4.Upright, sourceserif4.Family); err != nil {
		t.Fatal(err)
	}
	for scale, want := range map[float32][3]string{
		1: {"9+1 12+1 18+1 36+3 54+4", "9+1 12+1 17+1 35+2 52+3", "9+1 11+1 17+1 35+2 53+3"},
		2: {"18+1 24+2 36+3 73+6 108+9", "17+1 23+1 35+2 70+4 105+7", "17+1 23+1 35+2 71+4 107+7"},
	} {
		top := float32(8)
		for i, font := range []string{"Inter", "Source Serif 4", "JetBrains Mono"} {
			var got []string
			for _, size := range []float32{12, 16, 24, 48, 72} {
				got = append(got, lineThroughRows(t, coll, font, size, top, scale, TextDecoration{Thickness: 20, FromFont: true}))
				top += 1.5 * size
			}
			if g := strings.Join(got, " "); g != want[i] {
				t.Errorf("%s at x%g:\n got %s\nwant %s", font, scale, g, want[i])
			}
		}
	}
}

// lineThroughRows returns the rows of a line-through as they are painted.
func lineThroughRows(t *testing.T, coll *Collection, font string, size, top, scale float32, dec TextDecoration) string {
	t.Helper()
	dec.Lines = DecorationLineThrough
	st := TextStyle{Families: []string{font}, Size: size, LineHeight: LineHeightPixels(1.5 * size), Decoration: dec}
	l := NewLayout(coll, &Paragraph{Text: "xxxxxx", Default: st, Scale: scale})
	l.BreakLines(1000)
	b := gfx.NewBuilder()
	l.PaintScaled(b, gfx.Pt(0, top), scale)
	for _, c := range b.Finish().All() {
		f, ok := c.(gfx.FillRect)
		if !ok {
			continue
		}
		r := f.Rect
		y0, y1 := float64(r.Y0*scale), float64(r.Y1*scale)
		if math.Abs(y0-math.Round(y0)) > 1e-3 || math.Abs(y1-math.Round(y1)) > 1e-3 {
			t.Errorf("%s %g at x%g: the line is at %g to %g, not on whole device pixels", font, size, scale, y0, y1)
		}
		first := math.RoundToEven(math.Trunc(float64(top)) * float64(scale))
		return fmt.Sprintf("%g+%g", math.Round(y0)-first, math.Round(y1)-math.Round(y0))
	}
	t.Fatal("no line-through")
	return ""
}
