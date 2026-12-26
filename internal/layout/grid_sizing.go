// Copyright (c) 2018 Visly Inc. and Taffy contributors. MIT License.
// Ported from Taffy v0.14.0 (src/compute/grid/track_sizing.rs); see
// THIRD_PARTY.md.

package layout

import "math"

// trackSizer holds one run of the track sizing algorithm (CSS Grid 1
// section 11.3) in axis a.
type trackSizer struct {
	e      *Engine
	n      Node
	m      *gridState
	a      axis
	tracks []gridTrack // the axis being sized
	other  []gridTrack
	inner  optSize // the container's inner size, where known

	// minSize and maxSize are the container's inner min and max sizes in a;
	// align and otherAlign the content alignment of a and of the other axis
	// (normal resolved to stretch).
	minSize, maxSize  opt
	align, otherAlign Align
	avail             AvailableSpace

	// fromMax estimates the tracks of the other axis, which size the area
	// that the items are measured in, by the fixed values of their max
	// sizing functions (the first column pass, before the rows are sized)
	// and not by their base sizes.
	fromMax bool

	// c holds the contributions of the items, set where they are kept
	// between runs; again is the state of Taffy's second passes, whose
	// contributions are measured once and not checked again.
	c     []gridContrib
	set   *gridSizes
	again *gridAgain
	slot  *gridSlot // of the columns, for resolveBaselines

	// order is the order to go through the items in, by increasing span
	// and the ones that cross a flexible track last (nil: tree order).
	order []int32
}

// run runs the track sizing algorithm (Taffy's track_sizing_algorithm). It
// reports false if every track has a fixed size, so that no item was
// looked at. keyed says that the contributions in set are those of the
// areas that the items have now, and last is what the algorithm gave before
// for the same space (nil: not known).
func (ts *trackSizer) run(keyed bool, last *trackResult) bool {
	tracks, a := ts.tracks, ts.a

	// 11.4 Initialize track sizes.
	basis := ts.inner.get(a).or(ts.minSize)
	for i := range tracks {
		t := &tracks[i]
		t.base = t.min.definite(basis).or0()
		t.limit = t.max.definite(basis).unwrapOr(inf)
		if t.limit < t.base {
			t.limit = t.base
		}
	}

	// Fixed tracks are final already (an intrinsic min can still grow
	// beyond a fixed growth limit).
	final := true
	for i := range tracks {
		if tracks[i].base != tracks[i].limit || !tracks[i].min.definite(basis).ok {
			final = false
			break
		}
	}
	if final {
		return false
	}

	// The content alignment of the other axis spaces its tracks, which
	// items measured in this axis see as extra size.
	setAlignAdj(ts.other, gutterAlignmentAdjustment(ts.otherAlign, ts.inner.get(otherAxis(a)), ts.fromMax, ts.other))

	switch {
	case ts.again != nil:
		ts.again.prepare(ts)
	case !keyed:
		ts.key()
		if last != nil && last.ok && last.ran && last.version == ts.set.version {
			// Other areas, and the same contributions.
			for i := range tracks {
				tracks[i].base = last.base[i]
			}
			return true
		}
	}

	// 11.5 Resolve intrinsic track sizes.
	ts.resolveIntrinsic()

	// 11.6 Maximize tracks.
	maximizeTracks(tracks, ts.inner.get(a), ts.avail)

	// The last two steps only expand into space from the container's own
	// size, not into any available space.
	var expansion AvailableSpace
	switch {
	case ts.inner.get(a).ok:
		expansion = DefiniteSpace(ts.inner.get(a).v)
	case ts.avail.Kind == MinContentSpace:
		expansion = MinContentConstraint
	default:
		expansion = MaxContentConstraint
	}

	// 11.7 Expand flexible tracks.
	ts.expandFlexible(expansion)

	// 11.8 Stretch auto tracks.
	if ts.align.keyword() == AlignStretch {
		stretchAutoTracks(tracks, ts.minSize, expansion)
	}
	return true
}

// setAlignAdj gives the inner gutters of an axis their content alignment
// adjustment.
func setAlignAdj(tracks []gridTrack, adj float32) {
	for i := 2; i < len(tracks)-1; i += 2 {
		tracks[i].alignAdj = adj
	}
}

