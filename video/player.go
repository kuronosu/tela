package video

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/audio"
	"github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/internal/audio/link"
	"github.com/kuronosu/tela/internal/audio/pcm"
	"github.com/kuronosu/tela/internal/core"
)

// Player plays a video: the handle of [UsePlayer], with the names of HTML's
// video element, and those of audio.Player. Its fields are Values that the
// player sets and the application reads: with Get in a build, or in an
// h.TextFn or a style function, which follow them without a build; with
// Latest in a handler. Do not set them: the methods do.
//
// [Player.View] shows its frames. The methods do not wait, and are safe from
// any goroutine.
type Player struct {
	// CurrentTime is the place of the video that is heard and shown, in
	// seconds. It changes about ten times a second while it plays;
	// [Player.Time] is exact.
	CurrentTime *tela.Value[float64]
	// Duration is how long the video lasts, in seconds: 0 until it is known,
	// and +Inf for a stream that does not say it.
	Duration *tela.Value[float64]
	// Paused is whether it is not playing, nor about to. It is true at first
	// (but with [Autoplay]), and once the video ended.
	Paused *tela.Value[bool]
	// Ended is whether it stopped because the video ended.
	Ended *tela.Value[bool]
	// Waiting is whether it should play and has no data yet.
	Waiting *tela.Value[bool]
	// Volume is from 0 to 1, where SetVolume left it.
	Volume *tela.Value[float64]
	// Muted is whether its sound is silenced, without changing Volume. A muted
	// video plays at the same pace.
	Muted *tela.Value[bool]
	// VideoWidth and VideoHeight are the size of its picture, in pixels, as
	// it is meant to be shown, turned as the file says: 0 until it is known, and
	// for a file without video.
	VideoWidth, VideoHeight *tela.Value[int]
	// Tags is what the file says about itself: its title.
	Tags *tela.Value[Tags]
	// Err is why it does not play, nil if nothing failed: the source cannot be
	// opened, or nothing decodes its codec. Play tries again.
	Err *tela.Value[error]

	sound *audio.Player
	tex   *tela.Texture
	e     *engine
	maker *link.Maker
}

// State is the Values of a Player that a controller follows, and what
// [Player.State] returns. It is an alias of an unnamed struct type, which
// kit.VideoState is an alias of too: the two are the same type, so that
// kit.Video takes a Player through an interface without importing this
// package. Keep the two declarations the same.
type State = struct {
	CurrentTime, Duration *tela.Value[float64]
	Paused, Ended         *tela.Value[bool]
	Waiting, Muted        *tela.Value[bool]
	Volume                *tela.Value[float64]
	VideoWidth            *tela.Value[int]
	Err                   *tela.Value[error]
}

// State returns the Values that kit.Video follows: the same ones as the
// fields of the player.
func (p *Player) State() State {
	return State{
		CurrentTime: p.CurrentTime, Duration: p.Duration, Paused: p.Paused, Ended: p.Ended,
		Waiting: p.Waiting, Muted: p.Muted, Volume: p.Volume, VideoWidth: p.VideoWidth, Err: p.Err,
	}
}

// Tags are what a file says about itself (its Title, Artist and Album), as
// in package audio.
type Tags = audio.Tags

// PlayerOption is an option of [UsePlayer].
type PlayerOption func(*options)

type options struct {
	autoplay, loop, muted bool
	audio                 []audio.PlayerOption
}

// Autoplay plays a source as soon as it is loaded, if autoplay is true in the
// build that gives it, the first one too. A change of it alone does nothing.
func Autoplay(autoplay bool) PlayerOption {
	return func(o *options) { o.autoplay = autoplay }
}

// Loop starts over at the end, without a gap, while loop is true. The player
// does not end then. Turned off, it ends at the end of this time around. A
// [Stream] does not loop.
func Loop(loop bool) PlayerOption { return func(o *options) { o.loop = loop } }

// Muted starts the player muted, as HTML's muted attribute: a video that
// plays by itself ([Autoplay]) usually is. [Player.SetMuted] changes it later.
func Muted(muted bool) PlayerOption { return func(o *options) { o.muted = muted } }

// InitialVolume is the volume of a new player, from 0 to 1 (1 without it).
// [Player.SetVolume] changes it later.
func InitialVolume(v float64) PlayerOption {
	return func(o *options) { o.audio = append(o.audio, audio.InitialVolume(v)) }
}

