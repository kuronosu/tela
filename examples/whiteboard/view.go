package main

import "math"

// The view: which part of the board the screen shows. A place on the screen is
// in pixels from the canvas's corner, one on the board in units.

// pt is a place, on the screen or on the board.
type pt struct{ X, Y float64 }

func (p pt) sub(q pt) pt           { return pt{p.X - q.X, p.Y - q.Y} }
func (p pt) distance(q pt) float64 { return math.Hypot(p.X-q.X, p.Y-q.Y) }
func middle(p, q pt) pt            { return pt{(p.X + q.X) / 2, (p.Y + q.Y) / 2} }
func (b Box) contains(p pt) bool   { return p.X >= b.X && p.Y >= b.Y && p.X <= b.X+b.W && p.Y <= b.Y+b.H }
func (b Box) grow(by float64) Box  { return Box{b.X - by, b.Y - by, b.W + 2*by, b.H + 2*by} }
func (b Box) meets(c Box) bool {
	return b.X <= c.X+c.W && c.X <= b.X+b.W && b.Y <= c.Y+c.H && c.Y <= b.Y+b.H
}
func (b Box) holds(c Box) bool {
	return b.contains(pt{c.X, c.Y}) && b.contains(pt{c.X + c.W, c.Y + c.H})
}
func corners(p, q pt) Box {
	return Box{min(p.X, q.X), min(p.Y, q.Y), math.Abs(p.X - q.X), math.Abs(p.Y - q.Y)}
}

// union returns the box around both.
func (b Box) union(c Box) Box {
	x, y := min(b.X, c.X), min(b.Y, c.Y)
	return Box{x, y, max(b.X+b.W, c.X+c.W) - x, max(b.Y+b.H, c.Y+c.H) - y}
}

// around returns the box around some items, false for none.
func around(items []*Item) (Box, bool) {
	if len(items) == 0 {
		return Box{}, false
	}
	b := items[0].Box()
	for _, it := range items[1:] {
		b = b.union(it.Box())
	}
	return b, true
}

// View is where the board is on the screen: its origin is at X and Y, and a
// unit is Zoom pixels.
type View struct{ X, Y, Zoom float64 }

const minZoom, maxZoom = 0.1, 4

// board returns the place of the board that is at a place of the screen.
func (v View) board(p pt) pt { return pt{(p.X - v.X) / v.Zoom, (p.Y - v.Y) / v.Zoom} }

// screen is the inverse of board.
func (v View) screen(p pt) pt { return pt{p.X*v.Zoom + v.X, p.Y*v.Zoom + v.Y} }

// box returns a box of the board as it is on the screen.
func (v View) box(b Box) Box {
	p := v.screen(pt{b.X, b.Y})
	return Box{p.X, p.Y, b.W * v.Zoom, b.H * v.Zoom}
}

// sees returns the part of the board that a canvas of w by h pixels shows.
func (v View) sees(w, h float64) Box {
	p := v.board(pt{})
	return Box{p.X, p.Y, w / v.Zoom, h / v.Zoom}
}

// pan moves the paper by some pixels.
func (v View) pan(d pt) View { return View{v.X + d.X, v.Y + d.Y, v.Zoom} }

// whole returns p in whole pixels. The paper is moved by those: text stays
// sharp, and what the renderer worked out for a line serves at its new place.
func (p pt) whole() pt { return pt{math.Round(p.X), math.Round(p.Y)} }

// zoom changes the zoom, and what is at p on the screen stays there.
func (v View) zoom(to float64, p pt) View { return v.zoomed(min(max(to, minZoom), maxZoom), p) }

// zoomed is zoom without its limits.
func (v View) zoomed(to float64, p pt) View {
	at := v.board(p)
	v.Zoom = to
	return View{p.X - at.X*v.Zoom, p.Y - at.Y*v.Zoom, v.Zoom}
}

// The rulers' width, and how much the bars leave free inside them.
const (
	rulerWidth = 20
	barTop     = 80
	barBottom  = 88
	margin     = 24
)

// free is the part of a screen of w by h pixels that no bar covers.
func free(w, h float64) Box {
	return Box{rulerWidth + margin, barTop, max(w-rulerWidth-2*margin, 1), max(h-barTop-barBottom, 1)}
}

// fit returns the view that shows all of b, at 100 % when there is room.
func fit(b Box, w, h float64) View {
	r := free(w, h)
	zoom := min(max(min(r.W/max(b.W, 1), r.H/max(b.H, 1), 1), minZoom), maxZoom)
	return View{r.X + (r.W-b.W*zoom)/2 - b.X*zoom, r.Y + (r.H-b.H*zoom)/2 - b.Y*zoom, zoom}
}

// first returns the view that a board opens with: all of it. On a phone that is
// too small to read, so there it is the board's beginning.
func first(b Box, w, h float64) View {
	const readable = 0.8
	v := fit(b, w, h)
	if v.Zoom < readable && w < phoneWidth {
		r := free(w, h)
		return View{r.X - b.X*readable, r.Y + margin - b.Y*readable, readable}
	}
	return v
}

// phoneWidth is the width of a screen under which the bars are a phone's: the
// classes' sm.
const phoneWidth = 640

// gridStep returns the distance between two lines of the grid, in units: 32,
// or as many times five of them as it takes for the lines not to crowd. The
// lines of the next step are drawn stronger.
func gridStep(zoom float64) float64 {
	step := 32.
	for step*zoom < 12 {
		step *= 5
	}
	return step
}

// rulerStep returns the distance between two numbers of the rulers, in units:
// 1, 2 or 5 times a power of ten.
func rulerStep(zoom float64) float64 {
	const room = 70 // pixels, for a number and its ticks
	power := math.Pow(10, math.Floor(math.Log10(room/zoom)))
	for _, n := range []float64{1, 2, 5} {
		if n*power*zoom >= room {
			return n * power
		}
	}
	return 10 * power
}
