package layout

import "github.com/kuronosu/tela/internal/gfx"

// Inline formatting contexts with atomic inlines (CSS 2.1 sections 9.4.2
// and 10.8; Blitz lays out Parley's inline boxes the same way). A block
// container whose content is a paragraph lays the paragraph out itself
// (a leaf that measures, core's text): its children are the atomic
// inline-level boxes of the paragraph (inline-block, inline-flex,
// inline-grid and inline replaced elements), which the paragraph places on
// its lines. The node implements InlineContainer; layout sizes and lays
// out the children for it through Atoms, so they are cached and
// invalidated like any child.

// InlineContainer is implemented by nodes that lay out inline content
// with atomic inline-level children. A node whose InlineContent reports
// true is laid out like a leaf (its size styles, padding and border; its
// content box from MeasureInline instead of Measure), whatever its
// children.
type InlineContainer interface {
	// InlineContent reports whether the node's children are the atomic
	// inlines of its own content.
	InlineContent() bool
	// MeasureInline is Measurer.Measure for the content box, with access
	// to the children: Atoms sizes them and, in a full layout, places
	// them (every child should be placed). It must be a pure function of
	// its input, the node's content and the children's results.
	// Measurement.LastBaseline is the baseline of the last line, which an
	// inline-block's baseline comes from.
	MeasureInline(in MeasureInput, atoms *Atoms) Measurement
}

// Atoms gives MeasureInline access to the children of an inline container.
type Atoms struct {
	e *Engine
	n Node
	// height is the height that percentages of the children refer to.
	height opt
	full   bool // a full layout: Size lays the children out, Place positions them
	// off is the content box's offset in the container's border box.
	off   point
	items []atomItem
}

type atomItem struct {
	out                     output
	margin, border, padding rect
	sb                      point
	rel                     point // relative positioning offset
	loc                     point
	placed, sized           bool
}

// AtomSize is the margin box of an atomic inline and its baseline.
type AtomSize struct {
	Width, Height float32
	// Baseline is the distance from the top of the margin box to the
	// baseline, when HasBaseline is set; otherwise the bottom margin edge
	// sits on the line's baseline (CSS 2.1 section 10.8.1: replaced
	// boxes, inline-blocks without in-flow line boxes or with an overflow
	// other than visible).
	Baseline    float32
	HasBaseline bool
}

// Len returns the number of children.
func (a *Atoms) Len() int { return len(a.items) }

// Full reports a full layout: the last MeasureInline of a layout pass,
// whose sizes and placements are the children's layouts.
func (a *Atoms) Full() bool { return a.full }

// Height returns the height that percentages of the inline content refer
// to, false if it is not definite (InlineHeight).
func (a *Atoms) Height() (float32, bool) { return a.height.v, a.height.ok }

// InlineHeight returns the height that percentages of the inline content of
// n refer to, as last laid out: that of its content box or, if n is
// Anonymous, of the one around it. It is false if it is not definite, an
// auto height among them: a percentage is then auto (CSS 2.1 sections 9.3.2
// and 10.5).
func InlineHeight(n Node) (float32, bool) {
	d := n.LayoutData()
	if !d.hasLast {
		return 0, false
	}
	h := inlineHeight(n.LayoutStyle(), &d.last)
	return h.v, h.ok
}

func inlineHeight(st *Style, in *input) opt {
	if st.Anonymous {
		return in.parent.h
	}
	var h opt
	if in.knownDefinite.h {
		h = in.known.h
	}
	if !h.ok && in.sizing == inherentSize {
		h = st.Height.resolveSize(in.parent.h).maybeClamp(st.MinHeight.resolveSize(in.parent.h), st.MaxHeight.resolveSize(in.parent.h))
	}
	pb := st.Padding.resolveOrZero(in.parent.w).add(st.Border.resolveOrZero(in.parent.w)).vsum()
	return h.subF(pb + st.scrollbarGutter().y).maxF(0)
}

