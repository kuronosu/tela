package kit_test

import (
	"errors"
	"fmt"
	"io/fs"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/kit"
	"github.com/kuronosu/tela/telatest"
	"github.com/kuronosu/tela/video"
	_ "github.com/kuronosu/tela/video/codecs"
)

const rampWebM = "../video/testdata/ramp-vp9-opus.webm"

type clip struct {
	src  string
	on   func(*video.Player)
	opts []video.PlayerOption
	v    kit.Video
	// box is the classes of the box around the player (480 px wide by default).
	box string
	// extra comes after the player, in the same box.
	extra tela.Child
	// source replaces the file src when it is not the zero Source.
	source video.Source
}

func (c clip) Build() tela.Node {
	src := c.src
	if src == "" {
		src = rampWebM
	}
	source := video.File(src)
	if !c.source.IsZero() {
		source = c.source
	}
	p := video.UsePlayer(source, c.opts...)
	if c.on != nil {
		c.on(p)
	}
	v := c.v
	v.Player = p
	box := c.box
	if box == "" {
		box = "w-[480px] p-4"
	}
	return h.Div(h.Class(box), v, c.extra)
}

func mountVideo(t *testing.T, c clip, opts ...telatest.Option) *telatest.App {
	t.Helper()
	opts = append([]telatest.Option{telatest.Size(512, 400), telatest.Theme(kit.Theme()),
		telatest.RootClass("bg-background text-foreground")}, opts...)
	return telatest.Mount(t, c, opts...)
}

var (
	vPlay  = telatest.ByRole("button", "Play")
	vPause = telatest.ByRole("button", "Pause")
	vSeek  = telatest.ByRole("slider", "Seek")
)

// loop plays the 2-second ramp round and round, so a test has all the time
// it needs while it plays.
var loop = []video.PlayerOption{video.Loop(true)}

// seekTrack is the seek bar's root, whose width is the track's.
var seekTrack = telatest.ByRole("group", "Seek")

// pic is the middle of the picture, a point the pointer can press on.
func pic(a *telatest.App) (x, y float32) {
	r := a.Bounds(telatest.ByRole("group", "Video"))
	return r.X + r.Width/2, r.Y + r.Height/3
}

// barShown says whether the control bar is visible: the icon of its play or
// pause button (named by button) is white over the picture, which is never so light.
func barShown(a *telatest.App, button string) bool {
	b := a.Bounds(telatest.ByRole("button", button))
	for _, dx := range []float32{12.5, 16} {
		if c := a.PixelAt(b.X+dx, b.Y+b.Height/2); c.R > 245 && c.G > 245 && c.B > 245 {
			return true
		}
	}
	return false
}

func TestVideoPlayAndPause(t *testing.T) {
	var p *video.Player
	a := mountVideo(t, clip{opts: loop, on: func(v *video.Player) { p = v }})
	a.ExpectIdle()
	if !p.Paused.Latest() {
		t.Fatal("the video plays before it was asked to")
	}
	a.Click(vPlay)
	a.Advance(500 * time.Millisecond)
	if p.Paused.Latest() {
		t.Error("Play did not play")
	}
	a.ExpectRole("button", "Pause")
	// A press on the picture pauses, and one more plays.
	x, y := pic(a)
	a.ClickAt(x, y)
	if !p.Paused.Latest() {
		t.Error("a press on the picture did not pause")
	}
	a.ExpectRole("button", "Play")
	a.ClickAt(x, y)
	if p.Paused.Latest() {
		t.Error("a second press on the picture did not play")
	}
	a.Click(vPause)
	if !p.Paused.Latest() {
		t.Error("Pause did not pause")
	}
	a.ExpectIdle() // paused: nothing runs, not even the hiding timer
}

