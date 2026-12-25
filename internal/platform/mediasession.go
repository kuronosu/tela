package platform

import (
	"bytes"
	"math"
	"strings"
	"time"
)

// Media sessions (platform contract v20, ADR-340): what the app plays,
// shown by the OS's media controls (MPRIS on Linux, the System Media
// Transport Controls on Windows, Now Playing on macOS), and the media
// keys. The model is the web's Media Session API. See "Media session" in
// the package documentation.

// MediaState is the playback state of a [MediaSession].
type MediaState uint8

const (
	// MediaNone: nothing plays (stopped, or not started).
	MediaNone MediaState = iota
	MediaPaused
	MediaPlaying
)

var mediaStateNames = [...]string{"none", "paused", "playing"}

func (s MediaState) String() string {
	if int(s) < len(mediaStateNames) {
		return mediaStateNames[s]
	}
	return "MediaState(invalid)"
}

// MediaRepeat is what a [MediaSession] plays again at the end.
type MediaRepeat uint8

const (
	MediaRepeatOff MediaRepeat = iota
	// MediaRepeatOne: the track.
	MediaRepeatOne
	// MediaRepeatAll: the list.
	MediaRepeatAll
)

var mediaRepeatNames = [...]string{"off", "one", "all"}

func (r MediaRepeat) String() string {
	if int(r) < len(mediaRepeatNames) {
		return mediaRepeatNames[r]
	}
	return "MediaRepeat(invalid)"
}

// MediaAction is something the user asks of a media session with the
// OS's media controls or a media key: one value in a [MediaSessionEvent],
// a set of them (or'ed) in [MediaSession].Actions.
type MediaAction uint16

const (
	MediaPlay MediaAction = 1 << iota
	MediaPause
	// MediaToggle plays or pauses, whichever applies. An app that handles
	// MediaPlay and MediaPause need not list it: the OS's play/pause key
	// is then one of them, by the session's State.
	MediaToggle
	MediaStop
	MediaNext
	MediaPrevious
	// MediaSeekTo goes to MediaSessionEvent.Position.
	MediaSeekTo
	// MediaSeekForward and MediaSeekBackward move by
	// MediaSessionEvent.Offset, or by the app's own step when it is 0.
	MediaSeekForward
	MediaSeekBackward
	// MediaRaise asks the app to show itself (MPRIS's Raise); the layers
	// above activate a window.
	MediaRaise
	// MediaSetVolume sets the app's volume to MediaSessionEvent.Volume
	// (MPRIS only; see MediaSession.HasVolume).
	MediaSetVolume
	// MediaSetShuffle and MediaSetRepeat set MediaSessionEvent.Shuffle and
	// Repeat (contract v28; the web has neither).
	MediaSetShuffle
	MediaSetRepeat

	mediaActionEnd
)

// mediaActionNames follows the order of the constants, with the names of
// the web's MediaSessionAction where it has the action.
var mediaActionNames = [...]string{"play", "pause", "toggle", "stop", "nexttrack", "previoustrack",
	"seekto", "seekforward", "seekbackward", "raise", "setvolume",
	"setshuffle", "setrepeat"}

// String returns the names of the actions in a, joined by "|".
func (a MediaAction) String() string {
	if a == 0 || a >= mediaActionEnd {
		return "MediaAction(invalid)"
	}
	var names []string
	for i, n := range mediaActionNames {
		if a&(1<<i) != 0 {
			names = append(names, n)
		}
	}
	return strings.Join(names, "|")
}

// MediaSession is what the app plays, as the OS's media controls show it
// ([Desktop.SetMediaSession]).
type MediaSession struct {
	// AppName is the player's name for people, where the OS does not find
	// it from the app ID (MPRIS's Identity); "": the app ID.
	AppName string

	Title, Artist, Album string

	// Artwork is the cover as an encoded image, PNG or JPEG
	// ([MediaArtworkType]); empty: none. The backend keeps it without a
	// copy, so it must not be modified afterwards.
	Artwork []byte

	State MediaState

	// Duration is the length of what plays; 0: unknown, or a live stream.
	Duration time.Duration
	// Position is the playback position at the time At of [Backend.Now]'s
	// clock, and Rate the speed it moves at while State is MediaPlaying
	// (0: 1, the normal speed). The OS works the position out from them
	// ([MediaSession.PositionAt]), so a session is set again when it jumps
	// or changes speed, never as it plays.
	Position time.Duration
	At       time.Duration
	Rate     float64

	// Actions are the ones the app handles: the OS shows and sends only
	// those (or others it can express with them; see [MediaSession.Event]).
	Actions MediaAction

	// HasVolume gives the OS the app's volume, from 0 to 1, with
	// MediaSetVolume in Actions when the OS may set it. MPRIS only.
	HasVolume bool
	Volume    float64

	// Shuffle and Repeat are the modes of the app's list (contract v28). The
	// OS shows each while MediaSetShuffle or MediaSetRepeat is in Actions.
	Shuffle bool
	Repeat  MediaRepeat
}

