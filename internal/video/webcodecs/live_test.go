//go:build !js

package webcodecs

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/testutil/chromium"
)

// TestLiveDecoder runs the tests for a browser of this package, and those of
// package video for H.264, in a Chromium: on a secure page (localhost) and on one that is
// not. It needs TELA_LIVE=1.
//
//	TELA_LIVE=1 CGO_ENABLED=0 go test -count=1 -v -run LiveDecoder ./internal/video/webcodecs
func TestLiveDecoder(t *testing.T) {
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
		"vp8.webm":     "../container/matroska/testdata/vp8.webm",
		"vp9.webm":     "../../../video/testdata/ramp-vp9-opus.webm",
		"av1.mp4":      "../../../video/testdata/ramp-av1-opus.mp4",
		"av1.ivf":      "../container/ivf/testdata/av1.ivf",
		"h264.mp4":     "../../../video/testdata/h264.mp4",
		"turned.mp4":   "../sysdec/testdata/h264-turned.mp4",
	} {
		if files[name], err = os.ReadFile(path); err != nil {
			t.Fatal(err)
		}
	}
	for name, args := range map[string][]string{
		"decoder.wasm": {"-tags=telacodecs", "."}, // with Tela's decoders
		"alone.wasm":   {"."},
		"player.wasm":  {"../../../video"},
	} {
		out := filepath.Join(t.TempDir(), name)
		cmd := exec.Command("go", append([]string{"test", "-c", "-o", out}, args...)...)
		cmd.Env = append(os.Environ(), "GOOS=js", "GOARCH=wasm", "CGO_ENABLED=0")
		if b, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("go test -c: %v\n%s", err, b)
		}
		if files[name], err = os.ReadFile(out); err != nil {
			t.Fatal(err)
		}
	}
	index := `<!doctype html><title>video</title><script src="/wasm_exec.js"></script><script>
const [file, run] = location.hash.slice(1).split("/")
const go = new Go(); go.argv = ["test", "-test.v", "-test.timeout=2m", "-test.run=" + decodeURIComponent(run)]
go.exit = code => { window.exitCode = code }
WebAssembly.instantiateStreaming(fetch("/" + file), go.importObject).then(r => go.run(r.instance))
</script>`
	site := strings.Replace(chromium.Serve(t, files, []byte(index)), "127.0.0.1", "localhost", 1)
	insecure := strings.Replace(site, "localhost", "tela.test", 1)
	for _, c := range []struct{ name, url, pass string }{
		{"decoder", site + "/#decoder.wasm/.", "TestSameFrames"},
		{"player", site + "/#player.wasm/^TestBrowserH264", "TestBrowserH264"},
		{"alone", site + "/#alone.wasm/TestSoftware|NoWebCodecs", "TestSoftware"},
		{"alone insecure", insecure + "/#alone.wasm/NoWebCodecs", "TestNoWebCodecs"},
		{"turned", site + "/#player.wasm/^TestBrowserTurned", "TestBrowserTurned"},
		{"insecure", insecure + "/#decoder.wasm/NoWebCodecs", "TestNoWebCodecs"},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := chromium.Launch(t, chromium.Options{Flags: []string{"--host-resolver-rules=MAP tela.test 127.0.0.1"}})
			p.Open(c.url)
			p.Wait("window.exitCode !== undefined", 2*time.Minute)
			log := strings.Join(p.Console(), "\n")
			t.Log(log)
			var code int
			p.Eval("window.exitCode", &code)
			if code != 0 || !strings.Contains(log, "--- PASS: "+c.pass) {
				t.Errorf("exit code %d, errors %q", code, p.Errors())
			}
		})
	}
}
