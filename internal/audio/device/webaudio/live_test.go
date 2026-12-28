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
	"github.com/kuronosu/tela/internal/webdist"
)

// The live tests run this package's tests for the browser in a headless
// Chromium, with TELA_LIVE=1 and a chromium in PATH.
//
//	TELA_LIVE=1 CGO_ENABLED=0 go test -count=1 -run Live ./internal/audio/device/webaudio

// free lets a page sound without a gesture.
const free = "--autoplay-policy=no-user-gesture-required"

var testWasm []byte

// each runs a test on a page that has the worklet, and on one that does not.
func each(t *testing.T, f func(t *testing.T, script string)) {
	t.Run("worklet", func(t *testing.T) { f(t, script) })
	t.Run("nodes", func(t *testing.T) { f(t, "") })
}

// script is for a page with the worklet.
const script = `window.telaWorklet = "/worklet.js"`

// rate makes the device's rate the one that the tests count with, whatever that
// of the computer is.
const rate = `window.AudioContext = class extends AudioContext { constructor(o) { super({sampleRate: 48000, ...o}) } }
`

// run starts a page with a script that runs the tests of a pattern.
func run(t *testing.T, script, tests string, flags ...string) *chromium.Page {
	t.Helper()
	return open(t, serve(t, "", script, tests), flags...)
}

func open(t *testing.T, url string, flags ...string) *chromium.Page {
	t.Helper()
	p := chromium.Launch(t, chromium.Options{Flags: flags})
	p.Open(url)
	return p
}

// serve returns the address of such a page, with more for its head. It skips a
// test that is not to open a browser.
func serve(t *testing.T, head, script, tests string) string {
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
	index := `<!doctype html><title>test</title>` + head + `<script src="/wasm_exec.js"></script><script>` + rate + script + `
const go = new Go(); go.argv = ["test", "-test.v", "-test.run=` + tests + `"]
go.exit = code => { window.exitCode = code }
WebAssembly.instantiateStreaming(fetch("/app.wasm"), go.importObject).then(r => go.run(r.instance))
</script>`
	return chromium.Serve(t, map[string][]byte{"app.wasm": testWasm, "wasm_exec.js": support, "worklet.js": webdist.Site{Audio: true}.ProgramFiles()[0].Data}, []byte(index))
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
	each(t, func(t *testing.T, script string) {
		passed(t, run(t, script, "TestContract|TestSeams|TestPlace|TestBusy|TestRates|TestGain|TestRest|TestSlowStart|TestCapture|TestOutputs", microphone...))
	})
}

// A hidden page goes on.
func TestLiveHidden(t *testing.T) {
	each(t, func(t *testing.T, script string) {
		p := run(t, script, "TestHidden", free)
		p.Wait("window.playing", 20*time.Second)
		// Another tab in front, and Chromium's own throttling of the timers.
		p.Call("Emulation.setFocusEmulationEnabled", map[string]any{"enabled": false}, nil)
		p.Call("Target.createTarget", map[string]any{"url": "about:blank"}, nil)
		p.Wait("document.hidden", 5*time.Second)
		passed(t, p)
	})
}

// With the browser's own policy a page is silent until the user does something
// in it.
func TestLiveGesture(t *testing.T) {
	each(t, func(t *testing.T, script string) {
		p := run(t, script, "TestGesture")
		// Not p.Wait, whose Eval is a gesture for the browser.
		for start := time.Now(); !slices.Contains(p.Console(), "waiting"); time.Sleep(20 * time.Millisecond) {
			if time.Since(start) > 20*time.Second {
				t.Fatalf("the test does not start: %q", p.Console())
			}
		}
		p.Click(100, 100)
		passed(t, p)
	})
}

func TestLiveRefused(t *testing.T) {
	passed(t, run(t, "", "TestRefused", "--deny-permission-prompts"))
}

// What only a page with the worklet does.
func TestLiveWorklet(t *testing.T) {
	passed(t, run(t, script, "TestProcessor|TestHandover|TestLate|TestBroken|TestNoScript|TestOtherScript|TestOldBrowser", microphone...))
}

// A page over http has no worklets.
func TestLiveInsecure(t *testing.T) {
	url := strings.Replace(serve(t, "", script, "TestInsecure"), "127.0.0.1", "tela.test", 1)
	passed(t, open(t, url, free, "--host-resolver-rules=MAP tela.test 127.0.0.1"))
}

// A page whose policy refuses the script.
func TestLivePolicy(t *testing.T) {
	const policy = `<meta http-equiv="Content-Security-Policy" content="script-src 'unsafe-inline' 'wasm-unsafe-eval' *:*/wasm_exec.js">`
	passed(t, open(t, serve(t, policy, script, "TestPolicy"), free))
}
