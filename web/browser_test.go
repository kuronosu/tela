//go:build !js

package web_test

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kuronosu/tela/web"
)

// goJS runs the go command for the browser's program.
func goJS(t *testing.T, args ...string) string {
	t.Helper()
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("the go command is not in PATH")
	}
	cmd := exec.Command("go", args...)
	cmd.Env = append(os.Environ(), "GOOS=js", "GOARCH=wasm", "CGO_ENABLED=0", "GOFLAGS=")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return string(out)
}

// The browser's program must stay small: net/http alone is 1.8 MB of it
// compressed, and encoding/json 240 KB. (Packages that this one needs import
// encoding/json for what only a desktop runs, and the linker leaves it out.)
func TestBrowserDependencies(t *testing.T) {
	for dep := range strings.Lines(goJS(t, "list", "-deps", ".")) {
		switch dep = strings.TrimSpace(dep); dep {
		case "net/http", "crypto/tls", "net", "github.com/kuronosu/tela/telatest", "testing":
			t.Errorf("package web brings %s into the browser's program", dep)
		}
	}
	if imports := goJS(t, "list", "-f", "{{.Imports}}", ".", "../internal/wire"); strings.Contains(imports, "encoding/json") {
		t.Errorf("the browser's program encodes with encoding/json: %s", imports)
	}
}

// The client in WebAssembly, with the fetch of node in place of a browser's.
func TestBrowser(t *testing.T) {
	if testing.Short() {
		t.Skip("it builds a WebAssembly program")
	}
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node runs the browser's program, and is not installed")
	}
	bin := filepath.Join(t.TempDir(), "browser.wasm")
	goJS(t, "build", "-o", bin, "./testdata/browser")

	mux := http.NewServeMux()
	mux.Handle("/app/", web.Handler(web.BasePath("/app/")))
	// A proxy that does not pass WebSockets on.
	stripped := web.Handler(web.BasePath("/stripped/"))
	mux.HandleFunc("/stripped/", func(w http.ResponseWriter, r *http.Request) {
		r.Header.Del("Upgrade")
		stripped.ServeHTTP(w, r)
	})
	mux.HandleFunc("/app/echo", func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		fmt.Fprintf(w, "%s %s %s", r.Method, r.Header.Get("X-A"), b)
	})
	s := httptest.NewServer(mux)
	defer s.Close()

	before := left.Load()
	cmd := exec.CommandContext(t.Context(), node, "--stack-size=8192", filepath.Join(strings.TrimSpace(goJS(t, "env", "GOROOT")), "lib/wasm/wasm_exec_node.js"), bin, s.URL+"/app/")
	// wasm_exec.js has 8 KB for the arguments and the environment together.
	cmd.Env = []string{"PATH=" + os.Getenv("PATH")}
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	want := `no page: web: there is no page to take the server's address from; call web.SetServer
query: 7 "é <b> \x00" 2026-01-02T03:04:05.000000006Z [1 2] 7 true <nil>
mutation: 8 <nil>
big: 3145728 <nil>
by POST: <nil>
typed: the request is not valid no map[title:is empty] true
panic: true false
deadline: context deadline exceeded
cancel: context canceled
stream: 501
stream error: after some
left:
socket: 1048512 true
socket too large: true
socket ends: <nil>
socket big: true <nil>
socket end: true
socket big ends: <nil>
socket error: no more true
socket refused: true false
socket of nothing: true false
web: sockettest.talk: the socket ended because this side did not Receive for too long; receive on a goroutine that does nothing slow
socket not read: messages came faster than they were received
socket given up: context deadline exceeded
fetch: true text/plain; charset=utf-8 PUT a hello <nil>
missing: 404 false <nil>
unreachable: true
socket unreachable: true
socket not passed: true the server cannot be reached; try again (the server answers, and the WebSocket to it does not open: a proxy in front of the server has to pass WebSockets on (nginx: proxy_http_version 1.1 and the headers Upgrade and Connection))
another path: true
in the browser: true
in an effect: web: a request to ` + s.URL + `/app/_tela/fn/test.query on the UI thread (a handler, an effect or a build) waits for ever in a browser, which answers when that has returned: use web.UseQuery or web.UseMutation, or call it in a tela.UseGo, a tela.UseAsync or a goroutine
a socket in an effect: web: a call of sockettest.talk on the UI thread (a handler, an effect or a build) waits for ever in a browser, which answers when that has returned: use web.UseQuery or web.UseMutation, or call it in a tela.UseGo, a tela.UseAsync or a goroutine
`
	if string(out) != want {
		t.Errorf("the browser's program printed\n%s\nand not\n%s", out, want)
	}
	for range 200 {
		if left.Load() > before {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Error("the handler of the stream that was left goes on")
}
