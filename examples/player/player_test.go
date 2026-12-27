package main

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/telatest"
)

const windowW, windowH = 1280, 800

// barW is the width of the seek bar the layout gives: the card's content
// width: 380 less the padding (2 * 24) and the border (2 * 1). Only the
// tests know it.
const barW = 330

// knobW is the width of the slider's knob, which stays inside the bar: its
// center runs from half of it to barW minus half.
const knobW = 16

// mount opens the screen in the window of main (kit's theme, always dark);
// dev mode is on, so any dev message fails the test. The app has a sound card
// of its own whose clock is the app's (telatest's App.Audio): what plays
// follows the buttons, and nothing is heard outside.
func mount(t *testing.T, w, h float32, root tela.Component, opts ...telatest.Option) *telatest.App {
	t.Helper()
	app := App
	app.Root = root
	opts = append([]telatest.Option{telatest.Size(w, h), telatest.Timeout(30 * time.Second)}, opts...)
	return telatest.MountApp(t, app, opts...)
}

// queue is the six pieces, as the app reads them from their tags.
func queue() []*Track { return initialQueue() }

// TestPhoneGolden is the player on a phone: its background goes under the
// status bar and the home indicator, with no line where they start.
func TestPhoneGolden(t *testing.T) {
	a := mount(t, 390, 844, Preview(), telatest.WithInsets(telatest.Insets{Top: 47, Bottom: 34}), telatest.CheckDamage())
	a.Golden("player_phone.png")
}

func TestNoDevMessages(t *testing.T) {
	for _, s := range [][2]float32{{windowW, windowH}, {800, 600}, {700, 420}, {1600, 900}} {
		mount(t, s[0], s[1], Player{})
	}
}

// TestPieces checks the music that is embedded: six pieces in the four formats
// that the example plays, with their title and artist in the tags and a
// length of 20 to 40 seconds.
func TestPieces(t *testing.T) {
	want := []struct{ title, artist, ext string }{
		{"Midnight Drive", "Neon Harbor", ".opus"},
		{"Paper Planes", "The Lanterns", ".mp3"},
		{"Slow Tide", "Marlowe", ".flac"},
		{"Golden Hour", "Aster & Pine", ".ogg"},
		{"Static Bloom", "Okabe", ".opus"},
		{"Low Orbit", "Neon Harbor", ".ogg"},
	}
	q := queue()
	if len(q) != len(want)+len(bundledClips) {
		t.Fatalf("%d tracks, want %d pieces and %d video", len(q), len(want), len(bundledClips))
	}
	total := 0
	for i, w := range want {
		if q[i].Title != w.title || q[i].Artist != w.artist || !strings.HasSuffix(bundled[i], w.ext) {
			t.Errorf("piece %d is %q by %q (%s), want %q by %q (%s)", i, q[i].Title, q[i].Artist, bundled[i], w.title, w.artist, w.ext)
		}
		if q[i].Length < 20 || q[i].Length > 40 {
			t.Errorf("%q lasts %.1f s, want 20 to 40", q[i].Title, q[i].Length)
		}
		f, err := music.ReadFile("music/" + bundled[i])
		if err != nil {
			t.Fatal(err)
		}
		total += len(f)
	}
	if total > 900_000 {
		t.Errorf("the music is %d bytes, want less than 900 KB", total)
	}
}

// TestGolden is Preview (fourteen seconds in, paused), at scale 1, and
// the same moment playing, which is how the player looks most of the time.
func TestGolden(t *testing.T) {
	for _, scale := range []float64{1} {
		t.Run(fmt.Sprintf("x%g", scale), func(t *testing.T) {
			mount(t, windowW, windowH, Preview(), telatest.Scale(scale)).Golden(fmt.Sprintf("player_x%g.png", scale))
		})
	}
	t.Run("playing", func(t *testing.T) {
		a := mount(t, windowW, windowH, Preview())
		a.Click(playBtn)
		a.Advance(500 * time.Millisecond) // 0:14, still
		a.MouseMove(5, 5)
		a.Golden("player_playing.png")
	})
}

var (
	seekBar  = telatest.ByTestID("seek")
	seekKnob = telatest.ByRole("slider", "Seek")
	playBtn  = telatest.ByRole("button", "Play")
	pauseBtn = telatest.ByRole("button", "Pause")
)

