package telatest

import (
	"errors"
	"fmt"

	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/platform/keycombo"
)

// keyNames returns every name Press accepts, for suggestions.
func keyNames() []string { return keycombo.Names() }

// modifierNamed resolves a modifier name, including ControlOrMeta: Meta
// under the Mac flavor fl, Control under the others ([PlatformKeys]).
func modifierNamed(name string, fl platform.Flavor) (keycombo.Modifier, bool) {
	return keycombo.ModifierNamed(name, fl)
}

// unknownKey builds the message for a key name Press cannot resolve.
func unknownKey(name string) string {
	msg := fmt.Sprintf("unknown key %q", name)
	switch name {
	case "Ctrl", "Cmd", "Command", "Win", "Super", "Option":
		return msg + `; the modifiers are "Control", "Shift", "Alt", "Meta" and "ControlOrMeta"`
	case "Esc":
		return msg + `; did you mean "Escape"?`
	case "Return":
		return msg + `; did you mean "Enter"?`
	case "Up", "Down", "Left", "Right":
		return msg + fmt.Sprintf("; did you mean \"Arrow%s\"?", name)
	}
	if s := closest(name, keyNames()); len(s) > 0 {
		return msg + fmt.Sprintf("; did you mean %s?", quoteAll(s))
	}
	return msg + `; use a key name such as "Enter", "Tab", "ArrowDown", "F5" or "KeyA", or a character such as "a"`
}

// Press presses and releases a key, sending the events to the focused
// element (or, when nothing is focused, to the outermost element of the
// content). The syntax is Playwright's: a key name or character, with
// modifiers joined by "+":
//
//	app.Press("Enter")
//	app.Press("Shift+Tab")
//	app.Press("Control+s")
//	app.Press("ControlOrMeta+s") // Meta+s under the Mac flavor, Control+s elsewhere
//	app.Press("ArrowDown")
//	app.Press("a")              // the character "a"
//
// Each key is a press and a release with the physical Code, the logical
// Key, the Text it produces (none for Enter, arrows...), its Location and
// the modifier state, in the US layout; modifiers are pressed first, as
// left keys, and released last. When a press closes or hides the window, the
// releases go to nobody, as on a desktop.
func (a *App) Press(combo string) {
	a.tb.Helper()
	a.mustBeOpen()
	evs := a.withHeld(a.comboEvents("Press", combo, keycombo.Press))
	for _, e := range evs {
		if e.Action == platform.KeyPress && a.keys[e.Code] {
			a.fatalf("Press(%q): %s is held; let it go first with KeyUp", combo, e.Code)
		}
	}
	for i, e := range evs {
		if i > 0 && e.Action == platform.KeyRelease && (a.sh.closed || a.win.Closed() || !a.win.Visible()) {
			return
		}
		a.sendKey(e)
	}
}

// KeyDown holds what [App.Press] presses, until [App.KeyUp]: a key that a game
// or a camera reads while it is down.
//
//	app.KeyDown("w")
//	app.Advance(time.Second)
//	app.KeyUp("w")
//
// Several keys may be held at once, each with its KeyDown. A modifier counts for
// the clicks, the moves, the turns of the wheel and the keys that follow, as in
// Playwright, but not for [App.Type]:
//
//	app.KeyDown("Shift")
//	app.Click(telatest.ByRole("option", "Banana")) // extends the selection
//	app.KeyUp("Shift")
//
// A key that is held does not repeat.
func (a *App) KeyDown(combo string) {
	a.tb.Helper()
	a.mustBeOpen()
	evs := a.withHeld(a.comboEvents("KeyDown", combo, keycombo.Down))
	for _, e := range evs {
		if a.keys[e.Code] {
			a.fatalf("KeyDown(%q): %s is held already; let it go first with KeyUp", combo, e.Code)
		}
	}
	for _, e := range evs {
		if a.keys == nil {
			a.keys = map[platform.KeyCode]bool{}
		}
		a.keys[e.Code] = true
		a.sendKey(e)
	}
	a.mods = a.heldModifiers()
}

