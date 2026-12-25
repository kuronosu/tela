//go:build android && cgobindings

package auto

import (
	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/platform/android"
)

var validNames = []string{"android", "headless"}

func named(name string) (platform.Backend, error) {
	if name == "android" {
		return native()
	}
	return nil, errUnknown(name, validNames)
}

// native returns the backend of the Activity that loaded the program. Without
// Go's cgo bindings (Go 1.28, CGO_ENABLED=bindings) there is none:
// auto_other.go.
func native() (platform.Backend, error) { return android.New() }

func prefetch(string) {}
func dropPrefetch()   {}
