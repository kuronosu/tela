// Copyright (c) 2018 Visly Inc. and Taffy contributors. MIT License.
// Ported from Taffy v0.14.0 (src/compute/grid/mod.rs); see THIRD_PARTY.md.
// Not ported: box-sizing: content-box, subgrid, masonry, layout
// containment and detailed grid information.
//
// Absolutely positioned children follow Tela's containing blocks
// (absolute.go): a positioned grid lays them out in their grid area (or
// its padding box for auto lines) with CSS 2's rules; a static grid
// records their static position (CSS Grid 1 section 9.2: the content box
// as a grid area, aligned by justify-self and align-self) for the nearest
// positioned ancestor. The container's first baseline is the first
// baseline of the first item of its first row (CSS Grid 1 section 10.8);
// Taffy uses that item's bottom edge unless it is baseline-aligned.

package layout

// emptyGrid is the template of a grid container without one.
var emptyGrid GridTemplate

// grid computes the layout of a grid container (Taffy's
// compute_grid_layout).
func (e *Engine) grid(n Node, st *Style, in input) output {
	known, parent, avail := in.known, in.parent, in.avail
	dir := st.Direction
	rtl := dir == RTL

	// 1. The available grid space.
	padding := st.Padding.resolveOrZero(parent.w)
	border := st.Border.resolveOrZero(parent.w)
	pb := padding.add(border)
	pbSize := pb.sum()
	minSize, maxSize := st.ratioLimits(parent, in.sizing)
	var preferred optSize
	if in.sizing == inherentSize {
		preferred, _, _ = e.ratioSizes(n, st, parent)
	}

	// A vertical scrollbar takes space on the inline-end side.
	gutter := st.scrollbarGutter()
	cbi := pb
	cbi.b += gutter.y
	if rtl {
		cbi.l += gutter.x
	} else {
		cbi.r += gutter.x
	}
	scrolls := st.isScrollContainer()

	alignContent := st.AlignContent
	if alignContent == AlignNormal {
		alignContent = AlignStretch
	}
	justifyContent := st.JustifyContent
	if justifyContent == AlignNormal {
		justifyContent = AlignStretch
	}

	styled := known.or(preferred)
	outer := styled.maybeClamp(minSize, maxSize).maybeMaxF(pbSize)

	// The size is all the caller wants and the styles determine it.
	if in.run == computeSize {
		if outer.bothSet() {
			return outerSize(size{outer.w.v, outer.h.v})
		}
		if in.axis == axisHorizontal && outer.w.ok {
			return outerSize(size{outer.w.v, 0})
		}
	}

	// An auto width under definite available space is fit-content:
	// min(max-content, max(min-content, available)), from the grid sized
	// under max-content and min-content constraints (CSS Grid 1 section
	// 12.1, CSS 2 10.3.7). Taffy sizes the tracks in the available space
	// directly.
	if !outer.w.ok && avail.w.Kind == Definite {
		space := avail.w.Value - st.Margin.resolveOrZero(parent.w).hsum()
		probe := func(s AvailableSpace) float32 {
			return e.layout(n, input{run: computeSize, sizing: in.sizing, axis: axisHorizontal,
				known: known, knownDefinite: in.knownDefinite, parent: parent, avail: availSize{s, avail.h}}).size.w
		}
		w := probe(MaxContentConstraint)
		if w > space {
			w = fmax(probe(MinContentConstraint), space)
		}
		w = fmax(fclampOpt(w, minSize.w, maxSize.w), pbSize.w)
		styled.w, outer.w = some(w), some(w)
		if in.run == computeSize {
			if outer.bothSet() {
				return outerSize(size{outer.w.v, outer.h.v})
			}
			if in.axis == axisHorizontal {
				return outerSize(size{w, 0})
			}
		}
	}

	// The available grid space (CSS Grid 1 section 11.1): the content box
	// where the size is known, else the sizing constraint; an auto height
	// is a max-content constraint (Taffy uses the available space).
	constrained := avail
	if styled.w.ok {
		constrained.w = DefiniteSpace(styled.w.v)
	}
	if styled.h.ok {
		constrained.h = DefiniteSpace(styled.h.v)
	} else if avail.h.Kind == Definite {
		constrained.h = MaxContentConstraint
	}
	constrained.w = constrained.w.maybeClamp(minSize.w, maxSize.w).maxF(pbSize.w)
	constrained.h = constrained.h.maybeClamp(minSize.h, maxSize.h).maxF(pbSize.h)
	availGrid := availSize{constrained.w.subF(cbi.hsum()), constrained.h.subF(cbi.vsum())}

	innerMin := minSize.maybeSubF(cbi.sum())
	innerMax := maxSize.maybeSubF(cbi.sum())
	inner := outer.maybeSubF(cbi.sum())

	// 2. The explicit grid. The container's size, else its max size, sets
	// the most auto repetitions that fit; else its min size the fewest that
	// fill it.
	g := st.Grid
	if g == nil {
		g = &emptyGrid
	}
	fitSize := outer.or(maxSize).or(minSize).maybeClamp(minSize, maxSize).maybeMaxF(pbSize).maybeSubF(cbi.sum())
	colReps, colCount := explicitGridSize(&g.Columns, st.ColumnGap, fitSize.w, outer.w.or(maxSize.w).ok)
	rowReps, rowCount := explicitGridSize(&g.Rows, st.RowGap, fitSize.h, outer.h.or(maxSize.h).ok)

	// The placement of the items, and the tracks: 2 to 5 (newGridState),
	// kept from the last layout of the grid if only its items' results
	// changed.
	m := e.gridStateOf(n, st, colReps, colCount, rowReps, rowCount)
	columns, rows := m.columns, m.rows
	setAlignAdj(columns, 0)
	setAlignAdj(rows, 0)

	// 6. Track sizing.
	s := m.slot(e, gridKey{availGrid, inner, innerMin, innerMax})
	cols := trackSizer{e: e, n: n, m: m, a: horizontal, tracks: columns, other: rows, inner: inner, minSize: innerMin.w, maxSize: innerMax.w,
		align: justifyContent, otherAlign: alignContent, avail: availGrid.w, fromMax: true, set: &m.cols, order: m.colOrder}
	if m.pctCols {
		cols.set = &s.cols // each space has its percentages
	}
	lines := trackSizer{e: e, n: n, m: m, a: vertical, tracks: rows, other: columns, inner: inner, minSize: innerMin.h, maxSize: innerMax.h,
		align: alignContent, otherAlign: justifyContent, avail: availGrid.h, set: &s.rows, order: m.rowOrder}

	// Items whose width depends on their height (an aspect ratio and an
	// auto width) are measured with an estimate of the rows: the rows
	// sized first with the columns at their fixed max sizes, as Chromium
	// does. Otherwise rows count as infinite unless their max size is
	// fixed (CSS Grid 1 section 12.1, Taffy).
	estimated := false
	if m.blockSized {
		first := lines
		first.fromMax, first.set = true, new(gridSizes)
		estimated = first.run(false)
		cols.fromMax = false
	}
	sameCols := cols.size(&s.colResult, true)
	colSum := sumBase(columns)
	inner.w = inner.w.or(some(colSum))
	lines.inner = inner
	sameRows := lines.size(&s.rowResult, sameCols)
	rowSum := sumBase(rows)
	inner.h = inner.h.or(some(rowSum))

	// The container's size.
	borderBox := size{
		w: fmax(fclampOpt(styled.w.unwrapOr(colSum+cbi.hsum()), minSize.w, maxSize.w), pbSize.w),
		h: fmax(fclampOpt(styled.h.unwrapOr(rowSum+cbi.vsum()), minSize.h, maxSize.h), pbSize.h),
	}
	content := size{fmax(0, borderBox.w-cbi.hsum()), fmax(0, borderBox.h-cbi.vsum())}

	// 7. Percentage tracks of a container sized by its content resolve
	// against the content box now.
	if !availGrid.w.isDefinite() {
		resolvePercentTracks(columns, content.w)
	}
	if !availGrid.h.isDefinite() {
		resolvePercentTracks(rows, content.h)
	}

	// Columns are sized again (once) when the container's width was
	// indefinite and a column uses a percentage, or when the min-content
	// contribution of an item crossing an intrinsic column changed; rows
	// likewise after them. Size queries do this too (Taffy returns before
	// it; Chromium's intrinsic sizes include it).
	rerunCols := !avail.w.isDefinite() && m.pctCols
	colChanged, rowChanged := false, false
	cols.inner, cols.fromMax = inner, false
	if !rerunCols && m.intrinsicCols {
		colChanged = !cols.widthsHold(s, sameCols && sameRows)
		rerunCols = colChanged
	}
	if rerunCols {
		g := newGridAgain(&cols, &lines, estimated, s.colResult.ran, s.rowResult.ran)
		cols.again, lines.again, lines.inner = g, g, inner
		if colChanged {
			g.contributionChanged(&cols)
		} else {
			g.clear(horizontal)
		}
		g.sortBaselines(m)
		cols.run(false)
		rerunRows := (!avail.h.isDefinite() || !styled.h.ok) && m.pctRows
		if rerunRows {
			g.clear(vertical)
		} else {
			rowChanged = g.contributionChanged(&lines)
			rerunRows = rowChanged
		}
		if rerunRows {
			lines.run(false)
		}
	}
	if colChanged && !m.pctCols {
		borderBox.w = fmax(fclampOpt(styled.w.unwrapOr(sumBase(columns)+cbi.hsum()), minSize.w, maxSize.w), pbSize.w)
		content.w = fmax(0, borderBox.w-cbi.hsum())
	}
	if rowChanged && !m.pctRows {
		borderBox.h = fmax(fclampOpt(styled.h.unwrapOr(sumBase(rows)+cbi.vsum()), minSize.h, maxSize.h), pbSize.h)
		content.h = fmax(0, borderBox.h-cbi.vsum())
	}
	if in.run == computeSize {
		return outerSize(borderBox)
	}

	// 8. Track alignment. In RTL the columns are laid out right to left
	// and the vertical scrollbar is on the left.
	colOrigin := padding.l
	if rtl {
		colOrigin += fmin(gutter.x, fmax(borderBox.w-pbSize.w, 0))
	}
	alignTracks(content.w, colOrigin, border.l, columns, justifyContent, rtl)
	alignTracks(content.h, padding.t, border.t, rows, alignContent, false)

	// 9. Size, align and position the items.
	gs := &gridItemSizing{justifyItems: st.JustifyItems, alignItems: st.AlignItems, dir: dir, containerW: borderBox.w, border: border, scrolls: scrolls}
	m.place(e, n, gs)
	of, escapes := m.overflowUnion, m.escapes

	// Absolutely positioned children; fixed ones are laid out by their
	// fixed containing block (fixed.go).
	cb := st.absContainer(n.LayoutData().parent == nil)
	var absOf rect
	for _, i := range m.outOfFlow {
		ch := n.LayoutChild(int(i))
		cst := ch.LayoutStyle()
		if cst.Display == DisplayNone {
			e.hideChild(n, ch)
			continue
		}
		if !cb || cst.Fixed {
			// The static position: the content box as the grid area.
			box := rect{l: cbi.l, r: borderBox.w - cbi.r, t: cbi.t, b: borderBox.h - cbi.b}
			ch.LayoutData().static = gridStaticPos(box, cst, gs, false)
			escapes = escapes || !cst.Fixed
			continue
		}
		area := gridAbsoluteArea(m.names, m.colCounts, m.rowCounts, columns, rows, cst, borderBox, border, gutter, rtl)
		sp := gridStaticPos(area, cst, gs, true)
		loc, final, out := e.placeAbsolute(n, ch, cst, size{area.r - area.l, area.b - area.t}, point{area.l, area.t}, sp, dir, point{})
		cl := point{loc.x - border.l, loc.y - border.t}
		if rtl {
			cl.x = borderBox.w - (loc.x + final.w) - border.r
		}
		absOf = absOf.union(overflowContribution(cl, final, out.overflow, cst, scrolls))
	}
	if cb && escapes {
		in := border
		in.b += gutter.y
		if rtl {
			in.l += gutter.x
		} else {
			in.r += gutter.x
		}
		absOf = absOf.union(e.layoutEscaped(n, borderBox.sub(in.sum()), point{in.l, in.t}, dir, scrolls))
		escapes = false
	}

	// A scroll container's end padding is part of its scrollable overflow.
	if scrolls {
		if rtl {
			of.r += padding.l
		} else {
			of.r += padding.r
		}
		of.b += padding.b
	}
	of = of.union(absOf)

	m.trim()
	baseline := m.containerBaseline()
	return output{size: borderBox, overflow: of, firstBaseline: baseline, lastBaseline: baseline, escapes: escapes}
}

