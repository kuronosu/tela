package platform

import (
	"slices"
	"testing"
)

// textOf returns a layout of lines of characters 10 wide and 20 high, from
// (100, 50); rtl lines run to the left from x 200.
func textOf(rtl bool, lines ...int) *AccessTextLayout {
	var ls []AccessLine
	var cs [][]AccessChar
	at := 0
	for i, n := range lines {
		y := 50 + float32(20*i)
		ln := AccessLine{Start: at, End: at + n, Rect: Rect{X: 100, Y: y, W: float32(10 * n), H: 20}}
		if rtl {
			ln.Rect.X = 200 - ln.Rect.W
		}
		var c []AccessChar
		for k := range n {
			x := 100 + float32(10*k)
			if rtl {
				x = 190 - float32(10*k)
			}
			c = append(c, AccessChar{Start: at + k, End: at + k + 1, Rect: Rect{X: x, Y: y, W: 10, H: 20}})
		}
		at += n
		ls, cs = append(ls, ln), append(cs, c)
	}
	return FixedAccessText(ls, cs)
}

func TestAccessTextLayout(t *testing.T) {
	l := textOf(false, 5, 3, 0)
	for off, want := range map[int]int{-1: 0, 0: 0, 4: 0, 5: 1, 7: 1, 8: 2, 99: 2} {
		if got := l.LineAt(off); got != want {
			t.Errorf("LineAt(%d) = %d, want %d", off, got, want)
		}
	}
	if c, ok := l.CharAt(6); !ok || c != (AccessChar{Start: 6, End: 7, Rect: Rect{X: 110, Y: 70, W: 10, H: 20}}) {
		t.Errorf("CharAt(6) = %+v, %v", c, ok)
	}
	if c, _ := l.CharAt(8); c != (AccessChar{Start: 8, End: 8, Rect: Rect{X: 100, Y: 90, H: 20}}) {
		t.Errorf("CharAt(8) = %+v, want the empty line", c)
	}
	if c, _ := textOf(false, 2).CharAt(2); c.Rect != (Rect{X: 120, Y: 50, H: 20}) {
		t.Errorf("the caret after the text at %v", c.Rect)
	}
	if c, _ := textOf(true, 2).CharAt(2); c.Rect != (Rect{X: 180, Y: 50, H: 20}) {
		t.Errorf("the caret after right-to-left text at %v", c.Rect)
	}
	if got := l.RangeRects(3, 7); !slices.Equal(got, []Rect{{X: 130, Y: 50, W: 20, H: 20}, {X: 100, Y: 70, W: 20, H: 20}}) {
		t.Errorf("RangeRects(3, 7) = %v", got)
	}
	if got := textOf(true, 4).RangeRects(1, 3); !slices.Equal(got, []Rect{{X: 170, Y: 50, W: 20, H: 20}}) {
		t.Errorf("right-to-left RangeRects(1, 3) = %v", got)
	}
	for _, c := range []struct {
		x, y float32
		want int
	}{{100, 50, 0}, {125, 60, 2}, {125, 75, 7}, {0, 0, 0}, {900, 55, 4}, {100, 95, 8}, {145, 71, 7}} {
		if got := l.OffsetAt(c.x, c.y); got != c.want {
			t.Errorf("OffsetAt(%v, %v) = %d, want %d", c.x, c.y, got, c.want)
		}
	}
	if !l.Equal(textOf(false, 5, 3, 0)) || l.Equal(textOf(false, 5, 2, 1)) || l.Equal(textOf(true, 5, 3, 0)) || l.Equal(nil) {
		t.Error("Equal")
	}
	var none *AccessTextLayout
	if _, ok := none.CharAt(0); ok || none.LineAt(0) != -1 || none.OffsetAt(0, 0) != -1 || none.RangeRects(0, 9) != nil || !none.Equal(nil) || none.Equal(l) {
		t.Error("a nil layout has something")
	}
}

// TestAccessTreeSelectedRange: the part of each text in a selection that
// crosses nodes, in either direction.
func TestAccessTreeSelectedRange(t *testing.T) {
	u := &AccessUpdate{Root: 1, Focus: 1, Nodes: []AccessNode{
		{ID: 1, Kind: AccessRoot, Children: []AccessID{2, 4, 7}},
		{ID: 2, Role: "paragraph", Children: []AccessID{3}},
		{ID: 3, Kind: AccessText, Text: "héllo"},
		{ID: 4, Role: "paragraph", Children: []AccessID{5, 6}},
		{ID: 5, Kind: AccessText, Text: "in"},
		{ID: 6, Kind: AccessText, Text: "between"},
		{ID: 7, Kind: AccessText, Text: "after"},
	}}
	var tr *AccessTree
	if _, _, ok := tr.SelectedRange(3); ok || tr.Selection() != (AccessTextRange{}) {
		t.Error("the empty tree has a selection")
	}
	a, b := AccessTextPosition{Node: 3, Offset: 2}, AccessTextPosition{Node: 6, Offset: 4}
	for _, sel := range []AccessTextRange{{a, b}, {b, a}} {
		u.Selection = sel
		tr, _, err := tr.Apply(u)
		if err != nil {
			t.Fatal(err)
		}
		if tr.Selection() != sel {
			t.Errorf("Selection() = %v", tr.Selection())
		}
		for id, want := range map[AccessID][2]int{3: {2, 5}, 5: {0, 2}, 6: {0, 4}, 7: {}, 4: {}, 99: {}} {
			s, e, ok := tr.SelectedRange(id)
			if ok != (want != [2]int{}) || ok && [2]int{s, e} != want {
				t.Errorf("%v: node %d has [%d, %d) %v, want %v", sel, id, s, e, ok, want)
			}
		}
	}
	// Inside one node, and gone in the next update.
	u.Selection = AccessTextRange{AccessTextPosition{3, 4}, AccessTextPosition{3, 1}}
	tr, _, _ = tr.Apply(u)
	if s, e, ok := tr.SelectedRange(3); s != 1 || e != 4 || !ok {
		t.Errorf("[%d, %d) %v", s, e, ok)
	}
	tr, _, err := tr.Apply(&AccessUpdate{Root: 1, Focus: 1})
	if _, _, ok := tr.SelectedRange(3); ok || err != nil {
		t.Errorf("still selected (%v)", err)
	}
}
