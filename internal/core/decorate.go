package core

import (
	"math"
	"weak"

	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/layout"
	"github.com/kuronosu/tela/internal/style"
	"github.com/kuronosu/tela/internal/svg"
)

// Box decorations: shadows, backgrounds, borders and outlines (see the
// comment at the top of paint.go for the order).

// paintSelf paints the decorations of bx under its content: outer
// shadows, background, inset shadows and border.
func (p *painter) paintSelf(bx *Box) {
	if d := p.printDecorOf(bx); d != nil && d.deco {
		// A box around a row a page goes on in (print.go).
		d.self = p.recordApart(func() { p.paintSelf(bx) })
		p.b.Marker(d.id + markSelf)
		return
	}
	cs := bx.pcs
	if cs.Visibility != style.VisibilityVisible {
		return
	}
	g := p.geom(bx)
	if g.border.Rect.Empty() {
		return
	}
	var mask func() *gfx.DisplayList
	if cs.BackgroundClip == style.BackgroundText {
		mask = func() *gfx.DisplayList { return p.textMask(bx) }
	}
	if pr := p.t.pr; pr != nil && pr.stitch != nil {
		// A box split across pages (print.go).
		p.stitch = pr.stitch[bx]
		defer func() { p.stitch = nil }()
	}
	p.paintDecor(cs, &g, bx.ld.Layout().Padding, bx == p.t.rootBox, mask)
}

// paintDecor paints the decorations of a box with style cs and snapped
// geometry g (paintSelf; the fragments of inline boxes, inline.go): pad
// are its padding widths, root reports the root (whose background color is
// the canvas), and mask returns the glyphs of background-clip: text.
func (p *painter) paintDecor(cs *style.ComputedStyle, g *boxGeom, pad layout.Insets, root bool, mask func() *gfx.DisplayList) {
	// Blink clips an outer shadow out of the box shrunk by one pixel when
	// the background is opaque and covers the border box, so that the
	// shadow reaches under the anti-aliased edge: the same shadow shape
	// with that smaller clip is the shrunk box with one more pixel of
	// spread.
	shadowBox, grow := g.border, float32(0)
	if cs.BackgroundColor.A >= 1 && cs.BackgroundClip == style.BackgroundBorderBox {
		grow = float32(1 / p.scale)
		shadowBox = insetRRect(g.border, grow, grow, grow, grow)
	}
	for i := len(cs.BoxShadows) - 1; i >= 0; i-- {
		if s := &cs.BoxShadows[i]; !s.Inset {
			p.b.DrawShadow(gfx.DrawShadow{RRect: shadowBox, Offset: gfx.Point{X: s.OffsetX, Y: s.OffsetY},
				Blur: s.Blur, Spread: s.Spread + grow, Color: s.Color})
		}
	}
	p.paintBackground(cs, g, pad, root, mask)
	if !g.padding.Rect.Empty() {
		for i := len(cs.BoxShadows) - 1; i >= 0; i-- {
			if s := &cs.BoxShadows[i]; s.Inset {
				p.b.DrawShadow(gfx.DrawShadow{RRect: g.padding, Offset: gfx.Point{X: s.OffsetX, Y: s.OffsetY},
					Blur: s.Blur, Spread: s.Spread, Color: s.Color, Inset: true})
			}
		}
	}
	p.paintBorder(cs, g)
}

// fillRRect fills rr, as a rectangle when its corners are square.
func (p *painter) fillRRect(rr gfx.RRect, paint gfx.Paint) {
	if rr.IsRect() {
		p.b.FillRect(rr.Rect, paint)
		return
	}
	p.b.FillRRect(rr, paint)
}

// pushClipRRect clips to rr, as a rectangle when its corners are square,
// until the matching PopClip.
func (p *painter) pushClipRRect(rr gfx.RRect) {
	if rr.IsRect() {
		p.b.PushClipRect(rr.Rect)
		return
	}
	p.b.PushClipRRect(rr)
}

// ---------------------------------------------------------------------
// Backgrounds.

// bgBox returns the box that background-clip or -origin names, for
// padding widths pad.
func (p *painter) bgBox(g *boxGeom, pad layout.Insets, which style.BackgroundBox) gfx.RRect {
	switch which {
	case style.BackgroundPaddingBox:
		return g.padding
	case style.BackgroundContentBox:
		return p.contentRRectOf(g, pad)
	}
	return g.border
}

// paintBackground paints the background color and image layers of a box in
// its background painting area. The root's color is the canvas, already
// painted. With background-clip: text, mask gives the list of the glyphs
// the background is painted through (a mask layer, ADR-074); a nil mask
// or one that paints nothing paints no background. With a
// background-blend-mode, the image layers blend with what is below them
// in a group of their own.
func (p *painter) paintBackground(cs *style.ComputedStyle, g *boxGeom, pad layout.Insets, root bool, mask func() *gfx.DisplayList) {
	if cs.BackgroundColor.A == 0 && len(cs.Backgrounds) == 0 {
		return
	}
	var clip gfx.RRect
	group := false
	if cs.BackgroundClip == style.BackgroundText {
		// The painting area is the border box, cut by the text.
		var m *gfx.DisplayList
		if mask != nil {
			m = mask()
		}
		if m == nil || m.Len() == 0 || g.border.Rect.Empty() {
			return
		}
		clip = g.border
		p.b.PushMaskLayer(gfx.Mask{List: m}, 1, gfx.SrcOver)
		group = true
	} else {
		clip = p.bgBox(g, pad, cs.BackgroundClip)
		if cs.BackgroundClip == style.BackgroundBorderBox && !clip.IsRect() && borderObscuresEdge(cs, g) {
			// Blink's bleed avoidance: under an opaque border the background
			// shrinks by a device pixel, so that its anti-aliased edge does
			// not show through the border's.
			d := float32(1 / p.scale)
			clip = insetRRect(clip, d, d, d, d)
		}
		if clip.Rect.Empty() {
			return
		}
		if cs.BackgroundBlend != gfx.SrcOver && len(cs.Backgrounds) > 0 {
			// The layers blend only with the element's background: an
			// isolated group.
			p.b.PushLayer(1, gfx.SrcOver)
			group = true
		}
	}
	if !root && cs.BackgroundColor.A > 0 {
		p.fillRRect(clip, cs.BackgroundColor)
	}
	for i := len(cs.Backgrounds) - 1; i >= 0; i-- {
		l := &cs.Backgrounds[i]
		blend := cs.BackgroundBlend != gfx.SrcOver
		if blend {
			p.b.PushLayer(1, cs.BackgroundBlend)
		}
		if p.stitch != nil {
			p.paintStitched(l, cs, pad, clip)
		} else {
			p.paintBgLayer(l, p.bgBox(g, pad, l.Origin).Rect, clip, "background")
		}
		if blend {
			p.b.PopLayer()
		}
	}
	if group {
		p.b.PopLayer()
	}
}

