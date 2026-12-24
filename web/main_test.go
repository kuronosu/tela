//go:build !js

package web

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/internal/webshell"
)

// Main opens the window, or serves the app, as it is called.
func TestMainServes(t *testing.T) {
	windows, addr := 0, ""
	var served http.Handler
	open, serving := openWindow, listen
	configured.Lock()
	before := configured.opts
	configured.Unlock()
	t.Cleanup(func() {
		openWindow, listen = open, serving
		configured.opts = before
		devKey.Store(nil)
	})
	openWindow = func(tela.App) { windows++ }
	listen = func(a string, opts ...HandlerOption) error { addr, served = a, Handler(opts...); return nil }
	app := tela.App{Title: "Shop", Root: h.P(h.Text("From the server"))}
	ask := func(path string) string {
		w := httptest.NewRecorder()
		served.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		return w.Body.String()
	}

	configured.opts = nil
	if err := runMain(app, nil); err != nil || windows != 1 || served != nil {
		t.Errorf("without arguments: %v, %d windows, %v", err, windows, served)
	}

	Configure(Handle("GET /health", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, "well") })))
	t.Setenv("PORT", "")
	if err := runMain(app, []string{"serve"}); err != nil || windows != 1 || addr != ":8080" {
		t.Fatalf("serve: %v, %d windows, on %s", err, windows, addr)
	}
	if body := ask("/"); !strings.Contains(body, "From the server") {
		t.Errorf("the page is %s", body)
	}
	if body := ask("/health"); body != "well" {
		t.Errorf("the handler says %s", body)
	}

	t.Setenv("PORT", "9000")
	if err := runMain(app, []string{"serve"}); err != nil || addr != ":9000" {
		t.Errorf("with PORT: %v, on %s", err, addr)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "robots.txt"), []byte("User-agent: *"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := runMain(app, []string{"serve", "-addr", "127.0.0.1:1", "-site", dir}); err != nil || addr != "127.0.0.1:1" {
		t.Errorf("with -addr: %v, on %s", err, addr)
	}

	// The program with the site in it needs no word.
	Configure(Site(fstest.MapFS{webshell.Name: builtSite(`"devKey":"k"`)}))
	served = nil
	if err := runMain(app, []string{"-addr", ":1"}); err != nil || windows != 1 || served == nil || devKey.Load() == nil || *devKey.Load() != "k" {
		t.Errorf("with a site: %v, %d windows", err, windows)
	}

	for _, args := range [][]string{{"serve", "now"}, {"serve", "-site", filepath.Join(dir, "none")}, {"serve", "-port", "1"}} {
		if err := runMain(app, args); err == nil {
			t.Errorf("%q is taken", args)
		}
	}
}

var whoAsks = Query[string, string]("main.who")

func init() {
	whoAsks.Handle(func(ctx context.Context, _ string) (string, error) {
		c, err := Request(ctx).Cookie("who")
		if err != nil {
			return "nobody", nil
		}
		return c.Value, nil
	})
}

// The main of Web-Apps.md, "The desktop app": it names the deployed server for
// the desktop app, and is that server's too.
func TestMainIsItsOwnServer(t *testing.T) {
	windows, asked := 0, false
	open, serve := openWindow, listen
	t.Cleanup(func() { openWindow, listen = open, serve; server.Store(nil) })
	deployed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", jsonType)
		io.WriteString(w, `"the deployed server"`)
	}))
	defer deployed.Close()
	if err := SetServer(deployed.URL); err != nil {
		t.Fatal(err)
	}
	openWindow = func(tela.App) {
		windows++
		if got, err := whoAsks.Call(t.Context(), ""); got != "the deployed server" || err != nil {
			t.Errorf("the desktop app asks %q, %v", got, err)
		}
	}
	listen = func(_ string, opts ...HandlerOption) error {
		asked = true
		s := Handler(opts...)
		for path, want := range map[string]string{"/": "Hello, Ana", "/_tela/fn/main.who": `"Ana"`} {
			w, r := httptest.NewRecorder(), httptest.NewRequest("GET", path, nil)
			r.Header.Set("Cookie", "who=Ana")
			s.ServeHTTP(w, r)
			if !strings.Contains(w.Body.String(), want) || w.Header().Get("Cache-Control") != "private, no-cache" {
				t.Errorf("%s: %v %s", path, w.Header(), w.Body)
			}
		}
		return nil
	}
	app := tela.App{Root: tela.C(func() tela.Node { return h.P(h.Text("Hello, " + UseQuery(whoAsks, "").Data)) })}
	for _, args := range [][]string{{"serve"}, nil} {
		if err := runMain(app, args); err != nil {
			t.Error(err)
		}
	}
	if !asked || windows != 1 {
		t.Errorf("it served: %v, and opened %d windows", asked, windows)
	}
}

