package core

import (
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/semantics"
	"github.com/kuronosu/tela/internal/style"
)

// Incremental semantics (ADR-277, amending ADR-246's full rebuilds).
//
// # Marks
//
// Every input of an element's semantics node marks the element when it
// changes (semMark): its props (semSameProps), its children (the
// reconciliation, a Presence's exit), its text, its style (display,
// visibility; position and what makes it a containing block also move the
// subtree), its interaction states (disabled, invalid), inertness and the
// modal overlay's outside, its text field (value, selection, display),
// its scroll container's scrollability, and the Values its AriaLabelFn,
// AriaValueNowFn and AriaValueTextFn read. Geometry marks the whole
// subtree of a box whose bounds may have moved (semGeom): a layout result
// that changed (layout.ChangeObserver), a paint-phase transform or
// position, a scroll offset, a sticky or floating shift, a box's scroll
// space, a paragraph laid out again. The focus and the viewport are
// compared at the start of a build. A mark sets semKids on the ancestors
// (up to the tree's root), so that the build finds the marked elements
// from the root: an element with flags set has all its ancestors marked
// semKids, until the build visits it.
//
// # Build
//
// An element that is not marked, whose inherited state (semInherit) is
// the one of its last build, gives the node it gave then, with its whole
// subtree: the new tree shares it with the last one. Where only the geometry
// is marked (a scroll), the subtree gets copies of its nodes with the bounds of
// now (semShift): names and states do not follow them. The others are built
// again; a node built again that equals its old one (same values, same
// children) is replaced by the old one, so that an unchanged subtree keeps
// its pointer across trees and consumers (the OS accessibility bridges,
// access.go) compare subtrees by pointer. The ancestors of a marked
// element are built again too: a name computed from content, the bounds
// of an element without a box of its own and the set positions of a set
// container (semantics.NumberSet, run when a container is built, with
// copies of the shared nodes it renumbers) depend on the descendants.
//
// Names, descriptions and references that read elements outside the
// subtree (AriaLabelledBy, AriaDescribedBy, the labels of a field or a
// button, aria-controls and -activedescendant) make the element
// volatile: it records what it read (semDep), and when one of those was
// built again in the pass (or unmounted, or a ref moved), a second pass builds
// it again. A change of an ID, or of a Label's For, marks the elements that
// have the ID (semLabelled). A pass does not visit what has no style yet or is
// leaving: the text that an element takes from there is compared instead
// (semRenamed).
//
// # Check
//
// TELA_CHECK_SEMANTICS=1 (on in core's tests) builds a full tree after
// every Semantics call, with the set positions of FillSetPositions, and
// panics on the first node that differs from the incremental tree.

// envCheckSemantics turns on the check of incremental semantics trees.
const envCheckSemantics = "TELA_CHECK_SEMANTICS"

// checkSemantics reports TELA_CHECK_SEMANTICS=1 (read once; core's tests
// turn it on).
var checkSemantics = os.Getenv(envCheckSemantics) == "1"

// Semantics flags of an Element (semFlags).
const (
	semSelf uint8 = 1 << iota // its own node may have changed
	semKids                   // a descendant is marked
	semGeom                   // the bounds of its subtree may have changed
)

// semForce says which unmarked elements of a subtree a build does not leave
// as they are.
type semForce uint8

const (
	semUnforced semForce = iota
	semMoved             // all get new bounds
	semAll               // all are built again
)

// semElemState is the incremental semantics state of an Element.
type semElemState struct {
	// node is the node the element gave in its last build (nil for none:
	// an empty text), in the tree as last built; in is the inherited
	// state it was built with.
	node *semantics.Node
	in   semInherit
	// gen is the pass that made node (0: never built), seen the last pass
	// that built the element (even when it kept its old node).
	gen, seen uint64
	flags     uint8
}

// semDep is what a volatile element's semantics read outside its subtree:
// an element (built again, or unmounted: the element is built again too),
// or a ref and the element it was attached to.
type semDep struct {
	ref *elemRef
	el  *Element
}

