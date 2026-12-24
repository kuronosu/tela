package web

import (
	"slices"
	"strconv"

	"github.com/kuronosu/tela/internal/platform"
)

// The accessibility bridge: a tree of transparent elements over the canvas,
// one per node of the app's tree that says something, with the ARIA
// attributes of its role and states, placed where the app draws the node so
// that a touch screen reader finds it under the finger.
//
// # When it starts
//
// A page cannot know that a screen reader runs, by design. Flutter waits for
// a hidden "Enable accessibility" button: whoever does not find it meets an
// empty page. Here the tree starts by itself, in the first idle moment after
// the first frame (requestIdleCallback), so the page is read as any other,
// and by programs that are not readers too (tests, search in the page's
// tree). See accessDelay in access_js.go for what bounds its cost: the
// elements follow the app's updates at most ten times a second, and a page
// where nothing changes does nothing.
//
// # Focus
//
// Readers follow the DOM's focus, so it moves to the element of the node
// with the app's focus. A text field keeps it in the hidden input, which
// takes the node's name and states, and which the node's own element owns
// (aria-owns) so that it is read in its place.

// attr is an attribute of an element; Value "" removes it.
type attr struct{ Name, Value string }

// tagOf returns the HTML element for a node: elements whose meaning ARIA
// cannot give, or that touch readers operate only as such, and otherwise a
// div with a role.
func tagOf(n *platform.AccessNode) string {
	switch {
	case n.Kind == platform.AccessText:
		return "span"
	case n.Role == "link":
		return "a" // the reader's list of links, and its address
	case n.Role == "slider" && n.Range.HasNow && n.Actions.Has(platform.AccessActionIncrement):
		// A swipe up or down in VoiceOver and TalkBack changes an
		// input's value; a div with the role hears nothing (Flutter does
		// the same).
		return "input"
	}
	return "div"
}

// ariaRoles are the roles of a node that are not ARIA's.
var ariaRoles = map[string]string{
	"generic": "", "text": "", "video": "", "audio": "", "canvas": "img", "image": "img",
	"none": "", "presentation": "", "password": "textbox",
}

// roleOf returns the role attribute of n, "" for none.
func roleOf(n *platform.AccessNode, focusedField bool) string {
	if n.Kind != platform.AccessElement || focusedField {
		return ""
	}
	r, ok := ariaRoles[n.Role]
	if !ok {
		r = n.Role
	}
	if tagOf(n) != "div" {
		return ""
	}
	if r == "" && (n.Name != "" || n.Description != "") {
		return "group" // a name on an element without a role is not read
	}
	return r
}

// isField reports a text field, which the hidden input stands for while it
// has the focus.
func isField(n *platform.AccessNode) bool {
	switch n.Role {
	case "textbox", "searchbox", "combobox", "spinbutton", "password":
		return n.Actions.Has(platform.AccessActionSetValue) || n.HasSelection || n.Has(platform.AccessMultiline)
	}
	return false
}

// slideTo is the action that takes the slider n to v, or toward it.
func slideTo(n *platform.AccessNode, v float64) platform.AccessActionEvent {
	e := platform.AccessActionEvent{Node: n.ID, Action: platform.AccessActionIncrement}
	switch {
	case n.Actions.Has(platform.AccessActionSetNumber):
		e.Action, e.Number = platform.AccessActionSetNumber, v
	case v < n.Range.Now:
		e.Action = platform.AccessActionDecrement
	}
	return e
}

// isLeaf reports a node whose element has no elements inside: its value says
// what its children do.
func isLeaf(n *platform.AccessNode) bool { return isField(n) || tagOf(n) == "input" }

func boolAttr(on bool) string {
	if on {
		return "true"
	}
	return ""
}

func toggleAttr(t platform.AccessToggle) string {
	if t == platform.ToggleUnset {
		return ""
	}
	return t.String()
}

func countAttr(n int) string {
	if n == 0 {
		return ""
	}
	return strconv.Itoa(n)
}

func floatAttr(v float64, has bool) string {
	if !has {
		return ""
	}
	return strconv.FormatFloat(v, 'g', -1, 64)
}

// idOf is the id of a node's element in window win.
func idOf(win string, id platform.AccessID) string {
	if id == 0 {
		return ""
	}
	return win + "n" + strconv.FormatUint(uint64(id), 36)
}

