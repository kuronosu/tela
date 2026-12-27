package web

import (
	"fmt"
	"image"
	"math"
	"slices"
	"strconv"
	"syscall/js"
	"time"

	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/platform/internal/keyboard"
	"github.com/kuronosu/tela/internal/platform/internal/loop"
)

// Window is a window of the page: the app's element, or a frame that floats
// over it (frame_js.go).
type Window struct {
	loop.WindowState
	b        *Backend
	opts     platform.WindowOptions
	parent   *Window
	children []*Window
	id       string // prefixes the ids of its elements
	ls       listeners

	// host holds the canvas, the ARIA tree and the hidden input; it has the
	// DOM's focus when none of those need it. f is nil for the main window.
	host js.Value
	// canvas is the one that shows, in pad, which has the pointer's input: a
	// press goes on when another canvas takes the place of the one it began
	// over.
	canvas, pad js.Value
	pres        presenter
	f           *frame

	z          int // the order of the frames
	visible    bool
	presented  bool
	fullscreen bool
	cursor     platform.Cursor
	regions    []platform.HitRegion

	unsaved bool // the app has changes the user did not save
	focused bool
	held    keyboard.Held
	ptr     pointers
	text    textField
	acc     access
	drop    dropState

	observer js.Value
	onResize js.Func
}

var (
	_ platform.Window          = (*Window)(nil)
	_ platform.CanvasPresenter = (*Window)(nil)
	_ platform.UnsavedWindow   = (*Window)(nil)
)

// windows are the backend's windows.
type windows struct {
	b         *Backend
	main      *Window
	focused   *Window
	suspended bool
	created   int
	z         int
	ratio     js.Value // the media query that ends when devicePixelRatio changes
	ratioLs   listeners
}

func (ws *windows) open(opts platform.WindowOptions) (*Window, error) {
	b := ws.b
	opts = opts.OverlayAsFrameless() // the page draws no buttons over the content
	w := &Window{b: b, opts: opts, visible: !opts.Hidden}
	if opts.Parent != nil {
		p, ok := opts.Parent.(*Window)
		if !ok || p.b != b {
			panic(fmt.Sprintf("web: WindowOptions.Parent is a %T of another backend; the parent must be an open window of the same backend", opts.Parent))
		}
		if p.Closed() {
			panic("web: WindowOptions.Parent is closed; the parent must be an open window")
		}
		w.parent = p
		p.children = append(p.children, w)
	}
	ws.created++
	w.id = b.page.id + strconv.Itoa(ws.created) + "-"
	w.host = element("div", "position", "absolute", "outline", "none", "overflow", "hidden",
		"-webkit-tap-highlight-color", "transparent", "-webkit-touch-callout", "none", "user-select", "none", "-webkit-user-select", "none")
	w.host.Set("id", w.id+"window")
	w.host.Set("tabIndex", -1)
	w.pad = element("div", "position", "absolute", "inset", "0",
		// The app scrolls its content under a finger; two fingers zoom the
		// page, unless the app keeps them (WCAG 1.4.4). See sharePage.
		"touch-action", "pinch-zoom")
	w.pad.Call("setAttribute", "aria-hidden", "true")
	w.host.Call("appendChild", w.pad)
	w.newCanvas()
	var m platform.Metrics
	if ws.main == nil && w.parent == nil {
		ws.main = w
		setCSS(w.host, "inset", "0")
		b.page.root.Call("insertBefore", w.host, b.page.last)
		scale := pixelRatio()
		m = platform.Metrics{Size: platform.LogicalSize(physical(b.page.size(), scale), scale), Scale: scale, Safe: b.page.insets()}
		w.observe()
		ws.watchRatio()
		if opts.Title != "" {
			document.Set("title", opts.Title)
		}
	} else {
		m = w.openFrame()
	}
	w.listenInput()
	w.sharePage()
	w.text.init(w)
	w.acc.init(w)
	b.loop.Add(w)
	b.loop.Enqueue(w, platform.ConfigureEvent{Metrics: m})
	w.updateState()
	w.show()
	return w, nil
}

// newCanvas gives the window a canvas nobody drew on, in the place of the
// one it has.
func (w *Window) newCanvas() {
	w.canvas = element("canvas", "display", "block", "position", "absolute", "left", "0", "top", "0", "pointer-events", "none")
	w.pad.Call("replaceChildren", w.canvas)
}

// setPresenter gives the window another presenter, which use makes with a
// canvas without a context. When it fails, the window goes on with the one it
// has.
func (w *Window) setPresenter(use func(canvas js.Value) (presenter, error)) error {
	old, had := w.canvas, w.pres
	if had != nil {
		w.newCanvas()
	}
	p, err := use(w.canvas)
	if err != nil {
		if had != nil {
			w.canvas = old
			w.pad.Call("replaceChildren", old)
		} else {
			w.newCanvas() // use may have given that one a context
		}
		return err
	}
	w.pres = p
	if had != nil {
		had.release()
	}
	w.RequestFull()
	return nil
}

