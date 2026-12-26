//go:build linux

package atspi

import (
	"slices"
	"testing"

	"github.com/godbus/dbus/v5"

	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/platform/platformtest"
)

// inlineLink returns a link in a line of text.
func inlineLink(id platform.AccessID, url string, children ...platform.AccessID) platform.AccessNode {
	n := el(id, "link", "", children...)
	n.States, n.URL = platform.AccessInline|platform.AccessFocusable, url
	return n
}

// linkTree: a paragraph, "Read the guide or «ask» us." with a link in bold and
// another, and an item with a link alone.
func linkTree() platform.AccessUpdate {
	bold := el(4, "strong", "", 5)
	bold.States = platform.AccessInline
	return platform.AccessUpdate{Root: 1, Focus: 1, Nodes: []platform.AccessNode{
		{ID: 1, Kind: platform.AccessRoot, Children: []platform.AccessID{2, 11}, Bounds: platform.Rect{W: 400, H: 300}},
		el(2, "paragraph", "", 3, 4, 7, 8, 10),
		txt(3, "Read "), bold, inlineLink(5, "https://example.com/guide", 6), txt(6, "the guide"),
		txt(7, " or "), inlineLink(8, "mailto:ask@example.com", 9), txt(9, "«ask»"), txt(10, " us."),
		el(11, "listitem", "", 12), inlineLink(12, "https://example.com/", 13), txt(13, "Home")}}
}

// TestBridgeHypertext: the text of a paragraph has the words of its links,
// which are its children, and says where each is.
func TestBridgeHypertext(t *testing.T) {
	_, w, _, _, a := activate(t, "object:text-changed", "object:property-change")
	u := linkTree()
	replaceTree(t, w, u)
	p, guide, ask, item, home := pathOf(w, 2), pathOf(w, 5), pathOf(w, 8), pathOf(w, 11), pathOf(w, 12)
	paths := func(path dbus.ObjectPath) (out []dbus.ObjectPath) {
		for _, r := range a.children(path) {
			out = append(out, r.Path)
		}
		return out
	}
	text := func(path dbus.ObjectPath) (s string) {
		a.must(path, ifaceText+".GetText", []any{int32(0), int32(-1)}, &s)
		return s
	}
	if got := paths(p); !slices.Equal(got, []dbus.ObjectPath{guide, ask}) {
		t.Errorf("children %v", got)
	}
	if got := text(p); got != "Read the guide or «ask» us." {
		t.Errorf("text %q", got)
	}
	if got := text(ask); got != "«ask»" {
		t.Errorf("the link's text %q", got)
	}
	var n, none int32
	var link, hyper, beyond ref
	a.must(p, ifaceHypertext+".GetNLinks", nil, &n)
	a.must(p, ifaceHypertext+".GetLink", []any{int32(1)}, &link)
	a.must(p, ifaceHypertext+".GetLink", []any{int32(2)}, &beyond)
	a.must(link.Path, ifaceHyperlink+".GetObject", []any{int32(0)}, &hyper)
	if n != 2 || link.Path != ask+linkSuffix || hyper.Path != ask || beyond.Path != nullPath {
		t.Errorf("%d links, the second %v of %v, a third %v", n, link, hyper, beyond)
	}
	for off, want := range map[int32]int32{0: -1, 5: 0, 13: 0, 14: -1, 18: 1, 22: 1, 23: -1, 90: -1} {
		var got int32
		a.must(p, ifaceHypertext+".GetLinkIndex", []any{off}, &got)
		if got != want {
			t.Errorf("link at %d: %d, want %d", off, got, want)
		}
	}
	place := func(path dbus.ObjectPath) [2]any {
		return [2]any{a.prop(path, ifaceHyperlink, "StartIndex"), a.prop(path, ifaceHyperlink, "EndIndex")}
	}
	if g, k := place(guide), place(ask+linkSuffix); g != [2]any{int32(5), int32(14)} || k != [2]any{int32(18), int32(23)} {
		t.Errorf("places %v, %v", g, k)
	}
	// A link that is all there is stays an object in another without text.
	if got := place(home); got != [2]any{int32(-1), int32(-1)} || !slices.Equal(paths(item), []dbus.ObjectPath{home}) {
		t.Errorf("a link alone: place %v, in %v", got, paths(item))
	}
	if err := a.call(item, ifaceHypertext+".GetNLinks", nil, &none); err == nil {
		t.Error("an item without text of its own has Hypertext")
	}
	// The words of a link change: the paragraph's text does too.
	i := slices.IndexFunc(u.Nodes, func(n platform.AccessNode) bool { return n.ID == 6 })
	u.Nodes[i].Text = "this"
	got := a.changes(w, platform.AccessUpdate{Root: 1, Focus: 1, Nodes: u.Nodes[i : i+1]}, "TextChanged")
	if !slices.Contains(got, p) || !slices.Contains(got, guide) || text(p) != "Read this or «ask» us." || place(ask) != [2]any{int32(13), int32(18)} {
		t.Errorf("changes in %v, text %q, place %v", got, text(p), place(ask))
	}
}

// TestUpdateViewLinks: TestUpdateViewMatchesBuildView with most elements in a
// line, for the links in the text around them.
func TestUpdateViewLinks(t *testing.T) {
	found := 0
	for seed := range uint64(20) {
		s := platformtest.NewAccessScript(seed)
		inline := func(u platform.AccessUpdate) *platform.AccessUpdate {
			for i := range u.Nodes {
				if n := &u.Nodes[i]; n.Kind == platform.AccessElement {
					n.Role = [...]string{"paragraph", "link", "strong", "generic", "link"}[n.ID%5]
					n.Name = ""
					n.States |= platform.AccessInline
				}
			}
			return &u
		}
		tree, _, err := (*platform.AccessTree)(nil).Apply(inline(s.First()))
		if err != nil {
			t.Fatal(err)
		}
		v := buildView(tree)
		for step := range 200 {
			u := inline(s.Next())
			next, removed, err := tree.Apply(u)
			if err != nil {
				t.Fatalf("seed %d step %d: %v", seed, step, err)
			}
			ids := make([]platform.AccessID, len(u.Nodes))
			for i := range u.Nodes {
				ids[i] = u.Nodes[i].ID
			}
			v, _ = updateView(v, next, ids, removed)
			if d := diffViews(v, buildView(next)); d != "" {
				t.Fatalf("seed %d step %d: %s", seed, step, d)
			}
			v.nodes.Range(func(_ uint64, x *vnode) bool { found += len(x.links); return true })
			tree = next
		}
	}
	if found == 0 {
		t.Error("no link in a text")
	}
	t.Log(found, "links")
}
