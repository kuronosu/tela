package core

import (
	"context"
	"fmt"
	"math"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/kuronosu/tela/internal/gamepad"
	"github.com/kuronosu/tela/internal/gamepad/auto"
	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/platform"
)

// GameInput is the input of an element as state that a loop reads once a frame,
// from any goroutine (UseGameInput, ADR-404, ADR-407). The UI thread adds what
// happens, before the handlers of the event run, and Read takes it.
//
// For each device it keeps what is down, what the user pressed and what they let
// go. When the focus, the lock or the pad goes, all is up and nobody let it go.
type GameInput struct {
	// readers are the canvases whose draw function calls Read, as those of a
	// Value: they draw again when there is something new (tell).
	readers valueCore // UI thread, but for its el
	ui      uint64    // the UI thread's goroutine

	// UI thread.
	view *elemRef
	// focusing is the button of the press that runs now, on a view without the
	// focus: it counts if the press gives it the focus (gameFocus).
	focusing MouseButton

	host *Host // nil in a tree without windows

	// notch is the part of a notch of the wheel that Notches has not counted.
	notch float32

	// asked are the keys that the loop has asked for: they are the view's
	// (gameTakes).
	asked [len(keySet{})]atomic.Uint64

	mu   sync.Mutex
	next GameFrame // what the next Read returns, but for the pads
	news bool      // next is not what the last Read left
	// on: the view is mounted, in a window with the focus. The pads count.
	on   bool
	pads *gamepad.Reader // nil until a frame's first Pad
	gone bool            // unmounted

	// wake has a token when Wait has to look again.
	wake chan struct{}
	run  atomic.Pointer[goRun] // the UseGo goroutine in Wait
	// drawn: a canvas may be in readers. drawing: tellLater has queued draw.
	drawn, drawing atomic.Bool
}

// GameFrame is the mouse, the keyboard and the gamepads in a frame
// (tela.GameFrame).
type GameFrame struct {
	Mouse GameMouse
	Keys  GameKeys

	in   *GameInput // nil in a zero frame
	pads [gamepad.Max]gamepad.Pad
}

// GameMouse is the mouse of a view in a frame (tela.GameMouse).
type GameMouse struct {
	// X and Y are where the pointer is, in pixels from the top-left corner of the
	// view, as LocalX and LocalY of its events. They stay while the mouse is locked
	// and when the pointer leaves.
	X, Y float32
	// MovementX and MovementY are how far the mouse moved while it was locked, or
	// while a button pressed on the view was down.
	MovementX, MovementY float32
	// WheelX and WheelY are how far the wheel scrolled, in pixels, down and right
	// positive. Notches is WheelY in whole notches of 53 pixels; what is left of
	// one counts for the next.
	WheelX, WheelY float32
	Notches        int
	// Locked is whether the view has the mouse (RequestPointerLock). The click
	// that asks for it comes while Locked is still false, and is over when it is
	// true.
	Locked bool
	Used   bool // it moved, also when it only passed over the view, or a button is down

	down, pressed, released MouseButtons
}

// Down reports whether a button that was pressed on the view is down. A click
// that began and ended since the Read before counts for one frame.
func (m GameMouse) Down(b MouseButton) bool { return m.down.Has(b) }

// Pressed reports whether a button was pressed on the view since the Read before.
func (m GameMouse) Pressed(b MouseButton) bool { return m.pressed.Has(b) }

// Released reports whether the user let a button go since the Read before.
func (m GameMouse) Released(b MouseButton) bool { return m.released.Has(b) }

// GameKeys are the keys of a view in a frame (tela.GameKeys).
type GameKeys struct {
	Used bool // a key is down, or was let go

	in                      *GameInput
	down, pressed, released keySet
}

// Down reports whether a key is down. A tap that began and ended since the Read
// before counts for one frame.
func (k GameKeys) Down(code KeyCode) bool { return k.down.has(k.ask("Down", code)) }