// redraw has the app present everything again, though nothing changed.
func (w *Window) redraw() {
	w.b.loop.Enqueue(w, platform.ConfigureEvent{Metrics: w.Metrics()})
	w.b.pump()
}

// TakeCanvas: see platform.CanvasPresenter.
func (w *Window) TakeCanvas(use func(canvas js.Value) (gone func(), err error)) error {
	if w.Closed() {
		return platform.ErrUnavailable
	}
	return w.setPresenter(func(c js.Value) (presenter, error) {
		gone, err := use(c)
		return &taken{gone}, err
	})
}

// CanvasPresented: see platform.CanvasPresenter.
func (w *Window) CanvasPresented() {
	if !w.Closed() {
		w.shown(w.Metrics().Physical())
	}
}

// CanvasLacks: see platform.CanvasPresenter.
func (w *Window) CanvasLacks() bool { return w.NeedsFull() }

// observe follows the size of the main window's element in device pixels.
func (w *Window) observe() {
	w.onResize = js.FuncOf(func(_ js.Value, args []js.Value) any {
		if w.Closed() || !w.visible {
			return nil
		}
		w.sharePage()
		scale := pixelRatio()
		es := args[0]
		e := es.Index(es.Length() - 1)
		// Without the box below (Safari) the rounding of the element's
		// edges is not known, so the canvas may be a pixel off and its last
		// row blurred.
		r := e.Get("contentRect")
		size := physical(platform.Size{W: float32(r.Get("width").Float()), H: float32(r.Get("height").Float())}, scale)
		if box := e.Get("devicePixelContentBoxSize"); box.Truthy() {
			exact := image.Pt(box.Index(0).Get("inlineSize").Int(), box.Index(0).Get("blockSize").Int())
			// Chromium's device toolbar emulates the ratio and not the box.
			if d := exact.Sub(size); max(d.X, -d.X, d.Y, -d.Y) <= 1 {
				size = exact
			}
		}
		w.b.loop.Reconfigure(w, platform.Metrics{Size: platform.LogicalSize(size, scale), Scale: scale, Safe: w.b.page.insets()})
		w.b.pump()
		return nil
	})
	w.observer = global.Get("ResizeObserver").New(w.onResize)
	w.reobserve()
}

// reobserve makes the observer report the size again: a page zoomed keeps
// its device pixels, which the observer takes for no change.
func (w *Window) reobserve() {
	w.observer.Call("unobserve", w.b.page.root)
	if try(func() { w.observer.Call("observe", w.b.page.root, props("box", "device-pixel-content-box")) }) != nil {
		w.observer.Call("observe", w.b.page.root)
	}
}

// watchRatio reports the next change of devicePixelRatio, which a move to
// another monitor changes without a resize event.
func (ws *windows) watchRatio() {
	ws.ratioLs.release()
	ws.ratio = global.Call("matchMedia", "(resolution: "+strconv.FormatFloat(pixelRatio(), 'g', -1, 64)+"dppx)")
	ws.ratioLs.on(ws.ratio, "change", func(js.Value) { ws.scaleChanged(); ws.b.pump() })
}

// scaleChanged follows devicePixelRatio, and the page's size for the frames.
func (ws *windows) scaleChanged() {
	scale := pixelRatio()
	for _, w := range ws.b.loop.Windows() {
		switch {
		case w.f != nil:
			w.place()
		case w.Metrics().Scale != scale:
			w.reobserve()
		}
	}
	if ws.main != nil {
		ws.watchRatio()
	}
}

// updateState queues the state the window has now.
func (w *Window) updateState() {
	if w.Closed() {
		return
	}
	suspended := w.b.windows.suspended
	st := platform.WindowState{Fullscreen: w.fullscreen, Suspended: suspended,
		ClientSideDecorations: w.opts.Frameless}
	if w.f != nil {
		st.Maximized = w.f.maximized
		st.HasPosition, st.Position = true, w.f.position(pixelRatio())
	}
	w.b.loop.UpdateState(w, st)
	w.SetHidden(!w.visible || suspended)
}

// show makes the element's visibility follow the window's. A window shows
// at its first Present.
func (w *Window) show() {
	el := w.host
	if w.f != nil {
		el = w.f.el
	}
	v := "hidden"
	if w.visible && (w.presented || w.f == nil) {
		v = "visible"
	}
	// Not display: a hidden element keeps its size, and cannot be focused.
	setCSS(el, "visibility", v)
}

