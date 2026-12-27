package main

import (
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/desktop"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/internal/core"
)

// serviceChecks are of what the app asks of the system.
var serviceChecks = []check{
	{name: "the clipboard takes text and gives it back", run: func(t *T) {
		const text = "Tela selftest ñ 🎉"
		// An iPhone asks the person before it gives another app's text, so what
		// was there is not read, nor put back.
		if runtime.GOOS == "ios" {
			t.notef("what was in the clipboard is not put back")
		} else {
			old := t.clipboard()
			defer t.ui(func(*core.Host) {
				if err := desktop.WriteClipboard(old); err != nil {
					t.notef("what was in the clipboard is not back: %v", err)
				}
			})
		}
		var err error
		t.ui(func(*core.Host) { err = desktop.WriteClipboardText(text) })
		t.must("writing", err)
		equal(t, "the clipboard", t.clipboardText(), text)
	}},
	{name: "a secret is kept and deleted", run: func(t *T) {
		const name, secret = "selftest", "a secret ñ 🎉"
		t.must("setting it", desktop.SetSecret(name, []byte(secret)))
		defer func() { _ = desktop.DeleteSecret(name) }()
		got, err := desktop.Secret(name)
		t.must("reading it", err)
		equal(t, "the secret", string(got), secret)
		t.must("deleting it", desktop.DeleteSecret(name))
		if got, err := desktop.Secret(name); !errors.Is(err, desktop.ErrSecretNotFound) {
			t.errorf("after it is deleted: %q, %v", got, err)
		}
	}},
	{name: "a notification is posted", run: func(t *T) {
		var err error
		t.ui(func(*core.Host) {
			var n desktop.ShownNotification
			if n, err = desktop.Notify(desktop.Notification{Title: "Tela selftest", Body: "A check, taken away at once."}); err == nil {
				err = n.Close()
			}
		})
		t.must("notifying", err)
	}},
	{name: "the icon takes a number", run: func(t *T) {
		var err error
		t.ui(func(*core.Host) { err = desktop.SetBadge(3) })
		t.must("showing it", err)
		t.ui(func(*core.Host) { err = desktop.SetBadge(0) })
		t.must("taking it away", err)
	}},
	{name: "the screen is kept on and let go", run: func(t *T) {
		var err error
		var keep func(bool)
		t.show(tela.C(func() tela.Node {
			on, set := tela.UseStateSet(true)
			err, keep = desktop.UseKeepAwake(on), set
			return Div()
		}))
		for _, on := range []bool{true, false} {
			keep(on)
			t.frame()
			var got error
			t.ui(func(*core.Host) { got = err })
			t.must(fmt.Sprintf("keeping it on: %v", on), got)
		}
	}},
	{name: "the system says there is a network", run: func(t *T) {
		var online bool
		t.show(tela.C(func() tela.Node {
			online = desktop.UseOnline()
			return Div()
		}))
		var got bool
		t.ui(func(*core.Host) { got = online })
		if !got {
			t.skipf("no network")
		}
	}},
	{name: "a name answers over HTTPS", limit: 20 * time.Second, run: func(t *T) {
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		defer cancel()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://telaui.dev", nil)
		t.must("the request", err)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			if runtime.GOOS == "js" {
				t.skipf("a page reaches only the servers that allow it: %v", err)
			}
			// With no way out, an address fails as the name does.
			c, dial := net.DialTimeout("tcp", "1.1.1.1:443", 3*time.Second)
			if dial != nil {
				t.skipf("no network: %v", err)
			}
			_ = c.Close()
			t.fatalf("%v", err)
		}
		defer res.Body.Close()
		n, err := io.Copy(io.Discard, res.Body)
		t.must("reading the answer", err)
		equal(t, "the status", res.StatusCode, http.StatusOK)
		t.notef("%s, %d bytes", res.Proto, n)
	}},
	{name: "where the device is", limit: 30 * time.Second, run: func(t *T) {
		limit := 5 * time.Second
		if asks() {
			limit = 20 * time.Second // the first time, a person answers
		}
		ctx, cancel := context.WithTimeout(context.Background(), limit)
		defer cancel()
		at, err := desktop.CurrentLocation(ctx, desktop.ApproximateLocation)
		for _, why := range []error{desktop.ErrLocationDenied, desktop.ErrLocationUnavailable, desktop.ErrLocationInsecure, context.DeadlineExceeded} {
			if errors.Is(err, why) {
				t.skipf("no position: %v", err)
			}
		}
		t.must("asking", err)
		// The place is the user's: only how sure it is goes in the report.
		if at.Latitude < -90 || at.Latitude > 90 || at.Longitude < -180 || at.Longitude > 180 || at.Accuracy < 0 {
			t.errorf("the position is out of range")
		}
		t.notef("to within %.0f m", at.Accuracy)
	}},
	{name: "the app's folders take files", run: func(t *T) {
		for _, d := range []struct {
			name string
			dir  func() (string, error)
		}{{"config", desktop.ConfigDir}, {"data", desktop.DataDir}, {"cache", desktop.CacheDir}, {"state", desktop.StateDir}, {"log", desktop.LogDir}} {
			dir, err := d.dir()
			t.must(d.name, err)
			path := filepath.Join(dir, "selftest.txt")
			t.must("writing in "+d.name, os.WriteFile(path, []byte(d.name), 0o600))
			got, err := os.ReadFile(path)
			t.must("reading in "+d.name, err)
			equal(t, "the file in "+d.name, string(got), d.name)
			t.must("removing in "+d.name, os.Remove(path))
		}
	}},
	{name: "a store keeps a value on disk", run: func(t *T) {
		dir, err := desktop.CacheDir()
		t.must("the folder", err)
		path := filepath.Join(dir, "selftest-store.json")
		s, err := desktop.OpenStore(path)
		t.must("opening it", err)
		defer func() { _ = os.Remove(path) }()
		t.must("setting", s.Set("name", "Ana ñ"))
		var got string
		if !s.Get("name", &got) || got != "Ana ñ" {
			t.errorf("the store gives %q", got)
		}
		t.must("writing", s.Flush())
		b, err := os.ReadFile(path)
		t.must("reading the file", err)
		if !strings.Contains(string(b), "Ana ñ") {
			t.errorf("the file has %s", b)
		}
		s.Delete("name")
		t.must("writing again", s.Flush())
	}},
	{name: "what cannot be opened or shared is an error", run: func(t *T) {
		missing := filepath.Join(os.TempDir(), "tela-selftest-not-there.txt")
		never := func(bool, error) {}
		t.ui(func(*core.Host) {
			for _, c := range []struct {
				what string
				err  error
			}{
				{"a link without a scheme", tela.OpenURL("telaui.dev")},
				{"a file as a link", tela.OpenURL("file:///etc/hosts")},
				{"a file that is not there", tela.OpenPath(missing)},
				{"sharing nothing", desktop.Share(desktop.ShareData{}, never)},
				{"sharing a link without a scheme", desktop.Share(desktop.ShareData{URL: "telaui.dev"}, never)},
				{"sharing a file that is not there", desktop.Share(desktop.ShareData{Files: []string{missing}}, never)},
			} {
				if c.err == nil {
					t.errorf("%s is no error", c.what)
				}
			}
		})
	}},
	{name: "a tray icon comes and goes", run: func(t *T) {
		icon := image.NewRGBA(image.Rect(0, 0, 32, 32))
		draw.Draw(icon, icon.Rect, image.NewUniform(color.RGBA{R: 220, A: 255}), image.Point{}, draw.Src)
		var failed error
		t.show(Div(desktop.Tray{Icon: []image.Image{icon}, Tooltip: "Tela selftest", OnError: func(err error) { failed = err }}))
		var err error
		t.ui(func(*core.Host) { err = failed })
		t.must("the tray", err)
		t.show(Div())
	}},

	{name: "a file is chosen and read", hand: true, run: func(t *T) {
		path := t.choose("Open a file…", func(done func(string, error)) error { return desktop.OpenFile(done) })
		b, err := os.ReadFile(path)
		t.must("reading it", err)
		t.notef("%d bytes", len(b))
	}},
	{name: "a file is saved", hand: true, run: func(t *T) {
		const text = "Saved by the Tela selftest ñ 🎉\n"
		path := t.choose("Save a file…", func(done func(string, error)) error {
			return desktop.SaveFile(done, desktop.DefaultName("tela-selftest.txt"), desktop.Filter("Text", "*.txt"))
		})
		t.must("writing it", os.WriteFile(path, []byte(text), 0o600))
		b, err := os.ReadFile(path)
		t.must("reading it", err)
		equal(t, "the file", string(b), text)
	}},
	{name: "a folder is picked", hand: true, run: func(t *T) {
		path := t.choose("Pick a folder…", func(done func(string, error)) error { return desktop.PickFolder(done) })
		in, err := os.ReadDir(path)
		t.must("reading it", err)
		t.notef("%d entries", len(in))
	}},
	{name: "a text is shared", hand: true, run: func(t *T) {
		t.byTouch("Share a text…", func() error {
			return desktop.Share(desktop.ShareData{Title: "Tela selftest", Text: "Hello from Tela ñ 🎉"}, func(bool, error) {})
		})
		if !t.ask("Did the system's share sheet open with the text?") {
			t.errorf("no share sheet")
		}
	}},
	{name: "a link opens in the browser", hand: true, run: func(t *T) {
		t.byTouch("Open telaui.dev", func() error { return tela.OpenURL("https://telaui.dev") })
		if !t.ask("Did telaui.dev open in the browser?") {
			t.errorf("the link did not open")
		}
	}},
	{name: "a file opens in its program", hand: true, run: func(t *T) {
		path := t.cached("tela-selftest.txt")
		defer func() { _ = os.Remove(path) }()
		t.byTouch("Open a text file", func() error { return tela.OpenPath(path) })
		if !t.ask("Did a program show the text of tela-selftest.txt?") {
			t.errorf("the file did not open")
		}
	}},
	{name: "a notification is touched", hand: true, run: func(t *T) {
		touched := make(chan bool, 1)
		hear := func(yes bool) { offer(touched, yes) }
		t.byTouch("Send a notification", func() error {
			_, err := desktop.Notify(desktop.Notification{Title: "Tela selftest", Body: "Touch this notification.",
				OnClick: func() { hear(true) }, OnClose: func() { hear(false) }})
			return err
		})
		t.show(Div(Class("p-4 flex flex-col items-start gap-4"), Text("Touch the notification."), button("It does not show", func() { hear(false) })))
		if !<-touched {
			t.errorf("the notification went away without a touch: dismissed, expired or not allowed")
		}
	}},
	{name: "a message box is answered", hand: true, run: func(t *T) {
		answered := make(chan desktop.Answer, 1)
		t.byTouch("Show a message box", func() error {
			m := desktop.Message{Title: "Tela selftest", Text: "Answer Yes.", Buttons: desktop.ButtonsYesNo}
			return desktop.ShowMessage(m, func(a desktop.Answer) { offer(answered, a) })
		})
		equal(t, "the answer", <-answered, desktop.AnswerYes)
	}},
	{name: "a file goes to the trash", hand: true, run: func(t *T) {
		path := t.cached("tela-selftest.txt")
		defer func() { _ = os.Remove(path) }()
		t.must("moving it", desktop.MoveToTrash(path))
		if _, err := os.Stat(path); err == nil {
			t.errorf("the file is still there")
		}
		if !t.ask("Is tela-selftest.txt in the trash? You may delete it there.") {
			t.errorf("the file is not in the trash")
		}
	}},
	// This clears every recent document of the app.
	{name: "a file in the recent ones", hand: true, run: func(t *T) {
		path := t.cached("tela-selftest.txt")
		defer func() { _ = os.Remove(path) }()
		t.must("adding it", desktop.AddRecentDocument(path))
		if !t.ask("Is tela-selftest.txt among the system's recent files? (Windows lists only the types the app opens.)") {
			t.errorf("it is not there")
		}
		t.must("clearing them", desktop.ClearRecentDocuments())
	}},
	{name: "start at login is set and taken back", hand: true, run: func(t *T) {
		was, err := desktop.StartsAtLogin()
		t.must("reading it", err)
		defer func() { _ = desktop.SetStartAtLogin(was) }()
		for _, on := range []bool{true, false} {
			t.must(fmt.Sprintf("setting it %v", on), desktop.SetStartAtLogin(on))
			got, err := desktop.StartsAtLogin()
			t.must("reading it", err)
			equal(t, "it starts at login", got, on)
		}
	}},
	{name: "a global shortcut is pressed", hand: true, run: func(t *T) {
		status := make(chan desktop.ShortcutStatusEvent, 1)
		pressed := make(chan bool, 1)
		t.show(Div(Class("p-4 flex flex-col items-start gap-4"),
			Text("Press Ctrl+Alt+Shift+T (the desktop may ask to bind it, or bind other keys)."),
			button("It does nothing", func() { offer(pressed, false) }),
			desktop.GlobalShortcut{ID: "selftest", Keys: "Ctrl+Alt+Shift+T", Description: "Try the Tela selftest",
				OnPress:  func() { offer(pressed, true) },
				OnStatus: func(e desktop.ShortcutStatusEvent) { offer(status, e) }}))
		for {
			select {
			case e := <-status:
				if errors.Is(e.Err, desktop.ErrAppNotRegistered) {
					t.skipf("an installed app only: %v", e.Err)
				}
				if e.Status != desktop.ShortcutBound {
					t.must("registering it", e.Err)
				}
			case yes := <-pressed:
				if !yes {
					t.errorf("the shortcut does not reach the app")
				}
				return
			}
		}
	}},
}

