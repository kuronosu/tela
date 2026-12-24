//go:build js

package auto

import (
	"github.com/kuronosu/tela/internal/audio/device"
	"github.com/kuronosu/tela/internal/audio/device/webaudio"
)

func open(app, appID string) (device.Driver, error) {
	d, err := webaudio.Open(app, appID)
	if err != nil {
		return nil, err // not a nil *webaudio.Driver in the interface
	}
	return d, nil
}
