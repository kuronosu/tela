package core

import (
	"testing"

	"github.com/kuronosu/tela/internal/platform"
)

// What contract v24 adds for the accessibility bridges (ADR-387). Core's tests
// run with TELA_CHECK_SEMANTICS on, so each tree and update here is also
// compared with a full build.

// TestAccessScroll: a scroll container says where it is scrolled to and how
// large its content is, and follows both; a scroll sends the container and
// what moved, nothing else.
func TestAccessScroll(t *testing.T) {
	var rows func(int)
	x := newAccess(t, Component(func() Node {
		n, set := UseStateSet(10)
		rows = set
		kids := []Child{Role("list"), AriaLabel("Rows"), Class("h-20 w-40 overflow-y-auto")}
		for i := range n {
			kids = append(kids, div(Key(i), Role("listitem"), Class("h-10"), Textf("Row %d", i)))
		}
		return div(div(kids...), button(Text("Out")),
			div(Role("group"), AriaLabel("Clipped"), Class("h-10 overflow-hidden"), div(Class("h-20"))),
			div(Role("group"), AriaLabel("Wide"), Class("w-40 overflow-x-auto"), div(Class("w-80 h-4"))),
			div(Dir("rtl"), Role("group"), AriaLabel("RTL"), Class("w-40 overflow-x-auto"), div(Class("w-80 h-4"))),
		)
	}))
	x.on()
	check := func(role, name string, want platform.AccessScroll) {
		t.Helper()
		if n := x.node(role, name); n.Scroll != want || n.Has(platform.AccessScrollable) != (want != platform.AccessScroll{}) {
			t.Errorf("%s %q: %+v with the states %v, want %+v", role, name, n.Scroll, n.States, want)
		}
	}
	by := func(role, name string, dx, dy float32) {
		x.act(platform.AccessActionEvent{Node: x.node(role, name).ID, Action: platform.AccessActionScrollBy, DX: dx, DY: dy})
	}
	list := platform.AccessScroll{ViewW: 160, ViewH: 80, ContentW: 160, ContentH: 400}
	check("list", "Rows", list)
	check("group", "Clipped", platform.AccessScroll{}) // the user cannot scroll it
	wide := platform.AccessScroll{ViewW: 160, ViewH: 16, ContentW: 320, ContentH: 16}
	check("group", "Wide", wide)
	rtl := wide
	rtl.X = 160 // it starts at the right
	check("group", "RTL", rtl)

	before := len(x.updates())
	by("list", "Rows", 0, 30)
	list.Y = 30
	check("list", "Rows", list)
	for _, n := range x.last(before + 1).Nodes {
		if n.Role == "button" || n.Role == "group" || n.Kind == platform.AccessRoot {
			t.Errorf("a scroll of the list sent %s %q", n.Role, n.Name)
		}
	}
	by("group", "RTL", -40, 0)
	rtl.X = 120
	check("group", "RTL", rtl)

	rows(20)
	x.drain()
	list.ContentH = 800
	check("list", "Rows", list)
	by("list", "Rows", 0, 1000)
	list.Y = 720
	check("list", "Rows", list)
	rows(3) // the offset follows the content
	x.drain()
	list.ContentH, list.Y = 120, 40
	check("list", "Rows", list)
	rows(1)
	x.drain()
	check("list", "Rows", platform.AccessScroll{})
}

