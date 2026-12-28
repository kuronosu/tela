package video

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"io"
	"math"
	"slices"
	"sync"
	"time"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/audio"
	"github.com/kuronosu/tela/internal/audio/device"
	"github.com/kuronosu/tela/internal/audio/link"
	"github.com/kuronosu/tela/internal/audio/system"
	"github.com/kuronosu/tela/internal/core"
	"github.com/kuronosu/tela/internal/video/media"
	"github.com/kuronosu/tela/internal/video/planes"
)

// The engine of the frames. The sound of a video plays on an audio.Player,
// whose clock (Player.Time, what the speaker plays now) is the master: the
// engine shows the frame whose time has come on it. A video without sound
// plays silence on no device, whose clock is the computer's.
//
// It runs on a goroutine of the audio system (a system.Worker), which exists
// only while there is something to do: it decodes up to ahead of frames past
// the clock, submits each to the texture when its time comes, and sets a timer
// for the next one. The timer (tick) submits the frame that comes due while
// the worker decodes, which a key frame may take longer than an interval to.
// Paused, it shows the frame of the place where the player is and ends, with
// no timer: nothing runs, unless the system has no decoder for that frame now,
// which it asks for until it has. The player's changes (a new source, play, pause, a
// seek) wake it. While it is paused, its clock moves only for a seek: else the
// frame on screen stays, which a pause leaves as it was (place).
//
// A seekable source is read twice: by the sound's decoder, and by the
// engine's own demuxer, which can go to the frame of a seek while the sound is
// paused. A stream is read once, by the sound's decoder, which hands the video
// packets over (feed).

const (
	// lead is how long before its time on the clock a frame is submitted: the
	// window shows it at its next frame, and the compositor at its next
	// vsync, a frame of a 60 Hz display later. The clock is what the speaker
	// plays, its latency already counted.
	lead = 16 * time.Millisecond
	// ahead is how far past the clock frames are decoded while a video plays,
	// maxQueue frames at most (about 25 MB at 1080p): longer than a key frame
	// takes to decode on one core, which would otherwise make the frames after
	// it late.
	ahead    = 200 * time.Millisecond
	maxQueue = 8
	// seekAhead is the longest jump forward that decodes on instead of
	// seeking; a jump back always seeks, but to the start of a loop.
	seekAhead = time.Second
	// endPoll is how often the end is looked at when the next frame is the
	// first of the next time around, and idlePoll the longest wait while it
	// plays.
	endPoll  = 4 * time.Millisecond
	idlePoll = 100 * time.Millisecond
	// settle is how far back the clock of a paused player may be from where
	// the engine last saw it play, without a seek: the pause takes effect at
	// what the speaker plays when it comes, which the clock read before had
	// estimated.
	settle = 50 * time.Millisecond
)

// engine shows the frames of a player's video.
type engine struct {
	owner         core.Owner
	tex           *tela.Texture
	sound         *audio.Player
	sys           *system.System
	pacer         device.Pacer
	width, height *tela.Value[int]
	gate          *gate
	work          *system.Worker

	mu      sync.Mutex
	src     audio.Source // what the player plays, with the maker
	gen     int          // changes with src
	loop    bool
	closed  bool
	session *session // of src's sound, from its load
	// seeks counts the calls of Player.Seek: the clock of a paused player
	// moves for one, and else only settles where the pause left it.
	seeks int
	// loading is the Load of the first frame of the source of loadGen, until
	// it is shown.
	loading func()
	loadGen int
	stop    func() bool // the timer
	warned  map[string]bool

	// fm guards r, the queue and shown of r, and showing: the worker holds it
	// but while it decodes, and the timer while it shows a frame. It comes
	// before mu.
	fm      sync.Mutex
	r       *reel
	showing bool // a frame is on the texture
}

// session is what the load of the sound of a source found.
type session struct {
	src   audio.Source
	video *media.Track // nil for none
	feed  *feed        // the packets of a stream's video
}

