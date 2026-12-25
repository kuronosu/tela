package phone

import (
	"testing"

	"github.com/kuronosu/tela/internal/camera/device"
)

func TestBest(t *testing.T) {
	to := func(high ...float64) (r []Rate) {
		for _, h := range high {
			r = append(r, Rate{1, h})
		}
		return r
	}
	// As a phone lists them, in no useful order.
	all := []Format{
		{640, 480, to(30), false},   // 0
		{640, 480, to(60), true},    // 1
		{1280, 720, to(240), true},  // 2
		{1280, 720, to(60), false},  // 3
		{1280, 720, to(60), true},   // 4
		{1920, 1080, to(30), true},  // 5
		{4032, 3024, to(30), true},  // 6
		{720, 1280, nil, true},      // 7: it says no rates
		{1920, 1080, to(120), true}, // 8
	}
	for _, c := range []struct {
		what string
		cfg  device.Config
		best int
		rate float64
	}{
		{"what an app asks for by default", device.Config{Width: 1280, Height: 720, Rate: 30}, 4, 30},
		{"nothing", device.Config{}, 4, 30},
		{"the same on its side", device.Config{Width: 720, Height: 1280, Rate: 30}, 4, 30},
		{"a rate that few have", device.Config{Width: 1280, Height: 720, Rate: 120}, 2, 120},
		{"a rate that none has", device.Config{Width: 1920, Height: 1080, Rate: 240}, 8, 120},
		{"a rate below the lowest", device.Config{Width: 640, Height: 480, Rate: 0.5}, 0, 1},
		{"a size between two", device.Config{Width: 800, Height: 600, Rate: 30}, 0, 30},
		{"the largest there is", device.Config{Width: 9999, Height: 9999, Rate: 30}, 6, 30},
	} {
		if best, rate := Best(all, c.cfg); best != c.best || rate != c.rate {
			t.Errorf("%s: format %d at %v, want %d at %v", c.what, best, rate, c.best, c.rate)
		}
	}
	if best, _ := Best(nil, device.Config{}); best != -1 {
		t.Errorf("of none, %d", best)
	}
}

func TestBestRate(t *testing.T) {
	all := []Rate{{15, 15}, {30, 30}, {7, 30}, {15, 30}, {60, 60}}
	for wish, want := range map[float64]int{30: 2, 60: 4, 120: 4, 10: 0, 24: 2} {
		if got := BestRate(all, wish); got != want {
			t.Errorf("at %v, %v, want %v", wish, all[got], all[want])
		}
	}
	if BestRate(nil, 30) != -1 {
		t.Error("a range of none")
	}
}

// A phone's back sensor is at 90 degrees and the front one at 270, in nearly all.
func TestQuarters(t *testing.T) {
	for _, c := range []struct {
		sensor int
		side   device.Side
		want   [4]int // by the turn of the screen
	}{
		{90, device.Back, [4]int{1, 0, 3, 2}},
		{270, device.Front, [4]int{3, 0, 1, 2}},
		{0, device.AnySide, [4]int{0, 3, 2, 1}},
	} {
		for screen, want := range c.want {
			if got := Quarters(c.sensor, screen, c.side); got != want {
				t.Errorf("%v at %d degrees, the screen turned %d: %d quarters, want %d", c.side, c.sensor, screen, got, want)
			}
		}
	}
}
