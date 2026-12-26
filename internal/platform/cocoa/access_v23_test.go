package cocoa

import (
	"image/color"
	"slices"
	"strings"
	"testing"

	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/platform/platformtest"
)

// Tests of what the bridge does with contract v23 (ADR-376): lines and boxes
// of text, its style, numbers set at once, relations, the selection of the
// static text.

type ids = []platform.AccessID

// wrapped is the layout of "a😀b cd\ne": the lines "a😀b ", "cd\n" and "e",
// characters 10 wide and 20 high from (100, 50), the spaces 5; the newline
// does not show.
func wrapped() *platform.AccessTextLayout {
	at := func(start int, x, y, w float32) platform.AccessChar {
		return platform.AccessChar{Start: start, End: start + 1, Rect: platform.Rect{X: x, Y: y, W: w, H: 20}}
	}
	return platform.FixedAccessText([]platform.AccessLine{
		{Start: 0, End: 4, Rect: platform.Rect{X: 100, Y: 50, W: 35, H: 20}},
		{Start: 4, End: 7, Rect: platform.Rect{X: 100, Y: 70, W: 20, H: 20}},
		{Start: 7, End: 8, Rect: platform.Rect{X: 100, Y: 90, W: 10, H: 20}},
	}, [][]platform.AccessChar{
		{at(0, 100, 50, 10), at(1, 110, 50, 10), at(2, 120, 50, 10), at(3, 130, 50, 5)},
		{at(4, 100, 70, 10), at(5, 110, 70, 10), at(6, 120, 70, 0)},
		{at(7, 100, 90, 10)},
	})
}

// inWindow returns two windows with n alone at its place, one of them scrolled.
func inWindow(t *testing.T, n platform.AccessNode) []*axTree {
	t.Helper()
	u := platform.AccessUpdate{Root: 99, Focus: 99, Nodes: []platform.AccessNode{{ID: 99, Kind: platform.AccessRoot, Children: []platform.AccessID{n.ID}}, n}}
	return []*axTree{newAXTree(applyTree(t, nil, u)), newAXTree(applyTree(t, nil, platformtest.AccessScrolled(u, platform.Point{X: 3, Y: 40})))}
}

