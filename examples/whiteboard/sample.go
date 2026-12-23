//go:build !js

package main

import (
	"fmt"
	"math"
)

// The sample: what the people of a building know about a garden on their roof,
// their plan of it, drawn by hand, and who does what.

const sampleTitle = "Rooftop garden"

// sample returns the items of the sample, the same ones each time.
func sample() []*Item {
	s := &sketch{by: "Ana"}
	s.text(68, 92, 46, Plain, "Rooftop garden")
	s.text(70, 154, 16, Faint, "What we know, the plan, and who does what")

	// The plan: the roof, three beds with their plants, a fig tree in a pot and
	// a table.
	s.line = 2.6
	s.hand(1, 500, 196, 944, 192, 948, 500, 497, 504, 500, 196)
	for i, name := range []string{"tomatoes", "basil", "chard"} {
		x, y := 530+float64(i)*100, 232.0
		s.line = 2.6
		s.hand(float64(i)+2, x, y, x+74, y+2, x+73, y+176, x, y+174, x, y)
		s.line = 2
		for row := range 6 {
			for k := range 4 {
				px, py := x+14+float64(k)*15, y+18+float64(row)*27
				if name == "basil" {
					s.ring(px, py, 4, 0)
				} else {
					s.pen(curve(px-4, py+5, px-3, py-4, px, py-6), curve(px, py-6, px+3, py-4, px+4, py+5))
				}
			}
		}
		s.label(x+37, 426, name)
	}
	s.line = 2.4
	s.ring(880, 268, 31, 2.2)
	s.ring(880, 268, 13, 2.2)
	s.label(880, 322, "fig tree")
	s.add(Item{Kind: KindEllipse, X: 834, Y: 393, W: 76, H: 54, Font: 13, Line: 2.4, Text: "table"})
	s.label(722, 526, "9 m")

	s.by, s.line, s.tone = "Ben", 3.4, Red // the hose
	s.pen(cubic(500, 462, 560, 425, 600, 498, 660, 458), cubic(660, 458, 710, 425, 745, 478, 782, 446))
	s.line, s.tone = 2, Plain
	s.arrow(424, 330, 470, 352, 492, 446)
	s.by = "Chloe"
	s.arrow(1006, 416, 920, 352, 814, 346)

	for _, n := range []struct {
		x, y, w float64
		tone    Tone
		by      string
		text    string
	}{
		{70, 208, 164, Plain, "Ana", "Ask the building: how much weight can the roof take?"},
		{256, 224, 164, Plain, "Ben", "Water: tap on the 6th floor, 20 m of hose"},
		{70, 380, 164, Plain, "Chloe", "Sun from 10 to 17, wind from the west"},
		{256, 396, 164, Plain, "Ana", "Tomatoes, basil, chard. Mint in its own pot!"},
		{1010, 196, 170, Red, "Ben", "Who keeps the key at the weekend?"},
		{1010, 372, 170, Plain, "Chloe", "First Saturday of April: build the beds together"},
	} {
		s.by = n.by
		s.add(Item{Kind: KindNote, X: n.x, Y: n.y, W: n.w, H: 148, Tone: n.tone, Text: n.text})
	}

	// The steps, the first one done.
	s.by, s.tone, s.line = "Ana", Plain, 2
	x := 500.0
	steps := []string{"Permit", "Soil and wood", "Build beds", "Plant"}
	for i, step := range steps {
		w := round(36 + 14*letterWidth*float64(len(step)))
		s.add(Item{Kind: KindRect, X: round(x), Y: 580, W: w, H: 42, Font: 14, Line: 2, Fill: i == 0, Text: step})
		x += w
		if i < len(steps)-1 {
			s.arrow(x+7, 601, x+20, 601, x+33, 601)
		}
		x += 41
	}
	return s.items
}

// letterWidth is about that of a letter, for a size of 1.
const letterWidth = 0.6

// sketch collects items, each in front of the one before.
type sketch struct {
	items []*Item
	by    string
	tone  Tone
	line  float64
}

