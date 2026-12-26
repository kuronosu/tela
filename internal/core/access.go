package core

import (
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/semantics"
	"github.com/kuronosu/tela/internal/style"
)

// OS accessibility (platform contract v5, ADR-246): what core gives the
// accessibility bridge of each window.
//
// # When it runs
//
// Only while the window's bridge is active, between the
// platform.AccessibilityEvents with Active true and false: until then a
// window has no accessView and nothing of this file runs (Host.syncAccess
// checks one pointer per window after each event; 0% idle CPU, no
// allocation). After every event the Host handles (HandleEvent), each
// window with an active bridge whose tree is clean (no frame or commit
// pending: the work the event left is pushed after the frame that does
// it) and whose semantics tree is stale (a Frame ran, an AriaLabelFn's
// Value changed, or nothing was sent since the activation) builds its
// semantics tree (Tree.Semantics), converts it, and sends the bridge
// what changed. A change that needs no frame (an AriaLabelFn's Value)
// wakes the loop, so it is sent at the end of that loop turn; several
// changes in one turn make one update.
//
// # What is sent
//
// The nodes of the semantics tree as platform.AccessNodes, IDs kept (an
// element's node ID for its life): the root, every element and every
// text that is not hidden (StateHidden: display none, AriaHidden, inert,
// outside the active modal overlay, visibility hidden); a hidden node is
// left out with its hidden descendants, and the descendants that are not
// hidden (visibility visible inside visibility hidden) become children of
// its nearest sent ancestor. Generic containers, none and presentation
// are sent too, as AccessKit does: bridges leave out what
// platform.AccessNode.Ignored reports, so every platform filters alike
// and IDs and bounds stay available. The first update after an
// activation holds every node; later ones the nodes that differ from the
// ones last sent (field by field, children lists included), so a checkbox
// click sends the checkbox, and a new child also its parent. A removed
// node is not reachable from the root anymore. An update goes out only
// when some node, the root, the focus or the static selection changed, or
// there is something to announce. A window that has no frame yet when its
// bridge starts sends its root alone, so that an assistive technology finds
// the window and is told of its content when it comes. The focus is the node
// with StateFocused, else the root.
//
// # Announcements
//
// A live region is a node with Live set (aria-live, or the roles alert,
// status and log); its content is the texts (and the names of images)
// whose LiveRoot is the region, so a nested region has its own. Between
// two updates core compares each region's content, item by item (a text
// node or image by ID):
//
//   - an atomic region (AriaAtomic, or alert and status) whose content
//     changed (an item added or its text changed; a removal alone
//     announces nothing, as aria-relevant's default "additions text") is
//     announced whole: the text of its whole subtree, nested regions
//     included;
//   - another region announces the text of its added and changed items,
//     in tree order;
//   - assertive regions are announced assertive, polite ones polite;
//   - a region that appears after the activation is compared with an
//     empty one, so a region inserted already filled (a toast, an
//     inserted alert) is announced, as browsers announce an inserted
//     alert; one present at the activation is not;
//   - nothing is announced in the activation's update, and a region that
//     is busy (AriaBusy) announces nothing until it is not: it is then
//     compared with its content before it became busy, or with the one it
//     appeared with when it was busy already (an alert with none);
//   - empty texts are not announced; white space is collapsed, and block
//     boundaries between items are word breaks.
//
// # Actions
//
// A platform.AccessActionEvent runs the matching action of the node
// (semantics.go: ClickNode, FocusNode, FillNode for set value, SetNumberNode,
// IncrementNode, DecrementNode, ExpandNode, CollapseNode,
// ScrollNodeIntoView, ScrollNodeBy, SetTextSelectionNode, ShowMenuNode;
// accesstext.go: selectAccessRange for the text outside fields;
// accessedit.go: EditTextNode for the clipboard, SelectNode for a list),
// then the updates are applied as after a discrete event (input); the
// outcome reaches the bridge as the next update. An action on a node that
// is gone, is hidden or inert since, or cannot do it is logged (Config.Log:
// dev mode) and ignored, and so is an action on a window blocked by a modal
// child window.
// Child windows have their own trees and bridges and work the same.

