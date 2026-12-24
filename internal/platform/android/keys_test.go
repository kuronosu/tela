package android

import (
	"testing"

	"github.com/kuronosu/tela/internal/platform"
)

func TestKeyEvent(t *testing.T) {
	for _, tc := range []struct {
		name       string
		code, char int32
		meta       int32
		want       platform.KeyEvent
		ok         bool
	}{
		{"letter", 29, 'a', 0, platform.KeyEvent{Code: platform.UnidentifiedKeyCode(29), Key: "a", Text: "a"}, true},
		{"enter writes no text", 66, '\n', 0, platform.KeyEvent{Code: platform.CodeEnter, Key: platform.KeyEnter}, true},
		{"space", 62, ' ', 0, platform.KeyEvent{Code: platform.CodeSpace, Key: " ", Text: " "}, true},
		{"shift and left", 21, 0, 1, platform.KeyEvent{Code: platform.CodeArrowLeft, Key: platform.KeyArrowLeft, Mods: platform.ModShift}, true},
		{"back is the system's", 4, 0, 0, platform.KeyEvent{}, false},
	} {
		got, ok := keyEvent(tc.code, tc.char, true, false, tc.meta)
		if ok != tc.ok || ok && got != tc.want {
			t.Errorf("%s: %+v, %v; want %+v, %v", tc.name, got, ok, tc.want, tc.ok)
		}
	}
	if ev, _ := keyEvent(29, 'a', false, false, 0); ev.Action != platform.KeyRelease || ev.Text != "" {
		t.Errorf("a release: %+v", ev)
	}
}

func TestUTF16Lengths(t *testing.T) {
	for _, tc := range []struct {
		s          string
		n          int
		tail, head int
	}{
		{"abc", 1, 1, 1}, {"abc", 9, 3, 3}, {"añ", 1, 2, 1}, {"x😀", 2, 4, 5}, {"😀x", 2, 5, 4}, {"", 1, 0, 0}, {"abc", 0, 0, 0},
	} {
		if got := utf16Tail(tc.s, tc.n); got != tc.tail {
			t.Errorf("utf16Tail(%q, %d) = %d, want %d", tc.s, tc.n, got, tc.tail)
		}
		if got := utf16Head(tc.s, tc.n); got != tc.head {
			t.Errorf("utf16Head(%q, %d) = %d, want %d", tc.s, tc.n, got, tc.head)
		}
	}
}