// The server of tela run -web and tela dev -web answers no other host, whose
// name may be one that a page of another site made resolve to this computer: to
// the browser that page and the app are one origin.
func TestLocalServer(t *testing.T) {
	health := Handle("GET /health", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, "well") }))
	app := Pages(tela.App{Root: h.P(h.Text("the app"))})
	for more, local := range map[string]bool{`"local":true`: true, `"routes":[]`: false} {
		s := Handler(app, health, Site(fstest.MapFS{webshell.Name: builtSite(more), "app.wasm": {Data: []byte("asm")}}))
		for _, path := range []string{"/", "/app.wasm", "/health", "/_tela/fn/main.who"} {
			for host, own := range map[string]bool{
				"localhost:8080": true, "127.0.0.1:8080": true, "[::1]:8080": true, "app.localhost:8080": true,
				"evil.example:8080": false, "127.0.0.1.evil.example": false, "localhost.evil.example": false, "192.168.1.2:8080": false, "": false,
			} {
				w, r := httptest.NewRecorder(), httptest.NewRequest("GET", path, nil)
				r.Host = host
				r.Header.Set("Origin", "http://"+host)
				s.ServeHTTP(w, r)
				if want := !local || own; (w.Code == 200) != want || !want && w.Code != 403 {
					t.Errorf("%s: %s of %q: %d", more, path, host, w.Code)
				}
			}
		}
	}
}

