package audio_test

import (
	"errors"
	"io"
	"os"
	"testing"
	"time"

	"github.com/kuronosu/tela/audio"
	"github.com/kuronosu/tela/internal/video/aac"
	"github.com/kuronosu/tela/internal/video/media"
	"github.com/kuronosu/tela/internal/video/mediafoundation"
)

// withSystem gives the test the decoder of Windows, if it has one.
func withSystem(t *testing.T) {
	aac.SetSystem(mediafoundation.Sound)
	t.Cleanup(func() { aac.SetSystem(nil) })
	c, err := mediafoundation.Sound(aac.Params{Config: []byte{0x11, 0x90}, Object: 2, Rate: 48000, Channels: 2})
	if errors.Is(err, media.ErrUnsupported) {
		t.Skip(err) // an N edition, or a server
	} else if err != nil {
		t.Fatal(err)
	}
	c.Close()
}

// A file of AAC plays, seeks and ends, from a source that seeks and from one that does
// not. The samples are tested in internal/video/mediafoundation.
func TestSystemAAC(t *testing.T) {
	withSystem(t)
	for _, name := range []string{"chirp.m4a", "chirp.aac", "mono.m4a", "surround.m4a", "he.m4a"} {
		path := "../internal/video/aac/testdata/" + name
		s := play(t, audio.File(path), []audio.PlayerOption{audio.Autoplay(true)})
		s.settle()
		if err := s.Err.Get(); err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		s.app.Advance(100 * time.Millisecond)
		s.Seek(0.2)
		s.app.Advance(time.Second)
		if sounds := s.app.Audio().Sounds(); !s.Paused.Get() || len(sounds) != 1 || sounds[0].Peak() < 0.2 {
			t.Errorf("%s: paused %v, %d sounds", name, s.Paused.Get(), len(sounds))
		}
		s.app.ExpectIdle()
	}

	f, err := os.Open("../internal/video/aac/testdata/chirp.aac")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	d, err := audio.NewDecoder(struct{ io.Reader }{f})
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for buf := make([]float32, 2000); ; {
		got, err := d.Read(buf)
		n += got
		if err == io.EOF {
			break
		} else if err != nil {
			t.Fatal(err)
		}
	}
	if n < 30870 { // 0.7 s
		t.Errorf("a stream of %d frames", n)
	}
}