// Pressed reports whether a key was pressed since the Read before. The repeats of
// a key that is held are not presses.
func (k GameKeys) Pressed(code KeyCode) bool { return k.pressed.has(k.ask("Pressed", code)) }

// Released reports whether the user let a key go since the Read before.
func (k GameKeys) Released(code KeyCode) bool { return k.released.has(k.ask("Released", code)) }

// Axis is two keys as a stick: -1 while the first is down, 1 while the second is,
// 0 with both or none.
func (k GameKeys) Axis(negative, positive KeyCode) float32 {
	return twoWays(k.down.has(k.ask("Axis", negative)), k.down.has(k.ask("Axis", positive)))
}

func twoWays(negative, positive bool) float32 {
	switch {
	case negative == positive:
		return 0
	case positive:
		return 1
	}
	return -1
}

// ask returns the platform's code of a name and notes that the loop reads it; a
// name that no key has panics in dev mode, and is CodeUnidentified, which no set
// has, otherwise.
func (k *GameKeys) ask(method string, code KeyCode) platform.KeyCode {
	c, ok := platform.ParseKeyCode(string(code))
	if !ok {
		if devNow() {
			panic(fmt.Sprintf("tela: GameKeys.%s(%q): no key has that code. Pass a KeyboardEvent.Code, the place of a key on a US keyboard, such as \"KeyW\", \"Digit1\", \"ArrowUp\", \"Space\" or \"ShiftLeft\" (the constants tela.CodeKeyW...)", method, string(code)))
		}
		return c
	}
	if k.in != nil {
		if w, bit := &k.in.asked[c/64], uint64(1)<<(c%64); w.Load()&bit == 0 {
			w.Or(bit)
		}
	}
	return c
}

// keySet is a set of identified platform.KeyCodes.
type keySet [(platform.NumKeyCodes + 63) / 64]uint64

func (s *keySet) add(c platform.KeyCode)     { s[c/64] |= 1 << (c % 64) }
func (s *keySet) remove(c platform.KeyCode)  { s[c/64] &^= 1 << (c % 64) }
func (s keySet) has(c platform.KeyCode) bool { return s[c/64]&(1<<(c%64)) != 0 }

func (s *keySet) addAll(o *keySet) {
	for i := range s {
		s[i] |= o[i]
	}
}

// Pad returns gamepad i, from 0. Without one it is at rest, and Rumble does
// nothing. The first call in the app opens the gamepads of the system. The frames
// after the view's first call have them.
func (f GameFrame) Pad(i int) Gamepad {
	if f.in == nil {
		return Gamepad{}
	}
	pads := f.in.openPads()
	if pads == nil || i < 0 || i >= len(f.pads) {
		return Gamepad{}
	}
	p := f.pads[i]
	return Gamepad{
		Connected: p.Connected, Name: p.Name,
		LeftX: p.State.LeftX, LeftY: p.State.LeftY, RightX: p.State.RightX, RightY: p.State.RightY,
		LeftTrigger: p.State.LeftTrigger, RightTrigger: p.State.RightTrigger,
		Used: p.State != gamepad.State{} || p.Pressed|p.Released != 0,
		pads: pads, pad: p,
	}
}

// Gamepad is a gamepad in a frame (tela.Gamepad).
type Gamepad struct {
	Connected bool
	Name      string // for the user
	// The sticks go from -1 to 1, right and down positive as the mouse, and are 0
	// at rest: the dead zone is applied.
	LeftX, LeftY, RightX, RightY float32
	// The triggers go from 0 to 1.
	LeftTrigger, RightTrigger float32
	Used                      bool // a stick, a trigger or a button is not at rest, or was let go

	pads *gamepad.Reader
	pad  gamepad.Pad
}

// GamepadButton is a button of a gamepad by its place (tela.GamepadButton).
type GamepadButton string

