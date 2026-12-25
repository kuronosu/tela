package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/testutil/chromium"
	"github.com/kuronosu/tela/web"
)

const soundApp = `package main

import (
	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/audio"
	"github.com/kuronosu/tela/h"
)

func Sound() tela.Node {
	tela.UseMount(func() func() {
		out, err := audio.OpenOutput(audio.StreamOptions{}, func([]float32) {})
		if err != nil {
			panic(err)
		}
		out.Start()
		return func() { out.Close() }
	})
	return h.Div(h.Text("sound"))
}

var App = tela.App{Title: "Sound", Root: tela.C(Sound)}

func main() { tela.Main(App) }
`

// TestBuildWebAudio plays, with TELA_CHROMIUM=1, in the worklet that tela build
// puts beside the program: in a folder of web.Handler, under its policy, at an
// address of the app's own, and without a network.
func TestBuildWebAudio(t *testing.T) {
	skipShort(t)
	if os.Getenv("TELA_CHROMIUM") != "1" {
		t.Skip("set TELA_CHROMIUM=1")
	}
	defer func(f func(string) (string, error)) { findBrotli = f }(findBrotli)
	findBrotli = func(string) (string, error) { return "", exec.ErrNotFound }
	dir := bundleModule(t, map[string]string{"sound/main.go": soundApp})
	t.Chdir(dir)
	var stdout, stderr bytes.Buffer
	if code := run([]string{"build", "-web", "-offline", "./sound"}, &stdout, &stderr); code != 0 {
		t.Fatalf("code %d\n%s", code, stderr.String())
	}
	var down atomic.Bool
	site := web.Handler(web.Site(os.DirFS(filepath.Join(dir, "sound-web"))), web.BasePath("/repo"))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if down.Load() {
			panic(http.ErrAbortHandler)
		}
		site.ServeHTTP(w, r)
	}))
	defer srv.Close()
	p := chromium.Launch(t, chromium.Options{Flags: []string{"--autoplay-policy=no-user-gesture-required"}})
	p.Call("Page.addScriptToEvaluateOnNewDocument", map[string]any{"source": `
		AudioWorkletNode = class extends AudioWorkletNode { constructor(ctx, name, o) { super(ctx, name, o); window.plays = name } }`}, nil)
	for _, path := range []string{"/repo/", "/repo/notes/3"} {
		p.Open(srv.URL + path)
		p.Wait(`window.plays == "tela-output"`, 30*time.Second)
	}
	waitKept(t, p, "the install", func(s string) bool { return strings.HasSuffix(s, "workers=1") && strings.Contains(s, ".wasm") })
	down.Store(true)
	p.Open(srv.URL + "/repo/notes/4")
	p.Wait(`window.plays == "tela-output"`, 30*time.Second)
	if errs := p.Errors(); len(errs) > 0 {
		t.Errorf("errors %q", errs)
	}
}
