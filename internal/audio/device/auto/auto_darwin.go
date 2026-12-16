//go:build darwin

package auto

import (
	"fmt"

	"github.com/kuronosu/tela/internal/audio/device"
)

// open waits for the CoreAudio driver (ADR-338).
func open(app, appID string) (device.Driver, error) {
	return nil, fmt.Errorf("%w: Tela has no CoreAudio driver yet", device.ErrNoDevice)
}