// gutterAlignmentAdjustment returns the space that the content alignment
// of an axis adds to each inner gutter, when the container's size and the
// tracks' sizes are known (Taffy's compute_alignment_gutter_adjustment).
func gutterAlignmentAdjustment(align Align, size opt, fromMax bool, tracks []gridTrack) float32 {
	if len(tracks) <= 1 {
		return 0
	}
	var outer, innerW int
	switch align.keyword() {
	case AlignSpaceBetween:
		innerW = 1
	case AlignSpaceAround:
		outer, innerW = 1, 2
	case AlignSpaceEvenly:
		outer, innerW = 1, 1
	case AlignStretch:
	default:
		outer = 1
	}
	if innerW == 0 || !size.ok {
		return 0
	}
	var sum float32
	for i := range tracks {
		v := tracks[i].estimate(fromMax, size)
		if !v.ok {
			return 0
		}
		sum += v.v
	}
	free := fmax(0, size.v-sum)
	weighted := (len(tracks)-3)/2*innerW + 2*outer
	return float32(float32(free/float32(weighted)) * float32(innerW))
}

// estimate returns the size that a track counts with while items are
// measured in the other axis (trackSizer.fromMax).
func (t *gridTrack) estimate(fromMax bool, basis opt) opt {
	if fromMax {
		return t.max.definite(basis)
	}
	return some(t.base)
}

// resolveBaselines computes the baselines of the items taking part in
// baseline alignment in each row and their shims (only rows have
// baselines in Tela), before the columns are sized (11.5.1). The baselines
// are kept (gridBases); an item whose shim changes is measured and placed
// again.
func (ts *trackSizer) resolveBaselines() {
	m := ts.m
	if m.shims == nil {
		m.shims = make([]float32, len(m.items))
	}
	b := &ts.slot.bases[0]
	if ts.again != nil {
		b = &ts.slot.bases[1]
	}
	if b.base == nil || b.inner != ts.inner {
		b.inner = ts.inner
		if b.base == nil {
			b.base = make([]float32, len(m.items))
		}
		for i := range b.base {
			b.base[i] = nan32
		}
	}
	// The items of a row share its first line, whatever their span.
	order := m.baseOrder
	for i := 0; i < len(order); {
		j := i + 1
		for j < len(order) && m.items[order[j]].row.start == m.items[order[i]].row.start {
			j++
		}
		row := order[i:j]
		i = j
		if len(row) <= 1 {
			continue
		}
		maxBase := float32(math.Inf(-1))
		for _, item := range row {
			v := b.base[item]
			if v != v {
				v = ts.measureBaseline(int(item))
				b.base[item] = v
			}
			maxBase = fmax(maxBase, v)
		}
		for _, item := range row {
			if shim := maxBase - b.base[item]; shim != m.shims[item] {
				m.shims[item] = shim
				m.remeasure(item)
			}
		}
	}
}

// measureBaseline returns the baseline of item i from the top of its margin
// box. It lays the item out, but not in its area.
func (ts *trackSizer) measureBaseline(i int) float32 {
	it := ts.box(i)
	out := ts.e.child(ts.n, it.node, input{
		run: performLayout, sizing: inherentSize, axis: axisBoth,
		knownDefinite: boolSize{true, true}, parent: ts.inner,
		avail: availSize{MinContentConstraint, MinContentConstraint},
	})
	ts.m.move(i)
	h := out.size.h
	b := out.firstBaseline.unwrapOr(h)
	if it.st.OverflowY.isScrollContainer() {
		b = fmax(fmin(b, h), 0)
	}
	return b + it.st.Margin.Top.resolveOrZero(ts.inner.w)
}

// Contributions with margins (Taffy's IntrinsicSizeMeasurer). A
// contribution is measured the first time it is asked for.

func (ts *trackSizer) minContent(i int) float32 {
	c := &ts.c[i]
	if v := c.minContent; v == v {
		return v + c.margin
	}
	return ts.measure(i, MinContentConstraint) + c.margin
}

func (ts *trackSizer) maxContent(i int) float32 {
	c := &ts.c[i]
	if v := c.maxContent; v == v {
		return v + c.margin
	}
	return ts.measure(i, MaxContentConstraint) + c.margin
}

func (ts *trackSizer) minimum(i int) float32 {
	c := &ts.c[i]
	if v := c.minimum; v == v {
		return v + c.margin
	}
	return ts.measureMinimum(i) + c.margin
}

// box returns item i to be measured.
func (ts *trackSizer) box(i int) gridBox { return ts.m.box(ts.n, i) }