// accessView is the accessibility state of a window whose bridge is
// active (winView.acc; nil otherwise). UI thread.
//
// The conversion is incremental (ADR-277): the semantics tree shares the
// subtrees that did not change with the last one (semincr.go), so a node
// whose pointer is the one last converted stands for a subtree that is
// sent already; only the others are converted and compared, the nodes
// that left the tree are found from the children lists that dropped
// them, and only the live regions whose subtree changed are compared.
type accessView struct {
	// first: nothing was sent since the activation, but perhaps the root
	// alone (rooted).
	first, rooted bool
	// sem is the semantics tree last converted (nil before the first).
	sem *semantics.Node
	// nodes are the nodes last converted, by ID, sent the number of those
	// that were sent (with root and focus), which are not hidden.
	nodes       map[platform.AccessID]*accessEntry
	sent        int
	root, focus platform.AccessID
	// sel is the static selection last sent.
	sel platform.AccessTextRange
	// regions holds the content of each live region as last compared:
	// its items' texts by ID.
	regions map[platform.AccessID]map[platform.AccessID]string
	// cv is the scratch state of a conversion.
	cv accessConv
}

// accessEntry is a node as last converted.
type accessEntry struct {
	sem *semantics.Node
	// node is what was sent for it, if sent.
	node platform.AccessNode
	sent bool
	// placed is the last conversion that put it in the children of a node
	// whose list of them changed.
	placed uint64
}

// accessConv is the scratch state of one conversion.
type accessConv struct {
	// n counts the conversions.
	n uint64
	// entries are the nodes to send that are not those last converted, in
	// tree order, kids their children, and regions the live region roots
	// among them.
	entries []*accessEntry
	kids    [][]platform.AccessID
	regions []*accessEntry
	// focus is the converted node with the focused state; lost reports
	// that the node last focused was converted without it.
	focus platform.AccessID
	lost  bool
	// dropped are the children that the nodes whose list of them changed had
	// before.
	dropped []platform.AccessID
}

// accessItem is a text, or an image's name, inside a live region.
type accessItem struct {
	region, id platform.AccessID
	text       string
}

// setAccessActive starts (active) or stops the accessibility work of
// window v, on its platform.AccessibilityEvent.
func (h *Host) setAccessActive(v *winView, active bool) {
	if active == (v.acc != nil) {
		return
	}
	if !active {
		v.acc = nil
		v.tree.semAccess(false)
		v.tree.OnSemanticsStale(nil)
		return
	}
	v.acc = &accessView{first: true}
	v.tree.semAccess(true)
	// A change without a frame (an AriaLabelFn's Value) wakes the loop:
	// the update goes out at the end of the turn that handles the wake
	// (syncAccess), with whatever else changed in it.
	v.tree.OnSemanticsStale(h.backend.Wake)
}

// syncAccess sends the bridge of every window with an active one what
// changed (see the top of access.go). It runs after each event.
func (h *Host) syncAccess() {
	if h.ended {
		return
	}
	for i := 0; i < len(h.views); i++ {
		if v := h.views[i]; v.acc != nil && !v.dead.Load() {
			h.pushAccess(v)
		}
	}
}

// pushAccess sends window v's bridge the update its tree needs, if any.
func (h *Host) pushAccess(v *winView) {
	t, a := v.tree, v.acc
	if a.first && !a.rooted && t.root != nil && t.rootBox.cs == nil {
		a.rooted = true
		if t.sem.byID == nil {
			t.sem.byID = map[semantics.NodeID]*Element{}
		}
		id := platform.AccessID(t.semID(t.root))
		v.win.SetAccessibility(platform.AccessUpdate{Root: id, Focus: id, Nodes: []platform.AccessNode{{ID: id, Kind: platform.AccessRoot}}})
	}
	if t.Dirty() {
		return // a frame or a commit follows; the update goes after it
	}
	sel := t.accessSelection()
	if !a.first && !t.SemanticsStale() && t.sem.root == a.sem && sel == a.sel {
		return
	}
	root := t.accessSemantics()
	if root == a.sem && sel == a.sel || root.ID == 0 {
		return // unchanged, or nothing laid out yet (no frame since the mount)
	}
	a.sem = root
	u, ok := a.update(root)
	if a.node(sel.Anchor.Node) == nil || a.node(sel.Focus.Node) == nil {
		sel = platform.AccessTextRange{} // hidden from the AT
	}
	u.Selection, ok = sel, ok || sel != a.sel
	a.sel = sel
	if ok {
		v.win.SetAccessibility(u)
	}
}

// update converts root and returns the update from the nodes last sent,
// and whether there is one to send (see accessView).
func (a *accessView) update(root *semantics.Node) (platform.AccessUpdate, bool) {
	var prev *accessView
	if checkSemantics {
		prev = a.clone()
	}
	u, send := a.convert(root)
	if prev != nil {
		checkAccessUpdate(prev, root, a, u, send)
	}
	return u, send
}

