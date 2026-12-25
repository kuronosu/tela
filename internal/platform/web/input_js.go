package web

import (
	"math"
	"syscall/js"

	"github.com/kuronosu/tela/internal/platform"
)

// pointers is the pointer input of a window.
type pointers struct {
	ls listeners // of Window.pad
	// buttons are the ones held by a pointer that was pressed here: the DOM
	// sends pointerdown for the first only, and pointermove for the others.
	// Those of a pointer that is not in it were pressed somewhere else in the
	// page, and are not the app's until they are released.
	buttons map[int]platform.Buttons
	shown   platform.Cursor
	at      platform.Point // the mouse's last place
	// caption is a press in a caption or resize region, by the pointer
	// captionID: the frame's.
	caption   bool
	captionID int
	captionAt platform.Point
	sideUsed  bool
	// shares: a finger may scroll the page; touch then follows the last one
	// pressed, finger, from fingerAt in the page's window. ours says that the
	// app has it.
	shares   bool
	finger   platform.PointerID
	fingerAt platform.Point
	ours     bool
	// fingers are the ones pressed here, and whether the page may zoom with
	// each.
	fingers map[int]bool
	// last is the event of the last press or move and press where the last
	// press was; native, that the browser may drag with it (drag_js.go).
	last   js.Value
	press  platform.Point
	native bool
	// focusing: the browser gives the focus to host at a mousedown.
	focusing bool
	pinch    platform.Pinch // a touchpad's, in Safari
}

// listenInput follows the window's input.
func (w *Window) listenInput() {
	w.listenPointer()
	w.ls.on(w.host, "keydown", w.keyDown)
	w.ls.on(w.host, "keyup", w.keyUp)
	w.ls.on(w.host, "focusin", func(js.Value) { w.setFocused(true); w.b.pump() })
	w.ls.on(w.host, "focusout", func(e js.Value) {
		if w.acc.moving {
			// The element with the focus was removed or moved by the ARIA tree's
			// update: the window keeps the keyboard, and settleFocus puts it back.
			return
		}
		to := e.Get("relatedTarget")
		if to.Truthy() && w.host.Call("contains", to).Bool() {
			return
		}
		w.b.page.stops(true)
		if r, ok := w.b.handler.(InputReporter); ok && w.focused && document.Call("hasFocus").Bool() &&
			!(to.Truthy() && w.b.page.root.Call("contains", to).Bool()) {
			w.b.loop.Post(func() { r.FocusLeft(w) })
		}
		w.setFocused(false)
		w.b.pump()
	})
}

// listenPointer follows the pointer over the window.
func (w *Window) listenPointer() {
	p := &w.ptr
	p.buttons, p.fingers = map[int]platform.Buttons{}, map[int]bool{}
	p.shown = platform.CursorDefault
	c := w.pad
	on := func(event string, f func(e js.Value)) {
		p.ls.on(c, event, func(e js.Value) {
			if !w.b.dragTook(e) {
				f(e)
			}
		})
	}
	on("pointerdown", w.pointerDown)
	on("pointermove", w.pointerMove)
	on("pointerup", w.pointerUp)
	on("pointercancel", func(e js.Value) {
		delete(p.buttons, e.Get("pointerId").Int())
		delete(p.fingers, e.Get("pointerId").Int())
		w.f.end()
		if p.captionOf(e) {
			p.caption = false
			return
		}
		w.pointer(e, platform.PointerCancel, platform.ButtonNone, 0)
		w.b.pump()
	})
	// A finger is over the window only while it is down, which its down and
	// up say.
	on("pointerenter", func(e js.Value) {
		if e.Get("pointerType").String() == "touch" {
			return
		}
		w.pointer(e, platform.PointerEnter, platform.ButtonNone, p.buttons[e.Get("pointerId").Int()]&domButtons(e))
		w.b.pump()
	})
	on("pointerleave", func(e js.Value) {
		if e.Get("pointerType").String() == "touch" {
			return
		}
		w.pointer(e, platform.PointerLeave, platform.ButtonNone, 0)
		w.b.pump()
	})
	// The browser moves the focus and starts a selection at a mousedown,
	// which a touch sends after its pointerup too; the window has moved
	// the focus itself. It drags nothing after one that is prevented, nor when
	// the focus it moves goes on to another element, so that waits.
	p.ls.on(c, "mousedown", func(e js.Value) {
		if e.Get("detail").Int() > 1 {
			w.setNative(false) // Chromium drags nothing with a second click
		}
		if !p.native {
			e.Call("preventDefault")
			return
		}
		p.focusing = true
		w.b.later(func() { p.focusing = false })
	})
	p.ls.on(c, "dragstart", w.dragStart)
	p.ls.on(c, "dragend", w.dragEnd)
	p.ls.on(c, "mouseup", func(e js.Value) {
		if e.Get("button").Int() >= 3 && p.sideUsed {
			e.Call("preventDefault") // the browser goes back or forward here
		}
	})
	p.ls.on(c, "contextmenu", func(e js.Value) { e.Call("preventDefault") })
	p.ls.on(c, "wheel", w.wheel)
	p.ls.on(c, "touchstart", w.touchMove)
	p.ls.on(c, "touchmove", w.touchMove)
	for _, name := range []string{"gesturestart", "gesturechange"} {
		p.ls.on(c, name, w.safariPinch)
	}
	w.listenDrops(&p.ls, c)
}

