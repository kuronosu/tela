//go:build !js && !windows && (!linux || (android && !cgobindings)) && (!darwin || (ios && !cgobindings))

package auto

import (
	"fmt"
	"runtime"

	"github.com/kuronosu/tela/internal/audio/device"
)

func open(app, appID string) (device.Driver, error) {
	return nil, fmt.Errorf("%w: Tela has no audio driver for %s", device.ErrNoDevice, runtime.GOOS)
}
