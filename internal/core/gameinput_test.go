package core

import (
	"context"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/canvas"
	"github.com/kuronosu/tela/internal/gamepad"
	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/platform/headless"
	"github.com/kuronosu/tela/internal/style"
)

// gameApp is a view with a UseGameInput, a child that takes the focus, and a
// sibling.
type gameApp struct {
	*inputHarness
	in                *GameInput
	view, child, next ElementRef
	gone              Setter[bool]
}

func newGameApp(t *testing.T) *gameApp {
	x := &gameApp{}
	hook := Component(func() Node { x.in = UseGameInput(x.view); return nil })
	x.inputHarness = newInput(t, Component(func() Node {
		x.view, x.child, x.next = UseElementRef(), UseElementRef(), UseElementRef()
		var gone bool
		gone, x.gone = UseState(false)
		stop := func(e KeyboardEvent) { e.StopPropagation(); e.PreventDefault() }
		return div(Class("flex w-full h-full"),
			div(Class("h-[100px] w-[100px]"), AttachRef(x.view), TabIndex(0), On("keydown", stop),
				On("wheel", func(e WheelEvent) { e.StopPropagation() }),
				div(Class("h-[20px]"), AttachRef(x.child), TabIndex(0))),
			div(Class("h-[100px] w-[100px]"), AttachRef(x.next), TabIndex(0)),
			If(!gone, hook))
	}), 300, 200)
	x.w.SetFocused(true)
	x.b.Drain(x.h)
	return x
}

func (x *gameApp) key(a platform.KeyAction, c platform.KeyCode, repeat bool) {
	x.w.Inject(platform.KeyEvent{Action: a, Code: c, Key: "x", Repeat: repeat})
	x.b.Drain(x.h)
}

func (x *gameApp) wheel(px, py, dy float32) {
	x.w.Inject(platform.ScrollEvent{Pos: platform.Point{X: px, Y: py}, Steps: platform.Point{Y: dy}})
	x.b.Drain(x.h)
}

func TestGameInputKeys(t *testing.T) {
	x := newGameApp(t)
	// want takes d for down, p for pressed and r for released.
	want := func(what, want string) {
		t.Helper()
		k, got := x.in.Read().Keys, ""
		for _, q := range []struct {
			name string
			is   bool
		}{{"d", k.Down("KeyW")}, {"p", k.Pressed("KeyW")}, {"r", k.Released("KeyW")}, {"a", k.Axis("KeyS", "KeyW") == 1}, {"?", k.Down("KeyA") || k.Axis("KeyW", "KeyW") != 0}} {
			if q.is {
				got += q.name
			}
		}
		if got != want || k.Used != (want != "") {
			t.Errorf("%s: %q, used %v, want %q", what, got, k.Used, want)
		}
	}
	press := func() { x.key(platform.KeyPress, platform.CodeKeyW, false) }
	release := func() { x.key(platform.KeyRelease, platform.CodeKeyW, false) }
	press()
	want("without the focus", "")
	x.view.Focus()
	x.key(platform.KeyPress, platform.CodeKeyW, true)
	release()
	want("held from before", "")

	press()
	want("a press", "dpa")
	want("the read after it", "da")
	x.key(platform.KeyPress, platform.CodeKeyW, true)
	want("a repeat", "da")
	release()
	want("its release", "r")
	want("the read after that", "")
	press()
	release()
	want("a quick press", "dpra")
	want("the read after it", "")

	press()
	x.child.Focus()
	want("the focus inside the view", "dpa")
	x.next.Focus()
	want("the focus out of it", "")
	x.view.Focus()
	want("and back with the key held", "")
	release()
	want("its release", "")

	press()
	x.w.SetFocused(false)
	x.b.Drain(x.h)
	want("the window loses the focus", "dpa")
	x.w.SetFocused(true)
	x.b.Drain(x.h)
	want("and gains it", "")

	press()
	want("a press", "dpa")
	x.gone.Set(true)
	x.b.Drain(x.h)
	x.frame()
	want("the hook unmounted", "")
	release()
	press()
	want("after it", "")
	if n := len(x.tree().games); n != 0 {
		t.Errorf("%d inputs left", n)
	}
}