// fillWidth returns how far along the bar the progress is, in pixels of the
// bar: the knob's center, from the bar's left edge, without the half knob
// the bar keeps inside.
func fillWidth(a *telatest.App) float32 {
	k, bar := a.Bounds(seekKnob), a.Bounds(seekBar)
	return (k.X + k.Width/2 - bar.X - knobW/2) * barW / (barW - knobW)
}

// titleIs waits for the current track's title (an h2 in the player card).
func titleIs(a *telatest.App, title string) {
	a.ExpectRole("heading", title)
}

// peak is the highest level of samples.
func peak(s []float32) float64 {
	var p float64
	for _, v := range s {
		p = max(p, math.Abs(float64(v)))
	}
	return p
}

// heard is what the speaker played last.
func heard(t *testing.T, a *telatest.App) telatest.Sound {
	t.Helper()
	s := a.Audio().Sounds()
	if len(s) == 0 {
		t.Fatal("nothing was played")
	}
	return s[len(s)-1]
}

// TestPlayAndPause checks that the buttons drive the sound: nothing is heard
// until Play, the seek bar follows the player, and a pause stops it.
func TestPlayAndPause(t *testing.T) {
	a := mount(t, windowW, windowH, Player{})
	a.ExpectCount(playBtn, 1) // it does not start by itself
	if n := len(a.Audio().Sounds()); n != 0 {
		t.Fatalf("%d sounds before Play", n)
	}
	a.ExpectIdle() // paused: no timer, no goroutine that works

	a.Click(playBtn)
	a.ExpectCount(pauseBtn, 1)
	a.Advance(5 * time.Second)
	a.ExpectText("0:05")
	if w := fillWidth(a); w < barW*5/30*0.8 || w > barW*5/20 {
		t.Errorf("the bar is %v px wide at 0:05 of %.1f s", w, queue()[0].Length)
	}
	s := heard(t, a)
	if !s.Playing || s.Duration() < 4*time.Second || peak(s.Samples) < 0.05 {
		t.Errorf("the speaker: playing %v, %v of sound with a peak of %.2f", s.Playing, s.Duration(), peak(s.Samples))
	}

	a.Click(pauseBtn)
	a.ExpectCount(playBtn, 1)
	a.ExpectIdle()
	a.Advance(time.Second)
	a.ExpectText("0:05")
	if s := heard(t, a); s.Playing {
		t.Error("the stream runs while it is paused")
	}
	// No frames while paused: nothing changes, so nothing draws.
	a.MouseMove(5, 5)
	if st := a.Measure(func() { a.Advance(5 * time.Second) }); st.Frames != 0 {
		t.Errorf("%d frames while paused, want none", st.Frames)
	}

	a.Click(playBtn) // from where it was
	a.Advance(2 * time.Second)
	a.ExpectText("0:07")
}

// TestProgressAdvancesWithoutBuilding: ten ticks a second of the player move the
// knob and the range, and build nothing but the seek bar once a second.
func TestProgressAdvancesWithoutBuilding(t *testing.T) {
	a := mount(t, windowW, windowH, Player{})
	a.Click(playBtn)
	a.Advance(500 * time.Millisecond)
	before := a.Stats()
	for range 30 {
		a.Advance(100 * time.Millisecond)
	}
	a.ExpectText("0:03")
	after := a.Stats()

	frames, builds := after.Frames-before.Frames, after.Builds-before.Builds
	want := float32(3.5) / float32(queue()[0].Length) * barW
	if w := fillWidth(a); w < want*0.9 || w > want*1.2 {
		t.Errorf("the bar is %v px wide at 0:03, want about %v", w, want)
	}
	// The knob and the range are repainted by a Value: no build for them.
	// The seek bar builds once a second (Beat, for aria-valuenow): three
	// times here, each of the bar's few components.
	if builds > 3*8 {
		t.Errorf("%d builds for 3 seconds of music over %d frames, want about one build of the seek bar per second", builds, frames)
	}
	if frames < 25 {
		t.Errorf("only %d frames for 30 ticks: the bar should be painted on (nearly) every tick", frames)
	}
	t.Logf("3 s: %d frames, %d layout passes, %d boxes laid out", frames, after.Layouts-before.Layouts, after.LaidOut-before.LaidOut)
	// The label is a TextFn of CurrentTime, so its paragraph is laid out when
	// its text changes (it and its parents); the knob and the range are not.
	if got := after.LaidOut - before.LaidOut; got > frames*16 {
		t.Errorf("%d boxes laid out in %d frames: the knob and the range move by paint, want only the label's paragraph", got, frames)
	}
	if got := after.Styles - before.Styles; got > 10 {
		t.Errorf("%d style computations: ticks should not restyle", got)
	}
}

