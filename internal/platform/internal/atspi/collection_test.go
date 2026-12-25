//go:build linux

package atspi

import (
	"slices"
	"testing"

	"github.com/godbus/dbus/v5"

	"github.com/kuronosu/tela/internal/platform"
)

// pageTree is a window with, in the order of its tree: 2 main (3 heading 1,
// 4 group (5 link, 6 button)), 7 group, polite (8 button, disabled, 9 article
// (10 heading 2)), 11 text field.
func pageTree() platform.AccessUpdate {
	focus := platform.AccessActionsOf(platform.AccessActionDefault, platform.AccessActionFocus)
	h1, link, button, off, h2 := el(3, "heading", "Title"), el(5, "link", "Home"), el(6, "button", "Go"), el(8, "button", "Off"), el(10, "heading", "Part")
	h1.Level, h2.Level = 1, 2
	link.States, link.Actions = platform.AccessFocusable, focus
	button.States, button.Actions = platform.AccessFocusable, focus
	off.States, off.LiveRoot = platform.AccessDisabled, 7
	live := el(7, "group", "News", 8, 9)
	live.Live, live.LiveRoot = "polite", 7
	field := el(11, "textbox", "Mail")
	field.States, field.Placeholder = platform.AccessFocusable, `a:b\c`
	return platform.AccessUpdate{Root: 1, Focus: 1, Nodes: []platform.AccessNode{
		{ID: 1, Kind: platform.AccessRoot, Children: []platform.AccessID{2, 7, 11}, Bounds: platform.Rect{W: 400, H: 300}},
		el(2, "main", "", 3, 4), h1, el(4, "group", "Bar", 5, 6), link, button,
		live, off, el(9, "article", "", 10), h2, field}}
}

// bitSet is the set of states or roles of a rule.
func bitSet(words int, ns ...uint32) []int32 {
	out := make([]int32, words)
	for _, n := range ns {
		out[n/32] |= 1 << (n % 32)
	}
	return out
}

func roleRule(match int32, roles ...uint32) matchRule {
	return matchRule{States: bitSet(2), StateMatch: matchAll, AttributeMatch: matchAll, Roles: bitSet(5, roles...), RoleMatch: match, InterfaceMatch: matchAll}
}

func stateRule(match int32, states ...uint32) matchRule {
	r := roleRule(matchAll)
	r.States, r.StateMatch = bitSet(2, states...), match
	return r
}

func attrRule(match int32, attrs map[string]string) matchRule {
	r := roleRule(matchAll)
	r.Attributes, r.AttributeMatch = attrs, match
	return r
}

func ifaceRule(match int32, names ...string) matchRule {
	r := roleRule(matchAll)
	r.Interfaces, r.InterfaceMatch = names, match
	return r
}

func inverted(r matchRule) matchRule {
	r.Invert = true
	return r
}

