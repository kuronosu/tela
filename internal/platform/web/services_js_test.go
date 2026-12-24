package web

import (
	"errors"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/platform"
)

// The tests of the services that the headless browser has not, or keeps to
// itself, with fakes of its objects. They run in a page, as TestConformance
// does.

// fakePage makes a backend, and what evaluates JavaScript to a string.
func fakePage(t *testing.T, script string) (b *Backend, is func(js, want string)) {
	t.Helper()
	made, err := New()
	if err != nil {
		t.Fatal(err)
	}
	b = made.(*Backend)
	global.Call("eval", `
		window.said = js => String(eval(js))
		window.fake = (o, name, value) => Object.defineProperty(o, name, { value, configurable: true, writable: true });`+script)
	return b, func(js, want string) {
		t.Helper()
		if got := global.Call("said", js).String(); got != want {
			t.Errorf("%s is %s, not %s", js, got, want)
		}
	}
}

// turn lets the browser settle its promises, and delivers what came of them.
func turn(b *Backend) {
	time.Sleep(20 * time.Millisecond)
	b.loop.Deliver(&heardEvents{})
}

func TestShare(t *testing.T) {
	b, is := fakePage(t, `
		window.shares = []; window.refuse = null; window.can = true
		fake(navigator, "userActivation", { isActive: false })
		fake(navigator, "canShare", () => can)
		fake(navigator, "share", async data => { shares.push(data); if (refuse) throw new DOMException("no", refuse) })
		window.oldFS = { open: fs.open, close: fs.close, fstat: fs.fstat, read: fs.read }
		Object.assign(fs, {
			open: (p, f, m, cb) => cb(null, 7), close: (fd, cb) => cb(null),
			fstat: (fd, cb) => cb(null, { dev: 0, ino: 1, mode: 0o100600, nlink: 1, uid: 0, gid: 0, rdev: 0, size: 2, blksize: 512, blocks: 1, atimeMs: 0, mtimeMs: 0, ctimeMs: 0, isDirectory: () => false }),
			read: (fd, buf, off, len, pos, cb) => { const n = window.eof ? 0 : 2; window.eof = true; if (n) buf.set([72, 105], off); cb(null, n) } })`)
	defer b.end()
	defer global.Call("eval", `for (const k of ["share", "canShare", "userActivation"]) delete navigator[k]; Object.assign(fs, oldFS)`)
	d := &b.services
	var got []string
	share := func(s platform.Share) error {
		got = nil
		err := d.Share(s, func(shared bool, err error) {
			switch {
			case err != nil:
				got = append(got, "failed")
			case shared:
				got = append(got, "shared")
			default:
				got = append(got, "canceled")
			}
		})
		turn(b)
		return err
	}
	link := platform.Share{Title: "Trip", URL: "https://example.com/trip"}
	if err := share(link); err == nil || errors.Is(err, platform.ErrUnsupported) || got != nil {
		t.Errorf("without a click: %v %q", err, got)
	}
	global.Get("navigator").Get("userActivation").Set("isActive", true)
	for _, c := range []struct{ refuse, want string }{{"", "shared"}, {"AbortError", "canceled"}, {"NotAllowedError", "failed"}} {
		global.Set("refuse", c.refuse)
		if err := share(link); err != nil || len(got) != 1 || got[0] != c.want {
			t.Errorf("%q: %v %q, want %q once", c.refuse, err, got, c.want)
		}
	}
	is(`JSON.stringify(shares[0])`, `{"title":"Trip","url":"https://example.com/trip"}`)
	if err := share(platform.Share{Files: []string{"/home/web/photo.JPG"}}); err != nil {
		t.Error(err)
	}
	is(`(f => [f.name, f.type, f.size])(shares.at(-1).files[0])`, "photo.JPG,image/jpeg,2")
	if err := share(platform.Share{}); err == nil {
		t.Error("shares nothing")
	}
	global.Set("can", false)
	if err := share(link); !errors.Is(err, platform.ErrUnsupported) || got != nil {
		t.Errorf("what the browser does not share: %v %q", err, got)
	}
	global.Get("navigator").Set("share", undef)
	if err := share(link); !errors.Is(err, platform.ErrUnsupported) {
		t.Errorf("without navigator.share: %v", err)
	}
}