// inlineHeightChanged reports whether the InlineHeight of a node with style
// st differs between two of its full layouts, whose results may be the same.
func inlineHeightChanged(st *Style, a, b *input) bool {
	if a.known.h == b.known.h && a.knownDefinite.h == b.knownDefinite.h && a.parent == b.parent && a.sizing == b.sizing {
		return false
	}
	return inlineHeight(st, a) != inlineHeight(st, b)
}

// readWidth reports whether the size of a child can change with the width of
// its line though it fits in it: one with a percentage of that width.
func (a *Atoms) readWidth() bool {
	for i := range a.items {
		s := a.n.LayoutChild(i).LayoutStyle()
		if s.Margin.hasPercent() || !s.keepsInset() || !s.Width.isOwn() || !s.MinWidth.isOwn() || !s.MaxWidth.isOwn() || s.NoNaturalSize {
			return true
		}
	}
	return false
}

// Intrinsic returns the min-content and max-content contributions of
// child i: its margin box widths (percentage margins count as zero).
func (a *Atoms) Intrinsic(i int) (minW, maxW float32) {
	c := a.n.LayoutChild(i)
	st := c.LayoutStyle()
	margin := st.Margin.resolveOrZero(none).hsum()
	pb := st.Padding.resolveOrZero(none).add(st.Border.resolveOrZero(none)).sum()
	sz, minSize, maxSize := a.e.ratioSizes(c, st, optSize{})
	known := sz.maybeClamp(minSize, maxSize)
	if st.Replaced {
		minW = a.e.replacedSize(c, st, pb, optSize{}, replacedAxis{}, replacedAxis{}).w
		maxW = minW
	} else if known.w.ok {
		minW = fmax(known.w.v, pb.w)
		maxW = minW
	} else {
		known.h = none
		measure := func(space AvailableSpace) float32 {
			return a.e.measureChildSize(a.n, c, known, optSize{}, availSize{space, space}, inherentSize, horizontal)
		}
		if k, space, _ := resolveSizingKeyword(st.Width, none, none); k == keywordMeasure {
			minW = measure(space) // w-min, w-max: the same in both
			maxW = minW
		} else {
			minW, maxW = measure(MinContentConstraint), measure(MaxContentConstraint)
		}
	}
	return st.contribution(minW, pb.w, MinContentConstraint) + margin, maxW + margin
}