// Down reports whether a button is down. A tap that began and ended since the
// Read before counts for one frame.
func (p Gamepad) Down(b GamepadButton) bool { return p.down(padButton("Down", b)) }

func (p *Gamepad) down(b gamepad.Button) bool { return (p.pad.State.Buttons | p.pad.Pressed).Has(b) }

// Pressed reports whether a button was pressed since the Read before.
func (p Gamepad) Pressed(b GamepadButton) bool { return p.pad.Pressed.Has(padButton("Pressed", b)) }

// Released reports whether the user let a button go since the Read before.
func (p Gamepad) Released(b GamepadButton) bool { return p.pad.Released.Has(padButton("Released", b)) }

// Axis is two buttons as a stick, as GameKeys.Axis: Axis("DPadLeft", "DPadRight").
func (p Gamepad) Axis(negative, positive GamepadButton) float32 {
	return twoWays(p.down(padButton("Axis", negative)), p.down(padButton("Axis", positive)))
}

// Rumble runs the motors at low (the heavy one) and high (the light one), from 0
// to 1, for d, at most 5 seconds. Another call replaces it, and it ends when the
// window loses the focus.
func (p Gamepad) Rumble(low, high float32, d time.Duration) {
	if p.pads != nil {
		p.pads.Rumble(p.pad, low, high, d)
	}
}

// padButton is GameKeys.ask's twin.
func padButton(method string, name GamepadButton) gamepad.Button {
	b, ok := gamepad.ParseButton(string(name))
	if !ok && devNow() {
		panic(fmt.Sprintf("tela: Gamepad.%s(%q): no button has that name. Buttons are named by their place, not by their letter: \"South\" (A on an Xbox gamepad, the cross on a PlayStation's), \"East\", \"West\", \"North\", \"LeftShoulder\", \"RightTrigger\", \"DPadUp\", \"LeftStickUp\", \"Start\" (the constants tela.GamepadSouth...)", method, string(name)))
	}
	return b
}

// openPads returns the reader of the pads, nil in a tree without windows. The
// drivers are linked into an app that calls Pad, and into no other: nothing else
// may refer to package auto.
func (g *GameInput) openPads() *gamepad.Reader {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.pads == nil && g.host != nil && !g.gone {
		g.pads = g.host.gamepads(auto.Open).NewReader(g.tellLater)
		g.pads.SetOn(g.on)
		g.pads.Start()
	}
	return g.pads
}

// gamepads returns the pads of the app, which open tells about. Safe from any
// goroutine.
func (h *Host) gamepads(open func(gamepad.Sink) gamepad.Driver) *gamepad.Pads {
	h.padsMu.Lock()
	defer h.padsMu.Unlock()
	if h.pads == nil {
		h.pads = gamepad.New(open)
	}
	return h.pads
}

// closePads waits until the motors of the pads have stopped, which on some systems
// go on without the process: their driver has a goroutine of its own. The trees
// have unmounted, so nobody reads the pads. A driver that hangs does not hold the
// exit.
func (h *Host) closePads() {
	h.padsMu.Lock()
	defer h.padsMu.Unlock()
	if h.pads != nil {
		h.pads.WaitClosed(200 * time.Millisecond)
	}
}

