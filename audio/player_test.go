package audio_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/audio"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/telatest"
)

var mono = audio.Format{Rate: 48000, Channels: 1}

// encoded returns a file of the samples.
func encoded(t testing.TB, codec audio.Codec, f audio.Format, samples []float32) []byte {
	t.Helper()
	var b bytes.Buffer
	e, err := audio.NewEncoder(&b, codec, f, audio.Bits(24))
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(e.Write(samples), e.Close()); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// sine is a tone whose largest step between samples is about 0.5*2π*hz/rate.
func sine(d time.Duration, hz float64) []float32 {
	s := make([]float32, mono.Frames(d))
	for i := range s {
		s[i] = float32(0.5 * math.Sin(2*math.Pi*hz*float64(i)/48000))
	}
	return s
}

// ramp is a sound whose samples tell their place: i/n.
func ramp(n int) []float32 {
	s := make([]float32, n)
	for i := range s {
		s[i] = float32(i) / float32(n)
	}
	return s
}

// step is the largest one between two samples.
func step(s []float32) (largest float64, at int) {
	for i := 1; i < len(s); i++ {
		if d := math.Abs(float64(s[i] - s[i-1])); d > largest {
			largest, at = d, i
		}
	}
	return largest, at
}

// smooth fails if the samples jump: by more than the tone of 440 Hz does, and
// what a fade of 5 ms adds to it.
func smooth(t testing.TB, what string, s []float32) {
	t.Helper()
	if d, at := step(s); d > 0.5*2*math.Pi*440/48000+0.5/240+0.001 {
		t.Errorf("%s: a click: a step of %.3f at sample %d of %d", what, d, at, len(s))
	}
}

// song mounts a component with a player and returns it.
type song struct {
	*audio.Player
	app    *telatest.App
	builds int
	ended  int
	errs   []error
	setSrc tela.Setter[audio.Source]
	show   tela.Setter[bool]
	opts   tela.Setter[[]audio.PlayerOption]
}

func play(t testing.TB, src audio.Source, opts []audio.PlayerOption, mount ...telatest.Option) *song {
	t.Helper()
	s := &song{}
	inner := func() tela.Node {
		s.builds++
		src, setSrc := tela.UseState(src)
		o, setOpts := tela.UseState(opts)
		s.setSrc, s.opts = setSrc, setOpts
		s.Player = audio.UsePlayer(src, append([]audio.PlayerOption{
			audio.OnEnded(func() { s.ended++ }),
			audio.OnError(func(err error) { s.errs = append(s.errs, err) }),
		}, o...)...)
		return Div(TextFn(func() string {
			return fmt.Sprintf("%.1f of %.1f", s.CurrentTime.Get(), s.Duration.Get())
		}))
	}
	outer := func() tela.Node {
		show, setShow := tela.UseState(true)
		s.show = setShow
		if !show {
			return Div()
		}
		return tela.C(inner)
	}
	s.app = telatest.Mount(t, tela.C(outer), mount...)
	return s
}

func (s *song) heard(t testing.TB) []float32 {
	t.Helper()
	all := s.app.Audio().Sounds()
	if len(all) == 0 {
		t.Fatal("nothing was opened")
	}
	return all[len(all)-1].Samples
}

// settle brings the Values up to date.
func (s *song) settle() { s.app.Pending() }

func (s *song) expect(t testing.TB, when string, now float64, paused, ended, waiting bool) {
	t.Helper()
	s.settle()
	if got := s.CurrentTime.Get(); math.Abs(got-now) > 1e-6 {
		t.Errorf("%s: CurrentTime %v, want %v", when, got, now)
	}
	if p, e, w := s.Paused.Get(), s.Ended.Get(), s.Waiting.Get(); p != paused || e != ended || w != waiting {
		t.Errorf("%s: paused %v, ended %v, waiting %v; want %v, %v, %v", when, p, e, w, paused, ended, waiting)
	}
}

func TestPlay(t *testing.T) {
	s := play(t, audio.Bytes(encoded(t, audio.WAV, mono, ramp(48000))), nil)
	if d := s.Duration.Get(); d != 1 {
		t.Errorf("Duration %v", d)
	}
	s.expect(t, "mounted", 0, true, false, false)
	s.app.ExpectIdle()
	if n := len(s.app.Audio().Sounds()); n != 0 {
		t.Errorf("%d streams before Play", n)
	}

	builds := s.builds
	s.Play()
	if s.Paused.Latest() {
		t.Error("paused after Play")
	}
	s.app.Advance(500 * time.Millisecond)
	s.expect(t, "half", 0.5, false, false, false)
	s.app.ExpectText("0.5 of 1.0")
	if got := s.Time(); got != 500*time.Millisecond {
		t.Errorf("Time %v", got)
	}
	if p := s.app.Pending(); len(p) != 1 || p[0].Kind != telatest.PendingSound {
		t.Errorf("Pending %v", p)
	}
	s.app.Advance(600 * time.Millisecond)
	s.expect(t, "end", 1, true, true, false)
	s.app.ExpectIdle()
	if s.ended != 1 {
		t.Errorf("OnEnded ran %d times", s.ended)
	}
	if s.builds != builds {
		t.Errorf("playing built the component %d times", s.builds-builds)
	}
	heard := s.heard(t)
	for i := range 48000 {
		if d := math.Abs(float64(heard[i]) - float64(i)/48000); d > 1e-6 {
			t.Fatalf("sample %d is %v", i, heard[i])
		}
	}
	// The sound ends at full scale, and falls without a click.
	if d, at := step(heard); d > 0.005 {
		t.Errorf("a step of %v at %d", d, at)
	}
	if heard[len(heard)-1] != 0 {
		t.Errorf("it does not end in silence: %v", heard[len(heard)-1])
	}

	s.Play()
	s.app.Advance(100 * time.Millisecond)
	s.expect(t, "again", 0.1, false, false, false)
	if s.Ended.Get() {
		t.Error("ended while it plays again")
	}
}

func TestPauseIsAtOnceAndSilent(t *testing.T) {
	tone := sine(3*time.Second, 440)
	s := play(t, audio.Bytes(encoded(t, audio.WAV, mono, tone)), nil)
	s.Play()
	s.app.Advance(510 * time.Millisecond)
	before := len(s.heard(t))
	s.Pause()
	// The device had taken 5 ms more, and they are heard.
	s.expect(t, "paused", 0.515, true, false, false)
	s.app.ExpectIdle()
	if n := len(s.heard(t)) - before; n > 48*35 {
		t.Errorf("%d ms were heard after the pause", n/48)
	}
	n := len(s.heard(t))
	s.app.Advance(5 * time.Second)
	if len(s.heard(t)) != n || s.CurrentTime.Get() != 0.515 {
		t.Error("it goes on while it is paused")
	}
	s.Toggle()
	s.app.Advance(485 * time.Millisecond)
	heard := s.heard(t)
	s.expect(t, "resumed", 1, false, false, false)
	smooth(t, "pause and play", heard)

	// The same place, after the fade: nothing was lost.
	for i := range 4800 {
		if a, b := heard[len(heard)-1-i], tone[48000-1-i]; math.Abs(float64(a-b)) > 1e-5 {
			t.Fatalf("after the pause another place is heard: %v and %v, %d samples before its time", a, b, i)
		}
	}
}

func TestPauseAndPlayAtOnce(t *testing.T) {
	s := play(t, audio.Bytes(encoded(t, audio.WAV, mono, sine(3*time.Second, 440))), nil)
	s.Play()
	s.app.Advance(300 * time.Millisecond)
	for range 10 {
		s.Pause()
		s.Play()
		s.app.Advance(7 * time.Millisecond)
		s.Toggle()
		s.app.Advance(2 * time.Millisecond)
		s.Toggle()
		s.app.Advance(11 * time.Millisecond)
	}
	s.app.Advance(100 * time.Millisecond)
	smooth(t, "toggling", s.heard(t))
	if s.Paused.Get() || s.CurrentTime.Get() < 0.4 {
		t.Errorf("paused %v at %v", s.Paused.Get(), s.CurrentTime.Get())
	}
}

func TestSeek(t *testing.T) {
	tone := sine(3*time.Second, 440)
	s := play(t, audio.Bytes(encoded(t, audio.FLAC, mono, tone)), nil)
	s.Seek(1.5)
	if got := s.CurrentTime.Latest(); got != 1.5 {
		t.Errorf("CurrentTime %v right after Seek", got)
	}
	s.expect(t, "sought while paused", 1.5, true, false, false)
	s.app.ExpectIdle()

	s.Play()
	s.app.Advance(200 * time.Millisecond)
	s.expect(t, "played from there", 1.7, false, false, false)
	s.Seek(0.25)
	if got := s.Time(); got != 250*time.Millisecond {
		t.Errorf("Time %v right after Seek", got)
	}
	s.app.Advance(110 * time.Millisecond) // 10 ms of it are what the device had, and its fade
	heard := s.heard(t)
	s.expect(t, "sought while playing", 0.35, false, false, false)
	for i := range 2400 {
		if a, b := heard[len(heard)-1-i], tone[48*350-1-i]; math.Abs(float64(a-b)) > 1e-5 {
			t.Fatalf("another place is heard: %v and %v", a, b)
		}
	}
	for i := range 30 { // a drag of the seek bar
		s.Seek(float64(i) / 20)
		s.app.Advance(time.Duration(i) * time.Millisecond)
	}
	smooth(t, "seeking", s.heard(t))

	s.Seek(-4)
	s.app.Advance(0)
	if got := s.CurrentTime.Latest(); got != 0 {
		t.Errorf("Seek(-4) went to %v", got)
	}
	s.Seek(math.NaN())
	s.Seek(99)
	if got := s.CurrentTime.Latest(); got != 3 {
		t.Errorf("Seek(99) went to %v", got)
	}
	s.app.Advance(100 * time.Millisecond)
	s.expect(t, "past the end", 3, true, true, false)
	s.Seek(3) // Play at the end starts over, whoever went there
	s.expect(t, "at the end", 3, true, false, false)
	s.Play()
	s.app.Advance(100 * time.Millisecond)
	s.expect(t, "playing from the start", 0.1, false, false, false)
	s.Pause()
	s.Seek(1)
	s.app.Advance(50 * time.Millisecond)
	s.expect(t, "another place", 1, true, false, false)
	s.Play()
	s.app.Advance(100 * time.Millisecond)
	s.expect(t, "playing from there", 1.1, false, false, false)
	smooth(t, "the end", s.heard(t))
}

func TestVolumeAndMute(t *testing.T) {
	s := play(t, audio.Bytes(encoded(t, audio.WAV, mono, sine(9*time.Second, 440))), []audio.PlayerOption{audio.InitialVolume(0.5)})
	peak := func() float64 {
		s.app.Advance(200 * time.Millisecond)
		h := s.heard(t)
		return telatest.Sound{Samples: h[len(h)-4800:]}.Peak()
	}
	if s.Volume.Get() != 0.5 {
		t.Errorf("Volume %v", s.Volume.Get())
	}
	s.Play()
	for _, c := range []struct {
		do   func()
		want float64
	}{
		{func() {}, 0.25},
		{func() { s.SetVolume(1) }, 0.5},
		{func() { s.SetMuted(true) }, 0},
		{func() { s.SetVolume(0.2) }, 0},
		{func() { s.SetMuted(false) }, 0.1},
		{func() { s.SetVolume(7) }, 0.5},
		{func() { s.SetVolume(math.NaN()) }, 0},
	} {
		c.do()
		if got := peak(); math.Abs(got-c.want) > 0.001 {
			t.Errorf("peak %v, want %v (volume %v, muted %v)", got, c.want, s.Volume.Get(), s.Muted.Get())
		}
	}
	smooth(t, "volume", s.heard(t))
	s.SetMuted(true)
	if !s.Muted.Latest() || s.Volume.Latest() != 0 {
		t.Error("the Values do not follow")
	}
}

func TestLoopHasNoGap(t *testing.T) {
	// 1000 whole periods do not fit: 100 periods of 480 Hz, 10000 frames.
	tone := sine(0, 0)
	for i := range 10000 {
		tone = append(tone, float32(0.5*math.Sin(2*math.Pi*float64(i)/100)))
	}
	loop := []audio.PlayerOption{audio.Loop(true), audio.Autoplay(true)}
	s := play(t, audio.Bytes(encoded(t, audio.WAV, mono, tone)), loop)
	if s.Paused.Get() {
		t.Error("Autoplay does not play")
	}
	s.app.Advance(time.Second)
	heard := s.heard(t)
	for i, v := range heard {
		if want := 0.5 * math.Sin(2*math.Pi*float64(i%100)/100); math.Abs(float64(v)-want) > 1e-5 {
			t.Fatalf("sample %d is %v, want %v", i, v, want)
		}
	}
	if now, want := s.CurrentTime.Get(), math.Mod(float64(len(heard)), 10000)/48000; math.Abs(now-want) > 1e-6 {
		t.Errorf("CurrentTime %v, want %v", now, want)
	}
	if s.ended != 0 {
		t.Error("a loop ended")
	}
	// Without the loop it ends at the end of this time around.
	s.opts.Set([]audio.PlayerOption{audio.Loop(false)})
	s.app.Advance(300 * time.Millisecond)
	s.expect(t, "the loop ended", 10000.0/48000, true, true, false)
	if n := (telatest.Sound{Format: mono, Samples: s.heard(t)}).Duration(); n > 1350*time.Millisecond {
		t.Errorf("%v were heard", n)
	}
	// And with it again, it goes around from the start.
	s.opts.Set([]audio.PlayerOption{audio.Loop(true)})
	s.Play()
	s.app.Advance(500 * time.Millisecond)
	if s.Paused.Get() || s.ended != 1 {
		t.Errorf("paused %v, ended %d times", s.Paused.Get(), s.ended)
	}
	smooth(t, "loop", s.heard(t))
}

func TestLoopSwitchedWhilePlaying(t *testing.T) {
	s := play(t, audio.Bytes(encoded(t, audio.WAV, mono, ramp(9600))), []audio.PlayerOption{audio.Autoplay(true)})
	for i := range 11 {
		s.opts.Set([]audio.PlayerOption{audio.Loop(i%2 == 0)})
		s.app.Advance(150 * time.Millisecond)
		h := s.heard(t)
		if want := float64(h[len(h)-1]) * 0.2; i%2 == 0 && math.Abs(s.CurrentTime.Get()-want) > 0.0001 {
			t.Fatalf("%d: CurrentTime %v while %v is heard", i, s.CurrentTime.Get(), want)
		}
		if s.Paused.Get() {
			s.Play()
		}
	}
}

func TestSourceChange(t *testing.T) {
	a, b := encoded(t, audio.WAV, mono, sine(2*time.Second, 440)), encoded(t, audio.WAV, audio.Format{Rate: 44100, Channels: 2}, make([]float32, 88200))
	s := play(t, audio.Bytes(a), nil)
	s.SetVolume(0.5)
	s.Play()
	s.app.Advance(300 * time.Millisecond)
	s.setSrc.Set(audio.Bytes(b))
	s.expect(t, "another source", 0, true, false, false)
	if s.Duration.Get() != 1 {
		t.Errorf("Duration %v", s.Duration.Get())
	}
	s.app.ExpectIdle()
	all := s.app.Audio().Sounds()
	smooth(t, "the sound that was cut", all[0].Samples)
	if len(all) != 1 || all[0].Playing {
		t.Errorf("%d streams, playing %v", len(all), all[0].Playing)
	}
	s.Play()
	s.app.Advance(100 * time.Millisecond)
	all = s.app.Audio().Sounds()
	if len(all) != 2 || all[1].Format != (audio.Format{Rate: 44100, Channels: 2}) || !all[1].Playing {
		t.Errorf("the second source: %d streams", len(all))
	}
	if s.Volume.Get() != 0.5 {
		t.Error("the volume changed with the source")
	}
	// A slice with the same content is the same source.
	s.setSrc.Set(audio.Bytes(bytes.Clone(b)))
	s.settle()
	if s.Paused.Get() {
		t.Error("the same source was loaded again")
	}
	// With Autoplay the next one plays, and none is none.
	s.opts.Set([]audio.PlayerOption{audio.Autoplay(true)})
	s.setSrc.Set(audio.Bytes(a))
	s.app.Advance(100 * time.Millisecond)
	if s.Paused.Get() || s.CurrentTime.Get() < 0.08 {
		t.Errorf("Autoplay: paused %v at %v", s.Paused.Get(), s.CurrentTime.Get())
	}
	s.setSrc.Set(audio.Source{})
	s.settle()
	if s.Duration.Get() != 0 || s.Err.Get() != nil {
		t.Errorf("no source: duration %v, error %v", s.Duration.Get(), s.Err.Get())
	}
	s.app.ExpectIdle()
}

func TestPlayBeforeTheSource(t *testing.T) {
	s := play(t, audio.Source{}, nil)
	s.Play()
	s.Seek(0.5)
	s.settle()
	s.app.ExpectIdle()
	s.setSrc.Set(audio.Bytes(encoded(t, audio.WAV, mono, ramp(48000))))
	s.app.Advance(200 * time.Millisecond)
	if now := s.CurrentTime.Get(); s.Paused.Get() || now < 0.68 || now > 0.7 { // it loads in the first frame
		t.Errorf("paused %v at %v, want it to play from 0.5", s.Paused.Get(), now)
	}
}

func TestUnmountWhilePlaying(t *testing.T) {
	s := play(t, audio.Bytes(encoded(t, audio.WAV, mono, sine(2*time.Second, 440))), []audio.PlayerOption{audio.Autoplay(true)})
	s.app.Advance(300 * time.Millisecond)
	s.show.Set(false)
	s.app.ExpectIdle()
	all := s.app.Audio().Sounds()
	if all[0].Playing {
		t.Error("it plays after the component is gone")
	}
	smooth(t, "unmounting", all[0].Samples)
	s.Play()
	s.Seek(1)
	s.SetVolume(0.1)
	s.app.Advance(time.Second)
	if n := len(s.app.Audio().Sounds()); n != 1 {
		t.Error("a player that is gone plays")
	}
}

func TestFailures(t *testing.T) {
	for _, c := range []struct {
		name string
		src  audio.Source
		is   error
		says string
	}{
		{"missing file", audio.File(filepath.Join(t.TempDir(), "no.mp3")), os.ErrNotExist, "no.mp3"},
		{"not in Assets", audio.Path("no/such.ogg"), os.ErrNotExist, "tela.Assets"},
		{"a bad path", audio.Path("../x.ogg"), nil, "relative"},
		{"a directory", audio.File(t.TempDir()), nil, "directory"},
		{"text", audio.Bytes([]byte("this is not a sound, of any kind at all")), audio.ErrFormat, "not WAV"},
		{"nothing", audio.Bytes(nil), audio.ErrFormat, "no data"},
		{"AAC", audio.Bytes([]byte("\x00\x00\x00\x20ftypM4A \x00\x00\x00\x00")), audio.ErrUnsupported, "convert it"},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := play(t, c.src, []audio.PlayerOption{audio.Autoplay(true)})
			s.settle()
			err := s.Err.Get()
			if err == nil || c.is != nil && !errors.Is(err, c.is) || !strings.Contains(err.Error(), c.says) {
				t.Errorf("Err %v", err)
			}
			if !s.Paused.Get() || s.Waiting.Get() {
				t.Errorf("paused %v, waiting %v", s.Paused.Get(), s.Waiting.Get())
			}
			if len(s.errs) != 1 || s.errs[0] != err {
				t.Errorf("OnError got %v", s.errs)
			}
			s.app.ExpectIdle()
			s.Play() // it tries again
			s.settle()
			if len(s.errs) != 2 || !s.Paused.Get() {
				t.Errorf("after another Play OnError got %v", s.errs)
			}
		})
	}
}

