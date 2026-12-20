package audio

import (
	"math"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/internal/audio/system"
	"github.com/kuronosu/tela/internal/core"
)

// Player plays a sound: the handle of [UsePlayer], with the names of HTML's
// audio element. Its fields are Values that the player sets and the
// application reads: with Get in a build, or in an h.TextFn or a style
// function, which follow them without a build; with Latest in a handler. Do not
// set them: the methods do.
//
// The methods do not wait, and are safe from any goroutine.
type Player struct {
	// CurrentTime is the place of the sound that is heard, in seconds. It
	// changes about ten times a second while it plays; [Player.Time] is exact.
	CurrentTime *tela.Value[float64]
	// Duration is how long the sound lasts, in seconds: 0 until it is known, and
	// +Inf for a stream that does not end or does not say it.
	Duration *tela.Value[float64]
	// Paused is whether it is not playing, nor about to. It is true at first
	// (but with [Autoplay]), and once the sound ended.
	Paused *tela.Value[bool]
	// Ended is whether it stopped because the sound ended.
	Ended *tela.Value[bool]
	// Waiting is whether it should play and has no data yet: it is loading, or
	// the stream is slower than the sound.
	Waiting *tela.Value[bool]
	// Volume is from 0 to 1, where SetVolume left it.
	Volume *tela.Value[float64]
	// Muted is whether it is silenced, without changing Volume.
	Muted *tela.Value[bool]
	// Tags is what the file says about itself: the title, the artist, the cover.
	Tags *tela.Value[Tags]
	// Err is why it does not play, nil if nothing failed: the source cannot be
	// opened or decoded, there is no device. Play tries again.
	Err *tela.Value[error]

	owner core.Owner
	opts  playerOptions // the latest build's (UI thread)
	t     atomic.Pointer[track]

	mu     sync.Mutex
	closed bool
	volume float64
	muted  bool
	shown  status // what the Values say
	fresh  bool   // shown is not known
	saved  *saved // tela dev: to go on with, if the source is the same
	watch  []*observer
}

// saved is what tela dev keeps of a player.
type saved struct {
	Source        string
	Time          float64
	Paused, Ended bool
	Volume        float64
	Muted         bool
}

// PlayerOption is an option of [UsePlayer].
type PlayerOption func(*playerOptions)

type playerOptions struct {
	autoplay, loop bool
	muted          bool // at first: link.Muted, for package video
	volume         float64
	onEnded        func()
	onError        func(error)
	device, name   string
	latency        time.Duration
}

// defaultLatency is that of a player: a sound that is known in advance gains
// nothing from a lower one, which wakes the computer more often.
const defaultLatency = 100 * time.Millisecond

// Autoplay plays a source as soon as it is loaded, if autoplay is true in the
// build that gives it, the first one too. A change of it alone does nothing. A
// queue that starts silent calls Play in an effect instead: see the example of
// UsePlayer.
func Autoplay(autoplay bool) PlayerOption {
	return func(o *playerOptions) { o.autoplay = autoplay }
}

// Loop starts over at the end, without a gap, while loop is true. The player
// does not end then. Turned off, it ends at the end of this time around.
func Loop(loop bool) PlayerOption { return func(o *playerOptions) { o.loop = loop } }

// InitialVolume is the volume of a new player, from 0 to 1 (1 without it).
// [Player.SetVolume] changes it later.
func InitialVolume(v float64) PlayerOption {
	return func(o *playerOptions) { o.volume = clampVolume(v) }
}

// OnEnded calls f on the UI thread when the sound was heard to its end.
func OnEnded(f func()) PlayerOption { return func(o *playerOptions) { o.onEnded = f } }

// OnError calls f on the UI thread with each error that [Player].Err gets.
func OnError(f func(error)) PlayerOption { return func(o *playerOptions) { o.onError = f } }

// OutputDevice plays on the device with the ID, one of [Devices], instead of on
// the default one. "" is the default, which the player follows when the user
// changes it.
func OutputDevice(id string) PlayerOption { return func(o *playerOptions) { o.device = id } }

// Latency is the time between the player and the speaker, about 100 ms
// without it. A change of volume is heard after it; a pause and a seek are heard
// at once whatever it is. A longer one saves energy.
func Latency(d time.Duration) PlayerOption {
	return func(o *playerOptions) {
		if d > 0 {
			o.latency = d
		}
	}
}

// Name is the player's name in the system's volume mixer. Without it, it is the
// title of the recording, or of the app.
func Name(name string) PlayerOption { return func(o *playerOptions) { o.name = name } }

func clampVolume(v float64) float64 {
	if math.IsNaN(v) {
		return 0
	}
	return min(max(v, 0), 1)
}