// dependsOnBlockSize reports whether an item's width depends on its
// height: it has an aspect ratio, as every image has, and no width of its
// own.
func dependsOnBlockSize(st *Style) bool {
	if !st.aspectRatio().ok && !st.Replaced {
		return false
	}
	switch st.Width.Unit {
	case UnitPx, UnitPercent, UnitCalc:
		return false
	}
	return true
}

func sumBase(tracks []gridTrack) float32 {
	var s float32
	for i := range tracks {
		s += tracks[i].base
	}
	return s
}

func usesPercentage(tracks []gridTrack) bool {
	for i := range tracks {
		if tracks[i].usesPercentage() {
			return true
		}
	}
	return false
}

// resolvePercentTracks clamps the base sizes of percentage tracks, which
// were sized as auto, by their percentages of the content box.
func resolvePercentTracks(tracks []gridTrack, content float32) {
	for i := range tracks {
		t := &tracks[i]
		t.base = fclampOpt(t.base, t.min.percentOf(content), t.max.percentOf(content))
	}
}

// gridStaticPos returns the static position of an absolutely positioned
// child in area (border-box coordinates): aligned by its justify-self and
// align-self (or the container's justify-items and align-items); normal,
// stretch and baseline are start. safe says whether safe alignment applies
// (Chromium applies it when the container is the containing block).
func gridStaticPos(area rect, st *Style, gs *gridItemSizing, safe bool) staticPos {
	rtl := gs.dir == RTL
	mode := func(own, container Align, inline bool) (alignMode, bool) {
		a := own
		if a == AlignNormal {
			a = container
		}
		a = resolveSelfAlign(a, st.Direction, gs.dir, inline)
		flip := inline && rtl
		switch a.keyword() {
		case AlignEnd, AlignFlexEnd:
			return startEnd(flip), a.isSafe()
		case AlignCenter:
			return alignCenterMode, a.isSafe()
		}
		return startEnd(!flip), a.isSafe()
	}
	mx, sx := mode(st.JustifySelf, gs.justifyItems, true)
	my, sy := mode(st.AlignSelf, gs.alignItems, false)
	return staticPos{
		x0: area.l, x1: area.r, y0: area.t, y1: area.b,
		modeX: mx, modeY: my,
		safeX: safe && sx, safeY: safe && sy,
		fallbackX: startEnd(!rtl), fallbackY: alignStartMode,
	}
}

