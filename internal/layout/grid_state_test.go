package layout

import (
	"math/rand/v2"
	"reflect"
	"slices"
	"testing"
	"unsafe"
)

// Incremental grids (grid_state.go): whatever changes, a grid that keeps its
// state is laid out as one from scratch.

// randomTrackSizes are track sizes of every kind.
var randomTrackSizes = []TrackSize{
	Track(Auto), Track(Auto), Track(Fr(1)), Track(Fr(1)), Track(Fr(2.5)), Track(Fr(0.3)), Track(Px(30)), Track(Percent(0.25)),
	Track(MinContent), Track(MaxContent), Track(FitContentPx(40)), Track(FitContentPercent(0.2)),
	Minmax(Px(0), Fr(1)), Minmax(Px(20), Fr(1)), Minmax(MinContent, Fr(1)), Minmax(MaxContent, Fr(2)),
	Minmax(MinContent, Px(50)), Minmax(Px(25), Auto), Minmax(Auto, Px(35)), Minmax(Px(10), MaxContent),
	Minmax(Px(15), MinContent), Minmax(Percent(0.1), Auto), Minmax(Auto, Percent(0.3)),
}

func randomTracks(rng *rand.Rand, most int) TrackList {
	var l TrackList
	if rng.IntN(12) == 0 {
		l.Entries = []TrackListEntry{{Repeat: []RepeatKind{RepeatAutoFill, RepeatAutoFit}[rng.IntN(2)],
			Tracks: []TrackSize{Minmax(Px(40), Fr(1))}}}
		return l
	}
	for range rng.IntN(most + 1) {
		l.Entries = append(l.Entries, Single(randomTrackSizes[rng.IntN(len(randomTrackSizes))]))
	}
	if len(l.Entries) > 0 && rng.IntN(5) == 0 {
		l.LineNames = make([][]string, len(l.Entries)+1)
		l.LineNames[0] = []string{"a"}
		l.LineNames[len(l.Entries)] = []string{"b"}
	}
	return l
}

var randomTexts = []string{"H", "HH", "HHH\u200bH", "HHHH", "HH\u200bHH", "HHHHHH", "HH\u200bHHH\u200bHHHH\u200bHH", "HHHHHHHHHHH"}

func randomText(rng *rand.Rand) func(MeasureInput) Measurement {
	return ahemMeasure(randomTexts[rng.IntN(len(randomTexts))])
}

// newContent gives a leaf another text or picture.
func (n *testNode) newContent(rng *rand.Rand) {
	n.measure = randomText(rng)
	if n.style.Replaced {
		w, h := float32(10+rng.IntN(60)), float32(10+rng.IntN(40))
		n.style.AspectRatio, n.measure = w/h, naturalMeasure(w, h)
	}
}

// randomGridPages makes and changes random pages with a grid.
type randomGridPages struct {
	*rand.Rand
}

// fixed picks whether a box out of flow is fixed.
func (rng *randomGridPages) fixed() bool { return rng.IntN(3) == 0 }