func TestVideoSeekBarFollowsTheTimeWithoutBuilding(t *testing.T) {
	var p *video.Player
	a := mountVideo(t, clip{opts: loop, on: func(v *video.Player) { p = v }})
	a.Click(vPlay)
	a.Advance(300 * time.Millisecond)
	st := a.Measure(func() { a.Advance(1200 * time.Millisecond) })
	if st.Builds != 0 {
		t.Errorf("a second of playback built %d components, want none: the time, the knob and the range are read in closures", st.Builds)
	}
	a.Expect(vSeek, telatest.HasValue("1 second of 2 seconds"))
	a.ExpectText("0:01 / 0:02")
	if got := p.CurrentTime.Latest(); got < 1.3 || got > 1.7 {
		t.Errorf("CurrentTime is %.2f, want about 1.5", got)
	}
	r, k := a.Bounds(seekTrack), a.Bounds(vSeek)
	// The knob is kept inside the track: its center runs from half its width
	// to the track's width less half of it.
	want := r.X + k.Width/2 + float32(p.CurrentTime.Latest()/p.Duration.Latest())*(r.Width-k.Width)
	if c := k.X + k.Width/2; c < want-3 || c > want+3 {
		t.Errorf("the knob is at x=%.1f, want %.1f (time %.2f of %.2f)", c, want, p.CurrentTime.Latest(), p.Duration.Latest())
	}
}

// TestVideoHidesItsControls: while it plays and nothing moves, the control
// bar fades away after about 2.5 seconds; a pointer movement or a key shows
// it again; it stays while the video is paused or the pointer is on it.
func TestVideoHidesItsControls(t *testing.T) {
	var p *video.Player
	a := mountVideo(t, clip{opts: loop, on: func(v *video.Player) { p = v }})
	x, y := pic(a)
	a.MouseMove(x, y)
	a.Click(vPlay)
	a.MouseMove(x+1, y) // off the bar
	a.Advance(500 * time.Millisecond)
	if !barShown(a, "Pause") {
		t.Fatal("the bar is hidden right after play")
	}
	a.Advance(1700 * time.Millisecond) // 2.2 s after the last movement
	if !barShown(a, "Pause") {
		t.Error("the bar hid before 2.5 seconds")
	}
	a.Advance(1100 * time.Millisecond) // 3.3 s, and 300 ms of fade
	if barShown(a, "Pause") {
		t.Error("the bar is still shown 3 seconds after the last movement")
	}
	// A movement shows it, and the timer starts over.
	a.MouseMove(x+2, y)
	a.Advance(400 * time.Millisecond)
	if !barShown(a, "Pause") {
		t.Error("a pointer movement did not show the bar")
	}
	a.Advance(3500 * time.Millisecond)
	if barShown(a, "Pause") {
		t.Error("the bar did not hide again")
	}
	// A key shows it (and it is the key's own action, K, that pauses).
	a.Press("ArrowRight")
	a.Advance(400 * time.Millisecond)
	if !barShown(a, "Pause") {
		t.Error("a key did not show the bar")
	}
	// Paused, it never hides, and nothing runs.
	p.Pause()
	a.Advance(10 * time.Second)
	if !barShown(a, "Play") {
		t.Error("the bar hid while the video is paused")
	}
	a.ExpectIdle()
}

func TestVideoControlsStayUnderThePointer(t *testing.T) {
	a := mountVideo(t, clip{opts: loop})
	a.Click(vPlay) // the pointer is now on the bar's play button
	a.Advance(6 * time.Second)
	if !barShown(a, "Pause") {
		t.Error("the bar hid under the pointer")
	}
	x, y := pic(a)
	a.MouseMove(x, y)
	a.Advance(4 * time.Second)
	if barShown(a, "Pause") {
		t.Error("the bar stays after the pointer left it")
	}
}

func TestVideoControlsStayWhileAKeyHasTheFocus(t *testing.T) {
	a := mountVideo(t, clip{opts: loop})
	a.Click(vPlay)
	x, y := pic(a)
	a.MouseMove(x, y)
	a.Press("Tab") // the keyboard focus moves to a control: a visible focus
	a.Advance(6 * time.Second)
	if !barShown(a, "Pause") {
		t.Error("the bar hid while a control has the keyboard focus")
	}
}

func TestVideoNeverHides(t *testing.T) {
	a := mountVideo(t, clip{opts: loop, v: kit.Video{HideDelay: -1}})
	a.Click(vPlay)
	x, y := pic(a)
	a.MouseMove(x, y)
	a.Advance(8 * time.Second)
	if !barShown(a, "Pause") {
		t.Error("HideDelay -1 hid the bar")
	}
}

func TestVideoReducedMotionHidesAtOnce(t *testing.T) {
	a := mountVideo(t, clip{opts: loop}, telatest.ReducedMotion())
	a.Click(vPlay)
	x, y := pic(a)
	a.MouseMove(x, y)
	a.Advance(2700 * time.Millisecond)
	a.Advance(50 * time.Millisecond) // no fade: one frame
	if barShown(a, "Pause") {
		t.Error("with reduced motion the bar fades instead of going away")
	}
}

