// Copyright (c) 2018 Visly Inc. and Taffy contributors. MIT License.
// The steps of the algorithm are ported from Taffy v0.14.0
// (src/compute/grid/mod.rs); see THIRD_PARTY.md. What is kept of them between
// layouts is Tela's.

package layout

import (
	"math"
	"slices"
)

// Incremental grids. A grid container of gridKeepMin items or more keeps
// what its algorithm worked out (gridState, in its Data), so that the next
// layout after a change in one item measures that item and not the
// thousands that did not change. The algorithm is one: every step runs on
// each layout, and what is kept are results of its steps that depend on
// known inputs, used again only while those inputs are the same:
//
//   - The placement of the items and the kinds of the tracks follow from the
//     styles of the container and its children and from the number of auto
//     repetitions. MarkDirty of the container drops the state; that of a
//     child compares what the state took from its style (gridState.restyle).
//   - The contributions of an item (gridContrib) follow from its own results
//     and from the size of its grid area, which is their key. Those of a row
//     that has room for its items hold in another width (fits.go).
//   - The sizes of the tracks (trackResult) follow from the contributions and
//     from the space (gridKey). A container is asked for several sizes in one
//     Compute (its max-content width, then its layout in a known width), so
//     it keeps the results of each (gridSlot).
//   - The baseline of an item (gridBases) follows from its own results and
//     from the size of the container. The space above it (gridState.shims)
//     follows from the baselines of its row, and is an input of its
//     contributions: they are measured again when it changes.
//   - Where an item is follows from the offsets of its lines and from its own
//     layout: only the items that changed, and those of the tracks that
//     moved, are laid out in their areas again (gridState.place).
//
// The results of a child change only when its cache is emptied, or gets a
// result that differs from the one it had, and each place that does so tells
// the parent (Data.childChanged, Data.childMoved).
//
// The state holds indexes and numbers, never a Node, so it keeps no removed
// box alive. An item costs 16 bytes, 20 for its contributions in the column
// axis and 16 for its overflow, 4 for each axis whose items do not all span
// one track, and 28 for each size asked for (two or three: a slot that two
// layouts did not use is dropped); a track costs 72 bytes and 8 a slot. The
// 12,000 cells of a table of 2,000 rows keep about 1.7 MB, 3% of what their
// boxes take.
//
// Items aligned by their baselines are measured in more ways than the state
// has keys for: a grid with any of them does not keep it, and is laid out
// from every item each time, as a small one is.

// gridKeepMin is the number of items from which a grid keeps its state: a
// smaller one is sized in a few microseconds an item.
const gridKeepMin = 32

// maxGridSlots is the largest number of sizes kept by a grid.
const maxGridSlots = 4

// unsetKey is the key of contributions that are not measured (a NaN that no
// arithmetic gives), and noneKey that of an unknown size.
const (
	unsetKey uint32 = 0xffffffff
	noneKey  uint32 = 0xfffffffe
)

var nan32 = float32(math.NaN())

// areaKey encodes the size of a grid area in one axis.
func areaKey(o opt) uint32 {
	if o.ok {
		return math.Float32bits(o.v)
	}
	return noneKey
}

// gridContrib holds the contributions of an item to the tracks of one axis,
// without its margins: NaN until they are measured.
type gridContrib struct {
	// key is the size of the item's grid area in the other axis (areaKey).
	// Its size in the axis itself is known only for fixed tracks, and then
	// follows from the kinds of the tracks and gridSizes.basis.
	key                             uint32
	minimum, minContent, maxContent float32
	margin                          float32 // the sum of its margins in the axis
}

var unsetContrib = gridContrib{key: unsetKey, minimum: nan32, minContent: nan32, maxContent: nan32, margin: nan32}

// gridSizes holds the contributions of all the items in one axis.
type gridSizes struct {
	c []gridContrib // nil until a track of the axis depends on them
	// changed are the items whose results may have changed since they were
	// measured.
	changed []int32
	basis   opt    // what percentages of the tracks resolve against
	version uint32 // grows when a contribution changes
}

func (s *gridSizes) reset() {
	for i := range s.c {
		s.c[i] = unsetContrib
	}
	s.changed = s.changed[:0]
	s.version++
}

