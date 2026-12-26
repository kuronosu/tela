// Copyright (c) 2018 Visly Inc. and Taffy contributors. MIT License.
// Ported from Taffy v0.14.0 (src/compute/leaf.rs); see THIRD_PARTY.md.

package layout

// leaf computes the layout of a node without children: its size comes from
// its size styles or, where they are auto, from Measure (Taffy's
// compute_leaf_layout).
func (e *Engine) leaf(n Node, st *Style, in input) output {
	if st.Replaced {
		return e.leafReplaced(n, st, in)
	}
	return e.leafMeasure(n, st, in, func(known optSize, avail availSize, _ bool) measured {
		return e.measure(n, known, avail, in.run == performLayout)
	})
}

// leafMeasure is leaf with the content box measured by measure (Measure,
// or MeasureInline for inline containers, inline.go); settled tells it that
// the available width is the width of the content box.
func (e *Engine) leafMeasure(n Node, st *Style, in input, measure func(known optSize, avail availSize, settled bool) measured) output {
	known, parent, avail := in.known, in.parent, in.avail

	// Percentage padding and borders resolve against the containing
	// block's width on all four sides (CSS).
	padding := st.Padding.resolveOrZero(parent.w)
	border := st.Border.resolveOrZero(parent.w)
	pb := padding.add(border)
	pbSum := pb.sum()

	// In contentSize mode the node's size styles are ignored.
	var nodeSize, nodeMin, nodeMax optSize
	var ratio, ratioMin opt
	if in.sizing == contentSize {
		nodeSize = known
	} else {
		ratio = st.aspectRatio()
		sized, minSize, maxSize := e.ratioSizes(n, st, parent)
		nodeSize = known.or(sized)
		nodeMin, nodeMax = minSize, maxSize
		// A height from a known width through the aspect ratio: taller
		// content makes the box taller while its min-height is auto
		// (ratioGrowsHeight, as ratioHeight does for containers; text
		// with an explicit width and aspect-[2] has its lines' height in
		// Chromium), else it is the height.
		if w := nodeSize.w; ratio.ok && w.ok && !nodeSize.h.ok {
			rh := fclampOpt(w.v/ratio.v, nodeMin.h, nodeMax.h)
			if st.ratioGrowsHeight() {
				ratioMin = some(rh)
			} else {
				nodeSize.h = some(rh)
			}
		}
	}

	// A node that scrolls vertically reserves horizontal space for its
	// scrollbar, and the other way round.
	gutter := st.scrollbarGutter()
	cbi := pb
	cbi.r += gutter.x
	cbi.b += gutter.y

	// Return early if both dimensions are known.
	if in.run == computeSize && nodeSize.bothSet() {
		s := known.unwrapOr(size{nodeSize.w.v, nodeSize.h.v}.maybeClamp(nodeMin, nodeMax)).maybeMax(pbSum.opts())
		return outerSize(s)
	}

	// The space available to the content box.
	aw := avail.w.maybeSet(known.w).maybeSet(nodeSize.w)
	if aw.Kind == Definite {
		aw.Value = fclampOpt(aw.Value, nodeMin.w, nodeMax.w) - cbi.hsum()
	}
	ah := avail.h.maybeSet(known.h).maybeSet(nodeSize.h)
	if ah.Kind == Definite {
		ah.Value = fclampOpt(ah.Value, nodeMin.h, nodeMax.h) - cbi.vsum()
	}

	// Known dimensions are the border box; Measure gets the content box.
	// (Taffy passes the border box, so text with padding wrapped at the
	// wrong width in size queries.) In a full layout the node's size is
	// already known; the content is laid out into it (Measure gets it as
	// available space).
	var measureKnown optSize
	if in.run != performLayout {
		measureKnown = known.maybeSubF(cbi.sum()).maybeMaxF(size{})
	}
	m := measure(measureKnown, availSize{aw, ah}, nodeSize.w.ok)

	settled := known.or(nodeSize)
	// The content of a leaf that is a flex row or a grid stands for one
	// anonymous item, which is as wide as its longest word.
	item := st.Display == DisplayGrid || st.Display == DisplayFlex && st.FlexDirection.isRow()
	if w := fclampOpt(settled.w.unwrapOr(m.w+cbi.hsum()), nodeMin.w, nodeMax.w); !item && m.w+cbi.hsum() > w+overflowEpsilon {
		// Content wider than the box (a long word): it overflows, and its
		// lines are those of the box's width, not those of the content's
		// (Taffy keeps the latter; Chromium does not).
		over := m.w
		m = measure(optSize{w: some(fmax(0, w-cbi.hsum())), h: measureKnown.h}, availSize{aw, ah}, true)
		m.w = over
	} else if minW := st.MinWidth.resolveSize(parent.w).or0(); m.readsWidth && !settled.w.ok && minW > m.w+cbi.hsum()+overflowEpsilon {
		// Its min width makes the box wider than its content, here or, in
		// contentSize mode, in the parent, which asks no more.
		content := m.w
		m = measure(optSize{w: some(minW - cbi.hsum()), h: measureKnown.h}, availSize{aw, ah}, true)
		m.w = content
	}
	clamped := settled.unwrapOr(size{m.w + cbi.hsum(), m.h + cbi.vsum()}).maybeClamp(nodeMin, nodeMax)
	sz := size{clamped.w, clamped.h}
	switch {
	case ratioMin.ok && st.Display == DisplayFlex && st.FlexDirection.isRow():
		// A flex row's content height is measured at its max-content
		// width (ratioHeight): a leaf here stands for a row whose content
		// is one anonymous item.
		mc := measure(optSize{}, availSize{MaxContentConstraint, ah}, false)
		sz.h = fmax(ratioMin.v, fclampOpt(mc.h+cbi.vsum(), nodeMin.h, nodeMax.h))
	case ratioMin.ok:
		sz.h = fmax(sz.h, ratioMin.v)
	case ratio.ok && !nodeSize.h.ok:
		// A width from the content.
		sz.h = fmax(sz.h, clamped.w/ratio.v)
	}
	sz = sz.maybeMax(pbSum.opts())

	// The scrollable overflow of a leaf is its content; a scroll
	// container's end padding is part of it.
	startPad, endPad := padding.l, padding.r
	if st.Direction == RTL {
		startPad, endPad = padding.r, padding.l
	}
	of := rect{r: startPad + m.w, b: padding.t + m.h}
	if st.isScrollContainer() {
		of.r += endPad
		of.b += padding.b
	}

	// align-content moves the lines of a block as one box (as block does
	// with children).
	var shift float32
	if st.AlignContent != AlignNormal && st.Display == DisplayBlock {
		h := m.h
		if m.hasContent {
			h = m.content
			of.b += h - m.h
		}
		shift = blockContentOffset(sz.h-cbi.vsum()-h, st.AlignContent)
		of.b += shift
	}
	if m.clipped {
		of = rect{}
	}

	var baseline opt
	if m.hasBaseline {
		baseline = some(border.t + padding.t + shift + m.base)
	}
	last := baseline
	if m.hasLast {
		last = some(border.t + padding.t + shift + m.last)
	}
	return output{size: sz, overflow: of, firstBaseline: baseline, lastBaseline: last, contentShift: shift}
}

