package core

import (
	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/style"
)

// Keyboard input (ARCHITECTURE section 14): platform key events become
// DOM keydown and keyup events dispatched to the focused element, with the
// default actions of the UI Events and HTML specifications.
//
// # Targets
//
// A key event targets the focused element (focus.go) and bubbles to the
// root through its primitive ancestors, like pointer events. With nothing
// focused it targets the outermost element of the content (the first one
// when the root is a fragment), as the DOM targets the body, so handlers
// on an app's outer element see the keys typed while nothing has focus.
//
// A press is a keydown (a repeat is a keydown with Repeat); a release is a
// keyup, synthetic ones included (the backend releases held keys when the
// window loses focus; their keyup runs no default action). After each
// event the queued updates are applied and the build phase runs, as after
// discrete pointer events, before the default action.
//
// # Default actions
//
// They run after the event's dispatch unless a handler called
// PreventDefault:
//
//   - keydown in a focused text field runs its key binding (typing,
//     editing, moving the caret, Enter: fieldkeys.go) first; the keys it
//     handles run no other default action;
//   - keydown Tab without Ctrl, Alt or Meta moves the focus to the next
//     element of the sequential focus order (Shift+Tab: the previous one),
//     wrapping around inside the window, or inside the focus scope that
//     contains it (focus.go);
//   - keydown Enter on a focused Button clicks it (repeats click again);
//   - keydown Space on a focused Button makes it active and its keyup
//     clicks it, unless the focus moved meanwhile, the keyup was prevented
//     or synthetic (HTML's activation behavior: Enter on keydown, Space on
//     keyup);
//   - keydown of the arrows, Page Up, Page Down, Home, End (without Ctrl,
//     Alt or Meta; Home and End also with Ctrl) and Space or Shift+Space
//     on a target that is not a Button scroll the focused scroll
//     container or the nearest one around the focus (scroll.go);
//   - with the focus outside text fields, Ctrl+C and Ctrl+Insert
//     (Command+C under the Mac flavor) copy the selection of static
//     text, Ctrl+A (Command+A) selects all of it, and the ContextMenu key
//     and Shift+F10 fire OnContextMenu at the selection when it has the
//     focus (textsel.go).
//
// A click from the keyboard is an OnClick with ClickCount 0 (the DOM's
// detail), the primary button and the key's modifiers, at the center of
// the button's border box.
//
// # focus-visible
//
// A keydown of a key that is not a modifier, without Ctrl, Alt or Meta,
// counts as keyboard interaction for the focus-visible heuristic: an
// element focused by the mouse starts matching focus-visible: when such a
// key is pressed (focus.go).

// KeyValue is a logical key (tela.KeyName): a W3C UI Events KeyboardEvent
// "key" value, what a browser reports as KeyboardEvent.key: a named key
// ("Enter", "Escape", "ArrowLeft", "Shift") or the character the key
// produces with the active layout and modifiers except Ctrl ("a", "A",
// "é", and " " for the space bar). Package tela declares a constant for
// every named key.
type KeyValue string

// KeyCode is a physical key (tela.KeyCode): a W3C UI Events KeyboardEvent
// "code" value, what a browser reports as KeyboardEvent.code: the
// position on the keyboard, independent of the layout ("KeyA" is the key
// labeled A on a US keyboard, which types "q" on AZERTY), "Unidentified"
// for a key with no W3C name. Package tela declares a constant for every
// code.
type KeyCode string

// KeyLocation tells apart keys with the same meaning: the left and right
// modifiers, the numeric keypad (the DOM's KeyboardEvent.location).
type KeyLocation uint8

// The key locations, with the DOM's values.
const (
	// KeyLocationStandard is every key not listed below.
	KeyLocationStandard KeyLocation = iota
	// KeyLocationLeft is the left Shift, Control, Alt or Meta key.
	KeyLocationLeft
	// KeyLocationRight is the right Shift, Control, Alt (AltGr) or Meta key.
	KeyLocationRight
	// KeyLocationNumpad is a key of the numeric keypad.
	KeyLocationNumpad
)

// String returns "standard", "left", "right" or "numpad".
func (l KeyLocation) String() string { return platform.KeyLocation(l).String() }