// broken gives a sound that cannot be read past a point, until it is mended.
type broken struct {
	*bytes.Reader
	at     int64
	mended *atomic.Bool
}

func (b broken) Read(p []byte) (int, error) {
	if pos, _ := b.Seek(0, io.SeekCurrent); pos >= b.at && !b.mended.Load() {
		return 0, errors.New("the disk is broken")
	}
	return b.Reader.Read(p[:min(len(p), 1000)])
}

func TestFailureWhilePlaying(t *testing.T) {
	data := encoded(t, audio.WAV, mono, sine(2*time.Second, 440))
	var mended atomic.Bool
	src := audio.FS(&oneFile{func() (io.ReadSeeker, error) {
		return broken{bytes.NewReader(data), int64(len(data) / 2), &mended}, nil
	}}, "x.wav")
	s := play(t, src, []audio.PlayerOption{audio.Autoplay(true)})
	s.app.Advance(900 * time.Millisecond)
	if s.Err.Get() != nil {
		t.Fatalf("failed before what it had was heard: %v", s.Err.Get())
	}
	s.app.Advance(300 * time.Millisecond)
	if err := s.Err.Get(); err == nil || !strings.Contains(err.Error(), "the disk is broken") {
		t.Fatalf("Err %v", err)
	}
	at := s.CurrentTime.Get()
	if at < 0.9 || at > 1 || s.ended != 0 {
		t.Errorf("stopped at %v, ended %d", at, s.ended)
	}
	mended.Store(true)
	s.Play()
	s.app.Advance(100 * time.Millisecond)
	if s.Err.Get() != nil || s.CurrentTime.Get() < at+0.09 || s.Paused.Get() {
		t.Errorf("after Play: %v at %v", s.Err.Get(), s.CurrentTime.Get())
	}
	smooth(t, "the failure", s.heard(t))
}