// paintStitched paints background image layer l of p.stitch, a box split
// across pages with style cs and padding widths pad, clipped to its
// painting area clip, as Chromium paints the fragments of a box
// with box-decoration-break: slice: positioned in the box its fragments
// make stitched together, whose top border and padding are those of its
// first fragment and whose bottom ones those of its last (a fragment has
// no border or padding where it is split), so the origin box of every
// fragment but the first starts at the stitched box's top, and of every
// one but the last ends at its bottom. The document's list holds the
// fragment of every page, each clipped to the part of the document its
// page shows; a page's fragments below its part (p.page) hold its own.
func (p *painter) paintStitched(l *style.BackgroundLayer, cs *style.ComputedStyle, pad layout.Insets, clip gfx.RRect) {
	s := p.stitch
	u := s.bx.u
	for i, part := range s.parts {
		if !part.on(p.page) {
			continue
		}
		first, last := i == 0, i == len(s.parts)-1
		sg := p.geomOf(cs, gfx.Rect{X0: u.X0, Y0: part.top, X1: u.X1, Y1: part.top + s.h})
		fp := pad
		if !first {
			sg.bw[0], fp.Top = 0, 0
		}
		if !last {
			sg.bw[2], fp.Bottom = 0, 0
		}
		sg.padding = insetRRect(sg.border, sg.bw[0], sg.bw[1], sg.bw[2], sg.bw[3])
		area := p.bgBox(&sg, fp, l.Origin).Rect
		if p.page != 0 {
			p.paintBgLayer(l, area, clip, "background")
			continue
		}
		// perf: each fragment tiles the whole painting area; the clip
		// drops what its page does not show.
		p.b.PushClipRect(s.shown(i))
		p.paintBgLayer(l, area, clip, "background")
		p.b.PopClip()
	}
}

// fragRect returns the border box of fragment j of s, a box split across
// pages, on the page whose stitched box starts at top (stitchPart.top):
// the fragments stitched together, each where the ones before it end.
func fragRect(s *stitch, j int, top float32) gfx.Rect {
	part := &s.parts[j]
	y0 := top + part.f0 - part.top
	return gfx.Rect{X0: s.bx.u.X0, Y0: y0, X1: s.bx.u.X1, Y1: y0 + part.fh}
}

// fragGeom returns the geometry of fragment j of s, a box split across
// pages with style cs and padding widths pad, on the page whose stitched
// box starts at top (fragRect), and its padding widths: without the top
// border, padding and corners of a fragment but the first, nor the bottom
// ones of a fragment but the last (box-decoration-break: slice).
func (p *painter) fragGeom(cs *style.ComputedStyle, s *stitch, j int, top float32, pad layout.Insets) (boxGeom, layout.Insets) {
	g := p.geomOf(cs, fragRect(s, j, top))
	if j > 0 {
		g.bw[0], pad.Top = 0, 0
		g.border.Radii[0], g.border.Radii[1] = gfx.Point{}, gfx.Point{}
	}
	if j < len(s.parts)-1 {
		g.bw[2], pad.Bottom = 0, 0
		g.border.Radii[2], g.border.Radii[3] = gfx.Point{}, gfx.Point{}
	}
	g.padding = insetRRect(g.border, g.bw[0], g.bw[1], g.bw[2], g.bw[3])
	return g, pad
}

// borderObscuresEdge reports whether every side of the border is present,
// opaque and solid or double, so that it covers the edge of the border
// box.
func borderObscuresEdge(cs *style.ComputedStyle, g *boxGeom) bool {
	for i, b := range [4]*style.Border{&cs.Border.Top, &cs.Border.Right, &cs.Border.Bottom, &cs.Border.Left} {
		if !(g.bw[i] > 0) || b.Color.A < 1 || (b.Style != style.BorderSolid && b.Style != style.BorderDouble) {
			return false
		}
	}
	return true
}

// bgAxis is the tiling of a background layer along one axis: tiles of
// size, the first at start, every period, over [from, to) tiles.
type bgAxis struct {
	size, start, period float32
	from, to            int
}

// manyTiles reports whether tilings ax × ay have too many tiles to paint them
// one by one (bgtiles.go).
func manyTiles(ax, ay bgAxis) bool { return (ax.to-ax.from)*(ay.to-ay.from) > maxBgTiles }

