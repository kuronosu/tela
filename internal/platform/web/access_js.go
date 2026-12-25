package web

import (
	"syscall/js"
	"time"

	"github.com/kuronosu/tela/internal/platform"
)

// accessDelay is the least time between two updates of the elements when
// nothing urgent changed: an animation or a scroll moves many nodes in every
// frame, and a reader needs none of the steps. A change of the focus and an
// announcement are shown at once.
//
// Measured with examples/dashboard, 563 elements, in Chromium: 30 ms once to
// make them, in an idle moment after the first frame; 0.1 to 0.3 ms for the
// update of a frame; within the noise (under a tenth) while scrolling; nothing
// while the page is idle.
const accessDelay = 100 * time.Millisecond

// access is the accessibility bridge of a window: see access.go.
type access struct {
	w      *Window
	ls     listeners
	active bool
	idle   js.Func
	idleID js.Value
	// box holds the elements, and says speaks announcements: a polite and
	// an assertive live region.
	box  js.Value
	says [2]js.Value
	els  map[platform.AccessID]js.Value
	// boxes are the elements around the text fields, and sizers those that give
	// a scroller's content its size.
	boxes, sizers map[platform.AccessID]js.Value
	ids           map[string]platform.AccessID
	tree          accessTree
	due           bool // the elements are behind the tree
	soon          bool // and must not wait
	last          time.Duration
	timer         *time.Timer
	// field is the node the hidden input has the attributes of.
	field     platform.AccessID
	fieldAttr []attr
	moving    bool // Tela is moving the DOM's focus
}

func (a *access) init(w *Window) { a.w = w }

// presented starts the bridge in the page's first idle moment after the
// window's first frame, so that it does not delay it.
func (a *access) presented() {
	a.idle = js.FuncOf(func(js.Value, []js.Value) any { a.start(); return nil })
	if global.Get("requestIdleCallback").Truthy() {
		a.idleID = global.Call("requestIdleCallback", a.idle, props("timeout", 1000))
	} else { // Safari
		a.idleID = global.Call("setTimeout", a.idle, 200)
	}
}

func (a *access) start() {
	if a.w.Closed() || a.active {
		return
	}
	a.active = true
	a.els, a.ids = map[platform.AccessID]js.Value{}, map[string]platform.AccessID{}
	a.boxes, a.sizers = map[platform.AccessID]js.Value{}, map[platform.AccessID]js.Value{}
	a.tree = accessTree{win: a.w.id}
	a.box = element("div", "position", "absolute", "inset", "0", "overflow", "clip", "pointer-events", "none",
		"direction", "ltr", "opacity", "0", "font", "12px sans-serif", "white-space", "pre", "contain", "strict")
	a.w.host.Call("insertBefore", a.box, a.w.pad.Get("nextSibling"))
	for i, live := range [...]string{"polite", "assertive"} {
		a.says[i] = element("div", "position", "absolute", "width", "1px", "height", "1px", "overflow", "hidden",
			"clip-path", "inset(50%)", "pointer-events", "none", "white-space", "nowrap")
		a.says[i].Call("setAttribute", "aria-live", live)
		a.w.host.Call("appendChild", a.says[i])
	}
	a.ls.on(a.box, "click", func(e js.Value) {
		e.Call("preventDefault") // a link's address is the app's to open
		more := e.Get("ctrlKey").Truthy() || e.Get("metaKey").Truthy()
		a.action(e, func(n *platform.AccessNode) platform.AccessAction { return clickOf(n, more) })
	})
	a.ls.on(a.box, "focusin", func(e js.Value) {
		if !a.moving {
			a.action(e, only(platform.AccessActionFocus))
		}
	})
	a.ls.on(a.box, "contextmenu", func(e js.Value) {
		e.Call("preventDefault")
		a.action(e, only(platform.AccessActionShowMenu))
	})
	a.ls.on(a.box, "input", a.input)
	a.ls.on(a.box, "select", func(e js.Value) {
		id, el := a.target(e)
		if n := a.tree.nodes[id]; n != nil && isField(&n.n) && el.Get("value").String() == n.text {
			a.did(a.tree.selected(id, selectionOf(el)))
		}
	})
	a.ls.capture(a.box, "scroll", func(e js.Value) {
		id, el := a.target(e)
		a.did(a.tree.scrolledTo(id, point{float32(el.Get("scrollLeft").Float()), float32(el.Get("scrollTop").Float())}))
	})
	a.w.b.loop.Enqueue(a.w, platform.AccessibilityEvent{Active: true})
	a.w.b.pump()
}

