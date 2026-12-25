// Copyright (c) 2018 Visly Inc. and Taffy contributors. MIT License.
// Ported from Taffy v0.14.0 (perform_absolute_layout_on_absolute_children
// in src/compute/block.rs and src/compute/flexbox.rs); see THIRD_PARTY.md.
//
// Taffy places an absolutely positioned box against its parent. Tela, like
// CSS, places it against its nearest positioned ancestor (ARCHITECTURE
// section 9): a static parent records the box's static position and
// reports it upwards (output.escapes); the containing block lays it out
// after its own children (layoutEscaped).

package layout

// alignMode is how a static position aligns a box in one axis.
type alignMode uint8

const (
	alignStartMode alignMode = iota
	alignEndMode
	alignCenterMode
)

// staticPos is the static position of an absolutely positioned box: where
// it would be if it were in flow, as an alignment of its margin box inside
// [x0, x1] × [y0, y1] (coordinates from its parent's border box). safeX and
// safeY report a safe alignment (staticStart).
type staticPos struct {
	x0, x1, y0, y1 float32
	modeX, modeY   alignMode
	safeX, safeY   bool
}

// translate moves the static position by off.
func (s staticPos) translate(off point) staticPos {
	s.x0 += off.x
	s.x1 += off.x
	s.y0 += off.y
	s.y1 += off.y
	return s
}

// staticStart returns the start of a margin box of size sz at the static
// position [s0, s1] of one axis. A safe one that does not fit in the part of
// the containing block [c0, c1] that the static position leaves it (up to
// its aligned edge, or as much on both sides of its center) starts at the
// start of that part, its end with rtl (css-position-3 section 4.4.1).
func staticStart(mode alignMode, safe bool, s0, s1, c0, c1, sz float32, rtl bool) float32 {
	pos := s0
	switch mode {
	case alignStartMode:
		c0 = s0
	case alignEndMode:
		pos, c1 = s1-sz, s1
	case alignCenterMode:
		mid := (s0 + s1) / 2
		half := fmin(mid-c0, c1-mid)
		pos, c0, c1 = mid-sz/2, mid-half, mid+half
	}
	if safe && sz > c1-c0 {
		if rtl {
			return c1 - sz
		}
		return c0
	}
	return pos
}

// layoutAbsolute lays out an absolutely positioned box c (child of p)
// against a containing block whose padding box is area, at areaOffset from
// the containing block's border box (ported from Taffy's block version,
// for every kind of parent). sp is the static position and parentOff the
// position of p's border box, both from the containing block's border box.
// It returns the box's contribution to the containing block's scrollable
// overflow.
func (e *Engine) layoutAbsolute(p, c Node, st *Style, area size, areaOffset point, sp staticPos, dir Direction, scrolls bool, parentOff point) rect {
	loc, final, out := e.placeAbsolute(p, c, st, area, areaOffset, sp, dir, parentOff)
	// The overflow contribution is measured from the scroll origin (the
	// inline-start edge: the right side in RTL).
	rel := point{loc.x - areaOffset.x, loc.y - areaOffset.y}
	if dir == RTL {
		rel.x = area.w - rel.x - final.w
	}
	return overflowContribution(rel, final, out.overflow, st, scrolls)
}