// domButtons is the set of held buttons, whose bits are platform.Buttons'.
func domButtons(e js.Value) platform.Buttons { return platform.Buttons(e.Get("buttons").Int() & 31) }

// domButton maps MouseEvent.button.
func domButton(n int) platform.PointerButton {
	switch n {
	case 0:
		return platform.ButtonPrimary
	case 1:
		return platform.ButtonMiddle
	case 2:
		return platform.ButtonSecondary
	case 3:
		return platform.ButtonBack
	case 4:
		return platform.ButtonForward
	}
	return platform.ButtonNone
}

func eventMods(e js.Value) platform.Modifiers {
	return domMods(e.Get("shiftKey").Bool(), e.Get("ctrlKey").Bool(), e.Get("altKey").Bool(), e.Get("metaKey").Bool(),
		e.Get("getModifierState").Truthy() && e.Call("getModifierState", "AltGraph").Bool())
}

// pointer queues a pointer event.
func (w *Window) pointer(e js.Value, a platform.PointerAction, b platform.PointerButton, held platform.Buttons) {
	ev := platform.PointerEvent{Action: a, Button: b, Buttons: held, Pos: eventPoint(e, "offsetX", "offsetY"),
		Mods: eventMods(e), Time: w.b.eventTime(e)}
	switch e.Get("pointerType").String() {
	case "touch":
		ev.Kind, ev.ID = platform.PointerTouch, platform.PointerID(e.Get("pointerId").Int())
	case "pen":
		ev.Kind, ev.ID = platform.PointerPen, platform.PointerID(e.Get("pointerId").Int())
	}
	if ev.Kind == platform.PointerMouse && w.b.lock.mouse(w, e, &ev) {
		return
	}
	w.b.loop.QueuePointer(w, ev)
}

// captionOf reports whether e's pointer has a press in a caption region.
func (p *pointers) captionOf(e js.Value) bool {
	return p.caption && p.captionID == e.Get("pointerId").Int()
}

func (w *Window) pointerDown(e js.Value) {
	p := &w.ptr
	id := e.Get("pointerId").Int()
	if p.captionOf(e) {
		w.endCaption()
	}
	w.setNative(false)
	btn, held := domButton(e.Get("button").Int()), domButtons(e)
	at := eventPoint(e, "offsetX", "offsetY")
	if e.Get("pointerType").String() == "touch" {
		p.finger, p.fingerAt, p.ours = platform.PointerID(id), eventPoint(e, "clientX", "clientY"), false
		w.sharePage()
	}
	w.takeFocus()
	if !w.b.lock.locks(w) && w.framePress(e, at, btn) {
		w.b.pump()
		return
	}
	p.buttons[id], p.last, p.press = held, e, at
	// A touch is captured by its target already.
	_ = try(func() { w.pad.Call("setPointerCapture", id) })
	w.pointer(e, platform.PointerDown, btn, held)
	w.b.pump()
	if r, ok := w.b.handler.(InputReporter); ok && btn == platform.ButtonPrimary && e.Get("pointerType").String() == "mouse" {
		w.setNative(r.PressDrags(w))
	}
	if e.Get("pointerType").String() == "touch" {
		r, ok := w.b.handler.(InputReporter)
		p.fingers[id] = !ok || r.TouchZooms(w, platform.PointerID(id))
	}
}

