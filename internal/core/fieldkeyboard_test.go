package core

import (
	"testing"

	"github.com/kuronosu/tela/internal/platform"
)

func TestFieldKeyboard(t *testing.T) {
	field := func(typ string) *inputHarness {
		x := newKeys(t, div(input(DefaultValue("one two"), FieldType(typ))), 400, 200)
		if _, ok := x.h.TextRect(x.w, 0, 0); ok {
			t.Error("a rectangle without a focused field")
		}
		x.h.SelectText(x.w, 0, 1)
		x.tab()
		x.settle()
		return x
	}
	sel := func(x *inputHarness) (anchor, cursor int) {
		s := x.w.TextInput().Surrounding
		return s.Anchor, s.Cursor
	}

	x := field("text")
	x.h.SelectText(x.w, 7, 4)
	if a, c := sel(x); a != 7 || c != 4 {
		t.Errorf("selected %d to %d, want 7 to 4", a, c)
	}
	word, ok := x.h.TextRect(x.w, 4, 7)
	if !ok || word.W <= 0 || word.H <= 0 {
		t.Fatalf("the rectangle of a word is %+v, %v", word, ok)
	}
	x.h.SelectText(x.w, 4, 4)
	caret, ok := x.h.TextRect(x.w, 4, 4)
	if st := x.w.TextInput(); !ok || caret != st.CursorArea || caret.X != word.X {
		t.Errorf("the caret is at %+v, %v; the field says %+v and the word starts at %v", caret, ok, st.CursorArea, word.X)
	}
	if at, ok := x.h.TextAt(x.w, platform.Point{X: word.X + 1, Y: word.Y + word.H/2}); !ok || at != 4 {
		t.Errorf("TextAt the word = %d, %v; want 4", at, ok)
	}
	if at, _ := x.h.TextAt(x.w, platform.Point{X: 390, Y: word.Y + word.H/2}); at != 7 {
		t.Errorf("TextAt past the end = %d, want 7", at)
	}

	// Offsets count the preedit, and the IME has the caret meanwhile.
	x.w.Inject(platform.IMEEvent{Preedit: "かん", CursorStart: 3, CursorEnd: 3})
	x.b.Drain(x.h)
	x.h.SelectText(x.w, 0, 0)
	if _, c := sel(x); c != 4 {
		t.Errorf("the caret left the composition for %d", c)
	}
	if at, _ := x.h.TextAt(x.w, platform.Point{X: 390, Y: word.Y}); at != 7+len("かん") {
		t.Errorf("TextAt past the end of a composition = %d, want 13", at)
	}

	x = field("password")
	if _, ok := x.h.TextRect(x.w, 0, 1); ok {
		t.Error("a password tells where its text is")
	}
}