// Present: see platform.Window.
func (w *Window) Present(fb *image.RGBA, damage []image.Rectangle) error {
	if w.Closed() {
		return nil
	}
	m := w.Metrics()
	platform.CheckFramebuffer(fb, m)
	full := w.NeedsFull()
	rects := platform.ClipDamage(damage, fb.Rect, full)
	if len(rects) == 0 {
		return nil
	}
	if _, ok := w.pres.(*canvas2D); !ok {
		_ = w.setPresenter(func(c js.Value) (presenter, error) { return newCanvas2D(c, &w.b.staging, w.redraw), nil })
		rects = []image.Rectangle{fb.Rect}
	}
	if err := w.pres.present(fb, mergeDamage(slices.Clone(rects))); err != nil {
		return fmt.Errorf("web: %w", err)
	}
	w.shown(fb.Rect.Size())
	return nil
}

// shown follows a frame of size device pixels on the window's canvas.
func (w *Window) shown(size image.Point) {
	if w.NeedsFull() {
		// The size on the page changes with the pixels, so an old frame
		// is never stretched to a new size.
		scale := w.Metrics().Scale
		setCSS(w.canvas, "width", px(float64(size.X)/scale), "height", px(float64(size.Y)/scale))
	}
	w.ClearNeedsFull()
	if !w.presented {
		w.presented = true
		held := w.f == nil && w.b.page.presented()
		w.show()
		if held {
			w.takeFocus() // the user goes on in the app
		}
		if w.f != nil && w.visible {
			w.b.windows.focusTop()
		}
		w.acc.presented()
	}
}

// settle makes the page follow what the app set during the pass.
func (w *Window) settle() {
	w.text.settle()
	if w.text.el().Truthy() {
		// Before the ARIA tree hides the field's element, which may have the
		// focus: a browser does not hide the element with it.
		w.settleFocus()
	}
	w.acc.settle()
	w.settleFocus()
	w.text.hideLast()
}

// SetTitle: see platform.Window. The main window's is the page's.
func (w *Window) SetTitle(title string) {
	switch {
	case w.Closed():
	case w.f != nil:
		w.f.setTitle(title)
	default:
		document.Set("title", title)
	}
}

// SetCursor: see platform.Window.
func (w *Window) SetCursor(c platform.Cursor) {
	if !c.Valid() {
		panic(fmt.Sprintf("web: SetCursor(%d): invalid cursor; use one of the platform.Cursor constants", c))
	}
	if w.Closed() {
		return
	}
	w.cursor = c
	w.showCursor(c)
}

func (w *Window) showCursor(c platform.Cursor) {
	if w.ptr.shown != c {
		w.ptr.shown = c
		setCSS(w.pad, "cursor", c.String())
	}
}

// SetSize: see platform.Window. The page sizes the main window.
func (w *Window) SetSize(size platform.Size) {
	platform.CheckSize("SetSize size", size)
	if w.Closed() || w.f == nil || size.Empty() {
		return
	}
	w.f.size = size
	w.place()
}

// Close: see platform.Window.
func (w *Window) Close() {
	if w.Closed() {
		return
	}
	for len(w.children) > 0 {
		w.children[0].Close()
	}
	if p := w.parent; p != nil {
		p.children = slices.DeleteFunc(p.children, func(c *Window) bool { return c == w })
	}
	if d := w.b.drag; d != nil && d.w == w {
		w.b.endDrag(platform.DropNone)
	}
	ws := &w.b.windows
	w.SetUnsaved(false)
	w.UnlockPointer()
	w.b.loop.Remove(w)
	w.ls.release()
	w.ptr.ls.release()
	w.text.release()
	w.acc.release()
	if w.pres != nil {
		w.pres.release()
	}
	hadFocus := ws.focused == w
	if hadFocus {
		ws.focused = nil
	}
	if w.f != nil {
		w.f.release()
	} else {
		w.observer.Call("disconnect")
		w.onResize.Release()
		ws.ratioLs.release()
		ws.main = nil
		w.host.Call("remove")
	}
	if hadFocus && !w.b.ended {
		ws.focusTop()
	}
}

// Minimize: see platform.Window. A page has nowhere to minimize to.
func (w *Window) Minimize() {}

// SetMaximized: see platform.Window. The main window always fills its
// element.
func (w *Window) SetMaximized(maximized bool) {
	if w.Closed() || w.f == nil || w.f.maximized == maximized {
		return
	}
	w.f.maximized = maximized
	w.updateState()
	w.place()
}

// SetFullscreen: see platform.Window. The browser grants it only during a
// user's gesture.
func (w *Window) SetFullscreen(fullscreen bool) {
	if w.Closed() || w.f != nil || fullscreen == w.fullscreen {
		return
	}
	var p js.Value
	err := try(func() {
		if fullscreen {
			p = w.b.page.container.Call("requestFullscreen")
		} else {
			p = document.Call("exitFullscreen")
		}
	})
	if err == nil && p.Truthy() {
		await(p, func(js.Value, error) {}) // a refusal leaves the state as it is
	}
}

