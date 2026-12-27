package android

import "github.com/kuronosu/tela/internal/platform"

// namedKeys are the KEYCODE_ constants of the keys that write nothing, and of
// the space bar.
var namedKeys = map[int32]struct {
	code platform.KeyCode
	key  platform.Key
}{
	19: {platform.CodeArrowUp, platform.KeyArrowUp}, 20: {platform.CodeArrowDown, platform.KeyArrowDown},
	21: {platform.CodeArrowLeft, platform.KeyArrowLeft}, 22: {platform.CodeArrowRight, platform.KeyArrowRight},
	57: {platform.CodeAltLeft, platform.KeyAlt}, 58: {platform.CodeAltRight, platform.KeyAlt},
	59: {platform.CodeShiftLeft, platform.KeyShift}, 60: {platform.CodeShiftRight, platform.KeyShift},
	61: {platform.CodeTab, platform.KeyTab}, 62: {platform.CodeSpace, " "}, 66: {platform.CodeEnter, platform.KeyEnter},
	67: {platform.CodeBackspace, platform.KeyBackspace}, 92: {platform.CodePageUp, platform.KeyPageUp},
	93: {platform.CodePageDown, platform.KeyPageDown}, 111: {platform.CodeEscape, platform.KeyEscape},
	112: {platform.CodeDelete, platform.KeyDelete}, 122: {platform.CodeHome, platform.KeyHome}, 123: {platform.CodeEnd, platform.KeyEnd},
	113: {platform.CodeControlLeft, platform.KeyControl}, 114: {platform.CodeControlRight, platform.KeyControl},
	117: {platform.CodeMetaLeft, platform.KeyMeta}, 118: {platform.CodeMetaRight, platform.KeyMeta},
	160: {platform.CodeNumpadEnter, platform.KeyEnter},
}

// charKeys are the codes of the keys that write something.
var charKeys = func() map[int32]platform.KeyCode {
	m := map[int32]platform.KeyCode{55: platform.CodeComma, 56: platform.CodePeriod, 68: platform.CodeBackquote,
		69: platform.CodeMinus, 70: platform.CodeEqual, 71: platform.CodeBracketLeft, 72: platform.CodeBracketRight,
		73: platform.CodeBackslash, 74: platform.CodeSemicolon, 75: platform.CodeQuote, 76: platform.CodeSlash}
	for i := range int32(26) {
		m[29+i] = platform.CodeKeyA + platform.KeyCode(i)
	}
	for i := range int32(10) {
		m[7+i] = platform.CodeDigit0 + platform.KeyCode(i)
	}
	return m
}()

// deadChar is the character of a key that puts an accent on the next one.
const deadChar = -1

// keyEvent translates a KeyEvent of Android: char is what the key writes, 0
// for nothing, whether or not Ctrl or Meta are held. ok is false for a key
// that is the system's, such as Back.
func keyEvent(code, char int32, down, repeat bool, meta int32) (ev platform.KeyEvent, ok bool) {
	if meta&1 != 0 {
		ev.Mods |= platform.ModShift
	}
	if meta&2 != 0 {
		ev.Mods |= platform.ModAlt
	}
	if meta&0x1000 != 0 {
		ev.Mods |= platform.ModCtrl
	}
	if meta&0x10000 != 0 {
		ev.Mods |= platform.ModSuper
	}
	k, known := namedKeys[code]
	switch {
	case known:
		ev.Code, ev.Key = k.code, k.key
	case char > 0:
		ev.Code, ev.Key = platform.UnidentifiedKeyCode(uint32(code)), platform.Key(rune(char))
	case char == deadChar:
		ev.Code, ev.Key = platform.UnidentifiedKeyCode(uint32(code)), platform.KeyDead
	default:
		return ev, false
	}
	if c, ok := charKeys[code]; ok {
		ev.Code = c
	}
	ev.Location = ev.Code.Location()
	if !down {
		ev.Action = platform.KeyRelease
		return ev, true
	}
	ev.Repeat = repeat
	if char >= ' ' {
		ev.Text = string(rune(char))
	}
	return ev, true
}