// UsePlayer returns a player of src, the same one on every build. It closes
// when the component unmounts.
//
//	func Song(p SongProps) tela.Node {
//	    player := audio.UsePlayer(audio.File(p.Path), audio.OnEnded(p.Next))
//	    icon := "Play"
//	    if !player.Paused.Get() {
//	        icon = "Pause"
//	    }
//	    return h.Button(h.OnClick(player.Toggle), h.Text(icon))
//	}
//
// It follows the rules of HTML's audio element:
//
//   - A new src stops the sound and loads the other, paused unless there is
//     [Autoplay]. The volume stays.
//   - It loads a source when it mounts, to know its Duration and Tags, and
//     decodes it as it plays. A [Stream] is opened when it is first played.
//   - Play before there is data plays when there is. Play after the end starts
//     over. Seek goes to the nearest place there is.
//   - Pausing, seeking and changing the volume make no noise.
//   - A player whose device goes away goes on in another, if there is one.
//
// A paused player costs nothing but its memory. Each player mixes with the
// others and with the other apps, so a component can have several.
func UsePlayer(src Source, opts ...PlayerOption) *Player {
	o := playerOptions{volume: 1, latency: defaultLatency}
	for _, f := range opts {
		f(&o)
	}
	owner := core.CurrentOwner()
	p := tela.UseOnce(func() *Player {
		linkPlayer()
		return &Player{owner: owner, volume: o.volume, muted: o.muted, fresh: true}
	})
	// The slots of the Values, whose pointers never change.
	currentTime := tela.UseValue(0.0)
	duration := tela.UseValue(0.0)
	paused := tela.UseValue(!o.autoplay || src.IsZero())
	ended := tela.UseValue(false)
	waiting := tela.UseValue(false)
	volume := tela.UseValue(o.volume)
	muted := tela.UseValue(o.muted)
	tags := tela.UseValue(Tags{})
	failure := tela.UseValue[error](nil)
	if p.CurrentTime == nil {
		p.CurrentTime, p.Duration, p.Paused, p.Ended, p.Waiting = currentTime, duration, paused, ended, waiting
		p.Volume, p.Muted, p.Tags, p.Err = volume, muted, tags, failure
		p.t.Store(newTrack(p, systemOf(owner), Source{}))
	}
	p.opts = o

	tela.UseEffect(func() func() { p.load(src, o); return nil }, src)
	tela.UseEffect(func() func() {
		t := p.t.Load()
		t.setLoop(o.loop)
		t.setConf(o.conf())
		return nil
	}, o.loop, o.conf())
	tela.UseEffect(func() func() { return p.close }, tela.Once)
	return p
}

func (o *playerOptions) conf() outConf { return outConf{o.device, o.name, o.latency} }

// systemOf returns where the app of a component plays.
func systemOf(o core.Owner) *system.System {
	if s, ok := o.Service(system.Key).(*system.System); ok {
		return s
	}
	if !o.Windowed() {
		return system.None // a picture of the app
	}
	return process()
}

// process returns the System of the process. An app that ends with a sound waits
// for its fade. It is a function and not a sync.OnceValue variable: an init
// that makes the closure would link the drivers into every app that imports
// the package.
func process() *system.System {
	processOnce.Do(func() {
		processSys = system.Process()
		core.OnRunEnd(processSys.Rest)
	})
	return processSys
}

var (
	processOnce sync.Once
	processSys  *system.System
)

// load replaces the source.
func (p *Player) load(src Source, o playerOptions) {
	p.mu.Lock()
	old := p.t.Load()
	t := newTrack(p, old.sys, src)
	t.loop, t.conf = o.loop, o.conf()
	t.play = o.autoplay && !src.IsZero()
	old.mu.Lock()
	if old.src.IsZero() && !src.IsZero() {
		// What was asked before there was a source.
		t.play = t.play || old.play
		if src.kind != sourceStream {
			t.goal = old.goal
		}
	}
	old.mu.Unlock()
	if s := p.saved; s != nil {
		p.saved = nil
		p.volume, p.muted = s.Volume, s.Muted
		if s.Source == src.identity() {
			t.goal, t.play, t.ended = s.Time, !s.Paused, s.Ended
			if src.kind == sourceStream {
				t.goal = 0
			}
		}
	}
	t.volume = p.level()
	p.t.Store(t)
	p.Volume.Set(p.volume)
	p.Muted.Set(p.muted)
	p.mu.Unlock()

	old.close(false)
	p.Tags.Set(Tags{})
	p.changed()
	var loading func()
	if src.kind != sourceStream && !src.IsZero() {
		loading = p.owner.Load("the sound " + src.String())
	}
	t.start(loading)
	p.publish(t)
}

func (p *Player) close() {
	p.mu.Lock()
	p.closed = true
	t := p.t.Load()
	p.mu.Unlock()
	t.close(false)
}

// publish sets the Values that changed in the track, if it is the player's, and
// tells the watchers of what is more than the time going on.
func (p *Player) publish(t *track) {
	if p.publishValues(t) {
		p.changed()
	}
}