// TestSecondsOnlyBuild checks that the sound builds nothing between the whole
// seconds: the ticks of a second move the knob, and nothing builds until the
// second boundary.
func TestSecondsOnlyBuild(t *testing.T) {
	a := mount(t, windowW, windowH, Player{})
	a.Click(playBtn)
	st := a.Measure(func() {
		for range 8 { // 0.8 s: still the first second
			a.Advance(100 * time.Millisecond)
		}
	})
	if st.Builds != 0 {
		t.Errorf("%d builds inside one second of music, want none", st.Builds)
	}
	if w := fillWidth(a); w <= 0 {
		t.Errorf("the knob did not move: %v px", w)
	}
}

func TestNextPrevAndQueue(t *testing.T) {
	a := mount(t, windowW, windowH, Player{})
	titleIs(a, "Midnight Drive")
	prev, next := telatest.ByRole("button", "Previous track"), telatest.ByRole("button", "Next track")

	a.Click(next)
	titleIs(a, "Paper Planes")
	a.ExpectText(clock(int(queue()[1].Length)))
	// Next plays, also from a pause.
	a.ExpectCount(pauseBtn, 1)
	a.Advance(time.Second)
	a.ExpectText("0:01")
	if s := heard(t, a); !s.Playing {
		t.Error("the next track does not play")
	}
	// Prev within the first seconds goes back a track.
	a.Click(prev)
	titleIs(a, "Midnight Drive")
	// Prev wraps around from the first track, to the last: the video, which
	// has just started, so that Prev goes on to the track before it.
	a.Click(prev)
	titleIs(a, "Twelve Bars")
	a.Click(prev)
	titleIs(a, "Low Orbit")
	// Later in a track, Prev restarts it.
	a.Advance(10 * time.Second)
	a.ExpectText("0:10")
	a.Click(prev)
	titleIs(a, "Low Orbit")
	a.ExpectText("0:00")

	// A click on a queue row plays it, from its start.
	a.Click(telatest.ByRole("button", "").Filter(telatest.HasText("Slow Tide")))
	titleIs(a, "Slow Tide")
	a.ExpectText(clock(int(queue()[2].Length)))
	// The current row shows the equalizer icon in place of its number, so
	// its name has no number; the others keep theirs.
	a.ExpectRole("button", fmt.Sprintf("Slow Tide Marlowe %s", clock(int(queue()[2].Length))))
	a.ExpectRole("button", fmt.Sprintf("1 Midnight Drive Neon Harbor %s", clock(int(queue()[0].Length))))
}

// TestPlaysEveryFormat plays each piece, which are in Opus, MP3, FLAC and Ogg
// Vorbis: each is heard, and none says it does not play.
func TestPlaysEveryFormat(t *testing.T) {
	a := mount(t, windowW, windowH, Player{})
	for i, tr := range queue()[:len(bundled)] { // the video has its own tests
		a.Click(telatest.ByRole("button", "").Filter(telatest.HasText(tr.Title)))
		titleIs(a, tr.Title)
		a.Advance(2 * time.Second)
		a.ExpectText("0:02")
		s := heard(t, a)
		if len(a.Audio().Sounds()) != i+1 || !s.Playing || peak(s.Samples) < 0.02 {
			t.Errorf("%s (%s): %d sounds, playing %v, peak %.3f", tr.Title, bundled[i], len(a.Audio().Sounds()), s.Playing, peak(s.Samples))
		}
		a.ExpectCount(telatest.ByRole("alert", ""), 0)
	}
}

// clickAt clicks at a position of the window, like a user.
func clickAt(a *telatest.App, x, y float32) {
	a.MouseMove(x, y)
	a.MouseDown()
	a.MouseUp()
}

// dragBetween drags the pointer from (x0, y0) to (x1, y1) in steps with the
// button held.
func dragBetween(a *telatest.App, x0, y0, x1, y1 float32, steps int) {
	a.MouseMove(x0, y0)
	a.MouseDown()
	for i := 1; i <= steps; i++ {
		f := float32(i) / float32(steps)
		a.MouseMove(x0+(x1-x0)*f, y0+(y1-y0)*f)
	}
	a.MouseUp()
}

