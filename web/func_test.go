//go:build !js

package web_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kuronosu/tela"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/telatest"
	"github.com/kuronosu/tela/web"
)

type note struct {
	ID    int               `json:"id"`
	Title string            `json:"title"`
	Tags  []string          `json:"tags,omitempty"`
	When  time.Time         `json:"when"`
	Data  []byte            `json:"data"`
	Extra map[string]*int64 `json:"extra"`
}

type ask struct {
	What string
	N    int
}

// answers is a function whose request says how to answer.
func answers(ctx context.Context, a ask) (note, error) {
	switch a.What {
	case "note":
		n := int64(a.N)
		return note{ID: a.N, Title: "é <b> \x00", When: time.Date(2026, 1, 2, 3, 4, 5, 6, time.UTC), Data: []byte{1, 2}, Extra: map[string]*int64{"n": &n, "nil": nil}}, nil
	case "typed":
		return note{}, &web.Error{Code: web.Invalid, Message: "no", Fields: map[string]string{"title": "is empty"}}
	case "wrapped":
		return note{}, fmt.Errorf("table notes, row 3: %w", web.Errorf(web.Conflict, "it changed"))
	case "code":
		return note{}, web.NotFound
	case "own code":
		return note{}, web.Code("quota_exceeded")
	case "secret":
		return note{}, errors.New("dial tcp 10.0.0.7: password hunter2 refused")
	case "panic":
		panic("hunter2 is nil")
	case "slow":
		<-ctx.Done()
		return note{}, ctx.Err()
	case "slow query":
		<-ctx.Done()
		return note{}, fmt.Errorf("db: %w", ctx.Err())
	case "big":
		return note{Title: strings.Repeat("a", a.N)}, nil
	}
	return note{}, nil
}

var (
	queryAnswers  = web.Query[ask, note]("test.query", web.Timeout(200*time.Millisecond))
	changeAnswers = web.Mutation[ask, note]("test.change", web.Timeout(200*time.Millisecond), web.MaxRequest(1000))
	countTo       = web.Stream[ask, *int]("test.count")
	noHandler     = web.Query[web.None, int]("test.nohandler")
)

// left counts the streams whose handler saw the listener leave.
var left atomic.Int32

func init() {
	queryAnswers.Handle(answers)
	changeAnswers.Handle(answers)
	countTo.Handle(func(ctx context.Context, a ask, send func(*int) error) error {
		if a.What == "refused" {
			return web.Unauthorized
		}
		for i := range a.N {
			if err := send(&i); err != nil {
				left.Add(1)
				return err
			}
		}
		switch a.What {
		case "nil":
			return send(nil)
		case "fails":
			return web.Errorf(web.Conflict, "after some")
		case "secret":
			return errors.New("hunter2")
		case "panic":
			panic("hunter2")
		case "waits":
			<-ctx.Done()
			left.Add(1)
			return ctx.Err()
		}
		return nil
	})
}

var logged struct {
	sync.Mutex
	bytes.Buffer
}

type logWriter struct{}

func (logWriter) Write(p []byte) (int, error) {
	logged.Lock()
	defer logged.Unlock()
	return logged.Write(p)
}

func TestMain(m *testing.M) {
	log.SetOutput(logWriter{})
	slog.SetDefault(slog.New(slog.NewTextHandler(logWriter{}, nil)))
	m.Run()
}

// logs returns what was logged since the last call.
func logs() string {
	logged.Lock()
	defer logged.Unlock()
	s := logged.String()
	logged.Reset()
	return s
}

// bothWays runs a test with the handlers in process and behind HTTP: a program
// must not tell the difference.
func bothWays(t *testing.T, f func(t *testing.T)) {
	t.Run("in process", f)
	t.Run("HTTP", func(t *testing.T) {
		s := httptest.NewServer(web.Handler())
		defer s.Close()
		if err := web.SetServer(s.URL); err != nil {
			t.Fatal(err)
		}
		defer web.SetServer("")
		f(t)
	})
}

