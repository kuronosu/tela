package core

import (
	"fmt"
	"image"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/text"
)

// A change of the static selection costs what changed (textsel.go): the
// highlights are updated only in the paragraphs between the old and the
// new place of each end that moved.

// manyParas is n paragraphs of one line, keyed by their index; every
// seventh holds an inline-block badge with text of its own (an atomic
// inline, whose text comes at its place in the paragraph's).
func manyParas(n int) Node {
	kids := make([]Child, 0, n+1)
	kids = append(kids, Class("p-4 w-96"))
	for i := range n {
		if i%7 == 3 {
			kids = append(kids, p(Key(i), Text(fmt.Sprintf("Paragraph %d has ", i)),
				span(Key(fmt.Sprintf("badge%d", i)), Class("inline-block px-1"), Text("a badge")),
				Text(" inside it")))
			continue
		}
		kids = append(kids, p(Key(i), Text(fmt.Sprintf("Paragraph %d of the long selection", i))))
	}
	return div(kids...)
}

// paraOf returns the paragraph box of the element with key k.
func paraOf(t *testing.T, tr *Tree, k any) *Box {
	t.Helper()
	el := keyed(tr, k)
	if el == nil {
		t.Fatalf("no element %v", k)
	}
	bx := el.box
	if bx.inPara != nil {
		bx = bx.inPara
	}
	if !paraBox(bx) {
		t.Fatalf("%v is not a paragraph", k)
	}
	return bx
}

// highlights returns what every paragraph of the tree paints of the
// selection, by box.
func highlights(tr *Tree) map[*Box]paraSel {
	out := map[*Box]paraSel{}
	var walk func(bx *Box)
	walk = func(bx *Box) {
		if bx.para != nil && bx.para.hl.on {
			out[bx] = bx.para.hl
		}
		for _, k := range bx.kids {
			walk(k)
		}
	}
	walk(tr.rootBox)
	return out
}

// checkHighlights compares the highlights a change left with those a walk
// of the whole range computes, and the list of highlighted paragraphs with
// them.
func checkHighlights(t *testing.T, tr *Tree, step string) {
	t.Helper()
	got := highlights(tr)
	inList := map[*Box]bool{}
	for _, bx := range tr.tsel.hl {
		if bx.para != nil && bx.para.hl.on {
			inList[bx] = true
		}
	}
	tr.refreshHighlights() // the whole range again
	want := highlights(tr)
	if len(got) != len(want) {
		t.Errorf("%s: %d paragraphs highlighted, a full walk highlights %d", step, len(got), len(want))
	}
	for bx, w := range want {
		if g := got[bx]; g != w {
			t.Errorf("%s: paragraph %v paints %+v, a full walk %+v", step, bx.el.key, g, w)
		}
		if !inList[bx] {
			t.Errorf("%s: paragraph %v is highlighted but not listed", step, bx.el.key)
		}
	}
	if len(inList) != len(want) {
		t.Errorf("%s: %d paragraphs listed, %d highlighted", step, len(inList), len(want))
	}
}