// KeyUp lets go what [App.KeyDown] holds. The app hears nothing of it when the
// window lost the focus meanwhile, as on a desktop: its keys went up then.
func (a *App) KeyUp(combo string) {
	a.tb.Helper()
	a.mustBeOpen()
	evs := a.comboEvents("KeyUp", combo, keycombo.Up)
	for _, e := range evs {
		if !a.keys[e.Code] {
			a.fatalf("KeyUp(%q): %s is not held; hold it first with KeyDown(%q)", combo, e.Code, combo)
		}
	}
	for _, e := range evs {
		delete(a.keys, e.Code)
	}
	a.mods = a.heldModifiers()
	for _, e := range a.withHeld(evs) {
		if !a.sh.closed && !a.win.Closed() && a.win.KeyHeld(e.Code) {
			a.sendKey(e)
		}
	}
}

// heldModifiers returns the modifiers that KeyDown holds.
func (a *App) heldModifiers() (mods platform.Modifiers) {
	for _, name := range [...]string{"Shift", "Control", "Alt", "Meta"} {
		if m, _ := modifierNamed(name, a.cfg.flavor); a.keys[m.Code] {
			mods |= m.Mod
		}
	}
	return mods
}

// withHeld adds to the events of a combination the modifiers that KeyDown holds.
func (a *App) withHeld(evs []platform.KeyEvent) []platform.KeyEvent {
	for i := range evs {
		e := &evs[i]
		e.Mods |= a.mods
		if k, _, ok := keycombo.Lookup(e.Code.String()); ok && a.mods&platform.ModShift != 0 {
			e.Key = k.ShiftKey
			if e.Text != "" {
				e.Text = k.ShiftText
			}
		}
	}
	return evs
}

// comboEvents returns the events of combo for the method that f does.
func (a *App) comboEvents(method, combo string, f func(string, platform.Flavor) ([]platform.KeyEvent, error)) []platform.KeyEvent {
	a.tb.Helper()
	evs, err := f(combo, a.cfg.flavor)
	if err != nil {
		var ke *keycombo.Error
		errors.As(err, &ke)
		switch ke.Kind {
		case keycombo.NoKey:
			a.fatalf("%s(%q): no key; give a key such as %[1]s(\"Enter\") or %[1]s(\"Control+s\")", method, combo)
		case keycombo.NotModifier:
			a.fatalf("%s(%q): %q is not a modifier; only the last part is a key, the others are \"Control\", \"Shift\", \"Alt\", \"Meta\" or \"ControlOrMeta\"", method, combo, ke.Name)
		default:
			a.fatalf("%s(%q): %s", method, combo, unknownKey(ke.Name))
		}
	}
	return evs
}

// Type types text one character at a time, as key presses and releases
// sent to the focused element: each has the character's physical Code
// (US layout, when it has one), Key and Text, and no modifiers (an upper
// case letter is not typed with Shift, as in Playwright's keyboard.type).
// A newline types Enter and a tab Tab. In a focused text field each key
// inserts its text through the real key path (OnKeyDown, then
// OnBeforeInput and OnChange), as a user typing; [App.Fill] replaces the
// value at once.
func (a *App) Type(text string) {
	a.tb.Helper()
	a.mustBeOpen()
	for _, e := range keycombo.Type(text) {
		a.sendKey(e)
	}
}

// sendKey injects a key event and settles the app, so the next event sees
// the rebuilt tree.
func (a *App) sendKey(e platform.KeyEvent) {
	a.tb.Helper()
	a.activate()
	if !a.focused() {
		a.fatalf("cannot send keys to the window %q: it is hidden, so it cannot have the keyboard focus; show it first", a.win.Title())
	}
	a.win.Inject(e)
	a.settleAfter()
}
