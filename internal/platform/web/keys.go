package web

import (
	"unicode/utf8"

	"github.com/kuronosu/tela/internal/platform"
)

// domKey is what a KeyboardEvent says of a key.
type domKey struct {
	Code, Key              string
	Shift, Ctrl, Alt, Meta bool
	// AltGraph is getModifierState("AltGraph").
	AltGraph bool
	// KeyCode is the legacy keyCode; 229 is a key an input method took,
	// also when isComposing is false: Safari's Enter that ends a
	// composition, and every key of Android's keyboards.
	KeyCode   int
	Composing bool
}

// imeKeyCode is the keyCode of a key that an input method is handling.
const imeKeyCode = 229

// ime reports whether an input method takes the key: the app does not hear
// of it, and its text comes from the text field.
func (k domKey) ime() bool {
	return k.Composing || k.KeyCode == imeKeyCode || k.Key == string(platform.KeyProcess)
}

// mods returns the modifiers of a DOM event. AltGr selects characters and is
// not a modifier; Windows' browsers report it as Ctrl+Alt too.
func domMods(shift, ctrl, alt, meta, altGraph bool) platform.Modifiers {
	var m platform.Modifiers
	if altGraph {
		ctrl, alt = false, false
	}
	if shift {
		m |= platform.ModShift
	}
	if ctrl {
		m |= platform.ModCtrl
	}
	if alt {
		m |= platform.ModAlt
	}
	if meta {
		m |= platform.ModSuper
	}
	return m
}

// event returns the KeyEvent of the key, without its Time.
func (k domKey) event(action platform.KeyAction, repeat bool) platform.KeyEvent {
	e := platform.KeyEvent{Action: action, Repeat: repeat && action == platform.KeyPress,
		Mods: domMods(k.Shift, k.Ctrl, k.Alt, k.Meta, k.AltGraph)}
	if c, ok := platform.ParseKeyCode(k.Code); ok {
		e.Code = c
	} else {
		// Android and some virtual keyboards give no code; the legacy
		// keyCode tells such keys apart.
		e.Code = platform.UnidentifiedKeyCode(uint32(max(k.KeyCode, 0)))
	}
	e.Location = e.Code.Location()
	e.Key = platform.Key(platform.SanitizeIMEText(k.Key))
	switch {
	case e.Key == "":
		e.Key = platform.KeyUnidentified
	case e.Key == "OS": // Firefox before 118
		e.Key = platform.KeyMeta
	}
	if action == platform.KeyPress && !e.Key.IsNamed() && printable(string(e.Key)) {
		e.Text = string(e.Key)
	}
	return e
}

// printable reports whether s is text a key types: the DOM names what is not
// text (Enter, F5), and a name this version of Tela does not know has
// several ASCII letters, which no key types.
func printable(s string) bool {
	if utf8.RuneCountInString(s) <= 1 {
		return s != "" && s[0] >= 0x20 && s[0] != 0x7f
	}
	return s[0] >= utf8.RuneSelf // a key with several characters (Arabic lam-alef)
}

// isModifier reports a key whose release Mac browsers do report while
// Command is held: they report none of the other keys'.
func isModifier(k platform.Key) bool {
	switch k {
	case platform.KeyShift, platform.KeyControl, platform.KeyAlt, platform.KeyMeta, platform.KeyAltGraph, platform.KeyCapsLock, platform.KeyFn:
		return true
	}
	return false
}

// keepsWithoutReporter is the rule for a key whose handler does not say
// whether it used it (InputReporter).
func keepsWithoutReporter(e platform.KeyEvent) bool {
	if e.Mods&(platform.ModCtrl|platform.ModAlt|platform.ModSuper) != 0 || e.Key == platform.KeyTab || isModifier(e.Key) {
		return false
	}
	k := string(e.Key)
	return !(len(k) > 1 && k[0] == 'F' && k[1] >= '1' && k[1] <= '9')
}

// pasteKey reports whether e is a key the browser pastes with: Ctrl+V or
// Command+V (with Shift, without formatting), and Shift+Insert.
func pasteKey(e platform.KeyEvent, fl platform.Flavor) bool {
	if e.Key == platform.KeyInsert {
		return fl != platform.FlavorMac && e.Mods == platform.ModShift
	}
	return (e.Key == "v" || e.Key == "V" || e.Code == platform.CodeKeyV) && e.Mods&platform.ModAlt == 0 &&
		fl.CmdOrCtrl(e.Mods&platform.ModCtrl != 0, e.Mods&platform.ModSuper != 0)
}
