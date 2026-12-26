package remote

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/platform/headless"
)

// treeUpdate returns the first update of a tree written as one node a line,
// indented by tabs: `role "name" key`, or `"text"`. The IDs go from 1.
func treeUpdate(t testing.TB, src string) platform.AccessUpdate {
	t.Helper()
	u := platform.AccessUpdate{Root: 1, Focus: 1, Nodes: []platform.AccessNode{{ID: 1, Kind: platform.AccessRoot, Bounds: platform.Rect{W: 100, H: 100}}}}
	path := []int{0} // the last node of each depth
	for _, line := range strings.Split(strings.Trim(src, "\n"), "\n") {
		rest := strings.TrimLeft(line, "\t")
		depth := len(line) - len(rest)
		rest = strings.TrimSpace(rest)
		if rest == "" {
			continue
		}
		n := platform.AccessNode{ID: platform.AccessID(len(u.Nodes) + 1)}
		role, name, key := rest, "", ""
		if i := strings.IndexByte(rest, '"'); i >= 0 {
			role = strings.TrimSpace(rest[:i])
			j := strings.LastIndexByte(rest, '"')
			name, key = rest[i+1:j], strings.TrimSpace(rest[j+1:])
		}
		if n.Role, n.Name, n.Key = role, name, key; role == "" {
			n.Kind, n.Text, n.Name = platform.AccessText, name, ""
		}
		path = append(path[:depth+1], len(u.Nodes))
		u.Nodes = append(u.Nodes, n)
		p := &u.Nodes[path[depth]]
		p.Children = append(p.Children, n.ID)
	}
	return u
}

// TestAccessReloadMatch: the nodes of a new build that keep the IDs of the old
// one's.
func TestAccessReloadMatch(t *testing.T) {
	for _, c := range []struct {
		name     string
		old, new string
		// want is the old node of each new one, by its line from 1; 0: a new
		// one.
		want []int
	}{
		{"the same", "a \"x\"\n\tb \"y\"\n\t\"text\"", "a \"x\"\n\tb \"y\"\n\t\"text\"", []int{1, 2, 3}},
		{"a text changed", "p \"\"\n\t\"One\"\np \"\"\n\t\"Two\"", "p \"\"\n\t\"One\"\np \"\"\n\t\"Three\"", []int{1, 2, 3, 4}},
		{"one more, first", "button \"A\"\nbutton \"B\"", "button \"X\"\nbutton \"A\"\nbutton \"B\"", []int{0, 1, 2}},
		{"one less", "button \"A\"\nbutton \"B\"\nbutton \"C\"", "button \"A\"\nbutton \"C\"", []int{1, 3}},
		{"another order", "button \"A\"\nbutton \"B\"", "button \"B\"\nbutton \"A\"", []int{2, 1}},
		{"another role", "button \"A\"", "link \"A\"", []int{0}},
		{"renamed, in its place", "button \"Save\" k1\nbutton \"Open\" k2", "button \"Store\" k1\nbutton \"Open\" k2", []int{1, 2}},
		{"renamed, no key", "button \"Save\"", "button \"Store\"", []int{0}},
		{"rows by key", "li \"\" k1\n\t\"a\"\nli \"\" k2\n\t\"b\"", "li \"\" k3\n\t\"c\"\nli \"\" k1\n\t\"a\"\nli \"\" k2\n\t\"b\"", []int{0, 0, 1, 2, 3, 4}},
		{"wrapped", "main \"\"\n\tbutton \"A\"\n\tbutton \"B\"", "main \"\"\n\tsection \"\"\n\t\tbutton \"A\"\n\t\tbutton \"B\"", []int{1, 0, 2, 3}},
		{"moved with what is in it", "a \"\"\n\tlist \"L\"\n\t\tli \"\"\nb \"\"", "a \"\"\nb \"\"\n\tlist \"L\"\n\t\tli \"\"", []int{1, 4, 2, 3}},
		{"moved, but there are two", "a \"\"\n\tbutton \"X\"\n\tbutton \"X\"\nb \"\"", "a \"\"\nb \"\"\n\tbutton \"X\"", []int{1, 4, 0}},
	} {
		t.Run(c.name, func(t *testing.T) {
			ou, nu := treeUpdate(t, c.old), treeUpdate(t, c.new)
			tree, _, err := (*platform.AccessTree)(nil).Apply(&ou)
			if err != nil {
				t.Fatal(err)
			}
			a := accessHost{tree: tree}
			a.match(&nu)
			var got []int
			for _, n := range nu.Nodes[1:] {
				got = append(got, max(int(a.real[n.ID])-1, 0))
			}
			if !slices.Equal(got, c.want) || a.real[1] != 1 {
				t.Errorf("got %v, want %v", got, c.want)
			}
			for n, o := range a.real {
				if a.child[o] != n {
					t.Errorf("node %d is %d, which is %d", n, o, a.child[o])
				}
			}
		})
	}
}

