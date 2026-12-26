package core

import (
	"fmt"
	"slices"

	"github.com/kuronosu/tela/internal/style"
)

// elemKind is the kind of an Element.
type elemKind uint8

const (
	elemPrimitive elemKind = iota + 1
	elemText
	elemComponent
)

// Element is the persistent instance of a Node in the tree (ARCHITECTURE
// section 6): it holds the hook state of a component, the text of a text
// node or the Box of a primitive, its identity among its siblings and its
// children. Elements live on the UI thread.
type Element struct {
	tree   *Tree
	parent *Element
	depth  int32
	kind   elemKind
	node   node // the node of the last build or update

	// Identity among the siblings (see childID).
	scope, sub int32
	key        any
	keyed      bool

	children []*Element

	// Components.
	comp    *compDesc
	hooks   []any        // hook slots, in call order (ADR-040)
	hookIdx int          // next slot during a build
	builds  int          // number of builds so far
	hookDev []hookRecord // dev mode: kind and call site of each slot
	fx      []*effectSlot
	// prov is the state of a Provider (a component without a function).
	prov *providerState
	// vobs holds the Values the last build read (value.go); on a text
	// element, those its TextFn read (textfn.go); on a primitive, those its
	// AriaLabelFn, AriaValueNowFn and AriaValueTextFn read (obsSem,
	// semantics.go).
	vobs *observer

	// Text. tfn is the function of a TextFn, whose Values vobs
	// observes; textStale reports that one changed (textfn.go).
	text      string
	tfn       func() string
	textStale bool
	// paraBox and paraOff locate a text in the paragraph that lays it
	// out (setSources), for its bounds in the semantics tree.
	paraBox *Box
	paraOff int32
	// semID is the semantics node ID (semantics.go), 0 until assigned.
	semID uint64
	// sem is its incremental semantics state (semincr.go).
	sem semElemState

	// Primitives.
	box *Box
	// istate is the interaction state of a primitive (input.go): hovered
	// (by hoverN pointers), active (pressed by activeN pointers),
	// disabled (its Disabled prop).
	istate          style.StateFlags
	hoverN, activeN int16
	// groupKids marks the ancestors of an element whose classes use
	// group-* variants, so that a state change of a group finds them
	// without walking unrelated subtrees (never cleared).
	groupKids bool
	// winKids marks the ancestors of an element with a custom title bar
	// prop (winregion.go), so that the hit regions are found without
	// walking unrelated subtrees (never cleared).
	winKids bool
	// fscope is the focus scope of a primitive with FocusScope (focus.go).
	fscope *focusScope
	// qref is the ref ActiveElement and RelatedTarget return for an
	// element with no ref of its own (refOf), made at the first query.
	qref *elemRef

	// Presence (presence.go): pchild is the state of a child of a
	// Presence (its UsePresence components, its exit); inert marks the
	// subtree of an exiting child (no hit testing, focus or semantics);
	// exitOn marks a primitive whose Exit classes apply.
	pchild        *presenceChild
	inert, exitOn bool
	// outside is where the element stands to the active modal overlay
	// (overlay.go): inside one of the subtrees left alive (outsideNo, also
	// without a modal), outside them (outsideYes: inert like inert), or an
	// ancestor of one (outsideAncestor: not hit nor focusable itself, its
	// descendants may be). Inert (HTML's inert, inherited) is set inside
	// an exiting Presence child and by the Inert prop.
	outside uint8

	mounted    bool
	needsBuild bool // a component whose state or context changed
	// dirtyKids marks the ancestors of a component marked needsBuild, so
	// that the build phase finds it from the root, in tree order, through
	// components that skip their build (React's childLanes). The marked
	// set is closed upwards: an Element marked has its parent marked.
	dirtyKids  bool
	needsStyle bool // a primitive whose style inputs changed
	needsBoxes bool // a primitive whose box structure or paragraph may have changed
	reused     bool // scratch flag of reconcile
	warnedKeys bool // dev mode: the missing-keys warning was given
	// autoStale: a primitive with Dir("auto") whose text below may have
	// changed since its direction was resolved (direction.go).
	autoStale bool
	boxFrame  uint64
}

