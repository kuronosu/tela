package codecs

import (
	"crypto/md5"
	"encoding/hex"
	"path/filepath"
	"testing"

	"github.com/kuronosu/tela/internal/video/codectest"
	"github.com/kuronosu/tela/internal/video/media"
	"github.com/kuronosu/tela/internal/video/sysdec/sysdectest"
)

// The decoders of Tela make the same of the clips of the systems' decoders as those have
// to, so that one takes over from another with nothing to see.
func TestClips(t *testing.T) {
	for _, c := range sysdectest.Clips {
		if !media.Registered(c.Codec) {
			continue
		}
		t.Run(c.File, func(t *testing.T) {
			track, ps := sysdectest.Read(t, filepath.Join("../../internal/video/sysdec/testdata", c.File))
			d, err := media.DecoderFor(track)
			if err != nil {
				t.Fatal(err)
			}
			defer d.Close()
			h, n := md5.New(), 0
			codectest.Decode(t, d, ps, func(f media.Frame) {
				if n == 0 && (f.Matrix != c.Matrix || f.FullRange != c.FullRange || f.BitDepth != c.Depth) {
					t.Errorf("matrix %d, full range %v, %d bits", f.Matrix, f.FullRange, f.BitDepth)
				}
				codectest.Write(h, f)
				n++
			})
			if got := hex.EncodeToString(h.Sum(nil)); got != c.MD5 || n != c.Frames {
				t.Errorf("%d frames with md5 %s, want %d with %s", n, got, c.Frames, c.MD5)
			}
		})
	}
}
