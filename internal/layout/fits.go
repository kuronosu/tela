package layout

import "math"

// The width of a flex row that its items do not fill changes nothing in it
// but itself: they neither grow nor shrink, so each has its own width, the
// same place and the same height in every width that they fit in. When only
// that width changes, because the row is a cell of a column that grew or its
// window did, the row takes it and its subtree is not visited. The cache
// keeps the least width of the content box that the items fit in
// (cache.fits), and a request in a known width is answered with the result
// in another one, if both leave them that much (cache.inWidth).

// rowNeeds returns the width that the items of a flex row laid out in one
// line need to keep the layout they have, or +Inf if it depends on the
// width of the row in other ways.
func rowNeeds(line []flexItem, c *flexConsts) float32 {
	var sum float32
	for i := range line {
		it := &line[i]
		s := it.st
		if it.flexGrow != 0 || it.marginAuto.l || it.marginAuto.r || !s.keepsInset() || s.Margin.hasPercent() ||
			s.Inset.Left.hasPercent() || s.Inset.Right.hasPercent() ||
			!s.Width.isOwn() || !s.MinWidth.isOwn() || !s.MaxWidth.isOwn() || !s.FlexBasis.isOwn() ||
			s.Replaced && s.Width.Unit != UnitPx {
			return inf
		}
		sum += it.hypoOuter.w
	}
	return sumGaps(c.gap.w, len(line)) + sum // as resolveFlexibleLengths adds them
}

// isOwn reports whether width d has no part of the parent's.
func (d Dim) isOwn() bool { return d.IsAuto() || d.Unit == UnitPx }

// hasPercent reports whether a side is a percentage.
func (e *Edges) hasPercent() bool {
	return e.Top.hasPercent() || e.Right.hasPercent() || e.Bottom.hasPercent() || e.Left.hasPercent()
}

// keepsInset reports whether the padding, the border and the height of a
// node with style s are the same in every width.
func (s *Style) keepsInset() bool {
	return !s.Padding.hasPercent() && !s.Border.hasPercent() && !s.aspectRatio().ok
}

// isPlainRow reports whether rowNeeds says all of a flex container with
// style s.
func (s *Style) isPlainRow() bool {
	return s.Display == DisplayFlex && s.FlexDirection.isRow() && s.FlexWrap == NoWrap && s.keepsInset() && !s.ColumnGap.hasPercent()
}

// inlineInset returns what the padding, the border and the scrollbar gutter
// of a node with style s (keepsInset) take of its width.
func (s *Style) inlineInset() float32 {
	return s.Padding.resolveOrZero(none).add(s.Border.resolveOrZero(none)).add(s.gutterEdges()).hsum()
}

// inWidth returns the result of in, for a plain row with style st in a known
// width, from the one it has in another width. root says that the row is the
// layout root, the containing block of what no other box contains.
func (c *cache) inWidth(st *Style, in *input, root bool) (output, bool) {
	inset := st.inlineInset()
	inner := in.known.w.v - inset
	if !(inner >= c.fits) {
		return output{}, false
	}
	key := makeKey(in)
	other := func(k *cacheKey) bool {
		o := *k
		o.known[0], o.parent[0] = key.known[0], key.parent[0]
		return o.sameRequest(&key) && math.Float32frombits(k.known[0])-inset >= c.fits
	}
	if in.run == computeSize {
		for i := range c.entries {
			// The width of the result is only right for its own request.
			if e := &c.entries[i]; in.axis == axisVertical && c.has(i) && e.key.sizeValidFor(&key) && other(&e.key) {
				return output{size: e.size, firstBaseline: e.base, lastBaseline: e.last}, true
			}
		}
		return output{}, false
	}
	if !c.hasFinal || root || st.ContainingBlock ||
		st.FlexDirection != Row || st.Direction != LTR ||
		st.JustifyContent != AlignNormal && st.JustifyContent != AlignStart && st.JustifyContent != AlignFlexStart ||
		!other(&c.finalKey) {
		return output{}, false
	}
	out := c.final
	out.size.w = inner + inset // as flexPreliminary rounds it
	return out, true
}

// rowFit is what keepsHeight reads of an item: the width of its area that it
// needs, as the inset of its content and what the content needs (cache.fits).
type rowFit struct{ inset, fits float32 }

// keepsHeight reports whether what item i asks of its rows in a grid area of
// width from holds in one of width to (areaKey): the item is a plain row as
// wide as its area, and its items fit in both.
func (ts *trackSizer) keepsHeight(i int, from, to uint32) bool {
	m := ts.m
	it := &m.items[i]
	if from == unsetKey || from == noneKey || to == noneKey || it.justifySelf.keyword() != AlignStretch {
		return false
	}
	if m.fits == nil {
		m.fits = make([]rowFit, len(m.items))
		for k := range m.fits {
			m.fits[k].fits = nan32
		}
	}
	f := m.fits[i]
	var c *cache
	if f.fits != f.fits {
		ch := ts.n.LayoutChild(int(it.child))
		st := ch.LayoutStyle()
		if !st.isPlainRow() || !st.Width.IsAuto() || !st.MinWidth.isOwn() || !st.MaxWidth.IsAuto() ||
			st.Margin.hasPercent() || st.Margin.Left.isAutoMargin() || st.Margin.Right.isAutoMargin() ||
			ch.LayoutChildCount() == 0 || inlineContainer(ch) != nil {
			return false
		}
		c = &ch.LayoutData().cache
		f = rowFit{st.inlineInset() + (st.Margin.Left.resolveOrZero(none) + st.Margin.Right.resolveOrZero(none)), c.fits}
	}
	if !(math.Float32frombits(from)-f.inset >= f.fits && math.Float32frombits(to)-f.inset >= f.fits) {
		return false
	}
	if c != nil {
		c.lent = true
		m.fits[i] = f
	}
	return true
}

// childFits records that the row of c, a child of the node of d, was laid out
// and may need another width than the grid keeps.
func (d *Data) childFits(c *Data) {
	if m := d.grid; m != nil && m.fits != nil {
		if i := int(c.gridItem) - 1; i >= 0 && i < len(m.fits) {
			m.fits[i].fits = nan32
		}
	}
}
