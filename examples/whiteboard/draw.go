package main

import (
	"math"
	"strconv"
	"time"

	"github.com/kuronosu/tela"
)

// What the canvases draw. There is one for each thing that moves by itself, so
// that someone's cursor does not have the whole board drawn again: the paper,
// the items, the marks (what is selected, and the others' cursors) and the
// rulers. They read tela.Values, and no component builds for them.

// painter keeps what is slow to work out from one draw to the next. Only draw
// functions use it, which run one after another.
type painter struct {
	drawings map[string]*drawing // by the ID of the item
	cursors  map[int]pt          // by the ID of the person, where theirs is drawn
}

func newPainter() *painter {
	return &painter{drawings: map[string]*drawing{}, cursors: map[int]pt{}}
}

// drawing is what an item looks like, from its corner. Items never change, so
// the address of one says whether it is still that.
type drawing struct {
	of    *Item
	gap   float64      // of a line, how far apart its points are: see gapOf
	path  *tela.Path2D // of a line, the frame of a shape, or the paper of a note
	head  *tela.Path2D // of an arrow
	holes *tela.Path2D // the punches of a note
	lines []string     // of the text; nil until they are needed
}

// gapOf returns how far apart the points of a line have to be, in units, to
// count at a zoom. Closer ones are not seen and cost as much. It is one of a
// few numbers, for a line not to be made again at each step of a zoom.
func gapOf(zoom float64) float64 {
	gap := 1.5
	for gap*zoom < .75 {
		gap *= 2
	}
	return gap
}

func (p *painter) drawing(it *Item, zoom float64) *drawing {
	d, gap := p.drawings[it.ID], gapOf(zoom)
	switch {
	case d == nil, it.Kind == KindPen && d.gap != gap:
	case d.of == it:
		return d
	case d.of.Kind == it.Kind && d.of.W == it.W && d.of.H == it.H && d.of.Text == it.Text && d.of.Font == it.Font &&
		len(d.of.Points) == len(it.Points) && (len(it.Points) == 0 || &d.of.Points[0] == &it.Points[0]):
		d.of = it // it was moved, or got another tone
		return d
	}
	d = &drawing{of: it, gap: gap, path: new(tela.Path2D)}
	switch it.Kind {
	case KindNote:
		const cut = 18
		d.path.MoveTo(cut, 0)
		d.path.LineTo(it.W, 0)
		d.path.LineTo(it.W, it.H)
		d.path.LineTo(0, it.H)
		d.path.LineTo(0, cut)
		d.path.ClosePath()
		d.holes = punches(it)
	case KindRect:
		d.path.Rect(0, 0, it.W, it.H)
	case KindEllipse:
		d.path.Ellipse(it.W/2, it.H/2, it.W/2, it.H/2, 0, 0, 2*math.Pi)
	case KindPen:
		smooth(d.path, it.Points, gap)
	case KindArrow:
		x0, y0 := it.Points.At(0)
		cx, cy := it.Points.At(1)
		x1, y1 := it.Points.At(2)
		d.path.MoveTo(x0, y0)
		d.path.QuadraticCurveTo(cx, cy, x1, y1)
		a, size := math.Atan2(y1-cy, x1-cx), 7+2*it.Line
		d.head = new(tela.Path2D)
		d.head.MoveTo(x1-size*math.Cos(a-.5), y1-size*math.Sin(a-.5))
		d.head.LineTo(x1, y1)
		d.head.LineTo(x1-size*math.Cos(a+.5), y1-size*math.Sin(a+.5))
	}
	p.drawings[it.ID] = d
	return d
}

// smooth draws a line of the pen as curves that go through the middle of each
// two points, so that it has no corners however far apart a fast hand left
// them. It leaves out points that are nearer than gap to the one before.
func smooth(path *tela.Path2D, points Points, gap float64) {
	x, y := points.At(0)
	path.MoveTo(x, y)
	last, n := pt{x, y}, 0
	for i := 1; i < points.Len(); i++ {
		x, y = points.At(i)
		next := pt{x, y}
		if next.distance(last) < gap && i < points.Len()-1 {
			continue
		}
		if n++; n > 1 {
			to := middle(last, next)
			path.QuadraticCurveTo(last.X, last.Y, to.X, to.Y)
		}
		last = next
	}
	path.LineTo(last.X, last.Y) // of a single point, a dot
}