func TestDeviceLoss(t *testing.T) {
	s := play(t, audio.Bytes(encoded(t, audio.WAV, mono, sine(3*time.Second, 440))), []audio.PlayerOption{audio.Autoplay(true)})
	card := s.app.Audio()
	card.AddDevice(audio.Device{ID: "headphones", Default: true})
	s.app.Advance(500 * time.Millisecond)
	if d := card.Sounds()[0].Device; d != "headphones" {
		t.Errorf("plays on %q, not on the new default", d)
	}
	card.RemoveDevice("headphones")
	s.app.Advance(100 * time.Millisecond)
	if d := card.Sounds()[0].Device; d != "speakers" || s.Paused.Get() {
		t.Errorf("plays on %q, paused %v", d, s.Paused.Get())
	}
	card.RemoveDevice("speakers")
	s.settle()
	if err := s.Err.Get(); !errors.Is(err, audio.ErrNoDevice) || !s.Paused.Get() || len(s.errs) != 1 {
		t.Errorf("without a device: %v, paused %v", err, s.Paused.Get())
	}
	at := s.CurrentTime.Get()
	if at < 0.6 {
		t.Errorf("stopped at %v", at)
	}
	s.app.ExpectIdle()
	s.Play()
	s.settle()
	if len(s.errs) != 2 || !s.Paused.Get() {
		t.Errorf("Play without a device: %v", s.errs)
	}
	card.AddDevice(audio.Device{ID: "usb"})
	s.Play()
	s.app.Advance(200 * time.Millisecond)
	if s.Err.Get() != nil || s.CurrentTime.Get() < at+0.2 {
		t.Errorf("with a device again: %v at %v (from %v)", s.Err.Get(), s.CurrentTime.Get(), at)
	}
}

