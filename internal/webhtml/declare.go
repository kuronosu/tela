package webhtml

import (
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/kuronosu/tela/internal/anim"
	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/style"
	"github.com/kuronosu/tela/internal/text"
)

// A computed style as CSS declarations.
//
// The styles written here are symbolic (style.Symbols) and computed under a
// parent whose inherited values are marks (unsetParent): what still has the
// mark was not set, and is left to the browser's own inheritance.

// decl is a declaration; an empty value is one that the element inherits.
type decl struct{ prop, value string }

// Marks of the inherited values.
const (
	markEnum    = 255
	markNumber  = -1
	markLines   = text.Decoration(1 << 7)
	markNumeric = text.NumericVariant(1 << 15)
	markFamily  = "\x00"
)

// colorBase is the red of the first symbolic color. The colors after it are
// tokens, and the first is the text color of the parent.
const colorBase = 1000

func symbolColor(i int) gfx.Color { return gfx.Color{R: float32(colorBase + i), A: 1} }

// writer turns values into CSS text.
type writer struct {
	sym    *style.Symbols
	tokens []string // the names of symbolColor(1), (2)...
	parent *style.ComputedStyle
	fonts  *fontSet
	still  bool
	// image returns the CSS image of a background or mask layer that is
	// not a gradient, "" for none.
	image func(l *style.BackgroundLayer) string
}

// unsetParent returns the parent whose inherited values are the marks.
func (w *writer) unsetParent(rtl bool) *style.ComputedStyle {
	inherit := w.sym.Name("1em")
	p := &style.ComputedStyle{Opacity: 1,
		Visibility: markEnum, Cursor: markEnum, PointerEvents: markEnum, UserSelect: markEnum,
		Fill: style.SVGPaint{Kind: markEnum}, Stroke: style.SVGPaint{Kind: markEnum}, StrokeWidth: markNumber,
	}
	p.Caret = style.CaretColor{Set: true, Color: gfx.Color{R: -3}}
	p.Text = style.TextProps{
		Color: symbolColor(0), FontFamily: []string{markFamily}, FontSize: inherit, FontWeight: markNumber,
		FontStyle: markEnum, FontStretch: markNumber, LineHeight: text.LineHeightMultiple(markNumber),
		LetterSpacing: inherit, WordSpacing: inherit, TextAlign: markEnum, TextTransform: markEnum,
		Decoration: style.Decoration{Lines: markLines, Style: markEnum, Color: gfx.Color{R: -3}, Thickness: markNumber, Offset: inherit},
		WhiteSpace: markEnum, WrapStyle: markEnum, WordBreak: markEnum, OverflowWrap: markEnum, Hyphens: markEnum,
		TabSize: markNumber, Numeric: markNumeric, Shadow: []style.Shadow{{Color: gfx.Color{R: -3}}},
	}
	if rtl {
		p.Text.Direction = text.DirectionRTL
	}
	return p
}

// num writes a number with at most five decimals.
func num(v float32) string {
	if v != v || math.IsInf(float64(v), 0) {
		return "0"
	}
	s := strconv.FormatFloat(float64(v), 'f', 5, 32)
	s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	if s == "-0" || s == "" {
		return "0"
	}
	return s
}

// ratio writes a number whole: a line height of 1.33333 is a hair less than
// the 4/3 of the theme, and its lines a 64th of a pixel lower.
func ratio(v float32) string {
	if v != v || math.IsInf(float64(v), 0) {
		return "0"
	}
	return strconv.FormatFloat(float64(v), 'f', -1, 32)
}

// calc makes the inside of a calc() a value.
func calc(s string) string {
	depth := 0
	for _, c := range s {
		switch c {
		case '(':
			depth++
		case ')':
			depth--
		case ' ':
			if depth == 0 {
				return "calc(" + s + ")"
			}
		}
	}
	return s
}

func (w *writer) px(v float32) string {
	if s, ok := w.sym.Text(v); ok {
		return calc(s)
	}
	if n := num(v); n != "0" {
		return n + "px"
	}
	return "0"
}

func (w *writer) lp(v style.LP) string {
	if v.Pct == 0 {
		return w.px(v.Px)
	}
	pct := num(v.Pct) + "%"
	if v.Px == 0 {
		return pct
	}
	s, ok := w.sym.Text(v.Px)
	if !ok {
		s = num(v.Px) + "px"
	}
	return "calc(" + pct + " + " + s + ")"
}

// lp0 is lp for a value whose percentage may be a written zero.
func (w *writer) lp0(v style.LP, zeroPct bool) string {
	if zeroPct && v == (style.LP{}) {
		return "0%"
	}
	return w.lp(v)
}