// childID is the identity of a child among its siblings. Direct children
// of a primitive (or the result of a component) have scope -1 and their
// position as sub; the children of a fragment at position i have scope i
// and their position inside the fragment (nested fragments flattened).
// Keyed children are matched by scope and key, wherever they are.
type childID struct {
	scope, sub int32
	key        any
}

// keyPair is the key of a child of a keyed fragment: the fragment's key
// and the child's own key or position.
type keyPair struct{ outer, inner any }

func (el *Element) id() childID {
	if el.keyed {
		return childID{scope: el.scope, sub: -1, key: el.key}
	}
	return childID{scope: el.scope, sub: el.sub}
}

// flatEntry is a child node with its identity, after flattening fragments.
type flatEntry struct {
	n          node
	scope, sub int32
	key        any
	keyed      bool
	dynamic    bool       // comes from a Map or List
	site       *callStack // where that list was made (dev mode)
}

func (e *flatEntry) id() childID {
	if e.keyed {
		return childID{scope: e.scope, sub: -1, key: e.key}
	}
	return childID{scope: e.scope, sub: e.sub}
}

// sameType reports whether el can be updated with node n: same kind and,
// for primitives, the same element kind; for components, the same
// function, or the same dynamic type for struct components.
func (el *Element) sameType(n node) bool {
	d := n.d
	switch el.kind {
	case elemText:
		return d.kind == nodeText
	case elemPrimitive:
		return d.kind == nodeElement && d.elem == el.box.kind && d.portal == el.box.portal
	case elemComponent:
		return d.kind == nodeComponent && d.comp.typ == el.comp.typ && d.comp.rtype == el.comp.rtype && d.comp.ctx == el.comp.ctx
	}
	return false
}

// matches reports whether el is the Element for entry e: same identity
// and type.
func (el *Element) matches(e *flatEntry) bool {
	if el.keyed != e.keyed || el.scope != e.scope {
		return false
	}
	if el.keyed {
		if !safeEqual(el.key, e.key) {
			return false
		}
	} else if el.sub != e.sub {
		return false
	}
	return el.sameType(e.n)
}

// primitive returns the nearest primitive at or above el (the root at the
// latest).
func (el *Element) primitive() *Element {
	for p := el; p != nil; p = p.parent {
		if p.kind == elemPrimitive {
			return p
		}
	}
	return nil
}

// styleParent returns the nearest primitive ancestor of el: the element
// whose computed style el inherits from (display: contents elements
// included, as in CSS).
func (el *Element) styleParent() *Element {
	if el.parent == nil {
		return nil
	}
	return el.parent.primitive()
}

// component returns the nearest component ancestor of el below its
// style parent, if any: the component that produced it. Providers are
// skipped.
func (el *Element) component() *Element {
	for p := el.parent; p != nil && p.kind != elemPrimitive; p = p.parent {
		if p.kind == elemComponent && p.prov == nil {
			return p
		}
	}
	return nil
}

// ---------------------------------------------------------------------
// Flattening.

// flatten appends the entries of children (direct children: scope -1) to
// out.
func flatten(out []flatEntry, children []node) []flatEntry {
	for i, c := range children {
		d := c.d
		if d == nil {
			continue // a hole: position i stays taken
		}
		if d.kind == nodeFragment {
			var sub, inner int32
			var prefix any
			if d.keyed {
				prefix = d.key
			}
			out = flattenFragment(out, d, int32(i), &sub, prefix, &inner, listOf(nil, d))
			continue
		}
		out = append(out, flatEntry{n: c, scope: -1, sub: int32(i), key: d.key, keyed: d.keyed})
	}
	return out
}

