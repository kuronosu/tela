//go:build darwin && !ios

package videotoolbox

import (
	"testing"

	"github.com/kuronosu/tela/internal/video/media"
)

// The system decodes a clip with B-frames, twice, with a Reset between.
func TestSystem(t *testing.T) {
	track, ps := clip(t)
	d, err := platform{toolbox{}}.New(track)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	want := shown(ps)
	for range 2 {
		frames := decodeAll(t, d, ps)
		if len(frames) != len(want) {
			t.Fatalf("%d frames, want %d", len(frames), len(want))
		}
		for i, f := range frames {
			if f.PTS != want[i] || f.Width != 64 || f.Height != 48 || f.Chroma != media.Chroma420 || f.BitDepth != 8 || len(f.Planes[1]) != 32*24 {
				t.Errorf("frame %d: %v, %dx%d, %d bits, planes of %d and %d bytes", i, f.PTS, f.Width, f.Height, f.BitDepth, len(f.Planes[0]), len(f.Planes[1]))
			}
			f.Release()
		}
		if _, err := d.Decode(ps[0]); err != nil {
			t.Fatal(err)
		}
		d.Reset()
	}
}