// punches are the holes of a card: three bits of each of its first letters.
func punches(it *Item) *tela.Path2D {
	const step, foot = 9.4, 37
	path := new(tela.Path2D)
	x := 14.
	for _, r := range it.Text {
		if x+step > it.W-8 {
			break
		}
		for bit := range 3 {
			if r>>bit&1 == 1 {
				path.Rect(x, it.H-foot+float64(bit)*9, 4.4, 6.4)
			}
		}
		x += step
	}
	return path
}

// drawPaper draws the grid. Lines that zooming out brings together fade, and a
// coarser grid takes over. They are rectangles and no path: one path of the
// whole window, new at each move, is slow to work out.
func drawPaper(c *tela.Canvas, v View) {
	if v.Zoom == 0 {
		return // before the board is here
	}
	step := gridStep(v.Zoom) * v.Zoom
	paper, ink := c.Color("background"), c.Color("grid")
	lines := func(step float64, strength float32) {
		// A color between both and not a transparent one, which would be darker
		// where two lines cross.
		// The conversions keep the pixels the same on arm64, which would round
		// each product and sum once.
		c.FillStyle = tela.Color{R: paper.R + float32((ink.R-paper.R)*strength), G: paper.G + float32((ink.G-paper.G)*strength),
			B: paper.B + float32((ink.B-paper.B)*strength), A: 1}
		for x := math.Mod(v.X, step); x < c.Width; x += step {
			c.FillRect(math.Round(x), 0, 1, c.Height)
		}
		for y := math.Mod(v.Y, step); y < c.Height; y += step {
			c.FillRect(0, math.Round(y), c.Width, 1)
		}
	}
	lines(step, .45*float32(min((step-10)/14, 1)))
	lines(5*step, 1)
}

// colors are the theme's, looked up once for a draw.
type colors struct {
	line, note               [tones]tela.Color
	ink, paper, noteInk, dim tela.Color
}

func colorsOf(c *tela.Canvas) *colors {
	k := &colors{ink: c.Color("foreground"), paper: c.Color("background"), noteInk: c.Color("note-ink")}
	k.dim = k.noteInk.WithAlpha(.8)
	for i, name := range toneNames {
		k.line[i], k.note[i] = c.Color("line-"+name), c.Color("note-"+name)
	}
	return k
}

// drawItems draws the items that a sheet has. Of the one that is being
// written, the text is the editor's, and those under the eraser are faint.
func (p *painter) drawItems(c *tela.Canvas, items []*Item, d sheet, writing string, erased map[string]bool) {
	if len(p.drawings) > 2*len(items)+100 { // most of them are of items that are gone
		clear(p.drawings)
	}
	k := colorsOf(c)
	if d.On.Zoom == 0 {
		return
	}
	v, seen := d.On.pan(pt{spare, spare}), d.has(c.Width-2*spare, c.Height-2*spare)
	c.Translate(v.X, v.Y)
	c.Scale(v.Zoom, v.Zoom)
	c.LineCap, c.LineJoin = tela.CapRound, tela.JoinRound
	for _, it := range items {
		// The shadow of a note and the width of a line are outside its box.
		if !seen.meets(it.Box().grow(8 + it.Line)) {
			continue
		}
		c.Save()
		if erased[it.ID] {
			c.GlobalAlpha = .25
		}
		c.Translate(it.X, it.Y)
		p.drawItem(c, k, it, v.Zoom, d.At.Zoom, it.ID == writing)
		c.Restore()
	}
}

