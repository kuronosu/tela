//go:build !js

package web

import (
	"context"
	"crypto/tls"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"github.com/kuronosu/tela/internal/testutil/chromium"
)

// staying counts the handlers of a Stream that says one thing and waits.
var staying atomic.Int32

func init() {
	Stream[None, int]("leavetest.stay").Handle(func(ctx context.Context, _ None, send func(int) error) error {
		staying.Add(1)
		defer staying.Add(-1)
		if err := send(1); err != nil {
			return err
		}
		<-ctx.Done()
		return ctx.Err()
	})
}

// A program in a page of a real browser: its WebSocket, its cookies, its policy.
func TestSocketInChromium(t *testing.T) {
	if os.Getenv("TELA_CHROMIUM") != "1" {
		t.Skip("set TELA_CHROMIUM=1 to run it in Chromium")
	}
	bin := filepath.Join(t.TempDir(), "app.wasm")
	run := func(args ...string) string {
		cmd := exec.Command("go", args...)
		cmd.Env = append(os.Environ(), "GOOS=js", "GOARCH=wasm", "CGO_ENABLED=0", "GOFLAGS=")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("go %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	run("build", "-o", bin, "./testdata/browser")
	file := func(path string) *fstest.MapFile {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return &fstest.MapFile{Data: b}
	}
	site := Site(fstest.MapFS{
		"app.wasm":     file(bin),
		"wasm_exec.js": file(filepath.Join(run("env", "GOROOT"), "lib/wasm/wasm_exec.js")),
		"run.js": {Data: []byte(`const go = new Go(); go.argv = ["app", location.origin + "/", location.hash.slice(1)];
			WebAssembly.instantiateStreaming(fetch("app.wasm"), go.importObject).then(r => go.run(r.instance))`)},
		"index.html": {Data: []byte(`<!DOCTYPE html><title>Sockets</title><script src="wasm_exec.js"></script><script src="run.js"></script>`)},
	})
	log := quietLog(t)
	// A handler that does not receive, and has a client that left, ends sooner.
	before := inboxTime
	inboxTime = 3 * time.Second
	t.Cleanup(func() { inboxTime = before })
	open := func(t *testing.T, url string) (p *chromium.Page, wait func(line string)) {
		p = chromium.Launch(t, chromium.Options{Flags: []string{"--ignore-certificate-errors"}})
		p.Open(url)
		return p, func(line string) {
			t.Helper()
			for end := time.Now().Add(60 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
				if strings.Contains("\n"+strings.Join(p.Console(), "\n")+"\n", "\n"+line) {
					return
				}
			}
			t.Fatalf("no %q in %q, errors %q", line, p.Console(), p.Errors())
		}
	}
	noHandlers := func(t *testing.T) {
		t.Helper()
		for end := time.Now().Add(90 * time.Second); talking.Load() > 0; time.Sleep(10 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatalf("%d handlers go on", talking.Load())
			}
		}
	}

	t.Run("everything, over HTTPS with HTTP/2", func(t *testing.T) {
		s := httptest.NewUnstartedServer(Handler(site))
		s.EnableHTTP2 = true
		s.TLS = &tls.Config{}
		s.StartTLS()
		defer s.Close()
		p, wait := open(t, s.URL+"/#all")
		wait("done: internal error")
		got := strings.Join(p.Console(), "\n")
		for _, want := range []string{
			"socket: 1048512 true\n", "socket too large: true\n", "socket ends: <nil>\n", "socket big: true <nil>\n", "socket end: true\n",
			"socket big ends: <nil>\n", "socket error: no more true\n", "socket refused: true false\n", "socket of nothing: true false\n",
			"socket not read: messages came faster than they were received\n", "socket given up: context deadline exceeded\n", "signed in: Ana\n",
		} {
			if !strings.Contains(got, want) {
				t.Errorf("no %q in\n%s", want, got)
			}
		}
		noHandlers(t)
	})

	t.Run("a server that starts again", func(t *testing.T) {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		addr := l.Addr().String()
		start := func(l net.Listener) (stop func()) {
			ctx, cancel := context.WithCancel(context.Background())
			over := make(chan error, 1)
			go func() { over <- serve(ctx, l, Handler(site)) }()
			return func() {
				cancel()
				if err := <-over; err != nil {
					t.Error(err)
				}
			}
		}
		stop := start(l)
		_, wait := open(t, "http://"+addr+"/#reconnect")
		wait("count: 3")
		begin := time.Now()
		stop()
		if d := time.Since(begin); d > 5*time.Second || talking.Load() > 0 {
			t.Errorf("the server ended after %v with %d handlers", d, talking.Load())
		}
		wait("dropped: the server is restarting")
		if l, err = net.Listen("tcp", addr); err != nil {
			t.Fatal(err)
		}
		stop = start(l)
		defer stop()
		wait("dropped: the server is restarting\ncount: 1\ncount: 2")
	})

	t.Run("a page that goes away while it sends", func(t *testing.T) {
		quick(t, time.Second, 5*time.Second)
		s := httptest.NewServer(Handler(site))
		defer s.Close()
		p, _ := open(t, s.URL+"/#leave")
		p.Wait("performance.now() > 0", time.Second)
		for end := time.Now().Add(30 * time.Second); talking.Load() == 0; time.Sleep(10 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatal("it does not begin")
			}
		}
		time.Sleep(200 * time.Millisecond) // in the middle of it
		// Chromium goes on for a while with a connection that is full both ways.
		p.Open("about:blank")
		noHandlers(t)
	})

	// The browser keeps the page as it is, to go back to it, and answers the
	// server's pings for it.
	t.Run("a page that goes away and comes back", func(t *testing.T) {
		s := httptest.NewServer(Handler(site))
		defer s.Close()
		p, wait := open(t, s.URL+"/#reconnect")
		wait("count: 3")
		p.Open("about:blank")
		for end := time.Now().Add(10 * time.Second); talking.Load() > 0; time.Sleep(10 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatal("the handler goes on without the page")
			}
		}
		var gone any
		p.Eval("history.back()", &gone)
		wait("dropped: the page was left\ncount: 1\ncount: 2")
	})

	t.Run("a page with a stream that goes away and comes back", func(t *testing.T) {
		s := httptest.NewServer(Handler(site))
		defer s.Close()
		p, wait := open(t, s.URL+"/#stream")
		defer s.CloseClientConnections() // Close waits for the stream that came back
		wait("listening: 1")
		p.Open("about:blank")
		for end := time.Now().Add(10 * time.Second); staying.Load() > 0; time.Sleep(10 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatal("the handler goes on without the page")
			}
		}
		var gone any
		p.Eval("history.back()", &gone)
		wait("dropped:\nlistening: 1")
	})

	t.Run("another origin", func(t *testing.T) {
		page := httptest.NewServer(Handler(site, CSP("connect-src", "http://127.0.0.1:*", "ws://127.0.0.1:*")))
		defer page.Close()
		var opened bool
		for _, trusted := range []bool{false, true} {
			var opts []HandlerOption
			if trusted {
				opts = append(opts, TrustOrigins(page.URL))
			}
			real := Handler(opts...)
			other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { real.ServeHTTP(w, r) }))
			defer other.Close()
			p, wait := open(t, page.URL+"/#other@"+strings.TrimPrefix(other.URL, "http://"))
			if trusted {
				wait("done: no more")
			} else {
				wait("done: the server cannot be reached")
			}
			said := strings.Join(p.Console(), "\n")
			if opened = strings.Contains(said, "opened"); opened != trusted || !trusted && !strings.Contains(said, "web.TrustOrigins") {
				t.Errorf("trusted %v: %s", trusted, said)
			}
		}
	})
	if s := log.String(); strings.Contains(s, "panic") {
		t.Error(s)
	}
}