// Read returns what happened since the Read before, and forgets it. The draw
// function of a Canvas that calls it runs again when there is something new. What
// is down for this frame alone, a tap that is over, is up in the next one, which
// is new too; that something was pressed, was let go or moved asks for no other.
func (g *GameInput) Read() GameFrame {
	if tk := g.readers.el.tree.trk; tk.trackDepth.Load() > 0 {
		g.drawn.Store(true)
		tk.recordRead(&g.readers)
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	f := g.next
	m, k := &f.Mouse, &f.Keys
	g.next = GameFrame{
		Mouse: GameMouse{X: m.X, Y: m.Y, Locked: m.Locked, down: m.down},
		Keys:  GameKeys{down: k.down},
	}
	f.in, k.in = g, g
	m.down |= m.pressed
	m.Used = m.Used || m.down|m.released != 0
	k.down.addAll(&k.pressed)
	g.news = m.down != g.next.Mouse.down || k.down != g.next.Keys.down
	if g.news {
		g.tellLater()
	}
	k.Used = k.down != keySet{} || k.released != keySet{}
	if g.pads != nil {
		f.pads = g.pads.Read()
	}
	return f
}

// Wait blocks until there is something new to read, which it leaves there: of the
// mouse, of the keys or, once the loop has asked for one, of a gamepad. What stays
// as it is, a key that is held or a stick that is pushed, is not new. It returns
// the error of ctx once ctx is done, and context.Canceled when the component
// unmounts. It panics on the UI thread, where the input arrives.
func (g *GameInput) Wait(ctx context.Context) error {
	if goid() == g.ui {
		panic("tela: GameInput.Wait called on the UI thread, where the input that it waits for arrives. Call it on a goroutine, such as tela.UseGo(func(ctx context.Context) { for in.Wait(ctx) == nil { f := in.Read(); step(f) } }, tela.Once); a Canvas whose draw function calls Read is drawn again by itself")
	}
	r, _ := ctx.Value(goRunKey{}).(*goRun)
	if r != nil && r.g != goid() {
		r = nil
	}
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		if r != nil { // before the look, so that tell undoes it
			r.parked.Store(true)
			g.run.Store(r)
		}
		fresh, gone := g.fresh()
		if !fresh && !gone {
			select {
			case <-g.wake:
			case <-ctx.Done():
			}
		}
		if r != nil {
			g.run.Store(nil)
			r.parked.Store(false)
		}
		switch {
		case gone:
			return context.Canceled
		case fresh:
			return nil
		}
	}
}

func (g *GameInput) fresh() (fresh, gone bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.news || g.pads != nil && g.pads.Fresh(), g.gone
}

// signal lets Wait look again. Any goroutine.
func (g *GameInput) signal() {
	if r := g.run.Load(); r != nil {
		r.parked.Store(false)
	}
	select {
	case g.wake <- struct{}{}:
	default:
	}
}

// tell says that there is something new to read. UI thread.
func (g *GameInput) tell() {
	g.signal()
	if g.drawn.Load() {
		g.draw()
	}
}

// draw draws the canvases that read g again.
func (g *GameInput) draw() {
	g.drawing.Store(false)
	any := false
	for _, s := range g.readers.subs {
		if s.obs.kind == obsCanvas {
			any = true
			s.obs.box.med.cnv.valueChanged()
		}
	}
	g.drawn.Store(any)
}

// tellLater is tell for any goroutine, with the lock of g or of the pads held.
func (g *GameInput) tellLater() {
	g.signal()
	if g.drawn.Load() && g.drawing.CompareAndSwap(false, true) {
		g.readers.el.tree.enqueue(update{post: g.draw})
	}
}

// UseGameInput returns the GameInput of this hook slot, the same on every
// build, for the element that view is attached to.
func UseGameInput(view ElementRef) *GameInput {
	if view.r == nil {
		panic("tela: UseGameInput(zero ElementRef): pass the ElementRef returned by tela.UseElementRef and attach it with h.Ref to the element")
	}
	el, i := nextSlot(hookGameInput)
	if g, ok := existingSlot[*GameInput](el, i, "UseGameInput"); ok {
		g.view = view.r
		return g
	}
	g := &GameInput{view: view.r, ui: goid(), wake: make(chan struct{}, 1)}
	g.readers.el = el
	if v := el.tree.wv; v != nil {
		g.host = v.host
	}
	el.hooks = append(el.hooks, g)
	el.tree.games = append(el.tree.games, g)
	return g
}

