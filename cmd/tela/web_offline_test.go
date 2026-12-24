package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/testutil/chromium"
)

// keptJS answers what the browser keeps for the page: its caches and whether
// a service worker is registered.
const keptJS = `(async () => {
	const out = [];
	for (const k of await caches.keys()) {
		out.push(k, ...(await (await caches.open(k)).keys()).map((r) => r.url));
	}
	return out.join(' ') + ' workers=' + (await navigator.serviceWorker.getRegistrations()).length;
})()`

// waitKept waits until what the browser keeps satisfies ok, and returns it.
func waitKept(t *testing.T, p *chromium.Page, what string, ok func(string) bool) string {
	t.Helper()
	for end := time.Now().Add(30 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		var kept string
		p.Eval(keptJS, &kept)
		if ok(kept) {
			return kept
		}
		if time.Now().After(end) {
			t.Fatalf("waiting for %s: %s\nerrors %q\nconsole %q", what, kept, p.Errors(), p.Console())
		}
	}
}

// TestBuildOffline builds a site with -offline, then another build of it, then
// one without; with TELA_CHROMIUM=1 it follows them in Chromium, at a sub-path
// of a host that compresses nothing and that goes off.
func TestBuildOffline(t *testing.T) {
	skipShort(t)
	defer func(f func(string) (string, error)) { findBrotli = f }(findBrotli)
	findBrotli = func(string) (string, error) { return "", exec.ErrNotFound }
	dir := bundleModule(t, map[string]string{"webapp/main.go": webApp})
	t.Chdir(dir)
	site := filepath.Join(dir, "webapp-web")
	build := func(flags ...string) {
		t.Helper()
		var stdout, stderr bytes.Buffer
		if code := run(append(append([]string{"build", "-web"}, flags...), "./webapp"), &stdout, &stderr); code != 0 {
			t.Fatalf("code %d\n%s", code, stderr.String())
		}
	}
	read := func(name string) string {
		b, _ := os.ReadFile(filepath.Join(site, name))
		return string(b)
	}
	build()
	if read("tela-sw.js") != "" || strings.Contains(read("index.html"), "tela-sw.js") {
		t.Error("offline use is not asked for, and the site has it")
	}
	build("-offline")
	if sw := read("tela-sw.js"); !strings.Contains(sw, `"shell":"404.html"`) || !strings.Contains(read("index.html"), "tela-sw.js") {
		t.Fatalf("no worker: %.300s", sw)
	}

	var down atomic.Bool
	files := http.StripPrefix("/repo/", http.FileServer(http.Dir(site)))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if down.Load() {
			panic(http.ErrAbortHandler) // no answer, as without a network
		}
		if _, err := os.Stat(filepath.Join(site, strings.TrimPrefix(r.URL.Path, "/repo/"))); err != nil {
			w.Header().Set("Content-Type", "text/html")
			w.WriteHeader(http.StatusNotFound)
			w.Write([]byte(read("404.html")))
			return
		}
		files.ServeHTTP(w, r)
	}))
	defer srv.Close()
	chrome := os.Getenv("TELA_CHROMIUM") == "1"
	var p *chromium.Page
	draws := func(path, says string) {
		t.Helper()
		before := len(p.Console())
		p.Open(srv.URL + path)
		p.Wait(`performance.getEntriesByName("tela-frame").length`, 30*time.Second)
		for end := time.Now().Add(10 * time.Second); !slices.ContainsFunc(p.Console()[before:], func(s string) bool { return strings.Contains(s, says) }); time.Sleep(20 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatalf("%s does not say %q: %q", path, says, p.Console()[before:])
			}
		}
	}
	var first string
	if chrome {
		p = chromium.Launch(t, chromium.Options{Width: 700, Height: 500})
		draws("/repo/", "webapp: v1")
		first = waitKept(t, p, "the install", func(s string) bool { return strings.HasSuffix(s, "workers=1") && strings.Contains(s, ".wasm") })
		if strings.Contains(first, "_tela") {
			t.Errorf("kept %s", first)
		}
		down.Store(true)
		draws("/repo/", "webapp: v1")
		draws("/repo/notes/3", "webapp: v1") // an address that no file has
		var answered string
		p.Eval(`fetch('/repo/_tela/fn/x').then((r) => 'answered ' + r.status, () => 'no network')`, &answered)
		if answered != "no network" {
			t.Errorf("a function without a network: %s", answered)
		}
		down.Store(false)
	}

	// Another build takes the place of the first at the next load.
	source := strings.Replace(webApp, "webapp: v1", "webapp: v2", 1)
	if err := os.WriteFile("webapp/main.go", []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}
	build("-offline")
	if chrome {
		draws("/repo/", "webapp: v2")
		old := strings.Fields(first)
		waitKept(t, p, "the new build alone", func(s string) bool {
			now := strings.Fields(s)
			// The first field of each cache's name is "tela", then the app's
			// address and the version.
			return strings.Count(s, "tela http") == 1 && !slices.Contains(now, old[2]) && strings.Contains(s, ".wasm")
		})
		down.Store(true)
		draws("/repo/", "webapp: v2")
		down.Store(false)
	}

	// And a build without it removes the worker, in the same folder by itself.
	build()
	if sw := read("tela-sw.js"); !strings.Contains(sw, "unregister") || strings.Contains(read("index.html"), "tela-sw.js") {
		t.Errorf("the worker stays: %.300s", sw)
	}
	if chrome {
		draws("/repo/", "webapp: v2")
		waitKept(t, p, "nothing", func(s string) bool { return s == " workers=0" })
	}
	if err := os.RemoveAll(site); err != nil {
		t.Fatal(err)
	}
	build("-offline=false") // in a folder that never had one
	if !strings.Contains(read("tela-sw.js"), "unregister") {
		t.Error("-offline=false writes no remover")
	}
}

