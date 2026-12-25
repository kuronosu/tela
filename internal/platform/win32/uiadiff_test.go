package win32

import (
	"slices"
	"strings"
	"testing"

	"github.com/kuronosu/tela/internal/platform"
)

// changes applies a change of nodes to the tree of u and returns the IDs of
// the properties raised, "id@node" in order, without the other events.
func changes(t *testing.T, u platform.AccessUpdate, known func(platform.AccessID) bool, change func(n map[platform.AccessID]*platform.AccessNode)) []string {
	t.Helper()
	t0 := applyTree(t, nil, u)
	next := u.Clone()
	byID := map[platform.AccessID]*platform.AccessNode{}
	for i := range next.Nodes {
		byID[next.Nodes[i].ID] = &next.Nodes[i]
	}
	change(byID)
	var sent []platform.AccessNode // as core: the nodes that changed
	for i := range next.Nodes {
		if !next.Nodes[i].Equal(&u.Nodes[i]) {
			sent = append(sent, next.Nodes[i])
		}
	}
	next.Nodes = sent
	s0, s1 := newUIASnapshot(t0), newUIASnapshot(applyTree(t, t0, next))
	var out []string
	for line := range strings.Lines(eventString(uiaEvents(s0, s1, &next, known))) {
		if f := strings.Fields(line); f[0] == "property" {
			out = append(out, f[1]+"@"+strings.TrimSuffix(f[3], ":"))
		}
	}
	return out
}

