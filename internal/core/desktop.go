package core

import (
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/kuronosu/tela/internal/platform"
)

// What package desktop reaches through core (ADR-181): the running app's
// OS services and the window a request comes from, the app-scoped events
// of the backend (notifications, tray icons), per-app storage, windows
// opened by code (the drawn message box), a change notification of a
// window's placement, and a hook at the end of Run. Everything here runs
// on the UI thread unless a comment says otherwise.

// Desktop is the access of package desktop to the OS services of a
// running app (Host). The zero value is no app.
type Desktop struct{ h *Host }

// hostDesktop is the desktop state of a Host (Host.desk).
type hostDesktop struct {
	listeners    []*appListener
	winListeners []*winListener // desktop13.go
	winWatchers  []*windowWatch // desktop15.go
	local        map[any]any
	history      *pageHistory // the component that has the page's (history.go)
}

type appListener struct {
	f       func(platform.Event)
	stopped bool
}

// RunningDesktop returns the Desktop of the running app (the Tree that
// receives Post, Run's or telatest's). what names the call in the error
// when no app runs; in dev mode, a call from a goroutine other than the
// UI thread panics with the fix.
func RunningDesktop(what string) (Desktop, error) {
	h, err := runningHost(what)
	if err != nil {
		return Desktop{}, err
	}
	return Desktop{h}, nil
}

// DesktopOf returns the Desktop of the app window w belongs to; false for
// the zero handle, a tree without a window (tela snapshot) or an app that
// ended.
func DesktopOf(w WindowHandle) (Desktop, bool) {
	if w.t == nil || w.t.wv == nil || w.t.wv.host.ended {
		return Desktop{}, false
	}
	return Desktop{w.t.wv.host}, true
}

// RunningAppID returns the AppID of the running app (Options.AppID); false
// when no app runs or its AppID is empty. Safe from any goroutine.
func RunningAppID() (string, bool) {
	t, _ := postTarget()
	if t == nil || t.wv == nil {
		return "", false
	}
	id := t.wv.host.appID
	return id, id != ""
}

// IsZero reports whether d is the zero Desktop (no app).
func (d Desktop) IsZero() bool { return d.h == nil }

// Services returns the backend's desktop services.
func (d Desktop) Services() platform.Desktop { return d.h.backend.Desktop() }

// Now is the backend's clock, the one MediaSession.At and the times of the
// events are on.
func (d Desktop) Now() time.Duration { return d.h.backend.Now() }

// Post runs f on the UI thread, in order with the state updates of the main
// window, which lasts as long as the app. Safe from any goroutine.
func (d Desktop) Post(f func()) { d.h.tree.enqueue(update{post: f}) }

// Ended reports whether the app's loop is over (the backend must not be
// called).
func (d Desktop) Ended() bool { return d.h.ended }

// Window returns the window a request comes from: w when it is an open
// window of this app; else the window whose handler or effect is running
// (a click in a child window); else the focused window; else the main
// window.
func (d Desktop) Window(w WindowHandle) WindowHandle {
	h := d.h
	if w.t != nil {
		if v := w.t.wv; v != nil && v.host == h && v.alive() {
			return w
		}
	}
	for _, v := range h.views {
		if v.tree.handlerDepth > 0 {
			return WindowHandle{v.tree}
		}
	}
	for _, v := range h.views {
		if v.focused {
			return WindowHandle{v.tree}
		}
	}
	return WindowHandle{h.main.tree}
}

// PlatformWindow returns the platform window of w's window, or nil for a
// window that is not open in this app.
func (d Desktop) PlatformWindow(w WindowHandle) platform.Window {
	if w.t == nil {
		return nil
	}
	if v := w.t.wv; v != nil && v.host == d.h && v.alive() {
		return v.win
	}
	return nil
}