func TestAXTextLayout(t *testing.T) {
	n := txt(1, "a😀b cd\ne")
	n.Bounds = platform.Rect{X: 100, Y: 50, W: 35, H: 60}
	n.Layout = wrapped()
	// The offsets are UTF-16: the emoji takes two.
	for u, want := range []int{0, 0, 0, 0, 0, 1, 1, 1, 2, 2, 2} {
		if got := textLineForIndex(&n, u); got != want {
			t.Errorf("line for index %d = %d, want %d", u, got, want)
		}
	}
	type rng struct {
		loc, n int
		ok     bool
	}
	for line, want := range map[int]rng{0: {0, 5, true}, 1: {5, 3, true}, 2: {8, 1, true}, 3: {}, -1: {}} {
		loc, l, ok := textRangeForLine(&n, line)
		if got := (rng{loc, l, ok}); got != want {
			t.Errorf("range for line %d = %v, want %v", line, got, want)
		}
	}
	for _, c := range []struct {
		loc, n int
		want   platform.Rect
	}{
		{1, 2, platform.Rect{X: 110, Y: 50, W: 10, H: 20}},   // the emoji
		{3, 4, platform.Rect{X: 100, Y: 50, W: 35, H: 40}},   // b, space, c, d: two lines
		{0, 9, platform.Rect{X: 100, Y: 50, W: 35, H: 60}},   // all
		{5, 0, platform.Rect{X: 100, Y: 70, W: 0, H: 20}},    // the caret after the soft wrap
		{7, 1, platform.Rect{X: 120, Y: 70, W: 0, H: 20}},    // the newline
		{9, 0, platform.Rect{X: 110, Y: 90, W: 0, H: 20}},    // the end
		{50, 10, platform.Rect{X: 110, Y: 90, W: 0, H: 20}},  // past it
		{8, 100, platform.Rect{X: 100, Y: 90, W: 10, H: 20}}, // clamped
	} {
		for _, v := range inWindow(t, n) {
			if got := v.textFrame(v.node(n.ID), c.loc, c.n); got != c.want {
				t.Errorf("frame for %d+%d = %v, want %v", c.loc, c.n, got, c.want)
			}
		}
	}
	for _, c := range []struct {
		x, y float32
		want rng
	}{{115, 60, rng{1, 2, true}}, {105, 75, rng{5, 1, true}}, {112, 95, rng{8, 1, true}}, {0, 0, rng{0, 1, true}}} {
		for _, v := range inWindow(t, n) {
			loc, l, ok := v.textRangeAt(v.node(n.ID), c.x, c.y)
			if got := (rng{loc, l, ok}); got != c.want {
				t.Errorf("range at %g, %g = %v, want %v", c.x, c.y, got, c.want)
			}
		}
	}
	for u, want := range map[int]rng{0: {0, 1, true}, 1: {1, 2, true}, 2: {1, 2, true}, 8: {8, 1, true}, 9: {}, -1: {}} {
		loc, l, ok := textRangeForIndex(&n, u)
		if got := (rng{loc, l, ok}); got != want {
			t.Errorf("range for index %d = %v, want %v", u, got, want)
		}
	}
	// A cluster of several code points is one character.
	flag := txt(1, "🇨🇴!")
	flag.Layout = platform.FixedAccessText([]platform.AccessLine{{End: 3}}, [][]platform.AccessChar{{{End: 2}, {Start: 2, End: 3}}})
	if loc, l, ok := textRangeForIndex(&flag, 2); loc != 0 || l != 4 || !ok {
		t.Errorf("range for index 2 of a flag = %d+%d %v, want 0+4", loc, l, ok)
	}

	// The caret of a field: its line on the screen.
	f := platform.AccessNode{Role: "textbox", Value: n.Text, Layout: n.Layout, HasSelection: true}
	for cp, want := range map[int]int{0: 0, 3: 0, 4: 1, 6: 1, 7: 2, 8: 2} {
		f.Selection = platform.AccessSelection{Anchor: 0, Focus: cp}
		if got := insertionLine(&f); got != want {
			t.Errorf("insertion line at %d = %d, want %d", cp, got, want)
		}
	}

	// Without a layout: the newlines and the element's frame.
	n.Layout, f.Layout = nil, nil
	if got := textLineForIndex(&n, 6); got != 0 {
		t.Errorf("without a layout, line for index 6 = %d, want 0", got)
	}
	if loc, l, ok := textRangeForLine(&n, 0); loc != 0 || l != 8 || !ok {
		t.Errorf("without a layout, range for line 0 = %d+%d %v, want 0+8", loc, l, ok)
	}
	for _, v := range inWindow(t, n) {
		if got := v.textFrame(v.node(n.ID), 1, 2); got != n.Bounds {
			t.Errorf("without a layout, frame = %v, want the element's", got)
		}
		if _, _, ok := v.textRangeAt(v.node(n.ID), 115, 60); ok {
			t.Errorf("without a layout there is a range for a position")
		}
	}
	if loc, l, ok := textRangeForIndex(&n, 2); loc != 1 || l != 2 || !ok {
		t.Errorf("without a layout, range for index 2 = %d+%d %v, want 1+2", loc, l, ok)
	}
	f.Selection.Focus = 8
	if got := insertionLine(&f); got != 1 {
		t.Errorf("without a layout, insertion line = %d, want 1", got)
	}
}

// countedText counts the times its lines are asked for.
type countedText struct{ n *int }

func (c countedText) Lines() []platform.AccessLine        { *c.n++; return []platform.AccessLine{{End: 1}} }
func (c countedText) Chars(int) []platform.AccessChar     { *c.n++; return nil }
func (c countedText) Same(platform.AccessTextSource) bool { return false }

