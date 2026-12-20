package codecs

import (
	"testing"

	"github.com/kuronosu/tela/internal/video/media"
)

func TestRegistered(t *testing.T) {
	for _, c := range []media.Codec{media.VP8, media.VP9, media.AV1} {
		d, err := media.DecoderFor(media.Track{Codec: c, Kind: media.KindVideo})
		if err != nil {
			t.Errorf("%v: %v", c, err)
			continue
		}
		d.Close()
	}
	if _, err := media.DecoderFor(media.Track{Codec: media.Opus}); err == nil {
		t.Error("an audio codec has a video decoder")
	}
}