// Listen calls f with every app-scoped event of the backend
// (platform.NotificationEvent, TrayEvent, ShortcutEvent, AppMenuEvent,
// ShortcutStatusEvent, LaunchEvent, MediaSessionEvent, HistoryEvent), on the
// UI thread, until stop is called. The listeners run in the order they were added;
// one added or stopped while an event is delivered takes effect with the
// next event.
func (d Desktop) Listen(f func(platform.Event)) (stop func()) {
	if f == nil {
		panic("core: Desktop.Listen(nil)")
	}
	dk := d.h.desktop()
	l := &appListener{f: f}
	dk.listeners = append(dk.listeners, l)
	return func() {
		if l.stopped {
			return
		}
		l.stopped = true
		dk.listeners = slices.DeleteFunc(dk.listeners, func(x *appListener) bool { return x == l })
	}
}

// Deliver gives e to the listeners at once, as an event of the backend: a
// click on a notification that has a link and no handler is a
// platform.LaunchEvent for the others (ADR-400). UI thread; a listener may
// call it.
func (d Desktop) Deliver(e platform.Event) { d.h.deliverApp(e) }

// Local returns the value stored for key in this app, making it with init
// the first time: per-app state of package desktop (the notifications it
// shows), dropped with the app.
func (d Desktop) Local(key any, init func() any) any {
	dk := d.h.desktop()
	if v, ok := dk.local[key]; ok {
		return v
	}
	if dk.local == nil {
		dk.local = map[any]any{}
	}
	v := init()
	dk.local[key] = v
	return v
}

// StartLaunch returns the app's own start when the host was given one
// (Options.StartLaunch: telatest.StartLaunch), whether it was a start at
// login, and whether there is one; package desktop falls back to the
// process's own.
func (d Desktop) StartLaunch() (l platform.Launch, atLogin, ok bool) {
	if d.h.start == nil {
		return platform.Launch{}, false, false
	}
	return d.h.start.Clone(), d.h.startAtLogin, true
}

// Warn reports a dev warning once per key, as the main window's tree
// reports its own (stderr, or the test log under telatest).
func (d Desktop) Warn(key string, msg func() string) { d.h.tree.warnOnce(key, msg) }

// Dev reports whether the app runs in dev mode.
func (d Desktop) Dev() bool { return d.h.tree.dev }

// desktop returns h's desktop state, made on first use.
func (h *Host) desktop() *hostDesktop {
	if h.desk == nil {
		h.desk = &hostDesktop{}
	}
	return h.desk
}

// appEvent delivers an app-scoped event (a notification's, a tray icon's,
// a launch) to the listeners of package desktop. Before the main window's
// first commit nothing is listening yet: the components that listen mount
// their listeners in the effects of that commit (UseLaunch, Tray,
// AppMenuBar, GlobalShortcut). So the events that come earlier are held
// (h.early) and delivered in order right after it (releaseEarly): one rule
// for every backend, whatever the OS sends before the first frame (a
// launch forwarded before Run, the file that started a macOS app, a
// shortcut's status).
//
// A LaunchOpened held so is marked AtStart (ADR-262), and so is a
// LaunchNotification (ADR-400): the OS handed the
// app those links or files before it showed anything, so they came with
// its start, whatever the backend could tell (the Linux D-Bus activation
// whose Open call started the app, as Cocoa's application:openURLs:
// before applicationDidFinishLaunching:). A forwarded launch never is: it
// is another process's start.
func (h *Host) appEvent(e platform.Event) {
	if !h.main.committed {
		if le, ok := e.(platform.LaunchEvent); ok && le.Source != platform.LaunchForwarded {
			le.AtStart = true
			e = le
		}
		h.early = append(h.early, e)
		return
	}
	h.deliverApp(e)
}

// releaseEarly delivers the app-scoped events held until the main
// window's first commit, once it happened. It runs after each event
// (HandleEvent), outside every handler and frame.
func (h *Host) releaseEarly() {
	if len(h.early) == 0 || !h.main.committed || h.ended {
		return
	}
	early := h.early
	h.early = nil
	for _, e := range early {
		h.deliverApp(e)
	}
}

