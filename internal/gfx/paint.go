package gfx

import "math"

// Paint describes how a shape is filled or stroked: a solid Color, one of
// the gradients, an ImagePattern or a ListPattern. The interface is sealed: only this
// package defines Paints.
//
// Coordinates inside a Paint (gradient points, centers, radii) are in the
// local coordinate space of the command that uses it, so they follow the
// current transform like the geometry does.
type Paint interface {
	isPaint()
}

func (Color) isPaint()          {}
func (LinearGradient) isPaint() {}
func (RadialGradient) isPaint() {}
func (ConicGradient) isPaint()  {}
func (FocalGradient) isPaint()  {}
func (ImagePattern) isPaint()   {}

// ColorSpace is the color space in which gradient stops are interpolated.
// Compositing itself always happens in sRGB (ADR-007).
//
// Stop colors are extended sRGB (see Color) and are converted to the
// interpolation space without clipping: in Oklab through the sign-symmetric
// sRGB transfer function, in sRGB as they are. Each interpolated pixel is
// converted back to sRGB and clipped per channel to [0, 1]. Chromium 152
// does the same in both spaces (measured with out-of-gamut Tailwind colors:
// within 1 level, against up to 47 levels when the stops are clipped
// first).
type ColorSpace uint8

const (
	// InterpOklab interpolates in Oklab, like Tailwind v4's default
	// "in oklab" gradients (ADR-023). It is the zero value.
	InterpOklab ColorSpace = iota
	// InterpSRGB interpolates the sRGB-encoded components directly, like
	// classic CSS gradients ("in srgb").
	InterpSRGB
	// An Oklch variant with a hue interpolation method may be added after
	// InterpSRGB.
)

// String returns "oklab" or "srgb".
func (c ColorSpace) String() string {
	switch c {
	case InterpOklab:
		return "oklab"
	case InterpSRGB:
		return "srgb"
	}
	return "ColorSpace(?)"
}

// SpreadMode selects how a gradient paints the points whose offset falls
// outside [0, 1]: SVG's spreadMethod, Canvas and Skia's tile modes.
type SpreadMode uint8

const (
	// SpreadPad extends the first and last stop colors (CSS gradients,
	// SVG spreadMethod="pad"). It is the zero value.
	SpreadPad SpreadMode = iota
	// SpreadReflect mirrors the gradient on every repetition: offsets
	// 1 to 2 run from the last stop back to the first, and so on (SVG
	// spreadMethod="reflect").
	SpreadReflect
	// SpreadRepeat repeats the gradient: the offset t paints the color
	// at t - floor(t) (SVG spreadMethod="repeat").
	SpreadRepeat
)

// String returns "pad", "reflect" or "repeat".
func (s SpreadMode) String() string {
	switch s {
	case SpreadPad:
		return "pad"
	case SpreadReflect:
		return "reflect"
	case SpreadRepeat:
		return "repeat"
	}
	return "SpreadMode(?)"
}

// GradientStop is a color at an offset along the gradient. Offset 0 is the
// start and 1 the end of the gradient line (linear), the radius (radial) or
// the full turn (conic).
type GradientStop struct {
	Offset float32
	Color  Color
}

// AutoStop returns a stop whose offset is left to NormalizeStops to compute
// (CSS color stops without a position). Its Offset is NaN.
func AutoStop(c Color) GradientStop { return GradientStop{Offset: float32(math.NaN()), Color: c} }

// NormalizeStops returns a new slice with the CSS color-stop fix-up applied
// (CSS Images 3, section 3.5.3), so that the offsets are all in [0, 1] and
// non-decreasing:
//
//  1. a first stop with an automatic offset (NaN, see AutoStop) gets 0 and a
//     last one gets 1;
//  2. an offset that is lower than the largest offset before it is raised to
//     that value (so equal offsets form a hard stop);
//  3. runs of stops with automatic offsets are spread evenly between the
//     stops that surround them;
//  4. offsets are clamped to [0, 1]. (CSS allows stops outside that range
//     and clips the gradient; Tela clamps, which differs only when the
//     visible range would have shown an interpolated color at 0 or 1.)
//
// The input is not modified. Zero stops give nil: a gradient without stops
// paints nothing; a single stop paints that color. Colors are copied
// unchanged.
func NormalizeStops(stops []GradientStop) []GradientStop {
	if len(stops) == 0 {
		return nil
	}
	out := make([]GradientStop, len(stops))
	copy(out, stops)
	nan := func(v float32) bool { return v != v }
	if nan(out[0].Offset) {
		out[0].Offset = 0
	}
	if last := len(out) - 1; nan(out[last].Offset) {
		out[last].Offset = 1
	}
	// Step 4 first for explicit offsets, then 2: both are order-independent
	// combined with the auto fill below as long as we clamp before comparing.
	for i := range out {
		if !nan(out[i].Offset) {
			out[i].Offset = clamp01(out[i].Offset)
		}
	}
	// Rule 2, only over explicit offsets.
	maxSoFar := float32(0)
	for i := range out {
		if nan(out[i].Offset) {
			continue
		}
		if out[i].Offset < maxSoFar {
			out[i].Offset = maxSoFar
		}
		maxSoFar = out[i].Offset
	}
	// Rule 3: spread runs of auto offsets between their explicit neighbors.
	for i := 0; i < len(out); {
		if !nan(out[i].Offset) {
			i++
			continue
		}
		j := i
		for nan(out[j].Offset) {
			j++
		}
		// out[i-1] and out[j] are explicit (the ends were fixed above).
		lo, hi := out[i-1].Offset, out[j].Offset
		for k := i; k < j; k++ {
			out[k].Offset = lo + (hi-lo)*float32(k-i+1)/float32(j-i+1)
		}
		i = j
	}
	return out
}

