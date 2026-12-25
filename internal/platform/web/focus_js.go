package web

import (
	"syscall/js"

	"github.com/kuronosu/tela/internal/platform"
)

// The keyboard focus. The DOM's is somewhere inside the window's host: on
// the hidden input while the app has a text field, on the element of the
// app's focused node while the ARIA tree is there, else on the host itself.
// All of them are out of the page's tab order: two empty elements before and
// after the app are in it, and a Tab that reaches one goes on inside the
// app, from its first or last tab stop. They leave the order while a Tab
// the app did not use goes out, or it would come back in.

// tabStop makes one of the two.
func tabStop() js.Value {
	el := element("div", "position", "absolute", "width", "1px", "height", "1px", "opacity", "0", "pointer-events", "none")
	el.Set("tabIndex", 0)
	return el
}

// stops puts the two tab stops in the page's order or takes them out.
func (p *page) stops(on bool) {
	if p.away == !on {
		return
	}
	p.away = !on
	i := 0
	if !on {
		i = -1
	}
	p.first.Set("tabIndex", i)
	p.last.Set("tabIndex", i)
}

// listen makes a focus that reaches a tab stop go on inside the app.
func (p *page) listen(b *Backend) {
	enter := func(mods platform.Modifiers) func(js.Value) {
		return func(js.Value) {
			w := b.windows.top()
			if w == nil {
				return
			}
			w.host.Call("focus", props("preventScroll", true))
			if w.focused {
				w.press(platform.CodeTab, platform.KeyTab, mods)
			}
			b.pump()
		}
	}
	b.ls.on(p.first, "focus", enter(0))
	b.ls.on(p.last, "focus", enter(platform.ModShift))
}

// top returns the window that takes the focus when none has it: the frame
// shown over the others, else the main one.
func (ws *windows) top() *Window {
	var top *Window
	for _, w := range ws.b.loop.Windows() {
		if w.visible && (top == nil || top.f == nil || w.f != nil && w.z > top.z) {
			top = w
		}
	}
	return top
}

func (ws *windows) focusTop() {
	if w := ws.top(); w != nil {
		w.takeFocus()
	}
}

// autofocus gives the app the keyboard when it starts, if it is the page and
// not a part of one, and nothing else has it.
func (ws *windows) autofocus() {
	b := ws.b
	if w := ws.top(); w != nil && document.Get("activeElement").Equal(document.Get("body")) {
		s := b.page.size()
		if float64(s.W) >= number(global.Get("innerWidth"), 0)-1 && float64(s.H) >= number(global.Get("innerHeight"), 0)-1 {
			w.takeFocus()
		}
	}
}

// modal returns the visible modal window over w, or w.
func (w *Window) modal() *Window {
	for _, c := range w.children {
		if c.opts.Modal && c.visible {
			return c.modal()
		}
	}
	return w
}

// takeFocus gives the window the DOM's focus, or the modal one over it.
func (w *Window) takeFocus() {
	w = w.modal()
	w.raise()
	if !w.hasFocus() {
		w.host.Call("focus", props("preventScroll", true))
	}
}

func (w *Window) hasFocus() bool {
	a := document.Get("activeElement")
	return a.Truthy() && w.host.Call("contains", a).Bool()
}

// setFocused tells the app that the window got or lost the keyboard.
func (w *Window) setFocused(on bool) {
	ws := &w.b.windows
	if w.focused == on || w.Closed() {
		return
	}
	if on {
		if o := ws.focused; o != nil {
			o.setFocused(false)
		}
		ws.focused = w
	} else {
		if ws.focused == w {
			ws.focused = nil
		}
		if w.b.lock.w == w {
			w.b.lock.end(true)
		}
		for _, r := range w.held.ReleaseAll(w.b.Now()) {
			w.b.loop.Enqueue(w, r)
		}
	}
	w.focused = on
	if !on {
		w.text.session()
	}
	w.b.loop.Enqueue(w, platform.FocusEvent{Focused: on})
	if on {
		w.text.session()
	}
}

// settleFocus puts the DOM's focus where the app's focus is.
func (w *Window) settleFocus() {
	if !w.focused || w.ptr.focusing {
		return
	}
	el := w.host
	if t := w.text.el(); t.Truthy() {
		el = t
	} else if a := w.acc.focusEl(); a.Truthy() {
		el = a
	}
	if !document.Get("activeElement").Equal(el) {
		w.acc.moving = true
		el.Call("focus", props("preventScroll", true))
		w.acc.moving = false
	}
}
