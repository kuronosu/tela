package camera

import (
	"errors"
	"runtime"

	"github.com/kuronosu/tela/internal/camera/device"
)

// The errors of this package say what happened; these are the ones to tell apart
// with errors.Is, to say what the user can do.
var (
	// ErrPermission: the user, the system's privacy settings or the page's
	// Permissions-Policy do not let the app use the camera. The user allows it
	// there: opening it again asks nothing in most browsers.
	ErrPermission = device.ErrPermission
	// ErrInsecure: the page is not served over https, nor from localhost.
	ErrInsecure = device.ErrInsecure
	// ErrNoCamera: there is none, or the one that was asked for is gone.
	ErrNoCamera = device.ErrNoCamera
	// ErrInUse: another program has the camera.
	ErrInUse = device.ErrInUse
	// ErrUnsupported: Tela has no camera on this system, or the browser has none
	// for pages.
	ErrUnsupported = device.ErrUnsupported
	// ErrNotOpen is returned by [Camera.Photo] and [Camera.JPEG] when the camera is
	// closed or has not given a picture yet.
	ErrNotOpen = errors.New("camera: no picture: the camera is closed or still starting")
)

// refine adds to an error of a device what to do about it.
func refine(err error) error {
	switch {
	case errors.Is(err, ErrPermission) && runtime.GOOS == "js":
		return advice{err, "allow the camera in the browser's settings of this site, and open it again"}
	case errors.Is(err, ErrPermission):
		return advice{err, "allow it in the system's privacy settings, and open it again"}
	case errors.Is(err, ErrInsecure):
		return advice{err, "serve the page over https, or open it on this computer as localhost"}
	case errors.Is(err, ErrNoCamera):
		return advice{err, "connect a camera, or choose another of camera.Devices, and open it again"}
	case errors.Is(err, ErrInUse):
		return advice{err, "close the program that uses it, and open it again"}
	}
	return err
}

// advice is an error with what to do about it.
type advice struct {
	err error
	do  string
}

func (a advice) Error() string { return a.err.Error() + ": " + a.do }
func (a advice) Unwrap() error { return a.err }