// semMark marks el's semantics with flags f (see the top of the file).
// Nothing is marked before a tree is built: the first build is a full one.
func (t *Tree) semMark(el *Element, f uint8) {
	if el == nil || el.tree != t || t.sem.root == nil {
		return
	}
	t.sem.pending = true
	if el.sem.flags&f == f {
		return // its ancestors are marked already
	}
	el.sem.flags |= f
	for a := el.parent; a != nil && a.tree == t && a.sem.flags&semKids == 0; a = a.parent {
		a.sem.flags |= semKids
	}
}

// semGeomBox marks the semantics bounds of bx's subtree stale: the
// subtree of its owner (the root for a box without one).
func (t *Tree) semGeomBox(bx *Box) {
	if t.sem.root == nil {
		return
	}
	el := bx.owner
	if el == nil || bx == t.rootBox {
		el = t.root
	}
	if el.mounted {
		t.semMark(el, semGeom)
	}
}

// LayoutChanged implements layout.ChangeObserver: the box's bounds, and
// its subtree's, may have moved.
// Its place reads its layout (place.go).
func (b *Box) LayoutChanged() {
	b.tree.semGeomBox(b)
	b.tree.markPlace(b)
}

// semStyled notes the computed style cs that replaces old on bx (nil when
// it had none): the display, the visibility and the language are semantics, the
// position and what makes a box a containing block move its subtree.
func (t *Tree) semStyled(bx *Box, old, cs *style.ComputedStyle) {
	if t.sem.root == nil || bx.el == nil || old == cs {
		return
	}
	if old == nil || cs == nil || old.Display != cs.Display || old.Visibility != cs.Visibility || old.Text.Language != cs.Text.Language {
		t.semMark(bx.el, semSelf)
	}
	if old == nil || cs == nil || old.Position != cs.Position || containsByStyle(old) != containsByStyle(cs) || old.Transform != cs.Transform ||
		bx.inPara != nil && old.Inset != cs.Inset { // it moves on its line (offsetInlines)
		t.semGeomBox(bx)
	}
}

// semPainted notes the paint-phase style of bx after a place or a
// repaint, old being the one before: its transform and position move the
// bounds of its subtree.
func (t *Tree) semPainted(bx *Box, old *style.ComputedStyle) {
	cs := bx.pcs
	if t.sem.root == nil || old == cs {
		return
	}
	if old == nil || cs == nil || old.Transform != cs.Transform || old.Position != cs.Position {
		t.semGeomBox(bx)
	}
}

// semScrollable notes the extents or axes of scroll container s: its
// node's scrollable state and extents follow them (its offset marks the node
// with its content, painter.offset).
func (t *Tree) semScrollable(s *scroller) {
	var now semExtents
	if s.scrolls() {
		now = semExtents{s.userX, s.userY, s.rtl, s.max, s.client}
	}
	if now == s.semExt {
		return
	}
	s.semExt = now
	if el := s.box.el; el != nil {
		t.semMark(el, semSelf)
	}
}

// semExtents is what the semantics of a scroll container take from it but its
// offset; zero while it does not scroll.
type semExtents struct {
	userX, userY, rtl bool
	max               gfx.Point
	client            gfx.Size
}

// scrolls reports whether the user can scroll s (nil for no container) and
// its content overflows.
func (s *scroller) scrolls() bool {
	return s != nil && (s.userX && s.max.X > 0 || s.userY && s.max.Y > 0)
}

// access returns where s was scrolled to by the last paint.
func (s *scroller) access() platform.AccessScroll {
	a := platform.AccessScroll{ViewW: s.client.W, ViewH: s.client.H, ContentW: s.client.W, ContentH: s.client.H}
	if s.userX && s.max.X > 0 {
		x := s.soff.X
		if s.rtl {
			x += s.max.X // from the right edge of the content: to the left one
		}
		a.X, a.ContentW = min(max(x, 0), s.max.X), s.client.W+s.max.X
	}
	if s.userY && s.max.Y > 0 {
		a.Y, a.ContentH = min(max(s.soff.Y, 0), s.max.Y), s.client.H+s.max.Y
	}
	return a
}