// flattenFragment appends the children of fragment f, which sits at
// position scope of its parent's children. sub counts the positions of the
// whole list (nested fragments flattened). Inside a keyed fragment the
// children get the key keyPair{fragment key, own key or position in the
// keyed fragment}, so a keyed group keeps its children's identities when
// it moves; inner counts those positions. list is the innermost dynamic
// fragment (Map, List) f is in, or nil: its children are dynamic entries.
func flattenFragment(out []flatEntry, f *desc, scope int32, sub *int32, prefix any, inner *int32, list *desc) []flatEntry {
	for _, c := range f.children {
		d := c.d
		if d == nil {
			*sub++
			*inner++
			continue
		}
		if d.kind == nodeFragment {
			if d.keyed {
				var n int32
				out = flattenFragment(out, d, scope, sub, keyPair{prefix, d.key}, &n, listOf(list, d))
			} else {
				out = flattenFragment(out, d, scope, sub, prefix, inner, listOf(list, d))
			}
			*inner++
			continue
		}
		e := flatEntry{n: c, scope: scope, sub: *sub, key: d.key, keyed: d.keyed}
		if list != nil {
			e.dynamic, e.site = true, list.site
		}
		if prefix != nil {
			k := any(*inner)
			if d.keyed {
				k = d.key
			}
			e.key, e.keyed = keyPair{prefix, k}, true
		}
		out = append(out, e)
		*sub++
		*inner++
	}
	return out
}

// listOf returns the innermost dynamic fragment for the children of
// fragment d inside list (nil when neither is dynamic).
func listOf(list, d *desc) *desc {
	if d.dynamic {
		return d
	}
	return list
}

// ---------------------------------------------------------------------
// Reconciliation.

// reconcile updates the children of parent to match the nodes (ARCHITECTURE
// section 6): a child with the same identity (key, or position when it has
// none) and type as an old one reuses it, with its state; the others are
// mounted, and the old children left over are unmounted.
func (t *Tree) reconcile(parent *Element, children []node) {
	buf := t.flatFree.get()
	entries := flatten(buf[:0], children)
	t.reconcileEntries(parent, entries)
	t.flatFree.put(entries)
}

// reconcileOne reconciles the single result of a component build.
func (t *Tree) reconcileOne(parent *Element, n node) {
	buf := t.flatFree.get()
	var entries []flatEntry
	switch d := n.d; {
	case d == nil:
		entries = buf[:0]
	case d.kind == nodeFragment:
		var sub, inner int32
		var prefix any
		if d.keyed {
			prefix = d.key
		}
		entries = flattenFragment(buf[:0], d, 0, &sub, prefix, &inner, listOf(nil, d))
	default:
		entries = append(buf[:0], flatEntry{n: n, scope: -1, key: d.key, keyed: d.keyed})
	}
	t.reconcileEntries(parent, entries)
	t.flatFree.put(entries)
}

func (t *Tree) reconcileEntries(parent *Element, entries []flatEntry) {
	if t.dev && !parent.warnedKeys {
		t.checkKeys(parent, entries)
	}
	old := parent.children
	// Common prefix and suffix: the usual updates (nothing moved, an
	// append, a removal) need no identity map.
	lo := 0
	for lo < len(old) && lo < len(entries) && old[lo].matches(&entries[lo]) {
		lo++
	}
	if lo == len(old) && lo == len(entries) {
		for i := range entries {
			t.update(old[i], entries[i].n)
		}
		return
	}
	hiOld, hiNew := len(old), len(entries)
	for hiOld > lo && hiNew > lo && old[hiOld-1].matches(&entries[hiNew-1]) {
		hiOld--
		hiNew--
	}

	kids := make([]*Element, len(entries))
	for i := 0; i < lo; i++ {
		kids[i] = old[i]
		t.update(old[i], entries[i].n)
	}
	// The middle: match by identity.
	var idx map[childID]*Element
	if hiOld > lo && hiNew > lo {
		idx = make(map[childID]*Element, hiOld-lo)
		for _, o := range old[lo:hiOld] {
			if _, dup := idx[o.id()]; !dup {
				idx[o.id()] = o
			}
		}
	}
	for i := lo; i < hiNew; i++ {
		e := &entries[i]
		id := e.id()
		if o, ok := idx[id]; ok && o.sameType(e.n) {
			delete(idx, id)
			o.reused = true
			t.sem.moved = true // the order of the labels of an ID (semReordered)
			o.sub = e.sub
			t.update(o, e.n)
			kids[i] = o
			continue
		}
		kids[i] = t.mount(parent, e)
	}
	for _, o := range old[lo:hiOld] {
		if o.reused {
			o.reused = false
			continue
		}
		t.unmount(o)
	}
	for i, j := hiNew, hiOld; i < len(entries); i, j = i+1, j+1 {
		kids[i] = old[j]
		old[j].sub = entries[i].sub
		t.update(old[j], entries[i].n)
	}
	parent.children = kids
	t.semMark(parent, semSelf)
	// The content of the nearest primitive changed: its boxes (and the
	// structural variants of its children) must be computed again, and
	// the text a Dir("auto") above reads may have changed.
	p := parent.primitive()
	t.markBoxes(p)
	t.markStructural(p)
	t.markAutoDir(parent)
}

