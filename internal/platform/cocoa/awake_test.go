package cocoa

import (
	"strings"
	"testing"
)

func TestAwakeReason(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"", ""},
		{"Playing a video", "Playing a video"},
		{strings.Repeat("a", 127), strings.Repeat("a", 127)},
		{strings.Repeat("a", 128), strings.Repeat("a", 127)},
		{strings.Repeat("ñ", 200), strings.Repeat("ñ", 127)},
		{strings.Repeat("🎬", 64), strings.Repeat("🎬", 63)},
	} {
		if got := awakeReason(c.in); got != c.want {
			t.Errorf("awakeReason(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}
