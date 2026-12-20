package kit_test

import (
	"testing"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/kit"
	"github.com/kuronosu/tela/telatest"
)

// This file does not import package video: kit.Video takes any VideoPlayer,
// which is what keeps package kit from linking the decoders.

// fakePlayer is a VideoPlayer that counts what the controls ask of it.
type fakePlayer struct {
	kit.VideoState
	calls []string
}

func (f *fakePlayer) State() kit.VideoState { return f.VideoState }
func (f *fakePlayer) View(props ...tela.Child) tela.Node {
	return h.Div(append([]tela.Child{h.Class("aspect-video w-full bg-neutral-800")}, props...)...)
}
func (f *fakePlayer) Play() { f.calls = append(f.calls, "Play"); f.Paused.Set(false) }
func (f *fakePlayer) Toggle() {
	f.calls = append(f.calls, "Toggle")
	f.Paused.Set(!f.Paused.Latest())
}
func (f *fakePlayer) Seek(s float64) { f.calls = append(f.calls, "Seek"); f.CurrentTime.Set(s) }
func (f *fakePlayer) SetVolume(v float64) {
	f.calls = append(f.calls, "SetVolume")
	f.Volume.Set(v)
}
func (f *fakePlayer) SetMuted(m bool) { f.calls = append(f.calls, "SetMuted"); f.Muted.Set(m) }

type fakeClip struct{ on func(*fakePlayer) }

func (c fakeClip) Build() tela.Node {
	f := tela.UseOnce(func() *fakePlayer {
		return &fakePlayer{VideoState: kit.VideoState{
			CurrentTime: tela.UseValue(0.0), Duration: tela.UseValue(10.0),
			Paused: tela.UseValue(true), Ended: tela.UseValue(false),
			Waiting: tela.UseValue(false), Muted: tela.UseValue(false),
			Volume: tela.UseValue(1.0), VideoWidth: tela.UseValue(640),
			Err: tela.UseValue[error](nil),
		}}
	})
	c.on(f)
	return h.Div(h.Class("w-[480px] p-4"), kit.Video{Player: f})
}

func TestVideoWithAnyPlayer(t *testing.T) {
	var f *fakePlayer
	a := telatest.Mount(t, fakeClip{on: func(p *fakePlayer) { f = p }}, telatest.Size(512, 400), telatest.Theme(kit.Theme()))
	a.Click(vPlay)
	if f.Paused.Latest() || len(f.calls) == 0 {
		t.Fatalf("the play button did not play the player: calls %v", f.calls)
	}
	a.ExpectRole("button", "Pause")
	a.Click(vPause)
	if !f.Paused.Latest() {
		t.Errorf("the pause button did not pause the player: calls %v", f.calls)
	}
	a.Focus(vSeek)
	a.Press("End")
	if got := f.CurrentTime.Latest(); got != 10 {
		t.Errorf("End on the seek bar sought to %v, want 10 (calls %v)", got, f.calls)
	}
	a.Click(telatest.ByRole("button", "Mute"))
	if !f.Muted.Latest() {
		t.Errorf("the mute button did not mute the player: calls %v", f.calls)
	}
}
