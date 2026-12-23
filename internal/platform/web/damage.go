package web

import "image"

// rectOverhead is what a call of putImageData costs beyond its pixels, in
// pixels: two rectangles are put as their union when that adds fewer.
// Measured in Chromium 1.1 ns a pixel, copies included, and 6 µs a call: 30
// squares of 20x20 take 0.20 ms, and the 1180x20 around them 0.07.
const rectOverhead = 6 << 10

// maxRects bounds the rectangles that are merged pair by pair; more are
// put as their bounds.
const maxRects = 32

// mergeDamage returns the rectangles to put on the canvas for damage, which
// lies inside the frame: it joins the ones whose union costs less than
// both. It works in place.
func mergeDamage(damage []image.Rectangle) []image.Rectangle {
	if len(damage) > maxRects {
		u := damage[0]
		for _, r := range damage[1:] {
			u = u.Union(r)
		}
		return append(damage[:0], u)
	}
	for i := 0; i < len(damage); i++ {
		for j := i + 1; j < len(damage); j++ {
			u := damage[i].Union(damage[j])
			if area(u) <= area(damage[i])+area(damage[j])+rectOverhead {
				damage[i] = u
				damage[j] = damage[len(damage)-1]
				damage = damage[:len(damage)-1]
				i = -1 // the larger one may join the earlier ones
				break
			}
		}
	}
	return damage
}

func area(r image.Rectangle) int { return r.Dx() * r.Dy() }