// OnEnded calls f on the UI thread when the video was played to its end.
func OnEnded(f func()) PlayerOption {
	return func(o *options) { o.audio = append(o.audio, audio.OnEnded(f)) }
}

// OnError calls f on the UI thread with each error that [Player].Err gets.
func OnError(f func(error)) PlayerOption {
	return func(o *options) { o.audio = append(o.audio, audio.OnError(f)) }
}

// OutputDevice plays the sound on the device with the ID, one of
// audio.Devices, instead of on the default one.
func OutputDevice(id string) PlayerOption {
	return func(o *options) { o.audio = append(o.audio, audio.OutputDevice(id)) }
}

// Name is the player's name in the system's volume mixer. Without it, it is
// the title of the video, or of the app.
func Name(name string) PlayerOption {
	return func(o *options) { o.audio = append(o.audio, audio.Name(name)) }
}

// UsePlayer returns a player of src, the same one on every build. It closes
// when the component unmounts.
//
//	func Clip(p ClipProps) tela.Node {
//	    v := video.UsePlayer(video.File(p.Path))
//	    return h.Div(Class("flex flex-col gap-2"),
//	        v.View(Class("w-full rounded-lg bg-black")),
//	        h.Button(h.OnClick(v.Toggle), h.Text("Play / Pause")))
//	}
//
// It follows the rules of HTML's video element, and those of
// audio.UsePlayer:
//
//   - A new src stops the video and loads the other, paused unless there is
//     [Autoplay]. The volume stays.
//   - It loads a source when it mounts, and shows its first frame. A [Stream]
//     is opened when it is first played.
//   - Play before there is data plays when there is. Play after the end starts
//     over. Seek shows the frame of that time, also while paused.
//   - The sound is the clock: a frame is shown when the speaker plays its
//     time, and a late one is dropped. A muted video goes on at that pace; one
//     without sound, or without a device to play it on, follows the
//     computer's clock.
//
// The screen stays on while it plays, as in a browser, where the system lets an
// app ask for it (desktop.UseKeepAwake): not for one that is muted and loops,
// which nobody watches.
//
// A paused player costs nothing but its memory: no goroutine, no timer. One
// that plays decodes up to 200 ms of frames ahead.
func UsePlayer(src Source, opts ...PlayerOption) *Player {
	var o options
	for _, f := range opts {
		f(&o)
	}
	owner := core.CurrentOwner()
	w := tela.UseWindow()
	tex := tela.UseTexture()
	width := tela.UseValue(0)
	height := tela.UseValue(0)
	p := tela.UseOnce(func() *Player {
		p := &Player{tex: tex, VideoWidth: width, VideoHeight: height}
		p.e = newEngine(owner, tex, width, height)
		p.maker = &link.Maker{Name: "video", Open: p.e.openSound, Sought: p.e.sought}
		return p
	})
	as := link.With(src.a, p.maker).(audio.Source)
	// The engine knows the source and the loop before the player of the
	// sound loads and loops (the effects run in this order): the session of
	// the load finds the source it is for, and the sound decoder knows the
	// start of a loop from that of a replay.
	tela.UseEffect(func() func() { p.e.setSource(as); return nil }, as)
	tela.UseEffect(func() func() { p.e.setLoop(o.loop); return nil }, o.loop)
	sound := audio.UsePlayer(as, append(o.audio,
		audio.Autoplay(o.autoplay),
		audio.Loop(o.loop && !link.Streamed(as)),
		link.Muted(o.muted).(audio.PlayerOption))...)
	if p.sound == nil {
		p.sound = sound
		p.CurrentTime, p.Duration, p.Paused, p.Ended = sound.CurrentTime, sound.Duration, sound.Paused, sound.Ended
		p.Waiting, p.Volume, p.Muted, p.Tags, p.Err = sound.Waiting, sound.Volume, sound.Muted, sound.Tags, sound.Err
		p.e.attach(sound)
	}
	tela.UseEffect(func() func() {
		// What the player of the sound does wakes the engine: a new source
		// once it plays it, a seek, play and pause.
		stop := link.Observe(sound, p.e.work.Poke)
		p.e.work.Poke()
		return func() {
			stop()
			p.e.close()
		}
	}, tela.Once)
	tela.UseEffect(func() func() {
		d, ok := core.DesktopOf(w)
		if !ok {
			return nil // a picture of the app
		}
		a := &awake{d: d, watched: func() bool {
			return link.Playing(sound) && !(o.loop && sound.Muted.Get())
		}}
		stop := link.Observe(sound, a.poke)
		a.poke()
		return func() {
			stop()
			a.close()
		}
	}, o.loop)
	return p
}

