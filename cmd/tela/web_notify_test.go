package main

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/testutil/chromium"
)

// notifyApp notifies with its upper half, and takes the last notification
// away with its lower one.
const notifyApp = `package main

import (
	"fmt"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/desktop"
	. "github.com/kuronosu/tela/h"
)

func screen() tela.Node {
	last := tela.UseRef(desktop.ShownNotification{})
	desktop.UseLaunch(func(l desktop.Launch) {
		if l.Source == desktop.LaunchNotification {
			fmt.Println("launched", l.Args, l.AtStart)
		}
	})
	return Div(Class("flex flex-col h-screen"),
		Button(Class("flex-1"), OnClick(func() {
			n, err := desktop.Notify(desktop.Notification{Title: "Done", Body: "All of it", Open: "notes:one",
				OnClose: func() { fmt.Println("dismissed") },
				Actions: []desktop.NotificationAction{
					{Label: "Reply", Open: "notes:reply", OnClick: func() { fmt.Println("replied") }},
					{Label: "Later"},
				}})
			if err != nil {
				fmt.Println(err)
			}
			last.Current = n
		}), Text("Notify")),
		Button(Class("flex-1"), OnClick(func() { last.Current.Close() }), Text("Close")),
	)
}

func main() { tela.Main(tela.App{Title: "Notes", Root: tela.C(screen)}) }
`

