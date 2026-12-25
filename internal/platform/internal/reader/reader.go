// Package reader makes from an accessibility tree (platform.AccessTree) what
// the screen reader of a phone goes through: VoiceOver and TalkBack do not
// walk a tree of roles as those of the desktop do, they stop at one thing
// after another, the next with a swipe or the one under the finger, and read
// it whole. The bridges of packages uikit and android are made of it
// (ADR-399).
//
// # Stops and groups
//
// A [View] is a tree of entries. A stop is something that the reader stops at:
//
//   - a control (a button, a field, a tab...), whole, with its name;
//   - an element that can be clicked, whole, when no other stop is inside it;
//     a text around other stops stays theirs;
//   - a heading, unless it has controls inside: then each part is a stop that
//     is a heading;
//   - an image with a name, and anything else named with nothing inside;
//   - a paragraph: the texts that run on from one another are one stop, with
//     the ID of the first; a link inside splits it, as in browsers.
//
// A text that only labels a control is not a stop, since the control says it
// as its name: a finger on it finds the control. The other entries are groups:
// what scrolls, the lists, tables and dialogs, and what has a role that groups
// and a name. A group is a stop too when it is a control with others inside (a
// tree item); it then comes before them. Anything else is left out, and what
// is in it goes to the entry around.
//
// The nodes that are hidden, or behind a modal dialog, are not in the tree
// that core sends.
//
// A View never changes, so any goroutine may read it.
package reader

import (
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/kuronosu/tela/internal/platform"
)

// Entry is a stop or a group.
type Entry struct {
	// ID is that of Node: the element's, or the first text of a paragraph.
	ID   platform.AccessID
	Node *platform.AccessNode
	// Up is the group it is in (the root's entry at the top) and Kids what is
	// in it, in reading order.
	Up   *Entry
	Kids []*Entry
	// Stop: the reader stops at it.
	Stop bool
	// Heading is the level of a heading (1 when it has none), or 0.
	Heading int
	// Label is what is read: the name of the element, or its text.
	Label string
	// Bounds is its rectangle in the window; Visible the part that the window
	// and what scrolls around it show, empty when none does.
	Bounds, Visible platform.Rect
	// Scroll is the nearest entry around it that scrolls, nil for none.
	Scroll *Entry

	order int // among the stops
}

// View is a tree as the reader goes through it.
type View struct {
	Tree *platform.AccessTree
	Root *Entry
	// Stops are the stops in reading order.
	Stops []*Entry
	// Modal is the modal dialog that is open, the innermost one, or nil.
	Modal *Entry

	byID map[platform.AccessID]*Entry
	// labels are the controls by the nodes that label them.
	labels map[platform.AccessID]platform.AccessID
}

// New returns the view of t, which may be nil (empty).
func New(t *platform.AccessTree) *View {
	v := &View{Tree: t, Root: &Entry{}, byID: map[platform.AccessID]*Entry{}, labels: map[platform.AccessID]platform.AccessID{}}
	root, ok := t.Node(t.Root())
	if !ok {
		return v
	}
	v.Root.ID, v.Root.Node, v.Root.Bounds, v.Root.Visible = root.ID, root, root.Bounds, root.Bounds
	v.findLabels(root)
	b := &build{v: v}
	b.children(v.Root, root, 0, false)
	b.flush(v.Root)
	v.place(v.Root)
	return v
}

// Entry returns the entry with that ID, or nil.
func (v *View) Entry(id platform.AccessID) *Entry {
	if v == nil || id == 0 {
		return nil
	}
	return v.byID[id]
}

// StopFor returns the stop that stands for node id: its own, or that of the
// control it labels, else the first one inside it, else the same of the node
// around it; nil for the root, or without any.
func (v *View) StopFor(id platform.AccessID) *Entry {
	if v == nil {
		return nil
	}
	for id != 0 && id != v.Root.ID {
		if e := v.byID[id]; e != nil {
			if e.Stop {
				return e
			}
			return firstStop(e)
		}
		if c := v.byID[v.labels[id]]; c != nil && c.Stop {
			return c
		}
		if s := v.firstIn(id); s != nil {
			return s
		}
		id, _ = v.Tree.Parent(id)
	}
	return nil
}

