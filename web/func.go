package web

import (
	"context"
	"fmt"
	"iter"
	"maps"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/kuronosu/tela/internal/core"
	"github.com/kuronosu/tela/internal/wire"
)

// None is the request of a function that takes nothing, or the result of one
// that returns nothing: ListNotes(ctx, web.None{}).
type None = struct{}

// kind is what a function does.
type kind uint8

const (
	kindQuery kind = iota
	kindMutation
	kindStream
	kindSocket
)

func (k kind) String() string { return [...]string{"Query", "Mutation", "Stream", "Socket"}[k] }

// lasts: a call goes on for as long as its two sides want.
func (k kind) lasts() bool { return k >= kindStream }

// decl is a declared function without its types: everything but the ends of a
// call works on the encoded values, so that a program holds one copy of it, and
// a call in process goes through what a call over HTTP does.
type decl struct {
	name       string
	kind       kind
	timeout    time.Duration
	maxRequest int64
	maxAge     time.Duration
	req        reflect.Type
	handler    atomic.Pointer[runner]
}

// runner serves one encoded request. A stream gives its events to l, a socket
// talks through it, and both return nil.
type runner func(ctx context.Context, req []byte, l link) ([]byte, error)

// link is the way to the caller while a runner runs; empty for a function that
// only answers.
type link struct {
	files  []core.FormField         // of the form that calls, which the request does not have
	send   func(event []byte) error // of a stream
	socket *socket                  // the server's side of one
	// open, of both, is called before the handler: the middleware let the
	// caller in.
	open func() error
}

// registry has the functions of the program by name.
var registry struct {
	sync.RWMutex
	funcs map[string]*decl
	// code has where the code of the funcs that declare them is: see declOf.
	code map[uintptr]struct{}
}

func lookup(name string) *decl {
	registry.RLock()
	defer registry.RUnlock()
	return registry.funcs[name]
}

// declared returns the functions of the program in the order of their names.
func declared() []*decl {
	registry.RLock()
	defer registry.RUnlock()
	return slices.SortedFunc(maps.Values(registry.funcs), func(a, b *decl) int { return strings.Compare(a.name, b.name) })
}

// FuncOption configures a function where it is declared, for its client and its
// server alike.
type FuncOption func(*decl)

// Timeout limits how long a call takes: the handler's ctx ends then, and the
// caller gets a [TimedOut] error. The default is 30 seconds. A [Stream] and
// a [Socket] have no limit.
func Timeout(d time.Duration) FuncOption { return func(f *decl) { f.timeout = d } }

// MaxRequest limits the size of the encoded request, 1 MB by default. A larger
// one is refused with [TooLarge] before it is read whole. In a [Socket] it is the
// size of each message of the client.
func MaxRequest(bytes int64) FuncOption { return func(f *decl) { f.maxRequest = bytes } }

// MaxAge lets the browser answer a [Query] from its own cache for d after a
// server did, without asking again. By default it asks every time, and a server
// answers that nothing changed with a few bytes (an ETag). It is the user's own
// cache, never one that several users share. A [QueryFunc.Invalidate] and a
// Refetch go to the server regardless, and a page that the same tab loads again
// knows of an Invalidate, a Reset and what a mutation [Invalidates]. It does not
// know of a change that nothing said, and may show an answer of up to d ago.
func MaxAge(d time.Duration) FuncOption {
	return func(f *decl) {
		if f.kind != kindQuery {
			panic(fmt.Sprintf("web.%s(%q): web.MaxAge is for a web.Query; a %s is never answered from a cache", f.kind, f.name, strings.ToLower(f.kind.String())))
		}
		f.maxAge = d
	}
}

// declare registers a function, panicking with the fix when its name or its
// types cannot work.
func declare(k kind, name string, req, resp reflect.Type, opts []FuncOption) *decl {
	who := fmt.Sprintf("web.%s(%q)", k, name)
	if !validName(name) {
		panic(who + ": a name has letters, digits, - and _, in parts separated by dots, such as \"notes.list\"")
	}
	d := &decl{name: name, kind: k, req: req, timeout: 30 * time.Second, maxRequest: 1 << 20}
	for _, o := range opts {
		o(d)
	}
	if core.DevNow() {
		result := "result"
		if k == kindStream {
			result = "event"
		} else if k == kindSocket {
			result = "message of the server"
		}
		if err := wire.Check(req); err != nil {
			panic(who + ": the request cannot cross to a server: " + err.Error())
		}
		if err := wire.Check(resp); err != nil {
			panic(who + ": the " + result + " cannot cross to a client: " + err.Error())
		}
	}
	registry.Lock()
	defer registry.Unlock()
	if registry.funcs[name] != nil {
		panic(who + ": another function has this name; a name is what a client and a server know a function by, so give each its own")
	}
	if registry.funcs == nil {
		registry.funcs = map[string]*decl{}
	}
	registry.funcs[name] = d
	return d
}

