//go:build !js

package web

import (
	"context"
	"errors"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"sync"
	"sync/atomic"
)

// exchange is the HTTP side of a call that a handler can reach.
type exchange struct {
	r *http.Request
	// secure: the browser takes a cookie that is only for https.
	secure bool

	mu sync.Mutex
	// put sends a cookie to the caller; it fails when the answer has begun.
	put func(*http.Cookie) error
	// set are the cookies that the call set, which its request does not have.
	set []*http.Cookie
	// read is what was asked first of who calls, nil for nothing: the answer
	// is then for them (Pages).
	read atomic.Pointer[string]
}

func (x *exchange) watch(what string) {
	if x.read.Load() == nil {
		x.read.CompareAndSwap(nil, &what)
	}
}

type exchangeKey struct{}

func withExchange(ctx context.Context, x *exchange) context.Context {
	return context.WithValue(ctx, exchangeKey{}, x)
}

// answering reports whether ctx is that of a handler, or of a page that a server
// makes: what goes wrong is then for this program's log.
func answering(ctx context.Context) bool {
	_, ok := ctx.Value(exchangeKey{}).(*exchange)
	return ok
}

func exchangeOf(ctx context.Context, who string) *exchange {
	x, ok := ctx.Value(exchangeKey{}).(*exchange)
	if !ok {
		panic(who + ": this is not the context of a call; pass the ctx that the handler got, or one made from it")
	}
	return x
}

// Request returns the HTTP request of the call that ctx is the context of, for
// its headers, its cookies and its address; the body was read already. A call
// in process has a request too, with the cookies that the functions of the app
// set before (see [SetCookie]) and no headers. It is for server files: the
// browser's program does not have it.
//
// For a page that the server makes ([Pages]) it is the request of the page.
func Request(ctx context.Context) *http.Request {
	x := exchangeOf(ctx, "web.Request")
	x.watch("the request (web.Request)")
	return x.r
}

// SetCookie sends a cookie with the answer of the call that ctx is the context
// of. In process the app keeps it, until it ends, and gives it to the calls that
// follow, as a browser would. It fails in a [Stream] that sent something
// already, and in the handler of a [Socket]: do it in a middleware, or in a
// function of its own. For who is signed in, use [Sessions].
func SetCookie(ctx context.Context, c *http.Cookie) error {
	x := exchangeOf(ctx, "web.SetCookie")
	if err := c.Valid(); err != nil {
		return err
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	if err := x.put(c); err != nil {
		return err
	}
	x.set = append(x.set, c)
	return nil
}

// cookie returns the value of a cookie, as this call left it.
func (x *exchange) cookie(name string) (string, bool) {
	x.watch("the cookie " + name)
	x.mu.Lock()
	defer x.mu.Unlock()
	for i := len(x.set) - 1; i >= 0; i-- {
		if c := x.set[i]; c.Name == name {
			return c.Value, c.MaxAge >= 0
		}
	}
	c, err := x.r.Cookie(name)
	if err != nil {
		return "", false
	}
	return c.Value, true
}

var errBegun = errors.New("web: the answer has begun, and a cookie goes before it; set it before the stream sends anything, or for a socket in a middleware (web.Use) or another function")

// localURL is where a call in process seems to go: no server has this name.
var localURL = &url.URL{Scheme: "https", Host: "app.localhost", Path: "/"}

// localContext gives a handler that runs in process the request it would have on
// a server, with the cookies of the app, or of ctx (Sessions.SignedIn). A
// handler that calls another function shares its own request with it.
func (d *decl) localContext(ctx context.Context, app *appState) context.Context {
	if _, ok := ctx.Value(exchangeKey{}).(*exchange); ok {
		return ctx
	}
	jar, ok := ctx.Value(jarKey{}).(http.CookieJar)
	switch {
	case ok:
	case app != nil:
		app.mu.Lock()
		if app.local == nil {
			app.local, _ = cookiejar.New(nil)
		}
		jar = app.local.(http.CookieJar)
		app.mu.Unlock()
	default:
		jar, _ = cookiejar.New(nil) // nobody to keep them for
	}
	return localRequest(ctx, d.name, jar)
}

// jarKey is of a context with cookies of its own (Sessions.SignedIn).
type jarKey struct{}

// localRequest returns ctx with the request of a call in process to name, which
// takes its cookies from jar and leaves them there.
func localRequest(ctx context.Context, name string, jar http.CookieJar) context.Context {
	u := *localURL
	u.Path += funcPath + name
	r := (&http.Request{
		Method: "POST", URL: &u, Host: u.Host, RequestURI: u.Path, Proto: "HTTP/1.1", ProtoMajor: 1, ProtoMinor: 1,
		Header: http.Header{}, Body: http.NoBody, RemoteAddr: "127.0.0.1:0",
	}).WithContext(ctx)
	for _, c := range jar.Cookies(&u) {
		r.AddCookie(c)
	}
	return withExchange(ctx, &exchange{r: r, secure: true, put: func(c *http.Cookie) error {
		jar.SetCookies(&u, []*http.Cookie{c})
		return nil
	}})
}

// begin says that the answer began: no cookie can go with it any more.
func (x *exchange) begin() {
	x.mu.Lock()
	x.put = func(*http.Cookie) error { return errBegun }
	x.mu.Unlock()
}

// localSocketContext is localContext for a Socket, whose answer begins when
// begin is called, as on a server.
func (d *decl) localSocketContext(ctx context.Context, app *appState) (_ context.Context, begin func()) {
	in := d.localContext(ctx, app)
	if x, _ := in.Value(exchangeKey{}).(*exchange); x != nil && ctx.Value(exchangeKey{}) == nil {
		return in, x.begin
	}
	return in, func() {} // the answer is of the handler that calls
}
