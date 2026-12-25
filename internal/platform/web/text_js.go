package web

import (
	"strings"
	"syscall/js"
	"time"

	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/utf16x"
)

// textField is the hidden element of a window that stands for the app's
// focused text field: an input, or a textarea for several lines. Input
// methods place their windows by its caret, touch keyboards read its text
// and its attributes, and what they write in it is found with
// mirrored.diff.
type textField struct {
	w      *Window
	ls     listeners
	single js.Value
	multi  js.Value

	state   *platform.TextInputState
	changed bool // since the last settle
	on      bool // the session's last IMESessionEvent
	cur     js.Value
	exposed js.Value // the element that a reader finds, cur or the last one
	purpose platform.TextPurpose

	// m is what the element holds, without the text of a composition,
	// which preedit is, with its cursor.
	m         mirrored
	stale     bool // the element must be written whatever it holds
	composing bool
	preedit   string
	caret     int
	// left: the app was given the last key press, at leftAt, and left it.
	left   bool
	leftAt time.Duration
}

func (t *textField) init(w *Window) { t.w = w }

// make makes the two elements, at the window's first text field.
func (t *textField) make() {
	mk := func(tag string) js.Value {
		el := element(tag, "position", "absolute", "width", "1px", "height", "20px", "margin", "0", "padding", "0", "border", "0",
			"outline", "none", "background", "transparent", "color", "transparent", "caret-color", "transparent",
			"resize", "none", "overflow", "hidden", "white-space", "pre", "pointer-events", "none", "opacity", "0",
			// Safari on iOS zooms the page into a field of a smaller font,
			// and types in none inside a user-select: none element.
			"font-size", "16px", "user-select", "text", "-webkit-user-select", "text")
		el.Set("tabIndex", -1)
		el.Call("setAttribute", "autocomplete", "off")
		el.Call("setAttribute", "aria-hidden", "true")
		t.ls.on(el, "beforeinput", t.beforeInput)
		t.ls.on(el, "input", func(js.Value) { t.edited(); t.w.b.pump() })
		t.ls.on(el, "compositionstart", func(js.Value) { t.composing = t.state != nil })
		t.ls.on(el, "compositionend", func(js.Value) {
			if t.composing {
				t.composing = false
				t.edited()
				t.w.b.pump()
			}
		})
		t.w.host.Call("appendChild", el)
		return el
	}
	t.single, t.multi = mk("input"), mk("textarea")
	t.ls.on(document, "selectionchange", func(js.Value) { t.selected() })
	t.single.Set("type", "text")
	t.purpose = platform.TextPurposeNormal
}

// SetTextInput: see platform.Window.
func (w *Window) SetTextInput(state *platform.TextInputState) {
	platform.CheckTextInputState(state)
	t := &w.text
	if w.Closed() || t.state.Equal(state) {
		return
	}
	if (t.state == nil) != (state == nil) {
		// Another field, or none: a composition ends with its session.
		t.composing, t.preedit, t.stale = false, "", true
	}
	t.state, t.changed = state.Clone(), true
	t.session()
}

// ResetTextInput: see platform.Window. Writing the element's text ends the
// browser's composition.
func (w *Window) ResetTextInput() {
	if t := &w.text; !w.Closed() && t.state != nil {
		t.composing, t.preedit = false, ""
		t.changed, t.stale = true, true
	}
}

// session reports the start and end of the IME session.
func (t *textField) session() {
	if on := t.w.focused && t.state != nil; on != t.on {
		t.on = on
		if !on {
			t.composing, t.preedit = false, ""
			t.stale, t.changed = true, true
		}
		t.w.b.loop.Enqueue(t.w, platform.IMESessionEvent{Active: on})
	}
}

// el is the element that takes the focus, undefined without a text field.
func (t *textField) el() js.Value { return t.cur }