// A declared function is a plain func to its callers, so what it is can only be
// asked of itself: the func that Query makes, called with a *whose, puts its
// decl there and does nothing else.
type whose struct {
	context.Context // nil
	d               *decl
}

// tells answers a *whose; false for the ctx of a call.
func (d *decl) tells(ctx context.Context) bool {
	w, ok := ctx.(*whose)
	if ok {
		w.d = d
	}
	return ok
}

// declares notes that f is a func of this package, which answers a *whose.
func declares[F any](f F) F {
	registry.Lock()
	defer registry.Unlock()
	if registry.code == nil {
		registry.code = map[uintptr]struct{}{}
	}
	registry.code[reflect.ValueOf(f).Pointer()] = struct{}{}
	return f
}

// declOf returns the function that f is; ask calls f. Go lets any func of the
// same signature pass for a QueryFunc, and that one must not be called: it would
// do its work, with a request that nobody made.
func declOf(k kind, f reflect.Value, ask func(ctx context.Context)) *decl {
	if f.IsNil() {
		panic(fmt.Sprintf("web: a nil function; pass one declared with web.%s", k))
	}
	registry.RLock()
	_, ours := registry.code[f.Pointer()]
	registry.RUnlock()
	if ours {
		var w whose
		if ask(&w); w.d != nil && w.d.kind == k {
			return w.d
		}
	}
	panic(fmt.Sprintf("web: a func that was not declared with web.%s: Go takes any with the same parameters and results, but only a declared one has a name that a client and a server know; pass the variable of the web.%s", k, k))
}

func validName(s string) bool {
	if s == "" || len(s) > 100 || s[0] == '.' || s[len(s)-1] == '.' || strings.Contains(s, "..") {
		return false
	}
	for _, c := range []byte(s) {
		if !('a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || '0' <= c && c <= '9' || c == '.' || c == '-' || c == '_') {
			return false
		}
	}
	return true
}

// handle sets the function's handler.
func (d *decl) handle(r runner) {
	if !d.handler.CompareAndSwap(nil, &r) {
		panic(fmt.Sprintf("web: %s has a handler already; Handle is called once, in an init function of a server file", d.name))
	}
}

// runs makes a runner of a handler.
func runs[Req, Resp any](d *decl, h func(context.Context, Req) (Resp, error)) runner {
	if h == nil {
		panic("web: " + d.name + ": Handle and Fake take the function that answers, a func(ctx context.Context, req Req) (Resp, error)")
	}
	return func(ctx context.Context, body []byte, l link) ([]byte, error) {
		var req Req
		if err := d.decodeRequest(body, &req); err != nil {
			return nil, err
		}
		if err := d.putFiles(l.files, &req); err != nil {
			return nil, err
		}
		resp, err := h(ctx, req)
		if err != nil {
			return nil, err
		}
		return d.encodeResult(&resp)
	}
}

func (d *decl) decodeRequest(body []byte, req any) error {
	if len(body) == 0 {
		return nil // the zero value
	}
	if err := wire.Unmarshal(body, req); err != nil {
		return Errorf(Invalid, "the request of %s cannot be read: %v", d.name, err)
	}
	return nil
}

func (d *decl) encodeResult(resp any) ([]byte, error) {
	if core.DevNow() {
		d.warnLost("result", resp)
	}
	b, err := wire.Marshal(resp)
	if err != nil {
		return nil, fmt.Errorf("the result cannot be sent: %w", err)
	}
	return b, nil
}

