//go:build !js

package web

import (
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/kuronosu/tela/internal/testutil/chromium"
)

// The location of package desktop in a real browser, in a page with the headers
// of Handler, which must not forbid it.
func TestLocationInChromium(t *testing.T) {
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
	run("build", "-o", bin, "./testdata/location")
	file := func(path string) *fstest.MapFile {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return &fstest.MapFile{Data: b}
	}
	s := httptest.NewServer(Handler(Site(fstest.MapFS{
		"app.wasm":     file(bin),
		"wasm_exec.js": file(filepath.Join(run("env", "GOROOT"), "lib/wasm/wasm_exec.js")),
		"run.js": {Data: []byte(`window.asked = 0; window.watching = new Set()
			const g = navigator.geolocation
			if (g) {
				const watch = g.watchPosition, clear = g.clearWatch
				Geolocation.prototype.watchPosition = function (...a) { asked++; const id = watch.apply(this, a); watching.add(id); return id }
				Geolocation.prototype.clearWatch = function (id) { watching.delete(id); clear.call(this, id) }
			}
			const go = new Go()
			WebAssembly.instantiateStreaming(fetch("app.wasm"), go.importObject).then(r => go.run(r.instance))`)},
		"index.html": {Data: []byte(`<!DOCTYPE html><title>Location</title><style>html,body{margin:0;height:100%}</style><script src="wasm_exec.js"></script><script src="run.js"></script>`)},
	})))
	defer s.Close()
	port := s.URL[strings.LastIndex(s.URL, ":"):]

	open := func(t *testing.T, url string) (p *chromium.Page, wait func(line string)) {
		p = chromium.Launch(t, chromium.Options{Flags: []string{"--host-resolver-rules=MAP app.test 127.0.0.1"}})
		p.Open(url)
		n := 0 // the lines waited for
		wait = func(line string) {
			t.Helper()
			for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
				for i, l := range p.Console()[n:] {
					if l == line {
						n += i + 1
						return
					}
				}
			}
			t.Fatalf("no %q after line %d of %q, errors %q", line, n, p.Console(), p.Errors())
		}
		wait("on false")
		return p, wait
	}
	setting := func(p *chromium.Page, value string) {
		p.Call("Browser.setPermission", map[string]any{"permission": map[string]any{"name": "geolocation"}, "setting": value, "origin": s.URL}, nil)
	}
	const once, follow = 200, 800 // where to click

	t.Run("allowed", func(t *testing.T) {
		p, wait := open(t, s.URL)
		var asked int
		if p.Eval("asked", &asked); asked != 0 {
			t.Errorf("the page asked %d times before the user did anything", asked)
		}
		setting(p, "granted")
		at := map[string]any{"latitude": 4.711, "longitude": -74.0721, "accuracy": 20}
		p.Call("Emulation.setGeolocationOverride", at, nil)
		p.Click(once, 300)
		wait("once 4.7110 -74.0721 20 altitude 0 false heading 0 false speed 0 false fresh true")
		p.Wait("asked === 1 && watching.size === 0", 5*time.Second)

		p.Click(follow, 300)
		wait("following 4.7110 -74.0721 20 altitude 0 false heading 0 false speed 0 false fresh true")
		at["latitude"], at["altitude"], at["heading"], at["speed"] = -4.5, 0, 90, 1.5
		p.Call("Emulation.setGeolocationOverride", at, nil)
		wait("following -4.5000 -74.0721 20 altitude 0 true heading 90 true speed 1.5 true fresh true")
		p.Call("Emulation.setGeolocationOverride", nil, nil) // no position to be had
		wait("following unavailable")
		p.Call("Emulation.setGeolocationOverride", at, nil)
		wait("following -4.5000 -74.0721 20 altitude 0 true heading 90 true speed 1.5 true fresh true")
		p.Click(follow, 300)
		wait("on false")
		p.Wait("asked === 2 && watching.size === 0", 5*time.Second)
		if es := p.Errors(); len(es) > 0 {
			t.Errorf("the page threw %q", es)
		}
	})
	t.Run("refused", func(t *testing.T) {
		p, wait := open(t, s.URL)
		setting(p, "denied")
		p.Click(once, 300)
		wait("once denied")
		p.Click(follow, 300)
		wait("following denied")
	})
	t.Run("without an answer", func(t *testing.T) {
		p, wait := open(t, s.URL)
		setting(p, "granted")
		p.Eval("Geolocation.prototype.watchPosition = () => { watching.add(7); return 7 }", nil)
		p.Click(once, 300)
		wait("once timeout")
		p.Wait("watching.size === 0", 5*time.Second)
	})
	t.Run("over http", func(t *testing.T) {
		p, wait := open(t, "http://app.test"+port)
		p.Click(once, 300)
		wait("once insecure")
		p.Click(follow, 300)
		wait("following insecure")
	})
}
