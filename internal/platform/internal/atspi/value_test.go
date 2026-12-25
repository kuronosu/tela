//go:build linux

package atspi

import (
	"math"
	"testing"

	"github.com/godbus/dbus/v5"

	"github.com/kuronosu/tela/internal/platform"
)

// TestBridgeSetValue: setting Value.CurrentValue sets the number of a widget
// that takes one, and steps another toward it.
func TestBridgeSetValue(t *testing.T) {
	h, w, _, _, a := activate(t)
	slider := func(id platform.AccessID, acts ...platform.AccessAction) platform.AccessNode {
		n := el(id, "slider", "Volume")
		n.Range = platform.AccessRange{Now: 40, Max: 100, HasNow: true, HasMin: true, HasMax: true}
		n.Actions = platform.AccessActionsOf(acts...)
		return n
	}
	replaceTree(t, w, platform.AccessUpdate{Root: 1, Focus: 1, Nodes: []platform.AccessNode{
		{ID: 1, Kind: platform.AccessRoot, Children: []platform.AccessID{2, 3, 4}},
		slider(2, platform.AccessActionIncrement, platform.AccessActionDecrement, platform.AccessActionSetNumber),
		slider(3, platform.AccessActionIncrement, platform.AccessActionDecrement), slider(4)}})
	set := func(id platform.AccessID, v float64) error {
		return a.call(pathOf(w, id), propsIface+".Set", []any{ifaceValue, "CurrentValue", dbus.MakeVariant(v)})
	}
	for _, c := range []struct {
		id   platform.AccessID
		v    float64
		want platform.AccessActionEvent
	}{
		{2, 72.5, platform.AccessActionEvent{Node: 2, Action: platform.AccessActionSetNumber, Number: 72.5}},
		{3, 72.5, platform.AccessActionEvent{Node: 3, Action: platform.AccessActionIncrement}},
		{3, 7, platform.AccessActionEvent{Node: 3, Action: platform.AccessActionDecrement}},
	} {
		if err := set(c.id, c.v); err != nil {
			t.Errorf("setting node %d to %g: %v", c.id, c.v, err)
			continue
		}
		if d := h.next("the action"); d.e != c.want {
			t.Errorf("setting node %d to %g sent %+v, want %+v", c.id, c.v, d.e, c.want)
		}
	}
	if set(4, 50) == nil {
		t.Error("a slider without actions took a value")
	}
	if set(2, math.Inf(1)) == nil {
		t.Error("a slider took an infinite value")
	}
}

// A spinbutton with no number has no Value interface, whose CurrentValue would be 0.
func TestEmptySpinbutton(t *testing.T) {
	n := el(2, "spinbutton", "Age")
	if rangeWidget(&n) {
		t.Error("an empty spinbutton has the Value interface")
	}
	n.Range = platform.AccessRange{HasNow: true}
	if !rangeWidget(&n) {
		t.Error("a spinbutton at 0 has no Value interface")
	}
}

// The ID of the app is AccessibleId and, as Chromium does, the attribute "id".
func TestBridgeAutomationID(t *testing.T) {
	_, w, _, _, a := activate(t)
	n := el(2, "button", "Save")
	n.AutomationID = "save"
	replaceTree(t, w, platform.AccessUpdate{Root: 1, Focus: 1, Nodes: []platform.AccessNode{
		{ID: 1, Kind: platform.AccessRoot, Children: []platform.AccessID{2, 3}}, n, el(3, "button", "Close")}})
	for id, want := range map[platform.AccessID]string{2: "save", 3: ""} {
		p := pathOf(w, id)
		var got dbus.Variant
		if err := a.call(p, propsIface+".Get", []any{ifaceAccessible, "AccessibleId"}, &got); err != nil {
			t.Fatal(err)
		}
		if attr := a.attributes(p)["id"]; got.Value() != want || attr != want {
			t.Errorf("node %d has the AccessibleId %v and the attribute %q, want %q", id, got, attr, want)
		}
	}
}

