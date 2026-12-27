package web

import (
	"errors"
	"fmt"
	"image"
	"os"
	"syscall/js"
	"time"

	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/platform/internal/loop"
)

// Backend is the browser's backend. See the package documentation.
type Backend struct {
	loop  *loop.Loop[*Window]
	start time.Time
	// origin is performance.now() at start: the events' timeStamp has its
	// time base.
	origin float64
	flavor platform.Flavor

	// notify unblocks Run (buffer 1, as headless's).
	notify chan struct{}
	// parked: Run waits in its select, so the caller is the browser's loop
	// and not a call of the app into JavaScript.
	parked  bool
	running bool
	ran     bool
	ended   bool
	waiters []chan struct{}
	handler platform.Handler

	page    page
	windows windows
	lock    pointerLock
	drag    *appDrag // the one the app started, nil without one
	ls      listeners

	raf        js.Func
	rafID      js.Value
	rafWaiting bool
	rafAfter   bool // this animation frame was requested by the one before
	inRaf      bool
	meter      refreshMeter
	staging    staging

	settings settings
	clip     clipboard
	services desktop
	leave    leave
	persist  persist
	hist     *history // nil when the page keeps its address
}

var (
	_ platform.Backend        = (*Backend)(nil)
	_ platform.HistoryBackend = (*Backend)(nil)
)

// The page's option takes the place of the environment variable that chooses
// the renderer of a program (core.EnvRenderer), which core reads before there
// is a backend.
func init() {
	if o := global.Get("telaOptions"); o.Truthy() {
		if r := o.Get("renderer"); r.Type() == js.TypeString {
			_ = os.Setenv("TELA_RENDERER", r.String())
		}
	}
}

// New returns the backend of the page the program runs in.
// platform.ErrUnavailable: there is no page (a worker, Node).
func New() (platform.Backend, error) {
	if !document.Truthy() || !document.Get("createElement").Truthy() {
		return nil, fmt.Errorf("web: %w: no document (the program must run in a page, not in a worker)", platform.ErrUnavailable)
	}
	b := &Backend{start: time.Now(), origin: global.Get("performance").Call("now").Float(),
		flavor: platform.HostFlavor(), notify: make(chan struct{}, 1)}
	opts := global.Get("telaOptions")
	if err := b.page.init(opts); err != nil {
		return nil, err
	}
	b.loop = loop.New(loop.Options[*Window]{
		Now:     b.Now,
		Notify:  b.signal,
		Pace:    b.pace,
		Refresh: func(*Window) time.Duration { return b.meter.value },
	})
	b.raf = js.FuncOf(func(_ js.Value, args []js.Value) any { b.animationFrame(args[0].Float()); return nil })
	b.windows.b, b.lock.b, b.clip.b, b.services.b = b, b, b, b
	b.page.listen(b)
	b.lock.listen()
	b.settings.init(b)
	b.clip.init()
	b.persist.init()
	if !opts.Truthy() || opts.Get("history").Type() != js.TypeBoolean || opts.Get("history").Bool() {
		b.hist = newHistory(b)
	}
	b.ls.on(document, "visibilitychange", func(js.Value) { b.visibility(); b.pump() })
	b.ls.on(document, "fullscreenchange", func(js.Value) { b.windows.fullscreenChanged(); b.pump() })
	b.ls.on(global, "resize", func(js.Value) { b.windows.scaleChanged(); b.pump() })
	return b, nil
}

// Name returns "web".
func (b *Backend) Name() string { return "web" }

// Now is the time since the backend was made.
func (b *Backend) Now() time.Duration { return time.Since(b.start) }

// eventTime turns an event's timeStamp into the backend's time. Browsers
// round both clocks, so it is kept from passing now.
func (b *Backend) eventTime(e js.Value) time.Duration {
	now := b.Now()
	ts := number(e.Get("timeStamp"), 0)
	if ts <= b.origin {
		return now
	}
	return min(time.Duration((ts-b.origin)*float64(time.Millisecond)), now)
}

