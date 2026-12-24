package main

import (
	"slices"
	"sync"
	"time"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/audio"
	"github.com/kuronosu/tela/desktop"
	"github.com/kuronosu/tela/video"
)

// Transport is the state of the player: the queue, the track that is selected
// and the player that plays it: an audio.Player for music, a video.Player for
// a file with a picture. Both exist all the time, as hooks must; the one that
// the track does not need has no source, and waits. The Values below are the
// audio player's; the video player's are shown by kit.Video, which reads them
// itself (a seek bar that builds nothing per tick, as this one).
//
// The audio player's Values are the ones that the screen reads:
//
//   - Player.CurrentTime (seconds, about ten times a second while it plays) is
//     the ValueSource of the seek bar (a kit.Slider): its knob and range read
//     it in paint-phase closures, so a tick of the sound repaints them and
//     nothing is built or laid out. The time label reads it in a TextFn.
//   - Beat counts the seconds that it has played. The seek bar builds on it,
//     once a second, so that the value assistive technologies read
//     (aria-valuenow) is never more than a second old. A seek does not move
//     it, so dragging the bar builds nothing.
//   - Track, Queue and the player's Paused, Duration, Err and Volume are read
//     in component bodies: a change rebuilds the components that show them.
//
// A view reads these Values and calls the methods below; it does not set one.
// A *Transport is created once per player (see useTransport) and is
// comparable, so it can sit in the fields of struct components.
//
// Code that is not a build (event handlers) reads the Values with Latest,
// which applies the changes that are queued but not yet applied; Get is for
// builds, where it also subscribes.
type Transport struct {
	Queue  *tela.Value[[]*Track]
	Track  *tela.Value[int]
	Beat   *tela.Value[int]
	Notice *tela.Value[string] // a problem that is not the player's: a dialog that cannot open
	Player *audio.Player       // the music
	Video  *video.Player       // the video, which kit.Video shows and drives

	autoplay bool // the next source plays when it loads: a track was chosen
	nextID   int
}

// initialQueue is the six pieces, whose tags are read once.
var initialQueue = sync.OnceValue(bundledTracks)

// useTransport is a custom hook: it calls hooks, so it must run in a component
// body, in the same order on every build. startAt is a place of the first
// track, in seconds, to start paused at, and start the track.
func useTransport(start int, startAt float64) *Transport {
	tr := tela.UseOnce(func() *Transport { return &Transport{} })
	// UseValue must be called on every build, in order, even though the
	// Transport itself is created once.
	tr.Queue = tela.UseValue(initialQueue())
	tr.Track = tela.UseValue(start)
	tr.Beat = tela.UseValue(0)
	tr.Notice = tela.UseValue("")

	queue, i := tr.Queue.Get(), tr.Track.Get()
	track := queue[min(i, len(queue)-1)]
	// The player starts paused: an example does not make a sound by itself. A
	// track that is chosen, or that follows another, plays when it loads. The
	// player of the other kind has the zero source, which stops it.
	var music audio.Source
	var clip video.Source
	if track.Video {
		clip = track.VSource
	} else {
		music = track.Source
	}
	tr.Player = audio.UsePlayer(music, audio.InitialVolume(0.7), audio.Autoplay(tr.autoplay && !track.Video), audio.OnEnded(tr.Next))
	tr.Video = video.UsePlayer(clip, video.InitialVolume(0.7), video.Autoplay(tr.autoplay && track.Video), video.OnEnded(tr.Next))
	tela.UseMount(func() func() {
		if startAt > 0 {
			tr.Seek(startAt)
		}
		return nil
	})

	// The system's now playing and the media keys, for music: the session
	// takes an audio.Player, and a video.Player is not one, so a video is not
	// in the system's media controls (the session waits while the audio
	// player has no source).
	audio.UseMediaSession(audio.MediaSession{
		Player: tr.Player, Title: track.Title, Artist: track.Artist, Album: "Tela examples", Artwork: track.Artwork(),
		OnNext: tr.Next, OnPrevious: tr.Prev,
	})
	return tr
}

// Current returns the track that is selected, for a build: it subscribes the
// component to track changes.
func (tr *Transport) Current() *Track {
	queue := tr.Queue.Get()
	return queue[min(tr.Track.Get(), len(queue)-1)]
}

// playing is whether the track that is selected plays, for a build: it
// subscribes to the Paused of the player that the track uses.
func (tr *Transport) playing() bool {
	if tr.Current().Video {
		return !tr.Video.Paused.Get()
	}
	return !tr.Player.Paused.Get()
}

