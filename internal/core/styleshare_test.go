package core

import (
	"testing"

	"github.com/kuronosu/tela/internal/platform"
)

// The rows of a list and what is in them share their styles, but for a row
// with something of its own, and the hover of one is not that of the others.
func TestStylesShared(t *testing.T) {
	row := func(key string, props ...Child) Node {
		return div(append([]Child{Key(key), Class("h-10 bg-white hover:bg-black"), div(Key(key+"-in"), Class("text-sm"), Text(key))}, props...)...)
	}
	tr := newTestTree(t, 300, 300, div(row("a"), row("b"), row("c", Class("p-1")), row("d", Lang("es"))), nil)
	tr.Frame()
	shared := func(a, b string) bool { return keyed(tr, a).box.cs == keyed(tr, b).box.cs }
	if !shared("a", "b") || !shared("a-in", "b-in") {
		t.Error("two equal rows have a style each")
	}
	if shared("a", "c") || shared("a-in", "c-in") || shared("a", "d") {
		t.Error("a row with a class or a language of its own has the style of the others")
	}
	if len(tr.styles) != 0 {
		t.Errorf("%d styles are kept after their phase", len(tr.styles))
	}
	b := *keyed(tr, "b").box.cs
	tr.HandlePointer(platform.PointerEvent{Action: platform.PointerMove, Pos: platform.Point{X: 20, Y: 20}})
	tr.Frame()
	if now := keyed(tr, "b").box.cs; now.BackgroundColor != b.BackgroundColor || keyed(tr, "a").box.cs.BackgroundColor == b.BackgroundColor {
		t.Error("the hover of a row is not its own")
	}
}