// semSameProps reports whether a primitive with the props d instead of old has
// the same semantics, so that a component built again builds only the nodes of
// what changed in it. It compares the props that the build of a node reads and
// that mark nothing themselves; functions always count as changed, since what
// they capture is unknown.
func semSameProps(old, d *desc) bool {
	return old.evMask == d.evMask && old.href == d.href && old.hasTab == d.hasTab && old.disabled == d.disabled &&
		old.id == d.id && old.ref == d.ref && semSameVirt(old.virt, d.virt) && semSameForm(old.fp, d.fp) &&
		semSameAria(old.aria, d.aria)
}

func semSameVirt(a, b *virtNode) bool {
	return a == b || a != nil && b != nil && a.vl == b.vl && a.role == b.role
}

// semSameForm is semSameProps for the form props. A field's value marks its
// element (fieldChanged).
func semSameForm(a, b *formProps) bool {
	if a == b {
		return true
	}
	if a == nil {
		a = &noFormProps
	}
	if b == nil {
		b = &noFormProps
	}
	return a.typ == b.typ && a.hasType == b.hasType && a.placeholder == b.placeholder && a.readOnly == b.readOnly && a.forID == b.forID
}

// semSameAria is semSameProps for the ARIA props.
func semSameAria(a, b *ariaProps) bool {
	if a == b {
		return true
	}
	if a == nil || b == nil || a.hasSemFn() || b.hasSemFn() {
		return false
	}
	return a.role == b.role && a.label == b.label && a.hasLabel == b.hasLabel &&
		slices.Equal(a.labelledBy, b.labelledBy) && a.describedBy == b.describedBy && a.desc == b.desc &&
		a.hidden == b.hidden && a.hiddenSet == b.hiddenSet &&
		a.checked == b.checked && a.pressed == b.pressed && a.selected == b.selected && a.expanded == b.expanded &&
		a.disabled == b.disabled && a.required == b.required && a.readOnly == b.readOnly && a.busy == b.busy &&
		a.invalid == b.invalid && a.sort == b.sort && a.current == b.current && a.level == b.level &&
		a.rowCount == b.rowCount && a.rowIndex == b.rowIndex && a.colCount == b.colCount && a.colIndex == b.colIndex &&
		a.colSpan == b.colSpan && a.rowSpan == b.rowSpan &&
		a.rng == b.rng && a.valueText == b.valueText && a.hasText == b.hasText && a.alt == b.alt && a.hasAlt == b.hasAlt &&
		(a.x == b.x || a.x != nil && b.x != nil && *a.x == *b.x) && semSameWidget(a.w, b.w)
}

// semSameWidget is semSameAria for the widget props. The tree has whether an
// element takes a number, not the function that does (takesNumber).
func semSameWidget(a, b *ariaWidget) bool {
	return a == b || a != nil && b != nil &&
		a.hasPopup == b.hasPopup && a.controls == b.controls && a.activeDesc == b.activeDesc &&
		a.modal == b.modal && a.multi == b.multi && a.orientation == b.orientation && a.autoComplete == b.autoComplete &&
		(a.setNumber == nil) == (b.setNumber == nil) && a.errorMsg == b.errorMsg && a.selCan == b.selCan
}

// semLabelled notes that the elements with the ID id, or the Labels for it, are
// others: those that have it may be named by other labels (labelsOf).
func (t *Tree) semLabelled(id string) {
	if t.sem.root == nil || id == "" {
		return
	}
	for _, el := range t.ids[id] {
		if el.mounted {
			t.semMark(el, semSelf)
		}
	}
}

