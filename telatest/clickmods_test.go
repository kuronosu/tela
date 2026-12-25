package telatest_test

import (
	"strings"
	"testing"

	"github.com/kuronosu/tela"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/telatest"
)

// modsLog is a button that records the modifiers of its pointer press and
// its click.
func modsLog(rec *recorder) func() tela.Node {
	flags := func(shift, ctrl, alt, meta, cmd bool) string {
		var s []string
		for _, f := range []struct {
			on   bool
			name string
		}{{shift, "shift"}, {ctrl, "ctrl"}, {alt, "alt"}, {meta, "meta"}, {cmd, "cmd"}} {
			if f.on {
				s = append(s, f.name)
			}
		}
		return strings.Join(s, "+")
	}
	return func() tela.Node {
		return Button(Class("px-4 py-2"), Text("Target"),
			OnPointerDown(func(e tela.PointerEvent) {
				rec.add("down[%s]", flags(e.Shift, e.Ctrl, e.Alt, e.Meta, e.CmdOrCtrl()))
			}),
			OnClick(func(e tela.MouseEvent) {
				rec.add("click[%s]#%d", flags(e.Shift, e.Ctrl, e.Alt, e.Meta, e.CmdOrCtrl()), e.ClickCount)
			}))
	}
}

// Modifiers holds keys during a click, like Playwright's
// click({modifiers}): the pointer events and the click carry them, and
// they are released with it.
func TestClickModifiers(t *testing.T) {
	var rec recorder
	app := telatest.MountFunc(t, modsLog(&rec), telatest.Size(200, 100), telatest.PlatformKeys("linux"))
	btn := telatest.ByRole("button", "Target")
	app.Click(btn, telatest.Modifiers("Shift"))
	if got, want := rec.take(), "down[shift],click[shift]#1"; got != want {
		t.Errorf("Shift+click: %q, want %q", got, want)
	}
	app.Click(btn, telatest.Modifiers("Control", "Alt"))
	if got, want := rec.take(), "down[ctrl+alt+cmd],click[ctrl+alt+cmd]#1"; got != want {
		t.Errorf("Control+Alt+click: %q, want %q", got, want)
	}
	app.Click(btn, telatest.Modifiers("Meta"))
	if got, want := rec.take(), "down[meta],click[meta]#1"; got != want {
		t.Errorf("Meta+click: %q, want %q", got, want)
	}
	// Nothing is held afterwards.
	app.Click(btn)
	if got, want := rec.take(), "down[],click[]#1"; got != want {
		t.Errorf("plain click after them: %q, want %q", got, want)
	}
	app.ClickAt(10, 10, telatest.Modifiers("Shift"))
	if got, want := rec.take(), "down[shift],click[shift]#1"; got != want {
		t.Errorf("ClickAt with Shift: %q, want %q", got, want)
	}
	app.DoubleClick(btn, telatest.Modifiers("Shift"))
	if got, want := rec.take(), "down[shift],click[shift]#1,down[shift],click[shift]#2"; got != want {
		t.Errorf("DoubleClick with Shift: %q, want %q", got, want)
	}
}

// ControlOrMeta follows PlatformKeys, as it does for Press.
func TestClickModifiersControlOrMeta(t *testing.T) {
	for _, c := range []struct{ goos, want string }{
		{"darwin", "down[meta+cmd],click[meta+cmd]#1"},
		{"linux", "down[ctrl+cmd],click[ctrl+cmd]#1"},
		{"windows", "down[ctrl+cmd],click[ctrl+cmd]#1"},
	} {
		t.Run(c.goos, func(t *testing.T) {
			var rec recorder
			app := telatest.MountFunc(t, modsLog(&rec), telatest.Size(200, 100), telatest.PlatformKeys(c.goos))
			app.Click(telatest.ByRole("button", "Target"), telatest.Modifiers("ControlOrMeta"))
			if got := rec.take(); got != c.want {
				t.Errorf("ControlOrMeta+click: %q, want %q", got, c.want)
			}
		})
	}
}