// firstIn returns the first stop inside node id, which has no entry.
func (v *View) firstIn(id platform.AccessID) *Entry {
	n, _ := v.Tree.Node(id)
	if n == nil {
		return nil
	}
	for _, c := range n.Children {
		if s := v.firstOf(c); s != nil {
			return s
		}
	}
	return nil
}

// Focus returns the stop with the keyboard's focus, or the option that it
// says is the active one; nil when nothing has it.
func (v *View) Focus() *Entry {
	id := v.Tree.Focus()
	if n, ok := v.Tree.Node(id); ok && n.ActiveDescendant != 0 {
		if e := v.byID[n.ActiveDescendant]; e != nil && e.Stop {
			return e
		}
	}
	return v.StopFor(id)
}

func firstStop(e *Entry) *Entry {
	if e.Stop {
		return e
	}
	for _, k := range e.Kids {
		if s := firstStop(k); s != nil {
			return s
		}
	}
	return nil
}

// Hit returns the stop at (x, y), in logical pixels of the window, or nil. The
// last one in order is that on top; a control is found by its label too.
func (v *View) Hit(x, y float32) *Entry {
	for i := len(v.Stops) - 1; i >= 0; i-- {
		if e := v.Stops[i]; contains(e.Visible, x, y) {
			return e
		}
	}
	for label, control := range v.labels {
		if _, ok := v.Tree.Node(label); !ok || !contains(v.Tree.Bounds(label), x, y) {
			continue
		}
		if c := v.byID[control]; c != nil && c.Stop && contains(clipOf(c, v.Root), x, y) {
			return c
		}
	}
	return nil
}

// clipOf returns the part of the window where what is beside e shows.
func clipOf(e, root *Entry) platform.Rect {
	if e.Scroll != nil {
		return e.Scroll.Visible
	}
	return root.Visible
}

// findLabels fills v.labels: the nodes that name a control, by its
// LabelledBy, unless they are or hold a control that is not the one named.
func (v *View) findLabels(n *platform.AccessNode) {
	if n.Name != "" && control(n) {
		for _, id := range n.LabelledBy {
			if l, ok := v.Tree.Node(id); ok && id != n.ID && !control(l) && l.Role != "heading" {
				if _, taken := v.labels[id]; !taken {
					v.labels[id] = n.ID
				}
			}
		}
	}
	for _, c := range n.Children {
		if cn, ok := v.Tree.Node(c); ok {
			v.findLabels(cn)
		}
	}
}

// build makes the entries.
type build struct {
	v *View
	// texts are the texts that run on from one another, not yet a stop.
	texts   []*platform.AccessNode
	heading int
}

// children adds to group what is inside n. heading is the level of the heading
// it is in. mute leaves the texts out: something around says them.
func (b *build) children(group *Entry, n *platform.AccessNode, heading int, mute bool) {
	for _, id := range n.Children {
		if c, ok := b.v.Tree.Node(id); ok {
			b.node(group, c, heading, mute)
		}
	}
}

