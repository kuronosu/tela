package web

import (
	"fmt"
	"image"
	"math"
	"syscall/js"

	"github.com/kuronosu/tela/internal/platform"
)

// frame is what a window that is not the main one has in the page: a box
// with a title bar over the main window, which the user moves by it and
// resizes by its edges. A page is one window for the system, and a popup
// (window.open) is another page: it would need the program again.
type frame struct {
	w     *Window
	el    js.Value
	bar   js.Value // nil (undefined) for a frameless window
	title js.Value
	ls    listeners

	// x and y are the content's corner in the page's element, in CSS
	// pixels, and size its size as asked; shown is what they came to.
	x, y      float64
	size      platform.Size
	maximized bool
	placed    bool
	drag      dragState
	clicks    platform.CaptionClicks
	moved     bool // the drag of a caption region left the threshold
}

const (
	barHeight = 32
	// barKeep is how much of a frame stays inside the page.
	barKeep = 64
	// grip is the width of the edges that resize, outside the content.
	grip = 6
)

// openFrame makes the window's frame and returns its first metrics.
func (w *Window) openFrame() platform.Metrics {
	f := &frame{w: w, size: w.opts.Size, maximized: w.opts.Maximized}
	w.f = f
	f.el = element("div", "position", "absolute", "left", "0", "top", "0", "color-scheme", "light dark",
		"font", "13px system-ui, sans-serif")
	f.el.Call("setAttribute", "role", "dialog")
	if w.opts.Modal {
		f.el.Call("setAttribute", "aria-modal", "true")
	}
	if !w.opts.Frameless {
		f.makeBar()
	}
	setCSS(f.el, "box-shadow", "0 0 0 1px color-mix(in srgb, CanvasText 20%, transparent), 0 12px 32px rgb(0 0 0 / 0.35)")
	f.setTitle(w.opts.Title)
	f.setColors(w.opts.TitleBar)
	f.el.Call("appendChild", w.host)
	root := w.b.page.root
	root.Call("insertBefore", f.el, w.b.page.last)
	if w.opts.HasPosition {
		s := pixelRatio()
		f.x, f.y, f.placed = float64(w.opts.Position.X)/s, float64(w.opts.Position.Y)/s, true
	}
	w.raise()
	m := f.metrics()
	w.place()
	return m
}

func (f *frame) makeBar() {
	w := f.w
	if !w.opts.FixedSize {
		// Behind the content, and wider: its edges are the resize handles.
		g := element("div", "position", "absolute", "inset", px(-grip), "z-index", "-1", "touch-action", "none")
		f.el.Call("appendChild", g)
		f.ls.on(g, "pointermove", func(e js.Value) {
			if f.drag.on {
				f.dragTo(e)
				return
			}
			setCSS(g, "cursor", f.edgeAt(e).Cursor().String())
		})
		f.ls.on(g, "pointerdown", func(e js.Value) {
			if edge := f.edgeAt(e); edge != 0 {
				e.Call("preventDefault")
				w.takeFocus()
				f.startDrag(e, g, edge)
			}
		})
		f.ls.on(g, "lostpointercapture", func(js.Value) { f.drag.on = false })
	}
	f.bar = element("div", "position", "absolute", "left", "0", "top", "0", "width", "100%", "height", px(barHeight),
		"display", "flex", "align-items", "center", "gap", "8px", "padding-left", "12px", "box-sizing", "border-box",
		"background", "Canvas", "color", "CanvasText", "user-select", "none", "-webkit-user-select", "none",
		"touch-action", "none", "cursor", "default")
	f.title = element("div", "flex", "1", "overflow", "hidden", "white-space", "nowrap", "text-overflow", "ellipsis", "font-weight", "600")
	f.title.Set("id", w.id+"title")
	f.el.Call("setAttribute", "aria-labelledby", w.id+"title")
	x := element("button", "all", "unset", "width", "32px", "height", "100%", "text-align", "center", "cursor", "default", "font-size", "16px")
	x.Set("textContent", "×")
	x.Set("tabIndex", -1)
	x.Call("setAttribute", "aria-label", "Close")
	f.bar.Call("append", f.title, x)
	f.el.Call("appendChild", f.bar)
	f.ls.on(x, "pointerdown", func(e js.Value) { e.Call("stopPropagation") })
	f.ls.on(x, "click", func(js.Value) {
		w.b.loop.Enqueue(w, platform.CloseRequestedEvent{})
		w.b.pump()
	})
	f.ls.on(f.bar, "pointerdown", func(e js.Value) {
		e.Call("preventDefault")
		if e.Get("button").Int() != 0 {
			return
		}
		w.takeFocus()
		if f.clicks.Press(w.b.eventTime(e), eventPoint(e, "clientX", "clientY"), w.b.settings.now) {
			f.toggleMaximized()
			w.b.pump()
			return
		}
		f.startDrag(e, f.bar, 0)
		w.b.pump()
	})
	f.ls.on(f.bar, "pointermove", func(e js.Value) { f.dragTo(e) })
	f.ls.on(f.bar, "lostpointercapture", func(js.Value) { f.drag.on = false })
	f.ls.on(f.bar, "contextmenu", func(e js.Value) { e.Call("preventDefault") })
}