// unmount lets everything go: the component of g unmounted. Nothing happens to
// it from now on.
func (g *GameInput) unmount(t *Tree) {
	t.games = slices.DeleteFunc(t.games, func(x *GameInput) bool { return x == g })
	g.readers.dropSubs()
	g.mu.Lock()
	g.next.Keys.down, g.next.Mouse.down, g.next.Mouse.Locked = keySet{}, 0, false
	g.gone = true
	if g.pads != nil {
		g.pads.Close()
	}
	g.mu.Unlock()
	g.signal()
}

// notches adds a scroll of d to Notches. What is left of a notch, of a touchpad or
// of a wheel of high resolution, waits for more of the same direction.
func (g *GameInput) notches(d float32) {
	if d*g.notch < 0 {
		g.notch = 0
	}
	g.notch += d
	// A little less than a notch is one whose parts were rounded.
	n := math.Trunc(float64(g.notch)/wheelNotch + math.Copysign(1e-3, float64(g.notch)))
	g.notch -= float32(n * wheelNotch)
	g.next.Mouse.Notches += int(n)
}

// gameFocused reports whether view, or something inside it, has the keyboard.
func (t *Tree) gameFocused(view *Element) bool {
	return view != nil && t.foc.window && t.foc.el != nil && isInside(t.foc.el, view)
}

// gameKey gives a key event to the views with the keyboard. A release counts
// for all of them, so no key stays down.
func (t *Tree) gameKey(e platform.KeyEvent) {
	if len(t.games) == 0 || !e.Code.Identified() || e.Repeat {
		return
	}
	for _, g := range t.games {
		press := e.Action == platform.KeyPress
		if press && !t.gameFocused(g.element()) {
			continue
		}
		g.mu.Lock()
		k := &g.next.Keys
		was := k.down.has(e.Code)
		switch {
		case press:
			k.down.add(e.Code)
			k.pressed.add(e.Code)
		case was:
			k.down.remove(e.Code)
			if !e.Synthetic { // else the window lost the focus
				k.released.add(e.Code)
			}
		}
		g.news = g.news || press || was
		g.mu.Unlock()
		if press || was {
			g.tell()
		}
	}
}

// element returns the element of the view, or nil while it is not mounted.
func (g *GameInput) element() *Element { return ElementRef{g.view}.element() }

func (g *GameInput) asks(c platform.KeyCode) bool {
	return g.asked[c/64].Load()&(1<<(c%64)) != 0
}

// gameTakes reports whether the default action of a keydown on target does not
// run, since the loop of target asks for the key. With Ctrl, Alt or Meta it is a
// shortcut, which is not the loop's.
func (t *Tree) gameTakes(target *Element, c platform.KeyCode, e KeyboardEvent) bool {
	if e.Ctrl || e.Alt || e.Meta || target != t.foc.el || !c.Identified() {
		return false
	}
	return slices.ContainsFunc(t.games, func(g *GameInput) bool {
		return g.element() == target && g.asks(c)
	})
}

// gameLocked reports whether the mouse is locked and its events are of view.
func (t *Tree) gameLocked(view *Element) bool {
	el := t.lock.el
	return t.lock.on && view != nil && (isInside(el, view) || isInside(view, el))
}

// gameFocus follows a change of the focus, of the window's too, or of what is
// mounted: the keys and the buttons of the views without the keyboard go up, but
// for the buttons of one with the lock.
func (t *Tree) gameFocus() {
	for _, g := range t.games {
		view := g.element()
		focused := t.gameFocused(view)
		if focused && g.focusing != MouseButtonNone {
			g.press(g.focusing)
			g.focusing = MouseButtonNone
		}
		news := false
		g.mu.Lock()
		if !focused {
			news = g.next.Keys.down != keySet{}
			g.next.Keys.down = keySet{}
			if !t.gameLocked(view) {
				news = news || g.next.Mouse.down != 0
				g.next.Mouse.down, g.notch = 0, 0
			}
			g.news = g.news || news
		}
		if on := view != nil && t.foc.window; on != g.on {
			g.on = on
			if g.pads != nil {
				g.pads.SetOn(on)
			}
		}
		g.mu.Unlock()
		if news {
			g.tell()
		}
	}
}

