//go:build !js && !cgobindings

// Package auto opens the cameras of the platform.
package auto

import (
	"fmt"
	"runtime"

	"github.com/kuronosu/tela/internal/camera/device"
)

// Driver is the seam for the desktop, which has no driver yet (ADR-372). A
// driver goes in a package beside webcam and is returned here, in a file for its
// system:
//
//   - Linux: the camera portal (org.freedesktop.portal.Camera), which asks the
//     user and gives a PipeWire remote, and V4L2 (/dev/video*) where there is no
//     portal. A sandboxed app has only the first.
//   - Windows: Media Foundation, IMFSourceReader. The privacy settings refuse
//     with E_ACCESSDENIED: device.ErrPermission.
//   - macOS: AVFoundation, AVCaptureSession with a video data output.
//     Services.Camera of the app already writes NSCameraUsageDescription.
//
// All three give NV12 or YUY2, which are a media.Frame once their chroma samples
// are apart, or MJPEG, which has to be decoded. The process's one driver may be
// opened here the first time; it must not ask the user before device.Driver.Open.
func Driver() (device.Driver, error) {
	return nil, fmt.Errorf("%w: Tela has no camera on %s yet, only in a browser", device.ErrUnsupported, runtime.GOOS)
}
