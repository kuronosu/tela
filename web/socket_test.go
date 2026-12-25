//go:build !js

package web

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/internal/ws"
	"github.com/kuronosu/tela/telatest"
)

type hello struct {
	Do string
	N  int
}

type said struct {
	Text string
	N    int
}

var (
	talk    = Socket[hello, said, said]("sockettest.talk", MaxRequest(1<<20))
	private = Socket[None, said, said]("sockettest.private")
	visitor = Sessions[string]{Name: "sockettest"}
	enter   = Mutation[string, None]("sockettest.enter")
	// talked gets what the handler of a hello "tell" saw at its end.
	talked = make(chan string, 1)
	// talking counts the handlers that run.
	talking atomic.Int32
)

func init() {
	Use("sockettest.private", func(ctx context.Context, _ string, next func(context.Context) error) error {
		who, ok := visitor.Get(ctx)
		if !ok {
			return Unauthorized
		}
		if err := SetCookie(ctx, &http.Cookie{Name: "seen", Value: who, Path: "/"}); err != nil { // with the handshake
			return err
		}
		return next(ctx)
	})
	enter.Handle(func(ctx context.Context, who string) (None, error) { return None{}, visitor.Set(ctx, who) })
	private.Handle(func(ctx context.Context, _ None, c *Conn[said, said]) error {
		who, _ := visitor.Get(ctx)
		return errors.Join(c.Send(said{Text: who}), SetCookie(ctx, &http.Cookie{Name: "late", Value: "x", Path: "/"}))
	})
	talk.Handle(talks)
}

func talks(ctx context.Context, h hello, c *Conn[said, said]) error {
	talking.Add(1)
	defer talking.Add(-1)
	switch h.Do {
	case "echo":
		for {
			m, err := c.Receive()
			if err != nil {
				return err
			}
			if err := c.Send(m); err != nil {
				return err
			}
		}
	case "big":
		return c.Send(said{Text: strings.Repeat("é+=[{", h.N)})
	case "count":
		for i := range h.N {
			if err := c.Send(said{N: i}); err != nil {
				return err
			}
		}
		return nil
	case "fail":
		_ = c.Send(said{N: 1})
		return Errorf(Conflict, "no more")
	case "panic":
		panic("hunter2")
	case "wait":
		if err := c.Send(said{}); err != nil {
			return err
		}
		<-ctx.Done()
		return ctx.Err()
	case "tell": // works on each message for a while, with the ctx
		sum := 0
		for {
			m, err := c.Receive()
			if err != nil {
				talked <- fmt.Sprint(sum, " ", errors.Is(err, io.EOF))
				return err
			}
			select {
			case <-time.After(20 * time.Millisecond):
				sum += m.N
			case <-ctx.Done():
				talked <- fmt.Sprint(sum, " cut")
				return ctx.Err()
			}
		}
	case "send for ever":
		for {
			if err := c.Send(said{Text: strings.Repeat("x", 10_000)}); err != nil {
				return err
			}
		}
	case "deaf":
		<-ctx.Done()
	}
	return nil
}

// everywhere runs f with the function in this program, over HTTP, and as a fake.
func everywhere(t *testing.T, f func(t *testing.T, ctx context.Context)) {
	t.Run("in process", func(t *testing.T) { f(t, t.Context()) })
	t.Run("over HTTP", func(t *testing.T) {
		quick(t, 100*time.Millisecond, silence) // a ping tells a handler that does not receive that its client left
		serverAt(t, Handler())
		f(t, t.Context())
	})
	t.Run("a fake", func(t *testing.T) {
		done := make(chan bool)
		app := telatest.Mount(t, WithFakes(tela.C(func() tela.Node {
			tela.UseGo(func(ctx context.Context) { defer close(done); f(t, ctx) }, tela.Once)
			return h.Div()
		}), talk.Fake(talks)))
		_ = app
		<-done
	})
}

func is(t *testing.T, what string, got, want any) {
	t.Helper()
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("%s: %v, want %v", what, got, want)
	}
}

func quietLog(t *testing.T) *bytes.Buffer {
	var b bytes.Buffer
	before := slog.Default()
	t.Cleanup(func() { slog.SetDefault(before) })
	slog.SetDefault(slog.New(slog.NewTextHandler(&b, nil)))
	return &b
}