// The keys that the loop asks for are the view's, and the others the page's.
func TestGameInputTakesKeys(t *testing.T) {
	var in *GameInput
	var view, inner, field, other ElementRef
	var prevented []bool
	x := newInput(t, Component(func() Node {
		view, inner, field, other = UseElementRef(), UseElementRef(), UseElementRef(), UseElementRef()
		in = UseGameInput(view)
		return div(On("keydown", func(e KeyboardEvent) { prevented = append(prevented, e.DefaultPrevented()) }),
			div(AttachRef(view), TabIndex(0), div(AttachRef(inner), TabIndex(0))),
			div(AttachRef(field), TabIndex(0)), div(AttachRef(other), TabIndex(0)))
	}), 300, 200)
	x.w.SetFocused(true)
	x.b.Drain(x.h)
	tab := func(from ElementRef, mods platform.Modifiers) bool {
		from.Focus()
		x.w.Inject(platform.KeyEvent{Action: platform.KeyPress, Key: platform.KeyTab, Code: platform.CodeTab, Mods: mods})
		x.w.Inject(platform.KeyEvent{Action: platform.KeyRelease, Key: platform.KeyTab, Code: platform.CodeTab, Mods: mods})
		x.b.Drain(x.h)
		return !from.Focused()
	}
	in.Read().Keys.Down("Space")
	if !tab(view, 0) {
		t.Error("the view kept a Tab that nobody reads")
	}
	in.Read().Keys.Released("Tab")
	if tab(view, 0) || tab(view, platform.ModShift) {
		t.Error("the view lost a Tab that its loop reads")
	}
	if !in.Read().Keys.Pressed("Tab") {
		t.Error("the loop has no Tab")
	}
	if !tab(inner, 0) || !tab(field, 0) {
		t.Error("another element lost its Tab")
	}
	if slices.Contains(prevented, true) || len(prevented) != 5 {
		t.Errorf("the handlers saw %v", prevented)
	}
	taken := func(e KeyboardEvent) bool { return x.tree().gameTakes(view.element(), platform.CodeTab, e) }
	view.Focus()
	if !taken(KeyboardEvent{Shift: true}) {
		t.Error("a Tab with Shift is not taken")
	}
	// With a modifier it is a shortcut.
	for _, m := range []platform.Modifiers{platform.ModCtrl, platform.ModAlt, platform.ModSuper} {
		if taken(KeyboardEvent{Ctrl: m == platform.ModCtrl, Alt: m == platform.ModAlt, Meta: m == platform.ModSuper}) {
			t.Errorf("a Tab with %v is taken", m)
		}
	}
	view.Blur() // the keys go to the outermost element then, which may be the view
	if taken(KeyboardEvent{}) {
		t.Error("a Tab is taken without the focus")
	}
}

func TestGameInputMouse(t *testing.T) {
	x := newGameApp(t)
	want := func(what string, mx, my, wx, wy float32) {
		t.Helper()
		f := x.in.Read()
		if got := [4]float32{f.Mouse.MovementX, f.Mouse.MovementY, f.Mouse.WheelX, f.Mouse.WheelY}; got != [4]float32{mx, my, wx, wy} {
			t.Errorf("%s: %v, want %v", what, got, [4]float32{mx, my, wx, wy})
		}
	}
	x.send(move(50, 50), move(55, 50))
	x.wheel(55, 50, 1)
	want("without the focus", 0, 0, 0, 0)
	x.view.Focus()
	x.send(move(60, 52), move(61, 50))
	x.wheel(61, 50, 1)
	x.wheel(61, 50, 1)
	want("over the view", 0, 0, 0, 2*wheelNotch)
	want("read already", 0, 0, 0, 0)

	x.send(down(61, 50), moveHeld(65, 52), moveHeld(160, 52))
	want("a drag, out of the view too", 99, 2, 0, 0)
	x.send(up(160, 52), move(50, 52))
	want("after it", 0, 0, 0, 0)
	x.send(move(150, 5), down(150, 5), moveHeld(50, 5), up(50, 5))
	want("a drag from another", 0, 0, 0, 0)

	// The lock counts wherever the focus is, and begins from nothing.
	x.view.Focus()
	x.wheel(50, 5, 1)
	x.send(down(50, 5), moveHeld(60, 5), up(60, 5))
	x.next.Focus()
	x.view.RequestPointerLock()
	x.b.Drain(x.h)
	want("the motion from before the lock", 0, 0, 0, wheelNotch)
	x.send(motion(3, 4), motion(1, 1))
	x.wheel(0, 0, 1)
	want("locked", 4, 5, 0, wheelNotch)
	x.view.ExitPointerLock()
	x.b.Drain(x.h)
	x.send(move(70, 5), move(80, 5))
	want("after the lock", 0, 0, 0, 0)
}

