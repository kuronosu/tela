package kit_test

import (
	"context"
	"io"
	"math"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/kit"
	"github.com/kuronosu/tela/telatest"
	"github.com/kuronosu/tela/video"
)

// bigShown says whether the big play button is over the picture: it is hidden
// from assistive technologies, so its white solid triangle is looked for.
func bigShown(a *telatest.App) bool {
	x, y := center(a)
	c := a.PixelAt(x-2, y)
	return c.R > 245 && c.G > 245 && c.B > 245
}

// center is the middle of the player, where the big play button is.
func center(a *telatest.App) (x, y float32) {
	r := a.Bounds(telatest.ByRole("group", "Video"))
	return r.X + r.Width/2, r.Y + r.Height/2
}

// The fullscreen player covers the window whatever the app's Class says.
func TestVideoFullscreenIgnoresTheClassSize(t *testing.T) {
	a := mountVideo(t, clip{opts: loop, v: kit.Video{Class: "w-full max-w-sm rounded-2xl ring-1"}})
	a.Click(telatest.ByRole("button", "Enter fullscreen"))
	a.ExpectWindowState(telatest.Fullscreen(true))
	r := a.Bounds(telatest.ByRole("group", "Video"))
	if r.X != 0 || r.Y != 0 || r.Width < 512 || r.Height < 400 {
		t.Errorf("fullscreen: the player is %v with max-w-sm in its Class, want the whole 512x400 window", r)
	}
}

// A player that goes away while it has the window fullscreen gives it back.
func TestVideoUnmountLeavesFullscreen(t *testing.T) {
	var gone tela.Setter[bool]
	a := telatest.Mount(t, tela.C(func() tela.Node {
		g, set := tela.UseState(false)
		gone = set
		if g {
			return h.Div(h.Text("another page"))
		}
		return clip{opts: loop}
	}), telatest.Size(512, 400), telatest.Theme(kit.Theme()))
	a.Click(telatest.ByRole("button", "Enter fullscreen"))
	a.ExpectWindowState(telatest.Fullscreen(true))
	gone.Set(true)
	a.ExpectText("another page")
	a.ExpectWindowState(telatest.Fullscreen(false))
	// A window that was fullscreen for another reason stays so.
	a2 := telatest.Mount(t, tela.C(func() tela.Node {
		g, set := tela.UseState(false)
		gone = set
		if g {
			return h.Div(h.Text("another page"))
		}
		return clip{opts: loop}
	}), telatest.Size(512, 400), telatest.Theme(kit.Theme()))
	a2.SetFullscreen(true)
	gone.Set(true)
	a2.ExpectText("another page")
	a2.ExpectWindowState(telatest.Fullscreen(true))
}

// A key shortcut does not keep the bar up: only a control with the keyboard
// focus does.
func TestVideoControlsHideAfterAShortcut(t *testing.T) {
	for _, key := range []string{"k", "ArrowRight", "ArrowUp", "m"} {
		t.Run(key, func(t *testing.T) {
			a := mountVideo(t, clip{opts: loop})
			x, y := pic(a)
			a.ClickAt(x, y) // plays, and focuses the player
			a.Press(key)
			if key == "k" {
				a.Press("k") // paused by the first
			}
			a.Advance(6 * time.Second)
			if barShown(a, "Pause") {
				t.Errorf("after %q the bar stays: the focus is on the player, not on a control", key)
			}
		})
	}
}

// The big play button does not take the keyboard away from the player.
func TestVideoBigPlayKeepsTheKeys(t *testing.T) {
	var p *video.Player
	a := mountVideo(t, clip{opts: loop, on: func(v *video.Player) { p = v }})
	x, y := center(a)
	a.ClickAt(x, y)
	if p.Paused.Latest() {
		t.Fatal("the big play button did not play")
	}
	a.Press("k")
	if !p.Paused.Latest() {
		t.Error("K does not pause after a press on the big play button: the focus was lost")
	}
}

// Fullscreen keeps the focus in the player, and Escape leaves it from any
// control.
func TestVideoFullscreenHoldsTheFocus(t *testing.T) {
	a := mountVideo(t, clip{opts: loop, extra: kit.Button{AriaLabel: "Outside", Children: h.Text("Outside")}})
	a.Click(telatest.ByRole("button", "Enter fullscreen"))
	a.ExpectWindowState(telatest.Fullscreen(true))
	a.Focus(telatest.ByRole("button", "Exit fullscreen"))
	for i := 0; i < 14; i++ {
		a.Press("Tab")
		a.Expect(telatest.ByRole("button", "Outside"), telatest.Focused(false)) // the button under the player
		_ = i
	}
	a.Focus(telatest.ByRole("button", "Mute"))
	a.Press("Escape")
	a.ExpectWindowState(telatest.Fullscreen(false))
}

