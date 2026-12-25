//go:build !js

package gpu

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/testutil/chromium"
)

// TestLiveDevice runs this package's tests for the browser in a Chromium
// with the machine's GPUs: TestCompare and the others that eachDevice runs.
// It needs TELA_LIVE=1.
//
//	TELA_LIVE=1 CGO_ENABLED=0 go test -count=1 -v -run LiveDevice ./internal/gfx/gpu
func TestLiveDevice(t *testing.T) {
	if os.Getenv("TELA_LIVE") != "1" {
		t.Skip("set TELA_LIVE=1 to run in a Chromium")
	}
	out := filepath.Join(t.TempDir(), "app.wasm")
	cmd := exec.Command("go", "test", "-c", "-o", out, ".")
	cmd.Env = append(os.Environ(), "GOOS=js", "GOARCH=wasm", "CGO_ENABLED=0")
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go test -c: %v\n%s", err, b)
	}
	root, err := exec.Command("go", "env", "GOROOT").Output()
	if err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{}
	for name, path := range map[string]string{"app.wasm": out, "wasm_exec.js": filepath.Join(strings.TrimSpace(string(root)), "lib", "wasm", "wasm_exec.js")} {
		if files[name], err = os.ReadFile(path); err != nil {
			t.Fatal(err)
		}
	}
	run := "TestCompare|TestRegion|TestKeepsPixels|TestSizes|TestEmpty|TestLifetime|TestBlend|TestPlain|TestShift|TestReadRects|TestAtlasLimits|TestFrames|TestResync|TestTextureLifetime|TestTargetLifetime|TestBackdropCachePixels|TestOperatorsKeepPixels|TestCanvasRandom|TestYUV|TestPictures|TestShadowTable|TestLargeImage"
	index := `<!doctype html><title>gpu</title><script src="/wasm_exec.js"></script><script>
const go = new Go(); go.argv = ["test", "-test.v", "-test.timeout=20m", "-test.run=^(` + run + `)"]
go.exit = code => { window.exitCode = code }
WebAssembly.instantiateStreaming(fetch("/app.wasm"), go.importObject).then(r => go.run(r.instance))
</script>`
	site := chromium.Serve(t, files, []byte(index))
	drawn := false
	for vendor, id := range map[string]string{"nvidia": "0x10de", "intel": "0x8086", "amd": "0x1002"} {
		t.Run(vendor, func(t *testing.T) {
			p := chromium.Launch(t, chromium.Options{GPU: id})
			p.Open(site)
			p.Wait("window.exitCode !== undefined", 20*time.Minute)
			log := strings.Join(p.Console(), "\n")
			t.Log(log)
			var code int
			p.Eval("window.exitCode", &code)
			if code != 0 {
				t.Fatalf("exit code %d, errors %q", code, p.Errors())
			}
			if !strings.Contains(log, "--- PASS: TestCompare/") {
				t.Skip("no GPU of this vendor")
			}
			drawn = true
		})
	}
	if !drawn {
		t.Error("no GPU drew")
	}
}
