// Copyright (c) 2018 Visly Inc. and Taffy contributors. MIT License.
// Ported from Taffy v0.14.0 (src/compute/grid/types/grid_item.rs); see
// THIRD_PARTY.md.
//
// The automatic minimum size of an item (CSS Grid 1 section 6.6) looks at
// the tracks the item spans, as the spec says; Taffy looks at every track
// of the axis.

package layout

// gridChild is an in-flow child of a grid container.
type gridChild struct {
	node  Node
	st    *Style
	index int // among all children: the placement order of equal items
}

// gridItem is an in-flow child of a grid container: its lines in the grid
// and what the algorithm reads of its style again and again. It holds no
// Node: a container keeps its items between layouts (gridState), and
// nothing there may keep a removed child alive. Axes are absolute:
// horizontal is the inline axis (columns), vertical the block axis (rows).
type gridItem struct {
	child int32 // the index among all the container's children

	// col and row are the item's lines, as indexes in the track vectors.
	col, row trackSpan

	// alignSelf and justifySelf are the item's alignment, the container's
	// align-items and justify-items when auto; when both are normal,
	// stretch, or start for an image.
	alignSelf, justifySelf Align

	flags gridFlags
}

// trackSpan is a pair of lines as indexes in a track vector (lines at even
// indexes, at most 2 x 2 x maxGridTracks).
type trackSpan struct{ start, end uint16 }

// gridFlags are flags of a gridItem. The first three have one bit per axis
// (itemScrolls << vertical).
type gridFlags uint16

const (
	itemScrolls   gridFlags = 1 << 0 // a scroll container
	itemFlexible  gridFlags = 1 << 2 // crosses a flexible track
	itemIntrinsic gridFlags = 1 << 4 // crosses an intrinsic track

	itemBaseline gridFlags = 1 << 6 // takes part in baseline alignment
	itemPlaced   gridFlags = 1 << 7 // has a placement of its own (gridPlaced)

	// itemChanged and itemRestyled: the item is in gridState.changed, for
	// its results or for its style too.
	itemChanged  gridFlags = 1 << 8
	itemRestyled gridFlags = 1 << 9
	// itemMoved: the item is in gridState.moved: it has to be laid out in
	// its grid area again, wherever that is.
	itemMoved gridFlags = 1 << 10

	// itemEscapes and itemEscapesFixed: its subtree has absolutely
	// positioned or fixed boxes that an ancestor of the container places.
	itemEscapes      gridFlags = 1 << 11
	itemEscapesFixed gridFlags = 1 << 12
)

// is reports a flag of axis a.
func (it *gridItem) is(f gridFlags, a axis) bool { return it.flags&(f<<a) != 0 }

func (it *gridItem) lines(a axis) trackSpan {
	if a == horizontal {
		return it.col
	}
	return it.row
}

// spanned returns the tracks (and inner gutters) the item spans in axis a.
func (it *gridItem) spanned(a axis, tracks []gridTrack) []gridTrack {
	l := it.lines(a)
	return tracks[l.start+1 : l.end]
}

// span returns the number of tracks the item spans in axis a.
func (it *gridItem) span(a axis) int {
	l := it.lines(a)
	return int(l.end-l.start) / 2
}

// setStyle sets what the item takes from its style st.
func (it *gridItem) setStyle(st *Style, alignItems, justifyItems Align) {
	a := st.AlignSelf
	if a == AlignNormal {
		a = alignItems
	}
	j := st.JustifySelf
	if j == AlignNormal {
		j = justifyItems
	}
	normal := AlignStretch
	if st.Replaced {
		normal = AlignStart // an image is not stretched (selfAlignment)
	}
	if a == AlignNormal {
		a = normal
	}
	if j == AlignNormal {
		j = normal
	}
	it.alignSelf, it.justifySelf = a, j
	it.flags &^= itemScrolls<<horizontal | itemScrolls<<vertical | itemBaseline
	if st.OverflowX.isScrollContainer() {
		it.flags |= itemScrolls << horizontal
	}
	if st.OverflowY.isScrollContainer() {
		it.flags |= itemScrolls << vertical
	}
	// Baseline alignment: align-self baseline, no auto block margin, and a
	// block size that does not depend on its rows (CSS Grid 1 section
	// 11.5, CSS Align 3 section 9.3).
	cyclic := st.Height.Unit == UnitPercent || st.Height.Unit == UnitCalc
	cyclic = cyclic && (it.is(itemIntrinsic, vertical) || it.is(itemFlexible, vertical))
	if a.keyword() == AlignBaseline && !st.Margin.Top.isAutoMargin() && !st.Margin.Bottom.isAutoMargin() && !cyclic {
		it.flags |= itemBaseline
	}
}

