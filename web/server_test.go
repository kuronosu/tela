//go:build !js

package web_test

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/kuronosu/tela"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/internal/gfx/gpu/webjs"
	"github.com/kuronosu/tela/web"
)

// send gives the handler h a request, such as "POST /path", with a body and
// headers, from this computer: "Host" and "From", its address, are of the
// request itself.
func send(h http.Handler, line, body string, headers ...string) *httptest.ResponseRecorder {
	method, target, _ := strings.Cut(line, " ")
	r := httptest.NewRequest(method, target, strings.NewReader(body))
	r.RemoteAddr = "127.0.0.1:50000"
	for i := 0; i < len(headers); i += 2 {
		switch headers[i] {
		case "Host":
			r.Host = headers[i+1]
		case "From":
			r.RemoteAddr = headers[i+1]
		default:
			r.Header.Set(headers[i], headers[i+1])
		}
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

const asJSON = "application/json"

// What a page of another origin, a wrong client or an attacker sends.
func TestServerRefuses(t *testing.T) {
	h := web.Handler()
	const change = "POST /_tela/fn/test.change"
	const query = "GET /_tela/fn/test.query"
	for _, c := range []struct {
		name, line, body string
		headers          []string
		status           int
		code             web.Code // "" for an answer that is no error
	}{
		{"it works", change, `{}`, []string{"Content-Type", asJSON}, 200, ""},
		{"a browser's own page", change, `{}`, []string{"Content-Type", asJSON, "Sec-Fetch-Site", "same-origin", "Origin", "https://example.com"}, 200, ""},
		{"an old browser's own page", change, `{}`, []string{"Content-Type", asJSON, "Origin", "http://example.com"}, 200, ""},
		{"with parameters", change, `{}`, []string{"Content-Type", asJSON + "; charset=utf-8"}, 200, ""},
		{"a query", query + `?q=%7B%22What%22%3A%22note%22%7D`, "", nil, 200, ""},
		{"typed in the address bar", query, "", []string{"Sec-Fetch-Site", "none"}, 200, ""},

		{"another site", change, `{}`, []string{"Content-Type", asJSON, "Sec-Fetch-Site", "cross-site"}, 403, web.Forbidden},
		{"a subdomain", change, `{}`, []string{"Content-Type", asJSON, "Sec-Fetch-Site", "same-site"}, 403, web.Forbidden},
		{"another origin of an old browser", change, `{}`, []string{"Content-Type", asJSON, "Origin", "https://evil.example"}, 403, web.Forbidden},
		{"an opaque origin", change, `{}`, []string{"Content-Type", asJSON, "Origin", "null"}, 403, web.Forbidden},
		{"another site reads", query, "", []string{"Sec-Fetch-Site", "cross-site"}, 403, web.Forbidden},
		{"another origin reads", query, "", []string{"Origin", "https://evil.example"}, 403, web.Forbidden},
		{"a preflight of another site", "OPTIONS /_tela/fn/test.change", "", []string{"Origin", "https://evil.example", "Access-Control-Request-Method", "POST"}, 403, web.Forbidden},

		{"a form", change, `a=b`, []string{"Content-Type", "application/x-www-form-urlencoded"}, 415, web.Invalid},
		{"text", change, `{}`, []string{"Content-Type", "text/plain"}, 415, web.Invalid},
		{"no type", change, `{}`, nil, 415, web.Invalid},
		{"a type that starts alike", change, `{}`, []string{"Content-Type", "application/json-patch+json"}, 415, web.Invalid},
		{"compressed", change, `{}`, []string{"Content-Type", asJSON, "Content-Encoding", "gzip"}, 415, web.Invalid},

		{"a mutation by GET", "GET /_tela/fn/test.change", "", nil, 405, web.Invalid},
		{"a stream by GET", "GET /_tela/fn/test.count", "", nil, 405, web.Invalid},
		{"another method", "DELETE /_tela/fn/test.query", "", nil, 405, web.Invalid},
		{"HEAD", "HEAD /_tela/fn/test.query", "", nil, 405, web.Invalid},

		{"over the limit", change, `{"What":"` + strings.Repeat("a", 2000) + `"}`, []string{"Content-Type", asJSON}, 413, web.TooLarge},
		{"not JSON", change, `{"What":`, []string{"Content-Type", asJSON}, 400, web.Invalid},
		{"JSON of another shape", change, `{"What":3}`, []string{"Content-Type", asJSON}, 400, web.Invalid},
		{"two values", change, `{} {}`, []string{"Content-Type", asJSON}, 400, web.Invalid},
		{"very nested", change, strings.Repeat("[", 900), []string{"Content-Type", asJSON}, 400, web.Invalid},
		{"a bad query string", query + "?q=%zz", "", nil, 400, web.Invalid},

		{"no such function", "POST /_tela/fn/test.other", `{}`, []string{"Content-Type", asJSON}, 404, web.Unimplemented},
		{"no function", "POST /_tela/fn/", `{}`, []string{"Content-Type", asJSON}, 404, web.Unimplemented},
		{"a path in the name", "POST /_tela/fn/../fn/test.change", `{}`, []string{"Content-Type", asJSON}, 404, web.Unimplemented},
		{"declared without a handler", "GET /_tela/fn/test.nohandler", "", nil, 404, web.Unimplemented},

		{"a panic", change, `{"What":"panic"}`, []string{"Content-Type", asJSON}, 500, web.Internal},
		{"an error of its own", change, `{"What":"secret"}`, []string{"Content-Type", asJSON}, 500, web.Internal},
		{"the user's error", change, `{"What":"typed"}`, []string{"Content-Type", asJSON}, 400, web.Invalid},
		{"too slow", change, `{"What":"slow"}`, []string{"Content-Type", asJSON}, 504, web.TimedOut},
	} {
		w := send(h, c.line, c.body, c.headers...)
		body := w.Body.String()
		if w.Code != c.status {
			t.Errorf("%s: status %d, want %d: %s", c.name, w.Code, c.status, body)
		}
		if c.code != "" && !strings.Contains(body, `"code":"`+string(c.code)+`"`) {
			t.Errorf("%s: %s, want the code %s", c.name, body, c.code)
		}
		if strings.Contains(body, "hunter2") {
			t.Errorf("%s: the answer has the secret: %s", c.name, body)
		}
		hd := w.Header()
		if hd.Get("X-Content-Type-Options") != "nosniff" || hd.Get("Content-Type") != asJSON || !strings.Contains(hd.Get("Content-Security-Policy"), "default-src 'none'") {
			t.Errorf("%s: headers %v", c.name, hd)
		}
		if hd.Get("Access-Control-Allow-Origin") != "" {
			t.Errorf("%s: another origin may read it", c.name)
		}
		if c.code != "" && hd.Get("Cache-Control") != "no-store" {
			t.Errorf("%s: an error is kept: %s", c.name, hd.Get("Cache-Control"))
		}
	}
	logs()
}

// A body without a length is cut at the limit, not read whole.
func TestServerStopsReading(t *testing.T) {
	h := web.Handler()
	r := httptest.NewRequest("POST", "/_tela/fn/test.change", nil)
	r.Header.Set("Content-Type", asJSON)
	read := &endless{}
	r.Body, r.ContentLength = io.NopCloser(read), -1
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 413 || read.n > 100_000 {
		t.Errorf("status %d after %d bytes", w.Code, read.n)
	}
}

type endless struct{ n int }

func (e *endless) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = ' '
	}
	e.n += len(p)
	return len(p), nil
}

