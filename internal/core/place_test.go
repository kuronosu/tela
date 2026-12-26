package core

import (
	"math/rand/v2"
	"testing"

	"github.com/kuronosu/tela/internal/gfx"
)

// TestPartialPlaceWork: a frame that builds, restyles or lays out places
// the boxes whose place can have changed (place.go, ADR-280): a new label
// of one row of a 600-row list in a scroll container places that row's
// boxes and the boxes on the way to them, not the list; a label that
// wraps to a second line moves the rows below, which are placed again.
// core's tests check every partial place against a full one
// (TELA_CHECK_LAYOUT).
func TestPartialPlaceWork(t *testing.T) {
	setters := make([]func(string), 600)
	tr := newTestTree(t, 600, 800, div(Class("h-screen overflow-y-auto"), bigList(len(setters), setters)), nil)
	tr.Frame()
	work := func(f func()) Stats {
		s0 := tr.Stats()
		f()
		tr.Frame()
		s1 := tr.Stats()
		return Stats{LaidOut: s1.LaidOut - s0.LaidOut, Remapped: s1.Remapped - s0.Remapped, Placed: s1.Placed - s0.Placed}
	}
	// A new label of one line: the row's paragraph, checked up to its
	// row (layout.Engine.MarkContent), not the 600 rows.
	w := work(func() { setters[300]("Item number 301") })
	if w.Placed == 0 || w.Placed > 12 {
		t.Errorf("a new label placed %d boxes, want the row's and the way to it (at most 12, of 2,400)", w.Placed)
	}
	if w.LaidOut > 30 {
		t.Errorf("a new label laid out %d boxes, want its paragraph's and row's requests", w.LaidOut)
	}
	// Two lines: the row grows, the rows below it (4 boxes each) move.
	w = work(func() {
		setters[300]("A label long enough to wrap to a second line in its row, and a bit more than that")
	})
	if w.Placed < 299*4 {
		t.Errorf("a taller row placed %d boxes, want the rows below it too (about %d)", w.Placed, 300*4)
	}
	if w.LaidOut > 40 {
		t.Errorf("a taller row laid out %d boxes, want its ancestors, not the other rows", w.LaidOut)
	}
	// Another row: its boxes and the way to it again.
	w = work(func() { setters[10]("Item number 11") })
	if w.Placed == 0 || w.Placed > 12 {
		t.Errorf("placed %d boxes, want at most 12", w.Placed)
	}
}

// TestPartialPlaceLists: a sticky box or a floating element that comes,
// leaves or changes its order places its own boxes and the way to them, not
// the page beside it, and the lists of both follow (checkPlace).
func TestPartialPlaceLists(t *testing.T) {
	const rows = 600
	place := &FloatOptions{Place: func(FloatInput) FloatResult { return FloatResult{} }}
	part := func(key, cls string, items ...Child) Node {
		return div(append([]Child{Key(key), Class(cls), Text(key)}, items...)...)
	}
	parts := []Node{
		div(),
		div(part("a", "sticky top-0")),
		div(part("a", ""), part("b", "sticky top-0")),
		div(part("b", "sticky top-0"), part("a", "sticky top-0")),
		div(part("a", "sticky top-0"), part("b", "sticky top-0", part("c", "absolute", Floating(*place)))),
		div(part("c", "absolute", Floating(*place)), part("b", "sticky top-0")),
		div(part("c", "absolute"), part("b", "sticky top-0")),
		div(part("b", "hidden sticky top-0")),
		div(part("b", "sticky top-0")),
	}
	var set func(int)
	tr := newTestTree(t, 600, 800, div(Class("flex h-screen flex-col"),
		Component(func() Node {
			var i int
			i, set = UseStateSet(0)
			return div(Class("h-20"), parts[i])
		}),
		div(Class("flex-1 overflow-y-auto"), bigList(rows, make([]func(string), rows)))), nil)
	tr.Frame()
	for _, i := range []int{1, 2, 3, 4, 3, 5, 6, 4, 7, 8, 7, 1, 0, 5, 0} {
		s0 := tr.Stats()
		set(i)
		tr.Frame()
		if n := tr.Stats().Placed - s0.Placed; n == 0 || n > 20 {
			t.Errorf("part %d placed %d boxes, want those of the part and the way to them", i, n)
		}
	}
}