func TestSeek(t *testing.T) {
	a := mount(t, windowW, windowH, Player{})
	total := queue()[0].Length
	a.ExpectCount(seekBar, 1)
	bar := a.Bounds(seekBar)
	bx := bar.X
	if bar.Width != barW {
		t.Fatalf("the seek bar is %v px wide, the test assumes %v", bar.Width, barW)
	}
	y := bar.Y + bar.Height/2
	at := func(f float64) string { return clock(int(math.Round(f * total))) }

	clickAt(a, bx+barW/2, y)
	a.ExpectText(at(.5))
	if w := fillWidth(a); w < barW/2-2 || w > barW/2+2 {
		t.Errorf("fill is %v px after seeking to the middle", w)
	}
	a.Expect(seekKnob, telatest.HasValue(at(.5)))
	if got := a.Audio().Sounds(); len(got) != 0 {
		t.Error("a seek made a sound while paused")
	}

	// Dragging: press at a quarter, release at four fifths. The slider
	// rounds to a whole second.
	dragBetween(a, bx+barW/4, y, bx+barW*4/5, y, 8)
	a.ExpectText(at(.8))
	// Dragging beyond the ends clamps.
	dragBetween(a, bx+100, y, bx-200, y, 6)
	a.ExpectText("0:00")
	dragBetween(a, bx+100, y, bx+barW+200, y, 6)
	a.ExpectText(clock(int(.999 * total))) // a seek never lands on the end of the track
	// The pointer cursor shows over the bar.
	a.MouseMove(bx+10, y)
	if got := a.Cursor(); got == "default" {
		t.Errorf("cursor over the bar is %v", got)
	}

	// While it plays, a seek moves the sound.
	a.Click(playBtn)
	clickAt(a, bx+barW/2, y)
	a.Advance(2 * time.Second)
	want := int(math.Round(.5*total)) + 2
	a.ExpectText(clock(want))
}

// TestSeekWithTheKeyboard checks the knob as a slider: its value is the
// elapsed seconds, the arrows move it by one second and Home goes to the
// start.
func TestSeekWithTheKeyboard(t *testing.T) {
	a := mount(t, windowW, windowH, Preview())
	a.Expect(seekKnob, telatest.HasValue("0:14"))
	a.Focus(seekKnob)
	a.Press("ArrowRight")
	a.ExpectText("0:15")
	a.Press("Home")
	a.ExpectText("0:00")
	a.Expect(seekKnob, telatest.HasValue("0:00"))
}

// TestSeekDoesNotBuild measures a drag of the seek bar: moving the pointer
// builds nothing, as the slider's knob and the range follow CurrentTime by
// paint and the time label is a TextFn.
func TestSeekDoesNotBuild(t *testing.T) {
	a := mount(t, windowW, windowH, Player{})
	bar := a.Bounds(seekBar)
	y := bar.Y + bar.Height/2
	a.MouseMove(bar.X+20, y)
	a.MouseDown() // builds once: the slider's Dragging state
	st := a.Measure(func() {
		for i := 1; i <= 20; i++ {
			a.MouseMove(bar.X+20+float32(i)*10, y)
		}
	})
	a.MouseUp()
	t.Logf("20 moves of a seek drag: %d builds, %d layouts, %d paints (%d frames)", st.Builds, st.Layouts, st.Paints, st.Frames)
	if st.Builds != 0 {
		t.Errorf("%d builds while dragging the seek bar, want none", st.Builds)
	}
	// The label's text changes with each second: a layout of its paragraph
	// at most per move.
	if st.Layouts > 20 {
		t.Errorf("%d layouts for 20 moves", st.Layouts)
	}
}

// TestVolume checks the mute toggle and the volume slider, which are the
// player's: what is heard follows them.
func TestVolume(t *testing.T) {
	a := mount(t, windowW, windowH, Player{})
	vol, mute := telatest.ByRole("slider", "Volume"), telatest.ByRole("button", "Mute")
	a.Expect(vol, telatest.HasValue("70%"))
	a.Focus(vol)
	a.Press("ArrowRight")
	a.Expect(vol, telatest.HasValue("75%"))

	a.Click(playBtn)
	a.Advance(2 * time.Second)
	loud := peak(heard(t, a).Samples)

	a.Expect(mute, telatest.Pressed(false))
	a.Click(mute)
	a.Expect(mute, telatest.Pressed(true))
	a.Expect(vol, telatest.Disabled(true))
	a.Advance(time.Second)
	s := heard(t, a).Samples
	if quiet := peak(s[len(s)-4800:]); quiet != 0 || loud < 0.05 {
		t.Errorf("the peak was %.3f, and %.3f when muted", loud, quiet)
	}
	a.Click(mute)
	a.Expect(vol, telatest.Disabled(false))
	a.Advance(time.Second)
	s = heard(t, a).Samples
	if again := peak(s[len(s)-4800:]); again < 0.05 {
		t.Errorf("the sound does not come back: %.3f", again)
	}
}