// SetAccessibility: see platform.Window.
func (w *Window) SetAccessibility(u platform.AccessUpdate) {
	platform.CheckAccessUpdate(&u)
	a := &w.acc
	if w.Closed() || !a.active {
		return
	}
	focus := a.tree.focus
	a.tree.merge(&u)
	a.due = true
	a.soon = a.soon || focus != u.Focus || focus == 0
	for _, s := range u.Announcements {
		a.say(s)
	}
}

// say speaks an announcement: a reader reads what appears in a live region.
// The next one takes the place of the last, with a space more when it is the
// same, or it would be no change.
func (a *access) say(s platform.Announcement) {
	i := 0
	if s.Assertive {
		i = 1
	}
	text := s.Text
	if a.says[i].Get("textContent").String() == text {
		text += "\u00a0"
	}
	a.says[i].Set("textContent", text)
}

// settle shows the updates, now or when the last ones are old enough.
func (a *access) settle() {
	if !a.due {
		if e := a.tree.nodes[a.tree.focus]; e != nil && e.field && a.field != a.tree.focus {
			a.describeField() // the field came after its node
		}
		return
	}
	now := a.w.b.Now()
	if wait := a.last + accessDelay - now; !a.soon && wait > 0 {
		if a.timer == nil {
			a.timer = a.w.b.after(wait, func() { a.timer = nil })
		}
		return
	}
	if a.timer != nil {
		a.timer.Stop()
		a.timer = nil
	}
	a.due, a.soon, a.last = false, false, now
	a.moving = true
	a.tree.flush(a)
	a.moving = false
	a.describeField()
}

// describeField gives the hidden input the name and the states of the text
// field it stands for.
func (a *access) describeField() {
	e := a.tree.nodes[a.tree.focus]
	in := a.w.text.el()
	if e == nil || !e.field || !in.Truthy() {
		a.field = 0
		return
	}
	next := append([]attr{{"role", fieldRole(&e.n)}}, attrsOf(nil, &e.n, a.w.id)...)
	prev := a.fieldAttr
	if a.field != a.tree.focus {
		// Another field in the same element: every attribute is written.
		prev = nil
		for _, x := range next {
			in.Call("removeAttribute", x.Name)
		}
		in.Set("id", inputID(a.w.id))
		other := a.w.text.single
		if other.Equal(in) {
			other = a.w.text.multi
		}
		other.Call("removeAttribute", "id")
	}
	changedAttrs(prev, next, func(x attr) { setAttr(in, x.Name, x.Value) })
	a.field, a.fieldAttr = a.tree.focus, next
}

// selectField gives the app the selection r that a reader, or the caret handles
// of a touch keyboard, made in the hidden input, which holds the part text of the
// field and had was selected. It reports whether the app is asked.
func (a *access) selectField(text string, was, r textRange) bool {
	e := a.tree.nodes[a.tree.focus]
	if !a.active || e == nil || !e.field || !e.n.HasSelection {
		return false
	}
	// From the field's own selection: the input may have a part of its text.
	from := min(e.n.Selection.Anchor, e.n.Selection.Focus) - was.codePoints(text).Anchor
	s := r.codePoints(text)
	s.Anchor, s.Focus = max(s.Anchor+from, 0), max(s.Focus+from, 0)
	a.did(platform.AccessActionEvent{Node: a.tree.focus, Action: platform.AccessActionSetSelection, Selection: s}, true)
	return true
}

// setField gives the app the whole text of the field with the focus. It reports
// whether the app is asked.
func (a *access) setField(text string) bool {
	e := a.tree.nodes[a.tree.focus]
	if !a.active || e == nil || !e.field || !e.n.Actions.Has(platform.AccessActionSetValue) {
		return false
	}
	a.w.b.loop.Enqueue(a.w, platform.AccessActionEvent{Node: a.tree.focus, Action: platform.AccessActionSetValue, Value: text})
	return true
}

