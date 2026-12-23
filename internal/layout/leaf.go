// Copyright (c) 2018 Visly Inc. and Taffy contributors. MIT License.
// Ported from Taffy v0.14.0 (src/compute/leaf.rs); see THIRD_PARTY.md.

package layout

// leaf computes the layout of a node without children: its size comes from
// its size styles or, where they are auto, from Measure (Taffy's
// compute_leaf_layout).
func (e *Engine) leaf(n Node, st *Style, in input) output {
	return e.leafMeasure(n, st, in, func(known optSize, avail availSize) measured {
		return e.measure(n, known, avail, in.run == performLayout)
	})
}

// leafMeasure is leaf with the content box measured by measure (Measure,
// or MeasureInline for inline containers, inline.go).
func (e *Engine) leafMeasure(n Node, st *Style, in input, measure func(known optSize, avail availSize) measured) output {
	known, parent, avail := in.known, in.parent, in.avail

	// Percentage padding and borders resolve against the containing
	// block's width on all four sides (CSS).
	margin := st.Margin.resolveOrZero(parent.w)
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
		sized := st.size().resolve(parent)
		nodeSize = known.or(sized.applyAspectRatioToWidth(ratio))
		nodeMin = st.minSize().resolve(parent).applyAspectRatio(ratio)
		nodeMax = st.maxSize().resolve(parent)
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
		s := size{nodeSize.w.v, nodeSize.h.v}.maybeClamp(nodeMin, nodeMax).maybeMax(pbSum.opts())
		return outerSize(s)
	}

	// The space available to the content box.
	aw := avail.w.maybeSet(known.w).subF(margin.hsum()).maybeSet(known.w).maybeSet(nodeSize.w)
	if aw.Kind == Definite {
		aw.Value = fclampOpt(aw.Value, nodeMin.w, nodeMax.w) - cbi.hsum()
	}
	ah := avail.h.maybeSet(known.h).subF(margin.vsum()).maybeSet(known.h).maybeSet(nodeSize.h)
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
	m := measure(measureKnown, availSize{aw, ah})

	clamped := known.or(nodeSize).unwrapOr(size{m.w + cbi.hsum(), m.h + cbi.vsum()}).maybeClamp(nodeMin, nodeMax)
	sz := size{clamped.w, clamped.h}
	switch {
	case ratioMin.ok && st.Display == DisplayFlex && st.FlexDirection.isRow():
		// A flex row's content height is measured at its max-content
		// width (ratioHeight): a leaf here stands for a row whose content
		// is one anonymous item.
		mc := measure(optSize{}, availSize{MaxContentConstraint, ah})
		sz.h = fmax(ratioMin.v, fclampOpt(mc.h+cbi.vsum(), nodeMin.h, nodeMax.h))
	case st.Replaced && ratio.ok && !nodeSize.w.ok && !nodeSize.h.ok && m.w > 0 && m.h > 0:
		sz = replacedSize(m, ratio.v, cbi.sum(), st.minSize().resolve(parent), nodeMax)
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

	var baseline opt
	if m.hasBaseline {
		baseline = some(border.t + padding.t + m.base)
	}
	last := baseline
	if m.hasLast {
		last = some(border.t + padding.t + m.last)
	}
	return output{size: sz, overflow: of, firstBaseline: baseline, lastBaseline: last}
}

// replacedSize is the border box of a replaced element, an image, whose width
// and height are both auto: its natural size, with what a min or max size
// takes from one axis taken from the other too, so that it keeps its ratio
// unless both axes are constrained against it (the table of CSS 2.1 section
// 10.4). A ratio of its own is the content box's; one of the aspect-ratio
// property is the border box's (box-sizing: border-box) and gives the height.
func replacedSize(m measured, ratio float32, pb size, min, max optSize) size {
	extra := pb
	w, h := m.w, m.h
	if d := w - float32(h*ratio); d > 0.01*w || d < -0.01*w {
		extra = size{}
		w += pb.w
		h = w / ratio
	}
	minW, minH := fmax(0, min.w.or0()-extra.w), fmax(0, min.h.or0()-extra.h)
	maxW, maxH := inf, inf
	if max.w.ok {
		maxW = fmax(0, max.w.v-extra.w)
	}
	if max.h.ok {
		maxH = fmax(0, max.h.v-extra.h)
	}
	maxW, maxH = fmax(minW, maxW), fmax(minH, maxH)
	fit := w // the width that keeps the ratio
	if w > maxW || h > maxH {
		fit = fmin(maxW, float32(maxH*w)/h)
	} else if w < minW || h < minH {
		fit = fmax(minW, float32(minH*w)/h)
	}
	return size{fmin(fmax(fit, minW), maxW) + extra.w, fmin(fmax(float32(fit*h)/w, minH), maxH) + extra.h}
}

// measured is the content size reported by a Measurer.
type measured struct {
	w, h        float32
	base        float32 // first baseline
	last        float32 // last baseline, when hasLast
	hasBaseline bool
	hasLast     bool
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
	out := measured{w: r.Width, h: r.Height, base: r.Baseline, hasBaseline: r.HasBaseline, last: r.LastBaseline, hasLast: r.HasLastBaseline}
	if known.w.ok {
		out.w = known.w.v
	}
	if known.h.ok {
		out.h = known.h.v
	}
	return out
}