// paintBgLayer paints one background image layer whose positioning area
// is area, clipped to clip (CSS Backgrounds 3 sections 3.6 to 3.9): the
// tile size from background-size (gradients have no natural size, so
// auto, cover and contain make one tile the size of the area; images keep
// their aspect ratio when one size is auto), round rescales it to a whole
// number of tiles, space spreads whole tiles over the area (position
// ignored when two or more fit), and the tiles repeat over the painting
// area. Image tiles that repeat are snapped to device pixels so that they
// meet without seams; an image drawn much smaller than its pixels is
// drawn from a prefiltered mip level (gfx.Image.Level). what names the
// property in the report of an image that does not load ("background"
// or "mask").
func (p *painter) paintBgLayer(l *style.BackgroundLayer, area gfx.Rect, clip gfx.RRect, what string) {
	var img *gfx.Image
	var doc *svg.Doc
	switch {
	case l.Gradient != nil:
	case l.Image != nil:
		a := convertBgImage(l.Image)
		p.hold(a)
		img = a.raster
	case l.URL != "":
		a, err := loadAsset(l.URL)
		if err != nil {
			p.t.reportOnce(what+"-url:"+l.URL, "tela: "+what+" "+err.Error())
			return
		}
		if a.wait != nil {
			if a = p.t.bgImage(a); a == nil {
				return
			}
		}
		p.hold(a)
		img, doc = a.raster, a.doc
	}
	if doc != nil {
		p.paintBgDoc(l, doc, area, clip)
		return
	}
	if l.Gradient == nil && (img == nil || img.Width() == 0 || img.Height() == 0) {
		return
	}
	aw, ah := area.Width(), area.Height()
	if !(aw > 0 && ah > 0) {
		return
	}
	tw, th := bgTileSize(l, img, aw, ah)
	if !(tw > 0 && th > 0) {
		return
	}
	cb := clip.Rect
	ax, ay := p.bgAxes(l, area, cb, tw, th, img != nil)
	if img != nil {
		p.paintImageTiles(img, ax, ay, clip)
		return
	}
	if manyTiles(ax, ay) {
		p.repeatTiles(ax, ay, clip, false, bgTileKey{}, l.Gradient, func(tile gfx.Rect) {
			p.b.PushClipRect(tile)
			p.b.FillRect(tile.Outset(1), l.Gradient.Paint(tile)) // cut by the clip alone
			p.b.PopClip()
		})
		return
	}
	p.eachTile(ax, ay, cb, false, func(tile gfx.Rect) {
		paint := l.Gradient.Paint(tile)
		if tile.ContainsRect(cb) {
			p.fillRRect(clip, paint)
			return
		}
		p.b.PushClipRect(tile)
		p.fillRRect(clip, paint)
		p.b.PopClip()
	})
}

// bgAxes returns the tilings along x and y of a layer whose tiles are
// tw × th, in positioning area area and over painting area cb: repeat-x
// and repeat-y repeat along one axis, round rescales a tile to a whole
// number of tiles in the area, and snap rounds the size of the other
// tiles to whole device pixels (image and document tiles).
func (p *painter) bgAxes(l *style.BackgroundLayer, area, cb gfx.Rect, tw, th float32, snap bool) (ax, ay bgAxis) {
	aw, ah := area.Width(), area.Height()
	rx, ry := l.Repeat, l.Repeat
	switch l.Repeat {
	case style.RepeatX:
		rx, ry = style.RepeatBoth, style.RepeatNone
	case style.RepeatY:
		rx, ry = style.RepeatNone, style.RepeatBoth
	}
	// Like Blink, an image tile has whole device pixels, and it is
	// positioned with that size (a centered image whose size is not whole
	// is placed by its rounded size).
	if rx == style.RepeatRound {
		tw = aw / float32(max(1, math.Round(float64(aw/tw))))
	} else if snap {
		tw = p.snapSize(tw)
	}
	if ry == style.RepeatRound {
		th = ah / float32(max(1, math.Round(float64(ah/th))))
	} else if snap {
		th = p.snapSize(th)
	}
	return bgTiling(rx, tw, area.X0, aw, l.PosX, cb.X0, cb.X1), bgTiling(ry, th, area.Y0, ah, l.PosY, cb.Y0, cb.Y1)
}

// eachTile calls draw with the tiles of tilings ax × ay that meet cb, row
// by row. snapped snaps the edges of every tile to device pixels (skipping
// those left empty).
func (p *painter) eachTile(ax, ay bgAxis, cb gfx.Rect, snapped bool, draw func(tile gfx.Rect)) {
	for j := ay.from; j < ay.to; j++ {
		for i := ax.from; i < ax.to; i++ {
			tx, ty := ax.start+float32(float32(i)*ax.period), ay.start+float32(float32(j)*ay.period)
			tile := gfx.Rect{X0: tx, Y0: ty, X1: tx + ax.size, Y1: ty + ay.size}
			if snapped {
				tile = gfx.Rect{X0: p.snap(tx), Y0: p.snap(ty), X1: p.snap(tile.X1), Y1: p.snap(tile.Y1)}
				if tile.Empty() {
					continue
				}
			}
			if !tile.Intersects(cb) {
				continue
			}
			draw(tile)
		}
	}
}

// paintBgDoc paints a layer whose image is an SVG document: sized like
// an image of the document's Size (its natural size, or a size from its
// viewBox), tiled like images, each tile drawn by the document with
// currentColor black (an image document has no context).
func (p *painter) paintBgDoc(l *style.BackgroundLayer, doc *svg.Doc, area gfx.Rect, clip gfx.RRect) {
	aw, ah := area.Width(), area.Height()
	if !(aw > 0 && ah > 0) {
		return
	}
	sz := doc.Size()
	tw, th := bgTileSizeOf(l, sz.W, sz.H, aw, ah)
	if !(tw > 0 && th > 0) {
		return
	}
	cb := clip.Rect
	ax, ay := p.bgAxes(l, area, cb, tw, th, true)
	list := doc.Record(svg.Options{CurrentColor: gfx.Black, Fonts: p.t.fonts, FontsGen: p.t.fontsGen})
	draw := func(tile gfx.Rect) { doc.DrawRecorded(p.b, tile, list) }
	if manyTiles(ax, ay) {
		p.repeatTiles(ax, ay, clip, true, bgTileKey{doc: weak.Make(doc), fontsGen: p.t.fontsGen}, nil, draw)
		return
	}
	p.pushClipRRect(clip)
	p.eachTile(ax, ay, cb, true, draw)
	p.b.PopClip()
}

// snapSize rounds a size to whole device pixels, at least one.
func (p *painter) snapSize(v float32) float32 {
	d := math.Max(gfx.RoundDevice(float64(v)*p.scale), 1)
	return float32(d / p.scale)
}