// checkKeys warns about dynamic lists (Map, List) with two or more
// children without keys, and about duplicate keys among siblings: once
// per call site of the list's Map or List when it is known (dev mode
// records it), else once per parent. A parent is checked until it is
// warned about.
func (t *Tree) checkKeys(parent *Element, entries []flatEntry) {
	unkeyed := 0
	var site *callStack
	var seen map[childID]bool
	for i := range entries {
		e := &entries[i]
		if e.dynamic && !e.keyed {
			unkeyed++
			if site == nil {
				site = e.site
			}
		}
		if e.keyed {
			if seen == nil {
				seen = map[childID]bool{}
			}
			id := e.id()
			if seen[id] {
				parent.warnedKeys = true
				where := keySite(e.site)
				t.warnOnce(keyWarnKey("dup-key", e.site, parent), func() string {
					return fmt.Sprintf("tela: duplicate key %v among the children of %s%s; keys must be unique among siblings, or the duplicates are remounted on every build", e.key, t.describe(parent), where)
				})
				return
			}
			seen[id] = true
		}
	}
	if unkeyed >= 2 {
		parent.warnedKeys = true
		where := keySite(site)
		t.warnOnce(keyWarnKey("no-key", site, parent), func() string {
			return fmt.Sprintf("tela: %d children of a list (Map or List) under %s%s have no key; give each item a Key (its ID) so that its state follows it when the list changes", unkeyed, t.describe(parent), where)
		})
	}
}

// keySite returns " (the list made at pkg.F (f.go:12))" for a known
// call site, "" otherwise.
func keySite(s *callStack) string {
	if s == nil {
		return ""
	}
	return " (the list made at " + s.site() + ")"
}

// keyWarnKey returns the key of a key warning: per call site of the list
// when known, else per parent element.
func keyWarnKey(kind string, s *callStack, parent *Element) string {
	if s != nil {
		return kind + ":" + s.site()
	}
	return fmt.Sprintf("%s:%p", kind, parent)
}

// describe names an element for messages.
func (t *Tree) describe(el *Element) string {
	switch el.kind {
	case elemPrimitive:
		if el.parent == nil {
			return "the root"
		}
		return el.node.d.describe()
	case elemComponent:
		return "<" + el.comp.name() + ">"
	}
	return "text"
}

// update brings el up to date with n, which has el's identity and type.
func (t *Tree) update(el *Element, n node) {
	switch el.kind {
	case elemText:
		t.updateText(el, n)
	case elemPrimitive:
		t.updatePrimitive(el, n)
	case elemComponent:
		t.updateComponent(el, n)
	}
}

// updateText brings text element el up to date with n.
func (t *Tree) updateText(el *Element, n node) {
	el.node = n
	if t.syncText(el, n.d) {
		t.markBoxes(el.primitive())
		t.markAutoDir(el.parent)
	}
}