// MediaSessionEvent is delivered, with a nil Window, when the user asks
// something of the app's media session ([Desktop.SetMediaSession]) with
// the OS's media controls or a media key. Action is one of the session's
// Actions. The app carries it out and sets the session again: the backend
// changes nothing by itself.
type MediaSessionEvent struct {
	Action MediaAction
	// Position is where to go, for MediaSeekTo: from 0 to the session's
	// Duration, when it is known.
	Position time.Duration
	// Offset is how far to move, for MediaSeekForward and
	// MediaSeekBackward; never negative. 0: the app's own step.
	Offset time.Duration
	// Volume is the new volume, from 0 to 1, for MediaSetVolume.
	Volume float64
	// Shuffle is the new mode, for MediaSetShuffle, and Repeat, for
	// MediaSetRepeat.
	Shuffle bool
	Repeat  MediaRepeat
}

// MediaArtworkType returns the MIME type of an artwork by its signature,
// "image/png" or "image/jpeg", or "" for data a MediaSession cannot have.
func MediaArtworkType(p []byte) string {
	switch {
	case bytes.HasPrefix(p, []byte("\x89PNG\r\n\x1a\n")):
		return "image/png"
	case bytes.HasPrefix(p, []byte("\xff\xd8\xff")):
		return "image/jpeg"
	}
	return ""
}

// CheckMediaSession panics with an actionable message if s (not nil) has
// an invalid State or Repeat, a negative Duration or Position, a Rate or
// Volume out of range, unknown Actions, or an Artwork that is neither PNG nor JPEG.
func CheckMediaSession(s *MediaSession) {
	switch {
	case s == nil:
	case s.State > MediaPlaying:
		panicf("platform: SetMediaSession: invalid State %d; use MediaNone, MediaPaused or MediaPlaying", s.State)
	case s.Repeat > MediaRepeatAll:
		panicf("platform: SetMediaSession: invalid Repeat %d; use MediaRepeatOff, MediaRepeatOne or MediaRepeatAll", s.Repeat)
	case s.Duration < 0 || s.Position < 0:
		panicf("platform: SetMediaSession: Duration %v, Position %v; neither can be negative (an unknown duration is 0)", s.Duration, s.Position)
	case !(s.Rate >= 0 && s.Rate <= 100):
		panicf("platform: SetMediaSession: Rate is %v; give the playback speed, from 0 (the normal speed, like 1) to 100; a paused session has State MediaPaused", s.Rate)
	case !(s.Volume >= 0 && s.Volume <= 1):
		panicf("platform: SetMediaSession: Volume is %v; it goes from 0 to 1", s.Volume)
	case s.Actions >= mediaActionEnd:
		panicf("platform: SetMediaSession: unknown bits in Actions %#x", uint16(s.Actions))
	case s.Actions&MediaSetVolume != 0 && !s.HasVolume:
		panicf("platform: SetMediaSession: Actions has MediaSetVolume and HasVolume is false; give the Volume too")
	case len(s.Artwork) > 0 && MediaArtworkType(s.Artwork) == "":
		panicf("platform: SetMediaSession: Artwork is neither a PNG nor a JPEG file; encode the image as one of them")
	}
}

// CheckMediaSessionEvent describes what is wrong with e, or returns "".
func CheckMediaSessionEvent(e MediaSessionEvent) string {
	switch {
	case e.Action == 0 || e.Action >= mediaActionEnd || e.Action&(e.Action-1) != 0:
		return "Action is not one of the MediaAction values"
	case e.Position < 0 || e.Position != 0 && e.Action != MediaSeekTo:
		return "Position is negative, or set without MediaSeekTo"
	case e.Offset < 0 || e.Offset != 0 && e.Action&(MediaSeekForward|MediaSeekBackward) == 0:
		return "Offset is negative, or set without MediaSeekForward or MediaSeekBackward"
	case !(e.Volume >= 0 && e.Volume <= 1) || e.Volume != 0 && e.Action != MediaSetVolume:
		return "Volume is not from 0 to 1, or set without MediaSetVolume"
	case e.Shuffle && e.Action != MediaSetShuffle:
		return "Shuffle is set without MediaSetShuffle"
	case e.Repeat > MediaRepeatAll || e.Repeat != 0 && e.Action != MediaSetRepeat:
		return "Repeat is not one of the MediaRepeat values, or set without MediaSetRepeat"
	}
	return ""
}

// Speed returns s.Rate, with 1 for 0.
func (s *MediaSession) Speed() float64 {
	if s.Rate == 0 {
		return 1
	}
	return s.Rate
}