// focusEl returns the element of the app's focused node, undefined when the
// focus is the window's or the element is not there yet.
func (a *access) focusEl() js.Value {
	if !a.active || a.tree.focus == a.tree.root {
		return undef
	}
	e := a.tree.nodes[a.tree.focus]
	if e == nil || e.tag == "" || e.field {
		return undef
	}
	return a.els[a.tree.focus]
}

// target returns the node of an event's element, and the element.
func (a *access) target(e js.Value) (platform.AccessID, js.Value) {
	el := e.Get("target")
	if el.Equal(a.box) {
		return a.tree.root, el
	}
	return a.ids[el.Get("id").String()], el
}

// action sends the app what a reader did on an element: the action that of
// says, of the node or of the nearest one around it with any.
func (a *access) action(e js.Value, of func(n *platform.AccessNode) platform.AccessAction) {
	id, _ := a.target(e)
	for n := a.tree.nodes[id]; n != nil; n = a.tree.nodes[id] {
		if act := of(&n.n); act != 0 {
			a.did(platform.AccessActionEvent{Node: id, Action: act}, true)
			return
		}
		if id == a.tree.root {
			return
		}
		id = n.parent // a click on the text of a button
	}
}

// only is the action act, where a node has it.
func only(act platform.AccessAction) func(n *platform.AccessNode) platform.AccessAction {
	return func(n *platform.AccessNode) platform.AccessAction {
		if n.Actions.Has(act) {
			return act
		}
		return 0
	}
}

// did sends the app an action. The elements are looked at again: they may be
// where a reader left them and the app did not follow.
func (a *access) did(e platform.AccessActionEvent, ok bool) {
	if !ok {
		return
	}
	a.due = true
	a.w.b.loop.Enqueue(a.w, e)
	a.w.b.pump()
}

// input gives the app the text a reader wrote in a field, or the value it moved
// a slider to (or a step toward it when the app's takes steps alone); the
// slider goes back to the app's.
func (a *access) input(e js.Value) {
	id, el := a.target(e)
	n := a.tree.nodes[id]
	switch {
	case n == nil:
	case n.tag != "range":
		a.did(a.tree.wrote(id, el.Get("value").String()))
	default:
		if n.n.Actions.Has(platform.AccessActionIncrement) || n.n.Actions.Has(platform.AccessActionSetNumber) {
			a.did(slideTo(&n.n, number(el.Get("valueAsNumber"), n.n.Range.Now)), true)
		}
		if n := a.tree.nodes[id]; n != nil {
			el.Set("value", n.n.Range.Now)
		}
	}
}

// selectionOf returns the selection of an input.
func selectionOf(el js.Value) textRange {
	return textRange{int(number(el.Get("selectionStart"), 0)), int(number(el.Get("selectionEnd"), 0)),
		el.Get("selectionDirection").String() == "backward"}
}

func (a *access) release() {
	a.ls.release()
	if !a.active && a.idleID.Truthy() {
		if global.Get("requestIdleCallback").Truthy() {
			global.Call("cancelIdleCallback", a.idleID)
		} else {
			global.Call("clearTimeout", a.idleID)
		}
	}
	a.idle.Release()
	if a.timer != nil {
		a.timer.Stop()
	}
}

// --- accessDOM ---

func setAttr(el js.Value, name, value string) {
	if value == "" {
		el.Call("removeAttribute", name)
		return
	}
	el.Call("setAttribute", name, value)
}

func (a *access) create(id platform.AccessID, tag string) {
	name := idOf(a.w.id, id)
	html := tag
	if tag == "text" || tag == "range" {
		html = "input"
	}
	el := document.Call("createElement", html)
	el.Set("id", name)
	switch tag {
	case "range":
		el.Set("type", "range")
		el.Set("step", "any")
	case "text", "textarea":
		setCSS(el, "position", "absolute", "inset", "0", "width", "100%", "height", "100%", "margin", "0", "border", "0",
			"padding", "0", "resize", "none", "font", "inherit")
		el.Call("setAttribute", "autocomplete", "off")
		el.Set("spellcheck", false)
		box := document.Call("createElement", "div")
		box.Call("appendChild", el)
		a.boxes[id] = box
	}
	a.els[id], a.ids[name] = el, id
}

// outer returns the element of id that is placed in another.
func (a *access) outer(id platform.AccessID) js.Value {
	if box, ok := a.boxes[id]; ok {
		return box
	}
	if id == a.tree.root {
		return a.box
	}
	return a.els[id]
}