// updatePrimitive brings primitive el up to date with n: its states, its
// other props, its style inputs, then its children.
func (t *Tree) updatePrimitive(el *Element, n node) {
	old := el.node.d
	d := n.d
	if old == d {
		// The same node: the subtree is unchanged, except for the
		// components below marked for building.
		if el.dirtyKids {
			t.descend(el)
		}
		return
	}
	el.node = n
	if t.sem.root != nil && !semSameProps(old, d) {
		t.semMark(el, semSelf)
	}
	disabled, since := old.disabled != d.disabled, t.stGen
	if disabled {
		t.setState(el, style.StateDisabled, d.disabled)
	}
	if old.aria != d.aria {
		t.setAriaStates(el, ariaStates(old.aria), ariaStates(d.aria))
	}
	t.syncBehaviorProps(el, old, d)
	t.syncStyleInputs(el, old, d)
	t.reconcile(el, d.children)
	el.dirtyKids = false
	if disabled {
		// The field states below follow, once the reconciliation
		// updated those whose nodes changed (field.go).
		t.disabledChanged(el, since)
	}
}

// syncBehaviorProps applies the props of primitive el that are not style
// inputs, from its old node to d: focus, floating, overlay, inert, window
// region, ID, label target and text field.
func (t *Tree) syncBehaviorProps(el *Element, old, d *desc) {
	if old.ref != d.ref || old.scope != d.scope || el.fscope != nil {
		t.updateFocus(el, old)
	}
	if old.animLayout != d.animLayout || old.layoutID != d.layoutID {
		el.box.wantsLanim = d.wantsLayoutAnim()
		t.markPlace(el.box) // its place makes its layout animation state
	}
	if old.float != d.float {
		// A new prop (each build makes one) places the element again:
		// its Place and AnchorRect closures cannot be compared, and
		// the same code may capture other options (ADR-107).
		t.updateFloat(el, old)
	}
	if old.overlay != d.overlay {
		t.updateOverlay(el, old)
	}
	if (old.menuKeys == nil) != (d.menuKeys == nil) {
		t.updateMenuBars(el, old)
	}
	if old.inert != d.inert {
		t.refreshInert(el)
	}
	if old.winRegion != d.winRegion {
		t.regionChanged(el, old.winRegion, d.winRegion)
	}
	if old.winResize.on != d.winResize.on {
		t.resizeChanged(el, d.winResize.on)
	}
	if old.id != d.id {
		t.setID(el, old.id)
	}
	if old.fp != d.fp {
		t.setLabelFor(el, forID(old))
	}
	if el.box.fld != nil {
		t.updateField(el, old)
	}
}

// syncStyleInputs marks primitive el for the style phase when its style
// inputs changed from its old node to d (scheme, direction, classes,
// typed props), with the readers of its scheme and direction, and updates
// its replaced content.
func (t *Tree) syncStyleInputs(el *Element, old, d *desc) {
	bx := el.box
	if old.scheme != d.scheme {
		t.markStyle(el)
		t.markSchemeReaders(el) // theme.go
	}
	if old.dir != d.dir {
		// Its subtree is skipped, or no longer, by a Dir("auto")
		// above (direction.go).
		if old.dir == dirAuto {
			delete(t.autoDirs, el)
		}
		t.markAutoDir(el.parent)
		t.dirChanged(el) // UseDirection readers (direction.go)
		if (old.dir == dirNone) != (d.dir == dirNone) && bx.inPara != nil {
			// An inline element with a Dir isolates its text, in any
			// direction: its paragraph is assembled again, even when its
			// style stays the same (paraAssembler.openInline).
			t.markBoxes(el)
		}
	}
	if !slices.Equal(old.classes, d.classes) {
		bx.classesDirty = true
		t.markStyle(el)
	} else if len(old.props) > 0 || len(d.props) > 0 || old.dir != d.dir || old.lang != d.lang || (old.href == "") != (d.href == "") {
		// Typed props hold closures and cannot be compared; an A that
		// becomes a link, or stops being one, takes or loses the link's
		// cursor (style.Input.Link).
		t.markStyle(el)
	}
	if d.elem.IsReplaced() {
		t.updateImage(el)
		if old.media.tintOf() != d.media.tintOf() {
			t.markMediaPaint(bx)
		}
	}
}