// node returns the node last sent with ID id, nil when there is none.
func (a *accessView) node(id platform.AccessID) *platform.AccessNode {
	if e := a.nodes[id]; e != nil && e.sent {
		return &e.node
	}
	return nil
}

// convert is update without the check.
func (a *accessView) convert(root *semantics.Node) (platform.AccessUpdate, bool) {
	c := &a.cv
	c.n++
	c.focus, c.lost = 0, false
	if a.nodes == nil {
		a.nodes = map[platform.AccessID]*accessEntry{}
	}
	a.add(root, nil)
	// The nodes that differ from the ones sent, nearly all, are the update's.
	nodes := make([]platform.AccessNode, 0, len(c.entries))
	for i, e := range c.entries {
		nodes = append(nodes, accessNode(e.sem))
		n := &nodes[len(nodes)-1]
		n.Children = c.kids[i]
		if !slices.Equal(e.node.Children, n.Children) {
			c.dropped = append(c.dropped, e.node.Children...)
			for _, id := range n.Children {
				a.nodes[id].placed = c.n
			}
		}
		if e.sent && e.node.Equal(n) {
			nodes = nodes[:len(nodes)-1]
			continue
		}
		if !e.sent {
			e.sent = true
			a.sent++
		}
		e.node = *n
	}
	for _, id := range c.dropped {
		a.drop(id)
	}
	if len(a.nodes) > 2*a.sent+1024 {
		a.sweep(root)
	}
	u := platform.AccessUpdate{Root: platform.AccessID(root.ID), Nodes: nodes}
	u.Focus = a.focus
	switch {
	case c.focus != 0:
		u.Focus = c.focus
	case a.first || c.lost:
		u.Focus = 0
	}
	if a.node(u.Focus) == nil {
		u.Focus = 0
	}
	if u.Focus == 0 {
		u.Focus = u.Root
	}
	u.Announcements = a.announce()
	send := a.first || len(u.Nodes) > 0 || u.Root != a.root || u.Focus != a.focus || len(u.Announcements) > 0
	a.first = false
	a.root, a.focus = u.Root, u.Focus
	clear(c.entries)
	clear(c.kids)
	clear(c.regions)
	c.entries, c.kids, c.regions, c.dropped = c.entries[:0], c.kids[:0], c.regions[:0], c.dropped[:0]
	return u, send
}

// add converts n and its descendants, unless n is the node last
// converted for its ID (its subtree is sent already), appending the ID of
// each node it sends to *children (nil for the root).
func (a *accessView) add(n *semantics.Node, children *[]platform.AccessID) {
	c := &a.cv
	id := platform.AccessID(n.ID)
	e := a.nodes[id]
	if e == nil {
		e = &accessEntry{}
		a.nodes[id] = e
	}
	was := e.sem
	e.sem = n
	if n.Kind != semantics.KindRoot && n.Has(semantics.StateHidden) {
		if was != n {
			// Not sent: a hidden region is no region, a hidden focus no
			// focus.
			delete(a.regions, id)
			if id == a.focus {
				c.lost = true
			}
		}
		for _, ch := range n.Children {
			a.add(ch, children)
		}
		return
	}
	if children != nil {
		*children = append(*children, id)
	}
	if was == n {
		return
	}
	i := len(c.entries)
	c.entries, c.kids = append(c.entries, e), append(c.kids, nil)
	switch {
	case n.Has(semantics.StateFocused):
		c.focus = id
	case id == a.focus:
		c.lost = true
	}
	if n.Live != "" && n.Kind == semantics.KindElement {
		c.regions = append(c.regions, e)
	} else {
		delete(a.regions, id)
	}
	var kids []platform.AccessID
	switch {
	case e.sent && sameChildren(was, n):
		for j, ch := range n.Children {
			if ch != was.Children[j] {
				a.add(ch, nil)
			}
		}
		kids = e.node.Children
	case len(n.Children) > 0:
		kids = make([]platform.AccessID, 0, len(n.Children))
		for _, ch := range n.Children {
			a.add(ch, &kids)
		}
		if len(kids) == 0 {
			kids = nil
		}
	}
	c.kids[i] = kids
}

// sameChildren reports whether n and was, the nodes of an element sent before
// and now, have the same children to send: those that changed are the same
// elements, not hidden.
func sameChildren(was, n *semantics.Node) bool {
	if was.Has(semantics.StateHidden) || len(was.Children) != len(n.Children) {
		return false
	}
	for i, c := range n.Children {
		if w := was.Children[i]; w != c && (w.ID != c.ID || w.Has(semantics.StateHidden) || c.Has(semantics.StateHidden)) {
			return false
		}
	}
	return true
}