// TestBridgeSelection: the selected items of a container are those of its
// groups too, not those of another container in it, and clearing the
// selection clicks each.
func TestBridgeSelection(t *testing.T) {
	h, w, _, _, a := activate(t)
	option := func(id platform.AccessID, on platform.AccessToggle) platform.AccessNode {
		n := el(id, "option", "Option")
		n.Selected, n.Actions = on, platform.AccessActionsOf(platform.AccessActionDefault)
		return n
	}
	list := func(multi platform.AccessStates) platform.AccessUpdate {
		box := el(2, "listbox", "Files", 3, 4, 8)
		box.States = multi
		return platform.AccessUpdate{Root: 1, Focus: 1, Nodes: []platform.AccessNode{
			{ID: 1, Kind: platform.AccessRoot, Children: []platform.AccessID{2}}, box,
			option(3, platform.ToggleTrue), el(4, "group", "More", 5, 6), option(5, platform.ToggleFalse), option(6, platform.ToggleTrue),
			el(8, "listbox", "Inner", 9), option(9, platform.ToggleTrue)}}
	}
	replaceTree(t, w, list(platform.AccessMultiSelectable))
	box := pathOf(w, 2)
	if n := a.prop(box, ifaceSelection, "NSelectedChildren"); n != int32(2) {
		t.Errorf("%v selected", n)
	}
	var second ref
	a.must(box, ifaceSelection+".GetSelectedChild", []any{int32(1)}, &second)
	if second.Path != pathOf(w, 6) {
		t.Errorf("the second selected is %v", second)
	}
	var ok bool
	a.must(box, ifaceSelection+".SelectAll", nil, &ok)
	if ok {
		t.Error("SelectAll answered true for a container without the action")
	}
	a.must(box, ifaceSelection+".ClearSelection", nil, &ok)
	if !ok {
		t.Fatal("ClearSelection answered false")
	}
	for _, id := range []platform.AccessID{3, 6} {
		if d := h.next("a click"); d.e != (platform.AccessActionEvent{Node: id, Action: platform.AccessActionDefault}) {
			t.Errorf("ClearSelection sent %+v, want a click on %d", d.e, id)
		}
	}
	// One that keeps an item selected has nothing to clear it with.
	replaceTree(t, w, list(0))
	a.must(box, ifaceSelection+".ClearSelection", nil, &ok)
	if ok {
		t.Error("ClearSelection of a single selection answered true")
	}
}

// TestBridgeSelectionActions: each method of Selection asks for the action
// that the item or the container lists, never for a click that would open the
// item or undo what is selected.
func TestBridgeSelectionActions(t *testing.T) {
	const click, sel, add, rem, all, clr = platform.AccessActionDefault, platform.AccessActionSelect, platform.AccessActionAddToSelection,
		platform.AccessActionRemoveFromSelection, platform.AccessActionSelectAll, platform.AccessActionClearSelection
	h, w, _, _, a := activate(t)
	item := func(id platform.AccessID, on platform.AccessToggle, acts ...platform.AccessAction) platform.AccessNode {
		n := el(id, "option", "Option")
		n.Selected, n.Actions = on, platform.AccessActionsOf(acts...)
		return n
	}
	on, off := platform.ToggleTrue, platform.ToggleFalse
	files := el(2, "listbox", "Files", 10, 11)
	files.States, files.Actions = platform.AccessMultiSelectable, platform.AccessActionsOf(all, clr)
	one := el(3, "listbox", "One", 12, 13)
	tabs := el(4, "tablist", "Tabs", 14, 15)
	needs := el(5, "listbox", "One at least", 16, 17)
	needs.States, needs.Actions = platform.AccessMultiSelectable, platform.AccessActionsOf(all)
	replaceTree(t, w, platform.AccessUpdate{Root: 1, Focus: 1, Nodes: []platform.AccessNode{
		{ID: 1, Kind: platform.AccessRoot, Children: []platform.AccessID{2, 3, 4, 5}}, files, one, tabs, needs,
		item(10, on, click, sel, add, rem), item(11, off, click, sel, add, rem),
		item(12, on, click, sel), item(13, off, click, sel),
		item(14, on, click), item(15, off, click),
		item(16, on, click, sel, add), item(17, on, click, sel, add, rem)}})
	for _, c := range []struct {
		box    platform.AccessID
		method string
		i      int // -1: no argument
		want   bool
		node   platform.AccessID // 0: no action
		action platform.AccessAction
	}{
		{2, "SelectAll", -1, true, 2, all},
		{2, "ClearSelection", -1, true, 2, clr},
		{2, "SelectChild", 1, true, 11, add},
		{2, "SelectChild", 0, true, 0, 0},
		{2, "DeselectChild", 0, true, 10, rem},
		{2, "DeselectChild", 1, false, 0, 0},
		{2, "DeselectSelectedChild", 0, true, 10, rem},
		{2, "DeselectSelectedChild", 1, false, 0, 0},
		{2, "SelectChild", 9, false, 0, 0},
		{3, "SelectAll", -1, false, 0, 0},
		{3, "SelectChild", 1, true, 13, sel},
		{3, "SelectChild", 0, true, 0, 0},
		{3, "DeselectChild", 0, false, 0, 0},
		{3, "ClearSelection", -1, false, 0, 0},
		{4, "SelectChild", 1, true, 15, click},
		{4, "SelectChild", 0, true, 0, 0},
		{4, "DeselectChild", 0, false, 0, 0},
		{5, "ClearSelection", -1, false, 0, 0},
		{5, "DeselectSelectedChild", 0, false, 0, 0},
		{5, "DeselectSelectedChild", 1, true, 17, rem},
	} {
		var args []any
		if c.i >= 0 {
			args = []any{int32(c.i)}
		}
		var got bool
		a.must(pathOf(w, c.box), ifaceSelection+"."+c.method, args, &got)
		if got != c.want {
			t.Errorf("%s(%d) of %d answered %v", c.method, c.i, c.box, got)
		}
		if c.node != 0 {
			h.expect(platform.AccessActionEvent{Node: c.node, Action: c.action})
		}
	}
	h.expectNone()
}