func (s *sketch) add(it Item) {
	it.ID, it.Z, it.By = fmt.Sprintf("sample-%d", len(s.items)+1), float64(len(s.items)+1), s.by
	s.items = append(s.items, &it)
}

func (s *sketch) text(x, y, size float64, tone Tone, text string) {
	s.add(Item{Kind: KindText, X: x, Y: y, W: round(size * letterWidth * float64(len(text))), H: round(size * 1.3), Font: size, Tone: tone, Text: text})
}

// label is a small text around x, with its foot at y.
func (s *sketch) label(x, y float64, text string) {
	s.text(round(x-13*letterWidth*float64(len(text))/2), y-13, 13, Faint, text)
}

func (s *sketch) arrow(x0, y0, x1, y1, x2, y2 float64) {
	s.stroke(KindArrow, []float64{x0, y0, x1, y1, x2, y2})
}

// pen draws one line through its parts, each of which begins where the one
// before ends.
func (s *sketch) pen(parts ...[]float64) {
	line := parts[0]
	for _, p := range parts[1:] {
		line = append(line, p[2:]...)
	}
	s.stroke(KindPen, line)
}

func (s *sketch) stroke(kind Kind, line []float64) {
	it := Item{Kind: kind, Tone: s.tone, Line: s.line}
	for _, v := range line {
		it.Points = append(it.Points, int32(math.Round(v*10)))
	}
	s.add(it.tidy())
}

// hand draws straight lines through some points, with the wobble of a hand.
func (s *sketch) hand(seed float64, corners ...float64) {
	line := corners[:2:2]
	for i := 2; i < len(corners); i += 2 {
		x0, y0, x1, y1 := corners[i-2], corners[i-1], corners[i], corners[i+1]
		length := math.Hypot(x1-x0, y1-y0)
		// A point of the line at t, from 0 to 1, and off it by a little.
		at := func(t, off float64) (x, y float64) {
			return x0 + (x1-x0)*t - (y1-y0)/length*off, y0 + (y1-y0)*t + (x1-x0)/length*off
		}
		n := max(1, int(length/22))
		x, y := x0, y0
		for k := 1; k <= n; k++ {
			off := 1.5 * math.Sin(seed*3.1+float64(k)*1.7+float64(i))
			cx, cy := at((float64(k)-.5)/float64(n), off*1.5)
			tx, ty := at(float64(k)/float64(n), off*.4)
			line = append(line, curve(x, y, cx, cy, tx, ty)[2:]...)
			x, y = tx, ty
		}
	}
	s.stroke(KindPen, line)
}

// ring draws a circle, or with a wave something like a leaf's edge.
func (s *sketch) ring(x, y, r, wave float64) {
	var line []float64
	steps := max(12, int(r))
	for i := range steps + 1 {
		a := 2 * math.Pi * float64(i) / float64(steps)
		q := r + wave*math.Sin(a*5)
		line = append(line, x+q*math.Cos(a), y+q*math.Sin(a))
	}
	s.stroke(KindPen, line)
}

// curve returns points of a quadratic curve, both ends too.
func curve(x0, y0, x1, y1, x2, y2 float64) []float64 {
	return cubic(x0, y0, x0+(x1-x0)*2/3, y0+(y1-y0)*2/3, x2+(x1-x2)*2/3, y2+(y1-y2)*2/3, x2, y2)
}

// cubic is curve for one with two control points.
func cubic(x0, y0, x1, y1, x2, y2, x3, y3 float64) []float64 {
	// One about every 5 units, as a hand leaves them.
	n := max(4, int(math.Hypot(x3-x0, y3-y0)/5))
	var line []float64
	for i := range n + 1 {
		t := float64(i) / float64(n)
		u := 1 - t
		a, b, c, d := u*u*u, 3*u*u*t, 3*u*t*t, t*t*t
		line = append(line, a*x0+b*x1+c*x2+d*x3, a*y0+b*y1+c*y2+d*y3)
	}
	return line
}
