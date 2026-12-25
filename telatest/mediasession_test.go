package telatest_test

import (
	"errors"
	"testing"
	"time"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/internal/core"
	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/telatest"
)

// mediaApp plays through the platform contract, which audio's hook uses.
func mediaApp() tela.Node {
	w := tela.UseWindow()
	tela.UseMount(func() func() {
		d, _ := core.DesktopOf(w)
		s := platform.MediaSession{
			Title: "A song", Artist: "Someone", State: platform.MediaPaused, Duration: time.Minute,
			Actions: platform.MediaPlay | platform.MediaPause | platform.MediaSeekTo | platform.MediaSetRepeat,
		}
		_ = d.Services().SetMediaSession(&s)
		stop := d.Listen(func(e platform.Event) {
			ev, ok := e.(platform.MediaSessionEvent)
			switch {
			case !ok:
				return
			case ev.Action == platform.MediaPlay:
				s.State = platform.MediaPlaying
			case ev.Action == platform.MediaPause:
				s.State = platform.MediaPaused
			case ev.Action == platform.MediaSeekTo:
				s.Position = ev.Position
			case ev.Action == platform.MediaSetRepeat:
				s.Repeat = ev.Repeat
			}
			_ = d.Services().SetMediaSession(&s)
		})
		return func() {
			stop()
			if !d.Ended() {
				_ = d.Services().SetMediaSession(nil)
			}
		}
	})
	return h.Div(h.Text("player"))
}

func TestMediaSession(t *testing.T) {
	a := telatest.Mount(t, tela.C(mediaApp))
	m := a.MediaSession()
	if m == nil || m.Title != "A song" || m.Artist != "Someone" || m.State != "paused" || m.Duration != time.Minute || len(m.Actions) != 4 || m.Shuffle || m.Repeat != "off" {
		t.Fatalf("the session is %+v", m)
	}
	a.SendMediaAction("toggle")
	if m = a.MediaSession(); m.State != "playing" {
		t.Errorf("after the play/pause key the state is %q, want playing", m.State)
	}
	a.SeekMedia(30 * time.Second)
	a.SendMediaAction("pause")
	if m = a.MediaSession(); m.State != "paused" || m.Position != 30*time.Second {
		t.Errorf("after a seek and a pause: %q at %v, want paused at 30s", m.State, m.Position)
	}
	a.SetMediaRepeat("all")
	if m = a.MediaSession(); m.Repeat != "all" {
		t.Errorf("Repeat is %q, want all", m.Repeat)
	}
	mustFail(t, func(tb testing.TB) {
		telatest.Mount(tb, tela.C(mediaApp)).SendMediaAction("nexttrack")
	}, "nexttrack")
	mustFail(t, func(tb testing.TB) { telatest.Mount(tb, tela.C(mediaApp)).SetMediaShuffle(true) }, "setshuffle")
	mustFail(t, func(tb testing.TB) { telatest.Mount(tb, tela.C(mediaApp)).SetMediaRepeat("album") }, "off, one, all")
	mustFail(t, func(tb testing.TB) {
		telatest.Mount(tb, tela.C(func() tela.Node { return h.Div() })).SendMediaAction("play")
	}, "no media session")
}

func TestMediaSessionUnsupported(t *testing.T) {
	var err error
	a := telatest.Mount(t, tela.C(func() tela.Node {
		w := tela.UseWindow()
		tela.UseMount(func() func() {
			d, _ := core.DesktopOf(w)
			err = d.Services().SetMediaSession(&platform.MediaSession{Title: "A song"})
			return nil
		})
		return h.Div(h.Text("player"))
	}), telatest.WithUnsupported(telatest.MediaSessions))
	if !errors.Is(err, platform.ErrUnsupported) || a.MediaSession() != nil {
		t.Errorf("SetMediaSession returned %v, the session is %+v", err, a.MediaSession())
	}
}
