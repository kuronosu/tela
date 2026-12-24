//go:build cgobindings

package uikit

import (
	"math"
	"reflect"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"

	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/platform/internal/textdoc"
)

// The focused text field for UIKit: the view is a UITextInput over a typing
// (typing.go). Every method runs on the main thread, and an edit returns when
// the app has handled it.

// _NSRange has the name of the C type, which purego writes in the signature
// of a method.
type _NSRange struct{ Location, Length uint }

// Where a position and a range have their offsets.
var positionAt, rangeFrom, rangeTo uintptr

func intAt(id objc.ID, offset uintptr) *int { return (*int)(cptr(uintptr(id) + offset)) }

func isA(id objc.ID, name string) bool {
	return id != 0 && objc.Send[bool](id, sel("isKindOfClass:"), class(name))
}

func newObject(name string) objc.ID {
	return send(send(send(class(name), "alloc"), "init"), "autorelease")
}

// position returns a UITextPosition for an offset.
func position(at int) objc.ID {
	p := newObject("TelaTextPosition")
	*intAt(p, positionAt) = at
	return p
}

// offset is the reverse, for one that may be from before the last edit.
func (b *Backend) offset(p objc.ID) int {
	if !isA(p, "TelaTextPosition") {
		return 0
	}
	return b.typing.clamp(*intAt(p, positionAt))
}

// textRange returns a UITextRange.
func textRange(from, to int) objc.ID {
	r := newObject("TelaTextRange")
	*intAt(r, rangeFrom), *intAt(r, rangeTo) = min(from, to), max(from, to)
	return r
}

func (b *Backend) offsets(r objc.ID) (from, to int, ok bool) {
	if !isA(r, "TelaTextRange") {
		return 0, 0, false
	}
	return b.typing.clamp(*intAt(r, rangeFrom)), b.typing.clamp(*intAt(r, rangeTo)), true
}

// registerText registers the classes of positions and ranges.
func registerText(register func(name, super string, protocols []string, fields []objc.FieldDef, methods []objc.MethodDef) objc.Class) {
	type def = objc.MethodDef
	// The names have a prefix: purego makes a method of each, and a short one
	// could be a method that UIKit has.
	field := func(name string) objc.FieldDef {
		return objc.FieldDef{Name: name, Type: reflect.TypeFor[int](), Attribute: objc.ReadOnly}
	}
	at := func(c objc.Class, name string) uintptr {
		if c == 0 {
			return 0
		}
		return c.InstanceVariable(name).Offset()
	}
	c := register("TelaTextPosition", "UITextPosition", nil, []objc.FieldDef{field("tela_at")}, []def{
		{Cmd: sel("isEqual:"), Fn: func(self objc.ID, _ objc.SEL, other objc.ID) bool {
			return isA(other, "TelaTextPosition") && *intAt(self, positionAt) == *intAt(other, positionAt)
		}},
		{Cmd: sel("hash"), Fn: func(self objc.ID, _ objc.SEL) uint { return uint(*intAt(self, positionAt)) }},
	})
	positionAt = at(c, "tela_at")
	c = register("TelaTextRange", "UITextRange", nil, []objc.FieldDef{field("tela_from"), field("tela_to")}, []def{
		{Cmd: sel("start"), Fn: func(self objc.ID, _ objc.SEL) objc.ID { return position(*intAt(self, rangeFrom)) }},
		{Cmd: sel("end"), Fn: func(self objc.ID, _ objc.SEL) objc.ID { return position(*intAt(self, rangeTo)) }},
		{Cmd: sel("isEmpty"), Fn: func(self objc.ID, _ objc.SEL) bool {
			return *intAt(self, rangeFrom) == *intAt(self, rangeTo)
		}},
		{Cmd: sel("isEqual:"), Fn: func(self objc.ID, _ objc.SEL, other objc.ID) bool {
			return isA(other, "TelaTextRange") && *intAt(self, rangeFrom) == *intAt(other, rangeFrom) &&
				*intAt(self, rangeTo) == *intAt(other, rangeTo)
		}},
		{Cmd: sel("hash"), Fn: func(self objc.ID, _ objc.SEL) uint {
			return uint(*intAt(self, rangeFrom))<<32 ^ uint(*intAt(self, rangeTo))
		}},
	})
	rangeFrom, rangeTo = at(c, "tela_from"), at(c, "tela_to")
}