func (a *access) setAttr(id platform.AccessID, name, value string) {
	el := a.els[id]
	switch {
	case id == a.tree.root:
		el = a.box
	case name == "aria-owns":
		el = a.outer(id)
	}
	setAttr(el, name, value)
	if value == "" || a.tree.nodes[id].tag != "range" {
		return
	}
	switch name { // an input's own, which it moves by
	case "aria-valuemin":
		el.Set("min", value)
	case "aria-valuemax":
		el.Set("max", value)
	case "aria-valuenow":
		el.Set("value", value)
	}
}

func (a *access) setText(id platform.AccessID, text string) {
	prop := "textContent"
	if _, ok := a.boxes[id]; ok {
		prop = "value"
	}
	a.els[id].Set(prop, text)
}

func (a *access) setSelection(id platform.AccessID, r textRange) {
	dir := "forward"
	if r.Backward {
		dir = "backward"
	}
	a.els[id].Call("setSelectionRange", r.Start, r.End, dir)
}

func (a *access) setPlace(id platform.AccessID, p place) {
	// One call for all of it: each costs more than the text. A page's
	// Content-Security-Policy may forbid the style attribute, not this.
	css := "position:absolute;margin:0;outline:none;transform:translate(" + px(float64(p.X)) + "," + px(float64(p.Y)) +
		");width:" + px(float64(p.W)) + ";height:" + px(float64(p.H))
	if _, ok := a.sizers[id]; ok {
		css += ";" + scrollCSS
	}
	a.outer(id).Get("style").Set("cssText", css)
}

// scrollCSS makes an element scroll. Not overflow: hidden, which readers do not
// take for one that does.
const scrollCSS = "overflow:auto;scrollbar-width:none"

func (a *access) setExtent(id platform.AccessID, size point) {
	el := a.outer(id)
	s, ok := a.sizers[id]
	if size == (point{}) {
		if ok {
			s.Call("remove")
			delete(a.sizers, id)
			el.Set("scrollTop", 0)
			el.Set("scrollLeft", 0)
			over := ""
			if id == a.tree.root {
				over = "clip"
			}
			el.Get("style").Set("overflow", over)
		}
		return
	}
	if !ok {
		s = element("div", "position", "absolute", "width", "1px", "height", "1px")
		a.sizers[id] = s
		el.Call("appendChild", s)
		setCSS(el, "overflow", "auto", "scrollbar-width", "none")
		if id == a.tree.root {
			el.Set("tabIndex", -1)
		}
	}
	setCSS(s, "transform", "translate("+px(float64(size.X)-1)+","+px(float64(size.Y)-1)+")")
}

func (a *access) scrollTo(id platform.AccessID, at point) {
	el := a.outer(id)
	el.Set("scrollTop", at.Y)
	el.Set("scrollLeft", at.X)
}

func (a *access) selectText(from platform.AccessID, i int, to platform.AccessID, j int) {
	sel := document.Call("getSelection")
	if !sel.Truthy() {
		return
	}
	if from == 0 {
		if at := sel.Get("anchorNode"); at.Truthy() && a.box.Call("contains", at).Bool() {
			sel.Call("removeAllRanges")
		}
		setCSS(a.box, "user-select", "none", "-webkit-user-select", "none")
		return
	}
	// Only now, or the browser's own "Select all" would select in the elements.
	setCSS(a.box, "user-select", "text", "-webkit-user-select", "text")
	in := func(id platform.AccessID) js.Value {
		if text := a.els[id].Get("firstChild"); text.Truthy() {
			return text
		}
		return a.els[id]
	}
	_ = try(func() { sel.Call("setBaseAndExtent", in(from), i, in(to), j) })
}

func (a *access) insert(parent, id, before platform.AccessID) {
	p, el := a.outer(parent), a.outer(id)
	if before == 0 {
		p.Call("appendChild", el)
		return
	}
	p.Call("insertBefore", el, a.outer(before))
}

func (a *access) remove(id platform.AccessID) {
	a.outer(id).Call("remove")
	delete(a.els, id)
	delete(a.boxes, id)
	delete(a.sizers, id)
	delete(a.ids, idOf(a.w.id, id))
}
