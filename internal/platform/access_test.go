package platform

import (
	"math"
	"reflect"
	"slices"
	"testing"
)

// fullNode returns a node with every field set.
func fullNode() AccessNode {
	return AccessNode{
		ID: 7, Kind: AccessElement, Role: "slider", Name: "Volume", Description: "Output", Value: "40",
		Text: "t", URL: "https://example.com", Placeholder: "p", KeyShortcuts: "Control+V", AutomationID: "volume", Language: "es",
		Range:  AccessRange{Now: 40, Min: 0, Max: 100, HasNow: true, HasMin: true, HasMax: true},
		States: AccessFocusable | AccessFocused, Checked: ToggleTrue, Pressed: ToggleMixed, Selected: ToggleFalse, Expanded: ToggleTrue,
		Actions: AccessActionsOf(AccessActionIncrement, AccessActionDecrement),
		Level:   2, PosInSet: 3, SetSize: 9, RowCount: 4, RowIndex: 2, ColCount: 5, ColIndex: 3, RowSpan: 2, ColSpan: 2,
		Sort: "ascending", Current: "page", HasPopup: "menu", Orientation: "horizontal", AutoComplete: "list",
		Live: "polite", LiveRoot: 7, Controls: 8, ActiveDescendant: 9,
		LabelledBy: []AccessID{12}, DescribedBy: 13, ErrorMessage: 14,
		Selection: AccessSelection{Anchor: 1, Focus: 2}, HasSelection: true,
		Key: "li@k:3", Scroll: AccessScroll{Y: 40, ViewW: 100, ViewH: 50, ContentW: 100, ContentH: 200},
		Layout:   FixedAccessText([]AccessLine{{End: 1}}, [][]AccessChar{{{End: 1}}}),
		Style:    &AccessTextStyle{Family: "Inter", Size: 16},
		Bounds:   Rect{X: 1, Y: 2, W: 3, H: 4},
		Children: []AccessID{10, 11},
	}
}

// TestAccessNodeEqualCoversEveryField: changing any field of a node makes
// it unequal, so a field added to AccessNode but not to Equal fails here.
func TestAccessNodeEqualCoversEveryField(t *testing.T) {
	base := fullNode()
	if c := base.Clone(); !base.Equal(&c) {
		t.Fatal("a node is not equal to its clone")
	}
	typ := reflect.TypeOf(base)
	for i := range typ.NumField() {
		c := base.Clone()
		f := reflect.ValueOf(&c).Elem().Field(i)
		switch f.Kind() {
		case reflect.String:
			f.SetString(f.String() + "x")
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
			case reflect.Int:
				g.SetInt(g.Int() + 1)
			default:
				t.Fatalf("field %s: unexpected struct field kind %v", typ.Field(i).Name, g.Kind())
			}
		case reflect.Slice:
			f.Set(reflect.Append(f, reflect.ValueOf(AccessID(12))))
		case reflect.Pointer:
			f.SetZero()
		default:
			t.Fatalf("field %s of kind %v: extend this test", typ.Field(i).Name, f.Kind())
		}
		if base.Equal(&c) {
			t.Errorf("Equal ignores AccessNode.%s", typ.Field(i).Name)
		}
	}
}

// TestAccessNodeStrings: Strings has every string field.
func TestAccessNodeStrings(t *testing.T) {
	n := fullNode()
	for _, s := range n.Strings() {
		*s = ""
	}
	v := reflect.ValueOf(n)
	for i := range v.NumField() {
		if f := v.Field(i); f.Kind() == reflect.String && f.String() != "" {
			t.Errorf("Strings lacks AccessNode.%s", v.Type().Field(i).Name)
		}
	}
}

