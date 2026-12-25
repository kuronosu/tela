package core

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/platform"
)

// lockApp is a 100x100 view at (0, 0), a sibling at (100, 0) and an ancestor of
// both, whose events go to log.
type lockApp struct {
	*inputHarness
	va, vb                 ElementRef
	log                    []string
	gone, disabled, hidden Setter[bool]
	modal                  Setter[bool]
	overlayEscapes         int
	extra                  []Prop
}

func (x *lockApp) note(f string, args ...any) { x.log = append(x.log, fmt.Sprintf(f, args...)) }

// take returns the log so far and empties it.
func (x *lockApp) take() string {
	s := strings.Join(x.log, " ")
	x.log = nil
	return s
}

func (x *lockApp) want(t *testing.T, what, want string) {
	t.Helper()
	if got := x.take(); got != want {
		t.Errorf("%s: %q, want %q", what, got, want)
	}
}

func newLockApp(t *testing.T, extra ...Prop) *lockApp {
	x := &lockApp{extra: extra}
	view := func(name string, r ElementRef, more ...Prop) Node {
		kids := []Child{Class("h-[100px] w-[100px] shrink-0"), AttachRef(r), TabIndex(0),
			On("pointerlockchange", func(on bool) { x.note("%s:%v", name, on) }),
			On("pointerenter", func(PointerEvent) { x.note("%s:enter", name) }),
			On("pointerleave", func(PointerEvent) { x.note("%s:leave", name) }),
			On("pointercancel", func(PointerEvent) { x.note("%s:cancel", name) }),
			On("pointerdown", func(PointerEvent) { x.note("%s:down", name) }),
			On("pointerup", func(PointerEvent) { x.note("%s:up", name) }),
			On("click", func(MouseEvent) { x.note("%s:click", name) }),
			On("mousemove", func(e MouseEvent) { x.note("%s:move(%g,%g)@%g,%g", name, e.MovementX, e.MovementY, e.X, e.Y) }),
			On("wheel", func(e WheelEvent) { x.note("%s:wheel(%g)", name, e.DeltaY) }),
		}
		for _, p := range more {
			kids = append(kids, p)
		}
		return div(kids...)
	}
	root := Component(func() Node {
		x.va, x.vb = UseElementRef(), UseElementRef()
		var gone, disabled, hidden, modal bool
		gone, x.gone = UseState(false)
		disabled, x.disabled = UseState(false)
		hidden, x.hidden = UseState(false)
		modal, x.modal = UseState(false)
		class := ""
		if hidden {
			class = "hidden"
		}
		return div(Class("flex w-full h-full"),
			On("keydown", func(e KeyboardEvent) { x.note("key:%s", e.Key) }),
			On("keyup", func(e KeyboardEvent) { x.note("keyup:%s", e.Key) }),
			If(!gone, view("a", x.va, append(slices.Clone(x.extra), Disabled(disabled), Class(class))...)),
			view("b", x.vb),
			If(modal, div(Class("absolute"), Overlay(OverlayOptions{Modal: true, OnEscape: func(KeyboardEvent) { x.overlayEscapes++ }}), Text("Modal"))))
	})
	x.inputHarness = newInput(t, root, 300, 200)
	x.w.SetFocused(true)
	x.b.Drain(x.h)
	return x
}

// lock moves the mouse over a and locks it.
func (x *lockApp) lock() {
	x.send(move(50, 50))
	x.va.RequestPointerLock()
	x.settle()
	if !x.va.PointerLocked() || !x.w.PointerLocked() {
		x.t.Fatalf("no lock: %s", x.take())
	}
	x.take()
}

func (x *lockApp) settle() {
	for range 3 {
		x.b.Drain(x.h)
		x.frame()
	}
}

func (x *lockApp) key(a platform.KeyAction, k platform.Key, c platform.KeyCode, repeat bool) {
	x.w.Inject(platform.KeyEvent{Action: a, Key: k, Code: c, Repeat: repeat})
	x.settle()
}

func (x *lockApp) escape() {
	x.key(platform.KeyPress, platform.KeyEscape, platform.CodeEscape, false)
}