// Where the pointer is, and whether each device is in use.
func TestGameInputPoint(t *testing.T) {
	var in *GameInput
	var view ElementRef
	x := newInput(t, Component(func() Node {
		view = UseElementRef()
		in = UseGameInput(view)
		return div(Class("p-[20px]"),
			Primitive(style.KindCanvas, AttachRef(view), TabIndex(0), Class("w-[100px] h-[100px] p-[5px]"), CanvasDraw(func(*canvas.Canvas) {})))
	}), 300, 200)
	x.w.SetFocused(true)
	want := func(what string, px, py float32, used bool) {
		t.Helper()
		if m := in.Read().Mouse; m.X != px || m.Y != py || m.Used != used {
			t.Errorf("%s: %g, %g, used %v, want %g, %g, %v", what, m.X, m.Y, m.Used, px, py, used)
		}
	}
	x.send(move(5, 5))
	want("outside", 0, 0, false)
	x.send(move(35, 45))
	want("over it, from its content box", 10, 20, true)
	want("still there", 10, 20, false)
	x.send(move(5, 5))
	want("it left", 10, 20, false)
	x.send(move(35, 45), down(35, 45))
	want("a button", 10, 20, true)
	want("held", 10, 20, true)
	x.send(moveHeld(5, 45))
	want("a drag out of it", -20, 20, true)
	x.send(up(5, 45))
	want("its end", -20, 20, true)
	x.send(move(35, 45))
	view.RequestPointerLock()
	x.b.Drain(x.h)
	in.Read()
	x.send(motion(3, 0))
	want("locked", 10, 20, true)
	want("and still", 10, 20, false)
	x.wheel(platform.ScrollEvent{Pos: platform.Point{X: 35, Y: 45}, Steps: platform.Point{Y: 1}})
	want("the wheel", 10, 20, true)
	view.ExitPointerLock()
	x.send(move(5, 5))
	view.RequestPointerLock()
	x.b.Drain(x.h)
	in.Read()
	x.send(motion(3, 0))
	want("locked with the pointer elsewhere", 10, 20, true)
}

func TestGameInputNotches(t *testing.T) {
	x := newGameApp(t)
	x.view.Focus()
	want := func(what string, n int, dy ...float32) {
		t.Helper()
		for _, d := range dy {
			x.w.Inject(platform.ScrollEvent{Pos: platform.Point{X: 50, Y: 50}, Delta: platform.Point{Y: d}})
		}
		x.b.Drain(x.h)
		if got := x.in.Read().Mouse.Notches; got != n {
			t.Errorf("%s: %d, want %d", what, got, n)
		}
	}
	want("a notch down", 1, wheelNotch)
	want("three up at once", -3, -3*wheelNotch)
	want("a touchpad", 0, 20, 20)
	want("the rest of it", 1, 20)
	want("what was left, 7, and more", 1, 46)
	want("half of one", 0, 30)
	want("it turns", 0, -30)
	want("and goes on", -1, -23)
	third := float32(wheelNotch) / 3
	want("parts that are rounded", 2, third, third, third, third, third, third)
	want("half of one", 0, 30)
	x.next.Focus()
	x.view.Focus()
	want("the focus went", 0, 30)
	if x.wheel(50, 50, 1); x.in.Read().Mouse.WheelY != wheelNotch {
		t.Error("the wheel is not in pixels")
	}
}

func mouseBtn(a platform.PointerAction, px, py float32, b platform.PointerButton, held ...platform.PointerButton) platform.PointerEvent {
	e := ptr(a, px, py, b, 0)
	for _, b := range held {
		e.Buttons |= b.Mask()
	}
	return e
}