// change records that the results of item i may have changed.
func (s *gridSizes) change(i int32) {
	if s.c == nil {
		return
	}
	if len(s.changed) > 16+len(s.c)/8 {
		s.reset() // too many to compare, or never asked for
		return
	}
	s.changed = append(s.changed, i)
}

// trackResult is what the track sizing algorithm gave in one axis.
type trackResult struct {
	ok      bool
	ran     bool // false: every track has a fixed size
	version uint32
	base    []float32 // the base sizes of the tracks
	adj     float32   // the content alignment adjustment of the other axis
}

// gridKey is the space that the tracks were sized in.
type gridKey struct {
	avail           availSize
	inner, min, max optSize
}

// gridWidth is the min-content width of an item in the height of its rows.
type gridWidth struct {
	key uint32 // that height (areaKey)
	w   float32
}

// gridSlot is what a grid keeps for one gridKey.
type gridSlot struct {
	key  gridKey
	used uint32 // the last Compute that asked for it

	cols       gridSizes // only when a column uses a percentage (gridState.cols)
	rows       gridSizes
	colResult  trackResult
	rowResult  trackResult
	widths     []gridWidth
	widthsHeld bool // no min-content width changed in the height of the rows

	// bases are the baselines for the first column pass and for the second.
	bases [2]gridBases
}

// gridBases are the baselines of the items aligned by them, from the top of
// their margin boxes, in a container of one inner size: NaN until they are
// measured.
type gridBases struct {
	inner optSize
	base  []float32 // by item
}

func (s *gridSlot) forget() {
	s.colResult.ok, s.rowResult.ok, s.widthsHeld = false, false, false
}

// gridPlaced is the placement of an item that is not auto in both axes.
type gridPlaced struct {
	item     int32
	named    bool // by line names
	col, row packedPair
}

// packedPair is an ozPair in 8 bytes.
type packedPair [2]int32

func packPair(p ozPair) packedPair {
	return packedPair{int32(p.start.v)<<2 | int32(p.start.kind), int32(p.end.v)<<2 | int32(p.end.kind)}
}

// gridState is what a grid container works out from the styles and the
// results of its children (see above).
type gridState struct {
	kept bool // it is the state of its container's Data

	// colReps and rowReps are the auto repetitions that the rest is for.
	colReps, rowReps     int
	names                namedResolver
	colCounts, rowCounts trackCounts
	columns, rows        []gridTrack
	pctCols, pctRows     bool // a track of the axis uses a percentage
	intrinsicCols        bool // an item crosses an intrinsic column

	items      []gridItem   // in tree order
	placed     []gridPlaced // the items with itemPlaced, in tree order
	placeOrder []int32      // the order of placement (nil: tree order)
	// colOrder and rowOrder are the orders of trackSizer.order.
	colOrder, rowOrder []int32
	first              int32 // the item that gives the container's baseline
	baseline           bool  // items are aligned by their baselines
	// baseOrder are these items by their first row, and shims what the last
	// column pass gave each item (gridBox.shim): what the state keeps of
	// their contributions was measured with it.
	baseOrder []int32
	shims     []float32

	// fits are the widths that the items which are plain rows need, NaN
	// where it is not known (trackSizer.keepsHeight): the boxes of the
	// items are not looked at. A row whose width is here was lent.
	fits []rowFit

	// outOfFlow are the children that are hidden or absolutely positioned,
	// and fixed reports a fixed one.
	outOfFlow []int32
	fixed     bool

	cols  gridSizes // the contributions in the column axis, of every slot
	slots []*gridSlot

	// changed are the items whose results may have changed since the last
	// run (itemChanged), and moved those to lay out in their areas again
	// (itemMoved).
	changed, moved []int32

	// The last full layout: whether there was one, what it read of the
	// container, the overflow of each item with the union of them all, and
	// the position, the height and the baseline of the first item.
	laidOut               bool
	border                rect
	width                 float32
	overflow              []rect
	overflowUnion         rect
	escapes, escapesFixed bool
	firstY, firstH        float32
	firstBaseline         opt

	lastRun, prevRun uint32 // the last two Computes that laid the grid out
}

