package layout

import "testing"

// rowNode is an inline container whose content is its atoms on one line,
// aligned on their baselines (a paragraph of atomic inlines only).
type rowNode struct {
	testNode
	sizes []AtomSize // the last sizes given by Atoms.Size
	calls int
}

func (n *rowNode) InlineContent() bool { return true }

func (n *rowNode) MeasureInline(in MeasureInput, a *Atoms) Measurement {
	n.calls++
	var minW, maxW float32
	for i := range a.Len() {
		mn, mx := a.Intrinsic(i)
		minW, maxW = max(minW, mn), maxW+mx
	}
	var w float32
	switch {
	case in.HasWidth:
		w = in.Width
	case in.AvailableWidth.Kind == MinContentSpace:
		w = minW
	case in.AvailableWidth.Kind == MaxContentSpace:
		w = maxW
	default:
		w = min(maxW, max(minW, in.AvailableWidth.Value))
	}
	lineW := w
	if in.Final && !in.HasWidth {
		lineW = in.AvailableWidth.Value
	}
	n.sizes = n.sizes[:0]
	var above, below float32
	for i := range a.Len() {
		s := a.Size(i, lineW)
		n.sizes = append(n.sizes, s)
		b := s.Height
		if s.HasBaseline {
			b = s.Baseline
		}
		above, below = max(above, b), max(below, s.Height-b)
	}
	var x float32
	for i, s := range n.sizes {
		b := s.Height
		if s.HasBaseline {
			b = s.Baseline
		}
		a.Place(i, x, above-b)
		x += s.Width
	}
	return Measurement{Width: w, Height: above + below, Baseline: above, HasBaseline: true, LastBaseline: above, HasLastBaseline: true}
}

// zwsp is the break opportunity of Ahem test text.
const zwsp = string(rune(0x200b))

// lastLines makes an Ahem text leaf report the baseline of its last line
// (8 px above the bottom of each 10 px line).
func lastLines(n *testNode) *testNode {
	m := n.measure
	n.measure = func(in MeasureInput) Measurement {
		r := m(in)
		r.LastBaseline, r.HasLastBaseline = r.Height-2, true
		return r
	}
	return n
}

func TestInlineContainerAtoms(t *testing.T) {
	// An inline-block of two lines of Ahem text ("HHHH HHHH" in 50px):
	// fit-content 40px, its baseline the second line's (18 from its top,
	// plus its 2px padding).
	block := box(styleOf(func(s *Style) {
		s.Width = FitContent
		s.Padding = EdgesAll(Px(2))
		s.Margin = Edges{Left: Px(3), Right: Px(3)}
	}), lastLines(text("HHHH"+zwsp+"HHHH")))
	// An overflow-hidden inline-block: its bottom margin edge is the
	// baseline.
	clipped := box(styleOf(func(s *Style) {
		s.Width = Px(20)
		s.Height = Px(30)
		s.OverflowX, s.OverflowY = OverflowHidden, OverflowHidden
	}))
	// An inline-flex: its first baseline, here synthesized from the
	// bottom of its first item (no item is baseline-aligned; CSS Flexbox
	// 8.5).
	flex := box(styleOf(func(s *Style) { s.Display = DisplayFlex; s.AlignItems = AlignCenter }),
		box(styleOf(func(s *Style) { s.Width = Px(10); s.Height = Px(24) })), text("HH"))
	row := &rowNode{testNode: testNode{style: DefaultStyle(), children: []*testNode{block, clipped, flex}}}
	var e Engine
	wrap := &wrapper{style: styleOf(func(s *Style) { s.Width = Px(50) }), kid: row}
	e.Compute(wrap, DefiniteSpace(200), DefiniteSpace(200))

	if !row.sizes[0].HasBaseline || row.sizes[0].Baseline != 2+18 {
		t.Errorf("inline-block: %+v, want the last line's baseline 20", row.sizes[0])
	}
	if row.sizes[0].Width != 40+4+6 {
		t.Errorf("inline-block margin box %g wide, want 50 (fit-content 40 + padding + margins)", row.sizes[0].Width)
	}
	if row.sizes[1].HasBaseline {
		t.Errorf("overflow-hidden inline-block has a baseline: %+v", row.sizes[1])
	}
	if !row.sizes[2].HasBaseline || row.sizes[2].Baseline != 24 {
		t.Errorf("inline-flex: %+v, want its first baseline 24", row.sizes[2])
	}
	// Placement: the baselines line up at max(20, 30, 24) = 30.
	wantRect(t, "block", block, [4]float32{3, 10, 44, 24})
	wantRect(t, "clipped", clipped, [4]float32{50, 0, 20, 30})
	wantRect(t, "flex", flex, [4]float32{70, 6, 30, 24})
	if l := row.data.Layout(); l.Size.H != 34 || !l.HasBaseline || l.FirstBaseline != 30 {
		t.Errorf("row %+v, want 34 tall with its baseline at 30", l)
	}

	// A change inside an atom lays the container out again.
	calls := row.calls
	block.children[0].measure = lastLines(text("HH")).measure
	e.MarkDirty(block.children[0])
	e.Compute(wrap, DefiniteSpace(200), DefiniteSpace(200))
	if row.calls == calls {
		t.Error("the inline container was not laid out again")
	}
	if got := row.sizes[0].Width; got != 20+4+6 {
		t.Errorf("after the change the inline-block is %g wide, want 30", got)
	}
}