func TestGameInputButtons(t *testing.T) {
	const left, right = platform.ButtonPrimary, platform.ButtonSecondary
	x := newGameApp(t)
	// want takes the buttons that are down, pressed and released.
	want := func(what string, down, pressed, released MouseButtons) {
		t.Helper()
		if m := x.in.Read().Mouse; m.down != down || m.pressed != pressed || m.released != released {
			t.Errorf("%s: down %b pressed %b released %b, want %b %b %b", what, m.down, m.pressed, m.released, down, pressed, released)
		}
	}
	const l, r = MouseButtons(1), MouseButtons(2)
	x.send(mouseBtn(platform.PointerDown, 50, 50, right, right), mouseBtn(platform.PointerUp, 50, 50, right))
	want("a press that does not focus", 0, 0, 0)
	x.send(down(50, 50))
	want("the press that focuses", l, l, 0)
	want("the read after it", l, 0, 0)
	x.send(mouseBtn(platform.PointerDown, 50, 50, right, left, right))
	want("another button", l|r, r, 0)
	x.send(mouseBtn(platform.PointerUp, 150, 50, left, right))
	want("a release elsewhere", r, 0, l)
	x.send(mouseBtn(platform.PointerUp, 150, 50, right))
	x.click(50, 50)
	want("a quick click", l, l, l|r)
	want("the read after it", 0, 0, 0)
	if m := (GameMouse{down: r, pressed: l, released: r}); !m.Down(MouseButtonRight) || m.Down(MouseButtonLeft) || !m.Pressed(MouseButtonLeft) || m.Released(MouseButtonLeft) || !m.Released(MouseButtonRight) {
		t.Error("the methods disagree with the sets")
	}

	x.send(mouseBtn(platform.PointerDown, 150, 50, right, right), mouseBtn(platform.PointerUp, 150, 50, right))
	want("on another", 0, 0, 0)
	x.click(150, 50)
	want("the press that takes the focus away", 0, 0, 0)

	x.send(down(50, 50))
	want("a press", l, l, 0)
	x.next.Focus()
	want("the focus gone", 0, 0, 0)
	x.view.Focus()
	want("and back with the button held", 0, 0, 0)
	x.send(up(50, 50), down(50, 50))
	x.w.SetFocused(false)
	x.b.Drain(x.h)
	want("the window loses the focus before the read", l, l, 0)
	x.w.SetFocused(true)
	x.b.Drain(x.h)
	x.send(up(50, 50), down(50, 50))
	want("a press", l, l, 0)
	x.send(ptr(platform.PointerCancel, 50, 50, platform.ButtonNone, 0))
	want("it is cancelled", 0, 0, 0)

	// Under the lock every press is the view's, whatever has the focus.
	x.next.Focus()
	x.send(move(50, 50))
	x.view.RequestPointerLock()
	x.b.Drain(x.h)
	if !x.in.Read().Mouse.Locked {
		t.Error("the frame does not know the lock")
	}
	x.send(down(150, 50))
	want("locked", l, l, 0)
	x.view.ExitPointerLock()
	x.b.Drain(x.h)
	if m := x.in.Read().Mouse; m.Locked || m.down != 0 || m.released != 0 {
		t.Errorf("the lock ends: %+v", m)
	}
	x.view.Focus()
	x.send(moveHeld(60, 50), moveHeld(70, 50))
	if m := x.in.Read().Mouse; m.MovementX != 0 {
		t.Errorf("the button still held after the lock turns by %g", m.MovementX)
	}

	// A lock begins from nothing: the click that asked for it is not the game's.
	lock := func() {
		x.view.RequestPointerLock()
		x.b.Drain(x.h)
	}
	x.send(up(70, 50))
	x.click(50, 50)
	lock()
	want("the click that locks", 0, 0, 0)
	x.view.ExitPointerLock()
	x.b.Drain(x.h)
	x.send(down(50, 50))
	want("a press", l, l, 0)
	lock()
	want("held as the lock begins", 0, 0, 0)
	x.send(moveHeld(50, 50))
	want("still held", 0, 0, 0)
}

func TestGameInputWait(t *testing.T) {
	x := newGameApp(t)
	x.h.pads = gamepad.New(nil)
	x.view.Focus()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error)
	waits := func(what string, want bool, act func()) {
		t.Helper()
		x.in.Read()
		act()
		if fresh, _ := x.in.fresh(); fresh != want {
			t.Errorf("%s: new is %v", what, fresh)
		}
		if want {
			go func() { done <- x.in.Wait(ctx) }()
			if err := <-done; err != nil {
				t.Errorf("%s: %v", what, err)
			}
			if fresh, _ := x.in.fresh(); !fresh {
				t.Errorf("%s: Wait took it", what)
			}
		}
	}
	w := func(a platform.KeyAction) func() { return func() { x.key(a, platform.CodeKeyW, false) } }
	waits("nothing", false, func() {})
	waits("a key", true, w(platform.KeyPress))
	waits("the key held", false, func() { x.key(platform.KeyPress, platform.CodeKeyW, true) })
	waits("its release", true, w(platform.KeyRelease))
	waits("the frame after a tap", true, func() { w(platform.KeyPress)(); w(platform.KeyRelease)(); x.in.Read() })
	waits("the pointer over the view", true, func() { x.send(move(50, 50), move(60, 50)) })
	waits("over another", false, func() { x.send(move(150, 50)) })
	waits("the wheel", true, func() { x.wheel(50, 50, 1) })
	waits("a button", true, func() { x.send(down(50, 50)) })
	waits("a drag", true, func() { x.send(moveHeld(60, 50)) })
	waits("its end", true, func() { x.send(up(60, 50)) })
	waits("a lock", true, func() { x.view.RequestPointerLock(); x.b.Drain(x.h) })
	waits("a pad before Pad", false, func() { x.h.pads.Connected(1, "Pad") })
	waits("the first Pad, of an app that has a pad", true, func() { x.in.Read().Pad(0) })
	waits("a stick", true, func() { x.h.pads.State(1, gamepad.State{LeftX: 1}) })
	waits("the stick held", false, func() { x.h.pads.State(1, gamepad.State{LeftX: 1}) })
	waits("the frame after a tap of the pad", true, func() {
		x.h.pads.State(1, gamepad.State{LeftX: 1, Buttons: gamepad.South.Mask()})
		x.h.pads.State(1, gamepad.State{LeftX: 1})
		x.in.Read()
	})

	// It wakes one that waits already.
	x.in.Read()
	for _, act := range []func(){w(platform.KeyPress), func() { x.h.pads.State(1, gamepad.State{}) }} {
		go func() { done <- x.in.Wait(ctx) }()
		time.Sleep(time.Millisecond)
		select {
		case err := <-done:
			t.Fatalf("it did not wait: %v", err)
		default:
		}
		act()
		if err := <-done; err != nil {
			t.Error(err)
		}
		x.in.Read()
	}
	go func() { done <- x.in.Wait(ctx) }()
	cancel()
	if err := <-done; err != context.Canceled {
		t.Errorf("a done ctx: %v", err)
	}
	go func() { done <- x.in.Wait(context.Background()) }()
	x.gone.Set(true)
	x.b.Drain(x.h)
	x.frame()
	if err := <-done; err != context.Canceled {
		t.Errorf("unmounted: %v", err)
	}
	defer func() {
		if s, _ := recover().(string); !strings.Contains(s, "UI thread") {
			t.Errorf("on the UI thread: %q", s)
		}
	}()
	x.in.Wait(context.Background())
}