// reel is a video open for its frames.
type reel struct {
	gen     int
	session *session // the one when it opened, nil if none was
	// renew is whether another load of the sound opens it again: that of a
	// stream, whose packets come from it, and that of a file that could not
	// be opened or decoded (Play after an error).
	renew  bool
	seeks  int // the engine's when it last looked
	ctx    context.Context
	cancel context.CancelFunc
	dmx    media.Demuxer // nil for a stream, whose packets come by feed
	closer io.Closer
	feed   *feed
	track  media.Track
	dec    media.Decoder
	none   bool // there is nothing to show: no video, or it failed
	// lost is whether the decoder lost its references (media.ErrLost): place
	// goes back to the key frame before the clock. losses is how many times
	// in a row it did, without a frame since that is after lostAt, the last
	// time that a packet had then: a system that took its decoder back may
	// give none for a while, or fail at the same packet every time, and the
	// timer asks again later and later. last is that time since the seek, the
	// worker's alone.
	lost         bool
	losses       int
	lostAt, last time.Duration
	// worked is whether the decoder gave a frame, and refused why the system does
	// not decode the track, which some tell only at its packets (media.ErrPlatform).
	// Both are the worker's alone.
	worked  bool
	refused error

	turned planes.Pool // the frames of a track with a Turn

	queue []media.Frame // decoded and not shown, in order
	eof   bool          // the decoder gave its last frame
	// wrap are the first frames of the next time around, which the decoder
	// goes on after, while it loops.
	wrap    []media.Frame
	wrapEOF bool
	// clock is the time of the player when it last looked, -1 before; shown
	// is whether a frame was shown since the start or a seek, and showing the
	// time of the last one.
	clock   time.Duration
	shown   bool
	showing time.Duration
}

func newEngine(owner core.Owner, tex *tela.Texture, width, height *tela.Value[int]) *engine {
	e := &engine{owner: owner, tex: tex, width: width, height: height}
	return e
}

// attach gives the engine the player of the sound, whose system it runs on.
func (e *engine) attach(sound *audio.Player) {
	e.sound = sound
	e.sys = link.System(sound)
	e.pacer = e.sys.Pacer()
	e.work = e.sys.Worker(e.step)
	e.gate = newGate(e.work.Poke)
}

// ---- What the player asks for ----

// setSource shows the frames of src, the audio.Source of the player's sound.
// It is called before the player loads src, so that the session of its load
// finds it (setSession), and does not wake the engine: the load does, once
// the player plays src, whose clock the engine reads.
func (e *engine) setSource(src audio.Source) {
	e.mu.Lock()
	if e.closed || src == e.src && e.gen > 0 {
		e.mu.Unlock()
		return
	}
	old := e.loading
	e.src, e.loading = src, nil
	e.gen++
	if s := e.session; s != nil && s.src != src {
		e.session = nil
		if s.feed != nil {
			s.feed.close()
		}
	}
	if !src.IsZero() && !link.Streamed(src) {
		e.loading, e.loadGen = e.owner.Load("the video "+src.String()), e.gen
	}
	e.mu.Unlock()
	e.gate.reset(false)
	if old != nil {
		old()
	}
}

// setLoop says whether the player loops. It is called before the player of
// the sound loops (the gate), and does not wake the engine: one that plays
// wakes at its next frame, and Play wakes a paused one.
func (e *engine) setLoop(loop bool) {
	e.mu.Lock()
	e.loop = loop
	e.mu.Unlock()
	e.gate.setLoop(loop)
}

// sought says that a Seek moved the clock, after it did (link.Maker).
func (e *engine) sought() {
	e.mu.Lock()
	e.seeks++
	e.mu.Unlock()
	e.work.Poke()
}

// close ends the engine, which drops its frames.
func (e *engine) close() {
	e.mu.Lock()
	e.closed = true
	e.mu.Unlock()
	e.gate.setOpen(true)
	e.work.Poke()
}

// setSession is called by the load of the sound of src. That of another
// source, which the player left while it loaded, is dropped.
func (e *engine) setSession(s *session) {
	e.mu.Lock()
	ours := s.src == e.src
	if ours {
		e.session = s
	}
	e.mu.Unlock()
	if !ours {
		if s.feed != nil {
			s.feed.close()
		}
		return
	}
	e.work.Poke()
}

// loaded ends the Load of the first frame of the source of gen, or of any
// with -1: a step for a source that the player left ends nothing.
func (e *engine) loaded(gen int) {
	e.mu.Lock()
	f := e.loading
	if gen >= 0 && gen != e.loadGen {
		f = nil
	}
	if f != nil {
		e.loading = nil
	}
	e.mu.Unlock()
	if f != nil {
		f()
	}
}

// ---- The worker ----

