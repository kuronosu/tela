package audio_test

import (
	"bytes"
	"errors"
	"io"
	"math"
	"net/http"
	"strings"
	"syscall/js"
	"testing"
	"time"

	"github.com/kuronosu/tela/audio"
)

// These tests run in a browser, by TestLiveAAC of internal/video/aac, with its
// files: on a secure page and on another.

func fetch(t *testing.T, name string) []byte {
	t.Helper()
	r, err := http.Get(js.Global().Get("location").Get("origin").String() + "/" + name)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Body.Close()
	b, err := io.ReadAll(r.Body)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func decoded(t *testing.T, r io.Reader) (*audio.Decoder, []float32) {
	t.Helper()
	d, err := audio.NewDecoder(r)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	return d, rest(t, d)
}

func rest(t *testing.T, d *audio.Decoder) (all []float32) {
	t.Helper()
	buf := make([]float32, 777*d.Format().Channels)
	for {
		n, err := d.Read(buf)
		all = append(all, buf[:n*d.Format().Channels]...)
		if err == io.EOF {
			return all
		}
		if err != nil {
			t.Fatal(err)
		}
	}
}

// same fails unless the samples are those of want: as many, at the same level
// and place. Those of the two decoders differ in their rounding, and want was
// rounded to 16 bits.
func same(t *testing.T, what string, got, want []float32) {
	t.Helper()
	if len(got) != len(want) {
		t.Errorf("%s: %d samples, want %d", what, len(got), len(want))
		return
	}
	worst, at := 0.0, 0
	for i := range got {
		if d := math.Abs(float64(got[i] - want[i])); d > worst {
			worst, at = d, i
		}
	}
	if worst > 1e-3 {
		t.Errorf("%s: sample %d is %v, want %v", what, at, got[at], want[at])
	}
	t.Logf("%s: %d samples, at most %.6f off", what, len(got), worst)
}

// without takes classes from the browser for a test.
func without(t *testing.T, names ...string) {
	for _, n := range names {
		class := js.Global().Get(n)
		js.Global().Set(n, js.Undefined())
		t.Cleanup(func() { js.Global().Set(n, class) })
	}
}

// The browser's samples are ffmpeg's, from the start and after a seek, with the
// AudioDecoder and, where there is none, with decodeAudioData.
func TestBrowserAACSamples(t *testing.T) {
	const delay = 1024 // of ffmpeg's encoder, which an .aac does not tell
	_, want := decoded(t, bytes.NewReader(fetch(t, "chirp.flac")))
	check := func(t *testing.T) {
		for _, name := range []string{"chirp.m4a", "chirp.aac"} {
			d, got := decoded(t, bytes.NewReader(fetch(t, name)))
			if f := d.Format(); f.Rate != 44100 || f.Channels != 2 {
				t.Fatalf("%s: %+v", name, f)
			}
			all, start := got, 0
			if name == "chirp.aac" {
				if len(got) != 32*delay*2 {
					t.Fatalf("%s: %d samples", name, len(got))
				}
				start = delay
				got = got[2*delay:][:len(want)]
			}
			same(t, name, got, want)
			if s := d.Duration(); math.Abs(s-float64(len(all)/2)/44100) > 1e-6 {
				t.Errorf("%s: %v s", name, s)
			}
			for _, at := range []time.Duration{300 * time.Millisecond, 0, 650 * time.Millisecond, 21 * time.Millisecond} {
				if err := d.Seek(at); err != nil {
					t.Fatal(err)
				}
				from := max(int(d.Format().Frames(at)), start)
				got := rest(t, d)
				same(t, name+" from "+at.String(), got[len(got)-len(all)+from*2:], all[from*2:])
			}
			if err := d.Seek(time.Hour); err != nil || len(rest(t, d)) != 0 {
				t.Errorf("%s: past the end: %v", name, err)
			}
		}
	}
	t.Run("the browser's way", check)
	t.Run("without AudioDecoder", func(t *testing.T) {
		without(t, "AudioDecoder")
		check(t)
	})
}

// A network radio plays packet by packet, or says why it does not.
func TestBrowserAACStream(t *testing.T) {
	_, want := decoded(t, bytes.NewReader(fetch(t, "chirp.flac")))
	for _, name := range []string{"chirp.m4a", "chirp.aac"} {
		r := struct{ io.Reader }{bytes.NewReader(fetch(t, name))}
		if !js.Global().Get("isSecureContext").Bool() {
			if _, err := audio.NewDecoder(r); !errors.Is(err, audio.ErrUnsupported) || !strings.Contains(err.Error(), "https") {
				t.Errorf("%s: %v", name, err)
			}
			continue
		}
		d, got := decoded(t, r)
		if name == "chirp.m4a" { // whose index is at its end
			same(t, name, got, want)
			if s := d.Duration(); math.Abs(s-float64(len(want)/2)/44100) > 1e-6 || d.Seek(0) != audio.ErrNotSeekable {
				t.Errorf("%s: a stream of %v s", name, s)
			}
			continue
		}
		same(t, name, got[2048:][:len(want)], want)
		if !math.IsInf(d.Duration(), 1) || d.Seek(0) != audio.ErrNotSeekable {
			t.Errorf("%s: a stream of %v s", name, d.Duration())
		}
	}
}

func TestBrowserAACErrors(t *testing.T) {
	file := fetch(t, "chirp.aac")
	fails := func(what string, data []byte, words ...string) {
		t.Helper()
		_, err := audio.NewDecoder(bytes.NewReader(data))
		if !errors.Is(err, audio.ErrUnsupported) {
			t.Errorf("%s: %v", what, err)
			return
		}
		for _, w := range words {
			if !strings.Contains(err.Error(), w) {
				t.Errorf("%s: %v; want %q", what, err, w)
			}
		}
		t.Log(what, ": ", err)
	}
	without(t, "AudioDecoder")
	js.Global().Set("AudioDecoder", js.Global().Call("eval", "(class { static isConfigSupported() { return Promise.resolve({supported: false}) } })"))
	_, err := audio.NewDecoder(struct{ io.Reader }{bytes.NewReader(file)})
	if !errors.Is(err, audio.ErrUnsupported) || !strings.Contains(err.Error(), "this browser does not decode AAC") {
		t.Errorf("a stream in a browser without AAC: %v", err)
	}
	js.Global().Set("AudioDecoder", js.Undefined())
	fails("13 minutes", bytes.Repeat(file, 1050), "12 minutes", "256 MB")
	without(t, "OfflineAudioContext")
	fails("no decoder", file, "this browser")
}

// A damaged packet is a moment of silence, not the end, with the AudioDecoder.
func TestBrowserAACDamaged(t *testing.T) {
	file := fetch(t, "chirp.aac")
	_, want := decoded(t, bytes.NewReader(file))
	pos := 0
	for range 10 {
		pos += int(file[pos+3]&3)<<11 | int(file[pos+4])<<3 | int(file[pos+5]>>5)
	}
	for i := range 100 {
		file[pos+7+i] = 0xff
	}
	d, got := decoded(t, bytes.NewReader(file))
	if !js.Global().Get("isSecureContext").Bool() { // decodeAudioData stops there
		if len(got) != 2*10*1024 || d.Duration() != 10*1024/44100.0 {
			t.Errorf("%d samples, %v s", len(got), d.Duration())
		}
		return
	}
	if len(got) != len(want) {
		t.Errorf("%d samples, want %d", len(got), len(want))
	}
	end := 2 * 1024 * 28
	same(t, "after the damage", got[end:end+4096], want[end:end+4096])
}

// A player plays it: in time, with a seek, a pause and a loop.
func TestBrowserAACPlayer(t *testing.T) {
	_, want := decoded(t, bytes.NewReader(fetch(t, "chirp.flac")))
	s := play(t, audio.Bytes(fetch(t, "chirp.m4a")), []audio.PlayerOption{audio.Loop(true)})
	if err := s.Err.Get(); err != nil || math.Abs(s.Duration.Get()-0.7) > 1e-6 {
		t.Fatalf("%v s, %v", s.Duration.Get(), err)
	}
	s.Play()
	s.app.Advance(500 * time.Millisecond)
	s.Pause()
	s.app.Advance(100 * time.Millisecond)
	s.app.ExpectIdle()
	if at := s.Time(); at < 450*time.Millisecond || at > 510*time.Millisecond {
		t.Errorf("paused at %v", at)
	}
	heard := s.app.Audio().Sounds()[0].Samples
	n := 2 * 44100 * 2 / 5
	from := 0
	for from < len(heard) && heard[from] == 0 {
		from++
	}
	t.Logf("heard from sample %d", from)
	k := 2 * 44100 / 10 // after the fade
	best, off := math.Inf(1), 0
	for o := -200; o <= 200; o += 2 {
		if from&^1+o < 0 {
			continue
		}
		sum := 0.0
		for i := k; i < n; i += 97 {
			sum += math.Abs(float64(heard[from&^1+o+i] - want[i]))
		}
		if sum < best {
			best, off = sum, o
		}
	}
	if mean := best / float64((n-k)/97); mean > 1e-3 {
		t.Errorf("the speaker played another sound: %.4f off, at an offset of %d", mean, off)
	}
	s.Seek(0.65)
	s.Play()
	s.app.Advance(200 * time.Millisecond)
	if at := s.Time(); at < 100*time.Millisecond || at > 200*time.Millisecond {
		t.Errorf("at %v after the loop", at)
	}
	s.Pause()
	s.app.Advance(100 * time.Millisecond)
	s.app.ExpectIdle()
}
