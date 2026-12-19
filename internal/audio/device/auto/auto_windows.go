//go:build windows

package auto

import (
	"github.com/kuronosu/tela/internal/audio/device"
	"github.com/kuronosu/tela/internal/audio/device/wasapi"
)

// open takes no ID: Windows' mixer shows the app's name and the icon of its
// executable.
func open(app, _ string) (device.Driver, error) {
	d, err := wasapi.Open(app)
	if err != nil {
		return nil, err // not a nil *wasapi.Driver in the interface
	}
	return d, nil
}