// KeyboardEvent is passed to OnKeyDown and OnKeyUp (the DOM's
// KeyboardEvent). Text input does not go through it: text fields insert
// the text of the keys whose keydown no handler prevented (fieldkeys.go).
type KeyboardEvent struct {
	// Key is the logical key: "Enter", "Escape", "a", "A", " "... It
	// reflects Shift, AltGr and the lock keys, but not Ctrl: Ctrl+S has
	// Key "s" (Ctrl+Shift+S: "S").
	Key KeyValue
	// Code is the physical key ("KeyS", "Enter", "ShiftLeft"), the same
	// whatever the layout and modifiers.
	Code KeyCode
	// Location tells left and right modifiers and the numeric keypad
	// apart.
	Location KeyLocation
	// Repeat marks a keydown generated by key repeat while the key is
	// held.
	Repeat bool
	// Modifier keys held after the event (the DOM's rule: the keydown of
	// Shift has Shift set, its keyup does not); Meta is the Windows,
	// Command or Super key.
	Shift, Ctrl, Alt, Meta bool

	st *eventState
}

// StopPropagation stops the event from bubbling to the ancestors of the
// element whose handler runs. The other handlers of that element still
// run.
func (e KeyboardEvent) StopPropagation() { e.st.stop() }

// PreventDefault cancels the default action of the key: the focus move of
// Tab, the click of Enter or Space on a button.
func (e KeyboardEvent) PreventDefault() { e.st.prevent() }

// DefaultPrevented reports whether a handler called PreventDefault.
func (e KeyboardEvent) DefaultPrevented() bool { return e.st.defaultPrevented() }

// CmdOrCtrl reports whether the primary modifier of shortcuts is held:
// Meta (Command) under the Mac flavor, Ctrl under the others, so
// e.CmdOrCtrl() && e.Key == "s" is Command+S on a Mac and Ctrl+S
// elsewhere. The flavor is the one of the app that dispatched the event:
// the OS's, or another platform's in a test (telatest.PlatformKeys;
// Config.Flavor in this package); an event built by hand follows the OS.
// It tests only that modifier, like React Aria's isCtrlKeyPressed and
// Playwright's ControlOrMeta, and is named after Electron's CmdOrCtrl
// accelerator modifier.
func (e KeyboardEvent) CmdOrCtrl() bool { return cmdOrCtrl(e.st, e.Ctrl, e.Meta) }

// FocusEvent is passed to OnFocus and OnBlur. Like React's onFocus and
// onBlur (the DOM's focusin and focusout), focus events bubble: an
// element's OnFocus also runs when one of its descendants gains focus.
type FocusEvent struct {
	st *eventState
	// related is the element the focus left (a focus) or goes to (a
	// blur): the DOM's relatedTarget, nil when there is none (the window
	// gaining or losing the focus, a blur to nothing).
	related *Element
	// nowhere is set on a focus that came from no element of the window
	// while it had the keyboard: nothing was focused (a blur to nothing
	// before, or no focus yet). Not on the window gaining the focus, nor
	// on a focus given back after the focused element unmounted (a
	// scope's restoration, the recovery of a lost focus).
	nowhere bool
}

// FocusFromNowhere reports whether the focus event e is a focus that came
// from no element: nothing in the active window had the focus (a blur to
// nothing, or none yet). The window gaining the focus back and the focus
// a scope gives back after its focused element unmounted do not count.
// For package aria (a menu bar forgets where the focus came from, ADR-260);
// it is not exposed by tela.
func FocusFromNowhere(e FocusEvent) bool { return e.nowhere }

// RelatedTarget returns the element on the other side of a focus change
// (the DOM's FocusEvent.relatedTarget): for a focus, the element that lost
// the focus, for a blur the one that takes it, as the stable ref of
// WindowHandle.ActiveElement. False when there is none: the window
// gaining or losing the focus, a blur to nothing, a focus from nothing.
// For package aria (a menu bar remembers where the focus came from); it
// is not exposed by tela.
func RelatedTarget(e FocusEvent) (ElementRef, bool) {
	if el := e.related; el != nil && el.mounted {
		return refOf(el), true
	}
	return ElementRef{}, false
}

// StopPropagation stops the event from bubbling to the ancestors.
func (e FocusEvent) StopPropagation() { e.st.stop() }

// PreventDefault marks the event; focus events have no default action to
// cancel (the focus has already moved).
func (e FocusEvent) PreventDefault() { e.st.prevent() }