// TestAXTextLazy: an update, its notifications and the attribute names ask no
// layout for its lines: only a query about them does.
func TestAXTextLazy(t *testing.T) {
	asked := 0
	root := platform.AccessNode{ID: 1, Kind: platform.AccessRoot, Children: ids{2, 3}}
	a := txt(2, "x")
	a.Layout = platform.NewAccessTextLayout(countedText{&asked})
	f := el(3, "textbox", "Name")
	f.Value, f.HasSelection, f.Layout = "x", true, platform.NewAccessTextLayout(countedText{&asked})
	v1 := newAXTree(applyTree(t, nil, platform.AccessUpdate{Nodes: []platform.AccessNode{root, a, f}, Root: 1, Focus: 3}))
	f.Selection.Focus, f.Layout = 1, platform.NewAccessTextLayout(countedText{&asked})
	u := platform.AccessUpdate{Nodes: []platform.AccessNode{f}, Root: 1, Focus: 3}
	v2 := updateAXTree(v1, applyTree(t, v1.tree, u), ids{3}, nil)
	axNotes(v1, v2, &u)
	for _, id := range (ids{2, 3}) {
		axAttributeNames(v2, v2.node(id))
		axParamAttributeNames(v2, v2.node(id))
	}
	if asked != 0 {
		t.Errorf("the lines were computed %d times before anyone asked for them", asked)
	}
	if textLineForIndex(v2.node(3), 0); asked != 1 {
		t.Errorf("a line for an index computed %d times, want 1", asked)
	}
}

func TestAXTextAttrs(t *testing.T) {
	root := platform.AccessNode{ID: 1, Kind: platform.AccessRoot, Language: "en", Children: ids{2, 3}}
	red, white := color.NRGBA{R: 255, A: 255}, color.NRGBA{R: 255, G: 255, B: 255, A: 255}
	a := txt(2, "hola")
	a.Language = "es"
	a.Style = &platform.AccessTextStyle{Family: "Inter", Size: 14, Weight: 700, Italic: true, Underline: true, Strikethrough: true,
		Color: red, Background: white}
	v := newAXTree(applyTree(t, nil, platform.AccessUpdate{Nodes: []platform.AccessNode{root, a, txt(3, "hi")}, Root: 1, Focus: 1}))
	want := axTextAttrs{styled: true, family: "Inter", size: 14, bold: true, italic: true, underline: true, strike: true,
		fg: red, bg: white, language: "es"}
	if got := v.textAttrs(v.node(2)); got != want {
		t.Errorf("attributes = %+v, want %+v", got, want)
	}
	if got, want := v.textAttrs(v.node(3)), (axTextAttrs{language: "en"}); got != want {
		t.Errorf("attributes without a style = %+v, want %+v", got, want)
	}
	a.Style = &platform.AccessTextStyle{Weight: 600}
	if v.textAttrs(&a).bold {
		t.Errorf("weight 600 is bold")
	}
}

