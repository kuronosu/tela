package core

import (
	"slices"

	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/style"
)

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
// What is not a prop of a primitive is left behind or turned into props,
// as Chromium prints the live page where it applies:
//
//   - a text field shows its current value (an uncontrolled one's too) as
//     a controlled value; its BindValue is dropped;
//   - a scroll container keeps its scroll offset (snapProps.scroll), which
//     Paginate gives it after the first layout, clamped to what it can
//     scroll on paper: it prints what it shows, as Chromium prints an
//     overflow box at its offset. A VirtualList keeps the items it built,
//     laid out one after another, and its offset shows the same items;
//   - the ancestors of the element are display: contents elements with
//     their kind, classes, style props, aria states, direction and
//     language (snapProps.inherit): the text styles and the other
//     inherited properties they pass down reach it, from classes evaluated
//     on paper (print: and the page's breakpoints). Their color scheme
//     (Scheme) is not carried: the paper's is, as their backgrounds are
//     not printed;
//   - a floating element (a popover, menu or tooltip placed by
//     aria.UseFloating) is placed where it shows, relative to the printed
//     element: from the ref of the printed root, at the distance it has
//     from that element in the window, with the size limits it has there.
//     As Chromium prints positioned boxes, a fixed one (in a Portal, as
//     aria's are) is on every page at that place of the page, and an
//     absolute one moves with the document;
//   - a texture shows its current frame, its pixels copied as the CPU
//     renderer reads them (a frame it cannot read is transparent); none
//     before its first frame;
//   - handlers, refs, AutoFocus, focus scopes, drag and window-region
//     props, overlays' handlers and layout animations are dropped: a page
//     is not interactive; child windows are left out;
//   - state that lives in the boxes and is not shown on paper is not
//     carried: hover and focus states, running transitions (the printed
//     tree shows their end).
//
// A canvas draws again with its function in the printed tree.

// snapProps is what a node of a Snapshot carries of its live element that
// is not a prop of it; nil for every other node.
type snapProps struct {
	// scroll is a scroll container's offset (scroller.pos), and scrolled
	// reports one: Paginate gives it to the container (snapScroll).
	scroll   gfx.Point
	scrolled bool
	// inherit marks an ancestor of the printed element: a display:
	// contents element that only passes down its inherited properties
	// (inheritOnly).
	inherit bool
}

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
	t := el.tree
	s := &snapper{t: t, root: el, origin: t.elemBounds(el)}
	n := s.node(el)
	if n.d == nil {
		return nil // the fallback title bar
	}
	if s.anchor.r != nil {
		n.d.ref = s.anchor.r // the floating elements are placed from it
	}
	for a := el.styleParent(); a != nil && a != t.root; a = a.styleParent() {
		n = inheritFrom(a, n)
	}
	return n.public()
}

// snapper makes the nodes of a Snapshot of root, an element of tree t.
type snapper struct {
	t    *Tree
	root *Element
	// origin is the root's border box in the window, as painted; anchor is
	// the ref of the printed root, which the floating elements are placed
	// from (zero until one needs it).
	origin gfx.Rect
	anchor ElementRef
}

// node returns the node of live element el as it shows now; the zero node
// for what is left out.
func (s *snapper) node(el *Element) node {
	if el.tree != s.t || !el.mounted {
		return node{} // a child window's tree, or what is going
	}
	switch el.kind {
	case elemText:
		return node{&desc{kind: nodeText, text: el.text, key: el.key, keyed: el.keyed}}
	case elemComponent:
		kids := s.kids(el)
		if len(kids) == 0 {
			return node{}
		}
		return node{&desc{kind: nodeFragment, children: kids}}
	}
	src := el.node.d
	if src == nil || src.chrome {
		return node{}
	}
	d := *src
	d.children = s.kids(el)
	d.events, d.evMask = nil, 0
	d.ref, d.refSite, d.autoFocus, d.scope = nil, nil, false, nil
	d.draggable, d.winRegion, d.winResize = false, regionNone, resizeSpec{}
	d.virt, d.overlay, d.menuKeys, d.menuAccess = nil, nil, nil, nil
	d.animLayout, d.layoutID = false, ""
	d.float, d.snap = nil, nil
	if src.float != nil && el != s.root {
		d.float = s.float(el)
	}
	if m := d.media; m != nil && m.tex != nil {
		mc := *m
		mc.tex = nil
		d.media = &mc
		d.img = frozenFrame(el.box.img)
	}
	bx := el.box
	if f := bx.fld; f != nil && d.fp != nil {
		fp := *d.fp
		fp.value, fp.hasValue, fp.bind = f.ed.RawValue(), true, nil
		fp.set = fp.set&^(fpDefault|fpBind) | fpValue
		d.fp = &fp
	}
	if sc := bx.scr; sc != nil && sc.pos != (gfx.Point{}) {
		d.snap = &snapProps{scroll: snapOffset(el, sc), scrolled: true}
	}
	return node{&d}
}

