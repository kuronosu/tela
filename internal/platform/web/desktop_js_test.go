package web

import (
	"image"
	"syscall/js"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/platform"
)

// TestReleases runs in a page, as TestConformance does: what a notification
// and a print job hold goes with them.
func TestReleases(t *testing.T) {
	made, err := New()
	if err != nil {
		t.Fatal(err)
	}
	b := made.(*Backend)
	defer b.end()
	d := &b.services
	global.Call("eval", `
		window.shown = []; window.urls = new Set(); window.stale = 0
		window.Notification = class extends EventTarget {
			static permission = "granted"
			constructor() { super(); this.fs = {}; shown.push(this) }
			addEventListener(name, f) { this.fs[name] = f }
			close() { this.fire("close") }
			fire(name) { (this.fs[name] || this["on" + name])(new Event(name)) }
		}
		Object.defineProperty(navigator, "pdfViewerEnabled", {value: true})
		const make = URL.createObjectURL, drop = URL.revokeObjectURL, error = console.error
		URL.createObjectURL = b => { const u = make.call(URL, b); urls.add(u); return u }
		URL.revokeObjectURL = u => { urls.delete(u); drop.call(URL, u) }
		console.error = (...a) => { String(a[0]).includes("released function") ? stale++ : error(...a) }`)
	stale := func() int { return global.Get("stale").Int() }

	// Closed by the user, and by the app.
	for i, end := range []func(id platform.NotificationID, v js.Value){
		func(_ platform.NotificationID, v js.Value) { v.Call("fire", "close") },
		func(id platform.NotificationID, _ js.Value) { _ = d.CloseNotification(id) },
	} {
		id, err := d.Notify(platform.Notification{Title: "Done"})
		if err != nil {
			t.Fatal(err)
		}
		v := global.Get("shown").Index(i)
		v.Call("fire", "click")
		if stale() != i {
			t.Fatalf("a click on notification %d is not heard", i)
		}
		end(id, v)
		before := stale()
		v.Call("fire", "click")
		if len(d.notes) != 0 || stale() != before+1 {
			t.Errorf("notification %d is held after it closed: %d are, and its function is released: %v", i, len(d.notes), stale() > before)
		}
		global.Set("stale", i+1)
	}

	frames := func() int { return document.Call("querySelectorAll", "iframe").Length() }
	for range 3 {
		job := platform.PrintJob{Title: "Page", PDF: []byte("%PDF-1.4\n%%EOF"), Pages: 1, PageSize: platform.PrintSize{W: 100, H: 100},
			Render: func(int, float64, *image.RGBA) error { return nil }}
		if err := d.Print(job, func(platform.PrintResult, error) {}); err != nil {
			t.Fatal(err)
		}
		global.Call("eval", `window.loaded = false; [...document.querySelectorAll("iframe")].at(-1).addEventListener("load", () => loaded = true)`)
		for end := time.Now().Add(10 * time.Second); !global.Get("loaded").Bool() && time.Now().Before(end); {
			time.Sleep(10 * time.Millisecond)
		}
		if f, u := frames(), global.Get("urls").Get("size").Int(); f != 1 || u != 1 {
			t.Errorf("%d frames and %d addresses after a print, want one of each", f, u)
		}
	}
	d.release()
	if f, u := frames(), global.Get("urls").Get("size").Int(); f != 0 || u != 0 {
		t.Errorf("%d frames and %d addresses at the end", f, u)
	}
}
