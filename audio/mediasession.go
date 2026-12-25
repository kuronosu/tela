package audio

import (
	"errors"
	"math"
	"slices"
	"sync/atomic"
	"time"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/internal/core"
	"github.com/kuronosu/tela/internal/platform"
)

// MediaSession is what the system shows of the sound or the video an app plays,
// as the web's Media Session API does: its "now playing" (the lock screen, the
// media controls of the desktop's shell, a headset's buttons) and what the
// media keys do. [UseMediaSession] shows one, and so does that of package
// video.
type MediaSession struct {
	// Title, Artist and Album are what the system shows. What is empty is the
	// Tags of the player's file, and the Title, else the app's title.
	Title, Artist, Album string
	// Artwork is the cover, a PNG or JPEG file. Empty: the cover of the player's
	// Tags, if it is one of them.
	Artwork []byte
	// OnNext and OnPrevious are called, on the UI thread, when the user asks for
	// the next or the previous one. A nil one is a button that the system
	// does not offer.
	OnNext, OnPrevious func()
	// Shuffle and Repeat are the modes of the app's list, for the system to show,
	// and OnShuffle and OnRepeat are called, on the UI thread, when the user asks
	// for another. A nil one is a control that the system does not offer.
	//
	// They only tell and ask: the order of the list is the app's, in OnNext and
	// OnEnded, and RepeatOne is [Loop].
	//
	//	player := audio.UsePlayer(src, audio.Loop(repeat == audio.RepeatOne), audio.OnEnded(next))
	//	audio.UseMediaSession(player, audio.MediaSession{
	//	    OnNext: next, OnPrevious: previous,
	//	    Shuffle: shuffle, OnShuffle: setShuffle.Set,
	//	    Repeat: repeat, OnRepeat: setRepeat.Set,
	//	})
	//
	// A browser has no such controls.
	Shuffle   bool
	OnShuffle func(shuffle bool)
	Repeat    RepeatMode
	OnRepeat  func(mode RepeatMode)
}

// RepeatMode is what an app plays again at the end, in a [MediaSession].
type RepeatMode int

const (
	// RepeatOff stops at the end of the list.
	RepeatOff RepeatMode = iota
	// RepeatOne plays the same sound again.
	RepeatOne
	// RepeatAll goes on with the start of the list.
	RepeatAll
)

// seekStep is how far the seek buttons go, as the web's default.
const seekStep = 10 * time.Second

// UseMediaSession puts what player plays in the system's media controls, and
// answers the media keys, for as long as the component is mounted and the
// player has a source. The state, the time and the volume are the player's, and
// play, pause, stop and the seeks act on it:
//
//	func Song(p SongProps) tela.Node {
//	    player := audio.UsePlayer(audio.File(p.Path), audio.OnEnded(p.Next))
//	    audio.UseMediaSession(player, audio.MediaSession{
//	        Title: p.Title, Artist: p.Artist,
//	        OnNext: p.Next, OnPrevious: p.Previous,
//	    })
//	    ...
//	}
//
// The system gets the state, the position and the duration when they change
// (a play, a pause, a seek, a new source), not as the sound goes on: it counts
// the time itself. So the session costs nothing while the sound plays. The
// actions are Play, Pause, Stop (a pause and the start), the seeks for a sound
// that has an end, Next, Previous, shuffle and repeat if there are functions
// for them, the player's volume and raising the app's main window.
//
// An app has one session. With several components, those of videos too, it is
// that of the player that was started last, and it goes back to another when it
// is unmounted. On a
// system without sessions, or in a picture of the app (tela snapshot), it does
// nothing. Tests read the session with telatest's App.MediaSession and use the
// keys with SendMediaAction.
func UseMediaSession(player *Player, s MediaSession) {
	if player == nil {
		panic("audio.UseMediaSession: the player is nil; pass that of audio.UsePlayer, such as audio.UseMediaSession(player, audio.MediaSession{Title: \"Midnight Drive\"})")
	}
	w := tela.UseWindow()
	owner := core.CurrentOwner()
	e := tela.UseOnce(func() *mediaEntry { return &mediaEntry{owner: owner} })
	tela.UseMount(func() func() {
		d, ok := core.DesktopOf(w)
		if !ok {
			return nil // a picture of the app
		}
		e.mount(sessionsOf(d))
		return e.unmount
	})
	// After every build, with its latest functions.
	tela.UseEffectDo(func() { e.update(player, s) })
}

// sessionsKey is where an app keeps its sessions (core.Desktop.Local).
type sessionsKey struct{}