// drop forgets node id, which a converted node lost from its children,
// with its descendants, unless the conversion put it elsewhere (a move).
func (a *accessView) drop(id platform.AccessID) {
	e := a.nodes[id]
	if e == nil || !e.sent || e.placed == a.cv.n {
		return
	}
	delete(a.nodes, id)
	delete(a.regions, id)
	a.sent--
	for _, c := range e.node.Children {
		a.drop(c)
	}
}

// sweep forgets the converted nodes that are no longer in the tree rooted
// at root (hidden nodes that left it), rarely.
func (a *accessView) sweep(root *semantics.Node) {
	keep := make(map[platform.AccessID]*accessEntry, a.sent)
	root.Walk(func(n *semantics.Node) bool {
		id := platform.AccessID(n.ID)
		if e := a.nodes[id]; e != nil {
			keep[id] = e
		}
		return true
	})
	a.nodes = keep
}

// clone returns a copy of a that shares no map with it, for the check.
func (a *accessView) clone() *accessView {
	c := &accessView{first: a.first, root: a.root, focus: a.focus, sent: a.sent,
		nodes: make(map[platform.AccessID]*accessEntry, len(a.nodes))}
	for id, e := range a.nodes {
		e := *e
		c.nodes[id] = &e
	}
	if a.regions != nil {
		c.regions = make(map[platform.AccessID]map[platform.AccessID]string, len(a.regions))
		for id, m := range a.regions {
			c.regions[id] = maps.Clone(m)
		}
	}
	return c
}

// accessNode returns the AccessNode of n, without its children.
func accessNode(n *semantics.Node) platform.AccessNode {
	an := platform.AccessNode{
		ID:           platform.AccessID(n.ID),
		Role:         n.Role,
		Name:         n.Name,
		Description:  n.Description,
		Value:        n.Value,
		Text:         n.Text,
		URL:          n.URL,
		Placeholder:  n.Placeholder,
		KeyShortcuts: n.KeyShortcuts,
		AutomationID: n.AutomationID,
		Language:     n.Language,
		Range: platform.AccessRange{Now: n.Range.Now, Min: n.Range.Min, Max: n.Range.Max,
			HasNow: n.Range.HasNow, HasMin: n.Range.HasMin, HasMax: n.Range.HasMax},
		Checked:          platform.AccessToggle(n.Checked),
		Pressed:          platform.AccessToggle(n.Pressed),
		Selected:         platform.AccessToggle(n.Selected),
		Expanded:         platform.AccessToggle(n.Expanded),
		Level:            n.Level,
		PosInSet:         n.PosInSet,
		SetSize:          n.SetSize,
		RowCount:         n.RowCount,
		RowIndex:         n.RowIndex,
		ColCount:         n.ColCount,
		ColIndex:         n.ColIndex,
		RowSpan:          n.RowSpan,
		ColSpan:          n.ColSpan,
		Sort:             n.Sort,
		Current:          n.Current,
		HasPopup:         n.HasPopup,
		Orientation:      n.Orientation,
		AutoComplete:     n.AutoComplete,
		Live:             n.Live,
		LiveRoot:         platform.AccessID(n.LiveRoot),
		Controls:         platform.AccessID(n.Controls),
		ActiveDescendant: platform.AccessID(n.ActiveDescendant),
		DescribedBy:      platform.AccessID(n.DescribedBy),
		ErrorMessage:     platform.AccessID(n.ErrorMessage),
		Layout:           n.Layout,
		Style:            n.Style,
		Key:              n.Key,
		Scroll:           n.Scroll,
		Bounds:           accessRect(n.Bounds),
		Scroller:         platform.AccessID(n.Scroller),
		Origin:           accessPoint(n.Origin),
	}
	for _, id := range n.LabelledBy {
		an.LabelledBy = append(an.LabelledBy, platform.AccessID(id))
	}
	switch n.Kind {
	case semantics.KindRoot:
		an.Kind, an.Role = platform.AccessRoot, ""
	case semantics.KindText:
		an.Kind, an.Role = platform.AccessText, ""
	default:
		if an.Role == "" {
			an.Role = "generic"
		}
	}
	if s := n.Selection; s != nil {
		an.Selection, an.HasSelection = platform.AccessSelection{Anchor: s.Anchor, Focus: s.Focus}, true
	}
	an.States = accessStates(n)
	an.Actions = accessActions(n.Actions)
	// What the app wrote: the name of a file is not always UTF-8.
	for _, s := range an.Strings() {
		*s = accessString(*s)
	}
	return an
}