// deliverApp runs the listeners of package desktop with e.
func (h *Host) deliverApp(e platform.Event) {
	if h.desk == nil {
		return
	}
	for _, l := range slices.Clone(h.desk.listeners) {
		if !l.stopped {
			l.f(e)
		}
	}
}

// ---------------------------------------------------------------------
// The end of Run.

var runEnd struct {
	mu sync.Mutex
	// fs are OnRunEnd's, last OnRunEndLast's.
	fs, last []func()
}

// OnRunEnd registers f to run when Run returns, after the windows
// unmounted (their effects' cleanups ran): package desktop writes the
// settings it still holds there. The functions run in the order of
// registration, before OnRunEndLast's. Process-wide; safe from any
// goroutine.
func OnRunEnd(f func()) {
	runEnd.mu.Lock()
	defer runEnd.mu.Unlock()
	runEnd.fs = append(runEnd.fs, f)
}

// OnRunEndLast registers f as OnRunEnd does, to run after every function
// given to OnRunEnd, including those registered later (desktop's crash
// capture registers its end when Run starts): package update's Restart
// replaces the process there (an exec on Unix, which never returns), once
// everything else that ends with Run has run. They run in the order of
// registration.
func OnRunEndLast(f func()) {
	runEnd.mu.Lock()
	defer runEnd.mu.Unlock()
	runEnd.last = append(runEnd.last, f)
}

// runEndHooks runs the functions given to OnRunEnd, then those given to
// OnRunEndLast, in order.
func runEndHooks() {
	runEnd.mu.Lock()
	fs := slices.Concat(runEnd.fs, runEnd.last)
	runEnd.mu.Unlock()
	for _, f := range fs {
		f()
	}
}

// ---------------------------------------------------------------------
// Placement changes.

// placeWatch holds the placement listeners of a window (winView.watch).
type placeWatch struct {
	last WindowPlacement
	fs   []*placeListener
}

type placeListener struct {
	f       func(WindowPlacement)
	stopped bool
}

// WatchPlacement calls f on the UI thread with the placement of w's window
// (WindowHandle.Placement) each time it changes: the window was resized,
// moved where the OS reports positions, maximized or made fullscreen, or
// its restore token changed. Bursts are not coalesced (a drag reports
// every configure the loop delivers); callers debounce. stop ends it; a
// window without a platform window (tela snapshot) or a closed one never
// calls f.
func WatchPlacement(w WindowHandle, f func(WindowPlacement)) (stop func()) {
	if f == nil {
		panic("core: WatchPlacement(nil)")
	}
	if w.t == nil || w.t.wv == nil || !w.t.wv.alive() {
		return func() {}
	}
	v := w.t.wv
	if v.watch == nil {
		v.watch = &placeWatch{last: w.Placement()}
	}
	pw := v.watch
	l := &placeListener{f: f}
	pw.fs = append(pw.fs, l)
	return func() {
		if l.stopped {
			return
		}
		l.stopped = true
		pw.fs = slices.DeleteFunc(pw.fs, func(x *placeListener) bool { return x == l })
	}
}

// placementMoved tells the placement listeners of v about a change, after
// a ConfigureEvent or a WindowStateEvent (notePlacement).
func (v *winView) placementMoved() {
	pw := v.watch
	if pw == nil || len(pw.fs) == 0 {
		return
	}
	v.mu.Lock()
	p := v.place
	v.mu.Unlock()
	if p == pw.last {
		return
	}
	pw.last = p
	for _, l := range slices.Clone(pw.fs) {
		if !l.stopped {
			l.f(p)
		}
	}
}

// ---------------------------------------------------------------------
// Windows opened by code.

