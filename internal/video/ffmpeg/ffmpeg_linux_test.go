//go:build !android

package ffmpeg

import (
	"errors"
	"testing"

	"github.com/kuronosu/tela/internal/video/aac"
	"github.com/kuronosu/tela/internal/video/aac/aactest"
	"github.com/kuronosu/tela/internal/video/media"
	"github.com/kuronosu/tela/internal/video/nal"
	"github.com/kuronosu/tela/internal/video/sysdec"
	"github.com/kuronosu/tela/internal/video/sysdec/sysdectest"
)

// need skips a test that needs the ffmpeg that is installed, if it has no such decoder.
func need(t *testing.T, codecs ...media.Codec) {
	t.Helper()
	for _, c := range codecs {
		if _, _, err := decoder(c); errors.Is(err, media.ErrUnsupported) {
			t.Skip(err)
		} else if err != nil {
			t.Fatal(err)
		}
	}
}

func TestVideo(t *testing.T) {
	need(t, media.H264, media.HEVC, media.VP8, media.VP9, media.AV1)
	t.Parallel()
	sysdectest.Damages = 6 // each one starts processes
	sysdectest.Run(t, Video(), "../sysdec/testdata", func(sysdectest.Clip, error) string { return "" })
}

func TestSound(t *testing.T) {
	need(t, media.AAC)
	t.Parallel()
	aac.SetSystem(Sound)
	t.Cleanup(func() { aac.SetSystem(nil) })
	aactest.Run(t, "../aac/testdata")
}

// clip is a decoder of a clip of the shared tests, and its packets with their times.
func clip(t testing.TB, file string) (*video, []packet) {
	t.Helper()
	track, all := sysdectest.Read(t, "../sysdec/testdata/"+file)
	params, err := nal.Parse(track)
	if err != nil {
		t.Fatal(err)
	}
	c, err := openVideo(sysdec.Stream{Params: params, Codec: track.Codec, Box: track.CodecPrivate})
	if err != nil {
		t.Fatal(err)
	}
	var ps []packet
	for _, p := range all {
		ps = append(ps, packet{1<<40 + int64(p.PTS/100), p.Data})
	}
	return c.(*video), ps
}

type packet struct {
	at   int64
	data []byte
}