// TestVideoKeys: the keyboard of the web's players.
func TestVideoKeys(t *testing.T) {
	var p *video.Player
	long := clip{opts: loop, on: func(v *video.Player) { p = v }}
	a := mountVideo(t, long)
	x, y := pic(a)
	a.ClickAt(x, y) // plays, and focuses the player
	a.Press("k")
	if !p.Paused.Latest() {
		t.Error("K did not pause")
	}
	a.Press("Space")
	if p.Paused.Latest() {
		t.Error("Space did not play")
	}
	a.Press("k")
	a.Press("Home")
	time0 := p.CurrentTime.Latest()
	if time0 != 0 {
		t.Errorf("Home: time %.2f, want 0", time0)
	}
	a.Press("ArrowRight")
	if got := p.CurrentTime.Latest(); got != 2.008 && (got < 4.9 || got > 5.1) {
		t.Errorf("ArrowRight: time %.2f, want 5 (or the end of a 2 s video)", got)
	}
	a.Press("End")
	if got := p.CurrentTime.Latest(); got < 2 {
		t.Errorf("End: time %.2f, want the end, 2.008", got)
	}
	a.Press("ArrowLeft")
	if got := p.CurrentTime.Latest(); got != 0 {
		t.Errorf("ArrowLeft from the end of a 2 s video: time %.2f, want 0 (5 s back)", got)
	}
	a.Press("5")
	if got := p.CurrentTime.Latest(); got < 0.99 || got > 1.01 {
		t.Errorf("5: time %.2f, want half of 2.008", got)
	}
	a.Press("l")
	a.Press("j")
	// Volume and mute.
	v0 := p.Volume.Latest()
	a.Press("ArrowDown")
	if got := p.Volume.Latest(); got < v0-0.11 || got > v0-0.09 {
		t.Errorf("ArrowDown: volume %.2f from %.2f, want 10%% less", got, v0)
	}
	a.Press("ArrowUp")
	a.Press("ArrowUp")
	if got := p.Volume.Latest(); got != 1 {
		t.Errorf("ArrowUp twice: volume %.2f, want 1", got)
	}
	a.Press("m")
	if !p.Muted.Latest() {
		t.Error("M did not mute")
	}
	a.ExpectRole("button", "Unmute")
	a.Press("ArrowUp")
	if p.Muted.Latest() {
		t.Error("raising the volume left it muted")
	}
	a.Press("m")
	a.Press("m")
	if p.Muted.Latest() {
		t.Error("M twice left it muted")
	}
}

// A control that has the focus keeps its own keys: Space presses the
// button that has it, and plays nothing else.
func TestVideoSpaceOnAControl(t *testing.T) {
	var p *video.Player
	a := mountVideo(t, clip{opts: loop, on: func(v *video.Player) { p = v }})
	a.Focus(telatest.ByRole("button", "Mute"))
	a.Press("Space")
	if !p.Muted.Latest() {
		t.Error("Space on the mute button did not mute")
	}
	if !p.Paused.Latest() {
		t.Error("Space on the mute button played the video too")
	}
	// Arrows on the volume knob change the volume, not the time.
	a.Focus(telatest.ByRole("slider", "Volume"))
	t0 := p.CurrentTime.Latest()
	a.Press("ArrowLeft")
	if p.CurrentTime.Latest() != t0 {
		t.Error("ArrowLeft on the volume knob seeked")
	}
}

func TestVideoSeekByPress(t *testing.T) {
	var p *video.Player
	a := mountVideo(t, clip{opts: loop, on: func(v *video.Player) { p = v }})
	a.Click(vPlay)
	r := a.Bounds(seekTrack)
	// The click settles while the video plays on: the ring of the knob, which
	// comes under the mouse, takes 150 ms.
	a.ClickAt(r.X+r.Width*3/4, r.Y+r.Height/2)
	if got := p.CurrentTime.Latest(); got < 1.4 || got > 1.7 {
		t.Errorf("a press at 3/4 of the bar: time %.2f, want about 1.5", got)
	}
}

