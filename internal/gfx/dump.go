package gfx

import (
	"fmt"
	"io"
	"strconv"
	"strings"
)

// String returns the Dump text of the list.
func (d *DisplayList) String() string {
	var sb strings.Builder
	_ = d.Dump(&sb)
	return sb.String()
}

// Dump writes a deterministic, human-readable description of the list: one
// command per line, indented by two spaces per nesting depth, each line
// ending in a newline. Floats use the shortest representation that
// round-trips; colors are 8-bit hex. The format is meant for tests and for
// `tela inspect`, for example:
//
//	PushClipRRect rect=[0,0,100,50] r=8 bounds=[0,0,100,50]
//	  FillRect rect=[0,0,100,50] paint=#ff0000 bounds=[0,0,100,50]
//	PopClip
//
// Pop lines carry no bounds (they equal their push's). Images are shown by
// size, not by ID, and fonts by FontName, not by FontKey, so dumps do not
// depend on creation order. Glyph runs list every glyph as id@(x,y).
func (d *DisplayList) Dump(w io.Writer) error {
	depth := 0
	var sb strings.Builder
	for i, c := range d.cmds {
		sb.Reset()
		if _, ok := popKind(c); ok {
			depth--
		}
		for k := 0; k < depth; k++ {
			sb.WriteString("  ")
		}
		sb.WriteString(c.Name())
		dumpArgs(&sb, c)
		if _, ok := popKind(c); !ok {
			sb.WriteString(" bounds=")
			sb.WriteString(fmtRect(d.bounds[i]))
		}
		sb.WriteByte('\n')
		if _, err := io.WriteString(w, sb.String()); err != nil {
			return err
		}
		if _, ok := pushKind(c); ok {
			depth++
		}
	}
	return nil
}

// writeAttr writes " name=v". Inlined, its calls in dumpArgs would take
// 40 KB of every app: the linker keeps String, and so Dump.
//
//go:noinline
func writeAttr(sb *strings.Builder, name, v string) {
	sb.WriteByte(' ')
	sb.WriteString(name)
	sb.WriteByte('=')
	sb.WriteString(v)
}