// QueryFunc is a function of the server that reads, declared with [Query], and
// called as any other:
//
//	notes, err := ListNotes(ctx, Filter{Folder: "home"})
//
// A call asks and waits for the answer. Where it goes, in this order:
//
//   - to the function's [Fake], in an app that [WithFakes] gave one;
//   - to the server of [SetServer], if the program set one;
//   - to the handler, when the program has it: a desktop app with its own
//     backend, a server that renders a page, a test;
//   - in the browser, to the server that the page came from.
//
// The result is the same in all of them: the values cross as JSON even in
// process, and an error is an [*Error] (or the ctx's own, when it ended).
//
// It waits, so call it on a goroutine: in a tela.UseAsync or a tela.UseGo,
// whose ctx it takes, or in another handler. On the UI thread (OnClick, an
// effect) it freezes a window and ends the program in a browser, which has the
// answer for after that; dev mode panics there. Most screens use [UseQuery].
//
// Only [Query] makes one. Go takes any func with the same parameters and results
// where a QueryFunc is asked for: [UseQuery] and the methods panic with it.
type QueryFunc[Req, Resp any] func(ctx context.Context, req Req) (Resp, error)

// Query declares a function that reads something and changes nothing, so it can
// be asked again and its answer kept: [UseQuery] shows it, a failed connection
// is tried again, and the browser asks for it with GET and an ETag. The name is
// how a client and a server find the same function, in one program or in two of
// different versions; it is part of the URL.
//
// Declare it as a package variable in a file that both the client and the
// server have:
//
//	var ListNotes = web.Query[Filter, []Note]("notes.list")
//
// Filter and Note cross as JSON: their exported fields, with the struct tags of
// encoding/json.
func Query[Req, Resp any](name string, opts ...FuncOption) QueryFunc[Req, Resp] {
	d := declare(kindQuery, name, reflect.TypeFor[Req](), reflect.TypeFor[Resp](), opts)
	return declares(QueryFunc[Req, Resp](func(ctx context.Context, req Req) (resp Resp, err error) {
		if !d.tells(ctx) {
			err = d.call(ctx, &req, &resp, false)
		}
		return resp, err
	}))
}

// Handle gives the function its handler, once, in an init function of a file
// that the browser's program does not have ("//go:build !js"): what it imports,
// a database for one, stays on the server.
//
// h runs on a goroutine of its own. Its ctx ends when the caller gives up or
// the time is over ([Timeout]), and [Request], [SetCookie] and [Sessions] take
// it. Return an [*Error] or a [Code] for what the caller should know; any other
// error, and a panic, is logged and reaches it as an opaque [Internal] one.
func (f QueryFunc[Req, Resp]) Handle(h func(ctx context.Context, req Req) (Resp, error)) {
	d := f.query()
	d.handle(runs(d, h))
}

// Fake returns an answer to the function for [WithFakes].
func (f QueryFunc[Req, Resp]) Fake(h func(ctx context.Context, req Req) (Resp, error)) Fake {
	d := f.query()
	return Fake{d.name, runs(d, h)}
}

// Invalidate says that the answers the app holds are out of date: what
// [UseQuery] shows is asked for again now, and the rest when it is next shown.
// It is what [Invalidates] does after a mutation; call it when the news comes
// another way, such as an event of a [Stream]. It is safe from any goroutine of
// the app.
func (f QueryFunc[Req, Resp]) Invalidate() {
	d := f.query()
	if o, ok := core.RunningOwner(); ok {
		o.Post(func() { cacheOf(o).invalidate(d.name) })
	}
}

// Name returns the name the function was declared with.
func (f QueryFunc[Req, Resp]) Name() string { return f.query().name }

func (f QueryFunc[Req, Resp]) query() *decl {
	return declOf(kindQuery, reflect.ValueOf(f), func(ctx context.Context) {
		var req Req
		_, _ = f(ctx, req)
	})
}

// AnyQuery is a [QueryFunc] of any types.
type AnyQuery interface {
	Name() string
	query() *decl
}

// MutationFunc is a function of the server that changes something, declared
// with [Mutation], and called as a [QueryFunc]: AddNote(ctx, NewNote{Title: "Milk"}).
// A component uses [UseMutation], which also says that it is pending and updates
// what [UseQuery] shows.
type MutationFunc[Req, Resp any] func(ctx context.Context, req Req) (Resp, error)

// Mutation declares a function that changes something. It goes by POST and is
// never sent twice: when the connection fails in the middle, the caller gets an
// [Unavailable] error and decides, since the server may have done it.
//
//	var AddNote = web.Mutation[NewNote, Note]("notes.add")
func Mutation[Req, Resp any](name string, opts ...FuncOption) MutationFunc[Req, Resp] {
	d := declare(kindMutation, name, reflect.TypeFor[Req](), reflect.TypeFor[Resp](), opts)
	return declares(MutationFunc[Req, Resp](func(ctx context.Context, req Req) (resp Resp, err error) {
		if !d.tells(ctx) {
			err = d.call(ctx, &req, &resp, false)
		}
		return resp, err
	}))
}