// overflowEpsilon is the difference between the widths of a box and of its
// content that is only float rounding.
const overflowEpsilon = 1.0 / 1024

// measured is the content size reported by a Measurer.
type measured struct {
	w, h        float32
	base        float32 // first baseline
	last        float32 // last baseline, when hasLast
	hasBaseline bool
	hasLast     bool
	content     float32 // what align-content moves, when hasContent
	hasContent  bool
	clipped     bool
	readsWidth  bool // a wider box can change the content (Measurement.ReadsWidth, Atoms.readWidth)
}

// measure asks a leaf for its content size. Known dimensions are passed
// through; negative definite space is passed as 0.
func (e *Engine) measure(n Node, known optSize, avail availSize, final bool) measured {
	if known.bothSet() {
		return measured{w: known.w.v, h: known.h.v}
	}
	m, ok := n.(Measurer)
	if !ok {
		return measured{w: known.w.or0(), h: known.h.or0()}
	}
	in := MeasureInput{
		Width: known.w.v, HasWidth: known.w.ok,
		Height: known.h.v, HasHeight: known.h.ok,
		AvailableWidth: avail.w, AvailableHeight: avail.h,
		Final: final,
	}
	if in.AvailableWidth.Kind == Definite && !(in.AvailableWidth.Value > 0) {
		in.AvailableWidth.Value = 0
	}
	if in.AvailableHeight.Kind == Definite && !(in.AvailableHeight.Value > 0) {
		in.AvailableHeight.Value = 0
	}
	e.measureCalls++
	r := m.Measure(in)
	out := measured{w: r.Width, h: r.Height, base: r.Baseline, hasBaseline: r.HasBaseline, last: r.LastBaseline, hasLast: r.HasLastBaseline, content: r.ContentHeight, hasContent: r.HasContentHeight, clipped: r.Clipped, readsWidth: r.ReadsWidth}
	if known.w.ok {
		out.w = known.w.v
	}
	if known.h.ok {
		out.h = known.h.v
	}
	return out
}