// A page that is made again and fails, or takes the program down, does not take
// the place of the one that visitors have.
func TestPagesRemadeInVain(t *testing.T) {
	before := slog.Default()
	t.Cleanup(func() { slog.SetDefault(before) })
	var said lockedBuffer
	var fails, down, noDisk atomic.Bool
	slog.SetDefault(slog.New(brokenLog{slog.NewTextHandler(&said, nil), &noDisk}))

	made := 0
	app := tela.App{Root: tela.C(func() tela.Node {
		if made++; fails.Load() {
			panic("no database")
		}
		if down.Load() {
			return h.P(Head{Status: 503}, h.Text("Back soon")) // and no MaxAge
		}
		return h.P(Head{MaxAge: time.Hour}, h.Textf("made %d", made))
	})}
	s := Handler(Pages(app)).(*handler)
	ask := func() string {
		w := httptest.NewRecorder()
		s.ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
		return w.Body.String()
	}
	kept := func() *madePage {
		m, ok := s.pages.kept.get(s.pageKey(httptest.NewRequest("GET", "/", nil), s.site.shell(), "/", ""))
		if !ok {
			t.Fatal("the page is not kept")
		}
		return m
	}
	// again asks for the page when it is some time old, and waits for the one
	// that is made in the background.
	again := func(old time.Duration) string {
		m := kept()
		m.at = time.Now().Add(-old)
		got := ask()
		for m.remakes.Load() {
			time.Sleep(time.Millisecond)
		}
		return got
	}

	first := ask()
	if !strings.Contains(first, "made 1<") {
		t.Fatalf("the page is %s", first)
	}
	fails.Store(true)
	for range 2 {
		if got := again(90 * time.Minute); got != first {
			t.Errorf("while it fails: %s", got)
		}
	}
	fails.Store(false)
	down.Store(true)
	if got := again(90 * time.Minute); got != first {
		t.Errorf("while it says that it fails: %s", got)
	}
	down.Store(false)
	fails.Store(true)
	noDisk.Store(true)
	if got := again(90 * time.Minute); got != first || noDisk.Load() || !strings.Contains(said.String(), "no space") {
		t.Errorf("while it panics: %s\n%s", got, said.String())
	}
	fails.Store(false)

	// So many are being made that there is no place for one more.
	if n := len(s.pages.slots); n != 0 {
		t.Errorf("%d pages are being made", n)
	}
	for range maxPages {
		s.pages.slots <- struct{}{}
	}
	if got := again(90 * time.Minute); got != first {
		t.Errorf("without a place: %s", got)
	}
	w := httptest.NewRecorder()
	s.ServeHTTP(w, httptest.NewRequest("GET", "/?new", nil))
	if c := w.Header().Get("Cache-Control"); w.Code != 503 || strings.Contains(c, "public") {
		t.Errorf("a new page without a place: %d, %s", w.Code, c)
	}
	for range maxPages {
		<-s.pages.slots
	}

	if got := again(90 * time.Minute); got != first {
		t.Errorf("until it is made: %s", got)
	}
	if got := ask(); got == first || !strings.Contains(got, "made ") {
		t.Errorf("after that: %s", got)
	}

	// Nobody gets one that is too old.
	fails.Store(true)
	kept().at = time.Now().Add(-3 * time.Hour)
	if got := ask(); strings.Contains(got, "made ") {
		t.Errorf("after two hours: %s", got)
	}
}

// brokenLog is an app's log that panics once.
type brokenLog struct {
	slog.Handler
	broken *atomic.Bool
}

func (l brokenLog) Handle(ctx context.Context, r slog.Record) error {
	if l.broken.CompareAndSwap(true, false) {
		panic("no space left on the disk")
	}
	return l.Handler.Handle(ctx, r)
}

// lockedBuffer is a buffer for goroutines.
type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.String()
}

// anyCase is a file system for which names in other letters are the same, as
// those of Windows and macOS.
type anyCase struct{ fstest.MapFS }

func (f anyCase) Open(name string) (fs.File, error) {
	for own := range f.MapFS {
		if strings.EqualFold(own, name) {
			name = own
		}
	}
	return f.MapFS.Open(name)
}

func (f anyCase) Stat(name string) (fs.FileInfo, error) {
	file, err := f.Open(name)
	if err != nil {
		return nil, err
	}
	return file.Stat()
}