// kids returns the nodes of the children of el that show.
func (s *snapper) kids(el *Element) []node {
	var out []node
	for _, c := range el.children {
		if n := s.node(c); n.d != nil {
			out = append(out, n)
		}
	}
	return out
}

// float returns the options that place floating element el where it shows
// in the window, relative to the printed root (see the comment at the top
// of this file): nil for one never placed, which shows where it is laid
// out.
func (s *snapper) float(el *Element) *FloatOptions {
	fl := el.box.flt
	if fl == nil || !fl.placed {
		return nil
	}
	if s.anchor.r == nil {
		s.anchor = NewElementRef()
	}
	dx, dy := fl.target.X-s.origin.X0, fl.target.Y-s.origin.Y0
	l := fl.limits
	res := FloatResult{MaxWidth: l.w, MaxHeight: l.h, HasMaxWidth: l.hw, HasMaxHeight: l.hh}
	return &FloatOptions{Anchor: s.anchor, Place: func(in FloatInput) FloatResult {
		r := res
		r.X, r.Y = in.Anchor.X+dx, in.Anchor.Y+dy
		return r
	}}
}

// frozenFrame returns a copy of img, the frame a texture shows, read as
// the CPU renderer reads it; nil for none.
func frozenFrame(img *gfx.Image) *gfx.Image {
	if img == nil || img.Width() <= 0 || img.Height() <= 0 {
		return nil
	}
	opaque, known := img.KnownOpaque()
	return gfx.NewImageNoCopy(img.Width(), img.Height(), slices.Clone(img.Pix()), opaque && known)
}

// snapOffset returns the offset of scroll container el in a snapshot: its
// offset in the window, but for a VirtualList, whose built items follow
// one another in the snapshot, the offset that shows the same place of
// them.
func snapOffset(el *Element, sc *scroller) gfx.Point {
	pos := sc.pos
	if v := el.node.d.virt; v == nil || v.role != virtList {
		return pos
	}
	var content *Box
	for _, k := range el.box.kids {
		if m := k.virtMark(); m != nil && m.role == virtContent {
			content = k
			break
		}
	}
	if content == nil {
		return pos
	}
	// top is where the content starts in the scroll origin's coordinates
	// (the padding box), the same in the snapshot; c is the place of the
	// content at the top of the scrollport.
	top := content.ld.Layout().Location.Y - el.box.ld.Layout().Border.Top
	c := pos.Y - top
	if c <= 0 {
		return pos
	}
	acc := float32(0)
	for _, w := range content.kids {
		lw := w.ld.Layout()
		y0, h := lw.Location.Y, lw.Size.H
		if c < y0+h {
			pos.Y = top + acc + min(max(c-y0, 0), h)
			return pos
		}
		acc += h
	}
	pos.Y = top + acc
	return pos
}

// inheritFrom returns a node of ancestor a of the printed element around
// child: a display: contents element with what a passes down to it (see
// the comment at the top of this file).
func inheritFrom(a *Element, child node) node {
	src := a.node.d
	elem := src.elem
	switch elem {
	case style.KindLabel, style.KindForm:
		// Their kinds pass nothing down; a label or a form without its
		// controls would be checked as one.
		elem = style.KindDiv
	}
	return node{&desc{kind: nodeElement, elem: elem, classes: src.classes, props: src.props,
		aria: src.aria, disabled: src.disabled, inert: src.inert, href: src.href, dir: src.dir, lang: src.lang,
		children: []node{child}, snap: &snapProps{inherit: true}}}
}

// inheritOnly makes cs the style of an ancestor of a printed element
// (snapProps.inherit): display: contents, so that it has no box and only
// its inherited properties apply, whatever its display was (print:hidden
// included: the element was asked for).
func inheritOnly(cs *style.ComputedStyle) {
	cs.Display, cs.TableGroup = style.DisplayContents, style.TableGroupNone
	cs.OverflowX, cs.OverflowY = style.OverflowVisible, style.OverflowVisible
}

// snapScroll gives the scroll containers of a Snapshot the offsets they had
// in the window (snapProps.scroll), clamped to what they can scroll now;
// it reports whether one moved. Call it after a layout.
func (t *Tree) snapScroll() bool {
	moved := false
	var walk func(el *Element)
	walk = func(el *Element) {
		if el.kind == elemPrimitive {
			if sp := el.node.d.snap; sp != nil && sp.scrolled {
				if sc := el.box.scr; sc != nil {
					sc.stop()
					if p := sc.clamp(sp.scroll); p != sc.pos {
						sc.pos = p
						t.markPaint(sc.box)
						moved = true
					}
				}
			}
		}
		for _, c := range el.children {
			walk(c)
		}
	}
	if t.root != nil {
		walk(t.root)
	}
	return moved
}