// TestBridgeClipboard: EditableText acts on the range it is given, with the
// clipboard's actions, and answers whether the field can.
func TestBridgeClipboard(t *testing.T) {
	const cut, cp, paste, del, all, set = platform.AccessActionCut, platform.AccessActionCopy, platform.AccessActionPaste,
		platform.AccessActionDelete, platform.AccessActionSelectAll, platform.AccessActionSetValue
	h, w, _, _, a := activate(t)
	field := func(id platform.AccessID, value string, st platform.AccessStates, acts ...platform.AccessAction) platform.AccessNode {
		n := el(id, "textbox", "Field")
		n.Value, n.States, n.Actions = value, st, platform.AccessActionsOf(acts...)
		n.HasSelection = true
		return n
	}
	replaceTree(t, w, platform.AccessUpdate{Root: 1, Focus: 1, Nodes: []platform.AccessNode{
		{ID: 1, Kind: platform.AccessRoot, Children: []platform.AccessID{2, 3, 4, 5}},
		field(2, "año nuevo", 0, cut, cp, paste, del, all, set),
		field(3, "read only", platform.AccessReadOnly, cp, all),
		field(4, "\u2022\u2022\u2022", platform.AccessProtected, paste, del, all, set),
		field(5, "plain", 0, set)}})
	type e = platform.AccessActionEvent
	on := func(id platform.AccessID, act platform.AccessAction, s, end int) e {
		return e{Node: id, Action: act, HasSelection: true, Selection: platform.AccessSelection{Anchor: s, Focus: end}}
	}
	for _, c := range []struct {
		id     platform.AccessID
		method string
		args   []any
		want   bool
		event  e // Node 0: none
	}{
		{2, "CutText", []any{int32(1), int32(3)}, true, on(2, cut, 1, 3)},
		{2, "DeleteText", []any{int32(4), int32(-1)}, true, on(2, del, 4, 9)},
		{2, "PasteText", []any{int32(4)}, true, on(2, paste, 4, 4)},
		{2, "PasteText", []any{int32(99)}, true, on(2, paste, 9, 9)},
		// The length counts bytes: "é" is two, and half of one is none.
		{2, "InsertText", []any{int32(3), "é!", int32(2)}, true, e{Node: 2, Action: set, Value: "añoé nuevo"}},
		{2, "InsertText", []any{int32(3), "xé", int32(2)}, true, e{Node: 2, Action: set, Value: "añox nuevo"}},
		{2, "InsertText", []any{int32(0), "é!", int32(-1)}, true, e{Node: 2, Action: set, Value: "é!año nuevo"}},
		{3, "CutText", []any{int32(0), int32(4)}, false, e{}},
		{3, "DeleteText", []any{int32(0), int32(4)}, false, e{}},
		{3, "PasteText", []any{int32(0)}, false, e{}},
		{3, "SetTextContents", []any{"x"}, false, e{}},
		{3, "InsertText", []any{int32(0), "x", int32(1)}, false, e{}},
		{4, "CutText", []any{int32(0), int32(2)}, false, e{}},
		{4, "DeleteText", []any{int32(0), int32(2)}, true, on(4, del, 0, 2)},
		{4, "PasteText", []any{int32(3)}, true, on(4, paste, 3, 3)},
		{4, "InsertText", []any{int32(0), "x", int32(1)}, false, e{}},
		{4, "SetTextContents", []any{"secret"}, true, e{Node: 4, Action: set, Value: "secret"}},
		{5, "DeleteText", []any{int32(0), int32(2)}, true, e{Node: 5, Action: set, Value: "ain"}},
	} {
		var got bool
		a.must(pathOf(w, c.id), ifaceEditableText+"."+c.method, c.args, &got)
		if got != c.want {
			t.Errorf("%s%v of %d answered %v", c.method, c.args, c.id, got)
		}
		if c.event.Node != 0 {
			h.expect(c.event)
		}
	}
	// CopyText answers nothing, whether it copies or not.
	for _, id := range []platform.AccessID{2, 3, 4} {
		call := a.conn.Object(a.app, pathOf(w, id)).Call(ifaceEditableText+".CopyText", 0, int32(5), int32(0))
		if call.Err != nil || len(call.Body) != 0 {
			t.Errorf("CopyText of %d answered %v, %v", id, call.Body, call.Err)
		}
		if id != 4 {
			h.expect(on(id, cp, 0, 5))
		}
	}
	h.expectNone()
}