// semReordered marks the elements whose labels may be others because elements
// changed places: an ID names the first element that has it, and the labels of
// one name it in tree order.
func (t *Tree) semReordered() {
	for id, els := range t.ids {
		if len(els) > 1 || len(t.labels[id]) > 1 {
			t.semLabelled(id)
		}
	}
}

// semUnmount forgets the semantics of el, unmounted.
func (t *Tree) semUnmount(el *Element) {
	s := &t.sem
	if el.semID != 0 && s.byID[semantics.NodeID(el.semID)] == el {
		delete(s.byID, semantics.NodeID(el.semID))
	}
	if s.volatile != nil {
		delete(s.volatile, el)
	}
}

// semPending reports whether something changed since the tree was last
// built.
func (t *Tree) semPending() bool {
	s := &t.sem
	return s.root == nil || s.pending || s.focus != t.foc.el || s.viewport != t.viewport || s.rootEl != t.root
}

// buildSemantics builds the semantics tree: in full when none was built,
// else again from the marks. charged says the app's frame profile charges
// it (the accessibility bridge's), not a consumer's (instrument_prof.go).
func (t *Tree) buildSemantics(charged bool) {
	if ins := t.ins; ins != nil {
		ph := PhaseSemantics
		if !charged {
			ph = phaseNone
		}
		d := ins.prof.spanBegin(ph) // the frame profile (instrument_prof.go)
		defer ins.prof.spanEnd(d)
	}
	s := &t.sem
	if s.byID == nil {
		s.byID = make(map[semantics.NodeID]*Element)
	}
	clear(s.fns)
	s.told = false
	s.reuse = s.root != nil
	if s.reuse && s.focus != t.foc.el {
		if f := s.focus; f != nil && f.mounted {
			t.semMark(f, semSelf)
		}
		t.semMark(t.foc.el, semSelf)
	}
	if s.reuse && s.moved {
		t.semReordered()
	}
	first := s.gen + 1
	t.semPass()
	if s.reuse && len(s.volatile) > 0 {
		again := false
		for el, deps := range s.volatile {
			if !el.mounted {
				delete(s.volatile, el)
				continue
			}
			if el.sem.seen != first && (semDepsChanged(deps, first) || t.semRenamed(el, deps)) {
				t.semMark(el, semSelf)
				again = true
			}
		}
		if again {
			t.semPass() // no name goes through the labels of what labels it
		}
	}
	s.pending, s.moved = false, false
	s.focus, s.viewport, s.rootEl = t.foc.el, t.viewport, t.root
}

// semDepsChanged reports whether a volatile element's deps changed in the
// pass gen.
func semDepsChanged(deps []semDep, gen uint64) bool {
	for _, d := range deps {
		if d.ref != nil && d.ref.el != d.el {
			return true
		}
		if e := d.el; e != nil && (!e.mounted || e.sem.seen == gen) {
			return true
		}
	}
	return false
}

// semRenamed reports whether the name or the description of volatile element
// el changed through a dep that the passes do not visit, so that its marks
// wait: one without a style (inside a display: none element) or in a subtree
// that is leaving (Presence).
func (t *Tree) semRenamed(el *Element, deps []semDep) bool {
	n := el.sem.node
	if n == nil {
		return false
	}
	for _, d := range deps {
		if e := d.el; e == nil || e.kind != elemPrimitive || !e.inert && e.box.cs != nil {
			continue
		}
		role, _ := t.semRole(el)
		if n.Name != semantics.NormalizeWhiteSpace(t.accName(el, role, n.Has(semantics.StateHidden))) {
			return true
		}
		a := el.node.d.aria
		return a != nil && n.Description != t.semDescription(a)
	}
	return false
}