// TestTextSelChangeCostsWhatChanged: in a selection over 150 paragraphs, a
// drag that extends the focus by a word inside its paragraph, or to the
// next paragraph, computes the parts of those paragraphs only, and only
// the paragraphs whose part changed are painted again.
func TestTextSelChangeCostsWhatChanged(t *testing.T) {
	x := newKeys(t, manyParas(170), 420, 5000)
	tr := x.tree()
	from, to := textAt(t, tr, 10, 4, 1), textAt(t, tr, 160, 10, 1)
	x.send(move(from.X, from.Y), down(from.X, from.Y))
	x.send(moveHeld(to.X, to.Y))
	start := tr.tsel.focus
	if start.bx != paraOf(t, tr, 160) {
		t.Fatalf("the drag ends in %v, want paragraph 160", start.bx.el.key)
	}
	vers := func() map[*Box]uint64 {
		m := map[*Box]uint64{}
		for i := range 170 {
			bx := paraOf(t, tr, i)
			m[bx] = bx.para.ver
		}
		return m
	}
	step := func(name string, k any, off int, wantTouched int, wantRepainted ...any) {
		t.Helper()
		before := vers()
		pt := textAt(t, tr, k, off, 1)
		x.send(moveHeld(pt.X, pt.Y))
		if f := tr.tsel.focus; f.bx != paraOf(t, tr, k) || f.cur.Offset != off {
			t.Fatalf("%s: the focus is at %v:%d, want %v:%d", name, f.bx.el.key, f.cur.Offset, k, off)
		}
		if n := tr.tsel.touched; n > wantTouched {
			t.Errorf("%s: the change computed the parts of %d paragraphs, want at most %d", name, n, wantTouched)
		}
		after := vers()
		want := map[*Box]bool{}
		for _, r := range wantRepainted {
			want[paraOf(t, tr, r)] = true
		}
		for bx, v := range after {
			if changed := v != before[bx]; changed != want[bx] {
				t.Errorf("%s: paragraph %v painted again: %v, want %v", name, bx.el.key, changed, want[bx])
			}
		}
		checkHighlights(t, tr, name)
	}
	step("a word further", 160, 15, 1, 160)
	step("into the next paragraph", 161, 4, 2, 160, 161)
	step("back", 160, 15, 2, 160, 161)
	// Paragraph 164 holds a badge after offset 8: it is not reached.
	step("four paragraphs further", 164, 8, 5, 160, 161, 162, 163, 164)
	end := textAt(t, tr, 164, 8, 1)
	x.send(up(end.X, end.Y))
	x.b.Advance(time.Second) // no double click with the next press
	// A Shift press extends the same way: paragraph 164 to its end, its
	// badge, and paragraph 165.
	ext := textAt(t, tr, 165, 6, 1)
	shift := down(ext.X, ext.Y)
	shift.Mods = platform.ModShift
	x.send(move(ext.X, ext.Y), shift, up(ext.X, ext.Y))
	if f := tr.tsel.focus; f.bx != paraOf(t, tr, 165) || f.cur.Offset != 6 {
		t.Fatalf("Shift press: the focus is at %v:%d, want 165:6", f.bx.el.key, f.cur.Offset)
	}
	if n := tr.tsel.touched; n > 3 {
		t.Errorf("a Shift press one paragraph further computed the parts of %d paragraphs, want at most 3", n)
	}
	checkHighlights(t, tr, "Shift press")
}

// TestTextSelChangesMatchFullWalks moves the ends of a selection at random
// (in paragraphs and in the badges inside them, forward and backward) and
// checks after every change that the highlights are those of a walk of the
// whole range.
func TestTextSelChangesMatchFullWalks(t *testing.T) {
	x := newKeys(t, manyParas(60), 420, 2500)
	tr := x.tree()
	root := tr.rootBox
	var boxes []*Box
	for i := range 60 {
		boxes = append(boxes, paraOf(t, tr, i))
		if i%7 == 3 {
			boxes = append(boxes, paraOf(t, tr, fmt.Sprintf("badge%d", i)))
		}
	}
	rnd := rand.New(rand.NewPCG(1, 2))
	pos := func() selPos {
		bx := boxes[rnd.IntN(len(boxes))]
		n := len(bx.para.lay.Text())
		return clampPos(selPos{bx: bx, cur: text.Cursor{Offset: rnd.IntN(n + 1)}})
	}
	anchor, focus := pos(), pos()
	tr.setSel(root, anchor, focus)
	for i := range 600 {
		switch rnd.IntN(8) {
		case 0:
			anchor = pos()
		case 7: // a collapsed selection now and then
			focus = anchor
		default:
			focus = pos()
		}
		tr.setSel(root, anchor, focus)
		// Checked every few changes (the check walks the whole range,
		// which starts the next change from a full walk): the changes in
		// between update the highlights of the changes before them.
		if i%5 == 4 {
			checkHighlights(t, tr, fmt.Sprintf("change %d", i))
		}
		if t.Failed() {
			return
		}
	}
}

