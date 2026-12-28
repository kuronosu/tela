package audio_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/audio"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/telatest"
)

// tagged adds the title and the artist to a WAV file, in a LIST INFO chunk.
func tagged(wav []byte, title, artist string) []byte {
	var info []byte
	field := func(id, v string) {
		info = append(info, id...)
		info = binary.LittleEndian.AppendUint32(info, uint32(len(v)+1))
		info = append(info, v...)
		info = append(info, 0)
		if (len(v)+1)&1 != 0 {
			info = append(info, 0)
		}
	}
	field("INAM", title)
	field("IART", artist)
	chunk := append([]byte("LIST"), binary.LittleEndian.AppendUint32(nil, uint32(4+len(info)))...)
	chunk = append(chunk, "INFO"...)
	chunk = append(chunk, info...)
	i := bytes.Index(wav, []byte("data")) // the chunk goes before the samples
	out := slices.Concat(wav[:i], chunk, wav[i:])
	binary.LittleEndian.PutUint32(out[4:], uint32(len(out)-8))
	return out
}

// jingle is a sound of two seconds, with a title and an artist.
func jingle(t testing.TB) audio.Source {
	return audio.Bytes(tagged(encoded(t, audio.WAV, mono, sine(2*time.Minute, 440)), "Jingle", "The Bells"))
}

// radio is an app with a player and its session, and the buttons of a list.
type radio struct {
	*audio.Player
	app          *telatest.App
	builds       int
	nexts, prevs int
	win          tela.WindowHandle
	setSrc       tela.Setter[audio.Source]
	showSession  tela.Setter[bool]
	with         tela.Setter[bool]
}

func session(t testing.TB, src audio.Source, spec audio.MediaSession, opts ...telatest.Option) *radio {
	t.Helper()
	r := &radio{}
	hook := func() tela.Node {
		s := spec
		s.OnNext = func() { r.nexts++ }
		s.OnPrevious = func() { r.prevs++ }
		audio.UseMediaSession(r.Player, s)
		return nil
	}
	inner := func() tela.Node {
		r.builds++
		r.win = tela.UseWindow()
		src, setSrc := tela.UseState(src)
		r.setSrc = setSrc
		show, setShow := tela.UseState(true)
		r.showSession = setShow
		r.Player = audio.UsePlayer(src)
		return Div(Text("radio"), If(show, tela.C(hook)))
	}
	outer := func() tela.Node {
		on, setOn := tela.UseState(true)
		r.with = setOn
		if !on {
			return Div()
		}
		return tela.C(inner)
	}
	r.app = telatest.Mount(t, tela.C(outer), opts...)
	return r
}

func TestMediaSessionFromTags(t *testing.T) {
	r := session(t, jingle(t), audio.MediaSession{}, telatest.Title("Radio"))
	m := r.app.MediaSession()
	if m == nil {
		t.Fatal("no session")
	}
	if m.Title != "Jingle" || m.Artist != "The Bells" || m.State != "paused" || m.Duration != 2*time.Minute || m.Position != 0 {
		t.Errorf("session %+v", m)
	}
	for _, a := range []string{"play", "pause", "stop", "seekto", "seekforward", "seekbackward", "nexttrack", "previoustrack", "raise", "setvolume"} {
		if !slices.Contains(m.Actions, a) {
			t.Errorf("no %q in %v", a, m.Actions)
		}
	}
	if !m.HasVolume || m.Volume != 1 {
		t.Errorf("volume %v %v", m.HasVolume, m.Volume)
	}
}

func TestMediaSessionOverTags(t *testing.T) {
	art := []byte("\x89PNG\r\n\x1a\nrest")
	r := session(t, jingle(t), audio.MediaSession{Title: "Mine", Album: "Rings", Artwork: art})
	m := r.app.MediaSession()
	if m.Title != "Mine" || m.Artist != "The Bells" || m.Album != "Rings" || string(m.Artwork) != string(art) {
		t.Errorf("session %+v", m)
	}
	// An image that is neither of the two is not given to the system.
	r = session(t, jingle(t), audio.MediaSession{Artwork: []byte("GIF89a")})
	if m := r.app.MediaSession(); m == nil || len(m.Artwork) != 0 {
		t.Errorf("session %+v", m)
	}
}