func (b *build) node(group *Entry, n *platform.AccessNode, heading int, mute bool) {
	if n.Kind == platform.AccessText {
		if !mute {
			if len(b.texts) > 0 && b.heading != heading {
				b.flush(group)
			}
			b.texts, b.heading = append(b.texts, n), heading
		}
		return
	}
	if !n.Has(platform.AccessInline) {
		b.flush(group)
		defer b.flush(group)
	}
	if b.v.labels[n.ID] != 0 {
		mute = true
	}
	switch {
	case control(n):
		b.flush(group)
		e := b.stop(group, n, heading)
		if leaf(n.Role) {
			return
		}
		// What is inside goes in it, when there is any.
		b.children(e, n, heading, true)
		if e.Label == "" {
			e.Label = b.ownText(n)
		}
	case n.Role == "heading":
		// A group made to see what is inside; a heading with controls inside
		// leaves them in its place.
		inner := &Entry{}
		sub := &build{v: b.v}
		sub.children(inner, n, max(n.Level, 1), mute)
		sub.flush(inner)
		if !actionable(inner) {
			if mute {
				return
			}
			b.flush(group)
			if e := b.stop(group, n, max(n.Level, 1)); e.Label == "" {
				if e.Label = b.ownText(n); e.Label == "" {
					group.Kids = group.Kids[:len(group.Kids)-1]
				}
			}
			return
		}
		b.flush(group)
		adopt(group, inner)
	case image(n.Role):
		if n.Name != "" && !mute {
			b.flush(group)
			b.stop(group, n, heading)
		}
	case grouping(n):
		b.flush(group)
		e := &Entry{ID: n.ID, Node: n, Up: group, Label: n.Name, Bounds: b.v.Tree.Bounds(n.ID)}
		sub := &build{v: b.v}
		sub.children(e, n, heading, mute)
		sub.flush(e)
		if len(e.Kids) == 0 && !scrolls(n) {
			// Nothing to stop at inside: its name, if any, is what there is.
			if n.Name == "" || mute {
				return
			}
			e.Stop = true
		}
		group.Kids = append(group.Kids, e)
	default:
		clicks := n.Actions.Has(platform.AccessActionDefault) || n.Has(platform.AccessFocusable)
		if b.v.labels[n.ID] != 0 {
			clicks = false // a click on it is one on its control
		}
		if !clicks && n.Name == "" {
			b.children(group, n, heading, mute)
			return
		}
		inner := &Entry{}
		sub := &build{v: b.v}
		sub.children(inner, n, heading, mute)
		sub.flush(inner)
		if !actionable(inner) && !mute {
			label := n.Name
			if label == "" {
				label = b.ownText(n)
			}
			if label != "" || n.Has(platform.AccessFocusable) {
				b.flush(group)
				b.stop(group, n, heading).Label = label
				return
			}
		}
		b.flush(group)
		adopt(group, inner)
	}
}

// stop adds a stop for n.
func (b *build) stop(group *Entry, n *platform.AccessNode, heading int) *Entry {
	e := &Entry{ID: n.ID, Node: n, Up: group, Stop: true, Heading: heading, Label: n.Name, Bounds: b.v.Tree.Bounds(n.ID)}
	group.Kids = append(group.Kids, e)
	return e
}

// flush makes a stop of the texts that were waiting.
func (b *build) flush(group *Entry) {
	if len(b.texts) == 0 {
		return
	}
	var s strings.Builder
	var r platform.Rect
	for _, t := range b.texts {
		s.WriteString(t.Text)
		r = union(r, b.v.Tree.Bounds(t.ID))
	}
	if label := collapse(s.String()); label != "" {
		e := b.stop(group, b.texts[0], b.heading)
		e.Label, e.Bounds = label, r
	}
	b.texts = b.texts[:0]
}

// ownText returns the text inside n but for that of the controls in it.
func (b *build) ownText(n *platform.AccessNode) string {
	var s strings.Builder
	var walk func(n *platform.AccessNode)
	walk = func(n *platform.AccessNode) {
		for _, id := range n.Children {
			c, ok := b.v.Tree.Node(id)
			switch {
			case !ok:
			case c.Kind == platform.AccessText:
				s.WriteString(c.Text)
			case control(c) && c.Role != "link":
			case image(c.Role):
				s.WriteString(" " + c.Name + " ")
			case c.Has(platform.AccessInline):
				walk(c)
			default:
				s.WriteByte(' ')
				walk(c)
				s.WriteByte(' ')
			}
		}
	}
	walk(n)
	return collapse(s.String())
}

// adopt moves what is in inner to the end of group.
func adopt(group, inner *Entry) {
	for _, k := range inner.Kids {
		k.Up = group
	}
	group.Kids = append(group.Kids, inner.Kids...)
}

// actionable reports whether a stop that does something is inside e.
func actionable(e *Entry) bool {
	for _, k := range e.Kids {
		if k.Stop && k.Node.Kind == platform.AccessElement && (control(k.Node) || k.Node.Actions.Has(platform.AccessActionDefault)) || actionable(k) {
			return true
		}
	}
	return false
}

// place indexes what is in e and finds what shows of it.
func (v *View) place(e *Entry) {
	if e.ID != 0 {
		v.byID[e.ID] = e
	}
	if e.Stop {
		e.order = len(v.Stops)
		v.Stops = append(v.Stops, e)
	}
	if e.Node.Has(platform.AccessModal) {
		v.Modal = e
	}
	for _, k := range e.Kids {
		if k.Scroll = e.Scroll; scrolls(e.Node) {
			k.Scroll = e
		}
		if e.Node.Role == "group" && len(e.Kids) == 1 && k.Stop && k.Adjustable() {
			// The element of a slider is its thumb, too small for a finger that
			// looks for it: with one thumb, it is the whole slider.
			k.Bounds = e.Bounds
		}
		k.Visible = intersect(k.Bounds, clipOf(k, v.Root))
		v.place(k)
	}
}

