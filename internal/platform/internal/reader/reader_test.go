package reader

import (
	"fmt"
	"strings"
	"testing"

	"github.com/kuronosu/tela/internal/platform"
)

// tree makes a tree out of nested nodes, with IDs in order from 1 (the root).
type tree struct {
	nodes []platform.AccessNode
	focus platform.AccessID
	next  platform.AccessID
}

type opt func(n *platform.AccessNode, t *tree)

func newTree(kids ...func(t *tree) platform.AccessID) *tree {
	t := &tree{next: 1}
	root := platform.AccessNode{ID: 1, Kind: platform.AccessRoot, Bounds: platform.Rect{W: 400, H: 800}}
	for _, k := range kids {
		root.Children = append(root.Children, k(t))
	}
	t.nodes = append(t.nodes, root)
	return t
}

func el(role, name string, opts ...any) func(t *tree) platform.AccessID {
	return func(t *tree) platform.AccessID {
		t.next++
		n := platform.AccessNode{ID: t.next, Role: role, Name: name, Bounds: platform.Rect{W: 100, H: 20}}
		for _, o := range opts {
			switch o := o.(type) {
			case opt:
				o(&n, t)
			case platform.AccessStates:
				n.States |= o
			case platform.AccessAction:
				n.Actions |= platform.AccessActionsOf(o)
			case platform.Rect:
				n.Bounds = o
			case func(t *tree) platform.AccessID:
				n.Children = append(n.Children, o(t))
			}
		}
		t.nodes = append(t.nodes, n)
		return n.ID
	}
}

func text(s string, r ...platform.Rect) func(t *tree) platform.AccessID {
	return func(t *tree) platform.AccessID {
		t.next++
		n := platform.AccessNode{ID: t.next, Kind: platform.AccessText, Text: s, States: platform.AccessInline, Bounds: platform.Rect{W: 100, H: 20}}
		if len(r) > 0 {
			n.Bounds = r[0]
		}
		t.nodes = append(t.nodes, n)
		return n.ID
	}
}

func labelledBy(ids ...platform.AccessID) opt {
	return func(n *platform.AccessNode, _ *tree) { n.LabelledBy = ids }
}

func (t *tree) view(tb testing.TB) *View {
	tb.Helper()
	f := t.focus
	if f == 0 {
		f = 1
	}
	at, _, err := (*platform.AccessTree)(nil).Apply(&platform.AccessUpdate{Nodes: t.nodes, Root: 1, Focus: f})
	if err != nil {
		tb.Fatal(err)
	}
	return New(at)
}

// lines writes the entries: a stop as "ID role: label", a group in brackets.
func lines(v *View) string {
	var b strings.Builder
	var walk func(e *Entry, depth int)
	walk = func(e *Entry, depth int) {
		for _, k := range e.Kids {
			what := k.Node.Role
			if k.Node.Kind == platform.AccessText {
				what = "text"
			}
			if k.Heading > 0 {
				what += fmt.Sprint(" h", k.Heading)
			}
			if !k.Stop {
				what = "[" + what + "]"
			}
			fmt.Fprintf(&b, "%s%d %s: %s\n", strings.Repeat("  ", depth), k.ID, what, k.Label)
			walk(k, depth+1)
		}
	}
	walk(v.Root, 0)
	return strings.TrimSpace(b.String())
}

func TestEntries(t *testing.T) {
	const click = platform.AccessActionDefault
	const focusable, inline = platform.AccessFocusable, platform.AccessInline
	for name, tc := range map[string]struct {
		t    *tree
		want string
	}{
		"a paragraph is one stop, and a link splits it": {
			newTree(el("paragraph", "", text("Read "), el("strong", "", inline, text("all ")), text("the "), el("link", "docs", inline, click, text("docs")), text(" today")), text("x")),
			"3 text: Read all the\n7 link: docs\n9 text: today\n10 text: x"},
		"blocks are apart": {
			newTree(el("generic", "", el("generic", "", text("a")), el("generic", "", text("b")))),
			"4 text: a\n6 text: b"},
		"a button is whole": {
			newTree(el("button", "Save it", click, focusable, el("img", ""), text("Save it"))),
			"2 button: Save it"},
		"a card to click is whole": {
			newTree(el("generic", "", click, el("heading", "", text("Title")), el("paragraph", "", text("More")))),
			"2 generic: Title More"},
		"but not with a button inside": {
			newTree(el("generic", "", click, text("Title"), el("button", "Delete", click))),
			"3 text: Title\n4 button: Delete"},
		"a label is not said twice": {
			newTree(el("generic", "Name", click, text("Name")), el("textbox", "Name", focusable, labelledBy(2)), el("generic", "", text("Help"))),
			"4 textbox: Name\n6 text: Help"},
		"a label around its control": {
			newTree(el("generic", "Agree", click, el("checkbox", "Agree", click, labelledBy(2)), text("Agree"))),
			"3 checkbox: Agree"},
		"a heading that names a dialog is read": {
			newTree(el("dialog", "Sure?", platform.AccessModal, labelledBy(3), el("heading", "Sure?", text("Sure?")), el("button", "Yes", click))),
			"2 [dialog]: Sure?\n  3 heading h1: Sure?\n  5 button: Yes"},
		"a heading with a link": {
			newTree(el("heading", "One two", opt(func(n *platform.AccessNode, _ *tree) { n.Level = 2 }), text("One "), el("link", "two", inline, click, text("two")))),
			"3 text h2: One\n4 link h2: two"},
		"groups": {
			newTree(el("list", "", el("listitem", "", text("a")), el("listitem", "", text("b"))), el("region", "", text("c")), el("group", "Size", text("d")), el("group", "Map"), el("list", "Empty", el("none", ""))),
			"2 [list]: \n  4 text: a\n  6 text: b\n8 text: c\n9 [group]: Size\n  10 text: d\n11 group: Map\n12 list: Empty"},
		"a tree": {
			newTree(el("tree", "Files", el("treeitem", "src", click, text("src"), el("group", "", el("treeitem", "a.go", click, text("a.go")))))),
			"2 [tree]: Files\n  3 treeitem: src\n    6 treeitem: a.go"},
		"images": {
			newTree(el("img", ""), el("img", "A cat"), el("separator", ""), el("generic", "Icon")),
			"3 img: A cat\n5 generic: Icon"},
	} {
		t.Run(name, func(t *testing.T) {
			if got := lines(tc.t.view(t)); got != tc.want {
				t.Errorf("got\n%s\nwant\n%s", got, tc.want)
			}
		})
	}
}

