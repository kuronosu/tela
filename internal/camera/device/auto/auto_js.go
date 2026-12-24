// Package auto opens the cameras of the platform.
package auto

import (
	"github.com/kuronosu/tela/internal/camera/device"
	"github.com/kuronosu/tela/internal/camera/device/webcam"
)

// Driver returns the cameras of the browser. It asks for nothing.
func Driver() (device.Driver, error) { return webcam.Get(), nil }