// semPass builds the tree once (see the top of the file).
func (t *Tree) semPass() {
	s := &t.sem
	s.gen++
	root := &semantics.Node{Kind: semantics.KindRoot}
	if t.root != nil && t.rootBox.cs != nil {
		root.ID = t.semID(t.root)
		root.Bounds = gfx.Rect{X1: t.viewport.W, Y1: t.viewport.H}
		root.Actions = semantics.ActionCopy
		semScroll(t.rootBox.scr, root)
		force := semUnforced
		if t.root.sem.flags&semGeom != 0 {
			force = semMoved
		}
		sticky := false
		root.Language = t.rootBox.cs.Text.Language
		txt := t.semText(&noSemText, t.rootBox, true)
		inh := semInherit{blockify: blockifies(t.rootBox.cs), invisible: t.rootBox.cs.Visibility != style.VisibilityVisible, txt: txt}
		s.portal = nil
		for _, c := range t.root.children {
			t.semElement(c, root, inh, force)
			sticky = sticky || c.sem.flags != 0
		}
		// The portals' content after the root's, as if appended to the
		// body (portal.go).
		for _, p := range t.portalsIn(t.root, nil) {
			s.portal = p
			t.semElement(p, root, semInherit{unfocusable: unfocusableIn(p), txt: txt}, force)
			sticky = sticky || p.sem.flags != 0
		}
		s.portal = nil
		if s.checking {
			semantics.FillSetPositions(root)
		} else {
			t.root.sem.flags = 0
			if sticky {
				t.root.sem.flags = semKids
			}
		}
	}
	if !s.checking {
		s.root = root
	}
	s.last = root
}

// unfocusableIn reports whether what is around portal p in the tree of
// elements, which its semantics do not inherit from, lets nothing in it take
// the focus (Tree.focusable).
func unfocusableIn(p *Element) bool {
	for a := p.styleParent(); a != nil; a = a.styleParent() {
		if cs := a.box.cs; cs == nil || cs.Display == style.DisplayNone || a.istate&style.StateDisabled != 0 {
			return true
		}
	}
	return false
}

// semReuse appends the node of el's last build to parent when el can
// keep it, or when only the bounds of its subtree may have changed one that has
// those of now (see the top of the file), and reports whether it did.
func (t *Tree) semReuse(el *Element, parent *semantics.Node, inh semInherit, force semForce) bool {
	s := &t.sem
	es := &el.sem
	if !s.reuse || s.checking || force == semAll || es.flags&^semGeom != 0 || es.gen == 0 {
		return false
	}
	if force == semMoved {
		in := es.in
		in.transformed = inh.transformed // of the bounds alone
		if in == inh {
			parent.Children = t.semShift(el, parent.Children, inh.transformed)
			return true
		}
	}
	if force != semUnforced || es.in != inh {
		return false
	}
	if es.node != nil {
		parent.Children = append(parent.Children, es.node)
	}
	return true
}

// semShift appends to kids the nodes of el (components: of their children)
// with the bounds of now: el and what is below it have no mark but of their
// geometry, and inherit what they did in the last build, except perhaps
// transformed (see semInherit).
func (t *Tree) semShift(el *Element, kids []*semantics.Node, transformed bool) []*semantics.Node {
	if el.exiting() || isPortal(el) && el != t.sem.portal {
		return kids // as semElement
	}
	es := &el.sem
	es.flags = 0
	if el.kind == elemComponent {
		for _, c := range el.children {
			kids = t.semShift(c, kids, transformed)
		}
		return kids
	}
	old := es.node
	es.in.transformed = transformed
	if old == nil {
		return kids // an empty text, or not styled yet
	}
	n := *old
	shown := !old.Has(semantics.StateHidden)
	same := false
	if el.kind == elemText {
		if shown {
			n.Bounds, n.Layout = t.textBounds(el, transformed), t.semTextLayout(el)
			if n.Layout != nil {
				n.Style = &es.in.txt.style
			}
		}
		same = true
	} else {
		bx := el.box
		transformed = transformed || !paintStyle(bx).Transform.IsIdentity()
		n.Children = nil
		if len(old.Children) > 0 {
			n.Children = make([]*semantics.Node, 0, len(old.Children))
		}
		for _, c := range el.children {
			n.Children = t.semShift(c, n.Children, transformed)
		}
		same = slices.Equal(n.Children, old.Children)
		if n.Has(semantics.StateScrollable) {
			n.Scroll = bx.scr.access()
		}
		if shown && bx.fld != nil && fieldTextRole(n.Role) {
			if n.Layout = t.semFieldLayout(bx.fld); n.Layout != nil {
				n.Style = &t.semText(es.in.txt, bx, true).style
			}
		}
		if shown || n.Decorative {
			n.Bounds = gfx.Rect{}
			t.semBounds(el, &n, es.in.none || bx.cs.Display == style.DisplayNone, transformed)
		}
	}
	if n.Layout == nil {
		n.Style = nil
	}
	if same && n.Bounds == old.Bounds && n.Scroll == old.Scroll && (n.Layout == nil) == (old.Layout == nil) && n.Layout.Equal(old.Layout) {
		return append(kids, old)
	}
	c := n // in the heap, only now
	es.node, es.gen = &c, t.sem.gen
	return append(kids, &c)
}