// dim writes a size; auto is the keyword of DimAuto.
func (w *writer) dim(d style.Dim, auto string) string {
	switch d.Kind {
	case style.DimLength:
		return w.lp0(d.LP, d.ZeroPct)
	case style.DimAuto:
		return auto
	}
	return d.String()
}

// color writes c, an element's color.
func (w *writer) color(c gfx.Color) string {
	if c.R >= colorBase {
		name := "currentcolor"
		if i := int(c.R) - colorBase; i > 0 && i <= len(w.tokens) {
			name = "var(--" + w.tokens[i-1] + ")"
		}
		switch {
		case c.A >= 1:
			return name
		case c.A <= 0:
			return "transparent"
		}
		return "color-mix(in srgb, " + name + " " + num(c.A*100) + "%, transparent)"
	}
	return cssColor(c)
}

// cssColor writes a color of the sRGB space.
func cssColor(c gfx.Color) string {
	c = c.Clamp()
	b := func(v float32) int { return int(v*255 + 0.5) }
	switch {
	case c.A <= 0:
		return "transparent"
	case c.A < 1:
		return "rgb(" + strconv.Itoa(b(c.R)) + " " + strconv.Itoa(b(c.G)) + " " + strconv.Itoa(b(c.B)) + " / " + num(c.A) + ")"
	}
	const hex = "0123456789abcdef"
	s := []byte{'#'}
	for _, v := range [3]int{b(c.R), b(c.G), b(c.B)} {
		s = append(s, hex[v>>4], hex[v&15])
	}
	if s[1] == s[2] && s[3] == s[4] && s[5] == s[6] {
		s = []byte{'#', s[1], s[3], s[5]}
	}
	return string(s)
}

// colorOf writes a color of an element whose text color is cur, which it
// follows when it is the same.
func (w *writer) colorOf(c, cur gfx.Color) string {
	if c == cur {
		return "currentcolor"
	}
	return w.color(c)
}

func (w *writer) shadows(list []style.Shadow, cur gfx.Color, box bool) string {
	if len(list) == 0 {
		return "none"
	}
	out := make([]string, len(list))
	for i, s := range list {
		t := w.px(s.OffsetX) + " " + w.px(s.OffsetY) + " " + w.px(s.Blur)
		if box && s.Spread != 0 {
			t += " " + w.px(s.Spread)
		}
		t += " " + w.colorOf(s.Color, cur)
		if s.Inset {
			t = "inset " + t
		}
		out[i] = t
	}
	return strings.Join(out, ", ")
}

func ms(d time.Duration) string {
	return num(float32(d.Seconds())) + "s"
}

func (w *writer) filter(f *style.FilterSet, cur gfx.Color) string {
	var out []string
	add := func(bit style.FilterMask, name, value string) {
		if f.Set&bit != 0 {
			out = append(out, name+"("+value+")")
		}
	}
	add(style.FilterBlur, "blur", w.px(f.Blur))
	add(style.FilterBrightness, "brightness", num(f.Brightness))
	add(style.FilterContrast, "contrast", num(f.Contrast))
	add(style.FilterGrayscale, "grayscale", num(f.Grayscale))
	add(style.FilterHueRotate, "hue-rotate", num(f.HueRotate)+"deg")
	add(style.FilterInvert, "invert", num(f.Invert))
	add(style.FilterSaturate, "saturate", num(f.Saturate))
	add(style.FilterSepia, "sepia", num(f.Sepia))
	for _, s := range f.DropShadow {
		out = append(out, "drop-shadow("+w.px(s.OffsetX)+" "+w.px(s.OffsetY)+" "+w.px(s.Blur)+" "+w.colorOf(s.Color, cur)+")")
	}
	if len(out) == 0 {
		return "none"
	}
	return strings.Join(out, " ")
}