// offer sends v unless one that was sent still waits: a callback on the UI
// thread must not block.
func offer[V any](to chan V, v V) {
	select {
	case to <- v:
	default:
	}
}

// clipboard reads what the clipboard holds, to put it back. A check that cannot
// read it ends here, before it writes over it.
func (t *T) clipboard() *tela.DataTransfer {
	type answer struct {
		dt  *tela.DataTransfer
		err error
	}
	got := make(chan answer, 1)
	var err error
	t.ui(func(*core.Host) {
		err = desktop.ReadClipboard(func(dt *tela.DataTransfer, err error) { offer(got, answer{dt, err}) })
	})
	if errors.Is(err, desktop.ErrUnsupported) { // a clipboard of text alone
		dt := &tela.DataTransfer{}
		if s := t.clipboardText(); s != "" {
			dt.SetText(s)
		}
		return dt
	}
	t.must("reading", err)
	a := <-got
	t.mustRead(a.err)
	return a.dt
}

// clipboardText reads the clipboard's text.
func (t *T) clipboardText() string {
	type answer struct {
		text string
		err  error
	}
	got := make(chan answer, 1)
	var err error
	t.ui(func(*core.Host) {
		err = desktop.ReadClipboardText(func(s string, err error) { offer(got, answer{s, err}) })
	})
	t.must("reading", err)
	a := <-got
	t.mustRead(a.err)
	return a.text
}