// placeAbsolute is layoutAbsolute without the overflow contribution: it
// returns the box's border-box position from the containing block's
// border box, its size and the output of its layout.
func (e *Engine) placeAbsolute(p, c Node, st *Style, area size, areaOffset point, sp staticPos, dir Direction, parentOff point) (point, size, output) {
	ratio := st.aspectRatio()
	aw := some(area.w)
	margin := st.Margin.resolveMargins(aw)
	padding := st.Padding.resolveOrZero(aw)
	border := st.Border.resolveOrZero(aw)
	pbSum := padding.add(border).sum()

	left := st.Inset.Left.resolveSize(aw)
	right := st.Inset.Right.resolveSize(aw)
	top := st.Inset.Top.resolveSize(some(area.h))
	bottom := st.Inset.Bottom.resolveSize(some(area.h))

	// With both insets in an axis, justify-self or align-self aligns the
	// box between them, and an auto size is fit-content then.
	alignX, alignY := AlignNormal, AlignNormal
	if left.ok && right.ok {
		alignX = insetAlignment(resolveSelfAlign(st.JustifySelf, st.Direction, dir, true))
	}
	if top.ok && bottom.ok {
		alignY = insetAlignment(resolveSelfAlign(st.AlignSelf, st.Direction, dir, false))
	}

	sizeStyle := st.size()
	areaOpts := area.opts()
	own, minSize, maxSize := e.ratioSizes(c, st, areaOpts)
	minSize = minSize.or(pbSum.opts()).maybeMaxF(pbSum)
	known := own.maybeClamp(minSize, maxSize)
	if st.Replaced {
		// The insets stretch an image only if its own alignment says so.
		stretchX := left.ok && right.ok && margin.l.ok && margin.r.ok && st.JustifySelf.keyword() == AlignStretch
		stretchY := top.ok && bottom.ok && margin.t.ok && margin.b.ok && st.AlignSelf.keyword() == AlignStretch
		known = e.replacedSize(c, st, pbSum, areaOpts,
			replacedAxis{avail: some(fmax(absAvailable(area.w, left, right, sp.x0-areaOffset.x, sp.x1-areaOffset.x, sp.modeX)-margin.l.or0()-margin.r.or0(), 0)), stretch: stretchX},
			replacedAxis{avail: some(fmax(area.h-top.or0()-bottom.or0()-margin.t.or0()-margin.b.or0(), 0)), stretch: stretchY}).opts()
		minSize, maxSize = optSize{}, optSize{}
	}

	// Sizing keywords; an explicit size wins over the insets below. A height
	// from the content (contentH) is an auto one that the insets do not set.
	contentH := sizeStyle.h.isSizingKeyword() && !sizeStyle.h.isStretch()
	if contentH {
		sizeStyle.h = Auto
	}
	if !st.Replaced && (sizeStyle.w.isSizingKeyword() || sizeStyle.h.isSizingKeyword()) {
		e.resolveAbsoluteSizingKeywords(p, c, &known, sizeStyle, area, optRect{left, right, top, bottom}, margin, contentSize)
		known = known.maybeClamp(minSize, maxSize)
	}
	// Both insets in an axis give the size; with an aspect ratio, those of
	// the inline axis first, and the height is found from the width.
	if !known.w.ok && left.ok && right.ok && alignX == AlignNormal {
		known.w = some(fmax(fsubOpt(fsubOpt(area.w, margin.l), margin.r)-left.v-right.v, 0))
		known = known.maybeClamp(minSize, maxSize)
	}
	if !known.h.ok && !contentH && top.ok && bottom.ok && alignY == AlignNormal && !(ratio.ok && known.w.ok) {
		h := fclampOpt(fmax(fsubOpt(fsubOpt(area.h, margin.t), margin.b)-top.v-bottom.v, 0), minSize.h, maxSize.h)
		if ratio.ok {
			known.w = some(fclampOpt(e.ratioWidth(c, st, h, areaOpts, maxSize.w), minSize.w, maxSize.w))
		} else {
			known.h = some(h)
		}
	}

	// The space available to a shrink-to-fit box is the containing block
	// minus its margins and the insets that are set or, without any, minus
	// the static position (CSS 2 10.3.7; Taffy uses the whole containing
	// block).
	margins := margin.or0().sum()
	avail := availSize{
		DefiniteSpace(fclampOpt(absAvailable(area.w, left, right, sp.x0-areaOffset.x, sp.x1-areaOffset.x, sp.modeX)-margins.w, minSize.w, maxSize.w)),
		DefiniteSpace(fclampOpt(absAvailable(area.h, top, bottom, sp.y0-areaOffset.y, sp.y1-areaOffset.y, sp.modeY)-margins.h, minSize.h, maxSize.h)),
	}
	// The width gives an auto height through the aspect ratio, which taller
	// content exceeds while min-height is auto, as Chromium sizes an
	// absolute w-[30px] aspect-square box with 60 px of content 30x60
	// (ADR-268): the box finds it itself (ratioHeight, leaf).
	if ratio.ok && !known.h.ok {
		if !known.w.ok {
			w := e.measureChildSize(p, c, optSize{}, areaOpts, avail, contentSize, horizontal)
			known.w = some(fclampOpt(w, minSize.w, maxSize.w))
		}
		known.h = some(e.measureChildSize(p, c, known, areaOpts, avail, inherentSize, vertical))
		known = known.maybeClamp(minSize, maxSize)
	}

	// A height from the content (auto) is not definite for the box's own
	// content (percentages inside it do not resolve against it, a column
	// wraps at its max height): the box sizes itself again in that axis.
	// A fit-content width is definite (css-sizing-3).
	definite := boolSize{true, known.h.ok}
	var final size
	if known.bothSet() {
		final = size{known.w.v, known.h.v}
	} else {
		m := e.measureChildSizeBoth(p, c, known, areaOpts, avail, contentSize)
		if !known.w.ok && maxSize.w.ok && m.w > maxSize.w.v {
			// A word wider than the max width: the height is that of the
			// lines at the max width.
			m.h = e.measureChildSizeBoth(p, c, optSize{maxSize.w, known.h}, areaOpts, avail, contentSize).h
		}
		final = known.unwrapOr(m)
	}
	final = final.maybeClamp(minSize, maxSize)
	out := e.performChildLayout(p, c, contentKnown(final, definite), areaOpts, avail, contentSize)

	// Auto margins share the free space only in an axis with both insets
	// (CSS 2 10.3.7 and 10.6.4).
	var nonAuto rect
	if left.ok {
		nonAuto.l = margin.l.or0()
	}
	if right.ok {
		nonAuto.r = margin.r.or0()
	}
	if top.ok {
		nonAuto.t = margin.t.or0()
	}
	if bottom.ok {
		nonAuto.b = margin.b.or0()
	}
	var autoW, autoH float32
	if left.ok && right.ok {
		// Two auto margins are never negative: the box overflows at the end.
		autoW = autoMarginShare(margin.l, margin.r, area.w-left.v-right.v-final.w-nonAuto.hsum(), 0)
	}
	if top.ok && bottom.ok {
		// They are in the block axis, where the box is centered.
		autoH = autoMarginShare(margin.t, margin.b, area.h-top.v-bottom.v-final.h-nonAuto.vsum(), -inf)
	}
	resolved := rect{margin.l.unwrapOr(autoW), margin.r.unwrapOr(autoW), margin.t.unwrapOr(autoH), margin.b.unwrapOr(autoH)}

	var loc point
	switch {
	case alignX != AlignNormal && margin.l.ok && margin.r.ok:
		loc.x = areaOffset.x + resolved.l + alignInInsets(alignX, left.v, area.w-right.v, area.w, final.w+resolved.hsum(), dir == RTL)
	case left.ok && right.ok:
		// Over-constrained: right is ignored in LTR, left in RTL.
		if dir == RTL {
			loc.x = area.w - final.w - right.v - resolved.r + areaOffset.x
		} else {
			loc.x = left.v + resolved.l + areaOffset.x
		}
	case left.ok:
		loc.x = left.v + resolved.l + areaOffset.x
	case right.ok:
		loc.x = area.w - final.w - right.v - resolved.r + areaOffset.x
	default:
		loc.x = resolved.l + staticStart(sp.modeX, sp.safeX, sp.x0, sp.x1, areaOffset.x, areaOffset.x+area.w, final.w+resolved.hsum(), dir == RTL)
	}
	switch {
	case alignY != AlignNormal && margin.t.ok && margin.b.ok:
		loc.y = areaOffset.y + resolved.t + alignInInsets(alignY, top.v, area.h-bottom.v, area.h, final.h+resolved.vsum(), false)
	case top.ok:
		loc.y = top.v + resolved.t + areaOffset.y
	case bottom.ok:
		loc.y = area.h - final.h - bottom.v - resolved.b + areaOffset.y
	default:
		loc.y = resolved.t + staticStart(sp.modeY, sp.safeY, sp.y0, sp.y1, areaOffset.y, areaOffset.y+area.h, final.h+resolved.vsum(), false)
	}

	var sb point
	if st.OverflowY == OverflowScroll {
		sb.x = st.ScrollbarWidth
	}
	if st.OverflowX == OverflowScroll {
		sb.y = st.ScrollbarWidth
	}
	setLayoutOf(c, point{loc.x - parentOff.x, loc.y - parentOff.y}, final, border, padding, resolved, sb, out.overflow, out.firstBaseline)
	return loc, final, out
}