// TestUIAPropertyChanges: each field that changes raises the event of its
// property, also when it is the only one, and none of the others.
func TestUIAPropertyChanges(t *testing.T) {
	const x = platform.AccessID(2)
	type node = platform.AccessNode
	click := platform.AccessActionsOf(platform.AccessActionDefault)
	ranged := node{Role: "slider", Value: "50 %", Range: platform.AccessRange{Now: 50, Max: 100, HasNow: true, HasMin: true, HasMax: true},
		Actions: platform.AccessActionsOf(platform.AccessActionSetNumber)}
	scroller := node{Role: "group", States: platform.AccessScrollable, Actions: platform.AccessActionsOf(platform.AccessActionScrollBy),
		Scroll: platform.AccessScroll{ViewW: 100, ViewH: 100, ContentW: 100, ContentH: 400}}
	for _, c := range []struct {
		name   string
		n      node
		change func(n *node)
		want   string
	}{
		{"name", node{Role: "button", Name: "A"}, func(n *node) { n.Name = "B" }, "30005"},
		{"role", node{Role: "button"}, func(n *node) { n.Role = "link" }, "30003 30012 30101"},
		{"description", node{Role: "group"}, func(n *node) { n.Description = "x" }, "30159 30013"},
		{"placeholder", node{Role: "textbox"}, func(n *node) { n.Placeholder = "x" }, "30013"},
		{"shortcut", node{Role: "button"}, func(n *node) { n.KeyShortcuts = "Control+S" }, "30006"},
		{"disabled", node{Role: "button"}, func(n *node) { n.States = platform.AccessDisabled }, "30010"},
		{"password", node{Role: "textbox"}, func(n *node) { n.States = platform.AccessProtected }, "30019"},
		{"position", node{Role: "listitem", PosInSet: 2, SetSize: 4}, func(n *node) { n.PosInSet = 3 }, "30152 30102"},
		{"size of set", node{Role: "listitem", PosInSet: 2, SetSize: 4}, func(n *node) { n.SetSize = 5 }, "30153 30102"},
		{"heading level", node{Role: "heading", Level: 2}, func(n *node) { n.Level = 0 }, "30154 30173 30102"},
		{"sort", node{Role: "columnheader"}, func(n *node) { n.Sort = "ascending" }, "30026 30102"},
		{"current", node{Role: "link"}, func(n *node) { n.Current = "page" }, "30102"},
		{"busy", node{Role: "group"}, func(n *node) { n.States = platform.AccessBusy }, "30102"},
		{"orientation", node{Role: "slider"}, func(n *node) { n.Orientation = "vertical" }, "30023"},
		{"live", node{Role: "group"}, func(n *node) { n.Live = "polite" }, "30135"},
		{"value text alone", ranged, func(n *node) { n.Value = "half" }, "30045"},
		{"number alone", ranged, func(n *node) { n.Range.Now = 51 }, "30047"},
		{"limits", ranged, func(n *node) { n.Range.Min, n.Range.Max = -5, 200 }, "30049 30050"},
		{"no number", ranged, func(n *node) { n.Actions = 0 }, "30048"},
		{"read only", node{Role: "textbox", Actions: platform.AccessActionsOf(platform.AccessActionSetValue)},
			func(n *node) { n.States = platform.AccessReadOnly }, "30102 30046"},
		{"checked", node{Role: "checkbox", Checked: platform.ToggleFalse}, func(n *node) { n.Checked = platform.ToggleMixed }, "30102 30086"},
		{"expanded", node{Role: "treeitem", Expanded: platform.ToggleFalse}, func(n *node) { n.Expanded = platform.ToggleTrue }, "30102 30070"},
		{"popup", node{Role: "button", Actions: click}, func(n *node) { n.HasPopup = "menu" }, "30102 30028 30070"},
		{"selected", node{Role: "option", Selected: platform.ToggleFalse}, func(n *node) { n.Selected = platform.ToggleTrue }, "30102 30079"},
		{"modal", node{Role: "dialog"}, func(n *node) { n.States = platform.AccessModal }, "30102 30077"},
		{"multi-selectable", node{Role: "listbox"}, func(n *node) { n.States = platform.AccessMultiSelectable }, "30102 30060"},
		{"required", node{Role: "listbox"}, func(n *node) { n.States = platform.AccessRequired }, "30025 30102 30061"},
		{"label", node{Role: "textbox"}, func(n *node) { n.LabelledBy = []platform.AccessID{3} }, "30018"},
		{"described by", node{Role: "textbox"}, func(n *node) { n.DescribedBy = 3 }, "30105"},
		{"error of a valid field", node{Role: "textbox"}, func(n *node) { n.ErrorMessage = 3 }, ""},
		{"controls", node{Role: "button"}, func(n *node) { n.Controls = 3 }, "30104"},
		{"moved", node{Role: "button"}, func(n *node) { n.Bounds.X = 9 }, "30001"},
		{"moved out", node{Role: "button"}, func(n *node) { n.Bounds.X = 900 }, "30001 30022"},
		{"scrolled", scroller, func(n *node) { n.Scroll.Y = 30 }, "30055"},
		{"content", scroller, func(n *node) { n.Scroll.ContentW = 200 }, "30057 30054 30053"},
		{"no longer scrolls", scroller, func(n *node) { n.Scroll, n.States, n.Actions = platform.AccessScroll{}, 0, 0 }, "30034"},
		{"focused", node{Role: "button"}, func(n *node) { n.States = platform.AccessFocused }, ""},
	} {
		c.n.ID, c.n.Kind, c.n.Bounds = x, platform.AccessElement, platform.Rect{W: 100, H: 100}
		u := platform.AccessUpdate{Root: 1, Focus: 1, Nodes: []platform.AccessNode{
			{ID: 1, Kind: platform.AccessRoot, Bounds: platform.Rect{W: 400, H: 300}, Children: []platform.AccessID{x, 3}}, c.n,
			{ID: 3, Kind: platform.AccessElement, Role: "paragraph", Name: "P"}}}
		var want []string
		for _, id := range strings.Fields(c.want) {
			want = append(want, id+"@2")
		}
		got := changes(t, u, allKnown, func(n map[platform.AccessID]*platform.AccessNode) { c.change(n[x]) })
		if !slices.Equal(got, want) {
			t.Errorf("%s: %v, want %v", c.name, got, want)
		}
	}
	// Where a node is matters only to a client that has it.
	u := loginTree()
	move := func(n map[platform.AccessID]*platform.AccessNode) {
		for _, m := range n {
			m.Bounds.Y -= 5
		}
	}
	only5 := func(id platform.AccessID) bool { return id == 5 }
	if got := changes(t, u, only5, move); !slices.Equal(got, []string{"30001@5"}) {
		t.Errorf("a scroll raised %v", got)
	}
}