func TestAXSetValue(t *testing.T) {
	acts := platform.AccessActionsOf
	const inc, dec, set, num = platform.AccessActionIncrement, platform.AccessActionDecrement,
		platform.AccessActionSetValue, platform.AccessActionSetNumber
	at30 := platform.AccessRange{Now: 30, HasNow: true}
	number := func(f float64) axValue { return axValue{kind: axNumberValue, num: f} }
	str := func(s string) axValue { return axValue{kind: axStringValue, str: s} }
	for _, c := range []struct {
		name string
		n    platform.AccessNode
		val  axValue
		want platform.AccessActionEvent // no action: refused
	}{
		{"slider", platform.AccessNode{Role: "slider", Range: at30, Actions: acts(inc, dec, num)}, number(72.5), platform.AccessActionEvent{Action: num, Number: 72.5}},
		{"slider, text", platform.AccessNode{Role: "slider", Range: at30, Actions: acts(inc, dec, num)}, str(" 40 "), platform.AccessActionEvent{Action: num, Number: 40}},
		{"slider, not a number", platform.AccessNode{Role: "slider", Range: at30, Actions: acts(num)}, str("loud"), platform.AccessActionEvent{}},
		{"splitter", platform.AccessNode{Role: "separator", Range: at30, Actions: acts(num)}, number(10), platform.AccessActionEvent{Action: num, Number: 10}},
		{"steps up", platform.AccessNode{Role: "slider", Range: at30, Actions: acts(inc, dec)}, number(72), platform.AccessActionEvent{Action: inc}},
		{"steps down", platform.AccessNode{Role: "slider", Range: at30, Actions: acts(inc, dec)}, number(1), platform.AccessActionEvent{Action: dec}},
		{"already there", platform.AccessNode{Role: "slider", Range: at30, Actions: acts(inc, dec)}, number(30), platform.AccessActionEvent{}},
		{"at the end", platform.AccessNode{Role: "slider", Range: at30, Actions: acts(dec)}, number(72), platform.AccessActionEvent{}},
		{"progress", platform.AccessNode{Role: "progressbar", Range: at30}, number(1), platform.AccessActionEvent{}},
		{"field", platform.AccessNode{Role: "textbox", Actions: acts(set)}, str("hi"), platform.AccessActionEvent{Action: set, Value: "hi"}},
		{"field, number", platform.AccessNode{Role: "textbox", Actions: acts(set)}, number(1), platform.AccessActionEvent{}},
		{"read only", platform.AccessNode{Role: "textbox", States: platform.AccessReadOnly, Actions: acts(set)}, str("hi"), platform.AccessActionEvent{}},
		{"number field, text", platform.AccessNode{Role: "spinbutton", HasSelection: true, Range: at30, Actions: acts(set, num)}, str("12"), platform.AccessActionEvent{Action: set, Value: "12"}},
		{"number field", platform.AccessNode{Role: "spinbutton", HasSelection: true, Range: at30, Actions: acts(set, num)}, number(12), platform.AccessActionEvent{Action: num, Number: 12}},
		{"other object", platform.AccessNode{Role: "slider", Range: at30, Actions: acts(num)}, axValue{}, platform.AccessActionEvent{}},
	} {
		c.n.ID, c.want.Node = 7, 7
		got, ok := axSetValue(&c.n, c.val)
		if ok != (c.want.Action != 0) || ok && got != c.want {
			t.Errorf("%s: %+v, %v; want %+v", c.name, got, ok, c.want)
		}
	}
	for _, c := range []struct {
		n    platform.AccessNode
		want bool
	}{
		{platform.AccessNode{Role: "slider", Range: at30, Actions: acts(num)}, true},
		{platform.AccessNode{Role: "slider", Range: at30, Actions: acts(inc)}, true},
		{platform.AccessNode{Role: "progressbar", Range: at30}, false},
		{platform.AccessNode{Role: "button", Actions: acts(platform.AccessActionDefault)}, false},
	} {
		if got := axSettable(newAXTree(nil), &c.n, "AXValue"); got != c.want {
			t.Errorf("AXValue of %s %v can be set: %v, want %v", c.n.Role, c.n.Actions, got, c.want)
		}
	}
}

// relationTree is a form: a label with one text (10), one with two (12), an
// error in a layout div (20), a combobox with a list, and a field (5) named
// by the first label with that error.
func relationTree() []platform.AccessNode {
	root := platform.AccessNode{ID: 1, Kind: platform.AccessRoot, Children: ids{10, 12, 20, 5, 6, 7, 8, 30}}
	label, two := el(10, "generic", "", 11), el(12, "label", "", 13, 14)
	div := el(20, "generic", "", 21)
	field := el(5, "textbox", "Work email")
	field.LabelledBy, field.DescribedBy, field.ErrorMessage = ids{10}, 20, 20
	field.States, field.KeyShortcuts = platform.AccessInvalid, "Meta+E  Alt+Shift+e"
	both := el(6, "textbox", "First name")
	both.LabelledBy, both.DescribedBy, both.ErrorMessage = ids{12}, 99, 99 // 99 is not in the tree
	check := el(7, "checkbox", "Work email")
	check.LabelledBy = ids{10}
	combo := el(8, "combobox", "Fruit")
	combo.HasSelection, combo.Controls, combo.ActiveDescendant = true, 30, 32
	list := el(30, "listbox", "", 31, 32)
	apple := el(31, "option", "Apple")
	apple.Current = "true"
	return []platform.AccessNode{root, label, txt(11, " Work \n email "), two, txt(13, "First"), txt(14, "name"), div, txt(21, "Not an address"),
		field, both, check, combo, list, apple, el(32, "option", "Pear", 33), txt(33, "Pear")}
}

