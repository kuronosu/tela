package audio

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"sync"
	"time"

	"github.com/kuronosu/tela/internal/audio/device"
	"github.com/kuronosu/tela/internal/audio/pcm"
	"github.com/kuronosu/tela/internal/audio/system"
)

// The engine of a player. A track plays one source, with three parts that
// share its state under a lock held for a few copies at most:
//
//   - fill, on a goroutine, opens the source and decodes ahead into a ring;
//   - steer, on another, is the only one that touches the stream of the device:
//     it opens it, starts it, and cuts what plays when the track should be
//     silent or somewhere else;
//   - process is the stream's function: it copies from the ring, never waits
//     and wakes the others.
//
// What the application asks for only changes what the track should do and
// wakes them, so nothing of it waits. Both goroutines end when the track is
// paused, or ended: nothing is left that runs.
//
// A Live source is open only while it plays: what stops it hangs up its
// connection, whose reads end then, and what they gave last is dropped. Play
// loads it again, as the first time.
//
// # Cuts
//
// Cutting a sound is a click, and so is stopping a stream while it is heard. To
// cut, the stream drops what the device has not taken (device.Cutter), and
// process gives again the next few milliseconds of it, fading out (the tail), and
// then what comes after, fading in. So a pause and a seek are heard at once,
// however much is buffered, and silently. The stream only stops once it plays
// silence.

const (
	fadeTime    = 5 * time.Millisecond  // of a tail, and of what comes after it
	gainTime    = 10 * time.Millisecond // of a change of volume from 0 to 1
	aheadTime   = 600 * time.Millisecond
	streamAhead = 2 * time.Second // ahead of a stream, whose data comes unevenly
	chunk       = 2048            // the most frames decoded at once
)

// outConf is what a stream of a device is opened with.
type outConf struct {
	device, name string
	latency      time.Duration
}

type track struct {
	p      *Player
	sys    *system.System
	src    Source
	ctx    context.Context
	cancel context.CancelFunc
	filler *system.Worker
	helm   *system.Worker

	// Of fill only.
	dec  *Decoder
	conn context.Context // what dec was opened with: ctx, or a part of it that hangup ends
	at   int64           // the decoder's frame
	// said are its tags, one value while they are the same, and told is its
	// length.
	said *Tags
	told int64
	buf  []float32

	mu sync.Mutex

	// What it should do.
	play   bool
	hangup func() // ends the connection of a Live, nil if there is none
	loop   bool
	closed bool // end, with the tail of what plays
	killed bool // end now
	volume float32
	conf   outConf
	// The place to go to: goal, in seconds, until the source is loaded, and then
	// seekTo, in frames, -1 for none. A seek has a number, and served is that of
	// the one that next is for.
	goal         float64
	seekTo       int64
	seek, served int

	// What it knows of the source.
	loaded    bool
	onLoad    func() // told once, when the first load ends
	format    pcm.Format
	nowhere   bool  // it has no sound: it plays on no device (a silent video)
	length    int64 // -1 if unknown
	tags      *Tags // those of what is heard, nil if unknown
	ended     bool
	err       error // it stopped for it
	reload    bool  // and the source has to be opened again
	decodeErr error // to stop for at the end of the ring

	cur, next, spare *ring

	// The stream. Only steer calls its methods, but for Position.
	out     device.Stream
	devOut  bool          // out is the driver's, which it acquired
	gainer  device.Gainer // out, if the volume is its own
	outConf outConf
	shape   pcm.Format // of out
	opens   int        // how many were opened
	outErr  error      // the last one ended by itself
	running bool
	cutting bool // a cut was asked for, which process has not done
	byGiven bool // and it is done where what was given ends
	cuts    int  // changes with everything below that is not process's

	on    bool      // process plays the ring, and not silence
	tail  []float32 // to play before anything else
	given int64     // the frames that process gave
	// The frames of the stream from contentAt to contentEnd are those of the
	// ring from contentFrom on. Before them hold is heard, a frame of the
	// sound, and it is where the track is while it does not run.
	contentAt, contentEnd, contentFrom int64
	hold                               int64
	quietAt                            int64 // from here it only gave silence
	gain, fade                         float32
	ticks                              int64        // frames since the last tick
	past                               []float32    // the last frames given, a ring
	tails                              [2][]float32 // what tail is a part of, in turns
}

