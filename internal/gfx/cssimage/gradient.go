// Package cssimage holds the images of CSS that a box paints without a file,
// its gradients, and how the images of a background or a mask tile their area.
// It is what the classes of an element (internal/style, internal/core) and the
// CSS of an SVG file (internal/svg) have in common (ADR-435).
package cssimage

import (
	"math"

	"github.com/kuronosu/tela/internal/gfx"
)

// GradientKind selects linear, radial or conic.
type GradientKind uint8

const (
	GradientLinear GradientKind = iota
	GradientRadial
	GradientConic
)

// Corner is the corner of a "to bottom right" linear gradient direction.
type Corner uint8

const (
	// CornerNone means the direction is the Angle. It is the zero value.
	CornerNone Corner = iota
	CornerTopRight
	CornerBottomRight
	CornerBottomLeft
	CornerTopLeft
)

// RadialShape is circle or ellipse.
type RadialShape uint8

const (
	ShapeEllipse RadialShape = iota
	ShapeCircle
)

// RadialSize selects the extent of a radial gradient's ending shape.
type RadialSize uint8

const (
	SizeFarthestCorner RadialSize = iota
	SizeClosestSide
	SizeClosestCorner
	SizeFarthestSide
	// SizeExplicit uses Gradient.Radius.
	SizeExplicit
)

// StopPos is the position of a color stop. The zero value is automatic.
// Percentages refer to the gradient line (linear), the radius (radial) or
// the full turn (conic); pixels to the gradient line or radius.
type StopPos struct {
	Set bool
	LP
}

// ColorStop is one stop of a gradient.
type ColorStop struct {
	Color gfx.Color
	Pos   StopPos
}

// Gradient keeps the CSS meaning of a gradient image, which depends on the
// box it paints (an angle or corner keyword, percentages): Paint turns it
// into a gfx paint for a given rectangle (ADR-023).
type Gradient struct {
	Kind GradientKind

	// Angle is the direction of a linear gradient in degrees (0 is up, 90
	// is to the right) when Corner is CornerNone, and the start angle
	// ("from") of a conic gradient.
	Angle  float32
	Corner Corner

	// Radial shape, size and (for SizeExplicit) radii; a circle uses
	// Radius[0] only.
	Shape  RadialShape
	Size   RadialSize
	Radius [2]LP

	// Center is the position of a radial or conic gradient inside the
	// box, from its top-left corner. The default is 50% 50%.
	CenterX, CenterY LP

	// Interp is the color space of the interpolation. The zero value is
	// Oklab, the default of Tailwind's named gradient utilities; gradients
	// written as CSS functions default to sRGB, as in CSS.
	Interp gfx.ColorSpace

	Stops []ColorStop
}

// New returns a gradient of the kind with the CSS defaults: to
// bottom for linear, farthest-corner ellipse at the center for radial.
func New(kind GradientKind) Gradient {
	g := Gradient{Kind: kind, CenterX: PctLP(50), CenterY: PctLP(50)}
	if kind == GradientLinear {
		g.Angle = 180
	}
	return g
}

// Paint returns the paint of the gradient for a box with the given
// rectangle, in the coordinates of that rectangle (the color of a point
// of the gradient is the same as CSS paints in a box of this size).
func (g *Gradient) Paint(box gfx.Rect) gfx.Paint {
	w, h := box.Width(), box.Height()
	switch g.Kind {
	case GradientRadial:
		return g.radial(box, w, h)
	case GradientConic:
		c := gfx.Point{X: box.X0 + g.CenterX.Resolve(w), Y: box.Y0 + g.CenterY.Resolve(h)}
		return gfx.ConicGradient{Center: c, StartAngle: degToRad(g.Angle), Stops: g.stops(1), Interp: g.Interp}
	}
	// Linear: the gradient line passes through the center of the box and
	// is long enough that the corners get the 0% and 100% colors (CSS
	// Images 3, section 3.1.1).
	var dx, dy float32
	if g.Corner != CornerNone {
		sx, sy := float32(1), float32(1) // "to bottom right"
		switch g.Corner {
		case CornerTopRight:
			sy = -1
		case CornerBottomLeft:
			sx = -1
		case CornerTopLeft:
			sx, sy = -1, -1
		}
		// The line is perpendicular to the diagonal through the two
		// other corners, so the 50% color runs along that diagonal.
		vx, vy := float32(sx*h), float32(sy*w)
		n := hypot32(vx, vy)
		if n == 0 {
			dx, dy = 0, 1
		} else {
			dx, dy = vx/n, vy/n
		}
	} else {
		dx, dy = angleDirection(g.Angle)
	}
	length := float32(abs32(float32(w*dx)) + abs32(float32(h*dy)))
	c := box.Center()
	hx, hy := float32(dx*length)/2, float32(dy*length)/2
	return gfx.LinearGradient{
		Start:  gfx.Point{X: c.X - hx, Y: c.Y - hy},
		End:    gfx.Point{X: c.X + hx, Y: c.Y + hy},
		Stops:  g.stops(length),
		Interp: g.Interp,
	}
}