// attrsOf appends the ARIA attributes of n that are its own, in a fixed
// order and number, so that two lists compare position by position. win
// prefixes the ids.
func attrsOf(dst []attr, n *platform.AccessNode, win string) []attr {
	valueText := ""
	if n.Range.HasNow {
		valueText = n.Value
		if valueText == floatAttr(n.Range.Now, true) {
			valueText = ""
		}
	}
	href := ""
	if n.Role == "link" {
		href = n.URL
	}
	return append(dst,
		attr{"aria-label", n.Name},
		attr{"aria-description", n.Description},
		attr{"aria-placeholder", n.Placeholder},
		attr{"aria-keyshortcuts", n.KeyShortcuts},
		attr{"href", href},
		attr{"aria-checked", toggleAttr(n.Checked)},
		attr{"aria-pressed", toggleAttr(n.Pressed)},
		attr{"aria-selected", toggleAttr(n.Selected)},
		attr{"aria-expanded", toggleAttr(n.Expanded)},
		attr{"aria-disabled", boolAttr(n.Has(platform.AccessDisabled))},
		attr{"aria-readonly", boolAttr(n.Has(platform.AccessReadOnly))},
		attr{"aria-required", boolAttr(n.Has(platform.AccessRequired))},
		attr{"aria-invalid", boolAttr(n.Has(platform.AccessInvalid))},
		attr{"aria-busy", boolAttr(n.Has(platform.AccessBusy))},
		attr{"aria-modal", boolAttr(n.Has(platform.AccessModal))},
		attr{"aria-multiline", boolAttr(n.Has(platform.AccessMultiline))},
		attr{"aria-multiselectable", boolAttr(n.Has(platform.AccessMultiSelectable))},
		attr{"aria-level", countAttr(n.Level)},
		attr{"aria-posinset", countAttr(n.PosInSet)},
		attr{"aria-setsize", countAttr(n.SetSize)},
		attr{"aria-rowcount", countAttr(n.RowCount)},
		attr{"aria-rowindex", countAttr(n.RowIndex)},
		attr{"aria-sort", n.Sort},
		attr{"aria-current", n.Current},
		attr{"aria-haspopup", n.HasPopup},
		attr{"aria-orientation", n.Orientation},
		attr{"aria-autocomplete", n.AutoComplete},
		attr{"aria-controls", idOf(win, n.Controls)},
		attr{"aria-activedescendant", idOf(win, n.ActiveDescendant)},
		// The name and the description are above, as text: aria-labelledby
		// and aria-describedby would say the same.
		attr{"aria-errormessage", idOf(win, n.ErrorMessage)},
		attr{"aria-valuemin", floatAttr(n.Range.Min, n.Range.HasMin)},
		attr{"aria-valuemax", floatAttr(n.Range.Max, n.Range.HasMax)},
		attr{"aria-valuenow", floatAttr(n.Range.Now, n.Range.HasNow)}, // after its bounds, which an input clamps it to
		attr{"aria-valuetext", valueText},
	)
}

// changedAttrs calls set for the attributes of next that differ from prev
// (attrsOf's lists; prev nil for a new element).
func changedAttrs(prev, next []attr, set func(attr)) {
	for i, a := range next {
		if prev == nil && a.Value != "" || prev != nil && prev[i].Value != a.Value {
			set(a)
		}
	}
}

// ownText is the text an element holds itself: a run of text, or a text
// field's value.
func ownText(n *platform.AccessNode) string {
	switch {
	case n.Kind == platform.AccessText:
		return n.Text
	case isField(n):
		return n.Value
	}
	return ""
}

// place is where an element goes, relative to its parent's, in pixels.
type place struct{ X, Y, W, H float32 }

// placeOf returns the place of a node with the bounds r inside a parent with
// the bounds of.
func placeOf(r, of platform.Rect) place { return place{r.X - of.X, r.Y - of.Y, r.W, r.H} }

// accessDOM makes and changes the elements of an accessTree (access_js.go;
// a fake in the tests).
type accessDOM interface {
	// create makes the element of node id, not yet in the page.
	create(id platform.AccessID, tag string)
	setAttr(id platform.AccessID, name, value string)
	setText(id platform.AccessID, text string)
	setPlace(id platform.AccessID, p place)
	// insert puts id's element inside parent's, before the element of
	// before (0: at the end), moving it if it is somewhere else.
	insert(parent, id, before platform.AccessID)
	// remove takes the element out of the page and forgets it, with those
	// inside it that were not moved out.
	remove(id platform.AccessID)
}

// accessTree is the bridge's copy of a window's tree and of what its
// elements show, so that an update touches only the elements that differ.
type accessTree struct {
	win   string // the ids' prefix
	nodes map[platform.AccessID]*accessElem
	root  platform.AccessID
	focus platform.AccessID
	// The work flush has: the nodes given since the last one, and whether a
	// list of children changed.
	changed map[platform.AccessID]struct{}
	moved   bool
	buf     []attr
}

