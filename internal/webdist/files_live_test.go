package webdist

import (
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/testutil/chromium"
)

// liveSite builds the program of testdata/name and writes its site, and
// returns its folder.
func liveSite(t *testing.T, name string, s Site) string {
	t.Helper()
	live(t)
	dir := t.TempDir()
	exe := filepath.Join(dir, "app")
	cmd := exec.Command("go", "build", "-trimpath", "-ldflags=-s -w", "-o", exe, "./testdata/"+name)
	cmd.Env = append(os.Environ(), "GOOS=js", "GOARCH=wasm", "CGO_ENABLED=0")
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, b)
	}
	wasm, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	s.WasmExec = wasmExec(t)
	site := filepath.Join(dir, "site")
	if _, err := s.Write(site, wasm, ""); err != nil {
		t.Fatal(err)
	}
	return site
}

func serve(t *testing.T, h http.Handler) string {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return srv.URL
}

type filesPage struct {
	*chromium.Page
	t *testing.T
}

func (p filesPage) expect(js, want string) {
	p.t.Helper()
	var got string
	for end := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if p.Eval("String("+js+")", &got); got == want {
			return
		}
		if time.Now().After(end) {
			p.t.Errorf("%s = %q, want %q", js, got, want)
			return
		}
	}
}

func (p filesPage) open(url string) {
	p.t.Helper()
	p.Open(url)
	p.Wait(`performance.getEntriesByName("tela-frame").length`, 20*time.Second)
}

// row clicks the row i of the app.
func (p filesPage) row(i int) { p.t.Helper(); p.Click(100, 40*float64(i)+20) }

// choose gives the file input the app opened the files at paths, or cancels.
func (p filesPage) choose(paths ...string) {
	p.t.Helper()
	const input = `document.querySelector("input[type=file]")`
	p.Wait("!!"+input, 5*time.Second)
	if len(paths) == 0 {
		p.Eval(input+`.dispatchEvent(new Event("cancel"))`, nil)
		return
	}
	var r struct{ Result struct{ ObjectID string } }
	p.Call("Runtime.evaluate", map[string]any{"expression": input}, &r)
	p.Call("DOM.setFileInputFiles", map[string]any{"files": paths, "objectId": r.Result.ObjectID}, nil)
}

