package main

import (
	"bytes"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/telatest"
)

// The video of the example: the picture of clips/golden-hour.webm in the
// main area, with kit.Video's controls, in the same queue as the music.

var (
	videoRow     = telatest.ByRole("button", "7 Twelve Bars Aster & Pine 0:12")
	videoTitle   = telatest.ByRole("group", "Twelve Bars")
	videoSeekB   = telatest.ByRole("slider", "Seek")
	videoPicture = telatest.ByTestID("picture")
)

// wake moves the pointer over the picture, as a person does before reaching for
// a control: the bar hides while the video plays and nothing moves, and a
// hidden one cannot be pressed. It finds the picture and not the title, which
// is another for each video.
func wake(a *telatest.App) {
	r := a.Bounds(videoPicture)
	a.MouseMove(r.X+r.Width/2, r.Y+r.Height/2)
}

// openVideo selects the video from the queue: it plays from its start.
func openVideo(t *testing.T, a *telatest.App) {
	t.Helper()
	a.Click(videoRow)
	titleIs(a, "Twelve Bars")
	a.ExpectRole("group", "Twelve Bars")
}

// TestVideoClip checks the file: made by gen/video.sh, 640x360, 12 seconds and
// at most 500 KB.
func TestVideoClip(t *testing.T) {
	f, err := music.ReadFile("clips/golden-hour.webm")
	if err != nil {
		t.Fatal(err)
	}
	if len(f) > 500_000 {
		t.Errorf("the video is %d bytes, want at most 500 KB", len(f))
	}
	a := mount(t, windowW, windowH, Player{Track: 6})
	a.Advance(200 * time.Millisecond)
	if st := a.TextureStats(videoPicture); st.Shown == 0 {
		t.Errorf("the first frame is not shown: %+v", st)
	}
	if b := a.Bounds(videoPicture); b.Width/b.Height < 1.77 || b.Width/b.Height > 1.78 {
		t.Errorf("the picture is %vx%v, want the ratio of 640x360, 16:9", b.Width, b.Height)
	}
	a.ExpectText("0:00 / 0:12")
}

// TestVideoPlays: the video plays on the video player, with its sound, and
// the controls follow it.
func TestVideoPlays(t *testing.T) {
	a := mount(t, windowW, windowH, Player{})
	openVideo(t, a)
	// The card of the music is gone: one seek bar, the video's.
	a.ExpectCount(videoSeekB, 1)
	a.ExpectCount(telatest.ByRole("slider", "Volume"), 1)
	a.ExpectRole("button", "Pause") // a track that is chosen plays
	a.Advance(3 * time.Second)
	a.ExpectText("0:03 / 0:12")
	s := heard(t, a)
	if !s.Playing || peak(s.Samples) < 0.05 {
		t.Errorf("the speaker: playing %v, peak %.3f", s.Playing, peak(s.Samples))
	}
	if st := a.TextureStats(videoPicture); st.Shown < 30 {
		t.Errorf("%d frames shown in 3 seconds of a 24 frames a second video", st.Shown)
	}
	// The queue marks it, and the system's media controls show it.
	a.ExpectRole("button", "Twelve Bars Aster & Pine 0:12")
	if m := a.MediaSession(); m == nil || m.Title != "Twelve Bars" || m.Artist != "Aster & Pine" || m.State != "playing" || m.Duration.Round(time.Second) != 12*time.Second || !near(m.Position, 3*time.Second) {
		t.Errorf("the media session of the video: %+v", m)
	}
	a.SendMediaAction("toggle")
	a.ExpectCount(playBtn, 1)
	a.SendMediaAction("toggle")
	a.ExpectCount(pauseBtn, 1)
	// The bar's play button, a press on the picture and K pause and play it.
	wake(a)
	a.Click(pauseBtn)
	a.ExpectCount(playBtn, 1)
	a.ExpectIdle()
	r := a.Bounds(videoTitle)
	clickAt(a, r.X+r.Width/2, r.Y+r.Height/3)
	a.ExpectCount(pauseBtn, 1)
	a.Press("k")
	a.ExpectCount(playBtn, 1)
	a.Press("ArrowRight") // 5 seconds on
	a.ExpectText("0:08 / 0:12")
	a.Press("Home")
	a.ExpectText("0:00 / 0:12")
}