func dumpArgs(sb *strings.Builder, c Command) {
	switch c := c.(type) {
	case FillRect:
		writeAttr(sb, "rect", fmtRect(c.Rect))
		writeAttr(sb, "paint", fmtPaint(c.Paint))
	case FillRRect:
		writeAttr(sb, "rect", fmtRect(c.RRect.Rect))
		writeAttr(sb, "r", fmtRadii(c.RRect))
		writeAttr(sb, "paint", fmtPaint(c.Paint))
	case FillPath:
		writeAttr(sb, "path", fmtPath(c.Path))
		writeAttr(sb, "rule", c.Rule.String())
		writeAttr(sb, "paint", fmtPaint(c.Paint))
	case StrokePath:
		writeAttr(sb, "path", fmtPath(c.Path))
		writeAttr(sb, "width", fmtF(c.Style.Width))
		writeAttr(sb, "join", c.Style.Join.String())
		writeAttr(sb, "cap", c.Style.Cap.String())
		if c.Style.MiterLimit != DefaultMiterLimit {
			writeAttr(sb, "miter", fmtF(c.Style.MiterLimit))
		}
		if len(c.Style.Dashes) > 0 {
			writeAttr(sb, "dashes", fmtList(c.Style.Dashes))
			writeAttr(sb, "dashOffset", fmtF(c.Style.DashOffset))
		}
		writeAttr(sb, "paint", fmtPaint(c.Paint))
	case DrawImage:
		writeAttr(sb, "image", fmt.Sprintf("%dx%d", c.Image.w, c.Image.h))
		writeAttr(sb, "src", fmtRect(c.Src))
		writeAttr(sb, "dst", fmtRect(c.Dst))
		writeAttr(sb, "sampling", c.Sampling.String())
	case DrawShadow:
		writeAttr(sb, "rect", fmtRect(c.RRect.Rect))
		writeAttr(sb, "r", fmtRadii(c.RRect))
		writeAttr(sb, "offset", fmtPt(c.Offset))
		writeAttr(sb, "blur", fmtF(c.Blur))
		writeAttr(sb, "spread", fmtF(c.Spread))
		writeAttr(sb, "color", c.Color.String())
		if c.Inset {
			sb.WriteString(" inset")
		}
	case DrawGlyphRun:
		writeAttr(sb, "font", strconv.Quote(c.Font.FontName()))
		writeAttr(sb, "size", fmtF(c.Size))
		writeAttr(sb, "origin", fmtPt(c.Origin))
		writeAttr(sb, "paint", fmtPaint(c.Paint))
		writeAttr(sb, "glyphs", fmtGlyphs(c.Glyphs))
		if c.TextOnly {
			writeAttr(sb, "textOnly", "true")
		}
	case PushClipRect:
		writeAttr(sb, "rect", fmtRect(c.Rect))
	case PushClipRRect:
		writeAttr(sb, "rect", fmtRect(c.RRect.Rect))
		writeAttr(sb, "r", fmtRadii(c.RRect))
	case PushClipPath:
		writeAttr(sb, "path", fmtPath(c.Path))
		writeAttr(sb, "rule", c.Rule.String())
	case PushTransform:
		writeAttr(sb, "affine", fmtList(c.Affine[:]))
	case PushLayer:
		writeAttr(sb, "opacity", fmtF(c.Opacity))
		writeAttr(sb, "blend", c.Blend.String())
		if len(c.Filters) > 0 {
			writeAttr(sb, "filters", fmtFilters(c.Filters))
		}
		if c.Mask.List != nil {
			writeAttr(sb, "mask", fmt.Sprintf("%s(%d cmds %s)", c.Mask.Mode, c.Mask.List.Len(), fmtRect(c.Mask.List.Bounds())))
		}
	case BackdropFilter:
		writeAttr(sb, "rect", fmtRect(c.Shape.Rect))
		writeAttr(sb, "r", fmtRadii(c.Shape))
		writeAttr(sb, "filters", fmtFilters(c.Filters))
		if c.Opacity != 1 {
			writeAttr(sb, "opacity", fmtF(c.Opacity))
		}
	case Marker:
		writeAttr(sb, "id", strconv.FormatUint(uint64(c.ID), 10))
	case Bracket:
		writeAttr(sb, "id", strconv.FormatUint(uint64(c.ID), 10))
	}
}

// fmtF formats a float32 compactly: shortest round-trip form, no exponent,
// no negative zero.
func fmtF(v float32) string {
	if v == 0 {
		return "0"
	}
	return strconv.FormatFloat(float64(v), 'f', -1, 32)
}

func fmtPt(p Point) string { return "(" + fmtF(p.X) + "," + fmtF(p.Y) + ")" }

func fmtRect(r Rect) string {
	return "[" + fmtF(r.X0) + "," + fmtF(r.Y0) + "," + fmtF(r.X1) + "," + fmtF(r.Y1) + "]"
}

func fmtList(v []float32) string {
	parts := make([]string, len(v))
	for i, x := range v {
		parts[i] = fmtF(x)
	}
	return "[" + strings.Join(parts, ",") + "]"
}

// fmtRadii prints one value for a uniform circular RRect ("8"), "8x4" for a
// uniform elliptical one, and the four corners TL/TR/BR/BL joined by '/'
// otherwise.
func fmtRadii(rr RRect) string {
	one := func(p Point) string {
		if p.X == p.Y {
			return fmtF(p.X)
		}
		return fmtF(p.X) + "x" + fmtF(p.Y)
	}
	if rr.IsUniform() {
		return one(rr.Radii[0])
	}
	return one(rr.Radii[0]) + "/" + one(rr.Radii[1]) + "/" + one(rr.Radii[2]) + "/" + one(rr.Radii[3])
}