// TestTextSelFrameCostsWhatChanged: with a selection over 300 paragraphs, a
// frame that changes the tree computes the parts of the paragraphs that it
// changed, moved or added.
func TestTextSelFrameCostsWhatChanged(t *testing.T) {
	var set func(int)
	part := []Node{
		p(Key("x"), Text("One")),
		p(Key("x"), Text("Another text")),
		p(Key("x"), Class("text-red-500"), Text("Another text")),
		p(Key("x"), Class("invisible"), Text("Another text")),
		p(Key("x"), Class("hidden"), Text("Another text")),
		p(Key("x"), Class("select-none"), Text("Another text")),
		div(Key("x"), p(Text("Two")), p(Text("paragraphs"))),
		p(Key("x"), Text("One "), span(Class("inline-block"), Text("badge")), Text(" more")),
		p(Key("x"), Class("bg-red-500"), Text("One")),
	}
	tr := newTestTree(t, 420, 800, div(manyParas(150), Component(func() Node {
		var i int
		i, set = UseStateSet(0)
		return div(Class("relative"), part[i])
	}), div(manyParas(150))), nil)
	tr.Frame()
	tr.selectAll()
	tr.Frame()
	set(1)
	tr.Frame() // takes the marks of the paragraphs just selected
	if n := len(tr.tsel.hl); n < 300 {
		t.Fatalf("%d paragraphs selected, want 300 and more", n)
	}
	for _, i := range []int{2, 3, 2, 1, 4, 5, 4, 6, 7, 6, 0, 8, 0} {
		set(i)
		tr.Frame()
		if n := tr.tsel.touched; n > 3 {
			t.Errorf("part %d: the frame computed the parts of %d paragraphs, want those that changed", i, n)
		}
		checkHighlights(t, tr, fmt.Sprintf("part %d", i))
		if !strings.Contains(tr.SelectedText(), "Paragraph 149") {
			t.Fatalf("part %d: the selection is gone", i)
		}
	}
}

// TestTextSelManyChanges: a frame that changes many of the selected
// paragraphs, or makes something else inert, does not look for them in the
// range one by one, nor walks it.
func TestTextSelManyChanges(t *testing.T) {
	var set func(int)
	tr := newTestTree(t, 420, 800, div(manyParas(150), Component(func() Node {
		var i int
		i, set = UseStateSet(0)
		kids := []Child{p(Key("x"), Inert(i%2 == 1), Text("Inert at times"))}
		for k := range 200 {
			kids = append(kids, p(Key(k), Text(fmt.Sprintf("Step %d", i+k))))
		}
		return div(kids...)
	}), div(manyParas(150))), nil)
	tr.Frame()
	tr.selectAll()
	tr.Frame()
	set(10)
	tr.Frame() // takes the marks of the paragraphs just selected
	for i := 1; i < 6; i++ {
		set(i)
		tr.Frame()
		if n := tr.tsel.touched; n > 1 {
			t.Errorf("step %d: the frame looked for %d paragraphs in the range, want the inert one alone", i, n)
		}
		checkHighlights(t, tr, fmt.Sprintf("step %d", i))
	}
}