func sessionsOf(d core.Desktop) *sessions {
	return d.Local(sessionsKey{}, func() any { return &sessions{d: d} }).(*sessions)
}

// sessions is the media session of an app, which is of one of the components
// that ask for one. The UI thread only touches it.
type sessions struct {
	d       core.Desktop
	entries []*mediaEntry
	order   int // the last number of start and mount
	stop    func()
	sent    *platform.MediaSession // what the system has
	off     bool                   // the system has no sessions
	queued  atomic.Bool            // a sync is on its way
}

// mediaEntry is a mounted UseMediaSession.
type mediaEntry struct {
	owner   core.Owner
	m       *sessions
	player  *Player // of the latest build
	spec    MediaSession
	unwatch func()
	bound   *Player // the one that is watched
	mounted int     // when it was mounted
	started int     // when its player last started, 0: never
	playing bool    // as of the last sync
	stopped bool    // the user stopped it, and it is where it began
}

func (e *mediaEntry) mount(m *sessions) {
	e.m = m
	m.order++
	e.mounted = m.order
	m.entries = append(m.entries, e)
	if m.stop == nil {
		m.stop = m.d.Listen(m.event)
	}
	e.bind()
	m.poke()
}

func (e *mediaEntry) unmount() {
	m := e.m
	if e.unwatch != nil {
		e.unwatch()
		e.unwatch, e.bound = nil, nil
	}
	m.entries = slices.DeleteFunc(m.entries, func(x *mediaEntry) bool { return x == e })
	if len(m.entries) > 0 {
		m.sync()
		return
	}
	m.stop()
	m.stop = nil
	if m.sent != nil && !m.d.Ended() {
		_ = m.d.Services().SetMediaSession(nil)
	}
	m.sent = nil
}

// update takes the latest of the build.
func (e *mediaEntry) update(p *Player, s MediaSession) {
	e.player, e.spec = p, s
	if e.m == nil {
		return // not mounted, or a picture of the app
	}
	e.bind()
	e.m.poke()
}

// bind follows the player.
func (e *mediaEntry) bind() {
	if e.bound == e.player {
		return
	}
	if e.unwatch != nil {
		e.unwatch()
	}
	e.bound = e.player
	e.stopped = false
	if e.bound != nil {
		e.unwatch = e.bound.observe(e.m.poke)
	}
}

// poke asks for a sync on the UI thread, one for all that come before it.
func (m *sessions) poke() {
	if m.queued.CompareAndSwap(false, true) {
		m.d.Post(m.sync) // not to the window of a component, which may close first
	}
}

// pick returns the entry whose player started last, else the one mounted last,
// among those whose player has a source.
func (m *sessions) pick() *mediaEntry {
	var best *mediaEntry
	for _, e := range m.entries {
		if e.player == nil || e.player.t.Load().src.IsZero() {
			continue
		}
		if best == nil || e.started > best.started || e.started == best.started && e.mounted > best.mounted {
			best = e
		}
	}
	return best
}

// sync tells the system what the app plays now.
func (m *sessions) sync() {
	m.queued.Store(false)
	if m.off || m.d.Ended() || len(m.entries) == 0 {
		return
	}
	for _, e := range m.entries {
		// The player that starts is the one to show.
		p := e.player
		if p == nil {
			continue
		}
		playing := p.t.Load().status().playing()
		if playing && !e.playing {
			m.order++
			e.started = m.order
		}
		if playing {
			e.stopped = false
		}
		e.playing = playing
	}
	now := m.d.Now()
	best := m.pick()
	if best == nil {
		if m.sent != nil {
			_ = m.d.Services().SetMediaSession(nil)
			m.sent = nil
		}
		return
	}
	name, _ := best.owner.App()
	s, ready := best.session(name, now)
	if !ready || s.Changes(m.sent, now) == 0 {
		return
	}
	switch err := m.d.Services().SetMediaSession(&s); {
	case err == nil:
		m.sent = &s
	case errors.Is(err, platform.ErrUnsupported):
		m.off = true
	default:
		m.d.Warn("audio.mediasession", func() string {
			return "audio.UseMediaSession: the system did not take the media session: " + err.Error()
		})
	}
}

func (s status) playing() bool { return !s.paused && !s.ended }

