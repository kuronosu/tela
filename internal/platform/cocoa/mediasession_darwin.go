//go:build darwin

package cocoa

import (
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/kuronosu/tela/internal/darwin"
	"github.com/kuronosu/tela/internal/platform"
)

// Media session (platform contract v20, ADR-340): the MediaPlayer
// framework's MPNowPlayingInfoCenter, which the Now Playing controls show,
// and MPRemoteCommandCenter, which the media keys, the controls and the
// headsets send commands through.
//
//   - macOS gives the keys to the app that played last, after the
//     playbackState it sets; nothing else on macOS says that an app plays.
//   - nowPlayingInfo is one dictionary, set whole at a change. The elapsed
//     time in it counts from when it is set, at the playback rate in it (0
//     while paused), so every dictionary has the position of its moment.
//   - The artwork is an object that asks a block for the picture, on a
//     thread of the system's and as late as it wants: the block makes a
//     new NSImage from the bytes, which Go keeps until macOS lets the
//     block go.
//   - A command is shown and sent while it is enabled and has a target.
//     The system gives the skip commands an interval of its own, and may
//     show them in the place of the next and previous ones.
//   - The shuffle and repeat commands have the mode that the controls show, as
//     a property of theirs.
//   - The handlers' thread is not documented: they read the event, and the
//     rest is done on the main thread (onMain).
//
// stopDesktop reaches this code through desktopState.mediaEnd only, so
// that the linker leaves it out of an app that never sets a session.

// mediaCenter is the app's session in macOS, on the main thread.
type mediaCenter struct {
	b        *Backend
	s        *platform.MediaSession
	keys     darwin.MediaPlayerKeys
	artwork  darwin.ID // an MPMediaItemArtwork (+1), or 0
	commands []mediaCommand
}

// mediaCommand is one MPRemoteCommand with its handler, enabled while the
// app has any of the actions in can.
type mediaCommand struct {
	name    string
	command darwin.ID    // the center's
	block   darwin.Block // the handler (+1)
	target  darwin.ID    // what addTargetWithHandler: returned for it (+1)
	can     platform.MediaAction
}

// SetMediaSession shows s in the Now Playing controls, updates it, or
// takes it away.
func (d desktop) SetMediaSession(s *platform.MediaSession) error {
	platform.CheckMediaSession(s)
	desk := &d.b.desk
	if s == nil {
		if desk.mediaEnd != nil {
			desk.mediaEnd()
		}
		return nil
	}
	if d.b.closed {
		return errClosed
	}
	pool := darwin.PoolPush()
	defer darwin.PoolPop(pool)
	if desk.media == nil {
		keys, err := darwin.LoadMediaPlayer()
		if err != nil {
			return fmt.Errorf("cocoa: SetMediaSession: %w: %w", err, platform.ErrUnsupported)
		}
		m := &mediaCenter{b: d.b, keys: keys}
		m.addCommands()
		desk.media, desk.mediaEnd = m, m.end
	}
	c := *s
	desk.media.update(&c)
	return nil
}

func infoCenter() darwin.ID {
	return darwin.SendClass(darwin.GetClass("MPNowPlayingInfoCenter"), darwin.Sel("defaultCenter"))
}

func commandCenter() darwin.ID {
	return darwin.SendClass(darwin.GetClass("MPRemoteCommandCenter"), darwin.Sel("sharedCommandCenter"))
}

// repeatTypes is the MPRepeatType of each MediaRepeat.
var repeatTypes = [...]int{platform.MediaRepeatOff: darwin.MPRepeatTypeOff, platform.MediaRepeatOne: darwin.MPRepeatTypeOne, platform.MediaRepeatAll: darwin.MPRepeatTypeAll}

// end takes the session away.
func (m *mediaCenter) end() {
	pool := darwin.PoolPush()
	defer darwin.PoolPop(pool)
	for _, c := range m.commands {
		darwin.Send(c.command, darwin.Sel("removeTarget:"), c.target)
		darwin.Send(c.command, darwin.Sel("setEnabled:"), false)
		darwin.Release(c.target)
		c.block.Release()
	}
	darwin.Send(infoCenter(), darwin.Sel("setNowPlayingInfo:"), darwin.ID(0))
	darwin.Send(infoCenter(), darwin.Sel("setPlaybackState:"), uint(darwin.MPNowPlayingPlaybackStateStopped))
	darwin.Release(m.artwork)
	m.b.desk.media, m.b.desk.mediaEnd = nil, nil
}

