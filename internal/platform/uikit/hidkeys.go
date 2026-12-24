package uikit

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/platform/internal/keyboard"
)

// The keys of a keyboard with keys. A UIKey has the usage of the key in the
// HID tables ("Keyboard/Keypad Page", USB HID Usage Tables 1.5, chapter 10),
// what it writes, and modifiers with the bits of a Mac.

// hidCodes are the keys by usage.
var hidCodes = func() map[int]platform.KeyCode {
	m := map[int]platform.KeyCode{
		0x27: platform.CodeDigit0, 0x28: platform.CodeEnter, 0x29: platform.CodeEscape, 0x2a: platform.CodeBackspace,
		0x2b: platform.CodeTab, 0x2c: platform.CodeSpace, 0x2d: platform.CodeMinus, 0x2e: platform.CodeEqual,
		0x2f: platform.CodeBracketLeft, 0x30: platform.CodeBracketRight, 0x31: platform.CodeBackslash,
		0x32: platform.CodeBackslash, 0x33: platform.CodeSemicolon, 0x34: platform.CodeQuote, 0x35: platform.CodeBackquote,
		0x36: platform.CodeComma, 0x37: platform.CodePeriod, 0x38: platform.CodeSlash, 0x39: platform.CodeCapsLock,
		0x46: platform.CodePrintScreen, 0x47: platform.CodeScrollLock, 0x48: platform.CodePause, 0x49: platform.CodeInsert,
		0x4a: platform.CodeHome, 0x4b: platform.CodePageUp, 0x4c: platform.CodeDelete, 0x4d: platform.CodeEnd,
		0x4e: platform.CodePageDown, 0x4f: platform.CodeArrowRight, 0x50: platform.CodeArrowLeft,
		0x51: platform.CodeArrowDown, 0x52: platform.CodeArrowUp, 0x53: platform.CodeNumLock,
		0x54: platform.CodeNumpadDivide, 0x55: platform.CodeNumpadMultiply, 0x56: platform.CodeNumpadSubtract,
		0x57: platform.CodeNumpadAdd, 0x58: platform.CodeNumpadEnter, 0x62: platform.CodeNumpad0,
		0x63: platform.CodeNumpadDecimal, 0x64: platform.CodeIntlBackslash, 0x65: platform.CodeContextMenu,
		0x67: platform.CodeNumpadEqual, 0x87: platform.CodeIntlRo, 0x88: platform.CodeKanaMode, 0x89: platform.CodeIntlYen,
		0x8a: platform.CodeConvert, 0x8b: platform.CodeNonConvert, 0x90: platform.CodeLang1, 0x91: platform.CodeLang2,
		0xe0: platform.CodeControlLeft, 0xe1: platform.CodeShiftLeft, 0xe2: platform.CodeAltLeft, 0xe3: platform.CodeMetaLeft,
		0xe4: platform.CodeControlRight, 0xe5: platform.CodeShiftRight, 0xe6: platform.CodeAltRight, 0xe7: platform.CodeMetaRight,
	}
	run := func(usage, n int, first platform.KeyCode) {
		for i := range n {
			m[usage+i] = first + platform.KeyCode(i)
		}
	}
	run(0x04, 26, platform.CodeKeyA)
	run(0x1e, 9, platform.CodeDigit1)
	run(0x3a, 12, platform.CodeF1)
	run(0x59, 9, platform.CodeNumpad1)
	run(0x68, 12, platform.CodeF13)
	return m
}()