func TestCall(t *testing.T) {
	bothWays(t, func(t *testing.T) {
		ctx := t.Context()
		want, _ := answers(ctx, ask{"note", 7})
		for name, call := range map[string]func(context.Context, ask) (note, error){"Query": queryAnswers.Call, "Mutation": changeAnswers.Call} {
			got, err := call(ctx, ask{"note", 7})
			if err != nil || !reflect.DeepEqual(got, want) {
				t.Errorf("%s: %+v, %v", name, got, err)
			}
			// The zero request, and a zero result.
			if got, err := call(ctx, ask{}); err != nil || !reflect.DeepEqual(got, note{}) {
				t.Errorf("%s: %+v, %v", name, got, err)
			}
		}
		// Too long for a URL: a Query goes by POST.
		long := strings.Repeat("ü", 3000)
		if _, err := queryAnswers.Call(ctx, ask{What: long}); err != nil {
			t.Error(err)
		}
		// A result worth compressing.
		if got, err := queryAnswers.Call(ctx, ask{"big", 1 << 20}); err != nil || len(got.Title) != 1<<20 {
			t.Errorf("%d bytes, %v", len(got.Title), err)
		}
	})
}

func TestErrors(t *testing.T) {
	bothWays(t, func(t *testing.T) {
		for _, c := range []struct {
			what    string
			code    web.Code
			message string
		}{
			{"typed", web.Invalid, "no"},
			{"wrapped", web.Conflict, "it changed"},
			{"code", web.NotFound, "not found"},
			{"own code", "quota_exceeded", "quota exceeded"},
			{"secret", web.Internal, ""},
			{"panic", web.Internal, ""},
			{"slow", web.TimedOut, web.TimedOut.Error()},
			{"slow query", web.TimedOut, web.TimedOut.Error()},
		} {
			for name, call := range map[string]func(context.Context, ask) (note, error){"Query": queryAnswers.Call, "Mutation": changeAnswers.Call} {
				logs()
				_, err := call(t.Context(), ask{What: c.what})
				var e *web.Error
				if !errors.As(err, &e) || e.Code != c.code || !errors.Is(err, c.code) || c.message != "" && err.Error() != c.message {
					t.Errorf("%s %s: %#v", name, c.what, err)
					continue
				}
				if c.what == "typed" && e.Fields["title"] != "is empty" {
					t.Errorf("Fields are %v", e.Fields)
				}
				log := logs()
				if c.code == web.Internal {
					ref := strings.TrimSuffix(strings.TrimPrefix(err.Error(), "internal error (reference "), ")")
					if strings.Contains(err.Error(), "hunter2") || len(ref) != 8 {
						t.Errorf("%s says %q", c.what, err)
					}
					if !strings.Contains(log, "hunter2") || !strings.Contains(log, ref) || !strings.Contains(log, "web: test.") {
						t.Errorf("the log of %s is %q", c.what, log)
					}
				} else if strings.Contains(log, "ERROR") {
					t.Errorf("%s is logged: %s", c.what, log)
				}
			}
		}
	})
}

func TestCancel(t *testing.T) {
	bothWays(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		time.AfterFunc(20*time.Millisecond, cancel)
		if _, err := queryAnswers.Call(ctx, ask{What: "slow"}); err != context.Canceled {
			t.Errorf("cancelled: %v", err)
		}
		if _, err := queryAnswers.Call(ctx, ask{}); err != context.Canceled {
			t.Errorf("with a dead context: %v", err)
		}
		ctx, cancel = context.WithTimeout(t.Context(), 20*time.Millisecond)
		defer cancel()
		if _, err := queryAnswers.Call(ctx, ask{What: "slow"}); err != context.DeadlineExceeded {
			t.Errorf("the caller's deadline: %v", err)
		}
	})
}

func TestTooLarge(t *testing.T) {
	bothWays(t, func(t *testing.T) {
		_, err := changeAnswers.Call(t.Context(), ask{What: strings.Repeat("a", 2000)})
		if !errors.Is(err, web.TooLarge) || !strings.Contains(err.Error(), "web.MaxRequest") {
			t.Errorf("%v", err)
		}
	})
}