func TestTrustOrigins(t *testing.T) {
	h := web.Handler(web.TrustOrigins("https://app.example.org"))
	from := func(origin, method string) *httptest.ResponseRecorder {
		return send(h, method+" /_tela/fn/test.change", `{}`, "Content-Type", asJSON, "Origin", origin, "Sec-Fetch-Site", "cross-site")
	}
	w := from("https://app.example.org", "POST")
	hd := w.Header()
	if w.Code != 200 || hd.Get("Access-Control-Allow-Origin") != "https://app.example.org" || hd.Get("Access-Control-Allow-Credentials") != "true" || hd.Get("Vary") == "" {
		t.Errorf("%d, %v", w.Code, hd)
	}
	if w := from("https://app.example.org", "OPTIONS"); w.Code != 204 || w.Header().Get("Access-Control-Allow-Headers") != "Content-Type" {
		t.Errorf("the preflight: %d, %v", w.Code, w.Header())
	}
	for _, o := range []string{"https://app.example.org.evil.com", "http://app.example.org", "null"} {
		if w := from(o, "POST"); w.Code != 403 || w.Header().Get("Access-Control-Allow-Origin") != "" {
			t.Errorf("%s: %d, %v", o, w.Code, w.Header())
		}
	}
	if msg := panics(func() { web.Handler(web.TrustOrigins("app.example.org/")) }); !strings.Contains(msg, "an origin is a scheme and a host") {
		t.Error(msg)
	}
}

var aged = web.Query[string, string]("test.aged", web.MaxAge(time.Hour))

func init() { aged.Handle(func(_ context.Context, s string) (string, error) { return s, nil }) }

func TestQueryCaching(t *testing.T) {
	h := web.Handler()
	const query = `GET /_tela/fn/test.query?q=%7B%22What%22%3A%22note%22%2C%22N%22%3A1%7D`
	w := send(h, query, "")
	hd := w.Header()
	tag := hd.Get("ETag")
	if tag == "" || hd.Get("Cache-Control") != "private, no-cache" || !strings.Contains(strings.Join(hd.Values("Vary"), ","), "Cookie") {
		t.Fatalf("headers %v", hd)
	}
	w = send(h, query, "", "If-None-Match", `"other", `+tag)
	if w.Code != 304 || w.Body.Len() != 0 || w.Header().Get("ETag") != tag {
		t.Errorf("the same answer: %d, %q", w.Code, w.Body)
	}
	if w = send(h, strings.Replace(query, "3A1", "3A2", 1), "", "If-None-Match", tag); w.Code != 200 {
		t.Errorf("another answer: %d", w.Code)
	}
	if got := send(h, "GET /_tela/fn/test.aged?q=%22a%22", "").Header().Get("Cache-Control"); got != "private, max-age=3600" {
		t.Errorf("web.MaxAge gives %q", got)
	}
	if hd := send(h, "POST /_tela/fn/test.change", "{}", "Content-Type", asJSON).Header(); hd.Get("ETag") != "" || hd.Get("Cache-Control") != "no-store" {
		t.Errorf("a mutation is kept: %v", hd)
	}
	// Compressed only for who takes it.
	big := `GET /_tela/fn/test.query?q=%7B%22What%22%3A%22big%22%2C%22N%22%3A9999%7D`
	for accept, enc := range map[string]string{"": "", "gzip": "gzip", "br, gzip;q=0.5": "gzip", "gzip;q=0": "", "*": "gzip", "deflate": ""} {
		w := send(h, big, "", "Accept-Encoding", accept)
		if got := w.Header().Get("Content-Encoding"); got != enc || w.Header().Get("Content-Length") != fmt.Sprint(w.Body.Len()) {
			t.Errorf("Accept-Encoding %q: %q, %s of %d bytes", accept, got, w.Header().Get("Content-Length"), w.Body.Len())
		}
	}
}