func newTrack(p *Player, sys *system.System, src Source) *track {
	t := &track{p: p, sys: sys, src: src, seekTo: -1, length: -1}
	t.ctx, t.cancel = context.WithCancel(context.Background())
	t.conn = t.ctx
	t.filler = sys.Worker(t.fill)
	t.helm = sys.Worker(t.steer)
	return t
}

func (t *track) streamed() bool { return t.src.streamed() }

func (t *track) live() bool { return t.src.kind == sourceLive }

// dial makes the context of the next connection of a Live. t.mu is held.
func (t *track) dial() {
	if t.live() {
		t.conn, t.hangup = context.WithCancel(t.ctx)
	}
}

// halt stops the play, and ends the connection of a Live: a poke of fill closes
// it. t.mu is held.
func (t *track) halt() {
	t.play = false
	if t.hangup != nil {
		t.hangup()
		t.hangup = nil
	}
}

// ---- What the player asks for ----

// hungUp is after a halt that did not wake fill, which closes the connection of
// a Live.
func (t *track) hungUp() {
	if t.live() {
		t.filler.Poke()
	}
}

// ask changes what the track should do, and wakes it.
func (t *track) ask(change func()) {
	t.mu.Lock()
	change()
	t.mu.Unlock()
	t.filler.Poke()
	t.helm.Poke()
}

// start opens the source, unless it is a stream, which waits to be played.
func (t *track) start(loading func()) {
	t.sys.Join(t)
	t.ask(func() { t.onLoad = loading })
}

func (t *track) setPlay(play bool) {
	now := t.seconds()
	t.ask(func() {
		if t.play == play || t.closed {
			return
		}
		if !play {
			t.halt()
			return
		}
		t.play = true
		again := t.ended || t.atEnd()
		t.ended = false
		switch {
		case t.live():
			t.err, t.goal, t.reload = nil, 0, true
		case t.err != nil:
			t.err = nil
			if !t.reload {
				return
			}
			t.goal = now
		case again:
			t.goal = 0
		default:
			return
		}
		if t.reload || t.streamed() {
			// What broke, or cannot go back, is opened again.
			t.reload, t.loaded = false, false
			t.seekTo = -1
			return
		}
		t.seekGoal()
	})
}

// atEnd reports whether it waits at the end of the sound, where a seek left it.
// t.mu is held.
func (t *track) atEnd() bool {
	at := t.seekTo
	if at < 0 {
		at = t.hold
	}
	return t.loaded && !t.loop && !t.streamed() && at == t.length
}

// setTime goes to a place, in seconds.
func (t *track) setTime(s float64) {
	t.ask(func() {
		if t.streamed() || t.closed {
			return
		}
		t.goal = max(s, 0)
		t.ended = false
		if t.loaded {
			t.seekGoal()
		}
	})
}

// seekGoal makes a seek of the goal. t.mu is held, and it is loaded.
func (t *track) seekGoal() {
	f := t.goal * float64(t.format.Rate)
	if t.length >= 0 {
		f = min(f, float64(t.length))
	}
	t.seekTo = int64(math.Round(min(f, 1<<52)))
	t.seek++
}

func (t *track) setVolume(v float32) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.volume = v
	if t.gainer != nil {
		t.gainer.SetGain(v)
	}
}

// level is the volume that process applies. t.mu is held.
func (t *track) level() float32 {
	if t.gainer != nil {
		return 1
	}
	return t.volume
}

func (t *track) setLoop(loop bool) {
	t.ask(func() {
		if t.loop == loop {
			return
		}
		t.loop = loop
		for _, r := range []*ring{t.cur, t.next} {
			switch {
			case r == nil:
			case !loop:
				r.cutLoop()
			case t.decodeErr == nil:
				r.eof = false // fill goes around
			}
		}
	})
}

func (t *track) setConf(c outConf) { t.ask(func() { t.conf = c }) }