// Wake: see platform.Backend.
func (b *Backend) Wake() { b.loop.Wake() }

// Quit: see platform.Backend.
func (b *Backend) Quit() { b.loop.Quit() }

// Settings: see platform.Backend.
func (b *Backend) Settings() platform.SystemSettings { return b.settings.now }

// Clipboard: see platform.Backend.
func (b *Backend) Clipboard() platform.Clipboard { return &b.clip }

// Desktop: see platform.Backend.
func (b *Backend) Desktop() platform.Desktop { return &b.services }

// History: see platform.HistoryBackend.
func (b *Backend) History() platform.History {
	if b.hist == nil {
		return nil
	}
	return b.hist
}

func (b *Backend) signal() {
	select {
	case b.notify <- struct{}{}:
	default:
	}
}

// passLimit is how many passes in a row Run makes before it lets the
// browser's loop run: an app that wakes itself at every event would
// otherwise freeze the page.
const passLimit = 200

// Run: see platform.Backend.
func (b *Backend) Run(h platform.Handler) error {
	if h == nil {
		panic("web: Run called with a nil Handler")
	}
	if b.ran {
		panic("web: Run called twice; a Backend runs one event loop")
	}
	b.ran, b.running, b.handler = true, true, h
	defer b.end()
	b.visibility()
	b.windows.autofocus()
	timer := time.NewTimer(time.Hour)
	defer timer.Stop()
	passes := 0
	for !b.loop.Quitting() {
		if passes++; passes <= passLimit {
			n := b.loop.Deliver(h)
			b.paceNext()
			if n > 0 || b.loop.Ready() {
				continue
			}
			// The page follows the state the app left, still inside the
			// browser's callback, where the user's gesture counts.
			b.settle()
			if b.loop.Ready() {
				continue
			}
		}
		var due <-chan time.Time
		if passes > passLimit {
			timer.Reset(time.Millisecond)
			due = timer.C
		} else if at, ok := b.loop.Pace(); ok {
			timer.Reset(max(at-b.Now(), 0))
			due = timer.C
		} else {
			timer.Stop() // an idle page has no timer
		}
		passes = 0
		b.release()
		b.parked = true
		select {
		case <-b.notify:
		case <-due:
		}
		b.parked = false
	}
	return nil
}

// settle makes the page show what the windows' state asks for.
func (b *Backend) settle() {
	for _, w := range b.loop.Windows() {
		w.settle()
	}
}

// release lets the listeners that wait for a pass return to the browser.
func (b *Backend) release() {
	for i, ch := range b.waiters {
		close(ch)
		b.waiters[i] = nil
	}
	b.waiters = b.waiters[:0]
}

// pump makes Run deliver what a listener queued. Called from the browser's
// loop, it returns when Run waits again: the event is handled, and what was
// due is drawn. Called inside a call of the app into JavaScript (focus()
// sends focusin), it returns at once, since Run is that caller.
func (b *Backend) pump() {
	if !b.running || !b.parked {
		b.signal()
		return
	}
	ch := make(chan struct{})
	b.waiters = append(b.waiters, ch)
	b.signal()
	<-ch
}

// used reports whether the app used the input just pumped, or without a
// reporter without.
func (b *Backend) used(without bool) bool {
	if r, ok := b.handler.(InputReporter); ok {
		return r.InputUsed()
	}
	return without
}

// paceNext makes a frame that was asked for during the last pass, by a frame
// too, wait for the browser's: what a callback draws after its first frame
// nobody sees. (The loop alone would draw at once after a frame that took longer
// than the time between two.)
func (b *Backend) paceNext() {
	for _, w := range b.loop.Windows() {
		if w.Requested() && !w.VsyncPending() && !w.Hidden() {
			b.pace(w, 0)
		}
	}
}

// pace requests an animation frame for w's frame. One serves every window.
func (b *Backend) pace(w *Window, _ time.Duration) bool {
	if !b.rafWaiting {
		b.rafWaiting = true
		b.rafAfter = b.inRaf
		b.rafID = global.Call("requestAnimationFrame", b.raf)
	}
	w.VsyncRequested()
	return true
}

