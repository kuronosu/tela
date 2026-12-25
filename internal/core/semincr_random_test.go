package core

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/semantics"
)

// Random changes of a random tree. TELA_CHECK_SEMANTICS (TestMain) compares
// the semantics tree and the update of the bridge with full builds after each
// one; the test itself checks that nothing writes in a tree given before.

// semRandNode is an element (or a text) of semRand's tree.
type semRandNode struct {
	id    int
	kind  string
	comp  int // 0 none, 1 a component that always builds, 2 one that skips
	build func(int)
	ref   ElementRef

	class, text, role, label, elID, forID, live string
	by, desc                                    *semRandNode
	hidden, disabled, checked, tab, click       bool
	pos                                         int32
	parent                                      *semRandNode
	kids                                        []*semRandNode
}

// semRand makes random changes of a tree.
type semRand struct {
	r     *rand.Rand
	next  int
	root  *semRandNode
	build func(int)
	calls int
}

var (
	semRandKinds = []string{"div", "div", "div", "span", "p", "button", "input", "label", "h2", "text", "text", "scroll", "list", "item", "item", "float"}
	semRandClass = []string{"", "", "", "p-1", "flex gap-1", "hidden", "invisible", "contents", "relative", "absolute top-1", "fixed top-2 left-2",
		"sticky top-0", "translate-x-2", "rotate-12 scale-90", "h-20 overflow-auto", "h-10", "inline"}
	semRandRoles = []string{"", "", "", "group", "status", "list", "listitem", "checkbox", "none", "region", "listbox", "option", "tree", "treeitem"}
	semRandIDs   = []string{"", "", "a", "b", "c"}
)

func (s *semRand) one(of []string) string { return of[s.r.IntN(len(of))] }

// all returns the nodes, parents first.
func (s *semRand) all() []*semRandNode {
	var out []*semRandNode
	var walk func(n *semRandNode)
	walk = func(n *semRandNode) {
		out = append(out, n)
		for _, k := range n.kids {
			walk(k)
		}
	}
	walk(s.root)
	return out
}

func (s *semRand) pick() *semRandNode { all := s.all(); return all[s.r.IntN(len(all))] }

// pickParent returns a node that may have children.
func (s *semRand) pickParent() *semRandNode {
	for {
		if n := s.pick(); n.kind != "text" && n.kind != "input" {
			return n
		}
	}
}

func (s *semRand) add(p *semRandNode) *semRandNode {
	s.next++
	n := &semRandNode{id: s.next, kind: s.one(semRandKinds), comp: max(s.r.IntN(5)-2, 0), ref: NewElementRef(), parent: p}
	n.text = fmt.Sprintf("text %d", n.id)
	for range 3 {
		s.change(n)
	}
	p.kids = slices.Insert(p.kids, s.r.IntN(len(p.kids)+1), n)
	return n
}

// change changes a prop of n.
func (s *semRand) change(n *semRandNode) {
	op := s.r.IntN(15)
	if s.r.IntN(2) == 0 { // what names controls
		switch n.kind {
		case "button", "input":
			op = 6
		case "label":
			op = 7
		}
	}
	switch op {
	case 0, 1:
		n.class = s.one(semRandClass)
	case 2, 3:
		n.text = fmt.Sprintf("text %d of %d", s.r.IntN(3), n.id)
	case 4:
		n.role = s.one(semRandRoles)
	case 5:
		n.label = s.one([]string{"", "name", "other name"})
	case 6:
		n.elID = s.one(semRandIDs)
	case 7:
		n.forID = s.one(semRandIDs)
	case 8:
		n.by, n.desc = nil, nil
		if s.root != nil && s.r.IntN(2) == 0 {
			n.by = s.pick()
		} else if s.root != nil {
			n.desc = s.pick()
		}
	case 9:
		n.hidden = s.r.IntN(4) == 0
	case 10:
		n.disabled = s.r.IntN(4) == 0
	case 11:
		n.checked, n.live = !n.checked, s.one([]string{"", "", "polite", "off"})
	case 12:
		n.tab, n.click = s.r.IntN(2) == 0, s.r.IntN(2) == 0
	case 13:
		n.pos = int32(s.r.IntN(3))
	case 14:
		n.ref = NewElementRef() // those that refer to n keep the old one until they are built
	}
}

// node renders n, in its component if it has one.
func (s *semRand) node(n *semRandNode) Node {
	switch n.comp {
	case 1:
		return WithKey(Component(func() Node {
			_, n.build = UseStateSet(0)
			return s.element(n)
		}), n.id)
	case 2:
		return WithKey(ComponentProps(s.skips, n), n.id)
	}
	return s.element(n)
}

func (s *semRand) skips(n *semRandNode) Node {
	_, n.build = UseStateSet(0)
	return s.element(n)
}