func TestMediaSessionFromTheFilesCover(t *testing.T) {
	data, err := os.ReadFile("../internal/audio/flac/testdata/s16_stereo_seek.flac")
	if err != nil {
		t.Fatal(err)
	}
	r := session(t, audio.Bytes(data), audio.MediaSession{})
	m := r.app.MediaSession()
	if m == nil || m.Title != "Tela etude" || m.Artist != "The Tones" || m.Album != "Synthetic" || string(m.Artwork[1:4]) != "PNG" {
		t.Errorf("session %+v", m)
	}
	if tags := r.Tags.Get(); tags.Title != "Tela etude" || len(tags.Cover) != len(m.Artwork) {
		t.Errorf("Tags are %q with a cover of %d bytes", tags.Title, len(tags.Cover))
	}
}

func TestMediaSessionTitleIsTheApps(t *testing.T) {
	r := session(t, audio.Bytes(encoded(t, audio.WAV, mono, sine(time.Second, 440))), audio.MediaSession{}, telatest.Title("Radio"))
	if m := r.app.MediaSession(); m == nil || m.Title != "Radio" {
		t.Errorf("session %+v", m)
	}
}

func TestMediaSessionActions(t *testing.T) {
	r := session(t, jingle(t), audio.MediaSession{})
	app := r.app
	state := func() *telatest.MediaSession {
		t.Helper()
		m := app.MediaSession()
		if m == nil {
			t.Fatal("no session")
		}
		return m
	}

	app.SendMediaAction("toggle") // the play/pause key
	if r.Paused.Latest() {
		t.Error("the key did not play")
	}
	if m := state(); m.State != "playing" {
		t.Errorf("state %q", m.State)
	}
	app.Advance(5 * time.Second)
	if m := state(); m.Position != 5*time.Second || m.State != "playing" {
		t.Errorf("after 5 s: %q at %v", m.State, m.Position)
	}
	if len(app.Audio().Sounds()) != 1 {
		t.Error("nothing sounds")
	}

	app.SendMediaAction("toggle")
	app.Advance(time.Second)
	// The session has the place of the pause or that of the end of its 5 ms
	// fade, whichever the sound had reached when it was told.
	if m := state(); m.State != "paused" || m.Position < 5*time.Second || m.Position > 5005*time.Millisecond || !r.Paused.Latest() {
		t.Errorf("paused: %q at %v", m.State, m.Position)
	}
	app.SendMediaAction("play")
	app.SendMediaAction("pause")
	if m := state(); m.State != "paused" {
		t.Errorf("state %q", m.State)
	}

	app.SeekMedia(time.Minute)
	if m := state(); m.Position != time.Minute || r.Time() != time.Minute {
		t.Errorf("seek: %v, the player is at %v", m.Position, r.Time())
	}
	app.SendMediaAction("seekforward")
	if m := state(); m.Position != time.Minute+10*time.Second {
		t.Errorf("forward: %v", m.Position)
	}
	app.SendMediaAction("seekbackward")
	app.SendMediaAction("seekbackward")
	if m := state(); m.Position != 50*time.Second {
		t.Errorf("backward: %v", m.Position)
	}
	app.SeekMedia(time.Hour) // past the end
	if m := state(); m.Position != 2*time.Minute {
		t.Errorf("past the end: %v", m.Position)
	}

	app.SendMediaAction("play") // from the end it starts over
	app.Advance(3 * time.Second)
	if m := state(); m.State != "playing" || m.Position != 3*time.Second {
		t.Errorf("play at the end: %q at %v", m.State, m.Position)
	}
	app.SendMediaAction("stop")
	if m := state(); m.State != "none" || m.Position != 0 || !r.Paused.Latest() {
		t.Errorf("stop: %q at %v", m.State, m.Position)
	}
	app.SendMediaAction("toggle")
	if m := state(); m.State != "playing" {
		t.Errorf("after stop, play: %q", m.State)
	}

	app.SendMediaAction("nexttrack")
	app.SendMediaAction("nexttrack")
	app.SendMediaAction("previoustrack")
	if r.nexts != 2 || r.prevs != 1 {
		t.Errorf("next %d, previous %d", r.nexts, r.prevs)
	}

	app.SetMediaVolume(0.25)
	if v := r.Volume.Latest(); v != 0.25 {
		t.Errorf("volume %v", v)
	}
	if m := state(); m.Volume != 0.25 {
		t.Errorf("session volume %v", m.Volume)
	}
	r.SetMuted(true)
	if m := state(); m.Volume != 0 {
		t.Errorf("muted: session volume %v", m.Volume)
	}
	app.SetMediaVolume(0.5)
	if r.Muted.Latest() || r.Volume.Latest() != 0.5 {
		t.Errorf("muted %v, volume %v", r.Muted.Latest(), r.Volume.Latest())
	}
}