// wrapper is a block with one child of any Node type.
type wrapper struct {
	style Style
	kid   Node
	data  Data
}

func (w *wrapper) LayoutStyle() *Style    { return &w.style }
func (w *wrapper) LayoutChildCount() int  { return 1 }
func (w *wrapper) LayoutChild(i int) Node { return w.kid }
func (w *wrapper) LayoutData() *Data      { return &w.data }

// TestInlineSizedBaseline checks that a box whose width and height are set
// has its baseline when its line is only measured too: an h-9 field alone in
// a div made it 6.5 px higher than the field.
func TestInlineSizedBaseline(t *testing.T) {
	leaf := text("HH")
	leaf.style.Width, leaf.style.Height = Px(40), Px(30)
	block := box(styleOf(func(s *Style) { s.Width, s.Height = Px(40), Px(30) }), text("HH"))
	for name, n := range map[string]*testNode{"leaf": leaf, "block": block} {
		row := &rowNode{testNode: testNode{style: DefaultStyle(), children: []*testNode{n}}}
		var e Engine
		e.measureChildSizeBoth(nil, row, optSize{}, optSize{}, availSize{DefiniteSpace(100), MaxContentConstraint}, inherentSize)
		if s := row.sizes[0]; !s.HasBaseline || s.Baseline != 8 {
			t.Errorf("%s: %+v, want the baseline 8", name, s)
		}
	}
}

// TestInlineCompressible checks what a compressible box in text contributes
// to the width of the text (css-sizing-3 section 5.2.2), as Chromium.
func TestInlineCompressible(t *testing.T) {
	for _, c := range []struct {
		name     string
		set      func(*Style)
		min, max float32
	}{
		{"a field", func(s *Style) { s.Field = true }, 200, 200},
		{"w-full field", func(s *Style) { s.Field, s.Width = true, Percent(1) }, 0, 200},
		{"w-full field, min-w-10", func(s *Style) { s.Field, s.Width, s.MinWidth = true, Percent(1), Px(40) }, 40, 200},
		{"max-w-full field", func(s *Style) { s.Field, s.MaxWidth = true, Percent(1) }, 200, 200},
		{"w-full box", func(s *Style) { s.Width = Percent(1) }, 200, 200},
		{"max-w-full image", func(s *Style) { s.Replaced, s.MaxWidth = true, Percent(1) }, 0, 200},
		{"max-w-full h-10 image", func(s *Style) {
			s.Replaced, s.MaxWidth, s.Height = true, Percent(1), Px(40)
		}, 0, 80},
	} {
		n := &testNode{style: styleOf(c.set), measure: naturalMeasure(200, 100)}
		row := &rowNode{testNode: testNode{style: DefaultStyle(), children: []*testNode{n}}}
		var e Engine
		for _, q := range []struct {
			space AvailableSpace
			want  float32
		}{{MinContentConstraint, c.min}, {MaxContentConstraint, c.max}} {
			if w := e.measureChildSize(nil, row, optSize{}, optSize{}, availSize{q.space, MaxContentConstraint}, inherentSize, horizontal); w != q.want {
				t.Errorf("%s: %g wide under %v, want %g", c.name, w, q.space.Kind, q.want)
			}
		}
	}
}

