// Package link is what package video needs of package audio's player, which
// it does not export (ADR-341): a video plays its sound on an audio.Player,
// whose clock its frames follow, with a decoder of its own for the sound of
// the container. Package audio sets With, Streamed, Live and Muted in its init, and
// the functions that reach a player when it makes its first one (before
// audio.UsePlayer returns it), so that an app that imports package audio and
// plays nothing does not link the player; their values are of its types, as
// any, since this package is below it.
package link

import (
	"context"
	"io"
	"time"

	"github.com/kuronosu/tela/internal/audio/pcm"
	"github.com/kuronosu/tela/internal/audio/system"
)

// Maker makes the decoder of the sound of a source that package audio does
// not read itself: that of a video.
type Maker struct {
	// Name is what plays, for the messages and the pending items of tests:
	// "video".
	Name string
	// Open returns the decoder of the sound of src, the audio.Source that the
	// player loads, whose data open opens: an io.ReadSeeker, but for a stream
	// (streamed), which is read once. Its errors are told as they are. The decoder may also have a method
	// Nowhere() bool, true when it has no sound to play: the player plays it
	// on no device (device.NewNull), at the time of the system's pacer.
	Open func(ctx context.Context, src any, open func() (io.ReadCloser, error), streamed bool) (pcm.Decoder, io.Closer, error)
	// Sought is called after each Seek of the player, whoever asked for it:
	// the app, or the system's media controls.
	Sought func()
}

var (
	// With returns the audio.Source src whose sound m decodes. The sources
	// of one Maker are equal when their src are.
	With func(src any, m *Maker) any
	// Open opens the data of an audio.Source on the goroutine of sys, as a
	// player does. It and the functions below but Muted are set by the first
	// audio.UsePlayer.
	Open func(src any, ctx context.Context, sys *system.System) (io.ReadCloser, error)
	// Streamed reports whether an audio.Source is a Stream or a Live, which
	// is read once, and Live whether it is a Live, whose sound is opened again
	// after a pause.
	Streamed, Live func(src any) bool
	// Time is the exact time of an *audio.Player, as Player.Time.
	Time func(p any) time.Duration
	// Playing reports whether an *audio.Player plays, or is about to.
	Playing func(p any) bool
	// Observe calls f when something of an *audio.Player changes but the time
	// going on, as Player.observe.
	Observe func(p any, f func()) (stop func())
	// Fail stops an *audio.Player that plays src with an error, as if the load of
	// src had failed: Play loads it again.
	Fail func(p, src any, err error)
	// System is where an *audio.Player plays.
	System func(p any) *system.System
	// Muted is an audio.PlayerOption that starts a player muted.
	Muted func(muted bool) any
)