// close ends the track, after the tail of what plays. It does not wait.
func (t *track) close(now bool) {
	t.ask(func() { t.closed, t.killed = true, t.killed || now })
	t.cancel()
}

// End implements system.Member.
func (t *track) End() { t.close(true) }

// Refresh implements system.Member.
func (t *track) Refresh() { t.p.publish(t) }

// State implements system.Member.
func (t *track) State() (system.State, string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	s := system.Idle
	switch {
	case t.src.IsZero():
	case t.play && !t.closed && !t.running && t.waiting():
		s = system.Waiting
	case t.play && !t.closed:
		s = system.Running
	case t.running:
		s = system.Ending
	}
	if m := t.src.maker; m != nil {
		return s, fmt.Sprintf("a %s of %v", m.Name, t.src)
	}
	return s, fmt.Sprintf("a player of %v", t.src)
}

// Video reports whether the track plays the sound of a video, for telatest.
func (t *track) Video() bool { return t.src.maker != nil }

// waiting reports whether it should play and has nothing to. t.mu is held.
func (t *track) waiting() bool {
	ended := t.loaded && t.seekTo < 0 && t.cur != nil && t.cur.eof
	return t.play && !t.on && !ended && !t.sought() && !t.buffered()
}

// status is what the Values of the player say.
type status struct {
	time, duration         float64
	paused, ended, waiting bool
	err                    error
	tags                   *Tags
}

func (t *track) status() status {
	s := status{time: t.seconds()}
	t.mu.Lock()
	defer t.mu.Unlock()
	s.paused, s.ended, s.waiting, s.err, s.tags = !t.play, t.ended, t.waiting(), t.err, t.tags
	switch {
	case !t.loaded:
	case t.length < 0:
		s.duration = math.Inf(1)
	default:
		s.duration = float64(t.length) / float64(t.format.Rate)
	}
	return s
}

// seconds is the place of the sound that is heard now.
func (t *track) seconds() float64 {
	f, rate, goal := t.position()
	if rate == 0 {
		return goal
	}
	return float64(f) / float64(rate)
}

// position is the frame that is heard now; before there is one, the goal.
func (t *track) position() (frame int64, rate int, goal float64) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for {
		switch {
		case !t.loaded:
			return 0, 0, t.goal
		case t.seekTo >= 0:
			return t.seekTo, t.format.Rate, 0
		case !t.running:
			if t.cur != nil {
				t.follow(t.cur.rd)
			}
			return t.hold, t.format.Rate, 0
		}
		out, cuts := t.out, t.cuts
		t.mu.Unlock()
		pos, _, ok := out.Position()
		t.mu.Lock()
		if cuts != t.cuts || t.seekTo >= 0 {
			continue // it was cut meanwhile
		}
		if !ok || pos < t.contentAt {
			return t.hold, t.format.Rate, 0
		}
		f := t.heard(pos)
		t.follow(f)
		return t.cur.media(f), t.format.Rate, 0
	}
}

// follow takes the tags of the frame of the ring that is heard, which a
// chained stream changes as it goes. t.mu is held.
func (t *track) follow(frame int64) {
	if tags := t.cur.tagsAt(frame); tags != nil {
		t.tags = tags
	}
}

// heard is the frame of the ring that the frame pos of the stream is. t.mu is
// held.
func (t *track) heard(pos int64) int64 {
	return t.contentFrom + max(min(pos, t.contentEnd, t.given)-t.contentAt, 0)
}

// ---- The decoder ----

