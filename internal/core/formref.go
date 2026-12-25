package core

import (
	"sync"
	"sync/atomic"
)

// What kit.UseForm needs to know of the controls of a form, which are
// components: a component has no element of its own for an h.Ref.

// controlSlot is the slot of UseControlOf.
type controlSlot struct {
	ref  ElementRef // the component
	of   any
	tell func(control ElementRef, mounted bool)
}

func (s *controlSlot) unmount(*Tree) {
	if s.tell != nil {
		s.tell(s.ref, false)
	}
}

// UseControlOf tells what of names, nil for nothing, that the component that is
// being built is its control, and that it no longer is when it unmounts or a build
// names another. The ref is for the functions of this package that take a scope
// (FocusFirst, ContainsFocus, Inside, FirstOf). It is a hook, for package kit, and
// not an effect: a page without a program may have it.
func UseControlOf(of any, tell func(control ElementRef, mounted bool)) {
	el, i := nextSlot(hookElementRef)
	s, ok := existingSlot[*controlSlot](el, i, "UseControlOf")
	if !ok {
		s = &controlSlot{ref: ElementRef{&elemRef{el: el}}}
		el.hooks = append(el.hooks, s)
	}
	if of == s.of {
		return
	}
	s.unmount(el.tree)
	if s.of, s.tell = of, tell; tell != nil {
		tell(s.ref, true)
	}
}

// Turn is a lock for who runs functions of the app while they have it: a function
// that asks for the turn of its own goroutine is told so, and does not wait for
// ever.
type Turn struct {
	mu sync.Mutex
	g  atomic.Uint64 // the goroutine that has it, 0 for none
}

// Take waits for the turn. It returns false, at once, when the goroutine that
// calls has it already.
func (t *Turn) Take() bool {
	g := goid()
	if g != 0 && t.g.Load() == g {
		return false
	}
	t.mu.Lock()
	t.g.Store(g)
	return true
}

// Leave ends the turn that Take gave.
func (t *Turn) Leave() {
	t.g.Store(0)
	t.mu.Unlock()
}

// Inside reports whether the element of r is the one of scope or in its
// subtree, where the content of its Portals is too.
func Inside(r, scope ElementRef) bool {
	el, in := r.element(), scope.element()
	return el != nil && in != nil && isInside(el, in)
}

// Reaches reports whether the point (x, y) of the window is on the element of r,
// or on what is inside it, which may reach out of its box.
func Reaches(r ElementRef, x, y float32) bool {
	el := r.element()
	if el == nil {
		return false
	}
	hit := el.tree.HitTest(x, y)
	return hit != nil && isInside(hit, el)
}

// FieldOf returns the first text field inside the element of r, the zero ref for
// none: for a component whose Input may have an h.Ref of the app, the only one an
// element takes.
func FieldOf(r ElementRef) ElementRef {
	var find func(el *Element) *Element
	find = func(el *Element) *Element {
		if textField(el) != nil {
			return el
		}
		for _, c := range el.children {
			if f := find(c); f != nil {
				return f
			}
		}
		return nil
	}
	if el := r.element(); el != nil {
		if f := find(el); f != nil {
			return ElementRef{&elemRef{el: f}}
		}
	}
	return ElementRef{}
}

// FirstOf returns the index of the ref whose element comes first in the tree,
// -1 when none is mounted.
func FirstOf(refs []ElementRef) int {
	at := map[*Element]int{}
	var root *Element
	for i, r := range refs {
		if el := r.element(); el != nil {
			at[el] = i
			root = el.tree.root
		}
	}
	var walk func(el *Element) int
	walk = func(el *Element) int {
		if i, ok := at[el]; ok {
			return i
		}
		for _, c := range el.children {
			if i := walk(c); i >= 0 {
				return i
			}
		}
		return -1
	}
	if root == nil {
		return -1
	}
	return walk(root)
}

// AfterPress runs f now, or after the click when a pointer is pressed: what
// moves the boxes of the window between a press and its release takes the click
// away from what was pressed. scope is an element of the window.
func AfterPress(scope ElementRef, f func()) {
	if el := scope.element(); el != nil && el.tree.in.pressed() {
		el.tree.in.afterPress = append(el.tree.in.afterPress, f)
		return
	}
	f()
}

// Seen returns v for who follows only a part of it, whose changes by tells: while
// something is built, what Get returns, with a subscription to by and none to v;
// elsewhere, what Latest returns. Safe from any goroutine.
func Seen[T, U any](v *Value[T], by *Value[U]) T {
	if tk := v.el.tree.trk; tk.trackDepth.Load() > 0 {
		tk.recordRead(&by.valueCore)
		return *v.load("Get")
	}
	return v.Latest()
}

// DevWarning returns what warns once per key in dev mode, in the window of the
// component that is being built. The func is safe from any goroutine.
func DevWarning() func(key string, msg func() string) {
	t := currentElement("DevWarning").tree
	return t.warnOnce
}

// BuildingRoot reports whether the component being built is what its tree was
// mounted with, for what only a root can set (tela.Preview's Theme).
func BuildingRoot() bool {
	el := currentElement("BuildingRoot")
	return el.parent == el.tree.root
}