// A canvas whose draw function reads the input draws when there is something
// new, and rests otherwise.
func TestGameInputCanvas(t *testing.T) {
	var in *GameInput
	var view ElementRef
	draws, turned := 0, float32(0)
	held, connected := false, false
	pads := gamepad.New(nil)
	pads.Connected(2, "There already")
	root := Component(func() Node {
		view = UseElementRef()
		in = UseGameInput(view)
		return Primitive(style.KindCanvas, AttachRef(view), TabIndex(0), Class("w-full h-full"), CanvasDraw(func(*canvas.Canvas) {
			f := in.Read()
			draws++
			turned += f.Mouse.MovementX + f.Pad(0).RightX
			held = f.Keys.Down("KeyA") || f.Mouse.Down(MouseButtonLeft) || f.Pad(0).Down("South")
			connected = f.Pad(0).Connected
		}))
	})
	b := headless.New(headless.Options{Size: platform.Size{W: 300, H: 200}})
	host, err := NewHost(b, Options{Config: Config{Fonts: testFonts, Flavor: testFlavor}, Root: root, Gamepads: pads})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(host.stopTimer)
	x := &inputHarness{t: t, b: b, h: host, w: host.Window().(*headless.Window)}
	x.w.SetFocused(true)
	settle := func() {
		for range 5 {
			x.b.Drain(x.h)
			x.frame()
		}
	}
	settle()
	if !connected || draws != 2 {
		t.Errorf("the pad that was there: connected %v after %d draws, want 2", connected, draws)
	}
	expect := func(what string, want bool, act func()) {
		t.Helper()
		n := draws
		act()
		settle()
		if got := draws != n; got != want {
			t.Errorf("%s: %d draws", what, draws-n)
		}
	}
	view.Focus()
	settle()
	pads.Disconnected(2)
	settle()
	expect("nothing", false, func() {})
	expect("the pointer over it", true, func() { x.send(move(50, 50), move(60, 50)) })
	expect("a drag", true, func() { x.send(down(60, 50), moveHeld(70, 50), up(70, 50)) })
	expect("a key", true, func() { x.w.Inject(platform.KeyEvent{Action: platform.KeyPress, Key: "w", Code: platform.CodeKeyW}) })
	expect("the key held", false, func() {})
	expect("a pad", true, func() {
		done := make(chan struct{})
		go func() { pads.Connected(1, "Pad"); close(done) }()
		<-done
	})
	expect("its stick", true, func() { pads.State(1, gamepad.State{RightX: 1}) })
	expect("the stick held", false, func() {})
	if turned != 11 {
		t.Errorf("turned by %g, want 11", turned)
	}

	// A tap that is over before its frame is not on the canvas that rests.
	for what, tap := range map[string]func(){
		"a key": func() {
			for _, a := range []platform.KeyAction{platform.KeyPress, platform.KeyRelease} {
				x.w.Inject(platform.KeyEvent{Action: a, Key: "a", Code: platform.CodeKeyA})
			}
		},
		"a button": func() { x.send(down(60, 50), up(60, 50)) },
		"a pad's button": func() {
			pads.State(1, gamepad.State{Buttons: gamepad.South.Mask()})
			pads.State(1, gamepad.State{})
		},
	} {
		n := draws
		tap()
		settle()
		if held || draws-n != 2 {
			t.Errorf("a tap of %s: down %v after %d draws, want up after 2", what, held, draws-n)
		}
	}
}

