package core

import (
	"context"
	"sync"
	"time"
)

// What the packages above core that work on goroutines of their own need of
// an app (package audio, ADR-339): the way back to the UI thread of a
// component's app, whichever of several it is, loads that a capture waits
// for, and a service that a harness gives to one app (telatest's fake
// audio devices) in place of the process's.

// Owner is the app that a component is in, for a hook of such a package. It
// is comparable, and its methods are safe from any goroutine.
type Owner struct{ t *Tree }

// CurrentOwner returns the Owner of the component being built: a part of a
// hook, which takes no slot.
func CurrentOwner() Owner { return Owner{currentElement("CurrentOwner").tree} }

// Windowed reports whether the component is in a window, with a clock and an
// event loop: not in a tree that is only drawn (tela snapshot).
func (o Owner) Windowed() bool { return o.t.wv != nil }

// OnWindowState calls f, on the UI thread, with the state of the component's
// window when it changes, and sometimes when it did not, until stop is called:
// for a hook that has to know it without building its component again, as
// reading WindowHandle.State does. UI thread only.
func (o Owner) OnWindowState(f func(WindowState)) (stop func()) {
	return addListener(&o.t.onState, &Ref[func(WindowState)]{Current: f})
}

// Paused reports whether nobody sees the component's window, which then gets no
// frames: it is hidden or minimized, or in a tab or on a workspace that is not
// shown (paused.go). OnWindowState tells when that changes, but for the window
// of a parent that is minimized. UI thread only.
func (o Owner) Paused() bool { return o.t.wv != nil && o.t.wv.paused() }

// Post runs f on the UI thread, in order with the state updates.
func (o Owner) Post(f func()) { o.t.enqueue(update{post: f}) }

// PageData returns the Config.PageData of the app.
func (o Owner) PageData() []byte { return o.Main().t.pageData }

// Load tells that a load named what is in flight until done is called, as a
// run of UseAsync is: telatest and the headless captures wait for it.
func (o Owner) Load(what string) (done func()) {
	r := &backgroundRun{what: what}
	o.t.asyncStarted(r)
	return func() { o.t.asyncEnded(r) }
}

// Warn reports a dev warning of the app once per key, as Desktop.Warn does,
// from any goroutine: on the UI thread, in order with the state updates.
func (o Owner) Warn(key string, msg func() string) {
	o.t.enqueue(update{post: func() { o.t.warnOnce(key, msg) }})
}

// Main returns the Owner of the app's main window: one for all the windows of
// an app, where state that they share belongs.
func (o Owner) Main() Owner { return Owner{o.t.app()} }

// Shared returns the value stored under key in the app (of all its windows,
// unlike TreeLocal's), making it with init the first time. key is compared
// with ==; use a pointer to a package variable or a type of the package.
func (o Owner) Shared(key any, init func() any) any {
	t := o.t.app()
	t.sharedMu.Lock()
	defer t.sharedMu.Unlock()
	v, ok := t.shared[key]
	if !ok {
		v = init()
		if t.shared == nil {
			t.shared = map[any]any{}
		}
		t.shared[key] = v
	}
	return v
}

// Now returns the frame clock of the app's main window, the time base of
// UseInterval: the time of the last event or frame it handled. UI thread
// only.
func (o Owner) Now() time.Duration { return o.t.app().clock() }

// Go runs f on a goroutine of its own as UseGo does (its posts go to the app,
// a panic is a crash report) and counts it as a load named what (Load). The
// ctx of f carries the Owner (OwnerOf). cancel cancels it and ends the load
// at once, whether or not f returns.
func (o Owner) Go(what string, f func(ctx context.Context)) (cancel func()) {
	ctx, stop := context.WithCancel(o.context())
	done := sync.OnceFunc(o.Load(what))
	go func() {
		defer crashRecover(PanicGo) // logtee.go
		defer done()
		goWithApp(ctx, o.t.app(), f)
	}()
	return func() { stop(); done() }
}

// SetTitle changes the title of the component's window, and "" gives it back
// the one that its App or its Window says. UI thread only.
func (o Owner) SetTitle(title string) {
	v := o.t.wv
	if v == nil || !v.alive() || v.head == title {
		return
	}
	v.head = title
	v.win.SetTitle(v.name())
	v.tree.noteChrome() // the fallback title bar's title (chrome.go)
}

// ownerKey is the key of the Owner in a context.
type ownerKey struct{}

// context returns the context that the goroutines of a component's app start
// from: background, with the Owner of the app's main window.
func (o Owner) context() context.Context {
	parent := context.Background()
	if m := o.t.markup; m != nil && m.ctx != nil {
		parent = m.ctx // of the request (markup.go)
	}
	return context.WithValue(parent, ownerKey{}, o.Main())
}

// OwnerOf returns the app whose UseAsync, UseGo or Owner.Go made ctx (its main
// window's Owner), and whether one did: how a package finds the app of a call
// that is given nothing but a context, with several apps in a process.
func OwnerOf(ctx context.Context) (Owner, bool) {
	o, ok := ctx.Value(ownerKey{}).(Owner)
	return o, ok
}

// Service returns the app's own service for key (Options.Services), or nil.
func (o Owner) Service(key any) any {
	if o.t.wv == nil {
		return nil
	}
	return o.t.wv.host.ownServices[key]
}

// RunningOwner returns the Owner of the running app for the calling goroutine,
// as Post finds it; false when no app runs. Safe from any goroutine.
func RunningOwner() (Owner, bool) {
	t, _ := postTarget()
	if t == nil {
		return Owner{}, false
	}
	return Owner{t}, true
}

// App returns the name of the app for people, the title its main window
// opened with, and its ID (tela.App's Title and AppID).
func (o Owner) App() (name, id string) {
	if o.t.wv == nil {
		return "", ""
	}
	h := o.t.wv.host
	return h.name, h.appID
}