// TestUIAScrollMoves: a scroll container sent alone raises its percent and, for
// a client that has them, the places of what shows in it or did, but not of what
// is in the update or was out of sight all along, inside the window or not.
func TestUIAScrollMoves(t *testing.T) {
	list := platform.AccessNode{ID: 2, Role: "list", States: platform.AccessScrollable, Actions: platform.AccessActionsOf(platform.AccessActionScrollBy),
		Scroll: platform.AccessScroll{ViewW: 400, ViewH: 100, ContentW: 400, ContentH: 1000}, Bounds: platform.Rect{Y: 200, W: 400, H: 100}, Origin: platform.Point{Y: 200}}
	u := platform.AccessUpdate{Root: 1, Focus: 1, Nodes: []platform.AccessNode{{ID: 1, Kind: platform.AccessRoot, Bounds: platform.Rect{W: 400, H: 300}, Children: []platform.AccessID{2}}}}
	for i := range platform.AccessID(10) {
		list.Children = append(list.Children, 3+i)
		u.Nodes = append(u.Nodes, platform.AccessNode{ID: 3 + i, Role: "listitem", Scroller: 2, Bounds: platform.Rect{Y: 100 * float32(i), W: 400, H: 100}})
	}
	u.Nodes = append(u.Nodes, list)
	scroll := func(n map[platform.AccessID]*platform.AccessNode) {
		n[2].Scroll.Y, n[2].Origin.Y = 400, -200
	}
	not8 := func(id platform.AccessID) bool { return id != 8 }
	for _, c := range []struct {
		name   string
		known  func(platform.AccessID) bool
		change func(n map[platform.AccessID]*platform.AccessNode)
		want   []string
	}{
		{"scroll", allKnown, scroll, []string{"30055@2", "30001@3", "30022@3", "30001@7", "30022@7"}}, // the first item goes, the fifth comes
		{"half an item", not8, func(n map[platform.AccessID]*platform.AccessNode) {
			scroll(n)
			n[2].Origin.Y -= 50
		}, []string{"30055@2", "30001@3", "30022@3", "30001@7", "30022@7"}}, // the client does not have the sixth
		{"a shorter window", allKnown, func(n map[platform.AccessID]*platform.AccessNode) { n[1].Bounds.H = 200 }, []string{"30022@2", "30022@3"}},
		{"a higher list", allKnown, func(n map[platform.AccessID]*platform.AccessNode) {
			n[2].Bounds, n[2].Origin.Y = platform.Rect{Y: 100, W: 400, H: 200}, 100
		}, []string{"30001@2", "30001@3", "30001@4", "30022@4"}},
		{"a narrower list", allKnown, func(n map[platform.AccessID]*platform.AccessNode) { n[2].Bounds.W = 200 }, []string{"30001@2"}},
	} {
		if got := changes(t, u, c.known, c.change); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

func TestUIATableChanges(t *testing.T) {
	type nodes = map[platform.AccessID]*platform.AccessNode
	for _, c := range []struct {
		name   string
		change func(n nodes)
		want   []string
	}{
		{"counts", func(n nodes) { n[2].RowCount, n[2].ColCount = 200, 9 }, []string{"30062@2", "30063@2"}},
		{"a row", func(n nodes) { n[7].RowIndex = 50 }, []string{"30064@14", "30064@15", "30064@16"}},
		{"a cell", func(n nodes) { n[16].ColIndex, n[16].ColSpan = 5, 2 }, []string{"30065@16", "30067@16"}},
		{"nothing moves", func(n nodes) { n[15].ColIndex = 2 }, nil}, // where it was
	} {
		if got := changes(t, gridTree(), allKnown, c.change); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
	wrapped := gridTree()
	row := slices.IndexFunc(wrapped.Nodes, func(n platform.AccessNode) bool { return n.ID == 7 })
	wrapped.Nodes[row].Children = []platform.AccessID{50}
	wrapped.Nodes = append(wrapped.Nodes, platform.AccessNode{ID: 50, Role: "generic", Children: []platform.AccessID{14, 15, 16}})
	if got, want := changes(t, wrapped, allKnown, func(n nodes) { n[7].RowIndex = 50 }), []string{"30064@14", "30064@15", "30064@16"}; !slices.Equal(got, want) {
		t.Errorf("a row whose cells are in an element of it: %v, want %v", got, want)
	}
	none := func(platform.AccessID) bool { return false }
	if got := changes(t, gridTree(), none, func(n nodes) { n[7].RowIndex = 50 }); got != nil {
		t.Errorf("cells that no client has: %v", got)
	}
}

// TestUIACultureChanges: a language changes that of what is inside, but for
// what has its own.
func TestUIACultureChanges(t *testing.T) {
	was := uiaLocaleID
	uiaLocaleID = func(tag string) int32 { return map[string]int32{"es": 1, "ja": 2, "fr": 3}[tag] }
	defer func() { uiaLocaleID = was }()
	u := docTree()
	u.Nodes[4].Language = "ja" // the bold element, 5
	got := changes(t, u, allKnown, func(n map[platform.AccessID]*platform.AccessNode) { n[3].Language = "fr" })
	if want := []string{"30015@3", "30015@4", "30015@7"}; !slices.Equal(got, want) {
		t.Errorf("%v, want %v", got, want)
	}
}

func TestUIAScroll(t *testing.T) {
	s := platform.AccessScroll{Y: 75, ViewW: 200, ViewH: 100, ContentW: 200, ContentH: 400}
	for id, want := range map[int32]uiaVal{
		uiaHorizontalScrollPercentPropertyID: uiaF(uiaScrollNoScroll), uiaVerticalScrollPercentPropertyID: uiaF(25),
		uiaHorizontalViewSizePropertyID: uiaF(100), uiaVerticalViewSizePropertyID: uiaF(25),
		uiaHorizontallyScrollablePropertyID: uiaB(false), uiaVerticallyScrollablePropertyID: uiaB(true),
	} {
		if got := uiaScrollValue(s, id); got != want {
			t.Errorf("property %d = %+v, want %+v", id, got, want)
		}
	}
	for a, want := range map[int32]float32{uiaScrollLargeDecrement: -87.5, uiaScrollSmallDecrement: -40, uiaScrollNoAmount: 0,
		uiaScrollLargeIncrement: 87.5, uiaScrollSmallIncrement: 40} {
		if got, ok := uiaScrollAmount(a, 100); got != want || !ok {
			t.Errorf("amount %d = %v, %v", a, got, ok)
		}
	}
	if _, ok := uiaScrollAmount(5, 100); ok {
		t.Error("an amount there is not")
	}
	for p, want := range map[float64]bool{0: true, 100: true, -1: true, -2: false, 100.5: false} {
		if uiaScrollPercentOK(p) != want {
			t.Errorf("percent %v", p)
		}
	}
}

func TestUIASelectAction(t *testing.T) {
	const sel, add, remove = platform.AccessActionSelect, platform.AccessActionAddToSelection, platform.AccessActionRemoveFromSelection
	const click = platform.AccessActionDefault
	off, on := platform.ToggleFalse, platform.ToggleTrue
	for _, c := range []struct {
		name            string
		role            string
		actions         []platform.AccessAction
		first, selected platform.AccessToggle // of another item, and of this one
		op, want        platform.AccessAction
		ok              bool
	}{
		{"select", "option", []platform.AccessAction{click, sel}, off, off, sel, sel, true},
		{"select the selected", "option", []platform.AccessAction{click, sel}, off, on, sel, 0, true},
		{"add in a list of several", "option", []platform.AccessAction{click, sel, add}, on, off, add, add, true},
		{"add in a list of one, empty", "option", []platform.AccessAction{click, sel}, off, off, add, sel, true},
		{"add in a list of one, taken", "option", []platform.AccessAction{click, sel}, on, off, add, 0, false},
		{"remove", "option", []platform.AccessAction{click, sel, remove}, off, on, remove, remove, true},
		{"remove the one there must be", "option", []platform.AccessAction{click, sel}, off, on, remove, 0, false},
		{"remove what is not selected", "option", []platform.AccessAction{click, sel}, on, off, remove, 0, true},
		{"an item that is clicked", "option", []platform.AccessAction{click}, on, off, sel, click, true},
		{"one that is clicked off", "gridcell", []platform.AccessAction{click}, off, on, remove, click, true},
		{"a tab", "tab", []platform.AccessAction{click}, on, off, sel, click, true},
		{"the tab that shows", "tab", []platform.AccessAction{click}, off, on, sel, 0, true},
		{"no tab", "tab", []platform.AccessAction{click}, off, on, remove, 0, false},
	} {
		u := platform.AccessUpdate{Root: 1, Focus: 1, Nodes: []platform.AccessNode{
			{ID: 1, Kind: platform.AccessRoot, Children: []platform.AccessID{2}},
			{ID: 2, Kind: platform.AccessElement, Role: "listbox", Children: []platform.AccessID{3, 4}},
			{ID: 3, Kind: platform.AccessElement, Role: c.role, Selected: c.first},
			{ID: 4, Kind: platform.AccessElement, Role: c.role, Selected: c.selected, Actions: platform.AccessActionsOf(c.actions...)},
		}}
		s := newUIASnapshot(applyTree(t, nil, u))
		n, _ := s.node(4)
		if got, ok := s.selectAction(n, c.op); got != c.want || ok != c.ok {
			t.Errorf("%s: %v, %v, want %v, %v", c.name, got, ok, c.want, c.ok)
		}
	}
	for _, c := range []struct {
		name           string
		list           platform.AccessNode
		item           []platform.AccessAction
		multi, require bool
	}{
		{"nothing said", platform.AccessNode{}, []platform.AccessAction{click}, false, false},
		{"always one", platform.AccessNode{}, []platform.AccessAction{sel}, false, true},
		{"one or none", platform.AccessNode{Actions: platform.AccessActionsOf(platform.AccessActionClearSelection)}, []platform.AccessAction{sel}, false, false},
		{"several", platform.AccessNode{Actions: platform.AccessActionsOf(platform.AccessActionClearSelection)}, []platform.AccessAction{sel, add}, true, false},
		{"all", platform.AccessNode{Actions: platform.AccessActionsOf(platform.AccessActionClearSelection, platform.AccessActionSelectAll)}, nil, true, false},
		{"aria", platform.AccessNode{States: platform.AccessMultiSelectable | platform.AccessRequired}, []platform.AccessAction{click}, true, true},
	} {
		c.list.ID, c.list.Kind, c.list.Role, c.list.Children = 2, platform.AccessElement, "listbox", []platform.AccessID{3}
		s := newUIASnapshot(applyTree(t, nil, platform.AccessUpdate{Root: 1, Focus: 1, Nodes: []platform.AccessNode{
			{ID: 1, Kind: platform.AccessRoot, Children: []platform.AccessID{2}}, c.list,
			{ID: 3, Kind: platform.AccessElement, Role: "group", Children: []platform.AccessID{4}},
			{ID: 4, Kind: platform.AccessElement, Role: "option", Selected: off, Actions: platform.AccessActionsOf(c.item...)},
		}}))
		n, _ := s.node(2)
		if got := s.canSelectMultiple(n); got != c.multi {
			t.Errorf("%s: CanSelectMultiple %v", c.name, got)
		}
		if got := s.selectionRequired(n); got != c.require {
			t.Errorf("%s: IsSelectionRequired %v", c.name, got)
		}
	}
}