// motion is the motion of a locked mouse; its Pos is the backend's to set.
func motion(dx, dy float32) platform.PointerEvent {
	return platform.PointerEvent{Action: platform.PointerMove, Motion: platform.Point{X: dx, Y: dy}}
}

func TestPointerLockEvents(t *testing.T) {
	x := newLockApp(t)
	x.send(move(50, 50))
	x.take()
	x.va.RequestPointerLock()
	x.va.RequestPointerLock() // nothing more
	if x.va.PointerLocked() || len(x.log) != 0 {
		t.Fatalf("the lock began inside the call: %q", x.take())
	}
	x.settle()
	x.want(t, "the lock", "a:true")
	if !x.va.PointerLocked() || x.vb.PointerLocked() {
		t.Error("PointerLocked is not a's alone")
	}
	x.va.RequestPointerLock()
	x.settle()
	x.want(t, "a request of the element that has it", "")

	// Everything is a's, where the lock began.
	x.send(move(150, 50), motion(3, -4))
	x.want(t, "moves", "a:move(0,0)@50,50 a:move(3,-4)@50,50")
	x.send(down(150, 50), moveHeld(290, 190), up(150, 50))
	x.want(t, "a click", "a:down a:move(0,0)@50,50 a:up a:click")
	x.w.Inject(platform.ScrollEvent{Pos: platform.Point{X: 150, Y: 50}, Delta: platform.Point{Y: 7}})
	x.settle()
	x.want(t, "the wheel", "a:wheel(7)")
	// A finger is not the mouse. It takes the focus to b when it goes up, and
	// so the lock from a.
	x.send(platform.PointerEvent{Action: platform.PointerDown, Kind: platform.PointerTouch, ID: 1, Pos: platform.Point{X: 150, Y: 50}, Button: platform.ButtonPrimary, Buttons: 1},
		platform.PointerEvent{Action: platform.PointerUp, Kind: platform.PointerTouch, ID: 1, Pos: platform.Point{X: 150, Y: 50}, Button: platform.ButtonPrimary})
	x.want(t, "a touch", "b:enter b:down a:false b:up b:click b:leave")
	x.lock()
	x.send(motion(1, 0))
	x.take()

	x.va.ExitPointerLock()
	if x.va.PointerLocked() || x.w.PointerLocked() {
		t.Error("ExitPointerLock left the lock")
	}
	x.va.ExitPointerLock()
	x.settle()
	x.want(t, "the end", "a:false")
	x.send(move(60, 50), move(61, 50), move(150, 50))
	x.want(t, "moves after it", "a:move(0,0)@60,50 a:move(1,0)@61,50 a:leave b:enter b:move(89,0)@150,50")
}

func TestPointerLockEscape(t *testing.T) {
	x := newLockApp(t)
	x.modal.Set(true) // closes with Escape
	x.settle()
	x.modal.Set(false)
	x.settle()
	x.lock()
	x.escape()
	x.want(t, "the first Escape", "a:false")
	x.key(platform.KeyPress, platform.KeyEscape, platform.CodeEscape, true)
	x.key(platform.KeyPress, "w", platform.CodeKeyW, false)
	x.key(platform.KeyRelease, "w", platform.CodeKeyW, false)
	x.key(platform.KeyRelease, platform.KeyEscape, platform.CodeEscape, false)
	x.want(t, "its repeat and its release", "key:w keyup:w")
	x.escape()
	x.key(platform.KeyRelease, platform.KeyEscape, platform.CodeEscape, false)
	x.want(t, "the next Escape", "key:Escape keyup:Escape")

	// One that was down before the lock is the app's.
	x.escape()
	x.lock()
	x.key(platform.KeyPress, platform.KeyEscape, platform.CodeEscape, true)
	x.want(t, "a repeat from before", "key:Escape")
	if !x.va.PointerLocked() {
		t.Error("a repeat of Escape released the mouse")
	}
}