// box returns item i of container n to be measured.
func (m *gridState) box(n Node, i int) gridBox {
	it := &m.items[i]
	ch := n.LayoutChild(int(it.child))
	b := gridBox{node: ch, st: ch.LayoutStyle(), alignSelf: it.alignSelf, justifySelf: it.justifySelf}
	if m.shims != nil {
		b.shim = m.shims[i]
	}
	return b
}

// childChanged records that the results of c, a child of the node of d, may
// have changed since d's node was laid out, and restyled that its style may
// have too.
func (d *Data) childChanged(c *Data, restyled bool) {
	m := d.grid
	if m == nil {
		return
	}
	i := int(c.gridItem) - 1
	if i < 0 || i >= len(m.items) {
		// Out of flow: its containing block lays it out each time, but it
		// may be an item now.
		if restyled {
			d.grid = nil
		}
		return
	}
	it := &m.items[i]
	if restyled {
		it.flags |= itemRestyled
	}
	if it.flags&itemChanged == 0 {
		it.flags |= itemChanged
		m.changed = append(m.changed, int32(i))
	}
}

// childMoved records that the subtree of c, a child of the node of d, was
// laid out in another way than its last full layout, while its size was
// measured.
func (d *Data) childMoved(c *Data) {
	if m := d.grid; m != nil {
		if i := int(c.gridItem) - 1; i >= 0 && i < len(m.items) {
			m.move(i)
		}
	}
}

// move queues item i to be laid out in its area by the next full layout.
func (m *gridState) move(i int) {
	if it := &m.items[i]; it.flags&itemMoved == 0 {
		it.flags |= itemMoved
		m.moved = append(m.moved, int32(i))
	}
}

// gridStateOf returns the state of grid container n of style st, for the
// given auto repetitions and explicit track counts: the one it keeps, with
// the children that changed taken in, or a new one.
func (e *Engine) gridStateOf(n Node, st *Style, colReps, colCount, rowReps, rowCount int) *gridState {
	d := n.LayoutData()
	if m := d.grid; m != nil {
		if m.colReps == colReps && m.rowReps == rowReps && m.update(n, st) {
			return m
		}
		d.grid = nil
	}
	m := e.newGridState(n, st, colReps, colCount, rowReps, rowCount)
	m.kept = (len(m.items) >= gridKeepMin || e.KeepGrids) && !e.fresh
	if m.kept {
		d.grid = m
	}
	return m
}

// update takes in the children that changed. It returns false if the state
// is of no use any more: the grid is laid out in another way.
func (m *gridState) update(n Node, st *Style) bool {
	for _, i := range m.changed {
		it := &m.items[i]
		if it.flags&itemRestyled != 0 && !m.restyle(n, st, int(i)) {
			return false
		}
		it.flags &^= itemChanged | itemRestyled
		m.remeasure(i)
		if m.fits != nil {
			m.fits[i].fits = nan32
		}
		for _, s := range m.slots {
			for k := range s.bases {
				if b := s.bases[k].base; b != nil {
					b[i] = nan32
				}
			}
		}
	}
	m.changed = emptied(m.changed)
	return true
}

// remeasure records that what was measured of item i may not hold, nor its
// place in its area.
func (m *gridState) remeasure(i int32) {
	m.cols.change(i)
	for _, s := range m.slots {
		s.cols.change(i)
		s.rows.change(i)
		if s.widths != nil {
			s.widths[i].key = unsetKey
		}
	}
	m.move(int(i))
}

// emptied returns s without elements, and without its memory if that is of
// a layout that changed many items.
func emptied(s []int32) []int32 {
	if cap(s) > 256 {
		return nil
	}
	return s[:0]
}

// restyle reports whether the state holds for the current style of item i:
// the item is in flow, placed by the same lines, and aligned and sized by
// the same rules.
func (m *gridState) restyle(n Node, st *Style, i int) bool {
	it := &m.items[i]
	cst := n.LayoutChild(int(it.child)).LayoutStyle()
	if cst.Display == DisplayNone || cst.Position == PositionAbsolute || hasPlacement(cst) != (it.flags&itemPlaced != 0) {
		return false
	}
	if it.flags&itemPlaced != 0 {
		k, ok := slices.BinarySearchFunc(m.placed, int32(i), func(p gridPlaced, i int32) int { return int(p.item) - int(i) })
		if !ok || m.placed[k] != m.placement(i, cst) || m.placed[k].named {
			return false
		}
	}
	old := *it
	it.setStyle(cst, st.AlignItems, st.JustifyItems)
	return *it == old
}