const index = `<!doctype html>
<!-- <head> is below --><html lang="en"><head data-x="a>b"><title>App</title><meta charset="utf-8">
<script>run("app")</script></head><body class="x">
<canvas></canvas><script src="app.0123456789ab.js"></script><script type="application/ld+json">{}</script></body></html>`

func siteFiles() fstest.MapFS {
	f := func(s string) *fstest.MapFile {
		return &fstest.MapFile{Data: []byte(s), ModTime: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
	}
	wasm := strings.Repeat("\x00asm", 100)
	return fstest.MapFS{
		"index.html": f(index), "about.html": f("<h1>About</h1>"), "docs/index.html": f("<h1>Docs</h1>"),
		"app.0123456789ab.wasm": f(wasm), "app.0123456789ab.wasm.br": f("brotli of wasm"), "app.0123456789ab.wasm.gz": f("gzip of wasm"),
		"app.0123456789ab.js": f("js"), "logo.svg": f("<svg/>"), "robots.txt": f("User-agent: *"), "robots.txt.gz": f("gz"),
		"fonts/a.woff2": f("font"), ".env": f("SECRET=1"), ".git/config": f("[core]"), ".well-known/security.txt": f("Contact:"),
		"empty.txt": f(""), "folder.png/x": f("x"),
	}
}

func TestSite(t *testing.T) {
	h := web.Handler(web.Site(siteFiles()))
	const forever, always = "public, max-age=31536000, immutable", "no-cache"
	page := []string{"Accept", "text/html"}
	for _, c := range []struct {
		line    string
		headers []string
		status  int
		body    string // part of it
		ctype   string
		cache   string
		enc     string
	}{
		{"GET /", page, 200, "<canvas>", "text/html; charset=utf-8", always, ""},
		{"GET /index.html", page, 200, "<canvas>", "text/html; charset=utf-8", always, ""},
		{"GET /notes/3", page, 200, "<canvas>", "text/html; charset=utf-8", always, ""},
		{"GET /notes/3/", page, 200, "<canvas>", "text/html; charset=utf-8", always, ""},
		{"GET /users/john.doe", page, 200, "<canvas>", "text/html; charset=utf-8", always, ""},
		{"GET /about", page, 200, "<h1>About", "text/html; charset=utf-8", always, ""},
		{"GET /about.html", page, 200, "<h1>About", "text/html; charset=utf-8", always, ""},
		{"GET /docs", page, 200, "<h1>Docs", "text/html; charset=utf-8", always, ""},
		{"GET /docs/", page, 200, "<h1>Docs", "text/html; charset=utf-8", always, ""},
		{"GET /gone.html", page, 404, "<canvas>", "text/html; charset=utf-8", always, ""},
		{"HEAD /", page, 200, "", "text/html; charset=utf-8", always, ""},

		{"GET /app.0123456789ab.wasm", nil, 200, "\x00asm", "application/wasm", forever, ""},
		{"GET /app.0123456789ab.wasm", []string{"Accept-Encoding", "gzip, deflate, br, zstd"}, 200, "brotli of wasm", "application/wasm", forever, "br"},
		{"GET /app.0123456789ab.wasm", []string{"Accept-Encoding", "gzip"}, 200, "gzip of wasm", "application/wasm", forever, "gzip"},
		{"GET /app.0123456789ab.wasm", []string{"Accept-Encoding", "br;q=0, gzip"}, 200, "gzip of wasm", "application/wasm", forever, "gzip"},
		{"HEAD /app.0123456789ab.wasm", []string{"Accept-Encoding", "br"}, 200, "", "application/wasm", forever, "br"},
		{"GET /app.0123456789ab.wasm", []string{"Range", "bytes=1-3"}, 206, "asm", "application/wasm", forever, ""},
		{"GET /app.0123456789ab.wasm", []string{"Range", "bytes=0-5", "Accept-Encoding", "br"}, 206, "brotli", "application/wasm", forever, "br"},
		{"GET /app.0123456789ab.wasm", []string{"Range", "bytes=9000-"}, 416, "", "", "", ""},
		{"GET /app.0123456789ab.js", nil, 200, "js", "text/javascript; charset=utf-8", forever, ""},
		{"GET /robots.txt", nil, 200, "User-agent", "text/plain; charset=utf-8", always, ""},
		{"GET /robots.txt", []string{"Accept-Encoding", "gzip"}, 200, "gz", "text/plain; charset=utf-8", always, "gzip"},
		{"GET /empty.txt", nil, 200, "", "text/plain; charset=utf-8", always, ""},
		{"GET /fonts/a.woff2", nil, 200, "font", "font/woff2", always, ""},
		{"GET /.well-known/security.txt", nil, 200, "Contact", "text/plain; charset=utf-8", always, ""},

		{"GET /missing.png", page, 404, "", "", "", ""},
		{"GET /app.ffffffffffff.wasm", nil, 404, "", "", "", ""},
		{"GET /folder.png", nil, 404, "", "", "", ""},
		{"GET /.env", nil, 404, "", "", "", ""},
		{"GET /.git/config", nil, 404, "", "", "", ""},
		{"GET /fonts/../.env", nil, 404, "", "", "", ""},
		{"GET /../server_test.go", nil, 404, "", "", "", ""},
		{"GET /%2e%2e/%2e%2e/etc/passwd", nil, 404, "", "", "", ""},
		{"GET /..%2f..%2fetc%2fpasswd", nil, 404, "", "", "", ""},
		{`GET /..%5c..%5cetc%5cpasswd`, nil, 404, "", "", "", ""},
		{"GET /fonts%00.txt", nil, 404, "", "", "", ""},
		{"GET //etc/passwd", nil, 301, "\"/etc/passwd\"", "", "", ""},
		{"GET /_tela/other", page, 404, "", "", "", ""},
		{"POST /", nil, 405, "", "", "", ""},
		{"DELETE /robots.txt", nil, 405, "", "", "", ""},
	} {
		w := send(h, c.line, "", c.headers...)
		hd := w.Header()
		if w.Code != c.status || !strings.Contains(w.Body.String(), c.body) || strings.Contains(w.Body.String(), "SECRET") {
			t.Errorf("%s %v: %d %q, want %d with %q", c.line, c.headers, w.Code, w.Body, c.status, c.body)
			continue
		}
		if hd.Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("%s: no nosniff", c.line)
		}
		if c.ctype != "" && hd.Get("Content-Type") != c.ctype || c.cache != "" && hd.Get("Cache-Control") != c.cache || hd.Get("Content-Encoding") != c.enc {
			t.Errorf("%s %v: %v", c.line, c.headers, hd)
		}
		if c.status == 404 && strings.Contains(hd.Get("Cache-Control"), "immutable") {
			t.Errorf("%s: a missing file is kept", c.line)
		}
		if strings.HasPrefix(c.line, "HEAD") && w.Body.Len() > 0 {
			t.Errorf("%s has a body", c.line)
		}
		if c.status == 200 && hd.Get("Content-Length") == "" {
			t.Errorf("%s does not say its length", c.line)
		}
		// The same again is not sent again.
		if tag := hd.Get("ETag"); c.status == 200 && !strings.HasPrefix(c.line, "HEAD") {
			w := send(h, c.line, "", append([]string{"If-None-Match", tag}, c.headers...)...)
			if tag == "" || w.Code != 304 || w.Body.Len() > 0 {
				t.Errorf("%s with its ETag %q: %d", c.line, tag, w.Code)
			}
		}
	}
	if w := send(web.Handler(), "GET /", ""); w.Code != 404 {
		t.Errorf("without a site: %d", w.Code)
	}
}

