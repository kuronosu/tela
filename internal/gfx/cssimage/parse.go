package cssimage

import (
	"errors"
	"fmt"
	"strings"

	"github.com/kuronosu/tela/internal/gfx"
)

// Line is what a length is measured along.
type Line uint8

const (
	LineX    Line = iota // the width of the box
	LineY                // its height
	LineStop             // the line, the radius or the turn of a gradient
)

// Parser reads the arguments of the gradient functions of CSS. Its functions
// read the values that the classes of an element and a style sheet write
// differently.
type Parser struct {
	Color func(s string) (gfx.Color, error)
	// Length reads a length or a percentage.
	Length func(s string, along Line) (LP, error)
	Angle  func(s string) (deg float32, ok bool)
	// CSS takes all that a style sheet may write (color hints, angles as the
	// stops of a conic gradient) and rejects what a browser does (a side or a
	// shape twice, a gradient without stops). Without it, the arguments may be
	// a part of a gradient, whose stops other classes give.
	CSS bool
}

// Unsupported is an error about CSS that is valid and Tela does not draw.
type Unsupported string

func (e Unsupported) Error() string { return string(e) }

// Args are the arguments of a gradient function.
type Args struct {
	Gradient
	// Space reports whether they name the color space.
	Space bool
	// Hints are the indices of the stops that are color hints, without a color
	// (Parser.CSS).
	Hints []int
}

// Fields splits s at white space, except inside parentheses and brackets.
func Fields(s string) []string {
	var parts []string
	depth, start := 0, -1
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c == '(' || c == '[':
			depth++
		case c == ')' || c == ']':
			depth--
		case (c == ' ' || c >= '\t' && c <= '\r') && depth == 0:
			if start >= 0 {
				parts = append(parts, s[start:i])
				start = -1
			}
			continue
		}
		if start < 0 {
			start = i
		}
	}
	if start >= 0 {
		parts = append(parts, s[start:])
	}
	return parts
}

// Gradient parses the arguments of a gradient function, split at their commas:
// an optional prelude followed by color stops.
//
// The result interpolates in sRGB unless the prelude says otherwise with
// "in srgb" or "in oklab": that is what CSS does for a gradient without a
// color interpolation method, and what Tailwind v4 emits for its arbitrary
// forms (only its named utilities add "in oklab"; ADR-158).
func (p *Parser) Gradient(kind GradientKind, parts []string) (Args, error) {
	g := Args{Gradient: New(kind)}
	g.Interp = gfx.InterpSRGB
	first := strings.TrimSpace(parts[0])
	hasPrelude := false
	if first != "" {
		rest, space, found, err := extractInterpolation(first)
		if err != nil {
			return g, err
		}
		if found {
			g.Interp, g.Space, hasPrelude = space, true, true
		}
		first = rest
	}
	if first != "" {
		known := false
		var err error
		w := Fields(first)
		switch kind {
		case GradientLinear:
			_, angle := p.Angle(first)
			if known = w[0] == "to" && len(w) > 1 || angle; known {
				err = p.Direction(first, &g.Gradient)
			}
		case GradientRadial:
			if known = p.isRadialPrelude(w); known {
				err = p.RadialPrelude(first, &g.Gradient)
			}
		case GradientConic:
			if known = (w[0] == "from" || w[0] == "at") && len(w) > 1; known {
				err = p.conicPrelude(w, &g.Gradient)
			}
		}
		if err != nil {
			return g, err
		}
		if hasPrelude && !known {
			return g, fmt.Errorf("invalid gradient argument %q next to \"in %s\"; the color space goes with the direction, shape or position, before the first color stop", first, g.Interp)
		}
		hasPrelude = hasPrelude || known
	}
	if hasPrelude {
		parts = parts[1:]
	}
	for _, s := range parts {
		stops, hint, err := p.colorStop(kind, s)
		if err != nil {
			return g, err
		}
		if hint {
			g.Hints = append(g.Hints, len(g.Stops))
		}
		g.Stops = append(g.Stops, stops...)
	}
	if p.CSS {
		if len(g.Stops) == 0 {
			return g, errors.New("a gradient without color stops")
		}
		for i, h := range g.Hints {
			if h == 0 || h == len(g.Stops)-1 || i > 0 && g.Hints[i-1] == h-1 {
				return g, errors.New("a color hint goes between two color stops")
			}
		}
	}
	return g, nil
}