func (w *Window) pointerMove(e js.Value) {
	p := &w.ptr
	id, held := e.Get("pointerId").Int(), domButtons(e)
	if p.captionOf(e) {
		if held != 0 {
			w.f.dragTo(e)
			return
		}
		w.endCaption()
	}
	was, ours := p.buttons[id]
	if !ours {
		held = 0
	}
	p.last = e
	if was == held {
		if held == 0 {
			w.showCursor(w.cursorAt(eventPoint(e, "offsetX", "offsetY")))
		}
		w.pointer(e, platform.PointerMove, platform.ButtonNone, held)
		w.b.pump()
		return
	}
	// Another button went down or up while one is held.
	p.buttons[id] = held
	for b := platform.ButtonPrimary; b <= platform.ButtonForward; b++ {
		switch m := b.Mask(); {
		case held&m != 0 && was&m == 0:
			was |= m
			w.pointer(e, platform.PointerDown, b, was)
		case held&m == 0 && was&m != 0:
			was &^= m
			w.pointer(e, platform.PointerUp, b, was)
		}
	}
	w.b.pump()
	p.sideUsed = w.b.used(true)
}

func (w *Window) pointerUp(e js.Value) {
	p := &w.ptr
	id := e.Get("pointerId").Int()
	delete(p.fingers, id)
	if p.captionOf(e) {
		p.caption = false
		at := eventPoint(e, "offsetX", "offsetY")
		if w.f != nil {
			w.f.drag.on = false
		}
		if dx, dy := at.X-p.captionAt.X, at.Y-p.captionAt.Y; w.f == nil && dx*dx+dy*dy <= platform.CaptionDragThreshold*platform.CaptionDragThreshold ||
			w.f != nil && !w.f.moved {
			w.b.loop.Enqueue(w, platform.CaptionClickEvent{Pos: at, Time: w.b.eventTime(e)})
		}
		w.b.pump()
		return
	}
	held := domButtons(e)
	if _, pressed := p.buttons[id]; !pressed {
		return // its press was the frame's
	}
	delete(p.buttons, id)
	w.pointer(e, platform.PointerUp, domButton(e.Get("button").Int()), held)
	w.b.pump()
	p.sideUsed = w.b.used(true)
	if e.Get("pointerType").String() == "touch" {
		w.text.showKeyboard()
	}
}

// sharePage has a finger scroll the page where the app has no use for it, if
// there is anything to scroll around the app. It is called when that may have
// changed: the browser reads touch-action before it tells of a press, so what
// is found at one is for the next.
func (w *Window) sharePage() {
	p := &w.ptr
	scrolls := w.b.page.scrolls()
	if scrolls == p.shares {
		return
	}
	p.shares = scrolls
	if scrolls {
		setCSS(w.pad, "touch-action", "manipulation")
	} else {
		setCSS(w.pad, "touch-action", "pinch-zoom")
	}
}

// touchMove keeps a finger from scrolling the page when the app has a use for
// it. Two fingers zoom the page, unless the touch-action where one of them was
// pressed keeps that for the app. A touchstart comes after its pointerdown, so
// the app knows already what is under the finger; it is prevented only for a
// second one, as Safari does not click after it.
func (w *Window) touchMove(e js.Value) {
	p := &w.ptr
	fingers := e.Get("touches")
	if !e.Get("cancelable").Bool() {
		return // the browser scrolls or zooms with it already
	}
	if fingers.Length() != 1 {
		for _, zooms := range p.fingers {
			if !zooms {
				e.Call("preventDefault")
				return
			}
		}
		return
	}
	if !p.shares || e.Get("type").String() == "touchstart" {
		return
	}
	if !p.ours {
		at := eventPoint(fingers.Index(0), "clientX", "clientY")
		r, ok := w.b.handler.(InputReporter)
		p.ours = !ok || p.caption && w.f != nil ||
			r.TouchUsed(w, p.finger, platform.Point{X: at.X - p.fingerAt.X, Y: at.Y - p.fingerAt.Y})
	}
	if p.ours {
		e.Call("preventDefault")
	}
}

