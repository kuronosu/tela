//go:build !js && !windows && (!linux || (android && !cgobindings)) && (!darwin || (ios && !cgobindings))

package auto

import (
	"fmt"
	"runtime"

	"github.com/kuronosu/tela/internal/platform"
)

var validNames = []string{"headless"}

// named constructs the backend called name (TELA_BACKEND is set). New handles
// "headless" before calling it, so only errors remain on this OS.
func named(name string) (platform.Backend, error) {
	switch name {
	case "wayland", "x11":
		return nil, fmt.Errorf("auto: %s=%q is only available on Linux (GOOS=%s): %w",
			EnvBackend, name, runtime.GOOS, platform.ErrUnavailable)
	}
	return nil, errUnknown(name, validNames)
}

// native reports that the native backend of this OS does not exist yet, or on
// a phone that the program was not built by tela, whose build has the tag
// cgobindings (ADR-393).
func native() (platform.Backend, error) {
	if runtime.GOOS == "android" || runtime.GOOS == "ios" {
		return nil, fmt.Errorf("auto: go build does not make an app for %[1]s; use tela build -%[1]s, which gets the Go 1.28 that it needs (this program has %[2]s), or "+
			"set %[3]s=headless to run without a window: %[4]w", runtime.GOOS, runtime.Version(), EnvBackend, platform.ErrUnavailable)
	}
	return nil, fmt.Errorf("auto: the native backend for GOOS=%s is not implemented yet; "+
		"set %s=headless to run without a window: %w", runtime.GOOS, EnvBackend, platform.ErrUnavailable)
}

// prefetch does nothing: this OS reads no system state ahead.
func prefetch(string) {}
func dropPrefetch()   {}