// hasPlacement reports whether st has a grid placement that is not auto.
func hasPlacement(st *Style) bool {
	return st.GridColumn != GridPlacement{} || st.GridRow != GridPlacement{}
}

// placement returns the placement of item i with style st.
func (m *gridState) placement(i int, st *Style) gridPlaced {
	named := false
	for _, l := range [...]*GridLine{&st.GridColumn.Start, &st.GridColumn.End, &st.GridRow.Start, &st.GridRow.End} {
		named = named || l.Kind == GridNamedLine || l.Kind == GridNamedSpan
	}
	return gridPlaced{item: int32(i), named: named, col: packPair(m.names.cols.resolve(st.GridColumn)), row: packPair(m.names.rows.resolve(st.GridRow))}
}

// newGridState places the children of n and returns the state of its grid.
func (e *Engine) newGridState(n Node, st *Style, colReps, colCount, rowReps, rowCount int) *gridState {
	g := st.Grid
	if g == nil {
		g = &emptyGrid
	}
	m := &gridState{colReps: colReps, rowReps: rowReps}

	// The in-flow children (the others take no part in placement).
	count := n.LayoutChildCount()
	children := make([]gridChild, 0, count) // perf: reuse a per-depth buffer
	for i := 0; i < count; i++ {
		ch := n.LayoutChild(i)
		cst, cd := ch.LayoutStyle(), ch.LayoutData()
		cd.parent = n
		if cst.Display == DisplayNone || cst.Position == PositionAbsolute {
			cd.gridItem = 0
			m.outOfFlow = append(m.outOfFlow, int32(i))
			m.fixed = m.fixed || cst.Display != DisplayNone && cst.isFixed()
			continue
		}
		children = append(children, gridChild{node: ch, st: cst, index: i})
		cd.gridItem = int32(len(children))
	}

	// 2. The explicit grid.
	m.names = newNamedResolver(g, colReps, rowReps)
	explicitCols := min(max(colCount, g.AreaColumns), maxGridTracks)
	explicitRows := min(max(rowCount, g.AreaRows), maxGridTracks)
	m.names.cols.explicit, m.names.rows.explicit = explicitCols, explicitRows

	// 3. Estimate the implicit grid; 4. place the items.
	estCols, estRows := gridSizeEstimate(explicitCols, explicitRows, children)
	occ := newOccupancy(estCols, estRows)
	placements := make([][2]ozPair, len(children))
	m.items = make([]gridItem, len(children))
	for i := range children {
		cst := children[i].st
		it := &m.items[i]
		it.child = int32(children[i].index)
		if !hasPlacement(cst) {
			continue
		}
		it.flags |= itemPlaced
		placements[i] = [2]ozPair{m.names.cols.resolve(cst.GridColumn), m.names.rows.resolve(cst.GridRow)}
		m.placed = append(m.placed, m.placement(i, cst))
	}
	cols, rows, order := placeItems(occ, children, placements, st.GridAutoFlow)
	m.placeOrder = order
	m.colCounts, m.rowCounts = occ.cols, occ.rows

	// 5. Initialize the tracks and gutters.
	m.columns = initTracks(nil, m.colCounts, &g.Columns, g.AutoColumns, st.ColumnGap, colReps, occ.colOccupied)
	m.rows = initTracks(nil, m.rowCounts, &g.Rows, g.AutoRows, st.RowGap, rowReps, occ.rowOccupied)
	m.pctCols, m.pctRows = usesPercentage(m.columns), usesPercentage(m.rows)

	for i := range m.items {
		it := &m.items[i]
		cst := children[i].st
		it.col, it.row = m.colCounts.trackSpan(cols[i]), m.rowCounts.trackSpan(rows[i])
		for a, tracks := range [2][]gridTrack{m.columns, m.rows} {
			for sp, k := it.spanned(axis(a), tracks), 0; k < len(sp); k++ {
				if sp[k].isFlexible() {
					it.flags |= itemFlexible << a
				}
				if sp[k].hasIntrinsic() {
					it.flags |= itemIntrinsic << a
				}
			}
		}
		it.setStyle(cst, st.AlignItems, st.JustifyItems)
		m.intrinsicCols = m.intrinsicCols || it.is(itemIntrinsic, horizontal)
		m.baseline = m.baseline || it.flags&itemBaseline != 0
	}
	if m.baseline {
		for i := range m.items {
			if m.items[i].flags&itemBaseline != 0 {
				m.baseOrder = append(m.baseOrder, int32(i))
			}
		}
		slices.SortStableFunc(m.baseOrder, func(a, b int32) int { return int(m.items[a].row.start) - int(m.items[b].row.start) })
	}
	m.colOrder, m.rowOrder = m.spanOrder(horizontal), m.spanOrder(vertical)
	m.first = m.firstItem()
	m.changed, m.moved = nil, nil
	return m
}

