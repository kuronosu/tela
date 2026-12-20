package core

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

// Post runs f on the UI thread, in order with the state updates.
func (o Owner) Post(f func()) { o.t.enqueue(update{post: f}) }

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