// Direction is where a reader scrolls to: the part of the content that it
// wants to see.
type Direction uint8

const (
	Up Direction = iota
	Down
	Left
	Right
)

// Page returns how far e scrolls for a page in that direction: nine tenths of
// what shows, or what is left; ok is false at the end, or for an entry that
// does not scroll.
func (e *Entry) Page(d Direction) (dx, dy float32, ok bool) {
	if e == nil || !scrolls(e.Node) {
		return 0, 0, false
	}
	b, s := e.Bounds, e.Node.Scroll
	maxX, maxY := s.Max()
	step := func(left, size float32) float32 { return max(min(left, size*0.9), 0) }
	switch d {
	case Up:
		dy = -step(s.Y, b.H)
	case Down:
		dy = step(maxY-s.Y, b.H)
	case Left:
		dx = -step(s.X, b.W)
	case Right:
		dx = step(maxX-s.X, b.W)
	}
	return dx, dy, abs(dx)+abs(dy) >= 1
}

// Item returns the place of e among the items of its group, from 1, and how
// many there are (-1: not known); 0 for what is not an item. What is first
// inside an item has its place.
func (v *View) Item(e *Entry) (at, of int) {
	if e.Up == nil {
		return 0, 0
	}
	for id := e.ID; id != 0 && id != e.Up.ID; id, _ = v.Tree.Parent(id) {
		n, _ := v.Tree.Node(id)
		if n.PosInSet > 0 {
			if v.firstOf(id) != e {
				return 0, 0
			}
			return n.PosInSet, n.SetSize
		}
	}
	return 0, 0
}

// firstOf returns the first stop of node id: its own, or the first inside it.
func (v *View) firstOf(id platform.AccessID) *Entry {
	if e := v.byID[id]; e != nil {
		return firstStop(e)
	}
	return v.firstIn(id)
}

// Scroller returns the entry to scroll from e in that direction: the nearest
// one around it, itself included, with content there; from the root, the
// largest one that shows. It is nil when none has.
func (v *View) Scroller(e *Entry, d Direction) *Entry {
	for c := e; c != nil; c = c.Scroll {
		if _, _, ok := c.Page(d); ok {
			return c
		}
	}
	if e != nil && e != v.Root {
		return nil
	}
	var best *Entry
	for _, c := range v.byID {
		if _, _, ok := c.Page(d); !ok || area(c.Visible) == 0 {
			continue
		}
		if best == nil || area(c.Visible) > area(best.Visible) || area(c.Visible) == area(best.Visible) && c.ID < best.ID {
			best = c
		}
	}
	return best
}

// Shown reports whether e shows whole, or fills what it scrolls in: the reader
// has no need to bring it to view.
func (v *View) Shown(e *Entry) bool {
	const slack = 1
	clip := clipOf(e, v.Root)
	return e.Visible.H+slack >= min(e.Bounds.H, clip.H) && e.Visible.W+slack >= min(e.Bounds.W, clip.W)
}

// Frame returns the rectangle to give the system: what shows of e, or all of it
// when nothing does, so that the reader finds where it is.
func (e *Entry) Frame() platform.Rect {
	if area(e.Visible) > 0 {
		return e.Visible
	}
	return e.Bounds
}

// Editable reports whether e is a field that text is written in.
func (e *Entry) Editable() bool { return Field(e.Node) }

// Field reports whether n holds text that the user edits, in its Value.
func Field(n *platform.AccessNode) bool {
	switch n.Role {
	case "textbox", "searchbox":
		return true
	case "combobox", "spinbutton":
		return n.HasSelection
	}
	return false
}

// Adjustable reports whether e takes steps: a slider, a spinbutton.
func (e *Entry) Adjustable() bool {
	return e.Node.Actions.Has(platform.AccessActionIncrement) || e.Node.Actions.Has(platform.AccessActionDecrement)
}