// scrolled is a list of ten rows of 100, of which 400 show from y 100, at 200.
func scrolled() *tree {
	var rows []any
	rows = append(rows, platform.AccessScrollable, platform.Rect{Y: 100, W: 400, H: 400},
		opt(func(n *platform.AccessNode, _ *tree) {
			n.Scroll = platform.AccessScroll{Y: 200, ViewW: 400, ViewH: 400, ContentW: 400, ContentH: 1000}
		}))
	for i := range 10 {
		r := platform.Rect{Y: float32(100 + i*100 - 200), W: 400, H: 100}
		rows = append(rows, el("listitem", "", r, text(fmt.Sprint("row ", i), r)))
	}
	return newTree(el("button", "Up here", platform.AccessActionDefault, platform.Rect{W: 100, H: 100}), el("list", "Rows", rows...))
}

func TestScroll(t *testing.T) {
	v := scrolled().view(t)
	list := v.Entry(3)
	row := func(i int) *Entry { return v.Entry(platform.AccessID(5 + 2*i)) }
	for _, tc := range []struct {
		i     int
		shown bool
		y     float32
	}{{0, false, -100}, {2, true, 100}, {5, true, 400}, {6, false, 500}} {
		if e := row(tc.i); v.Shown(e) != tc.shown || e.Frame().Y != tc.y || e.Scroll != list {
			t.Errorf("row %d: shown %v, frame %v", tc.i, v.Shown(e), e.Frame())
		}
	}
	if _, dy, ok := list.Page(Up); !ok || dy != -200 {
		t.Errorf("up: %v, %v", dy, ok)
	}
	if _, dy, ok := list.Page(Down); !ok || dy != 360 {
		t.Errorf("down: %v, %v", dy, ok)
	}
	if _, _, ok := list.Page(Right); ok {
		t.Error("it scrolls to the right")
	}
	for _, from := range []*Entry{row(3), list, v.Root} {
		if s := v.Scroller(from, Down); s != list {
			t.Errorf("from %v: %v", from.ID, s)
		}
	}
	if s := v.Scroller(v.Entry(2), Down); s != nil {
		t.Errorf("from the button: %v", s.ID)
	}
	if e := v.Hit(50, 150); e != row(2) {
		t.Errorf("hit %+v", e)
	}
	// What is scrolled away is not found under what covers it.
	if e := v.Hit(50, 50); e == nil || e.ID != 2 {
		t.Errorf("hit %+v", e)
	}
}

func TestHitLabel(t *testing.T) {
	v := newTree(el("generic", "Name", platform.Rect{W: 100, H: 20}, text("Name")),
		el("textbox", "Name", labelledBy(2), platform.Rect{Y: 30, W: 100, H: 20})).view(t)
	if e := v.Hit(5, 5); e == nil || e.ID != 4 {
		t.Errorf("hit %+v", e)
	}
	if e := v.Hit(5, 25); e != nil {
		t.Errorf("hit %+v", e)
	}
}

// A finger finds a slider anywhere on it, and each of two thumbs where it is.
func TestHitSlider(t *testing.T) {
	thumb := func(name string, x float32) func(t *tree) platform.AccessID {
		return el("slider", name, platform.Rect{X: x, W: 15, H: 15}, platform.AccessActionIncrement, platform.AccessActionDecrement)
	}
	whole := platform.Rect{W: 300, H: 20}
	v := newTree(el("group", "Volume", whole, thumb("Volume", 100))).view(t)
	if e := v.Hit(250, 10); e == nil || e.Label != "Volume" || e.Frame() != whole {
		t.Errorf("one thumb: %+v", e)
	}
	v = newTree(el("group", "Price", whole, thumb("From", 100), thumb("To", 200))).view(t)
	if e := v.Hit(205, 10); e == nil || e.Label != "To" {
		t.Errorf("two thumbs: %+v", e)
	}
	if e := v.Hit(250, 10); e != nil {
		t.Errorf("beside two thumbs: %+v", e)
	}
}