// TestVideoSeekDrag: while the knob is dragged the bar and the time show the
// dragged place and the player is not asked to seek a time per pixel; it
// seeks when the pointer is released.
func TestVideoSeekDrag(t *testing.T) {
	var p *video.Player
	a := mountVideo(t, clip{opts: loop, on: func(v *video.Player) { p = v }})
	a.Click(vPlay)
	a.Advance(300 * time.Millisecond)
	r := a.Bounds(seekTrack)
	k := a.Bounds(vSeek)
	y := r.Y + r.Height/2
	a.MouseMove(k.X+k.Width/2, y)
	a.MouseDown()
	for i := 1; i <= 8; i++ {
		a.MouseMove(k.X+k.Width/2+float32(i)*30, y)
	}
	// Dragged to about 75%: the label shows it, the player has not moved
	// there (it plays on from where it was).
	a.Advance(100 * time.Millisecond)
	a.ExpectText("0:01 / 0:02")
	if got := p.CurrentTime.Latest(); got > 1.2 {
		t.Errorf("the player seeked to %.2f while the knob was dragged to 1.5, want it to play on from 0.3", got)
	}
	a.MouseUp()
	a.Advance(50 * time.Millisecond)
	if got := p.CurrentTime.Latest(); got < 1.4 || got > 1.9 {
		t.Errorf("the pointer was released at 75%% and the time is %.2f, want about 1.5", got)
	}
}

// Paused, a drag shows the frames: the player seeks as the knob goes (one
// seek for each percent of the way, not for each pixel).
func TestVideoSeekDragPaused(t *testing.T) {
	var p *video.Player
	a := mountVideo(t, clip{opts: loop, on: func(v *video.Player) { p = v }})
	a.Advance(100 * time.Millisecond)
	r := a.Bounds(seekTrack)
	k := a.Bounds(vSeek)
	y := r.Y + r.Height/2
	a.MouseMove(k.X+k.Width/2, y)
	a.MouseDown()
	a.MouseMove(k.X+k.Width/2+200, y)
	a.Advance(100 * time.Millisecond)
	if got := p.CurrentTime.Latest(); got < 0.6 {
		t.Errorf("paused, dragging the knob showed time %.2f, want the frame under it", got)
	}
	a.MouseUp()
	if !p.Paused.Latest() {
		t.Error("a seek played the video")
	}
}

func TestVideoSeekWithKeysOnTheKnob(t *testing.T) {
	var p *video.Player
	a := mountVideo(t, clip{opts: loop, on: func(v *video.Player) { p = v }})
	a.Focus(vSeek)
	a.Press("ArrowRight")
	if got := p.CurrentTime.Latest(); got < 0.09 || got > 0.11 {
		t.Errorf("ArrowRight on a short video's knob: time %.2f, want 0.1", got)
	}
	a.Press("End")
	if got := p.CurrentTime.Latest(); got < 2 {
		t.Errorf("End on the knob: time %.2f", got)
	}
	a.Expect(vSeek, telatest.HasValue("2 seconds of 2 seconds"))
}

func TestVideoVolume(t *testing.T) {
	var p *video.Player
	a := mountVideo(t, clip{opts: []video.PlayerOption{video.InitialVolume(0.8)}, on: func(v *video.Player) { p = v }})
	vol := a.Bounds(telatest.ByRole("group", "Volume"))
	a.ClickAt(vol.X+vol.Width/4, vol.Y+vol.Height/2)
	if got := p.Volume.Latest(); got < 0.2 || got > 0.35 {
		t.Errorf("a press at a quarter of the volume bar: volume %.2f", got)
	}
	a.Click(telatest.ByRole("button", "Mute"))
	if !p.Muted.Latest() {
		t.Error("the mute button did not mute")
	}
	a.Expect(telatest.ByRole("slider", "Volume"), telatest.HasValue("0%"))
	a.Click(telatest.ByRole("button", "Unmute"))
	if p.Muted.Latest() {
		t.Error("the unmute button did not unmute")
	}
	// A muted player that is given a volume is not muted any more.
	p.SetMuted(true)
	a.Expect(telatest.ByRole("button", "Unmute"), telatest.HasValue(""))
	a.ClickAt(vol.X+vol.Width/2, vol.Y+vol.Height/2)
	if p.Muted.Latest() {
		t.Error("dragging the volume bar left it muted")
	}
}

