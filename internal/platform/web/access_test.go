package web

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/platform/platformtest"
)

// fakeDOM is an accessDOM that behaves as a page does.
type fakeDOM struct {
	t     *testing.T
	elems map[platform.AccessID]*fakeElem
	ops   int
	sel   string
}

type fakeElem struct {
	tag    string
	attrs  map[string]string
	text   string
	place  place
	sel    textRange
	extent point
	at     point
	parent platform.AccessID
	kids   []platform.AccessID
}

func newFakeDOM(t *testing.T, root platform.AccessID) *fakeDOM {
	return &fakeDOM{t: t, elems: map[platform.AccessID]*fakeElem{root: {tag: "root", attrs: map[string]string{}}}}
}

func (d *fakeDOM) get(id platform.AccessID) *fakeElem {
	d.ops++
	e := d.elems[id]
	if e == nil {
		panic(fmt.Sprint("no element for ", id))
	}
	return e
}

func (d *fakeDOM) create(id platform.AccessID, tag string) {
	if d.elems[id] != nil {
		d.t.Fatalf("a second element for %d", id)
	}
	d.ops++
	d.elems[id] = &fakeElem{tag: tag, attrs: map[string]string{}}
}

func (d *fakeDOM) setAttr(id platform.AccessID, name, value string) {
	if value == "" {
		delete(d.get(id).attrs, name)
		return
	}
	d.get(id).attrs[name] = value
}
func (d *fakeDOM) setText(id platform.AccessID, text string) {
	e := d.get(id)
	e.text, e.sel = text, textRange{}
	d.unselect(id)
}
func (d *fakeDOM) setSelection(id platform.AccessID, r textRange) { d.get(id).sel = r }
func (d *fakeDOM) setPlace(id platform.AccessID, p place)         { d.get(id).place = p }

func (d *fakeDOM) setExtent(id platform.AccessID, size point) {
	e := d.get(id)
	if e.extent = size; size == (point{}) {
		e.at = point{}
	}
}

func (d *fakeDOM) scrollTo(id platform.AccessID, at point) {
	if d.get(id).extent == (point{}) {
		d.t.Errorf("%d does not scroll", id)
	}
	d.get(id).at = at
}

func (d *fakeDOM) selectText(a platform.AccessID, i int, b platform.AccessID, j int) {
	d.ops++
	d.sel = ""
	if a != 0 {
		_, _ = d.get(a), d.get(b)
		d.sel = fmt.Sprintf("%d:%d-%d:%d", a, i, b, j)
	}
}

// unselect loses the selection when what it is in may have changed.
func (d *fakeDOM) unselect(platform.AccessID) { d.sel = "" }

// reset is what a move in the page does to the elements inside id.
func (d *fakeDOM) reset(id platform.AccessID) {
	e := d.elems[id]
	e.at = point{}
	for _, k := range e.kids {
		d.reset(k)
	}
}

func (d *fakeDOM) unlink(id platform.AccessID) {
	e := d.get(id)
	if p := d.elems[e.parent]; p != nil {
		p.kids = slices.DeleteFunc(p.kids, func(k platform.AccessID) bool { return k == id })
	}
	e.parent = 0
}

func (d *fakeDOM) insert(parent, id, before platform.AccessID) {
	d.unlink(id)
	p := d.get(parent)
	at := len(p.kids)
	if before != 0 {
		if at = slices.Index(p.kids, before); at < 0 {
			d.t.Fatalf("insertBefore: %d is not a child of %d", before, parent)
		}
	}
	p.kids = slices.Insert(p.kids, at, id)
	d.elems[id].parent = parent
	d.reset(id)
	d.unselect(id)
}

func (d *fakeDOM) remove(id platform.AccessID) {
	d.unlink(id)
	for _, k := range d.elems[id].kids {
		d.elems[k].parent = 0
	}
	delete(d.elems, id)
}

