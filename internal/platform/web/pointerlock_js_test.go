package web

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/platform"
)

// TestPointerLock is about the browsers that the tests do not have, and about
// answers that come late. TestLivePointerLock has Chromium's own lock.
func TestPointerLock(t *testing.T) {
	b, is := fakePage(t, `
		window.how = "grant"; window.asks = []; window.target = null
		window.oldRequest = Element.prototype.requestPointerLock
		window.lock = el => { target = el; document.dispatchEvent(new Event("pointerlockchange")) }
		Object.defineProperty(document, "pointerLockElement", { get: () => target, configurable: true })
		fake(document, "exitPointerLock", () => { if (target) lock(null) })
		Element.prototype.requestPointerLock = function (o) {
			asks.push(o?.unadjustedMovement ? "raw" : "plain")
			const fail = name => { document.dispatchEvent(new Event("pointerlockerror")); throw new DOMException("no", name) }
			switch (how) {
			case "old": setTimeout(() => lock(this)); return
			case "old refusal": setTimeout(() => document.dispatchEvent(new Event("pointerlockerror"))); return
			case "late": return new Promise((ok, no) => { window.answer = how => how == "grant" ? ok(lock(this)) : no(new DOMException("no", "NotAllowedError")) })
			case "old late": window.answer = how => how == "grant" ? lock(this) : document.dispatchEvent(new Event("pointerlockerror")); return
			}
			return (async () => {
				await null
				if (how == "refuse") fail("NotAllowedError")
				if (how == "adjusted" && o) fail("NotSupportedError")
				lock(this)
			})()
		}`)
	defer global.Call("eval", `delete document.pointerLockElement; delete document.exitPointerLock; delete document.visibilityState
		Element.prototype.requestPointerLock = oldRequest`)
	defer b.end()
	open := func(o platform.WindowOptions) *Window {
		w, err := b.NewWindow(o)
		if err != nil {
			t.Fatal(err)
		}
		return w.(*Window)
	}
	w := open(platform.WindowOptions{Size: platform.Size{W: 200, H: 100}})
	expect := func(what, want string) {
		t.Helper()
		time.Sleep(20 * time.Millisecond)
		var heard heardEvents
		b.loop.Deliver(&heard)
		var got []string
		for _, e := range heard {
			switch e := e.(type) {
			case platform.PointerLockEvent:
				got = append(got, fmt.Sprint("lock ", e.Locked))
			case platform.FocusEvent:
				got = append(got, fmt.Sprint("focus ", e.Focused))
			}
		}
		if s := strings.Join(got, ", "); s != want {
			t.Errorf("%s gave %q, want %q", what, s, want)
		}
	}
	w.LockPointer()
	expect("asking without the focus", "lock false")
	w.takeFocus()
	expect("the focus", "focus true")
	for _, c := range []struct{ how, asks, want string }{
		{"grant", "raw", "lock true"},
		{"adjusted", "raw,plain", "lock true"},
		{"old", "raw", "lock true"},
		{"refuse", "raw", "lock false"},
		{"old refusal", "raw", "lock false"},
	} {
		global.Set("how", c.how)
		global.Call("eval", "asks.length = 0")
		w.LockPointer()
		w.LockPointer()
		expect(c.how, c.want)
		is("asks", c.asks)
		w.UnlockPointer()
		w.UnlockPointer()
		expect("giving back: "+c.how, "")
		is("target", "null")
	}
	for _, how := range []string{"grant", "old"} {
		global.Set("how", how)
		w.LockPointer()
		w.UnlockPointer()
		expect("giving up: "+how, "")
		is("target", "null")
	}
	// The answer to a request that the app gave up, with another one waiting.
	for _, how := range []string{"late", "old late"} {
		for _, c := range []struct{ answer, asks, want string }{
			{"grant", "raw", "lock true"},
			{"refuse", "raw,raw", "lock true"},
		} {
			global.Set("how", how)
			global.Call("eval", "asks.length = 0")
			w.LockPointer()
			w.UnlockPointer()
			w.LockPointer()
			expect(how+": no answer", "")
			global.Set("how", "grant")
			global.Call("answer", c.answer)
			expect(how+": "+c.answer, c.want)
			is("asks", c.asks)
			w.UnlockPointer()
			expect("giving back: "+how, "")

			global.Set("how", how)
			w.LockPointer()
			w.UnlockPointer()
			global.Call("answer", c.answer)
			expect(how+": an answer for nobody: "+c.answer, "")
			is("target", "null")
		}
	}
	global.Set("how", "grant")
	w.LockPointer()
	expect("asking", "lock true")
	global.Call("lock", nil)
	expect("the user's Escape", "lock false")

	w.LockPointer()
	expect("asking", "lock true")
	global.Call("eval", `Object.defineProperty(document, "visibilityState", { value: "hidden", configurable: true })
		document.dispatchEvent(new Event("visibilitychange")); delete document.visibilityState; document.dispatchEvent(new Event("visibilitychange"))`)
	expect("a hidden page", "lock false")
	is("target", "null")

	// The lock is of one of the page's windows.
	w.LockPointer()
	expect("asking", "lock true")
	f := open(platform.WindowOptions{Size: platform.Size{W: 100, H: 50}, Parent: w})
	f.presented = true // or it is hidden, and the browser does not focus it
	f.show()
	f.takeFocus()
	expect("another window's focus", "lock false, focus false, focus true")
	is("target", "null")
	w.LockPointer()
	expect("asking from the window behind", "lock false")
	f.LockPointer()
	expect("asking from the one in front", "lock true")
	f.Close()
	expect("closing it", "focus true")
	is("target", "null")

	global.Call("eval", "Element.prototype.requestPointerLock = undefined")
	w.LockPointer()
	expect("a browser without locks", "lock false")
}