// A file that changes has another ETag, also with the same size.
func TestSiteFileChanges(t *testing.T) {
	dir := t.TempDir()
	name := filepath.Join(dir, "data.json")
	write := func(s string, at time.Time) {
		if err := errors.Join(os.WriteFile(name, []byte(s), 0o600), os.Chtimes(name, at, at)); err != nil {
			t.Fatal(err)
		}
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	h := web.Handler(web.Site(root.FS()))
	at := time.Now().Add(-time.Hour)
	write("[1]", at)
	tag := send(h, "GET /data.json", "").Header().Get("ETag")
	write("[2]", at.Add(time.Second))
	if w := send(h, "GET /data.json", "", "If-None-Match", tag); w.Code != 200 || w.Body.String() != "[2]" {
		t.Errorf("%d %s", w.Code, w.Body)
	}
	// A link out of the folder leads nowhere.
	outside := filepath.Join(t.TempDir(), "secret.txt")
	if err := os.WriteFile(outside, []byte("SECRET"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "link.txt")); err == nil {
		if w := send(h, "GET /link.txt", ""); w.Code != 404 {
			t.Errorf("a link out of the folder: %d %s", w.Code, w.Body)
		}
	}
}

func TestPageHeadersAndBase(t *testing.T) {
	h := web.Handler(web.Site(siteFiles()), web.BasePath("/app"))
	w := send(h, "GET /app/notes/3", "")
	policy := w.Header().Get("Content-Security-Policy")
	for _, s := range []string{
		"default-src 'self'", "script-src 'self' 'wasm-unsafe-eval' 'sha256-", "object-src 'none'", "frame-ancestors 'self'", "base-uri 'self'",
	} {
		if !strings.Contains(policy, s) {
			t.Errorf("the policy %q has no %s", policy, s)
		}
	}
	// The script of the page, and the one that the GPU renderer adds.
	if strings.Count(policy, "sha256-") != 2 || !strings.Contains(policy, webjs.Policy()) || strings.Contains(policy, "'unsafe-eval'") {
		t.Errorf("the policy is %q", policy)
	}
	if w.Header().Get("Referrer-Policy") == "" || w.Header().Get("Cross-Origin-Embedder-Policy") != "" {
		t.Errorf("headers %v", w.Header())
	}
	if !strings.Contains(w.Body.String(), `<html lang="en"><head data-x="a>b"><base href="/app/"><title>`) {
		t.Errorf("the page is %s", w.Body)
	}
	if w := send(h, "GET /app", ""); w.Code != 301 || w.Header().Get("Location") != "/app/" {
		t.Errorf("/app: %d %v", w.Code, w.Header())
	}
	for _, p := range []string{"/", "/application", "/_tela/fn/test.query"} {
		if w := send(h, "GET "+p, ""); w.Code != 404 {
			t.Errorf("%s: %d", p, w.Code)
		}
	}
	if w := send(h, "GET /app/_tela/fn/test.query", ""); w.Code != 200 {
		t.Errorf("a function under the base: %d", w.Code)
	}

	// The page's own base stays.
	files := siteFiles()
	files["index.html"].Data = []byte(`<head><base href="/other/"></head>`)
	if w := send(web.Handler(web.Site(files)), "GET /", ""); w.Body.String() != `<head><base href="/other/"></head>` {
		t.Errorf("the page is %s", w.Body)
	}

	h = web.Handler(web.Site(siteFiles()), web.CrossOriginIsolated(),
		web.CSP("connect-src", "https://api.example.com"), web.CSP("img-src", "https:"), web.CSP("object-src", "'self'"),
		web.Header("referrer-policy", ""), web.Header("Strict-Transport-Security", "max-age=1"))
	hd := send(h, "GET /", "").Header()
	policy = hd.Get("Content-Security-Policy")
	for _, s := range []string{"connect-src 'self' https://api.example.com", "img-src 'self' data: blob: https:", "object-src 'self'"} {
		if !strings.Contains(policy, s) {
			t.Errorf("the policy %q has no %s", policy, s)
		}
	}
	if hd.Get("Referrer-Policy") != "" || hd.Get("Strict-Transport-Security") != "max-age=1" ||
		hd.Get("Cross-Origin-Opener-Policy") != "same-origin" || hd.Get("Cross-Origin-Embedder-Policy") != "require-corp" {
		t.Errorf("headers %v", hd)
	}
}

func TestRender(t *testing.T) {
	h := web.Handler(web.Site(siteFiles()), web.Render(func(r *http.Request) (*web.Page, error) {
		switch r.URL.Path {
		case "/note":
			return &web.Page{Title: "Tom & <Jerry>", Head: `<meta name="description" content="x">`,
				Body: `<main>` + html.EscapeString("<b>") + `</main><script>evil()</script>`}, nil
		case "/gone":
			return nil, web.NotFound
		case "/private":
			return nil, web.Errorf(web.Unauthorized, "sign in")
		case "/broken":
			return nil, errors.New("hunter2")
		case "/panic":
			panic("hunter2")
		}
		return nil, nil
	}))
	w := send(h, "GET /note", "")
	body := w.Body.String()
	for _, s := range []string{`<title>Tom &amp; &lt;Jerry&gt;</title>`, `<meta name="description" content="x"></head>`, `<body class="x"><main>&lt;b&gt;</main>`, `<canvas>`} {
		if !strings.Contains(body, s) {
			t.Errorf("the page has no %s: %s", s, body)
		}
	}
	if strings.Contains(body, "<title>App") || w.Code != 200 {
		t.Errorf("%d %s", w.Code, body)
	}
	// The script of index.html runs, and the GPU renderer's, and not one that
	// came with the rendered HTML.
	if n := strings.Count(w.Header().Get("Content-Security-Policy"), "sha256-"); n != 2 {
		t.Errorf("%d inline scripts may run", n)
	}
	if cc := w.Header().Get("Cache-Control"); cc != "private, no-cache" {
		t.Errorf("Cache-Control %s", cc)
	}
	logs()
	for path, status := range map[string]int{"/": 200, "/gone": 404, "/private": 401, "/broken": 200, "/panic": 200} {
		w := send(h, "GET "+path, "")
		if w.Code != status || !strings.Contains(w.Body.String(), "<title>App</title>") || strings.Contains(w.Body.String(), "hunter2") {
			t.Errorf("%s: %d %s", path, w.Code, w.Body)
		}
	}
	if n := strings.Count(logs(), "hunter2"); n != 2 {
		t.Errorf("%d failures are logged", n)
	}
	// Its function is for pages.
	if w := send(h, "GET /robots.txt", ""); w.Body.String() != "User-agent: *" {
		t.Errorf("a file is rendered: %s", w.Body)
	}
}

// What a user wrote is in the page before the tags that Render looks for, and
// some letters have another length in bytes in small ones.
func TestRenderOtherLetters(t *testing.T) {
	const index = `<!DOCTYPE html><html><HEAD><title>App</Title><script>globalThis.Go = class {};</script></Head><body><div id="tela"></div></body></html>`
	var title string
	h := web.Handler(web.Site(fstest.MapFS{"index.html": {Data: []byte(index)}}), web.Render(func(*http.Request) (*web.Page, error) {
		return &web.Page{Title: title, Head: `<meta name="a">`}, nil
	}))
	for _, title = range []string{"plain", strings.Repeat("\u212a", 8), strings.Repeat("\u023a", 40), strings.Repeat("\u023a", 400), strings.Repeat("İ", 99)} {
		want := strings.Replace(strings.Replace(index, "<title>App</Title>", `<base href="/"><title>`+title+"</title>", 1), "</Head>", `<meta name="a"></Head>`, 1)
		if got := send(h, "GET /", "").Body.String(); got != want {
			t.Errorf("the page of %.20q is\n%s\nand not\n%s", title, got, want)
		}
	}
}

func TestHandlerMistakes(t *testing.T) {
	for _, c := range []struct {
		opts []web.HandlerOption
		want string
	}{
		{[]web.HandlerOption{web.BasePath("app")}, `write it as "/notes/"`},
		{[]web.HandlerOption{web.Render(func(*http.Request) (*web.Page, error) { return nil, nil })}, "web.Site, which is not given"},
		{[]web.HandlerOption{web.CSP("img-src", "a; script-src *")}, "without semicolons"},
	} {
		if msg := panics(func() { web.Handler(c.opts...) }); !strings.Contains(msg, c.want) {
			t.Errorf("%q does not say %q", msg, c.want)
		}
	}
	if msg := panics(func() { web.Site(nil) }); !strings.Contains(msg, "web.Site(nil)") {
		t.Error(msg)
	}
	for _, f := range []func(){
		func() { web.Request(context.Background()) },
		func() { _ = web.SetCookie(context.Background(), &http.Cookie{Name: "a"}) },
		func() { sessions.Get(context.Background()) },
	} {
		if msg := panics(f); !strings.Contains(msg, "pass the ctx that the handler got") {
			t.Error(msg)
		}
	}
}

func TestSessions(t *testing.T) {
	bothWays(t, func(t *testing.T) {
		if who, err := whoAmI(t.Context(), web.None{}); who != "nobody" || err != nil {
			t.Errorf("%q, %v", who, err)
		}
		// No app keeps the cookies of a call in process outside of one: TestAppsAreApart.
		if _, err := signIn(t.Context(), "Ana"); err != nil {
			t.Error(err)
		}
		if _, err := signOut(t.Context(), web.None{}); err != nil { // the HTTP client keeps them
			t.Error(err)
		}
		if who, err := whoAmI(t.Context(), web.None{}); who != "nobody" || err != nil {
			t.Errorf("signed out: %q, %v", who, err)
		}
	})
}

// post calls a function as a browser does; it returns the cookies it sets too.
func post(h http.Handler, fn, body string, headers ...string) (string, []*http.Cookie) {
	w := send(h, "POST /_tela/fn/"+fn, body, append([]string{"Content-Type", asJSON}, headers...)...)
	return w.Body.String(), w.Result().Cookies()
}

func TestSessionCookie(t *testing.T) {
	h := web.Handler()
	_, set := post(h, "session.signin", `"AnaMariaRuiz"`) // long: the letters of a short one come by chance
	if len(set) != 1 {
		t.Fatalf("cookies %v", set)
	}
	c := set[0]
	if c.Name != "__Host-session" || !c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteLaxMode || c.Path != "/" || c.Domain != "" || c.MaxAge != 30*24*3600 {
		t.Errorf("the cookie is %+v", c)
	}
	if strings.Contains(c.Value, "AnaMariaRuiz") {
		t.Error("the cookie can be read")
	}
	who := func(value string, headers ...string) string {
		s, _ := post(h, "session.who", `{}`, append(headers, "Cookie", "__Host-session="+value)...)
		return strings.Trim(s, `"`)
	}
	if got := who(c.Value); got != "AnaMariaRuiz" {
		t.Errorf("who: %s", got)
	}
	// Changed, cut, empty, of another cookie.
	for i := range 8 {
		b := []byte(c.Value)
		at := i * len(b) / 8
		if b[at] = b[at] ^ 1; who(string(b)) != "nobody" {
			t.Errorf("a cookie changed at %d is taken", at)
		}
	}
	for _, v := range []string{"", "x", "!!", c.Value[:20], c.Value + "AA"} {
		if got := who(v); got != "nobody" {
			t.Errorf("%q: who %s", v, got)
		}
	}
	_, clear := post(h, "session.signout", `{}`)
	if len(clear) != 1 || clear[0].MaxAge >= 0 || clear[0].Name != c.Name || clear[0].Value != "" {
		t.Errorf("signing out sets %v", clear)
	}

	// A developer's computer, without https.
	_, set = post(h, "session.signin", `"Ana"`, "Host", "localhost:8080", "Origin", "http://localhost:8080")
	if c := set[0]; c.Secure || c.Name != "session" {
		t.Errorf("on localhost the cookie is %+v", c)
	}
	// A proxy on the same computer that does not say which host was asked for.
	_, set = post(h, "session.signin", `"Ana"`, "Host", "127.0.0.1:8080", "Origin", "https://example.com", "Sec-Fetch-Site", "same-origin")
	if c := set[0]; !c.Secure || c.Name != "__Host-session" {
		t.Errorf("behind a proxy the cookie is %+v", c)
	}
	if got := who(set[0].Value, "Host", "127.0.0.1:8080"); got != "Ana" {
		t.Errorf("behind a proxy a read is of %s", got)
	}
}

// A subdomain can set a cookie of any name but one with the prefix, so the name
// without it is only for a browser on the computer of the server.
func TestSessionCookieOfAnother(t *testing.T) {
	h := web.Handler()
	_, set := post(h, "session.signin", `"Mallory"`, "Host", "localhost:8080")
	if len(set) != 1 || set[0].Name != "session" {
		t.Fatalf("on localhost: %v", set)
	}
	planted := "session=" + set[0].Value
	for _, c := range []struct {
		who     string
		headers []string
	}{
		{"Mallory", []string{"Host", "localhost:8080"}},
		{"Mallory", []string{"Host", "[::1]:8080", "From", "[::1]:50000"}},
		{"Mallory", []string{"Host", "app.localhost"}},
		{"nobody", []string{"Host", "app.example.com"}},
		{"nobody", []string{"Host", "127.0.0.1.example.com"}},
		{"nobody", []string{"Host", "localhost:8080", "From", "10.0.0.7:50000"}},
		{"nobody", []string{"Host", "localhost:8080", "From", "@"}}, // a Unix socket
		{"nobody", []string{"Host", "localhost:8080", "X-Forwarded-For", "203.0.113.9"}},
		{"nobody", []string{"Host", "localhost:8080", "X-Forwarded-Proto", "https"}},
		{"nobody", []string{"Host", "localhost:8080", "X-Real-IP", "203.0.113.9"}},
		{"nobody", []string{"Host", "localhost:8080", "Forwarded", "for=203.0.113.9"}},
		{"nobody", []string{"Host", "localhost:8080", "Via", "1.1 proxy"}},
		{"nobody", []string{"Host", "localhost:8080", "Origin", "https://app.example.com", "Sec-Fetch-Site", "same-origin"}},
	} {
		if who, _ := post(h, "session.who", `{}`, append(c.headers, "Cookie", planted)...); who != `"`+c.who+`"` {
			t.Errorf("%q: who %s, want %s", c.headers, who, c.who)
		}
		if _, set := post(h, "session.signin", `"Ana"`, c.headers...); len(set) != 1 || set[0].Secure != (c.who == "nobody") {
			t.Errorf("%q: the cookie is %v", c.headers, set)
		}
	}
}

func TestSessionKeys(t *testing.T) {
	var use *web.Sessions[user]
	name := fmt.Sprint("test.keys", time.Now().UnixNano())
	set, get := web.Mutation[string, string](name+".set"), web.Query[web.None, string](name+".get")
	set.Handle(func(ctx context.Context, s string) (string, error) { return "", use.Set(ctx, user{s}) })
	get.Handle(func(ctx context.Context, _ web.None) (string, error) {
		u, ok := use.Get(ctx)
		return fmt.Sprint(u.Name, ok), nil
	})
	h := web.Handler()
	key := func(c string) string { return strings.Repeat(c, 32) }

	start := func(s *web.Sessions[user]) string {
		use = s
		body, cookies := post(h, name+".set", `"Ana"`)
		if len(cookies) == 0 {
			t.Fatalf("no cookie: %s", body)
		}
		return cookies[0].Value
	}
	read := func(s *web.Sessions[user], v string) string {
		use = s
		body, _ := post(h, name+".get", `{}`, "Cookie", "__Host-"+cmpOr(s.Name, "session")+"="+v)
		return strings.Trim(body, `"`)
	}
	old := start(&web.Sessions[user]{Keys: []string{key("a")}})
	if got := read(&web.Sessions[user]{Keys: []string{"", key("b"), key("a")}}, old); got != "Anatrue" {
		t.Errorf("with the old key second: %s", got)
	}
	if got := read(&web.Sessions[user]{Keys: []string{key("b")}}, old); got != "false" {
		t.Errorf("without the old key: %s", got)
	}
	if got := read(&web.Sessions[user]{Name: "admin", Keys: []string{key("a")}}, old); got != "false" {
		t.Errorf("a session of another name: %s", got)
	}
	short := start(&web.Sessions[user]{Keys: []string{key("a")}, MaxAge: time.Second})
	time.Sleep(1100 * time.Millisecond)
	if got := read(&web.Sessions[user]{Keys: []string{key("a")}}, short); got != "false" {
		t.Errorf("an old session: %s", got)
	}

	logs()
	made := &web.Sessions[user]{}
	if got := read(made, start(made)); got != "Anatrue" || !strings.Contains(logs(), "openssl rand -hex 32") {
		t.Errorf("without keys: %s", got)
	}
	for want, s := range map[string]*web.Sessions[user]{"too short": {Keys: []string{"secret"}}} {
		use = s
		logs()
		if body, cookies := post(h, name+".set", `"Ana"`); len(cookies) > 0 || !strings.Contains(body, "internal") || !strings.Contains(logs(), want) {
			t.Errorf("%s: %s, %v", want, body, cookies)
		}
	}
	use = &web.Sessions[user]{Keys: []string{key("a")}}
	if _, cookies := post(h, name+".set", `"`+strings.Repeat("a", 5000)+`"`); len(cookies) > 0 || !strings.Contains(logs(), "too large for a cookie") {
		t.Error("a session that no browser takes is sent")
	}
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// A desktop client keeps the cookies of its server, and gives them to no other.
func TestClientCookies(t *testing.T) {
	mux := http.NewServeMux()
	mux.Handle("/", web.Handler())
	echo := func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		fmt.Fprintf(w, "%s %s %q %s", r.Method, r.Header.Get("X-A"), r.Header.Get("Cookie"), b)
	}
	mux.HandleFunc("/echo", echo)
	s := httptest.NewServer(mux)
	defer s.Close()
	other := httptest.NewServer(http.HandlerFunc(echo))
	defer other.Close()
	// Another name for another host: cookies do not tell ports apart.
	otherURL := strings.Replace(other.URL, "127.0.0.1", "localhost", 1)

	if err := web.SetServer(s.URL); err != nil {
		t.Fatal(err)
	}
	defer web.SetServer("")
	ctx := t.Context()
	if _, err := setPlain(ctx, "one"); err != nil {
		t.Fatal(err)
	}
	if old, err := setPlain(ctx, "two"); old != "one" || err != nil {
		t.Errorf("%q, %v", old, err)
	}
	if _, err := signIn(ctx, "Ana"); err != nil {
		t.Fatal(err)
	}
	if who, err := whoAmI(ctx, web.None{}); who != "Ana" || err != nil {
		t.Errorf("%q, %v", who, err)
	}

	fetch := func(url string, init ...web.RequestInit) (string, *web.Response) {
		t.Helper()
		resp, err := web.Fetch(ctx, url, init...)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return string(b), resp
	}
	put := web.RequestInit{Method: "PUT", Headers: map[string]string{"X-A": "a"}, Body: strings.NewReader("hello")}
	if got, resp := fetch("/echo", put); !strings.HasPrefix(got, "PUT a ") || !strings.HasSuffix(got, " hello") || !strings.Contains(got, "plain=two") ||
		!resp.OK() || resp.Header("content-type") != "text/plain; charset=utf-8" || resp.Header("X-None") != "" {
		t.Errorf("%s, %+v", got, resp)
	}
	if got, _ := fetch(otherURL); got != `GET  "" ` {
		t.Errorf("another server gets %s", got)
	}
	if _, resp := fetch("missing"); resp.OK() || resp.Status != 404 {
		t.Errorf("a missing file: %+v", resp)
	}

	// The default client is the process's: leave no session in it.
	if _, err := signOut(ctx, web.None{}); err != nil {
		t.Error(err)
	}

	// Its own client.
	jar, _ := cookiejar.New(nil)
	u, _ := url.Parse(s.URL)
	jar.SetCookies(u, []*http.Cookie{{Name: "plain", Value: "kept"}})
	if err := web.SetServer(s.URL, web.HTTPClient(&http.Client{Jar: jar})); err != nil {
		t.Fatal(err)
	}
	if old, err := setPlain(ctx, "x"); old != "kept" || err != nil {
		t.Errorf("%q, %v", old, err)
	}
}

// Functions of another server: this program has no handler for them.
var (
	farSignIn  = web.Mutation[string, none]("far.signin")
	farMe      = web.Query[none, string]("far.me")
	nearSignIn = web.Mutation[string, none]("near.signin")
	nearMe     = web.Query[none, string]("near.me")
	nearFile   = web.Query[none, string]("near.file")
)

func init() {
	nearSignIn.Handle(func(ctx context.Context, who string) (none, error) { return farSignIn(ctx, who) })
	nearMe.Handle(func(ctx context.Context, _ none) (string, error) { return farMe(ctx, none{}) })
	nearFile.Handle(func(ctx context.Context, _ none) (string, error) {
		resp, err := web.Fetch(ctx, "/file")
		if err != nil {
			return "", err
		}
		defer resp.Body.Close()
		b, err := io.ReadAll(resp.Body)
		return string(b), err
	})
}

// A server that is the client of another has many visitors: who one of them is
// there must not be who the next one is.
func TestServerOfAnotherServer(t *testing.T) {
	far := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "who", Value: "Ana", Path: "/"})
		if r.URL.Path == "/file" {
			io.WriteString(w, "cookies: "+r.Header.Get("Cookie"))
			return
		}
		w.Header().Set("Content-Type", asJSON)
		if strings.HasSuffix(r.URL.Path, "far.signin") {
			io.WriteString(w, "{}")
			return
		}
		fmt.Fprintf(w, "%q", "cookies: "+r.Header.Get("Cookie"))
	}))
	defer far.Close()
	defer web.SetServer("")
	jar, _ := cookiejar.New(nil)
	at, _ := url.Parse(far.URL)
	jar.SetCookies(at, []*http.Cookie{{Name: "who", Value: "Bob"}})
	for name, opts := range map[string][]web.ServerOption{"the default client": nil, "a client with a jar": {web.HTTPClient(&http.Client{Jar: jar})}} {
		if err := web.SetServer(far.URL, opts...); err != nil {
			t.Fatal(err)
		}
		h := web.Handler(web.Pages(tela.App{Root: tela.C(func() tela.Node { return Text(web.UseQuery(farMe, none{}).Data) })}))
		if body, _ := post(h, "near.signin", `"Ana"`, "Cookie", "who=visitor"); body != "{}" {
			t.Fatalf("%s: signing in: %s", name, body)
		}
		for _, fn := range []string{"near.me", "near.file"} {
			if body, _ := post(h, fn, `{}`, "Cookie", "who=visitor"); body != `"cookies: "` {
				t.Errorf("%s: %s of the next visitor: %s", name, fn, body)
			}
		}
		if body := send(h, "GET /", "", "Cookie", "who=visitor").Body.String(); !strings.Contains(body, ">cookies: <") {
			t.Errorf("%s: the page of the next visitor: %s", name, brief(body))
		}
	}
	if c := jar.Cookies(at); len(c) != 1 || c[0].Value != "Bob" {
		t.Errorf("the jar has %v", c)
	}
}

