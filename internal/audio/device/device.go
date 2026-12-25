// Package device plays and captures samples on the system's audio devices
// (ADR-338). One [Driver] per system: the PulseAudio protocol on Linux
// (PipeWire serves it too), WASAPI on Windows, CoreAudio on macOS, the Web
// Audio API in a browser, RemoteIO on iOS, AAudio on Android, and [Fake], whose
// clock a test moves.
//
// # Streams
//
// Each stream is an application's connection to a device; the system mixes
// them and converts the format where it is not the device's own, so Tela has
// neither a mixer nor a resampler. A stream follows the default device when
// its configuration names none, also when the user changes it, and one whose
// device goes away moves to the default one; only when there is no device
// left does it end, with an error given to Config.Failed. While a phone keeps
// the sound for itself, during a call or with the app in the background, its
// streams wait, started and with their position still, and then go on.
//
// The process function runs on a goroutine of the driver's, or on a thread of
// the system's, never two at once for a stream. It must not block, and must
// not call the stream's methods. Output.Process fills the whole of dst,
// which holds zeros; a late one is an underrun, which the device hears as
// silence and Stats counts.
//
// The methods of a driver and its streams are safe from any goroutine but
// that of the process function. Stop and Close of a stream wait for a call of
// its function that is under way, so a caller must not hold a lock the
// function takes; once they returned it does not run any more (until Start,
// after Stop). Start, Stop, Flush and Close do not wait for the system: what
// it refuses later ends the stream, with the error given to Config.Failed.
//
// To go to another place of what is played: Stop, Flush, change what Process
// reads, Start. Nothing of the old place is heard after it, and nothing of
// the new one is lost. A server may stop a stream, and start it, in the middle
// of a sound, which is a click: [Cutter] is for what must not be one.
package device

import (
	"errors"
	"fmt"
	"time"

	"github.com/kuronosu/tela/internal/audio/pcm"
)

var (
	// ErrNoDevice is wrapped by the errors of a system without a device to
	// play or capture on, or without its sound server.
	ErrNoDevice = errors.New("no audio device")
	// ErrPermission is wrapped by the error of a capture the user, or the
	// system's privacy settings, do not allow.
	ErrPermission = errors.New("the system does not allow this app to capture audio")
	// ErrInsecure is the ErrNoDevice of a capture on a web page that browsers
	// give no microphone.
	ErrInsecure = fmt.Errorf("%w: browsers give the microphone only to pages over https or on localhost", ErrNoDevice)
	// ErrYielded ends a stream with Config.Yields that the system's rules pause.
	ErrYielded = errors.New("the system paused the sound: its headphones went away, or another app took it")
	// ErrClosed is returned by the methods of a closed stream or driver.
	ErrClosed = errors.New("the audio stream is closed")
)

// Config describes a stream.
type Config struct {
	// Device is the ID of the device ([Info].ID); "" follows the default.
	Device string
	// Format is the format of the samples of Process. A zero Rate or
	// Channels takes the device's own, which costs no conversion and gives
	// the lowest latency. The speakers of 3 to 8 channels are those of FLAC:
	// L R C; L R BL BR; L R C BL BR; L R C LFE BL BR; L R C LFE BC SL SR;
	// L R C LFE BL BR SL SR.
	Format pcm.Format
	// Latency is the time asked for between Process and the speaker (or
	// the microphone and Process): the driver takes the nearest it can give
	// safely and Stream.Latency tells what it got. 0 is the lowest one that
	// the device is expected to keep up with.
	Latency time.Duration
	// Cuts says that the stream will be cut ([Cutter]), and soon after it is
	// asked. Keeping what was given where it can be taken back may cost the driver
	// more wakeups, so it does not for the others.
	Cuts bool
	// Yields says that the user started the sound and can start it again, as a
	// player's. Where the system's rule is that such a sound pauses, the stream
	// ends with ErrYielded instead of going on by itself: on a phone, when the
	// headphones it played on go away, which must not make it sound out loud,
	// and when another app took the sound over. The others move and go on.
	Yields bool
	// Name is the stream's name in the system's mixer, App the app's, and
	// AppID its ID, for its icon where the system shows one.
	Name, App, AppID string
	// Process fills the samples to play, or receives the captured ones,
	// interleaved. The slice is valid during the call only.
	Process func(samples []float32)
	// Failed is called at most once, on a goroutine of the driver's, when
	// the stream ends by itself. It may be nil.
	Failed func(error)
}

