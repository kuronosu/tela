//go:build darwin && !ios

package auto

import (
	"github.com/kuronosu/tela/internal/audio/device"
	"github.com/kuronosu/tela/internal/audio/device/coreaudio"
)

func open(app, appID string) (device.Driver, error) {
	d, err := coreaudio.Open(app, appID)
	if err != nil {
		return nil, err // not a nil *coreaudio.Driver in the interface
	}
	return d, nil
}