// A socket does the same wherever its handler is.
func TestSocket(t *testing.T) {
	quietLog(t)
	everywhere(t, func(t *testing.T, ctx context.Context) {
		// Both ways, in order, from two goroutines at once.
		err := talk(ctx, hello{Do: "echo"}, func(ctx context.Context, c *Conn[said, said]) error {
			const n = 2000
			sent := make(chan error, 1)
			go func() {
				for i := range n {
					if err := c.Send(said{"é <b>", i}); err != nil {
						sent <- err
						return
					}
				}
				sent <- nil
			}()
			for i := range n {
				if m, err := c.Receive(); err != nil || m != (said{"é <b>", i}) {
					return fmt.Errorf("message %d is %v, %w", i, m, err)
				}
			}
			return <-sent
		})
		is(t, "echo", err, nil)

		// A message of the limit goes, and a larger one does not and ends nothing.
		err = talk(ctx, hello{Do: "echo"}, func(ctx context.Context, c *Conn[said, said]) error {
			full := said{Text: strings.Repeat("a", 1<<20-len(`{"Text":"","N":0}`))}
			if err := c.Send(said{Text: full.Text + "a"}); !errors.Is(err, TooLarge) || !strings.Contains(err.Error(), "a message of sockettest.talk is over its limit of 1048576 bytes") {
				t.Errorf("one byte too many: %v", err)
			}
			if err := c.Send(full); err != nil {
				return err
			}
			m, err := c.Receive()
			if m != full {
				t.Errorf("%d bytes came back", len(m.Text))
			}
			return err
		})
		is(t, "1 MB", err, nil)

		// What the server sends has no limit.
		err = talk(ctx, hello{"big", 500_000}, func(ctx context.Context, c *Conn[said, said]) error {
			m, err := c.Receive()
			if m.Text != strings.Repeat("é+=[{", 500_000) {
				t.Errorf("a big one came with %d bytes", len(m.Text))
			}
			return err
		})
		is(t, "3 MB", err, nil)

		// The handler returns: everything comes first, then io.EOF, and Call
		// returns nil whatever way f says it.
		for _, returns := range []func(err error) error{func(err error) error { return err }, func(error) error { return nil }} {
			got := 0
			err = talk(ctx, hello{"count", 1000}, func(ctx context.Context, c *Conn[said, said]) error {
				for {
					m, err := c.Receive()
					if err != nil {
						if err2 := c.Send(said{}); !errors.Is(err, io.EOF) || !errors.Is(err2, io.EOF) || ctx.Err() == nil {
							t.Errorf("at the end: %v, %v, %v", err, err2, ctx.Err())
						}
						return returns(err)
					}
					is(t, "message", m.N, got)
					got++
				}
			})
			if got != 1000 || err != nil {
				t.Errorf("%d messages, %v", got, err)
			}

			// Its error comes as such, after what it sent.
			got = 0
			err = talk(ctx, hello{Do: "fail"}, func(ctx context.Context, c *Conn[said, said]) error {
				for {
					if _, err := c.Receive(); err != nil {
						return returns(err)
					}
					got++
				}
			})
			if got != 1 || !errors.Is(err, Conflict) || err.Error() != "no more" {
				t.Errorf("%d messages, %v", got, err)
			}
		}
		err = talk(ctx, hello{Do: "panic"}, func(ctx context.Context, c *Conn[said, said]) error { <-ctx.Done(); return nil })
		if !errors.Is(err, Internal) || strings.Contains(err.Error(), "hunter2") {
			t.Errorf("a panic: %v", err)
		}

		// The error of f, and f that returns with the handler still there.
		mine := errors.New("mine")
		if err := talk(ctx, hello{Do: "wait"}, func(context.Context, *Conn[said, said]) error { return mine }); err != mine {
			t.Errorf("the error of f: %v", err)
		}
		var kept *Conn[said, said]
		is(t, "f that returns", talk(ctx, hello{Do: "wait"}, func(_ context.Context, c *Conn[said, said]) error { kept = c; return nil }), nil)
		if err := kept.Send(said{}); err == nil {
			t.Error("a socket is used after its function")
		}

		// The caller gives up, whatever f waits for.
		for do, f := range map[string]func(context.Context, *Conn[said, said]) error{
			"wait": func(_ context.Context, c *Conn[said, said]) error {
				for {
					if _, err := c.Receive(); err != nil {
						return err
					}
				}
			},
			"deaf": func(_ context.Context, c *Conn[said, said]) error {
				for {
					if err := c.Send(said{Text: strings.Repeat("x", 1<<19)}); err != nil {
						return err
					}
				}
			},
		} {
			ctx, cancel := context.WithTimeout(ctx, 200*time.Millisecond)
			begin := time.Now()
			if err := talk(ctx, hello{Do: do}, f, Reconnect(nil)); !errors.Is(err, context.DeadlineExceeded) || time.Since(begin) > 5*time.Second {
				t.Errorf("%s: %v after %v", do, err, time.Since(begin))
			}
			cancel()
		}

		// Requests that cannot be.
		if err := talk(ctx, hello{Do: strings.Repeat("x", 4000)}, nothing); !errors.Is(err, TooLarge) {
			t.Errorf("a large request: %v", err)
		}
		none := Socket[int, said, said](fmt.Sprint("sockettest.none", time.Now().UnixNano()))
		if err := none(ctx, 1, nothing); !errors.Is(err, Unimplemented) {
			t.Errorf("without a handler: %v", err)
		}
		// All handlers end, soon after their clients.
		for end := time.Now().Add(20 * time.Second); talking.Load() > 0; time.Sleep(time.Millisecond) {
			if time.Now().After(end) {
				t.Fatalf("%d handlers go on", talking.Load())
			}
		}
	})
}

