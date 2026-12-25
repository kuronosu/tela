package core

import (
	"sort"

	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/style"
	"github.com/kuronosu/tela/internal/text"
)

// Painting of text fields (ADR-069). A field's content is a layer of its
// own (layerField, layer.go) recorded where the field paints its content:
// a frame that only moves the caret, blinks it, changes the selection or
// edits a field whose size does not depend on its text records that layer
// again and nothing else. In it, in order:
//
//   - the selection highlight (focused field, non-empty selection): the
//     selection: background, or Chromium's (over white rgb(51, 103, 209) in
//     an active window, rgb(200, 200, 200) in an inactive one);
//   - the text, or the placeholder while the value is empty;
//   - the selected text again in the selection's text color, clipped to
//     the highlight (Chromium's white in an active window, unless
//     selection: classes set colors);
//   - the IME composition's underline: a solid line under the preedit,
//     thicker under the IME's highlighted range;
//   - the caret (caretShown): one device-pixel-snapped logical pixel wide,
//     the line box tall, in the caret-color (the text color by default);
//   - the drop caret of a drag of text over the field, drawn the same way
//     where the drop would insert (fielddnd.go).
//
// An Input clips its text to its content box horizontally (the inner
// editor of Chromium) and paints it moved by its horizontal scroll, its
// line centered vertically; a Textarea's text is painted in its scroll
// container's content layer, clipped by its overflow clip.

// Chromium's default selection colors (headless Chromium 159 on Linux). The
// backgrounds are those over white: what is behind shows through.
var (
	selectionActiveBg   = blendWithWhite(gfx.RGB8(51, 103, 209))
	selectionActiveFg   = gfx.White
	selectionInactiveBg = blendWithWhite(gfx.RGB8(200, 200, 200))
	selectionInactiveFg = gfx.RGB8(50, 50, 50)
)

// blendWithWhite returns the translucent color that is c over white
// (Chromium's Color::BlendWithWhite): the most transparent one from 0.6 to 0.8
// that can be, or the nearest one at 0.8. A translucent c is returned as it
// is.
func blendWithWhite(c gfx.Color) gfx.Color {
	if c.A < 1 {
		return c
	}
	for a := 153; ; a += 17 {
		k := float32(a) / 255
		out := gfx.Color{R: (c.R - (1 - k)) / k, G: (c.G - (1 - k)) / k, B: (c.B - (1 - k)) / k, A: k}
		if min(out.R, out.G, out.B) >= -0.5/255 || a == 204 {
			out.R, out.G, out.B = max(out.R, 0), max(out.G, 0), max(out.B, 0)
			return out
		}
	}
}

// paintField records the content of text field bx in its layer.
// The layer keeps the interest rect of the list it is in (unbounded where
// that list culls nothing), by which its recordings cull its lines too.
func (p *painter) paintField(bx *Box) {
	interest := unbounded
	if p.cull {
		interest = p.interest
	}
	l, kept := p.openLayer(layerField, bx, p.space, nil, nil)
	if kept {
		return
	}
	l.interest = interest
	p.dep(bx)
	p.drawField(bx, interest)
	p.closeLayer()
}

// selectionColors returns the selection's background and text paints for
// a field with style cs; a nil text paint keeps the text's colors.
func (t *Tree) selectionColors(cs *style.ComputedStyle) (bg gfx.Color, fg gfx.Paint) {
	bg, fgc := selectionActiveBg, selectionActiveFg
	if !t.foc.window {
		bg, fgc = selectionInactiveBg, selectionInactiveFg
	}
	fg = fgc
	if sel := cs.Selection; sel != nil {
		fg = nil
		if sel.HasBackground {
			bg = sel.Background
		}
		if sel.HasColor {
			fg = sel.Color
		}
	}
	return bg, fg
}

