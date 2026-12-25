package core

import (
	"fmt"
	"math"
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/semantics"
	"github.com/kuronosu/tela/internal/style"
)

// accessPlaces applies updates as a bridge does and compares where the nodes
// are with a tree built in full in window coordinates.
type accessPlaces struct{ tree *platform.AccessTree }

func (p *accessPlaces) apply(t *testing.T, u platform.AccessUpdate) {
	t.Helper()
	next, _, err := p.tree.Apply(&u)
	if err != nil {
		t.Fatal(err)
	}
	p.tree = next
}

// semWindowTree builds the semantics of tr in full in window coordinates,
// leaving what tr has.
func semWindowTree(tr *Tree) *semantics.Node {
	saved := tr.sem
	defer func() { tr.sem = saved }()
	tr.sem.access, tr.sem.checking, tr.sem.fns = false, true, nil
	tr.semPass()
	return tr.sem.last
}

// diff returns the first node that is not where the window has it, "" for none.
func (p *accessPlaces) diff(tr *Tree) string {
	const eps = 0.01
	near := func(a, b platform.Rect) bool {
		f := func(x, y float32) bool { return math.Abs(float64(x-y)) < eps }
		return f(a.X, b.X) && f(a.Y, b.Y) && f(a.W, b.W) && f(a.H, b.H)
	}
	out := ""
	semWindowTree(tr).Walk(func(n *semantics.Node) bool {
		id := platform.AccessID(n.ID)
		sent, ok := p.tree.Node(id)
		if !ok || out != "" {
			return out == ""
		}
		if got, want := p.tree.Bounds(id), accessRect(n.Bounds); !near(got, want) {
			out = fmt.Sprintf("node %d (%s %q) is at %v, want %v: bounds %v in %d", id, n.Role, n.Text, got, want, sent.Bounds, sent.Scroller)
			return false
		}
		if sent.Layout == nil {
			return true
		}
		el := tr.sem.byID[n.ID]
		var text *accessText
		if el.kind == elemText {
			off := int(el.paraOff)
			text = &accessText{g: el.paraBox.para.lay.Geometry(), off: off, end: off + len(el.text), m: tr.paraTextMatrix(el.paraBox), str: el.text}
		} else {
			lay := el.box.fld.layout()
			text = &accessText{g: lay.Geometry(), end: len(lay.Text()), m: tr.fieldTextMatrix(el.box.fld), str: lay.Text()}
		}
		a, b := p.tree.Layout(id).Lines(), platform.NewAccessTextLayout(text).Lines()
		if len(a) != len(b) {
			out = fmt.Sprintf("node %d has %d lines, want %d", id, len(a), len(b))
			return false
		}
		for i := range a {
			if !near(a[i].Rect, b[i].Rect) {
				out = fmt.Sprintf("line %d of node %d (%q) is at %v, want %v", i, id, n.Text, a[i].Rect, b[i].Rect)
			}
		}
		return out == ""
	})
	return out
}

// accessWindow is a tree with an active bridge.
type accessWindow struct {
	t  *testing.T
	tr *Tree
	a  *accessView
	at accessPlaces
}

func newAccessWindow(t *testing.T, w, h float32, root Node) *accessWindow {
	t.Helper()
	x := &accessWindow{t: t, tr: newTestTree(t, w, h, root, nil), a: &accessView{first: true}}
	x.tr.semAccess(true)
	x.sync()
	return x
}

// sync runs a frame, sends its update and checks where every node is. It returns
// the IDs that the update holds.
func (x *accessWindow) sync() []platform.AccessID {
	x.t.Helper()
	x.tr.Frame()
	u, send := x.a.update(x.tr.accessSemantics())
	if send {
		x.at.apply(x.t, u)
	}
	if d := x.at.diff(x.tr); d != "" {
		x.t.Error(d)
	}
	x.tr.Semantics().Walk(func(n *semantics.Node) bool { // tests and tools
		got, want := accessRect(n.Bounds), x.at.tree.Bounds(platform.AccessID(n.ID))
		if d := max(got.X-want.X, want.X-got.X, got.Y-want.Y, want.Y-got.Y); d > 0.01 {
			x.t.Errorf("node %d (%s %q) is at %v for the tools, want %v", n.ID, n.Role, n.Text, got, want)
		}
		return true
	})
	var ids []platform.AccessID
	for i := range u.Nodes {
		ids = append(ids, u.Nodes[i].ID)
	}
	return ids
}

