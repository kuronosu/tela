package audio

import (
	"errors"
	"runtime"

	"github.com/kuronosu/tela/internal/audio/device"
	"github.com/kuronosu/tela/internal/audio/pcm"
)

// The errors of this package say what happened and to what; these are the
// ones to tell apart with errors.Is, to say what the user can do.
var (
	// ErrNoDevice: the computer has nothing to play or capture on, its sound
	// server is not there, or the device that was asked for is gone.
	ErrNoDevice = device.ErrNoDevice
	// ErrPermission: the user, or the system's privacy settings, do not let the
	// app capture. The user allows it there, not in the app.
	ErrPermission = device.ErrPermission
	// ErrFormat: the data is not a sound in a format this package reads, or is
	// damaged.
	ErrFormat = pcm.ErrFormat
	// ErrUnsupported: the data is sound, in a format or with a feature that
	// this package does not have, such as AAC where the system does not
	// decode it.
	ErrUnsupported = pcm.ErrUnsupported
	// ErrNotSeekable is returned by [Decoder.Seek] for a source that is read
	// once, forward. It is also the error of a [Stream] of an .m4a whose index
	// comes after the sound.
	ErrNotSeekable = pcm.ErrNotSeekable
	// ErrClosed is returned by the methods of a closed stream, encoder or
	// decoder.
	ErrClosed = device.ErrClosed
)

// refine adds to an error of a device what to do about it.
func refine(err error, input bool) error {
	switch {
	case err == nil, errors.Is(err, ErrClosed):
		return err
	case errors.Is(err, ErrPermission) && runtime.GOOS == "js":
		return advice{err, "allow the microphone in the browser's settings of this site, and open it again"}
	case errors.Is(err, ErrPermission):
		return advice{err, "allow it in the system's privacy settings, and open it again"}
	case errors.Is(err, device.ErrInsecure):
		return advice{err, "serve the page over https, or open it on this computer as localhost"}
	case errors.Is(err, ErrNoDevice) && input:
		return advice{err, "connect a microphone, or choose another of audio.Devices, and open it again"}
	case errors.Is(err, ErrNoDevice):
		return advice{err, "connect speakers or headphones, or choose another of audio.Devices, and play again"}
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