func (w *writer) gradient(g *style.Gradient, cur gfx.Color) string {
	in := ""
	if g.Interp == gfx.InterpOklab {
		in = "in oklab"
	}
	var head []string
	name := "linear-gradient("
	at := " at " + w.lp(g.CenterX) + " " + w.lp(g.CenterY)
	switch g.Kind {
	case style.GradientLinear:
		dir := num(g.Angle) + "deg"
		switch g.Corner {
		case style.CornerTopRight:
			dir = "to top right"
		case style.CornerBottomRight:
			dir = "to bottom right"
		case style.CornerBottomLeft:
			dir = "to bottom left"
		case style.CornerTopLeft:
			dir = "to top left"
		}
		head = append(head, dir)
	case style.GradientRadial:
		name = "radial-gradient("
		shape := "ellipse"
		if g.Shape == style.ShapeCircle {
			shape = "circle"
		}
		switch g.Size {
		case style.SizeExplicit:
			shape = w.lp(g.Radius[0])
			if g.Shape == style.ShapeEllipse {
				shape += " " + w.lp(g.Radius[1])
			}
		case style.SizeClosestSide:
			shape += " closest-side"
		case style.SizeClosestCorner:
			shape += " closest-corner"
		case style.SizeFarthestSide:
			shape += " farthest-side"
		}
		head = append(head, shape+at)
	case style.GradientConic:
		name = "conic-gradient("
		head = append(head, "from "+num(g.Angle)+"deg"+at)
	}
	if in != "" {
		head = append(head, in)
	}
	parts := []string{strings.Join(head, " ")}
	for _, s := range g.Stops {
		p := w.colorOf(s.Color, cur)
		if s.Pos.Set {
			p += " " + w.lp0(s.Pos.LP, true)
		}
		parts = append(parts, p)
	}
	return name + strings.Join(parts, ", ") + ")"
}

var boxNames = [...]string{"border-box", "padding-box", "content-box", "text"}

func boxName(b style.BackgroundBox) string { return pick(boxNames[:], int(b)) }

func pick(names []string, i int) string {
	if i >= 0 && i < len(names) {
		return names[i]
	}
	return ""
}

// layers writes the images of a background or a mask and what places them.
func (w *writer) layers(ls []style.BackgroundLayer, cur gfx.Color) (image, size, pos, repeat, origin string) {
	if len(ls) == 0 {
		return "none", "auto", "0% 0%", "repeat", ""
	}
	var im, sz, ps, rp, or []string
	for i := range ls {
		l := &ls[i]
		v := ""
		switch {
		case l.Gradient != nil:
			v = w.gradient(l.Gradient, cur)
		case w.image != nil:
			v = w.image(l)
		}
		if v == "" {
			v = "none"
		}
		im = append(im, v)
		switch l.Size.Kind {
		case style.SizeCover:
			v = "cover"
		case style.SizeContain:
			v = "contain"
		case style.SizeLength:
			v = w.dim(l.Size.W, "auto") + " " + w.dim(l.Size.H, "auto")
		default:
			v = "auto"
		}
		sz = append(sz, v)
		ps = append(ps, w.lp0(l.PosX, true)+" "+w.lp0(l.PosY, true))
		rp = append(rp, pick([]string{"repeat", "repeat-x", "repeat-y", "no-repeat", "space", "round"}, int(l.Repeat)))
		or = append(or, boxName(l.Origin))
	}
	return strings.Join(im, ", "), same(sz), same(ps), same(rp), same(or)
}

// same joins the values of layers, or writes one when they are equal: CSS
// repeats it.
func same(v []string) string {
	for _, x := range v[1:] {
		if x != v[0] {
			return strings.Join(v, ", ")
		}
	}
	return v[0]
}

func (w *writer) tracks(l style.TrackList) string {
	if l.IsNone() {
		return "none"
	}
	names := func(sets [][]string, i int) string {
		if i >= len(sets) || len(sets[i]) == 0 {
			return ""
		}
		out := make([]string, len(sets[i]))
		for k, n := range sets[i] {
			out[k] = cssIdent(n)
		}
		return "[" + strings.Join(out, " ") + "] "
	}
	var b strings.Builder
	for i, e := range l.Entries {
		b.WriteString(names(l.LineNames, i))
		if !e.Repeat {
			b.WriteString(w.track(e.Tracks[0]) + " ")
			continue
		}
		switch e.Kind {
		case style.RepeatAutoFill:
			b.WriteString("repeat(auto-fill, ")
		case style.RepeatAutoFit:
			b.WriteString("repeat(auto-fit, ")
		default:
			b.WriteString("repeat(" + strconv.Itoa(e.Count) + ", ")
		}
		var in strings.Builder
		for k, t := range e.Tracks {
			in.WriteString(names(e.LineNames, k) + w.track(t) + " ")
		}
		in.WriteString(names(e.LineNames, len(e.Tracks)))
		b.WriteString(strings.TrimSpace(in.String()) + ") ")
	}
	b.WriteString(names(l.LineNames, len(l.Entries)))
	return strings.TrimSpace(b.String())
}

