package core

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/platform/headless"
	"github.com/kuronosu/tela/internal/semantics"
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

// TestAccessAutomationID: the bridges get the IDs that the app wrote, and none of
// UseID's.
func TestAccessAutomationID(t *testing.T) {
	x := newAccess(t, div(Component(func() Node {
		id := UseID()
		return div(div(Role("button"), AriaLabel("Mine"), ID("save")), div(Role("button"), AriaLabel("Made"), ID(id)),
			div(Role("button"), AriaLabel("From one"), ID(id+"-label")))
	})))
	x.on()
	for name, want := range map[string]string{"Mine": "save", "Made": "", "From one": ""} {
		if got := x.node("button", name).AutomationID; got != want {
			t.Errorf("%s has the ID %q, want %q", name, got, want)
		}
	}
	child := &Tree{idPrefix: "t0-w1-"}
	for id, made := range map[string]bool{"t0-5": true, "t0-w1-2": true, "title": false, "t1-5": false, "": false} {
		if child.madeID(id) != made {
			t.Errorf("in a window of the window t0, madeID(%q) is %v", id, !made)
		}
	}
}

// TestAccessInvalidUTF8: what the app writes and is not UTF-8, or is a NUL,
// reaches the bridges with a U+FFFD for each wrong byte, which is what they take
// (platform.CheckAccessUpdate panics), and the lines still cover the text.
func TestAccessInvalidUTF8(t *testing.T) {
	const bad, want = "a\xff\xfe\x00b", "a\uFFFD\uFFFD\uFFFDb"
	var set func(string)
	x := newAccess(t, Component(func() Node {
		text, setText := UseStateSet(bad)
		set = setText
		return div(
			div(Role("button"), AriaLabel(bad), ID(bad), AriaKeyShortcuts(bad), Key(bad)),
			div(Role("slider"), AriaLabel("slider"), AriaValueText(bad)),
			anchor(Href("/"+bad), Text("link")),
			input(AriaLabel("field"), Placeholder(bad), DefaultValue(bad)),
			div(Role("status"), Text(text)),
		)
	}))
	x.on()
	b := x.node("button", want)
	for name, got := range map[string]string{"ID": b.AutomationID, "shortcuts": b.KeyShortcuts, "value": x.node("slider", "slider").Value,
		"placeholder": x.node("textbox", "field").Placeholder, "URL": strings.TrimPrefix(x.node("link", "link").URL, "/")} {
		if got != want {
			t.Errorf("the %s is %q, want %q", name, got, want)
		}
	}
	set("c" + bad)
	x.drain()
	us := x.updates()
	u := us[len(us)-1]
	if len(u.Announcements) != 1 || u.Announcements[0].Text != "c"+want {
		t.Errorf("announced %+v, want c%s", u.Announcements, want)
	}
	i := slices.IndexFunc(u.Nodes, func(n platform.AccessNode) bool { return n.Text == "c"+want })
	if i < 0 {
		t.Fatalf("no node has the changed text: %+v", u.Nodes)
	}
	if lines := u.Nodes[i].Layout.Lines(); len(lines) != 1 || lines[0].End != utf8.RuneCountInString("c"+want) {
		t.Errorf("the lines %+v do not cover %q", lines, u.Nodes[i].Text)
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
		{"colindex", "cell", func(on bool) Prop { return AriaColIndex(pick(on, 4, 5)) }, func(n, old *platform.AccessNode) { n.ColIndex = old.ColIndex }},
		{"colcount", "grid", func(on bool) Prop { return AriaColCount(pick(on, 4, -1)) }, func(n, old *platform.AccessNode) { n.ColCount = old.ColCount }},
		{"colspan", "gridcell", func(on bool) Prop { return AriaColSpan(pick(on, 1, 2)) }, func(n, old *platform.AccessNode) { n.ColSpan = old.ColSpan }},
		{"id", "button", func(on bool) Prop { return ID(pick(on, "save", "store")) }, func(n, old *platform.AccessNode) { n.AutomationID = old.AutomationID }},
		{"rowspan", "gridcell", func(on bool) Prop { return AriaRowSpan(pick(on, 1, 2)) }, func(n, old *platform.AccessNode) { n.RowSpan = old.RowSpan }},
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

// TestAccessClipboard: cut, copy, paste, delete and select all of a field do
// what the keys do, on the field's selection or on a range.
func TestAccessClipboard(t *testing.T) {
	var val *Value[string]
	var inputs []string
	block := false
	x := newAccess(t, Component(func() Node {
		val = UseValue("hello world")
		return div(
			input(AriaLabel("Name"), BindValue(val), On("beforeinput", func(e InputEvent) {
				inputs = append(inputs, e.InputType)
				if block {
					e.PreventDefault()
				}
			})),
			input(AriaLabel("Fixed"), DefaultValue("fixed"), ReadOnly(true)),
			input(AriaLabel("Secret"), DefaultValue("secret"), FieldType("password")),
			input(AriaLabel("Off"), DefaultValue("off"), Disabled(true)),
			input(AriaLabel("Count"), Role("spinbutton"), DefaultValue("3")),
			button(Text("Other")),
		)
	}))
	x.on()
	clip := func() string {
		var out string
		x.h.tree.clip.ReadText(func(s string, _ error) { out = s })
		x.drain()
		return out
	}
	act := func(name string, a platform.AccessAction, sel ...int) {
		e := platform.AccessActionEvent{Node: x.node("textbox", name).ID, Action: a}
		if len(sel) == 2 {
			e.HasSelection, e.Selection = true, platform.AccessSelection{Anchor: sel[0], Focus: sel[1]}
		}
		x.act(e)
	}
	const cut, cp, paste, del, all = platform.AccessActionCut, platform.AccessActionCopy, platform.AccessActionPaste, platform.AccessActionDelete, platform.AccessActionSelectAll
	mask := platform.AccessActionsOf(cut, cp, paste, del, all)
	for name, want := range map[string]platform.AccessActions{
		"Name":   mask,
		"Fixed":  platform.AccessActionsOf(cp, all),
		"Secret": platform.AccessActionsOf(paste, del, all),
		"Off":    0,
	} {
		if got := x.node("textbox", name).Actions & mask; got != want {
			t.Errorf("%s has %v, want %v", name, got, want)
		}
	}
	if got := x.node("spinbutton", "Count").Actions & mask; got != 0 {
		t.Errorf("a spinbutton has %v", got)
	}
	focused := func() string {
		n, _ := x.w.AccessTree().Node(x.w.AccessTree().Focus())
		return n.Name
	}

	act("Name", cp, 6, 11)
	if n := x.node("textbox", "Name"); clip() != "world" || focused() != "" || n.Selection != (platform.AccessSelection{Anchor: 11, Focus: 11}) {
		t.Errorf("copy of a range: clipboard %q, focus %q, selection %+v", clip(), focused(), n.Selection)
	}
	act("Name", cut) // nothing selected
	if clip() != "world" || val.Get() != "hello world" || len(inputs) != 0 {
		t.Errorf("cut of nothing: %q, %q, %v", clip(), val.Get(), inputs)
	}
	act("Name", cut, 5, 11)
	if clip() != " world" || val.Get() != "hello" || focused() != "Name" {
		t.Errorf("cut of a range: clipboard %q, value %q, focus %q", clip(), val.Get(), focused())
	}
	act("Name", paste, 0, 0)
	if val.Get() != " worldhello" {
		t.Errorf("paste at the start: %q", val.Get())
	}
	act("Name", del, 0, 6)
	if val.Get() != "hello" {
		t.Errorf("delete of a range: %q", val.Get())
	}
	act("Name", all)
	if n := x.node("textbox", "Name"); n.Selection != (platform.AccessSelection{Focus: 5}) {
		t.Errorf("select all: %+v", n.Selection)
	}
	act("Name", paste) // over the selection
	if val.Get() != " world" {
		t.Errorf("paste over everything: %q", val.Get())
	}
	want := []string{"deleteByCut", "insertFromPaste", "deleteContentBackward", "insertFromPaste"}
	if !slices.Equal(inputs, want) {
		t.Errorf("input types %v, want %v", inputs, want)
	}
	block = true // OnBeforeInput cancels each
	act("Name", cut, 0, 3)
	act("Name", del, 0, 3)
	act("Name", paste, 0, 3)
	if val.Get() != " world" || clip() != " world" {
		t.Errorf("prevented: %q, clipboard %q", val.Get(), clip())
	}

	act("Fixed", cp, 0, 3)
	if clip() != "fix" {
		t.Errorf("copy of a read-only field: %q", clip())
	}
	x.logs = nil
	act("Fixed", cut, 0, 3)
	act("Fixed", paste)
	act("Fixed", del, 0, 3)
	act("Secret", cp, 0, 3)
	act("Secret", cut, 0, 3)
	act("Off", del, 0, 3)
	if len(x.logs) != 6 || clip() != "fix" || x.node("textbox", "Fixed").Value != "fixed" || x.node("textbox", "Off").Value != "off" {
		t.Errorf("refused actions: %d logged, clipboard %q\n%s", len(x.logs), clip(), strings.Join(x.logs, "\n"))
	}
	act("Secret", del, 0, 3)
	if n := x.node("textbox", "Secret"); n.Value != "•••" {
		t.Errorf("delete in a password: %q", n.Value)
	}
}

// TestAccessCopyStaticSelection: the root copies the text selected outside
// fields.
func TestAccessCopyStaticSelection(t *testing.T) {
	x := newAccess(t, div(p(Text("One two")), p(Text("Three"))))
	x.on()
	root, _ := x.w.AccessTree().Node(x.w.AccessTree().Root())
	if !root.Actions.Has(platform.AccessActionCopy) {
		t.Fatalf("the root has %v", root.Actions)
	}
	copied := func() (out string) {
		x.act(platform.AccessActionEvent{Node: root.ID, Action: platform.AccessActionCopy})
		x.h.tree.clip.ReadText(func(s string, _ error) { out = s })
		x.drain()
		return out
	}
	if s := copied(); s != "" {
		t.Errorf("nothing selected: copied %q", s)
	}
	x.h.tree.selectAll()
	if s, want := copied(), x.h.tree.SelectedText(); s != want || s == "" {
		t.Errorf("copied %q, want %q", s, want)
	}
}

// TestAccessSelectItems: the actions of OnSelectItems reach the element, and
// only those it has now.
func TestAccessSelectItems(t *testing.T) {
	var got []semantics.Action
	do := func(a semantics.Action) { got = append(got, a) }
	x := newAccess(t, div(Role("listbox"), AriaLabel("Files"), OnSelectItems(semantics.ActionSelectAll, do),
		div(Role("option"), AriaLabel("a"), OnSelectItems(semantics.ActionSelect|semantics.ActionAddToSelection, do)),
		div(Role("option"), AriaLabel("b"), AriaDisabled(true), OnSelectItems(semantics.ActionSelect, do)),
	))
	x.on()
	act := func(role, name string, as ...platform.AccessAction) {
		for _, a := range as {
			x.act(platform.AccessActionEvent{Node: x.node(role, name).ID, Action: a})
		}
	}
	if a := x.node("option", "b").Actions; a.Has(platform.AccessActionSelect) {
		t.Errorf("a disabled option has %v", a)
	}
	act("option", "a", platform.AccessActionSelect, platform.AccessActionAddToSelection, platform.AccessActionRemoveFromSelection)
	act("option", "b", platform.AccessActionSelect)
	act("listbox", "Files", platform.AccessActionSelectAll, platform.AccessActionClearSelection)
	if want := []semantics.Action{semantics.ActionSelect, semantics.ActionAddToSelection, semantics.ActionSelectAll}; !slices.Equal(got, want) {
		t.Errorf("performed %v, want %v", got, want)
	}
	if len(x.logs) != 3 {
		t.Errorf("%d refusals logged, want 3:\n%s", len(x.logs), strings.Join(x.logs, "\n"))
	}
}

// TestSemanticsNameFromUnbuilt: an element named and described by what the
// semantics pass does not visit (inside a display: none element, or leaving a
// Presence) has that text, and follows it.
func TestSemanticsNameFromUnbuilt(t *testing.T) {
	for _, where := range []string{"hidden", "leaving", "named while leaving"} {
		t.Run(where, func(t *testing.T) {
			ref := NewElementRef()
			var show func(bool)
			var text func(string)
			source := Component(func() Node {
				s, set := UseStateSet("one")
				text = set
				return div(AttachRef(ref), Text(s), span(Text("!")))
			})
			named := div(button(AriaLabelledBy(ref), Text("x")), button(AriaDescribedBy(ref), Text("y")))
			x := newAccess(t, Component(func() Node {
				on, set := UseStateSet(true)
				show = set
				if where == "hidden" {
					return div(div(Class("hidden"), div(source)), named)
				}
				return div(Presence(If(on, div(Key("k"), Class("transition-opacity duration-300"), Exit("opacity-0"), div(source)))),
					If(where == "leaving" || !on, named))
			}))
			x.on()
			tr := x.h.tree
			frame := func() {
				tr.ApplyUpdates()
				tr.Frame()
			}
			check := func(want string) {
				t.Helper()
				mustNode(t, tr, "button", want)
				if n := mustNode(t, tr, "button", "y"); n.Description != want {
					t.Errorf("described by %q, want %q", n.Description, want)
				}
			}
			if where != "named while leaving" {
				check("one!")
			}
			if where != "hidden" {
				show(false)
				frame()
				if ref.r.el == nil || !ref.r.el.leaving() {
					t.Fatal("the source is not leaving")
				}
				check("one!")
			}
			for _, s := range []string{"two", "three"} {
				text(s)
				frame()
				check(s + "!")
			}
		})
	}
}

// TestActionsOnLeaving: what is leaving a Presence is gone for the actions of
// an assistive technology, and back when its exit is canceled.
func TestActionsOnLeaving(t *testing.T) {
	clicks := 0
	var show func(bool)
	x := newAccess(t, Component(func() Node {
		on, set := UseStateSet(true)
		show = set
		return div(Presence(If(on, div(Key("k"), Class("transition-opacity duration-300"), Exit("opacity-0"),
			button(Text("Go"), On("click", func(MouseEvent) { clicks++ }))))))
	}))
	x.on()
	tr := x.h.tree
	id := mustNode(t, tr, "button", "Go").ID
	set := func(on bool) {
		show(on)
		tr.ApplyUpdates()
		tr.Frame()
	}
	set(false)
	if tr.sem.byID[id] == nil || !tr.sem.byID[id].mounted {
		t.Fatal("the button is not on screen anymore")
	}
	for name, err := range map[string]error{"click": tr.ClickNode(id), "focus": tr.FocusNode(id), "scroll into view": tr.ScrollNodeIntoView(id), "menu": tr.ShowMenuNode(id)} {
		if !errors.Is(err, ErrNodeGone) {
			t.Errorf("%s: %v, want ErrNodeGone", name, err)
		}
	}
	set(true)
	if err := tr.ClickNode(id); err != nil || clicks != 1 {
		t.Errorf("after the exit was canceled: %v, %d clicks", err, clicks)
	}
}

// TestActionsOnHidden: an action of an assistive technology on what it does not
// have anymore, or behind a modal dialog, does nothing.
func TestActionsOnHidden(t *testing.T) {
	for _, c := range []struct {
		name  string
		refer string      // what the action is for: the button, its text or the button of a portal
		wrap  func() Prop // on the element around the button
		more  func() Node // beside it
		runs  bool
	}{
		{name: "nothing", refer: "button", wrap: func() Prop { return Class("p-1") }, runs: true},
		{name: "inert", refer: "button", wrap: func() Prop { return Inert(true) }},
		{name: "aria-hidden", refer: "button", wrap: func() Prop { return AriaHidden(true) }},
		{name: "display none", refer: "button", wrap: func() Prop { return Class("hidden") }},
		{name: "invisible", refer: "button", wrap: func() Prop { return Class("invisible") }},
		{name: "text", refer: "text", wrap: func() Prop { return Class("invisible") }},
		{name: "modal", refer: "button", more: func() Node {
			return Portal(div(Role("dialog"), Overlay(OverlayOptions{Modal: true}), Text("dialog")))
		}},
		{name: "portal of a hidden element", refer: "portal", wrap: func() Prop { return AriaHidden(true) }, runs: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			clicks := 0
			var change func(bool)
			x := newAccess(t, Component(func() Node {
				on, set := UseStateSet(false)
				change = set
				click := On("click", func(MouseEvent) { clicks++ })
				kids := []Child{button(Text("Go"), click), Portal(button(Text("Out"), click))}
				if on && c.wrap != nil {
					kids = append(kids, c.wrap())
				}
				if on && c.more != nil {
					return div(div(kids...), c.more())
				}
				return div(div(kids...))
			}))
			x.on()
			id := x.node("button", "Go").ID
			switch c.refer {
			case "text":
				id = platform.AccessID(mustNode(t, x.h.tree, "button", "Go").Children[0].ID)
			case "portal":
				id = x.node("button", "Out").ID
			}
			change(true)
			x.drain()
			x.act(platform.AccessActionEvent{Node: id, Action: platform.AccessActionDefault})
			if (clicks == 1) != c.runs || len(x.logs) > 0 == c.runs {
				t.Errorf("%d clicks, logs %q", clicks, x.logs)
			}
		})
	}
}

// TestAccessBeforeTheFirstFrame: an assistive technology that looks at a
// window before its first frame gets the root at once and the content with the
// frame, which announces nothing.
func TestAccessBeforeTheFirstFrame(t *testing.T) {
	b := headless.New(headless.Options{Size: platform.Size{W: 400, H: 300}})
	h, err := NewHost(b, Options{Fonts: testFonts, Root: div(button(Text("Save")), div(Role("alert"), Text("Offline")))})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.stopTimer)
	x := &winHarness{t: t, b: b, h: h}
	w := x.windows()[0]
	w.Inject(platform.AccessibilityEvent{Active: true})
	x.drain()
	us := w.AccessUpdates()
	if len(us) != 2 {
		t.Fatalf("%d updates, want the root's and the content's", len(us))
	}
	if n := us[0].Nodes; len(n) != 1 || n[0].Kind != platform.AccessRoot || us[0].Focus != n[0].ID {
		t.Errorf("before the first frame: %+v", us[0])
	}
	if len(us[1].Nodes) != w.AccessTree().Len() || us[1].Root != us[0].Root || len(us[1].Announcements) != 0 {
		t.Errorf("with the first frame: %d nodes of %d, root %d, %+v", len(us[1].Nodes), w.AccessTree().Len(), us[1].Root, us[1].Announcements)
	}
}

// TestCutFieldThatGoes: a field that its own select handler takes away can be
// cut.
func TestCutFieldThatGoes(t *testing.T) {
	var gone func(bool)
	x := newAccess(t, Component(func() Node {
		g, set := UseStateSet(false)
		gone = set
		if g {
			return div(Text("no field"))
		}
		return div(input(AriaLabel("f"), DefaultValue("hello"), On("select", func(SelectEvent) { gone(true) })))
	}))
	x.on()
	x.act(platform.AccessActionEvent{Node: x.node("textbox", "f").ID, Action: platform.AccessActionCut, HasSelection: true,
		Selection: platform.AccessSelection{Focus: 3}})
	x.node("text", "no field")
	if len(x.logs) != 0 {
		t.Errorf("logged %q", x.logs)
	}
}