// TestVideoSeekAndVolume: the seek bar and the volume are kit.Video's.
func TestVideoSeekAndVolume(t *testing.T) {
	a := mount(t, windowW, windowH, Player{})
	openVideo(t, a)
	a.Advance(500 * time.Millisecond)
	wake(a)
	bar := a.Bounds(telatest.ByRole("group", "Seek"))
	clickAt(a, bar.X+bar.Width*3/4, bar.Y+bar.Height/2)
	a.Advance(100 * time.Millisecond)
	a.ExpectText("0:09 / 0:12")
	// Playing on from there.
	a.Advance(time.Second)
	a.ExpectText("0:10 / 0:12")
	wake(a)
	a.Click(telatest.ByRole("button", "Mute"))
	a.ExpectRole("button", "Unmute")
	a.Advance(time.Second)
	a.ExpectText("0:11 / 0:12") // a muted video plays on
}

// TestVideoControlsHide: the bar goes away while it plays and the pointer
// rests, and comes back with a movement.
func TestVideoControlsHide(t *testing.T) {
	a := mount(t, windowW, windowH, Player{})
	openVideo(t, a)
	a.MouseMove(900, 300) // over the queue, off the video
	a.Advance(4 * time.Second)
	bar := a.Bounds(telatest.ByRole("button", "Pause"))
	if c := a.PixelAt(bar.X+12.5, bar.Y+bar.Height/2); c.R > 245 && c.G > 245 && c.B > 245 {
		t.Error("the controls are still there after 4 seconds without a movement")
	}
	r := a.Bounds(videoTitle)
	a.MouseMove(r.X+r.Width/2, r.Y+r.Height/2)
	a.Advance(400 * time.Millisecond)
	if c := a.PixelAt(bar.X+12.5, bar.Y+bar.Height/2); c.R < 245 || c.G < 245 || c.B < 245 {
		t.Errorf("the controls did not come back with the pointer: %v", c)
	}
}

// TestVideoAndMusicTakeTurns: only one plays. A music track that is chosen
// stops the video, and the video stops the music; the volume goes with the
// listener.
func TestVideoAndMusicTakeTurns(t *testing.T) {
	a := mount(t, windowW, windowH, Player{})
	a.Click(playBtn)
	a.Advance(time.Second)
	if s := heard(t, a); !s.Playing {
		t.Fatal("the music does not play")
	}
	a.Click(telatest.ByRole("button", "Mute")) // the listener's volume is muted
	n := len(a.Audio().Sounds())
	openVideo(t, a)
	a.Advance(time.Second)
	sounds := a.Audio().Sounds()
	if len(sounds) <= n {
		t.Fatalf("the video opened no sound: %d sounds, was %d", len(sounds), n)
	}
	for _, s := range sounds[:n] {
		if s.Playing {
			t.Error("the music goes on while the video plays")
		}
	}
	a.ExpectRole("button", "Unmute") // muted still: the mute went to the video
	wake(a)
	a.Click(telatest.ByRole("button", "Unmute"))
	// And back.
	a.Click(telatest.ByRole("button", "").Filter(telatest.HasText("Slow Tide")))
	titleIs(a, "Slow Tide")
	a.Advance(time.Second)
	a.ExpectText("0:01")
	playing := 0
	for _, s := range a.Audio().Sounds() {
		if s.Playing {
			playing++
		}
	}
	if playing != 1 {
		t.Errorf("%d sounds play, want the music alone", playing)
	}
	a.ExpectCount(videoSeekB, 1)
	if m := a.MediaSession(); m == nil || m.Title != "Slow Tide" || m.State != "playing" {
		t.Errorf("the media session of the music: %+v", m)
	}
}

