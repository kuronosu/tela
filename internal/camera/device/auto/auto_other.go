//go:build (!darwin && !js && !linux && !windows) || ((android || ios) && !cgobindings)

// Package auto opens the cameras of the platform.
package auto

import (
	"fmt"
	"runtime"

	"github.com/kuronosu/tela/internal/camera/device"
)

// Driver is the seam for the systems that have no driver. One goes in a package beside
// v4l2, mf and avf, and is returned here, in a file for its system.
func Driver() (device.Driver, error) {
	return nil, fmt.Errorf("%w: Tela has no camera on %s", device.ErrUnsupported, runtime.GOOS)
}