// An app that lost the lock has it again once the user presses something, and not
// by asking when it is told.
func TestPointerLockAskAgain(t *testing.T) {
	x := newLockApp(t)
	for _, tt := range []struct {
		name   string
		lose   func()
		barred bool
	}{
		{"Escape", func() {
			x.escape()
			x.key(platform.KeyPress, platform.KeyEscape, platform.CodeEscape, true)
			x.key(platform.KeyRelease, platform.KeyEscape, platform.CodeEscape, false)
		}, true},
		{"the system", x.w.EndPointerLock, true},
		{"the focus", func() { x.w.SetFocused(false); x.settle(); x.w.SetFocused(true) }, true},
		{"the focus of another element", func() { x.va.Focus(); x.vb.Focus() }, false},
		{"the app", x.va.ExitPointerLock, false},
	} {
		x.send(down(50, 50), up(50, 50))
		x.lock()
		tt.lose()
		x.settle()
		x.take()
		x.va.RequestPointerLock()
		x.settle()
		if x.va.PointerLocked() == tt.barred {
			t.Errorf("%s: locked %v", tt.name, x.va.PointerLocked())
		}
		if !tt.barred {
			x.va.ExitPointerLock()
			continue
		}
		x.want(t, tt.name+": the refusal", "a:false")
		x.vb.RequestPointerLock()
		x.settle()
		x.want(t, tt.name+": another element", "b:false")
		x.key(platform.KeyPress, "w", platform.CodeKeyW, false)
		x.key(platform.KeyRelease, "w", platform.CodeKeyW, false)
		x.lock()
		x.va.ExitPointerLock()
		x.settle()
	}
}

// A handler that asks whenever it is told false.
func TestPointerLockChain(t *testing.T) {
	var a, b ElementRef
	told := 0
	x := newInput(t, Component(func() Node {
		a, b = UseElementRef(), UseElementRef()
		ask := func(r *ElementRef) Prop {
			return On("pointerlockchange", func(on bool) {
				if told++; !on && told < 100 {
					r.RequestPointerLock()
				}
			})
		}
		return div(div(AttachRef(a), TabIndex(0), ask(&a)), div(AttachRef(b), TabIndex(0), ask(&a)))
	}), 300, 200)
	x.w.SetFocused(true)
	x.b.Drain(x.h)
	expect := func(what string, n int, do func()) {
		t.Helper()
		told = 0
		do()
		x.b.Drain(x.h)
		if told != n || a.PointerLocked() {
			t.Errorf("%s: told %d times, want %d; locked %v", what, told, n, a.PointerLocked())
		}
	}
	expect("Escape", 2, func() {
		a.RequestPointerLock()
		x.b.Drain(x.h)
		x.w.Inject(platform.KeyEvent{Action: platform.KeyPress, Key: platform.KeyEscape, Code: platform.CodeEscape})
	})
	x.w.Inject(platform.KeyEvent{Action: platform.KeyRelease, Key: platform.KeyEscape, Code: platform.CodeEscape})
	x.send(down(50, 50), up(50, 50))
	expect("the app's end", 2, func() { a.RequestPointerLock(); x.b.Drain(x.h); a.ExitPointerLock() })
	expect("a move to another", 4, func() {
		a.RequestPointerLock()
		x.b.Drain(x.h)
		b.RequestPointerLock()
		x.b.Drain(x.h)
		b.ExitPointerLock()
	})
	x.w.SetFocused(false)
	x.b.Drain(x.h)
	expect("refused by the system", 1, a.RequestPointerLock)
}

func TestPointerLockRefused(t *testing.T) {
	x := newLockApp(t)
	x.w.RefusePointerLock(true)
	x.va.RequestPointerLock()
	if len(x.log) != 0 {
		t.Error("the answer came inside the call")
	}
	x.settle()
	x.want(t, "refused", "a:false")
	x.w.RefusePointerLock(false)
	x.disabled.Set(true)
	x.settle()
	x.va.RequestPointerLock()
	x.settle()
	x.want(t, "a disabled element", "a:false")
	if x.w.PointerLocked() {
		t.Error("the system was asked for a disabled element")
	}
	// A tree without a window.
	r := NewElementRef()
	var got []bool
	tr := newTestTree(t, 100, 100, div(AttachRef(r), On("pointerlockchange", func(on bool) { got = append(got, on) })), nil)
	tr.Frame()
	r.RequestPointerLock()
	tr.ApplyUpdates()
	if !slices.Equal(got, []bool{false}) {
		t.Errorf("without a window: %v", got)
	}
	ElementRef{}.RequestPointerLock() // nothing
	ElementRef{}.ExitPointerLock()
	if (ElementRef{}).PointerLocked() {
		t.Error("the zero ref is locked")
	}
}