// What the server keeps to itself has no other name that it answers to.
func TestOtherNamesOfFiles(t *testing.T) {
	files := fstest.MapFS{
		webshell.Name: builtSite(`"devKey":"a secret"`), "index.html": {Data: []byte("<title>The app</title>")},
		"a.txt": {Data: []byte("a text")}, "google1.html": {Data: []byte("a proof")},
	}
	dir := t.TempDir()
	if err := os.CopyFS(dir, files); err != nil {
		t.Fatal(err)
	}
	// As the short name of Windows.
	if err := os.Link(filepath.Join(dir, webshell.Name), filepath.Join(dir, "TELA-S.JSO")); err != nil {
		t.Fatal(err)
	}
	app := Pages(tela.App{Root: h.P(h.Text("a page"))})
	for name, s := range map[string]http.Handler{
		"the site alone": Handler(Site(anyCase{files})), "with pages": Handler(Site(anyCase{files}), app),
		"a folder": Handler(Site(os.DirFS(dir)), app),
	} {
		get := func(path string) *httptest.ResponseRecorder {
			w := httptest.NewRecorder()
			s.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
			return w
		}
		if w := get("/a.txt"); w.Code != 200 || w.Body.String() != "a text" {
			t.Errorf("%s: a file: %d %s", name, w.Code, w.Body)
		}
		for _, path := range []string{"/tela-site.json", "/TELA-SITE.JSON", "/Tela-Site.json", "/tela-\u017fite.json", "/TELA-S.JSO"} {
			// An address like the last one may be a screen of the app.
			if w := get(path); w.Code != 404 && path != "/TELA-S.JSO" || strings.Contains(w.Body.String(), "a secret") {
				t.Errorf("%s: %s: %d %s", name, path, w.Code, w.Body)
			}
		}
		for _, path := range []string{"/index.html", "/INDEX.HTML", "/index.HTML", "/google1.HTML"} {
			if w := get(path); !strings.Contains(w.Header().Get("Content-Security-Policy"), "frame-ancestors") {
				t.Errorf("%s: %s: %d without the headers of a page: %v", name, path, w.Code, w.Header())
			}
		}
	}

	for name, want := range map[string][2]bool{ // elsewhere, and on Windows
		"a/b.txt": {}, ".well-known/x": {}, "a/.env": {true, true}, ".git/config": {true, true}, "GIT~1/config": {false, true}, "a/ENV~1": {false, true}, "a~b": {},
	} {
		if got := [2]bool{hidden(name, false), hidden(name, true)}; got != want {
			t.Errorf("%s is hidden: %v, want %v", name, got, want)
		}
	}
}

// builtSite is the webshell.Name file of an app, with more of its fields.
func builtSite(more string) *fstest.MapFile {
	page, err := webshell.Plain.Fill(webshell.Screen{Lang: webshell.MarkLang, Head: webshell.MarkHead, Root: webshell.MarkRoot, Body: webshell.MarkBody + webshell.MarkEnd})
	if err != nil {
		panic(err)
	}
	quoted, err := json.Marshal(string(page))
	if err != nil {
		panic(err)
	}
	return &fstest.MapFile{Data: fmt.Appendf(nil, `{"plain":%s,%s}`, quoted, more)}
}

func TestBaseOfThePage(t *testing.T) {
	for doc, want := range map[string]string{
		`<head><title>x</title>`:                          `<head><base href="/a/"><title>x</title>`,
		`<head><base href="/"><title>x</title>`:           `<head><base href="/a/"><title>x</title>`,
		`<head><base href="../"><title>x</title>`:         `<head><base href="/a/"><title>x</title>`,
		`<head><base href='../../' target=_top></head>`:   `<head><base href="/a/"></head>`,
		`<head><BASE HREF=./></head>`:                     `<head><base href="/a/"></head>`,
		`<head><base target="_top"></head>`:               `<head><base href="/a/"></head>`,
		`<head><base href="/other/"></head>`:              `<head><base href="/other/"></head>`,
		`<head><base href="https://cdn.example/"></head>`: `<head><base href="https://cdn.example/"></head>`,
		`<head><base href="//cdn.example/"></head>`:       `<head><base href="//cdn.example/"></head>`,
		`<!-- <base href="/no/"> --><head></head>`:        `<!-- <base href="/no/"> --><head><base href="/a/"></head>`,
	} {
		if got := string(withBase([]byte(doc), "/a/")); got != want {
			t.Errorf("%s\n  is %s\nwant %s", doc, got, want)
		}
	}
}

