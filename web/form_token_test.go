//go:build !js

package web_test

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/kuronosu/tela/web"
)

// visitor is a browser: where it is, and its cookies as it sends them.
type visitor struct {
	h       http.Handler
	headers []string // of all its requests
	origin  string
	cookies string
}

func (v *visitor) take(w *httptest.ResponseRecorder) {
	for _, c := range w.Result().Cookies() {
		if strings.HasPrefix(v.origin, "http:") && c.Secure {
			continue // as Safari on localhost, and all browsers elsewhere
		}
		v.cookies = strings.TrimPrefix(v.cookies+"; "+c.Name+"="+c.Value, "; ")
	}
}

func (v *visitor) get(path string, headers ...string) *httptest.ResponseRecorder {
	w := send(v.h, "GET "+path, "", append(append(append([]string{}, v.headers...), "Cookie", v.cookies), headers...)...)
	v.take(w)
	return w
}

func (v *visitor) post(path, body string, headers ...string) *httptest.ResponseRecorder {
	w := send(v.h, "POST "+path, body, append(append(append([]string{}, v.headers...), "Origin", v.origin, "Cookie", v.cookies,
		"Content-Type", "application/x-www-form-urlencoded"), headers...)...)
	v.take(w)
	return w
}

var tokenField = regexp.MustCompile(`<input type="hidden" name="_tela" value="([a-z.]+:[^":]*:\d+):([\w-]{43})">`)

// field returns the first form of a page: what it is, and its token.
func field(t *testing.T, w *httptest.ResponseRecorder) (key, token string) {
	t.Helper()
	m := tokenField.FindStringSubmatch(w.Body.String())
	if m == nil {
		t.Fatalf("%d: no form with a token in\n%s", w.Code, brief(w.Body.String()))
	}
	return m[1], m[2]
}

func formBody(key, token, email string) string {
	return url.Values{"_tela": {key + ":" + token}}.Encode() + "&" + url.Values{"email": {email}}.Encode()
}

func secureVisitor(h http.Handler) *visitor {
	return &visitor{h: h, origin: "https://example.com", headers: []string{"Host", "example.com", "From", "10.0.0.1:5000", "Sec-Fetch-Site", "same-origin"}}
}

func TestFormToken(t *testing.T) {
	h := web.Handler(web.Site(blogSite(t)), web.Pages(formApp()))
	v := secureVisitor(h)
	first := v.get("/")
	if c := first.Header().Values("Set-Cookie"); len(c) != 1 || !regexp.MustCompile(`^__Host-tela-form=[\w-]{22}; Path=/; HttpOnly; Secure; SameSite=Lax$`).MatchString(c[0]) {
		t.Errorf("the cookies are %q", c)
	}
	if hd := first.Header(); hd.Get("Cache-Control") != "private, no-cache" || !strings.Contains(strings.Join(hd.Values("Vary"), ","), "Cookie") {
		t.Errorf("the headers are %v", hd)
	}
	// Two tabs.
	second := v.get("/")
	if c := second.Header().Values("Set-Cookie"); len(c) > 0 {
		t.Errorf("a cookie again: %q", c)
	}
	key, token := field(t, first)
	_, token2 := field(t, second)
	if token == token2 {
		t.Error("two pages have the same text for the token")
	}
	for _, token := range []string{token, token2} {
		if w := v.post("/", formBody(key, token, "ana@b.c")); w.Code != 303 {
			t.Errorf("%d\n%s", w.Code, brief(w.Body.String()))
		}
	}

	good := v.cookies
	_, others := field(t, secureVisitor(h).get("/"))
	calls := formCalls.Load()
	for _, c := range []struct{ name, token, cookies string }{
		{"no cookie", token, ""},
		{"no token", "", good},
		{"neither", "", ""},
		{"the token of another", others, good},
		{"a changed token", token[:42] + "~", good},
		{"another text", "x" + token[1:42] + "A", strings.Replace(good, "__Host-tela-form=", "__Host-tela-form=x", 1)},
		{"zeros", strings.Repeat("A", 43), good},
		{"half a token", token[:22], good},
		{"an empty cookie", "", "__Host-tela-form="},
		{"a cookie that a subdomain can set", token, strings.ReplaceAll(good, "__Host-", "")},
	} {
		v := secureVisitor(h)
		v.cookies = c.cookies
		body := formBody(key, c.token, "typed@b.c")
		if c.token == "" {
			body = strings.Replace(body, "%3A&", "&", 1)
		}
		w := v.post("/", body)
		if s := w.Body.String(); w.Code != 403 || !strings.Contains(s, "Sorry: This was not sent") || !strings.Contains(s, `value="typed@b.c"`) {
			t.Errorf("%s: %d\n%s", c.name, w.Code, brief(s))
			continue
		}
		if n := formCalls.Load(); n != calls {
			t.Fatalf("%s: the handler ran", c.name)
		}
		if strings.Contains(c.cookies, "=x") || c.cookies == "__Host-tela-form=" {
			v.cookies = "" // the new one takes its place
			v.take(w)
		}
		key, token := field(t, w)
		if w := v.post("/", formBody(key, token, "typed@b.c")); w.Code != 303 {
			t.Errorf("%s, sent again: %d\n%s", c.name, w.Code, brief(w.Body.String()))
		}
		calls = formCalls.Load()
	}
	// The origin is asked for with a good token too.
	if w := v.post("/", formBody(key, token, "ana@b.c"), "Sec-Fetch-Site", "same-site", "Origin", "https://evil.example.com"); w.Code != 403 || formCalls.Load() != calls {
		t.Errorf("another origin with the token: %d", w.Code)
	}
}