func TestMediaSessionModes(t *testing.T) {
	src := jingle(t)
	app := telatest.Mount(t, tela.C(func() tela.Node {
		shuffle, setShuffle := tela.UseState(false)
		repeat, setRepeat := tela.UseState(audio.RepeatAll)
		p := audio.UsePlayer(src, audio.Loop(repeat == audio.RepeatOne))
		audio.UseMediaSession(p, audio.MediaSession{
			Shuffle: shuffle, OnShuffle: setShuffle.Set,
			Repeat: repeat, OnRepeat: setRepeat.Set,
		})
		return Div(Textf("shuffle %v, repeat %d", shuffle, repeat))
	}))
	m := app.MediaSession()
	if m.Shuffle || m.Repeat != "all" || !slices.Contains(m.Actions, "setshuffle") || !slices.Contains(m.Actions, "setrepeat") {
		t.Errorf("session %+v", m)
	}
	app.SetMediaShuffle(true)
	app.SetMediaRepeat("one")
	app.ExpectText("shuffle true, repeat 1")
	if m := app.MediaSession(); !m.Shuffle || m.Repeat != "one" {
		t.Errorf("after the user's: %+v", m)
	}
	app.SendMediaAction("play")
	app.Advance(2*time.Minute + time.Second)
	if m := app.MediaSession(); m.State != "playing" || m.Position > 2*time.Second {
		t.Errorf("RepeatOne with Loop: %q at %v", m.State, m.Position)
	}
	app.SetMediaShuffle(false)
	app.SetMediaRepeat("off")
	app.ExpectText("shuffle false, repeat 0")

	// Without the functions the system offers no control, and shows no mode.
	r := session(t, src, audio.MediaSession{Shuffle: true, Repeat: audio.RepeatOne})
	if m := r.app.MediaSession(); m.Shuffle || m.Repeat != "off" || slices.Contains(m.Actions, "setshuffle") || slices.Contains(m.Actions, "setrepeat") {
		t.Errorf("session %+v", m)
	}
}

// The session of a radio that is off stays, and its keys turn it on.
func TestMediaSessionOfALive(t *testing.T) {
	radio := live(func(_ context.Context, n int) (io.Reader, error) {
		return bytes.NewReader(titled(t, fmt.Sprint("Song ", n))), nil
	})
	r := session(t, radio.Source, audio.MediaSession{})
	plays := func() bool { return !r.Waiting.Get() }
	r.Play()
	r.app.WaitFor("it plays", plays)
	r.app.Advance(500 * time.Millisecond)
	r.app.SendMediaAction("pause")
	r.app.Advance(time.Second)
	if m := r.app.MediaSession(); m == nil || m.State != "paused" || m.Title != "Song 1" {
		t.Errorf("off: %+v", m)
	}
	radio.expect(t, r.app, "off", 1, 1)
	r.app.SendMediaAction("play")
	r.app.WaitFor("it plays again", plays)
	r.app.Advance(500 * time.Millisecond)
	if m := r.app.MediaSession(); m == nil || m.State != "playing" || m.Title != "Song 2" || m.Position != 500*time.Millisecond {
		t.Errorf("on: %+v", m)
	}
}

func TestMediaSessionFollowsThePlayer(t *testing.T) {
	r := session(t, jingle(t), audio.MediaSession{})
	// Whoever drives the player, the session follows: a seek of the app, the end.
	r.Play()
	r.app.Advance(2 * time.Second)
	r.Seek(90)
	if m := r.app.MediaSession(); m.Position != 90*time.Second || m.State != "playing" {
		t.Errorf("after a seek: %q at %v", m.State, m.Position)
	}
	r.app.Advance(40 * time.Second)
	m := r.app.MediaSession()
	if m.State != "paused" || m.Position != 2*time.Minute {
		t.Errorf("at the end: %q at %v", m.State, m.Position)
	}
}