// fill is the work of the goroutine that reads the source.
func (t *track) fill() (stay bool) {
	for {
		t.mu.Lock()
		switch {
		case t.closed:
			t.mu.Unlock()
			t.closeSource()
			t.tellLoaded()
			return false
		case t.dec != nil && t.conn.Err() != nil: // hung up
			t.mu.Unlock()
			t.closeSource()
			continue
		case t.err != nil, t.src.IsZero():
			t.mu.Unlock()
			return false
		case !t.loaded && (t.play || !t.streamed()):
			t.dial()
			t.mu.Unlock()
			t.load()
			continue
		case !t.play, t.out == nil:
			t.mu.Unlock()
			return false
		}
		r := t.cur
		if t.seekTo >= 0 {
			if t.served != t.seek || t.next == nil {
				to := t.seekTo
				t.next, t.spare = t.newRing(), nil
				t.next.reset(to)
				t.served, t.decodeErr = t.seek, nil
			}
			r = t.next
		}
		n := min(r.room(), chunk)
		if n == 0 {
			eof := r.eof
			t.mu.Unlock()
			return !eof
		}
		to := r.source()
		t.mu.Unlock()
		if t.at != to && !t.seekSource(to) {
			return false
		}
		t.decode(r, int(n))
	}
}

// newRing returns the ring of a seek: the last one, if it is of the same size.
// t.mu is held.
func (t *track) newRing() *ring {
	latency := max(t.outConf.latency, t.out.Latency())
	ahead := max(aheadTime, 4*latency)
	if t.streamed() {
		ahead = max(ahead, streamAhead)
	}
	a, b := t.format.Frames(ahead), t.format.Frames(t.pastTime())
	for _, r := range []*ring{t.spare, t.next} {
		if r != nil && r.format == t.format && r.ahead == a && r.size == a+b {
			return r
		}
	}
	return newRing(t.format, a, b)
}

// pastTime is how far back from what it gave the speaker may be. t.mu is held.
func (t *track) pastTime() time.Duration {
	return 2*max(t.outConf.latency, t.out.Latency()) + 500*time.Millisecond
}

// load opens the source.
func (t *track) load() {
	t.closeSource()
	d, err := openSource(t.conn, t.sys, t.src)
	defer t.tellLoaded()
	if err != nil {
		if t.conn.Err() == nil {
			t.fail(err, true)
		}
		return
	}
	t.dec, t.at = d, 0
	f := d.Format()
	t.buf = make([]float32, chunk*f.Channels)
	t.mu.Lock()
	if t.conn.Err() != nil { // and Play may have asked for another since
		t.mu.Unlock()
		return
	}
	t.loaded = true
	t.decodeErr = nil
	tags := d.Tags()
	t.said = &tags
	t.told = d.d.Length()
	t.format, t.length, t.tags = f, t.told, t.said
	if n, ok := d.d.(interface{ Nowhere() bool }); ok {
		t.nowhere = n.Nowhere()
	}
	if t.streamed() {
		t.goal = 0
	}
	t.seekGoal()
	t.mu.Unlock()
	t.p.publish(t)
	t.helm.Poke()
}

func (t *track) tellLoaded() {
	t.mu.Lock()
	f := t.onLoad
	t.onLoad = nil
	t.mu.Unlock()
	if f != nil {
		f()
	}
}

func (t *track) closeSource() {
	if t.dec != nil {
		t.dec.Close()
		t.dec = nil
	}
}

// seekSource moves the decoder to a frame, or fails.
func (t *track) seekSource(to int64) bool {
	if t.streamed() {
		t.at = to // it only goes on
		return true
	}
	if err := t.dec.seekFrame(to); err != nil {
		t.fail(fmt.Errorf("audio: going to %v of %v: %w", t.format.Duration(to).Round(time.Millisecond), t.src, err), true)
		return false
	}
	t.at = to
	return true
}

// decode writes the next frames, at most n, into r.
func (t *track) decode(r *ring, n int) {
	at := t.at
	got, err := t.dec.read(t.buf[:n*t.format.Channels])
	if t.conn.Err() != nil {
		return
	}
	if n := t.dec.d.Length(); n != t.told { // a damaged file is not as long as it said
		t.told = n
		t.mu.Lock()
		t.length = n
		t.mu.Unlock()
		t.p.publish(t)
	}
	if err == io.EOF && t.around(r) {
		return
	}
	t.mu.Lock()
	t.at += int64(got)
	if r.eof || r.source() != at || r == t.next && t.served != t.seek {
		t.mu.Unlock() // a loop that was turned off, or a seek: nobody wants it any more
		return
	}
	before := r.ready()
	if got > 0 {
		r.tag(t.saying())
	}
	r.write(t.buf[:got*t.format.Channels])
	if err != nil {
		r.eof = true
		if err != io.EOF {
			t.decodeErr = fmt.Errorf("audio: reading %v: %w", t.src, err)
		}
	}
	tell := r.ready() && !before
	t.mu.Unlock()
	if tell {
		t.helm.Poke()
	}
}