// accessString returns s as the bridges take it: each byte that is not UTF-8 is
// a U+FFFD, as in text on screen and in NormalizeWhiteSpace, and so is each NUL,
// which no string of D-Bus may have. One for each, unlike strings.ToValidUTF8,
// so that the offsets of the text stay right.
func accessString(s string) string {
	if utf8.ValidString(s) && strings.IndexByte(s, 0) < 0 {
		return s
	}
	return strings.Map(func(r rune) rune {
		if r == 0 {
			return utf8.RuneError
		}
		return r // RuneError for a byte that is not UTF-8
	}, s)
}

// accessStateMap maps the semantics states onto the platform's.
var accessStateMap = [...]struct {
	s semantics.State
	a platform.AccessStates
}{
	{semantics.StateFocused, platform.AccessFocused},
	{semantics.StateFocusable, platform.AccessFocusable},
	{semantics.StateDisabled, platform.AccessDisabled},
	{semantics.StateScrollable, platform.AccessScrollable},
	{semantics.StateMultiline, platform.AccessMultiline},
	{semantics.StateReadOnly, platform.AccessReadOnly},
	{semantics.StateRequired, platform.AccessRequired},
	{semantics.StateBusy, platform.AccessBusy},
	{semantics.StateInvalid, platform.AccessInvalid},
	{semantics.StateProtected, platform.AccessProtected},
}

func accessStates(n *semantics.Node) platform.AccessStates {
	var out platform.AccessStates
	for _, m := range accessStateMap {
		if n.States&m.s != 0 {
			out |= m.a
		}
	}
	if n.Modal {
		out |= platform.AccessModal
	}
	if n.MultiSelectable {
		out |= platform.AccessMultiSelectable
	}
	if n.Atomic && n.Live != "" {
		out |= platform.AccessAtomic
	}
	if n.Inline {
		out |= platform.AccessInline
	}
	return out
}

// accessActionMap maps the semantics actions onto the platform's.
var accessActionMap = [...]struct {
	s semantics.Action
	a platform.AccessAction
}{
	{semantics.ActionClick, platform.AccessActionDefault},
	{semantics.ActionFocus, platform.AccessActionFocus},
	{semantics.ActionScrollIntoView, platform.AccessActionScrollIntoView},
	{semantics.ActionScroll, platform.AccessActionScrollBy},
	{semantics.ActionSetValue, platform.AccessActionSetValue},
	{semantics.ActionIncrement, platform.AccessActionIncrement},
	{semantics.ActionDecrement, platform.AccessActionDecrement},
	{semantics.ActionExpand, platform.AccessActionExpand},
	{semantics.ActionCollapse, platform.AccessActionCollapse},
	{semantics.ActionShowMenu, platform.AccessActionShowMenu},
	{semantics.ActionSetSelection, platform.AccessActionSetSelection},
	{semantics.ActionSetNumber, platform.AccessActionSetNumber},
	{semantics.ActionCut, platform.AccessActionCut},
	{semantics.ActionCopy, platform.AccessActionCopy},
	{semantics.ActionPaste, platform.AccessActionPaste},
	{semantics.ActionDelete, platform.AccessActionDelete},
	{semantics.ActionSelectAll, platform.AccessActionSelectAll},
	{semantics.ActionSelect, platform.AccessActionSelect},
	{semantics.ActionAddToSelection, platform.AccessActionAddToSelection},
	{semantics.ActionRemoveFromSelection, platform.AccessActionRemoveFromSelection},
	{semantics.ActionClearSelection, platform.AccessActionClearSelection},
}

// semAction returns the semantics action of a, 0 for none.
func semAction(a platform.AccessAction) semantics.Action {
	for _, m := range accessActionMap {
		if m.a == a {
			return m.s
		}
	}
	return 0
}

func accessActions(s semantics.Action) platform.AccessActions {
	var out platform.AccessActions
	for _, m := range accessActionMap {
		if s&m.s != 0 {
			out |= platform.AccessActionsOf(m.a)
		}
	}
	return out
}

// accessRect returns r as a platform rectangle: finite, with no negative
// size.
func accessRect(r gfx.Rect) platform.Rect {
	x0, y0, x1, y1 := accessNumber(r.X0), accessNumber(r.Y0), accessNumber(r.X1), accessNumber(r.Y1)
	return platform.Rect{X: x0, Y: y0, W: max(x1-x0, 0), H: max(y1-y0, 0)}
}