// angleDirection returns the unit vector of a CSS gradient angle: 0deg
// points up (toward -Y) and 90deg to the right. Right angles are exact.
func angleDirection(deg float32) (dx, dy float32) {
	d := float32(math.Mod(float64(deg), 360))
	if d < 0 {
		d += 360
	}
	switch d {
	case 0:
		return 0, -1
	case 90:
		return 1, 0
	case 180:
		return 0, 1
	case 270:
		return -1, 0
	}
	rot := gfx.Rotate(degToRad(d)) // [cos sin -sin cos]
	return rot[1], -rot[0]
}

func (g *Gradient) radial(box gfx.Rect, w, h float32) gfx.Paint {
	cx, cy := g.CenterX.Resolve(w), g.CenterY.Resolve(h)
	// Distances from the center to the sides.
	left, right := abs32(cx), abs32(w-cx)
	top, bottom := abs32(cy), abs32(h-cy)
	closestX, farthestX := min(left, right), max(left, right)
	closestY, farthestY := min(top, bottom), max(top, bottom)
	var rx, ry float32
	switch {
	case g.Size == SizeExplicit:
		rx = g.Radius[0].Resolve(w)
		ry = rx
		if g.Shape == ShapeEllipse {
			ry = g.Radius[1].Resolve(h)
		}
	case g.Shape == ShapeCircle:
		var r float32
		switch g.Size {
		case SizeClosestSide:
			r = min(closestX, closestY)
		case SizeFarthestSide:
			r = max(farthestX, farthestY)
		case SizeClosestCorner:
			r = hypot32(closestX, closestY)
		default:
			r = hypot32(farthestX, farthestY)
		}
		rx, ry = r, r
	default: // ellipse
		switch g.Size {
		case SizeClosestSide:
			rx, ry = closestX, closestY
		case SizeFarthestSide:
			rx, ry = farthestX, farthestY
		case SizeClosestCorner:
			rx, ry = float32(closestX*math.Sqrt2), float32(closestY*math.Sqrt2)
		default:
			rx, ry = float32(farthestX*math.Sqrt2), float32(farthestY*math.Sqrt2)
		}
	}
	return gfx.RadialGradient{
		Center: gfx.Point{X: box.X0 + cx, Y: box.Y0 + cy},
		Radius: gfx.Point{X: rx, Y: ry},
		Stops:  g.stops(rx),
		Interp: g.Interp,
	}
}

// stops converts the color stops to gfx stops. Positions in pixels are
// divided by length, the length of the gradient line or radius.
func (g *Gradient) stops(length float32) []gfx.GradientStop {
	out := make([]gfx.GradientStop, len(g.Stops))
	for i, s := range g.Stops {
		if !s.Pos.Set {
			out[i] = gfx.AutoStop(s.Color)
			continue
		}
		off := s.Pos.Pct / 100
		if s.Pos.Px != 0 && length > 0 {
			off += s.Pos.Px / length
		}
		out[i] = gfx.GradientStop{Offset: off, Color: s.Color}
	}
	return out
}

func abs32(v float32) float32 { return float32(math.Abs(float64(v))) }

// hypot32 returns sqrt(a*a + b*b). math.Hypot is not used: its pure-Go
// code may be fused differently per architecture (ADR-027). Products of
// float32 values are exact in float64, so this sum is the same everywhere.
func hypot32(a, b float32) float32 {
	x, y := float64(a), float64(b)
	return float32(math.Sqrt(float64(x*x) + float64(y*y)))
}

func degToRad(d float32) float32 { return float32(float64(d) * math.Pi / 180) }