func TestAXRelations(t *testing.T) {
	v := newAXTree(applyTree(t, nil, platform.AccessUpdate{Nodes: relationTree(), Root: 1, Focus: 8}))
	for id, want := range map[platform.AccessID]platform.AccessID{5: 11, 6: 0, 7: 0, 8: 0} {
		if got := v.titleElement(v.node(id)); got != want {
			t.Errorf("title element of %d = %d, want %d", id, got, want)
		}
	}
	// The name is in one attribute.
	for id, want := range map[platform.AccessID]string{5: "", 6: "First name", 7: "Work email", 31: ""} {
		if got := v.label(v.node(id)); got != want {
			t.Errorf("label of %d = %q, want %q", id, got, want)
		}
	}
	if got := axValueOf(v.node(31)); got != (axValue{kind: axStringValue, str: "Apple"}) {
		t.Errorf("value of an option = %+v, want its name", got)
	}
	for _, c := range []struct {
		id   platform.AccessID
		name string
		want ids
	}{{5, "AXErrorMessageElements", ids{21}}, {5, "AXDescribedBy", ids{21}}, {6, "AXErrorMessageElements", nil},
		{6, "AXDescribedBy", nil}, {8, "AXActiveElement", ids{32}}, {5, "AXActiveElement", nil}} {
		if got := axWebNodes(v, v.node(c.id), c.name); !slices.Equal(got, c.want) {
			t.Errorf("%s of %d = %v, want %v", c.name, c.id, got, c.want)
		}
	}
	if got := v.stand(one(v.node(8).Controls)); !slices.Equal(got, ids{30}) {
		t.Errorf("linked elements of the combobox = %v, want the list", got)
	}
	if got := v.focus(); got != 32 {
		t.Errorf("the focus is on %d, want the active descendant 32", got)
	}
	for id, want := range map[platform.AccessID]string{
		5:  "AXTitleUIElement AXInvalid AXKeyShortcutsValue AXDescribedBy AXErrorMessageElements",
		6:  "AXDescription",
		8:  "AXDescription AXLinkedUIElements AXActiveElement",
		31: "AXARIACurrent",
	} {
		names := axAttributeNames(v, v.node(id))
		var got []string
		for _, n := range names {
			switch n {
			case "AXDescription", "AXTitleUIElement", "AXLinkedUIElements", "AXInvalid", "AXKeyShortcutsValue", "AXDescribedBy",
				"AXErrorMessageElements", "AXActiveElement", "AXARIACurrent", "AXLanguage", "AXSortDirection":
				got = append(got, n)
			}
		}
		if strings.Join(got, " ") != want {
			t.Errorf("attributes of %d: %v, want %s", id, got, want)
		}
	}
	if got := axWebText(v, v.node(5), "AXKeyShortcutsValue"); got != "Command+E Option+Shift+e" {
		t.Errorf("key shortcuts = %q", got)
	}
	header := el(1, "columnheader", "Name")
	header.Sort = "descending"
	if allowed, _ := axAllows(v, &header, axSelSortDirection); !allowed {
		t.Errorf("a sorted header has no sort direction")
	}
	if d, s := axSort(&header); d != 2 || s != "AXDescendingSortDirection" {
		t.Errorf("descending = %d %s", d, s)
	}
}