// namedKeys are the keys that write nothing.
var namedKeys = map[platform.KeyCode]platform.Key{
	platform.CodeEnter: platform.KeyEnter, platform.CodeNumpadEnter: platform.KeyEnter, platform.CodeEscape: platform.KeyEscape,
	platform.CodeBackspace: platform.KeyBackspace, platform.CodeTab: platform.KeyTab, platform.CodeCapsLock: platform.KeyCapsLock,
	platform.CodePrintScreen: platform.KeyPrintScreen, platform.CodeScrollLock: platform.KeyScrollLock,
	platform.CodePause: platform.KeyPause, platform.CodeInsert: platform.KeyInsert, platform.CodeHome: platform.KeyHome,
	platform.CodePageUp: platform.KeyPageUp, platform.CodeDelete: platform.KeyDelete, platform.CodeEnd: platform.KeyEnd,
	platform.CodePageDown: platform.KeyPageDown, platform.CodeArrowRight: platform.KeyArrowRight,
	platform.CodeArrowLeft: platform.KeyArrowLeft, platform.CodeArrowDown: platform.KeyArrowDown,
	platform.CodeArrowUp: platform.KeyArrowUp, platform.CodeNumLock: platform.KeyNumLock,
	platform.CodeContextMenu: platform.KeyContextMenu,
	platform.CodeControlLeft: platform.KeyControl, platform.CodeControlRight: platform.KeyControl,
	platform.CodeShiftLeft: platform.KeyShift, platform.CodeShiftRight: platform.KeyShift,
	platform.CodeAltLeft: platform.KeyAlt, platform.CodeAltRight: platform.KeyAlt,
	platform.CodeMetaLeft: platform.KeyMeta, platform.CodeMetaRight: platform.KeyMeta,
	platform.CodeF1: platform.KeyF1, platform.CodeF2: platform.KeyF2, platform.CodeF3: platform.KeyF3,
	platform.CodeF4: platform.KeyF4, platform.CodeF5: platform.KeyF5, platform.CodeF6: platform.KeyF6,
	platform.CodeF7: platform.KeyF7, platform.CodeF8: platform.KeyF8, platform.CodeF9: platform.KeyF9,
	platform.CodeF10: platform.KeyF10, platform.CodeF11: platform.KeyF11, platform.CodeF12: platform.KeyF12,
}

// modifierBit is the modifier that a key is, 0 for the others.
func modifierBit(k platform.Key) platform.Modifiers {
	switch k {
	case platform.KeyShift:
		return platform.ModShift
	case platform.KeyControl:
		return platform.ModCtrl
	case platform.KeyAlt:
		return platform.ModAlt
	case platform.KeyMeta:
		return platform.ModSuper
	}
	return 0
}

// hidKey returns the event of a UIKey: its keyCode, characters,
// charactersIgnoringModifiers and modifierFlags.
func hidKey(usage int, chars, plain string, flags uint64, down bool) platform.KeyEvent {
	e := platform.KeyEvent{Code: platform.UnidentifiedKeyCode(uint32(usage)), Mods: keyboard.MacModifiers(flags)}
	if c, ok := hidCodes[usage]; ok {
		e.Code = c
	}
	e.Location = e.Code.Location()
	if !down {
		e.Action = platform.KeyRelease
	}
	if k, ok := namedKeys[e.Code]; ok {
		e.Key = k
		if down {
			e.Mods |= modifierBit(k)
		}
		return e
	}
	if e.Mods&(platform.ModCtrl|platform.ModSuper) != 0 {
		chars = plain
	}
	// UIKit names the keys without a character ("UIKeyInputF13").
	r, _ := utf8.DecodeRuneInString(chars)
	switch {
	case chars == "" && e.Code.Identified():
		e.Key = platform.KeyDead
	case chars == "" || strings.HasPrefix(chars, "UIKeyInput") || unicode.IsControl(r):
		e.Key = platform.KeyUnidentified
	default:
		e.Key = platform.Key(chars)
		if down {
			e.Text = chars
		}
	}
	return e
}

// typed reports whether a key goes to the system's text input, from where it
// comes back as text (insertText:), a composition, or a deletion. The rest
// goes to the app; a key never to both, or a letter would be written twice.
func typed(e platform.KeyEvent, field, composing bool) bool {
	switch {
	case !field || modifierBit(e.Key) != 0:
		return false
	case composing:
		return true // the arrows choose a candidate, Escape cancels
	case e.Mods&(platform.ModCtrl|platform.ModSuper) != 0:
		return false
	case e.Key == platform.KeyEnter || e.Key == platform.KeyBackspace:
		return e.Mods == 0 // with modifiers they are other commands
	}
	return e.Text != "" || e.Key == platform.KeyDead || e.Key == platform.KeyUnidentified || e.Key == platform.KeyCapsLock
}
