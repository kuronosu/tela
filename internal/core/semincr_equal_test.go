package core

import (
	"reflect"
	"testing"

	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/semantics"
)

// TestSemNodeEqualCoversEveryField: changing any field of a node makes it
// unequal to the original for semNodeEqual (children by pointer), so a
// field added to semantics.Node but not to semNodeEqual fails here.
func TestSemNodeEqualCoversEveryField(t *testing.T) {
	kid := &semantics.Node{ID: 9}
	base := semantics.Node{ID: 1, Kind: semantics.KindElement, Selection: &semantics.TextSelection{Anchor: 1, Focus: 2},
		Children: []*semantics.Node{kid}}
	same := base
	same.Selection = &semantics.TextSelection{Anchor: 1, Focus: 2}
	if !semNodeEqual(&base, &same) {
		t.Fatal("a node is not equal to its copy")
	}
	typ := reflect.TypeOf(base)
	for i := range typ.NumField() {
		c := base
		c.Selection = &semantics.TextSelection{Anchor: 1, Focus: 2}
		f := reflect.ValueOf(&c).Elem().Field(i)
		switch f.Kind() {
		case reflect.String:
			f.SetString("x")
		case reflect.Bool:
			f.SetBool(!f.Bool())
		case reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
			f.SetUint(f.Uint() + 1)
		case reflect.Int:
			f.SetInt(f.Int() + 1)
		case reflect.Struct:
			g := f.Field(0)
			switch g.Kind() {
			case reflect.Float32, reflect.Float64:
				g.SetFloat(g.Float() + 1)
			default:
				t.Fatalf("field %s: unexpected struct field kind %v", typ.Field(i).Name, g.Kind())
			}
		case reflect.Pointer:
			switch f.Type() {
			case reflect.TypeOf(c.Selection):
				c.Selection = &semantics.TextSelection{Anchor: 5}
			case reflect.TypeOf(c.Style):
				c.Style = &platform.AccessTextStyle{Size: 16}
			default:
				c.Layout = platform.FixedAccessText([]platform.AccessLine{{End: 1}}, [][]platform.AccessChar{nil})
			}
		case reflect.Slice:
			if f.Type() == reflect.TypeOf(c.Children) {
				c.Children = []*semantics.Node{{ID: 9}}
			} else {
				f.Set(reflect.MakeSlice(f.Type(), 1, 1))
			}
		default:
			t.Fatalf("field %s of kind %v: extend this test", typ.Field(i).Name, f.Kind())
		}
		if semNodeEqual(&base, &c) {
			t.Errorf("semNodeEqual misses field %s", typ.Field(i).Name)
		}
	}
}

// TestSemSameAriaCoversEveryField: changing any ARIA prop of an element makes
// it build its node again.
func TestSemSameAriaCoversEveryField(t *testing.T) {
	unread := map[string]bool{
		"selDo": true, // selCan says whether there is one
	}
	check := func(what string, typ reflect.Type, same func(i int, set func(f reflect.Value)) bool) {
		for i := range typ.NumField() {
			name := typ.Field(i).Name
			if same(i, func(f reflect.Value) {
				f = reflect.NewAt(f.Type(), f.Addr().UnsafePointer()).Elem() // the fields are not exported
				switch f.Kind() {
				case reflect.String:
					f.SetString("x")
				case reflect.Bool:
					f.SetBool(true)
				case reflect.Uint8, reflect.Uint32:
					f.SetUint(1)
				case reflect.Int32:
					f.SetInt(1)
				case reflect.Struct:
					f.Field(0).SetFloat(1)
				case reflect.Pointer:
					f.Set(reflect.New(f.Type().Elem()))
				case reflect.Slice:
					f.Set(reflect.MakeSlice(f.Type(), 1, 1))
				case reflect.Func:
					f.Set(reflect.MakeFunc(f.Type(), func([]reflect.Value) []reflect.Value { return nil }))
				default:
					t.Fatalf("field %s of kind %v: extend this test", name, f.Kind())
				}
			}) && !unread[name] {
				t.Errorf("%s: a change of %s is the same", what, name)
			}
		}
	}
	check("ariaProps", reflect.TypeFor[ariaProps](), func(i int, set func(reflect.Value)) bool {
		a, b := &ariaProps{}, &ariaProps{}
		if !semSameAria(a, b) {
			t.Fatal("equal props are not the same")
		}
		set(reflect.ValueOf(b).Elem().Field(i))
		return semSameAria(a, b)
	})
	check("ariaWidget", reflect.TypeFor[ariaWidget](), func(i int, set func(reflect.Value)) bool {
		a, b := &ariaProps{w: &ariaWidget{}}, &ariaProps{w: &ariaWidget{}}
		if !semSameAria(a, b) {
			t.Fatal("equal widget props are not the same")
		}
		set(reflect.ValueOf(b.w).Elem().Field(i))
		return semSameAria(a, b)
	})
}