// step is the work of the engine's goroutine: it shows the frame of the
// clock, and sets the timer of the next one while the player plays.
func (e *engine) step() (stay bool) {
	e.mu.Lock()
	if e.stop != nil {
		e.stop()
		e.stop = nil
	}
	closed, gen, src, loop, sess, seeks := e.closed, e.gen, e.src, e.loop, e.session, e.seeks
	e.mu.Unlock()
	e.fm.Lock()
	defer e.fm.Unlock()
	if closed {
		e.drop(false)
		e.loaded(-1)
		return false
	}
	r := e.r
	if r != nil && (r.gen != gen || r.renew && r.session != sess) {
		e.drop(r.gen != gen) // the frame of the same source stays until the next
		r = nil
	}
	if src.IsZero() {
		e.loaded(gen)
		return false
	}
	if r == nil {
		if r = e.open(gen, src, sess); r == nil {
			return false // a stream's sound has not loaded yet: it wakes the engine
		}
		r.seeks = seeks
		e.r = r
		e.gate.setOpen(r.none)
	}
	if r.none {
		e.blank()
		e.loaded(gen)
		return false
	}
	playing := link.Playing(e.sound)
	clock := link.Time(e.sound)
	target := clock
	if playing {
		target += lead
	}
	e.place(r, clock, target, playing, loop, r.seeks != seeks)
	r.seeks = seeks
	if r.refused != nil {
		e.refuse(r, src)
		return false
	}
	if f, ok := r.pick(target); ok {
		e.present(r, f)
	}
	if r.shown || r.eof {
		// The frame of the clock is on screen, or there is none to show: the
		// sound of a seek goes on, and the first frame is no longer awaited.
		e.gate.show(clock)
		e.loaded(gen)
	}
	if !playing {
		if r.lost && !r.shown {
			e.scheduleNext(r) // it has no picture yet
		}
		return false
	}
	// Decode ahead, so that a frame that takes longer than an interval to
	// decode, a key frame, does not make the next ones late: the timer shows
	// those meanwhile.
	e.scheduleNext(r)
	for !r.eof && !r.lost && len(r.queue) < maxQueue {
		if n := len(r.queue); n > 0 && r.queue[n-1].PTS >= link.Time(e.sound)+lead+ahead {
			break
		}
		if !e.decode(r, &r.queue, &r.eof) {
			break // a stream waits for its packets
		}
	}
	if r.refused != nil {
		e.refuse(r, src)
		return false
	}
	e.scheduleNext(r)
	return true
}

// refuse ends the reel of src, whose track the system turned out not to decode: the
// player fails, as when there is no decoder to open. Before the load of the sound it
// only waits for it, which opens the video again.
func (e *engine) refuse(r *reel, src audio.Source) {
	r.free()
	r.none, r.renew = true, true
	e.gate.setOpen(true)
	e.blank()
	e.mu.Lock()
	if r.session == nil && r.gen == e.gen {
		r.session = e.session // it came while the decoder was tried
	}
	e.mu.Unlock()
	if r.session == nil {
		return
	}
	e.loaded(r.gen)
	link.Fail(e.sound, src, &sourceError{src.String(), undecodable(r.track, r.refused)})
}

// scheduleNext sets the timer to the time of the next frame, or of the end.
func (e *engine) scheduleNext(r *reel) {
	target := link.Time(e.sound) + lead
	var wait time.Duration
	switch {
	case r.lost:
		e.schedule(min(time.Duration(max(r.losses, 1))*idlePoll, time.Second))
		return
	case len(r.queue) > 0:
		wait = r.queue[0].PTS - target
	case !r.eof:
		wait = idlePoll // a stream's packets wake it when they come
	default:
		wait = endPoll
		if d := e.sound.Duration.Latest(); !math.IsInf(d, 0) && d > 0 {
			wait = max(time.Duration(d*float64(time.Second))-target, endPoll)
		}
	}
	e.schedule(min(max(wait, time.Millisecond), idlePoll))
}

// schedule sets the timer, on the clock of the system, to after d.
func (e *engine) schedule(d time.Duration) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.stop != nil {
		e.stop()
		e.stop = nil
	}
	if !e.closed {
		e.stop = e.pacer.AfterFunc(d, e.tick)
	}
}

// tick is the timer: it shows the frame whose time came, which the worker may
// be decoding past, sets the timer of the next one, and wakes the worker to
// decode on. The first frame after a start or a seek is the worker's to show.
func (e *engine) tick() {
	e.fm.Lock()
	if r := e.r; r != nil && r.shown && link.Playing(e.sound) {
		if f, ok := r.pick(link.Time(e.sound) + lead); ok {
			e.present(r, f)
		}
		e.scheduleNext(r)
	}
	e.fm.Unlock()
	e.work.Poke()
}

