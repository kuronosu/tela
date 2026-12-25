package video_test

import (
	"strings"
	"testing"
	"time"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/audio"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/telatest"
	"github.com/kuronosu/tela/video"
)

func TestMediaSession(t *testing.T) {
	var c clip
	nexts := 0
	c.app = telatest.MountFunc(t, func() tela.Node {
		repeat, setRepeat := tela.UseState(video.RepeatOff)
		c.Player = video.UsePlayer(file(t, webm), video.Loop(repeat == video.RepeatOne))
		video.UseMediaSession(c.Player, video.MediaSession{Title: "The ramp", OnNext: func() { nexts++ },
			Repeat: repeat, OnRepeat: setRepeat.Set})
		return Div(c.View(Class("w-[64px]"), TestID("video")))
	}, telatest.Size(200, 100))
	m := c.app.MediaSession()
	if m == nil || m.Title != "The ramp" || m.State != "paused" || m.Duration.Round(100*ms) != 2*time.Second {
		t.Fatalf("session %+v", m)
	}
	// Paused, the system's seek shows the frame of its time, as Seek does.
	for _, s := range []struct {
		to    time.Duration
		frame int
	}{{1250 * ms, 12}, {350 * ms, 3}} {
		c.app.SeekMedia(s.to)
		if got := c.shown(t); got != s.frame || c.Time() != s.to {
			t.Errorf("a seek of the system to %v shows frame %d at %v, want %d", s.to, got, c.Time(), s.frame)
		}
	}
	c.app.SendMediaAction("toggle")
	c.app.Advance(500 * ms)
	c.expectFrame(t, "played by the key", c.Time())
	if m := c.app.MediaSession(); m.State != "playing" || m.Position != 850*ms {
		t.Errorf("playing: %q at %v", m.State, m.Position)
	}
	c.app.SendMediaAction("nexttrack")
	c.app.SendMediaAction("stop")
	if m := c.app.MediaSession(); m.State != "none" || nexts != 1 || !c.Paused.Get() || c.shown(t) != 0 {
		t.Errorf("stopped: %q, %d nexts, frame %d", m.State, nexts, c.shown(t))
	}
	c.app.SetMediaRepeat("one")
	if m := c.app.MediaSession(); m.Repeat != "one" {
		t.Errorf("it repeats %q", m.Repeat)
	}
	c.app.ExpectIdle()
}

// TestMediaSessionTurns: the sounds and the videos of an app share its session.
func TestMediaSessionTurns(t *testing.T) {
	var v *video.Player
	var a *audio.Player
	app := telatest.MountFunc(t, func() tela.Node {
		v = video.UsePlayer(file(t, webm))
		a = audio.UsePlayer(audio.File("../internal/audio/flac/testdata/s16_stereo_seek.flac"))
		s := audio.MediaSession{OnNext: func() {}}
		s.Title = "The sound"
		audio.UseMediaSession(a, s)
		s.Title = "The video"
		video.UseMediaSession(v, s)
		return Div(v.View())
	})
	for _, p := range []struct {
		play  func()
		title string
	}{{a.Play, "The sound"}, {v.Play, "The video"}} {
		p.play()
		if m := app.MediaSession(); m == nil || m.Title != p.title || m.State != "playing" {
			t.Errorf("session %+v, want that of %s", m, p.title)
		}
	}
	app.SendMediaAction("pause")
	if !v.Paused.Get() || a.Paused.Get() {
		t.Errorf("the key paused the video: %v, the sound: %v", v.Paused.Get(), a.Paused.Get())
	}
}

func TestMediaSessionNeedsAPlayer(t *testing.T) {
	for name, use := range map[string]func(){
		"video.UseMediaSession(player, video.MediaSession{": func() { video.UseMediaSession(nil, video.MediaSession{}) },
		"audio.UseMediaSession(player, audio.MediaSession{": func() { audio.UseMediaSession(nil, audio.MediaSession{}) },
	} {
		func() {
			defer func() {
				if p, _ := recover().(string); !strings.Contains(p, name) {
					t.Errorf("panic %q does not say %s", p, name)
				}
			}()
			use()
		}()
	}
}
