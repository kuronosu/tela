package webdist

import (
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/testutil/chromium"
)

// tabsPage is a page with the files of an app and no program: the calls are
// the ones Go's os package makes, each ended when it returns.
const tabsPage = `<!doctype html><script>
window.fs = {}, window.path = {}, window.process = {}
</script><script src="files.js"></script><script>
const call = (k, ...a) => { let r; fs[k](...a, (e, v) => r = e ? e.code : v); return r }
const open = (p, flags) => call("open", p, flags, 0o600)
const put = (f, s) => { const b = typeof s == "string" ? new TextEncoder().encode(s) : s; return call("write", f, b, 0, b.length, null) }
const get = (f, at = 0) => { const b = new Uint8Array(99), n = call("read", f, b, 0, 99, at); return typeof n == "string" ? n : new TextDecoder().decode(b.slice(0, n)) }
const write = (p, s) => { const f = open(p, 577); put(f, s); call("close", f) }
const read = p => { const f = open(p, 0); if (typeof f == "string") return f; const s = get(f); call("close", f); return s }
const size = p => { const s = call("stat", p); return typeof s == "string" ? s : s.size }
telaFiles.open().then(() => window.up = 1)
</script>`

func tabsSite(t *testing.T) string {
	t.Helper()
	live(t)
	return chromium.Serve(t, map[string][]byte{"files.js": tightJS(filesJS)}, []byte(tabsPage))
}

func openTab(t *testing.T, p *chromium.Page, url string) filesPage {
	t.Helper()
	p.Open(url)
	p.Wait("window.up", 5*time.Second)
	return filesPage{p, t}
}

// saved waits until the browser's database has what the page sent it: it makes a
// transaction after the others.
func (p filesPage) saved() {
	p.t.Helper()
	p.Eval(`(async () => {
		const q = indexedDB.open("files:" + new URL(".", document.baseURI))
		await new Promise((ok, no) => { q.onsuccess = ok; q.onerror = no })
		const tx = q.result.transaction("f")
		tx.objectStore("f").count()
		await new Promise((ok, no) => { tx.oncomplete = ok; tx.onabort = no })
		q.result.close()
	})()`, nil)
}

// TestLiveFilesKilled ends a page right after it wrote, from its next turn on,
// in ways that tell it nothing or little: what it wrote is there.
func TestLiveFilesKilled(t *testing.T) {
	url := tabsSite(t)
	p := chromium.Launch(t, chromium.Options{})
	for _, tc := range []struct {
		name string
		end  func(tab filesPage, kill func())
	}{
		{"killed", func(_ filesPage, kill func()) { kill() }},
		{"closed", func(tab filesPage, _ func()) { tab.Call("Page.close", nil, nil) }},
		{"reloaded", func(tab filesPage, _ func()) { tab.Eval("location.reload()", nil) }},
	} {
		tab := openTab(t, p.NewTab(), url)
		tab.Eval(`write("/home/web/gone", "1"); write("/home/web/old", "1"); 0`, nil)
		tab.saved()
		kill := tab.Killer()
		tab.Eval(`for (const n of [10, 60000, 60001]) write("/home/web/" + n, new Uint8Array(n).fill(65))
			call("unlink", "/home/web/gone"); call("rename", "/home/web/old", "/home/web/new")
			const log = open("/home/web/log", 1 | 64 | 1024); put(log, "1"); 0`, nil)
		tab.Eval(`put(log, "2"); 0`, nil) // while the first is on its way
		tab.Eval(`write("/home/web/3000000", new Uint8Array(3e6)); 0`, nil)
		tc.end(tab, kill)
		tab = openTab(t, p.NewTab(), url)
		var got string
		tab.Eval(`[10, 60000, 60001, 3e6].map(n => size("/home/web/" + n)).concat(["gone", "old", "new", "log"].map(s => read("/home/web/" + s))).join()`, &got)
		if want := "10,60000,60001,3000000,ENOENT,ENOENT,1,12"; got != want {
			t.Errorf("%s: the files are %s, want %s", tc.name, got, want)
		}
		tab.Eval(`for (const s of call("readdir", "/home/web")) call("unlink", "/home/web/" + s); 0`, nil)
		tab.saved()
	}
}

