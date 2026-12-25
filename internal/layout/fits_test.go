package layout

import (
	"testing"
)

// Flex rows whose items do not fill them (fits.go).

// TestRowWidth widens a column of rows, and a grid column of cells: the rows
// take the width, and what is in them is not visited.
func TestRowWidth(t *testing.T) {
	row := func() *testNode {
		return box(styleOf(func(s *Style) { s.Display, s.AlignItems, s.Padding = DisplayFlex, AlignCenter, EdgesAll(Px(3)) }), text("HH"), text("HHH"))
	}
	for _, c := range []struct {
		name string
		page func(*Style)
		most int // requests that the page and the rows miss
	}{
		{"block", func(s *Style) {}, 1},
		{"column", func(s *Style) { s.Display, s.FlexDirection = DisplayFlex, Column }, 1},
		{"grid", func(s *Style) {
			s.Display, s.Grid = DisplayGrid, &GridTemplate{Columns: TrackList{Entries: []TrackListEntry{Single(Track(Fr(1)))}}}
		}, 1},
	} {
		page := box(styleOf(c.page))
		for range 50 {
			page.children = append(page.children, row())
		}
		root := box(DefaultStyle(), page)
		var e Engine
		compute(&e, root, 200, 300)
		for _, w := range []float32{317.3, 90, 56.1, 1000} {
			before := e.Runs()
			compute(&e, root, w, 300)
			if n := e.Runs() - before; n > 1+c.most {
				t.Errorf("%s: %d runs in %v px, want %d at most", c.name, n, w, 1+c.most)
			}
			checkIncremental(t, root)
		}
		// The items do not fit: they are laid out again.
		compute(&e, root, 40, 300)
		checkIncremental(t, root)
		compute(&e, root, 200, 300)
		checkIncremental(t, root)
	}
}