// area returns the size of the grid area of item i as far as it is known
// while sizing axis a: in a, the sum of the spanned tracks if they all have
// a fixed size (min = max); in the other axis, the estimated sizes of the
// spanned tracks plus their content alignment adjustment.
func (ts *trackSizer) area(i int) optSize {
	if ts.again != nil {
		return ts.again.areas[i].size
	}
	return ts.knownArea(i)
}

func (ts *trackSizer) knownArea(i int) optSize {
	it := &ts.m.items[i]
	basis := ts.inner.get(ts.a)
	in := some(0)
	for sp, k := it.spanned(ts.a, ts.tracks), 0; k < len(sp); k++ {
		t := &sp[k]
		mn, mx := t.min.definite(basis), t.max.definite(basis)
		if !mn.ok || !mx.ok || mn.v != mx.v {
			in = none
			break
		}
		in.v += t.base
	}
	var s optSize
	s.set(ts.a, in)
	s.set(otherAxis(ts.a), ts.otherSize(it))
	return s
}

// otherSize is area in the other axis.
func (ts *trackSizer) otherSize(it *gridItem) opt {
	sum := some(0)
	basis := ts.inner.get(otherAxis(ts.a))
	for sp, k := it.spanned(otherAxis(ts.a), ts.other), 0; k < len(sp); k++ {
		v := sp[k].estimate(ts.fromMax, basis)
		if !v.ok {
			return none
		}
		sum.v += v.v + sp[k].alignAdj
	}
	return sum
}

// measure measures the min-content or max-content contribution of item i
// (without its margins).
func (ts *trackSizer) measure(i int, space AvailableSpace) float32 {
	it, area := ts.box(i), ts.area(i)
	avail := area
	avail.set(ts.a, none)
	v := ts.e.measureGridItem(ts.n, &it, ts.a, area, avail, space)
	if space.Kind == MinContentSpace {
		ts.c[i].minContent = v
	} else {
		ts.c[i].maxContent = v
	}
	return v
}

// measureMinimum measures the minimum contribution of item i (CSS Grid 1
// section 6.6): its size if that is a length or a min- or max-content
// keyword, else its min size, else 0 for a scroll container, else its
// automatic minimum size, and never less than its padding and border.
func (ts *trackSizer) measureMinimum(i int) float32 {
	it, area := ts.box(i), ts.area(i)
	v := ts.minimumOf(i, &it, area)
	ts.c[i].minimum = v
	return v
}

func (ts *trackSizer) minimumOf(i int, it *gridBox, area optSize) float32 {
	st, a := it.st, ts.a
	style, minStyle, maxStyle, pb := st.Width, st.MinWidth, st.MaxWidth, it.inlinePB()
	if a == vertical {
		style, minStyle, maxStyle = st.Height, st.MinHeight, st.MaxHeight
		pb = st.Padding.resolveOrZero(area.w).vsum() + st.Border.resolveOrZero(area.w).vsum()
	}
	minContent := func() float32 {
		if c := ts.c[i].minContent; c == c {
			return c
		}
		return ts.measure(i, MinContentConstraint)
	}
	switch style.Unit {
	case UnitPx:
		if st.Replaced {
			return minContent()
		}
		basis := area.get(a)
		return fmax(fclampOpt(style.Value, minStyle.resolveSize(basis), maxStyle.resolveSize(basis)), pb)
	case UnitMinContent, UnitMaxContent:
		return minContent() // a size of its own, whatever the area (Blink)
	}
	// Any other size depends on the area, a percentage too, and so do the
	// width and the height that an aspect ratio gives (Blink). The min size
	// of the other axis does not transfer through the ratio (Taffy transfers
	// it). A percentage min size of an indefinite area counts as 0 (its
	// length part for a calc()), not as auto (CSS Sizing 3 section 5.2.1,
	// as for flex items since ADR-157; Chromium, ADR-268).
	if v := minStyle.resolveSize(area.get(a)); v.ok {
		return fmax(v.v, pb)
	}
	if v := minStyle.resolveSize(some(0)); v.ok {
		return fmax(v.v, pb)
	}
	if ts.m.items[i].is(itemScrolls, a) {
		return pb
	}
	// The content-based minimum applies when the item spans a track with
	// an auto min sizing function and, spanning several tracks, none is
	// flexible.
	sp := ts.m.items[i].spanned(a, ts.tracks)
	autoMin, flexible := false, false
	for k := range sp {
		autoMin = autoMin || sp[k].min.kind == tfAuto
		flexible = flexible || sp[k].isFlexible()
	}
	if !autoMin || (len(sp) > 1 && flexible) {
		return pb
	}
	// The content-based minimum is clamped by what the fixed max sizing
	// functions of the spanned tracks leave the item.
	limit := spannedFixedTrackLimit(sp, ts.inner.get(a)).subF(ts.c[i].margin)
	if limit.ok {
		limit.v = fmax(limit.v, pb)
	}
	return fminOpt(minContent(), limit)
}