func TestMediaSessionLoopJumps(t *testing.T) {
	src := audio.Bytes(encoded(t, audio.WAV, mono, sine(10*time.Second, 440)))
	app := telatest.Mount(t, tela.C(func() tela.Node {
		p := audio.UsePlayer(src, audio.Loop(true), audio.Autoplay(true))
		audio.UseMediaSession(p, audio.MediaSession{})
		return Div(Text("loop"))
	}))
	app.Advance(9 * time.Second)
	app.Advance(3 * time.Second) // the loop's turn
	m := app.MediaSession()
	if m.State != "playing" || m.Position < 1900*time.Millisecond || m.Position > 2100*time.Millisecond {
		t.Errorf("after the loop: %q at %v, want about 2s", m.State, m.Position)
	}
}

func TestMediaSessionNewSource(t *testing.T) {
	r := session(t, jingle(t), audio.MediaSession{})
	other := audio.Bytes(tagged(encoded(t, audio.WAV, mono, sine(30*time.Second, 440)), "Second", "Others"))
	r.Play()
	r.app.Advance(time.Second)
	r.setSrc.Set(other)
	m := r.app.MediaSession()
	if m.Title != "Second" || m.Artist != "Others" || m.Duration != 30*time.Second || m.Position != 0 || m.State != "paused" {
		t.Errorf("session %+v", m)
	}
	r.setSrc.Set(audio.Source{})
	if m := r.app.MediaSession(); m != nil {
		t.Errorf("a player without a source has the session %+v", m)
	}
}

func TestMediaSessionEndsWithTheComponent(t *testing.T) {
	r := session(t, jingle(t), audio.MediaSession{})
	r.Play()
	if r.app.MediaSession() == nil {
		t.Fatal("no session")
	}
	r.showSession.Set(false)
	if m := r.app.MediaSession(); m != nil {
		t.Errorf("the hook is gone, and there is %+v", m)
	}
	r.showSession.Set(true)
	if m := r.app.MediaSession(); m == nil || m.State != "playing" {
		t.Errorf("session %+v", m)
	}
	r.with.Set(false)
	if m := r.app.MediaSession(); m != nil {
		t.Errorf("the component is gone, and there is %+v", m)
	}
}

func TestMediaSessionOfTheLatestPlayer(t *testing.T) {
	var a, b *audio.Player
	var showB tela.Setter[bool]
	app := telatest.Mount(t, tela.C(func() tela.Node {
		on, set := tela.UseState(true)
		showB = set
		return Div(
			tela.C(func() tela.Node {
				a = audio.UsePlayer(audio.Bytes(tagged(encoded(t, audio.WAV, mono, sine(time.Minute, 440)), "A", "")))
				audio.UseMediaSession(a, audio.MediaSession{})
				return Div(Text("a"))
			}),
			If(on, tela.C(func() tela.Node {
				b = audio.UsePlayer(audio.Bytes(tagged(encoded(t, audio.WAV, mono, sine(time.Minute, 330)), "B", "")))
				audio.UseMediaSession(b, audio.MediaSession{})
				return Div(Text("b"))
			})))
	}))
	title := func() string {
		t.Helper()
		m := app.MediaSession()
		if m == nil {
			t.Fatal("no session")
		}
		return m.Title
	}
	if got := title(); got != "B" { // none has played: the latest mounted
		t.Errorf("at first %q", got)
	}
	a.Play()
	if got := title(); got != "A" {
		t.Errorf("A plays: %q", got)
	}
	b.Play()
	if got := title(); got != "B" {
		t.Errorf("B started last: %q", got)
	}
	app.SendMediaAction("pause") // acts on B
	if !b.Paused.Latest() || a.Paused.Latest() {
		t.Errorf("B paused %v, A paused %v", b.Paused.Latest(), a.Paused.Latest())
	}
	showB.Set(false)
	if got := title(); got != "A" {
		t.Errorf("B is gone: %q", got)
	}
	if m := app.MediaSession(); m.State != "playing" {
		t.Errorf("state %q", m.State)
	}
}

func TestMediaSessionRaise(t *testing.T) {
	r := session(t, jingle(t), audio.MediaSession{})
	r.win.Hide()
	if !r.app.WindowState().Hidden {
		t.Fatal("the window is not hidden")
	}
	r.app.SendMediaAction("raise")
	if r.app.WindowState().Hidden {
		t.Error("raise did not show the window")
	}
}