// TestAXFocusNotes: the active descendant moves the focus of the AT, and so
// does losing it.
func TestAXFocusNotes(t *testing.T) {
	nodes := relationTree()
	v := newAXTree(applyTree(t, nil, platform.AccessUpdate{Nodes: nodes, Root: 1, Focus: 8}))
	combo, field := nodes[11], nodes[8]
	step := func(want string, u platform.AccessUpdate) {
		t.Helper()
		u.Root, u.Focus = 1, 8
		var changed ids
		for i := range u.Nodes {
			changed = append(changed, u.Nodes[i].ID)
		}
		next, removed, err := v.tree.Apply(&u)
		if err != nil {
			t.Fatal(err)
		}
		cur := updateAXTree(v, next, changed, removed)
		if got := noteStrings(axNotes(v, cur, &u)); got != want {
			t.Errorf("notes %q, want %q", got, want)
		}
		v = cur
	}
	combo.ActiveDescendant = 31
	step("AXFocusedUIElementChanged 31", platform.AccessUpdate{Nodes: []platform.AccessNode{combo}})
	combo.ActiveDescendant = 0
	step("AXFocusedUIElementChanged 8", platform.AccessUpdate{Nodes: []platform.AccessNode{combo}})
	field.States, field.Current = 0, "page"
	step("AXInvalidStatusChanged 5; AXCurrentStateChanged 5", platform.AccessUpdate{Nodes: []platform.AccessNode{field}})

	// The selection of the static text, from the middle of 13 to 21.
	at := func(id platform.AccessID, o int) platform.AccessTextPosition {
		return platform.AccessTextPosition{Node: id, Offset: o}
	}
	step("AXSelectedTextChanged 21; AXSelectedTextChanged 13", platform.AccessUpdate{
		Selection: platform.AccessTextRange{Anchor: at(13, 2), Focus: at(21, 3)}})
	for id, want := range map[platform.AccessID][2]int{13: {2, 3}, 14: {0, 4}, 21: {0, 3}} {
		loc, n, ok := v.textSelection(v.node(id))
		if [2]int{loc, n} != want || !ok {
			t.Errorf("selection of %d = %d+%d %v, want %v", id, loc, n, ok, want)
		}
	}
	if _, _, ok := v.textSelection(v.node(11)); ok {
		t.Errorf("a text before the selection has some of it")
	}
	step("", platform.AccessUpdate{Selection: v.tree.Selection()})
	step("AXSelectedTextChanged 13", platform.AccessUpdate{Selection: platform.AccessTextRange{Anchor: at(13, 0), Focus: at(13, 1)}})
	step("AXSelectedTextChanged 13", platform.AccessUpdate{})

	// An AT sets it with the root's action.
	if ok, _ := axAllows(v, v.node(13), axSelSetSelectedRange); ok {
		t.Error("a text's selection can be set without the root's action")
	}
	root := nodes[0]
	root.Actions = platform.AccessActionsOf(platform.AccessActionSetSelection)
	step("", platform.AccessUpdate{Nodes: []platform.AccessNode{root}})
	if ok, _ := axAllows(v, v.node(13), axSelSetSelectedRange); !ok {
		t.Error("a text's selection cannot be set")
	}
	want := platform.AccessActionEvent{Node: 1, Action: platform.AccessActionSetSelection, Range: platform.AccessTextRange{Anchor: at(13, 1), Focus: at(13, 3)}}
	if e := v.selectText(v.node(13), 1, 2); e != want {
		t.Errorf("setting a text's selection asks for %+v, want %+v", e, want)
	}
}

func TestAXOutlineRows(t *testing.T) {
	root := platform.AccessNode{ID: 1, Kind: platform.AccessRoot, Children: ids{2, 10, 20}}
	row := func(id platform.AccessID, level int) platform.AccessNode {
		n := el(id, "row", "")
		n.Level = level
		return n
	}
	nodes := []platform.AccessNode{root,
		el(2, "treegrid", "Files", 3, 4, 5, 6), row(3, 1), row(4, 2), row(5, 3), row(6, 2),
		el(10, "tree", "", 11, 14), el(11, "treeitem", "a", 12), el(12, "group", "", 13), el(13, "treeitem", "b"), el(14, "treeitem", "c"),
		el(20, "grid", "", 21), row(21, 0)}
	v := newAXTree(applyTree(t, nil, platform.AccessUpdate{Nodes: nodes, Root: 1, Focus: 1}))
	for _, c := range []struct {
		id, by platform.AccessID
		level  int
		rows   ids
	}{{3, 0, 1, ids{4, 6}}, {4, 3, 2, ids{5}}, {5, 4, 3, nil}, {6, 3, 2, nil}, {11, 0, 1, ids{13}}, {13, 11, 2, nil}, {14, 0, 1, nil}} {
		if !v.outlineRow(v.node(c.id)) {
			t.Errorf("%d is not a row of an outline", c.id)
		}
		if l, by, rows := v.rowLevel(c.id), v.disclosedBy(c.id), v.disclosedRows(c.id); l != c.level || by != c.by || !slices.Equal(rows, c.rows) {
			t.Errorf("row %d: level %d by %d rows %v, want %d %d %v", c.id, l, by, rows, c.level, c.by, c.rows)
		}
	}
	if v.outlineRow(v.node(21)) {
		t.Errorf("a grid's row is an outline's")
	}
}

