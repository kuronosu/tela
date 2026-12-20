package vp8_test

import (
	"errors"
	"path/filepath"
	"testing"

	"github.com/kuronosu/tela/internal/video/codectest"
	"github.com/kuronosu/tela/internal/video/media"
	_ "github.com/kuronosu/tela/video/vp8"
)

// The clips of testdata are 10 frames of ffmpeg's testsrc2, made with
//
//	ffmpeg -f lavfi -i testsrc2=size=160x90:rate=10 -frames:v 10 -c:v libvpx -b:v 300k -g 5 -auto-alt-ref 0 vp8-160x90.ivf
//	ffmpeg -f lavfi -i testsrc2=size=64x48:rate=10 -frames:v 10 -vf crop=33:35:0:0:exact=1 -c:v libvpx -b:v 200k vp8-odd-33x35.ivf
//	ffmpeg -f lavfi -i testsrc2=size=160x90:rate=10 -frames:v 10 -c:v libvpx -b:v 300k -auto-alt-ref 1 -lag-in-frames 8 vp8-altref-160x90.ivf
//
// and md5 is that of ffmpeg's own decode of the file:
//
//	ffmpeg -i f -f rawvideo -pix_fmt yuv420p - | md5sum
var clips = []struct {
	file, md5 string
	w, h      int
}{
	{"vp8-160x90.ivf", "7f011287b5f90ad06cb740dc61c5ebea", 160, 90},
	{"vp8-altref-160x90.ivf", "4f7f8223707e9f46fc33f34742d62e1d", 160, 90},
	{"vp8-odd-33x35.ivf", "8ad6952acb1dbf6080b91f58ea967dc2", 33, 35},
}

func TestClips(t *testing.T) {
	for _, c := range clips {
		t.Run(c.file, func(t *testing.T) {
			r := codectest.Clip(t, media.VP8, filepath.Join("testdata", c.file))
			if r.MD5 != c.md5 || r.Frames != 10 {
				t.Errorf("%d frames with md5 %s, want 10 with %s", r.Frames, r.MD5, c.md5)
			}
			f := r.First
			if f.Width != c.w || f.Height != c.h || f.Chroma != media.Chroma420 || f.BitDepth != 8 ||
				f.Matrix != media.MatrixBT601 || f.FullRange {
				t.Errorf("first frame: %+v", f)
			}
		})
	}
}

func TestResetAndClose(t *testing.T) {
	codectest.ResetAndClose(t, media.VP8, filepath.Join("testdata", clips[0].file))
}

func TestBadData(t *testing.T) {
	codectest.BadData(t, media.VP8, filepath.Join("testdata", clips[0].file))
}

func TestWrongTrack(t *testing.T) {
	d, err := media.DecoderFor(media.Track{Codec: media.VP9})
	if !errors.Is(err, media.ErrUnsupported) || d != nil {
		t.Errorf("VP9 without its import: %v", err)
	}
}
