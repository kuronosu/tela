package core

import (
	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/semantics"
	"github.com/kuronosu/tela/internal/style"
)

// Where the nodes are, for the accessibility bridges (ADR-417). In the tree of
// a window whose bridge is active (semState.access) the bounds of a node, and
// the matrix of its text, are measured from the content of the scroll container
// that moves it (Node.Scroller), whose own node has where that is
// (Node.Origin): a scroll changes the node of the container alone (semScrolled).
// In any other tree they are window coordinates, and a scroll moves every node
// below the container.
//
// The scroller of a box is the first scroll container on its containing-block
// chain that has a node (semScrolls): the one that semOrigin subtracts the
// offset of. The transforms between the two apply whole; from the container
// outward they only turn and scale the box, as what they move is the origin of
// the content. So nothing in the bounds follows the offset, not even the last
// bit of a float.
//
// The exceptions are in semState.loose: an element without a box whose children
// are in several contents, and a box inside a paint-phase scale or rotation
// (which does not hold its positioned descendants) that scrolls away from it.
// They are placed again when anything scrolls.

// semScrolls reports whether the nodes of what bx contains are measured from
// its content: it scrolls and the bridges get its node.
func (t *Tree) semScrolls(bx *Box) bool {
	if !t.sem.access || bx.scr == nil {
		return false
	}
	return bx == t.rootBox || bx.el != nil && bx.cs != nil && bx.cs.Visibility == style.VisibilityVisible
}

// semScroller returns the scroll container whose content bx moves with, nil for
// none: its bounds are in window coordinates.
func (t *Tree) semScroller(bx *Box) *Box {
	if !t.sem.access {
		return nil
	}
	for {
		cb := containingBlock(bx)
		if cb == nil || fixedToWindow(bx, cb) {
			return nil
		}
		if t.semScrolls(cb) {
			return cb
		}
		bx = cb
	}
}

// semTextScroller is semScroller for the text of paragraph box p, which may
// scroll it itself; nil for a text that is in none.
func (t *Tree) semTextScroller(p *Box) *Box {
	if p == nil || t.semScrolls(p) {
		return p
	}
	return t.semScroller(p)
}

// semScrollerID returns the ID of the node of scroll container s, 0 for nil.
func (t *Tree) semScrollerID(s *Box) semantics.NodeID {
	if s == nil {
		return 0
	}
	return t.semID(t.semScrollerEl(s))
}

// semScrollerEl returns the element of scroll container s, the root's for the
// window's.
func (t *Tree) semScrollerEl(s *Box) *Element {
	if s == t.rootBox {
		return t.root
	}
	return s.el
}

// semScrollerOf returns the scroll container that n is measured from.
func (t *Tree) semScrollerOf(n *semantics.Node) *Box {
	el := t.sem.byID[n.Scroller]
	switch {
	case el == nil:
		return nil
	case el == t.root:
		return t.rootBox
	}
	return el.box
}

// semContentOrigin returns where the content of scroll container s starts, with
// the transforms applied, measured as what up contains (nil: in the window).
func (t *Tree) semContentOrigin(s, up *Box) gfx.Point {
	return t.transformMatrixIn(s, up, t.semOriginIn(s, up).Sub(s.scr.soff)).Apply(gfx.Point{})
}

// semOriginAt sets the Origin of n, the node of scroll container s.
func (t *Tree) semOriginAt(s *Box, n *semantics.Node) {
	n.Origin = gfx.Point{}
	if t.semScrolls(s) {
		n.Origin = t.semContentOrigin(s, t.semScroller(s))
	}
}

// semLoose reports whether the bounds of something in bx, measured from the
// content of s, follow the offset of another container (see the top of the
// file).
func (t *Tree) semLoose(bx, s *Box) bool {
	for b := bx; b != nil && b != s && b != t.rootBox; b = b.parent {
		if cs := paintStyle(b); cs != nil && !cs.Transform.IsIdentity() &&
			(cs.Transform.Rotate != 0 || cs.Transform.ScaleX != 1 || cs.Transform.ScaleY != 1 || cs.Transform.SkewX != 0 || cs.Transform.SkewY != 0) &&
			t.semScroller(b) != s {
			return true
		}
	}
	return false
}

// semNote records whether the node of el is to be placed again when anything
// scrolls.
func (t *Tree) semNote(el *Element, loose bool) {
	s := &t.sem
	switch {
	case !s.access || s.checking:
	case loose:
		if s.loose == nil {
			s.loose = map[*Element]struct{}{}
		}
		s.loose[el] = struct{}{}
	default:
		delete(s.loose, el)
	}
}

