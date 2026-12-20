package telatest_test

import (
	"bytes"
	"errors"
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/audio"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/telatest"
)

// wave returns a WAV of a tone, mono at 48 kHz.
func wave(t testing.TB, d time.Duration) audio.Source {
	f := audio.Format{Rate: 48000, Channels: 1}
	s := make([]float32, f.Frames(d))
	for i := range s {
		s[i] = float32(math.Sin(float64(i)/20) / 2)
	}
	var b bytes.Buffer
	e, err := audio.NewEncoder(&b, audio.WAV, f)
	if err == nil {
		err = errors.Join(e.Write(s), e.Close())
	}
	if err != nil {
		t.Fatal(err)
	}
	return audio.Bytes(b.Bytes())
}

// playlist plays its sources one after the other.
func playlist(src ...audio.Source) tela.Node {
	return tela.C(func() tela.Node {
		i, setI := tela.UseState(0)
		n, setN := tela.UseState(0)
		p := audio.UsePlayer(src[i], audio.Name(fmt.Sprintf("song %d", i+1)), audio.OnEnded(func() {
			if i+1 < len(src) {
				setI.Set(i + 1)
			}
		}))
		tela.UseEffectDo(func() {
			if i > 0 {
				p.Play()
			}
		}, i)
		name := "Pause"
		if p.Paused.Get() {
			name = "Play"
		}
		return Div(
			Button(OnClick(p.Toggle), Text(name)),
			Button(OnClick(func() { setN.Set(n + 1) }), Textf("Clicked %d", n)),
			P(TextFn(func() string { return fmt.Sprintf("song %d at %.0f s", i+1, math.Floor(p.CurrentTime.Get())) })))
	})
}

// Actions and expectations settle while a player plays, which does not move
// the clock; Advance plays it, and what comes after its end starts when it
// ends.
func TestAudioPlays(t *testing.T) {
	a, b := wave(t, 3*time.Second), wave(t, 2*time.Second)
	mustPass(t, func(tb testing.TB) {
		app := telatest.Mount(tb, playlist(a, b))
		app.ExpectIdle()
		app.Click(telatest.ByRole("button", "Play"))
		app.ExpectRole("button", "Pause")
		start := time.Now()
		for n := range 20 {
			app.Click(telatest.ByRole("button", fmt.Sprintf("Clicked %d", n)))
		}
		if d := time.Since(start); d > 3*time.Second {
			t.Errorf("20 clicks took %v with a player playing", d)
		}
		if now := app.Now(); now > time.Second {
			t.Errorf("the clicks moved the clock to %v", now)
		}
		app.Advance(900*time.Millisecond - app.Now())
		app.ExpectText("song 1 at 0 s")
		app.Advance(time.Second)
		app.ExpectText("song 1 at 1 s")
		app.Advance(3 * time.Second)
		s := app.Audio().Sounds()
		if len(s) != 2 || s[0].Playing || !s[1].Playing || s[0].Name != "song 1" || s[1].Name != "song 2" {
			t.Fatalf("%d sounds", len(s))
		}
		if d := s[0].Duration(); d < 3*time.Second || d > 3050*time.Millisecond {
			t.Errorf("the first song played for %v", d)
		}
		if d := s[1].Duration(); d < 1800*time.Millisecond {
			t.Errorf("the second song played for %v, and did not start when the first ended", d)
		}
		if p := s[1].Peak(); p < 0.49 || p > 0.51 {
			t.Errorf("peak %v", p)
		}
		app.Advance(time.Second)
		app.ExpectIdle()
	})
}

// What is heard does not depend on how fast the goroutines run.
func TestAudioIsDeterministic(t *testing.T) {
	var first []float32
	for i := range 5 {
		app := telatest.Mount(t, playlist(wave(t, 400*time.Millisecond), wave(t, 300*time.Millisecond)))
		app.Click(telatest.ByRole("button", "Play"))
		app.Advance(200 * time.Millisecond)
		app.Click(telatest.ByRole("button", "Pause"))
		app.Click(telatest.ByRole("button", "Play"))
		app.Advance(time.Second)
		var all []float32
		for _, s := range app.Audio().Sounds() {
			all = append(all, s.Samples...)
		}
		app.Close()
		if i == 0 {
			first = all
		} else if len(all) != len(first) || fmt.Sprint(all) != fmt.Sprint(first) {
			t.Fatalf("run %d: %d samples, and %d the first time", i, len(all), len(first))
		}
	}
}