// TestLiveFilesHidden writes in a page that nobody sees. A large file that comes
// in pieces, as a download does, is not sent whole at each, which kept the
// database from the app's other tabs; and what the program writes as the page
// goes, large or not, and a new name are on their way at once: a page killed
// without a word loses none of it that the browser had time to write.
func TestLiveFilesHidden(t *testing.T) {
	url := tabsSite(t)
	p := chromium.Launch(t, chromium.Options{})
	const hide = `Object.defineProperty(document, "hidden", { configurable: true, get: () => true }); dispatchEvent(new Event("visibilitychange")); 0`
	tab := filesPage{p.NewTab(), t}
	tab.Call("Page.addScriptToEvaluateOnNewDocument", map[string]any{"source": `window.sent = 0; window.sizes = {}; const put_ = IDBObjectStore.prototype.put
		IDBObjectStore.prototype.put = function (...a) { sent += a[0].length || 0; if (a[0].n) sizes[a[1]] = a[0].n; return put_.apply(this, a) }`}, nil)
	tab = openTab(t, tab.Page, url)
	tab.Eval(`write("/home/web/settings", "mine"); 0`, nil)
	tab.saved()
	tab.Eval(hide, nil)
	tab.Eval(`(async () => {
		const f = open("/home/web/large", 577), turn = new MessageChannel()
		for (let i = 0; i < 160; i++) {
			put(f, new Uint8Array(65536))
			await new Promise(ok => { turn.port1.onmessage = ok; turn.port2.postMessage(0) })
		}
		call("close", f)
	})()`, nil)
	other := openTab(t, p.NewTab(), url)
	other.expect(`read("/home/web/settings")`, "mine")
	time.Sleep(3 * time.Second)
	other.expect(`size("/home/web/large")`, "10485760")
	var sent float64
	if tab.Eval("sent", &sent); sent > 60e6 {
		t.Errorf("10 MB in pieces took %.0f MB", sent/1e6)
	}

	// Each line is a turn of the page's.
	kill := tab.Killer()
	tab.Eval(`Object.defineProperty(document, "hidden", { configurable: true, get: () => false }); dispatchEvent(new Event("visibilitychange")); 0`, nil)
	tab.Eval(`write("/home/web/doc", new Uint8Array(3e6)); 0`, nil)
	tab.Eval(`addEventListener("visibilitychange", () => write("/home/web/doc", new Uint8Array(3000001)), { once: true }); `+hide, nil)
	tab.Eval(`(async () => { for (let i = 0; i <= 300; i++) { write("/home/web/small", "x".repeat(90000) + i); await 0 } })()`, nil)
	var got string
	tab.Eval(`(async () => { call("rename", "/home/web/large", "/home/web/moved"); await 0; return ["doc", "moved"].map(s => sizes["/home/web/" + s]).join() })()`, &got)
	if want := "3000001,10485760"; got != want {
		t.Errorf("the page sent %s by the end of its turn, want %s", got, want)
	}
	tab.Wait(`sizes["/home/web/small"] == 90003`, 5*time.Second)
	// The browser drops what it has not written yet of a page that is gone.
	tab.saved()
	kill()
	next := openTab(t, p.NewTab(), url)
	next.expect(`["doc", "small", "moved", "large"].map(s => size("/home/web/" + s)).join()`, "3000001,90003,10485760,ENOENT")

	// A large file that is rewritten goes once the former write is kept, and not
	// at its turn, 3 s here, which a page killed meanwhile does not reach.
	tab = filesPage{p.NewTab(), t}
	tab.Call("Page.addScriptToEvaluateOnNewDocument", map[string]any{"source": `window.sends = []; const put_ = IDBObjectStore.prototype.put
		IDBObjectStore.prototype.put = function (...a) { a[1] == "/home/web/twice" && sends.push(performance.now()); return put_.apply(this, a) }
		window.keeps = [], window.news = new BroadcastChannel("files:" + new URL(".", document.baseURI))
		news.onmessage = () => keeps.push(performance.now())`}, nil)
	tab = openTab(t, tab.Page, url)
	tab.Eval(hide, nil)
	tab.Eval(`write("/home/web/twice", new Uint8Array(3e7)); 0`, nil)
	tab.Eval(`write("/home/web/twice", new Uint8Array(30000001)); 0`, nil)
	tab.Wait("keeps.length == 2", 30*time.Second)
	var waited float64
	if tab.Eval("sends[1] - keeps[0]", &waited); waited > 1000 {
		t.Errorf("the second write went %.0f ms after the first was kept", waited)
	}
	tab.Killer()()
	openTab(t, p.NewTab(), url).expect(`size("/home/web/twice")`, "30000001")
}

