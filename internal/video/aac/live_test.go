//go:build !js

package aac

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/testutil/chromium"
)

// TestLiveAAC runs the TestBrowserAAC tests of packages audio and video in a
// Chromium: on a secure page (localhost) and on one that is not. It needs
// TELA_LIVE=1.
//
//	TELA_LIVE=1 CGO_ENABLED=0 go test -count=1 -v -run LiveAAC ./internal/video/aac
func TestLiveAAC(t *testing.T) {
	if os.Getenv("TELA_LIVE") != "1" {
		t.Skip("set TELA_LIVE=1 to run in a Chromium")
	}
	root, err := exec.Command("go", "env", "GOROOT").Output()
	if err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{}
	for name, path := range map[string]string{
		"wasm_exec.js": filepath.Join(strings.TrimSpace(string(root)), "lib", "wasm", "wasm_exec.js"),
		"chirp.m4a":    "testdata/chirp.m4a",
		"chirp.aac":    "testdata/chirp.aac",
		"chirp.flac":   "testdata/chirp.flac",
		"h264-aac.mp4": "testdata/h264-aac.mp4",
	} {
		if files[name], err = os.ReadFile(path); err != nil {
			t.Fatal(err)
		}
	}
	for name, pkg := range map[string]string{"audio.wasm": "../../../audio", "video.wasm": "../../../video"} {
		out := filepath.Join(t.TempDir(), name)
		// With Tela's video decoders, for the picture of a page that is not secure.
		cmd := exec.Command("go", "test", "-c", "-tags=telacodecs", "-o", out, pkg)
		cmd.Env = append(os.Environ(), "GOOS=js", "GOARCH=wasm", "CGO_ENABLED=0")
		if b, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("go test -c: %v\n%s", err, b)
		}
		if files[name], err = os.ReadFile(out); err != nil {
			t.Fatal(err)
		}
	}
	index := `<!doctype html><title>AAC</title><script src="/wasm_exec.js"></script><script>
const go = new Go(); go.argv = ["test", "-test.v", "-test.timeout=2m", "-test.run=^TestBrowserAAC"]
go.exit = code => { window.exitCode = code }
WebAssembly.instantiateStreaming(fetch("/" + location.hash.slice(1)), go.importObject).then(r => go.run(r.instance))
</script>`
	site := strings.Replace(chromium.Serve(t, files, []byte(index)), "127.0.0.1", "localhost", 1)
	insecure := strings.Replace(site, "localhost", "tela.test", 1)
	for _, c := range []struct{ name, url string }{
		{"audio", site + "/#audio.wasm"},
		{"audio insecure", insecure + "/#audio.wasm"},
		{"video", site + "/#video.wasm"},
		{"video insecure", insecure + "/#video.wasm"},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := chromium.Launch(t, chromium.Options{Flags: []string{"--host-resolver-rules=MAP tela.test 127.0.0.1"}})
			p.Open(c.url)
			p.Wait("window.exitCode !== undefined", 2*time.Minute)
			log := strings.Join(p.Console(), "\n")
			t.Log(log)
			var code int
			p.Eval("window.exitCode", &code)
			if code != 0 || !strings.Contains(log, "--- PASS: TestBrowserAAC") {
				t.Errorf("exit code %d, errors %q", code, p.Errors())
			}
		})
	}
}