// TestButtonTooltips checks that a transport button says what it does.
func TestButtonTooltips(t *testing.T) {
	a := mount(t, windowW, windowH, Player{})
	a.Hover(telatest.ByRole("button", "Next track"))
	a.ExpectText("Next")
	a.Hover(telatest.ByRole("button", "Open files"))
	a.ExpectText("Open files")
}

// TestAriaSnapshot pins what `tela inspect --aria` prints for the preview:
// the buttons by name, the seek bar and the volume as sliders.
func TestAriaSnapshot(t *testing.T) {
	mount(t, windowW, windowH, Preview()).AriaGolden("player.aria.yml")
}

func TestTrackEndsAndPlaysNext(t *testing.T) {
	a := mount(t, windowW, windowH, Player{})
	a.Click(playBtn)
	a.Focus(seekKnob)
	a.Press("End") // the end of the first track
	a.Advance(2 * time.Second)
	titleIs(a, "Paper Planes")
	a.ExpectCount(pauseBtn, 1) // and it plays
	a.ExpectText("0:01")
}

// TestSoundEndsWithThePlayer checks that nothing plays, nor stays in the
// system's controls, once the player is gone.
func TestSoundEndsWithThePlayer(t *testing.T) {
	var hide tela.Setter[bool]
	a := mount(t, windowW, windowH, tela.C(func() tela.Node {
		gone, setGone := tela.UseState(false)
		hide = setGone
		if gone {
			return tela.C(func() tela.Node { return nil })
		}
		return Player{}
	}))
	a.Click(playBtn)
	a.Advance(time.Second)
	if a.MediaSession() == nil || !heard(t, a).Playing {
		t.Fatal("it does not play")
	}
	hide.Set(true)
	a.Advance(time.Second)
	if s := heard(t, a); s.Playing {
		t.Error("the sound goes on")
	}
	if m := a.MediaSession(); m != nil {
		t.Errorf("the session stays: %+v", m)
	}
}

// TestMediaSession checks what the system's media controls show and what the
// media keys do.
func TestMediaSession(t *testing.T) {
	a := mount(t, windowW, windowH, Player{})
	m := a.MediaSession()
	if m == nil {
		t.Fatal("no media session")
	}
	if m.Title != "Midnight Drive" || m.Artist != "Neon Harbor" || m.Album != "Tela examples" || m.State != "paused" {
		t.Errorf("session %q by %q (%s)", m.Title, m.Artist, m.State)
	}
	if !strings.HasPrefix(string(m.Artwork), "\x89PNG") {
		t.Errorf("the artwork is not a PNG: %q", m.Artwork[:min(8, len(m.Artwork))])
	}
	if d := time.Duration(queue()[0].Length * float64(time.Second)); m.Duration < d-time.Millisecond || m.Duration > d+time.Millisecond {
		t.Errorf("duration %v, want about %v", m.Duration, d)
	}
	for _, act := range []string{"nexttrack", "previoustrack", "seekto"} {
		if !slices.Contains(m.Actions, act) {
			t.Errorf("no %q in %v", act, m.Actions)
		}
	}

	a.SendMediaAction("toggle") // the play/pause key
	a.ExpectCount(pauseBtn, 1)
	a.Advance(5 * time.Second)
	if m = a.MediaSession(); m.State != "playing" || !near(m.Position, 5*time.Second) {
		t.Errorf("session %q at %v", m.State, m.Position)
	}
	updates := m.Updates
	a.Advance(10 * time.Second) // the system counts the time itself
	if m = a.MediaSession(); m.Updates != updates {
		t.Errorf("%d updates while it plays", m.Updates-updates)
	}

	a.SendMediaAction("nexttrack")
	titleIs(a, "Paper Planes")
	if m = a.MediaSession(); m.Title != "Paper Planes" || m.Artist != "The Lanterns" || m.State != "playing" || !near(m.Position, 0) {
		t.Errorf("session %q by %q, %s at %v", m.Title, m.Artist, m.State, m.Position)
	}
	a.SeekMedia(10 * time.Second)
	a.ExpectText("0:10")
	a.SendMediaAction("pause")
	a.ExpectCount(playBtn, 1)
	if m = a.MediaSession(); m.State != "paused" || !near(m.Position, 10*time.Second) {
		t.Errorf("session %q at %v", m.State, m.Position)
	}
	a.SendMediaAction("previoustrack") // past three seconds: the same track again
	titleIs(a, "Paper Planes")
	a.ExpectText("0:00")
}