// TestVideoEndsAndPlaysNext: at its end it goes on to the next track, which
// wraps around to the first.
func TestVideoEndsAndPlaysNext(t *testing.T) {
	a := mount(t, windowW, windowH, Player{})
	openVideo(t, a)
	a.Advance(13 * time.Second)
	titleIs(a, "Midnight Drive")
	a.ExpectRole("button", "Pause")
	// The keys go from one kind of track to the other.
	if m := a.MediaSession(); m == nil || m.Title != "Midnight Drive" {
		t.Errorf("the media session after the video: %+v", m)
	}
	a.SendMediaAction("previoustrack")
	titleIs(a, "Twelve Bars")
}

// TestVideoOfTheUser opens video files with the button and drops them: a file
// that the audio player cannot open but a container says is a video, which
// shows its picture, learns its length when it plays, and says why when its
// codec is not one that Tela plays.
func TestVideoOfTheUser(t *testing.T) {
	// The audio package plays the sound of this one, where the system has AAC.
	if tr := probeFile("../../video/testdata/ramp-vp9-aac.mp4"); !tr.Video {
		t.Error("an MP4 video with AAC is taken for music")
	}
	webm, err := os.ReadFile("../../video/testdata/ramp-vp9-opus.webm")
	if err != nil {
		t.Fatal(err)
	}
	h264, err := os.ReadFile("../../video/testdata/h264.mp4")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	ramp := tempCopy(t, dir, "ramp.webm", webm)
	// As it is, some systems play it.
	phone := tempCopy(t, dir, "phone.mp4", bytes.ReplaceAll(h264, []byte("avc1"), []byte("mp4v")))

	a := mount(t, windowW, windowH, Player{})
	a.Click(telatest.ByRole("button", "Open files"))
	a.AnswerFileDialog(ramp)
	a.ExpectText("8 tracks")
	a.ExpectRole("button", "8 ramp Video")
	if got := a.DropFiles(telatest.ByRole("slider", "Seek"), phone); got == tela.DropNone {
		t.Fatal("the drop was refused")
	}
	a.ExpectText("9 tracks")

	a.Click(telatest.ByRole("button", "").Filter(telatest.HasText("ramp")))
	titleIs(a, "ramp")
	a.ExpectRole("group", "ramp")
	a.Advance(time.Second)
	a.ExpectText("0:01 / 0:02")
	a.ExpectRole("button", "ramp Video 0:02") // its length is in the queue now

	// MPEG-4 Visual does not play, and the player says so, with a way to try again.
	a.Click(telatest.ByRole("button", "").Filter(telatest.HasText("phone")))
	titleIs(a, "phone")
	a.ExpectText("This video does not play")
	a.ExpectRole("button", "Try again")
	a.Click(telatest.ByRole("button", "Next track")) // and the next one plays
	titleIs(a, "Midnight Drive")
}

// TestVideoScreens are the goldens of the video at three widths (1280, 800
// and 360), and the video playing.
func TestVideoScreens(t *testing.T) {
	for _, s := range [][2]float32{{1280, 800}, {800, 600}, {360, 700}} {
		t.Run(fmt.Sprintf("%g", s[0]), func(t *testing.T) {
			mount(t, s[0], s[1], Previews["Video"].Root).Golden(fmt.Sprintf("player_video_%g.png", s[0]))
		})
	}
	t.Run("playing", func(t *testing.T) {
		a := mount(t, windowW, windowH, Previews["Video"].Root)
		a.Click(playBtn)
		a.Advance(500 * time.Millisecond)
		a.MouseMove(5, 5)
		a.Golden("player_video_playing.png")
	})
	t.Run("narrow music", func(t *testing.T) {
		mount(t, 360, 700, Preview()).Golden("player_music_360.png")
	})
}