func (p *painter) drawItem(c *tela.Canvas, k *colors, it *Item, scale, zoom float64, writing bool) {
	d := p.drawing(it, zoom)
	line := k.line[it.Tone]
	c.StrokeStyle, c.LineWidth = line, it.Line
	text := line
	switch it.Kind {
	case KindNote:
		text = k.noteInk
		c.FillStyle = k.note[it.Tone]
		if zoom > .3 { // smaller, nobody sees the shadow
			c.ShadowColor, c.ShadowBlur, c.ShadowOffsetY = tela.Black.WithAlpha(.16), 5*scale, 2*scale
		}
		c.FillPath(d.path)
		c.ShadowColor = tela.Transparent
	case KindRect, KindEllipse:
		if it.Fill {
			text = k.paper
			c.FillStyle = line
			c.FillPath(d.path)
		}
		c.StrokePath(d.path)
	case KindPen:
		c.StrokePath(d.path)
	case KindArrow: // a seam
		if it.Line*zoom > .6 { // smaller, its stitches run together
			c.SetLineDash(4.5*it.Line, 3*it.Line)
		}
		c.StrokePath(d.path)
		c.SetLineDash()
		c.StrokePath(d.head)
	}
	if it.Text == "" || !it.hasText() {
		return
	}
	l := it.setting()
	if l.Size*zoom < 3 {
		return // too small to be letters
	}
	area, centered := it.textArea()
	c.Font = tela.CanvasFont{Size: l.Size, Weight: l.Weight}
	c.LetterSpacing = l.Spacing
	if d.lines == nil {
		d.lines = wrap(it.Text, area.W, func(s string) float64 { return c.MeasureText(s).Width })
	}
	lines := d.lines
	if it.Kind == KindNote {
		// The holes are for a note that leaves room for them.
		if area.Y+float64(len(lines))*l.Line < it.H-40 {
			c.FillStyle = k.dim
			c.FillPath(d.holes)
		}
		lines = lines[:min(len(lines), max(int((it.H-area.Y)/l.Line), 0))]
	}
	if writing {
		return
	}
	x, y := area.X, area.Y+l.baseline(c.MeasureText("x"))
	if centered {
		c.TextAlign = tela.TextAlignCenter
		x += area.W / 2
		y += max(area.H-float64(len(lines))*l.Line, 0) / 2 // as the field
	}
	c.FillStyle = text
	for i, s := range lines {
		c.FillText(s, x, y+float64(i)*l.Line)
	}
}

// The marks of a selection, in pixels: how far it is from what it is around,
// and the side of a handle.
const (
	framePad   = 6
	handleSide = 9
)

// drawMarks draws the selection, and the frame that is selecting.
func drawMarks(c *tela.Canvas, items []*Item, v View, picked map[string]bool, marquee Box, handles bool) {
	red := c.Color("select")
	c.StrokeStyle, c.LineWidth = red, 1.5
	if frame, ok := around(only(items, picked)); ok {
		if len(picked) > 1 {
			c.Save()
			c.LineWidth, c.GlobalAlpha = 1, .5
			for _, it := range items {
				if picked[it.ID] {
					b := v.box(it.Box()).grow(framePad / 2)
					c.StrokeRect(b.X, b.Y, b.W, b.H)
				}
			}
			c.Restore()
		}
		b := v.box(frame).grow(framePad)
		c.StrokeRect(b.X, b.Y, b.W, b.H)
		if handles {
			c.FillStyle = c.Color("handle")
			for _, p := range cornersOf(b) {
				c.BeginPath()
				c.RoundRect(p.X-handleSide/2., p.Y-handleSide/2., handleSide, handleSide, 2)
				c.Fill()
				c.Stroke()
			}
		}
	}
	if marquee != (Box{}) {
		b := v.box(marquee)
		c.FillStyle = red.WithAlpha(.08)
		c.FillRect(b.X, b.Y, b.W, b.H)
		c.LineWidth = 1
		c.StrokeRect(b.X, b.Y, b.W, b.H)
	}
}

// cornersOf returns the corners of a box, each opposite to the one two after.
func cornersOf(b Box) [4]pt {
	return [4]pt{{b.X, b.Y}, {b.X + b.W, b.Y}, {b.X + b.W, b.Y + b.H}, {b.X, b.Y + b.H}}
}