// extractInterpolation removes the color interpolation method ("in srgb",
// "in oklab") from a gradient prelude. CSS allows it before or after the
// direction, shape or position: "to right in oklab", "in srgb to right",
// "circle in oklab at top". Only srgb and oklab are supported; the other
// spaces and the hue methods are an error that says what to use instead.
func extractInterpolation(prelude string) (rest string, space gfx.ColorSpace, found bool, err error) {
	f := Fields(prelude)
	at := -1
	for i, w := range f {
		if w == "in" {
			at = i
			break
		}
	}
	if at < 0 {
		return prelude, 0, false, nil
	}
	if at+1 >= len(f) {
		return "", 0, false, errors.New("\"in\" needs a color space: in srgb or in oklab")
	}
	name := f[at+1]
	switch name {
	case "srgb":
		space = gfx.InterpSRGB
	case "oklab":
		space = gfx.InterpOklab
	case "srgb-linear", "display-p3", "a98-rgb", "prophoto-rgb", "rec2020", "lab", "lch", "oklch", "hsl", "hwb", "xyz", "xyz-d50", "xyz-d65":
		return "", 0, false, Unsupported(fmt.Sprintf("gradients interpolate in srgb or oklab only, not in %s; use \"in srgb\" or \"in oklab\"", name))
	default:
		return "", 0, false, fmt.Errorf("unknown color space %q in the gradient; use \"in srgb\" or \"in oklab\"", name)
	}
	n := 2
	if at+3 < len(f) && f[at+3] == "hue" {
		// "in oklab shorter hue": a hue method only exists for polar spaces.
		return "", 0, false, fmt.Errorf("a hue interpolation method (%s hue) only applies to polar color spaces, which gradients do not support; use \"in %s\" alone", f[at+2], name)
	}
	f = append(f[:at:at], f[at+n:]...)
	return strings.Join(f, " "), space, true, nil
}

// Direction parses the direction of a linear gradient, an angle or "to" and a
// side or a corner, into g.
func (p *Parser) Direction(s string, g *Gradient) error {
	s = strings.TrimSpace(s)
	f := Fields(s)
	if len(f) < 2 || f[0] != "to" {
		a, ok := p.Angle(s)
		if !ok {
			return fmt.Errorf("invalid gradient angle %q; use e.g. \"45deg\" or \"to right\"", s)
		}
		g.Angle = a
		return nil
	}
	var v, hz string
	for _, w := range f[1:] {
		side := &hz
		switch w {
		case "top", "bottom":
			side = &v
		case "left", "right":
		default:
			return fmt.Errorf("invalid gradient direction %q; use e.g. \"to right\" or \"to bottom right\"", s)
		}
		if *side != "" && p.CSS {
			return fmt.Errorf("invalid gradient direction %q", s)
		}
		*side = w
	}
	switch {
	case v == "" && hz == "right":
		g.Angle = 90
	case v == "" && hz == "left":
		g.Angle = 270
	case hz == "" && v == "top":
		g.Angle = 0
	case hz == "" && v == "bottom":
		g.Angle = 180
	case v == "top" && hz == "right":
		g.Corner = CornerTopRight
	case v == "bottom" && hz == "right":
		g.Corner = CornerBottomRight
	case v == "bottom" && hz == "left":
		g.Corner = CornerBottomLeft
	default:
		g.Corner = CornerTopLeft
	}
	return nil
}