// dump writes the page's tree from id.
func (d *fakeDOM) dump(id platform.AccessID) string {
	var b strings.Builder
	n := 0
	var walk func(id platform.AccessID, depth int)
	walk = func(id platform.AccessID, depth int) {
		n++
		e := d.elems[id]
		fmt.Fprintf(&b, "%s%d %s %q %v", strings.Repeat(" ", depth), id, e.tag, e.text, e.place)
		if e.sel != (textRange{}) {
			fmt.Fprintf(&b, " selected %v", e.sel)
		}
		if e.extent != (point{}) {
			fmt.Fprintf(&b, " scrolled %v of %v", e.at, e.extent)
		}
		for _, k := range slices.Sorted(maps.Keys(e.attrs)) {
			fmt.Fprintf(&b, " %s=%q", k, e.attrs[k])
		}
		b.WriteByte('\n')
		for _, k := range e.kids {
			walk(k, depth+1)
		}
	}
	walk(id, 0)
	if d.sel != "" {
		fmt.Fprintln(&b, "selection", d.sel)
	}
	if n != len(d.elems) {
		fmt.Fprintf(&b, "%d elements out of the page\n", len(d.elems)-n)
	}
	return b.String()
}

func (t *accessTree) walkTexts(f func(platform.AccessID)) {
	for _, id := range slices.Sorted(maps.Keys(t.nodes)) {
		if t.nodes[id].n.Kind == platform.AccessText {
			f(id)
		}
	}
}

// TestAccessTreeIncremental compares the elements after random updates with
// those a new tree makes of the same nodes.
func TestAccessTreeIncremental(t *testing.T) {
	for seed := range uint64(30) {
		s := platformtest.NewAccessScript(seed)
		d := newFakeDOM(t, 1)
		tr := &accessTree{win: "w"}
		u := s.First()
		tr.merge(&u)
		tr.flush(d)
		// The selection goes from one text to another, some of them gone.
		sel := func(i int) platform.AccessTextRange {
			var texts []platform.AccessID
			tr.walkTexts(func(id platform.AccessID) { texts = append(texts, id) })
			if len(texts) == 0 || i%10 < 3 {
				return platform.AccessTextRange{}
			}
			return platform.AccessTextRange{Anchor: platform.AccessTextPosition{Node: texts[i/6%len(texts)], Offset: 1},
				Focus: platform.AccessTextPosition{Node: texts[i/4%len(texts)], Offset: 3}}
		}
		for i := range 60 {
			u := s.Next()
			u.Selection = sel(i)
			tr.merge(&u)
			if i%3 == 0 {
				continue // several updates in one flush
			}
			d.ops = 0
			tr.flush(d)
			tr.flush(d)
			fd := newFakeDOM(t, 1)
			ft := &accessTree{win: "w"}
			full := s.First()
			full.Selection = u.Selection
			ft.merge(&full)
			ft.flush(fd)
			if got, want := d.dump(1), fd.dump(1); got != want {
				g, w := strings.Split(got, "\n"), strings.Split(want, "\n")
				for j := range min(len(g), len(w)) {
					if g[j] != w[j] {
						t.Fatalf("seed %d, step %d, line %d:\n got %s\nwant %s", seed, i, j, g[j], w[j])
					}
				}
				t.Fatalf("seed %d, step %d: %d lines, want %d", seed, i, len(g), len(w))
			}
		}
	}
}

