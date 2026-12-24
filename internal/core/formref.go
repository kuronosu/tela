package core

// What kit.UseForm needs to know of the controls of a form, which are
// components: a component has no element of its own for an h.Ref.

// RefComponent attaches r to the component that is being built, for the
// functions of this package that take a scope (FocusFirst, ContainsFocus,
// Inside, FirstOf). For package kit, in every build of the component.
func RefComponent(r ElementRef) { r.r.el = currentElement("RefComponent") }

// Inside reports whether the element of r is the one of scope or in its
// subtree, where the content of its Portals is too.
func Inside(r, scope ElementRef) bool {
	el, in := r.element(), scope.element()
	return el != nil && in != nil && isInside(el, in)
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

// DevWarning returns what warns once per key in dev mode, in the window of the
// component that is being built. The func is for the UI thread.
func DevWarning() func(key string, msg func() string) {
	t := currentElement("DevWarning").tree
	return t.warnOnce
}
