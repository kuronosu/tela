//go:build linux

package atspi

import (
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/godbus/dbus/v5"

	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/platform/platformtest"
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
	// The message describes the field too, as in a kit.Field: said once.
	field, button := u.Nodes[3], u.Nodes[6]
	field.DescribedBy, field.Description = 99, "Not an address"
	changed(platform.AccessUpdate{Root: 1, Focus: 1, Nodes: []platform.AccessNode{field}})
	check("described by the message", 4, rels{relationLabelledBy: {node(3)}, relationErrorMessage: {node(99)}})
	check("described by the message", 99, rels{relationErrorFor: {node(4)}})
	description := func(id platform.AccessID) string {
		t.Helper()
		var v dbus.Variant
		a.must(node(id), "org.freedesktop.DBus.Properties.Get", []any{ifaceAccessible, "Description"}, &v)
		return v.Value().(string)
	}
	if d := description(4); d != "" {
		t.Errorf("described by the message: description %q", d)
	}
	// Orca reads no error-message relation of a switch: its description stays.
	field.Role = "switch"
	changed(platform.AccessUpdate{Root: 1, Focus: 1, Nodes: []platform.AccessNode{field}})
	check("a switch", 4, rels{relationLabelledBy: {node(3)}, relationDescribedBy: {node(99)}, relationErrorMessage: {node(99)}})
	if d := description(4); d != "Not an address" {
		t.Errorf("a switch described by the message: description %q", d)
	}
	// Nor is there a relation with a message that the tree does not expose.
	field.Role, field.DescribedBy, field.ErrorMessage = "textbox", 98, 98
	changed(platform.AccessUpdate{Root: 1, Focus: 1, Nodes: []platform.AccessNode{field}})
	if d := description(4); d != "Not an address" {
		t.Errorf("described by a hidden message: description %q", d)
	}
	// A description of its own, beside the error.
	field.DescribedBy, field.ErrorMessage, field.Description = 0, 99, "At least 8 characters"
	changed(platform.AccessUpdate{Root: 1, Focus: 1, Nodes: []platform.AccessNode{field}})
	if d := description(4); d != "At least 8 characters" {
		t.Errorf("a description of its own and an error: %q", d)
	}
	// A tooltip that says its button's name.
	button.Description = button.Name
	changed(platform.AccessUpdate{Root: 1, Focus: 1, Nodes: []platform.AccessNode{button}})
	if d := description(7); d != "" {
		t.Errorf("a description like the name: %q", d)
	}
	// The description goes, the label names the button too.
	field.DescribedBy, field.Description, button.Description = 5, "We never share it.", ""
	changed(platform.AccessUpdate{Root: 1, Focus: 1, Nodes: []platform.AccessNode{field, button}})
	if d := description(4); d != "We never share it." {
		t.Errorf("a description of its own: %q", d)
	}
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

// TestChangesMatchFull: through random updates and selections, the nodes
// whose relations and selected text the bridge reports as changed are those
// where a comparison of every node finds a change.
func TestChangesMatchFull(t *testing.T) {
	relChanges, selChanges := 0, 0
	for seed := range uint64(20) {
		s := platformtest.NewAccessScript(seed)
		r := rand.New(rand.NewPCG(seed, 5))
		u := s.First()
		tree, _, err := (*platform.AccessTree)(nil).Apply(&u)
		if err != nil {
			t.Fatal(err)
		}
		v := buildView(tree)
		var sel platform.AccessTextRange
		for step := range 300 {
			u := s.Next()
			var texts []platform.AccessID
			tree.Walk(func(n *platform.AccessNode, _ int) bool {
				if n.Kind == platform.AccessText {
					texts = append(texts, n.ID)
				}
				return true
			})
			pos := func() platform.AccessTextPosition {
				return platform.AccessTextPosition{Node: texts[r.IntN(len(texts))], Offset: r.IntN(8)}
			}
			switch k := r.IntN(6); {
			case k == 0:
				sel = platform.AccessTextRange{}
			case k == 1 && len(texts) > 0:
				sel = platform.AccessTextRange{Anchor: pos(), Focus: pos()}
			case k <= 3 && sel.Focus.Node != 0 && len(texts) > 0:
				sel.Focus = pos()
			}
			u.Selection = sel
			next, removed, err := tree.Apply(&u)
			if err != nil {
				t.Fatalf("seed %d step %d: %v", seed, step, err)
			}
			ids := make([]platform.AccessID, len(u.Nodes))
			for i := range u.Nodes {
				ids[i] = u.Nodes[i].ID
			}
			got, ch := updateView(v, next, ids, removed)
			var rels, sels []platform.AccessID
			got.nodes.Range(func(k uint64, x *vnode) bool {
				o := v.get(platform.AccessID(k))
				if o == nil {
					return true
				}
				if !equalRelations(v.relationsOf(o), got.relationsOf(x)) {
					rels = append(rels, x.n.ID)
				}
				if o.hasText && x.hasText {
					os, oe, _ := v.selectedRange(o)
					if s, e, _ := got.selectedRange(x); s != os || e != oe {
						sels = append(sels, x.n.ID)
					}
				}
				return true
			})
			relChanges, selChanges = relChanges+len(rels), selChanges+len(sels)
			gotRels, gotSels := got.relationsChanged(v, ch), got.selectionChanged(v, ch)
			for _, l := range [][]platform.AccessID{rels, sels, gotRels, gotSels} {
				slices.Sort(l)
			}
			if !slices.Equal(gotRels, rels) {
				t.Fatalf("seed %d step %d: relations changed at %v, full %v", seed, step, gotRels, rels)
			}
			if !slices.Equal(gotSels, sels) {
				t.Fatalf("seed %d step %d: selected text changed at %v, full %v", seed, step, gotSels, sels)
			}
			// Each relation has its reverse on the other end.
			reverse := map[uint32]uint32{relationLabelledBy: relationLabelFor, relationControllerFor: relationControlledBy,
				relationDescribedBy: relationDescriptionFor, relationErrorMessage: relationErrorFor}
			for k, v := range reverse {
				reverse[v] = k
			}
			got.nodes.Range(func(k uint64, x *vnode) bool {
				for _, r := range got.relationsOf(x) {
					for _, id := range r.ids {
						back := got.relationsOf(got.get(id))
						i := slices.IndexFunc(back, func(b relatives) bool { return b.kind == reverse[r.kind] })
						if i < 0 || !slices.Contains(back[i].ids, x.n.ID) {
							t.Fatalf("seed %d step %d: node %d names %d (%d) but not back: %v", seed, step, k, id, r.kind, back)
						}
					}
				}
				return true
			})
			tree, v = next, got
		}
	}
	if relChanges == 0 || selChanges == 0 {
		t.Errorf("the updates changed %d relations and %d selections", relChanges, selChanges)
	}
}

func equalRelations(a, b []relatives) bool {
	return slices.EqualFunc(a, b, func(a, b relatives) bool { return a.kind == b.kind && slices.Equal(a.ids, b.ids) })
}
