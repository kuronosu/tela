package style

import (
	"errors"
	"fmt"
	"image"

	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/gfx/cssimage"
)

// Gradients are those of package cssimage, which the CSS of an SVG file has
// too.
type (
	Gradient     = cssimage.Gradient
	GradientKind = cssimage.GradientKind
	Corner       = cssimage.Corner
	RadialShape  = cssimage.RadialShape
	RadialSize   = cssimage.RadialSize
	StopPos      = cssimage.StopPos
	ColorStop    = cssimage.ColorStop
)

const (
	GradientLinear = cssimage.GradientLinear
	GradientRadial = cssimage.GradientRadial
	GradientConic  = cssimage.GradientConic

	CornerNone        = cssimage.CornerNone
	CornerTopRight    = cssimage.CornerTopRight
	CornerBottomRight = cssimage.CornerBottomRight
	CornerBottomLeft  = cssimage.CornerBottomLeft
	CornerTopLeft     = cssimage.CornerTopLeft

	ShapeEllipse = cssimage.ShapeEllipse
	ShapeCircle  = cssimage.ShapeCircle

	SizeFarthestCorner = cssimage.SizeFarthestCorner
	SizeClosestSide    = cssimage.SizeClosestSide
	SizeClosestCorner  = cssimage.SizeClosestCorner
	SizeFarthestSide   = cssimage.SizeFarthestSide
	SizeExplicit       = cssimage.SizeExplicit
)

func newGradient(kind GradientKind) Gradient { return cssimage.New(kind) }

// BackgroundBox is a box of the CSS box model: border-box, padding-box,
// content-box or, for background-clip only, text.
type BackgroundBox uint8

const (
	BackgroundBorderBox BackgroundBox = iota
	BackgroundPaddingBox
	BackgroundContentBox
	// BackgroundText clips the background to the text (bg-clip-text).
	BackgroundText
)

// BackgroundSizeKind selects the meaning of a BackgroundSize.
type BackgroundSizeKind uint8

const (
	// SizeAuto is the image's natural size. It is the zero value.
	SizeAutoImage BackgroundSizeKind = iota
	SizeCover
	SizeContain
	// SizeLength uses W and H (a zero Dim is auto).
	SizeLength
)

// BackgroundSize is the CSS background-size.
type BackgroundSize struct {
	Kind BackgroundSizeKind
	W, H Dim
}

// BackgroundRepeat is the CSS background-repeat property.
type BackgroundRepeat = cssimage.Repeat

const (
	RepeatBoth  = cssimage.RepeatBoth
	RepeatX     = cssimage.RepeatX
	RepeatY     = cssimage.RepeatY
	RepeatNone  = cssimage.RepeatNone
	RepeatSpace = cssimage.RepeatSpace
	RepeatRound = cssimage.RepeatRound
)

// BackgroundLayer is one background image layer: a gradient, an image
// named by url() (resolved by core through the assets registered with
// tela.Assets) or a decoded image (tela.BgImage).
type BackgroundLayer struct {
	// Gradient is the image when it is a gradient; nil for URL images.
	Gradient *Gradient
	// URL is the source of an image layer, as written in url().
	URL string
	// Image is a decoded image (tela.BgImage). Its dynamic type need not
	// be comparable: do not compare layers with ==.
	Image  image.Image
	Size   BackgroundSize
	PosX   LP // position of the image in the box; 0% is the top-left corner
	PosY   LP
	Repeat BackgroundRepeat
	Origin BackgroundBox
}

// ---------------------------------------------------------------------
// Parsing of gradient arguments in arbitrary values, such as
// bg-linear-[25deg,red_5%,yellow_60%] or bg-radial-[at_25%_25%].

// gradientParser returns the parser of gradients whose stops have the colors
// and the font size of c, which only the stops need.
func gradientParser(c *pctx) *cssimage.Parser {
	return &cssimage.Parser{
		Color: func(s string) (gfx.Color, error) {
			spec, ok, err := c.colorValue(s)
			if err != nil {
				return gfx.Color{}, err
			}
			if !ok {
				return gfx.Color{}, fmt.Errorf("invalid color %q in the gradient", s)
			}
			if spec.current {
				return gfx.Color{}, errors.New("currentColor in a gradient is only supported through from-current, via-current and to-current")
			}
			return spec.c, nil
		},
		Length: func(s string, along cssimage.Line) (LP, error) {
			root := float32(16)
			if along == cssimage.LineStop {
				root = c.th.RootFontSize
			}
			e, err := parseLengthExpr(s, true)
			if err != nil {
				return LP{}, fmt.Errorf("invalid color stop position %q", s)
			}
			return trackLP(e, root)
		},
		Angle: parseAngle,
	}
}

// parseLinearDirection parses the direction argument of a linear gradient.
func parseLinearDirection(s string, g *Gradient) error {
	return gradientParser(nil).Direction(s, g)
}

// parsePositionPair parses "50% 50%", "top left", "10px 20px", "center".
func parsePositionPair(fields []string) (x, y LP, err error) {
	return gradientParser(nil).Position(fields)
}

// parseRadialPrelude parses "circle", "ellipse closest-side at 25% 25%",
// "at top" and the like into g.
func parseRadialPrelude(s string, g *Gradient) error {
	return gradientParser(nil).RadialPrelude(s, g)
}

// parseGradientList parses the comma separated argument list of an
// arbitrary gradient (the inside of linear-gradient(...) and friends, or of
// bg-linear-[...]).
func parseGradientList(c *pctx, kind GradientKind, inner string) (Gradient, error) {
	g, _, err := parseGradientListIn(c, kind, inner)
	return g, err
}

// parseGradientListIn is parseGradientList that also reports whether the
// prelude named the color space.
func parseGradientListIn(c *pctx, kind GradientKind, inner string) (g Gradient, explicit bool, err error) {
	a, err := gradientParser(c).Gradient(kind, splitTop(inner, ','))
	return a.Gradient, a.Space, err
}
