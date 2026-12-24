//go:build !js

package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/h"
)

func TestTrustProxies(t *testing.T) {
	app := tela.App{Title: "x", Root: h.P(Head{Canonical: "/p"}, h.Text("hi"))}
	var scheme string
	seen := Handle("/seen", http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { scheme = r.URL.Scheme }))
	trusting := Handler(Pages(app), seen, TrustProxies("127.0.0.1", "10.0.0.0/8"))
	plain := Handler(Pages(app), seen)
	for _, c := range []struct {
		h            http.Handler
		from         string
		proto        []string
		scheme, page string
	}{
		{trusting, "127.0.0.1:5000", []string{"http"}, "http", "http"},
		{trusting, "127.0.0.1:5000", []string{"https"}, "https", "https"},
		{trusting, "[::ffff:10.1.2.3]:5000", []string{"HTTP"}, "http", "http"},
		// The last word is the proxy's: the rest is what the client sent.
		{trusting, "127.0.0.1:5000", []string{"https, http"}, "http", "http"},
		{trusting, "127.0.0.1:5000", []string{"https", "http"}, "http", "http"},
		{trusting, "127.0.0.1:5000", []string{"gopher"}, "http", "https"},
		// Forged: not from a proxy, or no proxies named.
		{trusting, "192.0.2.7:5000", []string{"http"}, "http", "https"},
		{trusting, "192.0.2.7:5000", []string{"https"}, "http", "https"},
		{plain, "127.0.0.1:5000", []string{"http"}, "", "https"},
	} {
		send := func(path string) *httptest.ResponseRecorder {
			r := httptest.NewRequest("GET", path, nil)
			r.URL.Scheme, r.URL.Host = "", ""
			r.RemoteAddr, r.Host = c.from, "shop.example"
			for _, p := range c.proto {
				r.Header.Add("X-Forwarded-Proto", p)
			}
			w := httptest.NewRecorder()
			c.h.ServeHTTP(w, r)
			return w
		}
		scheme = "?"
		send("/seen")
		if scheme != c.scheme {
			t.Errorf("%s %q: the scheme is %q, want %q", c.from, c.proto, scheme, c.scheme)
		}
		if body := send("/").Body.String(); !strings.Contains(body, `href="`+c.page+`://shop.example/p"`) {
			t.Errorf("%s %q: the page's address is not of %s:\n%s", c.from, c.proto, c.page, body)
		}
	}
	defer func() {
		if recover() == nil {
			t.Error("TrustProxies took a name for an address")
		}
	}()
	TrustProxies("localhost")
}