// Size returns the margin box and baseline of child i laid out in an
// inline formatting context whose content box is avail wide (CSS 2.1
// section 10.3.9: an auto width is fit-content within it). In a full
// layout the child is laid out completely; Place positions it.
func (a *Atoms) Size(i int, avail float32) AtomSize {
	if !(avail >= 0) || avail > inf {
		avail = 0
	}
	e, n := a.e, a.n
	c := n.LayoutChild(i)
	st := c.LayoutStyle()
	it := &a.items[i]
	basis := some(avail)
	parent := optSize{basis, a.height}
	// Auto margins of inline-level boxes are 0 (CSS 2.1 10.3.9, 10.6.2).
	margin := st.Margin.resolveMargins(basis).or0()
	padding := st.Padding.resolveOrZero(basis)
	border := st.Border.resolveOrZero(basis)
	stretchW := fmax(0, avail-margin.hsum())
	sz, minSize, maxSize := e.ratioSizes(c, st, parent)
	var known optSize
	if st.Replaced {
		known = e.replacedSize(c, st, padding.add(border).sum(), parent, replacedAxis{avail: some(stretchW)}, replacedAxis{}).opts()
	} else {
		w := sz.w
		if !w.ok {
			measure := func(space AvailableSpace) opt {
				return some(e.measureChildSize(n, c, optSize{}, parent, availSize{space, MaxContentConstraint}, inherentSize, horizontal))
			}
			switch k, s, exact := resolveSizingKeyword(st.Width, some(stretchW), basis); k {
			case keywordExact:
				w = some(exact)
			case keywordMeasure:
				w = measure(s)
			default:
				w = measure(DefiniteSpace(stretchW)) // auto: fit-content
			}
		}
		known = optSize{w: some(fclampOpt(w.v, minSize.w, maxSize.w)), h: sz.h}.maybeClamp(minSize, maxSize)
	}
	run := computeSize
	if a.full || st.Display == DisplayFlex || st.Display == DisplayGrid || known.bothSet() && !st.Replaced {
		// A flex or grid container's baseline needs its items' positions
		// (a size query that lays children out drops the cached layouts
		// that relied on them; see Engine.layout), and the size query of a
		// box whose size is known does not look at its content.
		run = performLayout
	}
	req := input{
		run: run, sizing: inherentSize, axis: axisBoth,
		known: known, knownDefinite: boolSize{true, true},
		parent: parent, avail: availSize{DefiniteSpace(stretchW), MaxContentConstraint},
	}
	out := e.child(n, c, req)
	if run == computeSize && !out.firstBaseline.ok && !out.lastBaseline.ok && c.LayoutChildCount() > 0 {
		// Its lines may all be in a flex or grid container.
		req.run = performLayout
		out = e.child(n, c, req)
	}
	var sb point
	if st.OverflowY == OverflowScroll {
		sb.x = st.ScrollbarWidth
	}
	if st.OverflowX == OverflowScroll {
		sb.y = st.ScrollbarWidth
	}
	it.out, it.margin, it.border, it.padding, it.sb, it.sized = out, margin, border, padding, sb, true
	it.rel = relativeOffset(st, parent, LTR)

	s := AtomSize{Width: out.size.w + margin.hsum(), Height: out.size.h + margin.vsum()}
	var b opt
	switch {
	case st.Replaced, st.OverflowX != OverflowVisible, st.OverflowY != OverflowVisible:
	case st.Display == DisplayFlex, st.Display == DisplayGrid:
		// inline-flex and inline-grid align by their first baseline.
		b = out.firstBaseline
	default:
		b = out.lastBaseline.or(out.firstBaseline)
	}
	if b.ok {
		s.Baseline, s.HasBaseline = margin.t+b.v, true
	}
	return s
}

// Place puts the margin box of child i at (x, y) in the container's
// content box. Only a full layout records it.
func (a *Atoms) Place(i int, x, y float32) {
	it := &a.items[i]
	it.loc = point{a.off.x + x + it.margin.l + it.rel.x, a.off.y + y + it.margin.t + it.rel.y}
	it.placed = true
}

// inline lays out an inline container: like a leaf, with MeasureInline as
// its measure, then, in a full layout, MeasureInline again in the final
// content box with the children laid out and placed.
func (e *Engine) inline(n Node, ic InlineContainer, st *Style, in input) output {
	a := &Atoms{e: e, n: n, height: inlineHeight(st, &in), items: make([]atomItem, n.LayoutChildCount())} // perf: reuse
	for i := range a.items {
		n.LayoutChild(i).LayoutData().parent = n
	}
	out := e.leafMeasure(n, st, in, func(known optSize, avail availSize, settled bool) measured {
		m := e.measureInline(ic, a, known, avail, settled)
		m.readsWidth = m.readsWidth || a.readWidth()
		return m
	})
	if in.run != performLayout {
		return out
	}
	parentW := in.parent.w
	padding := st.Padding.resolveOrZero(parentW)
	border := st.Border.resolveOrZero(parentW)
	g := st.scrollbarGutter()
	cw := fmax(0, out.size.w-padding.hsum()-border.hsum()-g.x)
	ch := fmax(0, out.size.h-padding.vsum()-border.vsum()-g.y)
	a.full = true
	a.off = point{border.l + padding.l, border.t + padding.t + out.contentShift}
	ic.MeasureInline(MeasureInput{Width: cw, HasWidth: true, Height: ch, HasHeight: true,
		AvailableWidth: DefiniteSpace(cw), AvailableHeight: DefiniteSpace(ch)}, a)
	placer, _ := n.(InlinePlacer)
	escapes := false
	for i := range a.items {
		it := &a.items[i]
		c := n.LayoutChild(i)
		if !it.sized {
			// Not measured by MeasureInline: give it a layout anyway.
			a.Size(i, cw)
		}
		if !it.placed {
			it.loc = a.off
		}
		cst := c.LayoutStyle()
		setLayoutOf(c, it.loc, it.out.size, it.border, it.padding, it.margin, it.sb, it.out.overflow, it.out.firstBaseline)
		if it.out.escapes && cst.passesAbs() {
			var r gfx.Rect
			inline := false
			if placer != nil {
				r, inline = placer.ContainingBlock(c, cw)
			}
			if inline {
				in := border.add(st.gutterEdges())
				out.overflow = out.overflow.union(e.layoutInInline(n, c, it.loc, r.Translate(a.off.x, a.off.y), out.size.sub(in.sum()), point{in.l, in.t}))
			} else {
				escapes = true
			}
		}
		ol := point{it.loc.x - border.l, it.loc.y - border.t}
		out.overflow = out.overflow.union(overflowContribution(ol, it.out.size, it.out.overflow, cst, st.isScrollContainer()))
	}
	e.hideChildren(n)
	if escapes && st.absContainer(n.LayoutData().parent == nil) {
		// The absolutely positioned boxes in the children whose containing
		// block is n. It has no child that is one.
		in := border.add(st.gutterEdges())
		out.overflow = out.overflow.union(e.layoutEscaped(n, out.size.sub(in.sum()), point{in.l, in.t}, st.Direction, st.isScrollContainer()))
		escapes = false
	}
	out.escapes = escapes
	return out
}

