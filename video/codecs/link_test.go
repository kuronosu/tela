//go:build !js

package codecs

import (
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
)

// TestLinked checks which programs these imports put the decoders in: one for a
// browser, which has its own, only with the build tag telacodecs (ADR-422), and
// any other with the tag or without it.
func TestLinked(t *testing.T) {
	for _, c := range []struct {
		goos, goarch, tags string
		want               bool
	}{
		{"js", "wasm", "", false},
		{"js", "wasm", "telacodecs", true},
		{"linux", "amd64", "", true},
		{"linux", "amd64", "telacodecs", true},
		{"windows", "amd64", "", true},
	} {
		// The decoder packages, what they import, and package video.
		cmd := exec.Command("go", "list", "-deps", "-tags="+c.tags, ".", "..", "../vp8", "../vp9", "../av1")
		cmd.Env = append(os.Environ(), "CGO_ENABLED=0", "GOOS="+c.goos, "GOARCH="+c.goarch)
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("go list: %v", err)
		}
		deps := strings.Fields(string(out))
		for _, mod := range []string{"github.com/gen2brain/vpx/", "github.com/gen2brain/gav1d/"} {
			if got := slices.ContainsFunc(deps, func(p string) bool { return strings.HasPrefix(p, mod) }); got != c.want {
				t.Errorf("GOOS=%s -tags=%s: %s is linked: %v", c.goos, c.tags, mod, got)
			}
		}
	}
}
