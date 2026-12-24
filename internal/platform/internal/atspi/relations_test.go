//go:build linux

package atspi

import (
	"slices"
	"testing"

	"github.com/godbus/dbus/v5"

	"github.com/kuronosu/tela/internal/platform"
)

// formTree is a field with a label (a container that is not exposed, so
// its text stands for it), a hint and an error message.
func formTree() platform.AccessUpdate {
	root := platform.AccessNode{ID: 1, Kind: platform.AccessRoot, Children: []platform.AccessID{2, 4, 5, 7},
		Bounds: platform.Rect{W: 400, H: 300}}
	field := el(4, "textbox", "Email")
	field.LabelledBy, field.DescribedBy, field.ErrorMessage, field.States = []platform.AccessID{2}, 5, 99, platform.AccessInvalid
	return platform.AccessUpdate{Root: 1, Focus: 1, Nodes: []platform.AccessNode{root,
		el(2, "generic", "", 3), txt(3, "Email"), field,
		el(5, "paragraph", "", 6), txt(6, "We never share it."), el(7, "button", "Send")}}
}

func (a *at) relations(path dbus.ObjectPath) map[uint32][]dbus.ObjectPath {
	a.t.Helper()
	var rels []relation
	a.must(path, ifaceAccessible+".GetRelationSet", nil, &rels)
	out := map[uint32][]dbus.ObjectPath{}
	for _, r := range rels {
		for _, x := range r.Targets {
			out[r.Type] = append(out[r.Type], x.Path)
		}
	}
	return out
}

// TestBridgeRelations: labelled-by, described-by and error-message with
// their reverses, of the nodes the AT can see, and object:attributes-changed
// on both ends when they change.
func TestBridgeRelations(t *testing.T) {
	_, w, _, _, a := activate(t)
	replaceTree(t, w, formTree())
	a.drain()
	node := func(id platform.AccessID) dbus.ObjectPath { return pathOf(w, id) }
	check := func(what string, id platform.AccessID, want map[uint32][]dbus.ObjectPath) {
		t.Helper()
		got := a.relations(node(id))
		if len(got) != len(want) {
			t.Errorf("%s: node %d has the relations %v, want %v", what, id, got, want)
			return
		}
		for k, v := range want {
			if !slices.Equal(got[k], v) {
				t.Errorf("%s: node %d has the relations %v, want %v", what, id, got, want)
			}
		}
	}
	type rels = map[uint32][]dbus.ObjectPath
	check("first", 4, rels{relationLabelledBy: {node(3)}, relationDescribedBy: {node(5)}}) // 99 is not in the tree
	check("first", 3, rels{relationLabelFor: {node(4)}})
	check("first", 5, rels{relationDescriptionFor: {node(4)}})

	changed := func(u platform.AccessUpdate) []dbus.ObjectPath {
		t.Helper()
		w.Update(u)
		w.SetTitle(w.st.title + "+")
		var out []dbus.ObjectPath
		for _, e := range a.waitEvent("the title", func(e event) bool { return e.path == w.path && e.name == "PropertyChange" }) {
			if e.name == "AttributesChanged" {
				if e.data != "" || e.detail != "" {
					t.Errorf("libatspi reads the data of %v as a string", e)
				}
				out = append(out, e.path)
			}
		}
		slices.Sort(out)
		return out
	}
	// The message the field names appears.
	u := formTree()
	root := u.Nodes[0]
	root.Children = append(slices.Clone(root.Children), 99)
	if got := changed(platform.AccessUpdate{Root: 1, Focus: 1, Nodes: []platform.AccessNode{root, el(99, "paragraph", "", 98), txt(98, "Not an address")}}); !slices.Equal(got, []dbus.ObjectPath{node(4)}) {
		t.Errorf("a message that appears: changes of %v", got)
	}
	check("with a message", 4, rels{relationLabelledBy: {node(3)}, relationDescribedBy: {node(5)}, relationErrorMessage: {node(99)}})
	check("with a message", 99, rels{relationErrorFor: {node(4)}})
	// The description goes, the label names the button too.
	field, button := u.Nodes[3], u.Nodes[6]
	field.DescribedBy = 0
	button.LabelledBy = []platform.AccessID{7, 2, 99} // itself first
	if got := changed(platform.AccessUpdate{Root: 1, Focus: 1, Nodes: []platform.AccessNode{field, button}}); !slices.Equal(got, []dbus.ObjectPath{node(3), node(4), node(5), node(7), node(99)}) {
		t.Errorf("other relations: changes of %v", got)
	}
	check("other relations", 7, rels{relationLabelledBy: {node(3), node(99)}})
	check("other relations", 3, rels{relationLabelFor: {node(4), node(7)}})
	check("other relations", 5, nil)
	// A name alone changes no relation.
	button.Name = "Go"
	if got := changed(platform.AccessUpdate{Root: 1, Focus: 1, Nodes: []platform.AccessNode{button}}); len(got) != 0 {
		t.Errorf("a name: changes of %v", got)
	}
}
