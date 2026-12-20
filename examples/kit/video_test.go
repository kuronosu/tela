package main

import (
	"math"
	"testing"
)

func TestGallerySeconds(t *testing.T) {
	for _, c := range []struct {
		s    float64
		want string
	}{{0, "0:00"}, {5, "0:05"}, {65.9, "1:05"}, {math.Inf(1), "0:00"}, {math.NaN(), "0:00"}, {-3, "0:00"}} {
		if got := gallerySeconds(c.s); got != c.want {
			t.Errorf("gallerySeconds(%v) = %q, want %q", c.s, got, c.want)
		}
	}
}