func TestAXPickDescription(t *testing.T) {
	for _, c := range []struct{ own, role, subrole, system, base, want string }{
		{"", "AXButton", "", "botón", "botón", "botón"},
		{"tab", "AXRadioButton", "AXTabButton", "pestaña", "botón de radio", "pestaña"},
		{"main", "AXGroup", "AXLandmarkMain", "grupo", "grupo", "main"},
		{"main", "AXGroup", "AXLandmarkMain", "AXLandmarkMain", "grupo", "main"},
		{"main", "AXGroup", "AXLandmarkMain", "", "", "main"},
		{"heading", "AXHeading", "", "AXHeading", "AXHeading", "heading"},
		{"heading", "AXHeading", "", "encabezado", "encabezado", "encabezado"},
		{"separator", "AXSplitter", "", "divisor", "divisor", "separator"},
	} {
		if got := axPickDescription(c.own, c.role, c.subrole, c.system, c.base); got != c.want {
			t.Errorf("%+v: got %q", c, got)
		}
	}
}

// axTextTree is a paragraph (2) whose text (3) has the lines and the boxes of
// wrapped, a style and a language; a slider (6) that takes a number and has
// the text of a label (4, 5) as its name; a field (7) with an error (8, 10);
// and a sorted header (9).
func axTextTree() platform.AccessUpdate {
	root := platform.AccessNode{ID: 1, Kind: platform.AccessRoot, Language: "en", Children: []platform.AccessID{2, 4, 6, 7, 8, 9}}
	para := el(2, "paragraph", "", 3)
	para.Bounds = platform.Rect{X: 100, Y: 50, W: 60, H: 60}
	text := txt(3, "a😀b cd\ne")
	text.Bounds, text.Layout, text.Language = platform.Rect{X: 100, Y: 50, W: 35, H: 60}, wrapped(), "es"
	text.Style = &platform.AccessTextStyle{Family: "Inter", Size: 14, Weight: 700, Underline: true,
		Color: color.NRGBA{R: 255, A: 255}, Background: color.NRGBA{R: 255, G: 255, B: 255, A: 255}}
	slider := el(6, "slider", "Volume")
	slider.LabelledBy, slider.Controls, slider.KeyShortcuts = []platform.AccessID{4}, 8, "Meta+V"
	slider.Range = platform.AccessRange{Now: 30, HasNow: true, HasMin: true, Max: 100, HasMax: true}
	slider.Actions = platform.AccessActionsOf(platform.AccessActionIncrement, platform.AccessActionDecrement, platform.AccessActionSetNumber)
	field := el(7, "textbox", "Email")
	field.Value, field.States, field.ErrorMessage = "x", platform.AccessInvalid, 8
	header := el(9, "columnheader", "Date")
	header.Sort, header.Current = "ascending", "page"
	return platform.AccessUpdate{Nodes: []platform.AccessNode{root, para, text, el(4, "generic", "", 5), txt(5, "Volume"),
		slider, field, el(8, "paragraph", "", 10), txt(10, "Not an address"), header}, Root: 1, Focus: 1}
}

// TestAXTextTree checks what TestAccessibilityText, which runs on macOS alone,
// expects of the tree.
func TestAXTextTree(t *testing.T) {
	u := axTextTree()
	v := newAXTree(applyTree(t, nil, u))
	if got := v.kids(1); !slices.Equal(got, ids{2, 5, 6, 7, 8, 9}) {
		t.Errorf("children %v", got)
	}
	if got := v.titleElement(v.node(6)); got != 5 {
		t.Errorf("title element %d, want 5", got)
	}
	sel := platform.AccessUpdate{Root: 1, Focus: 1, Selection: platform.AccessTextRange{
		Anchor: platform.AccessTextPosition{Node: 3, Offset: 1}, Focus: platform.AccessTextPosition{Node: 3, Offset: 3}}}
	next := updateAXTree(v, applyTree(t, v.tree, sel), nil, nil)
	if got := noteStrings(axNotes(v, next, &sel)); got != "AXSelectedTextChanged 3" {
		t.Errorf("notes %q", got)
	}
	if loc, n, _ := next.textSelection(next.node(3)); loc != 1 || n != 3 || u16Slice(next.node(3).Text, loc, n) != "😀b" {
		t.Errorf("selection %d+%d", loc, n)
	}
}