func TestAccessAttributes(t *testing.T) {
	node := func(n platform.AccessNode) string {
		n.ID, n.Bounds = 2, platform.Rect{X: 10, Y: 20, W: 30, H: 40}
		d := newFakeDOM(t, 1)
		tr := &accessTree{win: "w"}
		tr.merge(&platform.AccessUpdate{Root: 1, Focus: 1, Nodes: []platform.AccessNode{
			{ID: 1, Kind: platform.AccessRoot, Children: []platform.AccessID{2}}, n}})
		tr.flush(d)
		return strings.TrimSpace(strings.SplitN(d.dump(1), "\n", 2)[1])
	}
	for _, tt := range []struct {
		n    platform.AccessNode
		want string
	}{
		{platform.AccessNode{Role: "button", Name: "Save", Pressed: platform.ToggleFalse, States: platform.AccessDisabled},
			`2 div "" {10 20 30 40} aria-disabled="true" aria-label="Save" aria-pressed="false" role="button"`},
		{platform.AccessNode{Role: "checkbox", Name: "All", Checked: platform.ToggleMixed},
			`2 div "" {10 20 30 40} aria-checked="mixed" aria-label="All" role="checkbox"`},
		{platform.AccessNode{Role: "link", Name: "Docs", URL: "/docs"}, `2 a "" {10 20 30 40} aria-label="Docs" href="/docs" tabindex="-1"`},
		{platform.AccessNode{Role: "heading", Level: 2, Name: "Hi"}, `2 div "" {10 20 30 40} aria-label="Hi" aria-level="2" role="heading"`},
		{platform.AccessNode{Kind: platform.AccessText, Text: "Hello"}, `2 span "Hello" {10 20 30 40}`},
		{platform.AccessNode{Role: "slider", Value: "50 %", Range: platform.AccessRange{Now: 5, Max: 10, HasNow: true, HasMin: true, HasMax: true},
			Actions: platform.AccessActionsOf(platform.AccessActionIncrement)},
			`2 range "" {10 20 30 40} aria-valuemax="10" aria-valuemin="0" aria-valuenow="5" aria-valuetext="50 %" tabindex="-1"`},
		{platform.AccessNode{Role: "generic", Name: "Chart", Actions: platform.AccessActionsOf(platform.AccessActionDefault)},
			`2 div "" {10 20 30 40} aria-label="Chart" role="group"`},
		{platform.AccessNode{Role: "textbox", Name: "City", Value: "Cali", Actions: platform.AccessActionsOf(platform.AccessActionSetValue)},
			`2 text "Cali" {10 20 30 40} aria-label="City" tabindex="-1"`},
		{platform.AccessNode{Role: "searchbox", Value: "a😀b", HasSelection: true, Selection: platform.AccessSelection{Anchor: 3, Focus: 1},
			States: platform.AccessMultiline | platform.AccessReadOnly},
			`2 textarea "a😀b" {10 20 30 40} selected {1 4 true} aria-multiline="true" aria-readonly="true" readonly="true" role="searchbox" tabindex="-1"`},
		{platform.AccessNode{Role: "table", ColCount: 5, RowCount: -1}, `2 div "" {10 20 30 40} aria-colcount="5" aria-rowcount="-1" role="table"`},
		{platform.AccessNode{Role: "cell", ColIndex: 3, ColSpan: 2, RowIndex: 7, RowSpan: 4},
			`2 div "" {10 20 30 40} aria-colindex="3" aria-colspan="2" aria-rowindex="7" aria-rowspan="4" role="cell"`},
		{platform.AccessNode{Role: "list", States: platform.AccessScrollable,
			Scroll: platform.AccessScroll{Y: 60, ViewW: 28, ViewH: 38, ContentW: 28, ContentH: 200}},
			`2 div "" {10 20 30 40} scrolled {0 60} of {30 202} role="list" tabindex="-1"`},
	} {
		if got := node(tt.n); got != tt.want {
			t.Errorf("%s:\n got %s\nwant %s", tt.n.Role, got, tt.want)
		}
	}
}

// TestAccessFieldFocus checks that the hidden input stands for the focused
// text field, in its place.
func TestAccessFieldFocus(t *testing.T) {
	d := newFakeDOM(t, 1)
	tr := &accessTree{win: "w"}
	f := platform.AccessNode{ID: 2, Role: "textbox", Name: "City", Value: "Cali", Actions: platform.AccessActionsOf(platform.AccessActionSetValue)}
	root := platform.AccessNode{ID: 1, Kind: platform.AccessRoot, Children: []platform.AccessID{2}}
	tr.merge(&platform.AccessUpdate{Root: 1, Focus: 1, Nodes: []platform.AccessNode{root, f}})
	tr.flush(d)
	tr.merge(&platform.AccessUpdate{Root: 1, Focus: 2})
	tr.flush(d)
	el := d.elems[2]
	if el.attrs["aria-owns"] != "winput" || el.attrs["aria-hidden"] != "true" || el.text != "Cali" {
		t.Errorf("the focused field: %q %v", el.text, el.attrs)
	}
	tr.merge(&platform.AccessUpdate{Root: 1, Focus: 1})
	tr.flush(d)
	if e := d.elems[2]; e != el || e.attrs["aria-label"] != "City" || e.attrs["aria-owns"] != "" || e.attrs["aria-hidden"] != "" {
		t.Errorf("the field without the focus: %q %v", e.text, e.attrs)
	}
}