// bgTileSize returns the size of a background layer's tile in an area of
// aw × ah; img is nil for a gradient.
func bgTileSize(l *style.BackgroundLayer, img *gfx.Image, aw, ah float32) (float32, float32) {
	if img == nil {
		tw, th := aw, ah
		if l.Size.Kind == style.SizeLength {
			if v, ok := l.Size.W.Resolve(aw); ok {
				tw = v
			}
			if v, ok := l.Size.H.Resolve(ah); ok {
				th = v
			}
		}
		return tw, th
	}
	return bgTileSizeOf(l, float32(img.Width()), float32(img.Height()), aw, ah)
}

// bgTileSizeOf returns the size of the tile of an image of natural size
// iw × ih in an area of aw × ah.
func bgTileSizeOf(l *style.BackgroundLayer, iw, ih, aw, ah float32) (float32, float32) {
	switch l.Size.Kind {
	case style.SizeCover, style.SizeContain:
		sx, sy := float64(aw)/float64(iw), float64(ah)/float64(ih)
		s := min(sx, sy)
		if l.Size.Kind == style.SizeCover {
			s = max(sx, sy)
		}
		return float32(float64(iw) * s), float32(float64(ih) * s)
	case style.SizeLength:
		w, okW := l.Size.W.Resolve(aw)
		h, okH := l.Size.H.Resolve(ah)
		switch {
		case okW && okH:
			return w, h
		case okW:
			return w, float32(float64(w) * float64(ih) / float64(iw))
		case okH:
			return float32(float64(h) * float64(iw) / float64(ih)), h
		}
	}
	return iw, ih
}

// bgTiling returns the tiling along one axis of tiles of size t in the
// positioning area [a0, a0+a) at position pos, repeated per mode over the
// painting area [c0, c1).
func bgTiling(mode style.BackgroundRepeat, t, a0, a float32, pos style.LP, c0, c1 float32) bgAxis {
	ax := bgAxis{size: t, start: a0 + pos.Resolve(a-t), period: t, from: 0, to: 1}
	switch mode {
	case style.RepeatNone:
		return ax
	case style.RepeatSpace:
		n := int(math.Floor(float64(a / t)))
		if n < 2 {
			return ax // one tile, placed by the position
		}
		// Whole tiles from edge to edge, the space shared between them.
		ax.start = a0
		ax.period = t + (a-float32(float32(n)*t))/float32(n-1)
	}
	const far = 1 << 30 // so that the tiles of both axes fit an int
	ax.from = int(min(max(math.Floor(float64((c0-ax.start)/ax.period)), -far), far))
	ax.to = int(min(max(math.Ceil(float64((c1-ax.start)/ax.period)), -far), far))
	return ax
}

// paintImageTiles draws the tiles of an image layer under clip. The edges
// of every tile snap to device pixels on both axes, repeating or not, as
// Blink snaps them (ADR-079).
func (p *painter) paintImageTiles(img *gfx.Image, ax, ay bgAxis, clip gfx.RRect) {
	// The mip level whose size is the smallest that is not smaller than
	// the tile in device pixels (Chromium's choice for downscaled images).
	kx := float64(float64(ax.size)*p.scale) / float64(img.Width())
	ky := float64(float64(ay.size)*p.scale) / float64(img.Height())
	src := img
	if k := max(kx, ky); k > 0 && k < 1 {
		if n := int(math.Floor(math.Log2(1 / k))); n > 0 {
			src = img.Level(n)
		}
	}
	draw := func(tile gfx.Rect) { p.b.DrawImage(src, gfx.Rect{}, tile, gfx.SampleLinear) }
	if manyTiles(ax, ay) {
		p.repeatTiles(ax, ay, clip, true, bgTileKey{img: src.ID()}, nil, draw)
		return
	}
	p.pushClipRRect(clip)
	p.eachTile(ax, ay, clip.Rect, true, draw)
	p.b.PopClip()
}

// ---------------------------------------------------------------------
// Borders and outlines.

// borderSide is one side of a border or outline, with its snapped width.
type borderSide struct {
	w     float32
	style style.BorderStyle
	color gfx.Color
}

func (s *borderSide) visible() bool {
	return s.w > 0 && s.color.A > 0 && s.style != style.BorderNone && s.style != style.BorderHidden
}

// paintBorder paints the border of a box.
func (p *painter) paintBorder(cs *style.ComputedStyle, g *boxGeom) {
	b := [4]*style.Border{&cs.Border.Top, &cs.Border.Right, &cs.Border.Bottom, &cs.Border.Left}
	var sd [4]borderSide
	for i := range sd {
		sd[i] = borderSide{g.bw[i], b[i].Style, b[i].Color}
	}
	p.paintEdges(g.border, g.padding, g.bw, sd)
}

// paintOutline paints the outline of bx outside its border box, offset by
// outline-offset. Like Chromium, a rounded border box gives a rounded
// outline: the inner radius of a rounded corner is the border radius plus
// the offset, the outer one that plus the width.
func (p *painter) paintOutline(bx *Box) {
	cs := bx.pcs
	if !hasOutline(cs) {
		return
	}
	if d := p.printDecorOf(bx); d != nil && d.deco {
		d.outline = p.recordApart(func() { p.paintOutline(bx) })
		p.b.Marker(d.id + markOutline)
		return
	}
	if pr := p.t.pr; pr != nil {
		if s := pr.stitch[bx]; s != nil {
			p.paintOutlineSplit(cs, s)
			return
		}
	}
	g := p.geom(bx)
	if g.border.Rect.Empty() {
		return
	}
	p.paintOutlineOf(cs, &g)
}

// hasOutline reports whether a box with style cs paints an outline.
func hasOutline(cs *style.ComputedStyle) bool {
	o := &cs.Outline
	return cs.Visibility == style.VisibilityVisible && o.Width > 0 && o.Color.A > 0 &&
		o.Style != style.BorderNone && o.Style != style.BorderHidden
}