// TestSemanticsRebuildKeepsNodes: a component built again without a change
// builds no node; with one, those of what changed.
func TestSemanticsRebuildKeepsNodes(t *testing.T) {
	var set func(int)
	row := func(i int, name string) Node {
		return div(Role("option"), AriaSelected(i == 1), Class("flex"),
			button(ID("b"), AriaLabel(name), On("click", func(MouseEvent) {}), Text("...")),
			input(Placeholder("Search"), ReadOnly(true)), span(Textf("Row %d", i)))
	}
	tr, _ := snapshotOf(t, Component(func() Node {
		n, s := UseStateSet(0)
		set = s
		return div(Role("listbox"), row(0, "Open"), row(1, []string{"Open", "Open", "Close"}[n]))
	}))
	a := tr.Semantics()
	set(1)
	tr.Frame()
	if tr.SemanticsStale() {
		t.Error("a component built again without a change left the semantics tree stale")
	}
	set(2)
	tr.Frame()
	if shared, total := semShared(a, tr.Semantics()); total-shared != 4 { // root, listbox, option, button
		t.Errorf("%d of %d nodes built again, want 4", total-shared, total)
	}
}

// TestAccessSweepHidden: a node that was sent and is hidden now is not known to
// the update; forgetting the hidden nodes that left the tree goes over it.
func TestAccessSweepHidden(t *testing.T) {
	tree := func(st semantics.State) *semantics.Node {
		return &semantics.Node{ID: 1, Kind: semantics.KindRoot, Children: []*semantics.Node{
			{ID: 2, Kind: semantics.KindElement, Role: "group", States: st, Children: []*semantics.Node{
				{ID: 3, Kind: semantics.KindElement, Role: "button", States: st}}}}}
	}
	a := &accessView{first: true}
	a.update(tree(0))
	hidden := tree(semantics.StateHidden)
	a.update(hidden)
	a.sweep(hidden)
	if u, _ := a.update(tree(0)); len(u.Nodes) != 3 || a.sent != 3 {
		t.Errorf("shown again: %d nodes in the update, %d sent, want 3 and 3", len(u.Nodes), a.sent)
	}
}

// TestSemanticsHiddenItem: an item of a list that hides loses its position and
// the others get theirs again; shown, it has it back.
func TestSemanticsHiddenItem(t *testing.T) {
	var hide func(bool)
	item := func(key string, props ...Child) Node {
		return div(append([]Child{Key(key), Role("listitem"), Text(key)}, props...)...)
	}
	tr := newTestTree(t, 200, 100, div(Role("list"),
		Component(func() Node {
			hidden, s := UseStateSet(false)
			hide = s
			return item("a", AriaHidden(hidden))
		}),
		item("b")), nil)
	for _, want := range [][4]int{{1, 2, 2, 2}, {0, 0, 1, 1}, {1, 2, 2, 2}} {
		hide(want[0] == 0)
		tr.Frame()
		tr.Semantics()
		a, b := keyed(tr, "a").sem.node, keyed(tr, "b").sem.node
		if got := [4]int{a.PosInSet, a.SetSize, b.PosInSet, b.SetSize}; got != want {
			t.Errorf("positions and sizes %v, want %v", got, want)
		}
	}
}

// TestSemanticsLabelInAPortal: a button in a portal follows the text of the
// Label around the portal, which its place in the tree is not in.
func TestSemanticsLabelInAPortal(t *testing.T) {
	var set func(string)
	tr := newTestTree(t, 200, 100, label(
		Component(func() Node {
			text, s := UseStateSet("One")
			set = s
			return span(Text(text))
		}),
		Portal(div(button(Key("b"))))), nil)
	tr.Frame()
	for _, want := range []string{"One", "Two"} {
		set(want)
		tr.Frame()
		tr.Semantics()
		if got := keyed(tr, "b").sem.node.Name; got != want {
			t.Errorf("the button is %q, want %q", got, want)
		}
	}
}