// TestLiveFilesClosed writes after the browser closed the database: with the
// site's data, or on its own and without a word. What is written then is kept,
// and where the database does not open again the program is told.
func TestLiveFilesClosed(t *testing.T) {
	url := tabsSite(t)
	p := chromium.Launch(t, chromium.Options{})
	for _, tc := range []struct {
		name, js, old string
		gone          bool
	}{
		{name: "deleted", old: "ENOENT"},
		{name: "closed", js: "base.close()", old: "1"},
		{name: "gone", js: "IDBFactory.prototype.open = () => { const q = {}; setTimeout(() => q.onerror()); return q }; base.close()", gone: true},
	} {
		tab := filesPage{p.NewTab(), t}
		tab.Call("Page.addScriptToEvaluateOnNewDocument", map[string]any{"source": `const open_ = IDBFactory.prototype.open
			IDBFactory.prototype.open = function (...a) { const q = open_.apply(this, a); q.addEventListener("success", () => window.base = q.result); return q }
			window.errors = []; addEventListener("error", e => errors.push(e.message))
			window.kept = new Set, window.news = new BroadcastChannel("files:" + new URL(".", document.baseURI))
			news.onmessage = e => e.data.forEach((_, p) => kept.add(p))`}, nil)
		tab = openTab(t, tab.Page, url)
		tab.Eval(`write("/home/web/old", "1"); 0`, nil)
		tab.Wait(`kept.has("/home/web/old")`, 5*time.Second)
		if tc.js == "" {
			tab.Call("Storage.clearDataForOrigin", map[string]any{"origin": url, "storageTypes": "indexeddb"}, nil)
		} else {
			tab.Eval(tc.js+"; 0", nil)
		}
		tab.Eval(`write("/home/web/new", "2"); 0`, nil)
		if !tc.gone {
			tab.Wait(`kept.has("/home/web/new")`, 5*time.Second)
			tab.expect("errors.join()", "")
		} else {
			time.Sleep(1300 * time.Millisecond)
			tab.expect("errors.join()", "")
			tab.expect(`(f => put(f, "3"))(open("/home/web/more", 577))`, "ENOSPC")
			continue
		}
		tab.Eval("window.up = 0; location.reload()", nil)
		tab.Wait("window.up", 5*time.Second)
		tab.expect(`read("/home/web/new")`, "2")
		tab.expect(`read("/home/web/old")`, tc.old)
		tab.Eval(`for (const s of call("readdir", "/home/web")) call("unlink", "/home/web/" + s); 0`, nil)
		tab.saved()
		tab.Call("Page.close", nil, nil)
	}
}

// TestLiveFilesRoom has no room for a file once, in a browser that does not say
// how much it gives: after a write that was kept, there is room again.
func TestLiveFilesRoom(t *testing.T) {
	url := tabsSite(t)
	tab := filesPage{chromium.Launch(t, chromium.Options{}), t}
	tab.Call("Page.addScriptToEvaluateOnNewDocument", map[string]any{"source": `delete StorageManager.prototype.estimate
		const put_ = IDBObjectStore.prototype.put
		IDBObjectStore.prototype.put = function (...a) { if (window.full) throw new DOMException("full", "QuotaExceededError"); return put_.apply(this, a) }`}, nil)
	tab = openTab(t, tab.Page, url)
	tab.Eval(`window.full = true; write("/home/web/one", "1"); 0`, nil)
	time.Sleep(200 * time.Millisecond)
	const more = `(f => { const n = put(f, "22"); call("close", f); return n })(open("/home/web/two", 577))`
	tab.expect(more, "ENOSPC")
	tab.Eval(`full = false; call("mkdir", "/home/web/dir", 0o700); 0`, nil)
	time.Sleep(200 * time.Millisecond)
	tab.expect(more, "2")
}