// id returns the node of the element with key k.
func (x *accessWindow) id(k string) platform.AccessID {
	return platform.AccessID(keyed(x.tr, k).semID)
}

// scroll scrolls the container with key k, "" for the window's, and checks that
// the update holds the container and the elements with the keys more alone.
func (x *accessWindow) scroll(k string, to gfx.Point, more ...string) {
	x.t.Helper()
	s, want := x.tr.rootBox.scr, []platform.AccessID{x.at.tree.Root()}
	if k != "" {
		s, want = keyed(x.tr, k).box.scr, []platform.AccessID{x.id(k)}
	}
	for _, m := range more {
		want = append(want, x.id(m))
	}
	x.tr.setScroll(s, to)
	got := x.sync()
	if s.soff == (gfx.Point{}) != (to == gfx.Point{}) {
		x.t.Fatalf("%q did not scroll to %v: %v", k, to, s.soff)
	}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		x.t.Errorf("a scroll of %q to %v sent %v, want %v\n%s", k, to, got, want, x.at.tree)
	}
}

// TestAccessPlaces: a scroll sends the scroll container alone, and what moves on
// its own (sticky elements, those that mix contents); every node is where the
// window has it.
func TestAccessPlaces(t *testing.T) {
	rows := func(n int) Child {
		kids := make([]Child, n)
		for i := range kids {
			kids[i] = div(Key(i), Class("h-10"), Textf("Row %d", i))
		}
		return Fragment(kids...)
	}
	y := func(v float32) gfx.Point { return gfx.Point{Y: v} }
	calls := 0
	for _, c := range []struct {
		name string
		root Node
		do   func(x *accessWindow)
	}{
		{"list", div(div(Key("a"), Class("h-20 overflow-auto"), rows(500))), func(x *accessWindow) {
			x.scroll("a", y(120))
			x.scroll("a", y(19000))
			x.scroll("a", y(0))
		}},
		{"window", div(rows(40)), func(x *accessWindow) { x.scroll("", y(70)) }},
		{"nested", div(Class("p-3"), div(Key("a"), Class("h-40 p-1 border-2 overflow-auto"), rows(3), div(Key("b"), Class("m-2 h-20 overflow-auto"), rows(9)), rows(9))), func(x *accessWindow) {
			x.scroll("b", y(50))
			x.scroll("a", y(33))
			x.scroll("b", y(20))
		}},
		{"nested at the corner", div(Class("p-4"), div(Key("a"), Class("h-40 overflow-auto"), div(Key("b"), Class("h-20 overflow-auto"), rows(9)), rows(9))), func(x *accessWindow) {
			x.scroll("b", y(50))
			x.scroll("a", y(33))
		}},
		{"hidden overflow", div(div(Key("a"), Class("h-20 overflow-hidden"), rows(9))), func(x *accessWindow) { x.scroll("a", y(50)) }},
		{"sideways", div(div(Key("a"), Class("w-40 overflow-x-auto"), div(Class("w-[900px]"), Text("wide")))), func(x *accessWindow) { x.scroll("a", gfx.Point{X: 200}) }},
		{"right to left", div(Dir("rtl"), div(Key("a"), Class("w-40 overflow-x-auto"), div(Class("w-[900px]"), Text("wide")))), func(x *accessWindow) { x.scroll("a", gfx.Point{X: 200}) }},
		{"escaping", div(Class("relative"), rows(30), div(Key("a"), Class("h-40 overflow-auto"), rows(3),
			div(Class("fixed top-1 left-2"), Text("fixed")), div(Class("absolute top-3 left-4"), Text("absolute")), rows(9))), func(x *accessWindow) {
			x.scroll("a", y(50))
			x.scroll("", y(60))
			x.scroll("a", y(90))
		}},
		{"sticky", div(div(Key("a"), Class("h-40 overflow-auto"), rows(2), div(Key("s"), Class("sticky top-0"), Text("stuck")), rows(9))), func(x *accessWindow) {
			x.scroll("a", y(20)) // not stuck yet
			x.tr.setScroll(keyed(x.tr, "a").box.scr, y(150))
			if got := x.sync(); len(got) != 3 {
				x.t.Errorf("a scroll with a stuck element sent %v, want the container, the element and its text", got)
			}
		}},
		{"transforms", div(Class("rotate-6 scale-75"), rows(2), div(Key("a"), Class("h-40 rotate-12 skew-x-3 overflow-auto"), rows(2),
			div(Class("translate-x-2 scale-50"), Text("small"), div(Key("b"), Class("h-10 -rotate-45 overflow-auto"), rows(4))), rows(5))), func(x *accessWindow) {
			x.scroll("a", y(44))
			x.scroll("b", y(12))
			x.scroll("a", y(10))
		}},
		{"contents", div(div(Key("a"), Class("h-40 overflow-auto"), rows(2),
			div(Key("c"), Class("contents"), div(Text("in the list")), div(Class("fixed top-1"), Text("fixed"))),
			div(Class("contents"), Text("alone")), rows(9))), func(x *accessWindow) {
			x.scroll("a", y(44), "c")
			x.scroll("a", y(50), "c")
		}},
		{"inline", div(div(Key("a"), Class("relative h-20 overflow-auto"), p(Class("w-40"), Text("some words "), span(Class("px-1"), Text("in a span that wraps "), strong(Text("bold"))), Text(" and more"),
			span(Key("c"), Text("around "), span(Class("fixed top-1"), Text("fixed")))), rows(4))), func(x *accessWindow) {
			x.scroll("a", y(30), "c")
		}},
		{"text", div(p(Key("a"), Class("h-10 w-20 overflow-auto"), Text("a paragraph that scrolls its own text, "), strong(Text("bold too")))), func(x *accessWindow) {
			x.scroll("a", y(25))
		}},
		{"scaled on its way", div(Class("relative"), rows(2), div(Key("a"), Class("h-40 overflow-auto"), rows(2),
			div(Style(style.ScaleFn(func() (float32, float32) { return 0.5, 0.5 })), rows(1), div(Key("b"), Class("absolute top-2 left-2 h-10"), Text("escapes"))), rows(9))), func(x *accessWindow) {
			x.tr.setScroll(keyed(x.tr, "a").box.scr, y(30))
			if got := x.sync(); len(got) != 3 {
				x.t.Errorf("a scroll sent %v, want the container and what the scale moves", got)
			}
		}},
		{"portal", div(Class("h-[900px]"), div(Key("a"), Class("h-40 overflow-auto"), rows(2),
			Portal(div(Key("p"), Class("fixed w-20"), Floating(FloatOptions{Anchor: NewElementRef(), Place: below(4, &calls)}), Text("over"))), rows(9))), func(x *accessWindow) {
			x.scroll("a", y(30))
			x.scroll("", y(40))
		}},
		{"field", div(div(Key("a"), Class("h-40 overflow-auto"), textarea(Key("f"), Class("h-10 w-40"), DefaultValue("one\ntwo\nthree\nfour\nfive")), rows(9))), func(x *accessWindow) {
			x.scroll("a", y(20))
			x.scroll("f", y(15))
		}},
	} {
		t.Run(c.name, func(t *testing.T) { c.do(newAccessWindow(t, 400, 300, c.root)) })
	}
}