// Which cookie goes to whom: a browser takes one that is only for https neither
// on http in a network nor, some of them, on http://localhost.
func TestFormTokenOverHTTP(t *testing.T) {
	site, app := web.Site(blogSite(t)), formApp()
	h := web.Handler(site, web.Pages(app))
	for _, c := range []struct {
		name    string
		h       http.Handler
		origin  string
		headers []string
		cookies int
	}{
		{"this computer", h, "http://localhost:8080", []string{"Host", "localhost:8080", "Sec-Fetch-Site", "same-origin"}, 2},
		{"a network", h, "http://192.168.1.5:8080", []string{"Host", "192.168.1.5:8080", "From", "192.168.1.9:5000"}, 2},
		{"https", h, "https://example.com", []string{"Host", "example.com", "From", "10.0.0.1:5000", "Sec-Fetch-Site", "same-origin"}, 1},
		{"https, an old browser", h, "https://example.com", []string{"Host", "example.com", "From", "10.0.0.1:5000"}, 2},
		{"a proxy that hides all", h, "https://example.com", []string{"Host", "localhost:8080", "Sec-Fetch-Site", "same-origin"}, 2},
		{"a trusted proxy", web.Handler(site, web.Pages(app), web.TrustProxies("127.0.0.1")), "https://example.com", []string{"Host", "example.com", "X-Forwarded-Proto", "https"}, 1},
		{"a trusted proxy on http", web.Handler(site, web.Pages(app), web.TrustProxies("127.0.0.1")), "http://example.com", []string{"Host", "example.com", "X-Forwarded-Proto", "http"}, 2},
	} {
		v := &visitor{h: c.h, origin: c.origin, headers: c.headers}
		w := v.get("/")
		if n := len(w.Header().Values("Set-Cookie")); n != c.cookies {
			t.Errorf("%s: %d cookies, want %d", c.name, n, c.cookies)
		}
		key, token := field(t, w)
		if w := v.post("/", formBody(key, token, "ana@b.c")); w.Code != 303 {
			t.Errorf("%s: %d\n%s", c.name, w.Code, brief(w.Body.String()))
		}
		if n := len(v.get("/").Header().Values("Set-Cookie")); n > 0 {
			t.Errorf("%s: %d cookies again", c.name, n)
		}
	}
	// One without https is never made into one with it: a subdomain may have
	// set it, before the visitor came.
	v := &visitor{h: h, origin: "https://example.com", headers: []string{"Host", "localhost:8080"}, cookies: formVisitor}
	w := v.get("/")
	if c := w.Header().Values("Set-Cookie"); len(c) > 0 {
		t.Errorf("the cookies are %q", c)
	}
	key, token := field(t, w)
	if w := v.post("/", formBody(key, token, "ana@b.c")); w.Code != 403 || strings.Contains(w.Header().Get("Set-Cookie"), "AAAAAA") {
		t.Errorf("%d %q", w.Code, w.Header().Values("Set-Cookie"))
	}
}

