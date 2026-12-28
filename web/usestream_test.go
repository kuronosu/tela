//go:build !js

package web_test

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/kuronosu/tela"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/telatest"
	"github.com/kuronosu/tela/web"
)

var _ = web.StreamResult[int]{} == web.StreamResult[int]{}

var watch = web.Stream[string, int]("usestream.watch")

// calls are those of a fake of watch, whose handler does what the test says.
type calls chan *watched

type watched struct {
	t    *testing.T
	req  string
	send func(int) error
	end  chan error      // what the handler returns
	left <-chan struct{} // the listener left
}

func (c calls) fake(t *testing.T) web.Fake {
	return watch.Fake(func(ctx context.Context, req string, send func(int) error) error {
		w := &watched{t, req, send, make(chan error, 1), ctx.Done()}
		c <- w
		select {
		case err := <-w.end:
			return err
		case <-ctx.Done():
			return ctx.Err()
		}
	})
}

// events sends events. When it returns, all but the last are on their way to the
// component: the stream takes one after it passed the one before on.
func (w *watched) events(ns ...int) {
	w.t.Helper()
	for _, n := range ns {
		if err := w.send(n); err != nil {
			w.t.Errorf("event %d: %v", n, err)
		}
	}
}

func showStream(s web.StreamResult[int]) string {
	out := fmt.Sprint("<", s.Last)
	if s.IsConnected {
		out += " connected"
	}
	if s.Err != nil {
		out += " error:" + s.Err.Error()
	}
	return out + ">"
}

func TestUseStream(t *testing.T) {
	t.Parallel()
	c := make(calls, 9)
	var first string
	var got []int
	app := telatest.Mount(t, web.WithFakes(tela.C(func() tela.Node {
		s := web.UseStream(watch, "a", func(n int) { got = append(got, n) })
		if first == "" {
			first = showStream(s)
		}
		return Text(showStream(s))
	}), c.fake(t)))
	if first != "<0>" {
		t.Errorf("the first build is %s", first)
	}
	w := <-c
	app.ExpectText("<0 connected>") // before any event
	app.ExpectIdle()
	w.events(1)
	app.ExpectText("<1 connected>")
	app.ExpectIdle()
	w.events(2, 3)
	app.ExpectText("<3 connected>")
	if !slices.Equal(got, []int{1, 2, 3}) {
		t.Errorf("the function got %v", got)
	}
}

// All that comes between two frames reaches the function, in order, and is one
// build.
func TestUseStreamManyEvents(t *testing.T) {
	t.Parallel()
	c := make(calls, 9)
	var w *watched
	builds, at, got := 0, map[int]int{}, []int(nil)
	app := telatest.Mount(t, web.WithFakes(tela.C(func() tela.Node {
		builds++
		s := web.UseStream(watch, "a", nil, func(n int) { got, at[n] = append(got, n), builds })
		return Div(Text(showStream(s)), Button(OnClick(func() {
			for i := range 101 { // while no frame can run
				w.events(i)
			}
		}), Text("Send")))
	}), c.fake(t)))
	w = <-c
	app.ExpectText("<0 connected>")
	before := builds
	app.Click(telatest.ByRole("button", "Send"))
	app.ExpectText("<100 connected>")
	for i := range 101 {
		if len(got) != 101 || got[i] != i {
			t.Fatalf("the function got %v", got)
		}
	}
	// The last one may come after the frame.
	if at[0] != before || at[99] != before || builds > before+2 {
		t.Errorf("the events came at the builds %v, and there are %d", at, builds)
	}
}

// The clock of these is synctest's.
func TestUseStreamReconnects(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := make(calls, 9)
		app := telatest.Mount(t, web.WithFakes(tela.C(func() tela.Node {
			return Text(showStream(web.UseStream(watch, "a")))
		}), c.fake(t)))
		w := <-c
		w.events(7)
		app.ExpectText("<7 connected>")

		w.end <- web.Unavailable
		app.ExpectText("<7 error:the server cannot be reached; try again>")
		if len(c) != 0 {
			t.Error("it calls again at once")
		}
		w = <-c // some time later
		if w.req != "a" {
			t.Errorf("it asks for %q", w.req)
		}
		app.ExpectText("<7 connected>")
		w.events(8)
		app.ExpectText("<8 connected>")

		// One that was quiet for long is lost for the first time, each time.
		for range 4 {
			time.Sleep(time.Minute)
			w.end <- web.Unavailable
			lost := time.Now()
			w = <-c
			if d := time.Since(lost); d > time.Second {
				t.Errorf("it calls again after %v", d)
			}
		}
	})
}