// PositionAt returns the position at the time now of [Backend.Now]'s
// clock: Position, moved on at Rate since At while the session plays,
// within 0 and the Duration.
func (s *MediaSession) PositionAt(now time.Duration) time.Duration {
	p := s.Position
	if s.State == MediaPlaying {
		p += time.Duration(float64(now-s.At) * s.Speed())
	}
	return s.clamp(p)
}

func (s *MediaSession) clamp(p time.Duration) time.Duration {
	if s.Duration > 0 {
		p = min(p, s.Duration)
	}
	return max(p, 0)
}

// Can reports whether the app handles any of the actions in a.
func (s *MediaSession) Can(a MediaAction) bool { return s.Actions&a != 0 }

// Event returns the event that carries out a with the actions the app
// handles, and whether there is one: a itself; for MediaToggle without
// it, MediaPause while the session plays and else MediaPlay; for
// MediaPlay and MediaPause without them, MediaToggle when it would do
// that. Every backend sends what the OS asks through Event, SeekBy and
// SeekTo, so an app sees the same events on each.
func (s *MediaSession) Event(a MediaAction) (MediaSessionEvent, bool) {
	playing := s.State == MediaPlaying
	if !s.Can(a) {
		switch {
		case a == MediaToggle && playing:
			a = MediaPause
		case a == MediaToggle:
			a = MediaPlay
		case a == MediaPlay && !playing, a == MediaPause && playing:
			a = MediaToggle
		}
	}
	return MediaSessionEvent{Action: a}, s.Can(a)
}

// SeekBy returns the event that moves the position by offset, forward or
// backward: MediaSeekForward or MediaSeekBackward, or else MediaSeekTo
// from the position at now.
func (s *MediaSession) SeekBy(offset, now time.Duration) (MediaSessionEvent, bool) {
	switch {
	case offset == 0:
	case offset > 0 && s.Can(MediaSeekForward):
		return MediaSessionEvent{Action: MediaSeekForward, Offset: offset}, true
	case offset < 0 && offset != math.MinInt64 && s.Can(MediaSeekBackward):
		return MediaSessionEvent{Action: MediaSeekBackward, Offset: -offset}, true
	case s.Can(MediaSeekTo):
		pos := s.PositionAt(now)
		if offset > math.MaxInt64-pos {
			offset = math.MaxInt64 - pos
		}
		return MediaSessionEvent{Action: MediaSeekTo, Position: s.clamp(pos + offset)}, true
	}
	return MediaSessionEvent{}, false
}

// SeekTo returns the event that moves the position to pos: MediaSeekTo,
// or else MediaSeekForward or MediaSeekBackward by the distance from the
// position at now.
func (s *MediaSession) SeekTo(pos, now time.Duration) (MediaSessionEvent, bool) {
	pos = s.clamp(pos)
	if s.Can(MediaSeekTo) {
		return MediaSessionEvent{Action: MediaSeekTo, Position: pos}, true
	}
	return s.SeekBy(pos-s.PositionAt(now), now)
}

// MediaChange is a set of the parts of a session that changed.
type MediaChange uint16

const (
	// MediaTrack: the title, artist or album.
	MediaTrack MediaChange = 1 << iota
	MediaArtwork
	MediaStateChange
	MediaDuration
	// MediaJump: the position is not where the old session's leads to.
	MediaJump
	MediaRate
	MediaActions
	MediaVolume
	MediaAppName
	// MediaModes: Shuffle or Repeat.
	MediaModes
)

// mediaJump is how far a position may be from the one the OS works out
// before it is a jump: more than the latency an app's clock reads with,
// less than a step of any player.
const mediaJump = 250 * time.Millisecond

// Changes returns what differs in s from old, the session the OS has
// (nil: everything), at the time now. Setting the same values again, or
// the position playback has reached since, is no change.
func (s *MediaSession) Changes(old *MediaSession, now time.Duration) MediaChange {
	if old == nil {
		return ^MediaChange(0)
	}
	var c MediaChange
	set := func(b MediaChange, changed bool) {
		if changed {
			c |= b
		}
	}
	set(MediaTrack, s.Title != old.Title || s.Artist != old.Artist || s.Album != old.Album)
	set(MediaArtwork, !bytes.Equal(s.Artwork, old.Artwork))
	set(MediaStateChange, s.State != old.State)
	set(MediaDuration, s.Duration != old.Duration)
	d := s.PositionAt(now) - old.PositionAt(now)
	set(MediaJump, d > mediaJump || d < -mediaJump)
	set(MediaRate, s.Speed() != old.Speed())
	set(MediaActions, s.Actions != old.Actions)
	set(MediaVolume, s.HasVolume != old.HasVolume || s.Volume != old.Volume)
	set(MediaAppName, s.AppName != old.AppName)
	set(MediaModes, s.Shuffle != old.Shuffle || s.Repeat != old.Repeat)
	return c
}
