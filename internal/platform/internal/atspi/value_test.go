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

// replaceTree gives the window a whole tree and waits for the worker.
func replaceTree(t *testing.T, w *Window, u platform.AccessUpdate) {
	t.Helper()
	w.Update(u)
	eventually(t, "the tree", func() bool { return w.snap.Load().view.tree == w.tree })
}

func pathOf(w *Window, id platform.AccessID) dbus.ObjectPath {
	return w.objectPath(&vnode{n: &platform.AccessNode{ID: id}})
}