// What an event tells is there for its own handlers, which wake a loop.
func TestGameInputBeforeHandlers(t *testing.T) {
	var in *GameInput
	var view ElementRef
	var got []string
	see := func(what string, ok func(GameFrame) bool) {
		if ok(in.Read()) {
			got = append(got, what)
		}
	}
	x := newInput(t, Component(func() Node {
		view = UseElementRef()
		in = UseGameInput(view)
		return div(Class("w-full h-full"), AttachRef(view), TabIndex(0),
			On("focus", func(FocusEvent) { see("focus", func(f GameFrame) bool { return f.Mouse.Pressed(MouseButtonLeft) }) }),
			On("pointerdown", func(PointerEvent) { see("down", func(f GameFrame) bool { return f.Mouse.Pressed(MouseButtonLeft) }) }),
			On("pointermove", func(PointerEvent) { see("move", func(f GameFrame) bool { return f.Mouse.MovementX != 0 }) }),
			On("wheel", func(WheelEvent) { see("wheel", func(f GameFrame) bool { return f.Mouse.WheelY != 0 }) }),
			On("keydown", func(KeyboardEvent) { see("key", func(f GameFrame) bool { return f.Keys.Pressed("KeyW") }) }))
	}), 300, 200)
	x.w.SetFocused(true)
	x.b.Drain(x.h)
	x.click(50, 50)
	x.send(down(50, 50), moveHeld(60, 50), up(60, 50))
	x.w.Inject(platform.ScrollEvent{Pos: platform.Point{X: 60, Y: 50}, Steps: platform.Point{Y: 1}})
	x.w.Inject(platform.KeyEvent{Action: platform.KeyPress, Code: platform.CodeKeyW, Key: "w"})
	x.b.Drain(x.h)
	if want := "focus down move wheel key"; strings.Join(got, " ") != want {
		t.Errorf("%q, want %q", strings.Join(got, " "), want)
	}
}

func TestGameInputPads(t *testing.T) {
	pads := gamepad.New(nil)
	x := newGameApp(t)
	x.h.pads = pads
	pads.Connected(1, "Pad")
	hold := func(b ...gamepad.Button) {
		st := gamepad.State{RightX: 1}
		for _, b := range b {
			st.Buttons |= b.Mask()
		}
		pads.State(1, st)
	}
	want := func(what string, down, pressed, released bool) {
		t.Helper()
		if p := x.in.Read().Pad(0); p.Down("South") != down || p.Pressed("South") != pressed || p.Released("South") != released || !p.Connected || p.Name != "Pad" {
			t.Errorf("%s: down %v pressed %v released %v, want %v %v %v: %+v", what, p.Down("South"), p.Pressed("South"), p.Released("South"), down, pressed, released, p)
		}
	}
	if x.in.Read(); x.in.pads != nil {
		t.Error("Read opened the pads")
	}
	if p := x.in.Read().Pad(0); p.Connected || x.in.pads == nil {
		t.Errorf("the first call: %+v", p)
	}
	// Whatever has the focus inside the window.
	x.next.Focus()
	hold(gamepad.South)
	want("a press", true, true, false)
	want("the read after it", true, false, false)
	if p := x.in.Read().Pad(0); p.RightX != 1 || p.LeftX != 0 {
		t.Errorf("the sticks: %+v", p)
	}
	if f := x.in.Read(); f.Pad(1).Connected || f.Pad(-1).Connected || f.Pad(99).Connected {
		t.Error("a pad that is not there")
	}

	x.in.Read().Pad(0).Rumble(0.25, 1, time.Second)
	if l, h := pads.Rumbling(1); l != 0.25 || h != 1 {
		t.Errorf("rumbles at %g and %g", l, h)
	}
	x.w.SetFocused(false)
	x.b.Drain(x.h)
	want("the window without the focus", false, false, false)
	if l, h := pads.Rumbling(1); l != 0 || h != 0 {
		t.Errorf("rumbles without the focus at %g and %g", l, h)
	}
	x.w.SetFocused(true)
	x.b.Drain(x.h)
	want("and back with the button held", false, false, false)
	hold()
	hold(gamepad.South)
	want("pressed again", true, true, false)
	hold()
	hold(gamepad.South)
	hold()
	want("a quick press", true, true, true)
	hold(gamepad.DPadLeft)
	if p := x.in.Read().Pad(0); !p.Used || p.Axis("DPadLeft", "DPadRight") != -1 || p.Axis("DPadRight", "DPadLeft") != 1 {
		t.Errorf("the axis: %+v", p)
	}
	pads.State(1, gamepad.State{})
	x.in.Read()
	if p := x.in.Read().Pad(0); p.Used || p.Axis("DPadLeft", "DPadRight") != 0 {
		t.Errorf("at rest: %+v", p)
	}
	hold(gamepad.South)

	f := x.in.Read()
	x.gone.Set(true)
	x.b.Drain(x.h)
	x.frame()
	if p := x.in.Read().Pad(0); p.RightX != 0 || p.Down("South") {
		t.Errorf("unmounted: %+v", p)
	}
	f.Pad(0).Rumble(1, 1, time.Second)
	if l, _ := pads.Rumbling(1); l != 0 {
		t.Error("an unmounted input rumbles")
	}
}