func TestStream(t *testing.T) {
	bothWays(t, func(t *testing.T) {
		listenTo := func(ctx context.Context, a ask, stop int, got func(n int)) (n int, last *int, err error) {
			for v, e := range countTo.Call(ctx, a) {
				if e != nil {
					return n, last, e
				}
				n++
				last = v
				if got(n); n == stop {
					break
				}
			}
			return n, last, nil
		}
		listen := func(ctx context.Context, a ask, stop int) (n int, last *int, err error) {
			return listenTo(ctx, a, stop, func(int) {})
		}
		ctx := t.Context()
		if n, last, err := listen(ctx, ask{"", 1000}, 0); n != 1000 || *last != 999 || err != nil {
			t.Errorf("%d events, %v", n, err)
		}
		if n, last, err := listen(ctx, ask{"nil", 0}, 0); n != 1 || last != nil || err != nil {
			t.Errorf("a nil event: %d events, %v, %v", n, last, err)
		}
		if n, _, err := listen(ctx, ask{"refused", 3}, 0); n != 0 || !errors.Is(err, web.Unauthorized) {
			t.Errorf("refused: %d events, %v", n, err)
		}
		if n, _, err := listen(ctx, ask{"fails", 3}, 0); n != 3 || !errors.Is(err, web.Conflict) || err.Error() != "after some" {
			t.Errorf("fails: %d events, %v", n, err)
		}
		for _, what := range []string{"secret", "panic"} {
			if n, _, err := listen(ctx, ask{what, 2}, 0); n != 2 || !errors.Is(err, web.Internal) || strings.Contains(err.Error(), "hunter2") {
				t.Errorf("%s: %d events, %v", what, n, err)
			}
		}

		// Leaving the loop, and ending the context, tell the handler.
		leaves := func(what string, f func()) {
			t.Helper()
			before := left.Load()
			f()
			for range 200 {
				if left.Load() > before {
					return
				}
				time.Sleep(5 * time.Millisecond)
			}
			t.Errorf("%s: the handler goes on", what)
		}
		leaves("break", func() {
			if n, _, err := listen(ctx, ask{"waits", 5}, 5); n != 5 || err != nil {
				t.Errorf("break: %d events, %v", n, err)
			}
		})
		leaves("cancel", func() {
			// While the listener waits for a third event: before the first,
			// there may be no handler to tell.
			ctx, cancel := context.WithCancel(ctx)
			defer cancel()
			second := func(n int) {
				if n == 2 {
					go cancel()
				}
			}
			if n, _, err := listenTo(ctx, ask{"waits", 2}, 0, second); n != 2 || err != nil {
				t.Errorf("cancel: %d events, %v", n, err)
			}
		})
	})
}

// A panic in the body of the loop is the caller's, not the handler's.
func TestStreamPanicInTheLoop(t *testing.T) {
	bothWays(t, func(t *testing.T) {
		defer func() {
			if v := recover(); v != "mine" {
				t.Errorf("recovered %v", v)
			}
		}()
		for range countTo.Call(t.Context(), ask{"", 3}) {
			panic("mine")
		}
	})
}

func TestNobodyAnswers(t *testing.T) {
	_, err := noHandler.Call(t.Context(), web.None{})
	if !errors.Is(err, web.Unimplemented) {
		t.Fatal(err)
	}
	for _, s := range []string{"test.nohandler", "Handle", "web.SetServer", "web.WithFakes"} {
		if !strings.Contains(err.Error(), s) {
			t.Errorf("%q does not name %s", err, s)
		}
	}
	for _, err := range noHandlerStream.Call(t.Context(), web.None{}) {
		if !errors.Is(err, web.Unimplemented) {
			t.Error(err)
		}
	}
}

var (
	fetches   = web.Query[string, string]("test.fetches")
	forwards  = web.Query[ask, note]("test.forwards")
	listensTo = web.Query[string, int]("test.listens")
)

func init() {
	fetches.Handle(func(ctx context.Context, u string) (string, error) {
		_, err := web.Fetch(ctx, u)
		return "", err
	})
	forwards.Handle(func(ctx context.Context, a ask) (note, error) { return queryAnswers.Call(ctx, a) })
	listensTo.Handle(func(ctx context.Context, _ string) (int, error) {
		for _, err := range countTo.Call(ctx, ask{}) {
			if err != nil {
				return 0, fmt.Errorf("counting: %w", err)
			}
		}
		return 0, nil
	})
}

