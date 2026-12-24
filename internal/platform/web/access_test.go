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
}

type fakeElem struct {
	tag    string
	attrs  map[string]string
	text   string
	place  place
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
func (d *fakeDOM) setText(id platform.AccessID, text string) { d.get(id).text = text }
func (d *fakeDOM) setPlace(id platform.AccessID, p place)    { d.get(id).place = p }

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
		for _, k := range slices.Sorted(maps.Keys(e.attrs)) {
			fmt.Fprintf(&b, " %s=%q", k, e.attrs[k])
		}
		b.WriteByte('\n')
		for _, k := range e.kids {
			walk(k, depth+1)
		}
	}
	walk(id, 0)
	if n != len(d.elems) {
		fmt.Fprintf(&b, "%d elements out of the page\n", len(d.elems)-n)
	}
	return b.String()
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
		for i := range 60 {
			u := s.Next()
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
		{platform.AccessNode{Role: "link", Name: "Docs", URL: "/docs"}, `2 a "" {10 20 30 40} aria-label="Docs" href="/docs"`},
		{platform.AccessNode{Role: "heading", Level: 2, Name: "Hi"}, `2 div "" {10 20 30 40} aria-label="Hi" aria-level="2" role="heading"`},
		{platform.AccessNode{Kind: platform.AccessText, Text: "Hello"}, `2 span "Hello" {10 20 30 40}`},
		{platform.AccessNode{Role: "slider", Value: "50 %", Range: platform.AccessRange{Now: 5, Max: 10, HasNow: true, HasMin: true, HasMax: true},
			Actions: platform.AccessActionsOf(platform.AccessActionIncrement)},
			`2 input "" {10 20 30 40} aria-valuemax="10" aria-valuemin="0" aria-valuenow="5" aria-valuetext="50 %"`},
		{platform.AccessNode{Role: "generic", Name: "Chart", Actions: platform.AccessActionsOf(platform.AccessActionDefault)},
			`2 div "" {10 20 30 40} aria-label="Chart" role="group"`},
		{platform.AccessNode{Role: "textbox", Name: "City", Value: "Cali", Actions: platform.AccessActionsOf(platform.AccessActionSetValue)},
			`2 div "Cali" {10 20 30 40} aria-label="City" role="textbox"`},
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
	if e := d.elems[2]; e.text != "" || len(e.attrs) != 1 || e.attrs["aria-owns"] != "winput" {
		t.Errorf("the focused field: %q %v", e.text, e.attrs)
	}
	tr.merge(&platform.AccessUpdate{Root: 1, Focus: 1})
	tr.flush(d)
	if e := d.elems[2]; e.text != "Cali" || e.attrs["aria-label"] != "City" || e.attrs["aria-owns"] != "" {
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
