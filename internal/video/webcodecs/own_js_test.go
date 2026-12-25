//go:build telacodecs

package webcodecs

import (
	"bytes"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/video/media"
)

// The browser's decoders give the frames of Tela's, sample by sample: with a
// Reset between, as a seek and a loop do.
func TestSameFrames(t *testing.T) {
	for _, name := range []string{"vp8.webm", "vp9.webm", "av1.mp4", "av1.ivf"} {
		t.Run(name, func(t *testing.T) {
			track, packets := fetch(t, name)
			media.SetPlatform(nil)
			own, err := media.DecoderFor(track)
			media.SetPlatform(browser{})
			if err != nil {
				t.Fatal(err)
			}
			want := shots(t, own, packets)
			d, err := browser{}.New(track)
			if err != nil {
				t.Fatal(err)
			}
			defer d.Close()
			for range 2 {
				got := shots(t, d, packets)
				if len(got) != len(want) || len(got) == 0 {
					t.Fatalf("%d frames, want %d", len(got), len(want))
				}
				for i, g := range got {
					w := want[i]
					if g.Width != w.Width || g.Height != w.Height || g.Chroma != w.Chroma || g.BitDepth != w.BitDepth || g.FullRange != w.FullRange {
						t.Errorf("frame %d: %+v, want %+v", i, g.Frame, w.Frame)
					}
					if late := w.PTS - g.PTS; late < 0 || late >= time.Microsecond {
						t.Errorf("frame %d at %v, want %v", i, g.PTS, w.PTS)
					}
					if !bytes.Equal(g.samples, w.samples) {
						t.Errorf("frame %d has other samples", i)
					}
				}
				d.Reset()
			}
			if n := len(d.(*decoder).free); n == 0 || n > spare {
				t.Errorf("%d buffers kept", n)
			}
		})
	}
}

// Tela's decoder takes over from a browser's that fails.
func TestFallback(t *testing.T) {
	track, packets := fetch(t, "vp9.webm")
	breaking(t, "EncodingError", 1, 1)
	d, err := media.DecoderFor(track)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	ramp(t, shots(t, d, packets), 0, 20)
}

// Without WebCodecs Tela's decoders play what they know.
func TestNoWebCodecs(t *testing.T) {
	noWebCodecs(t)
	track, packets := fetch(t, "vp9.webm")
	d, err := media.DecoderFor(track)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	ramp(t, shots(t, d, packets), 0, 20)
}
