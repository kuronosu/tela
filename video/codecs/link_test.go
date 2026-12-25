//go:build !js

package codecs

import (
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
)

// TestLinked checks which programs have the decoders. One that imports only
// package video has them with the build tag telacodecs alone, on every system.
// One that imports them has them too, but for one of a browser without the tag
// (ADR-422).
func TestLinked(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("no go in PATH")
	}
	for _, target := range []string{"linux/amd64", "windows/amd64", "darwin/arm64", "js/wasm"} {
		goos, goarch, _ := strings.Cut(target, "/")
		for _, tags := range []string{"", "telacodecs"} {
			for _, c := range []struct {
				imports []string
				want    bool
			}{
				{[]string{".."}, tags != ""},
				{[]string{"..", "."}, tags != "" || goos != "js"},
				{[]string{"../vp8", "../vp9", "../av1"}, tags != "" || goos != "js"},
			} {
				cmd := exec.Command("go", append([]string{"list", "-deps", "-tags=" + tags}, c.imports...)...)
				cmd.Env = append(os.Environ(), "CGO_ENABLED=0", "GOOS="+goos, "GOARCH="+goarch)
				out, err := cmd.Output()
				if err != nil {
					t.Fatalf("go list: %v", err)
				}
				deps := strings.Fields(string(out))
				for _, mod := range []string{"github.com/gen2brain/vpx/", "github.com/gen2brain/gav1d/"} {
					if got := slices.ContainsFunc(deps, func(p string) bool { return strings.HasPrefix(p, mod) }); got != c.want {
						t.Errorf("GOOS=%s -tags=%s %v: %s is linked: %v", goos, tags, c.imports, mod, got)
					}
				}
			}
		}
	}
}