func (b *Backend) animationFrame(ms float64) {
	b.rafWaiting = false
	b.meter.frame(ms, b.rafAfter)
	for _, w := range b.loop.Windows() {
		if w.VsyncPending() {
			w.VsyncDone()
		}
	}
	b.inRaf = true
	b.pump()
	b.inRaf = false
}

// visibility pauses the windows of a page nobody sees.
func (b *Backend) visibility() {
	b.windows.suspended = document.Get("visibilityState").String() == "hidden"
	if b.windows.suspended {
		b.lock.end(true)
	}
	for _, w := range b.loop.Windows() {
		w.updateState()
	}
}

// NewWindow: see platform.Backend. The first top-level window fills the
// app's element; the others float over it.
func (b *Backend) NewWindow(opts platform.WindowOptions) (platform.Window, error) {
	opts = opts.Resolve()
	if b.ended {
		return nil, errors.New("web: NewWindow after Run returned")
	}
	w, err := b.windows.open(opts)
	if err != nil {
		return nil, err
	}
	b.signal()
	return w, nil
}

// end gives the page back.
func (b *Backend) end() {
	for len(b.loop.Windows()) > 0 {
		b.loop.Windows()[0].Close()
	}
	b.loop.Discard()
	b.running, b.ended = false, true
	b.release()
	b.ls.release()
	b.settings.ls.release()
	b.services.release()
	b.persist.release()
	if b.hist != nil {
		b.hist.ls.release()
	}
	if b.rafWaiting {
		global.Call("cancelAnimationFrame", b.rafID)
	}
	b.raf.Release()
	b.page.release()
}

// page is the element the app fills.
type page struct {
	// container is the page's element, own set when Tela made it; root is
	// Tela's one child of it, and first and last the tab stops before and
	// after the app (focus_js.go).
	container   js.Value
	own         bool
	root        js.Value
	first, last js.Value
	safe        js.Value // tells the safe area (insets_js.go)
	// before holds what the page had in the container (its content rendered
	// ahead, a spinner), which shows until the first frame.
	before js.Value
	id     string // prefixes the ids of the elements
	away   bool   // the tab stops are out of the page's order
}

func (p *page) init(opts js.Value) error {
	c := undef
	if opts.Truthy() {
		c = opts.Get("element")
		if c.Type() == js.TypeString {
			id := c.String()
			if c = document.Call("getElementById", id); !c.Truthy() {
				return fmt.Errorf("web: telaOptions.element: the page has no element with the id %q", id)
			}
		}
	}
	if !c.Truthy() {
		c = document.Call("getElementById", "tela")
	}
	if c.Truthy() && c.Get("tagName").String() == "CANVAS" {
		return errors.New("web: the app's element must be one that holds others, such as a <div>: Tela makes its own <canvas> inside it")
	}
	if !c.Truthy() {
		body := document.Get("body")
		if !body.Truthy() {
			return errors.New("web: the page has no <body> yet; start the program at its end")
		}
		c = element("div", "position", "fixed", "inset", "0")
		c.Set("id", "tela")
		body.Call("appendChild", c)
		p.own = true
	} else {
		if global.Call("getComputedStyle", c).Get("position").String() == "static" {
			setCSS(c, "position", "relative")
		}
		if c.Get("firstChild").Truthy() {
			p.before = element("div", "position", "absolute", "inset", "0", "overflow", "auto")
			c.Call("appendChild", p.before)
			// A move keeps the focus and the scroll offsets of what the user
			// is in the middle of; in a browser without one the focus is given
			// back.
			moves, active := p.before.Get("moveBefore").Truthy(), document.Get("activeElement")
			offsets := scrolledIn(c, !moves)
			for n := c.Get("firstChild"); !n.Equal(p.before); n = c.Get("firstChild") {
				if moves {
					p.before.Call("moveBefore", n, nil)
				} else {
					p.before.Call("appendChild", n)
				}
			}
			if active.Truthy() && !active.Equal(document.Get("activeElement")) && p.before.Call("contains", active).Bool() {
				active.Call("focus", map[string]any{"preventScroll": true})
			}
			offsets(p.before)
		}
		if c.Get("clientHeight").Int() == 0 {
			// A block without content has no height, and the app takes its
			// size from the element.
			setCSS(c, "height", "100dvh")
		}
	}
	p.container = c
	// An isolated stacking context, whose content cannot move the page's
	// layout.
	p.root = element("div", "position", "relative", "width", "100%", "height", "100%", "overflow", "hidden",
		"isolation", "isolate", "contain", "strict")
	p.first, p.last = tabStop(), tabStop()
	p.root.Call("append", p.first, p.last)
	p.probe()
	c.Call("appendChild", p.root)
	p.id = "tela-"
	for n := 2; ; n++ { // another app of the page
		if !document.Call("getElementById", p.id+"root").Truthy() {
			break
		}
		p.id = fmt.Sprintf("tela%d-", n)
	}
	p.root.Set("id", p.id+"root")
	return nil
}