// saying returns the tags of what the decoder gave last.
func (t *track) saying() *Tags {
	tags := t.dec.Tags()
	if s := t.said; s.Title != tags.Title || s.Artist != tags.Artist || s.Album != tags.Album || s.Track != tags.Track ||
		!bytes.Equal(s.Cover, tags.Cover) {
		t.said = &Tags{Title: tags.Title, Artist: tags.Artist, Album: tags.Album, Track: tags.Track, Cover: tags.Cover}
	}
	return t.said
}

// around goes on with the start of the sound after its end, if it loops.
func (t *track) around(r *ring) bool {
	t.mu.Lock()
	loop := t.loop && t.at > 0
	if loop {
		r.around = t.at
	}
	t.mu.Unlock()
	if !loop || !t.streamed() {
		return loop // and fill seeks
	}
	t.closeSource()
	d, err := openSource(t.conn, t.sys, t.src)
	if err == nil && d.Format() != t.format {
		d.Close()
		err = fmt.Errorf("audio: %v came back in another format: play it again", t.src)
	}
	if err != nil {
		t.mu.Lock()
		t.decodeErr = err
		t.mu.Unlock()
		return false
	}
	t.dec, t.at = d, 0
	return true
}

// fail stops the track for an error. reload says that its source must be
// opened again to go on.
func (t *track) fail(err error, reload bool) {
	err = &playError{refine(err, false)}
	t.mu.Lock()
	if t.closed || t.err != nil {
		t.mu.Unlock()
		return
	}
	t.err, t.reload = err, reload
	t.halt()
	t.mu.Unlock()
	t.hungUp()
	t.helm.Poke()
	t.p.publish(t)
	t.p.tell(t, func(o *playerOptions) {
		if o.onError != nil {
			o.onError(err)
		}
	})
}

// playError is the error of a player: a type of Tela's, which tela dev does
// not report as state that it cannot keep.
type playError struct{ err error }

func (e *playError) Error() string { return e.err.Error() }
func (e *playError) Unwrap() error { return e.err }

// ---- The stream ----

// steer is the work of the goroutine that moves the stream to what the track
// should do.
func (t *track) steer() (stay bool) {
	defer t.p.publish(t)
	for {
		t.mu.Lock()
		out := t.out
		sound := t.sounding()
		ready := t.sought()
		resume := ready || t.buffered()
		stale := t.live() && !t.loaded // it plays what was before the pause
		switch {
		case out != nil && (t.outErr != nil || t.killed):
			err := t.outErr
			if errors.Is(err, device.ErrYielded) {
				t.play = false // the system paused it: no error, and Play goes on
			}
			play := t.play
			t.mu.Unlock()
			t.shut()
			if err != nil && play { // a paused one opens another when it plays
				t.fail(t.silent(err), false)
			}
			continue

		case t.cutting:
			t.mu.Unlock()
			return true

		case t.running && (t.on && (!sound || ready || stale) || !t.on && sound && resume):
			t.mu.Unlock()
			t.cut()
			continue

		case t.running && t.on:
			t.mu.Unlock()
			return true

		case t.running:
			quiet := t.quietAt
			t.mu.Unlock()
			// The position is 0 until the device tells one, so a sound that is
			// shorter than the latency is not dropped before it is heard.
			if pos, _, _ := out.Position(); pos < quiet {
				return true
			}
			t.rest()
			continue

		case out != nil && (t.closed || t.play && !sound):
			t.mu.Unlock()
			t.shut()
			continue

		case t.closed:
			t.mu.Unlock()
			t.sys.Leave(t)
			return false

		case !t.play, !t.loaded, t.sys.Silent():
			t.mu.Unlock()
			return false

		case out == nil:
			t.mu.Unlock()
			if err := t.open(); err != nil {
				t.fail(t.silent(err), false)
				return false
			}
			t.filler.Poke()
			continue

		case resume:
			t.begin(0)
			t.mu.Unlock()
			if err := out.Start(); err != nil && !errors.Is(err, ErrClosed) {
				t.fail(t.silent(err), false)
			}
			return true
		}
		// Nothing to play yet: fill wakes it.
		over := t.seekTo < 0 && t.cur != nil && t.cur.eof
		t.mu.Unlock()
		if over {
			t.finish()
		}
		return false
	}
}