// TestTextSelFollowsTheTree: with a range from the start of paragraph a to
// the end offset of paragraph z, what a change of the tree puts in the range
// is highlighted, and what it takes out is not.
func TestTextSelFollowsTheTree(t *testing.T) {
	picture := gfx.NewImage(image.NewRGBA(image.Rect(0, 0, 4, 4)))
	in := func(key any, kids ...Child) Node {
		return div(Key(fmt.Sprint("in ", key)), div(p(append(kids, Key(key))...)))
	}
	badge := span(Key("badge"), Class("inline-flex"), div(div(p(Key("x"), Text("badge")))))
	pic := func(cls string) Node { return img(Key("x"), Class("block h-4 w-4 "+cls), SrcImage(picture)) }
	a, x, z := in("a", Text("first")), in("x", Text("other")), in("z", Text("the last one"))
	for _, c := range []struct {
		name  string
		parts [2]Node // x is not in the range, and then it is
	}{
		{"order", [2]Node{div(a, z, x), div(a, x, z)}},
		{"another box", [2]Node{div(div(Key("1"), a, z), div(Key("2"), x)), div(div(Key("1"), a, x, z), div(Key("2")))}},
		{"text before a badge", [2]Node{
			div(a, in("z", Text("a longer text"), badge, Text(" end"))),
			div(a, in("z", Text("a"), badge, Text(" longer text")))}},
		{"user-select", [2]Node{div(a, div(Class("select-none"), x), z), div(a, div(x), z)}},
		{"visibility", [2]Node{div(a, div(Class("invisible"), x), z), div(a, div(x), z)}},
		{"inert", [2]Node{div(a, div(Inert(true), x), z), div(a, div(Inert(false), x), z)}},
		{"image, order", [2]Node{div(a, z, div(Key("p"), div(pic("")))), div(a, div(Key("p"), div(pic(""))), z)}},
		{"image, user-select", [2]Node{div(a, div(Key("p"), pic("select-none")), z), div(a, div(Key("p"), pic("")), z)}},
	} {
		var set func(int)
		tr := newTestTree(t, 420, 800, Component(func() Node {
			var i int
			i, set = UseStateSet(1)
			return div(c.parts[i])
		}), nil)
		tr.Frame()
		tr.setSel(tr.rootBox, selPos{bx: paraOf(t, tr, "a")}, selPos{bx: paraOf(t, tr, "z"), cur: text.Cursor{Offset: 6}})
		tr.Frame()
		for step := range 5 {
			bx := keyed(tr, "x").box
			got := bx.selTint || bx.para != nil && bx.para.hl.on
			if want := step%2 == 0; got != want {
				t.Errorf("%s, step %d: x is selected: %v, want %v", c.name, step, got, want)
			}
			checkHighlights(t, tr, fmt.Sprintf("%s, step %d", c.name, step))
			set(step % 2)
			tr.Frame()
		}
	}
}