func TestOutputDevice(t *testing.T) {
	s := play(t, audio.Bytes(encoded(t, audio.WAV, mono, sine(3*time.Second, 440))), []audio.PlayerOption{audio.Autoplay(true), audio.Name("Music")},
		telatest.WithAudioDevices(audio.Device{ID: "a"}, audio.Device{ID: "b"}))
	s.app.Advance(300 * time.Millisecond)
	s.opts.Set([]audio.PlayerOption{audio.OutputDevice("b"), audio.Name("Music")})
	s.app.Advance(300 * time.Millisecond)
	all := s.app.Audio().Sounds()
	if len(all) != 2 || all[0].Device != "a" || all[1].Device != "b" || all[0].Playing || !all[1].Playing || all[1].Name != "Music" {
		t.Fatalf("%d streams: %+v", len(all), all)
	}
	smooth(t, "the old device", all[0].Samples)
	smooth(t, "the new device", all[1].Samples)
	if now := s.CurrentTime.Get(); now < 0.55 || now > 0.65 {
		t.Errorf("at %v", now)
	}
	s.opts.Set([]audio.PlayerOption{audio.OutputDevice("nothing")})
	s.app.Advance(100 * time.Millisecond)
	if !errors.Is(s.Err.Get(), audio.ErrNoDevice) || !strings.Contains(s.Err.Get().Error(), "nothing") {
		t.Errorf("a device that is not there: %v", s.Err.Get())
	}
}