// Driver opens streams on the system's devices.
type Driver interface {
	// Name is "pulse", "wasapi", "coreaudio", "webaudio", "aaudio"
	// or "fake".
	Name() string
	// OpenOutput and OpenInput open a stream, stopped. A nil Process, or a
	// Format that fails its Check once the zero fields are the device's,
	// is an error. OpenInput blocks while the system asks the user for the
	// permission, where it asks.
	OpenOutput(Config) (Stream, error)
	OpenInput(Config) (Stream, error)
	// Devices lists the devices there are now, the default ones first.
	Devices() ([]Info, error)
	// Watch calls changed, on a goroutine of the driver's and never after
	// stop returned, when the list of Devices changes. changed must not
	// call stop.
	Watch(changed func()) (stop func(), err error)
	// Close closes every stream and the connection to the system.
	Close() error
}

// Info describes a device.
type Info struct {
	// ID names the device in [Config], the same on every start of the app
	// where the system has such a name.
	ID string
	// Name is its name for people, in the system's language.
	Name string
	// Input tells a microphone from a speaker.
	Input bool
	// Default is set for the device that a stream with no Device uses.
	Default bool
	// Format is the device's own format.
	Format pcm.Format
}

// Stream is an open stream.
type Stream interface {
	// Format is the format of the samples of Process.
	Format() pcm.Format
	// Start runs the stream, and Stop pauses it at once: what was buffered
	// and not heard is kept, and is heard first after Start. A started
	// stream ignores Start, a stopped one Stop.
	Start() error
	Stop() error
	// Flush drops what is buffered and was not heard, such as before a
	// seek: the next samples heard are those of the next Process. Those
	// that a Process under way gives are dropped too.
	Flush() error
	// Position is the frame that the speaker plays at the time at, counted
	// from the first one Process gave (dropped ones included), for an
	// output; for an input, the frame captured at the time at. ok is false
	// before the device tells one. It never goes back, and holds while the
	// stream is stopped. After a Flush it goes on over what the device had
	// already taken and jumps to the first frame after the dropped ones when
	// that one is heard.
	Position() (frame int64, at time.Time, ok bool)
	// Latency is the time between Process and the speaker that the stream
	// has now, as the system reports it.
	Latency() time.Duration
	// Stats counts what went wrong.
	Stats() Stats
	// Close stops the stream, dropping what is buffered.
	Close() error
}

// Cutter is an output that can change what it was given while it plays, as far as
// the device has not taken it. The drivers of every system have it; without it,
// or on one opened without Config.Cuts, a change is heard once all that was given
// has played.
type Cutter interface {
	// Cut drops the samples given from a frame on, and calls change with that
	// frame between two calls of Process, on its goroutine. The frames before it
	// are heard, and right after them, without a gap, what the next Process
	// gives: so a sound can fade out from what it was given at that frame. It is
	// as near to what the speaker plays as can be changed safely, some
	// milliseconds ahead, or the number of frames given when nothing can be
	// taken back. The dropped frames count, as those of a Flush, also for
	// Position.
	//
	// It does not wait, and change may run before it returns. It does nothing
	// on a stopped stream, and a Stop before change runs forgets it.
	Cut(change func(frame int64))
}

// Gainer is an output with a volume of its own. The browser's has it, whose
// samples are given long before they are heard: a volume applied to them would
// be late. The others have none, and what plays applies it to the samples.
type Gainer interface {
	// SetGain sets the volume, which is 1 at first, in a ramp of some
	// milliseconds.
	SetGain(v float32)
}

// Stats counts the events of a stream.
type Stats struct {
	// Underruns is how many times the device had no samples in time (an
	// output), or samples were lost because Process was late (an input).
	Underruns int64
	// Moves is how many times the stream went to another device.
	Moves int64
}
