package telatest

import (
	"strings"
	"time"

	"github.com/kuronosu/tela/internal/platform"
)

// The app's media session in tests (ADR-340): what the OS's media
// controls show, and the user using them.

// MediaSession is the app's media session as the OS's media controls have
// it. Its strings are the web's names.
type MediaSession struct {
	// AppName is the player's name ("": the app ID).
	AppName              string
	Title, Artist, Album string
	// Artwork is the cover, a PNG or JPEG file.
	Artwork []byte
	// State is "none", "paused" or "playing".
	State string
	// Duration is 0 when it is unknown. Position is the one the OS shows
	// now, which moves with the app's clock while State is "playing", at
	// Rate. After a pause it is right to a few milliseconds, the fade of the
	// sound: compare it with some margin.
	Duration, Position time.Duration
	Rate               float64
	// Actions are the ones the app handles, named as SendMediaAction
	// takes them.
	Actions []string
	// Volume is the app's volume, from 0 to 1, when HasVolume.
	HasVolume bool
	Volume    float64
	// Shuffle and Repeat ("off", "one" or "all") are the modes the app tells.
	// The OS shows them when Actions has "setshuffle" and "setrepeat".
	Shuffle bool
	Repeat  string
	// Updates counts the changes the app sent to the OS since the session
	// began. Playing on is none.
	Updates int
}

// MediaSession returns the app's media session after settling the app,
// nil when it has none.
func (a *App) MediaSession() *MediaSession {
	a.tb.Helper()
	a.settleAfter()
	s, updates := a.backend.MediaSession()
	if s == nil {
		return nil
	}
	m := &MediaSession{
		AppName: s.AppName, Title: s.Title, Artist: s.Artist, Album: s.Album, Artwork: s.Artwork,
		State: s.State.String(), Duration: s.Duration, Position: s.PositionAt(a.backend.Now()), Rate: s.Speed(),
		HasVolume: s.HasVolume, Volume: s.Volume, Updates: updates,
		Shuffle: s.Shuffle, Repeat: s.Repeat.String(),
	}
	if s.Actions != 0 {
		m.Actions = strings.Split(s.Actions.String(), "|")
	}
	return m
}

// SendMediaAction asks action of the app's media session as the user does
// with a media key or the OS's media controls, and settles the app:
// "play", "pause", "toggle" (the play/pause key), "stop", "nexttrack",
// "previoustrack", "seekforward", "seekbackward" (both by the app's own
// step) or "raise". Where the app handles "play" and "pause", "toggle" is
// the one that applies, as on every OS. [App.SeekMedia] goes to a
// position. It fails the test when the app has no session or does not
// handle the action.
//
//	app.SendMediaAction("toggle")
func (a *App) SendMediaAction(action string) {
	a.tb.Helper()
	a.mediaEvent("SendMediaAction", func(s *platform.MediaSession) (platform.MediaSessionEvent, bool) {
		for act := platform.MediaPlay; act < platform.MediaSetVolume; act <<= 1 {
			if act.String() == action && act != platform.MediaSeekTo {
				return s.Event(act)
			}
		}
		a.fatalf("SendMediaAction(%q): no such action (play, pause, toggle, stop, nexttrack, previoustrack, seekforward, seekbackward, raise; SeekMedia for seekto)", action)
		return platform.MediaSessionEvent{}, false
	}, action)
}

// SeekMedia moves the playback position of the app's media session to pos
// as the user does in the OS's media controls, and settles the app. It
// fails the test when the app has no session or handles no seek.
func (a *App) SeekMedia(pos time.Duration) {
	a.tb.Helper()
	a.mediaEvent("SeekMedia", func(s *platform.MediaSession) (platform.MediaSessionEvent, bool) {
		return s.SeekTo(pos, a.backend.Now())
	}, "seekto")
}

// SetMediaVolume sets the volume of the app's media session as the user does
// with the volume of the OS's media controls (only MPRIS has one; the others
// never send it), from 0 to 1, and settles the app. It fails the test when the
// app has no session or its session has no volume.
func (a *App) SetMediaVolume(volume float64) {
	a.tb.Helper()
	a.mediaEvent("SetMediaVolume", func(s *platform.MediaSession) (platform.MediaSessionEvent, bool) {
		return platform.MediaSessionEvent{Action: platform.MediaSetVolume, Volume: volume}, s.HasVolume && s.Can(platform.MediaSetVolume)
	}, "setvolume")
}

// SetMediaShuffle asks the app to turn shuffle on or off, as the user does with
// the OS's media controls, and settles the app. It fails the test when the app
// has no session or its session has no shuffle.
func (a *App) SetMediaShuffle(shuffle bool) {
	a.tb.Helper()
	a.mediaEvent("SetMediaShuffle", func(s *platform.MediaSession) (platform.MediaSessionEvent, bool) {
		return platform.MediaSessionEvent{Action: platform.MediaSetShuffle, Shuffle: shuffle}, s.Can(platform.MediaSetShuffle)
	}, "setshuffle")
}

// SetMediaRepeat asks the app to repeat nothing, the track or the list ("off",
// "one", "all"), as the user does with the OS's media controls, and settles the
// app. It fails the test when the app has no session or its session has no
// repeat.
func (a *App) SetMediaRepeat(mode string) {
	a.tb.Helper()
	a.mediaEvent("SetMediaRepeat", func(s *platform.MediaSession) (platform.MediaSessionEvent, bool) {
		for r := platform.MediaRepeatOff; r <= platform.MediaRepeatAll; r++ {
			if r.String() == mode {
				return platform.MediaSessionEvent{Action: platform.MediaSetRepeat, Repeat: r}, s.Can(platform.MediaSetRepeat)
			}
		}
		a.fatalf("SetMediaRepeat(%q): no such mode (off, one, all)", mode)
		return platform.MediaSessionEvent{}, false
	}, "setrepeat")
}

func (a *App) mediaEvent(what string, event func(*platform.MediaSession) (platform.MediaSessionEvent, bool), action string) {
	a.tb.Helper()
	a.mustRun()
	a.settleAfter()
	s, _ := a.backend.MediaSession()
	if s == nil {
		a.fatalf("%s: the app has no media session", what)
	}
	e, ok := event(s)
	if !ok {
		a.fatalf("%s: the app's media session (%s) does not handle %q; its actions: %v", what, s.State, action, s.Actions)
	}
	a.backend.InjectApp(e)
	a.settleAfter()
}