func nothing(context.Context, *Conn[said, said]) error { return nil }

// What a client sent before it left is received and worked on, with a ctx that
// goes on.
func TestSocketLastMessages(t *testing.T) {
	everywhere(t, func(t *testing.T, ctx context.Context) {
		err := talk(ctx, hello{Do: "tell"}, func(_ context.Context, c *Conn[said, said]) error {
			for i := range 5 {
				if err := c.Send(said{N: i}); err != nil {
					return err
				}
			}
			return nil
		})
		is(t, "Call", err, nil)
		is(t, "the handler", <-talked, "10 true")
	})
}

// Another version of the program: messages that cannot be read.
func TestSocketOtherTypes(t *testing.T) {
	quietLog(t)
	serverAt(t, Handler())
	old := socketFunc[hello, string, string](talk.socket())
	err := old(t.Context(), hello{Do: "echo"}, func(ctx context.Context, c *Conn[string, string]) error {
		_ = c.Send("text")
		<-ctx.Done()
		return nil
	})
	if !errors.Is(err, Invalid) || !strings.Contains(err.Error(), "a message of sockettest.talk cannot be read") {
		t.Errorf("the server's side: %v", err)
	}
	err = old(t.Context(), hello{Do: "wait"}, func(ctx context.Context, c *Conn[string, string]) error {
		_, err := c.Receive()
		if err == nil {
			t.Error("a said is a string")
		}
		return nil
	})
	if !errors.Is(err, Invalid) {
		t.Errorf("the client's side: %v", err)
	}
	// A limit that the client does not know.
	big := &decl{name: talk.Name(), kind: kindSocket, maxRequest: 1 << 30}
	err = socketFunc[hello, said, said](big)(t.Context(), hello{Do: "echo"}, func(ctx context.Context, c *Conn[said, said]) error {
		_ = c.Send(said{Text: strings.Repeat("x", 3<<20)})
		<-ctx.Done()
		return nil
	})
	if !errors.Is(err, TooLarge) || !strings.Contains(err.Error(), "limit of 1048576") {
		t.Errorf("over the server's limit: %v", err)
	}
}