// Menu returns the node that opens the context menu of e: its own, or the
// nearest one around it that has one, since the menu of an area is that of what
// is in it; 0 for none.
func (v *View) Menu(e *Entry) platform.AccessID {
	for id := e.ID; id != 0 && id != v.Root.ID; id, _ = v.Tree.Parent(id) {
		if n, _ := v.Tree.Node(id); n.Actions.Has(platform.AccessActionShowMenu) {
			return id
		}
	}
	return 0
}

// Toggle returns the state of something that is on or off, unset for the rest:
// a checkbox, a switch, a button that stays pressed.
func (e *Entry) Toggle() platform.AccessToggle {
	switch e.Node.Role {
	case "checkbox", "switch", "menuitemcheckbox":
		return max(e.Node.Checked, platform.ToggleFalse)
	case "button":
		return e.Node.Pressed
	case "option", "treeitem":
		return e.Node.Checked
	}
	return platform.ToggleUnset
}

// Selected reports whether e is the one chosen among others: an option, a tab,
// a radio button, the link of the page that shows.
func (e *Entry) Selected() bool {
	switch n := e.Node; {
	case n.Role == "radio" || n.Role == "menuitemradio":
		return n.Checked == platform.ToggleTrue
	default:
		return n.Selected == platform.ToggleTrue || n.Current != "" && n.Current != "false"
	}
}

// Value returns the value to read: the text of a field, that of a slider, or
// the share of a progress bar that has only a number.
func (e *Entry) Value() string {
	n := e.Node
	if n.Kind != platform.AccessElement || n.Value == "" {
		return ""
	}
	if r := n.Range; (n.Role == "progressbar" || n.Role == "meter") && r.HasNow && r.HasMax && r.Max > r.Min {
		if f, err := strconv.ParseFloat(strings.TrimSpace(n.Value), 64); err == nil && f == r.Now {
			return strconv.Itoa(int(math.Round((r.Now-r.Min)/(r.Max-r.Min)*100))) + " %"
		}
	}
	return n.Value
}

// ErrorText returns the message of a field that is not valid, "" when it has
// none or its description says it already.
func (v *View) ErrorText(e *Entry) string {
	if !e.Node.Has(platform.AccessInvalid) || e.Node.ErrorMessage == 0 || e.Node.ErrorMessage == e.Node.DescribedBy {
		return ""
	}
	n, ok := v.Tree.Node(e.Node.ErrorMessage)
	if !ok {
		return ""
	}
	return (&build{v: v}).ownText(n)
}

// Hint returns what is read last, and only by who waits for it: that a value is
// required or wrong, and why, and the description. words are the app's.
func (v *View) Hint(e *Entry, words platform.Strings) string {
	var out []string
	if e.Node.Has(platform.AccessRequired) {
		out = append(out, words.Get(platform.StringAccessRequired, "Required"))
	}
	if e.Node.Has(platform.AccessInvalid) {
		out = append(out, words.Get(platform.StringAccessInvalid, "Invalid"))
	}
	for _, s := range []string{v.ErrorText(e), e.Node.Description} {
		if s != "" && s != e.Label {
			out = append(out, s)
		}
	}
	return strings.Join(out, ", ")
}

// Expands reports whether e opens and closes, and whether it is open.
func (e *Entry) Expands() (open, ok bool) {
	return e.Node.Expanded == platform.ToggleTrue, e.Node.Expanded != platform.ToggleUnset
}

// Changes says what to tell the reader after an update.
type Changes struct {
	// Screen: a dialog opened or closed, so another part of the app is there.
	Screen bool
	// Layout: stops came, went or changed places.
	Layout bool
	// Focus is where the reader goes, nil to stay where it is.
	Focus *Entry
	// Gone: the stop that the reader was at is not there anymore.
	Gone bool
}