// TestSlideTo: a slider that takes a number gets the reader's; another a
// step toward it.
func TestSlideTo(t *testing.T) {
	step := platform.AccessActionsOf(platform.AccessActionIncrement, platform.AccessActionDecrement)
	n := platform.AccessNode{ID: 4, Role: "slider", Range: platform.AccessRange{Now: 5, HasNow: true}, Actions: step}
	if e := slideTo(&n, 9); e != (platform.AccessActionEvent{Node: 4, Action: platform.AccessActionIncrement}) {
		t.Errorf("up: %+v", e)
	}
	if e := slideTo(&n, 1); e != (platform.AccessActionEvent{Node: 4, Action: platform.AccessActionDecrement}) {
		t.Errorf("down: %+v", e)
	}
	n.Actions |= platform.AccessActionsOf(platform.AccessActionSetNumber)
	if e := slideTo(&n, 1); e != (platform.AccessActionEvent{Node: 4, Action: platform.AccessActionSetNumber, Number: 1}) {
		t.Errorf("a number: %+v", e)
	}
}

// scrollList is a list of 10 rows of 20 pixels in a view of 40, scrolled to y.
func scrollList(y float32) []platform.AccessNode {
	list := platform.AccessNode{ID: 2, Role: "list", States: platform.AccessScrollable, Bounds: platform.Rect{X: 5, Y: 5, W: 100, H: 40}, Origin: platform.Point{X: 5, Y: 5 - y},
		Scroll: platform.AccessScroll{Y: y, ViewW: 100, ViewH: 40, ContentW: 100, ContentH: 200}}
	out := []platform.AccessNode{{ID: 1, Kind: platform.AccessRoot, Children: []platform.AccessID{2}}, {}}
	for i := range 10 {
		id := platform.AccessID(3 + i)
		list.Children = append(list.Children, id)
		out = append(out, platform.AccessNode{ID: id, Role: "listitem", Scroller: 2, Bounds: platform.Rect{Y: float32(i) * 20, W: 100, H: 20}})
	}
	out[1] = list
	return out
}

// TestAccessScroll: a scroll of the app is one change of the elements, and one
// of the elements an action, which the element is taken back from when the app
// does not follow it.
func TestAccessScroll(t *testing.T) {
	d := newFakeDOM(t, 1)
	tr := &accessTree{win: "w"}
	tr.merge(&platform.AccessUpdate{Root: 1, Focus: 1, Nodes: scrollList(0)})
	tr.flush(d)
	tr.merge(&platform.AccessUpdate{Root: 1, Focus: 1, Nodes: scrollList(33.3)})
	d.ops = 0
	tr.flush(d)
	if d.elems[2].at.Y != 33.3 || d.elems[5].place.Y != 40 || d.ops > 2 {
		t.Errorf("scrolled to %v with the third row at %v, in %d operations", d.elems[2].at, d.elems[5].place, d.ops)
	}
	if e, ok := tr.scrolledTo(2, point{0, 33}); ok {
		t.Errorf("the browser's rounding is %+v", e)
	}
	d.elems[2].at = point{0, 93.25}
	e, ok := tr.scrolledTo(2, point{0, 93.25})
	if want := (platform.AccessActionEvent{Node: 2, Action: platform.AccessActionScrollBy, DY: 93.25 - 33.3}); !ok || e != want {
		t.Errorf("a reader's scroll is %+v", e)
	}
	tr.flush(d)
	if d.elems[2].at.Y != 33.3 {
		t.Errorf("the app stays at 33.3 and the element at %v", d.elems[2].at)
	}
}

