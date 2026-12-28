package video

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/audio"
	"github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/internal/audio/link"
	"github.com/kuronosu/tela/internal/video/media"
	"github.com/kuronosu/tela/telatest"
)

const ramp = "testdata/ramp-vp9-opus.webm"

// mountPlayer mounts a player of src, whose view shows its frames.
func mountPlayer(t *testing.T, src Source, opts ...PlayerOption) (*Player, *telatest.App) {
	t.Helper()
	var p *Player
	app := telatest.Mount(t, tela.C(func() tela.Node {
		p = UsePlayer(src, opts...)
		return p.View(h.Class("w-[64px]"))
	}))
	app.Pending()
	return p, app
}

// reelOf returns what the engine's reel holds, under its lock.
func reelOf[T any](p *Player, f func(r *reel) T) T {
	p.e.fm.Lock()
	defer p.e.fm.Unlock()
	return f(p.e.r)
}

// counting counts the seeks and the packets of a demuxer.
type counting struct {
	media.Demuxer
	seeks, reads *atomic.Int32
}

func (c counting) Seek(t time.Duration) (time.Duration, error) {
	c.seeks.Add(1)
	return c.Demuxer.Seek(t)
}

func (c counting) ReadPacket() (media.Packet, error) {
	c.reads.Add(1)
	return c.Demuxer.ReadPacket()
}

// failing is a decoder whose every packet fails.
type failing struct{ media.Decoder }

func (failing) Decode(media.Packet) ([]media.Frame, error) { return nil, errors.New("damaged") }
func (failing) Flush() ([]media.Frame, error)              { return nil, nil }

// An unmounted player leaves nothing: no goroutine, no stream, no member of
// the audio system, no frame held; and a seek while it plays holds the sound
// until its frame is shown, without waiting for gateLimit.
func TestUnmountEndsEverything(t *testing.T) {
	var p *Player
	var show tela.Setter[bool]
	inner := func() tela.Node {
		p = UsePlayer(File("testdata/ramp-vp9-opus.webm"), Loop(true))
		return p.View(h.Class("w-[64px]"))
	}
	app := telatest.Mount(t, tela.C(func() tela.Node {
		on, set := tela.UseState(true)
		show = set
		if !on {
			return h.Div()
		}
		return tela.C(inner)
	}))
	before := gateTimeouts.Load()
	p.Play()
	app.Advance(500 * time.Millisecond)
	p.Seek(1.45)
	app.Advance(800 * time.Millisecond) // and around the loop
	if n := gateTimeouts.Load() - before; n != 0 {
		t.Errorf("%d seeks waited for their frame until gateLimit", n)
	}
	sys := link.System(p.sound)
	show.Set(false)
	app.Pending()
	if p.e.work.Alive() || p.e.r != nil {
		t.Errorf("the engine is alive (%v) or holds its video (%v)", p.e.work.Alive(), p.e.r != nil)
	}
	if m := sys.Members(); len(m) != 0 {
		t.Errorf("%d members of the audio system are left", len(m))
	}
	for _, s := range app.Audio().Sounds() {
		if s.Playing {
			t.Errorf("the sound %q still plays", s.Name)
		}
	}
	app.ExpectReleases(0)
	app.ExpectIdle()
}