func (ws *windows) fullscreenChanged() {
	if w := ws.main; w != nil {
		w.fullscreen = document.Get("fullscreenElement").Equal(ws.b.page.container)
		w.updateState()
	}
}

// SetVisible: see platform.Window.
func (w *Window) SetVisible(visible bool) {
	if w.Closed() || w.visible == visible {
		return
	}
	w.visible = visible
	w.show()
	w.updateState()
	if visible {
		w.b.signal()
		if w.f == nil {
			w.reobserve()
		}
	} else if w.b.windows.focused == w {
		w.setFocused(false)
		w.b.windows.focusTop()
	}
}

// SetAlwaysOnTop: see platform.Window. Frames are over the main window
// already, and the page cannot be over the browser's.
func (w *Window) SetAlwaysOnTop(bool) {}

// SetMinSize: see platform.Window.
func (w *Window) SetMinSize(size platform.Size) {
	platform.CheckSize("SetMinSize size", size)
	w.opts.MinSize = size
	if !w.Closed() && w.f != nil {
		w.place()
	}
}

// SetMaxSize: see platform.Window.
func (w *Window) SetMaxSize(size platform.Size) {
	platform.CheckSize("SetMaxSize size", size)
	w.opts.MaxSize = size
	if !w.Closed() && w.f != nil {
		w.place()
	}
}

// SetPosition: see platform.Window: the frame's, in device pixels of the
// app's element.
func (w *Window) SetPosition(pos image.Point) {
	if w.Closed() || w.f == nil {
		return
	}
	s := pixelRatio()
	w.f.x, w.f.y = float64(pos.X)/s, float64(pos.Y)/s
	w.place()
}

// Activate: see platform.Window.
func (w *Window) Activate() {
	if w.Closed() || !w.visible {
		return
	}
	if w.f == nil {
		_ = try(func() { global.Call("focus") }) // the tab, when the browser lets it
	}
	w.takeFocus()
}

// ActivateWithToken is Activate.
func (w *Window) ActivateWithToken(string) { w.Activate() }

// SetIcon: see platform.Window. The page declares its own icons.
func (w *Window) SetIcon(images []image.Image) { platform.CheckIcon("SetIcon", images) }

// SetTitleBarColors: see platform.Window: the colors of a frame's title bar.
func (w *Window) SetTitleBarColors(colors platform.TitleBarColors) {
	if !w.Closed() && w.f != nil {
		w.f.setColors(colors)
	}
}

// SetBackdrop: see platform.Window. Ignored.
func (w *Window) SetBackdrop(b platform.Backdrop) { platform.CheckBackdrop("SetBackdrop backdrop", b) }

// SetHitRegions: see platform.Window.
func (w *Window) SetHitRegions(regions []platform.HitRegion) {
	platform.CheckHitRegions(regions)
	if !w.Closed() && !slices.Equal(regions, w.regions) {
		w.regions = slices.Clone(regions)
	}
}

// RestoreToken: see platform.Window.
func (w *Window) RestoreToken() string { return "" }

// SetMenu: see platform.Window.
func (w *Window) SetMenu(menu []platform.MenuItem) error {
	platform.CheckMenu("SetMenu", menu)
	return platform.ErrUnsupported
}

// PopupMenu: see platform.Window. The layers above draw menus.
func (w *Window) PopupMenu(at platform.Point, menu []platform.MenuItem, done func(platform.MenuItemID, error)) error {
	platform.CheckPopupMenu(at, menu, done != nil)
	return platform.ErrUnsupported
}

// TabLeaves reports that Tab goes on with the page past the ends of the main
// window (core's tabLeaver); in a frame it goes around, as in a dialog.
func (w *Window) TabLeaves() bool { return w.f == nil }

func roundTo(v, scale float64) float64 { return math.Round(v*scale) / scale }

func eventPoint(e js.Value, x, y string) platform.Point {
	return platform.Point{X: float32(e.Get(x).Float()), Y: float32(e.Get(y).Float())}
}

func (b *Backend) after(d time.Duration, f func()) *time.Timer {
	return time.AfterFunc(d, func() { b.loop.Post(f); b.signal() })
}

// later runs f once the browser is done with the event it is in. A timer of
// Go's may run before that.
func (b *Backend) later(f func()) {
	var fn js.Func
	fn = js.FuncOf(func(js.Value, []js.Value) any {
		fn.Release()
		f()
		b.pump()
		return nil
	})
	global.Call("setTimeout", fn)
}