// paintOutlineSplit paints the outline of s, a box split across pages with
// style cs, as Chromium paints it: closed around each of its fragments,
// with the box's corners on every fragment (at its breaks too, where its
// background and border have none), the fragments stitched together
// around the page's own (fragRect), so a page shows the edges of the
// fragments before and after its own that reach into it. The document's
// list holds every page's outlines, each clipped to the part of the
// document its page shows; a page's fill below its part (p.page) holds
// its own.
func (p *painter) paintOutlineSplit(cs *style.ComputedStyle, s *stitch) {
	// More than the outline reaches out of a fragment: its offset (a negative
	// one, larger than the fragment, turns the outline inside out, past its
	// edges) and width, snapped, and the bounds of its dashes (strokeSide: a
	// stroke's bounds hold its miters).
	reach := max(cs.Outline.Offset, -cs.Outline.Offset) + 3*cs.Outline.Width + 5
	for i, part := range s.parts {
		if !part.on(p.page) {
			continue
		}
		vis := s.shown(i)
		if p.page == 0 {
			p.b.PushClipRect(vis)
		}
		for j := range s.parts {
			r := fragRect(s, j, part.top)
			if p.page == 0 && !r.Outset(reach).Intersects(vis) {
				continue // clipped whole
			}
			if g := p.geomOf(cs, r); !g.border.Rect.Empty() {
				p.paintOutlineOf(cs, &g)
			}
		}
		if p.page == 0 {
			p.b.PopClip()
		}
	}
}

// paintOutlineOf paints the outline of style cs around the border box of
// geometry g. A negative offset takes at most half of the box from each
// side, along each axis on its own, in whole device pixels, so that the
// outline never gets smaller than its two widths (CSS UI 4 section 3.4,
// Blink's AdjustedOutlineOffset).
func (p *painter) paintOutlineOf(cs *style.ComputedStyle, g *boxGeom) {
	o := &cs.Outline
	w := p.snapWidth(o.Width)
	off := snapLineOffset(o.Offset, p.scale)
	box := g.border.Rect
	half := func(size float32) float32 {
		return float32(math.Floor(math.Round(float64(size)*p.scale)/2) / p.scale)
	}
	offX, offY := max(off, -half(box.Width())), max(off, -half(box.Height()))
	in := gfx.RRect{Rect: box.InsetEdges(-offX, -offY, -offX, -offY)}
	out := gfx.RRect{Rect: in.Rect.Outset(w)}
	for i, r := range g.border.Radii {
		if r.X > 0 && r.Y > 0 {
			in.Radii[i] = gfx.Point{X: max(r.X+offX, 0), Y: max(r.Y+offY, 0)}
			out.Radii[i] = gfx.Point{X: max(r.X+offX+w, 0), Y: max(r.Y+offY+w, 0)}
		}
	}
	if in.Rect.Empty() {
		in = gfx.RRect{}
	}
	in, out = in.Normalize(), out.Normalize()
	s := borderSide{w, o.Style, o.Color}
	p.paintEdges(out, in, [4]float32{w, w, w, w}, [4]borderSide{s, s, s, s})
}

// paintEdges paints the band between outer and inner (a border or an
// outline) whose sides have widths bw and styles sd (top, right, bottom,
// left).
//
// Sides that differ split the corners along the line from the outer
// corner to the corner of the inner rectangle, like browsers: each side
// is painted through a clip polygon. (Painting the sides over each other
// to hide the anti-aliased seam along the diagonals was tried: the
// earlier side then shows through the anti-aliased outer edge of the
// later one, which is further from Chromium than the seam.)
//
// Styles: solid fills the band; double paints two stripes of about a
// third of the width each (Blink's integer split in device pixels; solid
// under 3 device pixels); dashed and dotted stroke each side's center line
// from corner diagonal to corner diagonal, following the corner curves,
// with Blink's dash lengths (dashes of 3 and gaps of 2 widths under 3
// device pixels, 2 and 1 widths from 3 on; dots one width wide, round
// from 3 device pixels, with centers two widths apart) and the gap
// adjusted so that a dash or dot sits at both ends of the side.
func (p *painter) paintEdges(outer, inner gfx.RRect, bw [4]float32, sd [4]borderSide) {
	n := 0
	for i := range sd {
		if sd[i].visible() {
			n++
		}
	}
	if n == 0 || outer.Rect.Empty() {
		return
	}
	// Visible sides of one style and color, the others of zero width:
	// the whole band at once (the widths may differ).
	var first *borderSide
	same := true
	for i := range sd {
		switch {
		case !sd[i].visible():
			same = same && sd[i].w == 0
		case first == nil:
			first = &sd[i]
		default:
			same = same && sd[i].style == first.style && sd[i].color == first.color
		}
	}
	if same && (first.style == style.BorderSolid || first.style == style.BorderDouble) {
		p.paintBand(outer, inner, bw, first.style, first.color, -1)
		return
	}
	if same && n == 4 && sd[1].w == sd[0].w && sd[2].w == sd[0].w && sd[3].w == sd[0].w && !outer.IsRect() {
		// One closed dashed or dotted path for the whole band.
		p.strokeSide(outer, inner, bw, 0, sd[0].style, sd[0].color)
		return
	}
	for i := range sd {
		s := &sd[i]
		if !s.visible() {
			continue
		}
		p.b.PushClipPath(sidePolygon(outer.Rect, inner, bw, i), gfx.NonZero)
		p.paintBand(outer, inner, bw, s.style, s.color, i)
		p.b.PopClip()
	}
}