// updateComponent brings component el up to date with n: a Provider or a
// Presence updates its own way, any other component builds unless it can
// skip.
func (t *Tree) updateComponent(el *Element, n node) {
	old := el.node.d
	d := n.d
	if d.comp.ctx != nil {
		t.updateProvider(el, n)
		return
	}
	if d.comp.presence {
		t.updatePresence(el, n)
		return
	}
	if t.dev && d.comp.ct != nil && old != d {
		t.checkStructComp(d.comp)
	}
	if !el.needsBuild && (old == d || canSkip(el.comp, d.comp)) {
		// Automatic skipping (ARCHITECTURE section 7): the same node,
		// or equal props, and no state or context change. The new
		// node is kept, so a later build of its own runs the newest
		// closure.
		el.node, el.comp = n, d.comp
		t.stats.Skips++
		if el.dirtyKids {
			t.descend(el)
		}
		return
	}
	if t.ins != nil && old != d {
		t.ins.noteParent(el, el.comp, d.comp) // why it could not skip (instrument.go)
	}
	el.node = n
	el.comp = d.comp
	t.build(el)
}

// descend builds the components below el marked for building, in tree
// order, without building el or updating the rest of its subtree: el was
// skipped, or its node did not change.
func (t *Tree) descend(el *Element) {
	for _, c := range el.children {
		switch {
		case c.needsBuild:
			t.build(c)
		case c.dirtyKids:
			t.descend(c)
		}
	}
	el.dirtyKids = false
}

// mount creates the Element of entry e under parent, and its subtree.
func (t *Tree) mount(parent *Element, e *flatEntry) *Element {
	d := e.n.d
	el := &Element{
		tree: t, parent: parent, depth: parent.depth + 1, node: e.n,
		scope: e.scope, sub: e.sub, key: e.key, keyed: e.keyed, mounted: true,
		inert: parent.inert, outside: inheritOutside(parent),
	}
	if d.chrome || d.touchUI {
		// The fallback title bar stays alive (chrome.go), and so do the
		// handles and the menu of a selection (touchsel.go).
		el.outside = outsideNo
	}
	t.stats.Mounts++
	switch d.kind {
	case nodeText:
		el.kind = elemText
		t.syncText(el, d)
	case nodeElement:
		el.kind = elemPrimitive
		el.box = newBox(t, el, d.elem)
		el.box.wantsLanim = d.wantsLayoutAnim()
		el.istate = style.StateEnabled
		if d.disabled {
			el.istate = style.StateDisabled
		}
		el.istate |= ariaStates(d.aria)
		if d.inert {
			el.inert = true // its children inherit it (overlay.go)
		}
		if d.winRegion != regionNone {
			t.regionChanged(el, regionNone, d.winRegion)
		}
		if d.winResize.on {
			t.resizeChanged(el, true)
		}
		if d.float != nil {
			t.updateFloat(el, nil)
		}
		if d.overlay != nil {
			t.updateOverlay(el, nil)
		}
		if d.menuKeys != nil {
			t.updateMenuBars(el, nil)
		}
		if d.ref != nil || d.autoFocus || d.scope != nil {
			t.mountFocus(el)
		}
		if d.id != "" {
			t.setID(el, "")
		}
		if d.fp != nil {
			t.setLabelFor(el, "")
		}
		if t.dev && d.elem == style.KindLabel {
			t.devLabels = append(t.devLabels, el)
		}
		if d.elem.IsTextField() {
			t.mountField(el)
		}
		if d.portal {
			t.mountPortal(el)
		}
		t.markStyle(el)
		t.markBoxes(el)
		if d.elem.IsReplaced() {
			t.updateImage(el)
		}
		t.reconcile(el, d.children)
	case nodeComponent:
		el.kind = elemComponent
		el.comp = d.comp
		if d.comp.ctx != nil {
			t.mountProvider(el)
			break
		}
		if d.comp.presence {
			t.mountPresence(el)
			break
		}
		if t.dev && d.comp.anon != nil {
			t.reportAnon(d.comp)
		}
		if t.dev && d.comp.ct != nil {
			t.checkStructComp(d.comp)
		}
		t.build(el)
	case nodeProp:
		n := propName(*d.prop)
		panic(fmt.Sprintf("tela: a Prop (%s) cannot be rendered on its own (a component returned it, or the node its Build method made); props go to elements, such as Div(%s(...), ...)", n, n))
	default:
		panic(fmt.Sprintf("core: cannot mount node kind %d", d.kind))
	}
	return el
}