// TestPartialPlaceListsRandom changes which boxes of a random tree are
// sticky, floating, hidden and there, and their order: checkPlace compares
// the lists of every place with those of a full one.
func TestPartialPlaceListsRandom(t *testing.T) {
	rng := rand.New(rand.NewPCG(1, 14))
	place := FloatOptions{Place: func(FloatInput) FloatResult { return FloatResult{} }}
	type node struct {
		id   int
		cls  string
		flt  bool
		kids []*node
	}
	all := []*node{}
	var grow func(depth, kids int) *node
	grow = func(depth, kids int) *node {
		n := &node{id: len(all)}
		all = append(all, n)
		if depth > 0 {
			for range kids {
				n.kids = append(n.kids, grow(depth-1, 1+rng.IntN(3)))
			}
		}
		return n
	}
	root := grow(3, 150) // runs of its children too (aggChunks)
	var view func(n *node) Node
	view = func(n *node) Node {
		items := []Child{Key(n.id), Class("h-3 " + n.cls)}
		if n.flt {
			items = append(items, Floating(place))
		}
		for _, k := range n.kids {
			items = append(items, view(k))
		}
		return div(items...)
	}
	var set func(int)
	tr := newTestTree(t, 400, 300, div(Class("h-screen overflow-y-auto"), Component(func() Node {
		_, set = UseStateSet(0)
		return view(root)
	})), nil)
	tr.Frame()
	steps := 300
	if testing.Short() {
		steps = 60
	}
	most := 0
	for step := range steps {
		for range 1 + rng.IntN(3) {
			n := all[1+rng.IntN(len(all)-1)]
			switch rng.IntN(5) {
			case 0, 1:
				n.cls = []string{"", "sticky top-0", "sticky top-0 hidden", "hidden", "relative", "sticky top-4 overflow-auto"}[rng.IntN(6)]
			case 2:
				n.flt = !n.flt
			case 3:
				rng.Shuffle(len(n.kids), func(i, j int) { n.kids[i], n.kids[j] = n.kids[j], n.kids[i] })
			case 4:
				// The children of one go to another, or some of the root's
				// change places.
				if m := all[1+rng.IntN(len(all)-1)]; len(m.kids) == 0 && len(n.kids) > 0 && len(n.kids[0].kids) == 0 && m.id < n.id {
					m.kids, n.kids = n.kids, nil
				} else {
					i, j := rng.IntN(len(root.kids)), rng.IntN(len(root.kids))
					root.kids[i], root.kids[j] = root.kids[j], root.kids[i]
				}
			}
		}
		set(step + 1)
		tr.Frame()
		most = max(most, len(tr.stickies)+len(tr.flt.boxes))
	}
	if most < 10 {
		t.Errorf("at most %d sticky and floating boxes at a time: the test checks little", most)
	}
}

// likeFresh shows the parts in turn, forward and back, in the place that
// around gives to a component that alone is built, and compares every frame
// with that of a tree that starts with the part: what the changes left out
// (core's tests compare the partial places and recordings with full ones,
// which reuse what the boxes and their paragraphs keep).
func likeFresh(t *testing.T, around func(part Node) Node, parts ...Node) {
	t.Helper()
	var set func(int)
	tree := func(start int) *Tree {
		tr := newTestTree(t, 400, 300, around(Component(func() Node {
			var i int
			i, set = UseStateSet(start)
			return parts[i]
		})), nil)
		tr.Frame()
		return tr
	}
	want := make([]*gfx.DisplayList, len(parts))
	for i := range parts {
		want[i] = tree(i).lastDL
	}
	tr := tree(0)
	for step := range 2*len(parts) - 1 {
		i := step
		if i >= len(parts) {
			i = 2*len(parts) - 2 - step
		}
		set(i)
		tr.Frame()
		got := tr.lastDL
		for k := range max(got.Len(), want[i].Len()) {
			if k >= min(got.Len(), want[i].Len()) || !gfx.Equal(got.At(k), want[i].At(k)) || got.BoundsAt(k) != want[i].BoundsAt(k) {
				t.Errorf("step %d, part %d: command %d is not that of a new tree:\n%swant:\n%s", step, i, k, got, want[i])
				break
			}
		}
	}
}