func (f *frame) toggleMaximized() {
	if !f.w.opts.FixedSize {
		f.w.SetMaximized(!f.maximized)
	}
}

func (f *frame) setTitle(title string) {
	if f.title.Truthy() {
		f.title.Set("textContent", title)
	} else {
		f.el.Call("setAttribute", "aria-label", title)
	}
}

func (f *frame) setColors(c platform.TitleBarColors) {
	if !f.bar.Truthy() {
		return
	}
	css := func(c platform.WindowColor, or string) string {
		if !c.Set {
			return or
		}
		return fmt.Sprintf("rgb(%d %d %d)", c.R, c.G, c.B)
	}
	setCSS(f.bar, "background", css(c.Background, "Canvas"), "color", css(c.Text, "CanvasText"))
}

func (f *frame) release() {
	f.ls.release()
	f.el.Call("remove")
}

// barH is the height of the title bar over the content.
func (f *frame) barH() float64 {
	if f.bar.Truthy() {
		return barHeight
	}
	return 0
}

// metrics is the content's size and scale now: its size as asked, inside the
// limits and the page.
func (f *frame) metrics() platform.Metrics {
	scale := pixelRatio()
	page := f.w.b.page.size()
	size := f.w.opts.ClampSize(f.size)
	if f.maximized {
		size = platform.Size{W: page.W, H: page.H - float32(f.barH())}
	}
	return platform.Metrics{Size: platform.LogicalSize(physical(size, scale), scale), Scale: scale}
}

// place puts the frame where it goes, and configures the window.
func (w *Window) place() {
	f := w.f
	m, page := f.metrics(), w.b.page.size()
	pw, ph := float64(page.W), float64(page.H)
	cw, ch, bar := float64(m.Size.W), float64(m.Size.H), f.barH()
	if !f.placed {
		// Over its parent's middle, else the page's.
		f.placed = true
		ox, oy, ow, oh := 0., 0., pw, ph
		if p := w.parent; p != nil && p.f != nil {
			s := p.f.metrics().Size
			ox, oy, ow, oh = p.f.x, p.f.y, float64(s.W), float64(s.H)
		}
		f.x, f.y = ox+(ow-cw)/2, max(oy+(oh-ch)/2, bar)
	}
	x, y := f.x, f.y
	if f.maximized {
		x, y = 0, bar
	} else {
		x = min(max(x, barKeep-cw), pw-barKeep)
		y = max(min(y, ph), bar)
		f.x, f.y = x, y
	}
	x, y = roundTo(x, m.Scale), roundTo(y, m.Scale)
	setCSS(f.el, "transform", fmt.Sprintf("translate(%gpx,%gpx)", x, y-bar), "width", px(cw), "height", px(ch+bar))
	setCSS(w.host, "left", "0", "top", px(bar), "width", px(cw), "height", px(ch))
	w.b.loop.Reconfigure(w, m)
	w.updateState()
}