// A pause leaves the frame on screen, which may be one shown ahead of its
// time (lead): the clock settles where the pause left it, and what changes
// while it is paused (the volume, here) neither seeks nor decodes again. A
// seek while paused, to before that frame, shows the frame of its place.
func TestPauseKeepsTheFrame(t *testing.T) {
	p, app := mountPlayer(t, File(ramp))
	var seeks, reads atomic.Int32
	p.Play()
	app.Advance(100 * time.Millisecond)
	reelOf(p, func(r *reel) any {
		r.dmx = counting{r.dmx, &seeks, &reads}
		return nil
	})
	ahead := false
	for range 200 {
		app.Advance(time.Millisecond)
		if ahead = reelOf(p, func(r *reel) bool { return r.showing > p.Time() }); ahead {
			break
		}
	}
	if !ahead {
		t.Fatal("no frame was shown ahead of the clock")
	}
	showing := reelOf(p, func(r *reel) time.Duration { return r.showing })
	read := reads.Load()
	p.Pause()
	app.Advance(50 * time.Millisecond)
	p.SetVolume(0.5)
	app.Advance(10 * time.Millisecond)
	app.Pending()
	if n, k := seeks.Load(), reads.Load()-read; n != 0 || k != 0 {
		t.Errorf("paused, the engine sought %d times and read %d packets", n, k)
	}
	if got := reelOf(p, func(r *reel) time.Duration { return r.showing }); got != showing {
		t.Errorf("paused at %v, the frame of %v replaced that of %v", p.Time(), got, showing)
	}

	at := p.Time()
	p.Seek(at.Seconds())
	app.Advance(10 * time.Millisecond)
	app.Pending()
	if got := reelOf(p, func(r *reel) time.Duration { return r.showing }); got > at || seeks.Load() != 1 {
		t.Errorf("a seek to %v while paused shows the frame of %v (%d seeks)", at, got, seeks.Load())
	}
	app.ExpectIdle()
}

// A pause leaves the frames decoded ahead in the queue, which is full where they are
// many a second, or late. A seek to after them, near enough to decode on, shows the
// frame of its place and not the last of the queue. What a seek changes wakes the
// engine more than once, but a busy computer may give it one look for them all.
func TestSeekPastAFullQueue(t *testing.T) {
	p, app := mountPlayer(t, File(ramp))
	p.Play()
	app.Advance(100 * time.Millisecond)
	p.Pause()
	app.Advance(50 * time.Millisecond)
	app.Pending()
	const to = 1500 * time.Millisecond
	got := reelOf(p, func(r *reel) time.Duration {
		for len(r.queue) < maxQueue && !r.eof {
			p.e.decode(r, &r.queue, &r.eof)
		}
		if last := r.decoded(); last >= to || last < to-seekAhead {
			t.Fatalf("the queue ends at %v: a seek to %v does not decode on from it", last, to)
		}
		p.e.place(r, to, to, false, false, true)
		f, ok := r.pick(to)
		if !ok {
			t.Fatal("no frame to show")
		}
		f.Done()
		return f.PTS
	})
	if got != to {
		t.Errorf("a seek to %v while paused shows the frame of %v", to, got)
	}
}

// Play after the end, and a Seek(0) near the end once the sound was decoded
// to it, hold the sound until the first frame is shown, as any seek: only the
// start of a loop does not, whose frames are decoded before the end.
func TestReplayWaitsForTheFirstFrame(t *testing.T) {
	p, app := mountPlayer(t, File(ramp))
	at := func() time.Duration {
		p.e.gate.mu.Lock()
		defer p.e.gate.mu.Unlock()
		return p.e.gate.at
	}
	before := gateTimeouts.Load()
	defer func() {
		if n := gateTimeouts.Load() - before; n != 0 {
			t.Errorf("%d seeks waited for their frame until gateLimit", n)
		}
	}()
	p.Play()
	app.Advance(200 * time.Millisecond)
	p.Seek(1.5)
	app.Advance(700 * time.Millisecond)
	if !p.Ended.Get() || at() != 1500*time.Millisecond {
		t.Fatalf("ended %v at %v, the gate at %v", p.Ended.Get(), p.Time(), at())
	}
	p.Play()
	app.Advance(50 * time.Millisecond)
	if at() != 0 {
		t.Errorf("Play after the end: the sound did not wait for the first frame (the gate at %v)", at())
	}

	p.Seek(1.5)
	app.Advance(350 * time.Millisecond)
	if at() != 1500*time.Millisecond {
		t.Fatalf("the gate at %v after a seek to 1.5 s", at())
	}
	p.Seek(0)
	app.Advance(50 * time.Millisecond)
	if at() != 0 {
		t.Errorf("Seek(0) near the end: the sound did not wait for the first frame (the gate at %v)", at())
	}
}