func TestBridgeCollection(t *testing.T) {
	_, w, _, _, a := activate(t)
	replaceTree(t, w, pageTree())
	frame := w.objectPath(w.snap.Load().root())
	nodes := func(rs []ref) []int {
		ids := []int{}
		for _, r := range rs {
			for id := 1; id <= 11; id++ {
				if r.Path == pathOf(w, platform.AccessID(id)) || id == 1 && r.Path == frame {
					ids = append(ids, id)
				}
			}
		}
		if len(ids) != len(rs) {
			t.Fatalf("unknown objects in %v", rs)
		}
		return ids
	}
	const canon, reverse = uint32(sortCanonical), uint32(sortReverseCanonical)
	all := roleRule(matchAll)
	attrs := func(kv ...string) map[string]string {
		m := map[string]string{}
		for i := 0; i < len(kv); i += 2 {
			m[kv[i]] = kv[i+1]
		}
		return m
	}

	if !slices.Contains(func() (is []string) { a.must(frame, ifaceAccessible+".GetInterfaces", nil, &is); return }(), ifaceCollection) {
		t.Error("the frame has no Collection")
	}
	if v := a.prop(frame, ifaceCollection, "version"); v != uint32(1) {
		t.Errorf("version %v", v)
	}

	for _, c := range []struct {
		what  string
		on    platform.AccessID // 0: the frame
		rule  matchRule
		order uint32
		count int32
		deep  bool
		want  []int
	}{
		{"everything", 0, all, canon, 0, true, []int{2, 3, 4, 5, 6, 7, 8, 9, 10, 11}},
		{"the children", 0, all, canon, 0, false, []int{2, 7, 11}},
		{"below a node", 7, all, canon, 0, true, []int{8, 9, 10}},
		{"three", 0, all, canon, 3, true, []int{2, 3, 4}},
		{"three in reverse", 0, all, reverse, 3, true, []int{4, 3, 2}},
		{"a reserved order", 0, all, 2, 0, true, []int{}},

		{"role", 0, roleRule(matchAll, roleHeading), canon, 0, true, []int{3, 10}},
		{"all of two roles", 0, roleRule(matchAll, roleHeading, roleLink), canon, 0, true, []int{}},
		{"any of two roles", 0, roleRule(matchAny, roleHeading, roleLink), canon, 0, true, []int{3, 5, 10}},
		{"none of two roles", 0, roleRule(matchNone, roleHeading, roleLink), canon, 0, true, []int{2, 4, 6, 7, 8, 9, 11}},
		{"not a role", 0, inverted(roleRule(matchAll, roleHeading)), canon, 0, true, []int{2, 4, 5, 6, 7, 8, 9, 11}},
		{"no role", 0, roleRule(matchEmpty), canon, 0, true, []int{}},
		{"an invalid match type", 0, roleRule(0, roleHeading), canon, 0, true, []int{}},

		{"states", 0, stateRule(matchAll, stateFocusable, stateEnabled), canon, 0, true, []int{5, 6, 11}},
		{"any state", 0, stateRule(matchAny, stateFocusable, stateEditable), canon, 0, true, []int{5, 6, 11}},
		{"no state", 0, stateRule(matchNone, stateEnabled, stateEditable), canon, 0, true, []int{8}},

		{"attribute", 0, attrRule(matchAll, attrs("level", "2")), canon, 0, true, []int{10}},
		{"attributes", 0, attrRule(matchAll, attrs("Level", "2", "XML-roles", "HEADING")), canon, 0, true, []int{10}},
		{"attributes, one wrong", 0, attrRule(matchAll, attrs("level", "2", "xml-roles", "link")), canon, 0, true, []int{}},
		{"any value", 0, attrRule(matchAny, attrs("container-live", "off:polite:assertive")), canon, 0, true, []int{7, 8}},
		{"no value", 0, attrRule(matchNone, attrs("xml-roles", "heading:group:button")), canon, 0, true, []int{2, 5, 9, 11}},
		{"an escaped value", 0, attrRule(matchAll, attrs("placeholder-text", `a\:b\\c`)), canon, 0, true, []int{11}},

		{"interface", 0, ifaceRule(matchAll, "Action"), canon, 0, true, []int{5, 6}},
		{"interface by its full name", 0, ifaceRule(matchAll, ifaceHyperlink), canon, 0, true, []int{5}},
		{"any interface", 0, ifaceRule(matchAny, "hyperlink", "editabletext"), canon, 0, true, []int{5, 11}},
		{"no interface", 0, ifaceRule(matchNone, "Action", "EditableText"), canon, 0, true, []int{2, 3, 4, 7, 8, 9, 10}},
		{"an action", 0, ifaceRule(matchAll, "Action(click)"), canon, 0, true, []int{5, 6}},
		{"an action that none has", 0, ifaceRule(matchAll, "Action(fly)"), canon, 0, true, []int{}},
	} {
		path := frame
		if c.on != 0 {
			path = pathOf(w, c.on)
		}
		var got []ref
		a.must(path, ifaceCollection+".GetMatches", []any{c.rule, c.order, c.count, c.deep}, &got)
		if got := nodes(got); !slices.Equal(got, c.want) {
			t.Errorf("%s: got %v, want %v", c.what, got, c.want)
		}
	}

	const children, sibling, inorder = uint32(treeRestrictChildren), uint32(treeRestrictSibling), uint32(treeInorder)
	for _, c := range []struct {
		what  string
		cur   platform.AccessID
		order uint32
		tree  uint32
		count int32
		deep  bool
		want  []int
	}{
		{"below", 4, canon, children, 0, true, []int{5, 6}},
		{"the children", 7, canon, children, 0, false, []int{8, 9}},
		{"the siblings", 2, canon, sibling, 0, false, []int{7, 11}},
		{"the siblings and what is below", 8, canon, sibling, 0, true, []int{9, 10}},
		{"in order", 5, canon, inorder, 0, true, []int{6, 7, 8, 9, 10, 11}},
		{"the next two", 5, canon, inorder, 2, true, []int{6, 7}},
		{"the next two in reverse", 5, reverse, inorder, 2, true, []int{7, 6}},
		{"from the frame", 0, canon, inorder, 2, true, []int{}},
	} {
		cur := frame
		if c.cur != 0 {
			cur = pathOf(w, c.cur)
		}
		var got []ref
		a.must(frame, ifaceCollection+".GetMatchesFrom", []any{cur, all, c.order, c.tree, c.count, c.deep}, &got)
		if got := nodes(got); !slices.Equal(got, c.want) {
			t.Errorf("from, %s: got %v, want %v", c.what, got, c.want)
		}
	}
	for _, c := range []struct {
		what  string
		order uint32
		tree  uint32
		limit bool
		count int32
		want  []int
	}{
		{"in order", canon, inorder, false, 0, []int{9, 8, 7, 6, 5, 4, 3, 2}},
		{"the last two", canon, inorder, false, 2, []int{9, 8}},
		{"the last two in reverse", reverse, inorder, false, 2, []int{8, 9}},
		{"from the collection", canon, children, false, 3, []int{9, 8, 7}},
		{"below the parent", canon, children, true, 0, []int{}},
	} {
		var got []ref
		a.must(frame, ifaceCollection+".GetMatchesTo", []any{pathOf(w, 10), all, c.order, c.tree, c.limit, c.count, true}, &got)
		if got := nodes(got); !slices.Equal(got, c.want) {
			t.Errorf("to, %s: got %v, want %v", c.what, got, c.want)
		}
	}
	var got []ref
	a.must(frame, ifaceCollection+".GetMatchesTo", []any{pathOf(w, 9), all, canon, sibling, true, int32(0), true}, &got)
	if got := nodes(got); !slices.Equal(got, []int{8}) {
		t.Errorf("to, below the parent: got %v", got)
	}

	for _, args := range [][]any{
		nil,
		{"rule", canon, int32(0), true},
		{pathOf(w, 99), all, canon, inorder, int32(0), true},
		{appRootPath, all, canon, inorder, int32(0), true},
		{dbus.ObjectPath("/w1"), all, canon, inorder, int32(0), true},
		{frame, all, canon, uint32(3), int32(0), true},
	} {
		method := ".GetMatchesFrom"
		if len(args) < 6 {
			method = ".GetMatches"
		}
		if err := a.call(frame, ifaceCollection+method, args); err == nil {
			t.Errorf("%s%v has an answer", method, args)
		}
	}
}