// scrolledIn notes how far the container c is scrolled, and with all what is in
// it. The function it returns puts that back once the content is in before,
// which scrolls in the place of c.
func scrolledIn(c js.Value, all bool) (restore func(before js.Value)) {
	type offset struct{ el, x, y js.Value }
	var list []offset
	note := func(el js.Value) {
		if x, y := el.Get("scrollLeft"), el.Get("scrollTop"); x.Truthy() || y.Truthy() {
			list = append(list, offset{el, x, y})
		}
	}
	note(c)
	if all {
		inside := c.Call("querySelectorAll", "*")
		for i := range inside.Length() {
			note(inside.Index(i))
		}
	}
	return func(before js.Value) {
		for _, o := range list {
			if o.el.Equal(c) {
				o.el = before
			}
			o.el.Set("scrollLeft", o.x)
			o.el.Set("scrollTop", o.y)
		}
	}
}

// presented takes out what the first frame of the main window replaces, and
// reports whether it had the keyboard.
func (p *page) presented() bool {
	if !p.before.Truthy() {
		return false
	}
	held := p.before.Call("contains", document.Get("activeElement")).Bool()
	p.before.Call("remove")
	p.before = undef
	return held
}

func (p *page) release() {
	p.root.Call("remove")
	if p.own {
		p.container.Call("remove")
	}
}

// pixelRatio is the device pixels of a CSS pixel.
func pixelRatio() float64 {
	if r := number(global.Get("devicePixelRatio"), 1); r > 0 {
		return r
	}
	return 1
}

// sizeOf returns the size of the page's root in CSS pixels.
func (p *page) size() platform.Size {
	r := p.root.Call("getBoundingClientRect")
	return platform.Size{W: float32(r.Get("width").Float()), H: float32(r.Get("height").Float())}
}

// scrolls reports whether the user can scroll something around the app: the
// page or an element of it that the app is in.
func (p *page) scrolls() bool {
	html, body := document.Get("documentElement"), document.Get("body")
	for el := p.container; el.Truthy(); el = el.Get("parentElement") {
		css := global.Call("getComputedStyle", el)
		for axis, side := range map[string]string{"Height": "overflowY", "Width": "overflowX"} {
			// More than the rounding of a page of exactly the window's size.
			if el.Get("scroll"+axis).Int() <= el.Get("client"+axis).Int()+1 {
				continue
			}
			over := css.Get(side).String()
			if el.Equal(html) && over == "visible" {
				// The page scrolls as <body> says when <html> says nothing.
				if over = global.Call("getComputedStyle", body).Get(side).String(); over == "visible" {
					return true
				}
			}
			if over == "auto" || over == "scroll" {
				return true
			}
		}
	}
	return false
}

// physical rounds a size in CSS pixels to device pixels.
func physical(s platform.Size, scale float64) image.Point { return platform.PhysicalSize(s, scale) }
