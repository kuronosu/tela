package pcm

import (
	"math"
	"testing"
	"time"
)

func TestDuration(t *testing.T) {
	f := Format{Rate: 48000, Channels: 2}
	for _, c := range []struct {
		frames int64
		want   time.Duration
	}{
		{0, 0},
		{1, 20833},
		{48000*3600 + 24000, time.Hour + time.Second/2},
		{48000 * (math.MaxInt64/1_000_000_000 - 1), (math.MaxInt64/1_000_000_000 - 1) * time.Second},
		// What a damaged file says that it has, which overflowed.
		{1 << 60, math.MaxInt64},
		{math.MaxInt64, math.MaxInt64},
	} {
		if got := f.Duration(c.frames); got != c.want {
			t.Errorf("Duration(%d) is %v, want %v", c.frames, got, c.want)
		}
	}
	if got := f.Frames(time.Hour + time.Second/2); got != 48000*3600+24000 {
		t.Errorf("Frames is %d", got)
	}
}