// place moves r to target, if the clock jumped there (a seek, a loop), and
// decodes until the frame after it is known. sought is whether Player.Seek
// was called since the last look.
func (e *engine) place(r *reel, clock, target time.Duration, playing, loop, sought bool) {
	back := r.clock >= 0 && clock < r.clock-time.Millisecond
	if !playing && !sought && clock >= r.clock-settle {
		// The clock of a paused player moves for a seek; else it only
		// settles where the pause left it, near where the last look saw it
		// play, and the frame on screen stays. (It may have gone around a
		// loop just before the pause.)
		back = false
	}
	// A seek while paused, to before the frame on screen, which a frame
	// shown ahead of its time (lead) may be.
	before := r.clock >= 0 && !playing && sought && r.shown && r.showing > target
	switch {
	case back && r.wrap != nil && clock < seekAhead:
		r.swap() // the start of a loop
	case back, before:
		e.seek(r, target)
	case r.lost, target > r.decoded()+seekAhead:
		e.seek(r, target)
	}
	r.clock = clock
	// Without the frames that target leaves behind, which may fill the queue: those
	// decoded ahead before a pause and a seek to after them.
	r.trim(target)
	for !r.eof && !r.after(target) {
		if !e.decode(r, &r.queue, &r.eof) {
			break // a stream waits for its packets
		}
		if r.lost {
			if r.losses > 1 {
				break // the timer tries again
			}
			e.seek(r, target)
		}
		r.trim(target)
	}
	if loop && r.eof && r.dmx != nil && r.wrap == nil {
		e.prepareWrap(r)
	}
}

// seek moves the demuxer to the key frame before t; the frames are decoded on
// from there.
func (e *engine) seek(r *reel, t time.Duration) {
	if r.dmx == nil {
		return // a stream only goes on
	}
	r.release()
	r.shown, r.eof, r.lost, r.last = false, false, false, 0
	if _, err := r.dmx.Seek(t); err != nil {
		e.warn(r, "seeking", err)
		r.eof = true
	}
	r.dec.Reset()
}

// prepareWrap decodes the first frames of the next time around, which the
// loop shows without waiting for them.
func (e *engine) prepareWrap(r *reel) {
	r.wrap = []media.Frame{}
	if _, err := r.dmx.Seek(0); err != nil {
		e.warn(r, "looping", err)
		return
	}
	r.last = 0
	r.dec.Reset()
	for !r.wrapEOF && !r.lost && len(r.wrap) < 2 {
		e.decode(r, &r.wrap, &r.wrapEOF)
	}
}

// decode decodes the next packet into dst, and Flush at the end, which sets
// *eof. It reports false when a stream has no packet yet. It lets go of fm
// meanwhile, for the timer, which reads the reel: it changes it only once it
// holds fm again.
func (e *engine) decode(r *reel, dst *[]media.Frame, eof *bool) bool {
	e.fm.Unlock()
	frames, end, lost, ok := e.decodeNext(r)
	e.fm.Lock()
	if n := len(frames); n > 0 && frames[n-1].PTS > r.lostAt {
		r.losses, r.lostAt = 0, 0
	}
	if lost {
		r.lost, r.lostAt = true, r.last
		r.losses++
	}
	*dst = append(*dst, frames...)
	if end {
		*eof = true
	}
	return ok
}

// decodeNext decodes the next packet; end says that it was the last, and lost
// that the decoder needs a seek to go on (media.ErrLost). A stream, which has
// none, goes on at its next key frame. It is the end too when the system does not
// decode the track (reel.refused).
func (e *engine) decodeNext(r *reel) (frames []media.Frame, end, lost, ok bool) {
	p, err := r.next()
	if err == errWait {
		return nil, false, false, false
	}
	switch {
	case err == io.EOF:
		end = true
		frames, err = r.dec.Flush()
	case err != nil:
		end = true
	default:
		r.last = max(r.last, p.PTS)
		frames, err = r.dec.Decode(p)
	}
	r.worked = r.worked || len(frames) > 0
	frames = slices.DeleteFunc(frames, func(f media.Frame) bool {
		if f.PTS > media.Hidden {
			return false
		}
		f.Done()
		return true
	})
	for i := range frames {
		planes.Turn(&frames[i], r.track.Turn, &r.turned)
	}
	if errors.Is(err, media.ErrLost) && r.dmx != nil {
		return frames, end, true, true
	}
	switch {
	case err == nil:
	case !r.worked && errors.As(err, new(media.ErrPlatform)):
		r.refused, end = err, true
	default:
		e.warn(r, "decoding", err)
	}
	return frames, end, false, true
}