// update sends what changed in s.
func (m *mediaCenter) update(s *platform.MediaSession) {
	now := m.b.Now()
	c := s.Changes(m.s, now)
	if c == 0 {
		return // keeping m.s, so that a slow drift ends as a jump
	}
	m.s = s
	if c&platform.MediaActions != 0 {
		for _, cmd := range m.commands {
			darwin.Send(cmd.command, darwin.Sel("setEnabled:"), s.Can(cmd.can))
		}
	}
	if c&platform.MediaModes != 0 {
		shuffle := darwin.MPShuffleTypeOff
		if s.Shuffle {
			shuffle = darwin.MPShuffleTypeItems
		}
		center := commandCenter()
		darwin.Send(darwin.Send(center, darwin.Sel("changeShuffleModeCommand")), darwin.Sel("setCurrentShuffleType:"), shuffle)
		darwin.Send(darwin.Send(center, darwin.Sel("changeRepeatModeCommand")), darwin.Sel("setCurrentRepeatType:"), repeatTypes[s.Repeat])
	}
	if c&platform.MediaArtwork != 0 {
		darwin.Release(m.artwork)
		m.artwork = newArtwork(s.Artwork)
	}
	if c&^(platform.MediaActions|platform.MediaVolume|platform.MediaAppName|platform.MediaModes) != 0 {
		darwin.Send(infoCenter(), darwin.Sel("setNowPlayingInfo:"), m.info(now))
	}
	if c&platform.MediaStateChange != 0 {
		state := [...]uint{platform.MediaNone: darwin.MPNowPlayingPlaybackStateStopped,
			platform.MediaPaused: darwin.MPNowPlayingPlaybackStatePaused, platform.MediaPlaying: darwin.MPNowPlayingPlaybackStatePlaying}
		darwin.Send(infoCenter(), darwin.Sel("setPlaybackState:"), state[s.State])
	}
}

// info returns the nowPlayingInfo of the session at now, autoreleased.
func (m *mediaCenter) info(now time.Duration) darwin.ID {
	s, d := m.s, darwin.NewDictionary()
	text := func(key darwin.ID, v string) {
		if v != "" {
			darwin.DictionarySet(d, key, darwin.AutoString(v))
		}
	}
	text(m.keys.Title, s.Title)
	text(m.keys.Artist, s.Artist)
	text(m.keys.AlbumTitle, s.Album)
	if m.artwork != 0 {
		darwin.DictionarySet(d, m.keys.Artwork, m.artwork)
	}
	if s.Duration > 0 {
		darwin.DictionarySet(d, m.keys.Duration, darwin.NSNumberFloat(s.Duration.Seconds()))
	}
	rate := 0.0
	if s.State == platform.MediaPlaying {
		rate = s.Speed()
	}
	darwin.DictionarySet(d, m.keys.ElapsedTime, darwin.NSNumberFloat(s.PositionAt(now).Seconds()))
	darwin.DictionarySet(d, m.keys.PlaybackRate, darwin.NSNumberFloat(rate))
	darwin.DictionarySet(d, m.keys.DefaultPlayRate, darwin.NSNumberFloat(s.Speed()))
	return d
}

// newArtwork returns an MPMediaItemArtwork (+1) of an encoded image, or 0
// without one AppKit can read.
func newArtwork(p []byte) darwin.ID {
	img := newImage(p)
	if img == 0 {
		return 0
	}
	size := darwin.SendPoint(img, darwin.Sel("size")) // an NSSize is returned as an NSPoint is
	darwin.Release(img)
	// The block's CGSize is passed as its two doubles on both architectures.
	block := darwin.NewBlock(func(_ darwin.Block, _, _ float64) darwin.ID {
		return darwin.Send(newImage(p), darwin.Sel("autorelease"))
	})
	defer block.Release()
	return darwin.Send(darwin.SendClass(darwin.GetClass("MPMediaItemArtwork"), sel.alloc),
		darwin.Sel("initWithBoundsSize:requestHandler:"), darwin.CGSize{Width: size.X, Height: size.Y}, block)
}