// distribution says whether minimum or maximum contributions are being
// distributed (for distributing space beyond limits).
type distribution uint8

const (
	distMinimum distribution = iota
	distMaximum
)

// resolveIntrinsic resolves the intrinsic track sizes (11.5).
func (ts *trackSizer) resolveIntrinsic() {
	a := ts.a
	tracks := ts.tracks
	items := ts.m.items
	basis := ts.inner.get(a)
	at := func(k int) int {
		if ts.order == nil {
			return k
		}
		return int(ts.order[k])
	}

	// Items are processed by increasing span, the ones crossing flexible
	// tracks last, all together. The order inside a batch does not matter:
	// a track takes the largest of what its items ask for.
	//
	// The columns of a grid sized by its content take the minimum
	// contributions too, not the limited min-content ones of css-grid-2
	// section 12.5 (Blink): min-w-0 lets an item be narrower than its content.
	constrained := a == vertical && ts.avail.Kind != Definite
	for off := 0; off < len(items); {
		span := items[at(off)].span(a)
		isFlex := items[at(off)].is(itemFlexible, a)
		end := len(items)
		if !isFlex && ts.order != nil {
			for k := off; k < len(items); k++ {
				if it := &items[at(k)]; it.is(itemFlexible, a) || it.span(a) > span {
					end = k
					break
				}
			}
		}
		lo, hi := off, end
		off = end

		if !isFlex && span == 1 {
			ts.sizeSingleSpan(lo, hi, constrained)
			continue
		}

		// 1. Intrinsic minimums.
		for k := lo; k < hi; k++ {
			i := at(k)
			it := &items[i]
			if !it.is(itemIntrinsic, a) {
				continue
			}
			var space float32
			if constrained && !it.is(itemScrolls, a) {
				minimum := ts.minimum(i)
				limited := fmax(fminOpt(ts.minContent(i), spannedTrackLimit(it.spanned(a, tracks), basis)), minimum)
				if isFlex {
					// Items crossing flexible tracks give them the content
					// beyond the inflexible tracks in proportion to the
					// crossed flex factor sum, clamped at one (CSS Grid 2,
					// 12.5); the minimum contribution is a floor.
					inflexible, scale := flexShare(it.spanned(a, tracks))
					space = fmax(minimum, inflexible+float32(fmax(limited-inflexible, 0)*scale))
				} else {
					space = limited
				}
			} else {
				space = ts.minimum(i)
			}
			if space > 0 {
				affected := func(t *gridTrack) bool { return !t.min.definite(basis).ok }
				distributeToBase(isFlex, space, it.spanned(a, tracks), affected, ts.itemLimit(it), distMinimum, basis)
			}
		}
		flushBasePlanned(tracks)

		// 2. Content-based minimums.
		minOrMax := func(t *gridTrack) bool { return t.min.isMinOrMaxContent() }
		for k := lo; k < hi; k++ {
			i := at(k)
			it := &items[i]
			if space := ts.minContent(i); space > 0 {
				distributeToBase(isFlex, space, it.spanned(a, tracks), minOrMax, ts.itemLimit(it), distMinimum, basis)
			}
		}
		flushBasePlanned(tracks)

		// 3. Max-content minimums, under a max-content constraint. Tracks
		// with a max-content min take the space before auto ones (as in
		// Chrome and Firefox).
		maxContentMin := func(t *gridTrack) bool { return t.min.kind == tfMaxContent }
		if ts.avail.Kind == MaxContentSpace {
			autoMin := func(t *gridTrack) bool { return t.min.kind == tfAuto && t.max.kind != tfMinContent }
			for k := lo; k < hi; k++ {
				i := at(k)
				sp := items[i].spanned(a, tracks)
				space := fminOpt(ts.maxContent(i), spannedTrackLimit(sp, basis))
				if isFlex {
					inflexible, scale := flexShare(sp)
					space = inflexible + float32(fmax(space-inflexible, 0)*scale)
				}
				if space <= 0 {
					continue
				}
				anyMax := false
				for i := range sp {
					anyMax = anyMax || maxContentMin(&sp[i])
				}
				if anyMax {
					distributeToBase(isFlex, space, sp, maxContentMin, func(*gridTrack) float32 { return inf }, distMaximum, basis)
				} else if !isFlex { // auto mins beside a flexible track are left to its fraction (Blink)
					distributeToBase(isFlex, space, sp, autoMin, func(t *gridTrack) float32 { return t.fitContentLimitedGrowthLimit(basis) }, distMaximum, basis)
				}
			}
			flushBasePlanned(tracks)
		}

		// In all cases, max-content mins take max-content contributions.
		for k := lo; k < hi; k++ {
			i := at(k)
			it := &items[i]
			if space := ts.maxContent(i); space > 0 {
				distributeToBase(isFlex, space, it.spanned(a, tracks), maxContentMin, func(t *gridTrack) float32 { return t.limit }, distMaximum, basis)
			}
		}
		flushBasePlanned(tracks)

		// 4. Growth limits are at least the base sizes.
		for i := range tracks {
			if tracks[i].limit < tracks[i].base {
				tracks[i].limit = tracks[i].base
			}
		}

		// Flexible tracks have no intrinsic max: steps 5 and 6 do not
		// apply.
		if isFlex {
			continue
		}

		// 5. Intrinsic maximums.
		intrinsicMax := func(t *gridTrack) bool { return !t.max.hasDefinite(basis) }
		for k := lo; k < hi; k++ {
			i := at(k)
			it := &items[i]
			if space := ts.minContent(i); space > 0 {
				distributeToLimit(space, it.spanned(a, tracks), intrinsicMax, basis)
			}
		}
		flushLimitPlanned(tracks, true)

		// 6. Max-content maximums.
		maxContentMax := func(t *gridTrack) bool {
			return t.max.isMaxContentAlike() || (t.max.usesPercentage() && !basis.ok)
		}
		for k := lo; k < hi; k++ {
			i := at(k)
			it := &items[i]
			if space := ts.maxContent(i); space > 0 {
				distributeToLimit(space, it.spanned(a, tracks), maxContentMax, basis)
			}
		}
		flushLimitPlanned(tracks, false)
	}

	// Tracks still without a growth limit (no items, or flexible) take
	// their base size, so maximizing does not grow them.
	for i := range tracks {
		if tracks[i].limit == inf {
			tracks[i].limit = tracks[i].base
		}
	}
}