func TestVideoError(t *testing.T) {
	var p *video.Player
	a := mountVideo(t, clip{src: "testdata/does-not-exist.webm", on: func(v *video.Player) { p = v }})
	a.ExpectRole("alert", "")
	a.ExpectText("This video does not play")
	a.ExpectCount(vSeek, 0)
	if p.Err.Latest() == nil {
		t.Fatal("no error")
	}
	a.Click(telatest.ByRole("button", "Try again"))
}

// TestVideoFullscreen: the button, the F key and a double press ask the
// window for fullscreen and the player covers the window; Escape and the
// button leave it.
func TestVideoFullscreen(t *testing.T) {
	a := mountVideo(t, clip{opts: loop})
	inline := a.Bounds(telatest.ByRole("group", "Video"))
	a.Click(telatest.ByRole("button", "Enter fullscreen"))
	a.ExpectWindowState(telatest.Fullscreen(true))
	full := a.Bounds(telatest.ByRole("group", "Video"))
	if full.X != 0 || full.Y != 0 || full.Width < 512 || full.Height < 400 {
		t.Errorf("fullscreen: the player is %v, want the whole 512x400 window (it was %v)", full, inline)
	}
	a.ExpectRole("button", "Exit fullscreen")
	a.Press("Escape")
	a.ExpectWindowState(telatest.Fullscreen(false))
	if got := a.Bounds(telatest.ByRole("group", "Video")); got != inline {
		t.Errorf("the player is %v after leaving fullscreen, want %v", got, inline)
	}
	// F, and a double press on the picture.
	x, y := pic(a)
	a.ClickAt(x, y)
	a.Press("f")
	a.ExpectWindowState(telatest.Fullscreen(true))
	a.Press("F")
	a.ExpectWindowState(telatest.Fullscreen(false))
	a.DoubleClick(telatest.ByRole("group", "Video"))
	a.ExpectWindowState(telatest.Fullscreen(true))
}

// A window that is fullscreen for another reason does not make the player
// cover it, and a fullscreen that the OS ended is forgotten.
func TestVideoFullscreenIsTheWindowsOnlyWhenAsked(t *testing.T) {
	a := mountVideo(t, clip{opts: loop})
	inline := a.Bounds(telatest.ByRole("group", "Video"))
	a.SetFullscreen(true)
	if got := a.Bounds(telatest.ByRole("group", "Video")); got != inline {
		t.Errorf("a fullscreen window the player did not ask for moved it: %v, was %v", got, inline)
	}
	a.SetFullscreen(false)
	a.Click(telatest.ByRole("button", "Enter fullscreen"))
	a.ExpectWindowState(telatest.Fullscreen(true))
	a.SetFullscreen(false) // the OS leaves it (F11)
	a.SetFullscreen(true)
	if got := a.Bounds(telatest.ByRole("group", "Video")); got != inline {
		t.Errorf("a later fullscreen of the window covered with the player: %v", got)
	}
}

func TestVideoHideFullscreen(t *testing.T) {
	a := mountVideo(t, clip{opts: loop, v: kit.Video{HideFullscreen: true}})
	a.ExpectCount(telatest.ByRole("button", "Enter fullscreen"), 0)
	a.Press("f")
	a.ExpectWindowState(telatest.Fullscreen(false))
}

func TestVideoLabelsAndTitle(t *testing.T) {
	a := mountVideo(t, clip{opts: loop, v: kit.Video{Title: "Trailer", Labels: kit.VideoLabels{
		Play: "Reproducir", Pause: "Pausar", Mute: "Silenciar", Volume: "Volumen", Seek: "Posicion",
		Fullscreen: "Pantalla completa",
		Position:   func(e, total float64) string { return "segundo " + strconv.Itoa(int(e)) },
	}}})
	a.ExpectRole("group", "Trailer")
	a.ExpectRole("button", "Reproducir")
	a.ExpectRole("button", "Silenciar")
	a.ExpectRole("slider", "Volumen")
	a.ExpectRole("slider", "Posicion")
	a.ExpectRole("button", "Pantalla completa")
	a.Click(telatest.ByRole("button", "Reproducir"))
	a.Advance(1200 * time.Millisecond)
	a.Expect(telatest.ByRole("slider", "Posicion"), telatest.HasValue("segundo 1"))
	a.ExpectRole("button", "Pausar")
}

func TestVideoAction(t *testing.T) {
	a := mountVideo(t, clip{opts: loop, v: kit.Video{Action: kit.Button{Variant: kit.Ghost, Size: kit.IconSm, AriaLabel: "Captions", Class: "text-white", Text: "CC"}}})
	a.ExpectRole("button", "Captions")
}