// TestLiveFilesTakenIn renames files of the user's, which are read as the
// program asks, into the app's folder: another tab and the next visit have
// what is in them.
func TestLiveFilesTakenIn(t *testing.T) {
	url := tabsSite(t)
	p := chromium.Launch(t, chromium.Options{})
	a, b := openTab(t, p, url), openTab(t, p.NewTab(), url)
	const names = `["one", "dir/in", "dir/deep/er", "two", "empty"].map(s => s + ":" + size("/home/web/" + s) + read("/home/web/" + s).slice(0, 3)).join()`
	const want = "one:3one,dir/in:2in,dir/deep/er:200000AAA,two:3two,empty:0"
	a.Eval(`const file = (s, t) => new File([s], "x", { lastModified: t })
		var d = telaFiles.mount([["one", file("one", 5000)], ["dir/in", file("in")], ["dir/deep/er", file("A".repeat(200000))], ["two", file("two")], ["empty", file("")]])
		var opened = open(d + "/one", 0)
		var done = ["one", "dir", "empty"].map(s => call("rename", d + "/" + s, "/home/web/" + s))
		// By way of a folder that is not kept.
		done.push(call("rename", d + "/two", "/tmp/two"), call("rename", "/tmp/two", "/home/web/two")); 0`, nil)
	a.expect("done.join()", ",,,,")
	a.expect(names, want)
	a.expect("get(opened)", "one")
	b.expect(names, want)
	// The user's folder can only be read, but this one is the app's now.
	a.expect(`(write("/home/web/dir/deep/new", "new"), read("/home/web/dir/deep/new"))`, "new")
	a.Eval("window.up = 0; location.reload()", nil)
	a.Wait("window.up", 5*time.Second)
	a.expect(names, want)
	a.expect(`call("stat", "/home/web/one").mtimeMs`, "5000") // a rename changes no time

	// One the browser can no longer read stays where it is, and says so.
	a.Eval(`var f = new File(["gone"], "x"); f.slice = () => { throw new Error() }
		d = telaFiles.mount([["gone", f]]); write("/home/web/kept", "kept"); 0`, nil)
	a.expect(`call("rename", d + "/gone", "/home/web/kept")`, "EIO")
	a.expect(`size(d + "/gone") + read("/home/web/kept")`, "4kept")

	// To the path of a file to save, it is what the user gets.
	a.Eval(`window.downloads = []
		HTMLAnchorElement.prototype.click = function () { fetch(this.href).then(async r => downloads.push(this.download + ": " + await r.text())) }
		d = telaFiles.mount([["x", new File(["mine"], "x")]]); call("rename", d + "/x", telaFiles.save("note.md")); 0`, nil)
	a.expect("downloads.join()", "note.md: mine")
	for _, x := range []filesPage{a, b} {
		if es := x.Errors(); len(es) > 0 {
			t.Errorf("a page threw %q", es)
		}
	}
}