// trackSpan converts the lines of an item to indexes in a track vector.
func (c trackCounts) trackSpan(l lineSpan) trackSpan {
	s, _ := c.vecIndex(l.start)
	e, _ := c.vecIndex(l.end)
	return trackSpan{uint16(s), uint16(e)}
}

// spanKey orders the items for the track sizing algorithm: by increasing
// span in axis a, the ones that cross a flexible track last, all together.
func (it *gridItem) spanKey(a axis) int {
	if it.is(itemFlexible, a) {
		return math.MaxInt32
	}
	return it.span(a)
}

// spanOrder returns the items by spanKey, or nil if they are all alike.
func (m *gridState) spanOrder(a axis) []int32 {
	alike := true
	for i := 1; i < len(m.items) && alike; i++ {
		alike = m.items[i].spanKey(a) == m.items[0].spanKey(a)
	}
	if alike {
		return nil
	}
	order := make([]int32, len(m.items))
	for i := range order {
		order[i] = int32(i)
	}
	slices.SortStableFunc(order, func(x, y int32) int { return m.items[x].spanKey(a) - m.items[y].spanKey(a) })
	return order
}

// firstItem returns the item whose baseline is the container's: the first
// one aligned by its baseline in the first row, or the first one of that row
// (-1 without items).
func (m *gridState) firstItem() int32 {
	pick := -1
	if len(m.items) == 0 {
		return -1
	}
	row := m.items[0].row.start
	for i := range m.items {
		row = min(row, m.items[i].row.start)
	}
	for i := range m.items {
		it := &m.items[i]
		if it.row.start != row {
			continue
		}
		if it.flags&itemBaseline != 0 {
			return int32(i)
		}
		if pick < 0 || it.col.start < m.items[pick].col.start {
			pick = i
		}
	}
	return int32(pick)
}

// slot returns what the grid keeps for key.
func (m *gridState) slot(e *Engine, key gridKey) *gridSlot {
	if e.computes != m.lastRun {
		m.prevRun, m.lastRun = m.lastRun, e.computes
	}
	var old *gridSlot
	for _, s := range m.slots {
		if s.key == key {
			s.used = e.computes
			return s
		}
		if old == nil || int32(s.used-old.used) < 0 {
			old = s
		}
	}
	// The contributions of another key hold where the areas are the same:
	// the slot of a size that this Compute did not ask for (the width of
	// the window before it was resized) is used again.
	if old == nil || old.used == e.computes && len(m.slots) < maxGridSlots {
		old = &gridSlot{}
		m.slots = append(m.slots, old)
	}
	old.key, old.used = key, e.computes
	old.forget()
	return old
}

// trim drops the slots that the last two Computes did not use.
func (m *gridState) trim() {
	m.slots = slices.DeleteFunc(m.slots, func(s *gridSlot) bool { return s.used != m.lastRun && s.used != m.prevRun })
}