// semKeep records the node n built for el (nil for none), with inherited
// state inh, and returns the node to put in the tree: el's old node (old,
// made in pass oldGen) when n equals it. sticky reports that a child of el
// is still marked (it was not visited): el stays marked semKids.
func (t *Tree) semKeep(el *Element, old *semantics.Node, oldGen uint64, n *semantics.Node, inh semInherit, sticky bool) *semantics.Node {
	s := &t.sem
	if s.checking {
		return n
	}
	es := &el.sem
	es.in, es.seen = inh, s.gen
	es.flags = 0
	if sticky {
		es.flags = semKids
	}
	if old != nil && n != nil && old != n && semNodeEqual(old, n) {
		es.node, es.gen = old, oldGen
		return old
	}
	es.node, es.gen = n, s.gen
	return n
}

// semReplaceKids gives n, the node being built for el, the children of its last
// one, old, with only the marked ones built, in their place: a long list costs
// little more than a copy. el is not marked itself and what its children inherit,
// cinh, is as it was. ok is false when a marked child gives another number of
// nodes: all are then to be gone through. sticky is as in semKeep.
func (t *Tree) semReplaceKids(el *Element, old, n *semantics.Node, cinh semInherit) (sticky, ok bool) {
	kids, same := old.Children, true
	at := 0
	for _, c := range el.children {
		if c.sem.flags == 0 {
			continue
		}
		e := c
		for e.kind == elemComponent && e.sem.flags&semSelf == 0 && len(e.children) == 1 {
			e = e.children[0]
		}
		was := e.sem.node
		if e.kind == elemComponent || was == nil {
			return false, false
		}
		i := slices.Index(kids[at:], was)
		if i < 0 {
			return false, false // not in the tree, or in another place (a portal)
		}
		at += i
		var p semantics.Node
		t.semElement(c, &p, cinh, semUnforced)
		if len(p.Children) != 1 {
			return false, false
		}
		sticky = sticky || c.sem.flags != 0
		if k := p.Children[0]; k != was {
			if k.Role == was.Role && k.AriaPosInSet == was.AriaPosInSet && k.AriaSetSize == was.AriaSetSize && !k.Has(semantics.StateHidden) {
				// k is of this pass, as was is not. A hidden one has no number.
				k.PosInSet, k.SetSize = was.PosInSet, was.SetSize
			}
			same = same && semantics.SameItems(was, k)
			if &kids[0] == &old.Children[0] {
				kids = slices.Clone(kids)
			}
			kids[at] = k
		}
		at++
	}
	n.Children = kids
	if !same && !cinh.unnumbered {
		el.sem.node, el.sem.gen = n, t.sem.gen // as semPrimitive
		t.semNumber(n)
	}
	return sticky, true
}