// silent is the host of a system that does not answer a request for the lock.
type silent struct{ h platform.Handler }

func (s silent) HandleEvent(w platform.Window, e platform.Event) {
	if _, ok := e.(platform.PointerLockEvent); !ok {
		s.h.HandleEvent(w, e)
	}
}

func TestPointerLockTimeout(t *testing.T) {
	x := newLockApp(t)
	x.va.RequestPointerLock()
	x.b.Wake()
	x.b.Drain(silent{x.h})
	at, ok := x.h.TimerArmed()
	if !ok || at != x.b.Now()+time.Second {
		t.Fatalf("the timer is at %v %v, want one second from now", at, ok)
	}
	x.b.Advance(time.Second - 1)
	x.b.Wake()
	x.b.Drain(silent{x.h})
	x.want(t, "before the second", "")
	x.b.Advance(1)
	x.b.Wake()
	x.b.Drain(silent{x.h})
	x.settle()
	x.want(t, "after it", "a:false")
	if x.w.PointerLocked() {
		t.Error("the system was not told to give up")
	}
	// The answer that comes too late.
	x.w.LockPointer()
	x.settle()
	x.want(t, "a late answer", "")
	if x.w.PointerLocked() || x.va.PointerLocked() {
		t.Error("the mouse is left locked with no owner")
	}
	if _, ok := x.h.TimerArmed(); ok {
		t.Error("a timer is left")
	}
}

// An Escape before the system's answer.
func TestPointerLockEscapeRequest(t *testing.T) {
	x := newLockApp(t)
	x.va.RequestPointerLock()
	x.w.Inject(platform.KeyEvent{Action: platform.KeyPress, Key: platform.KeyEscape, Code: platform.CodeEscape})
	x.b.Drain(silent{x.h})
	x.settle()
	x.want(t, "the Escape", "key:Escape a:false")
	x.w.LockPointer() // the answer
	x.settle()
	x.va.RequestPointerLock()
	x.settle()
	x.want(t, "a request after it", "a:false")
	if x.va.PointerLocked() || x.w.PointerLocked() {
		t.Error("the mouse is locked")
	}
	x.key(platform.KeyRelease, platform.KeyEscape, platform.CodeEscape, false)
	x.want(t, "its release", "keyup:Escape")
	x.send(down(50, 50), up(50, 50))
	x.lock()
}

func TestPointerLockCancelledRequest(t *testing.T) {
	x := newLockApp(t)
	x.va.RequestPointerLock()
	x.va.ExitPointerLock()
	x.settle()
	x.want(t, "a request that was withdrawn", "a:false")
	x.va.RequestPointerLock()
	x.va.ExitPointerLock()
	x.va.RequestPointerLock()
	x.settle()
	x.want(t, "and one again", "a:false a:true")
	if x.va.ExitPointerLock(); x.w.PointerLocked() {
		t.Error("still locked")
	}
}

func TestPointerLockMoves(t *testing.T) {
	x := newLockApp(t)
	x.va.RequestPointerLock()
	x.vb.RequestPointerLock()
	x.settle()
	x.want(t, "two requests", "a:false b:true")
	x.va.RequestPointerLock()
	x.settle()
	x.want(t, "the lock moves", "b:false a:true")
	x.send(motion(2, 0))
	if got := x.take(); !strings.HasPrefix(got, "a:move(2,0)") {
		t.Errorf("the motion went to %q", got)
	}
	x.vb.ExitPointerLock() // not its own
	if !x.va.PointerLocked() || !x.w.PointerLocked() {
		t.Error("b ended a's lock")
	}
}