// cellStyle changes a few properties of a grid item.
func (rng *randomGridPages) cellStyle(st *Style) {
	pick := func(ds ...Dim) Dim { return ds[rng.IntN(len(ds))] }
	for range 1 + rng.IntN(2) {
		switch rng.IntN(17) {
		case 0:
			st.Padding = EdgesAll(pick(Px(0), Px(3.3), Percent(0.05)))
		case 1:
			st.Margin = Edges{Top: pick(Px(1), Percent(0.1), Auto), Left: pick(Px(2), Auto, Percent(0.1)), Right: pick(Px(0), Px(5), Auto)}
		case 2:
			st.Width = pick(Auto, Auto, Px(37.5), Percent(0.5), MinContent, MaxContent, FitContent, Percent(1))
		case 3:
			st.Height = pick(Auto, Auto, Px(22), Percent(0.4), Percent(1), MinContent)
		case 4:
			st.MinWidth = pick(Auto, Px(0), Px(25), Percent(0.2))
		case 5:
			st.MaxWidth = pick(Auto, Px(45), Percent(0.8))
		case 6:
			st.OverflowX, st.OverflowY = OverflowVisible, OverflowVisible
			if rng.IntN(2) == 0 {
				st.OverflowX, st.OverflowY = OverflowHidden, OverflowScroll
				st.ScrollbarWidth = 7
			}
		case 7:
			st.AlignSelf = []Align{AlignNormal, AlignCenter, AlignEnd, AlignStretch, AlignNormal, AlignStart}[rng.IntN(6)]
		case 8:
			st.JustifySelf = []Align{AlignNormal, AlignCenter, AlignEnd, AlignStretch, AlignStart}[rng.IntN(5)]
		case 9:
			st.Position = []Position{PositionStatic, PositionStatic, PositionRelative, PositionAbsolute}[rng.IntN(4)]
			st.Inset.Top = pick(Auto, Px(4))
			st.Fixed = st.Position == PositionAbsolute && rng.fixed()
		case 10:
			st.GridColumn, st.GridRow = GridPlacement{}, GridPlacement{}
			if rng.IntN(2) == 0 {
				st.GridColumn = GridPlacement{End: GridSpanOf(1 + rng.IntN(3))}
			}
		case 11:
			st.GridColumn, st.GridRow = randomPlacement(rng.Rand), randomPlacement(rng.Rand)
		case 12:
			st.AspectRatio = []float32{0, 1.5}[rng.IntN(2)]
		case 13:
			if rng.IntN(4) == 0 {
				st.AlignSelf = AlignBaseline
			}
		case 14:
			st.Direction = Direction(rng.IntN(2))
		case 15:
			st.ContainingBlock = rng.IntN(3) == 0
		case 16: // a relayout boundary
			st.Width, st.Height = Px(33), Px(21)
			st.OverflowX, st.OverflowY = OverflowHidden, OverflowHidden
		}
	}
}

// cell returns a grid item: a text, or a box with one or two inside.
func (rng *randomGridPages) cell() *testNode {
	n := &testNode{style: DefaultStyle(), measure: randomText(rng.Rand)}
	if rng.IntN(2) == 0 {
		n = box(styleOf(func(s *Style) {
			s.Display = []Display{DisplayBlock, DisplayFlex, DisplayFlex, DisplayGrid}[rng.IntN(4)]
			s.AlignItems = []Align{AlignNormal, AlignCenter, AlignBaseline}[rng.IntN(3)]
			s.FlexWrap = FlexWrap(rng.IntN(2))
		}), n)
		if rng.IntN(3) == 0 {
			n.children = append(n.children, rng.cell())
		}
		if rng.IntN(8) == 0 {
			n.children = append(n.children, box(styleOf(func(s *Style) {
				s.Position, s.Width, s.Height, s.Fixed = PositionAbsolute, Px(5), Px(6), rng.fixed()
			})))
		}
	}
	if rng.IntN(12) == 0 { // an image
		n = &testNode{style: styleOf(func(s *Style) { s.Replaced, s.MaxWidth = true, Percent(1) })}
		n.newContent(rng.Rand)
	}
	if rng.IntN(6) == 0 {
		rng.cellStyle(&n.style)
	}
	return n
}

