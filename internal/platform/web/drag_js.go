package web

import (
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall/js"
	"time"

	"github.com/kuronosu/tela/internal/platform"
)

// The drags the app starts. A browser starts one by itself, from an element
// with the draggable attribute, some pixels after the press, and takes the
// data only within the dragstart event. So pad has the attribute during the
// presses of a mouse that core may make a drag of ([InputReporter]), and
// dragstart gets what the app gave to StartDrag, which core calls while it
// handles the same movement. It is the only way out of the page.
//
// No finger and no pen starts one that way: a browser wants a long press
// first, or starts none. Their drags, and those of a mouse that a browser does
// not start, are made here from the pointer's events, inside the page.

// appDrag is the drag of StartDrag.
type appDrag struct {
	w       *Window
	data    platform.Data
	types   []string
	allowed platform.DropEffect
	id      int            // of its pointer
	image   js.Value       // a canvas
	hot     platform.Point // the point of it under the pointer
	// native: the browser carries it, from its dragstart on.
	native, on bool
	// effect is what a drop on a window of the app did.
	dropped bool
	effect  platform.DropEffect
}

// dragReach is a distance from the press, in pixels, at which core has made a
// drag of a mouse's (gesture.MouseSlop is 4).
const dragReach = 5

// setNative leaves the browser the press of a mouse, to start a drag with, or
// not.
func (w *Window) setNative(on bool) {
	if p := &w.ptr; p.native != on {
		p.native = on
		w.pad.Set("draggable", on)
	}
}

// StartDrag: see platform.Window.
func (w *Window) StartDrag(opts platform.DragOptions) error {
	platform.CheckDragOptions(opts)
	b, p := w.b, &w.ptr
	if w.Closed() || b.drag != nil || !p.last.Truthy() {
		return platform.ErrNoGrab
	}
	d := &appDrag{w: w, data: opts.Data.Clone(), allowed: opts.Allowed, id: p.last.Get("pointerId").Int(),
		native: p.native && p.last.Get("pointerType").String() == "mouse"}
	if p.buttons[d.id] == 0 {
		return platform.ErrNoGrab
	}
	d.types = d.data.Types()
	d.picture(opts)
	delete(p.buttons, d.id)
	b.drag = d
	w.pointer(p.last, platform.PointerCancel, platform.ButtonNone, 0)
	if !d.native {
		if _, finger := p.fingers[d.id]; finger {
			p.fingers[d.id], p.ours = false, true // the page neither zooms nor scrolls
		}
		setCSS(d.image, "z-index", "2147483647")
		d.follow(p.last)
	}
	return nil
}

// picture makes the image of the drag, behind the app: a browser takes the
// picture of an element of the page.
func (d *appDrag) picture(opts platform.DragOptions) {
	d.image = element("canvas", "position", "fixed", "left", "0", "top", "0", "z-index", "-1", "pointer-events", "none")
	img := opts.Image
	if img == nil { // else the browser shows the whole app
		d.image.Set("width", 1)
		d.image.Set("height", 1)
	} else {
		size, scale := img.Rect.Size(), d.w.Metrics().Scale
		d.image.Set("width", size.X)
		d.image.Set("height", size.Y)
		setCSS(d.image, "width", px(float64(size.X)/scale), "height", px(float64(size.Y)/scale))
		d.hot = platform.Point{X: float32(float64(opts.Hotspot.X) / scale), Y: float32(float64(opts.Hotspot.Y) / scale)}
		img = straight(img)
		d.w.b.staging.put(d.image.Call("getContext", "2d"), img, img.Rect)
	}
	d.w.b.page.container.Call("appendChild", d.image)
}

// dragStart is the browser's dragstart. It may come before the app's own, as
// a browser drags after fewer pixels than core: the pointer is given to the
// app where core drags too, that is a pixel or two ahead.
func (w *Window) dragStart(e js.Value) {
	b, p := w.b, &w.ptr
	if b.drag == nil && p.native && p.last.Truthy() {
		x, y := p.at.X-p.press.X, p.at.Y-p.press.Y
		if n := float32(math.Hypot(float64(x), float64(y))); n > 0 && n < dragReach {
			at := platform.Point{X: p.press.X + x/n*dragReach, Y: p.press.Y + y/n*dragReach}
			b.loop.QueuePointer(w, platform.PointerEvent{Action: platform.PointerMove, Buttons: p.buttons[p.last.Get("pointerId").Int()],
				Pos: at, Mods: eventMods(e), Time: b.eventTime(e)})
			b.pump()
		}
	}
	d := b.drag
	if d == nil || d.w != w || !d.native {
		e.Call("preventDefault") // the press goes on, and the browser drags no more with it
		w.setNative(false)
		return
	}
	d.on = true
	dt := e.Get("dataTransfer")
	dt.Set("effectAllowed", effectAllowed(d.allowed))
	text, file := outgoing(d.data)
	for _, t := range text {
		dt.Call("setData", domType(t.Type), string(t.Bytes))
	}
	if url := b.downloadURL(file, d.data); url != "" {
		dt.Call("setData", "DownloadURL", url)
	}
	dt.Call("setDragImage", d.image, d.hot.X, d.hot.Y)
	b.later(func() { d.image.Call("remove") }) // the browser has its picture
}

// maxDragFile bounds the file that a drag gives to other programs, which is
// read before anybody asks for it.
const maxDragFile = 32 << 20