// The pads count while the view is there, not only its hook.
func TestGameInputPadsView(t *testing.T) {
	var in *GameInput
	var show Setter[bool]
	x := newInput(t, Component(func() Node {
		view := UseElementRef()
		in = UseGameInput(view)
		var on bool
		on, show = UseState(false)
		return div(If(on, div(AttachRef(view))))
	}), 300, 200)
	x.h.pads = gamepad.New(nil)
	x.h.pads.Connected(1, "Pad")
	x.w.SetFocused(true)
	x.b.Drain(x.h)
	in.Read().Pad(0)
	x.h.pads.State(1, gamepad.State{LeftX: 1})
	for _, on := range []bool{false, true, false} {
		show.Set(on)
		x.b.Drain(x.h)
		x.frame()
		if got := in.Read().Pad(0).LeftX == 1; got != on {
			t.Errorf("view %v: the stick counts %v", on, got)
		}
	}
}

// An input that unmounted before its first Pad opens nothing, nor does a frame of
// none, nor a tree without windows.
func TestGameInputPadsNone(t *testing.T) {
	x := newGameApp(t)
	f := x.in.Read()
	x.gone.Set(true)
	x.b.Drain(x.h)
	x.frame()
	for what, p := range map[string]Gamepad{"unmounted": f.Pad(0), "zero": GameFrame{}.Pad(0), "no window": GameFrame{in: &GameInput{ui: 1}}.Pad(0)} {
		p.Rumble(1, 1, time.Second)
		if p != (Gamepad{}) || p.Down("South") || p.Pressed("Start") {
			t.Errorf("%s: %+v", what, p)
		}
	}
	if x.h.pads != nil {
		t.Error("the pads are open")
	}
}

// The windows of an app share its pads, which the one with the focus gets.
func TestGameInputPadsWindows(t *testing.T) {
	var ins [2]*GameInput
	view := func(i int) Node {
		return Component(func() Node {
			v := UseElementRef()
			ins[i] = UseGameInput(v)
			return div(AttachRef(v))
		})
	}
	x := newInput(t, Component(func() Node {
		return div(view(0), win(ChildWindowSpec{
			WindowSpec: WindowSpec{Title: "Other", Width: 200, Height: 100}, OnClose: func() {}, Root: view(1)}))
	}), 300, 200)
	x.h.pads = gamepad.New(nil)
	x.h.pads.Connected(1, "Pad")
	x.b.Drain(x.h)
	x.frame()
	if ins[1] == nil || len(x.h.views) != 2 {
		t.Fatal("no second window")
	}
	a, b := x.w, x.h.views[1].win.(*headless.Window)
	for _, in := range ins {
		in.Read().Pad(0)
	}
	x.h.pads.State(1, gamepad.State{LeftX: 1})
	for i, w := range []*headless.Window{a, b, a} {
		a.SetFocused(w == a)
		b.SetFocused(w == b)
		x.b.Drain(x.h)
		if got := [2]float32{ins[0].Read().Pad(0).LeftX, ins[1].Read().Pad(0).LeftX}; got[i%2] != 1 || got[1-i%2] != 0 {
			t.Errorf("window %d has the focus: %v", i%2, got)
		}
	}
}

// motorDriver notes the motors, and takes a while to do anything.
type motorDriver struct{ low, closed atomic.Bool }

func (d *motorDriver) SetActive(bool) {}
func (d *motorDriver) Rumble(_ gamepad.ID, low, _ float32, _ time.Duration) {
	time.Sleep(10 * time.Millisecond)
	d.low.Store(low > 0)
}
func (d *motorDriver) Close() { time.Sleep(10 * time.Millisecond); d.closed.Store(true) }

