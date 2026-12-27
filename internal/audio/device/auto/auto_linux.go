//go:build linux && !android

package auto

import (
	"github.com/kuronosu/tela/internal/audio/device"
	"github.com/kuronosu/tela/internal/audio/device/pulse"
)

func open(app, appID string) (device.Driver, error) {
	d, err := pulse.Open(app, appID)
	if err != nil {
		return nil, err // not a nil *pulse.Driver in the interface
	}
	return d, nil
}

func await(changed func()) (stop func()) { return pulse.Await(changed) }