// gridBox is an item while it is measured: its node, its style, and its
// alignment and baseline shim (the extra top margin that aligns its
// baseline).
type gridBox struct {
	node                   Node
	st                     *Style
	alignSelf, justifySelf Align
	shim                   float32
}

// spannedTrackLimit returns the sum of the fixed max sizing functions
// (fit-content arguments included) of the spanned tracks sp, if all have
// one: the limit of an item's limited contributions.
func spannedTrackLimit(sp []gridTrack, basis opt) opt {
	var sum float32
	for i := range sp {
		v := sp[i].max.definiteLimit(basis)
		if !v.ok {
			return none
		}
		sum += v.v
	}
	return some(sum)
}

// spannedFixedTrackLimit is spannedTrackLimit without fit-content
// arguments: the clamp of the automatic minimum contribution.
func spannedFixedTrackLimit(sp []gridTrack, basis opt) opt {
	var sum float32
	for i := range sp {
		v := sp[i].max.definite(basis)
		if !v.ok {
			return none
		}
		sum += v.v
	}
	return some(sum)
}

// margins returns the item's margin sums for size contributions: auto
// margins are 0, percentages resolve against width, the width of its area,
// and are 0 while that is not known (they would be cyclic); the baseline
// shim adds to the top.
func (it *gridBox) margins(width opt) size {
	m := it.st.Margin
	return size{
		w: m.Left.resolveOrZero(width) + m.Right.resolveOrZero(width),
		h: m.Top.resolveOrZero(width) + it.shim + m.Bottom.resolveOrZero(width),
	}
}

// knownDimensions returns the known dimensions passed when measuring the
// item: its size styles, the stretched size of the grid area where it
// stretches, clamped by its min and max sizes.
func (e *Engine) knownDimensions(it *gridBox, area optSize) optSize {
	st := it.st
	margins := it.margins(area.w)
	if st.Replaced {
		pb := st.Padding.resolveOrZero(area.w).add(st.Border.resolveOrZero(area.w)).sum()
		x, y := gridReplacedAxes(st, area.maybeSubF(margins), it.justifySelf, it.alignSelf)
		return e.replacedSize(it.node, st, pb, area, x, y).opts()
	}
	ratio := st.aspectRatio()
	inherent, minSize, maxSize := e.ratioSizes(it.node, st, area)
	minusMargins := area.maybeSubF(margins)

	w := inherent.w
	if !w.ok {
		switch {
		case st.Width.isSizingKeyword():
			if k, _, exact := resolveSizingKeyword(st.Width, minusMargins.w, area.w); k == keywordExact {
				w = some(exact)
			}
		case !st.Margin.Left.isAutoMargin() && !st.Margin.Right.isAutoMargin() && it.justifySelf.keyword() == AlignStretch:
			w = minusMargins.w
		}
	}
	k := optSize{w, inherent.h}.applyAspectRatioClamped(ratio, minSize, maxSize)
	// A height from the width through the aspect ratio that taller content
	// exceeds is the item's to find (positionGridItem).
	if ratio.ok && !st.size().resolve(area).h.ok && k.w.ok && !st.Height.isSizingKeyword() && st.ratioGrowsHeight() {
		return optSize{w: k.w}.maybeClamp(minSize, maxSize)
	}
	if !k.h.ok {
		switch {
		case st.Height.isSizingKeyword():
			if kind, _, exact := resolveSizingKeyword(st.Height, minusMargins.h, area.h); kind == keywordExact {
				k.h = some(exact)
			}
		case !st.Margin.Top.isAutoMargin() && !st.Margin.Bottom.isAutoMargin() && it.alignSelf.keyword() == AlignStretch:
			k.h = minusMargins.h
		}
	}
	if ratio.ok && k.h.ok && !k.w.ok {
		// The width that the height of its rows gives (placeItem).
		own := st.MaxWidth.resolveSize(area.w)
		w := e.ratioWidth(it.node, st, fclampOpt(k.h.v, minSize.h, maxSize.h), area, own)
		return optSize{some(fclampOpt(w, st.MinWidth.resolveSize(area.w), own)), k.h.maybeClamp(minSize.h, maxSize.h)}
	}
	return k.applyAspectRatio(ratio).maybeClamp(minSize, maxSize)
}

