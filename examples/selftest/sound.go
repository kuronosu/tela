package main

import (
	"bytes"
	"embed"
	"errors"
	"io"
	"io/fs"
	"math"
	"runtime"
	"slices"
	"sync"
	"time"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/audio"
	. "github.com/kuronosu/tela/h"
)

// The files are 2 s of a tone of 440 Hz at 0.25, mono, made with ffmpeg 9.1:
//
//	ffmpeg -f lavfi -i "aevalsrc=0.25*sin(2*PI*440*t):s=RATE:d=2" FILE
//
// tone.flac at 22050 Hz (-compression_level 12), tone.mp3 at 44100 (libmp3lame,
// 48 kbit/s), tone.m4a (aac, 48 kbit/s) and tone.opus (libopus, 32 kbit/s) at
// 48000.
//
//go:embed testdata/sound
var soundFiles embed.FS

func soundFile(name string) func() []byte {
	return func() []byte {
		data, err := fs.ReadFile(soundFiles, "testdata/sound/"+name)
		if err != nil {
			panic(err)
		}
		return data
	}
}

// wav is a WAV file of these samples.
func wav(f audio.Format, samples []float32) []byte {
	var b bytes.Buffer
	e, err := audio.NewEncoder(&b, audio.WAV, f)
	if err == nil {
		err = errors.Join(e.Write(samples), e.Close())
	}
	if err != nil {
		panic(err)
	}
	return b.Bytes()
}

// tone is a WAV of so many seconds of the same tone, in stereo.
func tone(seconds float64) []byte {
	const rate = 44100
	s := make([]float32, 2*int(seconds*rate))
	for i := range s {
		s[i] = float32(0.25 * math.Sin(2*math.Pi*440*float64(i/2)/rate))
	}
	return wav(audio.Format{Rate: rate, Channels: 2}, s)
}

// silent is the volume of the checks that need no ear.
var silent = audio.InitialVolume(0)

// mustSound ends the check for an error of package audio, as skipped when the
// system has no device or decoder for it, or the user said no.
func (t *T) mustSound(err error) {
	switch {
	case err == nil:
	case errors.Is(err, audio.ErrNoDevice), errors.Is(err, audio.ErrUnsupported), errors.Is(err, audio.ErrPermission):
		t.skipf("%v", err)
	default:
		t.fatalf("%v", err)
	}
}

// player mounts a player of a file.
func (t *T) player(data []byte, opts ...audio.PlayerOption) (p *audio.Player) {
	t.show(tela.C(func() tela.Node {
		p = audio.UsePlayer(audio.Bytes(data), opts...)
		return Div(Class("p-4"), Text("Sound"))
	}))
	return p
}

// play plays and waits until every player is heard.
func (t *T) play(players ...*audio.Player) {
	for _, p := range players {
		p.Play()
	}
	waits := func(p *audio.Player) bool { return p.Err.Latest() == nil && p.Time() < 100*time.Millisecond }
	for end := time.Now().Add(8 * time.Second); slices.ContainsFunc(players, waits); time.Sleep(5 * time.Millisecond) {
		if !time.Now().After(end) {
			continue
		}
		if runtime.GOOS == "js" {
			t.skipf("a page sounds only after a click or a key in it")
		}
		t.fatalf("the sound does not begin in 8 s")
	}
	for _, p := range players {
		t.mustSound(p.Err.Latest())
	}
}

// holds waits until the time of a paused player comes to rest, sees that it
// stays there, and returns it.
func (t *T) holds(now func() time.Duration) time.Duration {
	at := now()
	t.wait("the time comes to rest", func() bool {
		was := at
		time.Sleep(50 * time.Millisecond)
		at = now()
		return at == was
	})
	time.Sleep(200 * time.Millisecond) // time has to pass to see that nothing moves
	equal(t, "the time, paused", now(), at)
	return at
}

// level is the amplitude of the tone of 440 Hz in the first channel.
func level(s []float32, f audio.Format) float64 {
	n := len(s) / f.Channels
	var re, im float64
	for i := range n {
		sin, cos := math.Sincos(2 * math.Pi * 440 * float64(i) / float64(f.Rate))
		re, im = re+cos*float64(s[i*f.Channels]), im+sin*float64(s[i*f.Channels])
	}
	return 2 * math.Hypot(re, im) / float64(n)
}