// size sizes the tracks of ts.a: from the last result r for the same space
// while the contributions are the same, or by the algorithm. sameAreas says
// that the estimates of the other axis, which the items are measured in,
// are those of r. It reports whether the sizes are those of r.
func (ts *trackSizer) size(r *trackResult, sameAreas bool) bool {
	if ts.a == horizontal && ts.m.baseline {
		ts.resolveBaselines()
	}
	keyed := r.ok && sameAreas && (!r.ran || ts.set.version == r.version)
	if keyed {
		setAlignAdj(ts.other, r.adj)
		for i := range ts.tracks {
			ts.tracks[i].base = r.base[i] // recheck reads the fixed ones
		}
		if !r.ran || !ts.recheck() {
			return true
		}
	}
	ran := ts.run(keyed, r)
	if len(ts.other) > 3 {
		r.adj = ts.other[2].alignAdj
	}
	same := r.ok && r.ran == ran && len(r.base) == len(ts.tracks)
	if r.base == nil {
		r.base = make([]float32, len(ts.tracks))
	}
	for i := range ts.tracks {
		b := ts.tracks[i].base
		same = same && r.base[i] == b
		r.base[i] = b
	}
	r.ok, r.ran, r.version = true, ran, ts.set.version
	return same && sameAreas
}

// recheck measures again the items that changed, in the areas they were
// measured in, and reports whether any contribution did.
func (ts *trackSizer) recheck() bool {
	set := ts.set
	ts.c = set.c
	changed := false
	for _, i := range set.changed {
		old := set.c[i]
		if old.key == unsetKey {
			changed = true
			continue
		}
		c := &set.c[i]
		*c = gridContrib{key: old.key, minimum: nan32, minContent: nan32, maxContent: nan32, margin: ts.margin(int(i))}
		if old.minContent == old.minContent {
			ts.measure(int(i), MinContentConstraint)
		}
		if old.maxContent == old.maxContent {
			ts.measure(int(i), MaxContentConstraint)
		}
		if old.minimum == old.minimum {
			ts.measureMinimum(int(i))
		}
		changed = changed || !c.same(&old)
	}
	set.changed = set.changed[:0]
	if changed {
		set.version++
		// Those not measured before get their area.
		ts.key()
	}
	return changed
}

// same reports whether two contributions are the same, NaN included.
func (c *gridContrib) same(o *gridContrib) bool {
	eq := func(a, b float32) bool { return math.Float32bits(a) == math.Float32bits(b) || a != a && b != b }
	return c.key == o.key && eq(c.minimum, o.minimum) && eq(c.minContent, o.minContent) && eq(c.maxContent, o.maxContent) && eq(c.margin, o.margin)
}

// margin returns the margins of item i in ts.a, for its area.
func (ts *trackSizer) margin(i int) float32 {
	it, avail := ts.box(i), ts.area(i)
	avail.set(ts.a, none)
	return it.margins(avail.w).get(ts.a)
}

// key drops the contributions of the items that changed and of those whose
// grid area has another size than the one they were measured in.
func (ts *trackSizer) key() {
	set := ts.set
	if set.c == nil {
		set.c = make([]gridContrib, len(ts.m.items))
		set.reset()
	}
	ts.c = set.c
	pct := ts.m.pctCols
	if ts.a == vertical {
		pct = ts.m.pctRows
	}
	if basis := ts.inner.get(ts.a); pct && basis != set.basis {
		set.basis = basis
		set.reset()
	}
	for _, i := range set.changed {
		set.c[i] = unsetContrib
	}
	set.changed = set.changed[:0]
	changed := false
	for i := range ts.m.items {
		k := areaKey(ts.otherSize(&ts.m.items[i]))
		if set.c[i].key == k {
			continue
		}
		if ts.a == vertical && ts.keepsHeight(i, set.c[i].key, k) {
			set.c[i].key = k
			continue
		}
		set.c[i] = unsetContrib
		set.c[i].key = k
		set.c[i].margin = ts.margin(i)
		changed = true
	}
	if changed {
		set.version++
	}
}

// widthsHold reports whether the items that cross an intrinsic column have,
// in the final height of their rows, the min-content widths that the
// columns were sized with (Taffy's min_content_contribution_changed). same
// says that the sizes of the tracks are those of the last time.
func (ts *trackSizer) widthsHold(s *gridSlot, same bool) bool {
	if ts.c == nil {
		return false // infinite tracks: no item was measured
	}
	if s.widths == nil {
		s.widths = make([]gridWidth, len(ts.m.items))
		for i := range s.widths {
			s.widths[i].key = unsetKey
		}
	}
	held := same && s.widthsHeld
	s.widthsHeld = false
	for i := range ts.m.items {
		it := &ts.m.items[i]
		w := &s.widths[i]
		if held && w.key != unsetKey || !it.is(itemIntrinsic, horizontal) {
			continue
		}
		if k := areaKey(ts.otherSize(it)); w.key != k {
			area, box := ts.area(i), ts.box(i)
			avail := area
			avail.w = none
			w.key, w.w = k, ts.e.measureGridItem(ts.n, &box, horizontal, area, avail, MinContentConstraint)
		}
		if w.w != ts.c[i].minContent {
			return false
		}
	}
	s.widthsHeld = true
	return true
}