// TestAccessReloadRandom: whatever two builds have, the bridge ends with the
// tree of the last, and each node has its ID back.
func TestAccessReloadRandom(t *testing.T) {
	r := rand.New(rand.NewPCG(4, 8))
	random := func() string {
		var b strings.Builder
		depth := 0
		for range r.IntN(25) {
			b.WriteString(strings.Repeat("\t", depth))
			if r.IntN(4) == 0 {
				fmt.Fprintf(&b, "\"t%d\"\n", r.IntN(4))
				continue // nothing goes in a text
			}
			fmt.Fprintf(&b, "%s \"%s\" %s\n", []string{"generic", "button", "li"}[r.IntN(3)], []string{"", "A", "B"}[r.IntN(3)], []string{"", "k1", "k2"}[r.IntN(3)])
			depth = r.IntN(depth + 2)
		}
		return b.String()
	}
	b := headless.New(headless.Options{})
	w, err := b.NewWindow(platform.WindowOptions{Title: "x"})
	if err != nil {
		t.Fatal(err)
	}
	h, rw := &Host{b: b}, &realWin{w: w, access: true}
	for i := range 400 {
		cw := &childWin{c: &Child{h: h, serial: uint64(i + 1)}}
		u := treeUpdate(t, random())
		want, _, err := (*platform.AccessTree)(nil).Apply(&u)
		if err != nil {
			t.Fatal(err)
		}
		h.updateAccess(rw, cw, u.Clone())
		if got := rw.acc.tree.String(); got != want.String() {
			t.Fatalf("build %d: the bridge has\n%swant\n%s", i, got, want)
		}
		seen := map[platform.AccessID]bool{}
		for _, n := range u.Nodes {
			id := rw.acc.toReal(n.ID)
			back, ok := rw.acc.toChild(id)
			if _, in := rw.acc.tree.Node(id); !in || !ok || back != n.ID || seen[id] {
				t.Fatalf("node %d is %#x, back %d %v", n.ID, id, back, ok)
			}
			seen[id] = true
		}
	}
}