// layoutInInline lays out the absolutely positioned boxes that escape c, the
// atomic inline of n at loc, in r, the padding box of a positioned inline
// element around c (from n's border box). It returns their contribution to the
// scrollable overflow of n, whose padding box is area, at areaOffset.
func (e *Engine) layoutInInline(n, c Node, loc point, r gfx.Rect, area size, areaOffset point) rect {
	st := n.LayoutStyle()
	in := size{fmax(r.X1-r.X0, 0), fmax(r.Y1-r.Y0, 0)}
	var of rect
	if e.walkEscaped(c, loc, false, in, point{r.X0, r.Y0}, st.Direction, false, &of) {
		n.LayoutData().holdsFixed(c.LayoutData())
	}
	if of == (rect{}) {
		return of
	}
	// It is measured from the start of r.
	x, y := r.X0-areaOffset.x, r.Y0-areaOffset.y
	if st.Direction == RTL {
		x = area.w - x - in.w
	}
	return rect{l: of.l + x, r: of.r + x, t: of.t + y, b: of.b + y}
}

// measureInline calls MeasureInline like measure calls Measure.
func (e *Engine) measureInline(ic InlineContainer, a *Atoms, known optSize, avail availSize, settled bool) measured {
	in := MeasureInput{
		Width: known.w.v, HasWidth: known.w.ok,
		Height: known.h.v, HasHeight: known.h.ok,
		AvailableWidth: avail.w, AvailableHeight: avail.h,
		Final: settled,
	}
	if in.AvailableWidth.Kind == Definite && !(in.AvailableWidth.Value > 0) {
		in.AvailableWidth.Value = 0
	}
	if in.AvailableHeight.Kind == Definite && !(in.AvailableHeight.Value > 0) {
		in.AvailableHeight.Value = 0
	}
	e.measureCalls++
	r := ic.MeasureInline(in, a)
	out := measured{w: r.Width, h: r.Height, base: r.Baseline, hasBaseline: r.HasBaseline, last: r.LastBaseline, hasLast: r.HasLastBaseline, readsWidth: r.ReadsWidth}
	if known.w.ok {
		out.w = known.w.v
	}
	if known.h.ok {
		out.h = known.h.v
	}
	return out
}

// inlineContainer returns n as an InlineContainer laying out its children
// as atomic inlines, or nil.
func inlineContainer(n Node) InlineContainer {
	if ic, ok := n.(InlineContainer); ok && ic.InlineContent() {
		return ic
	}
	return nil
}