func TestPointerLockLost(t *testing.T) {
	for _, tt := range []struct {
		name string
		do   func(x *lockApp)
	}{
		{"unmounted", func(x *lockApp) { x.gone.Set(true) }},
		{"disabled", func(x *lockApp) { x.disabled.Set(true) }},
		{"hidden", func(x *lockApp) { x.hidden.Set(true) }},
		{"modal", func(x *lockApp) { x.modal.Set(true) }},
		{"focus", func(x *lockApp) { x.w.SetFocused(false) }},
		{"system", func(x *lockApp) { x.w.EndPointerLock() }},
		{"window hidden", func(x *lockApp) { x.h.main.setHidden(true) }},
		{"another focused", func(x *lockApp) { x.va.Focus(); x.vb.Focus() }},
		{"tab", func(x *lockApp) { x.va.Focus(); x.key(platform.KeyPress, platform.KeyTab, platform.CodeTab, false) }},
	} {
		t.Run(tt.name, func(t *testing.T) {
			x := newLockApp(t)
			x.lock()
			tt.do(x)
			x.settle()
			got := x.take()
			if n := strings.Count(got, "a:false"); n != 1 || strings.Contains(got, "true") {
				t.Errorf("%q, want one false", got)
			}
			if x.w.PointerLocked() || x.tree().lock.el != nil {
				t.Error("still locked")
			}
		})
	}
}

// The focus of others is nothing to an element that never had it.
func TestPointerLockWithoutFocus(t *testing.T) {
	x := newLockApp(t)
	x.vb.Focus()
	x.lock()
	x.vb.Blur()
	x.vb.Focus()
	x.settle()
	if got := x.take(); strings.Contains(got, "a:false") || !x.va.PointerLocked() {
		t.Errorf("the lock ended: %q", got)
	}
}

// A press does not span the start nor the end of a lock.
func TestPointerLockPress(t *testing.T) {
	drags := 0
	x := newLockApp(t, On("dragstart", func(DragEvent) { drags++ }), On("dragend", func(DragEvent) { drags += 10 }),
		On("longpress", func(PointerEvent) { drags += 100 }))
	// It begins on another element.
	x.send(move(150, 50), down(150, 50))
	x.take()
	x.va.RequestPointerLock()
	x.settle()
	x.want(t, "a lock while b is pressed", "b:cancel a:true")
	x.send(up(150, 50))
	x.want(t, "the release", "a:up")
	x.va.ExitPointerLock()
	x.settle()
	x.take()

	// During a drag of its own element: the drag ends, the press goes on.
	x.send(move(50, 50), down(50, 50), moveHeld(70, 50))
	if drags != 1 {
		t.Fatalf("drags %d", drags)
	}
	x.va.RequestPointerLock()
	x.settle()
	if drags != 11 {
		t.Errorf("drags %d, want the end of the drag", drags)
	}
	x.take()
	x.send(moveHeld(90, 50), up(90, 50))
	x.want(t, "the release under the lock", "a:move(0,0)@70,50 a:up")

	// Under it nothing drags nor is held.
	x.send(down(0, 0))
	x.b.Advance(time.Second)
	x.b.Wake()
	x.settle()
	x.send(platform.PointerEvent{Action: platform.PointerMove, Buttons: 1, Motion: platform.Point{X: 50}}, up(0, 0))
	x.want(t, "a long press under the lock", "a:down a:move(50,0)@70,50 a:up a:click")
	if drags != 11 {
		t.Errorf("drags %d, want no more", drags)
	}

	// The window loses the focus with the button down.
	x.send(down(0, 0))
	a := x.va.element()
	if a.activeN == 0 {
		t.Error("not active while pressed")
	}
	x.take()
	x.w.SetFocused(false)
	x.settle()
	x.want(t, "focus lost mid-press", "a:cancel a:false")
	if a.activeN != 0 || x.tree().in.pressed() {
		t.Error("the press is left half-done")
	}
	x.send(up(70, 50))
	x.want(t, "the release after it", "a:up")
}

func TestPointerLockTitleBar(t *testing.T) {
	r := NewElementRef()
	x := newInput(t, div(Class("w-full h-full"), div(Class("h-[40px]"), WindowDrag(), AttachRef(r))), 300, 200)
	x.w.SetFocused(true)
	x.send(move(50, 10))
	if len(x.w.HitRegions()) == 0 {
		t.Fatal("no caption region")
	}
	r.RequestPointerLock()
	x.b.Drain(x.h)
	if n := len(x.w.HitRegions()); n != 0 || !r.PointerLocked() {
		t.Errorf("%d regions of the OS while locked", n)
	}
	r.ExitPointerLock()
	x.b.Drain(x.h)
	x.frame()
	if len(x.w.HitRegions()) == 0 {
		t.Error("the caption region is not back")
	}
}