// accessElem is a node of the tree and its element.
type accessElem struct {
	n      platform.AccessNode
	parent platform.AccessID
	tag    string            // "": it has no element
	in     platform.AccessID // the node whose element holds it
	kids   []platform.AccessID
	attrs  []attr
	lang   string // its lang attribute
	place  place
	text   string
	field  bool // the hidden input stands for it
}

// merge takes an update; flush shows it.
func (t *accessTree) merge(u *platform.AccessUpdate) {
	if t.nodes == nil {
		t.nodes = make(map[platform.AccessID]*accessElem, len(u.Nodes))
		t.changed = make(map[platform.AccessID]struct{}, len(u.Nodes))
	}
	for i := range u.Nodes {
		n := &u.Nodes[i]
		e := t.nodes[n.ID]
		if e == nil {
			e = &accessElem{}
			t.nodes[n.ID] = e
			t.moved = true
		} else if !slices.Equal(e.n.Children, n.Children) {
			t.moved = true
		}
		e.n = n.Clone()
		t.changed[n.ID] = struct{}{}
	}
	for i := range u.Nodes {
		for _, c := range u.Nodes[i].Children {
			if e := t.nodes[c]; e != nil {
				e.parent = u.Nodes[i].ID
			}
		}
	}
	for _, id := range [...]platform.AccessID{t.focus, u.Focus} {
		if e := t.nodes[id]; e != nil && u.Focus != t.focus && isField(&e.n) {
			t.changed[id] = struct{}{}
		}
	}
	t.root, t.focus = u.Root, u.Focus
}

// owner returns the element node id is shown in: its own, or that of the
// nearest ancestor that is not ignored.
func (t *accessTree) owner(id platform.AccessID) platform.AccessID {
	for {
		e := t.nodes[id]
		if e == nil {
			return 0
		}
		if id == t.root || !e.n.Ignored() {
			return id
		}
		id = e.parent
	}
}

// shown reports whether the element of id is in the page: not inside a node
// whose element has no children.
func (t *accessTree) shown(id platform.AccessID) bool {
	for id != t.root {
		p := t.owner(t.nodes[id].parent)
		if p == 0 || isLeaf(&t.nodes[p].n) {
			return false
		}
		id = p
	}
	return true
}

// expand appends the nodes with elements among ids, those of an ignored node
// in its place.
func (t *accessTree) expand(dst, ids []platform.AccessID) []platform.AccessID {
	for _, id := range ids {
		switch e := t.nodes[id]; {
		case e == nil:
		case e.n.Ignored():
			dst = t.expand(dst, e.n.Children)
		default:
			dst = append(dst, id)
		}
	}
	return dst
}

// flush shows what the updates changed.
func (t *accessTree) flush(d accessDOM) {
	if len(t.changed) == 0 {
		return
	}
	if t.moved {
		t.sweep(d)
	}
	owners := make(map[platform.AccessID]struct{}, len(t.changed))
	for id := range t.changed {
		if o := t.owner(id); o != 0 && t.shown(o) {
			owners[o] = struct{}{}
			if o == id && id != t.root {
				// A node that was ignored: its element goes into its
				// parent's.
				if p := t.owner(t.nodes[id].parent); p != 0 {
					owners[p] = struct{}{}
				}
			}
		}
	}
	clear(t.changed)
	t.moved = false
	// In the order of the IDs, which follows that of the tree closely, for
	// the same operations at every run.
	list := make([]platform.AccessID, 0, len(owners))
	for id := range owners {
		list = append(list, id)
	}
	slices.Sort(list)
	for _, id := range list {
		t.show(d, id)
	}
	for _, id := range list {
		t.relist(d, id)
	}
}

// show makes id's element say what its node says.
func (t *accessTree) show(d accessDOM, id platform.AccessID) {
	e := t.nodes[id]
	if id == t.root {
		e.tag = "root"
		if e.n.Language != e.lang {
			e.lang = e.n.Language
			d.setAttr(id, "lang", e.lang)
		}
		return
	}
	tag := tagOf(&e.n)
	if e.tag != tag {
		t.drop(d, id) // another element, with the children made again
		e.tag = tag
		d.create(id, tag)
	}
	e.field = id == t.focus && isField(&e.n)
	tab := ""
	if e.n.Has(platform.AccessFocusable) {
		tab = "-1" // a reader can focus it, and Tab goes through the app's own order
	}
	t.buf = append(t.buf[:0], attr{"role", roleOf(&e.n, e.field)}, attr{"tabindex", tab})
	if e.field {
		// The input says the rest, and it is read here.
		t.buf = append(t.buf, attr{"aria-owns", inputID(t.win)})
		t.buf = attrsOf(t.buf, &platform.AccessNode{}, "")
	} else {
		t.buf = append(t.buf, attr{"aria-owns", ""})
		t.buf = attrsOf(t.buf, &e.n, t.win)
	}
	changedAttrs(e.attrs, t.buf, func(a attr) { d.setAttr(id, a.Name, a.Value) })
	e.attrs = append(e.attrs[:0], t.buf...)
	text := ""
	if !e.field {
		text = ownText(&e.n)
	}
	if text != e.text {
		d.setText(id, text)
		e.text = text
	}
}