// TestAccessScrollRootAndField: the window's content and a Textarea, whose
// extents change as it is typed in, are scroll containers too.
func TestAccessScrollRootAndField(t *testing.T) {
	x := newAccess(t, div(Class("h-[900px]"), textarea(AriaLabel("Notes"), Rows(2), Class("w-60"))))
	x.on()
	root, _ := x.w.AccessTree().Node(x.w.AccessTree().Root())
	if want := (platform.AccessScroll{ViewW: 400, ViewH: 300, ContentW: 400, ContentH: 900}); root.Scroll != want {
		t.Errorf("root: %+v, want %+v", root.Scroll, want)
	}
	x.act(platform.AccessActionEvent{Node: root.ID, Action: platform.AccessActionScrollBy, DY: 100})
	if root, _ = x.w.AccessTree().Node(root.ID); root.Scroll.Y != 100 {
		t.Errorf("root at %v after a scroll of 100", root.Scroll.Y)
	}
	if n := x.node("textbox", "Notes"); n.Scroll != (platform.AccessScroll{}) {
		t.Errorf("an empty Textarea scrolls: %+v", n.Scroll)
	}
	x.act(platform.AccessActionEvent{Node: x.node("textbox", "Notes").ID, Action: platform.AccessActionSetValue, Value: "a\nb\nc\nd\ne\nf"})
	if n := x.node("textbox", "Notes"); n.Scroll.ContentH <= n.Scroll.ViewH || n.Scroll.Y == 0 {
		t.Errorf("a full Textarea with its caret at the end: %+v", n.Scroll)
	}
}

// TestAccessAttributeAlone: an attribute that changes alone sends its node,
// with that field as the only difference, and no other node.
func TestAccessAttributeAlone(t *testing.T) {
	for _, c := range []struct {
		name string
		role string
		prop func(on bool) Prop
		// undo makes the changed field of the new node the old one's.
		undo func(n, old *platform.AccessNode)
	}{
		{"valuetext", "slider", func(on bool) Prop { return AriaValueText(pick(on, "low", "high")) }, func(n, old *platform.AccessNode) { n.Value = old.Value }},
		{"posinset", "option", func(on bool) Prop { return AriaPosInSet(pick(on, 2, 3)) }, func(n, old *platform.AccessNode) { n.PosInSet = old.PosInSet }},
		{"setsize", "option", func(on bool) Prop { return AriaSetSize(pick(on, 20, 30)) }, func(n, old *platform.AccessNode) { n.SetSize = old.SetSize }},
		{"level", "treeitem", func(on bool) Prop { return AriaLevel(pick(on, 1, 2)) }, func(n, old *platform.AccessNode) { n.Level = old.Level }},
		{"sort", "columnheader", func(on bool) Prop { return AriaSort(pick(on, "none", "descending")) }, func(n, old *platform.AccessNode) { n.Sort = old.Sort }},
		{"current", "link", func(on bool) Prop { return AriaCurrent(pick(on, "false", "page")) }, func(n, old *platform.AccessNode) { n.Current = old.Current }},
		{"keyshortcuts", "button", func(on bool) Prop { return AriaKeyShortcuts(pick(on, "Control+S", "Control+D")) }, func(n, old *platform.AccessNode) { n.KeyShortcuts = old.KeyShortcuts }},
		{"rowindex", "row", func(on bool) Prop { return AriaRowIndex(pick(on, 4, 5)) }, func(n, old *platform.AccessNode) { n.RowIndex = old.RowIndex }},
		{"rowcount", "table", func(on bool) Prop { return AriaRowCount(pick(on, 40, 50)) }, func(n, old *platform.AccessNode) { n.RowCount = old.RowCount }},
	} {
		t.Run(c.name, func(t *testing.T) {
			var set func(bool)
			x := newAccess(t, div(Component(func() Node {
				on, s := UseStateSet(false)
				set = s
				return div(Role(c.role), AriaLabel("It"), c.prop(on))
			}), button(Text("Other"))))
			x.on()
			old := *x.node(c.role, "It")
			before := len(x.updates())
			set(true)
			x.drain()
			u := x.last(before + 1)
			if len(u.Nodes) != 1 || u.Nodes[0].ID != old.ID {
				t.Fatalf("the update has %s, want the %s alone", describe(u.Nodes), c.role)
			}
			n := u.Nodes[0]
			if n.Equal(&old) {
				t.Error("the node did not change")
			}
			if c.undo(&n, &old); !n.Equal(&old) {
				t.Errorf("more changed than the attribute:\n%+v\n%+v", n, old)
			}
		})
	}
}

// pick returns b when on, else a.
func pick[T any](on bool, a, b T) T {
	if on {
		return b
	}
	return a
}
