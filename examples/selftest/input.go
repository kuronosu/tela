package main

import (
	"fmt"
	"strings"
	"time"

	"github.com/kuronosu/tela"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/internal/core"
	"github.com/kuronosu/tela/internal/platform"
)

// said is a component that shows, at #said, the last thing that its content
// said.
func said(content func(say func(string)) tela.Node) tela.Node {
	return tela.C(func() tela.Node {
		s, set := tela.UseStateSet("")
		return Div(Class("p-4 flex flex-col gap-4"), content(set), Div(TestID("said"), Text(s)))
	})
}

// field is a text field with this state, and what the app has of it at #value.
func field(multiline bool, props ...tela.Child) tela.Node {
	return tela.C(func() tela.Node {
		v, set := tela.UseStateSet("")
		all := append([]tela.Child{TestID("field"), AriaLabel("Field"), Class("w-[300px] border p-2"), Value(v),
			OnChange(func(e tela.ChangeEvent) { set(e.Value) })}, props...)
		in := Input(all...)
		if multiline {
			in = Textarea(all...)
		}
		return Div(Class("p-4 flex flex-col gap-4"), in, Div(TestID("value"), Text(v)), Button(TestID("other"), Text("Other")))
	})
}

// inputChecks are of fingers, the mouse, the keyboard and text fields.
var inputChecks = []check{
	{name: "a touch clicks", run: func(t *T) {
		t.show(said(func(say func(string)) tela.Node {
			return Button(TestID("b"), Class("w-40 h-12 bg-[#ff0000] active:bg-[#0000ff]"), OnClick(func() { say("clicked") }))
		}))
		f := t.finger(1, t.at("#b"))
		t.frame()
		t.painted("#b", 0.5, 0.5, rgb(0x0000ff))
		f.up()
		t.frame()
		t.painted("#b", 0.5, 0.5, rgb(0xff0000))
		t.expect("#said", "clicked")
	}},
	{name: "a touch that leaves does not click", run: func(t *T) {
		t.show(said(func(say func(string)) tela.Node {
			return Button(TestID("b"), Class("w-40 h-12"), OnClick(func() { say("clicked") }))
		}))
		at := t.at("#b")
		f := t.finger(1, at)
		f.move(platform.Point{X: at.X, Y: at.Y + 150}, 6)
		f.up()
		t.frame()
		t.expect("#said", "")
	}},
	{name: "a long press", run: func(t *T) {
		t.show(said(func(say func(string)) tela.Node {
			return Div(TestID("b"), Class("w-40 h-12 bg-stone-200"), OnLongPress(func() { say("held") }))
		}))
		f := t.finger(1, t.at("#b"))
		t.expect("#said", "held")
		f.up()
	}},
	{name: "a drag follows the finger", run: func(t *T) {
		t.show(said(func(say func(string)) tela.Node {
			return Div(TestID("b"), Class("w-20 h-20 bg-stone-200 touch-none"),
				OnDragEnd(func(e tela.DragEvent) { say(fmt.Sprintf("%.0f %.0f", e.OffsetX, e.OffsetY)) }))
		}))
		at := t.at("#b")
		f := t.finger(1, at)
		f.move(platform.Point{X: at.X + 60, Y: at.Y + 90}, 8)
		f.up()
		t.frame()
		t.expect("#said", "60 90")
	}},
	{name: "two fingers at once", run: func(t *T) {
		t.show(said(func(say func(string)) tela.Node {
			down := tela.UseRef(map[int]bool{})
			return Div(TestID("b"), Class("w-[300px] h-[200px] bg-stone-200 touch-none"),
				OnPointerDown(func(e tela.PointerEvent) {
					down.Current[int(e.PointerID)] = true
					say(fmt.Sprintf("%d fingers", len(down.Current)))
				}))
		}))
		at := t.at("#b")
		a, b := t.finger(1, platform.Point{X: at.X - 40, Y: at.Y}), t.finger(2, platform.Point{X: at.X + 40, Y: at.Y})
		t.expect("#said", "2 fingers")
		a.up()
		b.up()
	}},
	{name: "a flick scrolls and goes on", run: func(t *T) {
		ref := core.NewElementRef()
		t.show(Div(TestID("list"), Ref(ref), Class("h-[400px] overflow-y-auto"), Div(Class("h-[6000px] bg-linear-to-b from-red-200 to-blue-200"))))
		offset := func() (y float32) {
			t.ui(func(*core.Host) { _, y = ref.ScrollOffset() })
			return y
		}
		at := t.at("#list")
		f := t.finger(1, platform.Point{X: at.X, Y: at.Y + 100})
		f.move(at, 5)
		// Not between the last move and the lift: where a frame takes long, a
		// finger that waits there has stopped, and its list does too.
		half := offset()
		f.move(platform.Point{X: at.X, Y: at.Y - 100}, 5)
		f.up()
		t.frame()
		if end := offset(); half < 50 || end < 230 {
			t.errorf("scrolled %.0f halfway and %.0f at rest, want about 80 and more than the 180 of the finger", half, end)
		}
	}},
	{name: "the mouse: hover, buttons and wheel", run: func(t *T) {
		ref := core.NewElementRef()
		t.show(said(func(say func(string)) tela.Node {
			return Div(TestID("list"), Ref(ref), Class("h-[200px] w-[200px] overflow-y-auto"),
				Div(TestID("b"), Class("h-20 bg-[#ff0000] hover:bg-[#0000ff]"), OnContextMenu(func() { say("menu") }), OnDoubleClick(func() { say("double") })),
				Div(Class("h-[2000px]")))
		}))
		at := t.at("#b")
		t.click(platform.ButtonSecondary, at)
		t.expect("#said", "menu")
		if !coarse.Load() {
			t.painted("#b", 0.5, 0.5, rgb(0x0000ff))
		}
		t.click(platform.ButtonPrimary, at)
		t.click(platform.ButtonPrimary, at)
		t.expect("#said", "double")
		t.send(platform.ScrollEvent{Kind: platform.PointerMouse, Pos: at, Steps: platform.Point{Y: 3}})
		t.frame()
		t.ui(func(*core.Host) {
			if _, y := ref.ScrollOffset(); y < 50 {
				t.errorf("three notches of the wheel scroll %.0f", y)
			}
		})
		t.mouse(platform.PointerLeave, platform.ButtonNone, 0, at)
	}},
	{name: "typing in a field", run: func(t *T) {
		t.show(field(false))
		t.tap("#field")
		t.typeText("Hello, wörld")
		t.expect("#value", "Hello, wörld")
		t.press("Backspace", "Backspace", "ArrowLeft", "Delete")
		t.expect("#value", "Hello, wö")
		equal(t, "the field", t.el("#field").field, "Hello, wö")
	}},
	{name: "a composition of the keyboard", run: func(t *T) {
		t.show(field(false))
		t.tap("#field")
		for _, s := range []string{"k", "か", "かん"} {
			t.send(platform.IMEEvent{Preedit: s, CursorStart: len(s), CursorEnd: len(s)})
		}
		t.frame()
		equal(t, "the field while it is composed", t.el("#field").field, "かん")
		t.send(platform.IMEEvent{Commit: "漢"})
		t.frame()
		t.expect("#value", "漢")
	}},
	{name: "select, copy, cut and paste", limit: 15 * time.Second, run: func(t *T) {
		t.show(field(false))
		t.tap("#field")
		t.typeText("weave")
		t.press("ControlOrMeta+a", "ControlOrMeta+c", "ArrowRight")
		t.press("ControlOrMeta+v")
		t.expect("#value", "weaveweave")
		t.press("ControlOrMeta+a", "ControlOrMeta+x")
		t.expect("#value", "")
		t.press("ControlOrMeta+v")
		t.expect("#value", "weaveweave")
	}},
	{name: "undo and redo", run: func(t *T) {
		t.show(field(false))
		t.tap("#field")
		t.typeText("one")
		t.press("ControlOrMeta+a", "Backspace")
		t.expect("#value", "")
		t.press("ControlOrMeta+z")
		t.expect("#value", "one")
		t.press("ControlOrMeta+Shift+z")
		t.expect("#value", "")
	}},
	{name: "several lines", run: func(t *T) {
		t.show(field(true, Class("h-[120px]")))
		t.tap("#field")
		t.typeText("a\nb")
		t.press("ArrowUp", "End")
		t.typeText("1")
		t.expect("#value", "a1\nb")
	}},
	{name: "focus with Tab", run: func(t *T) {
		t.show(said(func(say func(string)) tela.Node {
			return Div(Class("flex gap-2"),
				Button(TestID("a"), OnFocus(func() { say("a") }), Text("A")),
				Button(TestID("b"), OnFocus(func() { say("b") }), OnClick(func() { say("pressed b") }), Text("B")))
		}))
		t.tap("#a")
		t.press("Tab")
		t.expect("#said", "b")
		t.press("Enter")
		t.expect("#said", "pressed b")
		t.press("Shift+Tab")
		t.expect("#said", "a")
	}},
	{name: "the on-screen keyboard", run: func(t *T) {
		if !phone() {
			t.skipf("only a phone has one")
		}
		ref := core.NewElementRef()
		t.show(field(false, Ref(ref)))
		t.tap("#field")
		// With a keyboard of keys, as an emulator may have, Android shows a strip
		// or nothing, unless its setting show_ime_with_hard_keyboard is on.
		t.wait("the keyboard comes (with a keyboard of keys, turn the one on the screen on)", func() bool { return t.metrics().Keyboard > 0 })
		over := t.stillInsets().Keyboard
		if over < 100 {
			t.skipf("the system shows only a strip of %.0f, as with a keyboard of keys", over)
		}
		if b := t.box("#field"); b.Y+b.H > t.metrics().Size.H-over {
			t.errorf("the field is under the keyboard")
		}
		t.ui(func(h *core.Host) { ref.Blur() })
		t.wait("the keyboard goes with the focus", func() bool { return t.metrics().Keyboard < 100 })
		t.notef("it covers %.0f", over)
	}},
	{name: "a form checks and sends", run: func(t *T) {
		t.show(said(func(say func(string)) tela.Node {
			v, set := tela.UseStateSet("")
			return Form(Class("flex flex-col gap-2"), OnSubmit(func() { say("sent " + v) }),
				Input(TestID("field"), AriaLabel("Name"), Class("border p-2"), Value(v), MaxLength(5), OnChange(func(e tela.ChangeEvent) { set(strings.ToUpper(e.Value)) })))
		}))
		t.tap("#field")
		t.typeText("abcdefg")
		t.press("Enter")
		t.expect("#said", "sent ABCDE")
	}},
}