// What is not a lost connection ends it, and so does the handler that returns.
func TestUseStreamEnds(t *testing.T) {
	for end, want := range map[error]string{
		nil:                                     "<7>",
		web.Unauthorized:                        "<7 error:sign in to continue>",
		web.Errorf(web.Invalid, "no such room"): "<7 error:no such room>",
	} {
		synctest.Test(t, func(t *testing.T) {
			c := make(calls, 9)
			app := telatest.Mount(t, web.WithFakes(tela.C(func() tela.Node {
				_, again := tela.UseState(0)
				s := web.UseStream(watch, "a")
				return Div(Text(showStream(s)), Button(OnClick(func() { again.Update(func(n int) int { return n + 1 }) }), Text("Build")))
			}), c.fake(t)))
			w := <-c
			w.events(7)
			w.end <- end
			app.ExpectText(want)
			app.Click(telatest.ByRole("button", "Build"))
			time.Sleep(time.Hour)
			app.ExpectText(want)
			app.ExpectIdle()
			if len(c) != 0 || len(app.Pending()) != 0 {
				t.Errorf("after %v it calls again: %d calls, pending %v", end, len(c), app.Pending())
			}
		})
	}
}

// Another request forgets the events of the one before, and what that one still
// says is not seen, nor given to the function.
func TestUseStreamRequestChanges(t *testing.T) {
	t.Parallel()
	c := make(calls, 9)
	var a *watched
	var got []int
	var builds []string
	app := telatest.Mount(t, web.WithFakes(tela.C(func() tela.Node {
		room, setRoom := tela.UseState("a")
		s := web.UseStream(watch, room, func(n int) { got = append(got, n) })
		builds = append(builds, room+showStream(s))
		if room == "b" && a != nil {
			a.events(2, 3) // its call goes on until the effects run
			a = nil
		}
		return Div(Text(room+showStream(s)), Button(OnClick(func() { setRoom.Set("b") }), Text("b")))
	}), c.fake(t)))
	w := <-c
	w.events(1)
	app.ExpectText("a<1 connected>")
	a, builds = w, nil
	app.Click(telatest.ByRole("button", "b"))
	b := <-c
	<-w.left
	if b.req != "b" {
		t.Errorf("it asks for %q", b.req)
	}
	b.events(9)
	app.ExpectText("b<9 connected>")
	if builds[0] != "b<0>" || slices.ContainsFunc(builds, func(s string) bool { return s != "b<0>" && s != "b<0 connected>" && s != "b<9 connected>" }) {
		t.Errorf("the builds are %q", builds)
	}
	if !slices.Equal(got, []int{1, 9}) {
		t.Errorf("the function got %v", got)
	}
}

// The function is the latest build's, and it is not called when the component is
// gone, though the call has not heard of it.
func TestUseStreamFunction(t *testing.T) {
	t.Parallel()
	c := make(calls, 9)
	var w *watched
	var got []string
	listener := func() tela.Node {
		n, setN := tela.UseState(0)
		web.UseStream(watch, "a", func(ev int) { got = append(got, fmt.Sprint("build ", n, " event ", ev)) })
		return Button(OnClick(func() { setN.Set(n + 1) }), Textf("n is %d", n))
	}
	app := telatest.Mount(t, web.WithFakes(tela.C(func() tela.Node {
		open, setOpen := tela.UseState(true)
		tela.UseLayoutEffect(func() func() {
			if !open {
				w.events(3, 4)
			}
			return nil
		}, open)
		return Div(If(open, tela.C(listener)), Button(OnClick(func() { setOpen.Set(false) }), Text("Close")))
	}), c.fake(t)))
	w = <-c
	app.Click(telatest.ByRole("button", "n is 0"))
	w.events(1)
	app.WaitFor("the event", func() bool { return len(got) == 1 })
	app.Click(telatest.ByRole("button", "Close")) // and runs what event 3 posted
	<-w.left
	if !slices.Equal(got, []string{"build 1 event 1"}) {
		t.Errorf("the function got %q", got)
	}
}

// Components that listen to the same have a call each.
func TestUseStreamTwice(t *testing.T) {
	t.Parallel()
	c := make(calls, 9)
	one := func() tela.Node { return Div(Text(showStream(web.UseStream(watch, "a")))) }
	app := telatest.Mount(t, web.WithFakes(Div(tela.C(one), tela.C(one)), c.fake(t)))
	first, second := <-c, <-c
	first.events(1)
	second.events(2)
	app.ExpectText("<1 connected>")
	app.ExpectText("<2 connected>")
}

