package telatest

import (
	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/internal/gamepad"
)

// Gamepad is a gamepad in the user's hands, which [App.ConnectGamepad] connects.
type Gamepad struct {
	a     *App
	name  string
	id    gamepad.ID
	state gamepad.State
	gone  bool
}

// ConnectGamepad connects a gamepad, at rest. The first one is Pad(0) of the
// [tela.GameFrame]s; the app has none until then, and no test opens a real one.
//
//	pad := app.ConnectGamepad("Test pad")
//	pad.RightStick(1, 0) // turns the camera
//	app.Advance(time.Second)
//	pad.Press("South") // jumps
//
// As on a desktop, the app gets it while its window has the focus.
func (a *App) ConnectGamepad(name string) *Gamepad {
	a.tb.Helper()
	a.mustBeOpen()
	a.sh.padID++
	p := &Gamepad{a: a, name: name, id: a.sh.padID}
	if !a.sh.pads.Connect(p.id, name) {
		a.fatalf("ConnectGamepad(%q): %d gamepads are connected, and an app sees no more; Disconnect one first", name, gamepad.Max)
	}
	a.settleAfter()
	return p
}

// Down holds a button until Up. The sticks and the triggers have methods of
// their own, which move their buttons ("LeftStickUp") too.
func (p *Gamepad) Down(b tela.GamepadButton) {
	p.a.tb.Helper()
	m := p.button("Down", b)
	if p.state.Buttons&m != 0 {
		p.a.fatalf("Gamepad.Down(%q): it is held already; let it go first with Up", string(b))
	}
	p.state.Buttons |= m
	p.tell()
}

// Up lets a button go.
func (p *Gamepad) Up(b tela.GamepadButton) {
	p.a.tb.Helper()
	m := p.button("Up", b)
	if p.state.Buttons&m == 0 {
		p.a.fatalf("Gamepad.Up(%q): it is not held; hold it first with Down", string(b))
	}
	p.state.Buttons &^= m
	p.tell()
}

// Press presses a button and lets it go before the app's next frame, which has
// it Down, Pressed and Released.
func (p *Gamepad) Press(b tela.GamepadButton) {
	p.a.tb.Helper()
	m := p.button("Press", b)
	if p.state.Buttons&m != 0 {
		p.a.fatalf("Gamepad.Press(%q): it is held; let it go first with Up", string(b))
	}
	p.state.Buttons |= m
	p.a.sh.pads.SetState(p.id, p.state)
	p.state.Buttons &^= m
	p.tell()
}

// LeftStick moves the left stick and leaves it there: x to the right and y down,
// from -1 to 1, as the app reads them. A stick goes round, so a corner is cut to
// the circle.
func (p *Gamepad) LeftStick(x, y float32) {
	p.a.tb.Helper()
	p.check("LeftStick")
	p.state.LeftX, p.state.LeftY = x, y
	p.tell()
}

// RightStick moves the right stick, as LeftStick the left one.
func (p *Gamepad) RightStick(x, y float32) {
	p.a.tb.Helper()
	p.check("RightStick")
	p.state.RightX, p.state.RightY = x, y
	p.tell()
}

// Triggers pulls the triggers and leaves them there, from 0 to 1.
func (p *Gamepad) Triggers(left, right float32) {
	p.a.tb.Helper()
	p.check("Triggers")
	p.state.LeftTrigger, p.state.RightTrigger = left, right
	p.tell()
}

// Rumbling returns the speed of the motors now, as [tela.Gamepad] Rumble set
// them: 0 once its time has passed on the app's clock.
func (p *Gamepad) Rumbling() (low, high float32) {
	p.a.tb.Helper()
	p.check("Rumbling")
	return p.a.sh.pads.Rumbling(p.id)
}

// Disconnect unplugs it.
func (p *Gamepad) Disconnect() {
	p.a.tb.Helper()
	p.check("Disconnect")
	p.gone = true
	p.a.sh.pads.Disconnected(p.id)
	p.a.settleAfter()
}

// tell tells the app the state, and lets it settle.
func (p *Gamepad) tell() {
	p.a.tb.Helper()
	p.a.sh.pads.SetState(p.id, p.state)
	p.a.settleAfter()
}

func (p *Gamepad) check(method string) {
	p.a.tb.Helper()
	p.a.mustBeOpen()
	if p.gone {
		p.a.fatalf("Gamepad.%s: %q was disconnected; connect another one with App.ConnectGamepad", method, p.name)
	}
}

func (p *Gamepad) button(method string, name tela.GamepadButton) gamepad.Buttons {
	p.a.tb.Helper()
	p.check(method)
	b, ok := gamepad.ParseButton(string(name))
	switch {
	case !ok:
		p.a.fatalf("Gamepad.%s(%q): no button has that name; buttons are named by their place: \"South\", \"DPadUp\", \"Start\" (the constants tela.GamepadSouth...)", method, string(name))
	case b == gamepad.LeftTrigger || b == gamepad.RightTrigger:
		p.a.fatalf("Gamepad.%s(%q): a trigger is pulled by a distance; use Triggers(left, right), which has it down from any above 0", method, string(name))
	case b > gamepad.NumButtons-1:
		p.a.fatalf("Gamepad.%s(%q): a stick is moved; use LeftStick(x, y) or RightStick(x, y), which have it down from half of the way", method, string(name))
	}
	return b.Mask()
}