func (w *writer) track(t style.TrackSize) string {
	switch {
	case t.Min == t.Max:
		return w.breadth(t.Min)
	case t.Min.Kind == style.BreadthAuto && (t.Max.Kind == style.BreadthFr || t.Max.Kind == style.BreadthFitContent):
		return w.breadth(t.Max)
	}
	return "minmax(" + w.breadth(t.Min) + ", " + w.breadth(t.Max) + ")"
}

func (w *writer) breadth(b style.TrackBreadth) string {
	switch b.Kind {
	case style.BreadthLength:
		return w.lp0(b.LP, b.ZeroPct)
	case style.BreadthFitContent:
		return "fit-content(" + w.lp0(b.LP, b.ZeroPct) + ")"
	}
	return b.String()
}

func areas(a style.GridAreas) string {
	if a.IsNone() {
		return "none"
	}
	rows := make([]string, len(a.Template))
	for i, r := range a.Template {
		rows[i] = cssString(r)
	}
	return strings.Join(rows, " ")
}

func placement(p style.GridPlacement) string {
	line := func(g style.GridLine) string {
		if g.Name != "" {
			g.Name = cssIdent(g.Name)
		}
		return g.String()
	}
	return line(p.Start) + " / " + line(p.End)
}

func (w *writer) sizes(ts []style.TrackSize) string {
	if len(ts) == 0 {
		return "auto"
	}
	out := make([]string, len(ts))
	for i, t := range ts {
		out[i] = w.track(t)
	}
	return strings.Join(out, " ")
}

func (w *writer) clipPath(c *style.ClipPath) string {
	v := func(i int) string {
		if i < len(c.Values) {
			return w.lp(c.Values[i])
		}
		return "0"
	}
	radius := func(i int) string {
		switch c.Radius[i] {
		case style.RadiusClosestSide:
			return "closest-side"
		case style.RadiusFarthestSide:
			return "farthest-side"
		}
		return v(i)
	}
	switch c.Shape {
	case style.ClipInset:
		s := v(0) + " " + v(1) + " " + v(2) + " " + v(3)
		for i := 4; i < len(c.Values); i++ {
			if c.Values[i] != (style.LP{}) {
				s += " round " + v(4) + " " + v(6) + " " + v(8) + " " + v(10) + " / " + v(5) + " " + v(7) + " " + v(9) + " " + v(11)
				break
			}
		}
		return "inset(" + s + ")"
	case style.ClipCircle:
		return "circle(" + radius(0) + " at " + v(1) + " " + v(2) + ")"
	case style.ClipEllipse:
		return "ellipse(" + radius(0) + " " + radius(1) + " at " + v(2) + " " + v(3) + ")"
	case style.ClipPolygon:
		s := ""
		if c.Rule == gfx.EvenOdd {
			s = "evenodd, "
		}
		for i := 0; i+1 < len(c.Values); i += 2 {
			if i > 0 {
				s += ", "
			}
			s += v(i) + " " + v(i+1)
		}
		return "polygon(" + s + ")"
	}
	return "none"
}

func (w *writer) paint(p style.SVGPaint) string {
	switch p.Kind {
	case style.SVGPaintNone:
		return "none"
	case style.SVGPaintColor:
		return w.color(p.Color)
	case style.SVGPaintCurrent:
		c := symbolColor(0)
		c.A = p.Color.A
		return w.color(c)
	}
	return ""
}

// transitionNames are the CSS properties of each bit, in order.
var transitionNames = [...]string{
	"color", "background-color", "border-color", "outline-color", "text-decoration-color", "opacity", "box-shadow",
	"transform, translate, scale, rotate", "filter", "backdrop-filter", "width", "height", "padding, margin, gap", "inset",
	"border-radius", "border-width", "font-size", "clip-path", "fill", "stroke", "stroke-width",
}

func transitionProps(p style.TransitionProps) string {
	switch p {
	case style.TransitionNone:
		return "none"
	case style.TransitionAll:
		return "all"
	}
	var out []string
	for i, n := range transitionNames {
		if p&(1<<i) != 0 {
			out = append(out, n)
		}
	}
	return strings.Join(out, ", ")
}

func (w *writer) family(list []string) string {
	if len(list) == 1 && list[0] == markFamily {
		return ""
	}
	if w.fonts != nil {
		list = w.fonts.expand(list)
	}
	out := make([]string, len(list))
	for i, f := range list {
		switch f {
		case "serif", "sans-serif", "monospace", "cursive", "fantasy", "system-ui",
			"ui-serif", "ui-sans-serif", "ui-monospace", "ui-rounded", "emoji", "math", "fangsong":
			out[i] = f
		default:
			out[i] = cssString(f)
		}
	}
	return strings.Join(out, ", ")
}