// Who is not let in gets the code, without a run of f; cookies go with the
// opening.
func TestSocketMiddleware(t *testing.T) {
	log := quietLog(t)
	jar, _ := cookiejar.New(nil)
	s := httptest.NewServer(Handler())
	defer s.Close()
	if err := SetServer(s.URL, HTTPClient(&http.Client{Jar: jar, Timeout: 100 * time.Millisecond})); err != nil {
		t.Fatal(err)
	}
	defer SetServer("")
	ran := false
	err := private(t.Context(), None{}, func(context.Context, *Conn[said, said]) error { ran = true; return nil }, Reconnect(nil))
	if e, ok := errors.AsType[*Error](err); !ok || e.Code != Unauthorized || ran {
		t.Errorf("a stranger: %v, ran %v", err, ran)
	}
	if _, err := enter(t.Context(), "Ana"); err != nil {
		t.Fatal(err)
	}
	err = private(t.Context(), None{}, func(_ context.Context, c *Conn[said, said]) error {
		m, err := c.Receive()
		is(t, "who", m.Text, "Ana")
		time.Sleep(200 * time.Millisecond) // more than the Timeout of the http.Client
		if err == nil {
			_, err = c.Receive()
		}
		return err
	})
	if !errors.Is(err, Internal) || !strings.Contains(log.String(), "the answer has begun") {
		t.Errorf("a late cookie: %v, %s", err, log)
	}
	u, _ := url.Parse(s.URL)
	names := []string{}
	for _, c := range jar.Cookies(u) {
		names = append(names, c.Name)
	}
	if !slices.Contains(names, "seen") || slices.Contains(names, "late") {
		t.Errorf("the cookies are %v", names)
	}

	// In process, the same.
	SetServer("")
	if err := private(t.Context(), None{}, nothing); !errors.Is(err, Unauthorized) {
		t.Errorf("in process: %v", err)
	}
	log.Reset()
	app := telatest.Mount(t, tela.C(func() tela.Node {
		text, setText := tela.UseState("")
		tela.UseGo(func(ctx context.Context) {
			_, _ = enter(ctx, "Ana")
			err := private(ctx, None{}, func(ctx context.Context, _ *Conn[said, said]) error { <-ctx.Done(); return nil })
			setText.Set(fmt.Sprint(errors.Is(err, Internal)))
		}, tela.Once)
		return h.P(h.Text(text))
	}))
	app.ExpectText("true")
	if !strings.Contains(log.String(), "the answer has begun") {
		t.Errorf("in process, a late cookie: %s", log)
	}
}

// open sends the request of a WebSocket by hand and returns the status, the
// connection and what follows.
func open(t *testing.T, addr, path string, headers ...string) (*http.Response, net.Conn, *bufio.Reader) {
	t.Helper()
	c, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	hd := http.Header{}
	for k, v := range ws.Headers(ws.NewKey()) {
		hd.Set(k, v)
	}
	host := addr
	for i := 0; i < len(headers); i += 2 {
		if headers[i] == "Host" {
			host = headers[i+1]
		} else {
			hd.Set(headers[i], headers[i+1])
		}
	}
	fmt.Fprintf(c, "GET %s HTTP/1.1\r\nHost: %s\r\n", path, host)
	_ = hd.Write(c)
	fmt.Fprint(c, "\r\n")
	r := bufio.NewReader(c)
	resp, err := http.ReadResponse(r, nil)
	if err != nil {
		t.Fatalf("%s %v: %v", path, headers, err)
	}
	return resp, c, r
}