// semWritable returns a node that may be modified in place of x, a node
// of the tree being built: x when this pass made it, else a copy that
// takes its place (semantics.NumberSet).
func (t *Tree) semWritable(x *semantics.Node) *semantics.Node {
	s := &t.sem
	el := s.byID[x.ID]
	if el == nil || el.sem.node != x {
		panic(fmt.Sprintf("core: semantics node %d is not its element's", x.ID))
	}
	if el.sem.gen == s.gen {
		return x
	}
	c := *x
	el.sem.node, el.sem.gen = &c, s.gen
	return &c
}

// semNumber numbers the items of n, the node of a set container being
// built (not hidden, no hidden ancestor).
func (t *Tree) semNumber(n *semantics.Node) {
	if t.sem.checking {
		return // the check numbers its tree with FillSetPositions
	}
	semantics.NumberSet(n, t.semWritable)
}

// semTrackVolatile records whether primitive el, just built, reads elements
// outside its subtree, and what.
func (t *Tree) semTrackVolatile(el *Element) {
	s := &t.sem
	if s.checking {
		return
	}
	var deps []semDep
	if a := el.node.d.aria; a != nil {
		for _, r := range a.labelledBy {
			deps = append(deps, semDep{ref: r, el: r.el})
		}
		if r := a.describedBy; r != nil {
			deps = append(deps, semDep{ref: r, el: r.el})
		}
		if w := a.w; w != nil {
			if r := w.controls; r != nil {
				deps = append(deps, semDep{ref: r, el: r.el})
			}
			if r := w.activeDesc; r != nil {
				deps = append(deps, semDep{ref: r, el: r.el})
			}
			if r := w.errorMsg; r != nil {
				deps = append(deps, semDep{ref: r, el: r.el})
			}
		}
	}
	if el.box.fld != nil || el.box.kind == style.KindButton {
		for _, l := range t.labelsOf(el) {
			deps = append(deps, semDep{el: l})
		}
		for a := el.styleParent(); a != nil; a = a.styleParent() { // out of a portal too
			if a.box.kind == style.KindLabel {
				deps = append(deps, semDep{el: a})
				break
			}
		}
	}
	if len(deps) == 0 {
		delete(s.volatile, el)
		return
	}
	if s.volatile == nil {
		s.volatile = make(map[*Element][]semDep)
	}
	s.volatile[el] = deps
}

// semNodeEqual reports whether a and b hold the same values and the same
// children (by pointer).
func semNodeEqual(a, b *semantics.Node) bool {
	if a.ID != b.ID || a.Kind != b.Kind || a.Role != b.Role || a.ExplicitRole != b.ExplicitRole ||
		a.Decorative != b.Decorative || a.Name != b.Name || a.Description != b.Description ||
		a.Value != b.Value || a.Range != b.Range || a.Text != b.Text || a.URL != b.URL ||
		a.Level != b.Level || a.PosInSet != b.PosInSet || a.SetSize != b.SetSize ||
		a.AriaPosInSet != b.AriaPosInSet || a.AriaSetSize != b.AriaSetSize ||
		a.RowCount != b.RowCount || a.RowIndex != b.RowIndex ||
		a.ColCount != b.ColCount || a.ColIndex != b.ColIndex || a.RowSpan != b.RowSpan || a.ColSpan != b.ColSpan ||
		a.Checked != b.Checked || a.Pressed != b.Pressed || a.Selected != b.Selected || a.Expanded != b.Expanded ||
		a.Invalid != b.Invalid || a.Sort != b.Sort || a.Current != b.Current ||
		a.States != b.States || a.Actions != b.Actions ||
		a.Live != b.Live || a.Atomic != b.Atomic || a.LiveRoot != b.LiveRoot ||
		a.KeyShortcuts != b.KeyShortcuts || a.AutomationID != b.AutomationID || a.Placeholder != b.Placeholder ||
		a.HasPopup != b.HasPopup || a.Modal != b.Modal || a.MultiSelectable != b.MultiSelectable ||
		a.Orientation != b.Orientation || a.AutoComplete != b.AutoComplete ||
		a.Controls != b.Controls || a.ActiveDescendant != b.ActiveDescendant ||
		a.DescribedBy != b.DescribedBy || a.ErrorMessage != b.ErrorMessage || !slices.Equal(a.LabelledBy, b.LabelledBy) ||
		a.Language != b.Language || a.Inline != b.Inline || a.Key != b.Key || a.Scroll != b.Scroll || a.Bounds != b.Bounds || len(a.Children) != len(b.Children) {
		return false
	}
	if (a.Selection == nil) != (b.Selection == nil) || a.Selection != nil && *a.Selection != *b.Selection {
		return false
	}
	for i, c := range a.Children {
		if c != b.Children[i] {
			return false
		}
	}
	return (a.Style == b.Style || a.Style != nil && b.Style != nil && *a.Style == *b.Style) && a.Layout.Equal(b.Layout)
}