// LinearGradient is a gradient along the line from Start to End: the color at
// a point is the one at the offset of its orthogonal projection on the line
// (CSS linear-gradient; the style layer converts angles and corner keywords
// into Start and End). Colors outside the line are padded with the first and
// last stop colors, or reflected or repeated (Spread).
//
// Interpolation between stops is done on premultiplied colors (CSS Color 4,
// section 12.3), in the color space Interp. If Start == End the gradient
// paints the last stop's color.
type LinearGradient struct {
	Start, End Point
	Stops      []GradientStop
	Interp     ColorSpace
	// Spread selects how offsets outside [0, 1] are painted; the zero
	// value pads.
	Spread SpreadMode
}

// RadialGradient is a gradient around Center. Radius holds the horizontal and
// vertical radii of the ending shape, an axis-aligned ellipse in local
// coordinates (equal for a circle); the color at a point is the one at the
// offset d, where d is the point's distance to the center divided by the
// radius of the ellipse in its direction (CSS radial-gradient). Points
// outside the ellipse are padded with the last stop color, or take the
// reflected or repeated gradient (Spread).
//
// Interpolation is premultiplied, in color space Interp. If either radius is
// not positive the gradient paints the last stop's color.
type RadialGradient struct {
	Center Point
	Radius Point
	Stops  []GradientStop
	Interp ColorSpace
	// Spread selects how offsets above 1 are painted; the zero value
	// pads.
	Spread SpreadMode
}

// ConicGradient is a gradient sweeping around Center (CSS conic-gradient).
// StartAngle is in radians with the CSS convention: 0 points up (toward -Y)
// and positive angles turn clockwise on screen. Offset 0 is at StartAngle and
// offset 1 is one full turn later.
//
// Interpolation is premultiplied, in color space Interp.
type ConicGradient struct {
	Center     Point
	StartAngle float32
	Stops      []GradientStop
	Interp     ColorSpace
}

// FocalGradient is a two-point conical gradient: a gradient between the
// focal circle (Focal, FocalRadius), at offset 0, and the end circle
// (Center, Radius), at offset 1. It is SVG's radialGradient with fx, fy and
// fr, Canvas's createRadialGradient and COLRv1's PaintRadialGradient.
// Ellipses come from a transform.
//
// The circles C(t) = (Focal + t·(Center - Focal), FocalRadius +
// t·(Radius - FocalRadius)) interpolate the two circles for every real t.
// A point takes the color at offset t of the largest t whose circle C(t)
// passes through it with a radius of 0 or more; offsets beyond [0, 1]
// take the first or last stop color (pad), or the reflected or repeated
// gradient (Spread). Points that no such circle
// passes through are transparent: when the focal circle lies inside the end
// circle (the usual focal gradient) every point has one, otherwise the
// circles sweep a cone and the plane outside it is not painted.
//
// Negative radii are treated as 0. If both circles are equal the gradient
// paints nothing. Interpolation is premultiplied, in color space Interp.
type FocalGradient struct {
	Focal       Point
	FocalRadius float32
	Center      Point
	Radius      float32
	Stops       []GradientStop
	Interp      ColorSpace
	// Spread selects how offsets outside [0, 1] are painted; the zero
	// value pads.
	Spread SpreadMode
}

// PatternRepeat selects the axes along which an ImagePattern repeats, with
// Canvas's names.
type PatternRepeat uint8

const (
	// RepeatBoth repeats along both axes ("repeat"). It is the zero value.
	RepeatBoth PatternRepeat = iota
	// RepeatX repeats horizontally only ("repeat-x").
	RepeatX
	// RepeatY repeats vertically only ("repeat-y").
	RepeatY
	// RepeatNone paints the image once ("no-repeat").
	RepeatNone
)

// X reports whether the pattern repeats along the x axis of its space.
func (r PatternRepeat) X() bool { return r == RepeatBoth || r == RepeatX }