// silent is the error of a device that does not play the track.
func (t *track) silent(err error) error { return fmt.Errorf("audio: playing %v: %w", t.src, err) }

// sounding reports whether the stream, if there is one, is what should play.
// t.mu is held.
func (t *track) sounding() bool {
	return t.play && !t.closed && t.conf == t.outConf && (!t.loaded || t.format == t.shape)
}

// sought reports whether the place of a seek is ready to play. t.mu is held.
func (t *track) sought() bool {
	return t.seekTo >= 0 && t.loaded && t.served == t.seek && t.next != nil && t.next.ready()
}

// buffered reports whether the place where it is is ready to play. t.mu is
// held.
func (t *track) buffered() bool {
	return t.seekTo < 0 && t.loaded && t.cur != nil && t.cur.ready() && !t.cur.over()
}

// open opens the stream: one of the driver, or one that plays on no device for
// what has no sound (a silent video), and for a video that has no device.
func (t *track) open() error {
	name, id := t.p.owner.App()
	t.mu.Lock()
	conf, f, nowhere := t.conf, t.format, t.nowhere
	asked := conf
	t.opens++
	this := t.opens
	t.outErr = nil
	t.mu.Unlock()
	if conf.name == "" {
		conf.name = t.title()
	}
	cfg := device.Config{
		Device: conf.device, Format: f, Latency: conf.latency, Cuts: true, Yields: true,
		Name: conf.name, App: name, AppID: id,
		Process: t.process,
		Failed: func(err error) { // it may be before this returns, or after it is closed
			t.ask(func() {
				if t.opens == this {
					t.outErr = err
				}
			})
		},
	}
	var out device.Stream
	var err error
	acquired := false
	if !nowhere {
		out, err = t.openDevice(cfg)
		acquired = err == nil
		if err != nil && t.src.maker != nil {
			// A video goes on without its sound, as a browser's does.
			key := "audio: no device for " + t.src.String()
			t.p.owner.Warn(key, func() string {
				return fmt.Sprintf("%s: %s plays without its sound: %v", t.src.maker.Name, t.src, refine(err, false))
			})
			nowhere = true
		}
	}
	if nowhere {
		out, err = device.NewNull(t.sys.Pacer(), cfg)
	}
	if err != nil {
		return err
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.out, t.devOut, t.outConf, t.shape = out, acquired, asked, f
	t.given, t.ticks, t.tail, t.cutting, t.byGiven = 0, 0, nil, false, false
	if t.gainer, _ = out.(device.Gainer); t.gainer != nil {
		t.gainer.SetGain(t.volume)
	}
	t.contentAt = math.MaxInt64
	t.past = make([]float32, f.Frames(t.pastTime())*int64(f.Channels))
	for i := range t.tails {
		t.tails[i] = make([]float32, f.Frames(fadeTime)*int64(f.Channels))
	}
	return nil
}

// openDevice opens an output of the driver, which it acquires while it is open.
func (t *track) openDevice(cfg device.Config) (device.Stream, error) {
	drv, err := t.sys.Acquire(cfg.App, cfg.AppID)
	if err != nil {
		return nil, err
	}
	out, err := drv.OpenOutput(cfg)
	if err != nil {
		t.sys.Release()
		return nil, err
	}
	return out, nil
}

// title names the stream in the system's mixer.
func (t *track) title() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.tags != nil && t.tags.Title != "" {
		return t.tags.Title
	}
	name, _ := t.p.owner.App()
	return name
}