// TestInlineElementChangesLevel: an inline element whose content starts
// holding a block is laid out as a block, and in its paragraph again when it
// holds none, in the frame that changes the content alone.
func TestInlineElementChangesLevel(t *testing.T) {
	for _, cls := range []string{"", "sticky top-0", "relative"} {
		likeFresh(t, func(part Node) Node {
			return div(Text("a "), span(Class(cls), Text("b "), part), Text(" c"))
		}, Text("text"), div(Class("h-10 bg-red-500")), span(Text("in")), span(div(Class("h-10 bg-red-500"))))
		likeFresh(t, func(part Node) Node {
			return div(Text("a "), span(Class(cls), div(Class("contents"), span(part))))
		}, Text("text"), div(Class("h-10 bg-red-500")))
	}
}

// TestFlexContainerTakesInlineBoxes: a block that becomes a flex container
// takes the inline boxes of its lines as items; the anonymous box of its text
// kept them too.
func TestFlexContainerTakesInlineBoxes(t *testing.T) {
	view := func(cls string) Node {
		return div(Class(cls), Text("text"), button(Class("relative bg-red-500 p-2"), Text("b")), div(Class("h-2 w-2 bg-blue-500")), Text("more"))
	}
	likeFresh(t, func(part Node) Node { return part }, view(""), view("flex gap-1"), view("grid"))
}

// TestPlaceReadsPositionedInlines: what a place reads of the positioned
// inline elements of a paragraph is that of the frame, also where it needs
// not their ink: when they start and stop being positioned with the same
// text, are gone, are in a scroll container or in a box that is not visible.
func TestPlaceReadsPositionedInlines(t *testing.T) {
	text := func(outer, cls string) Node {
		return div(Class(outer), Text("one "), span(Class("bg-red-500 "+cls), Text("two")), Text(" three"))
	}
	for _, outer := range []string{"", "h-5 overflow-auto", "invisible"} {
		likeFresh(t, func(part Node) Node { return part },
			text(outer, "visible"), text(outer, "visible relative left-4"), text(outer, "visible relative left-2 top-10"),
			div(Class(outer), Text("one two three")))
	}
}

// TestInlineInsetFollowsTheHeight: an inset in percent of an inline element
// follows the height of its containing block, whether the paragraph's own
// layout changes or not.
func TestInlineInsetFollowsTheHeight(t *testing.T) {
	inset := span(Class("relative top-1/2 bg-red-500"), Text("two"))
	in := func(cls string, kid Node) Node { return div(Class(cls), kid) }
	mixed := div(Class("h-full"), Text("one "), inset, div(Class("h-2")))
	likeFresh(t, func(part Node) Node { return part }, in("h-20", mixed), in("h-40", mixed), in("h-60", mixed))
	// The same height, definite or not.
	item := div(Text("one "), inset)
	likeFresh(t, func(part Node) Node { return part }, in("flex h-6 items-start", item), in("flex h-6 items-stretch", item))
}

// TestTextFollowsTheBaselineOfABox: the text beside an inline-block moves
// with the baseline of its content, though no box on the line changes.
func TestTextFollowsTheBaselineOfABox(t *testing.T) {
	part := func(cls string) Node { return div(Class(cls), Text("x")) }
	likeFresh(t, func(part Node) Node {
		return div(Text("aa "), div(Class("inline-block h-20 w-10 shadow-[0_0_0_200px_#f00]"), div(Text("y")), part), Text(" bb"))
	}, part(""), part("pt-6"), part("pt-4"))
}

// TestInkOfInlineElements: the ink of a paragraph follows what its inline
// elements paint and where, so that it is not culled where it shows.
func TestInkOfInlineElements(t *testing.T) {
	part := func(cls string) Node { return span(Class(cls), Text("two")) }
	likeFresh(t, func(part Node) Node {
		return div(div(Class("h-[700px]")), div(Text("one "), part))
	}, part(""), part("relative -top-[400px]"), part("shadow-[0_0_0_400px_#f00]"))
	// Text that a negative margin pulls into the window from its right.
	for _, class := range []string{"-mr-[4800px]", "inline-block w-0 -mr-[4800px]"} {
		tr := newTestTree(t, 400, 300, div(Class("h-40 overflow-x-hidden overflow-y-auto"),
			div(Class("ml-[5000px] h-60 w-[100px] whitespace-nowrap"), span(Class(class)), Text("text"))), nil)
		dl, _ := tr.Frame()
		painted := false
		for _, c := range dl.All() {
			_, glyphs := c.(gfx.DrawGlyphRun)
			painted = painted || glyphs
		}
		if !painted {
			t.Errorf("%s: the text is not painted", class)
		}
	}
}