// session is what the system is told of e's player at now, and whether it knows
// enough: a source that is loading is not told yet.
func (e *mediaEntry) session(app string, now time.Duration) (s platform.MediaSession, ready bool) {
	p := e.player
	t := p.t.Load()
	t.mu.Lock()
	loaded, failed, stream := t.loaded, t.err != nil, t.streamed()
	t.mu.Unlock()
	if !loaded && !failed && !stream {
		return s, false
	}
	st := t.status()
	var tags Tags
	if st.tags != nil {
		tags = *st.tags
	}
	p.mu.Lock()
	level := float64(p.level())
	p.mu.Unlock()

	s = platform.MediaSession{
		AppName:   app,
		Title:     first(e.spec.Title, tags.Title, app),
		Artist:    first(e.spec.Artist, tags.Artist),
		Album:     first(e.spec.Album, tags.Album),
		State:     platform.MediaPlaying,
		At:        now,
		HasVolume: true,
		Volume:    level,
	}
	if art := artwork(e.spec.Artwork, tags.Cover); art != nil {
		s.Artwork = art
	}
	if d := st.duration; d > 0 && !math.IsInf(d, 0) {
		s.Duration = time.Duration(d * float64(time.Second))
	}
	if !st.playing() || st.waiting || failed {
		// Also without data: only so does the system stop counting the time.
		s.State = platform.MediaPaused
		if e.stopped {
			s.State = platform.MediaNone
		}
	}
	s.Position = p.Time()
	if s.Duration > 0 {
		s.Position = min(s.Position, s.Duration)
	}
	// The key asks to toggle: what is waiting is not paused for the player.
	s.Actions = platform.MediaPlay | platform.MediaPause | platform.MediaToggle | platform.MediaStop | platform.MediaRaise | platform.MediaSetVolume
	if s.Duration > 0 {
		s.Actions |= platform.MediaSeekTo | platform.MediaSeekForward | platform.MediaSeekBackward
	}
	if e.spec.OnNext != nil {
		s.Actions |= platform.MediaNext
	}
	if e.spec.OnPrevious != nil {
		s.Actions |= platform.MediaPrevious
	}
	if e.spec.OnShuffle != nil {
		s.Actions |= platform.MediaSetShuffle
		s.Shuffle = e.spec.Shuffle
	}
	if e.spec.OnRepeat != nil {
		s.Actions |= platform.MediaSetRepeat
		s.Repeat = platform.MediaRepeat(min(max(e.spec.Repeat, RepeatOff), RepeatAll)) // in the same order
	}
	return s, true
}

func first(ss ...string) string {
	for _, s := range ss {
		if s != "" {
			return s
		}
	}
	return ""
}

// artwork returns the first of the images that is a PNG or a JPEG file, the
// only ones the system takes, or nil.
func artwork(images ...[]byte) []byte {
	for _, b := range images {
		if platform.MediaArtworkType(b) != "" {
			return b
		}
	}
	return nil
}

// event does what the user asked of the session with a media key or the
// system's controls, on the UI thread.
func (m *sessions) event(e platform.Event) {
	ev, ok := e.(platform.MediaSessionEvent)
	if !ok {
		return
	}
	cur := m.pick()
	if cur == nil {
		return
	}
	p, spec := cur.player, cur.spec
	step := ev.Offset
	if step == 0 {
		step = seekStep
	}
	switch ev.Action {
	case platform.MediaPlay:
		p.Play()
	case platform.MediaPause:
		p.Pause()
	case platform.MediaToggle:
		p.Toggle()
	case platform.MediaStop:
		p.Pause()
		p.Seek(0)
		cur.stopped = true
	case platform.MediaSeekTo:
		cur.stopped = false
		p.Seek(ev.Position.Seconds())
	case platform.MediaSeekForward:
		cur.stopped = false
		p.Seek((p.Time() + step).Seconds())
	case platform.MediaSeekBackward:
		cur.stopped = false
		p.Seek((p.Time() - step).Seconds())
	case platform.MediaNext:
		if spec.OnNext != nil {
			spec.OnNext()
		}
	case platform.MediaPrevious:
		if spec.OnPrevious != nil {
			spec.OnPrevious()
		}
	case platform.MediaSetShuffle:
		if spec.OnShuffle != nil {
			spec.OnShuffle(ev.Shuffle)
		}
	case platform.MediaSetRepeat:
		if spec.OnRepeat != nil {
			spec.OnRepeat(RepeatMode(ev.Repeat))
		}
	case platform.MediaRaise:
		m.d.Raise(m.d.MainWindow(), "")
	case platform.MediaSetVolume:
		p.SetVolume(ev.Volume)
		if ev.Volume > 0 {
			p.SetMuted(false)
		}
	}
	m.sync()
}
