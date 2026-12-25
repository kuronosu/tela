// Package device is what package camera takes its picture from (ADR-372): the
// contract of the driver of a platform, and the fake cameras of a test.
//
// A driver for another platform implements [Driver] and is opened by package
// auto, the one place that knows which there are.
package device

import (
	"context"
	"errors"
	"image"

	"github.com/kuronosu/tela/internal/video/media"
)

// Key is the key of the service of an app (core.Options.Services) that holds
// its own Driver: the fake cameras of telatest.
var Key any = new(byte)

// Side is where a camera looks.
type Side uint8

// The sides of a [Device].
const (
	// AnySide is a camera whose side is not known, as that of a computer often
	// is not, and in an option, any camera.
	AnySide Side = iota
	// Front looks at the user, and Back away from them.
	Front
	Back
)

func (s Side) String() string {
	switch s {
	case Front:
		return "front"
	case Back:
		return "back"
	}
	return "any side"
}

// Info describes a camera.
type Info struct {
	ID   string
	Name string
	Side Side
}

// The errors that package camera gives the application.
var (
	ErrPermission  = errors.New("camera: no permission to use the camera")
	ErrInsecure    = errors.New("camera: a browser gives the camera to secure pages only")
	ErrNoCamera    = errors.New("camera: there is no such camera")
	ErrInUse       = errors.New("camera: another program, or another component of this app, uses the camera")
	ErrUnsupported = errors.New("camera: not supported here")
)

// ErrSuspended is what a stream fails with when the system stopped it while the
// app was away, and gives it back now that it returned: open it again.
var ErrSuspended = errors.New("camera: stopped while the app was away")

// Advice is an error with what the user can do about it, for a driver that knows
// more than the general advice of package camera.
type Advice struct {
	Err error
	Do  string
}

func (a Advice) Error() string { return a.Err.Error() + ": " + a.Do }
func (a Advice) Unwrap() error { return a.Err }

// Frame is a picture of a camera, upright: planes (media.Frame), or RGBA when it
// is not nil, opaque pixels in contiguous rows. Its Release gives back the
// memory of either.
type Frame struct {
	media.Frame
	RGBA *image.RGBA
}

// Size is its size in pixels.
func (f *Frame) Size() (w, h int) {
	if f.RGBA != nil {
		return f.RGBA.Rect.Dx(), f.RGBA.Rect.Dy()
	}
	return f.Width, f.Height
}

// Config is what a stream is opened with. The size and the rate are wishes:
// the driver takes the nearest that the camera has.
type Config struct {
	// Device is an Info.ID, and "" any camera, of Side if there is one.
	Device        string
	Side          Side
	Width, Height int
	Rate          float64

	// Frame gets each picture, on one goroutine at a time, and does not wait.
	// A driver whose pictures come faster than it can give them drops the older
	// ones. It has memory for a few: those that were not released.
	Frame func(Frame)
	// Failed is called once, if the stream ends by itself. The stream still has
	// to be closed. It may be called after Close returned, when the stream was
	// ending as it was closed.
	Failed func(error)
}

// Driver is the cameras of a platform. Its methods are safe from any goroutine.
type Driver interface {
	// Devices lists the cameras, without asking the user for anything: a name
	// or an ID that needs the permission is empty. It may block.
	Devices() ([]Info, error)
	// Watch calls changed, on any goroutine, when Devices may answer something
	// else, until stop.
	Watch(changed func()) (stop func())
	// Open asks the user for the permission if the system wants it, and starts
	// the camera. It blocks until then, or until ctx is done: a camera that the
	// user allows later is not started, or stopped at once.
	Open(ctx context.Context, cfg Config) (Stream, error)
}

// Stream is a camera that is on.
type Stream interface {
	// Info is the camera, with its name.
	Info() Info
	// Close turns it off, light included, before it returns, and does not wait
	// for long. Frame is not called after it. It may be called again.
	Close()
}