// TestRowWidthRead: the rows that read their own width are laid out in it.
func TestRowWidthRead(t *testing.T) {
	kid := func(f func(*Style)) *testNode {
		n := text("HHH")
		f(&n.style)
		return n
	}
	row := func(f func(*Style), kids ...*testNode) *testNode {
		return box(styleOf(func(s *Style) { s.Display = DisplayFlex; f(s) }), kids...)
	}
	same := func(*Style) {}
	abs := func(s *Style) { s.Position, s.Inset.Right, s.Inset.Top = PositionAbsolute, Px(4), Px(1) }
	fixed := func(s *Style) { abs(s); s.Fixed = true }
	relative := func(s *Style) { s.Position = PositionRelative }
	cases := map[string]func() *testNode{
		"absolute child":       func() *testNode { return row(relative, kid(same), kid(abs)) },
		"absolute child of it": func() *testNode { return row(relative, box(DefaultStyle(), kid(same), kid(abs))) },
		"absolute, above":      func() *testNode { return row(same, kid(same), box(DefaultStyle(), kid(abs))) },
		"static position":      func() *testNode { return row(same, kid(same), kid(func(s *Style) { s.Position = PositionAbsolute })) },
		"fixed child":          func() *testNode { return row(func(s *Style) { s.ContainingBlock = true }, kid(same), kid(fixed)) },
		"fixed child of it": func() *testNode {
			return row(func(s *Style) { s.ContainingBlock = true }, box(DefaultStyle(), kid(fixed)))
		},
		"fixed, above":  func() *testNode { return row(same, kid(same), box(DefaultStyle(), kid(fixed))) },
		"centered":      func() *testNode { return row(func(s *Style) { s.JustifyContent = AlignCenter }, kid(same)) },
		"right to left": func() *testNode { return row(func(s *Style) { s.Direction = RTL }, kid(same)) },
		"reversed":      func() *testNode { return row(func(s *Style) { s.FlexDirection = RowReverse }, kid(same)) },
		"wrap":          func() *testNode { return row(func(s *Style) { s.FlexWrap = Wrap }, kid(same), kid(same), kid(same)) },
		"column":        func() *testNode { return row(func(s *Style) { s.FlexDirection = Column }, kid(same)) },
		"padding %":     func() *testNode { return row(func(s *Style) { s.Padding.Top = Percent(0.1) }, kid(same)) },
		"gap %":         func() *testNode { return row(func(s *Style) { s.ColumnGap = Percent(0.1) }, kid(same), kid(same)) },
		"ratio":         func() *testNode { return row(func(s *Style) { s.AspectRatio = 3 }, kid(same)) },
		"grow":          func() *testNode { return row(same, kid(func(s *Style) { s.FlexGrow = 1 })) },
		"item width %":  func() *testNode { return row(same, kid(func(s *Style) { s.Width = Percent(0.5) })) },
		"item basis %":  func() *testNode { return row(same, kid(func(s *Style) { s.FlexBasis = Percent(0.5) })) },
		"item limits %": func() *testNode {
			return row(same, kid(func(s *Style) { s.MaxWidth = Percent(0.05) }), kid(func(s *Style) { s.MinWidth = Percent(0.5) }))
		},
		"item margin auto":   func() *testNode { return row(same, kid(func(s *Style) { s.Margin.Left = Auto })) },
		"item margin %":      func() *testNode { return row(same, kid(func(s *Style) { s.Margin.Top = Percent(0.1) })) },
		"item padding %":     func() *testNode { return row(same, kid(func(s *Style) { s.Padding.Top = Percent(0.1) })) },
		"item inset %":       func() *testNode { return row(same, kid(func(s *Style) { relative(s); s.Inset.Left = Percent(0.1) })) },
		"item right inset %": func() *testNode { return row(same, kid(func(s *Style) { relative(s); s.Inset.Right = Percent(0.1) })) },
		"scroll container": func() *testNode {
			return row(func(s *Style) { s.OverflowX, s.OverflowY, s.ScrollbarWidth = OverflowHidden, OverflowScroll, 9 }, kid(same))
		},
		"replaced item, no width": func() *testNode {
			return row(same, &testNode{style: styleOf(func(s *Style) { s.Replaced, s.MaxWidth = true, Percent(1) }), measure: naturalMeasure(80, 40)})
		},
	}
	pages := []func(*Style){
		same,
		relative,
		func(s *Style) { s.Display, s.FlexDirection = DisplayFlex, Column },
		func(s *Style) {
			s.Display, s.Grid = DisplayGrid, &GridTemplate{Columns: TrackList{Entries: []TrackListEntry{Single(Track(Fr(1)))}}}
		},
	}
	for name, c := range cases {
		for i, style := range pages {
			r := c()
			root := box(DefaultStyle(), box(styleOf(style), r, text("H")))
			e := Engine{KeepGrids: true}
			for _, w := range []float32{300, 200, 317.3, 95, 60, 20, 300} {
				compute(&e, root, w, 300)
				checkIncremental(t, root)
				if t.Failed() {
					t.Fatalf("%s, page %d, in %v px", name, i, w)
				}
			}
			// A narrower content of a row that is as wide as it.
			r.style.Position, r.style.Inset.Left = PositionAbsolute, Px(5)
			e.MarkDirty(r)
			compute(&e, root, 300, 300)
			for _, n := range nodes(r) {
				if n.measure != nil && !n.style.Replaced {
					n.measure = ahemMeasure("H")
					e.MarkContent(n)
					compute(&e, root, 300, 300)
					checkIncremental(t, root)
					if t.Failed() {
						t.Fatalf("%s, page %d: a new text in an absolute row", name, i)
					}
				}
			}
		}
	}
}

// TestRowWidthThenContent: a row of a grid keeps its height in a narrower
// column, and then a text that fits only in the wider one makes it taller.
func TestRowWidthThenContent(t *testing.T) {
	label := text("HHHHH")
	clip := box(styleOf(func(s *Style) { s.OverflowX, s.OverflowY, s.MinHeight = OverflowHidden, OverflowHidden, Px(0) }), label)
	grid := box(styleOf(func(s *Style) {
		s.Display, s.Grid = DisplayGrid, &GridTemplate{Columns: TrackList{Entries: []TrackListEntry{Single(Track(Percent(1)))}}}
	}), box(styleOf(func(s *Style) { s.Display = DisplayFlex }), clip))
	root := box(DefaultStyle(), grid)
	e := Engine{KeepGrids: true}
	for _, w := range []float32{100, 50} {
		compute(&e, root, w, 300)
		checkIncremental(t, root)
	}
	label.measure = ahemMeasure("HHH\u200bHHH")
	e.MarkContent(label)
	compute(&e, root, 50, 300)
	checkIncremental(t, root)
	if h := layoutOf(grid).Size.H; h != 20 {
		t.Errorf("the grid is %v px tall, want the two lines (20)", h)
	}
}

