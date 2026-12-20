package av1_test

import (
	"testing"

	"github.com/kuronosu/tela/internal/video/codectest"
	"github.com/kuronosu/tela/internal/video/media"
)

// vectors are test vectors of libaom (test/test_vectors.cc), with the md5 of
// each frame: the extreme quantizers in 8 and 10 bits, sizes from 16x16 to
// 226x226, intra only, frame size changes with scaled references (the .mkv
// ones, which carry the sequence header in their CodecPrivate), the update of
// the CDFs, motion vectors, scalable streams of 2 spatial and 2 temporal
// layers, film grain in 8 and 10 bits and monochrome. They are not vendored:
// they are read from the user's cache, and the test skips and says how to
// fetch them when they are not there.
var vectors = []string{
	"av1-1-b8-00-quantizer-00.ivf",
	"av1-1-b8-00-quantizer-63.ivf",
	"av1-1-b10-00-quantizer-00.ivf",
	"av1-1-b10-00-quantizer-63.ivf",
	"av1-1-b8-01-size-16x16.ivf",
	"av1-1-b8-01-size-16x32.ivf",
	"av1-1-b8-01-size-34x34.ivf",
	"av1-1-b8-01-size-66x66.ivf",
	"av1-1-b8-01-size-196x196.ivf",
	"av1-1-b8-01-size-226x226.ivf",
	"av1-1-b8-02-allintra.ivf",
	"av1-1-b8-03-sizeup.mkv",
	"av1-1-b8-03-sizedown.mkv",
	"av1-1-b8-04-cdfupdate.ivf",
	"av1-1-b8-05-mv.ivf",
	"av1-1-b8-06-mfmv.ivf",
	"av1-1-b8-22-svc-L1T2.ivf",
	"av1-1-b8-22-svc-L2T1.ivf",
	"av1-1-b8-22-svc-L2T2.ivf",
	"av1-1-b8-23-film_grain-50.ivf",
	"av1-1-b10-23-film_grain-50.ivf",
	"av1-1-b8-24-monochrome.ivf",
	"av1-1-b10-24-monochrome.ivf",
}

func TestVectors(t *testing.T) {
	dir := codectest.Vectors(t, "av1-vectors", "https://storage.googleapis.com/aom-test-data", vectors)
	for _, f := range vectors {
		t.Run(f, func(t *testing.T) { codectest.CheckVector(t, media.AV1, dir, f) })
	}
}