// textMethods are the view's methods of UITextInput, UIKeyInput and
// UITextInputTraits.
func textMethods() []objc.MethodDef {
	type def = objc.MethodDef
	// edit is a method that changes the field.
	edit := func(fn func()) {
		was := app.inText
		app.inText = true
		fn()
		app.inText = was
	}
	trait := func(name string, fn func(traits) int) def {
		return def{Cmd: sel(name), Fn: func(objc.ID, objc.SEL) int { return fn(app.traits()) }}
	}
	// correct is for what the system may do to a text: 0 lets it choose.
	correct := func(name string) def {
		return trait(name, func(t traits) int {
			if t.plain {
				return 1 // No
			}
			return 0
		})
	}
	const left, up, down = 3, 4, 5 // UITextLayoutDirection; right is 2
	// The other directions are UITextStorageDirection: forward 0, backward 1.
	const backward = 1

	return []def{
		{Cmd: sel("canBecomeFirstResponder"), Fn: func(objc.ID, objc.SEL) bool {
			w := app.open()
			return w != nil && w.text != nil
		}},
		// Yes for an empty field too: Backspace is a key of the app.
		{Cmd: sel("hasText"), Fn: func(objc.ID, objc.SEL) bool { return true }},
		{Cmd: sel("insertText:"), Fn: func(_ objc.ID, _ objc.SEL, s objc.ID) {
			edit(func() { app.insert(goString(s)) })
		}},
		{Cmd: sel("deleteBackward"), Fn: func(objc.ID, objc.SEL) { edit(app.deleteBackward) }},

		{Cmd: sel("textInRange:"), Fn: func(_ objc.ID, _ objc.SEL, r objc.ID) objc.ID {
			from, to, _ := app.offsets(r)
			return nsString(app.typing.text(from, to))
		}},
		{Cmd: sel("replaceRange:withText:"), Fn: func(_ objc.ID, _ objc.SEL, r, s objc.ID) {
			if from, to, ok := app.offsets(r); ok {
				edit(func() { app.edit(app.typing.replaced(from, to, goString(s))) })
			}
		}},
		{Cmd: sel("selectedTextRange"), Fn: func(objc.ID, objc.SEL) objc.ID {
			return textRange(app.typing.selection())
		}},
		{Cmd: sel("setSelectedTextRange:"), Fn: func(_ objc.ID, _ objc.SEL, r objc.ID) {
			if from, to, ok := app.offsets(r); ok {
				edit(func() { app.edit(app.typing.selected(from, to)) })
			}
		}},
		{Cmd: sel("markedTextRange"), Fn: func(objc.ID, objc.SEL) objc.ID {
			from, to, ok := app.typing.marked()
			if !ok {
				return 0
			}
			return textRange(from, to)
		}},
		{Cmd: sel("markedTextStyle"), Fn: func(objc.ID, objc.SEL) objc.ID { return 0 }},
		{Cmd: sel("setMarkedTextStyle:"), Fn: func(objc.ID, objc.SEL, objc.ID) {}},
		{Cmd: sel("setMarkedText:selectedRange:"), Fn: func(_ objc.ID, _ objc.SEL, text objc.ID, r _NSRange) {
			s := goString(text)
			if s == "" && !app.typing.doc.Marked() {
				return // it would delete the selection
			}
			at, n := int(r.Location), int(r.Length)
			if r.Location >= math.MaxInt { // NSNotFound
				at, n = math.MaxInt32, 0
			}
			edit(func() { app.edit(app.typing.composed(s, at, n)) })
		}},
		{Cmd: sel("unmarkText"), Fn: func(objc.ID, objc.SEL) {
			edit(func() { app.edit(app.typing.doc.Unmark()) })
		}},

		{Cmd: sel("beginningOfDocument"), Fn: func(objc.ID, objc.SEL) objc.ID { return position(0) }},
		{Cmd: sel("endOfDocument"), Fn: func(objc.ID, objc.SEL) objc.ID { return position(app.typing.length()) }},
		{Cmd: sel("textRangeFromPosition:toPosition:"), Fn: func(_ objc.ID, _ objc.SEL, from, to objc.ID) objc.ID {
			return textRange(app.offset(from), app.offset(to))
		}},
		{Cmd: sel("positionFromPosition:offset:"), Fn: func(_ objc.ID, _ objc.SEL, from objc.ID, n int) objc.ID {
			at := app.offset(from) + n
			if at < 0 || at > app.typing.length() {
				return 0
			}
			return position(at)
		}},
		{Cmd: sel("positionFromPosition:inDirection:offset:"), Fn: func(_ objc.ID, _ objc.SEL, from objc.ID, dir, n int) objc.ID {
			at := app.offset(from)
			switch dir {
			case up, down:
				c := app.textRect(at, at)
				y := float64(n) * c.H
				if dir == up {
					y = -y
				}
				return position(app.textAt(cgPoint{X: c.X, Y: c.Y + c.H/2 + y}))
			case left, backward:
				n = -n
			}
			if at += n; at < 0 || at > app.typing.length() {
				return 0
			}
			return position(at)
		}},
		{Cmd: sel("comparePosition:toPosition:"), Fn: func(_ objc.ID, _ objc.SEL, p, q objc.ID) int {
			return min(max(app.offset(p)-app.offset(q), -1), 1)
		}},
		{Cmd: sel("offsetFromPosition:toPosition:"), Fn: func(_ objc.ID, _ objc.SEL, from, to objc.ID) int {
			return app.offset(to) - app.offset(from)
		}},
		{Cmd: sel("positionWithinRange:farthestInDirection:"), Fn: func(_ objc.ID, _ objc.SEL, r objc.ID, dir int) objc.ID {
			from, to, _ := app.offsets(r)
			if dir == left || dir == up || dir == backward {
				return position(from)
			}
			return position(to)
		}},
		{Cmd: sel("characterRangeByExtendingPosition:inDirection:"), Fn: func(_ objc.ID, _ objc.SEL, p objc.ID, dir int) objc.ID {
			if dir == left || dir == up || dir == backward {
				return textRange(0, app.offset(p))
			}
			return textRange(app.offset(p), app.typing.length())
		}},

		{Cmd: sel("inputDelegate"), Fn: func(objc.ID, objc.SEL) objc.ID { return app.inputDelegate }},
		{Cmd: sel("setInputDelegate:"), Fn: func(_ objc.ID, _ objc.SEL, d objc.ID) { app.inputDelegate = d }}, // a weak property
		{Cmd: sel("tokenizer"), Fn: func(self objc.ID, _ objc.SEL) objc.ID {
			if app.tokenizer == 0 {
				app.tokenizer = send(send(class("UITextInputStringTokenizer"), "alloc"), "initWithTextInput:", self)
			}
			return app.tokenizer
		}},
		{Cmd: sel("baseWritingDirectionForPosition:inDirection:"), Fn: func(objc.ID, objc.SEL, objc.ID, int) int {
			return -1 // natural
		}},
		{Cmd: sel("setBaseWritingDirection:forRange:"), Fn: func(objc.ID, objc.SEL, int, objc.ID) {}},

		{Cmd: sel("firstRectForRange:"), Fn: func(_ objc.ID, _ objc.SEL, r objc.ID) cgRect {
			from, to, _ := app.offsets(r)
			return app.textRect(from, to)
		}},
		{Cmd: sel("caretRectForPosition:"), Fn: func(_ objc.ID, _ objc.SEL, p objc.ID) cgRect {
			at := app.offset(p)
			r := app.textRect(at, at)
			r.W = 2
			return r
		}},
		// The app draws its selection.
		{Cmd: sel("selectionRectsForRange:"), Fn: func(objc.ID, objc.SEL, objc.ID) objc.ID {
			return send(class("NSArray"), "array")
		}},
		{Cmd: sel("closestPositionToPoint:"), Fn: func(_ objc.ID, _ objc.SEL, p cgPoint) objc.ID {
			return position(app.textAt(p))
		}},
		{Cmd: sel("closestPositionToPoint:withinRange:"), Fn: func(_ objc.ID, _ objc.SEL, p cgPoint, r objc.ID) objc.ID {
			at := app.textAt(p)
			if from, to, ok := app.offsets(r); ok {
				at = min(max(at, from), to)
			}
			return position(at)
		}},
		{Cmd: sel("characterRangeAtPoint:"), Fn: func(_ objc.ID, _ objc.SEL, p cgPoint) objc.ID {
			at := app.textAt(p)
			from := max(at-1, 0)
			return textRange(from, min(from+1, app.typing.length()))
		}},

		// The space bar as a trackpad.
		{Cmd: sel("beginFloatingCursorAtPoint:"), Fn: func(_ objc.ID, _ objc.SEL, p cgPoint) {
			_, at := app.typing.selection()
			c := app.textRect(at, at)
			app.floating = cgPoint{X: c.X - p.X, Y: c.Y + c.H/2 - p.Y}
		}},
		{Cmd: sel("updateFloatingCursorAtPoint:"), Fn: func(_ objc.ID, _ objc.SEL, p cgPoint) {
			at := app.textAt(cgPoint{X: p.X + app.floating.X, Y: p.Y + app.floating.Y})
			edit(func() { app.edit(app.typing.selected(at, at)) })
		}},
		{Cmd: sel("endFloatingCursor"), Fn: func(objc.ID, objc.SEL) {}},

		trait("keyboardType", func(t traits) int { return t.keyboard }),
		trait("returnKeyType", func(t traits) int { return t.enter }),
		trait("autocapitalizationType", func(t traits) int { return t.capitals }),
		correct("autocorrectionType"),
		correct("spellCheckingType"),
		correct("smartQuotesType"),
		correct("smartDashesType"),
		correct("smartInsertDeleteType"),
		// The gray text after the caret would be a composition for the app.
		trait("inlinePredictionType", func(traits) int { return 1 }),
		{Cmd: sel("isSecureTextEntry"), Fn: func(objc.ID, objc.SEL) bool { return app.traits().secret }},
		{Cmd: sel("textContentType"), Fn: func(objc.ID, objc.SEL) objc.ID { return constant(app.traits().content) }},
	}
}