// position is the content's corner in device pixels of the page's element.
func (f *frame) position(scale float64) image.Point {
	x, y := f.x, f.y
	if f.maximized {
		x, y = 0, f.barH()
	}
	return image.Pt(int(math.Round(x*scale)), int(math.Round(y*scale)))
}

// raise puts the window over the other frames, its children over it.
func (w *Window) raise() {
	if w.f != nil {
		w.b.windows.z++
		w.z = w.b.windows.z
		setCSS(w.f.el, "z-index", fmt.Sprint(w.z))
	}
	for _, c := range w.children {
		c.raise()
	}
}

// dragState is a move (edge 0) or a resize of a frame by the pointer.
type dragState struct {
	on     bool
	edge   platform.Edge
	px, py float64 // where the pointer started
	x, y   float64 // the frame's place and size then
	size   platform.Size
}

// startDrag starts a move or resize with the press e, which target
// captures.
func (f *frame) startDrag(e, target js.Value, edge platform.Edge) {
	if f.maximized {
		return
	}
	f.drag = dragState{on: true, edge: edge, px: e.Get("clientX").Float(), py: e.Get("clientY").Float(),
		x: f.x, y: f.y, size: f.metrics().Size}
	target.Call("setPointerCapture", e.Get("pointerId"))
}

// dragTo follows the pointer.
func (f *frame) dragTo(e js.Value) {
	if f == nil || !f.drag.on {
		return
	}
	d := &f.drag
	dx, dy := e.Get("clientX").Float()-d.px, e.Get("clientY").Float()-d.py
	if d.edge == 0 {
		if dx*dx+dy*dy > platform.CaptionDragThreshold*platform.CaptionDragThreshold {
			f.clicks.Reset()
			f.moved = true
		}
		f.x, f.y = d.x+dx, d.y+dy
	} else {
		s := d.size
		if d.edge&platform.EdgeLeft != 0 {
			dx = -dx
		} else if d.edge&platform.EdgeRight == 0 {
			dx = 0
		}
		if d.edge&platform.EdgeTop != 0 {
			dy = -dy
		} else if d.edge&platform.EdgeBottom == 0 {
			dy = 0
		}
		s.W, s.H = max(s.W+float32(dx), barKeep), max(s.H+float32(dy), barHeight)
		f.size = f.w.opts.ClampSize(s)
		// The other side stays where it is.
		if d.edge&platform.EdgeLeft != 0 {
			f.x = d.x + float64(d.size.W-f.size.W)
		}
		if d.edge&platform.EdgeTop != 0 {
			f.y = d.y + float64(d.size.H-f.size.H)
		}
	}
	f.w.place()
	f.w.b.pump()
}

// end drops the drag; f may be nil.
func (f *frame) end() {
	if f != nil {
		f.drag.on = false
	}
}

// edgeAt returns the edge a pointer event of the grip is on.
func (f *frame) edgeAt(e js.Value) platform.Edge {
	m := f.metrics().Size
	x, y := e.Get("offsetX").Float()-grip, e.Get("offsetY").Float()-grip
	w, h := float64(m.W), float64(m.H)+f.barH()
	const corner = 16
	var edge platform.Edge
	if x < 0 || y < 0 || x >= w || y >= h {
		if y < 0 || y < corner && (x < 0 || x >= w) {
			edge |= platform.EdgeTop
		}
		if y >= h || y >= h-corner && (x < 0 || x >= w) {
			edge |= platform.EdgeBottom
		}
		if x < 0 || x < corner && (y < 0 || y >= h) {
			edge |= platform.EdgeLeft
		}
		if x >= w || x >= w-corner && (y < 0 || y >= h) {
			edge |= platform.EdgeRight
		}
	}
	return edge
}