// cssString writes a quoted string; what could end it, or the style element
// around it, is escaped.
func cssString(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		if r < ' ' || r == '"' || r == '\\' || r == '<' || r == '>' || r == 0x7f {
			b.WriteString("\\" + strconv.FormatInt(int64(r), 16) + " ")
			continue
		}
		b.WriteRune(r)
	}
	b.WriteByte('"')
	return b.String()
}

// cssIdent writes a name, its special characters escaped.
func cssIdent(s string) string {
	var b strings.Builder
	for i, r := range s {
		switch {
		case r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r == '_' || r == '-' || r >= 0x80 || i > 0 && r >= '0' && r <= '9':
			b.WriteRune(r)
		default:
			b.WriteString("\\" + strconv.FormatInt(int64(r), 16) + " ")
		}
	}
	return b.String()
}

var alignItems = [...]string{"normal", "start", "end", "flex-start", "flex-end", "center", "stretch", "baseline", "space-between", "space-around", "space-evenly"}

func alignSelf(a style.Align) string {
	if a == style.AlignAuto {
		return "auto"
	}
	return pick(alignItems[:], int(a))
}

// display is the display of s in a page. A block of Tela keeps its margins
// to itself, as a block formatting context does (flow-root), and an
// out-of-flow box keeps the display that places it in its line.
func display(s *style.ComputedStyle) string {
	d := s.Display
	if s.InlineOrigin {
		switch d {
		case style.DisplayBlock:
			d = style.DisplayInline
		case style.DisplayFlex:
			d = style.DisplayInlineFlex
		case style.DisplayGrid:
			d = style.DisplayInlineGrid
		}
	}
	if s.LineClamp > 0 && d == style.DisplayBlock {
		return "-webkit-box"
	}
	if d == style.DisplayBlock {
		return "flow-root"
	}
	return d.String()
}

