package telatest

import (
	"math"
	"runtime"
	"time"

	"github.com/kuronosu/tela/internal/audio/device"
	"github.com/kuronosu/tela/internal/audio/pcm"
	"github.com/kuronosu/tela/internal/audio/system"
)

// Sound (ADR-339): each app has its own fake speaker and microphone, whose
// time is the app's clock. The goroutines of package audio (the decoder, what
// moves the stream) are waited for at every step of it, so what is heard does
// not depend on their speed.
//
// Package audio is not imported: the tests of an app without sound would build
// its decoders, and need their modules.

const (
	// soundKept is how much of each sound the test can look at.
	soundKept = 30 * time.Second
	// soundWait is how far a wait moves the clock at each try while a sound
	// plays: to its end, or to the line of the lyrics that the test expects.
	soundWait = 100 * time.Millisecond
)

// audioState is where the app plays and captures.
type audioState struct {
	fake *device.Fake
	sys  *system.System
}

func newAudioState(cfg config) *audioState {
	s := &audioState{fake: device.NewFake()}
	s.sys = system.NewTest(s.fake)
	s.fake.Keep(soundKept)
	s.fake.Processed(func() { s.wait(cfg.timeout) })
	if cfg.audioDevices != nil {
		old, _ := s.fake.Devices()
		for _, d := range old {
			s.fake.RemoveDevice(d.ID)
		}
		for _, d := range *cfg.audioDevices {
			s.fake.AddDevice(withFormat(d))
		}
	}
	return s
}

// withFormat completes a device of the test's.
func withFormat(d AudioDevice) AudioDevice {
	if d.Name == "" {
		d.Name = d.ID
	}
	if d.Format.Rate == 0 {
		d.Format.Rate = 48000
	}
	if d.Format.Channels == 0 {
		d.Format.Channels = 2
		if d.Input {
			d.Format.Channels = 1
		}
	}
	return d
}

// wait waits until the goroutines of the sounds have nothing to do, and
// reports whether they got there.
func (s *audioState) wait(limit time.Duration) bool {
	var since time.Time
	for round := 0; s.sys.Busy(); round++ {
		switch {
		case round < 200:
			runtime.Gosched()
			continue
		case since.IsZero():
			since = time.Now()
		case time.Since(since) > limit:
			return false
		}
		time.Sleep(20 * time.Microsecond)
	}
	return true
}

// end closes what still plays, when the app ends.
func (s *audioState) end() {
	s.sys.End()
	s.wait(time.Second)
	s.fake.Close()
}

func (s *audioState) pending() []Pending {
	var out []Pending
	for _, m := range s.sys.Members() {
		kind := PendingSound
		if v, ok := m.(interface{ Video() bool }); ok && v.Video() {
			kind = PendingVideo
		}
		switch state, what := m.State(); state {
		case system.Running:
			out = append(out, Pending{Kind: kind, What: what + ", playing"})
		case system.Ending:
			out = append(out, Pending{Kind: kind, What: what + ", fading out"})
		case system.Waiting:
			out = append(out, Pending{Kind: PendingGo, What: what + ", waiting for its data"})
		}
	}
	return out
}

// has reports whether a sound is in one of the states.
func (s *audioState) has(states ...system.State) bool {
	for _, m := range s.sys.Members() {
		got, _ := m.State()
		for _, st := range states {
			if got == st {
				return true
			}
		}
	}
	return false
}

// soundPlaying reports whether the clock brings something to a sound, and
// soundEnding whether it has only a fade to play, which settling runs as it
// runs an animation to its end.
func (a *App) soundPlaying() bool { return a.sh.audio.has(system.Running, system.Ending) }
func (a *App) soundEnding() bool  { return a.sh.audio.has(system.Ending) }

// soundStep limits a step of the clock while something plays, so that what it
// tells the app (its time, its end) arrives when it happens.
func (a *App) soundStep(d time.Duration) time.Duration {
	if a.soundPlaying() {
		return min(d, a.backend.FrameInterval())
	}
	return d
}

// passTime moves the app's clock, and the sounds with it.
func (a *App) passTime(d time.Duration) {
	a.backend.Advance(d)
	a.sh.audio.fake.Advance(d)
}

// syncSound waits for the goroutines of the sounds.
func (a *App) syncSound() {
	a.tb.Helper()
	if !a.sh.audio.wait(a.cfg.timeout) {
		a.fatalf("a sound was still being opened or decoded after %v of real time: the file system of its audio.Source does not answer. "+
			"Give audio.Stream what may wait for long: a test does not wait for it", a.cfg.timeout)
	}
}

// refreshSound makes the players tell their exact time, at the end of an
// Advance.
func (a *App) refreshSound() {
	if !a.soundPlaying() {
		return
	}
	for _, m := range a.sh.audio.sys.Members() {
		m.Refresh()
	}
	a.backend.Wake()
	a.deliver()
}

type (
	// AudioDevice is audio.Device, a speaker or a microphone.
	AudioDevice = device.Info
	// AudioFormat is audio.Format, the rate and the channels of samples.
	AudioFormat = pcm.Format
)

// Audio is the sound card of an app under test ([App.Audio]): what its
// speakers play, what its microphone hears, and the devices there are.
type Audio struct{ a *App }