// settle makes the element follow the state.
func (t *textField) settle() {
	if !t.changed {
		return
	}
	t.changed = false
	st := t.state
	if st == nil {
		t.cur = undef // settleFocus takes the focus out, which closes a touch keyboard
		return
	}
	if !t.single.Truthy() {
		t.make()
	}
	t.cur = t.single
	if st.Multiline {
		t.cur = t.multi
	}
	if !t.cur.Equal(t.exposed) {
		t.cur.Call("removeAttribute", "aria-hidden")
	}
	if st.Purpose != t.purpose {
		t.purpose = st.Purpose
		t.setPurpose(st.Purpose)
	}
	if r := st.CursorArea; r != (platform.Rect{}) {
		// Inside the window, or the browser scrolls it into view.
		s := t.w.Metrics().Size
		h := max(r.H, 1)
		x, y := min(max(r.X, 0), max(s.W-1, 0)), min(max(r.Y, 0), max(s.H-h, 0))
		setCSS(t.cur, "left", px(float64(x)), "top", px(float64(y)), "height", px(float64(h)), "line-height", px(float64(h)))
	}
	if t.composing {
		return // the input method owns the text until it is done
	}
	m := mirror(st)
	if !t.stale && m == t.m {
		return
	}
	if t.stale || m.Text != t.m.Text {
		t.cur.Set("value", m.Text)
	}
	t.m, t.stale = m, false
	t.cur.Call("setSelectionRange", utf16x.FromByte(m.Text, m.Start), utf16x.FromByte(m.Text, m.End))
}

// hideLast hides from readers the element that stood for the last text field,
// once it no longer has the focus: an empty field that is nowhere in the app.
func (t *textField) hideLast() {
	if t.exposed.Truthy() && !t.exposed.Equal(t.cur) {
		t.exposed.Call("setAttribute", "aria-hidden", "true")
	}
	t.exposed = t.cur
}

// setPurpose gives the elements what keyboards and password managers read.
// The type stays text, or password: the caret of the others cannot be read.
func (t *textField) setPurpose(p platform.TextPurpose) {
	typ, mode, complete, enter, plain := "text", "", "off", "", true
	switch p {
	case platform.TextPurposePassword:
		typ, complete = "password", "current-password"
	case platform.TextPurposeEmail:
		mode, complete = "email", "email"
	case platform.TextPurposeNumber:
		mode = "decimal"
	case platform.TextPurposePhone:
		mode, complete = "tel", "tel"
	case platform.TextPurposeURL:
		mode, complete = "url", "url"
	case platform.TextPurposeSearch:
		mode, enter = "search", "search"
	default:
		plain = false
	}
	t.single.Set("type", typ)
	for _, el := range [...]js.Value{t.single, t.multi} {
		set := func(name, value string) {
			if value == "" {
				el.Call("removeAttribute", name)
			} else {
				el.Call("setAttribute", name, value)
			}
		}
		set("inputmode", mode)
		set("autocomplete", complete)
		set("enterkeyhint", enter)
		off := ""
		if plain {
			off = "off"
		}
		set("autocapitalize", off)
		set("autocorrect", off)
	}
}

// showKeyboard brings back a touch keyboard that the user closed, at a tap in
// the field that still has the focus.
func (t *textField) showKeyboard() {
	if !t.cur.Truthy() || !t.on {
		return
	}
	if vk := global.Get("navigator").Get("virtualKeyboard"); vk.Truthy() {
		_ = try(func() { vk.Call("show") })
	}
}