// TestBuildWebNotify clicks, with TELA_CHROMIUM=1, the notifications that the
// worker of a site shows (ADR-442). Nobody clicks a headless browser's, so the
// test gives the worker the events, and its window calls, which take a user's
// click, answer for themselves.
func TestBuildWebNotify(t *testing.T) {
	skipShort(t)
	if os.Getenv("TELA_CHROMIUM") != "1" {
		t.Skip("set TELA_CHROMIUM=1")
	}
	defer func(f func(string) (string, error)) { findBrotli = f }(findBrotli)
	findBrotli = func(string) (string, error) { return "", exec.ErrNotFound }
	dir := bundleModule(t, map[string]string{"notify/main.go": notifyApp})
	t.Chdir(dir)
	var stdout, stderr bytes.Buffer
	if code := run([]string{"build", "-web", "-offline", "./notify"}, &stdout, &stderr); code != 0 {
		t.Fatalf("code %d\n%s", code, stderr.String())
	}
	srv := httptest.NewServer(http.FileServer(http.Dir(filepath.Join(dir, "notify-web"))))
	defer srv.Close()

	const ready = `performance.getEntriesByName("tela-frame").length && window.telaNotify?.worker`
	const shown = `navigator.serviceWorker.ready.then((r) => r.getNotifications())`
	p := chromium.Launch(t, chromium.Options{Width: 600, Height: 400})
	p.Call("Browser.grantPermissions", map[string]any{"origin": srv.URL, "permissions": []string{"notifications"}}, nil)
	p.Open(srv.URL + "/")
	p.Wait(ready, 30*time.Second)
	w := p.Worker()
	w.Eval(`ExtendableEvent.prototype.waitUntil = function () {};
		WindowClient.prototype.focus = function () { self.focused = this.url; return Promise.resolve(this); };
		clients.openWindow = (url) => { self.opened = url; return new Promise((ok) => (self.openDone = ok)); };
		self.tell = async (type, action) => {
			const [n] = await registration.getNotifications();
			self.dispatchEvent(new NotificationEvent(type, { notification: n, action }));
		};
		// The page must not look for a notification while it is being shown:
		// Chromium loses it then.
		self.shows = 0;
		const show = registration.showNotification.bind(registration);
		registration.showNotification = (title, options) => show(title, options).then(() => { shows++; });`, nil)

	showing := func(p *chromium.Page, n int) {
		t.Helper()
		for end := time.Now().Add(10 * time.Second); ; time.Sleep(10 * time.Millisecond) {
			var got int
			if p.Eval(shown+`.then((l) => l.length)`, &got); got == n {
				return
			}
			if time.Now().After(end) {
				t.Fatalf("%d notifications, want %d: %q %q %q", got, n, p.Console(), p.Errors(), w.Errors())
			}
		}
	}
	// click clicks the upper half, which notifies, and waits until the worker
	// showed it.
	click := func(p *chromium.Page, x float64) {
		t.Helper()
		var before int
		w.Eval("shows", &before)
		p.Click(x, 100)
		w.Wait(fmt.Sprintf("shows > %d", before), 10*time.Second)
		showing(p, 1)
	}
	notify := func() {
		t.Helper()
		click(p, 300)
	}
	count := func(p *chromium.Page, line string) int {
		return strings.Count(strings.Join(p.Console(), "\n")+"\n", line+"\n")
	}
	says := func(p *chromium.Page, line string, times int) {
		t.Helper()
		for end := time.Now().Add(10 * time.Second); count(p, line) < times; time.Sleep(10 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatalf("not said %d times: %q in %q, errors %q %q", times, line, p.Console(), p.Errors(), w.Errors())
			}
		}
	}
	tell := func(event, action string) {
		t.Helper()
		w.Eval(`self.focused = self.opened = ''; tell('`+event+`', '`+action+`')`, nil)
		showing(p, 0)
	}

	notify()
	var n struct {
		Title, Body string
		Actions     []struct{ Action, Title string }
	}
	p.Eval(shown+`.then(([n]) => ({ title: n.title, body: n.body, actions: n.actions }))`, &n)
	if n.Title != "Done" || n.Body != "All of it" || len(n.Actions) != 2 || n.Actions[0].Title != "Reply" {
		t.Errorf("shown %+v", n)
	}

	// With the page that showed it: its handlers, or its link without one.
	tell("notificationclick", "")
	says(p, "launched [notes:one] false", 1)
	var focused string
	if w.Eval("self.focused", &focused); focused != srv.URL+"/" {
		t.Errorf("focused %q", focused)
	}
	notify()
	tell("notificationclick", "1")
	says(p, "replied", 1)
	notify()
	// A close by the user. The event that the test makes leaves it shown.
	w.Eval(`tell('notificationclose', '')`, nil)
	says(p, "dismissed", 1)
	w.Eval(`registration.getNotifications().then((l) => l.forEach((n) => n.close()))`, nil)
	showing(p, 0)

	// The app takes it away.
	notify()
	p.Click(300, 300)
	showing(p, 0)

	// The page closed: the click opens the app, which gets the link once.
	notify()
	p.Open("about:blank")
	before := len(p.Console())
	w.Eval(`self.opened = ''; tell('notificationclick', '')`, nil)
	w.Wait("self.opened", 10*time.Second)
	var opened string
	if w.Eval("self.opened", &opened); opened != srv.URL+"/" {
		t.Errorf("opened %q", opened)
	}
	p.Open(opened)
	// As openWindow does: before the program runs.
	w.Eval(`clients.matchAll({ type: 'window', includeUncontrolled: true }).then((l) => openDone(l.find((c) => c.url == self.opened)))`, nil)
	says(p, "launched [notes:one] true", 1)
	p.Wait(ready, 30*time.Second)
	time.Sleep(300 * time.Millisecond)
	if c := count(p, "launched [notes:one] true"); c != 1 {
		t.Errorf("the link came %d times: %q", c, p.Console()[before:])
	}

	// The page closed and another is open: it gets the link of the button, and
	// nothing for one without a link.
	notify()
	q := p.NewTab()
	q.Open(srv.URL + "/?second")
	q.Wait(ready, 30*time.Second)
	p.Open("about:blank")
	w.Eval(`self.focused = self.opened = ''; tell('notificationclick', '1')`, nil)
	says(q, "launched [notes:reply] false", 1)
	if w.Eval("self.focused", &focused); focused != srv.URL+"/?second" {
		t.Errorf("focused %q", focused)
	}
	click(q, 500)
	q.Open("about:blank")
	w.Eval(`self.opened = ''; tell('notificationclick', '2')`, nil)
	p.Open(srv.URL + "/")
	p.Wait(ready, 30*time.Second)
	if w.Eval("self.opened", &opened); opened != "" {
		t.Errorf("a button without a link opened %q", opened)
	}
	for _, x := range []*chromium.Page{p, q, w} {
		if errs := x.Errors(); len(errs) > 0 {
			t.Errorf("errors %q", errs)
		}
	}
	if slices.ContainsFunc(p.Console(), func(s string) bool { return strings.Contains(s, "desktop:") }) {
		t.Errorf("console %q", p.Console())
	}
}