// insetAlignment returns a, a justify-self or align-self, as it aligns an
// absolutely positioned box between its insets: AlignNormal for the values
// that do not, stretch among them (css-position-3 section 4.4; auto is
// normal there, whatever the container's align-items).
func insetAlignment(a Align) Align {
	if a.keyword() == AlignStretch {
		return AlignNormal
	}
	return a
}

// alignInInsets returns the start of a margin box of size sz aligned by a
// between the insets a0 and a1 of a containing block of size area. A box
// that does not fit there is moved into the containing block, and one that
// does not fit in that either starts at its start (css-align-3 section
// 4.4.1), unless a is safe.
func alignInInsets(a Align, a0, a1, area, sz float32, rtl bool) float32 {
	start, end := a0, a1-sz
	if rtl {
		start, end = end, start
	}
	pos := start
	if a1-a0 < sz && a.isSafe() {
		return pos
	}
	switch a.keyword() {
	case AlignEnd, AlignFlexEnd:
		pos = end
	case AlignCenter:
		pos = (start + end) / 2
	}
	if a1-a0 < sz {
		lo, hi := fmin(a0, 0), fmax(a1, area)-sz
		switch {
		case hi >= lo:
			pos = fmin(fmax(pos, lo), hi)
		case rtl:
			pos = hi
		default:
			pos = lo
		}
	}
	return pos
}