// beforeInput takes the edits that are keys to the app.
func (t *textField) beforeInput(e js.Value) {
	if t.composing || e.Get("isComposing").Truthy() || t.state == nil {
		return
	}
	kind := e.Get("inputType").String()
	mac := t.w.b.flavor == platform.FlavorMac
	cmd := platform.ModCtrl
	if mac {
		cmd = platform.ModSuper
	}
	switch {
	case t.left && !strings.HasPrefix(kind, "insertFrom") && !strings.HasPrefix(kind, "insertReplacement"):
		// The default action of a key the app has seen.
	case kind == "insertLineBreak" || kind == "insertParagraph":
		// Return on a touch keyboard that sends no key.
		t.w.press(platform.CodeEnter, platform.KeyEnter, 0)
	case kind == "historyUndo":
		t.w.press(platform.CodeKeyZ, "z", cmd)
	case kind == "historyRedo" && mac:
		t.w.press(platform.CodeKeyZ, "Z", cmd|platform.ModShift)
	case kind == "historyRedo":
		t.w.press(platform.CodeKeyY, "y", cmd)
	default:
		return // the input event says what it did
	}
	e.Call("preventDefault")
	t.w.b.pump()
}

// leftKeyTime is how long after a key the caret may move because of it.
const leftKeyTime = 100 * time.Millisecond

// selected has the app's caret follow the element's when something else than the
// app moved it: an assistive technology, or a touch keyboard whose space bar
// moves it.
func (t *textField) selected() {
	if t.state == nil || !t.on || t.composing || t.changed || t.m.Anchored || t.cur.Get("value").String() != t.m.Text {
		return
	}
	was := textRange{Start: utf16x.FromByte(t.m.Text, t.m.Start), End: utf16x.FromByte(t.m.Text, t.m.End)}
	r := selectionOf(t.cur)
	if r.Start == was.Start && r.End == was.End {
		return
	}
	// Whatever the app makes of it, the element shows it.
	t.stale, t.changed = true, true
	if t.left && t.w.b.Now()-t.leftAt < leftKeyTime || !t.w.acc.selectField(t.m.Text, was, r) {
		t.settle() // the browser moved it with a key that the app left
	}
}

// edited sends what changed in the element since the last time.
func (t *textField) edited() {
	if t.state == nil || !t.on {
		t.stale, t.changed = true, true
		return
	}
	value := t.cur.Get("value").String()
	at := t.cur.Get("selectionEnd")
	caret := len(value)
	if at.Type() == js.TypeNumber {
		caret = utf16x.ToByte(value, at.Int())
	}
	d := t.m.diff(value, caret)
	if t.composing {
		text := platform.SanitizeIMEText(d.Insert)
		if d.Before == 0 && d.After == 0 && text == t.preedit && d.Cursor == t.caret {
			return
		}
		t.preedit, t.caret = text, d.Cursor
		c, _ := platform.SanitizePreeditCursor(text, d.Cursor, d.Cursor)
		if text == "" {
			c = 0
		}
		t.w.b.loop.Enqueue(t.w, platform.IMEEvent{DeleteBefore: d.Before, DeleteAfter: d.After, Preedit: text, CursorStart: c, CursorEnd: c})
		t.m = t.m.apply(d, false)
		return
	}
	had := t.preedit != ""
	t.preedit, t.caret = "", 0
	// Whatever the app makes of the edit, the element shows it.
	t.changed = true
	switch {
	case d.empty() && !had:
	case t.m.Anchored && d.Before >= t.m.Start && d.Insert != "" && t.w.acc.setField(platform.SanitizeIMEText(value)):
		// A password that a manager, or a reader, wrote whole.
		t.stale = true
	case t.m.Anchored && d.Before >= t.m.Start || d.DeleteSelection && !had:
		// A deletion that no IMEEvent says: of the selection, or of what
		// the element does not hold.
		t.stale = true
		t.w.press(platform.CodeBackspace, platform.KeyBackspace, 0)
	default:
		t.w.b.loop.Enqueue(t.w, platform.IMEEvent{DeleteBefore: d.Before, DeleteAfter: d.After, Commit: platform.SanitizeIMEText(d.Insert)})
	}
	t.m = t.m.apply(d, true)
	// An edit away from the caret leaves the element's where the app's is
	// not.
	t.stale = t.stale || t.m.Anchored || t.m.End != caret
}

func (t *textField) release() { t.ls.release() }
