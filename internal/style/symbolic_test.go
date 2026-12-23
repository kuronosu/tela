package style

import "testing"

// The lengths of a symbolic style are the texts of the classes, and the
// numbers of the others.
func TestSymbols(t *testing.T) {
	var y Symbols
	cs := y.Compute(&Context{}, Input{Classes: []*Classes{Compile(
		"p-4 px-[7px] w-1/2 h-screen max-w-[calc(100%-2rem)] min-w-[min(10rem,50vw)] mt-[-1.5em] " +
			"text-[120%] tracking-[0.1em] leading-6 left-[calc(min(1rem,5vw)*2)] ring-[0.2rem] ring-offset-2 -outline-offset-[0.5rem] max-h-[65ch]")}})
	for _, c := range []struct {
		name string
		px   float32
		want string
	}{
		{"padding-top", cs.Padding.Top.Px, "1rem"},
		{"min-width", cs.MinWidth.Px, "min(10rem, 50vw)"},
		{"height", cs.Height.Px, "100svh"},
		{"margin-top", cs.Margin.Top.Px, "-1.5em"},
		{"font-size", cs.Text.FontSize, "120%"},
		{"letter-spacing", cs.Text.LetterSpacing, "0.1em"},
		{"line-height", cs.Text.LineHeight.Value, "1.5rem"},
		{"left", cs.Inset.Left.Px, "(min(1rem, 5vw)) * 2"},
		{"max-width", cs.MaxWidth.Px, "-2rem"},
		{"outline-offset", cs.Outline.Offset, "-1 * (0.5rem)"},
		{"max-height", cs.MaxHeight.Px, "39.845em"},
	} {
		if got, ok := y.Text(c.px); !ok || got != c.want {
			t.Errorf("%s: %v is %q, want %q", c.name, c.px, got, c.want)
		}
	}
	if cs.Padding.Left != PxLP(7) || cs.Width != DimPct(50) || cs.MaxWidth.Pct != 100 {
		t.Errorf("numbers: padding-left %v, width %v, max-width %v%%", cs.Padding.Left, cs.Width, cs.MaxWidth.Pct)
	}
	// Lengths that are added are numbers: the ring covers its offset.
	if n := len(cs.BoxShadows); n != 2 || cs.BoxShadows[1].Spread != float32(float32(0.2*16)+2) {
		t.Errorf("ring: %+v", cs.BoxShadows)
	}
	if _, ok := y.Text(40); ok {
		t.Error("40px is a symbol")
	}
}

func TestClassesStyles(t *testing.T) {
	c := Compile("p-2 focus-visible:outline-none aria-[current=page]:underline")
	for prefix, want := range map[string]bool{"outline": true, "under": true, "ring": false, "none": false} {
		if got := c.Styles(prefix); got != want {
			t.Errorf("Styles(%q) = %v", prefix, got)
		}
	}
}