// gridAbsoluteArea returns the grid area of an absolutely positioned
// child of a grid that is its containing block, in border-box coordinates:
// its lines resolve to the edges of the tracks next to them; auto lines
// and lines outside the grid to the padding box.
func gridAbsoluteArea(names namedResolver, colCounts, rowCounts trackCounts, columns, rows []gridTrack, st *Style, bb size, border rect, gutter point, rtl bool) rect {
	idx := func(l int, ok bool, c trackCounts) (int, bool) {
		if !ok {
			return 0, false
		}
		return c.vecIndex(l)
	}
	cs, ce, csOK, ceOK := names.cols.resolve(st.GridColumn).resolveAbsolute()
	rs, re, rsOK, reOK := names.rows.resolve(st.GridRow).resolveAbsolute()
	ci0, ci0OK := idx(cs, csOK, colCounts)
	ci1, ci1OK := idx(ce, ceOK, colCounts)
	ri0, ri0OK := idx(rs, rsOK, rowCounts)
	ri1, ri1OK := idx(re, reOK, rowCounts)

	var a rect
	if rtl {
		// Columns are offset right to left: a start line is the physical
		// right edge of the track after it, an end line the left edge of
		// the track before it.
		a.l, a.r = border.l+gutter.x, bb.w-border.r
		if ci1OK {
			a.l = rtlLineAsEnd(columns, ci1)
		}
		if ci0OK {
			a.r = rtlLineAsStart(columns, ci0)
		}
	} else {
		a.l, a.r = border.l, bb.w-border.r-gutter.x
		if ci0OK {
			a.l = lineAsStart(columns, ci0)
		}
		if ci1OK {
			a.r = lineAsEnd(columns, ci1)
		}
	}
	a.t, a.b = border.t, bb.h-border.b-gutter.y
	if ri0OK {
		a.t = lineAsStart(rows, ri0)
	}
	if ri1OK {
		a.b = lineAsEnd(rows, ri1)
	}
	return a
}

// lineAsStart resolves a line used as a start edge to the start of the
// track after it (past content alignment space in the gutter).
func lineAsStart(tracks []gridTrack, i int) float32 {
	if i+1 < len(tracks) {
		return tracks[i+1].offset
	}
	return tracks[i].offset
}

// lineAsEnd resolves a line used as an end edge to the end of the track
// before it.
func lineAsEnd(tracks []gridTrack, i int) float32 {
	if i == 0 {
		if len(tracks) > 1 {
			return tracks[1].offset
		}
		return tracks[0].offset
	}
	return tracks[i].offset
}

func rtlLineAsStart(tracks []gridTrack, i int) float32 {
	switch {
	case i+1 < len(tracks):
		return tracks[i].offset
	case i == 0:
		return tracks[0].offset
	}
	return tracks[i-1].offset
}

func rtlLineAsEnd(tracks []gridTrack, i int) float32 {
	if i == 0 {
		return tracks[0].offset
	}
	return tracks[i-1].offset
}