// TestOfflineServer is -offline for an app with a server, whose pages the
// server makes: the worker keeps the program's page, as web.Handler gives it
// under its security policy.
func TestOfflineServer(t *testing.T) {
	skipShort(t)
	defer func(f func(string) (string, error)) { findBrotli = f }(findBrotli)
	findBrotli = func(string) (string, error) { return "", exec.ErrNotFound }
	cache := t.TempDir()
	defer func(f func() (string, error)) { userCacheDir = f }(userCacheDir)
	userCacheDir = func() (string, error) { return cache, nil }
	dir := bundleModule(t, map[string]string{"served/app.go": servedApp["app.go"], "served/server.go": servedApp["server.go"]})
	t.Chdir(dir)
	var stdout, stderr bytes.Buffer
	if code := run([]string{"build", "-web", "-offline", "-server", runtime.GOOS + "/" + runtime.GOARCH, "-o", serverName, "./served"}, &stdout, &stderr); code != 0 {
		t.Fatalf("code %d\n%s", code, stderr.String())
	}
	l, err := listenWeb("")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	l.Close()
	var out syncBuffer
	cmd := exec.Command(filepath.Join(dir, serverName), "-addr", addr)
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	stop := func() { cmd.Process.Kill(); cmd.Wait() }
	defer stop()
	var res *http.Response
	for end := time.Now().Add(20 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if res, err = http.Get("http://" + addr + "/tela-offline.html"); err == nil {
			break
		}
		if time.Now().After(end) {
			t.Fatalf("%v\n%s", err, out.String())
		}
	}
	var body bytes.Buffer
	body.ReadFrom(res.Body)
	res.Body.Close()
	if res.StatusCode != 200 || res.Header.Get("Content-Security-Policy") == "" || strings.Contains(body.String(), "First post") || !strings.Contains(body.String(), ".wasm") {
		t.Fatalf("the page of the worker: %d %v %s", res.StatusCode, res.Header, body.String())
	}
	if os.Getenv("TELA_CHROMIUM") != "1" {
		return
	}
	const framed = `performance.getEntriesByName("tela-frame").length && !document.getElementById("tela-ahead")`
	p := chromium.Launch(t, chromium.Options{Width: 700, Height: 500})
	p.Open("http://" + addr + "/")
	p.Wait(framed, 30*time.Second)
	kept := waitKept(t, p, "the install", func(s string) bool { return strings.HasSuffix(s, "workers=1") && strings.Contains(s, ".wasm") })
	if strings.Contains(kept, "_tela") || strings.Contains(kept, "index.html") || !strings.Contains(kept, "tela-offline.html") {
		t.Errorf("kept %s", kept)
	}
	if errs := p.Errors(); len(errs) > 0 {
		t.Errorf("errors %q", errs)
	}
	stop()
	p.Open("http://" + addr + "/count")
	p.Wait(framed, 30*time.Second)
	for _, line := range p.Console() {
		if strings.Contains(line, "Content Security Policy") {
			t.Error(line)
		}
	}
}