// TestTextSelTreeChangesMatchFullWalks changes a page of texts, badges and
// images at random under a selection, and checks after every frame that the
// highlights are those of a walk of the whole range.
func TestTextSelTreeChangesMatchFullWalks(t *testing.T) {
	rng := rand.New(rand.NewPCG(3, 9))
	type node struct {
		id, kind    int // 0 a box, 1 a paragraph, 2 an image
		cls, inCls  string
		text, inner string // inner: of an element inside a paragraph
		inert       bool
		kids        []*node
	}
	var all []*node
	words := []string{"", "a", "some words", "a longer text of a paragraph", "x y"}
	word := func() string { return words[rng.IntN(len(words))] }
	var grow func(depth int) *node
	grow = func(depth int) *node {
		n := &node{id: len(all), text: word(), inner: word()}
		all = append(all, n)
		switch {
		case depth > 0:
			for range 2 + rng.IntN(4) {
				n.kids = append(n.kids, grow(depth-1))
			}
		case rng.IntN(3) == 0:
			n.kind = 2
		default:
			n.kind = 1
		}
		return n
	}
	root := grow(3)
	picture := gfx.NewImage(image.NewRGBA(image.Rect(0, 0, 4, 4)))
	var view func(n *node) Node
	view = func(n *node) Node {
		items := []Child{Key(n.id), Class(n.cls), Inert(n.inert)}
		switch n.kind {
		case 1:
			items = append(items, Text(n.text), span(Class(n.inCls), Text(n.inner)), Text(" end"))
			return p(items...)
		case 2:
			return img(append(items, SrcImage(picture))...)
		}
		for _, k := range n.kids {
			items = append(items, view(k))
		}
		return div(items...)
	}
	var set func(int)
	tr := newTestTree(t, 420, 600, div(Class("h-screen overflow-y-auto"), Component(func() Node {
		_, set = UseStateSet(0)
		return view(root)
	})), nil)
	tr.Frame()
	pos := func() selPos {
		var boxes []*Box
		var walk func(bx *Box)
		walk = func(bx *Box) {
			if selectableBox(bx) {
				boxes = append(boxes, bx)
			}
			for _, k := range bx.kids {
				walk(k)
			}
		}
		walk(tr.rootBox)
		bx := boxes[rng.IntN(len(boxes))]
		return clampPos(selPos{bx: bx, cur: text.Cursor{Offset: rng.IntN(len(bx.para.lay.Text()) + 1)}})
	}
	classes := []string{"", "", "invisible", "visible", "hidden", "select-none", "select-text", "relative", "absolute", "flex", "contents", "inline-block", "text-red-500"}
	inline := []string{"", "", "inline-block", "select-none", "invisible", "hidden", "relative", "absolute", "block"}
	steps := 1500
	if testing.Short() {
		steps = 300
	}
	few, shown, images := 0, 0, 0
	for step := range steps {
		if !tr.tsel.active() || rng.IntN(12) == 0 {
			tr.setSel(tr.rootBox, pos(), pos())
		}
		for range 1 + rng.IntN(2) {
			n := all[1+rng.IntN(len(all)-1)]
			switch rng.IntN(7) {
			case 0, 1:
				n.text = word()
			case 2:
				n.inner = word()
			case 3:
				n.inCls = inline[rng.IntN(len(inline))]
			case 4:
				n.cls = classes[rng.IntN(len(classes))]
			case 5:
				if len(n.kids) > 0 {
					rng.Shuffle(len(n.kids), func(i, j int) { n.kids[i], n.kids[j] = n.kids[j], n.kids[i] })
				} else if m := all[rng.IntN(n.id)]; m.kind == 0 && len(m.kids) > 1 {
					// A part of it goes or comes back.
					if n.kind = 1; len(m.kids) > 4 {
						m.kids = slices.Clone(m.kids[1:])
					} else {
						m.kids = append(slices.Clone(m.kids), &node{id: len(all) + step, kind: 1 + rng.IntN(2), text: word()})
					}
				}
			case 6:
				n.inert = !n.inert && rng.IntN(3) == 0
			}
		}
		set(step + 1)
		tr.Frame()
		if tr.tsel.active() && tr.tsel.shown {
			shown++
			images += len(tr.tsel.imgs)
			if tr.tsel.touched <= len(tr.tsel.hl)/2 {
				few++
			}
		}
		checkHighlights(t, tr, fmt.Sprintf("step %d", step))
		if t.Failed() {
			return
		}
	}
	if few < steps/4 || images < steps/10 {
		t.Errorf("%d frames of %d with a selection (%d in all) computed few paragraphs, and it covered %d images: the test checks little", few, shown, steps, images)
	}
}

// BenchmarkTextSelFrame changes a text beside 9,000 selected paragraphs.
func BenchmarkTextSelFrame(b *testing.B) {
	var set func(int)
	tr := newTestTree(b, 420, 800, div(Component(func() Node {
		var i int
		i, set = UseStateSet(0)
		return p(Text(fmt.Sprintf("Step %d", 10+i%2)))
	}), div(Class("h-96 overflow-y-auto"), manyParas(9000))), nil)
	tr.Frame()
	tr.selectAll()
	tr.Frame()
	b.ReportAllocs()
	for i := 0; b.Loop(); i++ {
		set(i + 1)
		tr.Frame()
	}
}

// BenchmarkTextSelExtend extends the focus of a selection over 900
// paragraphs by a word and back, as a drag does on every move: the cost
// of one change.
func BenchmarkTextSelExtend(b *testing.B) {
	tr := newTestTree(b, 420, 20000, manyParas(1000), nil)
	tr.Frame()
	root := tr.rootBox
	first := keyed(tr, 50).box
	last := keyed(tr, 950).box
	a := selPos{bx: first, cur: text.Cursor{Offset: 4}}
	f1 := selPos{bx: last, cur: text.Cursor{Offset: 10}}
	f2 := selPos{bx: last, cur: text.Cursor{Offset: 15}}
	tr.setSel(root, a, f1)
	b.ReportAllocs()
	for i := 0; b.Loop(); i++ {
		if i%2 == 0 {
			tr.setSel(root, a, f2)
		} else {
			tr.setSel(root, a, f1)
		}
	}
	b.ReportMetric(float64(tr.tsel.touched), "paragraphs/change")
}
