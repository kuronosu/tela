//go:build !android

package audio_test

import (
	"errors"
	"testing"
	"time"

	"github.com/kuronosu/tela/audio"
	"github.com/kuronosu/tela/internal/video/aac"
	"github.com/kuronosu/tela/internal/video/ffmpeg"
	"github.com/kuronosu/tela/internal/video/media"
)

// A file of AAC plays, seeks and ends, with the ffmpeg that is installed, if there is one.
// The samples are tested in internal/video/ffmpeg.
func TestSystemAAC(t *testing.T) {
	c, err := ffmpeg.Sound(aac.Params{Config: []byte{0x11, 0x90}, Object: 2, Rate: 48000, Channels: 2, CoreRate: 48000})
	if errors.Is(err, media.ErrUnsupported) {
		t.Skip(err)
	} else if err != nil {
		t.Fatal(err)
	}
	c.Close()
	aac.SetSystem(ffmpeg.Sound)
	defer aac.SetSystem(nil)
	for _, name := range []string{"chirp.m4a", "chirp.aac", "mono.m4a", "surround.m4a", "he.m4a"} {
		s := play(t, audio.File("../internal/video/aac/testdata/"+name), []audio.PlayerOption{audio.Autoplay(true)})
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
}
