package web

import (
	"context"
	"errors"
	"fmt"
	"runtime/debug"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/kuronosu/tela/internal/core"
	"github.com/kuronosu/tela/internal/wire"
)

// errLeft: the loop over a stream was left.
var errLeft = errors.New("web: the listener left")

// call is a whole call of a Query or a Mutation: req and resp are pointers.
// fresh passes over the browser's cache.
func (d *decl) call(ctx context.Context, req, resp any, fresh bool) error {
	body, err := d.encodeRequest(req)
	if err != nil {
		return err
	}
	out, err := d.roundTrip(ctx, body, fresh)
	if err != nil {
		return err
	}
	if err := wire.Unmarshal(out, resp); err != nil {
		return fmt.Errorf("web: %s: the result cannot be read: %w", d.name, err)
	}
	return nil
}

func (d *decl) encodeRequest(req any) ([]byte, error) {
	if core.DevNow() {
		d.warnLost("request", req)
	}
	body, err := wire.Marshal(req)
	if e, ok := errors.AsType[*Error](err); ok {
		return nil, e // a File over the limit
	}
	if err != nil {
		return nil, fmt.Errorf("web: %s: the request cannot be sent: %w", d.name, err)
	}
	return body, nil
}

// roundTrip takes an encoded request to whoever answers it (QueryFunc).
func (d *decl) roundTrip(ctx context.Context, body []byte, fresh bool) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	app := appOf(ctx)
	run, base, err := d.target(app)
	if err != nil {
		return nil, err
	}
	var out []byte
	if run != nil {
		out, err = d.invoke(d.localContext(ctx, app), run, body, link{})
	} else {
		out, err = d.remote(ctx, base, body, fresh)
	}
	if err != nil {
		if e := ctx.Err(); e != nil {
			return nil, e // the caller gave up: not a failure of the function
		}
		return nil, err
	}
	return out, nil
}

// target finds who answers a call: a runner in this program, or a server.
func (d *decl) target(app *appState) (run runner, base string, err error) {
	if r := app.fake(d.name); r != nil {
		return r, "", nil
	}
	if s := theServer(); s != nil {
		return nil, s.base, nil
	}
	if r := d.guarded(); r != nil {
		if d.maxRequest > 0 {
			r = d.limited(r)
		}
		return r, "", nil
	}
	if InBrowser {
		base, err = pageBase()
		return nil, base, err
	}
	return nil, "", Errorf(Unimplemented, "%s has no handler in this program and no server is set: link the file that calls its Handle, call web.SetServer with the server's URL, or, in a test or a preview, give it an answer with web.WithFakes", d.name)
}

// limited refuses in process the request that a server would.
func (d *decl) limited(r runner) runner {
	return func(ctx context.Context, body []byte, l link) ([]byte, error) {
		if int64(len(body)) > d.maxRequest {
			return nil, d.tooLarge()
		}
		return r(ctx, body, l)
	}
}

func (d *decl) tooLarge() *Error {
	return Errorf(TooLarge, "the request of %s is over its limit of %d bytes (web.MaxRequest)", d.name, d.maxRequest)
}

// guarded returns the function's handler inside its middleware, nil when this
// program does not have it. Nothing else reads the handler, so that no way to it
// goes around Use.
func (d *decl) guarded() runner {
	h := d.handler.Load()
	if h == nil {
		return nil
	}
	return d.within(*h)
}

// within returns r inside the middleware of the function.
func (d *decl) within(r runner) runner {
	ms := middlewareOf(d.name)
	if len(ms) == 0 {
		return r
	}
	return func(ctx context.Context, body []byte, l link) (out []byte, err error) {
		called, failed := false, error(nil)
		next := func(ctx context.Context) error {
			called = true
			out, failed = r(ctx, body, l)
			return failed
		}
		for _, m := range ms {
			inner := next
			next = func(ctx context.Context) error { return m(ctx, d.name, inner) }
		}
		if err := next(ctx); err != nil {
			return nil, err
		}
		if !called {
			return nil, errors.New("a middleware of web.Use returned nil without calling next; return an error, such as web.Unauthorized, for what must not go on")
		}
		return out, failed // a middleware that drops the error has no result to give
	}
}

// invoke runs r, a handler or a fake, with the function's time limit, for a call
// in process and for a server alike. Its error is an *Error.
func (d *decl) invoke(ctx context.Context, r runner, body []byte, l link) (out []byte, err error) {
	if d.timeout > 0 && !d.kind.lasts() {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, d.timeout)
		defer cancel()
	}
	defer func() {
		if v := recover(); v != nil {
			out, err = nil, internal(d.name, "panic", fmt.Sprintf("%v\n%s", v, debug.Stack()))
		}
	}()
	out, err = r(ctx, body, l)
	switch {
	case err == nil:
		return out, nil
	case errors.Is(err, errLeft), errors.Is(err, context.Canceled) && ctx.Err() != nil:
		return nil, err // the caller left; nobody gets it
	default:
		return nil, public(d.name, err)
	}
}

// Middleware runs around the handlers that [Use] gives it: it calls next, with
// ctx or one made from it, or returns an error that the caller gets instead.
type Middleware func(ctx context.Context, name string, next func(ctx context.Context) error) error

// middleware is what Use registered.
var middleware struct {
	sync.RWMutex
	uses []use
}

type use struct {
	pattern string
	m       Middleware
}

func (u use) matches(name string) bool {
	prefix, all := strings.CutSuffix(u.pattern, "*")
	return all && strings.HasPrefix(name, prefix) || u.pattern == name
}

