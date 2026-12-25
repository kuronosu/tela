//go:build !js

package webpad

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

// TestLive runs this package's tests for the browser in a headless Chromium,
// with TELA_LIVE=1 and a chromium in PATH.
//
//	TELA_LIVE=1 CGO_ENABLED=0 go test -count=1 -run Live ./internal/gamepad/webpad
func TestLive(t *testing.T) {
	if os.Getenv("TELA_LIVE") != "1" {
		t.Skip("set TELA_LIVE=1 to run in a Chromium")
	}
	out := filepath.Join(t.TempDir(), "test.wasm")
	cmd := exec.Command("go", "test", "-c", "-o", out, ".")
	cmd.Env = append(os.Environ(), "GOOS=js", "GOARCH=wasm", "CGO_ENABLED=0")
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, b)
	}
	wasm, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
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
const go = new Go(); go.argv = ["test", "-test.v"]
go.exit = code => { window.exitCode = code }
WebAssembly.instantiateStreaming(fetch("/app.wasm"), go.importObject).then(r => go.run(r.instance))
</script>`
	p := chromium.Launch(t, chromium.Options{})
	p.Open(chromium.Serve(t, map[string][]byte{"app.wasm": wasm, "wasm_exec.js": support}, []byte(index)))
	p.Wait("window.exitCode !== undefined", 60*time.Second)
	code := -1
	p.Eval("window.exitCode", &code)
	log := strings.Join(p.Console(), "\n")
	// A refused promise or a call of a released function is an error of the page.
	errs := slices.DeleteFunc(p.Errors(), func(e string) bool {
		return strings.Contains(e, "Go program has already exited") // what the browser still had to say to it
	})
	if code != 0 || !strings.Contains(log, "--- PASS: TestReader") || strings.Contains(log, "released function") || len(errs) > 0 {
		t.Errorf("exit code %d\n%s\n%q", code, log, errs)
	}
	t.Log(log)
}