// Since compares v with old, the view before the update (nil at the start), for
// a reader that is at the stop at (0: not known). The reader moves only when
// the app moved the keyboard's focus, when a dialog opened or closed, or when
// its stop went away: to the next that is still there, else the one before.
func (v *View) Since(old *View, at platform.AccessID) Changes {
	if old == nil {
		return Changes{Screen: true}
	}
	var c Changes
	c.Layout = !slices.EqualFunc(old.Stops, v.Stops, func(a, b *Entry) bool { return a.ID == b.ID })
	if id(old.Modal) != id(v.Modal) {
		c.Screen = true
	}
	here := v.Entry(at)
	if here != nil && !here.Stop {
		here = nil
	}
	if f := v.Focus(); id(f) != id(old.Focus()) && f != nil {
		if f != here {
			c.Focus = f
		}
		return c
	}
	if c.Screen && v.Modal != nil && (here == nil || !inside(here, v.Modal)) {
		c.Focus = firstStop(v.Modal)
		return c
	}
	was := old.Entry(at)
	if at == 0 || was == nil || !was.Stop || here != nil {
		return c
	}
	c.Gone = true
	for _, e := range old.Stops[was.order+1:] {
		if n := v.byID[e.ID]; n != nil && n.Stop {
			c.Focus = n
			return c
		}
	}
	for i := was.order - 1; i >= 0; i-- {
		if n := v.byID[old.Stops[i].ID]; n != nil && n.Stop {
			c.Focus = n
			return c
		}
	}
	return c
}

func id(e *Entry) platform.AccessID {
	if e == nil {
		return 0
	}
	return e.ID
}

func inside(e, group *Entry) bool {
	for ; e != nil; e = e.Up {
		if e == group {
			return true
		}
	}
	return false
}

// control reports whether n is a stop for its role.
func control(n *platform.AccessNode) bool {
	switch n.Role {
	case "button", "link", "checkbox", "switch", "radio", "menuitem", "menuitemcheckbox", "menuitemradio", "option", "tab",
		"textbox", "searchbox", "combobox", "spinbutton", "slider", "progressbar", "meter", "treeitem":
		return true
	case "separator", "scrollbar":
		return n.Has(platform.AccessFocusable)
	}
	return false
}

// leaf reports whether nothing inside a control of that role is a stop: its
// name says it (ARIA's "Children Presentational"), or its value.
func leaf(role string) bool {
	switch role {
	case "combobox", "menuitem", "treeitem", "link":
		return false
	}
	return true
}

func image(role string) bool { return role == "img" || role == "image" || role == "math" }

// scrolls reports whether the user can scroll n. The root's own scroll counts.
func scrolls(n *platform.AccessNode) bool {
	return n != nil && n.Has(platform.AccessScrollable) && !Field(n)
}

// grouping reports whether n is a group.
func grouping(n *platform.AccessNode) bool {
	switch n.Role {
	case "list", "listbox", "table", "grid", "treegrid", "tree", "tablist", "radiogroup", "menu", "menubar",
		"dialog", "alertdialog":
		return true
	case "group", "region", "toolbar", "form", "search", "navigation", "main", "banner", "contentinfo", "complementary",
		"tabpanel", "article", "figure", "feed":
		return n.Name != "" || Landmark(n.Role) || scrolls(n) || n.Has(platform.AccessModal)
	}
	return scrolls(n) || n.Has(platform.AccessModal)
}

// Landmark reports whether role is that of a part of the page.
func Landmark(role string) bool {
	switch role {
	case "banner", "complementary", "contentinfo", "main", "navigation", "search":
		return true
	}
	return false
}

func collapse(s string) string { return strings.Join(strings.Fields(s), " ") }

func abs(f float32) float32 { return max(f, -f) }

func area(r platform.Rect) float32 { return max(r.W, 0) * max(r.H, 0) }

func contains(r platform.Rect, x, y float32) bool {
	return x >= r.X && y >= r.Y && x < r.X+r.W && y < r.Y+r.H
}

func union(a, b platform.Rect) platform.Rect {
	if a.W <= 0 && a.H <= 0 {
		return b
	}
	if b.W <= 0 && b.H <= 0 {
		return a
	}
	x, y := min(a.X, b.X), min(a.Y, b.Y)
	return platform.Rect{X: x, Y: y, W: max(a.X+a.W, b.X+b.W) - x, H: max(a.Y+a.H, b.Y+b.H) - y}
}

func intersect(a, b platform.Rect) platform.Rect {
	x, y := max(a.X, b.X), max(a.Y, b.Y)
	w, h := min(a.X+a.W, b.X+b.W)-x, min(a.Y+a.H, b.Y+b.H)-y
	if w <= 0 || h <= 0 {
		return platform.Rect{}
	}
	return platform.Rect{X: x, Y: y, W: w, H: h}
}