// itemLimit returns the limit of base size increases from an item: a
// scroll container's is the fit-content limited growth limit.
func (ts *trackSizer) itemLimit(it *gridItem) func(*gridTrack) float32 {
	basis := ts.inner.get(ts.a)
	if it.is(itemScrolls, ts.a) {
		return func(t *gridTrack) float32 { return t.fitContentLimitedGrowthLimit(basis) }
	}
	return func(t *gridTrack) float32 { return t.limit }
}

// flexShare returns the base sizes of the inflexible tracks of a span and
// the crossed flex factor sum clamped at one.
func flexShare(sp []gridTrack) (float32, float32) {
	var inflexible, ff float32
	for i := range sp {
		if sp[i].isFlexible() {
			ff += sp[i].flexFactor()
		} else {
			inflexible += sp[i].base
		}
	}
	return inflexible, fmin(ff, 1)
}

// sizeSingleSpan sizes the tracks of items spanning one track and no
// flexible track (11.5 step 2).
// The items are those of order from lo to hi.
func (ts *trackSizer) sizeSingleSpan(lo, hi int, constrained bool) {
	a := ts.a
	tracks := ts.tracks
	basis := ts.inner.get(a)
	for k := lo; k < hi; k++ {
		i := k
		if ts.order != nil {
			i = int(ts.order[k])
		}
		it := &ts.m.items[i]
		t := &tracks[it.lines(a).start+1]

		base := t.base
		switch t.min.kind {
		case tfMinContent:
			base = fmax(base, ts.minContent(i))
		case tfMaxContent:
			base = fmax(base, ts.maxContent(i))
		case tfFixed:
			// A percentage of an indefinite container is min-content (as
			// in Chrome).
			if t.min.hasPct && !basis.ok {
				base = fmax(base, ts.minContent(i))
			}
		case tfAuto:
			// The limited min-content contribution where constrained,
			// except for scroll containers, whose automatic minimum
			// (zero) wins (as in browsers).
			var space float32
			if constrained && !it.is(itemScrolls, a) {
				minimum := ts.minimum(i)
				space = fmax(fminOpt(ts.minContent(i), t.max.definiteLimit(basis)), minimum)
			} else {
				space = ts.minimum(i)
			}
			base = fmax(base, space)
		}
		maxContent := ts.maxContent(i)
		minContent := ts.minContent(i)
		t.base = base

		switch {
		case t.max.kind == tfFitContent:
			t.limitPlanned = fmax(t.limitPlanned, fmin(maxContent, t.fitContentLimit(basis)))
			t.limitSet = true
		case t.max.isMaxContentAlike() || (t.max.usesPercentage() && !basis.ok):
			// A percentage of an indefinite container is auto (as in
			// Chrome).
			t.limitPlanned = fmax(t.limitPlanned, maxContent)
			t.limitSet = true
		case t.max.isIntrinsic():
			t.limitPlanned = fmax(t.limitPlanned, minContent)
			t.limitSet = true
		}
	}
	for i := range tracks {
		t := &tracks[i]
		// A track with items gets a finite growth limit, even when their
		// contributions are zero (as in Chromium; Taffy keeps it
		// infinite, which lets later spanning items grow it).
		if t.limitSet {
			t.limitSet = false
			if t.limit == inf {
				t.limit = t.limitPlanned
			} else {
				t.limit = fmax(t.limit, t.limitPlanned)
			}
		}
		t.infGrowable = false
		t.limitPlanned = 0
		if t.limit < t.base {
			t.limit = t.base
		}
	}
}