// absAvailable returns the space available to an absolutely positioned box
// in one axis of a containing block of size area: area minus its insets
// that are set, or, when both are auto, minus the space before the static
// position (s0 and s1 are the static range from the area's start, mode the
// static alignment).
func absAvailable(area float32, start, end opt, s0, s1 float32, mode alignMode) float32 {
	var a float32
	switch {
	case start.ok || end.ok:
		a = area - start.or0() - end.or0()
	case mode == alignStartMode:
		a = area - s0
	case mode == alignEndMode:
		a = s1
	default:
		a = area
	}
	return fmax(a, 0)
}

// autoMarginShare returns the size of each auto margin of a pair: the free
// space divided between them, at least least when both are auto.
func autoMarginShare(m0, m1 opt, free, least float32) float32 {
	switch {
	case !m0.ok && !m1.ok:
		return fmax(free/2, least)
	case !m0.ok || !m1.ok:
		return free
	}
	return 0
}

// layoutEscaped lays out the absolutely positioned descendants of cb whose
// containing block is cb but whose parent is not: the boxes hoisted by
// cb's static descendants. area and areaOffset are cb's padding box.
func (e *Engine) layoutEscaped(cb Node, area size, areaOffset point, dir Direction, scrolls bool) rect {
	var of rect
	e.walkEscaped(cb, point{}, true, area, areaOffset, dir, scrolls, &of)
	return of
}

// walkEscaped lays out the absolutely positioned boxes hoisted to cb from the
// subtree of x (off is x's position from cb, top that x is cb). It reports
// whether one of them holds fixed boxes that escape it, which x did not know
// when it was laid out itself.
func (e *Engine) walkEscaped(x Node, off point, top bool, area size, areaOffset point, dir Direction, scrolls bool, of *rect) bool {
	fixed := false
	for i, count := 0, x.LayoutChildCount(); i < count; i++ {
		ch := x.LayoutChild(i)
		st := ch.LayoutStyle()
		if st.Display == DisplayNone {
			continue
		}
		d := ch.LayoutData()
		switch {
		case st.Position == PositionAbsolute:
			// cb's own absolutely positioned children are already laid
			// out; fixed ones belong to their fixed containing block.
			if !top && !st.Fixed {
				*of = of.union(e.layoutAbsolute(x, ch, st, area, areaOffset, d.static.translate(off), dir, scrolls, off))
				fixed = fixed || d.lastOut.escapesFixed && !st.ContainingBlock
			}
		case st.passesAbs() && d.hasLast && d.lastOut.escapes:
			l := d.unrounded.Location
			if e.walkEscaped(ch, point{off.x + l.X, off.y + l.Y}, false, area, areaOffset, dir, scrolls, of) {
				x.LayoutData().holdsFixed(d)
				fixed = true
			}
		}
	}
	return fixed
}