// place lays out the items in their areas, once the tracks have their
// offsets, in a container of border-box width gs.containerW: all of them the
// first time, then those queued by move and those whose lines moved.
func (m *gridState) place(e *Engine, n Node, gs *gridItemSizing) {
	rtl := gs.dir == RTL
	// The overflow of the items is measured from the container's edges.
	all := !m.laidOut || m.border != gs.border || rtl && m.width != gs.containerW
	m.laidOut, m.border, m.width = true, gs.border, gs.containerW
	if m.overflow == nil {
		m.overflow = make([]rect, len(m.items))
	}
	linesMoved := false
	for _, tracks := range [2][]gridTrack{m.columns, m.rows} {
		for i := range tracks {
			t := &tracks[i]
			t.moved = t.placed != t.offset
			t.placed = t.offset
			linesMoved = linesMoved || t.moved
		}
	}
	placed := false
	if all || linesMoved {
		for i := range m.items {
			it := &m.items[i]
			// The offsets that an item's area comes from (gridArea).
			if all || it.flags&itemMoved != 0 || m.rows[it.row.start+1].moved || m.rows[it.row.end].moved ||
				!rtl && (m.columns[it.col.start+1].moved || m.columns[it.col.end].moved) ||
				rtl && (m.columns[it.col.end-1].moved || m.columns[it.col.start].moved) {
				m.placeItem(e, n, i, gs)
				placed = true
			}
		}
	} else {
		for k := 0; k < len(m.moved); k++ {
			m.placeItem(e, n, int(m.moved[k]), gs)
			placed = true
		}
	}
	for _, i := range m.moved {
		m.items[i].flags &^= itemMoved
	}
	m.moved = emptied(m.moved)
	if !placed {
		return
	}
	var of rect
	var flags gridFlags
	for i := range m.items {
		of = of.union(m.overflow[i])
		flags |= m.items[i].flags
	}
	m.overflowUnion = of
	m.escapes, m.escapesFixed = flags&itemEscapes != 0, flags&itemEscapesFixed != 0
}

// placeItem sizes, aligns and lays out item i in its area.
func (m *gridState) placeItem(e *Engine, n Node, i int, gs *gridItemSizing) {
	it := &m.items[i]
	area := rect{t: m.rows[it.row.start+1].offset, b: m.rows[it.row.end].offset}
	if gs.dir == RTL {
		area.l, area.r = m.columns[it.col.end-1].offset, m.columns[it.col.start].offset
	} else {
		area.l, area.r = m.columns[it.col.start+1].offset, m.columns[it.col.end].offset
	}
	b := m.box(n, i)
	c, y, h, out := e.positionGridItem(n, b.node, b.st, area, b.shim, gs)
	m.overflow[i] = c
	it.flags &^= itemEscapes | itemEscapesFixed
	if out.escapes && b.st.passesAbs() {
		it.flags |= itemEscapes
	}
	if out.escapesFixed && !b.st.ContainingBlock {
		it.flags |= itemEscapesFixed
	}
	if i == int(m.first) {
		m.firstY, m.firstH, m.firstBaseline = y, h, out.firstBaseline
		if b.st.OverflowY.isScrollContainer() && m.firstBaseline.ok {
			m.firstBaseline.v = fmax(fmin(m.firstBaseline.v, h), 0)
		}
	}
}

// containerBaseline returns the container's first baseline: that of its
// first item (firstItem), or the item's bottom edge if it has none.
func (m *gridState) containerBaseline() opt {
	if m.first < 0 {
		return none
	}
	return some(m.firstY + m.firstBaseline.unwrapOr(m.firstH))
}