// A page that is kept is made once and has the token of each visitor.
func TestFormTokenOfKeptPages(t *testing.T) {
	h := web.Handler(web.Site(blogSite(t)), web.Pages(formApp()))
	a, b := secureVisitor(h), secureVisitor(h)
	calls := regexp.MustCompile(`calls \d+`)
	wa := a.get("/kept")
	formCalls.Add(1)
	wb := b.get("/kept")
	if one, two := calls.FindString(wa.Body.String()), calls.FindString(wb.Body.String()); one != two || one == "" {
		t.Fatalf("the page is not kept: %q and %q", one, two)
	}
	key, tokenA := field(t, wa)
	_, tokenB := field(t, wb)
	if tokenA == tokenB || a.cookies == b.cookies || a.cookies == "" || b.cookies == "" {
		t.Errorf("two visitors have the same: %s %s, %s %s", tokenA, tokenB, a.cookies, b.cookies)
	}
	for _, w := range []*httptest.ResponseRecorder{wa, wb} {
		if c := w.Header().Get("Cache-Control"); c != "private, no-cache" {
			t.Errorf("Cache-Control: %s", c)
		}
	}
	const secret = "typed-by-a"
	if w := a.post("/kept", formBody(key, tokenB, secret)); w.Code != 403 {
		t.Errorf("the token of another: %d", w.Code)
	}
	if s := b.get("/kept").Body.String(); strings.Contains(s, secret) || strings.Contains(s, tokenA) || calls.FindString(s) != calls.FindString(wa.Body.String()) {
		t.Errorf("the page of the next visitor is\n%s", brief(s))
	}
	if w := b.post("/kept", formBody(key, tokenB, "")); w.Code != 303 {
		t.Errorf("%d\n%s", w.Code, brief(w.Body.String()))
	}
	// A page without a form is as it was.
	w := secureVisitor(h).get("/nowhere")
	if hd := w.Header(); hd.Get("Cache-Control") != "no-cache" || hd.Get("Set-Cookie") != "" || strings.Contains(strings.Join(hd.Values("Vary"), ","), "Cookie") {
		t.Errorf("a page without a form: %v", hd)
	}
}

// The page that a browser has is good only while its cookie is.
func TestFormTokenNotModified(t *testing.T) {
	site := blogSite(t)
	h := web.Handler(web.Site(site), web.Pages(formApp()))
	for _, path := range []string{"/", "/kept"} {
		v := secureVisitor(h)
		tag := v.get(path).Header().Get("ETag")
		if tag == "" || v.get(path).Header().Get("ETag") != tag {
			t.Fatalf("%s: the ETag %q does not stay", path, tag)
		}
		if w := v.get(path, "If-None-Match", tag); w.Code != 304 || w.Header().Get("Set-Cookie") != "" || w.Body.Len() > 0 {
			t.Errorf("%s: %d %v", path, w.Code, w.Header())
		}
		if w := v.get(path, "If-None-Match", tag, "Cookie", ""); w.Code != 200 || w.Header().Get("Set-Cookie") == "" {
			t.Errorf("%s, without the cookie: %d %v", path, w.Code, w.Header())
		}
		if w := v.get(path, "If-None-Match", tag, "Cookie", "__Host-"+formVisitor); w.Code != 200 {
			t.Errorf("%s, with another cookie: %d", path, w.Code)
		}
	}
	// Of another copy of the server.
	v := secureVisitor(h)
	tag := v.get("/").Header().Get("ETag")
	v.h = web.Handler(web.Site(site), web.Pages(formApp()))
	if w := v.get("/", "If-None-Match", tag); w.Code != 304 {
		t.Errorf("another server: %d", w.Code)
	}
}