func TestBridgeActiveDescendant(t *testing.T) {
	_, w, _, _, a := activate(t)
	u := pageTree()
	u.Nodes[len(u.Nodes)-1].ActiveDescendant = 6
	replaceTree(t, w, u)
	var r ref
	if a.must(pathOf(w, 11), ifaceCollection+".GetActiveDescendant", nil, &r); r.Path != pathOf(w, 6) {
		t.Errorf("got %v", r)
	}
	if a.must(pathOf(w, 2), ifaceCollection+".GetActiveDescendant", nil, &r); r.Path != nullPath {
		t.Errorf("of a node without one: %v", r)
	}
}

// BenchmarkCollection10k: GetMatches over a window of about 10,000 nodes, but
// for the bus.
func BenchmarkCollection10k(b *testing.B) {
	u := viewBenchTree(10000)
	tree, _, err := (*platform.AccessTree)(nil).Apply(&u)
	if err != nil {
		b.Fatal(err)
	}
	br := &Bridge{}
	s := &snapshot{view: buildView(tree)}
	c := &call{b: br, o: &object{b: br, kind: objFrame}, w: &Window{}, s: s, v: s.root()}
	for name, r := range map[string]matchRule{
		"role":      roleRule(matchAll, roleHeading),
		"states":    stateRule(matchAll, stateFocusable),
		"interface": ifaceRule(matchAll, "Text"),
		"attribute": attrRule(matchAll, map[string]string{"xml-roles": "button"}),
	} {
		b.Run(name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				c.args = []any{r, uint32(sortCanonical), int32(0), true}
				if _, err := c.collection("GetMatches"); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
	n := 0
	s.view.walk(s.root(), true, func(*vnode) bool { n++; return true })
	b.Log(n, "exposed nodes")
}
