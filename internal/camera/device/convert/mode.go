package convert

import (
	"cmp"
	"math"
)

// Mode is a way in which a camera gives pictures. Its Rate is 0 if the camera does
// not tell.
type Mode struct {
	Format        Format
	Width, Height int
	Rate          float64
}

// Wish is the mode that a device.Config asks for, with what it leaves out.
func Wish(w, h int, rate float64) Mode {
	if w <= 0 || h <= 0 {
		w, h = 1280, 720
	}
	if rate <= 0 {
		rate = 30
	}
	return Mode{Width: w, Height: h, Rate: rate}
}

// Nearest is the index of the mode that is nearest to a wish, and of those that are
// as near, the cheapest to convert: -1 of an empty list. The distance is that of a
// browser (the fitness distance of getUserMedia): the size and the rate count the
// same. So a USB 2 camera, which gives large pictures without compression 5 or 10
// times a second, gives them as MJPEG for 30. H264 is for a camera that has nothing
// else: its decoder keeps pictures back, and they are the worst.
func Nearest(list []Mode, wish Mode) int {
	off := func(a, b float64) float64 { return math.Abs(a-b) / max(a, b) }
	offRate := func(m Mode) float64 {
		if m.Rate == 0 {
			return 0
		}
		return off(m.Rate, wish.Rate)
	}
	away := func(m Mode) float64 {
		d := off(float64(m.Width), float64(wish.Width)) + off(float64(m.Height), float64(wish.Height))
		if r := offRate(m); r > 0.1 { // 27 are as good as 30
			d += r
		}
		if m.Format == H264 {
			d += 10 // more than any distance
		}
		return math.Round(100 * d)
	}
	best := -1
	for i, m := range list {
		if best < 0 {
			best = i
			continue
		}
		b := list[best]
		if cmp.Or(cmp.Compare(away(m), away(b)), cmp.Compare(m.Format, b.Format), cmp.Compare(offRate(m), offRate(b))) < 0 {
			best = i
		}
	}
	return best
}
