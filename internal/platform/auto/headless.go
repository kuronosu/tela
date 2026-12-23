//go:build !js

package auto

import (
	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/platform/headless"
)

// newHeadless returns a wall-clock headless backend, so that Run works as on
// a real backend.
func newHeadless() (platform.Backend, error) {
	return headless.New(headless.Options{RealTime: true}), nil
}
