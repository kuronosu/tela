package core

import (
	"strings"
	"sync"
	"testing"

	"github.com/kuronosu/tela/internal/platform"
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
	want := func(what string, down, pressed bool) {
		t.Helper()
		if f := x.in.Read(); f.Down("KeyW") != down || f.Pressed("KeyW") != pressed || f.Down("KeyA") {
			t.Errorf("%s: down %v pressed %v, want %v %v", what, f.Down("KeyW"), f.Pressed("KeyW"), down, pressed)
		}
	}
	x.key(platform.KeyPress, platform.CodeKeyW, false)
	want("without the focus", false, false)
	x.view.Focus()
	x.key(platform.KeyPress, platform.CodeKeyW, true)
	want("held from before", false, false)
	x.key(platform.KeyRelease, platform.CodeKeyW, false)

	x.key(platform.KeyPress, platform.CodeKeyW, false)
	want("a press", true, true)
	want("the read after it", true, false)
	x.key(platform.KeyPress, platform.CodeKeyW, true)
	want("a repeat", true, false)
	x.key(platform.KeyRelease, platform.CodeKeyW, false)
	want("its release", false, false)
	x.key(platform.KeyPress, platform.CodeKeyW, false)
	x.key(platform.KeyRelease, platform.CodeKeyW, false)
	want("a quick press", false, true)

	x.key(platform.KeyPress, platform.CodeKeyW, false)
	x.child.Focus()
	want("the focus inside the view", true, true)
	x.next.Focus()
	want("the focus out of it", false, false)
	x.view.Focus()
	want("and back with the key held", false, false)
	x.key(platform.KeyRelease, platform.CodeKeyW, false)

	x.key(platform.KeyPress, platform.CodeKeyW, false)
	x.w.SetFocused(false)
	x.b.Drain(x.h)
	want("the window loses the focus", false, true)
	x.w.SetFocused(true)
	x.b.Drain(x.h)
	want("and gains it", false, false)

	x.key(platform.KeyPress, platform.CodeKeyW, false)
	x.gone.Set(true)
	x.b.Drain(x.h)
	x.frame()
	want("the hook unmounted", false, false)
	if n := len(x.tree().games); n != 0 {
		t.Errorf("%d inputs left", n)
	}
}

func TestGameInputMouse(t *testing.T) {
	x := newGameApp(t)
	want := func(what string, mx, my, wx, wy float32) {
		t.Helper()
		f := x.in.Read()
		if got := [4]float32{f.MouseX, f.MouseY, f.WheelX, f.WheelY}; got != [4]float32{mx, my, wx, wy} {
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
	want("over the view", 6, 0, 0, 2*wheelNotch)
	want("read already", 0, 0, 0, 0)
	x.send(move(61, 5))
	want("over a child", 0, -45, 0, 0)
	x.send(move(150, 5), move(160, 5))
	want("over another", 0, 0, 0, 0)

	// The lock counts wherever the focus is.
	x.next.Focus()
	x.view.RequestPointerLock()
	x.b.Drain(x.h)
	x.send(motion(3, 4), motion(1, 1))
	x.wheel(0, 0, 1)
	want("locked", 4, 5, 0, wheelNotch)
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
	if f := x.in.Read(); f.Pressed("Escape") || f.Down("Escape") || x.view.PointerLocked() {
		t.Errorf("the first Escape: %+v, locked %v", f, x.view.PointerLocked())
	}
	esc(platform.KeyRelease)
	esc(platform.KeyPress)
	if f := x.in.Read(); !f.Pressed("Escape") {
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
		moved += f.MouseX
		if f.Pressed("KeyW") {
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
	x.in.Read().Down("KeyW") // makes the table of names
	pos := float32(10)
	if a := testing.AllocsPerRun(100, func() {
		pos = 70 - pos
		tr.HandlePointer(move(pos, 50))
		f := x.in.Read()
		if f.Down("KeyW") || f.Pressed("Space") {
			t.Error("a key is down")
		}
	}); a != 0 {
		t.Errorf("a move and a Read allocate %g times", a)
	}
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
	f := x.in.Read()
	if got := msg(func() { f.Down("W") }); !strings.Contains(got, `Down("W")`) || !strings.Contains(got, `"KeyW"`) {
		t.Errorf("an unknown code: %q", got)
	}
}