// TestAccessPlacesChange: the nodes follow their container when it comes, goes,
// hides or moves, and when they change to another.
func TestAccessPlacesChange(t *testing.T) {
	var set func(string)
	x := newAccessWindow(t, 400, 300, Component(func() Node {
		class, s := UseStateSet("h-20 overflow-auto")
		set = s
		return div(Class("pt-3"), div(Key("a"), Class(class), div(Class("h-5"), Text("shown")), div(Key("v"), Class("visible h-5"), Text("always")), div(Class("h-96"))))
	}))
	inside := func(want bool) {
		t.Helper()
		n, _ := x.at.tree.Node(x.id("v"))
		if got := n.Scroller == x.id("a"); got != want {
			t.Errorf("measured from its container: %v, want %v", got, want)
		}
	}
	x.scroll("a", gfx.Point{Y: 30})
	inside(true)
	for _, c := range []struct {
		class  string
		inside bool
	}{
		{"h-20 overflow-auto invisible", false}, // the bridges do not get the container
		{"h-20 overflow-auto", true},
		{"h-20", false},
		{"mt-4 h-20 overflow-hidden", true},
		{"mt-4 h-20 overflow-auto invisible", false},
	} {
		set(c.class)
		x.sync()
		inside(c.inside)
		if s := keyed(x.tr, "a").box.scr; s != nil {
			x.tr.setScroll(s, gfx.Point{Y: s.pos.Y + 20})
			x.sync()
		}
	}
	x.tr.SetViewport(gfx.Size{W: 200, H: 100})
	x.sync()
}

