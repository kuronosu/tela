package core

import (
	"fmt"
	"slices"
	"sync"

	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/platform"
)

// GameInput is the input of an element as state that a loop reads once a frame,
// from any goroutine (UseGameInput, ADR-404). The UI thread adds what happens;
// Read takes it.
type GameInput struct {
	view *elemRef // UI thread

	mu   sync.Mutex
	next GameFrame // what the next Read returns
}

// GameFrame is what GameInput.Read returns: what happened to the input of a
// view since the Read before, and the keys that are down now.
type GameFrame struct {
	// MouseX and MouseY are how far the mouse moved, the sum of the MovementX
	// and MovementY of its events.
	MouseX, MouseY float32
	// WheelX and WheelY are how far the wheel or the touchpad scrolled, the sum
	// of the DeltaX and DeltaY of its WheelEvents.
	WheelX, WheelY float32

	down, pressed keySet
}

// keySet is a set of identified platform.KeyCodes.
type keySet [(platform.NumKeyCodes + 63) / 64]uint64

func (s *keySet) add(c platform.KeyCode)     { s[c/64] |= 1 << (c % 64) }
func (s *keySet) remove(c platform.KeyCode)  { s[c/64] &^= 1 << (c % 64) }
func (s keySet) has(c platform.KeyCode) bool { return s[c/64]&(1<<(c%64)) != 0 }

// Down reports whether the physical key code is down now. The values are those
// of KeyboardEvent.Code: "KeyW", "ArrowUp", "Space", "ShiftLeft".
func (f GameFrame) Down(code CodeValue) bool { return f.down.has(gameCode("Down", code)) }

// Pressed reports whether the physical key code went down since the Read
// before, even if it is up again by now. The repeats of a key that is held are
// not presses.
func (f GameFrame) Pressed(code CodeValue) bool { return f.pressed.has(gameCode("Pressed", code)) }

// gameCode returns the platform's code of a name; one that no key has panics
// in dev mode, and is CodeUnidentified, which no set has, otherwise.
func gameCode(method string, code CodeValue) platform.KeyCode {
	c, ok := platform.ParseKeyCode(string(code))
	if !ok && devNow() {
		panic(fmt.Sprintf("tela: GameFrame.%s(%q): no key has that code. Pass a KeyboardEvent.Code, the place of a key on a US keyboard, such as \"KeyW\", \"Digit1\", \"ArrowUp\", \"Space\" or \"ShiftLeft\" (the constants tela.CodeKeyW...)", method, string(code)))
	}
	return c
}

// Read returns what happened since the Read before, and forgets it.
func (g *GameInput) Read() GameFrame {
	g.mu.Lock()
	defer g.mu.Unlock()
	f := g.next
	g.next = GameFrame{down: f.down}
	return f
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
	g := &GameInput{view: view.r}
	el.hooks = append(el.hooks, g)
	el.tree.games = append(el.tree.games, g)
	return g
}

// unmount forgets g: its component unmounted. A Read returns nothing from now
// on.
func (g *GameInput) unmount(t *Tree) {
	t.games = slices.DeleteFunc(t.games, func(x *GameInput) bool { return x == g })
	g.mu.Lock()
	g.next = GameFrame{}
	g.mu.Unlock()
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
		if press && !t.gameFocused(ElementRef{g.view}.element()) {
			continue
		}
		g.mu.Lock()
		if press {
			g.next.down.add(e.Code)
			g.next.pressed.add(e.Code)
		} else {
			g.next.down.remove(e.Code)
		}
		g.mu.Unlock()
	}
}

// gameFocus lifts the keys of the views without the keyboard, after a change
// of the focus.
func (t *Tree) gameFocus() {
	for _, g := range t.games {
		if !t.gameFocused(ElementRef{g.view}.element()) {
			g.mu.Lock()
			g.next.down = keySet{}
			g.mu.Unlock()
		}
	}
}

// gameMouse gives a motion of the mouse, or of its wheel, whose event goes to
// target, to the views it counts for.
func (t *Tree) gameMouse(target *Element, move, wheel gfx.Point) {
	for _, g := range t.games {
		view := ElementRef{g.view}.element()
		if view == nil || target == nil {
			continue
		}
		in := isInside(target, view)
		if t.lock.on {
			in = in || isInside(view, target)
		} else {
			in = in && t.gameFocused(view)
		}
		if !in {
			continue
		}
		g.mu.Lock()
		f := &g.next
		f.MouseX += move.X
		f.MouseY += move.Y
		f.WheelX += wheel.X
		f.WheelY += wheel.Y
		g.mu.Unlock()
	}
}