// randomGridStyle gives a grid container another template or alignment.
func randomGridStyle(rng *rand.Rand, st *Style) {
	aligns := []Align{AlignNormal, AlignNormal, AlignStart, AlignCenter, AlignEnd, AlignSpaceBetween, AlignSpaceAround, AlignSpaceEvenly}
	st.Display = DisplayGrid
	st.Grid = &GridTemplate{Columns: randomTracks(rng, 6)}
	if rng.IntN(4) == 0 {
		st.Grid.Rows = randomTracks(rng, 5)
	}
	if rng.IntN(4) == 0 {
		st.Grid.AutoRows = []TrackSize{randomTrackSizes[rng.IntN(len(randomTrackSizes))], Track(Auto)}
	}
	st.GridAutoFlow = []GridAutoFlow{GridFlowRow, GridFlowRow, GridFlowRow, GridFlowRowDense, GridFlowColumn, GridFlowColumnDense}[rng.IntN(6)]
	st.ColumnGap = []Dim{Px(0), Px(0), Px(3.7), Percent(0.03)}[rng.IntN(4)]
	st.RowGap = []Dim{Px(0), Px(0), Px(2.1), Percent(0.03)}[rng.IntN(4)]
	st.JustifyContent, st.AlignContent = aligns[rng.IntN(len(aligns))], aligns[rng.IntN(len(aligns))]
	st.JustifyItems = []Align{AlignNormal, AlignNormal, AlignStart, AlignCenter}[rng.IntN(4)]
	st.AlignItems = []Align{AlignNormal, AlignNormal, AlignStart, AlignCenter, AlignEnd, AlignBaseline, AlignBaseline}[rng.IntN(7)]
	st.Direction = LTR
	if rng.IntN(4) == 0 {
		st.Direction = RTL
	}
	st.Width, st.MinWidth, st.Height = Auto, Auto, Auto
	switch rng.IntN(6) {
	case 0, 1: // kit.Table's: w-max min-w-full
		st.Width, st.MinWidth = MaxContent, Percent(1)
	case 2:
		st.Width = Px(217)
	case 3:
		st.Height = []Dim{Px(150), Percent(0.7)}[rng.IntN(2)]
	}
	st.Position = []Position{PositionStatic, PositionRelative}[rng.IntN(2)]
	st.Padding = EdgesAll([]Dim{Px(0), Px(4)}[rng.IntN(2)])
	st.OverflowX, st.OverflowY = OverflowVisible, OverflowVisible
	if rng.IntN(6) == 0 {
		st.OverflowX, st.OverflowY, st.ScrollbarWidth = OverflowScroll, OverflowScroll, 9
	}
}

// page returns a page with a grid of up to 40 items, below a few ancestors
// that ask it for its sizes in different ways, and the grid.
func (rng *randomGridPages) page() (root, grid *testNode) {
	grid = box(DefaultStyle())
	randomGridStyle(rng.Rand, &grid.style)
	for range rng.IntN(41) {
		grid.children = append(grid.children, rng.cell())
	}
	root = grid
	for range 1 + rng.IntN(3) {
		st := DefaultStyle()
		switch rng.IntN(6) {
		case 0:
			st.Display = DisplayFlex
		case 1:
			st.Display, st.FlexDirection = DisplayFlex, Column
		case 2:
			st.Display, st.AlignItems = DisplayFlex, []Align{AlignStart, AlignBaseline}[rng.IntN(2)]
		case 3:
			st.Display = DisplayGrid
		case 4:
			st.Position, st.Fixed = PositionAbsolute, rng.fixed()
		}
		if rng.IntN(5) == 0 {
			st.OverflowX, st.OverflowY = OverflowHidden, OverflowHidden
			if rng.IntN(2) == 0 {
				st.Width, st.Height = Px(180), Px(120) // a relayout boundary
			}
		}
		kids := []*testNode{root}
		if rng.IntN(2) == 0 {
			kids = append(kids, text("HHHH\u200bHH"))
		}
		root = box(st, kids...)
	}
	return box(DefaultStyle(), root), grid
}