func flushBasePlanned(tracks []gridTrack) {
	for i := range tracks {
		tracks[i].base += tracks[i].basePlanned
		tracks[i].basePlanned = 0
	}
}

func flushLimitPlanned(tracks []gridTrack, setInfGrowable bool) {
	for i := range tracks {
		t := &tracks[i]
		if t.limitPlanned > 0 {
			if t.limit == inf {
				t.limit = t.base + t.limitPlanned
			} else {
				t.limit += t.limitPlanned
			}
			t.infGrowable = setInfGrowable
		} else {
			t.infGrowable = false
		}
		t.limitPlanned = 0
	}
}

// distributeToBase distributes an item's contribution over the base sizes
// of the tracks it spans (11.5.1). Items crossing flexible tracks give it
// to the flexible affected tracks, by flex factor when their sum is not
// zero (Chrome sums the affected tracks only and uses pure ratios).
func distributeToBase(isFlex bool, space float32, sp []gridTrack, affected func(*gridTrack) bool, limit func(*gridTrack) float32, kind distribution, basis opt) {
	if isFlex {
		flexAffected := func(t *gridTrack) bool { return t.isFlexible() && affected(t) }
		var sum float32
		for i := range sp {
			if flexAffected(&sp[i]) {
				sum += sp[i].flexFactor()
			}
		}
		if sum > 0 {
			distributeToBaseInner(space, sp, flexAffected, (*gridTrack).flexFactor, limit, kind, basis)
		} else {
			distributeToBaseInner(space, sp, flexAffected, func(*gridTrack) float32 { return 1 }, limit, kind, basis)
		}
		return
	}
	distributeToBaseInner(space, sp, affected, func(*gridTrack) float32 { return 1 }, limit, kind, basis)
}

func distributeToBaseInner(space float32, sp []gridTrack, affected func(*gridTrack) bool, proportion, limit func(*gridTrack) float32, kind distribution, basis opt) {
	any := false
	for i := range sp {
		any = any || affected(&sp[i])
	}
	if space == 0 || !any {
		return
	}
	base := func(t *gridTrack) float32 { return t.base }

	// 1. The space to distribute.
	var sizes float32
	for i := range sp {
		sizes += sp[i].base
	}
	extra := fmax(0, space-sizes)

	// 2. Distribute up to the limits.
	extra = distributeUpToLimits(extra, sp, affected, proportion, base, limit)

	// 3. Distribute beyond the limits: to the affected tracks with an
	// intrinsic max (minimums) or a max-content max (maximums; auto and
	// fit-content() count as max-content), else to all affected tracks.
	// fit-content() arguments cap the growth from max-content
	// contributions only. (Chromium; Taffy leaves auto out and caps
	// both.)
	if extra > 0.000001 {
		filter := func(t *gridTrack) bool { return t.max.isIntrinsic() }
		capFn := func(*gridTrack) float32 { return inf }
		if kind == distMaximum {
			filter = func(t *gridTrack) bool { return t.max.isMaxContentAlike() }
			capFn = func(t *gridTrack) float32 { return t.fitContentLimit(basis) }
		}
		n := 0
		for i := range sp {
			if affected(&sp[i]) && filter(&sp[i]) {
				n++
			}
		}
		if n == 0 {
			filter = func(*gridTrack) bool { return true }
		}
		distributeUpToLimits(extra, sp, func(t *gridTrack) bool { return affected(t) && filter(t) }, proportion, base, capFn)
	}

	// 4. The planned increase is the largest item-incurred increase.
	for i := range sp {
		t := &sp[i]
		if t.incurred > t.basePlanned {
			t.basePlanned = t.incurred
		}
		t.incurred = 0
	}
}

