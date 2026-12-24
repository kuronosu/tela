package update

import (
	"os"
	"os/exec"
	"testing"
)

// An app with one package main for the desktop and the browser imports
// update in both.
func TestBuildsForABrowser(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("the go command is not in PATH")
	}
	cmd := exec.Command("go", "build", "-o", os.DevNull, ".")
	cmd.Env = append(os.Environ(), "GOOS=js", "GOARCH=wasm", "CGO_ENABLED=0")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Errorf("GOOS=js go build: %v\n%s", err, out)
	}
}