func TestMediaSessionUnsupported(t *testing.T) {
	r := session(t, jingle(t), audio.MediaSession{}, telatest.WithUnsupported(telatest.MediaSessions))
	r.Play()
	r.app.Advance(time.Second)
	if m := r.app.MediaSession(); m != nil {
		t.Errorf("session %+v", m)
	}
	if r.Paused.Latest() || r.Time() != time.Second {
		t.Errorf("the player does not play: %v at %v", r.Paused.Latest(), r.Time())
	}
}

func TestMediaSessionCostsNothingWhilePlaying(t *testing.T) {
	src := audio.Bytes(encoded(t, audio.WAV, mono, sine(time.Minute, 440)))
	with := func(session bool) (telatest.Stats, int) {
		app := telatest.Mount(t, tela.C(func() tela.Node {
			p := audio.UsePlayer(src, audio.Autoplay(true))
			if session {
				audio.UseMediaSession(p, audio.MediaSession{OnNext: func() {}})
			}
			return Div(TextFn(func() string { return clock(p.CurrentTime.Get()) }))
		}))
		app.Advance(time.Second) // started
		updates := 0
		if session {
			updates = app.MediaSession().Updates
		}
		st := app.Measure(func() { app.Advance(30 * time.Second) })
		if session {
			updates = app.MediaSession().Updates - updates
		}
		return st, updates
	}
	without, _ := with(false)
	st, updates := with(true)
	if st != without {
		t.Errorf("30 s of sound with a session did %+v, without it %+v", st, without)
	}
	if updates != 0 {
		t.Errorf("the session was sent %d times while it played", updates)
	}
}

// A window that closes pauses the app's player, which its session was about to
// tell: the next one is told to the system all the same.
func TestMediaSessionOfAWindowThatCloses(t *testing.T) {
	src := jingle(t)
	var open tela.Setter[bool]
	app := telatest.Mount(t, tela.C(func() tela.Node {
		on, set := tela.UseState(true)
		open = set
		p := audio.UsePlayer(src, audio.Autoplay(true))
		controls := func() tela.Node {
			tela.UseMount(func() func() { return p.Toggle })
			audio.UseMediaSession(p, audio.MediaSession{})
			return Div(Text("song"))
		}
		return Div(If(on, tela.Component(tela.Window{
			Title: "Song", Width: 200, Height: 100, OnClose: func() { set.Set(false) }, Root: tela.C(controls)})))
	}))
	for i := range 3 {
		if m := app.MediaSession(); m == nil || m.Title != "Jingle" {
			t.Fatalf("time %d: the session is %+v", i+1, m)
		}
		open.Set(false)
		if m := app.MediaSession(); m != nil {
			t.Fatalf("time %d: the window is closed, and the session is %+v", i+1, m)
		}
		open.Set(true)
	}
}

// A stream without data is paused for the system, whose clock would go on, and
// the play/pause key pauses it.
func TestMediaSessionWhileWaiting(t *testing.T) {
	data := encoded(t, audio.WAV, mono, sine(4*time.Second, 440))
	const second = 48000 * 3
	pr, pw := io.Pipe()
	defer pw.Close()
	r := session(t, stream("slow", func(context.Context) (io.Reader, error) { return pr, nil }), audio.MediaSession{})
	r.Play()
	pw.Write(data[:second])
	r.app.WaitFor("the stream plays", func() bool { return r.app.MediaSession().State == "playing" })
	r.app.Advance(2 * time.Second)
	r.app.WaitFor("the data ends", r.Waiting.Get)
	m := r.app.MediaSession()
	if m.State != "paused" || m.Position < 900*time.Millisecond || m.Position > time.Second {
		t.Errorf("without data: %s at %v", m.State, m.Position)
	}
	at := m.Position
	r.app.Advance(3 * time.Second)
	if m := r.app.MediaSession(); m.Position != at {
		t.Errorf("the time went on without data: %v after %v", m.Position, at)
	}
	pw.Write(data[second : 2*second])
	r.app.WaitFor("it goes on", func() bool { return r.app.MediaSession().State == "playing" })
	r.app.Advance(2 * time.Second)
	r.app.WaitFor("the data ends again", r.Waiting.Get)
	r.app.SendMediaAction("toggle")
	if !r.Paused.Get() {
		t.Error("the play/pause key does not pause a player that waits")
	}
}