// ringPath returns the band between outer and inner, to fill with the
// nonzero rule: inner runs counterclockwise, so that where the two edges
// coincide (a side of zero width) their coverage cancels exactly, which
// the even-odd rule does not do inside anti-aliased pixels.
//
// The path is built in the Tree's scratch (ringScratch) and is valid until
// the next call: the Builder copies the paths it records.
func (p *painter) ringPath(outer, inner gfx.RRect) gfx.Path {
	sc := &p.t.ringScratch
	path, mirror := &sc[0], &sc[1]
	path.Reset()
	path.AddRRect(outer)
	if !inner.Rect.Empty() {
		// The mirror image of inner with its left and right corners
		// swapped, reflected about inner's vertical axis: the same shape,
		// counterclockwise.
		r := inner.Rect
		sw := gfx.RRect{Rect: r, Radii: [4]gfx.Point{inner.Radii[1], inner.Radii[0], inner.Radii[3], inner.Radii[2]}}
		mirror.Reset()
		mirror.AddRRect(sw)
		m := gfx.Affine{-1, 0, 0, 1, r.X0 + r.X1, 0}
		for el := range mirror.Elements() {
			switch el.Verb {
			case gfx.MoveTo:
				path.MoveTo(m.Apply(el.Pts[0]))
			case gfx.LineTo:
				path.LineTo(m.Apply(el.Pts[0]))
			case gfx.QuadTo:
				path.QuadTo(m.Apply(el.Pts[0]), m.Apply(el.Pts[1]))
			case gfx.CubicTo:
				path.CubicTo(m.Apply(el.Pts[0]), m.Apply(el.Pts[1]), m.Apply(el.Pts[2]))
			case gfx.Close:
				path.Close()
			}
		}
	}
	return *path
}

// paintBand paints the band between outer and inner in one style and
// color; side is the side being painted (0-3, top first) for dashed and
// dotted styles, or -1 for all of them.
func (p *painter) paintBand(outer, inner gfx.RRect, bw [4]float32, st style.BorderStyle, c gfx.Color, side int) {
	switch st {
	case style.BorderDouble:
		// Blink's stripes, in whole device pixels: the outer stripe is
		// w/3 (+1 when w%3 == 2), the inner one starts at 2w/3 (+1 when
		// w%3 == 1).
		var o, s [4]float32
		for i, w := range bw {
			d := int(math.Round(float64(float64(w) * p.scale)))
			if d < 3 {
				o[i], s[i] = w, w
				continue
			}
			od, sdv := d/3, 2*d/3
			if d%3 == 2 {
				od++
			}
			if d%3 == 1 {
				sdv++
			}
			o[i], s[i] = float32(float64(od)/p.scale), float32(float64(sdv)/p.scale)
		}
		mid1 := insetRRect(outer, o[0], o[1], o[2], o[3])
		mid2 := insetRRect(outer, s[0], s[1], s[2], s[3])
		p.b.FillPath(p.ringPath(outer, mid1), gfx.NonZero, c)
		if s != bw {
			p.b.FillPath(p.ringPath(mid2, inner), gfx.NonZero, c)
		}
	case style.BorderDashed, style.BorderDotted:
		if side < 0 {
			for i := range 4 {
				p.strokeSide(outer, inner, bw, i, st, c)
			}
			return
		}
		p.strokeSide(outer, inner, bw, side, st, c)
	default:
		p.b.FillPath(p.ringPath(outer, inner), gfx.NonZero, c)
	}
}

// strokeSide strokes the dashes or dots of side i, clipped to the band.
// It follows Blink: a band with a rounded corner strokes its whole closed
// center line (the outer edge inset by half the side's width) through
// the side's clip, starting at the left end of the top edge and going
// clockwise, with the gap fitted to the perimeter; a band with square
// corners strokes the side's own center line from corner to corner, with
// a dash or dot at both ends.
func (p *painter) strokeSide(outer, inner gfx.RRect, bw [4]float32, i int, st style.BorderStyle, c gfx.Color) {
	w := bw[i]
	if !(w > 0) {
		return
	}
	// The thresholds are in device pixels (Blink paints at the device
	// scale).
	dev := float32(float64(w) * p.scale)
	round := st == style.BorderDotted && dev > 3
	dash, gap := w, w // thin dotted borders are short dashes
	if st == style.BorderDashed {
		if dev >= 3 {
			dash, gap = 2*w, w
		} else {
			dash, gap = 3*w, 2*w
		}
	}
	closed := !outer.IsRect()
	var path gfx.Path
	var length float32
	if closed {
		path, length = centerPath(outer, w)
	} else {
		path, length = sidePath(outer, bw, i, !round)
	}
	ss := gfx.NewStrokeStyle(w)
	switch {
	case round:
		// Round dots one width wide (Blink: an interval of the fitted gap
		// plus the width, less an epsilon that keeps the last dot).
		ss.Cap = gfx.CapRound
		if length >= 2*w {
			ss.Dashes = []float32{0, selectDashGap(length, w, w, closed) + w - 0.01}
		} else {
			ss.Dashes = []float32{0, 2 * w}
		}
	case length > 2*dash:
		ss.Dashes = []float32{dash, selectDashGap(length, dash, gap, closed)}
	}
	if closed && !round {
		// Blink strokes 10% wider and lets the band's clip cut the edges.
		ss.Width = float32(w * 1.1)
	}
	p.b.PushClipPath(p.ringPath(outer, inner), gfx.NonZero)
	p.b.StrokePath(path, ss, c)
	p.b.PopClip()
}

// selectDashGap returns the gap between dashes of the given length that
// fits a whole number of them on a path of the given length, closest to
// gap (Blink's SelectBestDashGap). An open path has a dash at both ends.
func selectDashGap(length, dash, gap float32, closed bool) float32 {
	l, d, g := float64(length), float64(dash), float64(gap)
	nmin := math.Floor((l + g) / (d + g))
	nmax := nmin + 1
	gmin, gmax := nmin, nmax
	if !closed {
		gmin, gmax = nmin-1, nmax-1
	}
	minGap := (l - float64(nmin*d)) / gmin
	maxGap := (l - float64(nmax*d)) / gmax
	if maxGap <= 0 || math.Abs(minGap-g) < math.Abs(maxGap-g) {
		if math.IsInf(minGap, 0) || math.IsNaN(minGap) {
			return gap
		}
		return float32(minGap)
	}
	return float32(maxGap)
}