// checkSemanticsTree builds a full tree and panics where it differs from
// root, the incremental one (TELA_CHECK_SEMANTICS).
func (t *Tree) checkSemanticsTree(root *semantics.Node) {
	s := &t.sem
	saved := s.fns
	s.fns = nil
	s.checking = true
	func() {
		defer func() { s.checking = false }()
		t.semPass()
	}()
	s.fns = saved
	s.gen-- // the check's pass made no node of the tree
	full := s.last
	s.last = root
	if path, diff := semDiff(root, full, "root"); diff != "" {
		panic(fmt.Sprintf("core: TELA_CHECK_SEMANTICS: the incremental semantics tree differs from a full build at %s: %s\nincremental:\n%s\nfull:\n%s",
			path, diff, semDump(root), semDump(full)))
	}
}

// semDiff returns the path and a description of the first difference
// between a and b, or "".
func semDiff(a, b *semantics.Node, path string) (string, string) {
	ca, cb := *a, *b
	ca.Children, cb.Children = nil, nil
	if ca.Layout.Equal(cb.Layout) {
		ca.Layout, cb.Layout = nil, nil
	} else {
		return path, fmt.Sprintf("text at %+v, full %+v", ca.Layout.Lines(), cb.Layout.Lines())
	}
	sa, sb := semFields(&ca), semFields(&cb)
	if sa != sb {
		return path, fmt.Sprintf("incremental %s, full %s", sa, sb)
	}
	if len(a.Children) != len(b.Children) {
		return path, fmt.Sprintf("%d children, full %d", len(a.Children), len(b.Children))
	}
	for i := range a.Children {
		if p, d := semDiff(a.Children[i], b.Children[i], fmt.Sprintf("%s/%d(#%d)", path, i, b.Children[i].ID)); d != "" {
			return p, d
		}
	}
	return "", ""
}

// semFields prints the values of n (without its children).
func semFields(n *semantics.Node) string {
	sel := ""
	if n.Selection != nil {
		sel = fmt.Sprintf("%+v", *n.Selection)
	}
	if n.Style != nil {
		sel += fmt.Sprintf(" style=%+v", *n.Style)
	}
	c := *n
	c.Selection, c.Style = nil, nil
	return fmt.Sprintf("%+v sel=%s", c, sel)
}

// semDump prints the tree rooted at n, one node per line (the first 200).
func semDump(n *semantics.Node) string {
	var b strings.Builder
	lines := 0
	var walk func(n *semantics.Node, depth int)
	walk = func(n *semantics.Node, depth int) {
		if lines++; lines > 200 {
			if lines == 201 {
				b.WriteString("...\n")
			}
			return
		}
		fmt.Fprintf(&b, "%s#%d %v %s %q %q pos=%d/%d states=%b bounds=%v\n", strings.Repeat("  ", depth), n.ID, n.Kind, n.Role, n.Name, n.Text, n.PosInSet, n.SetSize, n.States, n.Bounds)
		for _, c := range n.Children {
			walk(c, depth+1)
		}
	}
	walk(n, 0)
	return b.String()
}
