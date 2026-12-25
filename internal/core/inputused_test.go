package core

import (
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/platform"
)

// What a backend in a browser is told of the input it delivers
// (inputused.go).

func TestInputUsedByKeys(t *testing.T) {
	root := div(Class("h-full"),
		div(Key("box"), Class("h-5"), TabIndex(0)),
		div(Key("btn"), Class("h-5"), TabIndex(0), On("click", func(MouseEvent) {})),
		div(Key("own"), Class("h-5"), TabIndex(0), On("keydown", func(e KeyboardEvent) { e.PreventDefault() })),
		input(Key("f"), Class("h-5")))
	x := newKeys(t, root, 200, 100)
	for _, tc := range []struct {
		focus string
		key   platform.Key
		code  platform.KeyCode
		mods  platform.Modifiers
		want  bool
	}{
		{"box", "t", platform.CodeKeyT, platform.ModCtrl, false},
		{"box", platform.KeyF5, platform.CodeF5, 0, false},
		{"box", "x", platform.CodeKeyX, 0, false},
		{"box", platform.KeyTab, platform.CodeTab, 0, true},
		{"own", "t", platform.CodeKeyT, platform.ModCtrl, true},
		{"f", "x", platform.CodeKeyX, 0, true},
		{"f", "a", platform.CodeKeyA, platform.ModCtrl, true},
		{"f", "t", platform.CodeKeyT, platform.ModCtrl, false},
		{"f", platform.KeyF5, platform.CodeF5, 0, false},
	} {
		x.tree().focusElement(keyed(x.tree(), tc.focus))
		x.keys(keyEv(platform.KeyPress, tc.key, tc.code, tc.mods))
		if got := x.h.InputUsed(); got != tc.want {
			t.Errorf("%s on %s with modifiers %v: used %v, want %v", tc.key, tc.focus, tc.mods, got, tc.want)
		}
		x.keys(keyEv(platform.KeyRelease, tc.key, tc.code, tc.mods))
	}
}

func TestInputUsedByTheWheel(t *testing.T) {
	x := newInput(t, div(Class("flex h-full"),
		div(Key("still"), Class("w-20")),
		div(Key("list"), Class("w-20 overflow-y-auto"), div(Class("h-[1000px]")))), 160, 100)
	turn := func(px float32) bool {
		x.wheel(platform.ScrollEvent{Pos: platform.Point{X: px, Y: 50}, Delta: platform.Point{Y: 30}})
		return x.h.InputUsed()
	}
	if turn(20) {
		t.Error("a wheel over nothing that scrolls is used")
	}
	if !turn(120) {
		t.Error("a wheel over a list is not used")
	}
}

// TestTabLeavesTheWindow: with a page around the window, Tab does not wrap.
func TestTabLeavesTheWindow(t *testing.T) {
	x := newKeys(t, div(div(Key("a"), Class("h-5"), TabIndex(0)), div(Key("b"), Class("h-5"), TabIndex(0))), 200, 100)
	tr := x.tree()
	tr.tabLeaves = true
	step := func(back bool, want string, used bool) {
		t.Helper()
		var mods platform.Modifiers
		if back {
			mods = platform.ModShift
		}
		x.keys(keyEv(platform.KeyPress, platform.KeyTab, platform.CodeTab, mods))
		got := ""
		if tr.Focused() != nil {
			got = focusedName(tr)
		}
		if got != want || x.h.InputUsed() != used {
			t.Fatalf("focus on %q, used %v; want %q, %v", got, x.h.InputUsed(), want, used)
		}
		x.keys(keyEv(platform.KeyRelease, platform.KeyTab, platform.CodeTab, mods))
	}
	step(false, "a", true)
	step(false, "b", true)
	step(false, "", false) // out of the end
	step(true, "b", true)  // and back into it
	step(true, "a", true)
	step(true, "", false)
	step(false, "a", true)

	// A click elsewhere in the page: Tab comes back in at the start.
	step(false, "b", true)
	x.h.FocusLeft(x.w)
	step(false, "a", true)
}