func TestNoSoundCard(t *testing.T) {
	s := play(t, audio.Bytes(encoded(t, audio.WAV, mono, ramp(4800))), nil, telatest.WithAudioDevices())
	s.Play()
	s.settle()
	if err := s.Err.Get(); !errors.Is(err, audio.ErrNoDevice) || !strings.Contains(err.Error(), "connect") {
		t.Errorf("Err %v", err)
	}
}

// oneFile is a file system whose files all come from the function.
// It is a pointer to be comparable.
type oneFile struct {
	open func() (io.ReadSeeker, error)
}

func (f *oneFile) Open(name string) (fs.File, error) {
	r, err := f.open()
	return &openFile{r}, err
}

type openFile struct{ io.ReadSeeker }

func (*openFile) Close() error               { return nil }
func (*openFile) Stat() (fs.FileInfo, error) { return nil, errors.New("no information") }

func TestFileSystems(t *testing.T) {
	data := encoded(t, audio.WAV, mono, ramp(48000))
	fsys := fstest.MapFS{"a/b.wav": {Data: data}}
	if audio.FS(fsys, "a/b.wav") != audio.FS(fsys, "a/b.wav") {
		t.Error("the same file of a map is another source")
	}
	if audio.Bytes(data) != audio.Bytes(bytes.Clone(data)) || audio.Bytes(data) == audio.Bytes(data[1:]) {
		t.Error("Bytes does not compare the content")
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "b.wav"), data, 0o666); err != nil {
		t.Fatal(err)
	}
	for _, src := range []audio.Source{
		audio.FS(fsys, "a/b.wav"), audio.FS(os.DirFS(dir), "b.wav"), audio.File(filepath.Join(dir, "b.wav")),
	} {
		d, err := audio.Open(src)
		if err != nil {
			t.Fatal(err)
		}
		if d.Duration() != 1 || d.Seek(500*time.Millisecond) != nil {
			t.Errorf("%v: duration %v", src, d.Duration())
		}
		one := make([]float32, 1)
		if n, err := d.Read(one); n != 1 || err != nil || math.Abs(float64(one[0])-0.5) > 1e-6 {
			t.Errorf("%v: %v at the half, %v", src, one[0], err)
		}
		if err := errors.Join(d.Close(), d.Close()); err != nil {
			t.Error(err)
		}
	}
}