func (s *semRand) element(n *semRandNode) Node {
	if n.kind == "text" {
		return Text(n.text)
	}
	c := []Child{Key(n.id), AttachRef(n.ref), Class(n.class), AriaHidden(n.hidden), Disabled(n.disabled)}
	if n.role != "" {
		c = append(c, Role(n.role))
	}
	if n.role == "checkbox" {
		c = append(c, AriaChecked(n.checked))
	}
	if n.label != "" {
		c = append(c, AriaLabel(n.label))
	}
	if n.elID != "" {
		c = append(c, ID(n.elID))
	}
	if n.by != nil {
		c = append(c, AriaLabelledBy(n.by.ref))
	}
	if n.desc != nil {
		c = append(c, AriaDescribedBy(n.desc.ref))
	}
	if n.live != "" {
		c = append(c, AriaLive(n.live))
	}
	if n.pos > 0 {
		c = append(c, AriaPosInSet(int(n.pos)))
	}
	if n.tab {
		c = append(c, TabIndex(0))
	}
	if n.click {
		c = append(c, On("click", func(MouseEvent) {}))
	}
	for _, k := range n.kids {
		c = append(c, s.node(k))
	}
	switch n.kind {
	case "span":
		return span(c...)
	case "p":
		return p(c...)
	case "button":
		return button(c...)
	case "input":
		return input(append(c, Class("w-40"), Placeholder(n.text))...)
	case "label":
		if n.forID != "" {
			c = append(c, For(n.forID))
		}
		return label(c...)
	case "h2":
		return h2(c...)
	case "scroll":
		return div(append(c, Class("h-16 overflow-auto"), div(Class("h-40")))...)
	case "list":
		return div(append(c, Role("list"))...)
	case "item":
		return div(append(c, Role("listitem"))...)
	case "float":
		fo := FloatOptions{Anchor: s.root.ref, Place: below(4, &s.calls)}
		if n.parent != nil {
			fo.Anchor = n.parent.ref
		}
		return Portal(div(append(c, Floating(fo), Class("fixed w-20"))...))
	}
	return div(c...)
}

// apply builds what shows n again: its component or the nearest one around,
// or everything.
func (s *semRand) apply(n *semRandNode, all bool) {
	s.next++
	for ; n != nil && !all; n = n.parent {
		if n.comp != 0 && n.build != nil {
			n.build(s.next)
			return
		}
	}
	s.build(s.next)
}

// step makes a random change; it returns what it did.
func (s *semRand) step(tr *Tree) string {
	n := s.pick()
	switch s.r.IntN(12) {
	case 0:
		s.apply(nil, true)
		return "build all"
	case 1:
		s.apply(n, false)
		return fmt.Sprintf("build %d", n.id)
	case 2:
		p := s.pickParent()
		k := s.add(p)
		s.apply(p, false)
		return fmt.Sprintf("add %s %d to %d", k.kind, k.id, p.id)
	case 3:
		p := n.parent
		if p == nil || len(s.all()) < 25 {
			return "nothing"
		}
		p.kids = slices.DeleteFunc(p.kids, func(k *semRandNode) bool { return k == n })
		s.apply(p, false)
		return fmt.Sprintf("remove %d", n.id)
	case 4:
		s.r.Shuffle(len(n.kids), func(i, j int) { n.kids[i], n.kids[j] = n.kids[j], n.kids[i] })
		s.apply(n, false)
		return fmt.Sprintf("shuffle the children of %d", n.id)
	case 5, 6, 7:
		var scr []*scroller
		var walk func(el *Element)
		walk = func(el *Element) {
			if el.kind == elemPrimitive && el.box.scr.scrolls() {
				scr = append(scr, el.box.scr)
			}
			for _, c := range el.children {
				walk(c)
			}
		}
		walk(tr.root)
		if len(scr) == 0 {
			return "nothing"
		}
		x := scr[s.r.IntN(len(scr))]
		tr.setScroll(x, gfx.Point{Y: s.r.Float32() * x.max.Y})
		return fmt.Sprintf("scroll %d of %d", x.box.owner.semID, len(scr))
	case 8:
		if el := n.ref.r.el; el != nil && tr.focusable(el) {
			tr.focusElement(el)
			return fmt.Sprintf("focus %d", n.id)
		}
		return "nothing"
	}
	s.change(n)
	s.apply(n, s.r.IntN(4) == 0)
	return fmt.Sprintf("change %d", n.id)
}

// semCopy returns the nodes of a tree with a copy of each.
func semCopy(root *semantics.Node) map[*semantics.Node]semantics.Node {
	m := map[*semantics.Node]semantics.Node{}
	root.Walk(func(n *semantics.Node) bool {
		c := *n
		c.Children, c.LabelledBy = slices.Clone(n.Children), slices.Clone(n.LabelledBy)
		m[n] = c
		return true
	})
	return m
}

func TestSemanticsRandomChanges(t *testing.T) {
	seeds, steps := 40, 60
	if testing.Short() {
		seeds = 10
	}
	for seed := range seeds {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			s := &semRand{r: rand.New(rand.NewPCG(uint64(seed), 277))}
			s.root = &semRandNode{kind: "div", ref: NewElementRef()}
			for range 40 {
				s.add(s.pickParent())
			}
			var logs []string
			tr := newTestTree(t, 400, 300, Component(func() Node {
				_, s.build = UseStateSet(0)
				return div(Class("h-full overflow-auto"), s.element(s.root))
			}), &logs)
			tr.semAccess(seed%2 == 0)
			tr.Frame()
			a := &accessView{first: true}
			root := tr.accessSemantics()
			var at accessPlaces
			var done []string
			sync := func() {
				u, send := a.update(root)
				if !tr.sem.access || !send {
					return
				}
				at.apply(t, u)
				if d := at.diff(tr); d != "" {
					t.Fatalf("after %q: %s", done, d)
				}
			}
			sync()
			defer func() {
				if e := recover(); e != nil {
					t.Fatalf("after %q: %v", done, e)
				}
			}()
			for range steps {
				was := semCopy(root)
				for range 1 + s.r.IntN(2) {
					done = append(done, s.step(tr))
				}
				tr.Frame()
				root = tr.accessSemantics()
				sync()
				for n, c := range was {
					if !semNodeEqual(n, &c) {
						t.Fatalf("after %q: node %d of the tree before was written:\n%s\nbefore:\n%s", done, n.ID, semFields(n), semFields(&c))
					}
				}
			}
		})
	}
}