func TestKeepAwake(t *testing.T) {
	b, is := fakePage(t, `
		window.locks = []; window.seen = "visible"; window.battery = true
		Object.defineProperty(document, "visibilityState", { get: () => seen, configurable: true })
		// A browser releases the locks of a page that is hidden.
		window.show = v => { seen = v ? "visible" : "hidden"; if (!v) locks.forEach(l => l.released = true); document.dispatchEvent(new Event("visibilitychange")) }
		window.held = () => locks.filter(l => !l.released).length
		fake(navigator, "wakeLock", { async request(kind) {
			if (!battery || seen == "hidden") throw new DOMException("no", "NotAllowedError")
			const l = { kind, released: false, async release() { this.released = true } }
			locks.push(l); return l } })`)
	defer global.Call("eval", `delete document.visibilityState; delete navigator.wakeLock`)
	defer b.end()
	d := &b.services
	keep := func(on bool) {
		t.Helper()
		if err := d.KeepAwake(on, "", nil); err != nil {
			t.Error(err)
		}
	}
	show := func(v bool) { global.Call("show", v); turn(b) }
	keep(false)
	keep(true)
	keep(true)
	turn(b)
	is(`held() + " " + locks[0].kind`, "1 screen")
	show(false)
	is(`held()`, "0")
	show(true)
	is(`held() + " of " + locks.length`, "1 of 2")
	show(true)
	is(`held() + " of " + locks.length`, "1 of 2")
	keep(false)
	turn(b)
	is(`held()`, "0")
	show(false)
	show(true)
	is(`held() + " of " + locks.length`, "0 of 2")

	// Let go before the browser answered, and refused for now.
	keep(true)
	keep(false)
	turn(b)
	is(`held() + " of " + locks.length`, "0 of 3")
	global.Set("battery", false)
	keep(true)
	turn(b)
	global.Set("battery", true)
	show(true)
	is(`held()`, "1")
	d.release()
	turn(b)
	is(`held()`, "0")

	global.Get("navigator").Set("wakeLock", undef)
	if err := d.KeepAwake(true, "", nil); !errors.Is(err, platform.ErrUnsupported) {
		t.Errorf("without navigator.wakeLock: %v", err)
	}
}

func TestNetwork(t *testing.T) {
	b, _ := fakePage(t, `fake(navigator, "onLine", true)
		window.network = on => { navigator.onLine = on; dispatchEvent(new Event(on ? "online" : "offline")) }`)
	defer global.Call("eval", `delete navigator.onLine`)
	defer b.end()
	d := &b.services
	var got []bool
	stop := d.WatchNetwork(func(online bool) { got = append(got, online) })
	if !d.Online() {
		t.Error("offline at first")
	}
	global.Call("network", false)
	turn(b)
	if d.Online() {
		t.Error("online after the network went")
	}
	global.Call("network", true)
	turn(b)
	global.Call("network", false)
	stop() // before the last news came to the app
	turn(b)
	global.Call("network", true)
	turn(b)
	if len(got) != 2 || got[0] || !got[1] {
		t.Errorf("told %v, want offline and online", got)
	}
}

func TestBadge(t *testing.T) {
	b, is := fakePage(t, `window.badges = []
		fake(navigator, "setAppBadge", async n => { badges.push(n); throw new DOMException("not installed", "InvalidStateError") })`)
	defer global.Call("eval", `delete navigator.setAppBadge`)
	defer b.end()
	d, app := &b.services, platform.HandlerApp{ID: "dev.telaui.live", Name: "Live"}
	for _, n := range []int{12, 0} {
		if err := d.SetBadge(app, n); err != nil {
			t.Error(err)
		}
	}
	turn(b)
	is(`badges`, "12,0")
	global.Get("navigator").Set("setAppBadge", undef)
	if err := d.SetBadge(app, 1); !errors.Is(err, platform.ErrUnsupported) {
		t.Errorf("without navigator.setAppBadge: %v", err)
	}
}
