package webaudio

import (
	"slices"
	"testing"

	"github.com/kuronosu/tela/internal/audio/pcm"
)

func TestSpread(t *testing.T) {
	for ch := 1; ch <= pcm.MaxChannels; ch++ {
		samples := make([]float32, 2*ch) // two frames: 1 2 3..., 10 20 30...
		for c := range ch {
			samples[c], samples[ch+c] = float32(c+1), float32(10*(c+1))
		}
		dst := slices.Repeat([]float32{99}, 2*places(ch))
		spread(dst, samples, ch)
		want := map[int][]float32{
			1: {1}, 2: {1, 2}, 4: {1, 2, 3, 4}, 6: {1, 2, 3, 4, 5, 6},
			3: {1, 2, 3, 0, 0, 0},
			5: {1, 2, 3, 0, 4, 5},
			7: {1, 2, 3, 4, 5*half + 6, 5*half + 7},
			8: {1, 2, 3, 4, 5 + 7, 6 + 8},
		}[ch]
		for c, w := range want {
			if a, b := dst[2*c], dst[2*c+1]; a < w-1e-5 || a > w+1e-5 || b < 10*w-1e-4 || b > 10*w+1e-4 {
				t.Errorf("%d channels: the speaker %d gets %v and %v, not %v and %v", ch, c, a, b, w, 10*w)
			}
		}
	}
}