func TestAccessNodeIgnored(t *testing.T) {
	for _, c := range []struct {
		n    AccessNode
		want bool
	}{
		{AccessNode{Role: "generic"}, true},
		{AccessNode{Role: "none"}, true},
		{AccessNode{Role: "presentation", States: AccessFocusable}, true},
		{AccessNode{Role: "generic", States: AccessFocusable}, false},
		{AccessNode{Role: "generic", States: AccessScrollable}, false},
		{AccessNode{Role: "generic", Actions: AccessActionsOf(AccessActionDefault)}, false},
		{AccessNode{Role: "generic", Live: "polite"}, false},
		{AccessNode{Role: "generic", Name: "Toolbar"}, false},
		{AccessNode{Role: "button"}, false},
		{AccessNode{Kind: AccessText}, false},
		{AccessNode{Kind: AccessRoot}, false},
	} {
		if got := c.n.Ignored(); got != c.want {
			t.Errorf("%+v Ignored = %v", c.n, got)
		}
	}
}

func TestAccessActionsSet(t *testing.T) {
	s := AccessActionsOf(AccessActionDefault, AccessActionShowMenu)
	if !s.Has(AccessActionDefault) || !s.Has(AccessActionShowMenu) || s.Has(AccessActionFocus) || s.Has(0) || s.Has(200) {
		t.Errorf("set %v", s)
	}
	if got := s.String(); got != "default|show-menu" {
		t.Errorf("String %q", got)
	}
	for a := AccessActionDefault; a < accessActionEnd; a++ {
		if s := AccessActionsOf(a); a.String() == "" || !s.Has(a) || s.String() != a.String() {
			t.Errorf("action %d: %q in the set %q", a, a, s)
		}
	}
	if got := (AccessFocused | AccessInline | 1<<30).String(); got != "focused|inline|0x40000000" {
		t.Errorf("states %q", got)
	}
}

func TestCheckAccessUpdate(t *testing.T) {
	ok := AccessUpdate{Root: 1, Focus: 1, Nodes: []AccessNode{{ID: 1, Kind: AccessRoot, Children: []AccessID{2}}, {ID: 2, Role: "button"}}}
	CheckAccessUpdate(&ok)
	for _, c := range []struct {
		name, want string
		change     func(u *AccessUpdate)
	}{
		{"no root", "Root is 0", func(u *AccessUpdate) { u.Root = 0 }},
		{"no focus", "Focus is 0", func(u *AccessUpdate) { u.Focus = 0 }},
		{"ID 0", "has ID 0", func(u *AccessUpdate) { u.Nodes[1].ID = 0 }},
		{"twice", "listed twice", func(u *AccessUpdate) { u.Nodes[1].ID = 1 }},
		{"kind", "unknown kind", func(u *AccessUpdate) { u.Nodes[1].Kind = 9 }},
		{"element without role", "elements have a role", func(u *AccessUpdate) { u.Nodes[1].Role = "" }},
		{"text with role", "elements have a role", func(u *AccessUpdate) { u.Nodes[1].Kind = AccessText }},
		{"second root", "is a root but Root", func(u *AccessUpdate) { u.Nodes[1].Kind, u.Nodes[1].Role = AccessRoot, "" }},
		{"root not a root", "not a root", func(u *AccessUpdate) {
			u.Root, u.Focus, u.Nodes[0].Kind, u.Nodes[0].Role = 2, 2, AccessElement, "generic"
		}},
		{"text with children", "text node 2 has children", func(u *AccessUpdate) {
			u.Nodes[1].Kind, u.Nodes[1].Role, u.Nodes[1].Children = AccessText, "", []AccessID{3}
		}},
		{"toggle", "invalid toggle", func(u *AccessUpdate) { u.Nodes[1].Checked = 7 }},
		{"utf-8", "not valid UTF-8", func(u *AccessUpdate) { u.Nodes[1].Name = "\xff" }},
		{"utf-8 ID", "not valid UTF-8", func(u *AccessUpdate) { u.Nodes[1].AutomationID = "\xff" }},
		{"utf-8 key", "not valid UTF-8", func(u *AccessUpdate) { u.Nodes[1].Key = "\xff" }},
		{"NaN", "must be finite", func(u *AccessUpdate) { u.Nodes[1].Bounds.X = float32(math.NaN()) }},
		{"scroll", "it must be finite", func(u *AccessUpdate) { u.Nodes[1].Scroll.Y = float32(math.Inf(1)) }},
		{"origin", "it must be finite", func(u *AccessUpdate) { u.Nodes[1].Origin.X = float32(math.NaN()) }},
		{"its own scroller", "its own Scroller", func(u *AccessUpdate) { u.Nodes[1].Scroller = 2 }},
		{"negative", "negative size", func(u *AccessUpdate) { u.Nodes[1].Bounds.W = -1 }},
		{"child 0", "child with ID 0", func(u *AccessUpdate) { u.Nodes[0].Children = []AccessID{0} }},
		{"label 0", "labelled by a node with ID 0", func(u *AccessUpdate) { u.Nodes[1].LabelledBy = []AccessID{3, 0} }},
		{"announcement", "announcement 0", func(u *AccessUpdate) { u.Announcements = []Announcement{{Text: "\xfe"}} }},
	} {
		u := ok.Clone()
		c.change(&u)
		expectPanic(t, c.want, func() { CheckAccessUpdate(&u) })
	}
}

