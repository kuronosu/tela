//go:build !telacodecs

package webcodecs

import (
	"errors"
	"strings"
	"testing"

	"github.com/kuronosu/tela/internal/video/media"
)

// Without Tela's decoders another of the browser's, in software, takes over from
// one that fails, from the next key frame on.
func TestSoftware(t *testing.T) {
	track, packets := fetch(t, "vp9.webm")
	made := breaking(t, "EncodingError", 1, 1)
	d, err := media.DecoderFor(track)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if _, err := d.Decode(packets[0]); err == nil {
		_, err = d.Flush() // the failure may come later
		if !errors.Is(err, media.ErrLost) {
			t.Errorf("the failure: %v, want ErrLost", err)
		}
	} else if !errors.Is(err, media.ErrLost) {
		t.Errorf("the failure: %v, want ErrLost", err)
	}
	d.Reset()
	ramp(t, shots(t, d, packets), 0, 20) // as the player does, from the key frame before
	if n := made(); n != 2 || !d.(*decoder).soft {
		t.Errorf("%d decoders, in software %v", n, d.(*decoder).soft)
	}
}

// Without WebCodecs and Tela's decoders a video of Tela's codecs says why, and how
// to build the program with them, though the app imports them.
func TestNoWebCodecs(t *testing.T) {
	why := noWebCodecs(t)
	track, _ := fetch(t, "vp9.webm")
	_, made := media.DecoderFor(track)
	for _, err := range []error{media.Check(track), made} {
		if !errors.Is(err, media.ErrUnsupported) || !strings.Contains(err.Error(), why) ||
			!strings.Contains(err.Error(), "tela build -web -codecs") || strings.Contains(err.Error(), "import") {
			t.Errorf("VP9: %v", err)
		}
	}
}