func accessPoint(p gfx.Point) platform.Point {
	return platform.Point{X: accessNumber(p.X), Y: accessNumber(p.Y)}
}

// accessNumber returns v, or 0 when it is not finite.
func accessNumber(v float32) float32 {
	if v != v || math.IsInf(float64(v), 0) {
		return 0
	}
	return v
}

// --- announcements ---

// announce compares the live regions converted (whose subtree changed)
// with their content last compared and returns the announcements (see the
// top of access.go), updating the regions' content. The other regions'
// content did not change.
func (a *accessView) announce() []platform.Announcement {
	c := &a.cv
	var out []platform.Announcement
	for _, e := range c.regions {
		r := &e.node
		cur := regionContent(a.node, r.ID)
		prev, known := a.regions[r.ID]
		if a.regions == nil {
			a.regions = map[platform.AccessID]map[platform.AccessID]string{}
		}
		if a.first {
			a.regions[r.ID] = cur
			continue // the activation's update announces nothing
		}
		if r.Has(platform.AccessBusy) {
			if !known {
				prev = busyContent(r, cur)
			}
			a.regions[r.ID] = prev
			continue
		}
		a.regions[r.ID] = cur
		if text, ok := regionNews(a.node, r, prev, cur); ok {
			out = append(out, platform.Announcement{Text: text, Assertive: r.Live == "assertive"})
		}
	}
	return out
}

// busyContent returns the content that region r, busy as it appears with cur,
// is compared with when it is not busy anymore: cur, which nobody was told of
// and is not news then, or nothing for an alert, which is announced for being
// there (Chromium tells of an alert that appears whether it is busy or not).
func busyContent(r *platform.AccessNode, cur map[platform.AccessID]string) map[platform.AccessID]string {
	if r.Role == "alert" {
		return map[platform.AccessID]string{}
	}
	return cur
}

// accessNodes gives a node by its ID, nil when there is none.
type accessNodes func(platform.AccessID) *platform.AccessNode

// regionContent returns the items of live region id in nodes: the texts
// and image names whose LiveRoot is the region, by ID.
func regionContent(nodes accessNodes, id platform.AccessID) map[platform.AccessID]string {
	m := map[platform.AccessID]string{}
	var walk func(id platform.AccessID)
	walk = func(x platform.AccessID) {
		n := nodes(x)
		if n == nil {
			return
		}
		if n.LiveRoot == id {
			switch {
			case n.Kind == platform.AccessText:
				m[x] = n.Text
			case n.Role == "img" && n.Name != "":
				m[x] = n.Name
			}
		}
		for _, c := range n.Children {
			walk(c)
		}
	}
	walk(id)
	return m
}

// regionNews returns the text to announce for region r, whose content
// went from prev to cur, and whether there is one.
func regionNews(nodes accessNodes, r *platform.AccessNode, prev, cur map[platform.AccessID]string) (string, bool) {
	changed := func(id platform.AccessID, text string) bool {
		old, ok := prev[id]
		return !ok || old != text
	}
	news := false
	for id, text := range cur {
		if changed(id, text) && semantics.TrimSpace(text) != "" {
			news = true
			break
		}
	}
	if !news {
		return "", false
	}
	var text string
	if r.Has(platform.AccessAtomic) {
		text = regionText(nodes, r.ID, func(*platform.AccessNode, string) bool { return true })
	} else {
		text = regionText(nodes, r.ID, func(n *platform.AccessNode, t string) bool {
			return n.LiveRoot == r.ID && changed(n.ID, t)
		})
	}
	return text, text != ""
}

// --- check (TELA_CHECK_SEMANTICS) ---