// Position parses "50% 50%", "top left", "10px 20px", "center" or
// "right 10px bottom 20%".
func (p *Parser) Position(fields []string) (x, y LP, err error) {
	x, y = PctLP(50), PctLP(50)
	bad := func() (LP, LP, error) {
		return x, y, fmt.Errorf("invalid position %q; use one or two values such as \"top left\" or \"25%% 75%%\"", strings.Join(fields, " "))
	}
	if len(fields) == 4 {
		return p.offsets(fields, bad)
	}
	if len(fields) == 0 || len(fields) > 2 {
		return bad()
	}
	type axis int
	const (
		anyAxis axis = iota
		hor
		ver
	)
	conv := func(w string, along Line) (LP, axis, error) {
		switch w {
		case "left":
			return PctLP(0), hor, nil
		case "right":
			return PctLP(100), hor, nil
		case "top":
			return PctLP(0), ver, nil
		case "bottom":
			return PctLP(100), ver, nil
		case "center":
			return PctLP(50), anyAxis, nil
		}
		lp, err := p.Length(w, along)
		if err != nil {
			return LP{}, anyAxis, fmt.Errorf("invalid position value %q", w)
		}
		switch { // a length is along its own axis: "top 10px" is not CSS
		case !p.CSS:
			return lp, anyAxis, nil
		case along == LineY:
			return lp, ver, nil
		}
		return lp, hor, nil
	}
	a, aa, err := conv(fields[0], LineX)
	if err != nil {
		return x, y, err
	}
	if len(fields) == 1 {
		if aa == ver {
			return PctLP(50), a, nil
		}
		return a, PctLP(50), nil
	}
	b, ba, err := conv(fields[1], LineY)
	if err != nil {
		return x, y, err
	}
	if aa == ver || ba == hor { // "top left": swap
		if aa == hor || ba == ver {
			return x, y, fmt.Errorf("invalid position %q", strings.Join(fields, " "))
		}
		return b, a, nil
	}
	return a, b, nil
}

// offsets parses a position of two sides with an offset each.
func (p *Parser) offsets(f []string, bad func() (LP, LP, error)) (x, y LP, err error) {
	if f[0] == "top" || f[0] == "bottom" {
		f = []string{f[2], f[3], f[0], f[1]}
	}
	side := func(name, near, far, off string, along Line) (LP, bool) {
		lp, err := p.Length(off, along)
		if name == far {
			lp = LP{Px: -lp.Px, Pct: 100 - lp.Pct}
		}
		return lp, err == nil && (name == near || name == far)
	}
	var okX, okY bool
	x, okX = side(f[0], "left", "right", f[1], LineX)
	y, okY = side(f[2], "top", "bottom", f[3], LineY)
	if !okX || !okY {
		return bad()
	}
	return x, y, nil
}

// RadialPrelude parses "circle", "ellipse closest-side at 25% 25%",
// "at top" and the like into g.
func (p *Parser) RadialPrelude(s string, g *Gradient) error {
	f := Fields(s)
	var at []string
	hasAt := false
	for i, w := range f {
		if w == "at" {
			at, hasAt = f[i+1:], true
			f = f[:i]
			break
		}
	}
	shapes, sizes, radii := 0, 0, 0
	for _, w := range f {
		switch w {
		case "circle":
			g.Shape = ShapeCircle
			shapes++
			continue
		case "ellipse":
			g.Shape = ShapeEllipse
			shapes++
			continue
		case "closest-side":
			g.Size = SizeClosestSide
		case "farthest-side":
			g.Size = SizeFarthestSide
		case "closest-corner":
			g.Size = SizeClosestCorner
		case "farthest-corner":
			g.Size = SizeFarthestCorner
		default:
			lp, err := p.Length(w, Line(min(radii, 1)))
			if err != nil {
				return fmt.Errorf("invalid radial gradient argument %q", w)
			}
			g.Size = SizeExplicit
			g.Radius[min(radii, 1)] = lp
			radii++
			if p.CSS && w[0] == '-' { // (That of a calc() is 0.)
				return fmt.Errorf("a radius cannot be negative: %q", w)
			}
			continue
		}
		sizes++
	}
	if p.CSS {
		circle, one := g.Shape == ShapeCircle, radii == 1
		if shapes > 1 || sizes > 1 || radii > 2 || sizes > 0 && radii > 0 || radii == 2 && circle || one && (shapes > 0 && !circle || g.Radius[0].Pct != 0) {
			return fmt.Errorf("invalid radial gradient argument %q", s)
		}
		if one {
			g.Shape = ShapeCircle
		}
	}
	if g.Size == SizeExplicit && g.Radius[1] == (LP{}) && !p.CSS {
		g.Radius[1] = g.Radius[0]
		if g.Shape == ShapeEllipse && g.Radius[0].Pct == 0 && g.Radius[0].Px != 0 {
			// A single length is a circle's radius.
			g.Shape = ShapeCircle
		}
	}
	if hasAt {
		x, y, err := p.Position(at)
		if err != nil {
			return err
		}
		g.CenterX, g.CenterY = x, y
	}
	return nil
}

