//go:build !ios

package videotoolbox

import (
	"errors"
	"os"
	"testing"

	"github.com/kuronosu/tela/internal/video/aac"
	"github.com/kuronosu/tela/internal/video/aac/aactest"
	"github.com/kuronosu/tela/internal/video/audiotoolbox"
	"github.com/kuronosu/tela/internal/video/media"
	"github.com/kuronosu/tela/internal/video/sysdec/sysdectest"
)

// The frameworks have the functions and the constants, but for those that an older macOS
// lacks, of which it says what this Mac has. It decodes nothing.
func TestLoad(t *testing.T) {
	if err := load(); err != nil {
		t.Fatal(err)
	}
	registers, err := mac{}.register()
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("it registers decoders: %v, it tells what its hardware decodes: %v", registers, hardwareSupported != nil)
	for c := range kinds {
		t.Logf("hardware for %v: %v", c, mac{}.hardware(c))
	}
}

// TestLiveDecoders decodes the clips of all the codecs with the decoders of this
// Mac, and compares them with what ffmpeg's make of them. It shows and plays nothing.
//
// macOS has no decoder of VP8, and a Mac may have none of VP9 or AV1: the clips of a codec
// for which it says just that, and that has no hardware here, are not tested.
//
//	TELA_LIVE=1 CGO_ENABLED=0 go test -count=1 -v -run LiveDecoders ./internal/video/videotoolbox
func TestLiveDecoders(t *testing.T) {
	if os.Getenv("TELA_LIVE") != "1" {
		t.Skip("set TELA_LIVE=1 to decode with VideoToolbox and AudioToolbox")
	}
	t.Run("video", func(t *testing.T) {
		sysdectest.Run(t, Video(), "../sysdec/testdata", func(c sysdectest.Clip, err error) string {
			switch c.Codec {
			case media.VP8:
				if errors.Is(err, noVP8()) {
					return err.Error()
				}
			case media.VP9, media.AV1:
				if errors.Is(err, none(c.Codec)) {
					return err.Error()
				}
			}
			return ""
		})
	})
	t.Run("sound", func(t *testing.T) {
		aac.SetSystem(audiotoolbox.Sound)
		defer aac.SetSystem(nil)
		// Its HE-AAC is only in the packets, where macOS does not look for it
		// (docs/LIMITATIONS.md). It is read as a file that says it.
		aactest.Run(t, "../aac/testdata", "he.m4a")
	})
}
