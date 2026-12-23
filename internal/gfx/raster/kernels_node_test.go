//go:build !js

package raster

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// The vector kernels (ADR-356) are WebAssembly's: the tests that compare
// them with the portable ones run in node, built as tela build -web builds a
// program for Go 1.27.
func TestKernelsWasm(t *testing.T) {
	if testing.Short() {
		t.Skip("it builds a WebAssembly program")
	}
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node runs WebAssembly, and is not installed")
	}
	if v := runtime.Version(); v != "go1.27" && !strings.HasPrefix(v, "go1.27.") {
		t.Skip("the vector kernels are for Go 1.27")
	}
	bin := filepath.Join(t.TempDir(), "raster.wasm")
	cmd := exec.Command("go", "test", "-c", "-o", bin, ".")
	cmd.Env = append(os.Environ(), "GOOS=js", "GOARCH=wasm", "CGO_ENABLED=0", "GOEXPERIMENT=simd", "GOFLAGS=")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	root, err := exec.Command("go", "env", "GOROOT").Output()
	if err != nil {
		t.Fatal(err)
	}
	cmd = exec.CommandContext(t.Context(), node, "--stack-size=8192", filepath.Join(strings.TrimSpace(string(root)), "lib/wasm/wasm_exec_node.js"),
		bin, "-test.v", "-test.short", "-test.run", "Kernels|Div65025|LinearSpan")
	// wasm_exec.js has 8 KB for the arguments and the environment together.
	cmd.Env = []string{"PATH=" + os.Getenv("PATH")}
	out, err := cmd.CombinedOutput()
	if err != nil || !strings.Contains(string(out), "--- PASS: TestKernels ") || !strings.Contains(string(out), "--- PASS: TestBlurKernels ") {
		t.Fatalf("%v\n%s", err, out)
	}
}