var errWait = fmt.Errorf("no packet yet")

// next returns the next packet of the video track.
func (r *reel) next() (media.Packet, error) {
	if r.feed != nil {
		p, ok, err := r.feed.next()
		if !ok && err == nil {
			return p, errWait
		}
		return p, err
	}
	for {
		p, err := r.dmx.ReadPacket()
		if err != nil || p.Track == r.track.ID {
			return p, err
		}
	}
}

// decoded is the time of the last frame decoded, 0 before any.
func (r *reel) decoded() time.Duration {
	if n := len(r.queue); n > 0 {
		return r.queue[n-1].PTS
	}
	return max(r.showing, 0)
}

// after reports whether a frame after t is decoded.
func (r *reel) after(t time.Duration) bool {
	return len(r.queue) > 0 && r.queue[len(r.queue)-1].PTS > t
}

// trim drops the frames that a later one at or before t replaces: those that
// a seek decodes on to its place.
func (r *reel) trim(t time.Duration) {
	i := 0
	for i+1 < len(r.queue) && r.queue[i+1].PTS <= t {
		r.queue[i].Done()
		i++
	}
	r.queue = slices.Delete(r.queue, 0, i)
}

// pick takes the frame to show at t: the last one whose time came, the late
// ones before it dropped. A frame whose time has not come is shown only when
// none was since the start or a seek: the first frame of the video, as the
// picture of a player that did not start.
func (r *reel) pick(t time.Duration) (media.Frame, bool) {
	i := -1
	for j := range r.queue {
		if r.queue[j].PTS > t {
			break
		}
		i = j
	}
	if i < 0 {
		if r.shown || len(r.queue) == 0 {
			return media.Frame{}, false
		}
		i = 0
	}
	for j := range i {
		r.queue[j].Done()
	}
	f := r.queue[i]
	r.queue = slices.Delete(r.queue, 0, i+1)
	r.shown, r.showing = true, f.PTS
	return f, true
}

// swap goes on with the next time around, whose first frames are decoded.
func (r *reel) swap() {
	for i := range r.queue {
		r.queue[i].Done()
	}
	r.queue, r.wrap = r.wrap, nil
	r.eof, r.wrapEOF = r.wrapEOF, false
	r.shown = false
}

// release gives back every frame that is not shown.
func (r *reel) release() {
	for _, q := range [][]media.Frame{r.queue, r.wrap} {
		for i := range q {
			q[i].Done()
		}
	}
	r.queue, r.wrap, r.wrapEOF = r.queue[:0], nil, false
}

// ---- Opening and closing ----

// open opens the video of src for its frames. It returns nil while a stream's
// sound has not loaded, and a reel with none set when there is no picture,
// which holds nothing open.
func (e *engine) open(gen int, src audio.Source, sess *session) (r *reel) {
	r = &reel{gen: gen, session: sess, clock: -1, showing: -1}
	defer func() {
		if r != nil && r.none {
			r.free()
		}
	}()
	if link.Streamed(src) {
		if sess == nil || sess.src != src {
			return nil
		}
		r.renew = true
		if sess.video == nil {
			r.none = true
			return r
		}
		r.track, r.feed = *sess.video, sess.feed
	} else {
		r.ctx, r.cancel = context.WithCancel(context.Background())
		rc, err := link.Open(src, r.ctx, e.sys)
		if err != nil {
			// The sound's load says why; once it loads again, so does this.
			r.none, r.renew = true, true
			return r
		}
		dmx, closer, err := openFile(rc)
		if err != nil {
			r.none, r.renew = true, true
			return r
		}
		r.dmx, r.closer = dmx, closer
		var c contents
		if sess != nil && sess.src == src {
			c.video = sess.video // to choose makes decoders
		} else {
			c, err = choose(dmx.Tracks())
		}
		if err != nil || c.video == nil {
			r.none = true
			return r
		}
		r.track = *c.video
		media.Select(dmx, r.track.ID)
	}
	dec, err := media.DecoderFor(r.track)
	if err != nil {
		e.warn(r, "opening", err)
		r.none = true
		return r
	}
	r.dec = dec
	w, h := r.track.DisplayWidth, r.track.DisplayHeight
	if w <= 0 || h <= 0 {
		w, h = r.track.Width, r.track.Height
	}
	w, h = r.track.Turn.Size(w, h)
	e.width.Set(w)
	e.height.Set(h)
	return r
}

