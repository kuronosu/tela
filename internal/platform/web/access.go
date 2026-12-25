package web

import (
	"math"
	"slices"
	"strconv"
	"unicode/utf8"

	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/utf16x"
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
// takes the node's name and states, and which the box around the node's own
// input owns (aria-owns) so that it is read in its place.
//
// # What a reader does
//
// A page is not told of a reader's requests: the browser carries them out on
// the elements, so each is one on which that shows. A click and the focus are
// events. A text field is an input, which a reader or a tool writes and selects
// in, also while the hidden input stands for it. A scroll container scrolls,
// and its content is placed in it, so that a scroll of the app is one change
// and scrollIntoView is a scroll of the app. What the element is left with goes
// to the app as an action, and the next flush shows what the app made of it.
//
// A browser selects an item by clicking it, as it opens it: only a click with
// Ctrl or Command says that it is not to be opened.

// attr is an attribute of an element; Value "" removes it.
type attr struct{ Name, Value string }

// tagOf returns the HTML element for a node: elements whose meaning ARIA
// cannot give, or that readers operate only as such, and otherwise a div with a
// role. "text" and "range" are inputs of these types.
func tagOf(n *platform.AccessNode) string {
	switch {
	case n.Kind == platform.AccessText:
		return "span"
	case n.Role == "link":
		return "a" // the reader's list of links, and its address
	case n.Role == "slider" && n.Range.HasNow:
		// A swipe up or down in VoiceOver and TalkBack changes an
		// input's value; a div with the role hears nothing (Flutter does
		// the same). Also when it is disabled: the element stays, and the
		// reader's place in it.
		return "range"
	case isField(n) && n.Has(platform.AccessMultiline):
		return "textarea"
	case isField(n):
		return "text"
	}
	return "div"
}

// ariaRoles are the roles of a node that are not ARIA's.
var ariaRoles = map[string]string{
	"generic": "", "text": "", "video": "", "audio": "", "canvas": "img", "image": "img",
	"none": "", "presentation": "", "password": "textbox",
}

// roleOf returns the role attribute of n, "" for none.
func roleOf(n *platform.AccessNode) string {
	if n.Kind != platform.AccessElement {
		return ""
	}
	r, ok := ariaRoles[n.Role]
	if !ok {
		r = n.Role
	}
	if isField(n) {
		return fieldRole(n)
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

// fieldRole is the role of an input that stands for n: its own is a text
// field already.
func fieldRole(n *platform.AccessNode) string {
	if n.Role == "textbox" || n.Role == "password" {
		return ""
	}
	return n.Role
}

// scrolls reports a node whose element scrolls.
func scrolls(n *platform.AccessNode) bool { return n.Has(platform.AccessScrollable) && !isLeaf(n) }

// clickOf is the action of a click on n, 0 for none. With Ctrl or Command
// (more) it selects an item of a list, or leaves it out, without opening it.
func clickOf(n *platform.AccessNode, more bool) platform.AccessAction {
	order := [...]platform.AccessAction{platform.AccessActionDefault, platform.AccessActionSelect}
	if more {
		order[0] = platform.AccessActionAddToSelection
		if n.Selected == platform.ToggleTrue {
			order[0] = platform.AccessActionRemoveFromSelection
		}
	}
	for _, a := range order {
		if n.Actions.Has(a) {
			return a
		}
	}
	if more {
		return clickOf(n, false)
	}
	return 0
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
func isLeaf(n *platform.AccessNode) bool { return isField(n) || tagOf(n) == "range" }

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
		attr{"aria-rowspan", countAttr(n.RowSpan)},
		attr{"aria-colcount", countAttr(n.ColCount)},
		attr{"aria-colindex", countAttr(n.ColIndex)},
		attr{"aria-colspan", countAttr(n.ColSpan)},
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

// placeOf returns the place of a node with the bounds r in the element of the
// node p, with the bounds in: in its content, if it scrolls. It is rounded, so
// that a scroll far down does not move what stays where it was.
func placeOf(r, in platform.Rect, p *platform.AccessNode) place {
	at := point{r.X - in.X, r.Y - in.Y}
	if scrolls(p) {
		at.X, at.Y = at.X+p.Scroll.X, at.Y+p.Scroll.Y
	}
	round := func(v float32) float32 { return float32(math.Round(float64(v)*32) / 32) }
	return place{round(at.X), round(at.Y), r.W, r.H}
}

// rolled reports whether n is o scrolled to another place and nothing else: its
// element's scroll offset is all that changes, as what it holds is placed in
// its content.
func rolled(o, n *platform.AccessNode) bool {
	near := func(a, b float32) bool { return math.Abs(float64(a-b)) < 1.0/32 }
	if !scrolls(n) || !near(o.Origin.X+o.Scroll.X, n.Origin.X+n.Scroll.X) || !near(o.Origin.Y+o.Scroll.Y, n.Origin.Y+n.Scroll.Y) {
		return false // under a scale they do not go together
	}
	was := *o
	was.Scroll.X, was.Scroll.Y, was.Origin = n.Scroll.X, n.Scroll.Y, n.Origin
	return was.Equal(n)
}

// point is a position in an element, or the size of its content.
type point struct{ X, Y float32 }

// textRange is a selection in a text, in UTF-16 units.
type textRange struct {
	Start, End int
	Backward   bool
}

// rangeOf returns the selection of the field n.
func rangeOf(n *platform.AccessNode) textRange {
	a, f := utf16x.FromCodePoints(n.Value, n.Selection.Anchor), utf16x.FromCodePoints(n.Value, n.Selection.Focus)
	return textRange{min(a, f), max(a, f), f < a}
}

// codePoints returns r, a selection in text, as the contract has it.
func (r textRange) codePoints(text string) platform.AccessSelection {
	cp := func(u int) int { return utf8.RuneCountInString(text[:utf16x.ToByte(text, u)]) }
	s := platform.AccessSelection{Anchor: cp(r.Start), Focus: cp(r.End)}
	if r.Backward {
		s.Anchor, s.Focus = s.Focus, s.Anchor
	}
	return s
}

// accessDOM makes and changes the elements of an accessTree (access_js.go;
// a fake in the tests).
type accessDOM interface {
	// create makes the element of node id, not yet in the page.
	create(id platform.AccessID, tag string)
	setAttr(id platform.AccessID, name, value string)
	setText(id platform.AccessID, text string)
	// setSelection selects in a text field.
	setSelection(id platform.AccessID, r textRange)
	setPlace(id platform.AccessID, p place)
	// setExtent makes the element scroll a content of this size, or not at
	// all (zero); scrollTo scrolls it.
	setExtent(id platform.AccessID, size point)
	scrollTo(id platform.AccessID, at point)
	// selectText selects from the UTF-16 offset i of the text a to j of b;
	// a is 0 for no selection.
	selectText(a platform.AccessID, i int, b platform.AccessID, j int)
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
	// sel is the text selected in the page, selDone the one last looked at, and
	// selShown what its elements have. reselect: a text or its place changed,
	// which loses it.
	sel, selDone platform.AccessTextRange
	selShown     textEnds
	reselect     bool
	// scrollers are the elements that scroll. rescroll: one was moved, which
	// takes it, and those inside, back to the start. strays are the nodes that a
	// scroll moves in the element that holds them, as a fixed one inside a
	// scroll container.
	scrollers map[platform.AccessID]struct{}
	rescroll  bool
	strays    map[platform.AccessID]struct{}
	scrolled  bool // a node only scrolled since the last flush
}

// textEnds is a selection from the UTF-16 offset i of the text a to j of b.
type textEnds struct {
	a platform.AccessID
	i int
	b platform.AccessID
	j int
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
	sel    textRange
	field  bool // the hidden input stands for it
	extent point
	at     point // where it is scrolled to
}

// merge takes an update; flush shows it.
func (t *accessTree) merge(u *platform.AccessUpdate) {
	if t.nodes == nil {
		t.nodes = make(map[platform.AccessID]*accessElem, len(u.Nodes))
		t.changed = make(map[platform.AccessID]struct{}, len(u.Nodes))
		t.scrollers = map[platform.AccessID]struct{}{}
		t.strays = map[platform.AccessID]struct{}{}
	}
	for i := range u.Nodes {
		n := &u.Nodes[i]
		e := t.nodes[n.ID]
		if e == nil {
			e = &accessElem{}
			t.nodes[n.ID] = e
			t.moved = true
		} else if rolled(&e.n, n) {
			e.n.Scroll, e.n.Origin = n.Scroll, n.Origin
			t.scrolled = true
			continue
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
	t.root, t.focus, t.sel = u.Root, u.Focus, u.Selection
}

// wrote takes the text a reader left in the field id, and returns the action
// that gives it to the app. ok is false when it is what the element was given.
func (t *accessTree) wrote(id platform.AccessID, text string) (a platform.AccessActionEvent, ok bool) {
	e := t.nodes[id]
	if e == nil || !isField(&e.n) || e.text == text {
		return a, false
	}
	e.text, e.sel = text, textRange{-1, -1, false} // the caret went to its end
	t.changed[id] = struct{}{}
	return platform.AccessActionEvent{Node: id, Action: platform.AccessActionSetValue, Value: text}, true
}

// selected is wrote for the selection of a field.
func (t *accessTree) selected(id platform.AccessID, r textRange) (a platform.AccessActionEvent, ok bool) {
	e := t.nodes[id]
	if e == nil || !isField(&e.n) || e.sel == r || r.Start == r.End && e.sel.Start == r.Start && e.sel.End == r.End { // a caret has no direction
		return a, false
	}
	e.sel = r
	t.changed[id] = struct{}{}
	return platform.AccessActionEvent{Node: id, Action: platform.AccessActionSetSelection, Selection: r.codePoints(e.text)}, true
}

// scrolledTo is wrote for the place an element is scrolled to. The browser
// rounds it to its pixels.
func (t *accessTree) scrolledTo(id platform.AccessID, at point) (a platform.AccessActionEvent, ok bool) {
	e := t.nodes[id]
	if e == nil || e.extent == (point{}) {
		return a, false
	}
	dx, dy := at.X-e.at.X, at.Y-e.at.Y
	if dx > -1 && dx < 1 && dy > -1 && dy < 1 {
		return a, false
	}
	e.at = at
	t.changed[id] = struct{}{}
	return platform.AccessActionEvent{Node: id, Action: platform.AccessActionScrollBy, DX: dx, DY: dy}, true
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
	if len(t.changed) == 0 && !t.scrolled && t.sel == t.selDone {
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
	t.moved, t.scrolled = false, false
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
	for id := range t.strays {
		t.put(d, id, t.nodes[id].in)
	}
	// Last, when everything is in its place: a write of a scroll offset has the
	// browser lay the elements out.
	for id := range t.scrollers {
		e := t.nodes[id]
		if at := (point{e.n.Scroll.X, e.n.Scroll.Y}); at != e.at || t.rescroll {
			e.at = at
			d.scrollTo(id, at)
		}
	}
	t.rescroll = false
	t.selectPage(d)
}

// selectPage selects in the elements the text selected in the page. A field
// with the focus has the only selection there is.
func (t *accessTree) selectPage(d accessDOM) {
	at := func(p platform.AccessTextPosition) (platform.AccessID, int) {
		if e := t.nodes[p.Node]; e != nil && e.tag == "span" {
			return p.Node, utf16x.FromCodePoints(e.n.Text, p.Offset)
		}
		return 0, 0
	}
	var next textEnds
	if f := t.nodes[t.focus]; f == nil || !f.field {
		next.a, next.i = at(t.sel.Anchor)
		next.b, next.j = at(t.sel.Focus)
		if next.a == 0 || next.b == 0 {
			next = textEnds{}
		}
	}
	if next != t.selShown || t.reselect && next.a != 0 {
		d.selectText(next.a, next.i, next.b, next.j)
	}
	t.selShown, t.selDone, t.reselect = next, t.sel, false
}

// setExtent has the element of e scroll as its node does.
func (t *accessTree) setExtent(d accessDOM, id platform.AccessID, e *accessElem) {
	x := point{}
	if s := e.n.Scroll; scrolls(&e.n) {
		x = point{e.n.Bounds.W + max(s.ContentW-s.ViewW, 0), e.n.Bounds.H + max(s.ContentH-s.ViewH, 0)}
	}
	if x == e.extent {
		return
	}
	e.extent = x
	d.setExtent(id, x)
	if x == (point{}) {
		delete(t.scrollers, id)
		e.at = point{}
	} else {
		t.scrollers[id] = struct{}{}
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
		t.setExtent(d, id, e)
		return
	}
	tag := tagOf(&e.n)
	if e.tag != tag {
		t.drop(d, id) // another element, with the children made again
		e.tag = tag
		d.create(id, tag)
	}
	e.field = id == t.focus && isField(&e.n)
	t.setExtent(d, id, e)
	tab := ""
	if e.n.Has(platform.AccessFocusable) || tag != "div" && tag != "span" || e.extent != (point{}) {
		// A reader can focus it, and Tab goes through the app's own order: out
		// of which the browser puts neither inputs nor what scrolls.
		tab = "-1"
	}
	owns, hidden, fixed := "", "", ""
	if e.field {
		// The hidden input says the rest, and it is read here. This one stays
		// for the tools that go on with it after they focus it.
		owns, hidden = inputID(t.win), "true"
	}
	if isField(&e.n) && !e.n.Actions.Has(platform.AccessActionSetValue) {
		fixed = "true"
	}
	t.buf = append(t.buf[:0], attr{"role", roleOf(&e.n)}, attr{"tabindex", tab}, attr{"readonly", fixed},
		attr{"aria-owns", owns}, attr{"aria-hidden", hidden})
	t.buf = attrsOf(t.buf, &e.n, t.win)
	changedAttrs(e.attrs, t.buf, func(a attr) { d.setAttr(id, a.Name, a.Value) })
	e.attrs = append(e.attrs[:0], t.buf...)
	text := ownText(&e.n)
	if e.field && len(text) > mirrorLimit {
		text = "" // not written again at every key
	}
	wrote := text != e.text
	if wrote {
		d.setText(id, text)
		e.text = text
		t.reselect = true
	}
	if e.n.HasSelection && tag != "div" && text != "" {
		if r := rangeOf(&e.n); wrote || r != e.sel {
			e.sel = r
			d.setSelection(id, r)
		}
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
	delete(t.scrollers, id)
	delete(t.strays, id)
}

// window returns where n is in the window, as platform.AccessTree.Bounds.
func (t *accessTree) window(n *platform.AccessNode) platform.Rect {
	r := n.Bounds
	if r == (platform.Rect{}) {
		return r
	}
	for i := len(t.nodes); n.Scroller != 0 && i > 0; i-- {
		e := t.nodes[n.Scroller]
		if e == nil {
			break
		}
		n = &e.n
		r.X, r.Y = r.X+n.Origin.X, r.Y+n.Origin.Y
	}
	return r
}

// put gives the element of k its place in that of p.
func (t *accessTree) put(d accessDOM, k, p platform.AccessID) {
	ke, e := t.nodes[k], t.nodes[p]
	if at := placeOf(t.window(&ke.n), t.window(&e.n), &e.n); at != ke.place {
		ke.place = at
		d.setPlace(k, at)
	}
	if s := ke.n.Scroller; s == p || s == e.n.Scroller && !scrolls(&e.n) {
		delete(t.strays, k)
	} else {
		t.strays[k] = struct{}{}
	}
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
		t.put(d, k, id)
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
	t.reselect = true
	for _, k := range kids {
		was := t.nodes[k].in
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
		t.rescroll = t.rescroll || was != 0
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
		delete(t.scrollers, id)
		delete(t.strays, id)
	}
	for _, e := range t.nodes {
		e.kids = slices.DeleteFunc(e.kids, func(k platform.AccessID) bool { return t.nodes[k] == nil })
	}
}

// inputID is the id of the hidden input of the window win.
func inputID(win string) string { return win + "input" }
