//go:build !js

package webaudio

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/testutil/chromium"
)

// The live tests run this package's tests for the browser in a headless
// Chromium, with TELA_LIVE=1 and a chromium in PATH.
//
//	TELA_LIVE=1 CGO_ENABLED=0 go test -count=1 -run Live ./internal/audio/device/webaudio

// free lets a page sound without a gesture.
const free = "--autoplay-policy=no-user-gesture-required"

var testWasm []byte

// run starts a page that runs the tests of a pattern.
func run(t *testing.T, tests string, flags ...string) *chromium.Page {
	t.Helper()
	if os.Getenv("TELA_LIVE") != "1" {
		t.Skip("set TELA_LIVE=1 to run in a Chromium")
	}
	if testWasm == nil {
		out := filepath.Join(t.TempDir(), "test.wasm")
		cmd := exec.Command("go", "test", "-c", "-o", out, ".")
		cmd.Env = append(os.Environ(), "GOOS=js", "GOARCH=wasm", "CGO_ENABLED=0")
		if b, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v\n%s", err, b)
		}
		b, err := os.ReadFile(out)
		if err != nil {
			t.Fatal(err)
		}
		testWasm = b
	}
	root, err := exec.Command("go", "env", "GOROOT").Output()
	if err != nil {
		t.Fatal(err)
	}
	support, err := os.ReadFile(filepath.Join(strings.TrimSpace(string(root)), "lib", "wasm", "wasm_exec.js"))
	if err != nil {
		t.Fatal(err)
	}
	index := `<!doctype html><title>test</title><script src="/wasm_exec.js"></script><script>
const go = new Go(); go.argv = ["test", "-test.v", "-test.run=` + tests + `"]
go.exit = code => { window.exitCode = code }
WebAssembly.instantiateStreaming(fetch("/app.wasm"), go.importObject).then(r => go.run(r.instance))
</script>`
	p := chromium.Launch(t, chromium.Options{Flags: flags})
	p.Open(chromium.Serve(t, map[string][]byte{"app.wasm": testWasm, "wasm_exec.js": support}, []byte(index)))
	return p
}

// passed waits for the end of the tests of a page.
func passed(t *testing.T, p *chromium.Page) {
	t.Helper()
	p.Wait("window.exitCode !== undefined", 100*time.Second)
	out := strings.Join(p.Console(), "\n")
	code := -1
	p.Eval("window.exitCode", &code)
	errs := slices.DeleteFunc(p.Errors(), func(e string) bool {
		return strings.Contains(e, "Go program has already exited") // what the browser still had to say to it
	})
	if code != 0 || !strings.Contains(out, "--- PASS") || strings.Contains(out, "released function") || len(errs) > 0 {
		t.Errorf("exit code %d\n%s\n%q", code, out, errs)
	}
	t.Log(out)
}

// The microphone is Chromium's own, which beeps.
var microphone = []string{free, "--use-fake-device-for-media-stream", "--use-fake-ui-for-media-stream"}

func TestLiveContract(t *testing.T) {
	passed(t, run(t, "TestContract|TestSeams|TestBusy|TestRates|TestGain|TestRest|TestCapture", microphone...))
}

// A hidden page goes on.
func TestLiveHidden(t *testing.T) {
	p := run(t, "TestHidden", free)
	p.Wait("window.playing", 20*time.Second)
	// Another tab in front, and Chromium's own throttling of the timers.
	p.Call("Emulation.setFocusEmulationEnabled", map[string]any{"enabled": false}, nil)
	p.Call("Target.createTarget", map[string]any{"url": "about:blank"}, nil)
	p.Wait("document.hidden", 5*time.Second)
	passed(t, p)
}

// With the browser's own policy a page is silent until the user does something
// in it.
func TestLiveGesture(t *testing.T) {
	p := run(t, "TestGesture")
	// Not p.Wait, whose Eval is a gesture for the browser.
	for start := time.Now(); !slices.Contains(p.Console(), "waiting"); time.Sleep(20 * time.Millisecond) {
		if time.Since(start) > 20*time.Second {
			t.Fatalf("the test does not start: %q", p.Console())
		}
	}
	p.Click(100, 100)
	passed(t, p)
}

func TestLiveRefused(t *testing.T) {
	passed(t, run(t, "TestRefused", "--deny-permission-prompts"))
}