// A video whose frames all fail to decode does not hold the sound of a seek
// until gateLimit: there is no frame to wait for.
func TestSeekWithoutFrames(t *testing.T) {
	p, app := mountPlayer(t, File(ramp))
	reelOf(p, func(r *reel) any {
		r.dec = failing{r.dec}
		return nil
	})
	before := gateTimeouts.Load()
	p.Play()
	app.Advance(100 * time.Millisecond)
	p.Seek(1.2)
	app.Advance(100 * time.Millisecond)
	if n := gateTimeouts.Load() - before; n != 0 {
		t.Errorf("%d seeks waited for a frame until gateLimit", n)
	}
	if now := p.Time(); now < 1250*time.Millisecond {
		t.Errorf("the sound is at %v 100 ms after a seek to 1.2 s", now)
	}
}

// An autoplayed stream: the engine has its source before the player of the
// sound opens it, so the session of the load is the engine's and the frames
// play.
func TestAutoplayedStream(t *testing.T) {
	data, err := os.ReadFile(ramp)
	if err != nil {
		t.Fatal(err)
	}
	var p *Player
	var opens, early atomic.Int32
	src := Stream("live", func(context.Context) (io.ReadCloser, error) {
		opens.Add(1)
		p.e.mu.Lock()
		if p.e.src.IsZero() {
			early.Add(1)
		}
		p.e.mu.Unlock()
		return io.NopCloser(bytes.NewReader(data)), nil
	})
	app := telatest.Mount(t, tela.C(func() tela.Node {
		p = UsePlayer(src, Autoplay(true))
		return p.View(h.Class("w-[64px]"))
	}))
	app.Advance(300 * time.Millisecond)
	app.Pending()
	if opens.Load() != 1 || early.Load() != 0 {
		t.Errorf("opened %d times, %d before the engine had the source", opens.Load(), early.Load())
	}
	p.e.mu.Lock()
	sess := p.e.session
	p.e.mu.Unlock()
	if sess == nil || p.VideoWidth.Latest() != 64 || !reelOf(p, func(r *reel) bool { return r != nil && r.shown }) {
		t.Errorf("the session %v, VideoWidth %d: the frames do not play", sess != nil, p.VideoWidth.Latest())
	}
}

// The packets of a stream's video that no reel takes are dropped.
func TestFeedDropsWhatNoReelTakes(t *testing.T) {
	pokes := 0
	f := &feed{track: 1, poke: func() { pokes++ }}
	f.push(media.Packet{Track: 1, Data: []byte{1}})
	f.push(media.Packet{Track: 2, Data: []byte{2}})
	if _, ok, _ := f.next(); !ok || pokes != 1 {
		t.Fatalf("the feed does not give its packet (%d pokes)", pokes)
	}
	f.push(media.Packet{Track: 1, Data: []byte{3}})
	f.close()
	f.push(media.Packet{Track: 1, Data: []byte{4}})
	if p, ok, _ := f.next(); ok || pokes != 2 {
		t.Errorf("a closed feed gives %v (%d pokes)", p.Data, pokes)
	}
}