// unmount removes el and its subtree. Pending state updates for them are
// dropped, effects that did not run yet never run, and the cleanups of
// the effects that ran are handed to the next commit, parents first
// (React's order); context and Value subscriptions end.
func (t *Tree) unmount(el *Element) {
	el.mounted = false
	if t.ins != nil {
		t.ins.forget(el)
	}
	t.semUnmount(el)
	t.stats.Unmounts++
	if el.kind == elemPrimitive {
		if el.node.d.dir == dirAuto {
			delete(t.autoDirs, el)
		}
		t.unmountFocus(el)
		t.unmountIndexed(el)
		if el.box.fld != nil {
			t.unmountField(el)
		}
		if el.box.portal {
			t.unmountPortal(el)
		}
		switch el.box.kind {
		case style.KindTexture:
			t.dropTextureBox(el.box)
		case style.KindCanvas:
			el.box.med.cnv.drop()
		}
		if el.node.d.overlay != nil {
			t.removeOverlay(el)
		}
		if el.node.d.menuKeys != nil {
			t.unmountMenuBar(el)
		}
		if r := el.node.d.winRegion; r != regionNone {
			t.regionChanged(el, r, regionNone)
		}
		if el.node.d.winResize.on {
			t.resizeChanged(el, false)
		}
	}
	for _, h := range el.hooks {
		if u, ok := h.(unmounter); ok {
			u.unmount(t)
		}
	}
	for _, c := range el.children {
		t.unmount(c)
	}
	el.hooks = nil
	el.fx = nil
	dropObserver(el.vobs)
	if el.box != nil {
		el.box.detach()
	}
}

// markStyle queues a primitive for the style phase.
func (t *Tree) markStyle(el *Element) {
	if el.needsStyle {
		return
	}
	el.needsStyle = true
	t.styleQ = append(t.styleQ, el)
	t.dirty()
}

// markBoxes queues a primitive for the box phase: its box structure or
// paragraph may have changed.
func (t *Tree) markBoxes(el *Element) {
	if el == nil || el.needsBoxes {
		return
	}
	el.needsBoxes = true
	t.boxQ = append(t.boxQ, el)
	t.dirty()
}

// markBuild queues a component for the build phase and marks its
// ancestors dirtyKids.
func (t *Tree) markBuild(el *Element) {
	if el.needsBuild {
		return
	}
	el.needsBuild = true
	for p := el.parent; p != nil && !p.dirtyKids; p = p.parent {
		p.dirtyKids = true
	}
	t.buildQ = append(t.buildQ, el)
	t.dirty()
}

// markStructural restyles the children of p whose classes use structural
// variants (first:, last:, odd:...), after p's children changed, and all of
// them when p has divide-* classes (the last child has no line).
func (t *Tree) markStructural(p *Element) {
	if !p.box.structuralKids && !p.box.divides {
		return
	}
	var walk func(el *Element)
	walk = func(el *Element) {
		for _, c := range el.children {
			switch c.kind {
			case elemPrimitive:
				if c.box.structural || p.box.divides {
					t.markStyle(c)
				}
			case elemComponent:
				walk(c)
			}
		}
	}
	walk(p)
}

// safeEqual compares two values with ==, reporting false instead of
// panicking when their dynamic types are not comparable.
func safeEqual(a, b any) (eq bool) {
	defer func() {
		if recover() != nil {
			eq = false
		}
	}()
	return a == b
}
