//go:build !js && !linux && !windows

// Package auto opens the cameras of the platform.
package auto

import (
	"fmt"
	"runtime"

	"github.com/kuronosu/tela/internal/camera/device"
)

// Driver is the seam for the systems that have no driver yet (ADR-372, ADR-409). A
// driver goes in a package beside v4l2 and mf, and is returned here, in a file for its
// system. That of macOS would use AVFoundation, AVCaptureSession with a video data
// output: Services.Camera of the app already writes NSCameraUsageDescription.
//
// It gives NV12 or UYVY, in memory that it wants back: package convert makes a
// media.Frame of it, and chooses the mode. The process's one driver may be made here
// the first time; it must not open a camera, nor ask the user, before
// device.Driver.Open.
func Driver() (device.Driver, error) {
	return nil, fmt.Errorf("%w: Tela has no camera on %s yet, only on Linux, Windows and in a browser", device.ErrUnsupported, runtime.GOOS)
}