// declare writes the style s of an element: always the same properties in
// the same order, so that two styles compare one by one. wrap is the class
// that set the wrapping of its text (text-nowrap), "" for none.
func (w *writer) declare(s *style.ComputedStyle, wrap string) []decl {
	out := make([]decl, 0, 128)
	add := func(prop, value string) { out = append(out, decl{prop, value}) }
	sides := func(prefix, suffix string, v [4]string) {
		for i, side := range [4]string{"top", "right", "bottom", "left"} {
			add(prefix+side+suffix, v[i])
		}
	}
	dims := func(v style.Sides[style.Dim]) [4]string {
		return [4]string{w.dim(v.Top, "auto"), w.dim(v.Right, "auto"), w.dim(v.Bottom, "auto"), w.dim(v.Left, "auto")}
	}
	cur := s.Text.Color

	add("display", display(s))
	add("position", s.Position.String())
	sides("", "", dims(s.Inset))
	z := "auto"
	if s.ZIndex.Explicit {
		z = strconv.Itoa(int(s.ZIndex.Value))
	}
	add("z-index", z)
	add("isolation", map[bool]string{false: "auto", true: "isolate"}[s.Isolate])
	add("overflow-x", s.OverflowX.String())
	add("overflow-y", s.OverflowY.String())
	add("visibility", pick([]string{"visible", "hidden", "collapse"}, int(s.Visibility)))
	add("scroll-behavior", map[bool]string{false: "auto", true: "smooth"}[s.ScrollBehavior == style.ScrollBehaviorSmooth])
	add("overscroll-behavior-x", s.OverscrollX.String())
	add("overscroll-behavior-y", s.OverscrollY.String())
	add("touch-action", s.TouchAction.String())

	add("width", w.dim(s.Width, "auto"))
	add("height", w.dim(s.Height, "auto"))
	add("min-width", w.dim(s.MinWidth, "auto"))
	add("min-height", w.dim(s.MinHeight, "auto"))
	add("max-width", w.dim(s.MaxWidth, "none"))
	add("max-height", w.dim(s.MaxHeight, "none"))
	aspect := "auto"
	if s.AspectRatio != 0 {
		aspect = ratio(s.AspectRatio)
	}
	add("aspect-ratio", aspect)
	sides("margin-", "", dims(s.Margin))
	sides("padding-", "", [4]string{w.lp(s.Padding.Top), w.lp(s.Padding.Right), w.lp(s.Padding.Bottom), w.lp(s.Padding.Left)})

	add("flex-direction", s.FlexDirection.String())
	add("flex-wrap", pick([]string{"nowrap", "wrap", "wrap-reverse"}, int(s.FlexWrap)))
	add("flex-grow", num(s.FlexGrow))
	add("flex-shrink", num(s.FlexShrink))
	add("flex-basis", w.dim(s.FlexBasis, "auto"))
	add("order", strconv.Itoa(int(s.Order)))
	add("align-items", pick(alignItems[:], int(s.AlignItems)))
	add("align-content", pick(alignItems[:], int(s.AlignContent)))
	add("align-self", alignSelf(s.AlignSelf))
	add("justify-content", pick(alignItems[:], int(s.JustifyContent)))
	add("justify-items", pick(alignItems[:], int(s.JustifyItems)))
	add("justify-self", alignSelf(s.JustifySelf))
	add("row-gap", w.lp(s.RowGap))
	add("column-gap", w.lp(s.ColumnGap))
	add("grid-template-columns", w.tracks(s.GridTemplateColumns))
	add("grid-template-rows", w.tracks(s.GridTemplateRows))
	add("grid-template-areas", areas(s.GridTemplateAreas))
	add("grid-auto-columns", w.sizes(s.GridAutoColumns))
	add("grid-auto-rows", w.sizes(s.GridAutoRows))
	add("grid-auto-flow", s.GridAutoFlow.String())
	add("grid-column", placement(s.GridColumn))
	add("grid-row", placement(s.GridRow))

	add("background-color", w.color(s.BackgroundColor))
	im, sz, ps, rp, or := w.layers(s.Backgrounds, cur)
	add("background-image", im)
	add("background-size", sz)
	add("background-position", ps)
	add("background-repeat", rp)
	if or == "" {
		or = "padding-box"
	}
	add("background-origin", or)
	add("background-clip", boxName(s.BackgroundClip))
	add("background-blend-mode", s.BackgroundBlend.String())

	borders := [4]*style.Border{&s.Border.Top, &s.Border.Right, &s.Border.Bottom, &s.Border.Left}
	var bw, bs, bc [4]string
	for i, b := range borders {
		bw[i], bs[i], bc[i] = w.px(b.Width), pick(borderStyles[:], int(b.Style)), w.colorOf(b.Color, cur)
	}
	sides("border-", "-width", bw)
	sides("border-", "-style", bs)
	sides("border-", "-color", bc)
	add("border-top-left-radius", w.lp(s.Radius.TopLeft))
	add("border-top-right-radius", w.lp(s.Radius.TopRight))
	add("border-bottom-right-radius", w.lp(s.Radius.BottomRight))
	add("border-bottom-left-radius", w.lp(s.Radius.BottomLeft))
	add("outline-style", pick(borderStyles[:], int(s.Outline.Style)))
	add("outline-width", w.px(s.Outline.Width))
	add("outline-color", w.colorOf(s.Outline.Color, cur))
	add("outline-offset", w.px(s.Outline.Offset))

	add("box-shadow", w.shadows(s.BoxShadows, cur, true))
	add("opacity", num(s.Opacity))
	add("mix-blend-mode", s.MixBlendMode.String())
	add("filter", w.filter(&s.Filter, cur))
	add("backdrop-filter", w.filter(&s.BackdropFilter, cur))
	add("clip-path", w.clipPath(&s.ClipPath))
	im, sz, ps, rp, or = w.layers(s.Mask.Layers, cur)
	add("mask-image", im)
	add("mask-size", sz)
	add("mask-position", ps)
	add("mask-repeat", rp)
	if or == "" {
		or = "border-box"
	}
	add("mask-origin", or)
	clip := boxName(s.Mask.Clip)
	if s.Mask.NoClip {
		clip = "no-clip"
	}
	add("mask-clip", clip)
	add("mask-mode", pick([]string{"match-source", "alpha", "luminance"}, int(s.Mask.Mode)))
	add("mask-composite", pick([]string{"add", "subtract", "intersect", "exclude"}, int(s.Mask.Composite)))

	add("fill", w.paint(s.Fill))
	add("stroke", w.paint(s.Stroke))
	sw := ""
	if s.StrokeWidthSet {
		sw = num(s.StrokeWidth)
		if t, ok := w.sym.Text(s.StrokeWidth); ok {
			sw = calc(t)
		}
	}
	add("stroke-width", sw)
	add("object-fit", s.ObjectFit.String())
	add("object-position", w.lp0(s.ObjectPosX, true)+" "+w.lp0(s.ObjectPosY, true))

	w.motion(s, add)

	add("break-before", s.BreakBefore.String())
	add("break-after", s.BreakAfter.String())
	add("break-inside", s.BreakInside.String())
	cursor := ""
	if s.Cursor != markEnum {
		cursor = s.Cursor.String()
	}
	add("cursor", cursor)
	add("pointer-events", pick([]string{"auto", "none"}, int(s.PointerEvents)))
	add("user-select", pick([]string{"auto", "none", "text", "all"}, int(s.UserSelect)))

	w.text(&s.Text, wrap, add)
	add("text-overflow", pick([]string{"clip", "ellipsis"}, int(s.TextOverflow)))
	clamp := "none"
	if s.LineClamp > 0 {
		clamp = strconv.Itoa(s.LineClamp)
	}
	add("-webkit-line-clamp", clamp)
	add("vertical-align", pick([]string{"baseline", "middle", "text-top", "text-bottom", "top", "bottom"}, int(s.VerticalAlign)))
	caret := ""
	if s.Caret.Color.R != -3 {
		caret = "auto"
		if s.Caret.Set {
			caret = w.colorOf(s.Caret.Color, cur)
		}
	}
	add("caret-color", caret)
	add("field-sizing", pick([]string{"fixed", "content"}, int(s.FieldSizing)))
	return out
}