// TestInlinePercentHeight: the height of the text counts percentages of its
// boxes against the width of its lines, wider than its content or not.
func TestInlinePercentHeight(t *testing.T) {
	for _, c := range []struct {
		name string
		row  func(*Style) // the inline container
		out  func(*Style) // its parent
		h    float32
	}{
		{"block", func(*Style) {}, func(*Style) {}, 30},
		{"width", func(s *Style) { s.Width = Px(100) }, func(*Style) {}, 20},
		{"fit-content", func(s *Style) { s.Width = FitContent }, func(*Style) {}, 12},
		{"min width", func(s *Style) { s.Width, s.MinWidth = FitContent, Px(150) }, func(*Style) {}, 25},
		{"min width in a column", func(s *Style) { s.MinWidth = Px(150) }, func(s *Style) {
			s.Display, s.FlexDirection, s.AlignItems = DisplayFlex, Column, AlignFlexStart
		}, 25},
	} {
		n := text("HH")
		n.style.Padding.Top = Percent(0.1)
		row := &rowNode{testNode: testNode{style: styleOf(c.row), children: []*testNode{n}}}
		w := &wrapper{style: styleOf(func(s *Style) { s.Width = Px(200); c.out(s) }), kid: row}
		new(Engine).Compute(w, DefiniteSpace(200), DefiniteSpace(200))
		if h := row.data.Layout().Size.H; h != c.h {
			t.Errorf("%s: %g high, want %g", c.name, h, c.h)
		}
	}
}

// TestInlineMargins: an atomic inline whose content wraps fills its line
// with its margins, once (CSS 2.1 section 10.3.9), whatever its display, as
// in Chromium.
func TestInlineMargins(t *testing.T) {
	const words = "HH" + zwsp + "HHH" + zwsp + "HH" + zwsp + "HHHH" + zwsp + "HH" + zwsp + "HHH"
	for _, c := range []struct {
		name string
		set  func(*Style)
		x, w float32
	}{
		{"positive", func(s *Style) { s.Margin.Left, s.Margin.Right = Px(7), Px(9) }, 7, 84},
		{"negative", func(s *Style) { s.Margin.Left, s.Margin.Right = Px(-5), Px(-6) }, -5, 111},
		{"max width", func(s *Style) { s.Margin.Left, s.Margin.Right, s.MaxWidth = Px(7), Px(9), Px(65) }, 7, 65},
		{"percent", func(s *Style) { s.Margin.Left = Percent(0.1) }, 10, 90},
	} {
		for _, d := range []Display{DisplayBlock, DisplayFlex, DisplayGrid} {
			leaf := text(words)
			c.set(&leaf.style)
			leaf.style.Display = d
			outer := box(styleOf(func(s *Style) { s.Display = d; c.set(s) }), text(words))
			for name, n := range map[string]*testNode{"text": leaf, "box": outer} {
				row := &rowNode{testNode: testNode{style: DefaultStyle(), children: []*testNode{n}}}
				var e Engine
				e.Compute(&wrapper{style: styleOf(func(s *Style) { s.Width = Px(100) }), kid: row}, DefiniteSpace(200), DefiniteSpace(200))
				if r := rectOf(n); r[0] != c.x || r[2] != c.w {
					t.Errorf("%s margins, %s, display %d: at %g, %g wide; want %g, %g", c.name, name, d, r[0], r[2], c.x, c.w)
				}
			}
		}
	}
}

// An absolutely positioned box in a child of an inline container that is its
// containing block.
func TestInlineEscapedAbsolute(t *testing.T) {
	for _, c := range []struct {
		name string
		set  func(*Style)
		x, y float32
	}{
		{"relative", func(s *Style) { s.Position = PositionRelative }, 2 + 80, 2 + 40},
		{"transform", func(s *Style) { s.ContainingBlock = true }, 2 + 80, 2 + 40},
		{"rtl", func(s *Style) { s.Position, s.Direction = PositionRelative, RTL }, 2 + 80, 2 + 40},
		{"static", func(*Style) {}, 150, 100}, // the root's
	} {
		abs := box(styleOf(func(s *Style) {
			s.Position, s.Width, s.Height = PositionAbsolute, Px(10), Px(10)
			s.Inset = Edges{Left: Percent(0.5), Top: Percent(0.5), Right: Auto, Bottom: Auto}
		}))
		atom := box(styleOf(func(s *Style) { s.Width, s.Height = Px(40), Px(20) }), abs)
		row := &rowNode{testNode: testNode{children: []*testNode{atom}, style: styleOf(func(s *Style) {
			s.Width, s.Height, s.Border = Px(164), Px(84), EdgesAll(Px(2))
			s.Padding = EdgesAll(Px(5))
			c.set(s)
		})}}
		var e Engine
		e.Compute(&wrapper{style: styleOf(func(s *Style) { s.Width, s.Height = Px(300), Px(200) }), kid: row}, DefiniteSpace(300), DefiniteSpace(200))
		a, r := rectOf(atom), rectOf(abs)
		if x, y := a[0]+r[0], a[1]+r[1]; x != c.x || y != c.y || r[2] != 10 || r[3] != 10 {
			t.Errorf("%s: the box is at %g, %g, %g x %g; want %g, %g, 10 x 10", c.name, x, y, r[2], r[3], c.x, c.y)
		}
	}
}
