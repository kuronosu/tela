package uikit

import (
	"testing"

	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/platform/internal/textdoc"
)

func TestTyping(t *testing.T) {
	state := func(text string, cursor int) *platform.TextInputState {
		return &platform.TextInputState{Surrounding: &platform.SurroundingText{Text: text, Cursor: cursor, Anchor: cursor}}
	}
	var ty typing
	// handle has the app do what the steps say, and nothing else.
	handle := func(steps []textdoc.Step) {
		for _, s := range steps {
			if !s.Select {
				ty.field.Sent(s.Event)
			}
		}
		d := ty.doc
		if d.Marked() {
			at := d.MarkStart
			d.Text, d.Anchor, d.Cursor = d.Text[:at]+d.Text[d.MarkEnd:], at, at
		}
		ty.field.Set(&platform.TextInputState{Surrounding: &platform.SurroundingText{Text: d.Text, Cursor: d.Cursor, Anchor: d.Anchor}})
	}
	const s = "e\u0301 😀 fin" // units: 2, 1, 2, 1, 3
	ty.begin(state(s, len(s)))
	if n := ty.length(); n != 9 {
		t.Fatalf("length %d, want 9", n)
	}
	if got := ty.text(3, 5); got != "😀" {
		t.Errorf("text(3, 5) = %q", got)
	}
	if got := ty.text(9, 6); got != "fin" {
		t.Errorf("text(9, 6) = %q", got)
	}
	if a, b := ty.selection(); a != 9 || b != 9 {
		t.Errorf("selection %d, %d", a, b)
	}
	if ty.clamp(-1) != 0 || ty.clamp(99) != 9 {
		t.Error("clamp")
	}

	// A composition in the middle, after an emoji.
	steps := ty.edit(ty.selected(5, 5))
	if len(steps) != 1 || !steps[0].Select || steps[0].Cursor != 8 {
		t.Fatalf("the caret after the emoji: %+v", steps)
	}
	handle(steps)
	handle(ty.edit(ty.composed("に😀ほ", 1, 2)))
	if a, b, ok := ty.marked(); !ok || a != 5 || b != 9 {
		t.Errorf("marked %d, %d, %v", a, b, ok)
	}
	if a, b := ty.selection(); a != 6 || b != 8 {
		t.Errorf("selected in the composition %d, %d", a, b)
	}
	if d, other := ty.other(); other {
		t.Errorf("the app has %+v and UIKit %+v", d, ty.doc)
	}
	// A selection out of it ends it.
	steps = ty.edit(ty.selected(0, 0))
	if len(steps) != 2 || steps[0].Event.Commit != "に😀ほ" || !steps[1].Select || steps[1].Cursor != 0 {
		t.Errorf("a selection out of the composition: %+v", steps)
	}
	handle(steps)

	// A correction of the word before.
	ty.begin(state("teh ", 4))
	steps = ty.edit(ty.replaced(0, 3, "the"))
	handle(steps)
	if _, other := ty.other(); other || ty.doc.Text != "the " {
		t.Errorf("corrected: %+v after %+v", ty.doc, steps)
	}
	// The app moves the caret.
	ty.field.Set(state("the ", 0))
	if d, other := ty.other(); !other || d.Cursor != 0 {
		t.Errorf("the app's caret: %+v, %v", d, other)
	}

	ty.begin(&platform.TextInputState{Purpose: platform.TextPurposePassword})
	if steps = ty.edit(ty.doc.Insert("ñ")); len(steps) != 1 || steps[0].Event.Commit != "ñ" {
		t.Errorf("a password: %+v", steps)
	}
	if _, other := ty.other(); other {
		t.Error("a password is compared")
	}
}