// mustRead is must for a read of the clipboard, which a browser gives to a page
// only in some cases.
func (t *T) mustRead(err error) {
	if err != nil && runtime.GOOS == "js" {
		t.skipf("the browser does not let the page read the clipboard: %v", err)
	}
	t.must("reading", err)
}

// byTouch shows a button that does open, and waits until a person touched it: a
// browser opens its dialogs and sheets only in a touch.
func (t *T) byTouch(label string, open func() error) {
	done := make(chan error, 1)
	t.show(Div(Class("p-4 flex flex-col items-start"), button(label, func() { offer(done, open()) })))
	t.must(label, <-done)
}

// choose opens a dialog of the system's files by a touch and returns what the
// person chose there.
func (t *T) choose(label string, open func(done func(string, error)) error) string {
	type chosen struct {
		path string
		err  error
	}
	got := make(chan chosen, 1)
	t.byTouch(label, func() error {
		return open(func(path string, err error) { offer(got, chosen{path, err}) })
	})
	c := <-got
	t.must(label, c.err)
	if c.path == "" {
		t.skipf("canceled")
	}
	return c.path
}

// cached writes a text file in the app's cache folder.
func (t *T) cached(name string) string {
	dir, err := desktop.CacheDir()
	t.must("the folder", err)
	path := filepath.Join(dir, name)
	t.must("writing "+name, os.WriteFile(path, []byte("A file of the Tela selftest.\n"), 0o600))
	return path
}