func TestVideoNoDevMessages(t *testing.T) {
	for _, s := range [][2]float32{{windowW, windowH}, {800, 600}, {360, 640}, {700, 420}} {
		mount(t, s[0], s[1], Previews["Video"].Root)
	}
	_ = strings.Join
}

func TestVideoAccessible(t *testing.T) {
	a := mount(t, windowW, windowH, Previews["Video"].Root)
	a.ExpectAccessible()
	a.Click(playBtn)
	a.Advance(500 * time.Millisecond)
	a.ExpectAccessible()
}

// TestVideoLengthOfTheNextVideo: a video that follows another learns its own
// length, not the other's, whichever is longer: the player still has the
// length of the first for a moment when the track changes.
func TestVideoLengthOfTheNextVideo(t *testing.T) {
	webm, err := os.ReadFile("../../video/testdata/ramp-vp9-opus.webm")
	if err != nil {
		t.Fatal(err)
	}
	long, err := music.ReadFile("clips/golden-hour.webm")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	ramp := tempCopy(t, dir, "ramp.webm", webm)
	slow := tempCopy(t, dir, "slow.webm", long)

	a := mount(t, windowW, windowH, Player{})
	a.Click(telatest.ByRole("button", "Open files"))
	a.AnswerFileDialog(ramp, slow)
	a.ExpectText("9 tracks")
	openVideo(t, a) // Twelve Bars, 12 seconds
	a.Advance(time.Second)
	wake(a)
	a.Click(telatest.ByRole("button", "Next track")) // ramp: 2 seconds
	a.Advance(500 * time.Millisecond)
	showsNow(t, a, `heading "ramp"`, `button "ramp Video 0:02"`)
	wake(a)
	a.Click(telatest.ByRole("button", "Next track")) // slow: 12 seconds
	a.Advance(500 * time.Millisecond)
	showsNow(t, a, `heading "slow"`, `button "slow Video 0:12"`, `button "8 ramp Video 0:02"`)
}

// showsNow checks the app as it is, without the waits of the Expect functions:
// those let the sound play on between their tries, on to the next tracks and
// around the queue, until one that was not meant matches. The row of the track
// that plays has an icon in place of its number.
func showsNow(t *testing.T, a *telatest.App, want ...string) {
	t.Helper()
	snap := a.AriaSnapshot()
	for _, w := range want {
		if !strings.Contains(snap, w) {
			t.Fatalf("%s is not on screen now:\n%s", w, snap)
		}
	}
}

// TestVideoFullscreenEndsWithTheVideo: the video that is fullscreen and goes
// on to a song, by its end or by the Next button, does not leave the song's
// card in a fullscreen window.
func TestVideoFullscreenEndsWithTheVideo(t *testing.T) {
	a := mount(t, windowW, windowH, Player{})
	openVideo(t, a)
	wake(a)
	a.Click(telatest.ByRole("button", "Enter fullscreen"))
	a.ExpectWindowState(telatest.Fullscreen(true))
	a.Advance(13 * time.Second)
	titleIs(a, "Midnight Drive")
	a.ExpectWindowState(telatest.Fullscreen(false))

	openVideo(t, a)
	wake(a)
	a.Click(telatest.ByRole("button", "Enter fullscreen"))
	a.ExpectWindowState(telatest.Fullscreen(true))
	a.Press("Escape") // from a button of the bar: Escape leaves it from anywhere in the player
	a.ExpectWindowState(telatest.Fullscreen(false))
	wake(a)
	a.Click(telatest.ByRole("button", "Enter fullscreen"))
	a.ExpectWindowState(telatest.Fullscreen(true))
	a.Click(telatest.ByRole("button", "Next track"))
	titleIs(a, "Midnight Drive")
	a.ExpectWindowState(telatest.Fullscreen(false))
}