// ---- Streams ----

func stream(key string, r func(ctx context.Context) (io.Reader, error)) audio.Source {
	return audio.Stream(key, func(ctx context.Context) (io.ReadCloser, error) {
		x, err := r(ctx)
		if err != nil {
			return nil, err
		}
		if c, ok := x.(io.ReadCloser); ok {
			return c, nil
		}
		return io.NopCloser(x), nil
	})
}

func TestStream(t *testing.T) {
	data := encoded(t, audio.FLAC, mono, sine(time.Second, 440))
	var opened atomic.Int32
	src := stream("a song", func(context.Context) (io.Reader, error) {
		opened.Add(1)
		return bytes.NewReader(data), nil
	})
	if src != stream("a song", nil2) {
		t.Error("the same key is another source")
	}
	src = stream("a song", func(context.Context) (io.Reader, error) { // the last one given counts
		opened.Add(1)
		return bytes.NewReader(data), nil
	})
	s := play(t, src, nil)
	s.settle()
	if opened.Load() != 0 {
		t.Error("it was opened before Play")
	}
	s.Play()
	s.app.Advance(500 * time.Millisecond)
	s.expect(t, "playing", 0.5, false, false, false)
	s.Seek(0.1)
	s.app.Advance(100 * time.Millisecond)
	s.expect(t, "Seek does nothing", 0.6, false, false, false)
	s.app.Advance(500 * time.Millisecond)
	s.expect(t, "ended", 1, true, true, false)
	s.Play()
	s.app.Advance(100 * time.Millisecond)
	s.expect(t, "again", 0.1, false, false, false)
	if opened.Load() != 2 {
		t.Errorf("opened %d times", opened.Load())
	}
}

// station is a Live, which counts its connections. play gives the data of the
// connection n, from 1.
type station struct {
	audio.Source
	opened, closed atomic.Int32
}

func live(play func(ctx context.Context, n int) (io.Reader, error)) *station {
	x := &station{}
	x.Source = audio.Live("station", func(ctx context.Context) (io.ReadCloser, error) {
		r, err := play(ctx, int(x.opened.Add(1)))
		if err != nil {
			return nil, err
		}
		return struct {
			io.Reader
			io.Closer
		}{r, closing(func() { x.closed.Add(1) })}, nil
	})
	return x
}

type closing func()

func (f closing) Close() error { f(); return nil }

func (x *station) expect(t testing.TB, app *telatest.App, when string, opened, closed int32) {
	t.Helper()
	app.WaitFor(when+": the end of the connection", func() bool { return x.closed.Load() >= closed })
	if o, c := x.opened.Load(), x.closed.Load(); o != opened || c != closed {
		t.Errorf("%s: %d connections, %d closed; want %d and %d", when, o, c, opened, closed)
	}
}

// TestLive turns a radio off and on: each time is another connection, from 0,
// and there is none while it is off.
func TestLive(t *testing.T) {
	down := errors.New("503 Service Unavailable")
	radio := live(func(_ context.Context, n int) (io.Reader, error) {
		if n == 3 {
			return nil, down
		}
		return bytes.NewReader(titled(t, fmt.Sprint("Song ", n))), nil // 2 s
	})
	if radio.Source == stream("station", nil2) {
		t.Error("a Stream with the same key is the same source")
	}
	s := play(t, radio.Source, nil)
	s.settle()
	radio.expect(t, s.app, "mounted", 0, 0)
	s.Play()
	s.app.Advance(500 * time.Millisecond)
	s.expect(t, "on", 0.5, false, false, false)
	s.Seek(0.1)
	s.expect(t, "Seek does nothing", 0.5, false, false, false)

	s.Pause()
	s.app.Advance(time.Second)
	radio.expect(t, s.app, "off", 1, 1)
	s.app.ExpectIdle()
	if now := s.CurrentTime.Get(); !s.Paused.Get() || s.Err.Get() != nil || now < 0.5 || now > 0.55 || s.Tags.Get().Title != "Song 1" {
		t.Errorf("off: at %v, paused %v, %q, %v", now, s.Paused.Get(), s.Tags.Get().Title, s.Err.Get())
	}

	s.Play()
	s.app.Advance(300 * time.Millisecond)
	s.expect(t, "on again", 0.3, false, false, false)
	if got := s.Tags.Get().Title; got != "Song 2" {
		t.Errorf("the title is %q", got)
	}
	radio.expect(t, s.app, "on again", 2, 1)
	s.app.Advance(3 * time.Second)
	if s.ended != 1 || !s.Ended.Get() || !s.Paused.Get() {
		t.Errorf("it ended by itself: %d, ended %v, paused %v", s.ended, s.Ended.Get(), s.Paused.Get())
	}
	radio.expect(t, s.app, "it ended by itself", 2, 2)
	if d, at := step(s.heard(t)); d > 0.04 { // the song has one of 0.0392
		t.Errorf("a click: a step of %.3f at sample %d", d, at)
	}

	s.Play()
	s.settle()
	if err := s.Err.Get(); !errors.Is(err, down) || !s.Paused.Get() {
		t.Errorf("down: %v, paused %v", err, s.Paused.Get())
	}
	s.Play()
	s.app.Advance(100 * time.Millisecond)
	s.expect(t, "up", 0.1, false, false, false)
	if err := s.Err.Get(); err != nil {
		t.Errorf("up: %v", err)
	}
	s.show.Set(false)
	radio.expect(t, s.app, "unmounted", 4, 3)
	s.app.ExpectIdle()
}