// langIn is the lang attribute of k's element, which goes inside owner's: the
// node's language, or that of an ignored node between them.
func (t *accessTree) langIn(k, owner platform.AccessID) string {
	for k != owner {
		e := t.nodes[k]
		if e == nil {
			return ""
		}
		if e.n.Language != "" {
			return e.n.Language
		}
		k = e.parent
	}
	return ""
}

// drop forgets the element of id and those inside it: they are made again.
func (t *accessTree) drop(d accessDOM, id platform.AccessID) {
	e := t.nodes[id]
	if e == nil || e.tag == "" {
		return
	}
	d.remove(id)
	if h := t.nodes[e.in]; h != nil {
		h.kids = without(h.kids, id)
	}
	for _, k := range slices.Clone(e.kids) {
		// But the ones that already moved to another element.
		if ke := t.nodes[k]; ke != nil && ke.in == id {
			t.drop(d, k)
		}
	}
	*e = accessElem{n: e.n, parent: e.parent}
}

func without(ids []platform.AccessID, id platform.AccessID) []platform.AccessID {
	return slices.DeleteFunc(ids, func(k platform.AccessID) bool { return k == id })
}

// relist gives id's element the elements of its node's children, in order
// and in their places.
func (t *accessTree) relist(d accessDOM, id platform.AccessID) {
	e := t.nodes[id]
	if e == nil || e.tag == "" {
		return
	}
	var kids []platform.AccessID
	if !isLeaf(&e.n) {
		kids = t.expand(nil, e.n.Children)
	}
	for _, k := range slices.Clone(e.kids) {
		// A child that is not shown here anymore and nowhere else yet:
		// ignored now, or inside a text field.
		if ke := t.nodes[k]; ke != nil && ke.tag != "" && ke.in == id && !slices.Contains(kids, k) && (ke.n.Ignored() || !t.shown(k)) {
			t.drop(d, k)
		}
	}
	for _, k := range kids {
		ke := t.nodes[k]
		if ke.tag == "" {
			t.show(d, k)
			t.relist(d, k)
		}
		if p := placeOf(ke.n.Bounds, e.n.Bounds); p != ke.place {
			ke.place = p
			d.setPlace(k, p)
		}
		if l := t.langIn(k, id); l != ke.lang {
			ke.lang = l
			d.setAttr(k, "lang", l)
		}
	}
	if slices.Equal(kids, e.kids) {
		return
	}
	old := slices.DeleteFunc(slices.Clone(e.kids), func(k platform.AccessID) bool {
		return t.nodes[k].in != id || !slices.Contains(kids, k)
	})
	for _, k := range kids {
		t.nodes[k].in = id
		if len(old) > 0 && old[0] == k {
			old = old[1:]
			continue
		}
		before := platform.AccessID(0)
		if i := slices.Index(old, k); i >= 0 {
			old = slices.Delete(old, i, i+1)
		}
		if len(old) > 0 {
			before = old[0]
		}
		d.insert(id, k, before)
	}
	e.kids = kids
}

// sweep forgets the nodes that no longer hang from the root.
func (t *accessTree) sweep(d accessDOM) {
	live := make(map[platform.AccessID]struct{}, len(t.nodes))
	var walk func(id platform.AccessID)
	walk = func(id platform.AccessID) {
		e := t.nodes[id]
		if _, seen := live[id]; e == nil || seen {
			return
		}
		live[id] = struct{}{}
		for _, c := range e.n.Children {
			walk(c)
		}
	}
	walk(t.root)
	if len(live) == len(t.nodes) {
		return
	}
	for id, e := range t.nodes {
		if _, ok := live[id]; ok {
			continue
		}
		if e.tag != "" {
			d.remove(id)
		}
		delete(t.nodes, id)
		delete(t.changed, id)
	}
	for _, e := range t.nodes {
		e.kids = slices.DeleteFunc(e.kids, func(k platform.AccessID) bool { return t.nodes[k] == nil })
	}
}

// inputID is the id of the hidden input of the window win.
func inputID(win string) string { return win + "input" }