// Audio returns the app's sound card. It is the app's own: parallel tests do
// not hear each other, and nothing is heard outside.
//
//	app.Click(telatest.ByRole("button", "Play"))
//	app.Advance(2 * time.Second)
//	if s := app.Audio().Sounds(); len(s) != 1 || !s[0].Playing {
//	    t.Error("the song does not play")
//	}
func (a *App) Audio() *Audio { return &Audio{a} }

// Sound is what an app played through one stream: that of an audio.Player, or
// an audio.Output.
type Sound struct {
	// Name is its name in the system's volume mixer: audio.Name's, or the title
	// of the recording or of the app.
	Name string
	// Device is the ID of the device it plays on.
	Device string
	// Format is the format of Samples.
	Format AudioFormat
	// Playing is whether its stream runs. A player's is stopped while it is
	// paused, and after its end.
	Playing bool
	// Samples is what the speaker played, interleaved, the silence of the
	// moments in which there was nothing to play included: the last 30
	// seconds of it. The time in which the stream was stopped is not there.
	Samples []float32
}

// Duration is how long Samples lasts.
func (s Sound) Duration() time.Duration {
	return s.Format.Duration(int64(len(s.Samples) / s.Format.Channels))
}

// Peak is the highest level of Samples, 0 for silence and 1 for full scale.
func (s Sound) Peak() float64 {
	var p float64
	for _, v := range s.Samples {
		p = max(p, math.Abs(float64(v)))
	}
	return p
}

// Sounds returns what the app played, a [Sound] for each stream in the order
// they were opened, closed ones included. A player opens one when it is first
// played, and another for each source. It does not move the clock, as other
// queries may: Samples is what was heard up to now.
func (s *Audio) Sounds() []Sound {
	s.a.tb.Helper()
	s.a.syncSound()
	var out []Sound
	for _, st := range s.a.sh.audio.fake.Opened() {
		if !st.Input() {
			out = append(out, Sound{Name: st.Config().Name, Device: st.Device(), Format: st.Format(), Playing: st.Running(), Samples: st.Heard()})
		}
	}
	return out
}

// Speak makes the microphone hear samples, interleaved in the format of the
// stream that the app captures (that of the microphone, 48 kHz mono, unless
// the app asks for another), and moves the clock for as long as they last. It
// waits until the app captures. Without it the microphone hears silence.
//
//	app.Click(telatest.ByRole("button", "Record"))
//	app.Audio().Speak(voice)
//	app.Click(telatest.ByRole("button", "Stop"))
func (s *Audio) Speak(samples []float32) {
	s.a.tb.Helper()
	var in *device.FakeStream
	s.a.waitFor(func() (bool, string) {
		for _, st := range s.a.sh.audio.fake.Streams() {
			if st.Input() && st.Running() {
				in = st
				return true, ""
			}
		}
		return false, "Audio.Speak: the app does not capture: no audio.Record is under way and no audio.Input is started"
	})
	in.Feed(samples)
	f := in.Format()
	d := f.Duration(int64(len(samples) / f.Channels))
	// What the microphone hears last reaches the app a latency later.
	s.a.advance(d + in.Latency())
}

// Devices returns the devices of the computer, as audio.Devices does: at first
// a speaker ("speakers") and a microphone ("microphone"), or those of
// [WithAudioDevices].
func (s *Audio) Devices() []AudioDevice {
	d, _ := s.a.sh.audio.fake.Devices()
	return d
}

// AddDevice plugs a device in. Its ID is what matters: a zero Format is 48 kHz,
// stereo for a speaker and mono for a microphone. One with Default, and the
// first of its kind, becomes the default.
func (s *Audio) AddDevice(d AudioDevice) {
	s.a.tb.Helper()
	s.change(func() { s.a.sh.audio.fake.AddDevice(withFormat(d)) })
}

// RemoveDevice unplugs a device. What plays on it goes on in the default one;
// without any, it stops with audio.ErrNoDevice.
func (s *Audio) RemoveDevice(id string) {
	s.a.tb.Helper()
	s.mustHave(id)
	s.change(func() { s.a.sh.audio.fake.RemoveDevice(id) })
}

// SetDefaultDevice makes a device the default one, as the user does in the
// system's settings. What plays on the default device moves to it.
func (s *Audio) SetDefaultDevice(id string) {
	s.a.tb.Helper()
	s.mustHave(id)
	s.change(func() { s.a.sh.audio.fake.SetDefault(id) })
}

// DenyMicrophone makes the system refuse the microphone to the app
// (audio.ErrPermission) when it opens it, or not any more.
func (s *Audio) DenyMicrophone(deny bool) { s.a.sh.audio.fake.Deny(deny) }

func (s *Audio) mustHave(id string) {
	s.a.tb.Helper()
	var ids []string
	for _, d := range s.Devices() {
		if d.ID == id {
			return
		}
		ids = append(ids, d.ID)
	}
	s.a.tb.Fatalf("telatest: there is no audio device %q; there are %q", id, ids)
}

func (s *Audio) change(f func()) {
	s.a.tb.Helper()
	s.a.mustRun()
	f()
	s.a.settleAfter()
}

// WithAudioDevices mounts the app in a computer with these audio devices
// instead of a speaker and a microphone: with none, one without sound. See
// [Audio.AddDevice] for their fields.
func WithAudioDevices(devices ...AudioDevice) Option {
	return func(c *config) { c.audioDevices = &devices }
}
