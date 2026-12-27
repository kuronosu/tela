//go:build android && cgobindings

package android

import (
	"strings"

	"github.com/kuronosu/tela/internal/platform"
)

// The focused text field: the keyboard's edits, the keys, and the copy of the
// field that the Activity has (textsync.go).

// SetTextInput: see platform.Window. A field brings the keyboard up.
func (w *Window) SetTextInput(st *platform.TextInputState) {
	platform.CheckTextInputState(st)
	if w.Closed() || st.Equal(w.text) {
		return
	}
	was := w.text
	w.text = st.Clone()
	kind := inputField(st)
	host.mu.Lock()
	host.field = kind
	host.mu.Unlock()
	sync := &w.b.text
	switch {
	case st == nil:
		sync.begin(false)
		w.b.loop.Enqueue(w, platform.IMESessionEvent{})
		host.ask(flagHideKeys, flagShowKeys)
		return
	case was == nil:
		sync.begin(true)
		w.b.loop.Enqueue(w, platform.IMESessionEvent{Active: true})
		host.ask(flagShowKeys, flagHideKeys)
	case kind != inputField(was):
		sync.restart = true
	}
	sync.field.Set(w.text)
}

// ResetTextInput: see platform.Window. The keyboard starts over with the
// field as it is now.
func (w *Window) ResetTextInput() {
	if !w.Closed() && w.text != nil {
		w.b.text.field.Reset()
	}
}

// syncText sends the Activity the field, if its copy is another, once the
// app has handled every edit.
func (b *Backend) syncText() {
	host.mu.Lock()
	taken := host.taken
	host.mu.Unlock()
	u, ok := b.text.update(taken)
	if !ok {
		return
	}
	host.mu.Lock()
	host.update = u
	host.mu.Unlock()
	host.ask(flagText, 0)
}

// settle has the app handle what is queued: an edit starts from what the
// edit before it did.
func (b *Backend) settle() {
	for !b.loop.Quitting() && b.loop.Deliver(b.handler) > 0 {
	}
}

// editText is an edit of the keyboard.
func (b *Backend) editText(e textEdit) {
	b.settle()
	steps := b.text.edited(e)
	w := b.window()
	if w == nil || w.text == nil {
		return
	}
	head := b.text.field.Head()
	_, known := b.text.field.Doc()
	for _, s := range steps {
		if !s.Select {
			ev := s.Event
			if !known && ev.DeleteBefore > 0 {
				// The app's caret may be elsewhere in a password, after
				// characters of another size.
				ev.DeleteBefore = 0
				for range s.Before {
					b.press(platform.CodeBackspace, platform.KeyBackspace)
				}
				if ev == (platform.IMEEvent{}) {
					continue
				}
			}
			// Enter is a key, as in a field of one line: the app may do
			// something else with it.
			text, enter := strings.CutSuffix(ev.Commit, "\n")
			enter = enter && w.text.Multiline && ev.Preedit == ""
			if enter {
				ev.Commit = text
			}
			if !enter || ev != (platform.IMEEvent{}) || b.text.field.Composing() {
				b.ime(w, ev)
			}
			if enter {
				b.press(platform.CodeEnter, platform.KeyEnter)
			}
			continue
		}
		if h, ok := b.handler.(platform.TextFieldHandler); ok && known {
			b.loop.Post(func() { h.SelectText(w, head+s.Anchor, head+s.Cursor) })
		}
	}
}

// ime queues e.
func (b *Backend) ime(w *Window, e platform.IMEEvent) {
	e.Commit, e.Preedit = platform.SanitizeIMEText(e.Commit), platform.SanitizeIMEText(e.Preedit)
	e.CursorStart, e.CursorEnd = platform.SanitizePreeditCursor(e.Preedit, e.CursorStart, e.CursorEnd)
	b.loop.Post(func() { b.text.field.Sent(e) })
	b.loop.Enqueue(w, e)
}

// key queues a key of a keyboard with keys, or the few that the one on the
// screen sends.
func (b *Backend) key(e platform.KeyEvent) {
	w := b.window()
	if w == nil {
		return
	}
	e.Time = b.Now()
	if b.held.Accept(e) {
		b.loop.Enqueue(w, e)
	}
}

// Android's Back, a button or a swipe from the edge, asks the app twice: as
// Escape, which closes what is open, and as BrowserBack, with which a router
// goes back. When it uses neither, the app goes to the background.
var backKeys = [...]platform.KeyEvent{
	{Code: platform.CodeEscape, Key: platform.KeyEscape},
	{Code: platform.CodeBrowserBack, Key: platform.KeyBrowserBack},
}

func (b *Backend) goBack() {
	if b.window() != nil && b.back == 0 {
		b.askBack(platform.KeyPress)
	}
}

func (b *Backend) askBack(a platform.KeyAction) {
	e := backKeys[b.back/2]
	e.Action, e.Time = a, b.Now()
	b.back++
	b.loop.Enqueue(b.win, e)
}

// answerBack goes on with a Back that the app was asked about, once it was
// given all events.
func (b *Backend) answerBack() (more bool) {
	switch h, ok := b.handler.(interface{ InputUsed() bool }); {
	case b.back == 0:
		return false
	case b.window() == nil:
		b.back = 0
		return false
	case b.back%2 == 1: // a press
		b.backUsed = ok && h.InputUsed()
		b.askBack(platform.KeyRelease)
		return true
	case b.backUsed:
	case b.back < 2*len(backKeys):
		b.askBack(platform.KeyPress)
		return true
	default:
		host.ask(flagLeave, 0)
	}
	b.back = 0
	return false
}

// press types a key that no keyboard has down.
func (b *Backend) press(code platform.KeyCode, key platform.Key) {
	for _, a := range []platform.KeyAction{platform.KeyPress, platform.KeyRelease} {
		b.loop.Enqueue(b.win, platform.KeyEvent{Action: a, Code: code, Key: key, Time: b.Now()})
	}
}

// inputField is the number of a field for Shim.field: its purpose, plus 256
// for one of several lines, or -1 without one.
func inputField(st *platform.TextInputState) int32 {
	if st == nil {
		return -1
	}
	n := int32(st.Purpose)
	if st.Multiline {
		n += 256
	}
	return n
}
