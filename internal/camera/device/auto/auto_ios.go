//go:build cgobindings

package auto

import (
	"github.com/kuronosu/tela/internal/camera/device"
	"github.com/kuronosu/tela/internal/camera/device/avcapture"
)

// Driver returns the cameras of an iPhone or an iPad. It asks for nothing.
func Driver() (device.Driver, error) { return avcapture.Open() }