// View shows the frames of the video: an h.Texture, fitted in its box with
// object-contain, whose ratio is that of the video once it is known (an
// aspect-[W/H] class), so that one size, such as w-full, sizes it. Its props
// go after these, and replace them: an aspect-* or object-* class of the
// application's wins.
//
//	v.View(Class("w-full rounded-lg bg-black"), AriaLabel("Trailer"))
//
// Before the first frame it shows its background. Call it in the build of a
// component: it follows VideoWidth and VideoHeight.
func (p *Player) View(props ...tela.Child) tela.Node {
	all := make([]tela.Child, 0, len(props)+2)
	all = append(all, h.Class("object-contain"))
	if w, ht := p.VideoWidth.Get(), p.VideoHeight.Get(); w > 0 && ht > 0 {
		all = append(all, h.Class(fmt.Sprintf("aspect-[%d/%d]", w, ht)))
	}
	return h.Texture(p.tex, append(all, props...)...)
}

// Texture is the texture that the frames are submitted to, for an element of
// the application's own: h.Texture(p.Texture(), ...).
func (p *Player) Texture() *tela.Texture { return p.tex }

// Play plays from where it is, or from the start after the end. If there is no
// data yet it plays when there is; after an error, it tries again.
func (p *Player) Play() { p.sound.Play() }

// Pause stops at what is heard and shown, and Play goes on from there.
func (p *Player) Pause() { p.sound.Pause() }

// Toggle pauses what plays and plays what is paused.
func (p *Player) Toggle() { p.sound.Toggle() }

// Seek goes to a time, in seconds from the start: before it is the start, and
// past the end, the end. The frame of that time is shown, also while paused,
// and the sound starts with it. It does nothing to a [Stream] or a [Live].
func (p *Player) Seek(seconds float64) { p.sound.Seek(seconds) }

// SetVolume sets the volume of the sound, from 0 to 1.
func (p *Player) SetVolume(v float64) { p.sound.SetVolume(v) }

// SetMuted silences the sound, which goes on playing, or not any more.
func (p *Player) SetMuted(muted bool) { p.sound.SetMuted(muted) }

// Time is the place of the video that the speaker plays now, which the frames
// follow, by the clock of the device.
func (p *Player) Time() time.Duration { return p.sound.Time() }

// ---- The sound ----

// openSound opens the sound of a source for its audio.Player (link.Maker): a
// decoder of the container's sound track, or silence for a video without one.
func (e *engine) openSound(ctx context.Context, src any, open func() (io.ReadCloser, error), streamed bool) (pcm.Decoder, io.Closer, error) {
	as := src.(audio.Source)
	fail := func(err error) error { return &sourceError{as.String(), err} }
	rc, err := open()
	if err != nil {
		return nil, nil, err
	}
	dmx, closer, err := openFile(rc)
	if err != nil {
		return nil, nil, fail(err)
	}
	c, err := choose(dmx.Tracks())
	if err != nil {
		closer.Close()
		return nil, nil, fail(err)
	}
	if link.Live(src) {
		dmx = &fromNow{Demuxer: dmx}
	}
	s := &session{src: as, video: c.video}
	var g *gate
	var video sink
	switch {
	case c.video != nil && streamed:
		f := &feed{track: c.video.ID, poke: e.work.Poke}
		s.feed, video = f, f
	case c.video != nil:
		g = e.gate
	}
	snd, err := newSound(ctx, dmx, c.sound, video, g)
	if err != nil {
		// The video plays without the sound it cannot decode.
		c.why = fmt.Sprintf("its %v sound cannot be decoded: %v", c.sound.Codec, err)
		snd, err = newSound(ctx, dmx, nil, video, g)
	}
	if err != nil {
		closer.Close()
		return nil, nil, fail(err)
	}
	if c.why != "" {
		e.owner.Warn("video: sound of "+as.String(), func() string {
			return fmt.Sprintf("video: %v plays without sound: %s", as, c.why)
		})
	}
	snd.warn = func(why string) {
		e.owner.Warn("video: a part of the sound of "+as.String(), func() string {
			return fmt.Sprintf("video: %v goes on without sound: %s", as, why)
		})
	}
	e.setSession(s)
	return snd, closers{snd, closer}, nil
}