// Who may open a socket: what may POST, and nobody else.
func TestSocketRefuses(t *testing.T) {
	quietLog(t)
	s := httptest.NewServer(Handler(TrustOrigins("https://app.example.org")))
	defer s.Close()
	addr := s.Listener.Addr().String()
	const echo = "/_tela/fn/sockettest.talk?q=%7B%22Do%22%3A%22echo%22%7D"
	for _, c := range []struct {
		name, path string
		headers    []string
		status     int
		says       string // the error, in the answer or in the first message
	}{
		{"a desktop client", echo, nil, 101, ""},
		{"its own page", echo, []string{"Origin", "http://" + addr}, 101, ""},
		{"its own page, says the browser", echo, []string{"Origin", "http://" + addr, "Sec-Fetch-Site", "same-origin"}, 101, ""},
		{"a trusted page", echo, []string{"Origin", "https://app.example.org"}, 101, ""},
		{"a trusted page of another site", echo, []string{"Origin", "https://app.example.org", "Sec-Fetch-Site", "cross-site"}, 101, ""},

		{"another origin", echo, []string{"Origin", "https://evil.example"}, 403, "forbidden"},
		{"an origin that starts alike", echo, []string{"Origin", "https://app.example.org.evil.example"}, 403, "forbidden"},
		{"a trusted host over http", echo, []string{"Origin", "http://app.example.org"}, 403, "forbidden"},
		{"another port", echo, []string{"Origin", "http://127.0.0.1:1"}, 403, "forbidden"},
		{"an opaque origin", echo, []string{"Origin", "null"}, 403, "forbidden"},
		{"another site", echo, []string{"Origin", "http://" + addr, "Sec-Fetch-Site", "cross-site"}, 403, "forbidden"},
		{"a subdomain", echo, []string{"Origin", "http://a." + addr, "Sec-Fetch-Site", "same-site"}, 403, "forbidden"},
		{"another name of this server", echo, []string{"Host", "evil.example", "Origin", "http://" + addr}, 403, "forbidden"},

		{"another version", echo, []string{"Sec-WebSocket-Version", "8"}, 426, "version"},
		{"a short key", echo, []string{"Sec-WebSocket-Key", "aa"}, 400, "Key"},
		{"no Connection", echo, []string{"Connection", "keep-alive"}, 426, "does not ask"},
		{"a proxy in between", echo, []string{"Upgrade", "", "Connection", "close"}, 426, "nginx"},
		{"a query that is none", "/_tela/fn/sockettest.talk?q=%zz", nil, 400, "cannot be read"},

		{"another function", "/_tela/fn/sockettest.nothing", nil, 101, "unimplemented"},
		{"a stream", "/_tela/fn/streamtest.ticks", nil, 101, "is a web.Stream on this server"},
		{"JSON of another shape", "/_tela/fn/sockettest.talk?q=3", nil, 101, "invalid"},
		{"a large request", "/_tela/fn/sockettest.talk?q=" + strings.Repeat("1", 5000), nil, 101, "too_large"},
		{"a stranger", "/_tela/fn/sockettest.private", nil, 101, "unauthorized"},
	} {
		resp, conn, r := open(t, addr, c.path, c.headers...)
		if resp.StatusCode != c.status {
			t.Errorf("%s: status %d, want %d", c.name, resp.StatusCode, c.status)
			continue
		}
		if resp.Header.Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("%s: headers %v", c.name, resp.Header)
		}
		said := ""
		if resp.StatusCode == 101 {
			w := ws.New(conn, r, ws.Options{Client: true, Limit: 1000})
			b, err := w.Read()
			if err != nil {
				t.Errorf("%s: %v", c.name, err)
			}
			if said = string(b); said == "{}" {
				said = ""
			}
			w.Drop()
		} else {
			b, _ := io.ReadAll(resp.Body)
			said = string(b)
		}
		if (said == "") != (c.says == "") || !strings.Contains(said, c.says) {
			t.Errorf("%s: %q, want %q", c.name, said, c.says)
		}
	}

	// The server of a program under development answers this computer alone.
	local := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hh := Handler().(*handler)
		hh.local = true
		hh.ServeHTTP(w, r)
	}))
	defer local.Close()
	if resp, _, _ := open(t, local.Listener.Addr().String(), echo, "Host", "evil.example", "Origin", "http://evil.example"); resp.StatusCode != 403 {
		t.Errorf("a name that leads to this computer: %d", resp.StatusCode)
	}
}

// Messages that are none of ours, by hand.
func TestSocketHostile(t *testing.T) {
	quietLog(t)
	s := httptest.NewServer(Handler())
	defer s.Close()
	for name, c := range map[string]struct {
		send []byte
		says string
		code int
	}{
		"no array":    {[]byte("\x81\x82\x00\x00\x00\x00{}"), "invalid", ws.Unsupported},
		"not JSON":    {[]byte("\x81\x83\x00\x00\x00\x00[x]"), "invalid", ws.Normal},
		"binary":      {[]byte("\x82\x80\x00\x00\x00\x00"), "invalid", ws.Unsupported},
		"no mask":     {[]byte("\x81\x03[1]"), "invalid", ws.ProtocolError},
		"a long one":  {[]byte("\x81\xff\x00\x00\x00\x00\x40\x00\x00\x00\x00\x00\x00\x00"), "too_large", ws.TooLarge},
		"no UTF-8":    {[]byte("\x81\x85\x00\x00\x00\x00[\"\xff\"]"), "invalid", ws.BadData},
		"a bad close": {[]byte("\x88\x81\x00\x00\x00\x00\x01"), "invalid", ws.ProtocolError},
	} {
		_, conn, r := open(t, s.Listener.Addr().String(), "/_tela/fn/sockettest.talk?q=%7B%22Do%22%3A%22echo%22%7D")
		if _, err := conn.Write(c.send); err != nil {
			t.Fatal(err)
		}
		w := ws.New(conn, r, ws.Options{Client: true, Limit: 1000})
		var got []string
		for {
			b, err := w.Read()
			if err != nil {
				if end, ok := errors.AsType[*ws.Closed](err); !ok || end.Code != c.code {
					t.Errorf("%s: it ends with %v, want the code %d", name, err, c.code)
				}
				break
			}
			got = append(got, string(b))
		}
		w.Drop()
		if len(got) != 2 || got[0] != "{}" || !strings.Contains(got[1], c.says) {
			t.Errorf("%s: %q", name, got)
		}
	}
}