// CodeWindow is a window opened by code with OpenWindow rather than by a
// Window component in the tree (package desktop's drawn message box). It
// is a child of the window it was opened from, closes with it, and works
// like a Window component's otherwise: its spec's Root is built in a Tree
// of its own below the parent tree's root (contexts above the root reach
// it), OnClose runs on a close request, Modal blocks the parent.
type CodeWindow struct {
	t *Tree
	s *windowSlot
}

// OpenWindow opens a window showing spec.Root as a child of parent's
// window. UI thread, outside builds (a handler, an effect, a posted
// function). It fails for the zero handle, a tree without a platform
// window (tela snapshot) or a window the backend could not open.
func OpenWindow(parent WindowHandle, spec ChildWindowSpec) (*CodeWindow, error) {
	t := parent.t
	if t == nil || t.wv == nil || !t.wv.alive() || t.root == nil {
		return nil, errors.New("tela: no open window to open a window from")
	}
	if spec.Root == nil {
		panic("core: OpenWindow: spec.Root is nil")
	}
	checkWindowSpec("tela.Window", spec.Title, &spec.WindowSpec)
	s := &windowSlot{el: t.root, spec: spec, detached: true}
	t.wins = append(t.wins, s)
	t.openWindow(s)
	if s.view == nil {
		s.gone = true
		t.wins = slices.DeleteFunc(t.wins, func(x *windowSlot) bool { return x == s })
		return nil, fmt.Errorf("tela: cannot open the window %q", spec.Title)
	}
	return &CodeWindow{t: t, s: s}, nil
}

// Handle returns the window's handle (the zero handle once it closed).
func (c *CodeWindow) Handle() WindowHandle {
	if v := c.s.view; v != nil {
		return WindowHandle{v.tree}
	}
	return WindowHandle{}
}

// Update gives the window a new spec: the fields that changed are
// applied and Root is built again, as for a Window component (FixedSize,
// Frameless, TitleBarOverlay, Transparent and Modal stay). It is applied with the
// parent tree's updates, never inside the window's own frame or handlers.
// Safe from any goroutine.
func (c *CodeWindow) Update(spec ChildWindowSpec) {
	t, s := c.t, c.s
	t.enqueue(update{post: func() {
		if s.gone || s.view == nil {
			return
		}
		checkWindowSpec("tela.Window", spec.Title, &spec.WindowSpec)
		s.spec = spec
		t.queueWindow(s)
		t.flushWindows()
	}})
}

// Close closes the window (its tree unmounts first). UI thread; inside
// the window's own handlers or frame it closes at the next wake.
func (c *CodeWindow) Close() {
	s := c.s
	if s.gone {
		return
	}
	s.unmount(c.t)
	c.t.flushWindows()
}

// Closed reports whether the window closed (Close, or its parent closed).
func (c *CodeWindow) Closed() bool { return c.s.gone || c.s.view == nil }

// closeDetached queues the windows opened by code from t for closing, when
// t unmounts (they close with their parent window).
func (t *Tree) closeDetached() {
	for _, s := range slices.Clone(t.wins) {
		if s.detached && !s.gone {
			s.unmount(t)
		}
	}
}

// Background runs work on a goroutine of its own and then, on the UI
// thread, then (in order with the app's updates; dropped when the app
// ended meanwhile): what package desktop does off the UI thread before a
// dialog, such as writing the PDF a print dialog prints. Until work
// returns the app counts it as a run in flight, as a UseAsync run
// (telatest settles after it), named what. Call it on the UI thread.
func (d Desktop) Background(what string, work, then func()) {
	t := d.h.tree
	r := &backgroundRun{what: what}
	t.asyncStarted(r)
	go func() {
		work()
		// The result is queued before the run ends, as a UseAsync run's
		// (asyncwait.go): a settle sees the run or its result.
		h := d.h
		t.enqueue(update{post: func() {
			if !h.ended {
				then()
			}
		}})
		t.asyncEnded(r)
	}()
}

// backgroundRun is a Background call in flight.
type backgroundRun struct{ what string }

func (r *backgroundRun) describeAsync() string { return r.what }