func TestCheckAccessActionEvent(t *testing.T) {
	if p := CheckAccessActionEvent(AccessActionEvent{Node: 3, Action: AccessActionScrollBy, DY: 20}); p != "" {
		t.Errorf("a valid action: %s", p)
	}
	for _, e := range []AccessActionEvent{
		{Node: 3},
		{Node: 3, Action: accessActionEnd},
		{Action: AccessActionFocus},
		{Node: 3, Action: AccessActionScrollBy, DX: float32(math.Inf(1))},
		{Node: 3, Action: AccessActionSetSelection, Selection: AccessSelection{Anchor: -1}},
		{Node: 1, Action: AccessActionSetSelection, Range: AccessTextRange{Anchor: AccessTextPosition{Node: 2}}},
		{Node: 1, Action: AccessActionSetSelection, Range: AccessTextRange{AccessTextPosition{Node: 2}, AccessTextPosition{2, -1}}},
		{Node: 3, Action: AccessActionSetValue, Value: "\xff"},
		{Node: 3, Action: AccessActionSetNumber, Number: math.NaN()},
		{Node: 3, Action: AccessActionSetNumber, Number: math.Inf(-1)},
	} {
		if CheckAccessActionEvent(e) == "" {
			t.Errorf("%+v accepted", e)
		}
	}
}