// TestLiveIsNow turns a radio off and on at once: nothing of the connection
// before is heard after the cut, whatever was buffered of it.
func TestLiveIsNow(t *testing.T) {
	level := func(v float32) []byte {
		s := make([]float32, 48000*4)
		for i := range s {
			s[i] = v
		}
		return encoded(t, audio.WAV, mono, s)
	}
	first, then := level(0.5), level(-0.5)
	radio := live(func(_ context.Context, n int) (io.Reader, error) {
		if n == 1 {
			return bytes.NewReader(first), nil
		}
		return bytes.NewReader(then), nil
	})
	s := play(t, radio.Source, []audio.PlayerOption{audio.Autoplay(true)})
	s.app.Advance(500 * time.Millisecond)
	s.Pause()
	s.Play()
	s.app.Advance(100 * time.Millisecond)
	n := len(s.heard(t))
	s.app.Advance(3 * time.Second)
	for i, v := range s.heard(t)[n:] {
		if math.Abs(float64(v)+0.5) > 1e-4 {
			t.Fatalf("sample %d after the cut is %v", i, v)
		}
	}
	radio.expect(t, s.app, "at once", 2, 1)
	smooth(t, "off and on", s.heard(t))
}

// TestLiveHangsUp turns it off while its open and its reader wait: the context
// is done, the reader closed, and it is not an error.
func TestLiveHangsUp(t *testing.T) {
	tone := encoded(t, audio.WAV, mono, sine(time.Second, 440))
	var pipes [2]*io.PipeReader
	radio := live(func(ctx context.Context, n int) (io.Reader, error) {
		if n == 1 {
			<-ctx.Done()
			return nil, ctx.Err()
		}
		r, w := io.Pipe()
		go w.Write(tone)
		context.AfterFunc(ctx, func() { r.Close() })
		pipes[n-2] = r
		return r, nil
	})
	s := play(t, radio.Source, nil)
	s.Play()
	s.app.WaitFor("the first connection", func() bool { return radio.opened.Load() == 1 })
	s.expect(t, "it opens", 0, false, false, true)
	s.Pause()
	s.app.ExpectIdle()
	s.expect(t, "off", 0, true, false, false)

	for n := range int32(2) {
		s.Play()
		s.app.WaitFor("it plays", func() bool { return !s.Waiting.Get() })
		s.app.Advance(500 * time.Millisecond)
		s.Pause() // its reader waits for more
		radio.expect(t, s.app, "off", n+2, n+1)
		if _, err := pipes[n].Read(make([]byte, 1)); err != io.ErrClosedPipe {
			t.Errorf("the reader of connection %d: %v", n+2, err)
		}
		s.app.ExpectIdle()
	}
	s.settle()
	if err := s.Err.Get(); err != nil || len(s.errs) > 0 {
		t.Errorf("Err %v, %v", err, s.errs)
	}
}

func nil2(context.Context) (io.Reader, error) { return nil, errors.New("not this one") }

// TestSlowStream plays a stream whose data the test gives bit by bit.
func TestSlowStream(t *testing.T) {
	tone := sine(4*time.Second, 440)
	data := encoded(t, audio.WAV, mono, tone)
	const second = 48000 * 3
	r, w := io.Pipe()
	var done atomic.Bool
	src := stream("radio", func(ctx context.Context) (io.Reader, error) {
		context.AfterFunc(ctx, func() { done.Store(true) })
		return r, nil
	})
	s := play(t, src, nil)
	s.Play()
	s.expect(t, "no data", 0, false, false, true)
	s.app.ExpectIdle() // it waits, and costs nothing
	if p := s.app.Pending(); len(p) != 1 || p[0].Kind != telatest.PendingGo {
		t.Errorf("Pending %v", p)
	}
	s.app.Advance(time.Second)

	w.Write(data[:second]) // a bit less than a second, with the header
	s.app.WaitFor("the stream plays", func() bool { return !s.Waiting.Get() })
	if d := s.Duration.Get(); !math.IsInf(d, 1) {
		t.Errorf("Duration %v", d) // it was written to something that cannot seek
	}
	s.app.Advance(2 * time.Second)
	s.settle()
	if now := s.CurrentTime.Get(); !s.Waiting.Get() || s.Paused.Get() || now < 0.9 || now > 1 {
		t.Errorf("without more data: waiting %v at %v", s.Waiting.Get(), now)
	}
	s.app.ExpectIdle()
	w.Write(data[second : 2*second])
	s.app.WaitFor("it plays again", func() bool { return !s.Waiting.Get() })
	s.app.Advance(100 * time.Millisecond)
	smooth(t, "a stream that stops", s.heard(t))

	s.show.Set(false)
	s.app.WaitFor("the context is done", done.Load)
	if _, err := w.Write(data); err == nil {
		t.Error("the reader was not closed")
	}
	s.app.ExpectIdle()
}