// memNet is a network in memory, for a test in which no time passes. Its
// connections take nothing that is not read.
type memNet struct {
	conns chan net.Conn
	once  sync.Once
	end   chan struct{}
}

func newMemNet() *memNet { return &memNet{conns: make(chan net.Conn), end: make(chan struct{})} }

func (n *memNet) Accept() (net.Conn, error) {
	select {
	case c := <-n.conns:
		return c, nil
	case <-n.end:
		return nil, net.ErrClosed
	}
}
func (n *memNet) Close() error   { n.once.Do(func() { close(n.end) }); return nil }
func (n *memNet) Addr() net.Addr { return &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 1} }
func (n *memNet) dial(context.Context, string, string) (net.Conn, error) {
	a, b := net.Pipe()
	select {
	case n.conns <- b:
		return a, nil
	case <-n.end:
		return nil, errors.New("connection refused")
	}
}

// inBubble runs f with a client of h, both without a clock of their own, and
// checks that nothing goes on after them.
func inBubble(t *testing.T, h http.Handler, f func(t *testing.T, n *memNet)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		n := newMemNet()
		ctx, stop := context.WithCancel(context.Background())
		over := make(chan error)
		go func() { over <- serve(ctx, n, h) }()
		tr := &http.Transport{DialContext: n.dial}
		if err := SetServer("http://test", HTTPClient(&http.Client{Transport: tr})); err != nil {
			t.Fatal(err)
		}
		defer SetServer("")
		f(t, n)
		tr.CloseIdleConnections()
		stop()
		if err := <-over; err != nil {
			t.Error(err)
		}
	})
}

// A quiet socket stays open. One whose client or whose server vanished ends in
// less than a minute, and one whose client takes nothing does not hold a Send.
func TestSocketVanishes(t *testing.T) {
	quietLog(t)
	inBubble(t, Handler(), func(t *testing.T, _ *memNet) {
		err := talk(t.Context(), hello{Do: "echo"}, func(_ context.Context, c *Conn[said, said]) error {
			time.Sleep(24 * time.Hour)
			if err := c.Send(said{N: 1}); err != nil {
				return err
			}
			_, err := c.Receive()
			return err
		})
		is(t, "after a day", err, nil)
	})
	for _, do := range []string{"wait", "echo", "send for ever"} {
		inBubble(t, Handler(), func(t *testing.T, n *memNet) {
			c, _ := n.dial(t.Context(), "", "")
			q := url.QueryEscape(`{"Do":"` + do + `"}`)
			fmt.Fprintf(c, "GET /_tela/fn/sockettest.talk?q=%s HTTP/1.1\r\nHost: test\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Version: 13\r\nSec-WebSocket-Key: %s\r\n\r\n", q, ws.NewKey())
			r := bufio.NewReader(c)
			if resp, err := http.ReadResponse(r, nil); err != nil || resp.StatusCode != 101 {
				t.Fatal(resp, err)
			}
			if b, err := io.ReadAll(io.LimitReader(r, 4)); string(b) != "\x81\x02{}" {
				t.Fatalf("it opens with %q, %v", b, err)
			}
			if do != "send for ever" {
				go io.Copy(io.Discard, r) // it takes, and says nothing
			}
			begin := time.Now()
			synctest.Wait()
			for talking.Load() > 0 {
				time.Sleep(time.Second)
			}
			if d := time.Since(begin); d < 30*time.Second || d > time.Minute {
				t.Errorf("%s: the handler ended after %v", do, d)
			}
			c.Close()
		})
	}
	// A handler that does not receive, with a client that left and is there.
	inBubble(t, Handler(), func(t *testing.T, _ *memNet) {
		begin := time.Now()
		err := talk(t.Context(), hello{Do: "deaf"}, func(_ context.Context, c *Conn[said, said]) error {
			for {
				if err := c.Send(said{Text: strings.Repeat("x", 1000)}); err != nil {
					return err
				}
			}
		})
		if d := time.Since(begin); !errors.Is(err, Unavailable) || !strings.Contains(err.Error(), "faster than they were received") || d > 2*time.Minute {
			t.Errorf("a handler that does not receive: %v after %v", err, d)
		}
	})
	// A server that says nothing: before it opens, and after.
	for _, opens := range []bool{false, true} {
		inBubble(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !opens {
				<-r.Context().Done()
				return
			}
			c, err := ws.Accept(w, r, ws.Options{Limit: 1000})
			if err != nil {
				t.Error(err)
				return
			}
			_ = c.Write([]byte("{}"))
			for err == nil {
				_, err = c.Read()
			}
			c.Drop()
		}), func(t *testing.T, _ *memNet) {
			begin := time.Now()
			err := talk(t.Context(), hello{}, func(ctx context.Context, c *Conn[said, said]) error {
				_, err := c.Receive()
				return err
			})
			if !errors.Is(err, Unavailable) || !strings.Contains(err.Error(), "silent") || time.Since(begin) > time.Minute {
				t.Errorf("a silent server, open %v: %v after %v", opens, err, time.Since(begin))
			}
		})
	}
}