// Y reports whether the pattern repeats along the y axis of its space.
func (r PatternRepeat) Y() bool { return r == RepeatBoth || r == RepeatY }

// String returns Canvas's keyword: "repeat", "repeat-x", "repeat-y" or
// "no-repeat".
func (r PatternRepeat) String() string {
	switch r {
	case RepeatBoth:
		return "repeat"
	case RepeatX:
		return "repeat-x"
	case RepeatY:
		return "repeat-y"
	case RepeatNone:
		return "no-repeat"
	}
	return "PatternRepeat(?)"
}

// ImagePattern paints a tiled image: Canvas's createPattern. Pattern space
// is measured in image pixels: the image covers (0, 0) to (Width, Height)
// and, along the axes Repeat says, every translation of it by a multiple of
// its size. Elsewhere the paint is transparent. Transform maps pattern space
// to the local coordinate space of the command, whose origin is therefore
// the pattern's (Canvas: the canvas's origin under the current transform,
// wherever the shape is).
//
// Sampling is DrawImage's, except at the ends: bilinear samples read the
// next tile along a repeated axis and transparent pixels beyond an axis that
// does not repeat. An image painted smaller than its size with SampleLinear
// is sampled from its mip level (Image.Level) whose size is the smallest
// that is not smaller than the size painted, which the rasterizer chooses
// from the transform, so that it does not alias.
//
// The Builder drops commands whose pattern shows nothing: an empty image, a
// Transform that is not finite or is singular (the zero value is: use
// Identity).
type ImagePattern struct {
	Image     *Image
	Repeat    PatternRepeat
	Transform Affine
	Sampling  Sampling
}

// sanitizePaint validates a Paint for the Builder and returns a copy that
// shares no mutable memory with the argument: solid colors are clamped to
// [0, 1], stop slices copied and normalized, with stop alphas clamped and
// stop colors kept in extended sRGB. ok is false if the paint is invalid or paints
// nothing (non-finite geometry or colors, a nil paint, a fully transparent
// solid color).
func sanitizePaint(p Paint) (Paint, bool) {
	switch q := p.(type) {
	case Color:
		if !q.IsFinite() {
			return nil, false
		}
		c := q.Clamp()
		if sameColorBits(c, q) {
			return p, c.A > 0 // the caller's value: no new interface value
		}
		return c, c.A > 0
	case LinearGradient:
		if !q.Start.IsFinite() || !q.End.IsFinite() {
			return nil, false
		}
		var ok bool
		q.Stops, ok = sanitizeStops(q.Stops)
		return q, ok
	case RadialGradient:
		if !q.Center.IsFinite() || !q.Radius.IsFinite() {
			return nil, false
		}
		var ok bool
		q.Stops, ok = sanitizeStops(q.Stops)
		return q, ok
	case ConicGradient:
		if !q.Center.IsFinite() || !finite(q.StartAngle) {
			return nil, false
		}
		var ok bool
		q.Stops, ok = sanitizeStops(q.Stops)
		return q, ok
	case FocalGradient:
		if !q.Focal.IsFinite() || !q.Center.IsFinite() || !finite(q.FocalRadius) || !finite(q.Radius) {
			return nil, false
		}
		q.FocalRadius, q.Radius = max(q.FocalRadius, 0), max(q.Radius, 0)
		if q.Focal == q.Center && q.FocalRadius == q.Radius {
			return nil, false // equal circles: nothing is painted
		}
		var ok bool
		q.Stops, ok = sanitizeStops(q.Stops)
		return q, ok
	case ImagePattern:
		ok := q.Image.w > 0 && q.Image.h > 0 && q.Transform.IsFinite() && q.Transform.Det() != 0
		return p, ok // the caller's value: nothing in it is mutable
	case ListPattern:
		ok := !q.Tile.empty() && q.Transform.IsFinite() && q.Transform.Det() != 0
		return p, ok
	}
	return nil, false
}

// sameColorBits reports whether a and b have the same components, bit for
// bit.
func sameColorBits(a, b Color) bool {
	f := math.Float32bits
	return f(a.R) == f(b.R) && f(a.G) == f(b.G) && f(a.B) == f(b.B) && f(a.A) == f(b.A)
}

func sanitizeStops(stops []GradientStop) ([]GradientStop, bool) {
	out := NormalizeStops(stops) // copies
	if len(out) == 0 {
		return nil, false
	}
	visible := false
	for i := range out {
		if !out[i].Color.IsFinite() {
			return nil, false
		}
		// Stop colors keep their extended sRGB components: gradients
		// interpolate them unclipped and clip each pixel, like Chromium.
		out[i].Color.A = clamp01(out[i].Color.A)
		visible = visible || out[i].Color.A > 0
	}
	return out, visible
}
