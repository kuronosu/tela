package main

import "math"

// The drawing that the previews put on the sketch pad.

// along makes a stroke of the points a pointer would give for a line through
// corners: one every few pixels, as it moves.
func along(corners ...pt) []pt {
	out := []pt{corners[0]}
	for i := 1; i < len(corners); i++ {
		a, b := corners[i-1], corners[i]
		n := int(math.Ceil(math.Hypot(b.X-a.X, b.Y-a.Y) / 4))
		for k := 1; k <= n; k++ {
			f := float64(k) / float64(n)
			out = append(out, pt{a.X + (b.X-a.X)*f, a.Y + (b.Y-a.Y)*f})
		}
	}
	return out
}

// doodle is the drawing of the previews: cursive loops with an underline, a
// ring that the eraser has crossed and a zigzag, made of points as the
// pointer would make them.
var doodle = func() []stroke {
	var loops, under, ring []pt
	for t := 0.0; t <= 4.5*math.Pi; t += 0.1 {
		loops = append(loops, pt{26 + 15*t - 24*math.Sin(t), 62 - 24*math.Cos(t)})
	}
	for x := 30.0; x <= 250; x += 4 {
		under = append(under, pt{x, 130 - 10*math.Sin((x-30)/220*math.Pi)})
	}
	for a := 0.0; a <= 2*math.Pi+0.2; a += 0.1 {
		ring = append(ring, pt{352 + 36*math.Cos(a), 66 + 36*math.Sin(a)})
	}
	return []stroke{
		{"chart-1", 4, false, loops},
		{"chart-4", 6, false, under},
		{"chart-3", 9, false, ring},
		{"chart-5", 5, false, along(pt{300, 140}, pt{322, 118}, pt{344, 140}, pt{366, 118}, pt{388, 140}, pt{410, 118}, pt{432, 140})},
		{"foreground", 26, true, along(pt{316, 36}, pt{392, 104})},
	}
}()
