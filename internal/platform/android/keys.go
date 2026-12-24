package android

import "github.com/kuronosu/tela/internal/platform"

// keyCodes are the KEYCODE_ constants of the keys that write nothing, and of
// the space bar.
var keyCodes = map[int32]struct {
	code platform.KeyCode
	key  platform.Key
}{
	19: {platform.CodeArrowUp, platform.KeyArrowUp}, 20: {platform.CodeArrowDown, platform.KeyArrowDown},
	21: {platform.CodeArrowLeft, platform.KeyArrowLeft}, 22: {platform.CodeArrowRight, platform.KeyArrowRight},
	61: {platform.CodeTab, platform.KeyTab}, 62: {platform.CodeSpace, " "}, 66: {platform.CodeEnter, platform.KeyEnter},
	67: {platform.CodeBackspace, platform.KeyBackspace}, 92: {platform.CodePageUp, platform.KeyPageUp},
	93: {platform.CodePageDown, platform.KeyPageDown}, 111: {platform.CodeEscape, platform.KeyEscape},
	112: {platform.CodeDelete, platform.KeyDelete}, 122: {platform.CodeHome, platform.KeyHome}, 123: {platform.CodeEnd, platform.KeyEnd},
}

// keyEvent translates a KeyEvent of Android: char is what the key writes, 0
// for nothing. ok is false for a key that is the system's, such as Back.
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
	k, known := keyCodes[code]
	switch {
	case known:
		ev.Code, ev.Key = k.code, k.key
	case char > 0:
		ev.Code, ev.Key = platform.UnidentifiedKeyCode(uint32(code)), platform.Key(rune(char))
	default:
		return ev, false
	}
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

// utf16Tail is how many bytes the last n UTF-16 units of s take, and utf16Head
// the first n: Android counts the text to delete in those units.
func utf16Tail(s string, n int) int {
	r := []rune(s)
	bytes := 0
	for i := len(r) - 1; i >= 0 && n > 0; i-- {
		n -= units(r[i])
		bytes += len(string(r[i]))
	}
	return bytes
}

func utf16Head(s string, n int) int {
	bytes := 0
	for _, r := range s {
		if n <= 0 {
			break
		}
		n -= units(r)
		bytes += len(string(r))
	}
	return bytes
}

func units(r rune) int {
	if r > 0xffff {
		return 2
	}
	return 1
}