// only returns those of the items that are picked, in their order.
func only(items []*Item, picked map[string]bool) []*Item {
	if len(picked) == 0 {
		return nil
	}
	var out []*Item
	for _, it := range items {
		if picked[it.ID] {
			out = append(out, it)
		}
	}
	return out
}

// drawCursors draws where the others point. News of them comes some 10 times a
// second, so a cursor glides to its place. When all are there, the canvas asks
// for no more frames.
func (p *painter) drawCursors(c *tela.Canvas, people []Person, v View, glide bool) {
	const pace = 55 * time.Millisecond
	step := 1 - math.Exp(-float64(c.Delta)/float64(pace))
	was := p.cursors
	p.cursors = make(map[int]pt, len(people))
	for _, who := range people {
		if !who.Here || v.Zoom == 0 {
			continue
		}
		at := pt{who.X, who.Y}
		// Who draws is at the end of their line.
		if from, ok := was[who.ID]; ok && glide && who.Draw == nil && from.distance(at)*v.Zoom > .5 {
			at = pt{from.X + (at.X-from.X)*step, from.Y + (at.Y-from.Y)*step}
			c.RequestFrame()
		}
		p.cursors[who.ID] = at
		on := v.screen(at)
		if on.X > -160 && on.Y > -40 && on.X < c.Width && on.Y < c.Height {
			drawCursor(c, on, who)
		}
	}
}

func drawCursor(c *tela.Canvas, at pt, who Person) {
	c.Save()
	c.Translate(at.X, at.Y)
	c.FillStyle, c.StrokeStyle = c.Color("person-"+toneNames[who.Tone]), c.Color("on-person")
	c.LineWidth, c.LineJoin = 1.5, tela.JoinRound
	c.BeginPath()
	c.MoveTo(0, 0)
	c.LineTo(5, 17)
	c.LineTo(8.5, 10)
	c.LineTo(16, 7.5)
	c.ClosePath()
	c.Fill()
	c.Stroke()
	c.Font = tela.CanvasFont{Size: 12, Weight: 600}
	c.BeginPath()
	c.RoundRect(14, 16, c.MeasureText(who.Name).Width+16, 22, 2)
	c.Fill()
	c.FillStyle = c.Color("on-person")
	c.TextBaseline = tela.BaselineMiddle
	c.FillText(who.Name, 22, 27.5)
	c.Restore()
}

// drawRulers draws the rulers, in hundreds of units.
func drawRulers(c *tela.Canvas, v View) {
	const r = rulerWidth
	ink := c.Color("foreground")
	c.FillStyle = c.Color("ruler")
	c.FillRect(0, 0, c.Width, r)
	c.FillRect(0, r, r, c.Height-r)
	line := ink.WithAlpha(.7)
	c.FillStyle = line
	c.FillRect(r, r, c.Width-r, 1)
	c.FillRect(r, r+1, 1, c.Height-r-1)
	if v.Zoom == 0 {
		return
	}
	c.Font = tela.CanvasFont{Size: 9, Weight: 500}
	unit := rulerStep(v.Zoom)
	// ticks calls draw for each tick between the rulers' corner and end.
	ticks := func(origin, end float64, draw func(at, length float64), number func(at float64, text string)) {
		step := unit / 10 * v.Zoom
		for i := math.Ceil((r + 1 - origin) / step); origin+i*step < end; i++ {
			at, length := math.Round(origin+i*step), 3.
			switch {
			case math.Mod(i, 10) == 0:
				length = 10
				c.FillStyle = ink
				// Adding 0 makes a -0 one.
				number(at, strconv.FormatFloat(math.Round(i*unit/10)/100+0, 'f', -1, 64))
				c.FillStyle = line
			case math.Mod(i, 5) == 0:
				length = 6
			}
			draw(at, length)
		}
	}
	ticks(v.X, c.Width, func(at, length float64) { c.FillRect(at, r-length, 1, length) },
		func(at float64, text string) { c.FillText(text, at+3, 9) })
	ticks(v.Y, c.Height, func(at, length float64) { c.FillRect(r-length, at, length, 1) },
		func(at float64, text string) { c.FillText(text, 2, at+11, 17) })
}