// Play after an error opens the source again, its frames too: the file was
// not there when the player mounted.
func TestPlayAfterAnErrorOpensTheFrames(t *testing.T) {
	data, err := os.ReadFile(ramp)
	if err != nil {
		t.Fatal(err)
	}
	path := t.TempDir() + "/late.webm"
	p, app := mountPlayer(t, File(path))
	if p.Err.Get() == nil {
		t.Fatal("no error for a file that is not there")
	}
	if !reelOf(p, func(r *reel) bool { return r != nil && r.none && r.dmx == nil && r.closer == nil }) {
		t.Error("the engine holds what it could not open")
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	p.Play()
	app.Advance(600 * time.Millisecond)
	app.Pending()
	if p.Err.Get() != nil || p.Paused.Get() || p.VideoWidth.Latest() != 64 {
		t.Fatalf("played again: error %v, paused %v, VideoWidth %d", p.Err.Get(), p.Paused.Get(), p.VideoWidth.Latest())
	}
	if got := reelOf(p, func(r *reel) time.Duration { return r.showing }); got < 500*time.Millisecond || got > 600*time.Millisecond {
		t.Errorf("at %v the frame of %v is shown", p.Time(), got)
	}
}

// A file without a picture that Tela plays (H.264) leaves nothing open for
// the frames.
func TestNoPictureHoldsNothing(t *testing.T) {
	p, _ := mountPlayer(t, File("testdata/h264.mp4"))
	if !reelOf(p, func(r *reel) bool { return r != nil && r.none && r.dmx == nil && r.closer == nil && r.dec == nil }) {
		t.Error("the engine holds the file of a video it does not show")
	}
}

// A step for a source that the player left does not end the Load of the
// first frame of the new one.
func TestLoadOfTheNewSource(t *testing.T) {
	p, _ := mountPlayer(t, File(ramp))
	// An engine of the app whose worker does nothing: the test is its steps.
	e := newEngine(p.e.owner, p.tex, nil, nil)
	e.work = link.System(p.sound).Worker(func() bool { return false })
	e.gate = newGate(func() {})
	with := func(path string) audio.Source { return link.With(File(path).a, p.maker).(audio.Source) }
	e.setSource(with(ramp))
	old := e.gen
	e.setSource(with("testdata/ramp-av1-opus.mp4"))
	e.loaded(old)
	if e.loading == nil {
		t.Error("a step for the source before ended the Load of the new one")
	}
	e.loaded(e.gen)
	if e.loading != nil {
		t.Error("the step for the new source did not end its Load")
	}
}

// echo is a demuxer and a decoder: a frame for each time, given back into done.
type echo struct {
	media.Demuxer
	at   []time.Duration
	done int
}

func (e *echo) ReadPacket() (media.Packet, error) {
	if len(e.at) == 0 {
		return media.Packet{}, io.EOF
	}
	p := media.Packet{PTS: e.at[0]}
	e.at = e.at[1:]
	return p, nil
}
func (e *echo) Decode(p media.Packet) ([]media.Frame, error) {
	return []media.Frame{{PTS: p.PTS, Release: func() { e.done++ }}}, nil
}
func (e *echo) Flush() ([]media.Frame, error) { return nil, nil }
func (e *echo) Reset()                        {}
func (e *echo) Close() error                  { return nil }

// The frames that the edits of a file cut are decoded and not shown.
func TestHiddenFrames(t *testing.T) {
	x := &echo{at: []time.Duration{0, media.Hidden, media.Hidden, time.Second}}
	r := &reel{dmx: x, dec: x}
	var got []time.Duration
	for end := false; !end; {
		var frames []media.Frame
		frames, end, _, _ = (&engine{}).decodeNext(r)
		for _, f := range frames {
			got = append(got, f.PTS)
		}
	}
	if !slices.Equal(got, []time.Duration{0, time.Second}) || x.done != 2 {
		t.Errorf("shown %v, %d given back", got, x.done)
	}
}

// one is a demuxer of a packet.
type one struct {
	media.Demuxer
	p media.Packet
}

func (o one) ReadPacket() (media.Packet, error) { return o.p, nil }

// All the times of a Live count from its first packet, also those of a frame that is
// not shown.
func TestFromNow(t *testing.T) {
	d := &fromNow{Demuxer: one{p: media.Packet{PTS: media.Hidden, DTS: time.Second, Place: 1200 * time.Millisecond}}}
	if p, err := d.ReadPacket(); err != nil || p.PTS != media.Hidden || p.DTS != 0 || p.Place != 200*time.Millisecond {
		t.Errorf("%+v, %v", p, err)
	}
}
