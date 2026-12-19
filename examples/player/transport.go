package main

import (
	"path/filepath"
	"sync"
	"time"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/audio"
	"github.com/kuronosu/tela/desktop"
)

// Transport is the state of the player: the queue, the track that is selected
// and the audio.Player that plays it. The player's Values are the ones that
// the screen reads:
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
	Player *audio.Player

	autoplay bool // the next source plays when it loads: a track was chosen
	nextID   int
}

// initialQueue is the six pieces, whose tags are read once.
var initialQueue = sync.OnceValue(bundledTracks)

// useTransport is a custom hook: it calls hooks, so it must run in a component
// body, in the same order on every build. startAt is a place of the first
// track, in seconds, to start paused at.
func useTransport(startAt float64) *Transport {
	tr := tela.UseOnce(func() *Transport { return &Transport{} })
	// UseValue must be called on every build, in order, even though the
	// Transport itself is created once.
	tr.Queue = tela.UseValue(initialQueue())
	tr.Track = tela.UseValue(0)
	tr.Beat = tela.UseValue(0)
	tr.Notice = tela.UseValue("")

	queue, i := tr.Queue.Get(), tr.Track.Get()
	track := queue[min(i, len(queue)-1)]
	// The player starts paused: an example does not make a sound by itself. A
	// track that is chosen, or that follows another, plays when it loads.
	tr.Player = audio.UsePlayer(track.Source, audio.InitialVolume(0.7), audio.Autoplay(tr.autoplay), audio.OnEnded(tr.Next))
	tela.UseMount(func() func() {
		if startAt > 0 {
			tr.Player.Seek(startAt)
		}
		return nil
	})

	// The system's now playing and the media keys.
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

// Select plays track i from its start.
func (tr *Transport) Select(i int) {
	queue, now := tr.Queue.Latest(), tr.Track.Latest()
	if queue[i].Source == queue[min(now, len(queue)-1)].Source { // the player does not load it again
		tr.Player.Seek(0)
		tr.Player.Play()
	}
	tr.autoplay = true
	tr.Track.Set(i)
}

// Next plays the following track, wrapping around.
func (tr *Transport) Next() { tr.Select((tr.Track.Latest() + 1) % len(tr.Queue.Latest())) }

// Prev restarts the track, or goes to the previous one when it has just
// started (the convention of every player).
func (tr *Transport) Prev() {
	if tr.Player.Time() > 3*time.Second {
		tr.Player.Seek(0)
		return
	}
	n := len(tr.Queue.Latest())
	tr.Select((tr.Track.Latest() + n - 1) % n)
}

// Toggle plays or pauses.
func (tr *Transport) Toggle() { tr.Player.Toggle() }

// SeekTo moves the player to a number of seconds, never to its very end.
func (tr *Transport) SeekTo(seconds float64) {
	end := tr.Player.Duration.Latest()
	if end > 0 {
		seconds = min(seconds, 0.999*end)
	}
	tr.Player.Seek(max(seconds, 0))
}

// Open asks for files of music, to add to the queue.
func (tr *Transport) Open() {
	err := desktop.OpenFiles(func(paths []string, err error) {
		if err != nil {
			tr.Notice.Set("Could not open the files: " + err.Error())
			return
		}
		tr.Add(paths)
	}, desktop.Title("Add music"), desktop.Filter("Music", "*.mp3", "*.ogg", "*.opus", "*.flac", "*.wav"))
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
			t := probe(audio.File(p), filepath.Base(p))
			t.ID, t.Look = 100+base+i, looks[(base+i)%len(looks)]
			tela.Post(func() { tr.Queue.Update(func(q []*Track) []*Track { return append(q[:len(q):len(q)], t) }) })
		}
	}()
}