// near is whether a position is where the test put it, give or take what a
// frame of the sound lasts.
func near(got, want time.Duration) bool {
	return got >= want-50*time.Millisecond && got <= want+250*time.Millisecond
}

// tempCopy copies an embedded piece, or another file, to a new folder.
func tempCopy(t *testing.T, dir, name string, data []byte) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// TestOpenFiles checks the Open files button and the drop of files: they join
// the queue with the title, artist and cover of their tags, and a file that
// does not play says so.
func TestOpenFiles(t *testing.T) {
	cover, err := os.ReadFile("../../internal/audio/flac/testdata/s16_stereo_seek.flac") // tagged, with a cover
	if err != nil {
		t.Fatal(err)
	}
	piece, _ := music.ReadFile("music/low-orbit.ogg")
	dir := t.TempDir()
	etude := tempCopy(t, dir, "etude.flac", cover)
	orbit := tempCopy(t, dir, "orbit.ogg", piece)
	broken := tempCopy(t, dir, "broken.mp3", []byte("this is not music"))

	a := mount(t, windowW, windowH, Player{})
	a.ExpectText("7 tracks")
	a.Click(telatest.ByRole("button", "Open files"))
	if d := a.FileDialogs(); len(d) != 1 || d[0].Kind != telatest.OpenFilesDialog {
		t.Fatalf("dialogs %+v", d)
	}
	a.AnswerFileDialog(etude, orbit)
	a.ExpectText("9 tracks")
	a.ExpectRole("button", "8 Tela etude The Tones 0:00")
	a.Golden("player_added.png")

	// They play, with their own title and cover.
	a.Click(telatest.ByRole("button", "").Filter(telatest.HasText("Tela etude")))
	titleIs(a, "Tela etude")
	// (The file lasts a twentieth of a second, so the next one follows.)
	if m := a.MediaSession(); m == nil || m.Title != "Tela etude" || m.Artist != "The Tones" || !strings.HasPrefix(string(m.Artwork), "\x89PNG") {
		t.Errorf("the session is not the file's: %v", m != nil)
	}

	// Dropped on the window, a file is added too: and one that is not music is
	// shown, and says why when it is played.
	if got := a.DropFiles(seekBar, broken); got == tela.DropNone {
		t.Fatal("the drop was refused")
	}
	a.ExpectText("10 tracks")
	a.Click(telatest.ByRole("button", "").Filter(telatest.HasText("broken")))
	a.ExpectText("This file does not play")
	a.ExpectCount(pauseBtn, 0)
	if a.MediaSession() == nil {
		t.Error("the session ends with a file that does not play")
	}
	a.Click(telatest.ByRole("button", "Next track")) // and the next one plays
	titleIs(a, "Midnight Drive")
	a.ExpectCount(telatest.ByRole("alert", ""), 0)
}

// TestTheSameFileTwice: the copies are two tracks with one source, which the
// player does not load again.
func TestTheSameFileTwice(t *testing.T) {
	piece, _ := music.ReadFile("music/low-orbit.ogg")
	orbit := tempCopy(t, t.TempDir(), "orbit.ogg", piece)
	a := mount(t, windowW, windowH, Player{})
	a.Click(telatest.ByRole("button", "Open files"))
	a.AnswerFileDialog(orbit, orbit)
	a.ExpectText("9 tracks")
	a.Click(telatest.ByRole("button", "8 Low Orbit Neon Harbor 0:30"))
	a.Advance(5 * time.Second)
	a.ExpectText("0:05")
	a.Click(pauseBtn)
	a.Click(telatest.ByRole("button", "Next track"))
	a.ExpectCount(pauseBtn, 1)
	a.Advance(time.Second)
	a.ExpectText("0:01")
}

// TestOpenFilesWithoutDialogs: where there are no file dialogs the card says
// to drop the files.
func TestOpenFilesWithoutDialogs(t *testing.T) {
	a := mount(t, windowW, windowH, Player{})
	a.Unsupported(telatest.FileDialogs)
	a.Click(telatest.ByRole("button", "Open files"))
	a.ExpectText("Drop them on the window instead")
}