// What a handler could not reach is for the log of its server, also in dev mode,
// which these tests run in: the addresses are of a network that its callers do
// not see.
func TestErrorsOfOtherServers(t *testing.T) {
	defer web.SetServer("")
	s := httptest.NewServer(http.NotFoundHandler())
	defer s.Close()
	h := web.Handler()
	page := web.Handler(web.Pages(tela.App{Root: tela.C(func() tela.Node {
		q := web.UseQuery(queryAnswers, ask{What: "secret-id"})
		return Text(fmt.Sprintf("it failed: %v", q.Err))
	})}))
	call := func(name, body string) string {
		return send(h, "POST /_tela/fn/"+name, body, "Content-Type", asJSON).Body.String()
	}
	for _, c := range []struct {
		server string
		log    string
	}{{"http://127.0.0.1:1", "refused"}, {s.URL, "does not serve that URL"}} {
		web.SetServer(c.server)
		for what, answer := range map[string]func() string{
			"a call":   func() string { return call("test.forwards", `{"What":"secret-id"}`) },
			"a stream": func() string { return call("test.listens", `""`) },
			"a fetch":  func() string { return call("test.fetches", `"`+c.server+`/internal?token=secret-id"`) },
			"a page":   func() string { return send(page, "GET /", "").Body.String() },
		} {
			if what == "a fetch" && c.log != "refused" {
				continue // an answer of any status is one
			}
			logs()
			got := answer()
			if !strings.Contains(got, "the server ") {
				t.Errorf("%s says %s", what, got)
			}
			for _, private := range []string{"127.0.0.1", "refused", "does not serve", "internal/", "secret-id"} {
				if strings.Contains(brief(got), private) {
					t.Errorf("%s says %s", what, got)
				}
			}
			if log := logs(); !strings.Contains(log, c.server) || !strings.Contains(log, c.log) || strings.Contains(log, "secret-id") {
				t.Errorf("%s: the log is %s", what, log)
			}
		}
	}
}

var noHandlerStream = web.Stream[web.None, int]("test.nohandlerstream")

func TestFieldsThatDoNotCross(t *testing.T) {
	draftRuns++
	draftNotes := web.Query[draft, draft](fmt.Sprint("test.draft", draftRuns)) // it is said once
	draftNotes.Handle(func(_ context.Context, d draft) (draft, error) { return draft{d.Title + "!", 5}, nil })
	logs()
	got, err := draftNotes.Call(t.Context(), draft{Title: "a", secret: 1})
	if err != nil || got != (draft{Title: "a!"}) {
		t.Errorf("%+v, %v", got, err)
	}
	log := logs()
	for _, s := range []string{"test.draft", "web_test.draft.secret of the request", "web_test.draft.secret of the result", "is not exported"} {
		if !strings.Contains(log, s) {
			t.Errorf("the log does not say %q: %s", s, log)
		}
	}
}

type draft struct {
	Title  string
	secret int
}

var draftRuns int

var queryOnce = web.Query[int, int]("test.once")

func init() { queryOnce.Handle(func(context.Context, int) (int, error) { return 0, nil }) }

func panics(f func()) (msg string) {
	defer func() { msg, _ = recover().(string) }()
	f()
	return ""
}

func TestDeclarationMistakes(t *testing.T) {
	h := func(context.Context, int) (int, error) { return 0, nil }
	once := queryOnce
	for _, c := range []struct {
		f    func()
		want string
	}{
		{func() { web.Query[int, int]("") }, "letters, digits"},
		{func() { web.Query[int, int]("notes/list") }, "separated by dots"},
		{func() { web.Query[int, int]("a..b") }, "separated by dots"},
		{func() { web.Mutation[int, int]("test.query") }, `web.Mutation("test.query"): another function has this name`},
		{func() { web.Query[func(), int]("test.bad1") }, "the request cannot cross to a server: func() is a func"},
		{func() { web.Query[int, struct{ Err error }]("test.bad2") }, "return a *web.Error"},
		{func() { web.Stream[int, chan int]("test.bad3") }, "the event cannot cross"},
		{func() { web.Mutation[int, int]("test.bad4", web.MaxAge(time.Hour)) }, "web.MaxAge is for a web.Query"},
		{func() { once.Handle(h) }, "has a handler already"},
		{func() { noHandler.Handle(nil) }, "take the function that answers"},
		{func() { noHandlerStream.Handle(nil) }, "take the function that sends"},
		{func() { web.Use("*", nil) }, "pass the function"},
		{func() { web.Use("", around("x")) }, "a pattern is"},
		{func() { web.Use("notes/*", around("x")) }, "a pattern is"},
		{func() { web.WithFakes(nil, web.Fake{}) }, "zero web.Fake"},
	} {
		if msg := panics(c.f); !strings.Contains(msg, c.want) {
			t.Errorf("%q does not say %q", msg, c.want)
		}
	}
	if queryAnswers.Name() != "test.query" || changeAnswers.Name() != "test.change" || countTo.Name() != "test.count" {
		t.Error("the names are others")
	}
}