// The same option holds keys for a drag.
func TestDragModifiers(t *testing.T) {
	var rec recorder
	app := telatest.MountFunc(t, func() tela.Node {
		return Div(Class("size-40"), TestID("area"),
			OnPointerDown(func(e tela.PointerEvent) { rec.add("down shift=%v", e.Shift) }),
			OnPointerUp(func(e tela.PointerEvent) { rec.add("up shift=%v", e.Shift) }))
	}, telatest.Size(200, 200))
	app.DragFromTo(tela.Point{X: 10, Y: 10}, tela.Point{X: 50, Y: 50}, telatest.Modifiers("Shift"))
	if got, want := rec.take(), "down shift=true,up shift=true"; got != want {
		t.Errorf("a drag with Shift: %q, want %q", got, want)
	}
}

func TestClickModifiersUnknown(t *testing.T) {
	mustFail(t, func(tb testing.TB) {
		var rec recorder
		app := telatest.MountFunc(tb, modsLog(&rec), telatest.Size(200, 100))
		app.Click(telatest.ByRole("button", "Target"), telatest.Modifiers("Ctrl"))
	}, `Modifiers("Ctrl")`, "ControlOrMeta")
}

// A modifier that KeyDown holds counts for what follows, until KeyUp.
func TestHeldModifiers(t *testing.T) {
	var rec recorder
	key := func(what string) func(tela.KeyboardEvent) {
		return func(e tela.KeyboardEvent) {
			rec.add("%s %s%s", what, map[bool]string{true: "shift+"}[e.Shift]+map[bool]string{true: "ctrl+"}[e.Ctrl], e.Key)
		}
	}
	app := telatest.MountFunc(t, func() tela.Node {
		return Div(OnKeyDown(key("down")), OnKeyUp(key("up")),
			OnWheel(func(e tela.WheelEvent) { rec.add("wheel shift=%v ctrl=%v", e.Shift, e.Ctrl) }),
			tela.C(modsLog(&rec)), Input(AriaLabel("Name")))
	}, telatest.Size(200, 100), telatest.PlatformKeys("linux"))
	btn, field := telatest.ByRole("button", "Target"), telatest.ByRole("textbox", "Name")
	app.Focus(btn)
	for _, step := range []struct {
		what string
		do   func()
		want string
	}{
		{"Shift down", func() { app.KeyDown("Shift") }, "down shift+Shift"},
		{"a click", func() { app.Click(btn) }, "down[shift],click[shift]#1"},
		{"a tap", func() { app.Tap(btn) }, "down[shift],click[shift]#1"},
		{"a click with others", func() { app.Click(btn, telatest.Modifiers("Alt")) }, "down[alt],click[alt]#1"},
		{"the wheel", func() { app.Scroll(btn, 0, 1) }, "wheel shift=true ctrl=false"},
		{"a character", func() { app.Press("a") }, "down shift+A,up shift+A"},
		{"another modifier", func() { app.KeyDown("Control") }, "down shift+ctrl+Control"},
		{"a click with both", func() { app.Click(btn) }, "down[shift+ctrl+cmd],click[shift+ctrl+cmd]#1"},
		{"Shift up", func() { app.KeyUp("Shift") }, "up ctrl+Shift"},
		{"a digit with Control", func() { app.Press("1") }, "down ctrl+1,up ctrl+1"},
		{"Control up", func() { app.KeyUp("Control") }, "up Control"},
		{"a click after them", func() { app.Click(btn) }, "down[],click[]#1"},
		{"a combination down", func() { app.KeyDown("Shift+w") }, "down shift+Shift,down shift+W"},
		{"a click with it", func() { app.Click(btn) }, "down[shift],click[shift]#1"},
		{"the combination up", func() { app.KeyUp("Shift+w") }, "up shift+W,up Shift"},
	} {
		step.do()
		if got := rec.take(); got != step.want {
			t.Errorf("%s: %q, want %q", step.what, got, step.want)
		}
	}

	app.Focus(field)
	app.KeyDown("Shift")
	app.Press("a")
	app.Type("b")
	app.Press("ArrowLeft") // selects the b
	app.KeyUp("Shift")
	app.Press("c")
	app.ExpectValue(field, "Ac")
}
