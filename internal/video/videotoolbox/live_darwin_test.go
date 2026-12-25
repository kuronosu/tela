//go:build !ios

package videotoolbox

import (
	"os"
	"testing"

	"github.com/kuronosu/tela/internal/video/aac"
	"github.com/kuronosu/tela/internal/video/aac/aactest"
	"github.com/kuronosu/tela/internal/video/audiotoolbox"
	"github.com/kuronosu/tela/internal/video/sysdec/sysdectest"
)

// The frameworks have the functions and the constants. It decodes nothing.
func TestLoad(t *testing.T) {
	if err := load(); err != nil {
		t.Fatal(err)
	}
}

// TestLiveDecoders decodes the clips of H.264, H.265 and AAC with the decoders of this
// Mac, and compares them with what ffmpeg's make of them. It shows and plays nothing.
//
//	TELA_LIVE=1 CGO_ENABLED=0 go test -count=1 -v -run LiveDecoders ./internal/video/videotoolbox
func TestLiveDecoders(t *testing.T) {
	if os.Getenv("TELA_LIVE") != "1" {
		t.Skip("set TELA_LIVE=1 to decode with VideoToolbox and AudioToolbox")
	}
	t.Run("video", func(t *testing.T) {
		sysdectest.Run(t, Video(), "../sysdec/testdata", func(sysdectest.Clip, error) string { return "" })
	})
	t.Run("sound", func(t *testing.T) {
		aac.SetSystem(audiotoolbox.Sound)
		defer aac.SetSystem(nil)
		// Its HE-AAC is only in the packets, where macOS does not look for it
		// (docs/LIMITATIONS.md). It is read as a file that says it.
		aactest.Run(t, "../aac/testdata", "he.m4a")
	})
}