func TestHIDKey(t *testing.T) {
	const shift, ctrl, option, cmd = 1 << 17, 1 << 18, 1 << 19, 1 << 20
	for _, tc := range []struct {
		name             string
		usage            int
		chars, plain     string
		flags            uint64
		want             platform.KeyEvent
		field, composing bool // whether the text input gets it
	}{
		{"a letter", 0x04, "a", "a", 0, platform.KeyEvent{Code: platform.CodeKeyA, Key: "a", Text: "a"}, true, true},
		{"another layout", 0x1d, "y", "y", 0, platform.KeyEvent{Code: platform.CodeKeyZ, Key: "y", Text: "y"}, true, true},
		{"Option writes", 0x04, "å", "a", option, platform.KeyEvent{Code: platform.CodeKeyA, Key: "å", Text: "å", Mods: platform.ModAlt}, true, true},
		{"an accent", 0x08, "", "e", option, platform.KeyEvent{Code: platform.CodeKeyE, Key: platform.KeyDead, Mods: platform.ModAlt}, true, true},
		{"a shortcut", 0x06, "c", "c", cmd, platform.KeyEvent{Code: platform.CodeKeyC, Key: "c", Text: "c", Mods: platform.ModSuper}, false, true},
		{"Control", 0x04, "\x01", "a", ctrl, platform.KeyEvent{Code: platform.CodeKeyA, Key: "a", Text: "a", Mods: platform.ModCtrl}, false, true},
		{"the last digit", 0x27, "0", "0", 0, platform.KeyEvent{Code: platform.CodeDigit0, Key: "0", Text: "0"}, true, true},
		{"the keypad", 0x61, "9", "9", 0, platform.KeyEvent{Code: platform.CodeNumpad9, Key: "9", Text: "9", Location: platform.KeyLocationNumpad}, true, true},
		{"an arrow", 0x50, "UIKeyInputLeftArrow", "UIKeyInputLeftArrow", shift, platform.KeyEvent{Code: platform.CodeArrowLeft, Key: platform.KeyArrowLeft, Mods: platform.ModShift}, false, true},
		{"Enter", 0x28, "\r", "\r", 0, platform.KeyEvent{Code: platform.CodeEnter, Key: platform.KeyEnter}, true, true},
		{"Shift and Enter", 0x28, "\r", "\r", shift, platform.KeyEvent{Code: platform.CodeEnter, Key: platform.KeyEnter, Mods: platform.ModShift}, false, true},
		{"Tab", 0x2b, "\t", "\t", 0, platform.KeyEvent{Code: platform.CodeTab, Key: platform.KeyTab}, false, true},
		{"Shift", 0xe5, "", "", 0, platform.KeyEvent{Code: platform.CodeShiftRight, Key: platform.KeyShift, Location: platform.KeyLocationRight, Mods: platform.ModShift}, false, false},
		{"F24", 0x73, "UIKeyInputF24", "", 0, platform.KeyEvent{Code: platform.CodeF24, Key: platform.KeyUnidentified}, true, true},
	} {
		got := hidKey(tc.usage, tc.chars, tc.plain, tc.flags, true)
		if got != tc.want {
			t.Errorf("%s: %+v, want %+v", tc.name, got, tc.want)
		}
		if typed(got, false, false) || typed(got, true, false) != tc.field || typed(got, true, true) != tc.composing {
			t.Errorf("%s: goes to the text input %v, and %v during a composition; want %v, %v", tc.name,
				typed(got, true, false), typed(got, true, true), tc.field, tc.composing)
		}
	}
	if e := hidKey(0x04, "a", "a", 0, false); e.Action != platform.KeyRelease || e.Text != "" || e.Key != "a" {
		t.Errorf("a release: %+v", e)
	}
}

func TestTraits(t *testing.T) {
	for p, want := range map[platform.TextPurpose]traits{
		platform.TextPurposeNormal:   {enter: 9, capitals: 2},
		platform.TextPurposePassword: {enter: 9, plain: true, secret: true, content: "UITextContentTypePassword"},
		platform.TextPurposeEmail:    {keyboard: 7, enter: 9, plain: true, content: "UITextContentTypeEmailAddress"},
		platform.TextPurposeNumber:   {keyboard: 8, enter: 9, plain: true},
		platform.TextPurposeSearch:   {enter: 6},
	} {
		if got := traitsOf(platform.TextInputState{Purpose: p}); got != want {
			t.Errorf("%v: %+v, want %+v", p, got, want)
		}
	}
	if got := traitsOf(platform.TextInputState{Multiline: true}); got.enter != 0 {
		t.Errorf("several lines: %+v", got)
	}
}