// flexAbsolute lays out the absolutely positioned children of a flex
// container if it is their containing block, or records their static
// positions for their containing block. It returns their overflow
// contribution and whether any was hoisted.
//
// Unlike Taffy, which has a flex variant of absolute layout, the children
// are laid out like those of a block container (CSS 2 10.3.7: available
// space and auto margins from the insets, percentages against the padding
// box) with the flex static position (CSS Flexbox 4.1); Chromium agrees.
func (e *Engine) flexAbsolute(n Node, st *Style, c *flexConsts) (rect, bool) {
	cb := st.absContainer(n.LayoutData().parent == nil)
	area, areaOffset := c.absoluteArea()
	mainIsRTL := c.isRow && c.layoutDir == RTL
	crossIsRTL := !c.isRow && c.layoutDir == RTL
	mainReversed := c.dir.isReverse() != mainIsRTL
	crossReversed := c.isWrapReverse != crossIsRTL
	justify := c.justifyContent
	if justify == AlignNormal {
		justify = AlignFlexStart
	}

	var of rect
	escapes := false
	for i, count := 0, n.LayoutChildCount(); i < count; i++ {
		ch := n.LayoutChild(i)
		cst := ch.LayoutStyle()
		if cst.Display == DisplayNone || cst.Position != PositionAbsolute {
			continue
		}
		alignSelf := cst.AlignSelf
		if alignSelf == AlignNormal {
			alignSelf = c.alignItems.keyword() // its safe is for the items (Chromium)
		}
		alignSelf = resolveSelfAlign(alignSelf, cst.Direction, c.layoutDir, c.isColumn)
		sp := flexStaticPos(c, justify, alignSelf, mainIsRTL, crossIsRTL, mainReversed, crossReversed)
		if cst.Fixed {
			// Laid out by its fixed containing block (fixed.go).
			ch.LayoutData().static = sp
			continue
		}
		if !cb {
			ch.LayoutData().static = sp
			escapes = true
			continue
		}
		of = of.union(e.layoutAbsolute(n, ch, cst, area, areaOffset, sp, c.layoutDir, c.scrolls, point{}))
	}
	return of, escapes
}

// absoluteArea returns the padding box of a flex container, the containing
// block of its absolutely positioned descendants, and its offset from the
// border box. A vertical scrollbar is on the inline-end side.
func (c *flexConsts) absoluteArea() (size, point) {
	in := c.border
	in.b += c.gutter.y
	if c.layoutDir == RTL {
		in.l += c.gutter.x
	} else {
		in.r += c.gutter.x
	}
	return c.containerSize.sub(in.sum()), point{in.l, in.t}
}

// flexStaticPos returns the static position of an absolutely positioned
// child of a flex container: aligned in the content box as if it were the
// only item, by justify-content and align-self (start and end follow the
// writing mode, flex-start and flex-end the flex directions; Chromium does
// not apply safe to justify-content here). These are the rules of Taffy's
// flex variant of absolute layout for auto insets.
func flexStaticPos(c *flexConsts, justify, alignSelf Align, mainIsRTL, crossIsRTL, mainReversed, crossReversed bool) staticPos {
	dir := c.dir
	mainStart := c.cbi.mainStart(dir)
	mainEnd := c.containerSize.main(dir) - c.cbi.mainEnd(dir)
	crossStart := c.cbi.crossStart(dir)
	crossEnd := c.containerSize.cross(dir) - c.cbi.crossEnd(dir)

	var mainMode alignMode
	switch k := justify.keyword(); {
	case k == AlignStart:
		mainMode = startEnd(!mainIsRTL)
	case k == AlignEnd:
		mainMode = startEnd(mainIsRTL)
	case k == AlignSpaceEvenly || k == AlignSpaceAround || k == AlignCenter:
		mainMode = alignCenterMode
	case k == AlignFlexEnd:
		mainMode = startEnd(mainReversed)
	default: // flex-start, space-between, stretch
		mainMode = startEnd(!mainReversed)
	}

	crossMode := crossModeFor(alignSelf.keyword(), crossIsRTL, crossReversed)
	safe := alignSelf.isSafe()
	if !c.isRow {
		return staticPos{x0: crossStart, x1: crossEnd, y0: mainStart, y1: mainEnd, modeX: crossMode, modeY: mainMode, safeX: safe}
	}
	return staticPos{x0: mainStart, x1: mainEnd, y0: crossStart, y1: crossEnd, modeX: mainMode, modeY: crossMode, safeY: safe}
}

// startEnd returns the start mode if start, else the end mode.
func startEnd(start bool) alignMode {
	if start {
		return alignStartMode
	}
	return alignEndMode
}

// crossModeFor returns the static cross-axis mode of an align-self value.
func crossModeFor(k Align, crossIsRTL, crossReversed bool) alignMode {
	switch k {
	case AlignStart, AlignBaseline:
		return startEnd(!crossIsRTL)
	case AlignEnd:
		return startEnd(crossIsRTL)
	case AlignCenter:
		return alignCenterMode
	case AlignFlexEnd:
		return startEnd(crossReversed)
	default: // flex-start, stretch
		return startEnd(!crossReversed)
	}
}

// contentKnown returns the known dimensions of the final layout of an
// absolutely positioned box: the axes whose size did not come from the
// content.
func contentKnown(final size, definite boolSize) optSize {
	var k optSize
	if definite.w {
		k.w = some(final.w)
	}
	if definite.h {
		k.h = some(final.h)
	}
	return k
}