func TestStreamFails(t *testing.T) {
	fails := errors.New("503 Service Unavailable")
	s := play(t, stream("down", func(context.Context) (io.Reader, error) { return nil, fails }), []audio.PlayerOption{audio.Autoplay(true)})
	s.settle()
	if err := s.Err.Get(); !errors.Is(err, fails) || !s.Paused.Get() {
		t.Errorf("Err %v, paused %v", err, s.Paused.Get())
	}
}

// TestStreamIgnoresItsContext unmounts a player whose reader waits forever.
func TestStreamIgnoresItsContext(t *testing.T) {
	opening := make(chan struct{})
	var once atomic.Bool
	s := play(t, stream("stuck", func(context.Context) (io.Reader, error) {
		if once.CompareAndSwap(false, true) {
			close(opening)
		}
		r, _ := io.Pipe()
		return r, nil
	}), []audio.PlayerOption{audio.Autoplay(true)})
	<-opening
	s.setSrc.Set(audio.Bytes(encoded(t, audio.WAV, mono, ramp(4800))))
	s.app.Advance(50 * time.Millisecond)
	if s.Err.Get() != nil || s.Duration.Get() != 0.1 {
		t.Errorf("the next source: %v, %v", s.Err.Get(), s.Duration.Get())
	}
}

// song of a chain: silk.opus, which lasts 2 s, with a title.
func titled(t testing.TB, title string) []byte {
	t.Helper()
	data, err := os.ReadFile("../internal/audio/opus/testdata/silk.opus")
	if err != nil {
		t.Fatal(err)
	}
	// The second page has the comments, and nothing else.
	at := bytes.Index(data[4:], []byte("OggS")) + 4
	next := at + 4 + bytes.Index(data[at+4:], []byte("OggS"))
	comments := append([]byte("OpusTags\x00\x00\x00\x00\x01\x00\x00\x00"), byte(len(title)+6), 0, 0, 0)
	comments = append(comments, "TITLE="+title...)
	page := append(slices.Clone(data[at:at+26]), 1, byte(len(comments)))
	page = append(page, comments...)
	copy(page[22:], make([]byte, 4))
	var sum uint32
	for _, b := range page {
		sum ^= uint32(b) << 24
		for range 8 {
			sum = sum<<1 ^ 0x04c11db7&-(sum>>31)
		}
	}
	binary.LittleEndian.PutUint32(page[22:], sum)
	return slices.Concat(data[:at], page, data[next:])
}

// The tags of a chain change when its next song is heard, not before, and come
// back with a seek.
func TestTagsOfAChain(t *testing.T) {
	chain := slices.Concat(titled(t, "One"), titled(t, "Two"))
	radio := stream("radio", func(context.Context) (io.Reader, error) { return bytes.NewReader(chain), nil })
	for _, src := range []audio.Source{audio.Bytes(chain), radio} {
		s := play(t, src, nil)
		expect := func(when, want string) {
			t.Helper()
			s.settle()
			if got := s.Tags.Get().Title; got != want {
				t.Errorf("%v, %s: the title is %q, want %q", src, when, got, want)
			}
		}
		s.Play()
		s.app.Advance(1900 * time.Millisecond)
		expect("at 1.9 s", "One")
		s.app.Advance(300 * time.Millisecond)
		expect("at 2.2 s", "Two")
		if src == radio {
			continue
		}
		if d := s.Duration.Get(); d != 4 {
			t.Errorf("Duration %v, want 4", d)
		}
		s.Seek(1)
		s.app.Advance(100 * time.Millisecond)
		expect("back in the first", "One")
		s.Pause()
		s.Seek(3)
		s.app.Advance(100 * time.Millisecond)
		s.Play()
		s.app.Advance(100 * time.Millisecond)
		expect("in the second", "Two")
	}
}

// The duration is what is left of a file once its damage is reached.
func TestDurationOfADamagedFile(t *testing.T) {
	data, err := os.ReadFile("../internal/audio/mp3/testdata/cbr-44100-crc.mp3") // 0.7 s
	if err != nil {
		t.Fatal(err)
	}
	clear(data[len(data)/2:])
	s := play(t, audio.Bytes(data), nil)
	s.settle()
	if d := s.Duration.Get(); d != 0.7 {
		t.Errorf("Duration %v as the file opens, want 0.7", d)
	}
	s.Play()
	s.app.Advance(100 * time.Millisecond)
	s.settle()
	if d := s.Duration.Get(); d < 0.3 || d > 0.4 {
		t.Errorf("Duration %v of a file with half its data", d)
	}
	s.app.Advance(500 * time.Millisecond)
	s.expect(t, "at the end", s.Duration.Get(), true, true, false)
}