// checkAccessUpdate panics when the incremental update u (send) that
// turned prev into cur differs from what a full conversion of root
// gives: the nodes sent, the update's nodes, root, focus and
// announcements.
func checkAccessUpdate(prev *accessView, root *semantics.Node, cur *accessView, u platform.AccessUpdate, send bool) {
	fu, fsend, fsent, fregions := accessFull(prev, root)
	fail := func(format string, args ...any) {
		panic(fmt.Sprintf("core: TELA_CHECK_SEMANTICS: the incremental accessibility update differs from a full conversion: "+format, args...))
	}
	if len(fsent) != cur.sent {
		fail("%d nodes sent, full %d", cur.sent, len(fsent))
	}
	for id, n := range fsent {
		if m := cur.node(id); m == nil || !m.Equal(n) {
			fail("node %d: %+v, full %+v", id, m, n)
		}
	}
	if send != fsend || u.Root != fu.Root || u.Focus != fu.Focus {
		fail("send %v root %d focus %d, full send %v root %d focus %d", send, u.Root, u.Focus, fsend, fu.Root, fu.Focus)
	}
	if len(u.Nodes) != len(fu.Nodes) {
		fail("%d nodes in the update, full %d", len(u.Nodes), len(fu.Nodes))
	}
	for i := range u.Nodes {
		if !u.Nodes[i].Equal(&fu.Nodes[i]) {
			fail("node %d of the update: %+v, full %+v", i, u.Nodes[i], fu.Nodes[i])
		}
	}
	if !slices.Equal(u.Announcements, fu.Announcements) {
		fail("announcements %q, full %q", u.Announcements, fu.Announcements)
	}
	if len(fregions) != len(cur.regions) {
		fail("%d live regions, full %d", len(cur.regions), len(fregions))
	}
	for id, m := range fregions {
		if !maps.Equal(m, cur.regions[id]) {
			fail("live region %d: %q, full %q", id, cur.regions[id], m)
		}
	}
}

// accessFull converts root in full from the state prev (ADR-246's
// conversion, before ADR-277): the update, whether to send it, the nodes
// sent and the regions' content after it.
func accessFull(prev *accessView, root *semantics.Node) (platform.AccessUpdate, bool, map[platform.AccessID]*platform.AccessNode, map[platform.AccessID]map[platform.AccessID]string) {
	c := &fullConv{}
	c.add(root, nil)
	u := platform.AccessUpdate{Root: platform.AccessID(root.ID), Focus: c.focus}
	if u.Focus == 0 {
		u.Focus = u.Root
	}
	next := make(map[platform.AccessID]*platform.AccessNode, len(c.nodes))
	for i := range c.nodes {
		n := &c.nodes[i]
		if old := prev.node(n.ID); old == nil || !old.Equal(n) {
			u.Nodes = append(u.Nodes, *n)
		}
		next[n.ID] = n
	}
	// The items of each region, by ID.
	content := make(map[platform.AccessID]map[platform.AccessID]string, len(c.regions))
	for _, i := range c.regions {
		content[c.nodes[i].ID] = map[platform.AccessID]string{}
	}
	for _, it := range c.items {
		if m := content[it.region]; m != nil {
			m[it.id] = it.text
		}
	}
	for _, i := range c.regions {
		r := &c.nodes[i]
		cur := content[r.ID]
		prevC, known := prev.regions[r.ID]
		if prev.first {
			continue
		}
		if r.Has(platform.AccessBusy) {
			if !known {
				prevC = busyContent(r, cur)
			}
			content[r.ID] = prevC
			continue
		}
		if text, ok := regionNews(func(id platform.AccessID) *platform.AccessNode { return next[id] }, r, prevC, cur); ok {
			u.Announcements = append(u.Announcements, platform.Announcement{Text: text, Assertive: r.Live == "assertive"})
		}
	}
	send := prev.first || len(u.Nodes) > 0 || u.Root != prev.root || u.Focus != prev.focus || len(u.Announcements) > 0
	return u, send, next, content
}

// fullConv converts a whole semantics tree (accessFull).
type fullConv struct {
	nodes   []platform.AccessNode
	items   []accessItem
	regions []int
	focus   platform.AccessID
}

// add converts n and its descendants, appending the ID of each node it
// sends to *children (nil for the root).
func (c *fullConv) add(n *semantics.Node, children *[]platform.AccessID) {
	if n.Kind != semantics.KindRoot && n.Has(semantics.StateHidden) {
		for _, ch := range n.Children {
			c.add(ch, children)
		}
		return
	}
	id := platform.AccessID(n.ID)
	if children != nil {
		*children = append(*children, id)
	}
	i := len(c.nodes)
	c.nodes = append(c.nodes, accessNode(n))
	if n.Has(semantics.StateFocused) {
		c.focus = id
	}
	if n.Live != "" && n.Kind == semantics.KindElement {
		c.regions = append(c.regions, i)
	}
	if n.LiveRoot != 0 {
		switch {
		case n.Kind == semantics.KindText:
			c.items = append(c.items, accessItem{region: platform.AccessID(n.LiveRoot), id: id, text: c.nodes[i].Text})
		case n.Role == "img" && n.Name != "":
			c.items = append(c.items, accessItem{region: platform.AccessID(n.LiveRoot), id: id, text: c.nodes[i].Name})
		}
	}
	var kids []platform.AccessID
	if len(n.Children) > 0 {
		kids = make([]platform.AccessID, 0, len(n.Children))
		for _, ch := range n.Children {
			c.add(ch, &kids)
		}
		if len(kids) == 0 {
			kids = nil
		}
	}
	c.nodes[i].Children = kids
}