// Use runs m around the handlers of the functions that pattern names: "*" is
// every function, "notes.*" those that start with "notes.", and anything else
// one name. Call it in an init function of a server file, beside the handlers.
// The first one registered runs outermost, for a call in process too.
//
// It is the place to ask who is calling, for a whole group, so that a function
// added later is covered as well:
//
//	func init() { web.Use("notes.*", signedIn) }
//
//	func signedIn(ctx context.Context, name string, next func(context.Context) error) error {
//	    user, ok := sessions.Get(ctx)
//	    if !ok {
//	        return web.Unauthorized
//	    }
//	    return next(context.WithValue(ctx, userKey{}, user))
//	}
//
// [Handler] panics when a pattern matches no function.
func Use(pattern string, m Middleware) {
	if m == nil {
		panic("web.Use(" + pattern + ", nil): pass the function that runs around the handlers")
	}
	if name := strings.TrimSuffix(strings.TrimSuffix(pattern, "*"), "."); name != "" && !validName(name) || pattern == "" {
		panic(fmt.Sprintf("web.Use(%q): a pattern is a function's name, a prefix and a star such as \"notes.*\", or \"*\" for all", pattern))
	}
	middleware.Lock()
	defer middleware.Unlock()
	middleware.uses = append(middleware.uses, use{pattern, m})
}

// middlewareOf returns the middleware of a function, innermost first.
func middlewareOf(name string) []Middleware {
	middleware.RLock()
	defer middleware.RUnlock()
	var ms []Middleware
	for i := len(middleware.uses) - 1; i >= 0; i-- {
		if middleware.uses[i].matches(name) {
			ms = append(ms, middleware.uses[i].m)
		}
	}
	return ms
}

// lostWarned has the values warned about already without an app.
var lostWarned sync.Map

// warnLost warns once, in dev mode, of a field that does not cross.
func (d *decl) warnLost(what string, v any) {
	path := wire.Lost(v)
	if path == "" {
		return
	}
	msg := func() string {
		return fmt.Sprintf("web: %s: %s of the %s is not exported and has a value, which does not cross between a client and a server (nor in process, so that both work alike); export it, or tag it `json:\"-\"` if it is not meant to", d.name, path, what)
	}
	if o, ok := core.RunningOwner(); ok {
		o.Warn("web-lost:"+d.name+what, msg)
	} else if _, seen := lostWarned.LoadOrStore(d.name+what, true); !seen {
		logWarn(msg())
	}
}

// StreamOption configures one call of a [StreamFunc] or a [SocketFunc].
type StreamOption func(*streamOptions)

type streamOptions struct {
	reconnect bool
	dropped   func(error)
	// opened, unless nil, is told each time that the server let a Stream's
	// caller in, before the first event, from any goroutine (UseStream).
	opened func()
}

// Reconnect calls the function again, with the same request, when the
// connection to the server is lost, after a second at first and up to 30 later.
// Events sent meanwhile are lost, so it is for a stream whose events, or whose
// first one, say how things are, not only what changed. With a [Socket] the
// function that uses it runs again. dropped, unless nil, is told of each loss.
// [UseStream] does all of it by itself.
func Reconnect(dropped func(err error)) StreamOption {
	return func(o *streamOptions) { o.reconnect, o.dropped = true, dropped }
}

// listen is a whole call of a Stream: event gets each one encoded, and ends it
// with an error, errLeft when the loop was left. It returns the error for the
// loop, nil at the end of the stream or of ctx.
func (d *decl) listen(ctx context.Context, req any, opts []StreamOption, event func([]byte) error) error {
	var o streamOptions
	for _, f := range opts {
		f(&o)
	}
	body, err := d.encodeRequest(req)
	if err != nil {
		return err
	}
	return d.listenTo(ctx, body, o, event)
}

// listenTo is listen with the request encoded.
func (d *decl) listenTo(ctx context.Context, body []byte, o streamOptions, event func([]byte) error) error {
	if o.opened == nil {
		o.opened = func() {}
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	app := appOf(ctx)
	run, base, err := d.target(app)
	if err != nil {
		return err
	}
	wait := backoff{first: time.Second, max: 30 * time.Second}
	for {
		begin := time.Now()
		var let atomic.Bool // the server let it in
		opened := func() { let.Store(true); o.opened() }
		var left error // what event returned, however it comes back
		got := func(b []byte) error {
			wait.reset()
			left = event(b)
			return left
		}
		if run != nil {
			err = d.localStream(ctx, app, run, body, opened, got)
		} else {
			err = d.remoteStream(ctx, base, body, opened, got)
		}
		switch {
		case errors.Is(left, errLeft):
			return nil
		case left != nil:
			return left
		case ctx.Err() != nil || err == nil:
			return nil
		case !o.reconnect || !errors.Is(err, Unavailable):
			return err
		}
		if let.Load() && time.Since(begin) > 10*time.Second {
			wait.reset() // it was a quiet connection, and not one more attempt
		}
		if o.dropped != nil {
			o.dropped(err)
		}
		if !wait.sleep(ctx) {
			return nil
		}
	}
}

// localStream is a call of a Stream in this program: the handler runs on a
// goroutine of its own, as it does on a server, and the loop's body on the
// caller's.
func (d *decl) localStream(ctx context.Context, app *appState, run runner, body []byte, opened func(), got func([]byte) error) error {
	hctx, begin := d.localLastingContext(ctx, app)
	events, ended := make(chan []byte), make(chan error, 1)
	go func() {
		_, err := d.invoke(hctx, run, body, link{open: func() error {
			begin()
			opened()
			return nil
		}, send: func(b []byte) error {
			select {
			case events <- b:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		}})
		ended <- err
	}()
	for {
		select {
		case b := <-events:
			if err := got(b); err != nil {
				return err
			}
		case err := <-ended:
			return err
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}