// semScrolled notes that the content of bx moved by a scroll.
func (t *Tree) semScrolled(bx *Box) {
	if t.sem.root == nil {
		return
	}
	if !t.semScrolls(bx) {
		t.semGeomBox(bx)
		return
	}
	t.semMark(t.semScrollerEl(bx), semPlace)
	for el := range t.sem.loose {
		t.semMark(el, semPlace)
	}
}

// semPlaceAlone returns the node of el, marked semPlace, with the bounds and the
// offsets of now; its descendants keep theirs.
func (t *Tree) semPlaceAlone(el *Element) *semantics.Node {
	es := &el.sem
	es.flags = 0
	if es.node == nil {
		return nil
	}
	n := *es.node
	t.semGeometry(el, &n, es.in)
	return t.semKeepPlace(el, &n, true)
}

// semKeepPlace returns the node to put in the tree for n, el's with new
// geometry: el's old one when nothing in it changed. same reports that they have
// the same children.
func (t *Tree) semKeepPlace(el *Element, n *semantics.Node, same bool) *semantics.Node {
	es := &el.sem
	old := es.node
	if same && n.Bounds == old.Bounds && n.Scroll == old.Scroll && n.Scroller == old.Scroller && n.Origin == old.Origin &&
		n.Layout.Equal(old.Layout) {
		return old
	}
	c := *n // in the heap, only now
	es.node, es.gen = &c, t.sem.gen
	return &c
}

// semGeometry gives n, a copy of the node of el with its children placed, the
// geometry of now. inh is what el inherits.
func (t *Tree) semGeometry(el *Element, n *semantics.Node, inh semInherit) {
	shown := !n.Has(semantics.StateHidden)
	if el.kind == elemText {
		if shown {
			t.semTextGeometry(el, n, inh)
		}
		return
	}
	bx := el.box
	if n.Has(semantics.StateScrollable) {
		n.Scroll = bx.scr.access()
	}
	if shown && bx.fld != nil && fieldTextRole(n.Role) {
		if n.Layout = t.semFieldLayout(bx.fld); n.Layout != nil {
			n.Style = &t.semText(inh.txt, bx, true).style
		} else {
			n.Style = nil
		}
	}
	if shown || n.Decorative {
		t.semBounds(el, n, inh.none || bx.cs.Display == style.DisplayNone, inh.transformed || !paintStyle(bx).Transform.IsIdentity())
	}
}

// semTextGeometry sets the bounds and the layout of n, the node of text element
// el, which is not hidden.
func (t *Tree) semTextGeometry(el *Element, n *semantics.Node, inh semInherit) {
	s := t.semTextScroller(el.paraBox)
	n.Bounds, n.Scroller = t.textBounds(el, s, inh.transformed), t.semScrollerID(s)
	n.Style = nil
	if n.Layout = t.semTextLayout(el, s); n.Layout != nil {
		n.Style = &inh.txt.style
	}
	t.semNote(el, inh.transformed && el.paraBox != nil && t.semLoose(el.paraBox, s))
}

// semUnion adds r, measured from the content of s, to the bounds of n, the node
// of an element without a box of its own: they are measured from where the first
// part is. It reports whether they follow a scroll offset.
func (t *Tree) semUnion(n *semantics.Node, r gfx.Rect, s *Box) (loose bool) {
	if r.Empty() {
		return false
	}
	if n.Bounds.Empty() {
		n.Bounds, n.Scroller = r, t.semScrollerID(s)
		return false
	}
	if to := t.semScrollerOf(n); to != s {
		var d gfx.Point
		if s != nil {
			d = t.semContentOrigin(s, nil)
		}
		if to != nil {
			d = d.Sub(t.semContentOrigin(to, nil))
		}
		r, loose = r.Translate(d.X, d.Y), true
	}
	n.Bounds = n.Bounds.Union(r)
	return loose
}

// placedSemantics returns the tree of root, made for the bridges, in window
// coordinates, as the other consumers of semantics have it.
func placedSemantics(root *semantics.Node) *semantics.Node {
	at := map[semantics.NodeID]gfx.Point{} // of the nodes whose content starts elsewhere than the window
	var place func(n *semantics.Node) *semantics.Node
	place = func(n *semantics.Node) *semantics.Node {
		c := *n
		d := at[n.Scroller]
		if o := d.Add(n.Origin); o != (gfx.Point{}) {
			at[n.ID] = o
		}
		c.Bounds = n.Bounds.Translate(d.X, d.Y)
		c.Layout = n.Layout.Moved(platform.Point{X: d.X, Y: d.Y})
		c.Scroller, c.Origin = 0, gfx.Point{}
		c.Children = make([]*semantics.Node, 0, len(n.Children))
		for _, k := range n.Children {
			c.Children = append(c.Children, place(k))
		}
		return &c
	}
	return place(root)
}