// framePress takes a press that is the window's frame's: in a caption or
// resize region of the app, or on the edge of a frameless window.
func (w *Window) framePress(e js.Value, at platform.Point, btn platform.PointerButton) bool {
	p := &w.ptr
	edge := w.resizeEdge(at)
	kind := platform.HitTest(w.regions, at)
	if edge == 0 && kind != platform.HitCaption || edge != 0 && btn != platform.ButtonPrimary {
		return false
	}
	p.caption, p.captionID, p.captionAt = true, e.Get("pointerId").Int(), at
	// So that the release is known wherever it is.
	_ = try(func() { w.pad.Call("setPointerCapture", p.captionID) })
	if btn != platform.ButtonPrimary {
		return true
	}
	if w.f == nil {
		return true // the page's window does not move
	}
	w.f.moved = false
	if edge == 0 && w.f.clicks.Press(w.b.eventTime(e), at, w.b.settings.now) {
		w.f.moved = true // the second click is no caption click
		w.f.toggleMaximized()
		return true
	}
	w.f.startDrag(e, w.pad, edge)
	return true
}

// endCaption forgets a press in a caption region whose release never came.
func (w *Window) endCaption() {
	w.ptr.caption = false
	w.f.end()
}

// resizeEdge returns the edge a press at p resizes, 0 for none: the band of
// a frameless window, or the app's own handles.
func (w *Window) resizeEdge(p platform.Point) platform.Edge {
	if w.f == nil || w.opts.FixedSize || w.f.maximized {
		return 0
	}
	if w.opts.Frameless && !w.opts.Transparent {
		if e := platform.ResizeEdge(p, w.Metrics().Size); e != 0 {
			return e
		}
	}
	return platform.HitEdge(w.regions, p)
}

// cursorAt is the cursor at p: the app's, or that of a resize.
func (w *Window) cursorAt(p platform.Point) platform.Cursor {
	if e := w.resizeEdge(p); e != 0 {
		return e.Cursor()
	}
	return w.cursor
}

// wheel gives the scroll to the app, and leaves it to the page when the app
// has nothing that scrolls. With Ctrl, which a touchpad's pinch comes with, it
// zooms the page unless a handler of the app prevents it.
func (w *Window) wheel(e js.Value) {
	size := w.Metrics().Size
	// The mode first: see domWheel.split.
	d := domWheel{Mode: e.Get("deltaMode").Int(), PageW: size.W, PageH: size.H, Ctrl: e.Get("ctrlKey").Bool()}
	d.DX, d.DY = e.Get("deltaX").Float(), e.Get("deltaY").Float()
	d.LegacyX, d.LegacyY = number(e.Get("wheelDeltaX"), math.NaN()), number(e.Get("wheelDeltaY"), math.NaN())
	ev := platform.ScrollEvent{Pos: eventPoint(e, "offsetX", "offsetY"), Mods: eventMods(e), Time: w.b.eventTime(e)}
	if w.b.lock.locks(w) {
		ev.Pos = w.b.lock.at
	}
	ev.Steps, ev.Delta = d.split()
	w.b.loop.Enqueue(w, ev)
	w.b.pump()
	if w.b.used(!d.Ctrl) {
		e.Call("preventDefault")
	}
}

