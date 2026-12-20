package device

import (
	"time"

	"github.com/kuronosu/tela/internal/audio/pcm"
)

// Pacer is a clock that runs functions at its times: the machine's
// ([Realtime]), or a [Fake]'s, whose time passes only in Advance. What plays
// on no device ([NewNull]) and the frames of a video run on it, so that a test
// moves them with its fake devices.
type Pacer interface {
	// Now is the pacer's time.
	Now() time.Time
	// AfterFunc calls f once d has passed, on a goroutine of the pacer's.
	// stop cancels the call, and reports whether it did so before f ran.
	AfterFunc(d time.Duration, f func()) (stop func() bool)
}

// Realtime is the machine's clock.
var Realtime Pacer = realtime{}

type realtime struct{}

func (realtime) Now() time.Time { return time.Now() }

func (realtime) AfterFunc(d time.Duration, f func()) func() bool {
	return time.AfterFunc(d, f).Stop
}

// timeFor is the shortest time in which n frames of f pass.
func timeFor(f pcm.Format, n int64) time.Duration {
	d := f.Duration(n)
	if f.Frames(d) < n {
		d++
	}
	return d
}
