package web

import (
	"errors"
	"fmt"
	"strings"
	"syscall/js"
	"time"

	"github.com/kuronosu/tela/internal/platform"
)

// desktop is the services a page has; the others answer ErrUnsupported.
// MessageBox does too: the layers above then draw one in a modal frame,
// which has the app's look and does not stop the program, as alert would.
type desktop struct {
	platform.UnsupportedDesktop
	b     *Backend
	notes map[platform.NotificationID]*note
	next  platform.NotificationID
	// printed takes the last print job out of the page.
	printed func()
	// media is nil without a session, and mediaEnd takes it away: a function,
	// so that an app without one does not have the code.
	media    *session
	mediaEnd func()
	// awakeEnd ends what KeepAwake holds, nil when it holds nothing.
	awakeEnd func()
	// heard takes the messages of the page's worker.
	heard js.Func
}

// note is a notification that shows: the page's own (v), or one of its service
// worker's, which has a tag.
type note struct {
	v   js.Value
	ls  listeners
	reg js.Value // the worker's registration
	tag string
	// shown: the worker answered that it shows it.
	shown bool
}

// scripts are the schemes that run code, or show an address made here as if
// it were a page: never a link.
var scripts = [...]string{"javascript", "vbscript", "data", "blob"}

// OpenURI opens uri in another tab, or with the application of its scheme
// (mailto:). The browser may stop it outside a user's gesture, without
// telling.
func (d *desktop) OpenURI(_ platform.Window, uri string) error {
	if err := platform.CheckURI(uri); err != nil {
		return err
	}
	return d.b.openLink("OpenURI", uri, "noopener noreferrer", 0)
}

// openLink opens uri, which is absolute, as a click with mods held on a link
// with the relation rel does, and never in this page.
func (b *Backend) openLink(method, uri, rel string, mods platform.Modifiers) error {
	scheme, _, _ := strings.Cut(uri, ":")
	scheme = strings.ToLower(strings.TrimSpace(scheme))
	for _, s := range scripts {
		if scheme == s {
			return fmt.Errorf("web: %s: a page does not open %s: addresses", method, s)
		}
	}
	// A link, and not window.open: noopener makes that return null whether
	// it worked or not, and a scheme of an application opens an empty tab.
	a := document.Call("createElement", "a")
	a.Set("href", uri)
	a.Set("rel", rel)
	if scheme == "http" || scheme == "https" {
		a.Set("target", "_blank")
	} else {
		// The page stays, but the browser asks whether to leave it.
		b.leave.quiet = b.Now() + time.Second
	}
	return try(func() {
		if mods == 0 {
			a.Call("click")
			return
		}
		// The browser reads where from the click's modifiers, as React
		// Aria's openLink has it do. Safari does not: then it is a tab.
		a.Call("dispatchEvent", global.Get("MouseEvent").New("click", props("bubbles", true, "cancelable", true, "detail", 1,
			"shiftKey", mods&platform.ModShift != 0, "ctrlKey", mods&platform.ModCtrl != 0, "metaKey", mods&platform.ModSuper != 0)))
	})
}

// Notify shows a notification of the page's. The first asks the user for
// permission, which browsers give only during a gesture; a notification
// refused is reported closed. The icon is the site's. Actions need the service
// worker of a site built with tela build -web -offline, and so does a click
// after the page closed (notify_js.go).
func (d *desktop) Notify(n platform.Notification) (platform.NotificationID, error) {
	platform.CheckNotification(n)
	d.HearNotifications()
	api := global.Get("Notification")
	if !api.Truthy() || api.Get("permission").String() == "denied" {
		return 0, platform.ErrUnsupported
	}
	d.next++
	id := d.next
	if api.Get("permission").String() == "granted" {
		return id, d.show(id, n)
	}
	var p js.Value
	if err := try(func() { p = api.Call("requestPermission") }); err != nil {
		return 0, fmt.Errorf("web: %w", err)
	}
	await(p, func(v js.Value, err error) {
		if err != nil || v.String() != "granted" || d.show(id, n) != nil {
			d.event(id, platform.NotificationClosed)
		}
		d.b.pump()
	})
	return id, nil
}