// A server that stops says so, waits for the handlers, and its clients come back
// to the next one.
func TestSocketRestart(t *testing.T) {
	quietLog(t)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	if err := SetServer("http://" + addr); err != nil {
		t.Fatal(err)
	}
	defer SetServer("")
	run := func(l net.Listener) (stop func()) {
		ctx, cancel := context.WithCancel(context.Background())
		over := make(chan error, 1)
		go func() { over <- serve(ctx, l, Handler()) }()
		return func() {
			cancel()
			select {
			case err := <-over:
				if n := talking.Load(); err != nil || n > 0 {
					t.Errorf("the server ended with %v and %d handlers", err, n)
				}
			case <-time.After(10 * time.Second):
				t.Error("the server does not end")
			}
		}
	}
	stop := run(l)
	var dropped []error
	runs := 0
	err = talk(t.Context(), hello{Do: "echo"}, func(ctx context.Context, c *Conn[said, said]) error {
		runs++
		if err := c.Send(said{N: runs}); err != nil {
			return err
		}
		m, err := c.Receive()
		if err != nil || m.N == 2 {
			return err
		}
		stop()
		l, err := net.Listen("tcp", addr)
		if err != nil {
			t.Error(err)
			return err
		}
		stop = run(l)
		_, err = c.Receive()
		return err
	}, Reconnect(func(err error) { dropped = append(dropped, err) }))
	stop()
	if err != nil || runs != 2 || len(dropped) != 1 || !strings.Contains(dropped[0].Error(), "restarting") {
		t.Errorf("%v after %d runs, dropped %v", err, runs, dropped)
	}

	// Nobody is there, and nobody asked to wait.
	if err := talk(t.Context(), hello{Do: "echo"}, nothing); !errors.Is(err, Unavailable) {
		t.Errorf("without a server: %v", err)
	}

	// A gateway answers for a server that is not there yet.
	var asked atomic.Int32
	real := Handler()
	inBubble(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if asked.Add(1) == 1 {
			http.Error(w, "<h1>Gateway Timeout</h1>", http.StatusGatewayTimeout)
			return
		}
		real.ServeHTTP(w, r)
	}), func(t *testing.T, _ *memNet) {
		is(t, "behind a gateway", talk(t.Context(), hello{Do: "echo"}, nothing, Reconnect(nil)), nil)
	})
}

// Many clients that talk, leave and vanish at once leave nothing behind.
func TestSocketMany(t *testing.T) {
	quietLog(t)
	inBubble(t, Handler(), func(t *testing.T, _ *memNet) {
		var all sync.WaitGroup
		for i := range 60 {
			all.Go(func() {
				ctx, cancel := context.WithTimeout(t.Context(), time.Duration(i)*time.Millisecond)
				defer cancel()
				_ = talk(ctx, hello{Do: []string{"echo", "count", "wait", "tell to none", "send for ever"}[i%5], N: i * 10}, func(ctx context.Context, c *Conn[said, said]) error {
					for n := range i {
						if i%5 == 0 {
							go c.Send(said{N: n})
						}
						if _, err := c.Receive(); err != nil {
							return err
						}
					}
					return nil
				}, Reconnect(nil))
			})
		}
		all.Wait()
	})
	is(t, "handlers that run", talking.Load(), 0)
}

