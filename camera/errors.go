package camera

import (
	"errors"
	"runtime"

	"github.com/kuronosu/tela/internal/camera/device"
)

// The errors of this package say what happened; these are the ones to tell apart
// with errors.Is, to say what the user can do.
var (
	// ErrPermission: the user, the system's privacy settings, the page's
	// Permissions-Policy or, on Linux, the owner of /dev/video* or the camera portal
	// of a Flatpak do not let the app
	// use the camera. The user allows it there: opening it again asks nothing in
	// most browsers.
	ErrPermission = device.ErrPermission
	// ErrInsecure: the page is not served over https, nor from localhost.
	ErrInsecure = device.ErrInsecure
	// ErrNoCamera: there is none, or the one that was asked for is gone.
	ErrNoCamera = device.ErrNoCamera
	// ErrInUse: another program has the camera, or another [UseCamera] of this app.
	ErrInUse = device.ErrInUse
	// ErrUnsupported: Tela has no camera on this system, or the browser has none
	// for pages.
	ErrUnsupported = device.ErrUnsupported
	// ErrNotOpen is returned by [Camera.Photo] and [Camera.JPEG] when the camera is
	// closed or has not given a picture yet.
	ErrNotOpen = errors.New("camera: no picture: the camera is closed or still starting")
)

// refine adds to an error of a device what to do about it, unless the device did.
func refine(err error) error {
	if _, ok := errors.AsType[device.Advice](err); ok {
		return err
	}
	do := ""
	switch {
	case errors.Is(err, ErrPermission) && runtime.GOOS == "js":
		do = "allow the camera in the browser's settings of this site, and open it again"
	case errors.Is(err, ErrPermission):
		do = "allow it in the system's privacy settings, and open it again"
	case errors.Is(err, ErrInsecure):
		do = "serve the page over https, or open it on this computer as localhost"
	case errors.Is(err, ErrNoCamera):
		do = "connect a camera, or choose another of camera.Devices, and open it again"
	case errors.Is(err, ErrInUse):
		do = "close what uses it, and open it again"
	default:
		return err
	}
	return device.Advice{Err: err, Do: do}
}