// constant returns a string constant of UIKit by its name, nil for one that
// the system does not have.
func constant(name string) objc.ID {
	if name == "" {
		return 0
	}
	p, err := purego.Dlsym(purego.RTLD_DEFAULT, name)
	if err != nil {
		return 0
	}
	return *(*objc.ID)(cptr(p))
}

func (b *Backend) traits() traits {
	if w := b.open(); w != nil && w.text != nil {
		return traitsOf(*w.text)
	}
	return traits{}
}

// textRect is where a part of the text is in the view, or the caret when it is
// empty.
func (b *Backend) textRect(from, to int) cgRect {
	w := b.open()
	if w == nil || w.text == nil {
		return cgRect{}
	}
	r := w.text.CursorArea
	if h, ok := b.handler.(platform.TextFieldHandler); ok {
		start, end := b.typing.span(from, to)
		head := b.typing.field.Head()
		if at, ok := h.TextRect(w, head+start, head+end); ok {
			r = at
		}
	}
	return cgRect{X: float64(r.X), Y: float64(r.Y), W: float64(r.W), H: float64(r.H)}
}

// textAt is the offset at a point of the view.
func (b *Backend) textAt(p cgPoint) int {
	_, at := b.typing.selection()
	if h, ok := b.handler.(platform.TextFieldHandler); ok {
		if w := b.open(); w != nil && w.text != nil {
			if o, ok := h.TextAt(w, platform.Point{X: float32(p.X), Y: float32(p.Y)}); ok {
				d := b.typing.doc
				at = d.Unit(min(max(o-b.typing.field.Head(), 0), len(d.Text)))
			}
		}
	}
	return at
}

