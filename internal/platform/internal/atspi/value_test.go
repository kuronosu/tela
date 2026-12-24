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
		t.Error("SelectAll answered true: the tree has no action for it")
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

// replaceTree gives the window a whole tree and waits for the worker.
func replaceTree(t *testing.T, w *Window, u platform.AccessUpdate) {
	t.Helper()
	w.Update(u)
	eventually(t, "the tree", func() bool { return w.snap.Load().view.tree == w.tree })
}

func pathOf(w *Window, id platform.AccessID) dbus.ObjectPath {
	return w.objectPath(&vnode{n: &platform.AccessNode{ID: id}})
}
