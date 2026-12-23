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
	box   js.Value
	says  [2]js.Value
	els   map[platform.AccessID]js.Value
	ids   map[string]platform.AccessID
	tree  accessTree
	due   bool // the elements are behind the tree
	soon  bool // and must not wait
	last  time.Duration
	timer *time.Timer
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
	a.tree = accessTree{win: a.w.id}
	a.box = element("div", "position", "absolute", "inset", "0", "overflow", "hidden", "pointer-events", "none",
		"opacity", "0", "font", "12px sans-serif", "white-space", "pre", "contain", "strict")
	a.w.host.Call("insertBefore", a.box, a.w.canvas.Get("nextSibling"))
	for i, live := range [...]string{"polite", "assertive"} {
		a.says[i] = element("div", "position", "absolute", "width", "1px", "height", "1px", "overflow", "hidden",
			"clip-path", "inset(50%)", "pointer-events", "none", "white-space", "nowrap")
		a.says[i].Call("setAttribute", "aria-live", live)
		a.w.host.Call("appendChild", a.says[i])
	}
	a.ls.on(a.box, "click", func(e js.Value) {
		e.Call("preventDefault") // a link's address is the app's to open
		a.action(e, platform.AccessActionDefault)
	})
	a.ls.on(a.box, "focusin", func(e js.Value) {
		if !a.moving {
			a.action(e, platform.AccessActionFocus)
		}
	})
	a.ls.on(a.box, "contextmenu", func(e js.Value) {
		e.Call("preventDefault")
		a.action(e, platform.AccessActionShowMenu)
	})
	a.ls.on(a.box, "input", a.slid)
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

// fieldRole is the role of an input that stands for n: its own is a text
// field already.
func fieldRole(n *platform.AccessNode) string {
	if n.Role == "textbox" || n.Role == "password" {
		return ""
	}
	return n.Role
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

// action sends the app what a reader did on an element.
func (a *access) action(e js.Value, act platform.AccessAction) {
	id := a.ids[e.Get("target").Get("id").String()]
	n := a.tree.nodes[id]
	for n != nil && !n.n.Actions.Has(act) && id != a.tree.root {
		id = n.parent // a click on the text of a button
		n = a.tree.nodes[id]
	}
	if n == nil || !n.n.Actions.Has(act) {
		return
	}
	a.w.b.loop.Enqueue(a.w, platform.AccessActionEvent{Node: id, Action: act})
	a.w.b.pump()
}

// slid turns a slider that a reader moved into steps of the app's, and puts
// the element back at the app's value.
func (a *access) slid(e js.Value) {
	el := e.Get("target")
	id := a.ids[el.Get("id").String()]
	n := a.tree.nodes[id]
	if n == nil {
		return
	}
	act := platform.AccessActionIncrement
	if number(el.Get("valueAsNumber"), 0) < n.n.Range.Now {
		act = platform.AccessActionDecrement
	}
	a.w.b.loop.Enqueue(a.w, platform.AccessActionEvent{Node: id, Action: act})
	a.w.b.pump()
	if n := a.tree.nodes[id]; n != nil {
		el.Set("value", n.n.Range.Now)
	}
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
	switch name { // an input's own, which it moves by
	case "aria-valuemin":
		el.Set("min", value)
	case "aria-valuemax":
		el.Set("max", value)
	case "aria-valuenow":
		el.Set("value", value)
	}
}

func (a *access) create(id platform.AccessID, tag string) {
	el := document.Call("createElement", tag)
	name := idOf(a.w.id, id)
	el.Set("id", name)
	if tag == "input" {
		el.Set("type", "range")
		el.Set("step", "any")
	}
	a.els[id], a.ids[name] = el, id
}

func (a *access) setAttr(id platform.AccessID, name, value string) {
	setAttr(a.els[id], name, value)
}

func (a *access) setText(id platform.AccessID, text string) { a.els[id].Set("textContent", text) }

func (a *access) setPlace(id platform.AccessID, p place) {
	// One call for all of it: each costs more than the text. A page's
	// Content-Security-Policy may forbid the style attribute, not this.
	a.els[id].Get("style").Set("cssText", "position:absolute;margin:0;outline:none;transform:translate("+px(float64(p.X))+","+px(float64(p.Y))+
		");width:"+px(float64(p.W))+";height:"+px(float64(p.H)))
}

func (a *access) insert(parent, id, before platform.AccessID) {
	p := a.box
	if parent != a.tree.root {
		p = a.els[parent]
	}
	if before == 0 {
		p.Call("appendChild", a.els[id])
		return
	}
	p.Call("insertBefore", a.els[id], a.els[before])
}

func (a *access) remove(id platform.AccessID) {
	a.els[id].Call("remove")
	delete(a.els, id)
	delete(a.ids, idOf(a.w.id, id))
}