func fmtPath(p Path) string {
	var sb strings.Builder
	pt := func(q Point) { sb.WriteString(fmtF(q.X) + "," + fmtF(q.Y)) }
	i := 0
	for k, v := range p.verbs {
		if k > 0 {
			sb.WriteByte(' ')
		}
		switch v {
		case MoveTo:
			sb.WriteByte('M')
		case LineTo:
			sb.WriteByte('L')
		case QuadTo:
			sb.WriteByte('Q')
		case CubicTo:
			sb.WriteByte('C')
		case Close:
			sb.WriteByte('Z')
		}
		for j := 0; j < v.NumPoints(); j++ {
			if j > 0 {
				sb.WriteByte(' ')
			}
			pt(p.pts[i])
			i++
		}
	}
	return "{" + sb.String() + "}"
}

// fmtGlyphs prints the glyph count and every glyph as id@(x,y), for example
// "2[36@(0,0) 72@(8.5,0)]".
func fmtGlyphs(gs []Glyph) string {
	var sb strings.Builder
	sb.WriteString(strconv.Itoa(len(gs)))
	sb.WriteByte('[')
	for i, g := range gs {
		if i > 0 {
			sb.WriteByte(' ')
		}
		sb.WriteString(strconv.FormatUint(uint64(g.ID), 10))
		sb.WriteByte('@')
		sb.WriteString(fmtPt(Point{g.X, g.Y}))
	}
	sb.WriteByte(']')
	return sb.String()
}

func fmtStops(stops []GradientStop) string {
	parts := make([]string, len(stops))
	for i, s := range stops {
		parts[i] = fmtF(s.Offset) + ":" + s.Color.String()
	}
	return "[" + strings.Join(parts, " ") + "]"
}

func fmtPaint(p Paint) string {
	switch p := p.(type) {
	case Color:
		return p.String()
	case LinearGradient:
		return "linear(" + fmtPt(p.Start) + "->" + fmtPt(p.End) + " " + p.Interp.String() + fmtSpread(p.Spread) + " " + fmtStops(p.Stops) + ")"
	case RadialGradient:
		return "radial(c=" + fmtPt(p.Center) + " r=" + fmtPt(p.Radius) + " " + p.Interp.String() + fmtSpread(p.Spread) + " " + fmtStops(p.Stops) + ")"
	case ConicGradient:
		return "conic(c=" + fmtPt(p.Center) + " from=" + fmtF(p.StartAngle) + " " + p.Interp.String() + " " + fmtStops(p.Stops) + ")"
	case FocalGradient:
		return "focal(f=" + fmtPt(p.Focal) + " fr=" + fmtF(p.FocalRadius) + " c=" + fmtPt(p.Center) + " r=" + fmtF(p.Radius) +
			" " + p.Interp.String() + fmtSpread(p.Spread) + " " + fmtStops(p.Stops) + ")"
	case ImagePattern:
		return fmt.Sprintf("pattern(%dx%d %s %s %s)", p.Image.w, p.Image.h, p.Repeat, p.Sampling, fmtList(p.Transform[:]))
	case ListPattern:
		return fmt.Sprintf("tile(%sx%s %d commands %s)", fmtF(p.Tile.w), fmtF(p.Tile.h), p.Tile.list.Len(), fmtList(p.Transform[:]))
	}
	return "paint(?)"
}

// fmtSpread returns "" for the default pad, so that the dumps of padded
// gradients do not change, and " reflect" or " repeat" otherwise.
func fmtSpread(s SpreadMode) string {
	if s == SpreadPad {
		return ""
	}
	return " " + s.String()
}

func fmtFilters(fs []Filter) string {
	parts := make([]string, len(fs))
	for i, f := range fs {
		switch f := f.(type) {
		case Blur:
			parts[i] = "blur(" + fmtF(f.StdDev) + ")"
		case DropShadow:
			parts[i] = "drop-shadow(" + fmtPt(f.Offset) + " " + fmtF(f.StdDev) + " " + f.Color.String() + ")"
		case ColorMatrix:
			parts[i] = "matrix" + fmtList(f.M[:])
		case *FilterGraph:
			parts[i] = fmt.Sprintf("graph(%s %d primitives)", fmtRect(f.Region), len(f.Prims))
		}
	}
	return "[" + strings.Join(parts, " ") + "]"
}