func (p *Parser) isRadialPrelude(w []string) bool {
	switch w[0] {
	case "circle", "ellipse", "closest-side", "farthest-side", "closest-corner", "farthest-corner", "at":
		return true
	}
	if len(w) > 1 || p.CSS {
		_, err := p.Length(w[0], LineX)
		return err == nil
	}
	return false
}

// conicPrelude parses "from 45deg at 50% 50%", split in f.
func (p *Parser) conicPrelude(f []string, g *Gradient) error {
	for i := 0; i < len(f); i++ {
		switch {
		case f[i] == "from" && (i == 0 || !p.CSS):
			if i+1 >= len(f) {
				return errors.New("\"from\" needs an angle: from 45deg")
			}
			a, ok := p.Angle(f[i+1])
			if !ok {
				return fmt.Errorf("invalid conic gradient angle %q", f[i+1])
			}
			g.Angle = a
			i++
		case f[i] == "at":
			x, y, err := p.Position(f[i+1:])
			if err != nil {
				return err
			}
			g.CenterX, g.CenterY = x, y
			return nil
		default:
			return fmt.Errorf("invalid conic gradient argument %q; use \"from <angle>\" and \"at <position>\"", f[i])
		}
	}
	return nil
}

// colorStop parses "red 10%", "#fff", "rgb(0 0 0 / 50%) 20% 40%". A stop with
// two positions yields two stops, and a color hint (CSS) one.
func (p *Parser) colorStop(kind GradientKind, s string) (stops []ColorStop, hint bool, err error) {
	f := Fields(s)
	if len(f) == 0 {
		return nil, false, errors.New("empty color stop")
	}
	position := func(w string) (StopPos, error) {
		if p.CSS && kind == GradientConic {
			if deg, ok := p.Angle(w); ok {
				return StopPos{Set: true, LP: PctLP(deg / 3.6)}, nil
			}
		}
		lp, err := p.Length(w, LineStop)
		if err == nil && p.CSS && kind == GradientConic && lp.Px != 0 {
			err = fmt.Errorf("a length in a conic gradient: %q", w)
		}
		return StopPos{Set: true, LP: lp}, err
	}
	if p.CSS && len(f) == 1 {
		if pos, err := position(f[0]); err == nil {
			return []ColorStop{{Pos: pos}}, true, nil
		}
	}
	c, err := p.Color(f[0])
	if err != nil {
		return nil, false, err
	}
	for _, w := range f[1:] {
		pos, err := position(w)
		if err != nil {
			return nil, false, err
		}
		stops = append(stops, ColorStop{c, pos})
	}
	if len(stops) == 0 {
		stops = []ColorStop{{Color: c}}
	}
	if len(stops) > 2 {
		return nil, false, fmt.Errorf("a color stop takes at most two positions, got %q", s)
	}
	return stops, false, nil
}