func TestAudioOfParallelApps(t *testing.T) {
	for i := range 4 {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			t.Parallel()
			app := telatest.Mount(t, playlist(wave(t, time.Duration(i+1)*100*time.Millisecond)))
			app.Click(telatest.ByRole("button", "Play"))
			app.Advance(time.Second)
			s := app.Audio().Sounds()
			if len(s) != 1 || s[0].Duration().Round(50*time.Millisecond) != time.Duration(i+1)*100*time.Millisecond {
				t.Errorf("app %d heard %d sounds, the first of %v", i, len(s), s[0].Duration())
			}
		})
	}
}

// A wait moves the clock of what plays, to the end of a song too.
func TestAudioWaits(t *testing.T) {
	app := telatest.Mount(t, playlist(wave(t, 20*time.Second)))
	app.Click(telatest.ByRole("button", "Play"))
	app.ExpectText("song 1 at 7 s")
	app.ExpectRole("button", "Play")
	app.ExpectIdle()
}

func TestAudioPending(t *testing.T) {
	mustFail(t, func(tb testing.TB) {
		app := telatest.Mount(tb, playlist(wave(t, time.Second)))
		app.Click(telatest.ByRole("button", "Play"))
		app.ExpectIdle()
	}, "a player of", "playing")
	if got := telatest.PendingSound.String(); got != "sound" {
		t.Errorf("PendingSound = %q", got)
	}
	if got := telatest.PendingVideo.String(); got != "video" {
		t.Errorf("PendingVideo = %q", got)
	}
}

// Under NoSettle nothing moves the clock, and the player follows the actions.
func TestAudioNoSettle(t *testing.T) {
	app := telatest.Mount(t, playlist(wave(t, time.Second)), telatest.NoSettle())
	app.Click(telatest.ByRole("button", "Play"))
	app.Advance(300 * time.Millisecond)
	app.Click(telatest.ByRole("button", "Pause"))
	app.Advance(50 * time.Millisecond)
	if s := app.Audio().Sounds(); len(s) != 1 || s[0].Playing || s[0].Duration() < 290*time.Millisecond {
		t.Errorf("%d sounds", len(s))
	}
}

func TestAudioDevices(t *testing.T) {
	app := telatest.Mount(t, Div())
	if d := app.Audio().Devices(); len(d) != 2 || d[0].ID != "speakers" || !d[1].Input {
		t.Errorf("devices %v", d)
	}
	app.Audio().AddDevice(audio.Device{ID: "usb", Input: true})
	app.Audio().SetDefaultDevice("usb")
	d := app.Audio().Devices()
	if len(d) != 3 || d[1].ID != "usb" || d[1].Name != "usb" || d[1].Format != (audio.Format{Rate: 48000, Channels: 1}) {
		t.Errorf("devices %v", d)
	}
	none := telatest.Mount(t, Div(), telatest.WithAudioDevices())
	if d := none.Audio().Devices(); len(d) != 0 {
		t.Errorf("a computer without sound has %v", d)
	}
	for want, do := range map[string]func(*telatest.App){
		`no audio device "usb"`: func(a *telatest.App) { a.Audio().RemoveDevice("usb") },
		"does not capture":      func(a *telatest.App) { a.Audio().Speak(make([]float32, 10)) },
	} {
		mustFail(t, func(tb testing.TB) { do(telatest.Mount(tb, Div(), telatest.Timeout(50*time.Millisecond))) }, want)
	}
}

// Render has no clock and no sound: a player loads, and does not play.
func TestAudioInRender(t *testing.T) {
	src := wave(t, 2*time.Second)
	yaml, err := telatest.AriaSnapshot(tela.C(func() tela.Node {
		p := audio.UsePlayer(src, audio.Autoplay(true))
		return P(Textf("%g s, paused %v, error %v", p.Duration.Get(), p.Paused.Get(), p.Err.Get()))
	}))
	if err != nil || !strings.Contains(yaml, "paused false, error <nil>") {
		t.Errorf("%v\n%s", err, yaml)
	}
}