// TestAccessScrollStrays: what a scroll container holds and does not move stays
// where it is, though its element is in the content of the container's. An empty
// element at the start of the content is there.
func TestAccessScrollStrays(t *testing.T) {
	d := newFakeDOM(t, 1)
	tr := &accessTree{win: "w"}
	nodes := scrollList(0)
	nodes[1].Children = append(nodes[1].Children, 20, 21)
	nodes = append(nodes, platform.AccessNode{ID: 20, Role: "button", Bounds: platform.Rect{X: 80, Y: 30, W: 20, H: 10}},
		platform.AccessNode{ID: 21, Role: "status", Scroller: 2})
	tr.merge(&platform.AccessUpdate{Root: 1, Focus: 1, Nodes: nodes})
	tr.flush(d)
	if p := d.elems[20].place; p != (place{75, 25, 20, 10}) {
		t.Errorf("the button is at %v", p)
	}
	if p := d.elems[21].place; p != (place{}) {
		t.Errorf("the empty element is at %v", p)
	}
	d.ops = 0
	list := nodes[1].Clone()
	list.Scroll.Y, list.Origin.Y = 60, -55
	tr.merge(&platform.AccessUpdate{Root: 1, Focus: 1, Nodes: []platform.AccessNode{list}})
	tr.flush(d)
	if p := d.elems[20].place; p != (place{75, 85, 20, 10}) || d.elems[2].at.Y != 60 || d.elems[4].place.Y != 20 || d.ops > 3 {
		t.Errorf("scrolled to %v, the button is at %v and the second row at %v, in %d operations", d.elems[2].at, p, d.elems[4].place, d.ops)
	}
	// Under a scale of 1/2 the content moves half of what it scrolls.
	list.Scroll.Y, list.Origin.Y = 80, -65
	tr.merge(&platform.AccessUpdate{Root: 1, Focus: 1, Nodes: []platform.AccessNode{list}})
	tr.flush(d)
	if p := d.elems[4].place; p.Y-d.elems[2].at.Y != 20-65-5 {
		t.Errorf("under a scale, scrolled to %v, the second row is at %v", d.elems[2].at, p)
	}
}

// TestAccessWrite: what a reader leaves in a field goes to the app, and the
// field shows what the app made of it.
func TestAccessWrite(t *testing.T) {
	d := newFakeDOM(t, 1)
	tr := &accessTree{win: "w"}
	f := platform.AccessNode{ID: 2, Role: "textbox", Value: "ab", HasSelection: true, Actions: platform.AccessActionsOf(platform.AccessActionSetValue)}
	tr.merge(&platform.AccessUpdate{Root: 1, Focus: 1, Nodes: []platform.AccessNode{{ID: 1, Kind: platform.AccessRoot, Children: []platform.AccessID{2}}, f}})
	tr.flush(d)
	if e, ok := tr.wrote(2, "ab"); ok {
		t.Errorf("no change is %+v", e)
	}
	d.elems[2].text = "año 1"
	if e, ok := tr.wrote(2, "año 1"); !ok || e != (platform.AccessActionEvent{Node: 2, Action: platform.AccessActionSetValue, Value: "año 1"}) {
		t.Errorf("the text is %+v", e)
	}
	f.Value, f.Selection = "año", platform.AccessSelection{Anchor: 3, Focus: 3} // the app takes no digits
	tr.merge(&platform.AccessUpdate{Root: 1, Focus: 1, Nodes: []platform.AccessNode{f}})
	tr.flush(d)
	if e := d.elems[2]; e.text != "año" || e.sel != (textRange{3, 3, false}) {
		t.Errorf("the element has %q %v", e.text, e.sel)
	}
	if e, ok := tr.selected(2, textRange{1, 3, true}); !ok || e.Action != platform.AccessActionSetSelection || e.Selection != (platform.AccessSelection{Anchor: 3, Focus: 1}) {
		t.Errorf("the selection is %+v", e)
	}
	tr.flush(d)
	if d.elems[2].sel != (textRange{3, 3, false}) {
		t.Errorf("the app keeps its caret and the element has %v", d.elems[2].sel)
	}
}

