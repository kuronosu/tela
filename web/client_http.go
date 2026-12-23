//go:build !js

package web

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"sync"
)

// InBrowser is whether the program runs in a browser (GOOS=js). It is a
// constant, so the branch for the other side is not in the program:
//
//	if web.InBrowser {
//	    ...
//	}
//
// Code that only one side can compile goes in a file with a build constraint
// ("//go:build js" or "//go:build !js").
const InBrowser = false

// HTTPClient makes the requests to the server with c, in a desktop client: with
// the token of an oauth.Session (its Client), a proxy, or a jar that keeps the
// cookies between runs. The default client keeps them until the program ends.
// The jar is not for what a handler asks of the server: see [SetServer].
func HTTPClient(c *http.Client) ServerOption {
	if c == nil {
		panic("web.HTTPClient(nil): pass the *http.Client that makes the requests")
	}
	return func(s *serverConfig) { s.client = c }
}

// serverClient has the cookies of the server; otherClient, for a Fetch
// elsewhere, has none, as fetch does in a browser.
var (
	serverClient = sync.OnceValue(func() *http.Client {
		jar, _ := cookiejar.New(nil) // it never fails
		return &http.Client{Jar: jar}
	})
	otherClient = &http.Client{}
)

func transport(ctx context.Context, r *request) (*response, error) {
	body := r.stream
	if r.body != nil {
		body = bytes.NewReader(r.body)
	}
	req, err := http.NewRequestWithContext(ctx, r.method, r.url, body)
	if err != nil {
		return nil, err
	}
	for k, v := range r.headers {
		req.Header.Set(k, v)
	}
	c := otherClient
	if s := theServer(); s != nil && strings.HasPrefix(r.url, s.base) {
		if c, _ = s.client.(*http.Client); c == nil {
			c = serverClient()
		}
		if answering(ctx) {
			// The jar is the program's, and who asked is one of its visitors.
			own := *c
			own.Jar = nil
			c = &own
		}
	}
	if r.call {
		// A redirect turns a POST into a GET: say where it goes instead.
		direct := *c
		direct.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
		if r.socket {
			direct.Timeout = 0 // it is of a whole request, and this one goes on
		}
		c = &direct
	}
	resp, err := c.Do(req)
	if err != nil {
		if u, ok := errors.AsType[*url.Error](err); ok {
			u.URL, _, _ = strings.Cut(u.URL, "?") // what is asked is not for a log
		}
		return nil, err
	}
	return &response{status: resp.StatusCode, header: resp.Header.Get, body: resp.Body}, nil
}

// notOnUI is of a browser: here a call on the UI thread only makes it wait.
func notOnUI(string) {}

func readAll(r *response) ([]byte, error) { return io.ReadAll(r.body) }

func pageBase() (string, error) { return "", errors.New("web: there is no page") }

// logError and logWarn go to the program's log: slog here, with pairs of a name
// and a value, and the console in a browser.
func logError(msg string, args ...any) { slog.Error(msg, args...) }
func logWarn(msg string, args ...any)  { slog.Warn(msg, args...) }
