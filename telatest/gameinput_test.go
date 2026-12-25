package telatest_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/kuronosu/tela"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/telatest"
)

// walker is a game with everything a loop reads: it goes at one a second.
type walker struct {
	x, y, turned float32
	jumps, shots int
	drops        int // buttons that the user let go
	name         string
}

type level struct{ *walker }

func (w level) Build() tela.Node {
	view := tela.UseElementRef()
	in := tela.UseGameInput(view)
	return Canvas(func(c *tela.Canvas) {
		f := in.Read()
		pad := f.Pad(0)
		w.name = pad.Name
		dt := float32(c.Delta.Seconds())
		w.x += (f.Keys.Axis("KeyA", "KeyD") + pad.LeftX + pad.Axis("DPadLeft", "DPadRight")) * dt
		w.y += (f.Keys.Axis("KeyW", "KeyS") + pad.LeftY) * dt
		w.turned += f.Mouse.MovementX + pad.RightX*dt
		if f.Keys.Pressed("Space") || pad.Pressed("South") {
			w.jumps++
			pad.Rumble(0.25, 1, 150*time.Millisecond)
		}
		if f.Mouse.Pressed(tela.MouseButtonRight) || pad.RightTrigger > 0.5 && pad.Pressed("RightTrigger") {
			w.shots++
		}
		if f.Keys.Released("KeyD") || f.Mouse.Released(tela.MouseButtonRight) || pad.Released("South") {
			w.drops++
		}
		c.RequestFrame()
	}, Ref(view), TabIndex(0), AutoFocus(true), Role("img"), AriaLabel("Level"), Class("size-full"))
}

func near(a, b float32) bool { return a-b < 0.05 && b-a < 0.05 }

func TestHoldKeysAndButtons(t *testing.T) {
	w := &walker{}
	app := telatest.Mount(t, level{w}, telatest.NoSettle())
	app.KeyDown("d")
	app.KeyDown("KeyS")
	app.Advance(time.Second)
	app.KeyUp("d")
	app.Advance(time.Second)
	app.KeyUp("s")
	app.Advance(time.Second)
	if !near(w.x, 1) || !near(w.y, 2) || w.drops != 1 {
		t.Errorf("walked to %g, %g, let go %d times", w.x, w.y, w.drops)
	}
	app.Press("Space")
	app.Advance(time.Second)
	if w.jumps != 1 {
		t.Errorf("%d jumps", w.jumps)
	}

	app.MouseMove(50, 50)
	app.MouseDown()
	app.MouseDown(tela.MouseButtonRight)
	app.MoveMouseBy(30, 0)
	app.MouseUp(tela.MouseButtonRight)
	app.MouseUp()
	app.MoveMouseBy(30, 0)
	app.Advance(100 * time.Millisecond)
	if w.shots != 1 || w.turned != 30 || w.drops != 2 {
		t.Errorf("%d shots, turned %g, let go %d times", w.shots, w.turned, w.drops)
	}
}

func TestGamepad(t *testing.T) {
	w := &walker{}
	app := telatest.Mount(t, level{w}, telatest.NoSettle())
	pad := app.ConnectGamepad("Test pad")
	app.Advance(100 * time.Millisecond)
	if w.name != "Test pad" {
		t.Errorf("the app has %q", w.name)
	}
	pad.LeftStick(0.5, 0)
	pad.RightStick(0, 1)
	pad.RightStick(-1, 0)
	app.Advance(time.Second)
	pad.LeftStick(0, 0)
	pad.RightStick(0, 0)
	pad.Down("DPadRight")
	app.Advance(time.Second)
	pad.Up("DPadRight")
	pad.Triggers(0, 1)
	app.Advance(time.Second)
	if !near(w.x, 1.5) || !near(w.turned, -1) || w.shots != 1 {
		t.Errorf("walked to %g, turned %g, %d shots", w.x, w.turned, w.shots)
	}

	pad.Press("South")
	app.Advance(20 * time.Millisecond)
	if low, high := pad.Rumbling(); low != 0.25 || high != 1 || w.jumps != 1 || w.drops != 1 {
		t.Errorf("rumbles at %g and %g after %d jumps, let go %d times", low, high, w.jumps, w.drops)
	}
	app.Advance(200 * time.Millisecond)
	if low, high := pad.Rumbling(); low != 0 || high != 0 {
		t.Errorf("still rumbles at %g and %g", low, high)
	}

	pad.Down("South")
	app.Advance(20 * time.Millisecond)
	pad.Disconnect()
	app.Advance(20 * time.Millisecond)
	if w.name != "" || w.drops != 1 {
		t.Errorf("without it the app has %q, let go %d times", w.name, w.drops)
	}
	app.ConnectGamepad("Another")
	app.Advance(20 * time.Millisecond)
	if w.name != "Another" {
		t.Errorf("the next one is %q", w.name)
	}
}

func TestGameInputMistakes(t *testing.T) {
	for what, c := range map[string]struct {
		do   func(app *telatest.App, pad *telatest.Gamepad)
		want string
	}{
		"twice down":   {func(a *telatest.App, _ *telatest.Gamepad) { a.KeyDown("w"); a.KeyDown("KeyW") }, `KeyDown("KeyW"): KeyW is held already`},
		"pressed held": {func(a *telatest.App, _ *telatest.Gamepad) { a.KeyDown("w"); a.Press("w") }, `let it go first with KeyUp`},
		"up alone":     {func(a *telatest.App, _ *telatest.Gamepad) { a.KeyUp("w") }, `KeyUp("w"): KeyW is not held`},
		"no key":       {func(a *telatest.App, _ *telatest.Gamepad) { a.KeyDown("Esc") }, `did you mean "Escape"?`},
		"two buttons":  {func(a *telatest.App, _ *telatest.Gamepad) { a.MouseMove(1, 1); a.MouseDown(1, 2) }, "takes one button"},
		"no button":    {func(a *telatest.App, _ *telatest.Gamepad) { a.MouseUp(9) }, "no such button"},
		"not a place":  {func(_ *telatest.App, p *telatest.Gamepad) { p.Down("A") }, `"South"`},
		"a trigger":    {func(_ *telatest.App, p *telatest.Gamepad) { p.Press("LeftTrigger") }, "Triggers("},
		"a stick":      {func(_ *telatest.App, p *telatest.Gamepad) { p.Down("LeftStickUp") }, "LeftStick(x, y)"},
		"pad twice":    {func(_ *telatest.App, p *telatest.Gamepad) { p.Down("South"); p.Down("South") }, "held already"},
		"pad up":       {func(_ *telatest.App, p *telatest.Gamepad) { p.Up("South") }, "it is not held"},
		"pad gone":     {func(_ *telatest.App, p *telatest.Gamepad) { p.Disconnect(); p.LeftStick(1, 0) }, "was disconnected"},
		"more than eight": {func(a *telatest.App, _ *telatest.Gamepad) {
			for i := range 8 {
				a.ConnectGamepad(fmt.Sprint(i))
			}
		}, "8 gamepads are connected"},
	} {
		f := run(t, func(tb testing.TB) {
			app := telatest.Mount(tb, level{&walker{}}, telatest.NoSettle())
			c.do(app, app.ConnectGamepad("Pad"))
		})
		if s := f.failures(); !strings.Contains(s, c.want) {
			t.Errorf("%s: failed with %q, want %q", what, s, c.want)
		}
	}
}