// The motors are still when the app has ended.
func TestGameInputPadsEnd(t *testing.T) {
	x := newGameApp(t)
	d := &motorDriver{}
	x.h.pads = gamepad.New(func(s gamepad.Sink) gamepad.Driver { s.Connected(1, "Pad"); return d })
	for !x.in.Read().Pad(0).Connected {
		time.Sleep(time.Millisecond)
	}
	x.in.Read().Pad(0).Rumble(1, 1, time.Second)
	for !d.low.Load() {
		time.Sleep(time.Millisecond)
	}
	x.h.End()
	if d.low.Load() || !d.closed.Load() {
		t.Errorf("the motors run %v, the driver is closed %v", d.low.Load(), d.closed.Load())
	}
}

// The Escape that releases the mouse is not a press.
func TestGameInputEscape(t *testing.T) {
	x := newGameApp(t)
	x.view.Focus()
	x.view.RequestPointerLock()
	x.b.Drain(x.h)
	esc := func(a platform.KeyAction) {
		x.w.Inject(platform.KeyEvent{Action: a, Code: platform.CodeEscape, Key: platform.KeyEscape})
		x.b.Drain(x.h)
	}
	esc(platform.KeyPress)
	if f := x.in.Read(); f.Keys.Pressed("Escape") || f.Keys.Down("Escape") || x.view.PointerLocked() {
		t.Errorf("the first Escape: %+v, locked %v", f, x.view.PointerLocked())
	}
	esc(platform.KeyRelease)
	esc(platform.KeyPress)
	if f := x.in.Read(); !f.Keys.Pressed("Escape") {
		t.Error("the second Escape is no press")
	}
}

// A loop in a goroutine of its own loses nothing.
func TestGameInputGoroutine(t *testing.T) {
	x := newGameApp(t)
	x.view.Focus()
	x.view.RequestPointerLock()
	x.b.Drain(x.h)
	var moved float32
	presses := 0
	take := func() {
		f := x.in.Read()
		moved += f.Mouse.MovementX
		if f.Keys.Pressed("KeyW") {
			presses++
		}
	}
	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Go(func() {
		for {
			select {
			case <-stop:
				return
			default:
				take()
			}
		}
	})
	const n = 200
	for range n {
		x.send(motion(1, 0))
		x.key(platform.KeyPress, platform.CodeKeyW, false)
		x.key(platform.KeyRelease, platform.CodeKeyW, false)
	}
	close(stop)
	wg.Wait()
	take()
	if moved != n || presses == 0 || presses > n {
		t.Errorf("moved %g and %d presses, want %d and up to %[3]d", moved, presses, n)
	}
}

func TestGameInputAllocs(t *testing.T) {
	x := newGameApp(t)
	x.view.Focus()
	tr := x.tree()
	x.in.Read().Keys.Down("KeyW") // makes the table of names
	pos := float32(10)
	allocs := func(what string, pad bool) {
		if a := testing.AllocsPerRun(100, func() {
			pos = 70 - pos
			tr.HandlePointer(move(pos, 50))
			f := x.in.Read()
			if f.Keys.Down("KeyW") || f.Keys.Pressed("Space") || f.Mouse.Down(MouseButtonLeft) {
				t.Error("something is down")
			}
			if pad {
				if p := f.Pad(0); !p.Connected || p.LeftX != 1 || p.Down("South") || p.Pressed("Start") {
					t.Errorf("the pad: %+v", p)
				}
			}
		}); a != 0 {
			t.Errorf("a move and a Read allocate %g times %s", a, what)
		}
	}
	allocs("without pads", false)
	x.h.pads = gamepad.New(nil)
	x.h.pads.Connected(1, "Pad")
	x.in.Read().Pad(0)
	x.h.pads.State(1, gamepad.State{LeftX: 1})
	allocs("with one", true)
}

func TestGameInputMistakes(t *testing.T) {
	msg := func(f func()) (s string) {
		defer func() { s, _ = recover().(string) }()
		f()
		return ""
	}
	if got := msg(func() { UseGameInput(ElementRef{}) }); !strings.Contains(got, "tela.UseElementRef") {
		t.Errorf("a zero ref: %q", got)
	}
	x := newGameApp(t)
	x.h.pads = gamepad.New(nil)
	f := x.in.Read()
	if got := msg(func() { f.Keys.Down("W") }); !strings.Contains(got, `Down("W")`) || !strings.Contains(got, `"KeyW"`) {
		t.Errorf("an unknown code: %q", got)
	}
	for method, got := range map[string]string{
		"Down": msg(func() { f.Pad(0).Down("A") }), "Pressed": msg(func() { Gamepad{}.Pressed("A") }),
	} {
		if !strings.Contains(got, "Gamepad."+method+`("A")`) || !strings.Contains(got, `"South"`) {
			t.Errorf("an unknown button: %q", got)
		}
	}
}