// downloadURL is what Chromium's DownloadURL type takes, which gives a file to
// the system: that at path, or the picture of data; empty for none.
func (b *Backend) downloadURL(path string, data platform.Data) string {
	content, picture := data.Get(platform.MIMEPNG)
	switch {
	case path != "":
		st, err := os.Stat(path)
		if err != nil || !st.Mode().IsRegular() || st.Size() > maxDragFile {
			return ""
		}
		if content, err = os.ReadFile(path); err != nil {
			return ""
		}
	case picture:
		path = "image.png"
	default:
		return ""
	}
	parts := global.Get("Array").New()
	parts.Call("push", fromBytes(content))
	url := global.Get("URL").Call("createObjectURL", global.Get("Blob").New(parts, props("type", mimeOf(path)))).String()
	// The system may ask for it after the drop.
	time.AfterFunc(time.Minute, func() { global.Get("URL").Call("revokeObjectURL", url) })
	return mimeOf(path) + ":" + strings.ReplaceAll(filepath.Base(path), ":", "-") + ":" + url
}

// dragEnd is the browser's dragend.
func (w *Window) dragEnd(e js.Value) {
	d := w.b.drag
	if d == nil || d.w != w || !d.on {
		return
	}
	if !d.dropped {
		d.effect = dropAllowed(e.Get("dataTransfer").Get("dropEffect").String()) & d.allowed
	}
	w.b.endDrag(d.effect)
}

// endDrag ends the app's drag, if there is one, and tells its window.
func (b *Backend) endDrag(effect platform.DropEffect) {
	d := b.drag
	if d == nil {
		return
	}
	b.drag = nil
	d.image.Call("remove")
	b.leaveDrops(nil)
	b.loop.Enqueue(d.w, platform.DragDoneEvent{Effect: effect})
	b.pump()
}

// dragTook reports whether a pointer's event is the drag's, and not the app's,
// and moves with it a drag that the browser does not carry.
func (b *Backend) dragTook(e js.Value) bool {
	d := b.drag
	if d == nil || e.Get("pointerId").Int() != d.id {
		return false
	}
	switch e.Get("type").String() {
	case "pointerdown": // the browser did not tell its end
		b.endDrag(platform.DropNone)
		return false
	case "pointermove":
		if !d.native {
			d.follow(e)
		} else if !d.on && domButtons(e) == 0 {
			b.endDrag(platform.DropNone)
		}
	case "pointerup":
		delete(d.w.ptr.fingers, d.id)
		if d.native {
			if !d.on { // released before the browser dragged it
				b.endDrag(platform.DropNone)
			}
			break
		}
		if w, ev, effect := d.follow(e); effect != platform.DropNone {
			d.drop(w, ev)
		}
		b.endDrag(d.effect)
	case "pointercancel":
		delete(d.w.ptr.fingers, d.id)
		if !d.on { // else the browser took the pointer for the drag
			b.endDrag(platform.DropNone)
		}
	}
	return true
}

// event gives ev what is known of the drag over a window.
func (d *appDrag) event(ev platform.DragEvent) platform.DragEvent {
	ev.Types, ev.Allowed, ev.FromApp = slices.Clone(d.types), d.allowed, true
	return ev
}

// follow takes a drag that the browser does not carry to the pointer of e. It
// returns the window there, with the event and what the app answers.
func (d *appDrag) follow(e js.Value) (*Window, platform.DragEvent, platform.DropEffect) {
	b, at := d.w.b, eventPoint(e, "clientX", "clientY")
	setCSS(d.image, "left", px(float64(at.X-d.hot.X)), "top", px(float64(at.Y-d.hot.Y)))
	el := document.Call("elementFromPoint", at.X, at.Y)
	for _, w := range b.loop.Windows() {
		if w.pad.Equal(el) {
			ev := d.event(platform.DragEvent{Pos: w.padPoint(at), Mods: eventMods(e), Time: b.eventTime(e)})
			return w, ev, w.dragTo(ev)
		}
	}
	b.leaveDrops(nil)
	return nil, platform.DragEvent{}, platform.DropNone
}

// drop gives w the data of the drag.
func (d *appDrag) drop(w *Window, ev platform.DragEvent) {
	ev.Data = d.data.Select(platform.DropTypes(ev.Types, w.drop.want)).Clone()
	d.effect = w.takeDrop(ev)
	d.dropped = true
}

// padPoint is a point of the page's window in w's content.
func (w *Window) padPoint(p platform.Point) platform.Point {
	box := w.pad.Call("getBoundingClientRect")
	return platform.Point{X: p.X - float32(box.Get("left").Float()), Y: p.Y - float32(box.Get("top").Float())}
}

// dragTo gives w the drag over it, which leaves the others, and returns the
// effect that the app answers.
func (w *Window) dragTo(ev platform.DragEvent) platform.DropEffect {
	w.b.leaveDrops(w)
	ev.Action = platform.DragOver
	if !w.drop.on {
		w.drop = dropState{on: true}
		ev.Action = platform.DragEnter
	}
	w.drop.last = ev
	w.b.loop.QueueDrag(w, ev)
	w.b.pump()
	return w.drop.answer()
}

// leaveDrops ends the drag over the windows but one: a browser tells the new
// one first, and may tell the old one nothing.
func (b *Backend) leaveDrops(but *Window) {
	for _, w := range slices.Clone(b.loop.Windows()) {
		if w == but || !w.drop.on {
			continue
		}
		ev := w.drop.last
		ev.Action = platform.DragLeave
		b.loop.QueueDrag(w, ev)
		b.loop.Post(func() { w.drop = dropState{} })
		b.pump()
	}
}

// takeDrop gives w a drop and returns the effect that it had.
func (w *Window) takeDrop(ev platform.DragEvent) (effect platform.DropEffect) {
	ev.Action = platform.DragDrop
	w.b.loop.QueueDrag(w, ev)
	w.b.loop.Post(func() { effect, w.drop = w.drop.answer(), dropState{} })
	w.b.pump()
	return effect
}
