//go:build !linux && !windows && !darwin && !js

package auto

import (
	"fmt"
	"runtime"

	"github.com/kuronosu/tela/internal/audio/device"
)

func open(app, appID string) (device.Driver, error) {
	return nil, fmt.Errorf("%w: Tela has no audio driver for %s", device.ErrNoDevice, runtime.GOOS)
}
