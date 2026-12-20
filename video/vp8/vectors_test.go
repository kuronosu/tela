package vp8_test

import (
	"fmt"
	"testing"

	"github.com/kuronosu/tela/internal/video/codectest"
	"github.com/kuronosu/tela/internal/video/media"
)

// vectors are the test vectors of libvpx for VP8 (the "comprehensive" set
// of the WebM project), with the md5 of each frame. They are not vendored:
// they are read from the user's cache, and the test skips and says how to
// fetch them when they are not there.
func vectors() (files []string) {
	for i := 1; i <= 18; i++ {
		files = append(files, fmt.Sprintf("vp80-00-comprehensive-%03d.ivf", i))
	}
	return files
}

func TestVectors(t *testing.T) {
	files := vectors()
	dir := codectest.Vectors(t, "vp8-vectors", "https://storage.googleapis.com/downloads.webmproject.org/test_data/libvpx", files)
	for _, f := range files {
		t.Run(f, func(t *testing.T) { codectest.CheckVector(t, media.VP8, dir, f) })
	}
}
