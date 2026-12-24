package video

import (
	"bytes"
	"context"
	"io"
	"math"
	"net/http"
	"strings"
	"syscall/js"
	"testing"

	"github.com/kuronosu/tela/internal/audio/flac"
	"github.com/kuronosu/tela/internal/audio/pcm"
	"github.com/kuronosu/tela/internal/video/media"
)

// These tests run in a browser, by TestLiveAAC of internal/video/aac, with its
// files.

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

func same(t *testing.T, what string, got, want []float32) {
	t.Helper()
	if len(got) != len(want) {
		t.Errorf("%s: %d samples, want %d", what, len(got), len(want))
		return
	}
	for i := range got {
		if d := math.Abs(float64(got[i] - want[i])); d > 1e-3 {
			t.Errorf("%s: sample %d is %v, want %v", what, i, got[i], want[i])
			return
		}
	}
}

type packetSink struct{ n, ends int }

func (s *packetSink) push(media.Packet) { s.n++ }
func (s *packetSink) end()              { s.ends++ }

// The sound of an H.264 file is ffmpeg's: from the start, after a seek and in a
// stream, whose picture it hands on. Where the browser gives no AudioDecoder it
// is left out, and the reason is told.
func TestBrowserAACSound(t *testing.T) {
	ref, err := flac.NewDecoder(bytes.NewReader(fetch(t, "chirp.flac")))
	if err != nil {
		t.Fatal(err)
	}
	want := append(readAll(t, ref), make([]float32, 2*57330)...) // the video lasts 2 s
	file := fetch(t, "h264-aac.mp4")
	open := func(video sink) *sound {
		dmx, closer, err := openFile(struct {
			io.ReadSeeker
			io.Closer
		}{bytes.NewReader(file), io.NopCloser(nil)})
		if err != nil {
			t.Fatal(err)
		}
		c, err := choose(dmx.Tracks())
		if !js.Global().Get("isSecureContext").Bool() {
			if err == nil || !strings.Contains(c.why+err.Error(), "secure page") {
				t.Errorf("on a page that is not secure: %q, %v", c.why, err)
			}
			return nil
		}
		if err != nil || c.sound == nil {
			t.Fatalf("no sound: %q, %v", c.why, err)
		}
		s, err := newSound(context.Background(), dmx, c.sound, video, nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { s.Close(); closer.Close() })
		if s.Nowhere() || s.Format() != (pcm.Format{Rate: 44100, Channels: 2}) {
			t.Fatalf("%+v", s.Format())
		}
		return s
	}
	s := open(nil)
	if s == nil {
		return
	}
	same(t, "the start", readAll(t, s), want)
	for _, at := range []int64{0, 20000, 30000, 1000} {
		if err := s.SeekFrame(at); err != nil {
			t.Fatal(err)
		}
		same(t, "a seek", readAll(t, s), want[2*at:])
	}
	var pictures packetSink
	same(t, "a stream", readAll(t, open(&pictures)), want)
	if pictures.n != 20 || pictures.ends != 1 {
		t.Errorf("the stream gave %d frames, %d ends", pictures.n, pictures.ends)
	}
}

// A sound that is left out says why: here, that of a VP9 file without
// AudioDecoder.
func TestBrowserAACWhy(t *testing.T) {
	class := js.Global().Get("AudioDecoder")
	js.Global().Set("AudioDecoder", js.Undefined())
	defer js.Global().Set("AudioDecoder", class)
	track := media.Track{ID: 1, Kind: media.KindAudio, Codec: media.AAC, CodecName: "AAC", CodecPrivate: []byte{0x12, 0x10}}
	c, err := choose([]media.Track{{ID: 2, Kind: media.KindVideo, Codec: media.VP9}, track})
	want := "AudioDecoder"
	if !js.Global().Get("isSecureContext").Bool() {
		want = "secure page"
	}
	if err != nil || c.sound != nil || !strings.Contains(c.why, want) {
		t.Errorf("%q, %v", c.why, err)
	}
}
