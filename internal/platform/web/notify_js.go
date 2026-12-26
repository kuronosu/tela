package web

import (
	"syscall/js"

	"github.com/kuronosu/tela/internal/platform"
)

// The notifications of a site with a service worker (ADR-442). The worker
// (internal/webdist/sw.js) shows them, so that a click reaches the app after
// its page closed, and tells the page of the clicks. The loader keeps what it
// says before the program runs. Nothing of it is linked into an app that
// neither notifies nor uses desktop.UseLaunch.

// worker returns the registration of the page's worker, once it is ready.
func worker() js.Value {
	if q := global.Get("telaNotify"); q.Truthy() {
		return q.Get("worker")
	}
	return js.Undefined()
}

// HearNotifications takes what the worker says, what it said before too.
// Notify does it, and package desktop for an app that uses UseLaunch.
func (d *desktop) HearNotifications() {
	q := global.Get("telaNotify")
	if !q.Truthy() || d.heard.Truthy() {
		return
	}
	for q.Length() > 0 {
		d.heardWorker(q.Call("shift"))
	}
	d.heard = js.FuncOf(func(_ js.Value, args []js.Value) any {
		d.heardWorker(args[0])
		d.b.pump()
		return nil
	})
	q.Set("on", d.heard)
}

// heardWorker takes a click on a notification of this page or its end, by its
// tag, or the link of one whose page closed.
func (d *desktop) heardWorker(m js.Value) {
	if link := m.Get("link"); link.Type() == js.TypeString {
		if e, ok := platform.NotificationLaunch(link.String(), m.Get("start").Truthy()); ok {
			d.b.loop.Enqueue(nil, e)
		}
		return
	}
	tag := m.Get("tag").String()
	for id, x := range d.notes {
		if x.tag != tag {
			continue
		}
		e := platform.NotificationEvent{ID: id, Kind: platform.NotificationActivated}
		if m.Get("closed").Truthy() {
			e.Kind = platform.NotificationClosed
		} else if a := m.Get("action").String(); a != "" {
			e.Kind, e.Action = platform.NotificationActionInvoked, a
		}
		d.forget(id)
		d.b.loop.Enqueue(nil, e)
		return
	}
}

// showWorker asks the worker to show n.
func (d *desktop) showWorker(reg js.Value, id platform.NotificationID, n platform.Notification) {
	// A worker needs a secure context, and so does randomUUID.
	x := &note{reg: reg, tag: "tela " + global.Get("crypto").Call("randomUUID").String()}
	actions, links := global.Get("Array").New(), global.Get("Object").New()
	for _, a := range n.Actions {
		actions.Call("push", props("action", a.ID, "title", a.Label))
		links.Set(a.ID, a.Open)
	}
	options := props("body", n.Body, "tag", x.tag, "actions", actions, "data", props("open", n.Open, "links", links))
	ch := global.Get("MessageChannel").New()
	var answer js.Func
	answer = js.FuncOf(func(_ js.Value, args []js.Value) any {
		answer.Release()
		ch.Get("port1").Call("close")
		x.shown = true
		switch {
		case d.notes[id] != x: // the app closed it before it showed
			x.close()
		case args[0].Get("data").String() != "":
			d.forget(id)
			d.event(id, platform.NotificationClosed)
			d.b.pump()
		}
		return nil
	})
	ch.Get("port1").Set("onmessage", answer)
	reg.Get("active").Call("postMessage", props("telaNotify", props("title", n.Title, "options", options)), []any{ch.Get("port2")})
	d.keep(id, x)
}

// close takes the notification off the screen.
func (x *note) close() {
	if x.tag == "" {
		x.v.Call("close")
		return
	}
	// Chromium loses a notification asked for while it is being shown, which
	// stays on the screen then: the worker's answer closes it.
	if !x.shown {
		return
	}
	await(x.reg.Call("getNotifications", props("tag", x.tag)), func(list js.Value, err error) {
		if err != nil {
			return
		}
		for i := range list.Length() {
			list.Index(i).Call("close")
		}
	})
}