func (f MutationFunc[Req, Resp]) mutation() *decl {
	return declOf(kindMutation, reflect.ValueOf(f), func(ctx context.Context) {
		var req Req
		_, _ = f(ctx, req)
	})
}

// Handle gives the function its handler: see [QueryFunc.Handle].
func (f MutationFunc[Req, Resp]) Handle(h func(ctx context.Context, req Req) (Resp, error)) {
	d := f.mutation()
	d.handle(runs(d, h))
}

// Fake returns an answer to the function for [WithFakes].
func (f MutationFunc[Req, Resp]) Fake(h func(ctx context.Context, req Req) (Resp, error)) Fake {
	d := f.mutation()
	return Fake{d.name, runs(d, h)}
}

// Name returns the name the function was declared with.
func (f MutationFunc[Req, Resp]) Name() string { return f.mutation().name }

// StreamFunc is a function of the server that sends events for as long as
// someone listens, declared with [Stream].
//
// A component listens with [UseStream]. Anywhere else, a call listens, on a
// goroutine:
//
//	for p, err := range Prices(ctx, symbol, web.Reconnect(nil)) {
//	    if err != nil {
//	        return err
//	    }
//	    fmt.Println(p)
//	}
//
// The loop ends when the handler returns, when ctx is done, and after an error,
// which is the last thing it gets; leaving the loop tells the server.
//
// Where it goes is what [QueryFunc] says.
type StreamFunc[Req, Event any] func(ctx context.Context, req Req, opts ...StreamOption) iter.Seq2[Event, error]

// Stream declares a function that sends events: what others write, the progress
// of a job, the words of an answer as they come. [UseStream] shows it.
//
//	var Prices = web.Stream[Symbol, Price]("prices.watch")
func Stream[Req, Event any](name string, opts ...FuncOption) StreamFunc[Req, Event] {
	d := declare(kindStream, name, reflect.TypeFor[Req](), reflect.TypeFor[Event](), opts)
	return declares(StreamFunc[Req, Event](func(ctx context.Context, req Req, opts ...StreamOption) iter.Seq2[Event, error] {
		if d.tells(ctx) {
			return nil
		}
		return func(yield func(Event, error) bool) {
			err := d.listen(ctx, &req, opts, func(raw []byte) error {
				var ev Event
				if err := wire.Unmarshal(raw, &ev); err != nil {
					return fmt.Errorf("web: %s: an event cannot be read: %w", d.name, err)
				}
				if !yield(ev, nil) {
					return errLeft
				}
				return nil
			})
			if err != nil {
				var zero Event
				yield(zero, err)
			}
		}
	}))
}

func (f StreamFunc[Req, Event]) stream() *decl {
	return declOf(kindStream, reflect.ValueOf(f), func(ctx context.Context) {
		var req Req
		f(ctx, req)
	})
}

// Handle gives the function its handler, where [QueryFunc.Handle] says. h calls
// send for each event and returns when there are no more, or when send fails or
// ctx ends: the listener left. send is safe from several goroutines.
//
// The middleware of [Use] runs before the answer begins, and h after, so that the
// listener knows that it is connected before the first event: a cookie is set in a
// middleware, and an error of h goes in an answer with the status 200.
func (f StreamFunc[Req, Event]) Handle(h func(ctx context.Context, req Req, send func(Event) error) error) {
	d := f.stream()
	d.handle(streams(d, h))
}

// Fake returns the events of the function for [WithFakes].
func (f StreamFunc[Req, Event]) Fake(h func(ctx context.Context, req Req, send func(Event) error) error) Fake {
	d := f.stream()
	return Fake{d.name, streams(d, h)}
}

// Name returns the name the function was declared with.
func (f StreamFunc[Req, Event]) Name() string { return f.stream().name }

func streams[Req, Event any](d *decl, h func(context.Context, Req, func(Event) error) error) runner {
	if h == nil {
		panic("web: " + d.name + ": Handle and Fake take the function that sends, a func(ctx context.Context, req Req, send func(Event) error) error")
	}
	return func(ctx context.Context, body []byte, l link) ([]byte, error) {
		var req Req
		if err := d.decodeRequest(body, &req); err != nil {
			return nil, err
		}
		if err := l.open(); err != nil {
			return nil, err
		}
		return nil, h(ctx, req, func(ev Event) error {
			b, err := d.encodeResult(&ev)
			if err != nil {
				return err
			}
			return l.send(b)
		})
	}
}
