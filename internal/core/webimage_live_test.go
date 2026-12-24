//go:build !js

package core

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/testutil/chromium"
)

// TestLiveBrowserImage runs TestInBrowserDecode in a Chromium, on a page that is
// secure and on one that is not. It needs TELA_LIVE=1.
func TestLiveBrowserImage(t *testing.T) {
	if os.Getenv("TELA_LIVE") != "1" {
		t.Skip("set TELA_LIVE=1 to run in a Chromium")
	}
	root, err := exec.Command("go", "env", "GOROOT").Output()
	if err != nil {
		t.Fatal(err)
	}
	support, err := os.ReadFile(filepath.Join(strings.TrimSpace(string(root)), "lib", "wasm", "wasm_exec.js"))
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "test.wasm")
	cmd := exec.Command("go", "test", "-c", "-o", out, ".")
	cmd.Env = append(os.Environ(), "GOOS=js", "GOARCH=wasm", "CGO_ENABLED=0")
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, b)
	}
	program, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	site := chromium.Serve(t, map[string][]byte{"app.wasm": program, "wasm_exec.js": support}, []byte(`<!doctype html><title>test</title><script src="/wasm_exec.js"></script><script>
const go = new Go(); go.argv = ["test", "-test.v", "-test.run=TestInBrowserDecode"]
go.exit = code => { window.exitCode = code }
WebAssembly.instantiateStreaming(fetch("/app.wasm"), go.importObject).then(r => go.run(r.instance))
</script>`))
	for _, host := range []string{"localhost", "tela.test"} {
		p := chromium.Launch(t, chromium.Options{Flags: []string{"--host-resolver-rules=MAP tela.test 127.0.0.1"}})
		p.Open(strings.Replace(site, "127.0.0.1", host, 1))
		p.Wait("window.exitCode !== undefined", time.Minute)
		log := strings.Join(p.Console(), "\n")
		t.Log(log)
		var code int
		p.Eval("window.exitCode", &code)
		if code != 0 || !strings.Contains(log, "--- PASS: TestInBrowserDecode") {
			t.Errorf("%s: exit code %d, errors %q", host, code, p.Errors())
		}
	}
}