func write(t *testing.T, path, data string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// TestLiveFiles runs a program that keeps settings, a log and files of its
// own, crashes, opens and saves the user's, in a real page.
func TestLiveFiles(t *testing.T) {
	url := serve(t, Files(liveSite(t, "files", Site{Title: "Files"})))
	p := filesPage{chromium.Launch(t, chromium.Options{}), t}
	p.open(url)
	p.expect("state.dir", "/home/web/.local/share/dev.telaui.files")
	p.expect("state.visits", "0")
	p.expect("state.wrote", "ok")
	p.expect("state.theme", "light")

	// A setting changed right before the page goes.
	p.row(5)
	p.Eval("location.reload()", nil)
	p.Wait(`window.state && state.visits == "1"`, 20*time.Second)
	p.expect("state.theme", "dark")
	p.expect("state.log", "1")
	p.expect("state.tmp", "")

	time.Sleep(300 * time.Millisecond) // the write of this visit
	// Another tab: a setting changed in one is seen in the other.
	p.Eval(`document.body.append(Object.assign(document.createElement("iframe"), {src: "/", id: "tab", style: "position:fixed;right:0;bottom:0;width:300px;height:360px"}))`, nil)
	p.Wait(`window.tab && tab.contentWindow.state?.theme == "dark"`, 20*time.Second)
	p.expect("tab.contentWindow.state.visits", "2")
	p.row(5)
	p.expect("state.theme", "light")
	p.expect("tab.contentWindow.state.theme", "light")
	p.Click(800, 340+220) // the row of the other
	p.expect("tab.contentWindow.state.theme", "dark")
	p.expect("state.theme", "dark")
	p.Eval("tab.remove()", nil)

	// The dialogs.
	dir := t.TempDir()
	a, b := write(t, dir+"/a.txt", "first file"), write(t, dir+"/b.md", "ünïcode")
	p.Call("Page.setInterceptFileChooserDialog", map[string]any{"enabled": true}, nil)
	p.row(0)
	p.expect(`document.querySelector("input[type=file]").accept`, ".txt,.md")
	p.choose()
	p.expect("state.open", "got ")
	p.row(0)
	p.choose(a, b)
	p.expect("state.open", `got a.txt 10 "first " "t file" | b.md 9 "ünïc" "ïcode"`)
	// A gigabyte, which no memory holds: only what the app asks for is read.
	big := write(t, dir+"/big.txt", "begin")
	if err := os.Truncate(big, 1<<30); err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(big, os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		t.Fatal(err)
	}
	f.WriteString("finish")
	f.Close()
	p.row(0)
	p.choose(big)
	p.expect("state.open", `got big.txt 1073741830 "begin\x00" "finish"`)
	var heap float64
	if p.Eval("performance.memory.totalJSHeapSize", &heap); heap > 300e6 {
		t.Errorf("a heap of %.0f MB after opening it", heap/1e6)
	}

	folder := filepath.Join(dir, "project")
	write(t, folder+"/readme.md", "read me")
	write(t, folder+"/src/main.go", "package main")
	p.row(1)
	p.choose(folder)
	p.expect("state.folder", `got project/readme.md 7 "read m" "ead me" | project/src/main.go 12 "packag" "e main"`)
	p.expect("state.inFolder", "error: open /files/3/project/new.txt: Read-only file system")

	// Saving: to the file the browser's dialog gives.
	p.Eval(`window.showSaveFilePicker = async o => { window.asked = o; return (await navigator.storage.getDirectory()).getFileHandle("mine.md", {create: true}) }`, nil)
	p.row(2)
	p.expect("state.save", "mine.md")
	p.expect("asked.suggestedName + JSON.stringify(asked.types)", `note.md[{"description":"Notes","accept":{"application/octet-stream":[".md"]}}]`)
	p.row(3)
	p.expect("state.write", "ok")
	p.Eval(`navigator.storage.getDirectory().then(async d => { for (;;) { const f = await (await d.getFileHandle("mine.md")).getFile(); if (f.size) { window.disk = await f.text(); break } } })`, nil)
	p.expect("window.disk", "# Saved")
	// Without one, a download.
	p.Eval(`window.showSaveFilePicker = undefined; window.downloads = []
		HTMLAnchorElement.prototype.click = function () { fetch(this.href).then(async r => downloads.push(this.download + ": " + await r.text())) }`, nil)
	p.row(2)
	p.expect("state.save", "note.md")
	p.row(3)
	p.expect("downloads.join()", "note.md: # Saved")
	// And so does a file that was opened.
	p.row(0)
	p.choose(a)
	p.expect("state.open", `got a.txt 10 "first " "t file"`)
	p.row(4)
	p.expect("downloads[1]", "a.txt: changed")

	// Drops: files and a folder.
	drop := func(paths ...string) {
		t.Helper()
		for _, kind := range []string{"dragEnter", "dragOver", "drop"} {
			p.Call("Input.dispatchDragEvent", map[string]any{"type": kind, "x": 100, "y": 500,
				"data": map[string]any{"items": []any{}, "files": paths, "dragOperationsMask": 1}}, nil)
		}
	}
	drop(a, b)
	p.expect("state.drop", `a.txt 10 "first " "t file" | b.md 9 "ünïc" "ïcode"`)
	drop(folder)
	p.expect("state.drop", `project/readme.md 7 "read m" "ead me" | project/src/main.go 12 "packag" "e main"`)

	// The browser's space is over: as it says before a write, and as a write
	// that fails says.
	reload := func(script string) {
		t.Helper()
		var id struct{ Identifier string }
		p.Call("Page.addScriptToEvaluateOnNewDocument", map[string]any{"source": script}, &id)
		p.Eval("location.reload()", nil)
		p.Wait(`!window.old && window.state?.visits && performance.getEntriesByName("tela-frame").length`, 20*time.Second)
		p.Call("Page.removeScriptToEvaluateOnNewDocument", map[string]any{"identifier": id.Identifier}, nil)
	}
	p.Eval("window.old = 1", nil)
	reload(`navigator.storage.estimate = async () => ({quota: 2e6, usage: 1e6})`)
	const full = "false error: write /home/web/.local/share/dev.telaui.files/big: No space left on device"
	p.row(6)
	p.expect("state.fill", full)
	p.Eval("window.old = 1", nil)
	reload(`IDBObjectStore.prototype.put = () => { throw new DOMException("full", "QuotaExceededError") }`)
	time.Sleep(300 * time.Millisecond) // the first write
	p.row(6)
	p.expect("state.fill", full)
	p.Eval("window.old = 1", nil)
	reload("")
	p.row(6)
	p.expect("state.fill", "false ok")

	time.Sleep(500 * time.Millisecond) // a large file takes a moment to be kept
	// A crash, told to the next start.
	if es := p.Errors(); len(es) > 0 {
		t.Errorf("the page threw %q", es)
	}
	p.row(7)
	p.Wait(`document.getElementById("tela-end")`, 5*time.Second)
	p.Eval("location.reload()", nil)
	p.Wait(`window.state?.crash`, 20*time.Second)
	var report string
	if p.Eval("state.crash", &report); !strings.Contains(report, "panic: boom") || !strings.Contains(report, "js/wasm") {
		t.Errorf("the report of the crash:\n%s", report)
	}
}

// The browser's database answers late, when the program has started without
// its files: what it writes meanwhile is kept, and the rest comes back to it,
// the settings to the screen.
func TestLiveFilesSlowDatabase(t *testing.T) {
	url := serve(t, Files(liveSite(t, "files", Site{Title: "Files"})))
	p := filesPage{chromium.Launch(t, chromium.Options{}), t}
	p.Call("Page.addScriptToEvaluateOnNewDocument", map[string]any{"source": `if (localStorage.slow) {
		const open = IDBFactory.prototype.open
		IDBFactory.prototype.open = function (...a) {
			const q = open.apply(this, a), r = { get result() { return q.result } }
			q.onupgradeneeded = e => r.onupgradeneeded(e)
			q.onsuccess = e => { window.answer = () => r.onsuccess(e) }
			return r
		}
	}`}, nil)
	write := func(js string) { // through Go's os package's way to them
		t.Helper()
		p.Eval(`(() => { const text = (p, s) => { fs.open(p, 577, 0o600, (e, f) => { const b = new TextEncoder().encode(s); fs.write(f, b, 0, b.length, null, () => fs.close(f, () => {})) }) }, no = () => {}; `+js+` })()`, nil)
	}
	reload := func(script string) {
		t.Helper()
		p.Eval(script+"; window.old = 1; location.reload()", nil)
		p.Wait(`!window.old && window.state?.visits && performance.getEntriesByName("tela-frame").length`, 20*time.Second)
	}
	const read = `window.read = (p => { let s; fs.open("/home/web/" + p, 0, 0, (e, f) => { if (e) return s = e.code; const b = new Uint8Array(99); fs.read(f, b, 0, 99, null, (e, n) => s = new TextDecoder().decode(b.slice(0, n))); fs.close(f, () => {}) }); return s })`

	p.open(url)
	p.row(5)
	p.expect("state.theme", "dark")
	write(`text("/home/web/old", "1"); text("/home/web/removed", "1"); fs.mkdir("/home/web/folder", 0o700, no); text("/home/web/folder/in", "1"); text("/home/web/changed", "1")`)
	time.Sleep(500 * time.Millisecond)
	reload("localStorage.slow = 1")
	p.expect("state.theme", "light") // it had to start without them
	p.expect("state.visits", "0")
	write(`text("/home/web/new", "2"); text("/home/web/changed", "2"); text("/home/web/removed", "2"); fs.unlink("/home/web/removed", no); text("/home/web/folder", "2")`)
	time.Sleep(200 * time.Millisecond)
	p.Eval("answer()", nil)
	p.expect("state.theme", "dark")
	check := func() {
		t.Helper()
		p.Eval(read+"; 0", nil)
		for name, want := range map[string]string{"old": "1", "new": "2", "changed": "2", "removed": "ENOENT", "folder": "2", "folder/in": "ENOTDIR"} {
			p.expect(`read("`+name+`")`, want)
		}
	}
	check()
	time.Sleep(500 * time.Millisecond)
	reload("delete localStorage.slow")
	p.expect("state.theme", "dark")
	p.expect("state.visits", "1") // as the visit that knew of none wrote
	check()
	if es := p.Errors(); len(es) > 0 {
		t.Errorf("the page threw %q", es)
	}
	for _, line := range p.Console() {
		if strings.Contains(line, "were not kept") {
			t.Error(line)
		}
	}
}

// TestLivePersist asks the browser to keep the files once the user changed one,
// and never for those the program writes as it starts.
func TestLivePersist(t *testing.T) {
	url := serve(t, Files(liveSite(t, "files", Site{Title: "Files"})))
	p := filesPage{chromium.Launch(t, chromium.Options{}), t}
	p.Call("Page.addScriptToEvaluateOnNewDocument", map[string]any{
		"source": `window.persists = 0; navigator.storage.persist = async () => { persists++; throw new Error("no") }`}, nil)
	p.Open(url)
	// Eval is like a click of the user, which would be the reason.
	is := func(js string) (v bool) {
		var r struct{ Result struct{ Value bool } }
		p.Call("Runtime.evaluate", map[string]any{"expression": "!!(" + js + ")", "returnByValue": true}, &r)
		return r.Result.Value
	}
	for end := time.Now().Add(20 * time.Second); !is(`window.state && state.wrote == "ok" && performance.getEntriesByName("tela-frame").length`); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the program does not start")
		}
	}
	if !is(`persists == 0 && !navigator.userActivation.hasBeenActive`) {
		t.Error("asks for the files of the start")
	}
	p.row(5)
	p.expect("state.theme", "dark")
	p.expect("persists", "1")
	p.row(5)
	p.expect("state.theme", "light")
	time.Sleep(time.Second) // the settings are written a while after
	p.expect("persists", "1")
}