// regionText returns the text of the items under node id (texts, and the
// names of images) that keep accepts, in tree order, with white space
// collapsed and a word break at every block boundary and wherever an
// item left out stood between two kept ones.
func regionText(nodes accessNodes, id platform.AccessID, keep func(n *platform.AccessNode, text string) bool) string {
	var b strings.Builder
	gap := false
	var walk func(id platform.AccessID)
	walk = func(id platform.AccessID) {
		n := nodes(id)
		if n == nil {
			return
		}
		block := n.Kind == platform.AccessElement && !n.Has(platform.AccessInline)
		if block {
			gap = true
		}
		text, item := "", false
		switch {
		case n.Kind == platform.AccessText:
			text, item = n.Text, true
		case n.Role == "img" && n.Name != "":
			text, item = n.Name, true
		}
		if item {
			if keep(n, text) {
				if gap && b.Len() > 0 {
					b.WriteByte(' ')
				}
				b.WriteString(text)
				gap = false
			} else {
				gap = true
			}
		}
		for _, c := range n.Children {
			walk(c)
		}
		if block {
			gap = true
		}
	}
	walk(id)
	return semantics.NormalizeWhiteSpace(b.String())
}

// accessible reports whether an assistive technology has el, as it is now: it
// is displayed, visible and not inert, and no AriaHidden or modal overlay
// hides it. An action can come from before that changed.
func (el *Element) accessible() bool {
	if el.kind == elemText {
		if el = el.styleParent(); el == nil {
			return true
		}
	}
	if el.kind == elemPrimitive && el.box.cs.Visibility != style.VisibilityVisible {
		return false
	}
	for ; el != nil; el = el.parent {
		if el.kind != elemPrimitive {
			continue
		}
		if childInherit(el, semInherit{}).hidden {
			return false
		}
		if isPortal(el) {
			break // it is not in the nodes around it
		}
	}
	return true
}

// accessAction runs an assistive technology's request on window v (see the
// top of access.go).
func (h *Host) accessAction(v *winView, e platform.AccessActionEvent) {
	if v.acc == nil {
		return // the bridge stopped: the node IDs name nothing sent
	}
	t := v.tree
	err := t.accessAction(e)
	t.flushDiscrete()
	if err != nil {
		t.logf("tela: accessibility action %v on node %d: %v", e.Action, e.Node, err)
	}
}

func (t *Tree) accessAction(e platform.AccessActionEvent) error {
	id := semantics.NodeID(e.Node)
	if el := t.liveElement(id); el != nil && !el.accessible() {
		return fmt.Errorf("%w: %s is hidden or inert", ErrNodeGone, t.describe(el))
	}
	switch e.Action {
	case platform.AccessActionDefault:
		return t.ClickNode(id)
	case platform.AccessActionFocus:
		return t.FocusNode(id)
	case platform.AccessActionSetValue:
		return t.FillNode(id, e.Value)
	case platform.AccessActionIncrement:
		return t.IncrementNode(id)
	case platform.AccessActionDecrement:
		return t.DecrementNode(id)
	case platform.AccessActionExpand:
		return t.ExpandNode(id)
	case platform.AccessActionCollapse:
		return t.CollapseNode(id)
	case platform.AccessActionScrollIntoView:
		return t.ScrollNodeIntoView(id)
	case platform.AccessActionScrollBy:
		return t.ScrollNodeBy(id, e.DX, e.DY)
	case platform.AccessActionSetSelection:
		if t.root != nil && t.liveElement(id) == t.root {
			return t.selectAccessRange(e.Range)
		}
		return t.SetTextSelectionNode(id, e.Selection.Anchor, e.Selection.Focus)
	case platform.AccessActionShowMenu:
		return t.ShowMenuNode(id)
	case platform.AccessActionSetNumber:
		return t.SetNumberNode(id, e.Number)
	}
	a := semAction(e.Action)
	switch {
	case a == 0:
		return nil
	case a&clipboardActions != 0 && !(a == semantics.ActionSelectAll && t.selectsItems(id)):
		var sel *semantics.TextSelection
		if e.HasSelection {
			sel = &semantics.TextSelection{Anchor: e.Selection.Anchor, Focus: e.Selection.Focus}
		}
		return t.EditTextNode(id, a, sel)
	}
	return t.SelectNode(id, a)
}
