package main

import (
	"math"
	"slices"
)

// What is under a place of the board.

// hit returns the item in front at p, but for those in without. What is within
// reach of a line is on it.
func hit(items []*Item, p pt, reach float64, without map[string]bool) *Item {
	for _, it := range slices.Backward(items) {
		if !without[it.ID] && it.at(p, reach) {
			return it
		}
	}
	return nil
}

func (it *Item) at(p pt, reach float64) bool {
	reach += it.Line / 2
	if !it.Box().grow(reach).contains(p) {
		return false
	}
	p = pt{p.X - it.X, p.Y - it.Y}
	switch it.Kind {
	case KindPen:
		return near(it.Points, p, reach)
	case KindArrow:
		var line Points // the curve as straight pieces
		for i := range 17 {
			t := float64(i) / 16
			a, b, c := (1-t)*(1-t), 2*t*(1-t), t*t
			for axis := range 2 {
				line = append(line, int32(a*float64(it.Points[axis])+b*float64(it.Points[2+axis])+c*float64(it.Points[4+axis])))
			}
		}
		return near(line, p, reach)
	case KindRect, KindEllipse:
		if it.Fill || it.Text != "" {
			return true
		}
		if it.Kind == KindRect { // an empty frame is only its line
			return !(Box{W: it.W, H: it.H}).grow(-reach).contains(p)
		}
		rx, ry := max(it.W/2, 1), max(it.H/2, 1)
		d := math.Hypot((p.X-rx)/rx, (p.Y-ry)/ry)
		return math.Abs(d-1)*min(rx, ry) <= reach
	}
	return true
}

// near reports whether a line of points passes by p.
func near(line Points, p pt, reach float64) bool {
	x, y := line.At(0)
	a := pt{x, y}
	if a.distance(p) <= reach {
		return true
	}
	for i := 1; i < line.Len(); i++ {
		x, y := line.At(i)
		b := pt{x, y}
		d := b.sub(a)
		t := 0.
		if l := d.X*d.X + d.Y*d.Y; l > 0 {
			t = min(max(((p.X-a.X)*d.X+(p.Y-a.Y)*d.Y)/l, 0), 1)
		}
		if (pt{a.X + d.X*t, a.Y + d.Y*t}).distance(p) <= reach {
			return true
		}
		a = b
	}
	return false
}