func TestSince(t *testing.T) {
	button := func(name string, opts ...any) func(t *tree) platform.AccessID {
		return el("button", name, append(opts, platform.AccessActionDefault, platform.AccessFocusable)...)
	}
	abc := func(focus platform.AccessID) *View {
		tr := newTree(button("a"), button("b"), button("c"))
		tr.focus = focus
		return tr.view(t)
	}
	without := func(ids ...platform.AccessID) *View {
		tr := newTree(button("a"), button("b"), button("c"))
		root := &tr.nodes[len(tr.nodes)-1]
		var left []platform.AccessID
		for _, c := range root.Children {
			keep := true
			for _, id := range ids {
				keep = keep && c != id
			}
			if keep {
				left = append(left, c)
			}
		}
		root.Children = left
		return tr.view(t)
	}
	dialog := func(focus platform.AccessID) *View {
		tr := newTree(button("a"), button("b"), button("c"), el("dialog", "Sure?", platform.AccessModal, button("Yes")))
		tr.nodes[len(tr.nodes)-1].Children = []platform.AccessID{5}
		tr.focus = focus
		return tr.view(t)
	}
	for _, tc := range []struct {
		name     string
		old, new *View
		at       platform.AccessID
		screen   bool
		layout   bool
		gone     bool
		focus    platform.AccessID
	}{
		{name: "the first", new: abc(0), screen: true},
		{name: "nothing", old: abc(0), new: abc(0), at: 3},
		{name: "the app moves the focus", old: abc(0), new: abc(4), at: 3, focus: 4},
		{name: "the reader is there already", old: abc(0), new: abc(3), at: 3},
		{name: "another goes", old: abc(0), new: without(4), at: 3, layout: true},
		{name: "its stop goes", old: abc(0), new: without(3), at: 3, layout: true, gone: true, focus: 4},
		{name: "and those after it", old: abc(0), new: without(3, 4), at: 3, layout: true, gone: true, focus: 2},
		{name: "a dialog opens", old: abc(0), new: dialog(0), at: 3, screen: true, layout: true, focus: 6},
		{name: "and takes the focus", old: abc(3), new: dialog(5), at: 3, screen: true, layout: true, focus: 6},
		{name: "it closes", old: dialog(6), new: abc(3), at: 6, screen: true, layout: true, focus: 3},
	} {
		c := tc.new.Since(tc.old, tc.at)
		if c.Screen != tc.screen || c.Layout != tc.layout || c.Gone != tc.gone || id(c.Focus) != tc.focus {
			t.Errorf("%s: %+v, focus %d", tc.name, c, id(c.Focus))
		}
	}
}

func TestStates(t *testing.T) {
	set := func(f func(n *platform.AccessNode)) opt { return func(n *platform.AccessNode, _ *tree) { f(n) } }
	v := newTree(
		el("checkbox", "a", set(func(n *platform.AccessNode) { n.Checked = platform.ToggleMixed })),
		el("radio", "b", set(func(n *platform.AccessNode) { n.Checked = platform.ToggleTrue })),
		el("progressbar", "c", set(func(n *platform.AccessNode) {
			n.Value, n.Range = "1", platform.AccessRange{Now: 1, Max: 4, HasNow: true, HasMax: true}
		})),
		el("textbox", "d", platform.AccessInvalid, set(func(n *platform.AccessNode) { n.ErrorMessage, n.Value = 6, "••" })),
		el("paragraph", "", text("Too short")),
	).view(t)
	if a := v.Entry(2); a.Toggle() != platform.ToggleMixed || a.Selected() {
		t.Errorf("checkbox: %v, %v", a.Toggle(), a.Selected())
	}
	if b := v.Entry(3); b.Toggle() != platform.ToggleUnset || !b.Selected() {
		t.Errorf("radio: %v, %v", b.Toggle(), b.Selected())
	}
	if s := v.Entry(4).Value(); s != "25 %" {
		t.Errorf("progress: %q", s)
	}
	if d := v.Entry(5); !d.Editable() || d.Value() != "••" || v.ErrorText(d) != "Too short" {
		t.Errorf("field: %q, %q", d.Value(), v.ErrorText(d))
	}
}

// TestMenu: the menu of an area is that of what is in it.
func TestMenu(t *testing.T) {
	v := newTree(
		el("region", "Area", platform.AccessActionShowMenu, el("button", "In"), el("button", "Own", platform.AccessActionShowMenu)),
		el("button", "Out")).view(t)
	for id, want := range map[platform.AccessID]platform.AccessID{2: 2, 3: 2, 4: 4, 5: 0} {
		if e := v.Entry(id); e == nil || v.Menu(e) != want {
			t.Errorf("the menu of %d (%v), want %d", id, e, want)
		}
	}
}