// edit makes d the document and has the app do the same.
func (b *Backend) edit(d textdoc.Doc) {
	w := b.open()
	if w == nil || w.text == nil {
		return
	}
	head := b.typing.field.Head()
	_, known := b.typing.field.Doc()
	h, selects := b.handler.(platform.TextFieldHandler)
	for _, s := range b.typing.edit(d) {
		switch {
		case !s.Select:
			ev := s.Event
			if !known && ev.DeleteBefore > 0 {
				// The app's caret may be elsewhere in a password.
				ev.DeleteBefore = 0
				for range s.Before {
					b.typeKey(platform.CodeBackspace, platform.KeyBackspace)
				}
				if ev == (platform.IMEEvent{}) {
					continue
				}
			}
			b.ime(w, ev)
		case selects && known:
			b.post(func() { h.SelectText(w, head+s.Anchor, head+s.Cursor) })
		}
	}
	b.pump()
}

func (b *Backend) ime(w *Window, e platform.IMEEvent) {
	e.Commit, e.Preedit = platform.SanitizeIMEText(e.Commit), platform.SanitizeIMEText(e.Preedit)
	e.CursorStart, e.CursorEnd = platform.SanitizePreeditCursor(e.Preedit, e.CursorStart, e.CursorEnd)
	b.loop.Post(func() { b.typing.field.Sent(e) })
	b.loop.Enqueue(w, e)
	b.post(func() {})
}

// post queues fn as a part of an edit: until it has run, the app's field is
// not the one to compare with.
func (b *Backend) post(fn func()) {
	b.unsent++
	b.loop.Post(func() { b.unsent--; fn() })
}

// typeKey queues a key that no keyboard has down.
func (b *Backend) typeKey(code platform.KeyCode, key platform.Key) {
	if w := b.open(); w != nil {
		for _, a := range []platform.KeyAction{platform.KeyPress, platform.KeyRelease} {
			b.loop.Enqueue(w, platform.KeyEvent{Action: a, Code: code, Key: key, Time: b.Now()})
		}
		b.post(func() {})
	}
}