func (g *GameInput) press(b MouseButton) {
	g.mu.Lock()
	g.next.Mouse.down |= 1 << (b - 1)
	g.next.Mouse.pressed |= 1 << (b - 1)
	g.news = true
	g.mu.Unlock()
	g.tell()
}

// gamePress gives a press of the mouse on target to the views it counts for:
// those with the focus or the lock and, when the press gives it to them, those
// around target.
func (t *Tree) gamePress(target *Element, b MouseButton) {
	if b == MouseButtonNone || target == nil {
		return
	}
	for _, g := range t.games {
		view := g.element()
		switch in := view != nil && isInside(target, view); {
		case t.gameLocked(view) || in && t.gameFocused(view):
			g.press(b)
		case in:
			g.focusing = b
		}
	}
}

// gamePressed ends the press that gamePress began, after its defaults.
func (t *Tree) gamePressed() {
	for _, g := range t.games {
		g.focusing = MouseButtonNone
	}
}

// gameHeld follows an event of the mouse: the buttons that it still holds, for
// every view, whether the user let the others go, and how far it moved.
func (t *Tree) gameHeld(held platform.Buttons, user bool, motion gfx.Point) {
	for _, g := range t.games {
		g.mu.Lock()
		m := &g.next.Mouse
		up := m.down &^ MouseButtons(held)
		m.down &^= up
		if user {
			m.released |= up
		}
		news := up != 0
		if motion != (gfx.Point{}) && (m.Locked || m.down != 0) {
			m.MovementX += motion.X
			m.MovementY += motion.Y
			m.Used, news = true, true
		}
		g.news = g.news || news
		g.mu.Unlock()
		if news {
			g.tell()
		}
	}
}

// gamePoint tells the views under the mouse, which is at p over target, and those
// that it drags, where it is.
func (t *Tree) gamePoint(target *Element, p gfx.Point) {
	for _, g := range t.games {
		view := g.element()
		if view == nil {
			continue
		}
		g.mu.Lock()
		m := &g.next.Mouse
		drags := m.down != 0
		g.mu.Unlock()
		if !drags && (target == nil || !isInside(target, view)) {
			continue
		}
		at := t.eventPoint(view, p)
		g.mu.Lock()
		news := at != gfx.Point{X: m.X, Y: m.Y}
		if news {
			m.X, m.Y, m.Used, g.news = at.X, at.Y, true, true
		}
		g.mu.Unlock()
		if news {
			g.tell()
		}
	}
}

// gameLock follows the start and the end of a lock. The buttons are up at both; at
// a start, the motion and the clicks that nobody has read are forgotten: they are
// of the click that asked for it.
func (t *Tree) gameLock() {
	for _, g := range t.games {
		locked := t.gameLocked(g.element())
		g.mu.Lock()
		m := &g.next.Mouse
		change := m.Locked != locked
		if change {
			m.Locked, m.down, g.news = locked, 0, true
			if locked {
				m.MovementX, m.MovementY, m.pressed, m.released = 0, 0, 0, 0
			}
		}
		g.mu.Unlock()
		if change {
			g.tell()
		}
	}
}

// gameWheel gives a scroll of d, whose event goes to target, to the views it
// counts for.
func (t *Tree) gameWheel(target *Element, d gfx.Point) {
	for _, g := range t.games {
		view := g.element()
		if t.gameLocked(view) || !t.lock.on && t.gameFocused(view) && isInside(target, view) {
			g.mu.Lock()
			g.next.Mouse.WheelX += d.X
			g.next.Mouse.WheelY += d.Y
			g.notches(d.Y)
			g.next.Mouse.Used, g.news = true, true
			g.mu.Unlock()
			g.tell()
		}
	}
}
