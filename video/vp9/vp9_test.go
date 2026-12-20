package vp9_test

import (
	"path/filepath"
	"testing"

	"github.com/kuronosu/tela/internal/video/codectest"
	"github.com/kuronosu/tela/internal/video/media"
	_ "github.com/kuronosu/tela/video/vp9"
)

// The clips of testdata are 10 frames of ffmpeg's testsrc2, made with
//
//	src="-f lavfi -i testsrc2=size=160x90:rate=10 -frames:v 10"
//	ffmpeg $src -c:v libvpx-vp9 -b:v 300k -g 5 vp9-160x90.ivf
//	ffmpeg $src -c:v libvpx-vp9 -b:v 300k -auto-alt-ref 1 -lag-in-frames 8 vp9-altref-160x90.ivf
//	ffmpeg $src -pix_fmt yuv420p10le -c:v libvpx-vp9 -profile:v 2 -b:v 300k vp9-10bit-160x90.ivf
//	ffmpeg $src -pix_fmt yuv422p -c:v libvpx-vp9 -profile:v 1 -b:v 200k vp9-422-160x90.ivf
//	ffmpeg $src -pix_fmt yuv440p -c:v libvpx-vp9 -profile:v 1 -b:v 200k vp9-440-160x90.ivf
//	ffmpeg $src -pix_fmt yuv444p -c:v libvpx-vp9 -profile:v 1 -b:v 300k vp9-444-160x90.ivf
//	ffmpeg -f lavfi -i testsrc2=size=64x48:rate=10 -frames:v 10 -vf crop=33:35:0:0:exact=1 -c:v libvpx-vp9 -b:v 200k vp9-odd-33x35.ivf
//
// and md5 is that of ffmpeg's own decode of the file:
//
//	ffmpeg -i f -f rawvideo -pix_fmt PF - | md5sum
//
// with PF the pixel format that the clip's name says (yuv420p when it says none).
var clips = []struct {
	file, md5 string
	w, h      int
	chroma    media.Chroma
	depth     int
}{
	{"vp9-160x90.ivf", "15c1be54147cf3b2a6a2525bf418598d", 160, 90, media.Chroma420, 8},
	{"vp9-altref-160x90.ivf", "99e0edcda70f21cafdc380d8bf10c66f", 160, 90, media.Chroma420, 8},
	{"vp9-10bit-160x90.ivf", "d9cdc11f1edb5de3f9ac7b9676a88248", 160, 90, media.Chroma420, 10},
	{"vp9-422-160x90.ivf", "52b8a3553b40a9a0db01155bdaeca27b", 160, 90, media.Chroma422, 8},
	{"vp9-440-160x90.ivf", "af1e496c8d6d27af77c8221abfc57568", 160, 90, media.Chroma440, 8},
	{"vp9-444-160x90.ivf", "893ce41091e74f5a5d57a0c9d4fbb620", 160, 90, media.Chroma444, 8},
	{"vp9-odd-33x35.ivf", "6efb91ac26330134336ce04087fcc454", 33, 35, media.Chroma420, 8},
}

func TestClips(t *testing.T) {
	for _, c := range clips {
		t.Run(c.file, func(t *testing.T) {
			r := codectest.Clip(t, media.VP9, filepath.Join("testdata", c.file))
			if r.MD5 != c.md5 || r.Frames != 10 {
				t.Errorf("%d frames with md5 %s, want 10 with %s", r.Frames, r.MD5, c.md5)
			}
			f := r.First
			if f.Width != c.w || f.Height != c.h || f.Chroma != c.chroma || f.BitDepth != c.depth || f.FullRange {
				t.Errorf("first frame: %+v", f)
			}
		})
	}
}

func TestResetAndClose(t *testing.T) {
	codectest.ResetAndClose(t, media.VP9, filepath.Join("testdata", clips[0].file))
}

func TestBadData(t *testing.T) {
	codectest.BadData(t, media.VP9, filepath.Join("testdata", clips[0].file))
}