// hasFixed reports whether the last full layout of the grid left fixed
// boxes to an ancestor or to the container (Engine.fixedPass).
func (m *gridState) hasFixed(n Node) bool {
	if m.fixed || m.escapesFixed {
		return true
	}
	for _, i := range m.outOfFlow {
		ch := n.LayoutChild(int(i))
		if d := ch.LayoutData(); d.hasLast && d.lastOut.escapesFixed && !ch.LayoutStyle().ContainingBlock {
			return true
		}
	}
	return false
}

// gridAgain is the state of Taffy's second column and row passes (Engine.grid):
// they start from the contributions of the first ones and measure only
// what those did not, in the areas last known, so what they give depends on
// the order of the items. It works on copies: a grid that needs them runs
// them on every layout.
type gridAgain struct {
	order []int32 // the items in the order that the last pass left them
	sizes [2][]gridContrib
	areas []gridArea
}

type gridArea struct {
	size  optSize
	known bool
}

// newGridAgain returns the state after the first passes: cols and rows,
// each of which looked at the items or did not.
func newGridAgain(cols, rows *trackSizer, colsRan, rowsRan bool) *gridAgain {
	m := cols.m
	g := &gridAgain{areas: make([]gridArea, len(m.items))}
	if g.order = slices.Clone(m.placeOrder); g.order == nil {
		g.order = make([]int32, len(m.items))
		for i := range g.order {
			g.order[i] = int32(i)
		}
	}
	g.sortBaselines(m)
	if colsRan {
		g.sort(m, horizontal)
		g.sizes[horizontal] = slices.Clone(cols.c)
	} else {
		g.clear(horizontal)
	}
	if rowsRan {
		g.sort(m, vertical)
		g.sizes[vertical] = slices.Clone(rows.c)
		for i := range g.areas {
			g.areas[i] = gridArea{rows.area(i), true}
		}
	} else {
		g.clear(vertical)
	}
	return g
}

// sort orders the items by increasing span in axis a, the ones that cross a
// flexible track last, and then by their first line.
func (g *gridAgain) sort(m *gridState, a axis) {
	slices.SortStableFunc(g.order, func(x, y int32) int {
		ix, iy := &m.items[x], &m.items[y]
		if ix.is(itemFlexible, a) != iy.is(itemFlexible, a) {
			if iy.is(itemFlexible, a) {
				return -1
			}
			return 1
		}
		if sx, sy := ix.span(a), iy.span(a); sx != sy {
			return sx - sy
		}
		return int(ix.lines(a).start) - int(iy.lines(a).start)
	})
}

// sortBaselines orders the items by their first row if any is aligned by its
// baseline.
func (g *gridAgain) sortBaselines(m *gridState) {
	if m.baseline {
		slices.SortStableFunc(g.order, func(x, y int32) int { return int(m.items[x].row.start) - int(m.items[y].row.start) })
	}
}

// clear drops the contributions of axis a and the areas.
func (g *gridAgain) clear(a axis) {
	g.sizes[a] = make([]gridContrib, len(g.areas))
	for i := range g.sizes[a] {
		g.sizes[a][i] = unsetContrib
	}
	clear(g.areas)
}

// prepare gives a pass of ts.a its order and the areas not known yet.
func (g *gridAgain) prepare(ts *trackSizer) {
	g.sort(ts.m, ts.a)
	ts.order, ts.c = g.order, g.sizes[ts.a]
	for i := range g.areas {
		if !g.areas[i].known {
			g.areas[i] = gridArea{ts.knownArea(i), true}
		}
		ts.c[i].margin = ts.margin(i)
	}
}

// contributionChanged measures again the min-content contributions in ts.a
// of the items that cross an intrinsic column with the sizes that the tracks
// have now, and stops at the first one that changed (Taffy's any()).
func (g *gridAgain) contributionChanged(ts *trackSizer) bool {
	c := g.sizes[ts.a]
	ts.c = c
	for _, i := range g.order {
		// Taffy looks at the columns for the rows too.
		if !ts.m.items[i].is(itemIntrinsic, horizontal) {
			continue
		}
		g.areas[i] = gridArea{ts.knownArea(int(i)), true}
		old := c[i].minContent
		c[i] = unsetContrib
		if v := ts.measure(int(i), MinContentConstraint); v != old {
			return true
		}
	}
	return false
}