// TestAccessReloadKeepsPlace: a reload that changes a label sends the bridge
// that node alone; an action that arrives during the swap is performed by the
// new build on the same node, by its place or by its role and name, and one
// whose node is gone is dropped.
func TestAccessReloadKeepsPlace(t *testing.T) {
	p := newPair(t, HostOptions{}, headless.Options{})
	a := p.dial("a").start()
	wa := a.newWindow(platform.WindowOptions{Title: "a11y"})
	a.configured()
	hw := p.window(0)
	hw.Inject(platform.AccessibilityEvent{Active: true})
	a.waitEvent("the activation", isType[platform.AccessibilityEvent])
	const page = "main \"\"\n\tbutton \"Save\"\n\tbutton \"Gone\"\n\tnav \"\"\n\t\tbutton \"Moved\"\n\t\"One\""
	a.ui(func() { wa.SetAccessibility(treeUpdate(t, page)) })
	waitFor(t, "the tree", func() bool { return hw.AccessTree() != nil })
	id := func(name string) platform.AccessID {
		t.Helper()
		var found platform.AccessID
		hw.AccessTree().Walk(func(n *platform.AccessNode, _ int) bool {
			if n.Name == name {
				found = n.ID
			}
			return true
		})
		if found == 0 {
			t.Fatalf("no %q in\n%v", name, hw.AccessTree())
		}
		return found
	}
	save, moved := id("Save"), id("Moved")
	act := func(n platform.AccessID, v string) {
		hw.Inject(platform.AccessActionEvent{Node: n, Action: platform.AccessActionSetValue, Value: v})
	}

	// Frozen and then not, without a swap: the same build gets it.
	p.ui(p.host.Freeze)
	act(save, "resumed")
	p.ui(p.host.Unfreeze)
	if got := a.waitEvent("the action", isType[platform.AccessActionEvent]).(platform.AccessActionEvent); got.Node != 3 || got.Value != "resumed" {
		t.Errorf("after an unfreeze: %+v", got)
	}

	p.ui(p.host.Freeze)
	act(save, "saved")
	act(id("Gone"), "gone")
	act(moved, "moved")
	b := p.dial("b").start()
	wb := b.newWindow(platform.WindowOptions{Title: "a11y"})
	cb := p.child(1)
	b.configured()
	b.waitEvent("B's frame", isType[platform.FrameEvent])
	b.presentNow(wb, 1, nil)
	waitChan(t, cb.FirstFrame(), "B's first frame")
	p.promote(cb)
	b.waitEvent("B's activation", isType[platform.AccessibilityEvent])
	act(save, "late") // after the swap, before B's tree
	before := len(hw.AccessUpdates())
	b.ui(func() {
		// A window without a frame yet has its root alone: it changes nothing.
		wb.SetAccessibility(platform.AccessUpdate{Root: 1, Focus: 1, Nodes: []platform.AccessNode{{ID: 1, Kind: platform.AccessRoot}}})
		wb.SetAccessibility(treeUpdate(t, "main \"\"\n\tbutton \"New\"\n\tbutton \"Save\"\n\tnav \"\"\n\tsection \"\"\n\t\tbutton \"Moved\"\n\t\"Two\""))
	})
	for _, want := range []platform.AccessActionEvent{{Node: 4, Value: "saved"}, {Node: 7, Value: "moved"}, {Node: 4, Value: "late"}} {
		want.Action = platform.AccessActionSetValue
		if got := b.waitEvent("an action", isType[platform.AccessActionEvent]); got != want {
			t.Errorf("B got %+v, want %+v", got, want)
		}
	}
	us := hw.AccessUpdates()[before:]
	if len(us) != 1 {
		t.Fatalf("the reload sent %d updates", len(us))
	}
	var sent []string
	for _, n := range us[0].Nodes {
		sent = append(sent, strings.Join(strings.Fields(n.Kind.String()+" "+n.Role+" "+n.Name+n.Text), " "))
	}
	slices.Sort(sent)
	if got, want := strings.Join(sent, ", "), "element button New, element main, element nav, element section, text Two"; got != want {
		t.Errorf("the reload sent %s; want %s", got, want)
	}
	if id("Save") != save || id("Moved") != moved {
		t.Error("the nodes of the old build have other IDs")
	}
	// The ends of a range are B's texts too, and one of A's is no range.
	var two platform.AccessID
	hw.AccessTree().Walk(func(n *platform.AccessNode, _ int) bool {
		if n.Kind == platform.AccessText {
			two = n.ID
		}
		return true
	})
	sel := func(id platform.AccessID, at int) platform.AccessTextRange {
		return platform.AccessTextRange{Anchor: platform.AccessTextPosition{Node: id}, Focus: platform.AccessTextPosition{Node: id, Offset: at}}
	}
	for _, r := range []platform.AccessTextRange{sel(1<<50, 1), sel(two, 2)} {
		hw.Inject(platform.AccessActionEvent{Node: hw.AccessTree().Root(), Action: platform.AccessActionSetSelection, Range: r})
	}
	if got := b.waitEvent("a selection", isType[platform.AccessActionEvent]); got != (platform.AccessActionEvent{Node: 1, Action: platform.AccessActionSetSelection, Range: sel(8, 2)}) {
		t.Errorf("B got %+v", got)
	}
	if hw.AccessIgnored() != 0 {
		t.Errorf("%d updates ignored", hw.AccessIgnored())
	}
}