// Select plays track i from its start.
func (tr *Transport) Select(i int) {
	queue, now := tr.Queue.Latest(), tr.Track.Latest()
	cur, next := queue[min(now, len(queue)-1)], queue[i]
	if cur.Video == next.Video && cur.Source == next.Source && cur.VSource == next.VSource { // the player does not load it again
		tr.Seek(0)
		tr.Play()
	}
	if cur.Video != next.Video {
		// The volume is the listener's, not the file's: it goes to the other player.
		if next.Video {
			tr.Video.SetVolume(tr.Player.Volume.Latest())
			tr.Video.SetMuted(tr.Player.Muted.Latest())
		} else {
			tr.Player.SetVolume(tr.Video.Volume.Latest())
			tr.Player.SetMuted(tr.Video.Muted.Latest())
		}
	}
	tr.autoplay = true
	tr.Track.Set(i)
}

// Latest is the track that is selected, for a handler: it does not subscribe.
func (tr *Transport) Latest() *Track {
	queue := tr.Queue.Latest()
	return queue[min(tr.Track.Latest(), len(queue)-1)]
}

// Seek moves the player of the track that is selected, never to its very end.
func (tr *Transport) Seek(seconds float64) {
	if tr.Latest().Video {
		tr.Video.Seek(seconds)
		return
	}
	tr.SeekMusic(seconds)
}

// Play plays the track that is selected.
func (tr *Transport) Play() {
	if tr.Latest().Video {
		tr.Video.Play()
		return
	}
	tr.Player.Play()
}

// Next plays the following track, wrapping around.
func (tr *Transport) Next() { tr.Select((tr.Track.Latest() + 1) % len(tr.Queue.Latest())) }

// Prev restarts the track, or goes to the previous one when it has just
// started (the convention of every player).
func (tr *Transport) Prev() {
	at := tr.Player.Time()
	if tr.Latest().Video {
		at = tr.Video.Time()
	}
	if at > 3*time.Second {
		tr.Seek(0)
		return
	}
	n := len(tr.Queue.Latest())
	tr.Select((tr.Track.Latest() + n - 1) % n)
}

// Toggle plays or pauses.
func (tr *Transport) Toggle() {
	if tr.Latest().Video {
		tr.Video.Toggle()
		return
	}
	tr.Player.Toggle()
}

// SeekMusic moves the audio player to a number of seconds, never to its very
// end: the seek bar of the card calls it.
func (tr *Transport) SeekMusic(seconds float64) {
	end := tr.Player.Duration.Latest()
	if end > 0 {
		seconds = min(seconds, 0.999*end)
	}
	tr.Player.Seek(max(seconds, 0))
}

// CountSecond moves Beat: a second of sound was heard.
func (tr *Transport) CountSecond() { tr.Beat.Update(func(n int) int { return n + 1 }) }

// LearnLength keeps the length of a video, which is known once it loads, and
// shows the queue again: its rows read it.
func (tr *Transport) LearnLength(t *Track, seconds float64) {
	t.Length = seconds
	tr.Queue.Update(func(q []*Track) []*Track { return slices.Clone(q) })
}

// Open asks for files of music or video, to add to the queue.
func (tr *Transport) Open() {
	err := desktop.OpenFiles(func(paths []string, err error) {
		if err != nil {
			tr.Notice.Set("Could not open the files: " + err.Error())
			return
		}
		tr.Add(paths)
	}, desktop.Title("Add music and video"), desktop.Filter("Music and video", "*.mp3", "*.ogg", "*.opus", "*.flac", "*.wav", "*.webm", "*.mkv", "*.mp4", "*.ivf"))
	if err != nil {
		tr.Notice.Set("Could not open the files: " + err.Error() + ". Drop them on the window instead.")
	}
}

// Add puts files at the end of the queue, with their own title, artist and
// cover. Their tags are read off the UI thread, and the tracks appear as they
// are.
func (tr *Transport) Add(paths []string) {
	tr.Notice.Set("")
	base := tr.nextID
	tr.nextID += len(paths)
	go func() {
		for i, p := range paths {
			t := probeFile(p)
			t.ID, t.Look = 100+base+i, looks[(base+i)%len(looks)]
			tela.Post(func() { tr.Queue.Update(func(q []*Track) []*Track { return append(q[:len(q):len(q)], t) }) })
		}
	}()
}
