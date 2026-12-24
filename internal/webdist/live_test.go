package webdist

import (
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/testutil/chromium"
)

// The live tests load pages in a headless Chromium, with TELA_LIVE=1.

func live(t *testing.T) {
	t.Helper()
	if os.Getenv("TELA_LIVE") != "1" {
		t.Skip("set TELA_LIVE=1 to run in a Chromium")
	}
}

func wasmExec(t *testing.T) []byte {
	t.Helper()
	root, err := exec.Command("go", "env", "GOROOT").Output()
	if err != nil {
		t.Fatal(err)
	}
	b, err := WasmExec(strings.TrimSpace(string(root)))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// TestLiveBroken has the browser throw in the middle of the program, as it does
// when its stack is full: the page says that the app stopped, and the program is
// not called again.
func TestLiveBroken(t *testing.T) {
	live(t)
	fake := `;
		Go = class extends Go { constructor() { super(); window.go = this; } };
		window.calls = 0;
		WebAssembly.instantiateStreaming = async () => ({ instance: Object.create(WebAssembly.Instance.prototype, { exports: { value: {
			mem: { buffer: new ArrayBuffer(1 << 16) }, getsp: () => 0, run() {},
			resume() { calls++; const f = () => f(); f(); },
		} } }) });`
	page, err := Site{Title: "App", WasmExec: append(wasmExec(t), fake...)}.Page(Program{Name: "app.wasm", Size: 8})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/app.wasm" {
			w.Header().Set("Content-Type", "application/wasm")
			return
		}
		w.Header().Set("Content-Type", "text/html")
		w.Write(page)
	}))
	defer srv.Close()
	p := chromium.Launch(t, chromium.Options{})
	p.Open(srv.URL)
	p.Wait(`window.go && go._inst`, 10*time.Second)
	var got string
	p.Eval(`(() => {
		const said = [];
		for (let i = 0; i < 3; i++) try { go._resume(); said.push('nothing'); } catch (e) { said.push(e.name); }
		return said + ' ' + calls;
	})()`, &got)
	if got != "RangeError,nothing,nothing 1" {
		t.Errorf("three events: %s", got)
	}
	p.Wait(`document.getElementById("tela-end")?.textContent.includes("stopped working")`, 10*time.Second)
}

// TestLiveDoubleSlash opens https://site//other-host/x on a host that
// answers every path with the page: a base made of that path would name
// other-host, and the page would run the program of whoever owns it.
func TestLiveDoubleSlash(t *testing.T) {
	live(t)
	page, err := Site{Title: "App", WasmExec: wasmExec(t)}.Page(Program{Name: "app.wasm", Size: 8})
	if err != nil {
		t.Fatal(err)
	}
	host := func() (*httptest.Server, func() []string) {
		var mu sync.Mutex
		var paths []string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			paths = append(paths, r.URL.Path)
			mu.Unlock()
			w.Header().Set("Access-Control-Allow-Origin", "*")
			if r.URL.Path == "/app.wasm" {
				w.Header().Set("Content-Type", "application/wasm")
				w.Write([]byte("not a program")) // the loader says so and stops
				return
			}
			w.Header().Set("Content-Type", "text/html")
			w.Write(page)
		}))
		t.Cleanup(srv.Close)
		return srv, func() []string { mu.Lock(); defer mu.Unlock(); return paths }
	}
	site, asked := host()
	other, stolen := host()
	p := chromium.Launch(t, chromium.Options{})
	p.Open(site.URL + "//" + strings.TrimPrefix(other.URL, "http://") + "/x")
	p.Wait(`document.getElementById("tela-end")`, 10*time.Second)
	if got := stolen(); len(got) > 0 {
		t.Errorf("the page asked the other host for %q", got)
	}
	if got := asked(); !slices.Contains(got, "/app.wasm") {
		t.Errorf("the site was asked for %q, not for its program", got)
	}
	var base string
	if p.Eval("document.baseURI", &base); base != site.URL+"/" {
		t.Errorf("the page's base is %s", base)
	}
}

// TestLiveOfflinePages keeps a site without a program: its pages are shown
// without a network, under the sub-path of the site.
func TestLiveOfflinePages(t *testing.T) {
	live(t)
	screen := func(path, base, words string) Screen {
		return Screen{Path: path, Head: base, Body: "<p>" + words + "</p>"}
	}
	dir := t.TempDir()
	site := Site{Title: "Pages", Offline: true, Screens: []Screen{screen("/", "", "home"), screen("/about", `<base href="../">`, "about us")}}
	if _, err := site.Write(dir, nil, ""); err != nil {
		t.Fatal(err)
	}
	var down atomic.Bool
	files := http.StripPrefix("/sub", Files(dir))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if down.Load() {
			panic(http.ErrAbortHandler)
		}
		files.ServeHTTP(w, r)
	}))
	defer srv.Close()
	p := chromium.Launch(t, chromium.Options{})
	p.Open(srv.URL + "/sub/")
	p.Eval(`navigator.serviceWorker.ready.then(() => true)`, nil)
	down.Store(true)
	for path, want := range map[string]string{"/sub/about": "about us", "/sub/about/": "about us", "/sub/": "home"} {
		p.Open(srv.URL + path)
		var got, base string
		p.Eval(`document.querySelector('p').textContent`, &got)
		p.Eval(`document.baseURI`, &base)
		if got != want || base != srv.URL+"/sub/" {
			t.Errorf("%s without a network shows %q, base %s", path, got, base)
		}
	}
}