// decodes reads a whole file and looks at its format, its length and its tone.
func decodes(data func() []byte, rate, channels int) func(*T) {
	return func(t *T) {
		d, err := audio.NewDecoder(bytes.NewReader(data()))
		t.mustSound(err)
		defer d.Close()
		f := d.Format()
		equal(t, "the format", f, audio.Format{Rate: rate, Channels: channels})
		var all []float32
		buf := make([]float32, 1024*f.Channels)
		for {
			n, err := d.Read(buf)
			all = append(all, buf[:n*f.Channels]...)
			if err == io.EOF {
				break
			}
			t.mustSound(err)
		}
		frames := len(all) / f.Channels
		if s := float64(frames) / float64(f.Rate); s < 1.9 || s > 2.1 {
			t.fatalf("%.2f s of samples, want 2", s)
		}
		// The second in the middle, away from what an encoder adds at the ends.
		if l := level(all[f.Rate/2*f.Channels:f.Rate*3/2*f.Channels], f); l < 0.22 || l > 0.28 {
			t.errorf("the tone has a level of %.3f, want 0.25", l)
		}
	}
}

// sounds plays a file for half a second.
func sounds(data func() []byte) func(*T) {
	return func(t *T) {
		p := t.player(data(), silent)
		t.play(p)
		t.wait("half a second of it", func() bool { return p.Time() >= 500*time.Millisecond })
		if d := p.Duration.Latest(); d < 1.9 || d > 2.1 {
			t.errorf("it lasts %.2f s, want 2", d)
		}
		equal(t, "paused", p.Paused.Latest(), false)
	}
}

// formatChecks decodes and plays a file of each format.
func formatChecks() (out []check) {
	for _, f := range []struct {
		name           string
		data           func() []byte
		rate, channels int
	}{
		{"WAV", func() []byte { return tone(2) }, 44100, 2},
		{"FLAC", soundFile("tone.flac"), 22050, 1},
		{"MP3", soundFile("tone.mp3"), 44100, 1},
		{"AAC", soundFile("tone.m4a"), 48000, 1},
		{"Opus", soundFile("tone.opus"), 48000, 1},
	} {
		out = append(out,
			check{name: f.name + " decodes", run: decodes(f.data, f.rate, f.channels)},
			check{name: f.name + " plays", run: sounds(f.data)})
	}
	return out
}

// asks reports whether the system asks the user before an app records or sees,
// which may stay unanswered.
func asks() bool { return phone() || runtime.GOOS == "darwin" || runtime.GOOS == "js" }

// microphone opens the microphone, which asks for the permission.
func (t *T) microphone(process func([]float32)) *audio.Input {
	type opened struct {
		in  *audio.Input
		err error
	}
	answer := make(chan opened, 1)
	go func() {
		in, err := audio.OpenInput(audio.StreamOptions{}, process)
		answer <- opened{in, err}
	}()
	select {
	case o := <-answer:
		t.mustSound(o.err)
		return o.in
	case <-time.After(15 * time.Second):
		go func() {
			if o := <-answer; o.err == nil {
				o.in.Close()
			}
		}()
		if asks() {
			t.skipf("nobody answered the question for the microphone")
		}
		t.fatalf("the microphone does not open in 15 s")
		return nil
	}
}