// With TLS and HTTP/2 the socket gets a connection of HTTP/1.1.
func TestSocketHTTP2(t *testing.T) {
	var major atomic.Int32
	real := Handler()
	s := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		major.Store(int32(r.ProtoMajor))
		real.ServeHTTP(w, r)
	}))
	s.EnableHTTP2 = true
	s.StartTLS()
	defer s.Close()
	if err := SetServer(s.URL, HTTPClient(s.Client())); err != nil {
		t.Fatal(err)
	}
	defer SetServer("")
	if _, err := collect(t.Context(), tick{Events: 1}, 0); err != nil || major.Load() != 2 {
		t.Errorf("a stream goes over HTTP/%d: %v", major.Load(), err)
	}
	err := talk(t.Context(), hello{Do: "echo"}, func(_ context.Context, c *Conn[said, said]) error {
		_ = c.Send(said{N: 5})
		m, err := c.Receive()
		is(t, "the message", m.N, 5)
		return err
	})
	if err != nil || major.Load() != 1 {
		t.Errorf("a socket goes over HTTP/%d: %v", major.Load(), err)
	}
}

// A proxy that does not pass WebSockets, and one that answers something else.
func TestSocketNotPassed(t *testing.T) {
	quietLog(t)
	real := Handler()
	serverAt(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Header.Del("Upgrade")
		r.Header.Del("Connection")
		real.ServeHTTP(w, r)
	}))
	if err := talk(t.Context(), hello{}, nothing); !errors.Is(err, Unavailable) || !strings.Contains(err.Error(), "a proxy in front of the server has to pass WebSockets") {
		t.Error(err)
	}
	serverAt(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "<h1>Hello") }))
	if err := talk(t.Context(), hello{}, nothing); !errors.Is(err, Unimplemented) || !strings.Contains(err.Error(), "does not serve that URL") {
		t.Error(err)
	}
}

// The WebSocket of node, which is not ours, on the server's framing.
func TestSocketWithNode(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node has a WebSocket to try ours with, and is not installed")
	}
	s := httptest.NewServer(Handler())
	defer s.Close()
	const script = `
const at = process.argv[1], wait = (ws, n) => new Promise(ok => {
  const got = [];
  let part = "";
  ws.onmessage = e => {
    if (e.data === "") return;
    if (e.data[0] == "+") { part += e.data.slice(1); return }
    if (got.push(e.data[0] == "=" ? part + e.data.slice(1) : e.data) == n) ok(got);
    part = "";
  };
  ws.onclose = e => ok([...got, "closed " + e.code + " " + e.wasClean]);
});
const say = v => console.log(JSON.stringify(v));
const open = q => new WebSocket(at + "?q=" + encodeURIComponent(JSON.stringify(q)));
let ws = open({Do: "echo"});
say(await wait(ws, 1));
const texts = ["é \u{1F600}", "a".repeat(125 - 20), "b".repeat(126), "c".repeat(65535), "d".repeat(65536), "é".repeat(500000)];
for (const Text of texts) ws.send(JSON.stringify([{Text, N: 1}]));
console.log("echo", (await wait(ws, texts.length)).every((m, i) => JSON.parse(m)[0].Text === texts[i]));
ws.close(1000, "bye");
say(await wait(ws));
say(await wait(open({Do: "count", N: 2})));
say(await wait(open({Do: "fail"})));
ws = open({Do: "echo"});
await wait(ws, 1);
ws.send(new Uint8Array(3));
say(await wait(ws));
`
	out, err := exec.CommandContext(t.Context(), node, "--input-type=module", "-e", script, "ws"+strings.TrimPrefix(s.URL, "http")+"/_tela/fn/sockettest.talk").CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	is(t, "node", string(out), `["{}"]
echo true
["closed 1000 true"]
["{}","[{\"Text\":\"\",\"N\":0}]","[{\"Text\":\"\",\"N\":1}]","closed 1000 true"]
["{}","[{\"Text\":\"\",\"N\":1}]","{\"error\":{\"code\":\"conflict\",\"message\":\"no more\"}}","closed 1000 true"]
["{\"error\":{\"code\":\"invalid\",\"message\":\"a message of sockettest.talk cannot be read: a binary message\"}}","closed 1003 true"]
`)
}