// centerPath returns the closed center line of a rounded band of width w
// whose outer edge is outer (Blink's rounded rectangle path: from the
// left end of the top edge, clockwise), and its length.
func centerPath(outer gfx.RRect, w float32) (gfx.Path, float32) {
	h := w / 2
	c := outer.Rect.Inset(h)
	var rx, ry [4]float32
	for k, r := range outer.Radii {
		rx[k], ry[k] = max(r.X-h, 0), max(r.Y-h, 0)
		if rx[k] == 0 || ry[k] == 0 {
			rx[k], ry[k] = 0, 0
		}
	}
	const arcLen = math.Pi / 4 // a quarter ellipse, per unit of rx + ry
	var path gfx.Path
	var length float64
	corner := func(k int, cen gfx.Point) {
		if rx[k] == 0 {
			path.LineTo(cen)
			return
		}
		sx, sy := float32(1), float32(1)
		if k == 1 || k == 2 {
			sx = -1
		}
		if k >= 2 {
			sy = -1
		}
		o := gfx.Point{X: cen.X + sx*rx[k], Y: cen.Y + sy*ry[k]}
		b := [4]int{4, 6, 0, 2}[k]
		path.LineTo(ellipsePoint(o, rx[k], ry[k], b))
		addArc45(&path, o, rx[k], ry[k], b)
		addArc45(&path, o, rx[k], ry[k], b+1)
		length += float64(arcLen * float64(rx[k]+ry[k]))
	}
	path.MoveTo(gfx.Point{X: c.X0 + rx[0], Y: c.Y0})
	corner(1, gfx.Point{X: c.X1, Y: c.Y0})
	corner(2, gfx.Point{X: c.X1, Y: c.Y1})
	corner(3, gfx.Point{X: c.X0, Y: c.Y1})
	corner(0, gfx.Point{X: c.X0, Y: c.Y0})
	path.Close()
	sides := float64(c.Width()-rx[0]-rx[1]) + float64(c.Height()-ry[1]-ry[2]) +
		float64(c.Width()-rx[2]-rx[3]) + float64(c.Height()-ry[3]-ry[0])
	return path, float32(length + max(sides, 0))
}

// Unit circle at multiples of 45 degrees (y down: 90 degrees points down).
var (
	cos45 = [8]float32{1, math.Sqrt2 / 2, 0, -math.Sqrt2 / 2, -1, -math.Sqrt2 / 2, 0, math.Sqrt2 / 2}
	sin45 = [8]float32{0, math.Sqrt2 / 2, 1, math.Sqrt2 / 2, 0, -math.Sqrt2 / 2, -1, -math.Sqrt2 / 2}
)

// kappa45 is the cubic Bezier handle length of a 45 degree arc of the
// unit circle: 4/3 tan(45°/4).
const kappa45 = 0.26521648983954

// ellipsePoint returns the point at k × 45 degrees on the ellipse.
func ellipsePoint(c gfx.Point, rx, ry float32, k int) gfx.Point {
	return gfx.Point{X: c.X + float32(rx*cos45[k&7]), Y: c.Y + float32(ry*sin45[k&7])}
}

// addArc45 adds the 45 degree arc of the ellipse from k × 45 degrees,
// clockwise on screen, as one cubic; the current point is its start.
func addArc45(path *gfx.Path, c gfx.Point, rx, ry float32, k int) {
	p0, p3 := ellipsePoint(c, rx, ry, k), ellipsePoint(c, rx, ry, k+1)
	// Tangents (-rx sin, ry cos) scaled by kappa.
	t0 := gfx.Point{X: float32(kappa45 * float32(-rx*sin45[k&7])), Y: float32(kappa45 * float32(ry*cos45[k&7]))}
	t1 := gfx.Point{X: float32(kappa45 * float32(-rx*sin45[(k+1)&7])), Y: float32(kappa45 * float32(ry*cos45[(k+1)&7]))}
	path.CubicTo(p0.Add(t0), p3.Sub(t1), p3)
}

// sidePath returns the center line of side i of the band whose outer
// edge is outer (side widths bw), from the diagonal of its first corner
// to the diagonal of its second, clockwise, and its length. At a square
// corner the line ends at the corner of the center rectangle, or at the
// outer edge when extend is set.
func sidePath(outer gfx.RRect, bw [4]float32, i int, extend bool) (gfx.Path, float32) {
	o := outer.Rect
	c := gfx.Rect{X0: o.X0 + bw[3]/2, Y0: o.Y0 + bw[0]/2, X1: o.X1 - bw[1]/2, Y1: o.Y1 - bw[2]/2}
	// Widths of the vertical and horizontal sides at each corner (TL, TR,
	// BR, BL), the corner points of the center rectangle, the angle where
	// each corner's arc starts (in 45 degree units) and the direction of
	// each side.
	vx := [4]float32{bw[3], bw[1], bw[1], bw[3]}
	hy := [4]float32{bw[0], bw[0], bw[2], bw[2]}
	corner := [4]gfx.Point{{X: c.X0, Y: c.Y0}, {X: c.X1, Y: c.Y0}, {X: c.X1, Y: c.Y1}, {X: c.X0, Y: c.Y1}}
	base := [4]int{4, 6, 0, 2}
	dir := [4]gfx.Point{{X: 1}, {Y: 1}, {X: -1}, {Y: -1}}
	radii := func(k int) (float32, float32) {
		r := outer.Radii[k]
		return max(r.X-vx[k]/2, 0), max(r.Y-hy[k]/2, 0)
	}
	center := func(k int, rx, ry float32) gfx.Point {
		sx, sy := float32(1), float32(1)
		if k == 1 || k == 2 {
			sx = -1
		}
		if k >= 2 {
			sy = -1
		}
		return gfx.Point{X: corner[k].X + sx*rx, Y: corner[k].Y + sy*ry}
	}
	const arcLen = math.Pi / 8 // a 45 degree arc of an ellipse, per unit of rx + ry
	var path gfx.Path
	var length float64
	d := dir[i]
	ka, kb := i, (i+1)%4
	var s0, s1 gfx.Point // the straight part
	if rx, ry := radii(ka); rx > 0 && ry > 0 {
		cen := center(ka, rx, ry)
		path.MoveTo(ellipsePoint(cen, rx, ry, base[ka]+1))
		addArc45(&path, cen, rx, ry, base[ka]+1)
		s0 = ellipsePoint(cen, rx, ry, base[ka]+2)
		length += float64(arcLen * float64(rx+ry))
	} else {
		s0 = corner[ka]
		if extend {
			e := bw[(i+3)%4] / 2
			s0 = gfx.Point{X: s0.X - d.X*e, Y: s0.Y - d.Y*e}
		}
		path.MoveTo(s0)
	}
	if rx, ry := radii(kb); rx > 0 && ry > 0 {
		cen := center(kb, rx, ry)
		s1 = ellipsePoint(cen, rx, ry, base[kb])
		path.LineTo(s1)
		addArc45(&path, cen, rx, ry, base[kb])
		length += float64(arcLen * float64(rx+ry))
	} else {
		s1 = corner[kb]
		if extend {
			e := bw[(i+1)%4] / 2
			s1 = gfx.Point{X: s1.X + d.X*e, Y: s1.Y + d.Y*e}
		}
		path.LineTo(s1)
	}
	length += math.Abs(float64(s1.X-s0.X)) + math.Abs(float64(s1.Y-s0.Y))
	return path, float32(length)
}