// safariPinch gives the app a touchpad's pinch in Safari on macOS, which tells
// of it with events of its own (GestureEvent, whose scale is since it began)
// and not with the wheel. On iOS they are of the fingers, which the app has.
func (w *Window) safariPinch(e js.Value) {
	p := &w.ptr
	if len(p.fingers) != 0 {
		return
	}
	if e.Get("type").String() == "gesturestart" {
		p.pinch.Begin()
	}
	at := w.padPoint(eventPoint(e, "clientX", "clientY")) // it has no offsetX
	ev, ok := p.pinch.To(at, number(e.Get("scale"), 1), eventMods(e), w.b.eventTime(e))
	if !ok {
		return
	}
	w.b.loop.Enqueue(w, ev)
	w.b.pump()
	if w.b.used(false) {
		e.Call("preventDefault")
	}
}

// readKey reads a KeyboardEvent.
func readKey(e js.Value) domKey {
	str := func(name string) string {
		if v := e.Get(name); v.Type() == js.TypeString {
			return v.String()
		}
		return "" // autofill sends events without a key
	}
	return domKey{Code: str("code"), Key: str("key"), KeyCode: int(number(e.Get("keyCode"), 0)), Composing: e.Get("isComposing").Truthy(),
		Shift: e.Get("shiftKey").Truthy(), Ctrl: e.Get("ctrlKey").Truthy(), Alt: e.Get("altKey").Truthy(), Meta: e.Get("metaKey").Truthy(),
		AltGraph: e.Get("getModifierState").Truthy() && e.Call("getModifierState", "AltGraph").Bool()}
}

func (w *Window) keyDown(e js.Value) {
	k := readKey(e)
	if d := w.b.drag; d != nil && !d.native && k.Key == "Escape" {
		e.Call("preventDefault")
		w.b.endDrag(platform.DropNone)
		return
	}
	w.text.left = false
	if k.ime() || k.Key == "" {
		return // its text comes from the text field
	}
	w.b.page.stops(true)
	ev := k.event(platform.KeyPress, e.Get("repeat").Truthy())
	ev.Time = w.b.eventTime(e)
	paste := pasteKey(ev, w.b.flavor)
	if paste {
		w.b.clip.expectPaste()
	}
	if w.key(ev) {
		w.b.pump()
	}
	switch {
	case paste && w.b.clip.pasting():
		// The paste event that follows carries the data.
	case w.b.used(keepsWithoutReporter(ev)):
		e.Call("preventDefault")
	case ev.Key == platform.KeyTab && ev.Mods&^platform.ModShift == 0:
		// The browser goes to what follows the app in the page.
		w.b.page.stops(false)
	default:
		// The app left the key, so what the browser does with it in the
		// hidden input is not the app's either.
		w.text.left, w.text.leftAt = true, w.b.Now()
	}
}

func (w *Window) keyUp(e js.Value) {
	k := readKey(e)
	if k.Key == "" {
		return
	}
	ev := k.event(platform.KeyRelease, false)
	ev.Time = w.b.eventTime(e)
	sent := w.key(ev)
	if ev.Key == platform.KeyMeta && w.b.flavor == platform.FlavorMac {
		// macOS sends browsers no release of the keys pressed with
		// Command.
		for _, r := range w.held.ReleaseAll(ev.Time) {
			if isModifier(r.Key) {
				r.Action, r.Synthetic = platform.KeyPress, false
				w.held.Accept(r) // still held
				continue
			}
			w.b.loop.Enqueue(w, r)
			sent = true
		}
	}
	if sent {
		w.b.pump()
	}
}

// key queues a key event if the contract allows it, and reports whether it
// did.
func (w *Window) key(ev platform.KeyEvent) bool {
	if !w.held.Accept(ev) {
		return false
	}
	w.b.loop.Enqueue(w, ev)
	return true
}

// press sends the app a key that has no KeyboardEvent, down and up.
func (w *Window) press(code platform.KeyCode, key platform.Key, mods platform.Modifiers) {
	ev := platform.KeyEvent{Action: platform.KeyPress, Code: code, Key: key, Location: code.Location(), Mods: mods, Time: w.b.Now()}
	if !key.IsNamed() {
		ev.Text = string(key)
	}
	w.b.loop.Enqueue(w, ev)
	ev.Action, ev.Text = platform.KeyRelease, ""
	w.b.loop.Enqueue(w, ev)
}