// drop closes the reel; clear takes its frame off the texture, for another
// source.
func (e *engine) drop(clear bool) {
	if r := e.r; r != nil {
		e.r = nil
		r.free()
	}
	if clear {
		e.blank()
		e.width.Set(0)
		e.height.Set(0)
	}
}

// blank takes the frame off the texture.
func (e *engine) blank() {
	if e.showing {
		e.showing = false
		e.tex.SubmitImage(image.NewRGBA(image.Rect(0, 0, 1, 1)), nil)
	}
}

// free closes what r holds: its frames, its decoder, its file, and the feed
// of its stream, whose sound goes on without giving it packets.
func (r *reel) free() {
	r.release()
	if r.dec != nil {
		r.dec.Close()
		r.dec = nil
	}
	if r.closer != nil {
		r.closer.Close()
		r.closer = nil
	}
	r.dmx = nil
	if r.cancel != nil {
		r.cancel()
	}
	if r.feed != nil {
		r.feed.close()
	}
}

// present submits a frame to the texture, which gives its memory back to the
// decoder when it does not need it any more.
func (e *engine) present(r *reel, f media.Frame) {
	if f.Width <= 0 || f.Height <= 0 {
		f.Done()
		return
	}
	if e.width.Latest() == 0 {
		e.width.Set(f.Width)
		e.height.Set(f.Height)
	}
	if f.Chroma == media.RGBA {
		img := &image.RGBA{Pix: f.Planes[0], Stride: f.Stride[0], Rect: image.Rect(0, 0, f.Width, f.Height)}
		if err := e.tex.SubmitImage(img, f.Release); err != nil && err != tela.ErrTextureClosed {
			e.warn(r, "showing", err)
		}
		e.showing = true
		return
	}
	y := tela.YUVFrame{
		Width: f.Width, Height: f.Height, BitDepth: f.BitDepth,
		Planes: f.Planes, Stride: f.Stride, FullRange: f.FullRange,
	}
	switch f.Chroma {
	case media.Chroma422:
		y.Chroma = tela.Chroma422
	case media.Chroma440:
		y.Chroma = tela.Chroma440
	case media.Chroma444:
		y.Chroma = tela.Chroma444
	case media.ChromaMono:
		y.Chroma = tela.ChromaMono
	}
	switch f.Matrix {
	case media.MatrixBT601:
		y.Matrix = tela.BT601
	case media.MatrixBT709:
		y.Matrix = tela.BT709
	case media.MatrixBT2020:
		y.Matrix = tela.BT2020
	}
	release := f.Release
	if f.BitDepth > 8 && bigEndian {
		// The samples are native endian, and a YUVFrame's little-endian.
		// perf: a copy of every frame of more than 8 bits on such machines.
		for i, p := range y.Planes {
			q := make([]byte, len(p))
			for j := 0; j+1 < len(p); j += 2 {
				q[j], q[j+1] = p[j+1], p[j]
			}
			y.Planes[i] = q
		}
		f.Done()
		release = nil
	}
	if err := e.tex.SubmitYUV(y, release); err != nil && err != tela.ErrTextureClosed {
		e.warn(r, "showing", err)
	}
	e.showing = true
}

var bigEndian = binary.NativeEndian.Uint16([]byte{1, 0}) != 1

// warn reports a failure of the frames once per kind and source, as a dev
// warning: the player goes on without the frames it could not make.
func (e *engine) warn(r *reel, doing string, err error) {
	key := doing + " " + fmt.Sprint(r.gen)
	e.mu.Lock()
	if e.warned[key] {
		e.mu.Unlock()
		return
	}
	if e.warned == nil {
		e.warned = map[string]bool{}
	}
	e.warned[key] = true
	src := e.src.String()
	e.mu.Unlock()
	e.owner.Warn("video: "+doing+" "+src, func() string {
		return (&sourceError{src, fmt.Errorf("%s the %v video: %w", doing, r.track.Codec, err)}).Error()
	})
}