// distributeToLimit distributes an item's contribution over the growth
// limits of the tracks it spans (11.5.1, simplified for growth limits).
func distributeToLimit(space float32, sp []gridTrack, affected func(*gridTrack) bool, basis opt) {
	n := 0
	for i := range sp {
		if affected(&sp[i]) {
			n++
		}
	}
	if space == 0 || n == 0 {
		return
	}
	limitOrBase := func(t *gridTrack) float32 {
		if t.limit == inf {
			return t.base
		}
		return t.limit
	}
	var sizes float32
	for i := range sp {
		sizes += limitOrBase(&sp[i])
	}
	extra := fmax(0, space-sizes)

	// Growth limits are infinite or their own limit: all the space goes to
	// the growable tracks, if any.
	growable := func(t *gridTrack) bool {
		return affected(t) && (t.infGrowable || t.fitContentLimitedGrowthLimit(basis) == inf)
	}
	g := 0
	for i := range sp {
		if growable(&sp[i]) {
			g++
		}
	}
	if g > 0 {
		inc := extra / float32(g)
		for i := range sp {
			if growable(&sp[i]) {
				sp[i].incurred = inc
			}
		}
	} else {
		distributeUpToLimits(extra, sp, affected, func(*gridTrack) float32 { return 1 }, limitOrBase,
			func(t *gridTrack) float32 { return t.fitContentLimit(basis) })
	}
	for i := range sp {
		t := &sp[i]
		if t.incurred > t.limitPlanned {
			t.limitPlanned = t.incurred
		}
		t.incurred = 0
	}
}

// distributeUpToLimits distributes space to the affected tracks in
// proportion, each up to its limit, into their item-incurred increases.
// It returns the space left.
func distributeUpToLimits(space float32, tracks []gridTrack, affected func(*gridTrack) bool, proportion, property, limit func(*gridTrack) float32) float32 {
	// Stop below a small threshold (rounding errors), and after at most
	// one iteration per track (each freezes one at its limit; non-finite
	// inputs could otherwise loop).
	const threshold = 0.01
	for range len(tracks) + 1 {
		if space <= threshold {
			break
		}
		growing := func(t *gridTrack) bool { return affected(t) && property(t)+t.incurred < limit(t) }
		var psum float32
		minInc := inf
		found := false
		for i := range tracks {
			t := &tracks[i]
			if !growing(t) {
				continue
			}
			p := proportion(t)
			psum += p
			v := (limit(t) - property(t) - t.incurred) / p
			if !found || v < minInc || minInc != minInc {
				minInc = v
				found = true
			}
		}
		if psum == 0 {
			break
		}
		inc := fmin(minInc, space/psum)
		for i := range tracks {
			t := &tracks[i]
			if !affected(t) {
				continue
			}
			d := float32(inc * proportion(t))
			if d > 0 && property(t)+t.incurred+d <= limit(t)+threshold {
				t.incurred += d
				space -= d
			}
		}
	}
	return space
}

// computeFreeSpace returns the free space of an axis given its used space:
// infinite under a max-content constraint, 0 under a min-content one.
func computeFreeSpace(a AvailableSpace, used float32) float32 {
	switch a.Kind {
	case MaxContentSpace:
		return inf
	case MinContentSpace:
		return 0
	}
	return a.Value - used
}