// newImage returns an NSImage (+1) of an encoded image, or 0. Safe from
// any thread.
func newImage(p []byte) darwin.ID {
	if len(p) == 0 {
		return 0
	}
	data := darwin.NSData(p)
	defer darwin.Release(data)
	return darwin.Send(darwin.SendClass(darwin.GetClass("NSImage"), sel.alloc), darwin.Sel("initWithData:"), data)
}

// addCommands gives the command center its handlers.
func (m *mediaCenter) addCommands() {
	center := commandCenter()
	// value reads what event needs of the command's event, on the thread of the
	// handler; it may be nil.
	add := func(property string, can platform.MediaAction, event func(v float64) (platform.MediaSessionEvent, bool), value func(e darwin.ID) float64) {
		cmd := darwin.Send(center, darwin.Sel(property))
		block := darwin.NewBlock(func(_ darwin.Block, e darwin.ID) int {
			v := 0.0
			if value != nil {
				v = value(e)
			}
			m.b.onMain(func() {
				if m.b.desk.media != m || m.s == nil {
					return // the session ended meanwhile
				}
				if ev, ok := event(v); ok {
					m.b.appEvent(ev)
				}
			})
			return darwin.MPRemoteCommandHandlerStatusSuccess
		})
		target := darwin.Retain(darwin.Send(cmd, darwin.Sel("addTargetWithHandler:"), block))
		m.commands = append(m.commands, mediaCommand{property, cmd, block, target, can})
	}
	action := func(property string, a, can platform.MediaAction) {
		add(property, can, func(float64) (platform.MediaSessionEvent, bool) { return m.s.Event(a) }, nil)
	}
	seconds := func(property string) func(darwin.ID) float64 {
		return func(e darwin.ID) float64 { return darwin.SendFloat(e, darwin.Sel(property)) }
	}
	mode := func(property string) func(darwin.ID) float64 { // an NSInteger
		return func(e darwin.ID) float64 { return float64(darwin.SendInt(e, darwin.Sel(property))) }
	}
	action("playCommand", platform.MediaPlay, platform.MediaPlay|platform.MediaToggle)
	action("pauseCommand", platform.MediaPause, platform.MediaPause|platform.MediaToggle)
	action("togglePlayPauseCommand", platform.MediaToggle, platform.MediaPlay|platform.MediaPause|platform.MediaToggle)
	action("stopCommand", platform.MediaStop, platform.MediaStop)
	action("nextTrackCommand", platform.MediaNext, platform.MediaNext)
	action("previousTrackCommand", platform.MediaPrevious, platform.MediaPrevious)
	skip := func(property string, a platform.MediaAction) {
		add(property, a, func(v float64) (platform.MediaSessionEvent, bool) {
			e, ok := m.s.Event(a)
			e.Offset = max(mediaSeconds(v), 0)
			return e, ok
		}, seconds("interval")) // of an MPSkipIntervalCommandEvent
	}
	skip("skipForwardCommand", platform.MediaSeekForward)
	skip("skipBackwardCommand", platform.MediaSeekBackward)
	add("changePlaybackPositionCommand", platform.MediaSeekTo|platform.MediaSeekForward|platform.MediaSeekBackward,
		func(v float64) (platform.MediaSessionEvent, bool) { return m.s.SeekTo(mediaSeconds(v), m.b.Now()) },
		seconds("positionTime")) // of an MPChangePlaybackPositionCommandEvent
	add("changeShuffleModeCommand", platform.MediaSetShuffle, func(v float64) (platform.MediaSessionEvent, bool) {
		e, ok := m.s.Event(platform.MediaSetShuffle)
		e.Shuffle = int(v) != darwin.MPShuffleTypeOff
		return e, ok
	}, mode("shuffleType")) // of an MPChangeShuffleModeCommandEvent
	add("changeRepeatModeCommand", platform.MediaSetRepeat, func(v float64) (platform.MediaSessionEvent, bool) {
		e, ok := m.s.Event(platform.MediaSetRepeat)
		i := slices.Index(repeatTypes[:], int(v))
		e.Repeat = platform.MediaRepeat(max(i, 0))
		return e, ok && i >= 0
	}, mode("repeatType")) // of an MPChangeRepeatModeCommandEvent
}

// mediaSeconds converts an NSTimeInterval, 0 for one out of range.
func mediaSeconds(s float64) time.Duration {
	if !(math.Abs(s) < 1e9) {
		return 0
	}
	return time.Duration(s * float64(time.Second))
}
