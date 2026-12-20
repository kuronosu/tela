package av1_test

import (
	"path/filepath"
	"testing"

	"github.com/kuronosu/tela/internal/video/codectest"
	"github.com/kuronosu/tela/internal/video/media"
	_ "github.com/kuronosu/tela/video/av1"
)

// The clips of testdata are 10 frames of ffmpeg's testsrc2, made with
//
//	src="-f lavfi -i testsrc2=size=160x90:rate=10 -frames:v 10"
//	ffmpeg $src -c:v libaom-av1 -cpu-used 8 -b:v 300k -g 5 av1-160x90.ivf    (and av1-160x90.mkv)
//	ffmpeg $src -pix_fmt yuv420p10le -c:v libaom-av1 -cpu-used 8 -b:v 300k av1-10bit-160x90.ivf
//	ffmpeg $src -pix_fmt yuv422p -c:v libaom-av1 -cpu-used 8 -b:v 150k av1-422-160x90.ivf
//	ffmpeg $src -pix_fmt yuv444p -c:v libaom-av1 -cpu-used 8 -b:v 120k -g 5 av1-444-160x90.ivf
//	ffmpeg $src -pix_fmt gray -c:v libaom-av1 -cpu-used 8 -b:v 300k av1-mono-160x90.ivf
//	ffmpeg -f lavfi -i testsrc2=size=64x48:rate=10 -frames:v 10 -vf crop=33:35:0:0:exact=1 -c:v libaom-av1 -cpu-used 8 -b:v 200k av1-odd-33x35.ivf
//
// and md5 is that of ffmpeg's own decode of the file:
//
//	ffmpeg -i f -f rawvideo -pix_fmt PF - | md5sum
//
// with PF the pixel format that the clip's name says (yuv420p when it says none,
// gray for mono).
var clips = []struct {
	file, md5 string
	w, h      int
	chroma    media.Chroma
	depth     int
}{
	{"av1-160x90.ivf", "207d660745d386acc5c385047dba9c9b", 160, 90, media.Chroma420, 8},
	{"av1-160x90.mkv", "207d660745d386acc5c385047dba9c9b", 160, 90, media.Chroma420, 8},
	{"av1-10bit-160x90.ivf", "d6143799c66857227d8893ca9bd4ccd0", 160, 90, media.Chroma420, 10},
	{"av1-422-160x90.ivf", "4df41ca30afcb7d1975dbeda1eeb11fc", 160, 90, media.Chroma422, 8},
	{"av1-444-160x90.ivf", "685bc26b4c02d9c868407d2467683264", 160, 90, media.Chroma444, 8},
	{"av1-mono-160x90.ivf", "7a335fd536f2ed04ec797dd55c495856", 160, 90, media.ChromaMono, 8},
	{"av1-odd-33x35.ivf", "660c2fab4cec41adf4ffb98ad5d79dae", 33, 35, media.Chroma420, 8},
}

func TestClips(t *testing.T) {
	for _, c := range clips {
		t.Run(c.file, func(t *testing.T) {
			r := codectest.Clip(t, media.AV1, filepath.Join("testdata", c.file))
			if r.MD5 != c.md5 || r.Frames != 10 {
				t.Errorf("%d frames with md5 %s, want 10 with %s", r.Frames, r.MD5, c.md5)
			}
			f := r.First
			if f.Width != c.w || f.Height != c.h || f.Chroma != c.chroma || f.BitDepth != c.depth {
				t.Errorf("first frame: %+v", f)
			}
		})
	}
}

func TestResetAndClose(t *testing.T) {
	codectest.ResetAndClose(t, media.AV1, filepath.Join("testdata", clips[0].file))
}

func TestBadData(t *testing.T) {
	codectest.BadData(t, media.AV1, filepath.Join("testdata", clips[0].file))
}