// TestAccessPlacesVirtual: a notch of a virtual list sends the items that come
// and go, not those that move.
func TestAccessPlacesVirtual(t *testing.T) {
	list := NewElementRef()
	x := newAccessWindow(t, 400, 300, div(Class("flex h-screen flex-col"), VirtualList(10000, func(int) float32 { return 40 }, func(i int) Node { return div(Class("h-10"), Textf("Row %d", i)) }, AttachRef(list), Class("flex-1"))))
	s := list.r.el.box.scr
	for range 8 {
		old := x.at.tree
		x.tr.setScroll(s, gfx.Point{Y: s.pos.Y + 60})
		for _, id := range x.sync() {
			n, _ := x.at.tree.Node(id)
			if was, ok := old.Node(id); ok && n.Role == "listitem" && was.Bounds == n.Bounds && was.PosInSet == n.PosInSet && slices.Equal(was.Children, n.Children) {
				t.Errorf("item %d was sent again: %+v", id, n)
			}
		}
	}
}

// TestAccessPlacesRandomChanges: in a window that random changes, scrolls and
// sizes go through, plain, from right to left and transformed, the nodes are
// where a tree built in full has them, those without a size too.
func TestAccessPlacesRandomChanges(t *testing.T) {
	for seed := range uint64(6) {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			s := &semRand{r: rand.New(rand.NewPCG(seed, 977))}
			s.root = &semRandNode{kind: "div", ref: NewElementRef()}
			for range 30 {
				s.add(s.pickParent())
			}
			around := []Prop{Class("p-2"), Dir("rtl"), Class("rotate-6 scale-75 p-2")}[seed%3]
			x := newAccessWindow(t, 300, 200, Component(func() Node {
				_, s.build = UseStateSet(0)
				return div(around, s.node(s.root))
			}))
			var done []string
			for range 100 {
				switch s.r.IntN(12) {
				case 0:
					size := gfx.Size{W: float32(150 + s.r.IntN(200)), H: float32(100 + s.r.IntN(200))}
					x.tr.SetViewport(size)
					done = append(done, fmt.Sprint("size ", size))
				case 1:
					if r := x.tr.rootBox.scr; r.scrolls() {
						x.tr.setScroll(r, gfx.Point{Y: s.r.Float32() * r.max.Y})
						done = append(done, "scroll the window")
					}
				default:
					done = append(done, s.step(x.tr))
				}
				x.sync()
				if t.Failed() {
					t.Fatalf("after %q", done)
				}
			}
		})
	}
}

// TestSemanticsWithABridge: the consumers of Semantics have window coordinates
// while the bridge is active too, in the same tree until something changes. An
// element without a size, at the start of the content, has a place as well.
func TestSemanticsWithABridge(t *testing.T) {
	x := newAccessWindow(t, 400, 300, div(div(Key("a"), Class("h-20 overflow-auto"), div(Class("w-0")), div(Class("h-96"), Text("text")))))
	x.scroll("a", gfx.Point{Y: 30})
	root := x.tr.Semantics()
	if x.tr.Semantics() != root {
		t.Error("another tree without a change")
	}
	n := 0
	root.Walk(func(k *semantics.Node) bool {
		n++
		id := platform.AccessID(k.ID)
		if accessRect(k.Bounds) != x.at.tree.Bounds(id) || !k.Layout.Equal(x.at.tree.Layout(id)) || k.Scroller != 0 || k.Origin != (gfx.Point{}) {
			t.Errorf("node %d is at %v, %v in the bridge", k.ID, k.Bounds, x.at.tree.Bounds(id))
		}
		return true
	})
	if n != x.at.tree.Len() {
		t.Errorf("%d nodes, %d in the bridge", n, x.at.tree.Len())
	}
	x.scroll("a", gfx.Point{Y: 50})
	if x.tr.Semantics() == root {
		t.Error("the same tree after a scroll")
	}
}
