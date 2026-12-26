package cssimage

import (
	"math"
	"sort"

	"github.com/kuronosu/tela/internal/fmath"
	"github.com/kuronosu/tela/internal/gfx"
)

// Paint is Gradient.Paint with all that a style sheet may write (Parser.CSS):
// color hints, stops outside the line and, with repeat, the repeating-
// functions. As Blink computes them (CSSGradientValue::AddStops).
func (a *Args) Paint(box gfx.Rect, repeat bool) gfx.Paint {
	g := a.Gradient
	g.Stops = nil
	paint := g.Paint(box)
	length := float32(1)
	switch p := paint.(type) {
	case gfx.LinearGradient:
		length = hypot32(p.End.X-p.Start.X, p.End.Y-p.Start.Y)
	case gfx.RadialGradient:
		length = p.Radius.X
	}
	s := a.placed(float64(length))
	first, last := s[0].off, s[len(s)-1].off
	solid := s[len(s)-1].color
	if len(s) == 1 {
		return solid
	}
	span := last - first
	if repeat && !(span > 1e-6) {
		return solid
	}
	switch p := paint.(type) {
	case gfx.LinearGradient:
		lo, hi := min(first, 0), max(last, 1)
		if repeat {
			lo, hi, p.Spread = first, last, gfx.SpreadRepeat
		}
		if lo != 0 || hi != 1 {
			dx, dy := float64(p.End.X-p.Start.X), float64(p.End.Y-p.Start.Y)
			at := func(t float64) gfx.Point {
				return gfx.Pt(float32(float64(p.Start.X)+float64(dx*t)), float32(float64(p.Start.Y)+float64(dy*t)))
			}
			p.Start, p.End = at(lo), at(hi)
		}
		p.Stops = s.cut(lo, hi, g.Interp)
		return p
	case gfx.RadialGradient:
		if !(p.Radius.X > 0 && p.Radius.Y > 0) {
			return solid
		}
		hi := max(last, 1)
		if repeat {
			// From the center: gfx repeats a whole radius.
			s, hi, p.Spread = s.repeated(span, 0, span), span, gfx.SpreadRepeat
		}
		p.Radius = gfx.Pt(float32(float64(p.Radius.X)*hi), float32(float64(p.Radius.Y)*hi))
		p.Stops = s.cut(0, hi, g.Interp)
		return p
	case gfx.ConicGradient:
		if repeat {
			s = s.repeated(span, 0, 1)
		}
		p.Stops = s.cut(0, 1, g.Interp)
		return p
	}
	return solid
}

// stop is a stop with its place on the line, which may be outside 0 to 1.
type stop struct {
	off   float64
	color gfx.Color
}

type stops []stop

// placed returns the stops in order, all with a place, for a line of the given
// length, and without hints.
func (a *Args) placed(length float64) stops {
	s := make(stops, len(a.Stops))
	n := len(s)
	auto := 0 // the first of the stops without a position before i
	for i, c := range a.Stops {
		s[i].color = c.Color
		switch {
		case c.Pos.Set:
			s[i].off = float64(c.Pos.Pct) / 100
			if length > 0 {
				s[i].off += float64(c.Pos.Px) / length
			}
		case i == 0:
		case i == n-1:
			s[i].off = 1
		default:
			continue
		}
		if i > 0 {
			from := s[max(auto-1, 0)].off
			s[i].off = max(s[i].off, from)
			for j := auto; j < i; j++ {
				s[j].off = from + float64((s[i].off-from)*float64(j-auto+1))/float64(i-auto+1)
			}
		}
		auto = i + 1
	}
	if len(a.Hints) == 0 {
		return s
	}
	out := make(stops, 0, n+8*len(a.Hints))
	k := 0
	for i := range s {
		if k == len(a.Hints) || a.Hints[k] != i {
			out = append(out, s[i])
			continue
		}
		k++
		out = append(out, hint(s[i-1], s[i], s[i+1], a.Interp)...)
	}
	return out
}