// insert is a text of the keyboard, Enter and Tab included: they are keys, so
// that the app may do something else with them. Enter ends the composition.
func (b *Backend) insert(s string) {
	var code platform.KeyCode
	var key platform.Key
	switch s {
	case "":
		return
	case "\n":
		code, key = platform.CodeEnter, platform.KeyEnter
	case "\t":
		code, key = platform.CodeTab, platform.KeyTab
	default:
		b.edit(b.typing.doc.Insert(s))
		return
	}
	if b.typing.doc.Marked() {
		b.edit(b.typing.doc.Unmark())
	}
	want := b.typing.doc.Insert(s)
	b.typeKey(code, key)
	b.pump()
	b.adopt(want)
}

// deleteBackward is Backspace: a key, but in a composition.
func (b *Backend) deleteBackward() {
	want := b.typing.doc.DeleteBackward()
	if b.typing.doc.Composing() {
		b.edit(want)
		return
	}
	if b.typing.doc.Marked() {
		b.typing.doc = b.typing.doc.Unmark() // a composition the app has as text
		want = want.Unmark()
	}
	b.typeKey(platform.CodeBackspace, platform.KeyBackspace)
	b.pump()
	if _, known := b.typing.field.Doc(); !known {
		b.typing.doc = want // a password
	}
	b.adopt(want)
}

// adopt makes the app's field the document, if it is the one the keyboard
// expects after its key. UIKit is not told of what it did itself: that would
// end the repetition of the key.
func (b *Backend) adopt(want textdoc.Doc) {
	if d, known := b.typing.field.Doc(); known && b.unsent == 0 && textdoc.Same(d, want) {
		b.typing.doc = want
	}
}

// syncText tells UIKit of a field that the app changed. Not from inside a
// method of the text input, which does not expect it: the next pass does.
func (b *Backend) syncText() {
	w := b.open()
	if w == nil || w.text == nil || b.unsent > 0 || b.telling {
		return
	}
	d, other := b.typing.other()
	if !other {
		return
	}
	if b.inText {
		b.signal()
		return
	}
	was := b.typing.doc
	b.tell(d.Text != was.Text || d.MarkStart != was.MarkStart || d.MarkEnd != was.MarkEnd, func() { b.typing.doc = d })
}

// tell brackets a change with the messages of UITextInputDelegate.
func (b *Backend) tell(text bool, change func()) {
	b.telling = true
	say := func(name string) {
		if b.inputDelegate != 0 {
			send(b.inputDelegate, name, b.view)
		}
	}
	if text {
		say("textWillChange:")
	}
	say("selectionWillChange:")
	change()
	say("selectionDidChange:")
	if text {
		say("textDidChange:")
	}
	b.telling = false
}

// SetTextInput: see platform.Window. A field brings the keyboard up.
func (w *Window) SetTextInput(st *platform.TextInputState) {
	platform.CheckTextInputState(st)
	if w.Closed() || st.Equal(w.text) {
		return
	}
	was := w.text
	w.text = st.Clone()
	b := w.b
	switch {
	case st == nil:
		b.typing.begin(nil)
		b.loop.Enqueue(w, platform.IMESessionEvent{})
	case was == nil:
		b.typing.begin(w.text)
		b.loop.Enqueue(w, platform.IMESessionEvent{Active: true})
	default:
		b.typing.field.Set(w.text)
		if was.Purpose == st.Purpose && was.Multiline == st.Multiline {
			return
		}
	}
	// Later, outside the handler: UIKit answers at once with the keyboard's
	// frame, which lays the window out again.
	if !b.showing {
		b.showing = true
		b.loop.Post(b.showKeyboard)
	}
}

// showKeyboard gives UIKit the field there is now.
func (b *Backend) showKeyboard() {
	b.showing = false
	w, v := b.open(), b.view
	switch {
	case w == nil || v == 0:
	case w.text == nil:
		// The controller gets the keys of a keyboard with keys.
		if objc.Send[bool](v, sel("isFirstResponder")) {
			send(v, "resignFirstResponder")
		}
		send(b.controller, "becomeFirstResponder")
	case objc.Send[bool](v, sel("isFirstResponder")):
		b.tell(true, func() {})
		send(v, "reloadInputViews")
	default:
		send(v, "becomeFirstResponder")
	}
}

// ResetTextInput: see platform.Window. UIKit is told of the field without the
// composition (syncText), which makes the keyboard start over.
func (w *Window) ResetTextInput() {
	if !w.Closed() && w.text != nil {
		w.b.typing.field.Reset()
	}
}
