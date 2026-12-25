package phone

import (
	"math"

	"github.com/kuronosu/tela/internal/camera/device"
)

// Rate is a range of pictures a second.
type Rate struct{ Low, High float64 }

// Format is a size that a camera gives, at some rates. Which side is the long
// one does not count.
type Format struct {
	Width, Height int
	Rates         []Rate
	// Full is whether its samples have the full range.
	Full bool
}

// Best returns the index of the format that is nearest to what cfg asks for,
// -1 if there is none, and the rate to use it at. The size counts first, by how
// far each side is as a part of the larger one, which is how getUserMedia
// compares. Then the rate; then the formats that go no faster than needed, since
// those for slow motion see worse in the dark.
func Best(formats []Format, cfg device.Config) (best int, rate float64) {
	long, short := float64(max(cfg.Width, cfg.Height)), float64(min(cfg.Width, cfg.Height))
	if short <= 0 {
		long, short = 1280, 720
	}
	wish := cfg.Rate
	if !(wish > 0) {
		wish = 30
	}
	off := func(a, b float64) float64 { return math.Abs(a-b) / max(a, b) }
	type score [4]float64
	least := score{math.Inf(1)}
	best = -1
	for i, f := range formats {
		if f.Width <= 0 || f.Height <= 0 || len(f.Rates) == 0 {
			continue
		}
		s := score{off(long, float64(max(f.Width, f.Height))) + off(short, float64(min(f.Width, f.Height))), math.Inf(1)}
		var at float64
		for _, r := range f.Rates {
			if near := min(max(wish, r.Low), r.High); off(wish, near) < s[1] {
				s[1], at = off(wish, near), near
			}
			s[2] = max(s[2], r.High)
		}
		if !f.Full {
			s[3] = 1
		}
		for k := range s {
			if s[k] != least[k] {
				if s[k] < least[k] {
					least, best, rate = s, i, at
				}
				break
			}
		}
	}
	return best, rate
}

// BestRate returns the index of the range whose end is nearest to a rate, and of
// those the one that goes the lowest, so that the camera may take longer in the
// dark. It is -1 if there is none.
func BestRate(rates []Rate, wish float64) int {
	best := -1
	for i, r := range rates {
		if best < 0 {
			best = i
			continue
		}
		b := rates[best]
		if d, least := math.Abs(r.High-wish), math.Abs(b.High-wish); d < least || d == least && r.Low < b.Low {
			best = i
		}
	}
	return best
}

// Quarters is how many quarters clockwise a picture is to be turned to be
// upright, for a sensor that is sensor degrees clockwise from the phone's natural
// orientation, as Android tells it, and a screen whose content is turned by
// so many quarters (Surface.ROTATION_90 is 1).
func Quarters(sensor, screen int, side device.Side) int {
	s := sensor / 90
	if side == device.Front {
		return (s + screen) & 3 // it sees the turn the other way around
	}
	return (s - screen) & 3
}

// pick returns the camera that cfg asks for.
func pick(all []device.Info, cfg device.Config) (device.Info, bool) {
	for _, i := range all {
		if cfg.Device != "" && i.ID == cfg.Device || cfg.Device == "" && (cfg.Side == device.AnySide || i.Side == cfg.Side) {
			return i, true
		}
	}
	if cfg.Device != "" || len(all) == 0 {
		return device.Info{}, false
	}
	return all[0], true
}