// maximizeTracks distributes free space to the tracks up to their growth
// limits (11.6).
func maximizeTracks(tracks []gridTrack, basis opt, avail AvailableSpace) {
	var used float32
	for i := range tracks {
		used += tracks[i].base
	}
	free := computeFreeSpace(avail, used)
	switch {
	case free == inf:
		for i := range tracks {
			tracks[i].base = tracks[i].limit
		}
	case free > 0:
		distributeUpToLimits(free, tracks, func(*gridTrack) bool { return true }, func(*gridTrack) float32 { return 1 },
			func(t *gridTrack) float32 { return t.base }, func(t *gridTrack) float32 { return t.fitContentLimitedGrowthLimit(basis) })
		for i := range tracks {
			tracks[i].base += tracks[i].incurred
			tracks[i].incurred = 0
		}
	}
}

// expandFlexible sizes the flexible tracks with the largest fr that does
// not exceed the space (11.7).
func (ts *trackSizer) expandFlexible(space AvailableSpace) {
	tracks := ts.tracks
	var frac float32
	switch space.Kind {
	case Definite:
		var used float32
		for i := range tracks {
			used += tracks[i].base
		}
		if space.Value-used > 0 {
			frac = findFrSize(tracks, space.Value)
		}
	case MinContentSpace:
		frac = 0
	default:
		// The largest of each flexible track's base size per fr and each
		// item's max-content contribution per fr of its tracks.
		var a float32
		for i := range tracks {
			t := &tracks[i]
			if !t.isFlexible() {
				continue
			}
			v := t.base
			if ff := t.flexFactor(); ff > 1 {
				v = t.base / ff
			}
			a = fmax(a, v)
		}
		var b float32
		for i := range ts.m.items {
			it := &ts.m.items[i]
			if !it.is(itemFlexible, ts.a) {
				continue
			}
			// resolveIntrinsic has measured it.
			b = fmax(b, findFrSize(it.spanned(ts.a, tracks), ts.maxContent(i)))
		}
		frac = fmax(a, b)

		// Too small for the min size or too large for the max size: redo
		// with that size as definite space (min wins).
		var hypothetical float32
		for i := range tracks {
			t := &tracks[i]
			if t.isFlexible() {
				hypothetical += fmax(t.base, float32(t.max.fr*frac))
			} else {
				hypothetical += t.base
			}
		}
		switch {
		case hypothetical < ts.minSize.or0():
			frac = findFrSize(tracks, ts.minSize.or0())
		case hypothetical > ts.maxSize.unwrapOr(inf):
			frac = findFrSize(tracks, ts.maxSize.v)
		}
	}
	for i := range tracks {
		t := &tracks[i]
		if t.isFlexible() {
			t.base = fmax(t.base, float32(t.max.fr*frac))
		}
	}
}

// findFrSize finds the largest size of an fr that does not exceed the
// space to fill (11.7.1).
func findFrSize(tracks []gridTrack, fill float32) float32 {
	if fill == 0 {
		return 0
	}
	// Each restart treats at least one more flexible track as inflexible;
	// the bound protects against non-finite inputs.
	hyp := inf
	for range len(tracks) + 1 {
		var used, ffSum float32
		for i := range tracks {
			t := &tracks[i]
			if t.isFlexible() && float32(t.max.fr*hyp) >= t.base {
				ffSum += t.max.fr
			} else {
				used += t.base
			}
		}
		leftover := fill - used
		prev := hyp
		hyp = leftover / fmax(ffSum, 1)
		valid := true
		for i := range tracks {
			t := &tracks[i]
			if t.isFlexible() && !(float32(t.max.fr*hyp) >= t.base || float32(t.max.fr*prev) < t.base) {
				valid = false
				break
			}
		}
		if valid {
			break
		}
	}
	return hyp
}

// stretchAutoTracks shares the remaining definite free space equally
// among the tracks with an auto max sizing function (11.8).
func stretchAutoTracks(tracks []gridTrack, minSize opt, space AvailableSpace) {
	n := 0
	var used float32
	for i := range tracks {
		if tracks[i].max.kind == tfAuto {
			n++
		}
		used += tracks[i].base
	}
	if n == 0 {
		return
	}
	var free float32
	switch {
	case space.Kind == Definite:
		free = computeFreeSpace(space, used)
	case minSize.ok:
		free = minSize.v - used
	}
	if free > 0 {
		per := free / float32(n)
		for i := range tracks {
			if tracks[i].max.kind == tfAuto {
				tracks[i].base += per
			}
		}
	}
}

// floor64 and ceil64 are math.Floor and math.Ceil on float32 values.
func floor64(v float32) float64 { return math.Floor(float64(v)) }
func ceil64(v float32) float64  { return math.Ceil(float64(v)) }
