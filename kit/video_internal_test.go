package kit

import (
	"testing"

	"github.com/kuronosu/tela/i18n"
)

func TestVideoSpokenTime(t *testing.T) {
	for _, c := range []struct {
		s    float64
		want string
	}{{0, "0 seconds"}, {1, "1 second"}, {65, "1 minute 5 seconds"}, {180, "3 minutes"}, {3723, "1 hour 2 minutes 3 seconds"}, {-4, "0 seconds"}} {
		if got := spokenTime(i18n.For("en"), c.s); got != c.want {
			t.Errorf("spokenTime(%g) = %q, want %q", c.s, got, c.want)
		}
	}
	l := VideoLabels{}.orDefault(i18n.For("en"))
	if got := l.Position(65, 180); got != "1 minute 5 seconds of 3 minutes" {
		t.Errorf("Position = %q", got)
	}
	if got := l.Position(65, 0); got != "1 minute 5 seconds" {
		t.Errorf("Position of an unknown length = %q", got)
	}
}

func TestVideoClock(t *testing.T) {
	for _, c := range []struct {
		e, total float64
		want     string
	}{
		{0, 15, "0:00 / 0:15"}, {65.9, 180, "1:05 / 3:00"}, {59.99, 61, "0:59 / 1:01"},
		{125, 3600, "0:02:05 / 1:00:00"}, {3725, 7322, "1:02:05 / 2:02:02"}, {5, 0, "0:05"}, {3700, 0, "1:01:40"},
	} {
		if got := videoClock(c.e, c.total); got != c.want {
			t.Errorf("videoClock(%g, %g) = %q, want %q", c.e, c.total, got, c.want)
		}
	}
}