// shut closes the stream, where it is.
func (t *track) shut() {
	pos, _, ok := t.out.Position()
	t.out.Close()
	if t.devOut {
		t.sys.Release()
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.running {
		if ok {
			t.stay(pos)
		} else {
			t.stay(0)
		}
	}
	t.out, t.gainer, t.outErr, t.running, t.on, t.cutting = nil, nil, nil, false, false, false
	t.cuts++
}

// stay makes what the frame pos of the stream is the place where the track is.
// t.mu is held.
func (t *track) stay(pos int64) {
	t.cur.back(t.heard(pos))
	t.hold = t.cur.media(t.cur.rd)
	t.contentAt, t.contentEnd, t.contentFrom = math.MaxInt64, math.MaxInt64, t.cur.rd
}

// rest stops the stream, which only plays silence.
func (t *track) rest() {
	t.out.Stop()
	t.out.Flush()
	t.mu.Lock()
	defer t.mu.Unlock()
	t.stay(t.given)
	t.running = false
	t.cuts++
}

// cut goes from what is heard now, fading out, to what the track should play.
func (t *track) cut() {
	c, ok := t.out.(device.Cutter)
	t.mu.Lock()
	t.cutting, t.byGiven = true, !ok
	t.mu.Unlock()
	if ok {
		c.Cut(func(frame int64) {
			t.mu.Lock()
			defer t.mu.Unlock()
			t.cutAt(frame)
		})
	}
}

// cutAt does a cut: the frames of the stream from pos on will not be heard, and
// the next ones that process gives come after the one before it. t.mu is held.
func (t *track) cutAt(pos int64) {
	if !t.cutting {
		return
	}
	t.cutting, t.byGiven = false, false
	t.cuts++
	at := t.heard(pos)
	tail := t.fadeOut(pos)
	t.contentAt, t.contentFrom = t.given, at
	t.stay(t.given)
	t.tail = tail
	t.on = false
	n := int64(len(tail) / t.shape.Channels)
	t.quietAt = t.given + n
	if t.sounding() && (t.sought() || t.buffered()) {
		t.begin(n)
	}
}

// fadeOut returns a tail of what the stream gave from pos on, and would have
// given. t.mu is held.
func (t *track) fadeOut(pos int64) []float32 {
	ch := int64(t.shape.Channels)
	tail := t.newTail()
	size := int64(len(t.past)) / ch
	n := 0
	for i := max(pos, t.given-size); i < t.given && n < len(tail); i++ {
		n += copy(tail[n:], t.past[i%size*ch:(i%size+1)*ch])
	}
	n += t.playTail(tail[n:])
	if t.on {
		more := tail[n:]
		k := t.cur.read(more) * int(ch)
		t.amplify(more[:k])
		n += k
	}
	if n == 0 {
		return nil
	}
	for ; n < len(tail); n++ {
		tail[n] = tail[n-int(ch)]
	}
	return t.fall(tail)
}

// newTail returns a buffer for a tail, which the one that plays is not a part
// of.
func (t *track) newTail() []float32 {
	t.tails[0], t.tails[1] = t.tails[1], t.tails[0]
	return t.tails[0]
}

// fall makes samples go down to silence; it returns nil if they are it.
func (t *track) fall(s []float32) []float32 {
	ch := t.shape.Channels
	n := len(s) / ch
	loud := false
	for i := range n {
		level := 1 - float32(i+1)/float32(n+1)
		for c := range ch {
			loud = loud || s[i*ch+c] != 0
			s[i*ch+c] *= level
		}
	}
	if !loud {
		return nil
	}
	return s
}

// begin makes process play the ring after the next frames of its tail, from
// the place of the seek that is ready if there is one. t.mu is held.
func (t *track) begin(after int64) {
	if t.seekTo >= 0 {
		t.cur, t.next, t.spare = t.next, nil, t.cur
		t.seekTo = -1
	}
	r := t.cur
	t.hold = r.media(r.rd)
	t.contentAt, t.contentEnd, t.contentFrom = t.given+after, math.MaxInt64, r.rd
	t.on, t.running = true, true
	t.cuts++
	t.gain = t.level()
	t.fade = 0
	if t.hold == 0 && !t.live() { // which is joined in its middle
		t.fade = 1 // the sound starts as it does
	}
}

// finish ends a sound that was heard to its end.
func (t *track) finish() {
	t.mu.Lock()
	if err := t.decodeErr; err != nil {
		t.mu.Unlock()
		t.fail(err, true)
		return
	}
	if !t.play || t.closed || t.seekTo >= 0 || !t.cur.over() {
		t.mu.Unlock()
		t.helm.Poke()
		return
	}
	t.halt()
	t.ended = true
	if t.length != t.hold {
		t.length = t.hold // known now, or not what its header said
	}
	t.mu.Unlock()
	t.hungUp()
	t.p.publish(t)
	t.p.tell(t, func(o *playerOptions) {
		if o.onEnded != nil {
			o.onEnded()
		}
	})
}

// process is the function of the stream.
func (t *track) process(dst []float32) {
	t.mu.Lock()
	ch := t.shape.Channels
	if t.byGiven {
		t.cutAt(t.given)
	}
	i := t.playTail(dst)
	if t.on {
		for i < len(dst) {
			n := t.cur.read(dst[i:])
			if n == 0 {
				break
			}
			t.amplify(dst[i : i+n*ch])
			i += n * ch
		}
		if i < len(dst) {
			// Nothing is left, for now or at the end: the last sample fades.
			t.on = false
			t.contentEnd = t.given + int64(i/ch)
			t.tail = t.decay(dst[:i])
			t.quietAt = t.contentEnd + int64(len(t.tail)/ch)
			t.playTail(dst[i:])
		}
	}
	frames := int64(len(dst) / ch)
	t.remember(dst)
	t.given += frames
	t.ticks += frames
	tick := !t.on || t.ticks >= int64(t.shape.Rate/10)
	if tick {
		t.ticks = 0
	}
	low := t.cur.low()
	t.mu.Unlock()
	if tick {
		t.helm.Ring()
	}
	if low {
		t.filler.Ring()
	}
}

// playTail gives the tail, and returns how many samples.
func (t *track) playTail(dst []float32) int {
	n := copy(dst, t.tail)
	t.tail = t.tail[n:]
	return n
}

// decay returns a tail of the last frame given: the one at the end of before, or
// of the call before.
func (t *track) decay(before []float32) []float32 {
	ch := t.shape.Channels
	tail := t.newTail()
	switch size := int64(len(t.past) / ch); {
	case len(before) >= ch:
		copy(tail, before[len(before)-ch:])
	case t.given > 0:
		at := int((t.given - 1) % size)
		copy(tail, t.past[at*ch:(at+1)*ch])
	default:
		return nil
	}
	for i := ch; i < len(tail); i++ {
		tail[i] = tail[i-ch]
	}
	return t.fall(tail)
}

// amplify applies the volume, and the fade of a start, frame by frame while
// they change.
func (t *track) amplify(s []float32) {
	ch := t.shape.Channels
	gainStep := 1 / float32(t.shape.Frames(gainTime))
	fadeStep := 1 / float32(len(t.tails[0])/ch+1)
	level := t.level()
	for len(s) > 0 && (t.gain != level || t.fade != 1) {
		t.fade = min(t.fade+fadeStep, 1)
		switch d := level - t.gain; {
		case d > gainStep:
			t.gain += gainStep
		case d < -gainStep:
			t.gain -= gainStep
		default:
			t.gain = level
		}
		for c := range ch {
			s[c] *= t.gain * t.fade
		}
		s = s[ch:]
	}
	if t.gain != 1 {
		for i := range s {
			s[i] *= t.gain
		}
	}
}

// remember keeps what was given, for the tail of a cut.
func (t *track) remember(s []float32) {
	ch := int64(t.shape.Channels)
	size := int64(len(t.past)) / ch
	at := t.given
	if skip := int64(len(s))/ch - size; skip > 0 {
		s = s[skip*ch:]
		at += skip
	}
	n := copy(t.past[at%size*ch:], s)
	copy(t.past, s[n:])
}