type trailKey struct{}

// around adds its name to a trail in the context.
func around(name string) web.Middleware {
	return func(ctx context.Context, _ string, next func(context.Context) error) error {
		trail, _ := ctx.Value(trailKey{}).(string)
		return next(context.WithValue(ctx, trailKey{}, trail+name))
	}
}

var (
	guardedTrail  = web.Query[string, string]("guarded.trail")
	guardedSecret = web.Mutation[string, string]("guarded.secret")
)

func init() {
	h := func(ctx context.Context, s string) (string, error) {
		trail, _ := ctx.Value(trailKey{}).(string)
		return trail + s, nil
	}
	web.Use("guarded.*", around("1"))
	web.Use("guarded.secret", func(ctx context.Context, name string, next func(context.Context) error) error {
		switch web.Request(ctx).Method {
		case "POST":
		default:
			return errors.New("not a request")
		}
		return web.Errorf(web.Unauthorized, "sign in to call %s", name)
	})
	web.Use("guarded.trail", around("2"))
	web.Use("guarded.forgets", func(context.Context, string, func(context.Context) error) error { return nil })
	guardedTrail.Handle(h)
	guardedSecret.Handle(h)
	guardedForgets.Handle(h)
}

var guardedDrops = web.Query[string, string]("guarded.drops")

func init() {
	web.Use("guarded.drops", func(ctx context.Context, _ string, next func(context.Context) error) error {
		_ = next(ctx)
		return nil
	})
	guardedDrops.Handle(func(context.Context, string) (string, error) { return "", web.NotFound })
}

var guardedForgets = web.Query[string, string]("guarded.forgets")

func TestUse(t *testing.T) {
	bothWays(t, func(t *testing.T) {
		if s, err := guardedTrail.Call(t.Context(), "!"); s != "12!" || err != nil {
			t.Errorf("%q, %v", s, err)
		}
		if _, err := guardedSecret.Call(t.Context(), ""); !errors.Is(err, web.Unauthorized) || err.Error() != "sign in to call guarded.secret" {
			t.Error(err)
		}
		if _, err := guardedDrops.Call(t.Context(), ""); !errors.Is(err, web.NotFound) {
			t.Error(err)
		}
		logs()
		if _, err := guardedForgets.Call(t.Context(), ""); !errors.Is(err, web.Internal) || !strings.Contains(logs(), "without calling next") {
			t.Error(err)
		}
	})
}

// A fake answers in place of the server, middleware included.
func TestUseIsNotAroundAFake(t *testing.T) {
	var got string
	var err error
	app := telatest.Mount(t, web.WithFakes(tela.C(func() tela.Node {
		call := web.UseMutation(guardedSecret)
		return Button(Text("Call"), OnClick(func() { call.Mutate("a", func(s string, e error) { got, err = s, e }) }))
	}), guardedSecret.Fake(func(_ context.Context, s string) (string, error) { return s + " fake", nil })))
	app.Click(telatest.ByRole("button", "Call"))
	if got != "a fake" || err != nil {
		t.Errorf("%q, %v", got, err)
	}
}

func TestSetServer(t *testing.T) {
	defer web.SetServer("")
	for _, u := range []string{"notes.example.com", "/notes", "ftp://x", "https://", "https://a/?q=1", "https://a/#x", "https://user:pw@a/", "::"} {
		if err := web.SetServer(u); err == nil || !strings.Contains(err.Error(), "web.SetServer(") {
			t.Errorf("%s: %v", u, err)
		}
	}

	// Another program answers: say so.
	other := httptest.NewServer(web.Handler(web.BasePath("/app/")))
	defer other.Close()
	call := func() error { _, err := queryAnswers.Call(t.Context(), ask{}); return err }
	web.SetServer(other.URL + "/app") // without the last slash
	if err := call(); err != nil {
		t.Error(err)
	}
	web.SetServer(other.URL + "/other/")
	if err := call(); !errors.Is(err, web.Unimplemented) || !strings.Contains(err.Error(), "web.Handler does not serve that URL") {
		t.Error(err)
	}
	web.SetServer("http://127.0.0.1:1")
	if err := call(); !errors.Is(err, web.Unavailable) || !strings.Contains(err.Error(), "refused") {
		t.Error(err)
	}
}