func TestVideoNeedsAPlayer(t *testing.T) {
	defer func() {
		if r := recover(); r == nil || !strings.Contains(fmt.Sprint(r), "video.UsePlayer") {
			t.Errorf("panic = %v, want a message that says to make a player with video.UsePlayer", r)
		}
	}()
	telatest.Mount(t, kit.Video{}, telatest.Size(200, 200))
}

// A narrow player keeps the mute button and leaves the volume slider out.
func TestVideoNarrow(t *testing.T) {
	a := mountVideo(t, clip{opts: loop, box: "w-[320px] p-2"}, telatest.Size(340, 300))
	a.ExpectRole("button", "Mute")
	a.ExpectCount(telatest.ByRole("slider", "Volume"), 0)
	a.ExpectRole("slider", "Seek")
}

func TestVideoGoldens(t *testing.T) {
	for _, scheme := range []string{"light", "dark"} {
		for _, width := range []float32{480, 320} {
			t.Run(fmt.Sprintf("%s_%g", scheme, width), func(t *testing.T) {
				opts := []telatest.Option{telatest.Size(width+32, width*3/4+80), telatest.Theme(kit.Theme()),
					telatest.RootClass("bg-background text-foreground")}
				if scheme == "dark" {
					opts = append(opts, telatest.Dark())
				}
				a := telatest.Mount(t, clip{opts: loop, box: fmt.Sprintf("w-[%gpx] p-4", width)}, opts...)
				a.Golden(fmt.Sprintf("video_%s_%g_start.png", scheme, width))
				a.Click(vPlay)
				a.Advance(1400 * time.Millisecond)
				a.Click(vPause)
				a.MouseMove(2, 2) // the pointer is not on the button
				a.Golden(fmt.Sprintf("video_%s_%g_paused.png", scheme, width))
			})
		}
	}
}

// missingFS has no files. Its error has the same text on every OS, unlike
// that of a missing file on disk, so a golden can show it.
type missingFS struct{}

func (missingFS) Open(name string) (fs.File, error) {
	return nil, &fs.PathError{Op: "open", Path: name, Err: errors.New("no such file or directory")}
}

// TestVideoStateGoldens: the video that ended (a replay button) and the one
// that does not play (the reason and a retry button).
func TestVideoStateGoldens(t *testing.T) {
	t.Run("ended", func(t *testing.T) {
		a := mountVideo(t, clip{}, telatest.Dark(), telatest.Size(512, 400))
		a.Click(vPlay)
		a.Advance(3 * time.Second)
		a.ExpectRole("button", "Replay")
		a.MouseMove(2, 2)
		a.Golden("video_ended_dark.png")
	})
	t.Run("error", func(t *testing.T) {
		a := mountVideo(t, clip{source: video.FS(missingFS{}, "testdata/missing.webm")}, telatest.Size(512, 400))
		a.Golden("video_error_light.png")
	})
}

// TestVideoAccessible runs the accessibility audit (contrast, targets of 24x24
// at least, names, focus) on the player in each of its states, in both
// schemes.
func TestVideoAccessible(t *testing.T) {
	for _, dark := range []bool{false, true} {
		var opts []telatest.Option
		if dark {
			opts = append(opts, telatest.Dark())
		}
		t.Run(fmt.Sprintf("dark=%v", dark), func(t *testing.T) {
			a := mountVideo(t, clip{opts: loop}, opts...)
			a.ExpectAccessible() // not started
			a.Click(vPlay)
			a.Advance(time.Second)
			a.ExpectAccessible() // playing
			a.Click(vPause)
			a.ExpectAccessible() // paused
			narrow := mountVideo(t, clip{opts: loop, box: "w-[300px] p-2"}, append(opts, telatest.Size(320, 300))...)
			narrow.ExpectAccessible()
			bad := mountVideo(t, clip{src: "testdata/missing.webm"}, opts...)
			bad.ExpectAccessible() // does not play
		})
	}
}

// *video.Player is a kit.VideoPlayer, and video.State is kit.VideoState: the
// two packages declare the same struct type, one in each, so that package kit
// does not import package video.
var _ kit.VideoPlayer = (*video.Player)(nil)
var _ kit.VideoState = video.State{}