// change changes one thing in the page and tells e.
func (rng *randomGridPages) change(e *Engine, root, grid *testNode) string {
	var texts []*testNode
	for _, n := range nodes(grid) {
		if n.measure != nil {
			texts = append(texts, n)
		}
	}
	item := func() *testNode { return grid.children[rng.IntN(len(grid.children))] }
	switch k := rng.IntN(20); {
	case k < 9 && len(texts) > 0:
		n := texts[rng.IntN(len(texts))]
		n.newContent(rng.Rand)
		if k == 0 {
			e.MarkDirty(n)
			return "text, dirty"
		}
		e.MarkContent(n, false)
		return "text"
	case k < 12 && len(grid.children) > 0:
		n := item()
		rng.cellStyle(&n.style)
		e.MarkDirty(n)
		return "item style"
	case k == 12 && len(grid.children) > 0:
		n := item()
		if n.style.Display == DisplayNone {
			n.style.Display = DisplayBlock
		} else {
			n.style.Display = DisplayNone
		}
		e.MarkDirty(n)
		return "display: none"
	case k == 13 && len(grid.children) > 0:
		n := item()
		if n.measure != nil {
			return ""
		}
		n.children = append(slices.Clone(n.children), rng.cell())
		e.MarkDirty(n)
		return "a child of an item"
	case k == 14:
		i := rng.IntN(len(grid.children) + 1)
		grid.children = slices.Insert(slices.Clone(grid.children), i, rng.cell())
		e.MarkDirty(grid)
		return "item added"
	case k == 15 && len(grid.children) > 0:
		i := rng.IntN(len(grid.children))
		grid.children = slices.Delete(slices.Clone(grid.children), i, i+1)
		e.MarkDirty(grid)
		return "item removed"
	case k == 16 && len(grid.children) > 1:
		kids := slices.Clone(grid.children)
		rng.Shuffle(len(kids), func(i, j int) { kids[i], kids[j] = kids[j], kids[i] })
		grid.children = kids
		e.MarkDirty(grid)
		return "items reordered"
	case k == 17:
		randomGridStyle(rng.Rand, &grid.style)
		e.MarkDirty(grid)
		return "grid style"
	case k == 18:
		all := nodes(root)
		n := all[rng.IntN(len(all))]
		n.style.Padding.Left = Px(float32(rng.IntN(9)))
		e.MarkDirty(n)
		return "a padding"
	}
	return ""
}

// TestGridStateRandom changes the items of random grids, one or a few at a
// time, and compares every layout with one from scratch.
func TestGridStateRandom(t *testing.T) {
	source, iters := stress(t, 3, 200, 40)
	rng := &randomGridPages{Rand: source}
	kept := 0
	for iter := 0; iter < iters; iter++ {
		root, grid := rng.page()
		e := Engine{KeepGrids: true}
		w := float32(120 + rng.IntN(500))
		compute(&e, root, w, 300)
		var log []string
		for step := 0; step < 14; step++ {
			for range 1 + rng.IntN(2) {
				log = append(log, rng.change(&e, root, grid))
			}
			if rng.IntN(8) == 0 {
				w = float32(120 + rng.IntN(500)) // the window is resized
				log = append(log, "width")
			}
			if grid.data.grid != nil {
				kept++
			}
			compute(&e, root, w, 300)
			checkIncremental(t, root)
			if n, err := CheckFull(root, DefiniteSpace(w), DefiniteSpace(300)); err != nil {
				t.Errorf("CheckFull: %v at %v", err, pathOf(root, n.(*testNode), "root"))
			}
			if t.Failed() {
				t.Fatalf("iteration %d, step %d: %q\n%s", iter, step, log, dumpStyles(root, ""))
			}
		}
	}
	// Most changes must find a state, or the test checks nothing.
	if kept < iters*14/2 {
		t.Errorf("%d of %d layouts found a state", kept, iters*14)
	}
}

// tablePage is the grid of a kit.Table without RowHeight: three auto columns
// in a container as wide as they are and at least as the page.
func tablePage(rows int) (root, grid *testNode) {
	grid = box(styleOf(func(s *Style) {
		s.Display, s.Width, s.MinWidth = DisplayGrid, MaxContent, Percent(1)
		s.Grid = &GridTemplate{Columns: TrackList{Entries: []TrackListEntry{Single(Track(Auto)), Single(Track(Auto)), Single(Track(Auto))}}}
	}))
	for range rows * 3 {
		grid.children = append(grid.children, box(styleOf(func(s *Style) { s.Display = DisplayFlex }), text("HHHH")))
	}
	return box(DefaultStyle(), grid), grid
}