var borderStyles = [...]string{"none", "solid", "dashed", "dotted", "double", "hidden"}

// motion adds the transform, transition and animation of s.
func (w *writer) motion(s *style.ComputedStyle, add func(prop, value string)) {
	t := &s.Transform
	translate, rotate, scale, skew := "none", "none", "none", "none"
	if t.TranslateX != (style.LP{}) || t.TranslateY != (style.LP{}) {
		translate = w.lp(t.TranslateX) + " " + w.lp(t.TranslateY)
	}
	if t.Rotate != 0 {
		rotate = num(t.Rotate) + "deg"
	}
	if t.ScaleX != 1 || t.ScaleY != 1 {
		scale = num(t.ScaleX) + " " + num(t.ScaleY)
	}
	if t.SkewX != 0 || t.SkewY != 0 {
		skew = "skewX(" + num(t.SkewX) + "deg) skewY(" + num(t.SkewY) + "deg)"
	}
	add("translate", translate)
	add("rotate", rotate)
	add("scale", scale)
	add("transform", skew)
	add("will-change", map[bool]string{false: "auto", true: "transform"}[s.WillChange])
	add("transform-origin", w.lp0(t.OriginX, true)+" "+w.lp0(t.OriginY, true))

	tr := &s.Transition
	dur, timing, delay := "0s", "ease", "0s"
	if tr.Properties != 0 {
		dur, timing, delay = ms(tr.Duration), bezier(tr.Timing), ms(tr.Delay)
	}
	add("transition-property", transitionProps(tr.Properties))
	add("transition-duration", dur)
	add("transition-timing-function", timing)
	add("transition-delay", delay)

	spec, err := anim.ParseSpec(s.Animation)
	runs := err == nil && keyframes[spec.Name] != "" && (!w.still || spec.Endless()) && !strings.ContainsAny(s.Animation, ";{}<>\"'\\")
	name := "none"
	if runs {
		name = animation(s.Animation, spec.Name)
	}
	add("animation", name)
	p := &s.AnimProps
	long := func(bit style.AnimationLonghand, prop, value string) {
		if p.Set&bit == 0 || !runs {
			value = ""
		}
		add(prop, value)
	}
	long(style.AnimDuration, "animation-duration", ms(p.Duration))
	long(style.AnimTiming, "animation-timing-function", bezier(p.Timing))
	count := "infinite"
	if !math.IsInf(p.Iterations, 0) {
		count = num(float32(p.Iterations))
	}
	long(style.AnimIterations, "animation-iteration-count", count)
	long(style.AnimDirection, "animation-direction", p.Direction)
	long(style.AnimFillMode, "animation-fill-mode", p.Fill)
	long(style.AnimPlayState, "animation-play-state", map[bool]string{false: "running", true: "paused"}[p.Paused])
	d := ""
	if s.AnimationDelaySet && runs {
		d = ms(s.AnimationDelay)
	}
	add("animation-delay", d)
}

// animation writes the animation shorthand s, which ParseSpec read, with the
// name of its keyframes first.
func animation(s, name string) string {
	out := []string{cssIdent(name)}
	for _, f := range strings.Fields(strings.ReplaceAll(s, ", ", ",")) {
		if f != name {
			out = append(out, f)
		}
	}
	return strings.Join(out, " ")
}

