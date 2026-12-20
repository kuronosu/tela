package vp9_test

import (
	"testing"

	"github.com/kuronosu/tela/internal/video/codectest"
	"github.com/kuronosu/tela/internal/video/media"
)

// vectors are test vectors of libvpx for VP9 (test/test_vectors.cc), with the
// md5 of each frame: sizes down to 8x8 and odd ones, 1080p, 8 tiles of 4x4,
// reference scaling (largescaling, the resize ones, the stream of 3 spatial layers),
// intra-only frames, a frame shown twice, big superframes, and 4:2:2, 4:4:0,
// 4:4:4, 10 and 12 bits. They are not vendored: they are read from the user's
// cache, and the test skips and says how to fetch them when they are not there.
var vectors = []string{
	"vp90-2-00-quantizer-00.webm",
	"vp90-2-00-quantizer-63.webm",
	"vp90-2-02-size-08x08.webm",
	"vp90-2-02-size-66x66.webm",
	"vp90-2-02-size-130x132.webm",
	"vp90-2-02-size-lf-1920x1080.webm",
	"vp90-2-03-deltaq.webm",
	"vp90-2-05-resize.ivf",
	"vp90-2-08-tile-4x4.webm",
	"vp90-2-09-lf_deltas.webm",
	"vp90-2-10-show-existing-frame.webm",
	"vp90-2-11-size-351x287.webm",
	"vp90-2-13-largescaling.webm",
	"vp90-2-14-resize-fp-tiles-1-16.webm",
	"vp90-2-16-intra-only.webm",
	"vp90-2-18-resize.ivf",
	"vp90-2-20-big_superframe-01.webm",
	"vp90-2-22-svc_1280x720_3.ivf",
	"vp91-2-04-yuv422.webm",
	"vp91-2-04-yuv440.webm",
	"vp91-2-04-yuv444.webm",
	"vp92-2-20-10bit-yuv420.webm",
	"vp92-2-20-12bit-yuv420.webm",
	"vp93-2-20-12bit-yuv444.webm",
}

func TestVectors(t *testing.T) {
	dir := codectest.Vectors(t, "vp9-vectors", "https://storage.googleapis.com/downloads.webmproject.org/test_data/libvpx", vectors)
	for _, f := range vectors {
		t.Run(f, func(t *testing.T) {
			if testing.Short() && f == "vp90-2-02-size-lf-1920x1080.webm" {
				t.Skip("1080p")
			}
			codectest.CheckVector(t, media.VP9, dir, f)
		})
	}
}
