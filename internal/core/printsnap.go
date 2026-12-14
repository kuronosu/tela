package core

// Printing what a window shows (ADR-330): Snapshot turns the live elements
// under an element into nodes that Paginate mounts in a tree of its own.
//
// The printed tree cannot share the window's Elements (each owns its Box,
// laid out for the window) and must not run the window's components again:
// their hooks would start from their initial state, or, seeded with the
// live state, run their effects a second time. So it takes what the
// components rendered, as a browser prints the DOM and not the scripts
// that made it: every primitive with the props of its last build and the
// live elements under it, every text with its current text (a TextFn's
// last value), and no components, whose results the element tree already
// holds. Nothing of the window is written: no component builds, no hook
// runs, no effect starts, no ref is attached, no Value is subscribed to
// (a printed tree's reads of another tree's Values are not tracked).
//
// What is not a prop of a primitive is left behind or turned into props:
//
//   - a text field shows its current value (an uncontrolled one's too) as
//     a controlled value; its BindValue is dropped;
//   - handlers, refs, AutoFocus, focus scopes, drag and window-region
//     props, overlays' handlers and layout animations are dropped: a page
//     is not interactive;
//   - a VirtualList keeps the items it built, laid out one after another;
//   - floating elements (popovers, menus and tooltips placed by
//     aria.UseFloating), which read their anchors in the window, are left
//     out, with what they hold, and so are child windows;
//   - a texture prints empty (a second tree showing it would resize it);
//   - state that lives in the boxes is not carried: scroll offsets,
//     hover and focus states, running transitions (the printed tree shows
//     their end).
//
// A canvas draws again with its function in the printed tree.

// Snapshot returns the element r is attached to and everything under it
// as it shows now, as nodes without components (see the comment at the
// top of this file): the root of a tree laid out on pages from the state
// of a window. It reads the live tree and changes nothing in it; call it
// on the UI thread of the window's app. nil when r is not attached to a
// mounted element.
func Snapshot(r ElementRef) Node {
	el := r.element()
	if el == nil {
		return nil
	}
	return snapNode(el, el.tree).public()
}

// snapNode returns the node of live element el of tree t as it shows now;
// the zero node for what is left out.
func snapNode(el *Element, t *Tree) node {
	if el.tree != t || !el.mounted {
		return node{} // a child window's tree, or what is going
	}
	switch el.kind {
	case elemText:
		return node{&desc{kind: nodeText, text: el.text, key: el.key, keyed: el.keyed}}
	case elemComponent:
		kids := snapKids(el, t)
		if len(kids) == 0 {
			return node{}
		}
		return node{&desc{kind: nodeFragment, children: kids}}
	}
	src := el.node.d
	if src == nil || src.float != nil || src.chrome {
		return node{}
	}
	d := *src
	d.children = snapKids(el, t)
	d.events, d.evMask = nil, 0
	d.ref, d.refSite, d.autoFocus, d.scope = nil, nil, false, nil
	d.draggable, d.winRegion, d.winResize = false, regionNone, resizeSpec{}
	d.virt, d.overlay, d.menuKeys, d.menuAccess = nil, nil, nil, nil
	d.animLayout, d.layoutID = false, ""
	if m := d.media; m != nil && m.tex != nil {
		mc := *m
		mc.tex = nil
		d.media = &mc
	}
	if f := el.box.fld; f != nil && d.fp != nil {
		fp := *d.fp
		fp.value, fp.hasValue, fp.bind = f.ed.RawValue(), true, nil
		fp.set = fp.set&^(fpDefault|fpBind) | fpValue
		d.fp = &fp
	}
	return node{&d}
}

// snapKids returns the nodes of the children of el that show.
func snapKids(el *Element, t *Tree) []node {
	var out []node
	for _, c := range el.children {
		if n := snapNode(c, t); n.d != nil {
			out = append(out, n)
		}
	}
	return out
}
