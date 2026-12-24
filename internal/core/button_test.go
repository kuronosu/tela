package core

import (
	"testing"

	"github.com/kuronosu/tela/internal/style"
	"github.com/kuronosu/tela/internal/text/edit"
)

// TestButtonContent checks what a browser does with a button without classes
// for it: its content is centered in its height (from the top when it does
// not fit), and in block flow it is as wide as its content whatever its
// display, while the insets of an absolute one stretch it. The rest of the
// cases are in internal/webhtml's TestConformGaps, compared with Chromium.
func TestButtonContent(t *testing.T) {
	button := func(class string) Node {
		return Primitive(style.KindButton, Key("b"), Class("text-base "+class), Text("Button"))
	}
	for _, tt := range []struct {
		parent, class string
		top           float32 // of the text in the button
		stretched     bool
	}{
		{"", "h-20", 28, false},
		{"", "h-2", 0, false},
		{"", "h-20 content-start", 28, false},
		{"", "block h-9", 6, false},
		{"", "flex h-9", 0, false},
		{"relative h-40", "absolute inset-x-0 h-9", 6, true},
		{"flex flex-col", "h-9", 6, true},
	} {
		t.Run(tt.parent+"/"+tt.class, func(t *testing.T) {
			tr := newTestTree(t, 400, 300, div(Class("w-[200px] "+tt.parent), button(tt.class)), nil)
			tr.Frame()
			var bx *Box
			var walk func(b *Box)
			walk = func(b *Box) {
				if b.kind == style.KindButton {
					bx = b
				}
				for _, k := range b.kids {
					walk(k)
				}
			}
			walk(tr.root.box)
			l := bx.ld.Layout()
			top := l.Padding.Top
			if len(bx.kids) > 0 {
				top = bx.kids[0].ld.Layout().Location.Y
			}
			if top != tt.top {
				t.Errorf("the text is %g px down, want %g", top, tt.top)
			}
			if got := l.Size.W == 200; got != tt.stretched {
				t.Errorf("the button is %g px wide, stretched: want %v", l.Size.W, tt.stretched)
			}
			if p := mustFind(t, tr, "b").Padding; p != (Edges{}) {
				t.Errorf("the inspector shows a padding of %v", p)
			}
		})
	}
}

// TestInputAlignContent checks that align-content does not move the line of an
// Input, which Chromium centers in its height whatever the value.
func TestInputAlignContent(t *testing.T) {
	for _, class := range []string{"", "content-start", "content-center", "content-end"} {
		tr := newTestTree(t, 400, 300, div(input(Class("block w-40 h-20 leading-5 "+class), DefaultValue("Hxg"))), nil)
		tr.Frame()
		tr.walkAhead(tr.root, func(el *Element) {
			if el.box.fld == nil {
				return
			}
			if _, y := el.box.fld.textOrigin(); y != 30 {
				t.Errorf("%q: the line is %g px down, want 30", class, y)
			}
		})
	}
}

// TestTextareaAlignContent checks that align-content places the text of a
// Textarea by its own height, also after an edit, and never above the top.
func TestTextareaAlignContent(t *testing.T) {
	for _, tt := range []struct {
		class, text string
		y, typed    float32 // typed: with a line more
	}{
		{"", "a", 0, 0},
		{"content-center", "a", 30, 20},
		{"content-end", "a", 60, 40},
		{"content-center", "a\nb\nc\nd", 0, 0},
		{"content-end", "a\nb\nc\nd\ne", 0, 0},
	} {
		tr := newTestTree(t, 400, 300, div(textarea(Class("block w-40 h-20 p-0 border-0 leading-5 "+tt.class), DefaultValue(tt.text))), nil)
		tr.Frame()
		var f *field
		tr.walkAhead(tr.root, func(el *Element) {
			if el.box.fld != nil {
				f = el.box.fld
			}
		})
		if _, y := f.textOrigin(); y != tt.y {
			t.Errorf("%q: the text %q is %g px down, want %g", tt.class, tt.text, y, tt.y)
		}
		tr.fieldChanged(f, f.ed.SetText(tt.text+"\nz", edit.ResetHistory))
		tr.Frame()
		if _, y := f.textOrigin(); y != tt.typed {
			t.Errorf("%q: with a line more %q is %g px down, want %g", tt.class, tt.text, y, tt.typed)
		}
	}
}