func (p *Player) publishValues(t *track) (changed bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed || p.t.Load() != t {
		return false
	}
	s, was, all := t.status(), p.shown, p.fresh
	p.shown, p.fresh = s, false
	set(p.CurrentTime, s.time, was.time, all)
	set(p.Duration, s.duration, was.duration, all)
	set(p.Paused, s.paused, was.paused, all)
	set(p.Ended, s.ended, was.ended, all)
	set(p.Waiting, s.waiting, was.waiting, all)
	set(p.Err, s.err, was.err, all)
	// The time going on is not news; going back is (a loop, a seek).
	back := s.time < was.time-0.25
	s.time, was.time = 0, 0
	return all || back || s != was
}

func set[T comparable](v *tela.Value[T], x, was T, all bool) {
	if all || x != was {
		v.Set(x)
	}
}

// tell calls f on the UI thread with the options of the latest build, if t is
// still the player's track then.
func (p *Player) tell(t *track, f func(*playerOptions)) {
	p.owner.Post(func() {
		p.mu.Lock()
		gone := p.closed || p.t.Load() != t
		p.mu.Unlock()
		if !gone {
			f(&p.opts)
		}
	})
}

// do changes the track of the player, whose Values say it at once.
func (p *Player) do(f func(t *track)) {
	t := p.t.Load()
	f(t)
	p.publish(t)
}

// Play plays from where it is, or from the start after the end. If there is no
// data yet it plays when there is; after an error, it tries again.
func (p *Player) Play() { p.do(func(t *track) { t.setPlay(true) }) }

// Pause stops at what is heard, and Play goes on from there.
func (p *Player) Pause() { p.do(func(t *track) { t.setPlay(false) }) }

// Toggle pauses what plays and plays what is paused.
func (p *Player) Toggle() {
	p.do(func(t *track) {
		t.mu.Lock()
		play := !t.play
		t.mu.Unlock()
		t.setPlay(play)
	})
}

// Seek goes to a time, in seconds from the start: before it is the start, and
// past the end, the end. It does nothing to a [Stream].
func (p *Player) Seek(seconds float64) {
	if math.IsNaN(seconds) {
		return
	}
	p.do(func(t *track) { t.setTime(seconds) })
	p.changed() // the time jumps
}

// SetVolume sets the volume, from 0 to 1. It multiplies the samples, as
// HTML's does: half the volume is not half as loud to the ear, but 6 dB less.
func (p *Player) SetVolume(v float64) {
	p.mu.Lock()
	p.volume = clampVolume(v)
	p.Volume.Set(p.volume)
	p.t.Load().setVolume(p.level())
	p.mu.Unlock()
	p.changed()
}

// SetMuted silences the player, which goes on playing, or not any more.
func (p *Player) SetMuted(muted bool) {
	p.mu.Lock()
	p.muted = muted
	p.Muted.Set(muted)
	p.t.Load().setVolume(p.level())
	p.mu.Unlock()
	p.changed()
}

// level is what the samples are multiplied by. p.mu is held.
func (p *Player) level() float32 {
	if p.muted {
		return 0
	}
	return float32(p.volume)
}

// Time is the place of the sound that the speaker plays now, by the clock of
// the device: for what must follow it closely, such as a canvas that draws the
// notes or the words of a song. CurrentTime is enough for a seek bar.
func (p *Player) Time() time.Duration {
	f, rate, goal := p.t.Load().position()
	if rate == 0 {
		return time.Duration(goal * float64(time.Second))
	}
	return Format{Rate: rate, Channels: 1}.Duration(f)
}

// publishTags sets Tags, which the track read from the file, if it is still the
// player's.
func (p *Player) publishTags(t *track, tags Tags) {
	p.mu.Lock()
	current := !p.closed && p.t.Load() == t
	if current {
		p.Tags.Set(tags)
	}
	p.mu.Unlock()
	if current {
		p.changed()
	}
}

// observer is a function that [Player.observe] calls.
type observer struct{ f func() }

// observe calls f, on any goroutine, when something changes in the player that
// is not the time going on: its state, its duration, its source and tags, its
// volume, or the time jumping (a seek, a loop). A media session follows the
// player so. f must not wait. The returned function stops it.
func (p *Player) observe(f func()) (stop func()) {
	w := &observer{f}
	p.mu.Lock()
	p.watch = append(p.watch, w)
	p.mu.Unlock()
	return func() {
		p.mu.Lock()
		defer p.mu.Unlock()
		p.watch = slices.DeleteFunc(p.watch, func(x *observer) bool { return x == w })
	}
}

// changed calls the watchers. p.mu is not held.
func (p *Player) changed() {
	p.mu.Lock()
	if len(p.watch) == 0 {
		p.mu.Unlock()
		return
	}
	ws := slices.Clone(p.watch)
	p.mu.Unlock()
	for _, w := range ws {
		w.f()
	}
}