// drawField draws the content of text field bx (see the comment at the top
// of fieldpaint.go). Both callers check that bx has a field. Only the
// lines whose ink can meet interest (the interest rect of the field's
// layer: what can be visible until it is recorded in full again, layer.go)
// are painted, so that a caret blink or a keystroke in a long Textarea
// paints a few screens of it, and the selected text only the lines whose
// ink can meet each selection rectangle.
func (p *painter) drawField(bx *Box, interest gfx.Rect) {
	f := bx.fld
	f.paintDirty = false
	t := p.t
	cs := bx.pcs
	if cs == nil || cs.Visibility != style.VisibilityVisible {
		return
	}
	lay := f.layout()
	if lay == nil {
		return
	}
	l := bx.ld.Layout()
	ox, oy := f.textOrigin()
	origin := gfx.Point{X: bx.u.X0 + ox, Y: bx.u.Y0 + oy}
	scale := float32(p.scale)
	clipped := false
	if !f.multi {
		c, pad := contentRect(bx.u, l), paddingRect(bx.u, l)
		p.b.PushClipRect(gfx.Rect{X0: c.X0, Y0: pad.Y0, X1: c.X1, Y1: pad.Y1})
		clipped = true
	}
	focused := t.foc.el == f.el
	sel := f.ed.Selection()
	var rects []gfx.Rect
	var fg gfx.Paint
	// During a composition the IME's highlighted range is the thick
	// underline, not a selection (Chromium).
	if focused && !sel.IsCollapsed() && !f.ed.Composing() {
		var bg gfx.Color
		bg, fg = t.selectionColors(cs)
		all := lay.SelectionRects(sel, nil)
		rects = all[:0]
		for _, r := range all {
			// Snapped like box edges (Blink snaps selection rects too):
			// the rectangles of consecutive lines share an edge, which at
			// a fractional scale falls inside a device pixel, and two
			// anti-aliased halves there would leave a light seam.
			if r = p.snapRect(r.Translate(origin.X, origin.Y)); r.Intersects(interest) {
				p.b.FillRect(r, bg)
				rects = append(rects, r)
			}
		}
	}
	// Glyphs overhang their line boxes (ascenders, accents, emoji): a line
	// is painted where its box grown by twice the font size can meet the
	// area, as paragraph.inkRect bounds the ink of a paragraph.
	m := 2*f.ts.Size + 1
	if f.ed.RawValue() == "" {
		if ph := f.placeholder(cs, f.textWidth()); ph != nil {
			ph.PaintScaled(p.b, gfx.Point{X: origin.X, Y: origin.Y + f.placeholderDY(lay, ph)}, scale)
		}
	} else {
		i0, i1 := linesIn(lay, origin.Y, interest.Y0, interest.Y1, m)
		lay.PaintLinesWith(p.b, origin, i0, i1, scale, nil)
	}
	if fg != nil {
		for _, r := range rects {
			i0, i1 := linesIn(lay, origin.Y, max(r.Y0, interest.Y0), min(r.Y1, interest.Y1), m)
			if i0 == i1 {
				continue
			}
			p.b.PushClipRect(r)
			lay.PaintLinesWith(p.b, origin, i0, i1, scale, fg)
			p.b.PopClip()
		}
	}
	if comp, ok := f.ed.Composition(); ok && comp.End > comp.Start {
		p.drawComposition(lay, origin, cs, comp.Start, comp.End, comp.CursorStart, comp.CursorEnd)
	}
	if t.caretShown(f) {
		p.drawCaret(lay, origin, cs, sel.Focus)
	}
	if c, ok := t.dropCaret(f); ok {
		p.drawCaret(lay, origin, cs, c)
	}
	if clipped {
		p.b.PopClip()
	}
}

// drawCaret draws a caret at c of lay painted at origin: one snapped
// logical pixel wide, the line box tall, in the caret-color (the text
// color by default). The drop caret of a drag is drawn the same way.
func (p *painter) drawCaret(lay *text.Layout, origin gfx.Point, cs *style.ComputedStyle, cur text.Cursor) {
	c := lay.Caret(cur)
	x := p.snap(origin.X + c.X)
	col := cs.Text.Color
	if cs.Caret.Set {
		col = cs.Caret.Color
	}
	p.b.FillRect(gfx.Rect{X0: x, Y0: origin.Y + c.Top, X1: x + p.snapWidth(caretWidth), Y1: origin.Y + c.Top + c.Height}, col)
}

// drawComposition underlines the preedit [start, end) of lay painted at
// origin: one device pixel under the text, two under the IME's
// highlighted range [hs, he) (when it is not empty), in the text color.
func (p *painter) drawComposition(lay *text.Layout, origin gfx.Point, cs *style.ComputedStyle, start, end, hs, he int) {
	col := cs.Text.Color
	under := func(s, e int, thick float32) {
		rects := lay.SelectionRects(text.NewSelection(text.Cursor{Offset: s}, text.Cursor{Offset: e}), nil)
		for _, r := range rects {
			ln := lay.Line(lineAtTop(lay, r.Y0))
			y := p.snap(origin.Y + ln.Baseline + max(1, ln.Descent/2) - thick/2)
			x0, x1 := origin.X+r.X0, origin.X+r.X1
			if r.Width() > 2 {
				x0, x1 = x0+1, x1-1 // a gap between clauses
			}
			p.b.FillRect(gfx.Rect{X0: x0, Y0: y, X1: x1, Y1: y + thick}, col)
		}
	}
	thin := p.snapWidth(1)
	under(start, end, thin)
	if hs < he && hs >= start && he <= end {
		under(hs, he, p.snapWidth(2))
	}
}

// linesIn returns the lines [i0, i1) of lay, painted with its top at y
// oy, whose boxes grown vertically by m meet the band [y0, y1) (none when
// it is empty). The lines of a layout go from top to bottom.
func linesIn(lay *text.Layout, oy, y0, y1, m float32) (i0, i1 int) {
	if y1 <= y0 {
		return 0, 0
	}
	n := lay.NumLines()
	i0 = sort.Search(n, func(i int) bool {
		ln := lay.Line(i)
		return oy+ln.Top+ln.Height+m > y0
	})
	i1 = i0 + sort.Search(n-i0, func(k int) bool { return oy+lay.Line(i0+k).Top-m >= y1 })
	return i0, i1
}

// lineAtTop returns the line of lay whose top is y (the line of a
// selection rectangle).
func lineAtTop(lay *text.Layout, y float32) int {
	best, bestD := 0, float32(1e30)
	for i := range lay.NumLines() {
		d := lay.Line(i).Top - y
		if d < 0 {
			d = -d
		}
		if d < bestD {
			best, bestD = i, d
		}
	}
	return best
}