var playerChecks = []check{
	{name: "the position keeps time", run: func(t *T) {
		p := t.player(tone(3), silent)
		t.play(p)
		from, start := p.Time(), time.Now()
		t.wait("1.5 s pass", func() bool { return time.Since(start) >= 1500*time.Millisecond })
		went, passed := p.Time()-from, time.Since(start)
		drift := (went - passed).Round(time.Millisecond)
		t.notef("%v of sound in %v: %v of drift", went.Round(time.Millisecond), passed.Round(time.Millisecond), drift)
		if drift.Abs() > 100*time.Millisecond {
			t.errorf("the position does not keep the pace of the clock")
		}
	}},
	{name: "seek", run: func(t *T) {
		p := t.player(tone(3), silent)
		t.play(p)
		between := func(a, b time.Duration) func() bool {
			return func() bool { return p.Time() > a && p.Time() < b }
		}
		p.Seek(2)
		t.wait("it plays on from 2 s", between(2100*time.Millisecond, 2600*time.Millisecond))
		p.Seek(0.5)
		t.wait("and back from 0.5 s", between(600*time.Millisecond, 1100*time.Millisecond))
		p.Pause()
		p.Seek(1.5)
		t.wait("paused, it goes to 1.5 s", between(1490*time.Millisecond, 1510*time.Millisecond))
	}},
	{name: "pause and go on", run: func(t *T) {
		p := t.player(tone(3), silent)
		t.play(p)
		p.Pause()
		at := t.holds(p.Time)
		equal(t, "paused", p.Paused.Latest(), true)
		p.Play()
		t.wait("it goes on", func() bool { return p.Time() > at+200*time.Millisecond })
		if now := p.Time(); now > at+time.Second {
			t.errorf("paused at %v, it is at %v", at, now)
		}
	}},
	{name: "a loop starts over", run: func(t *T) {
		p := t.player(tone(0.5), silent, audio.Loop(true))
		t.play(p)
		last, turns := p.Time(), 0
		t.wait("it starts over twice", func() bool {
			now := p.Time()
			if now < last-200*time.Millisecond {
				turns++
			}
			last = now
			return turns == 2
		})
		equal(t, "ended", p.Ended.Latest(), false)
		equal(t, "paused", p.Paused.Latest(), false)
	}},
	{name: "the end is told", run: func(t *T) {
		ended := make(chan struct{}, 1)
		p := t.player(tone(0.5), silent, audio.OnEnded(func() {
			select {
			case ended <- struct{}{}:
			default:
			}
		}))
		t.play(p)
		select {
		case <-ended:
		case <-time.After(5 * time.Second):
			t.fatalf("OnEnded was not called in 5 s, at %v", p.Time())
		}
		equal(t, "ended", p.Ended.Latest(), true)
		equal(t, "paused", p.Paused.Latest(), true)
		if d := p.Time() - 500*time.Millisecond; d.Abs() > 50*time.Millisecond {
			t.errorf("it ends at %v, want 500ms", p.Time())
		}
	}},
	{name: "two players at once", run: func(t *T) {
		one, two := tone(2), tone(3)
		var a, b *audio.Player
		t.show(tela.C(func() tela.Node {
			a = audio.UsePlayer(audio.Bytes(one), silent)
			b = audio.UsePlayer(audio.Bytes(two), silent)
			return Div(Class("p-4"), Text("Two sounds"))
		}))
		t.play(a, b)
		t.wait("both go on", func() bool { return a.Time() > 600*time.Millisecond && b.Time() > 600*time.Millisecond })
		equal(t, "the first is paused", a.Paused.Latest(), false)
		equal(t, "the second is paused", b.Paused.Latest(), false)
	}},
	{name: "the microphone records", limit: 30 * time.Second, run: func(t *T) {
		var mu sync.Mutex
		var began, since, last time.Time
		var samples int
		var peak float32
		in := t.microphone(func(s []float32) {
			mu.Lock()
			defer mu.Unlock()
			now := time.Now()
			for _, v := range s {
				peak = max(peak, v, -v)
			}
			// The first blocks may come all at once: they are not counted.
			switch {
			case began.IsZero():
				began = now
			case since.IsZero():
				if now.Sub(began) > 300*time.Millisecond {
					since, last = now, now
				}
			default:
				samples, last = samples+len(s), now
			}
		})
		defer in.Close()
		f := in.Format()
		t.mustSound(in.Start())
		t.wait("a second of samples", func() bool {
			mu.Lock()
			defer mu.Unlock()
			return last.Sub(since) >= time.Second
		})
		mu.Lock()
		defer mu.Unlock()
		rate := float64(samples/f.Channels) / last.Sub(since).Seconds()
		t.notef("%.0f frames a second of %d Hz and %d channels, the loudest sample %.4f", rate, f.Rate, f.Channels, peak)
		if r := rate / float64(f.Rate); r < 0.9 || r > 1.1 {
			t.errorf("the samples do not come at the rate of the input")
		}
	}},
	{name: "you hear a tone", hand: true, run: func(t *T) {
		p := t.player(tone(1), audio.InitialVolume(0.5))
		t.play(p)
		t.wait("it ends", p.Ended.Latest)
		if !t.ask("Did you hear a tone of a second, and then silence?") {
			t.errorf("no tone, or it did not stop")
		}
	}},
	{name: "you hear yourself", hand: true, run: func(t *T) {
		var mu sync.Mutex
		var heard []float32
		in := t.microphone(func(s []float32) {
			mu.Lock()
			defer mu.Unlock()
			heard = append(heard, s...)
		})
		defer in.Close()
		f := in.Format()
		t.show(Div(Class("p-4 text-2xl"), Text("Say something: 3 seconds are recorded.")))
		t.mustSound(in.Start())
		t.wait("3 seconds of it", func() bool {
			mu.Lock()
			defer mu.Unlock()
			return len(heard) >= 3*f.Rate*f.Channels
		})
		t.mustSound(in.Stop())
		mu.Lock()
		data := wav(f, heard)
		mu.Unlock()
		p := t.player(data)
		t.play(p)
		t.wait("it ends", p.Ended.Latest)
		if !t.ask("Did you hear what you said?") {
			t.errorf("the recording is not heard")
		}
	}},
}

// soundChecks are of files, players and the microphone.
var soundChecks = slices.Concat(formatChecks(), playerChecks)