// gridReplacedAxes returns what a grid area with avail for its border box
// sets of the axes of an image: justify and align are its alignment, which
// stretches it only when asked for (selfAlignment).
func gridReplacedAxes(st *Style, avail optSize, justify, align Align) (x, y replacedAxis) {
	m := st.Margin
	return replacedAxis{avail: avail.w.maxF(0), stretch: justify.keyword() == AlignStretch && !m.Left.isAutoMargin() && !m.Right.isAutoMargin()},
		replacedAxis{avail: avail.h.maxF(0), stretch: align.keyword() == AlignStretch && !m.Top.isAutoMargin() && !m.Bottom.isAutoMargin()}
}

// measureGridItem measures the item's size in axis a under the given
// available space (none: the min-content or max-content constraint of
// space).
func (e *Engine) measureGridItem(n Node, it *gridBox, a axis, area, avail optSize, space AvailableSpace) float32 {
	as := availSize{space, space}
	if avail.w.ok || avail.h.ok {
		margins := it.margins(area.w)
		if avail.w.ok {
			as.w = DefiniteSpace(avail.w.v - margins.w)
		}
		if avail.h.ok {
			as.h = DefiniteSpace(avail.h.v - margins.h)
		}
	}
	as = it.keywordAdjustedAvail(area, as)
	v := e.child(n, it.node, input{
		run: computeSize, sizing: inherentSize, axis: axisRequest(a),
		known: e.knownDimensions(it, area), knownDefinite: boolSize{true, true},
		parent: area, avail: as,
	}).size.get(a)
	if a == horizontal {
		return it.st.contribution(v, it.inlinePB(), as.w)
	}
	return v
}

// inlinePB returns the item's horizontal padding and border for size
// contributions, percentages as 0.
func (it *gridBox) inlinePB() float32 {
	return it.st.Padding.resolveOrZero(none).hsum() + it.st.Border.resolveOrZero(none).hsum()
}

// keywordAdjustedAvail replaces the available space of an axis whose size
// is a sizing keyword measured under a constraint.
func (it *gridBox) keywordAdjustedAvail(area optSize, as availSize) availSize {
	st := it.st
	if !st.Width.isSizingKeyword() && !st.Height.isSizingKeyword() {
		return as
	}
	margins := it.margins(area.w)
	if st.Width.isSizingKeyword() {
		if k, space, _ := resolveSizingKeyword(st.Width, area.w.subF(margins.w), area.w); k == keywordMeasure {
			as.w = space
		}
	}
	if st.Height.isSizingKeyword() {
		if k, space, _ := resolveSizingKeyword(st.Height, area.h.subF(margins.h), area.h); k == keywordMeasure {
			as.h = space
		}
	}
	return as
}

// optSize helpers by axis.

func (s optSize) get(a axis) opt {
	if a == horizontal {
		return s.w
	}
	return s.h
}

func (s *optSize) set(a axis, v opt) {
	if a == horizontal {
		s.w = v
	} else {
		s.h = v
	}
}

func (s availSize) get(a axis) AvailableSpace {
	if a == horizontal {
		return s.w
	}
	return s.h
}
