package telatest

import (
	"math"

	"github.com/kuronosu/tela/internal/platform"
)

// Finger is a finger on the window, for the gestures that [App.Tap] and
// [App.LongPress] do not make: a swipe, a flick, or several fingers at once.
// [App.Finger] returns one.
//
// Its events are those of a real one: a drag of the app or a scroll starts
// once it has moved 18 pixels (touch slop), and when a scroll takes it the
// element it was on gets OnPointerCancel. Each Move takes one frame of app
// time and does not wait for animations, so a finger lifted after some moves
// flings what it scrolls; [App.Advance] before Up holds it still first.
//
//	list := app.Bounds(telatest.ByRole("list", ""))
//	f := app.Finger()
//	f.Down(list.X+20, list.Y+200)
//	for i := range 10 {
//		f.Move(list.X+20, list.Y+200-float32(i)*15)
//	}
//	f.Up() // and the list goes on by itself
type Finger struct {
	a    *App
	id   platform.PointerID
	at   platform.Point
	down bool
}

// touchID is the id of the finger of [App.Tap] and [App.LongPress]. Those of
// [App.Finger] follow it.
const touchID platform.PointerID = 1

// Finger returns another finger, which does not touch the window yet. Several
// may be down at once, each with a PointerID of its own.
func (a *App) Finger() *Finger {
	a.tb.Helper()
	a.mustBeOpen()
	a.fingers++
	return &Finger{a: a, id: touchID + platform.PointerID(a.fingers)}
}

// Down puts the finger on the point (x, y) of the window, in logical pixels
// from its top-left corner. It fails the test when the point is outside the
// window or the finger is down already.
func (f *Finger) Down(x, y float32) {
	f.a.tb.Helper()
	p := f.a.windowPoint("Finger.Down", x, y)
	if f.down {
		f.a.fatalf("Finger.Down: the finger is down already; lift it with Up, or use another one (App.Finger)")
	}
	f.press(p)
}

// Move moves the finger to (x, y), where it is a frame later.
func (f *Finger) Move(x, y float32) {
	f.a.tb.Helper()
	f.mustBeDown("Move")
	f.a.advance(f.a.backend.FrameInterval())
	f.at = platform.Point{X: x, Y: y}
	f.inject(platform.PointerMove, platform.ButtonNone, platform.ButtonPrimary.Mask())
	f.a.flush()
}

// Up lifts the finger, and settles the app: what it flung comes to rest.
func (f *Finger) Up() {
	f.a.tb.Helper()
	f.mustBeDown("Up")
	f.down = false
	f.inject(platform.PointerUp, platform.ButtonPrimary, 0)
	// A touch pointer leaves the window with the finger.
	f.inject(platform.PointerLeave, platform.ButtonNone, 0)
	f.a.settleAfter()
}

// Cancel takes the finger away as the system does when it has another use for
// it (a gesture of its own, or the browser that scrolls the page): the app gets
// OnPointerCancel and no click.
func (f *Finger) Cancel() {
	f.a.tb.Helper()
	f.mustBeDown("Cancel")
	f.down = false
	f.inject(platform.PointerCancel, platform.ButtonNone, 0)
	f.a.settleAfter()
}

func (f *Finger) mustBeDown(verb string) {
	f.a.tb.Helper()
	f.a.mustBeOpen()
	if !f.down {
		f.a.fatalf("Finger.%s: the finger is not down; put it on the window with Down first", verb)
	}
}

// press puts the finger down at p: a touch pointer with its primary contact,
// which no hover precedes.
func (f *Finger) press(p platform.Point) {
	f.a.tb.Helper()
	f.a.activate()
	f.at, f.down = p, true
	f.inject(platform.PointerDown, platform.ButtonPrimary, platform.ButtonPrimary.Mask())
	f.a.settleAfter()
}

func (f *Finger) inject(act platform.PointerAction, button platform.PointerButton, held platform.Buttons) {
	f.a.win.Inject(platform.PointerEvent{Action: act, Kind: platform.PointerTouch, ID: f.id, Pos: f.at, Button: button, Buttons: held, Mods: f.a.mods})
}

// pinchNear is how far from the middle the fingers of a pinch are at their
// nearest.
const pinchNear = 40

// PinchAt puts two fingers at the sides of the point (x, y) of the window and
// moves them apart, or together when scale is less than 1, until the distance
// between them is scale times what it was; then it lifts them. They are 80
// pixels apart at their nearest. The app gets the pointer events of both, and
// OnPointerCancel where a container scrolls with one (class touch-none on the
// element keeps it from that). It is for an app that makes its own zoom; see
// [App.TouchpadPinchAt] for the two fingers on a touchpad.
//
//	r := app.Bounds(telatest.ByTestID("map"))
//	app.PinchAt(r.X+r.Width/2, r.Y+r.Height/2, 2)
func (a *App) PinchAt(x, y, scale float32) {
	a.tb.Helper()
	a.checkPinch("PinchAt", scale)
	from, to := float32(pinchNear), pinchNear*scale
	if scale < 1 {
		from, to = pinchNear/scale, pinchNear
	}
	l, r := a.Finger(), a.Finger()
	l.Down(x-from, y)
	r.Down(x+from, y)
	const steps = 12
	for i := 1; i <= steps; i++ {
		d := from + (to-from)*float32(i)/steps
		l.Move(x-d, y)
		r.Move(x+d, y)
	}
	l.Up()
	r.Up()
}

// TouchpadPinchAt moves the pointer to (x, y) and pinches with two fingers on
// the touchpad, which makes what is under the pointer scale times as large in
// an app that zooms. It arrives as in every system: turns of the wheel with
// Ctrl true and a small DeltaY, that add up to -100*ln(scale). Nothing scrolls
// with them, so an app without an OnWheel for them does nothing.
//
//	app.TouchpadPinchAt(200, 300, 1.5)
func (a *App) TouchpadPinchAt(x, y, scale float32) {
	a.tb.Helper()
	a.checkPinch("TouchpadPinchAt", scale)
	p := a.windowPoint("TouchpadPinchAt", x, y)
	a.moveTo(p)
	steps := math.Ceil(math.Abs(math.Log(float64(scale))) / 0.1)
	for range int(steps) {
		e, ok := platform.PinchScroll(p, math.Pow(float64(scale), 1/steps), a.mods, 0)
		if !ok {
			continue
		}
		a.win.Inject(e)
		a.settleAfter()
	}
}

func (a *App) checkPinch(what string, scale float32) {
	a.tb.Helper()
	if !(scale > 0) || math.IsInf(float64(scale), 0) {
		a.fatalf("%s: the scale is %g; it is how many times as far apart the fingers end, 2 or 0.5", what, scale)
	}
}