// TestLiveFilesTabs changes files in two tabs of one app.
func TestLiveFilesTabs(t *testing.T) {
	url := tabsSite(t)
	p := chromium.Launch(t, chromium.Options{})
	a, b := openTab(t, p, url), openTab(t, p.NewTab(), url)
	both := func(js, want string) {
		t.Helper()
		a.expect(js, want)
		b.expect(js, want)
		c := openTab(t, p.NewTab(), url) // what the database has
		c.expect(js, want)
		c.Call("Page.close", nil, nil)
	}

	// Each writes its own, and neither takes the other's back.
	a.Eval(`write("/home/web/one", "a1"); write("/home/web/two", "a1"); call("mkdir", "/home/web/dir", 0o700); write("/home/web/dir/in", "a1"); 0`, nil)
	b.expect(`read("/home/web/dir/in")`, "a1")
	b.Eval(`const f = open("/home/web/one", 2), gone = open("/home/web/two", 2); 0`, nil)
	a.Eval(`write("/home/web/one", "a2 and more"); 0`, nil)
	b.Eval(`write("/home/web/three", "b1"); 0`, nil)
	both(`["one", "two", "three"].map(s => read("/home/web/" + s)).join()`, "a2 and more,a1,b1")

	// The files b has open go on: one with what a wrote, one a removed as it was.
	a.Eval(`call("unlink", "/home/web/two"); call("rename", "/home/web/dir", "/home/web/moved"); 0`, nil)
	both(`["two", "dir/in", "dir", "moved/in"].map(s => read("/home/web/" + s)).join()`, "ENOENT,ENOENT,ENOENT,a1")
	b.expect(`[get(f), get(gone)].join()`, "a2 and more,a1")
	b.Eval(`put(gone, "b2"); put(f, "b2"); 0`, nil)
	both(`["one", "two"].map(s => read("/home/web/" + s)).join()`, "b2 and more,ENOENT")

	// A file in the place of a folder, and a smaller one of a large one.
	a.Eval(`call("unlink", "/home/web/moved/in"); call("rmdir", "/home/web/moved"); write("/home/web/moved", "file")
		write("/home/web/large", new Uint8Array(200000)); write("/home/web/small", "small"); 0`, nil)
	both(`read("/home/web/moved") + size("/home/web/large")`, "file200000")
	b.Eval(`call("rename", "/home/web/small", "/home/web/large"); 0`, nil)
	both(`read("/home/web/large")`, "small")

	// A folder one removes while the other puts a file in it stays.
	a.Eval(`call("mkdir", "/home/web/busy", 0o700); 0`, nil)
	b.expect(`call("readdir", "/home/web/busy").length`, "0")
	b.Eval(`write("/home/web/busy/new", "b"); 0`, nil)
	a.Eval(`call("rmdir", "/home/web/busy"); 0`, nil)
	both(`read("/home/web/busy/new")`, "b")

	// The second of two writes of a large file waits, 2 s here: what the other
	// tab writes meanwhile is later than it.
	b.Eval(`var began = Date.now(); write("/home/web/race", new Uint8Array(2e7)); 0`, nil)
	b.Eval(`write("/home/web/race", new Uint8Array(2e7).fill(65)); 0`, nil)
	time.Sleep(2 * time.Millisecond) // two changes in one millisecond have no order
	a.Eval(`write("/home/web/race", "late"); 0`, nil)
	b.Wait(`read("/home/web/race") == "late" || Date.now() - began > 2500`, 10*time.Second)
	var took float64
	b.Eval(`Date.now() - began`, &took)
	t.Logf("the other tab had the later write after %.0f ms", took)
	time.Sleep(2500 * time.Millisecond)
	both(`read("/home/web/race")`, "late")

	// The same when the news does not reach it in time, as with a slow
	// database: what waited is written after the later change, and the tab that
	// has that one writes it again.
	b.Eval(`write("/home/web/race", new Uint8Array(2e7)); 0`, nil)
	b.Eval(`write("/home/web/race", new Uint8Array(2e7).fill(65)); 0`, nil)
	time.Sleep(2 * time.Millisecond)
	a.Eval(`var post = BroadcastChannel.prototype.postMessage; BroadcastChannel.prototype.postMessage = () => {}
		write("/home/web/race", "last"); 0`, nil)
	time.Sleep(300 * time.Millisecond)
	a.Eval(`BroadcastChannel.prototype.postMessage = post; 0`, nil)
	time.Sleep(2500 * time.Millisecond)
	both(`read("/home/web/race")`, "last")

	// Both write all the time: at the end all agree.
	const storm = `(async () => { for (let i = 0; i < 300; i++) {
		write("/home/web/s" + i % 7, NAME + i); if (i % 5 == 0) call("unlink", "/home/web/s" + i % 3)
		write("/home/web/" + NAME + i % 9, NAME + i)
		await new Promise(ok => setTimeout(ok, i % 4)) } })()`
	a.Eval(`var NAME = "a", storm = `+storm+`; 0`, nil)
	b.Eval(`var NAME = "b"; `+storm, nil)
	a.Eval(`storm`, nil)
	const all = `call("readdir", "/home/web").sort().map(s => s + "=" + read("/home/web/" + s)).join()`
	var want string
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		a.saved()
		b.saved()
		var has string
		if a.Eval(all, &want); want != "" {
			if b.Eval(all, &has); has == want {
				break
			}
		}
	}
	both(all, want)
	both(`[0,1,2,3,4,5,6,7,8].map(i => read("/home/web/a" + i) + read("/home/web/b" + i)).join()`,
		"a297b297,a298b298,a299b299,a291b291,a292b292,a293b293,a294b294,a295b295,a296b296")

	for _, x := range []filesPage{a, b} {
		if es := x.Errors(); len(es) > 0 {
			t.Errorf("a page threw %q", es)
		}
	}
}

// TestLiveFilesMissedNews has a tab that heard nothing of the other's changes,
// as one the browser had put away: it has them when the user comes back.
func TestLiveFilesMissedNews(t *testing.T) {
	url := tabsSite(t)
	p := chromium.Launch(t, chromium.Options{})
	a := openTab(t, p, url)
	a.Eval(`write("/home/web/removed", "1"); write("/home/web/changed", "1"); write("/home/web/same", "1"); 0`, nil)
	b := openTab(t, p.NewTab(), url)
	b.expect(`read("/home/web/same")`, "1")
	a.Eval(`BroadcastChannel.prototype.postMessage = () => {}
		write("/home/web/changed", "2"); write("/home/web/new", "2"); call("unlink", "/home/web/removed"); 0`, nil)
	a.saved()
	const all = `["removed", "changed", "same", "new", "mine"].map(s => read("/home/web/" + s)).join()`
	b.Eval(`write("/home/web/mine", "b"); write("/home/web/x", "b"); 0`, nil)
	b.saved()
	b.Eval(`call("rename", "/home/web/x", "/tmp/x"); 0`, nil) // where no file is kept
	b.expect(all, "1,1,1,ENOENT,b")
	b.Eval(`dispatchEvent(new Event("focus")); 0`, nil)
	b.expect(all, "ENOENT,2,1,2,b")
	b.expect(`read("/tmp/x")`, "b")
	a.expect(all, "ENOENT,2,1,2,b")
	c := openTab(t, p.NewTab(), url)
	c.expect(all, "ENOENT,2,1,2,b")
}