// DefaultPrevented reports whether a handler called PreventDefault.
func (e FocusEvent) DefaultPrevented() bool { return e.st.defaultPrevented() }

// HandleKey dispatches a platform key event (see the comment at the top of
// keyboard.go). Call it on the UI thread.
func (t *Tree) HandleKey(e platform.KeyEvent) {
	if t.root == nil {
		return
	}
	t.inputUsed = false
	if t.ins != nil && t.pickKey(e) {
		t.inputUsed = true
		return // pick mode took it (instrument_pick.go)
	}
	if t.lockKey(e) {
		t.inputUsed = true
		return // the Escape that releases the mouse (pointerlock.go)
	}
	t.fixFocus()
	if e.Action == platform.KeyPress {
		t.touchOff()
		// A focus lost inside a containing scope by a commit whose frame
		// has not run yet comes back first, so the key reaches the scope
		// (Escape closes the dialog). Not before a keyup: the keydown that
		// unmounted the element (Enter on it) leaves its layout effects
		// the chance to focus in the frame.
		t.lostWork()
		// What the unmount left unfocused is nothing now: a Tab from
		// here comes from nowhere (FocusFromNowhere).
		t.foc.gone = false
	}
	ke := KeyboardEvent{
		Key: KeyValue(e.Key), Code: KeyCode(e.Code.String()),
		Location: KeyLocation(e.Location), Repeat: e.Repeat,
	}
	ke.Shift, ke.Ctrl, ke.Alt, ke.Meta = modifiers(e.Mods)
	target := t.keyTarget()
	t.scr.now = max(t.scr.now, e.Time)
	t.gameKey(e)
	if e.Action == platform.KeyPress {
		t.noteKey(e)
		var st *eventState
		link := t.enterLink(target, ke)
		if link != nil {
			st = &eventState{tab: link}
		}
		st = dispatchWith(t, evKeyDown, target, ke, true, true, st)
		t.flushDiscrete()
		if t.gameTakes(target, e.Code, ke) {
			st.prevent()
		}
		t.inputUsed = st.defaultPrevented()
		if t.menuKeyDown(ke, st) {
			t.inputUsed = true
			return // F10 moved to the menu bar (menubarkeys.go)
		}
		if !st.defaultPrevented() {
			if link != nil {
				t.inputUsed = true
				t.openTab(link, e.Mods) // newtab.go
				return
			}
			if ke.Key == KeyValue(platform.KeyEscape) && !ke.Repeat && t.escapeOverlay(ke, st) {
				t.inputUsed = true
				return // dismissed the top overlay (overlay.go)
			}
			if t.keyDownDefault(target, ke, e.Text) {
				t.inputUsed = true
			} else if !st.isStopped() && t.unhandledKey(ke) { // windowdefault.go
				t.inputUsed = true
			}
		}
		return
	}
	st := fire(t, evKeyUp, target, ke, true)
	t.flushDiscrete()
	if !e.Synthetic {
		t.menuKeyUp(ke, st)
	} else {
		t.loneAlt = false
	}
	t.keyUpDefault(target, ke, e.Synthetic || st.defaultPrevented())
}

// keyTarget returns the element key events target: the focused element,
// else the outermost primitive of the content, else the root.
func (t *Tree) keyTarget() *Element {
	if el := t.foc.el; el != nil && el.mounted {
		return el
	}
	var first *Element
	eachPrimitiveChild(t.root, func(c *Element) bool {
		first = c
		return false
	})
	if first != nil {
		return first
	}
	return t.root
}

// isModifierKey reports the modifier keys, which do not count as keyboard
// interaction (Chromium's IsDomKeyForModifier).
func isModifierKey(k platform.Key) bool {
	switch k {
	case platform.KeyAlt, platform.KeyAltGraph, platform.KeyCapsLock, platform.KeyControl, platform.KeyFn,
		platform.KeyFnLock, platform.KeyMeta, platform.KeyNumLock, platform.KeyScrollLock, platform.KeyShift,
		platform.KeySymbol, platform.KeySymbolLock, platform.KeyHyper, platform.KeySuper:
		return true
	}
	return false
}

// noteKey records a keydown for the focus-visible heuristic.
func (t *Tree) noteKey(e platform.KeyEvent) {
	if !isModifierKey(e.Key) {
		t.foc.byKey = true
	}
	if isModifierKey(e.Key) || e.Mods&(platform.ModCtrl|platform.ModAlt|platform.ModSuper) != 0 {
		return
	}
	t.foc.hadKey = true
	t.updateVisible()
}

