//go:build cgobindings

package auto

import (
	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/platform/uikit"
)

var validNames = []string{"uikit", "headless"}

func named(name string) (platform.Backend, error) {
	if name == "uikit" {
		return native()
	}
	return nil, errUnknown(name, validNames)
}

// native returns the UIKit backend. Without Go's cgo bindings (Go 1.28,
// CGO_ENABLED=bindings) there is none: auto_other.go.
func native() (platform.Backend, error) { return uikit.New() }

func prefetch(string) {}
func dropPrefetch()   {}