// sidePolygon returns the region of side i of a band whose outer edge is
// o and whose inner edge is inner (which may be empty): o (grown by one
// pixel) cut, at both corners of the side, by the line from the corner of
// o to the matching corner of o inset by the side widths (the mitered
// join of two sides), and bounded on the inner side by the edge of that
// inset rectangle, moved inwards by the radius of the inner corners so
// that it still covers the band where inner is rounded. That is Blink's
// quad of a side (outer corner, outer corner, inner corner, inner
// corner): without the bound, the wedge between two diagonals that
// converge inside the box (widths that differ a lot) reaches the opposite
// side and paints over it.
func sidePolygon(o gfx.Rect, inner gfx.RRect, bw [4]float32, i int) gfx.Path {
	g := o.Outset(1)
	poly := []gfx.Point{{X: g.X0, Y: g.Y0}, {X: g.X1, Y: g.Y0}, {X: g.X1, Y: g.Y1}, {X: g.X0, Y: g.Y1}}
	corners := [4]gfx.Point{{X: o.X0, Y: o.Y0}, {X: o.X1, Y: o.Y0}, {X: o.X1, Y: o.Y1}, {X: o.X0, Y: o.Y1}}
	diag := [4]gfx.Point{{X: bw[3], Y: bw[0]}, {X: -bw[1], Y: bw[0]}, {X: -bw[1], Y: -bw[2]}, {X: bw[3], Y: -bw[2]}}
	mx, my := (o.X0+o.X1)/2, (o.Y0+o.Y1)/2
	ref := [4]gfx.Point{{X: mx, Y: o.Y0}, {X: o.X1, Y: my}, {X: mx, Y: o.Y1}, {X: o.X0, Y: my}}[i]
	cut := func(k int) {
		org, dv := corners[k], diag[k]
		side := dv.Cross(ref.Sub(org))
		if side == 0 {
			return
		}
		f := func(q gfx.Point) float32 {
			v := dv.Cross(q.Sub(org))
			if side < 0 {
				v = -v
			}
			return v
		}
		var out []gfx.Point
		for j := range poly {
			a, b := poly[j], poly[(j+1)%len(poly)]
			fa, fb := f(a), f(b)
			if fa >= 0 {
				out = append(out, a)
			}
			if (fa >= 0) != (fb >= 0) {
				t := fa / (fa - fb)
				out = append(out, gfx.Point{X: a.X + float32((b.X-a.X)*t), Y: a.Y + float32((b.Y-a.Y)*t)})
			}
		}
		poly = out
	}
	cut(i)
	cut((i + 1) % 4)
	// The inner edge of the side, moved inwards by the inner radius.
	var r [4]gfx.Point
	if !inner.Rect.Empty() {
		r = inner.Radii
	}
	switch i {
	case 0:
		bound(&poly, 1, 1, o.Y0+bw[0]+max(r[0].Y, r[1].Y))
	case 1:
		bound(&poly, 0, -1, -(o.X1 - bw[1] - max(r[1].X, r[2].X)))
	case 2:
		bound(&poly, 1, -1, -(o.Y1 - bw[2] - max(r[2].Y, r[3].Y)))
	default:
		bound(&poly, 0, 1, o.X0+bw[3]+max(r[0].X, r[3].X))
	}
	var path gfx.Path
	for j, q := range poly {
		if j == 0 {
			path.MoveTo(q)
		} else {
			path.LineTo(q)
		}
	}
	if len(poly) > 0 {
		path.Close()
	}
	return path
}

// bound clips poly to the half-plane sign*p[axis] <= c (axis 0 is x, 1 is
// y; sign is 1 or -1).
func bound(poly *[]gfx.Point, axis int, sign, c float32) {
	f := func(q gfx.Point) float32 {
		if axis == 0 {
			return c - sign*q.X
		}
		return c - sign*q.Y
	}
	in := *poly
	var out []gfx.Point
	for j := range in {
		a, b := in[j], in[(j+1)%len(in)]
		fa, fb := f(a), f(b)
		if fa >= 0 {
			out = append(out, a)
		}
		if (fa >= 0) != (fb >= 0) {
			t := fa / (fa - fb)
			out = append(out, gfx.Point{X: a.X + float32((b.X-a.X)*t), Y: a.Y + float32((b.Y-a.Y)*t)})
		}
	}
	*poly = out
}
