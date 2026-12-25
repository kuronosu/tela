package telatest_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/kuronosu/tela"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/telatest"
)

// orbit is a view that a click gives the mouse to, which turns it.
type orbit struct{ got *tela.GameFrame }

func (o orbit) Build() tela.Node {
	view := tela.UseElementRef()
	in := tela.UseGameInput(view)
	playing, setPlaying := tela.UseState(false)
	status := "Paused"
	if playing {
		status = "Playing"
	}
	return Div(Class("flex flex-col h-full"),
		Canvas(func(c *tela.Canvas) {
			f := in.Read()
			o.got.Mouse.MovementX += f.Mouse.MovementX
			o.got.Mouse.MovementY += f.Mouse.MovementY
			if f.Keys.Pressed("Space") {
				o.got.Mouse.WheelX++ // jumps
			}
			c.RequestFrame()
		}, Ref(view), TabIndex(0), Role("img"), AriaLabel("Level"), Class("h-40 w-full"),
			OnKeyDown(func(e tela.KeyboardEvent) { e.PreventDefault() }),
			OnClick(func() { view.RequestPointerLock() }),
			OnPointerLockChange(func(locked bool) { setPlaying.Set(locked) })),
		P(Text(status)),
		Button(Text("Settings")))
}

func TestPointerLock(t *testing.T) {
	var got tela.GameFrame
	app := telatest.Mount(t, orbit{&got}, telatest.NoSettle())
	level := telatest.ByRole("img", "Level")
	app.ExpectText("Paused")

	app.RefusePointerLock(true)
	app.Click(level)
	app.ExpectText("Paused")
	app.RefusePointerLock(false)

	app.Click(level)
	app.ExpectText("Playing")
	got = tela.GameFrame{}
	app.MoveMouseBy(400, -3)
	app.MoveMouseBy(400, 0)
	app.Press("Space")
	app.Click(level) // the view has it
	app.Advance(100e6)
	if got.Mouse.MovementX != 800 || got.Mouse.MovementY != -3 || got.Mouse.WheelX != 1 {
		t.Errorf("the view read %+v", got)
	}
	app.ExpectText("Playing")

	app.Press("Escape")
	app.ExpectText("Paused")
	app.Click(telatest.ByRole("button", "Settings"))
}

// Without a lock the pointer moves by the distance.
func TestMoveMouseBy(t *testing.T) {
	var got []string
	app := telatest.Mount(t, Div(Class("size-full"), OnMouseMove(func(e tela.MouseEvent) {
		got = append(got, fmt.Sprintf("%g,%g by %g,%g", e.X, e.Y, e.MovementX, e.MovementY))
	})))
	app.MouseMove(50, 60)
	app.MoveMouseBy(5, -10)
	if want := "50,60 by 0,0; 55,50 by 5,-10"; strings.Join(got, "; ") != want {
		t.Errorf("%q, want %q", strings.Join(got, "; "), want)
	}
}

// A click on something else while the mouse is locked is not what a user can do.
func TestPointerLockElsewhere(t *testing.T) {
	var got tela.GameFrame
	f := run(t, func(tb testing.TB) {
		app := telatest.Mount(tb, orbit{&got}, telatest.NoSettle())
		app.Click(telatest.ByRole("img", "Level"))
		app.Click(telatest.ByRole("button", "Settings"))
	})
	if s := f.failures(); !strings.Contains(s, "has it locked") || !strings.Contains(s, `app.Press("Escape")`) {
		t.Errorf("failed with %q", s)
	}
}
