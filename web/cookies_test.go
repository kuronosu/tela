//go:build !js

package web

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/kuronosu/tela/desktop"
)

// newRun forgets what a run of the program has in memory.
func newRun() {
	clients.Lock()
	defer clients.Unlock()
	clear(clients.m)
}

func TestCookiesBetweenRuns(t *testing.T) {
	t.Setenv(desktop.DirEnv, t.TempDir())
	t.Cleanup(func() { server.Store(nil); newRun() })
	echo := func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "got "+r.Header.Get("Cookie")) }
	// Another port of the same host: a jar of net/http would send it the
	// cookies of the server.
	other := httptest.NewServer(http.HandlerFunc(echo))
	defer other.Close()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/in":
			http.SetCookie(w, &http.Cookie{Name: "s", Value: "secret", Path: "/", MaxAge: 3600, HttpOnly: true})
			http.SetCookie(w, &http.Cookie{Name: "tab", Value: "now", Path: "/"})
		case "/out":
			http.SetCookie(w, &http.Cookie{Name: "s", Path: "/", MaxAge: -1})
		case "/away":
			http.Redirect(w, r, other.URL, http.StatusFound)
		default:
			echo(w, r)
		}
	}))
	defer s.Close()
	get := func(path string) string {
		t.Helper()
		resp, err := Fetch(t.Context(), path)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	run := func(opts ...ServerOption) {
		t.Helper()
		newRun()
		if err := SetServer(s.URL, opts...); err != nil {
			t.Fatal(err)
		}
	}
	files := func() []string {
		dir, err := desktop.DataDir()
		if err != nil {
			t.Fatal(err)
		}
		f, _ := filepath.Glob(filepath.Join(dir, "*cookies*"))
		return f
	}

	run()
	get("/in")
	if got := get("/who"); got != "got s=secret; tab=now" {
		t.Errorf("in the same run: %q", got)
	}
	if got := get("/away"); got != "got " {
		t.Errorf("another origin was given %q", got)
	}
	kept := files()
	if len(kept) != 1 {
		t.Fatalf("files: %v", kept)
	}
	st, err := os.Stat(kept[0])
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && st.Mode().Perm() != 0o600 {
		t.Errorf("mode %v", st.Mode())
	}

	run()
	if got := get("/who"); got != "got s=secret" {
		t.Errorf("in the next run: %q (the cookie without expiry ends with its run)", got)
	}
	get("/out")
	run()
	if got := get("/who"); got != "got " {
		t.Errorf("after signing out: %q", got)
	}
	if f := files(); len(f) != 0 {
		t.Errorf("left: %v", f)
	}

	// An expired one is not sent.
	old := `{"origin":"` + strings.TrimSuffix(s.URL, "/") + `","cookies":[{"name":"s","value":"old","path":"/","expires":"2001-01-01T00:00:00Z"}]}`
	if err := os.WriteFile(kept[0], []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	run()
	if got := get("/who"); got != "got " {
		t.Errorf("expired: %q", got)
	}
	// Nor one of a file of another origin.
	elsewhere := `{"origin":"http://example.com","cookies":[{"name":"s","value":"x","path":"/","expires":"2999-01-01T00:00:00Z"}]}`
	if err := os.WriteFile(kept[0], []byte(elsewhere), 0o600); err != nil {
		t.Fatal(err)
	}
	run()
	if got := get("/who"); got != "got " {
		t.Errorf("of another origin: %q", got)
	}
	if err := os.Remove(kept[0]); err != nil {
		t.Fatal(err)
	}

	run(CookiesInMemory())
	get("/in")
	if f := files(); len(f) != 0 {
		t.Errorf("CookiesInMemory wrote %v", f)
	}
}

var signedInWho = Query[None, string]("cookies.who")
var signedInOut = Mutation[None, None]("cookies.out")

var signedInUsers = Sessions[string]{Keys: []string{strings.Repeat("k", 32)}}
var signedInAdmins = Sessions[int]{Name: "admin", Keys: []string{strings.Repeat("k", 32)}}

func init() {
	signedInWho.Handle(func(ctx context.Context, _ None) (string, error) {
		u, _ := signedInUsers.Get(ctx)
		n, _ := signedInAdmins.Get(ctx)
		return fmt.Sprintf("%q %d", u, n), nil
	})
	signedInOut.Handle(func(ctx context.Context, _ None) (None, error) {
		return None{}, signedInUsers.Clear(ctx)
	})
}

func TestSignedIn(t *testing.T) {
	who := func(ctx context.Context) string {
		t.Helper()
		got, err := signedInWho.Call(ctx, None{})
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	ana := signedInUsers.SignedIn(t.Context(), "ana")
	both := signedInAdmins.SignedIn(ana, 7)
	ben := signedInUsers.SignedIn(t.Context(), "ben")
	for _, c := range []struct {
		ctx  context.Context
		want string
	}{{t.Context(), `"" 0`}, {ana, `"ana" 0`}, {both, `"ana" 7`}, {ben, `"ben" 0`}} {
		if got := who(c.ctx); got != c.want {
			t.Errorf("%s, want %s", got, c.want)
		}
	}
	if _, err := signedInOut.Call(ana, None{}); err != nil {
		t.Fatal(err)
	}
	if got := who(ana); got != `"" 0` {
		t.Errorf("after signing out: %s", got)
	}
}