// The big play button follows the seek bar's keys.
func TestVideoBigPlayFollowsKeyboardSeeks(t *testing.T) {
	a := mountVideo(t, clip{opts: loop})
	if !bigShown(a) {
		t.Fatal("no big play button at the start")
	}
	a.Focus(vSeek)
	a.Press("PageUp") // 1 second
	if bigShown(a) {
		t.Error("the big play button stays after a seek to the second 1")
	}
	a.Press("Home")
	if !bigShown(a) {
		t.Error("no big play button after Home")
	}
}

// readerOnly is a stream's body: it reads and does not seek.
type readerOnly struct {
	io.Reader
	io.Closer
}

// liveStream is the ramp as a stream, whose length is not known.
func liveStream(t *testing.T) video.Source {
	return video.Stream("live", func(context.Context) (io.ReadCloser, error) {
		f, err := os.Open("testdata/live.webm")
		return readerOnly{f, f}, err
	})
}

// A video whose length is not known has a seek bar at its start, not full,
// and its label gets a total of 0.
func TestVideoSeekBarOfAnUnknownLength(t *testing.T) {
	var totals []float64
	var p *video.Player
	a := mountVideo(t, clip{source: liveStream(t), on: func(v *video.Player) { p = v }, v: kit.Video{Labels: kit.VideoLabels{
		Position: func(e, total float64) string {
			totals = append(totals, total)
			return "at " + strconv.Itoa(int(e))
		}}}})
	x, y := pic(a)
	a.ClickAt(x, y)
	a.Advance(1500 * time.Millisecond)
	if d := p.Duration.Latest(); !math.IsInf(d, 1) {
		t.Fatalf("the live stream has a duration of %v, want +Inf", d)
	}
	p.Pause()
	a.Advance(50 * time.Millisecond)
	k := a.Bounds(vSeek)
	r := a.Bounds(seekTrack)
	if c := k.X + k.Width/2; c > r.X+r.Width/2 {
		t.Errorf("the knob of a seek bar of an unknown length is at x=%.1f of a track %.1f wide", c-r.X, r.Width)
	}
	a.Expect(vSeek, telatest.HasRange(0, 0, 1))
	for _, total := range totals {
		if total != 0 {
			t.Errorf("Position got a total of %v for an unknown length, want 0", total)
		}
	}
}

// Buffering is text in a status region that is there before it is needed.
func TestVideoBufferingIsAnnounced(t *testing.T) {
	gate := make(chan struct{})
	src := video.Stream("slow", func(ctx context.Context) (io.ReadCloser, error) {
		select {
		case <-gate:
		case <-ctx.Done():
		}
		f, err := os.Open(rampWebM)
		return readerOnly{f, f}, err
	})
	defer close(gate)
	a := mountVideo(t, clip{source: src, opts: []video.PlayerOption{video.Autoplay(true)}})
	a.Advance(500 * time.Millisecond)
	a.ExpectText("Buffering")
}

func TestVideoSpaceOnTheSeekKnob(t *testing.T) {
	var p *video.Player
	a := mountVideo(t, clip{opts: loop, on: func(v *video.Player) { p = v }})
	a.Focus(vSeek)
	a.Press("ArrowRight")
	a.Press("Space")
	if p.Paused.Latest() {
		t.Error("Space on the seek knob did not play")
	}
	a.Press("Space")
	if !p.Paused.Latest() {
		t.Error("a second Space on the seek knob did not pause")
	}
}

// The fullscreen button moves the controls from under the pointer, which is
// told nothing of it: the bar must not think the pointer is still on it.
func TestVideoControlsHideAfterFullscreenByButton(t *testing.T) {
	a := mountVideo(t, clip{opts: loop})
	a.Click(vPlay)
	a.Click(telatest.ByRole("button", "Enter fullscreen"))
	a.ExpectWindowState(telatest.Fullscreen(true))
	a.Advance(6 * time.Second)
	if barShown(a, "Pause") {
		t.Error("the bar stays up in fullscreen: the pointer is taken to be on it still")
	}
}
