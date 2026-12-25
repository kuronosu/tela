package core

import (
	"strings"
	"testing"
)

// TestGridItems checks the box structure of a grid container: each
// element child is a grid item (a span too, blockified) and each run of
// text an anonymous item, placed in the grid's cells.
func TestGridItems(t *testing.T) {
	root := div(Key("g"), Class("grid w-[300px] grid-cols-3 gap-2"),
		Text("text"),
		span(Key("s"), Text("span")),
		div(Key("d"), Class("col-span-3 h-4")),
	)
	tr := newTestTree(t, 400, 300, root, nil)
	tr.Frame()
	g := mustFind(t, tr, "g")
	if len(g.Children) != 3 || g.Children[0].Kind != "anonymous" || g.Children[0].Text != "text" {
		t.Fatalf("grid children:\n%s", dump(g))
	}
	// Columns of (300 - 16) / 3; the first row is one 24px line.
	col := float32(284) / 3
	wantRect(t, &g.Children[0], 0, 0, col, 24)
	wantRect(t, mustFind(t, tr, "s"), col+8, 0, col, 24)
	wantRect(t, mustFind(t, tr, "d"), 0, 32, 300, 16)
}

// TestGridScrollItems checks that a long word in an item that scrolls does
// not widen its column: the automatic minimum size of a scroll container
// is 0, and it counts with its padding and border.
func TestGridScrollItems(t *testing.T) {
	const word = "Donaudampfschiffahrtselektrizitätenhauptbetriebswerk"
	for name, item := range map[string]Node{
		"textarea": textarea(Key("s"), DefaultValue(word), Class("p-3")),
		"auto":     div(Key("s"), Class("overflow-auto p-3"), Text(word)),
		"max":      div(Class("flex"), div(Key("s"), Class("overflow-auto p-3 max-w-[100px]"), Text(word))),
	} {
		tr := newTestTree(t, 400, 300, div(Class("flex w-[200px]"),
			div(Key("g"), Class("grid flex-1 min-w-0 grid-cols-[1fr_1fr]"), item, div(Key("b"), Class("h-4")))), nil)
		tr.Frame()
		if g, s, b := mustFind(t, tr, "g"), mustFind(t, tr, "s"), mustFind(t, tr, "b"); g.Rect.Width() != 200 || s.Rect.Width() != 100 || b.Rect.X0 != 100 {
			t.Errorf("%s: the grid is %v wide, the item %v and the next one at %v, want 200, 100 and 100", name, g.Rect.Width(), s.Rect.Width(), b.Rect.X0)
		}
	}
}

// TestGridDisplayChange switches a container between flex and grid and
// changes its template: the boxes follow, and an equal template keeps its
// layout pointer.
func TestGridDisplayChange(t *testing.T) {
	var setCls func(string)
	app := func() Node {
		cls, set := UseStateSet("grid grid-cols-[100px_1fr]")
		setCls = set
		return div(Key("c"), Class("w-[300px] "+cls),
			div(Key("a"), Class("h-4")),
			div(Key("b"), Class("h-4")),
		)
	}
	tr := newTestTree(t, 400, 300, Component(app), nil)
	tr.Frame()
	wantRect(t, mustFind(t, tr, "a"), 0, 0, 100, 16)
	wantRect(t, mustFind(t, tr, "b"), 100, 0, 200, 16)

	setCls("flex")
	tr.Frame()
	wantRect(t, mustFind(t, tr, "a"), 0, 0, 0, 16)
	wantRect(t, mustFind(t, tr, "b"), 0, 0, 0, 16)

	setCls("grid grid-cols-[1fr_50px] gap-x-2")
	tr.Frame()
	wantRect(t, mustFind(t, tr, "a"), 0, 0, 242, 16)
	wantRect(t, mustFind(t, tr, "b"), 250, 0, 50, 16)

	// The same template again (another class string): the pointer the
	// layout style holds does not change, so the box is not marked dirty.
	box := findBox(tr, "c")
	before := box.ls.Grid
	setCls("grid gap-x-2 grid-cols-[1fr_50px]")
	tr.Frame()
	if box.ls.Grid != before {
		t.Error("an equal grid template got a new pointer")
	}
	wantRect(t, mustFind(t, tr, "b"), 250, 0, 50, 16)
}

// findBox returns the box of the element with key.
func findBox(tr *Tree, key any) *Box {
	var walk func(el *Element) *Box
	walk = func(el *Element) *Box {
		if el.keyed && el.key == key && el.box != nil {
			return el.box
		}
		for _, c := range el.children {
			if b := walk(c); b != nil {
				return b
			}
		}
		return nil
	}
	return walk(tr.root)
}

// TestGridTemplateAreasClasses places items in named areas written with
// the arbitrary properties [grid-template-areas:...] and [grid-area:...],
// and with Tailwind's col-[name] row-[name] (ADR-268): Tailwind v4 has no
// utility for areas. The boxes are the CSS ones (a header across both
// columns, a 100 px sidebar, the main area), as in Chromium.
func TestGridTemplateAreasClasses(t *testing.T) {
	root := div(Key("g"), Class("grid w-[300px] grid-cols-[100px_1fr] grid-rows-[20px_30px] [grid-template-areas:'head_head'_'side_main']"),
		div(Key("m"), Class("[grid-area:main]")),
		div(Key("h"), Class("[grid-area:head]")),
		div(Key("s"), Class("col-[side] row-[side]")),
	)
	tr := newTestTree(t, 400, 300, root, nil)
	tr.Frame()
	wantRect(t, mustFind(t, tr, "h"), 0, 0, 300, 20)
	wantRect(t, mustFind(t, tr, "s"), 0, 20, 100, 30)
	wantRect(t, mustFind(t, tr, "m"), 100, 20, 200, 30)
	if g := mustFind(t, tr, "g"); !strings.Contains(g.Style.Grid, "areas 'head head' 'side main'") {
		t.Errorf("inspect grid = %q, want the areas", g.Style.Grid)
	}
}