// TestGridStateKept checks what a change keeps and drops.
func TestGridStateKept(t *testing.T) {
	root, grid := tablePage(20)
	var e Engine
	compute(&e, root, 600, 300)
	m := grid.data.grid
	if m == nil || len(m.items) != 60 {
		t.Fatalf("the grid keeps no state of its 60 items: %v", m)
	}
	cell := func(i int) *testNode { return grid.children[i] }
	set := func(i int, s string) {
		n := cell(i).children[0]
		n.measure = ahemMeasure(s)
		e.MarkContent(n, false)
		compute(&e, root, 600, 300)
		checkIncremental(t, root)
	}

	// A text of the same height, narrower than its column was made for by
	// the others: no item of another cell is measured or laid out.
	version := m.cols.version
	set(7, "HHH")
	if grid.data.grid != m {
		t.Fatal("a changed text dropped the state")
	}
	if m.cols.version == version {
		t.Error("the contribution of the changed item is not a new one")
	}
	version = m.cols.version
	set(8, "HHHH")
	if m.cols.version != version {
		t.Error("the same text again is a new contribution")
	}
	// A longer one widens the column: every row has its sizes from the
	// state, and the other items are not measured in the column axis again.
	set(7, "HHHHHHHHHHHH")
	if grid.data.grid != m {
		t.Error("a wider column dropped the state")
	}

	// The style of an item that keeps its place keeps the state; one that
	// moves it does not.
	cell(3).style.Padding = EdgesAll(Px(4))
	e.MarkDirty(cell(3))
	compute(&e, root, 600, 300)
	checkIncremental(t, root)
	if grid.data.grid != m {
		t.Error("the padding of an item dropped the state")
	}
	cell(3).style.GridColumn = GridPlacement{End: GridSpanOf(2)}
	e.MarkDirty(cell(3))
	compute(&e, root, 600, 300)
	checkIncremental(t, root)
	if grid.data.grid == m {
		t.Error("a new span kept the state")
	}

	// Slots of widths that are not asked for any more are dropped.
	for w := float32(400); w < 900; w += 50 {
		compute(&e, root, w, 300)
		checkIncremental(t, root)
	}
	if n := len(grid.data.grid.slots); n > maxGridSlots {
		t.Errorf("%d slots after resizes, want at most %d", n, maxGridSlots)
	}

	// Without items, or hidden, it keeps nothing.
	removed := grid.children
	grid.children = nil
	e.MarkDirty(grid)
	compute(&e, root, 600, 300)
	checkIncremental(t, root)
	if grid.data.grid != nil {
		t.Error("an empty grid keeps a state")
	}
	grid.children = removed
	e.MarkDirty(grid)
	compute(&e, root, 600, 300)
	grid.style.Display = DisplayNone
	e.MarkDirty(grid)
	compute(&e, root, 600, 300)
	if grid.data.grid != nil {
		t.Error("a hidden grid keeps a state")
	}

	// A small grid is laid out from every item.
	root, grid = tablePage(3)
	compute(&e, root, 600, 300)
	if grid.data.grid != nil {
		t.Error("a grid of 9 items keeps a state")
	}
}

// TestGridStateHoldsNoNode checks that nothing in a gridState can refer to a
// node, which would keep a removed box alive, and what it costs.
func TestGridStateHoldsNoNode(t *testing.T) {
	node := reflect.TypeFor[Node]()
	seen := map[reflect.Type]bool{}
	var walk func(ty reflect.Type, path string)
	walk = func(ty reflect.Type, path string) {
		if ty == node || ty.Kind() == reflect.Interface || ty.Kind() == reflect.Func {
			t.Errorf("%s is a %v", path, ty)
		}
		if seen[ty] {
			return
		}
		seen[ty] = true
		switch ty.Kind() {
		case reflect.Struct:
			for i := range ty.NumField() {
				walk(ty.Field(i).Type, path+"."+ty.Field(i).Name)
			}
		case reflect.Pointer, reflect.Slice, reflect.Array:
			walk(ty.Elem(), path)
		case reflect.Map:
			walk(ty.Key(), path)
			walk(ty.Elem(), path)
		}
	}
	walk(reflect.TypeFor[gridState](), "gridState")
	for _, s := range []struct {
		name      string
		got, want uintptr
	}{
		{"gridItem", unsafe.Sizeof(gridItem{}), 16},
		{"gridContrib", unsafe.Sizeof(gridContrib{}), 20},
		{"gridWidth", unsafe.Sizeof(gridWidth{}), 8},
		{"gridTrack", unsafe.Sizeof(gridTrack{}), 72},
		// In every box: core's Box fills an allocation size (2304 bytes).
		{"Data", unsafe.Sizeof(Data{}), 784},
	} {
		if s.got != s.want {
			t.Errorf("%s takes %d bytes, want %d (the comment of grid_state.go)", s.name, s.got, s.want)
		}
	}
}