// A modal window of the app takes the input of the one below, and its lock.
func TestPointerLockModalWindow(t *testing.T) {
	r := NewElementRef()
	var open Setter[bool]
	var got []bool
	x := newWinHarness(t, Options{Root: Component(func() Node {
		var modal bool
		modal, open = UseState(false)
		return div(Class("w-full h-full"), AttachRef(r), On("pointerlockchange", func(on bool) { got = append(got, on) }),
			If(modal, win(ChildWindowSpec{WindowSpec: WindowSpec{Title: "M"}, Modal: true, OnClose: func() {}, Root: div(Text("m"))})))
	})})
	x.windows()[0].SetFocused(true)
	x.drain()
	r.RequestPointerLock()
	x.drain()
	open.Set(true)
	x.drain()
	if !slices.Equal(got, []bool{true, false}) || x.windows()[0].PointerLocked() {
		t.Errorf("%v, want the lock and its end", got)
	}
	r.RequestPointerLock()
	x.drain()
	if !slices.Equal(got, []bool{true, false, false}) {
		t.Errorf("%v, want a refusal behind the modal window", got)
	}
}

// A window that closes tells the handlers of its content too.
func TestPointerLockWindowCloses(t *testing.T) {
	r := NewElementRef()
	var open Setter[bool]
	var got []bool
	x := newWinHarness(t, Options{Root: Component(func() Node {
		var on bool
		on, open = UseState(true)
		return div(If(on, win(ChildWindowSpec{WindowSpec: WindowSpec{Title: "Game"}, OnClose: func() {},
			Root: div(AttachRef(r), On("pointerlockchange", func(on bool) { got = append(got, on) }), Text("view"))})))
	})})
	x.child(0).SetFocused(true)
	x.drain()
	r.RequestPointerLock()
	x.drain()
	open.Set(false)
	x.drain()
	if !slices.Equal(got, []bool{true, false}) {
		t.Errorf("%v, want the lock and its end", got)
	}
}

func TestMovement(t *testing.T) {
	var got []string
	note := func(k string) func(e PointerEvent) {
		return func(e PointerEvent) { got = append(got, fmt.Sprintf("%s%g,%g", k, e.MovementX, e.MovementY)) }
	}
	x := newInput(t, div(Class("w-full h-full"), On("pointermove", note("m")), On("pointerdown", note("d")), On("pointerup", note("u"))), 300, 200)
	enter := ptr(platform.PointerEnter, 10, 10, platform.ButtonNone, 0)
	leave := ptr(platform.PointerLeave, 30, 10, platform.ButtonNone, 0)
	x.send(enter, move(15, 12), down(20, 12), moveHeld(21, 12), up(21, 12), leave, move(100, 100), move(101, 99))
	if want := "m0,0 m5,2 d0,0 m6,0 u0,0 m0,0 m1,-1"; strings.Join(got, " ") != want {
		t.Errorf("mouse: %q, want %q", strings.Join(got, " "), want)
	}
	got = nil
	touch := func(a platform.PointerAction, id platform.PointerID, px float32) platform.PointerEvent {
		e := platform.PointerEvent{Action: a, Kind: platform.PointerTouch, ID: id, Pos: platform.Point{X: px}, Buttons: 1}
		if a == platform.PointerDown {
			e.Button = platform.ButtonPrimary
		}
		return e
	}
	x.send(touch(platform.PointerDown, 1, 10), touch(platform.PointerDown, 2, 50), touch(platform.PointerMove, 1, 13), touch(platform.PointerMove, 2, 49))
	if want := "d0,0 d0,0 m3,0 m-1,0"; strings.Join(got, " ") != want {
		t.Errorf("two fingers: %q, want %q", strings.Join(got, " "), want)
	}
}

// The motion of a lock that ended is nobody's.
func TestPointerLockStaleMotion(t *testing.T) {
	x := newLockApp(t)
	x.lock()
	tr := x.tree()
	x.va.ExitPointerLock()
	x.settle()
	x.take()
	tr.HandlePointer(platform.PointerEvent{Action: platform.PointerMove, Pos: platform.Point{X: 50, Y: 50}, Motion: platform.Point{X: 9}})
	x.want(t, "a stale motion", "")
}