func bezier(b style.CubicBezier) string {
	switch b {
	case style.CubicBezier{X2: 1, Y2: 1}:
		return "linear"
	case style.CubicBezier{X1: 0.25, Y1: 0.1, X2: 0.25, Y2: 1}:
		return "ease"
	}
	return "cubic-bezier(" + num(b.X1) + ", " + num(b.Y1) + ", " + num(b.X2) + ", " + num(b.Y2) + ")"
}

// text adds the inherited text properties of t.
func (w *writer) text(t *style.TextProps, wrap string, add func(prop, value string)) {
	set := func(prop, value string, unset bool) {
		if unset {
			value = ""
		}
		add(prop, value)
	}
	p := &w.parent.Text
	set("color", w.color(t.Color), t.Color == p.Color)
	add("font-family", w.family(t.FontFamily))
	set("font-size", w.px(t.FontSize), t.FontSize == p.FontSize)
	set("font-weight", num(t.FontWeight), t.FontWeight == markNumber)
	add("font-style", pick([]string{"normal", "italic", "oblique"}, int(t.FontStyle)))
	set("font-stretch", num(t.FontStretch)+"%", t.FontStretch == markNumber)
	lh := "normal"
	switch t.LineHeight.Kind {
	case text.LineHeightScale:
		lh = ratio(t.LineHeight.Value)
	case text.LineHeightPx:
		lh = w.px(t.LineHeight.Value)
		if lh == "0" {
			lh = "0px"
		}
	}
	set("line-height", lh, t.LineHeight == p.LineHeight)
	spacing := func(v float32) string {
		if v == 0 {
			return "normal"
		}
		return w.px(v)
	}
	set("letter-spacing", spacing(t.LetterSpacing), t.LetterSpacing == p.LetterSpacing)
	set("word-spacing", spacing(t.WordSpacing), t.WordSpacing == p.WordSpacing)
	add("text-align", pick([]string{"start", "end", "left", "right", "center", "justify"}, int(t.TextAlign)))
	add("text-transform", pick([]string{"none", "uppercase", "lowercase", "capitalize"}, int(t.TextTransform)))

	d := &t.Decoration
	lines := "none"
	if d.Lines&^markLines != 0 {
		var l []string
		for i, n := range [3]string{"underline", "overline", "line-through"} {
			if d.Lines&(1<<i) != 0 {
				l = append(l, n)
			}
		}
		lines = strings.Join(l, " ")
	}
	set("text-decoration-line", lines, d.Lines == markLines)
	set("text-decoration-style", pick([]string{"solid", "double", "dotted", "dashed", "wavy"}, int(d.Style)), d.Style == markEnum)
	set("text-decoration-color", w.colorOf(d.Color, t.Color), d.Color.R == -3)
	thick := "auto"
	if d.Thickness != 0 {
		thick = w.px(d.Thickness)
	}
	set("text-decoration-thickness", thick, d.Thickness == markNumber)
	offset := "auto"
	if d.OffsetSet {
		offset = w.px(d.Offset)
	}
	set("text-underline-offset", offset, d.Offset == p.Decoration.Offset)

	add("white-space", pick([]string{"normal", "nowrap", "pre", "pre-wrap", "pre-line", "break-spaces"}, int(t.WhiteSpace)))
	tw := ""
	switch {
	case t.WrapStyle == text.TextWrapBalance:
		tw = "balance"
	case t.WrapStyle == text.TextWrapPretty:
		tw = "pretty"
	case t.WhiteSpace == markEnum && wrap != "":
		tw = strings.TrimPrefix(wrap, "text-")
	}
	add("text-wrap", tw)
	add("word-break", pick([]string{"normal", "break-all", "keep-all"}, int(t.WordBreak)))
	add("overflow-wrap", pick([]string{"normal", "break-word", "anywhere"}, int(t.OverflowWrap)))
	add("hyphens", pick([]string{"manual", "none", "auto"}, int(t.Hyphens)))
	set("tab-size", num(t.TabSize), t.TabSize == markNumber)
	numeric := "normal"
	if v := t.Numeric &^ markNumeric; v != 0 {
		var l []string
		for i, n := range [8]string{"ordinal", "slashed-zero", "lining-nums", "oldstyle-nums",
			"proportional-nums", "tabular-nums", "diagonal-fractions", "stacked-fractions"} {
			if v&(1<<i) != 0 {
				l = append(l, n)
			}
		}
		numeric = strings.Join(l, " ")
	}
	set("font-variant-numeric", numeric, t.Numeric == markNumeric)
	set("text-shadow", w.shadows(t.Shadow, t.Color, false), len(t.Shadow) == 1 && t.Shadow[0].Color.R == -3)
}