func (d *desktop) show(id platform.NotificationID, n platform.Notification) error {
	if reg := worker(); reg.Truthy() {
		return try(func() { d.showWorker(reg, id, n) })
	}
	// Chromium on Android has the constructor only for service workers,
	// and throws.
	return try(func() {
		x := &note{v: global.Get("Notification").New(n.Title, props("body", n.Body))}
		d.keep(id, x)
		x.ls.on(x.v, "click", func(js.Value) {
			_ = try(func() { global.Call("focus") })
			d.event(id, platform.NotificationActivated)
			d.b.pump()
		})
		x.ls.on(x.v, "close", func(js.Value) {
			d.forget(id)
			d.event(id, platform.NotificationClosed)
			d.b.pump()
		})
	})
}

func (d *desktop) keep(id platform.NotificationID, x *note) {
	if d.notes == nil {
		d.notes = map[platform.NotificationID]*note{}
	}
	d.notes[id] = x
}

// forget returns the notification id and stops listening to it.
func (d *desktop) forget(id platform.NotificationID) *note {
	x := d.notes[id]
	if x != nil {
		delete(d.notes, id)
		x.ls.release()
	}
	return x
}

func (d *desktop) event(id platform.NotificationID, kind platform.NotificationEventKind) {
	d.b.loop.Enqueue(nil, platform.NotificationEvent{ID: id, Kind: kind})
}

// CloseNotification: see platform.Desktop.
func (d *desktop) CloseNotification(id platform.NotificationID) error {
	if x := d.forget(id); x != nil {
		x.close()
	}
	return nil
}

// Print shows the browser's print dialog for the job's PDF, in a hidden
// frame with the browser's own viewer. The browser does not tell whether the
// user printed, so the result says it did.
func (d *desktop) Print(job platform.PrintJob, done func(platform.PrintResult, error)) error {
	platform.CheckPrintJob(job, done != nil)
	if !global.Get("navigator").Get("pdfViewerEnabled").Truthy() {
		return fmt.Errorf("web: this browser shows no PDF to print: %w", platform.ErrUnsupported)
	}
	parts := global.Get("Array").New()
	parts.Call("push", fromBytes(job.PDF))
	url := global.Get("URL").Call("createObjectURL", global.Get("Blob").New(parts, props("type", "application/pdf")))
	fr := element("iframe", "position", "fixed", "right", "0", "bottom", "0", "width", "1px", "height", "1px", "border", "0", "opacity", "0")
	fr.Set("title", job.Title)
	var load js.Func
	load = js.FuncOf(func(js.Value, []js.Value) any {
		load.Release()
		err := try(func() {
			fr.Get("contentWindow").Call("focus")
			fr.Get("contentWindow").Call("print")
		})
		if err != nil {
			err = errors.Join(errors.New("web: the browser did not print the document"), err)
		}
		// The frame stays while the dialog may be up: until the next job.
		if d.printed != nil {
			d.printed()
		}
		d.printed = func() {
			fr.Call("remove")
			global.Get("URL").Call("revokeObjectURL", url)
		}
		d.b.loop.Post(func() { done(platform.PrintResult{Printed: err == nil}, err) })
		d.b.pump()
		return nil
	})
	fr.Set("onload", load)
	fr.Set("src", url)
	document.Get("body").Call("appendChild", fr)
	return nil
}

func (d *desktop) release() {
	if d.mediaEnd != nil {
		d.mediaEnd()
	}
	if d.awakeEnd != nil {
		d.awakeEnd()
	}
	// The worker's stay, as a desktop's do after their app.
	for id, x := range d.notes {
		if x.tag == "" {
			d.forget(id)
			x.v.Call("close")
		}
	}
	if d.heard.Truthy() {
		global.Get("telaNotify").Delete("on")
		d.heard.Release()
	}
	if d.printed != nil {
		d.printed()
	}
}
