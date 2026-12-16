//go:build windows

package auto

import (
	"fmt"

	"github.com/kuronosu/tela/internal/audio/device"
)

// open waits for the WASAPI driver (ADR-338).
func open(app, appID string) (device.Driver, error) {
	return nil, fmt.Errorf("%w: Tela has no WASAPI driver yet", device.ErrNoDevice)
}
