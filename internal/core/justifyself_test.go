package core

import (
	"testing"

	"github.com/kuronosu/tela/internal/style"
)

// TestJustifySelfInBlock checks that justify-self and the container's
// justify-items align the children of a block, and not what is on its lines
// (layout's testdata/cases/block_justify_self has the cases of the sizes).
func TestJustifySelfInBlock(t *testing.T) {
	kid := func(class string) Node { return div(Key("k"), Class("h-4 w-10 "+class)) }
	for _, tt := range []struct {
		parent string
		kids   []Child
		x      float32
	}{
		{"", []Child{kid("justify-self-end")}, 160},
		{"justify-items-center", []Child{kid("")}, 80},
		{"justify-items-center", []Child{kid("justify-self-start")}, 0},
		{"justify-items-end", []Child{Text("On a line "), kid("inline-block"), div(Class("h-4"))}, -1},
		{"", []Child{kid("inline-block justify-self-end")}, 0},
		{"", []Child{Primitive(style.KindButton, Key("k"), Class("justify-self-end h-4 w-10"))}, 0},
	} {
		root := div(append([]Child{Class("w-[200px] " + tt.parent)}, tt.kids...)...)
		tr := newTestTree(t, 400, 300, root, nil)
		tr.Frame()
		r := mustFind(t, tr, "k").Rect
		if tt.x < 0 {
			if r.X0 < 50 || r.X0 > 100 {
				t.Errorf("%q: the box on the line is at %g, want it after the text at the start", tt.parent, r.X0)
			}
			continue
		}
		if r.X0 != tt.x {
			t.Errorf("%q: the child is at %g, want %g", tt.parent, r.X0, tt.x)
		}
	}
}