var (
	quiet      = web.Stream[string, int]("usestream.quiet")
	quietCalls atomic.Int32
)

func init() {
	web.Use("usestream.quiet", func(ctx context.Context, _ string, next func(context.Context) error) error {
		return next(ctx)
	})
	quiet.Handle(func(ctx context.Context, do string, send func(int) error) error {
		quietCalls.Add(1)
		switch do {
		case "refuse":
			return web.Unauthorized
		case "cookie":
			if err := web.SetCookie(ctx, &http.Cookie{Name: "a", Value: "b"}); err != nil {
				return web.Errorf(web.Conflict, "too late")
			}
		}
		<-ctx.Done()
		return ctx.Err()
	})
}

// A server says that it let the listener in, whatever its first event waits for,
// so no cookie can go after that.
func TestUseStreamIsConnected(t *testing.T) {
	bothWays(t, func(t *testing.T) {
		for do, want := range map[string]string{"": "<0 connected>", "refuse": "<0 error:sign in to continue>", "cookie": "<0 error:too late>"} {
			app := telatest.MountFunc(t, func() tela.Node { return Text(showStream(web.UseStream(quiet, do))) })
			app.ExpectText(want)
			app.Close()
		}
	})
}

// A server that makes a page does not listen; the program that takes it over
// does.
func TestUseStreamInAPage(t *testing.T) {
	before := quietCalls.Load()
	app := tela.App{Title: "Page", Root: tela.C(func() tela.Node {
		return Text(showStream(web.UseStream(quiet, "")))
	})}
	page := telatest.OpenPage(t, web.Handler(web.Pages(app)), "/")
	page.ExpectText("<0>")
	if len(page.Needs) != 1 || !strings.HasPrefix(page.Needs[0], "web.UseStream") {
		t.Errorf("the page needs %q", page.Needs)
	}
	if n := quietCalls.Load() - before; n != 0 {
		t.Errorf("the server listened %d times", n)
	}
	page.Start(app).ExpectText("<0 connected>")
}

// pipes is a network in memory, on which the clock of synctest runs.
type pipes chan net.Conn

func (p pipes) Accept() (net.Conn, error) {
	if c, ok := <-p; ok {
		return c, nil
	}
	return nil, net.ErrClosed
}
func (p pipes) Close() error   { return nil }
func (p pipes) Addr() net.Addr { return &net.TCPAddr{} }

// The network goes, in the middle of a stream, and comes back, before the server
// behind its gateway does.
func TestUseStreamOverHTTP(t *testing.T) {
	defer web.SetServer("")
	synctest.Test(t, func(t *testing.T) {
		network := make(pipes)
		var starting atomic.Bool
		handler := web.Handler()
		server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if starting.CompareAndSwap(true, false) {
				http.Error(w, "<h1>Gateway Timeout</h1>", http.StatusGatewayTimeout)
				return
			}
			handler.ServeHTTP(w, r)
		})}
		go server.Serve(network)
		var wire net.Conn
		var down atomic.Bool
		transport := &http.Transport{DialContext: func(context.Context, string, string) (net.Conn, error) {
			if down.Load() {
				return nil, errors.New("no network")
			}
			client, end := net.Pipe()
			wire = client
			network <- end
			return client, nil
		}}
		if err := web.SetServer("http://stream.test", web.HTTPClient(&http.Client{Transport: transport, Timeout: 30 * time.Second})); err != nil {
			t.Fatal(err)
		}
		var last error
		app := telatest.MountFunc(t, func() tela.Node {
			s := web.UseStream(quiet, "")
			last = s.Err
			return Textf("connected %v, failed %v", s.IsConnected, s.Err != nil)
		})
		app.ExpectText("connected true, failed false")
		synctest.Wait() // the server says that it let the listener in before the function runs
		calls := quietCalls.Load()
		time.Sleep(time.Minute) // more than the Timeout of the http.Client
		if quietCalls.Load() != calls || last != nil {
			t.Errorf("a quiet stream was lost: %v", last)
		}
		down.Store(true)
		wire.Close()
		app.ExpectText("connected false, failed true")
		if !errors.Is(last, web.Unavailable) {
			t.Errorf("it fails with %v", last)
		}
		starting.Store(true)
		down.Store(false)
		app.ExpectText("connected true, failed false")
		if starting.Load() {
			t.Error("the gateway was not asked")
		}
		app.Close()
		close(network)
		transport.CloseIdleConnections()
		server.Close()
	})
}