// isButton reports whether el is a Button primitive.
func isButton(el *Element) bool {
	return el != nil && el.kind == elemPrimitive && el.box.kind == style.KindButton
}

// keyDownDefault runs the default actions of keydown e at target, and
// reports whether a text field or the static selection took the key (what
// the window's unhandled-key listeners leave alone, windowdefault.go).
func (t *Tree) keyDownDefault(target *Element, e KeyboardEvent, txt string) bool {
	if f := t.focusedField(); f != nil && f.el == target && t.fieldKey(f, e, txt) {
		return true
	}
	if t.focusedField() == nil {
		// The selection of static text (textsel.go): copy, select all,
		// and the context menu keys at the selection.
		if t.selKey(e) || isMenuKey(e) && !e.Repeat && t.selContextMenu(e) {
			return true
		}
	}
	switch e.Key {
	case KeyValue(platform.KeyTab):
		if !e.Ctrl && !e.Alt && !e.Meta {
			t.moveFocus(e.Shift)
		}
	case KeyValue(platform.KeyEnter):
		if el := t.foc.el; el == target && isButton(el) && t.focusable(el) {
			t.inputUsed = true
			t.keyClick(el, e)
		}
	case " ":
		if isButton(target) {
			t.inputUsed = true
			if el := t.foc.el; !e.Repeat && el == target && t.foc.space == nil && t.focusable(el) {
				t.foc.space = el
				el.activeN++
				t.setState(el, style.StateActive, true)
			}
			return false
		}
		if !e.Ctrl && !e.Alt && !e.Meta {
			dir := float32(1)
			if e.Shift {
				dir = -1
			}
			t.keyScroll(keyPage, 1, dir)
		}
	default:
		t.keyScrollDefault(e)
	}
	return false
}

// keyScrollDefault runs the scrolling default actions of the arrows,
// Page Up, Page Down, Home and End (scroll.go).
func (t *Tree) keyScrollDefault(e KeyboardEvent) {
	if e.Alt || e.Meta {
		return
	}
	switch e.Key {
	case KeyValue(platform.KeyHome), KeyValue(platform.KeyEnd):
		dir := float32(-1)
		if e.Key == KeyValue(platform.KeyEnd) {
			dir = 1
		}
		t.keyScroll(keyEdge, 1, dir)
		return
	}
	if e.Ctrl {
		return
	}
	switch e.Key {
	case KeyValue(platform.KeyArrowUp):
		t.keyScroll(keyLine, 1, -1)
	case KeyValue(platform.KeyArrowDown):
		t.keyScroll(keyLine, 1, 1)
	case KeyValue(platform.KeyArrowLeft):
		t.keyScroll(keyLine, 0, -1)
	case KeyValue(platform.KeyArrowRight):
		t.keyScroll(keyLine, 0, 1)
	case KeyValue(platform.KeyPageUp):
		t.keyScroll(keyPage, 1, -1)
	case KeyValue(platform.KeyPageDown):
		t.keyScroll(keyPage, 1, 1)
	}
}

func (t *Tree) keyUpDefault(target *Element, e KeyboardEvent, cancelled bool) {
	if e.Key != " " {
		return
	}
	el := t.foc.space
	if el == nil {
		return
	}
	t.cancelSpace()
	if !cancelled && el == target && el == t.foc.el && el.mounted && t.focusable(el) {
		t.keyClick(el, e)
	}
}

// cancelSpace ends the Space press of a button without clicking it.
func (t *Tree) cancelSpace() {
	el := t.foc.space
	if el == nil {
		return
	}
	t.foc.space = nil
	el.activeN--
	if el.activeN <= 0 {
		el.activeN = 0
		t.setState(el, style.StateActive, false)
	}
}

// keyClick fires the click of a button activated from the keyboard.
func (t *Tree) keyClick(el *Element, e KeyboardEvent) {
	me := MouseEvent{Button: MouseButtonLeft, Shift: e.Shift, Ctrl: e.Ctrl, Alt: e.Alt, Meta: e.Meta}
	if bx := t.geomBox(el); bx != nil {
		c := windowRect(bx).Center()
		me.X, me.Y = c.X, c.Y
	}
	t.dispatchClick(el, me)
}