// TestAccessPageSelection: the text selected in the page, which a field with the
// focus takes away.
func TestAccessPageSelection(t *testing.T) {
	d := newFakeDOM(t, 1)
	tr := &accessTree{win: "w"}
	text := func(id platform.AccessID, s string) platform.AccessNode {
		return platform.AccessNode{ID: id, Kind: platform.AccessText, Text: s}
	}
	u := platform.AccessUpdate{Root: 1, Focus: 1, Nodes: []platform.AccessNode{
		{ID: 1, Kind: platform.AccessRoot, Children: []platform.AccessID{2, 3, 4}}, text(2, "a😀b"), text(3, "c"),
		{ID: 4, Role: "textbox", Actions: platform.AccessActionsOf(platform.AccessActionSetValue)}},
		Selection: platform.AccessTextRange{Anchor: platform.AccessTextPosition{Node: 3, Offset: 1}, Focus: platform.AccessTextPosition{Node: 2, Offset: 2}}}
	step := func(want string) {
		t.Helper()
		tr.merge(&u)
		tr.flush(d)
		if d.sel != want {
			t.Errorf("selected %q, want %q", d.sel, want)
		}
	}
	step("3:1-2:3")
	u.Nodes = []platform.AccessNode{text(3, "cd")} // a new text loses it
	step("3:1-2:3")
	u.Nodes, u.Focus = nil, 4
	step("")
	u.Focus = 1
	step("3:1-2:3")
	u.Selection = platform.AccessTextRange{}
	step("")
}

func TestClickOf(t *testing.T) {
	const (
		click  = platform.AccessActionDefault
		sel    = platform.AccessActionSelect
		add    = platform.AccessActionAddToSelection
		remove = platform.AccessActionRemoveFromSelection
	)
	for _, tt := range []struct {
		can      []platform.AccessAction
		selected platform.AccessToggle
		more     bool
		want     platform.AccessAction
	}{
		{nil, 0, true, 0},
		{[]platform.AccessAction{click, sel, add}, platform.ToggleFalse, false, click},
		{[]platform.AccessAction{click, sel, add}, platform.ToggleFalse, true, add},
		{[]platform.AccessAction{click, sel, remove}, platform.ToggleTrue, true, remove},
		{[]platform.AccessAction{click, sel}, platform.ToggleFalse, true, sel},
		{[]platform.AccessAction{click}, 0, true, click},
		{[]platform.AccessAction{sel}, platform.ToggleFalse, false, sel},
	} {
		n := platform.AccessNode{Actions: platform.AccessActionsOf(tt.can...), Selected: tt.selected}
		if got := clickOf(&n, tt.more); got != tt.want {
			t.Errorf("a click on %v, %v selected, with Ctrl %v: %v, want %v", tt.can, tt.selected, tt.more, got, tt.want)
		}
	}
}

// countDOM is an accessDOM that only counts what is done to it.
type countDOM struct{ ops int }

func (d *countDOM) create(platform.AccessID, string)                               { d.ops++ }
func (d *countDOM) setAttr(platform.AccessID, string, string)                      { d.ops++ }
func (d *countDOM) setText(platform.AccessID, string)                              { d.ops++ }
func (d *countDOM) setSelection(platform.AccessID, textRange)                      { d.ops++ }
func (d *countDOM) setPlace(platform.AccessID, place)                              { d.ops++ }
func (d *countDOM) setExtent(platform.AccessID, point)                             { d.ops++ }
func (d *countDOM) scrollTo(platform.AccessID, point)                              { d.ops++ }
func (d *countDOM) selectText(platform.AccessID, int, platform.AccessID, int)      { d.ops++ }
func (d *countDOM) insert(platform.AccessID, platform.AccessID, platform.AccessID) { d.ops++ }
func (d *countDOM) remove(platform.AccessID)                                       { d.ops++ }

// BenchmarkAccessNotch takes a wheel notch over a list of 8,600 nodes. ops is
// what it does to the page.
func BenchmarkAccessNotch(b *testing.B) {
	l := platformtest.NewAccessList(1428)
	first := l.First()
	t, d := &accessTree{win: "w"}, &countDOM{}
	t.merge(&first)
	t.flush(d)
	d.ops = 0
	b.ReportAllocs()
	n := 0
	for b.Loop() {
		b.StopTimer()
		u := l.Notch()
		b.StartTimer()
		t.merge(&u)
		t.flush(d)
		n++
	}
	b.ReportMetric(float64(d.ops)/float64(n), "ops/op")
}