func TestFetchMistakes(t *testing.T) {
	if _, err := web.Fetch(t.Context(), "/files/1"); !errors.Is(err, web.Unimplemented) || !strings.Contains(err.Error(), "web.SetServer") {
		t.Error(err)
	}
	if _, err := web.Fetch(t.Context(), "http://127.0.0.1:1/"); !errors.Is(err, web.Unavailable) {
		t.Error(err)
	}
	if _, err := web.Fetch(t.Context(), "http://[::1"); err == nil {
		t.Error("a bad URL is taken")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := web.Fetch(ctx, "http://127.0.0.1:1/"); err != context.Canceled {
		t.Error(err)
	}
	if (&web.Response{}).Header("a") != "" {
		t.Error("a zero Response has headers")
	}
}

// flaky answers 503 a number of times before h does.
func flaky(h http.Handler, status, times int) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if times > 0 {
			times--
			http.Error(w, "<h1>nginx</h1>", status)
			return
		}
		h.ServeHTTP(w, r)
	})
}

// A read that nobody answered is asked for again, a change is not.
func TestRetries(t *testing.T) {
	defer web.SetServer("")
	for _, c := range []struct {
		status, times int
		query, change web.Code // "" when it works
	}{
		{503, 2, "", web.Unavailable},
		{502, 5, web.Unavailable, web.Unavailable},
		{500, 1, web.Internal, web.Internal},
		{404, 1, web.Unimplemented, web.Unimplemented},
		{429, 1, web.TooMany, web.TooMany},
	} {
		for name, call := range map[string]func(context.Context, ask) (note, error){"query": queryAnswers, "change": changeAnswers} {
			s := httptest.NewServer(flaky(web.Handler(), c.status, c.times))
			web.SetServer(s.URL)
			_, err := call(t.Context(), ask{})
			want := c.query
			if name == "change" {
				want = c.change
			}
			if want == "" && err != nil || want != "" && !errors.Is(err, want) {
				t.Errorf("%s after %d answers of %d: %v, want %q", name, c.times, c.status, err, want)
			}
			s.Close()
		}
	}
	// A server that sends elsewhere.
	s := httptest.NewServer(http.RedirectHandler("https://elsewhere.example/", http.StatusMovedPermanently))
	defer s.Close()
	web.SetServer(s.URL)
	if _, err := changeAnswers(t.Context(), ask{}); err == nil || !strings.Contains(err.Error(), "https://elsewhere.example/") {
		t.Error(err)
	}
}

func TestListenAndServe(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	if err := web.ListenAndServe(l.Addr().String()); err == nil {
		t.Error("it serves on an address that is taken")
	}
}

// gunzip checks that what is compressed is what it was.
func TestCompressedResultIsWhole(t *testing.T) {
	w := send(web.Handler(), "POST /_tela/fn/test.query", `{"What":"big","N":50000}`, "Content-Type", asJSON, "Accept-Encoding", "gzip")
	z, err := gzip.NewReader(w.Body)
	if err != nil {
		t.Fatal(err)
	}
	b, err := io.ReadAll(z)
	if err != nil || bytes.Count(b, []byte("a")) < 50000 {
		t.Errorf("%d bytes, %v", len(b), err)
	}
}
