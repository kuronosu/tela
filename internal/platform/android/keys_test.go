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
		{"letter", 29, 'a', 0, platform.KeyEvent{Code: platform.CodeKeyA, Key: "a", Text: "a"}, true},
		{"a letter of another keyboard", 200, 'か', 0, platform.KeyEvent{Code: platform.UnidentifiedKeyCode(200), Key: "か", Text: "か"}, true},
		{"a shortcut", 31, 'c', 0x1000, platform.KeyEvent{Code: platform.CodeKeyC, Key: "c", Text: "c", Mods: platform.ModCtrl}, true},
		{"an accent", 75, deadChar, 0, platform.KeyEvent{Code: platform.CodeQuote, Key: platform.KeyDead}, true},
		{"a digit", 16, '9', 0, platform.KeyEvent{Code: platform.CodeDigit9, Key: "9", Text: "9"}, true},
		{"right shift", 60, 0, 1, platform.KeyEvent{Code: platform.CodeShiftRight, Key: platform.KeyShift, Location: platform.KeyLocationRight, Mods: platform.ModShift}, true},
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