// An address that is none of the app's gets the page with the status of that.
func TestAddressesOfTheApp(t *testing.T) {
	var gz bytes.Buffer
	z := gzip.NewWriter(&gz)
	_, _ = io.WriteString(z, "\x00asm whole")
	_ = z.Close()
	files := fstest.MapFS{
		"index.html":               {Data: []byte("<head></head><body><div id=\"tela\"><canvas></canvas></div></body>")},
		"404.html":                 {Data: []byte("<head></head><div id=\"tela\"><canvas></canvas></div>any screen")},
		"manifest.webmanifest":     {Data: []byte("{}")},
		"app.0123456789ab.wasm.gz": {Data: gz.Bytes()},
		"app.0123456789ab.wasm.br": {Data: []byte("brotli")},
		webshell.Name:              builtSite(`"routes":["/","/notes/:id","/files/*"]`),
	}
	site := Handler(Site(files))
	get := func(h http.Handler, path string, headers ...string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", "/", nil)
		r.URL.Path = path
		for i := 0; i < len(headers); i += 2 {
			r.Header.Set(headers[i], headers[i+1])
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	for path, status := range map[string]int{"/": 200, "/notes/3": 200, "/notes/3/": 200, "/notes": 404, "/nowhere": 404, "/files/a/b": 200, "/" + webshell.Name: 404} {
		w := get(site, path)
		if w.Code != status || status == 200 && !strings.Contains(w.Body.String(), "<canvas>") {
			t.Errorf("%s: %d %s", path, w.Code, w.Body)
		}
	}
	// What looks like a file and is none is the screen of a route that asks for
	// it, and no other: not that of "*" or ":name".
	for path, status := range map[string]int{"/files/report.pdf": 200, "/report.pdf": 404, "/notes/report.pdf": 200, "/favicon.ico": 404} {
		if w := get(site, path); w.Code != status {
			t.Errorf("%s: %d, want %d", path, w.Code, status)
		}
	}
	if w := get(site, "/nowhere"); !strings.Contains(w.Body.String(), "any screen") {
		t.Errorf("the page of no address is %s", w.Body) // its program says so
	}

	// What Render writes goes where the program takes it out.
	h := Handler(Site(files), Render(func(*http.Request) (*Page, error) { return &Page{Body: "<p>hi</p>"}, nil }))
	if w := get(h, "/"); !strings.Contains(w.Body.String(), `<div id="tela"><style>#tela{overflow:auto}</style><div id="tela-ahead"><p>hi</p></div></div>`) {
		t.Errorf("the page is %s", w.Body)
	}

	// A program with only its compressed copies.
	const program = "/app.0123456789ab.wasm"
	for accept, want := range map[string]string{"br, gzip": "brotli", "gzip": gz.String(), "": "\x00asm whole"} {
		w := get(site, program, "Accept-Encoding", accept)
		if w.Code != 200 || w.Body.String() != want || w.Header().Get("Content-Type") != "application/wasm" || !strings.Contains(w.Header().Get("Cache-Control"), "immutable") {
			t.Errorf("for %q: %d %q %v", accept, w.Code, w.Body, w.Header())
		}
	}
	if w := get(site, "/app.ffffffffffff.wasm"); w.Code != 404 {
		t.Errorf("a program that is not there: %d", w.Code)
	}
}

var sleeps = Query[int, string]("main.sleeps")

func init() {
	sleeps.Handle(func(_ context.Context, ms int) (string, error) { // it does not look at ctx
		time.Sleep(time.Duration(ms) * time.Millisecond)
		return "the answer", nil
	})
}

// A page that still loads something when its time is up is not the page of
// everyone for as long as its MaxAge says.
func TestPagesLate(t *testing.T) {
	page := func(ms int, scheme bool) tela.Node {
		return tela.C(func() tela.Node {
			q := UseQuery(sleeps, ms)
			if scheme {
				tela.UseColorScheme() // the page is made again, for a dark window
			}
			if q.IsPending {
				return h.P(Head{MaxAge: time.Hour}, h.Text("Loading"))
			}
			return h.P(Head{MaxAge: time.Hour}, h.Text(q.Data))
		})
	}
	for _, c := range []struct {
		wait        time.Duration
		ms          int
		scheme      bool
		cache, says string
	}{
		{50 * time.Millisecond, 1000, false, "no-cache", "Loading"},
		{50 * time.Millisecond, 1001, true, "no-cache", "Loading"},
		{time.Minute, 1, false, "public, max-age=0, s-maxage=3600, stale-while-revalidate=3600", "the answer"},
	} {
		s := Handler(Pages(tela.App{Root: page(c.ms, c.scheme)}), func(h *handler) { h.pages.wait = c.wait })
		for range 2 {
			w := httptest.NewRecorder()
			s.ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
			if got := w.Header().Get("Cache-Control"); got != c.cache || !strings.Contains(w.Body.String(), c.says) {
				t.Errorf("%+v: %s, %s", c, got, w.Body)
			}
		}
	}
}

// An app has flags and arguments of its own beside those of the server, and
// knows which run this is.
func TestParseFlags(t *testing.T) {
	opened, addr := 0, ""
	open, serving, line, args := openWindow, listen, flag.CommandLine, os.Args
	configured.Lock()
	before := configured.opts
	configured.opts = nil
	configured.Unlock()
	log := slog.Default()
	var logged strings.Builder
	slog.SetDefault(slog.New(slog.NewTextHandler(&logged, nil)))
	t.Cleanup(func() {
		openWindow, listen, flag.CommandLine, os.Args, parsedCommand = open, serving, line, args, nil
		configured.opts = before
		slog.SetDefault(log)
	})
	openWindow = func(tela.App) { opened++ }
	listen = func(a string, _ ...HandlerOption) error { addr = a; return nil }
	t.Setenv("PORT", "")
	app := tela.App{Title: "Shop", Root: h.P(h.Text("x"))}

	var data *string
	// start is a new process with a flag of its own and these arguments.
	start := func(args ...string) {
		flag.CommandLine = flag.NewFlagSet("shop", flag.ContinueOnError)
		flag.CommandLine.SetOutput(io.Discard)
		data = flag.String("data", "none", "")
		os.Args, parsedCommand, addr = append([]string{"shop"}, args...), nil, ""
		logged.Reset()
	}

	start("serve", "-data", "x.db", "-addr", ":1")
	if !ParseFlags() || *data != "x.db" {
		t.Errorf("serve: data %q", *data)
	}
	if err := runMain(app, os.Args[1:]); err != nil || addr != ":1" || opened != 0 {
		t.Errorf("serve: %v, on %q", err, addr)
	}
	start("-data", "y.db", "https://shop.example.com")
	if ParseFlags() || *data != "y.db" || flag.Arg(0) != "https://shop.example.com" {
		t.Errorf("window: data %q, arguments %q", *data, flag.Args())
	}
	if err := runMain(app, os.Args[1:]); err != nil || opened != 1 || logged.Len() != 0 {
		t.Errorf("window: %v, %s", err, logged.String())
	}
	// Main reads the flags when the app did not.
	start("-data", "z.db")
	if err := runMain(app, os.Args[1:]); err != nil || *data != "z.db" || logged.Len() != 0 {
		t.Errorf("Main alone: %v, data %q, %s", err, *data, logged.String())
	}
	// A window says what it ignores.
	start("-addr", ":2")
	if err := runMain(app, os.Args[1:]); err != nil || !strings.Contains(logged.String(), "-addr") {
		t.Errorf("-addr of a window: %v, %q", err, logged.String())
	}
	start()
	flag.CommandLine = flag.NewFlagSet("shop", flag.ContinueOnError) // no flags
	os.Args = []string{"shop", "srv", "-v"}
	if err := runMain(app, os.Args[1:]); err != nil || !strings.Contains(logged.String(), "srv") {
		t.Errorf("a window with arguments: %v, %q", err, logged.String())
	}
	logged.Reset()
	app.Schemes = []string{"shop"}
	if err := runMain(app, []string{"shop:item/1"}); err != nil || logged.Len() != 0 {
		t.Errorf("an app that opens URLs: %v, %q", err, logged.String())
	}
	// A flag of the app's cannot be the server's.
	start()
	flag.String("addr", "", "a street")
	if err := runMain(app, []string{"serve"}); err == nil || !strings.Contains(err.Error(), "-addr") {
		t.Errorf("a flag -addr: %v", err)
	}
}