// TestRowWidthRandom resizes pages of random rows and changes what is in
// them, and compares every layout with one from scratch.
func TestRowWidthRandom(t *testing.T) {
	rng, iters := stress(t, 9, 1500, 150)
	some := func(st *Style, p int) {
		pick := func(ds ...Dim) Dim { return ds[rng.IntN(len(ds))] }
		if rng.IntN(p) != 0 {
			return
		}
		switch rng.IntN(16) {
		case 0:
			st.Padding = Edges{Left: pick(Px(3.3), Px(7), Percent(0.05)), Top: pick(Px(0), Percent(0.05))}
		case 1:
			st.Margin = Edges{Left: pick(Px(2), Px(-3), Auto, Percent(0.1)), Right: pick(Px(0), Px(5.7), Auto), Top: pick(Px(0), Percent(0.1), Auto)}
		case 2:
			st.Width = pick(Px(37.5), Percent(0.5), MinContent, MaxContent, FitContent)
		case 3:
			st.Height = pick(Px(22), Percent(0.4), MinContent)
		case 4:
			st.MinWidth, st.MaxWidth = pick(Auto, Px(25), Percent(0.2)), pick(Auto, Px(45), Percent(0.8))
		case 5:
			st.OverflowX, st.OverflowY = OverflowHidden, []Overflow{OverflowHidden, OverflowScroll}[rng.IntN(2)]
			st.ScrollbarWidth = 7
		case 6:
			st.AlignSelf = []Align{AlignCenter, AlignEnd, AlignStretch, AlignBaseline}[rng.IntN(4)]
		case 7:
			st.JustifySelf = []Align{AlignCenter, AlignEnd, AlignStart}[rng.IntN(3)]
		case 8:
			st.Position, st.Inset.Left = PositionRelative, pick(Auto, Px(4), Percent(0.1))
		case 9:
			st.Position, st.Fixed = PositionAbsolute, rng.IntN(3) == 0
			st.Inset.Right = pick(Auto, Px(4))
		case 10:
			st.AspectRatio = 1.5
		case 11:
			st.Direction = RTL
		case 12:
			st.ContainingBlock = true
		case 13:
			st.FlexGrow, st.FlexShrink = float32(rng.IntN(2)), float32(rng.IntN(2))
		case 14:
			st.FlexBasis = pick(Px(20), Percent(0.2))
		case 15:
			st.JustifyContent = []Align{AlignStart, AlignFlexStart, AlignCenter, AlignEnd, AlignSpaceBetween}[rng.IntN(5)]
		}
	}
	var item func(depth int) *testNode
	item = func(depth int) *testNode {
		n := &testNode{style: DefaultStyle(), measure: randomText(rng)}
		if depth > 0 && rng.IntN(3) > 0 {
			n = box(DefaultStyle())
			n.style.Display = []Display{DisplayFlex, DisplayFlex, DisplayFlex, DisplayBlock, DisplayGrid}[rng.IntN(5)]
			n.style.AlignItems = []Align{AlignNormal, AlignCenter, AlignBaseline}[rng.IntN(3)]
			if rng.IntN(5) == 0 {
				n.style.FlexDirection, n.style.FlexWrap = FlexDirection(rng.IntN(4)), FlexWrap(rng.IntN(3))
			}
			if rng.IntN(4) == 0 {
				n.style.ColumnGap = []Dim{Px(3.7), Percent(0.03)}[rng.IntN(2)]
			}
			for range 1 + rng.IntN(3) {
				n.children = append(n.children, item(depth-1))
			}
		}
		some(&n.style, 5)
		return n
	}
	for iter := 0; iter < iters; iter++ {
		page := box(DefaultStyle())
		page.style.Display = []Display{DisplayBlock, DisplayFlex, DisplayGrid}[rng.IntN(3)]
		page.style.FlexDirection = Column
		page.style.Grid = &GridTemplate{Columns: randomTracks(rng, 3)}
		for range 1 + rng.IntN(8) {
			page.children = append(page.children, item(2))
		}
		root := box(DefaultStyle(), page)
		e := Engine{KeepGrids: true}
		w := float32(300)
		compute(&e, root, w, 300)
		var log []string
		for range 12 {
			if rng.IntN(3) > 0 {
				w = float32(40+rng.IntN(500)) + []float32{0, 0.1, 0.37}[rng.IntN(3)]
				log = append(log, "width")
			}
			if all := nodes(page); rng.IntN(3) == 0 {
				n := all[rng.IntN(len(all))]
				if n.measure != nil {
					n.measure = randomText(rng)
					e.MarkContent(n)
					log = append(log, "text "+pathOf(root, n, "root"))
				} else {
					some(&n.style, 1)
					e.MarkDirty(n)
					log = append(log, "style "+pathOf(root, n, "root"))
				}
			}
			compute(&e, root, w, 300)
			checkIncremental(t, root)
			if t.Failed() {
				t.Fatalf("iteration %d: %q\n%s", iter, log, dumpStyles(root, ""))
			}
		}
	}
}