// TestAccessTreeApply: updates build the tree, unreachable nodes go, and
// invalid updates leave the tree as it was.
func TestAccessTreeApply(t *testing.T) {
	var tr *AccessTree
	if tr.Len() != 0 || tr.Root() != 0 || tr.String() != "" {
		t.Fatal("the nil tree is not empty")
	}
	first := AccessUpdate{Root: 1, Focus: 1, Nodes: []AccessNode{
		{ID: 1, Kind: AccessRoot, Children: []AccessID{2, 4}},
		{ID: 2, Role: "list", Children: []AccessID{3}},
		{ID: 3, Role: "listitem", Children: []AccessID{5}},
		{ID: 5, Kind: AccessText, Text: "One"},
		{ID: 4, Role: "button", Name: "Add"},
		{ID: 9, Role: "button", Name: "Unreachable"},
	}}
	tr, removed, err := tr.Apply(&first)
	if err != nil || len(removed) != 0 {
		t.Fatalf("first update: %v, removed %v", err, removed)
	}
	want := "root\n  list\n    listitem\n      text \"One\"\n  button \"Add\"\n"
	if got := tr.String(); got != want || tr.Len() != 5 {
		t.Errorf("tree (%d nodes)\n%s\nwant\n%s", tr.Len(), got, want)
	}
	// Removing the list item drops its text too; the focus moves.
	next, removed, err := tr.Apply(&AccessUpdate{Root: 1, Focus: 4, Nodes: []AccessNode{
		{ID: 2, Role: "list"},
		{ID: 4, Role: "button", Name: "Add", States: AccessFocused},
	}})
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(removed)
	if !slices.Equal(removed, []AccessID{3, 5}) || next.Len() != 3 || next.Focus() != 4 {
		t.Errorf("removed %v, %d nodes, focus %d", removed, next.Len(), next.Focus())
	}
	if n, _ := tr.Node(3); n == nil || tr.Len() != 5 {
		t.Error("Apply changed the tree it was called on")
	}
	for _, c := range []struct {
		name string
		u    AccessUpdate
	}{
		{"unknown child", AccessUpdate{Root: 1, Focus: 1, Nodes: []AccessNode{{ID: 2, Role: "list", Children: []AccessID{42}}}}},
		{"two parents", AccessUpdate{Root: 1, Focus: 1, Nodes: []AccessNode{{ID: 2, Role: "list", Children: []AccessID{4}}}}},
		{"cycle", AccessUpdate{Root: 1, Focus: 1, Nodes: []AccessNode{{ID: 4, Role: "button", Children: []AccessID{1}}}}},
		{"focus outside", AccessUpdate{Root: 1, Focus: 9}},
		{"unknown root", AccessUpdate{Root: 8, Focus: 8}},
	} {
		if got, _, err := next.Apply(&c.u); err == nil || got != next {
			t.Errorf("%s: err %v", c.name, err)
		}
	}
}

// TestAccessTreeLanguage: a node has its nearest ancestor's language.
func TestAccessTreeLanguage(t *testing.T) {
	var tr *AccessTree
	if tr.Language(1) != "" {
		t.Error("the empty tree has a language")
	}
	tr, _, err := tr.Apply(&AccessUpdate{Root: 1, Focus: 1, Nodes: []AccessNode{
		{ID: 1, Kind: AccessRoot, Children: []AccessID{2, 3}},
		{ID: 2, Role: "paragraph"},
		{ID: 3, Role: "generic", Language: "es", Children: []AccessID{4}},
		{ID: 4, Role: "generic", Children: []AccessID{5, 6}},
		{ID: 5, Kind: AccessText, Text: "Hola"},
		{ID: 6, Role: "paragraph", Language: "ja"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	for id, want := range map[AccessID]string{1: "", 2: "", 3: "es", 5: "es", 6: "ja", 9: ""} {
		if got := tr.Language(id); got != want {
			t.Errorf("node %d: %q, want %q", id, got, want)
		}
	}
}

func TestAccessScroll(t *testing.T) {
	s := AccessScroll{Y: 30, ViewW: 100, ViewH: 50, ContentW: 100, ContentH: 200}
	if x, y := s.Scrolls(); x || !y {
		t.Errorf("Scrolls = %v, %v", x, y)
	}
	if x, y := s.Percent(); x != -1 || y != 20 {
		t.Errorf("Percent = %v, %v, want -1, 20", x, y)
	}
	if x, y := s.ViewPercent(); x != 100 || y != 25 {
		t.Errorf("ViewPercent = %v, %v, want 100, 25", x, y)
	}
	for _, c := range []struct {
		x, y   float64
		dx, dy float32
	}{{-1, 50, 0, 45}, {50, -1, 0, 0}, {0, 0, 0, -30}, {0, 250, 0, 120}, {math.NaN(), math.NaN(), 0, 0}} {
		if dx, dy := s.By(c.x, c.y); dx != c.dx || dy != c.dy {
			t.Errorf("By(%v, %v) = %v, %v, want %v, %v", c.x, c.y, dx, dy, c.dx, c.dy)
		}
	}
	if x, y := (AccessScroll{}).Percent(); x != -1 || y != -1 {
		t.Errorf("a node that does not scroll: %v, %v", x, y)
	}
}
