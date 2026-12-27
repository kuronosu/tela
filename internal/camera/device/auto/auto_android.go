//go:build cgobindings

package auto

import (
	"github.com/kuronosu/tela/internal/camera/device"
	"github.com/kuronosu/tela/internal/camera/device/camera2"
)

// Driver returns the cameras of an Android phone. It asks for nothing.
func Driver() (device.Driver, error) { return camera2.Open() }