// TestTouchUsed: which fingers the page around the window may not scroll
// with.
func TestTouchUsed(t *testing.T) {
	nop := func(PointerEvent) {}
	row := func(key string, args ...Child) Node {
		return div(append([]Child{Key(key), Class("h-10 w-full shrink-0")}, args...)...)
	}
	x := newScrollHost(t, div(Class("flex h-full flex-col"),
		row("plain"),
		row("click", On("click", func(MouseEvent) {}), On("pointerdown", nop), On("pointermove", nop)), // aria's press
		row("hover", On("pointermove", nop)),
		row("follow", On("pointerdown", nop), On("pointermove", nop)),
		row("drag", On("drag", func(DragEvent) {})),
		div(Key("list"), Class("h-20 w-full shrink-0 overflow-y-auto"), div(Class("h-[500px]"))),
		div(Key("short"), Class("h-10 w-full shrink-0 overflow-y-auto"), div(Class("h-5"))),
		div(Key("wide"), Class("h-10 w-full shrink-0 overflow-x-auto"), div(Class("h-5 w-[900px]"))),
		div(Key("ends"), Class("h-10 w-full shrink-0 overflow-y-auto overscroll-contain"), div(Class("h-[500px]")))),
		300, 600, Config{})
	up, down, left, right := platform.Point{X: 2, Y: -20}, platform.Point{X: 2, Y: 20}, platform.Point{X: -20, Y: 2}, platform.Point{X: 20, Y: 2}
	for _, tc := range []struct {
		key  string
		want [4]bool // up, down, left, right
	}{
		{"plain", [4]bool{}},
		{"click", [4]bool{}},
		{"hover", [4]bool{}},
		{"follow", [4]bool{true, true, true, true}},
		{"drag", [4]bool{true, true, true, true}},
		{"list", [4]bool{true, false, false, false}}, // it is at its start
		{"short", [4]bool{}},
		{"wide", [4]bool{false, false, true, false}},
		{"ends", [4]bool{true, true, true, true}},
	} {
		at := mustFind(t, x.tree(), tc.key).Rect
		e := ptr(platform.PointerDown, at.X0+10, at.Y0+10, platform.ButtonPrimary, platform.ButtonPrimary.Mask())
		e.Kind, e.ID = platform.PointerTouch, 7
		x.send(e)
		for i, d := range []platform.Point{up, down, left, right} {
			if got := x.h.TouchUsed(x.w, 7, d); got != tc.want[i] {
				t.Errorf("%s, a finger moved by %v: used %v, want %v", tc.key, d, got, tc.want[i])
			}
		}
		if tc.key == "list" { // its pan wins, and there is nothing above
			x.b.Advance(10 * time.Millisecond)
			e.Action, e.Pos.Y = platform.PointerMove, e.Pos.Y+30
			x.send(e)
			if x.h.TouchUsed(x.w, 7, platform.Point{Y: 30}) {
				t.Error("a list at its start uses a finger that goes down")
			}
		}
		if x.h.TouchUsed(x.w, 7, platform.Point{}) || x.h.TouchUsed(x.w, 8, up) {
			t.Errorf("%s: a finger that did not move, or is not there, is used", tc.key)
		}
		e.Action, e.Buttons = platform.PointerUp, 0
		x.send(e)
	}
}

// TestPressDrags: the presses that a browser is left to drag with.
func TestPressDrags(t *testing.T) {
	drags := Draggable(true)
	x := newInput(t, div(Class("flex flex-col"),
		div(Key("plain"), Class("h-10")),
		div(Key("own"), Class("h-10"), On("drag", func(DragEvent) {})),
		div(Key("card"), Class("h-10"), drags),
		div(Class("h-10"), drags, div(Key("inside"), Class("size-full"))),
		div(Class("h-10"), Disabled(true), div(Key("off"), Class("size-full"), drags))), 200, 200)
	for key, want := range map[string]bool{"plain": false, "own": false, "card": true, "inside": true, "off": false} {
		at := mustFind(t, x.tree(), key).Rect
		x.send(ptr(platform.PointerDown, at.X0+5, at.Y0+5, platform.ButtonPrimary, platform.ButtonPrimary.Mask()))
		if got := x.h.PressDrags(x.w); got != want {
			t.Errorf("a press on %s drags: %v, want %v", key, got, want)
		}
		x.send(ptr(platform.PointerUp, at.X0+5, at.Y0+5, platform.ButtonPrimary, 0))
		if x.h.PressDrags(x.w) {
			t.Errorf("%s released still drags", key)
		}
	}
}