// hint returns the stops that stand for the hint h between a and b.
func hint(a, h, b stop, in gfx.ColorSpace) stops {
	left, right, total := h.off-a.off, b.off-h.off, b.off-a.off
	switch {
	case left == right:
		return nil
	case left <= 0:
		return stops{{h.off, b.color}}
	case right <= 0:
		return stops{{h.off, a.color}}
	}
	var out stops
	add := func(from, d float64) {
		off := from + d
		t := fmath.Pow((off-a.off)/total, fmath.Log(0.5)/fmath.Log(left/total))
		out = append(out, stop{off, mix(a.color, b.color, t, in)})
	}
	if left > right {
		for i := range 7 {
			add(a.off, float64(left*float64(7+i))/13)
		}
		add(h.off, right/3)
		add(h.off, float64(right*2)/3)
		return out
	}
	add(a.off, left/3)
	add(a.off, float64(left*2)/3)
	for i := range 7 {
		add(h.off, float64(right*float64(i))/13)
	}
	return out
}

// maxRepeated bounds the stops that the repetition of a gradient makes.
const maxRepeated = 4096

// repeated returns copies of s, a span apart, that cover lo to hi.
func (s stops) repeated(span, lo, hi float64) stops {
	first := s[0].off
	from, to := math.Floor((lo-first)/span), math.Ceil((hi-first)/span)
	// (At least one: past 2^53 spans, to can be from.)
	n := int(min(max(to-from, 1), max(maxRepeated/float64(len(s)), 2)))
	out := make(stops, 0, n*len(s))
	for i := range n {
		k := from + float64(i)
		for _, x := range s {
			out = append(out, stop{x.off + float64(k*span), x.color})
		}
	}
	return out
}

// cut returns the part of s from lo to hi, stretched to 0 to 1.
func (s stops) cut(lo, hi float64, in gfx.ColorSpace) []gfx.GradientStop {
	i := sort.Search(len(s), func(i int) bool { return s[i].off > lo })
	j := sort.Search(len(s), func(i int) bool { return s[i].off >= hi })
	out := make([]gfx.GradientStop, 0, max(j-i, 0)+2)
	out = append(out, gfx.GradientStop{Offset: 0, Color: s.before(i, lo, in)})
	for k := i; k < j; k++ {
		out = append(out, gfx.GradientStop{Offset: float32((s[k].off - lo) / (hi - lo)), Color: s[k].color})
	}
	out = append(out, gfx.GradientStop{Offset: 1, Color: s.before(j, hi, in)})
	if end := s[len(s)-1]; end.off <= hi && end.color != out[len(out)-1].Color { // what a radial gradient has past its end
		out = append(out, gfx.GradientStop{Offset: 1, Color: end.color})
	}
	return out
}

// before returns the color at off, between stops i-1 and i.
func (s stops) before(i int, off float64, in gfx.ColorSpace) gfx.Color {
	switch {
	case i == 0:
		return s[0].color
	case i == len(s) || s[i].off <= s[i-1].off:
		return s[i-1].color
	}
	a, b := s[i-1], s[i]
	if b.off == off {
		return b.color
	}
	return mix(a.color, b.color, (off-a.off)/(b.off-a.off), in)
}

// mix interpolates the colors a and b, premultiplied, in the space in.
func mix(a, b gfx.Color, t float64, in gfx.ColorSpace) gfx.Color {
	if a == b || t <= 0 {
		return a
	}
	if t >= 1 {
		return b
	}
	parts := func(c gfx.Color) [3]float32 {
		if in == gfx.InterpOklab {
			x, y, z := c.ToOklab()
			return [3]float32{x, y, z}
		}
		return [3]float32{c.R, c.G, c.B}
	}
	lerp := func(x, y float64) float64 { return float64(x*(1-t)) + float64(y*t) }
	p, q := parts(a), parts(b)
	alpha := lerp(float64(a.A), float64(b.A))
	if !(alpha > 0) {
		return gfx.Color{}
	}
	var v [3]float32
	for i := range v {
		v[i] = float32(lerp(float64(p[i])*float64(a.A), float64(q[i])*float64(b.A)) / alpha)
	}
	if in == gfx.InterpOklab {
		return gfx.Oklab(v[0], v[1], v[2], float32(alpha))
	}
	return gfx.Color{R: v[0], G: v[1], B: v[2], A: float32(alpha)}
}
