package win32

import (
	"image/color"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/platform/platformtest"
)

// textLayout returns the layout of lines of text from (x, y): 10 px for each
// code point, 20 for each line; the first goes on from the node before when
// continued.
func textLayout(x, y float32, continued bool, lines ...string) *platform.AccessTextLayout {
	var ls []platform.AccessLine
	var cs [][]platform.AccessChar
	off := 0
	for i, l := range lines {
		ln := platform.AccessLine{Start: off, Continued: continued && i == 0, Rect: platform.Rect{X: x, Y: y + 20*float32(i), H: 20}}
		var chars []platform.AccessChar
		for _, r := range l {
			c := platform.AccessChar{Start: off, End: off + 1, Rect: platform.Rect{X: x + ln.Rect.W, Y: ln.Rect.Y, W: 10, H: 20}}
			if r == '\n' {
				c.Rect.W = 0
			}
			ln.Rect.W += c.Rect.W
			chars = append(chars, c)
			off++
		}
		ln.End = off
		ls, cs = append(ls, ln), append(cs, chars)
	}
	return platform.FixedAccessText(ls, cs)
}

var (
	plainStyle = &platform.AccessTextStyle{Family: "Inter", Size: 16, Weight: 400,
		Color: color.NRGBA{R: 0x10, G: 0x20, B: 0x30, A: 0xFF}, Background: color.NRGBA{R: 0xFF, G: 0xFF, B: 0xFF, A: 0xFF}}
	boldStyle = &platform.AccessTextStyle{Family: "Inter", Size: 16, Weight: 700, Italic: true, Underline: true,
		Color: color.NRGBA{A: 0x80}, Background: color.NRGBA{R: 0xFF, G: 0xFF, B: 0xFF, A: 0xFF}}
)

// docTree is a document with a paragraph that wraps in the middle of a bold
// text ("Hello wor" + "ld of " / "text", then " end"), a button and a field.
func docTree() platform.AccessUpdate {
	hello, bold, end := textLayout(10, 10, false, "Hello wor"), textLayout(100, 10, true, "ld of ", "text"), textLayout(50, 30, true, " end")
	// The second line of the bold text starts at the paragraph's left.
	bold = platform.FixedAccessText(
		[]platform.AccessLine{bold.Lines()[0], textLayout(10, 10, false, "123456", "text").Lines()[1]},
		[][]platform.AccessChar{bold.Chars(0), {
			{Start: 6, End: 7, Rect: platform.Rect{X: 10, Y: 30, W: 10, H: 20}}, {Start: 7, End: 8, Rect: platform.Rect{X: 20, Y: 30, W: 10, H: 20}},
			{Start: 8, End: 9, Rect: platform.Rect{X: 30, Y: 30, W: 10, H: 20}}, {Start: 9, End: 10, Rect: platform.Rect{X: 40, Y: 30, W: 10, H: 20}}}})
	return platform.AccessUpdate{Root: 1, Focus: 1, Nodes: []platform.AccessNode{
		{ID: 1, Kind: platform.AccessRoot, Language: "es", Bounds: platform.Rect{W: 400, H: 300}, Children: []platform.AccessID{2}},
		{ID: 2, Kind: platform.AccessElement, Role: "document", Bounds: platform.Rect{W: 400, H: 300}, Children: []platform.AccessID{3, 8, 10}},
		{ID: 3, Kind: platform.AccessElement, Role: "paragraph", Bounds: platform.Rect{X: 10, Y: 10, W: 200, H: 40}, Children: []platform.AccessID{4, 5, 7}},
		{ID: 4, Kind: platform.AccessText, Text: "Hello wor", States: platform.AccessInline, Layout: hello, Style: plainStyle, Bounds: platform.Rect{X: 10, Y: 10, W: 90, H: 20}},
		{ID: 5, Kind: platform.AccessElement, Role: "strong", States: platform.AccessInline, Bounds: platform.Rect{X: 10, Y: 10, W: 150, H: 40}, Children: []platform.AccessID{6}},
		{ID: 6, Kind: platform.AccessText, Text: "ld of text", States: platform.AccessInline, Layout: bold, Style: boldStyle, Bounds: platform.Rect{X: 10, Y: 10, W: 150, H: 40}},
		{ID: 7, Kind: platform.AccessText, Text: " end", States: platform.AccessInline, Layout: end, Style: plainStyle, Bounds: platform.Rect{X: 50, Y: 30, W: 40, H: 20}},
		{ID: 8, Kind: platform.AccessElement, Role: "button", Name: "Save", Bounds: platform.Rect{X: 10, Y: 60, W: 60, H: 30}, Children: []platform.AccessID{9}},
		{ID: 9, Kind: platform.AccessText, Text: "Save", States: platform.AccessInline, Layout: textLayout(20, 65, false, "Save"), Style: plainStyle, Bounds: platform.Rect{X: 20, Y: 65, W: 40, H: 20}},
		{ID: 10, Kind: platform.AccessElement, Role: "textbox", Value: "a\nb\n", HasSelection: true, Selection: platform.AccessSelection{Anchor: 4, Focus: 4},
			States: platform.AccessMultiline, Layout: textLayout(10, 100, false, "a\n", "b\n", ""), Style: plainStyle, Bounds: platform.Rect{X: 10, Y: 100, W: 100, H: 40},
			Actions: platform.AccessActionsOf(platform.AccessActionSetValue, platform.AccessActionSetSelection)},
	}}
}

const docText = "Hello world of text end\nSave\na\nb\n"

func viewOf(t *testing.T, s *uiaSnapshot, id platform.AccessID) *uiaUnitText {
	t.Helper()
	n, ok := s.node(id)
	if !ok || !s.supports(n, uiaTextPatternID) {
		t.Fatalf("node %d has no text", id)
	}
	return s.textOf(n)
}

// units returns the text of each unit.
func units(t *uiaUnitText, unit int32) []string {
	var out []string
	b := t.bounds(unit)
	for i := 1; i < len(b); i++ {
		out = append(out, string(utf16Decode(t.text[b[i-1]:b[i]])))
	}
	return out
}

func utf16Decode(u []uint16) []rune { r, _ := uiaRunes(u); return r }

func TestUIADocumentUnits(t *testing.T) {
	s := newUIASnapshot(applyTree(t, nil, docTree()))
	d := viewOf(t, s, 2)
	if got := string(utf16Decode(d.text)); got != docText {
		t.Fatalf("text %q", got)
	}
	for unit, want := range map[int32][]string{
		// The words and the lines go on across the nodes of the paragraph.
		uiaUnitWord:      {"Hello ", "world ", "of ", "text ", "end", "\n", "Save", "\n", "a", "\n", "b", "\n"},
		uiaUnitLine:      {"Hello world of ", "text end\n", "Save\n", "a\n", "b\n"},
		uiaUnitParagraph: {"Hello world of text end\n", "Save\n", "a\n", "b\n"},
		// The field differs from the static text: it is not read only.
		uiaUnitFormat:   {"Hello wor", "ld of text", " end\nSave\n", "a\nb\n"},
		uiaUnitDocument: {docText},
	} {
		if got := units(d, unit); !slices.Equal(got, want) {
			t.Errorf("unit %d: %q, want %q", unit, got, want)
		}
	}
	// The caret on the empty line that ends the field.
	f := viewOf(t, s, 10)
	if got := f.expand(uiaTextRange{4, 4}, uiaUnitLine); got != (uiaTextRange{4, 4}) {
		t.Errorf("the empty last line = %v", got)
	}
	if got, moved := f.move(uiaTextRange{0, 2}, uiaUnitLine, 5); got != (uiaTextRange{4, 4}) || moved != 2 {
		t.Errorf("moving to the empty last line = %v, %d", got, moved)
	}
	if got := f.caretPosition(4); got != uiaCaretPositionBeginningOfLine {
		t.Errorf("caret position on the empty line = %d", got)
	}
	// A line of the text node alone, which wraps.
	if got := units(viewOf(t, s, 6), uiaUnitLine); !slices.Equal(got, []string{"ld of ", "text"}) {
		t.Errorf("lines of the bold text %q", got)
	}
}

// TestUIASameText: which updates leave the text of a document as it was.
func TestUIASameText(t *testing.T) {
	u := docTree()
	s := newUIASnapshot(applyTree(t, nil, u))
	for i, c := range []struct {
		change func(n *platform.AccessNode)
		want   bool
	}{
		{func(n *platform.AccessNode) { n.Origin.Y, n.Scroll.Y = -30, 30 }, true},
		{func(n *platform.AccessNode) { n.Scroll.ContentH = 900 }, false},
		{func(n *platform.AccessNode) { n.Language = "ja" }, false},
		{func(n *platform.AccessNode) { n.ID = 99 }, false},
	} {
		n := u.Nodes[1]
		c.change(&n)
		if got := s.sameText(&platform.AccessUpdate{Root: 1, Focus: 1, Nodes: []platform.AccessNode{n}}); got != c.want {
			t.Errorf("update %d: %v", i, got)
		}
	}
	if !s.sameText(&platform.AccessUpdate{Root: 1, Focus: 3}) {
		t.Error("the focus changes the text")
	}
}

func TestUIATextGeometry(t *testing.T) {
	t.Run("window", func(t *testing.T) {
		testUIATextGeometry(t, func(u platform.AccessUpdate) platform.AccessUpdate { return u })
	})
	t.Run("scrolled", func(t *testing.T) {
		testUIATextGeometry(t, func(u platform.AccessUpdate) platform.AccessUpdate {
			return platformtest.AccessScrolled(u, platform.Point{X: 4, Y: 64})
		})
	})
}

func testUIATextGeometry(t *testing.T, scrolled func(platform.AccessUpdate) platform.AccessUpdate) {
	s := newUIASnapshot(applyTree(t, nil, scrolled(docTree())))
	d := viewOf(t, s, 2)
	at := func(sub string) uiaTextRange {
		i := strings.Index(docText, sub)
		return uiaTextRange{i, i + len(sub)}
	}
	for _, c := range []struct {
		r    uiaTextRange
		want []platform.Rect
	}{
		{at("world"), []platform.Rect{{X: 70, Y: 10, W: 50, H: 20}}}, // in two nodes, one box
		{at("of text"), []platform.Rect{{X: 130, Y: 10, W: 30, H: 20}, {X: 10, Y: 30, W: 40, H: 20}}},
		{uiaTextRange{6, 6}, []platform.Rect{{X: 70, Y: 10, W: 0, H: 20}}}, // a caret
	} {
		if got := d.rects(s, c.r); !slices.Equal(got, c.want) {
			t.Errorf("rects(%v) = %v, want %v", c.r, got, c.want)
		}
	}
	for _, c := range []struct {
		x, y float32
		want int
	}{{75, 15, 6}, {15, 35, strings.Index(docText, "text")}, {25, 70, strings.Index(docText, "Save")}, {390, 5, strings.Index(docText, "text") - 1}, {155, 31, strings.Index(docText, " end") + 3}} {
		if got := d.offsetAt(s, c.x, c.y); got != c.want {
			t.Errorf("offsetAt(%v, %v) = %d, want %d", c.x, c.y, got, c.want)
		}
	}
	// The field shows two of its three lines, and nothing of a line out of it.
	f := viewOf(t, s, 10)
	if got := f.visible(s); !slices.Equal(got, []uiaTextRange{{0, 4}}) {
		t.Errorf("visible lines %v", got)
	}
	if got := f.rects(s, uiaTextRange{4, 4}); got != nil {
		t.Errorf("a caret below the field shows at %v", got)
	}
	// Scrolled in a container.
	u := docTree()
	u.Nodes[1].States = platform.AccessScrollable
	u.Nodes[1].Bounds = platform.Rect{X: 0, Y: 25, W: 400, H: 60}
	u = scrolled(u)
	around := u.Nodes[2].Scroller
	for i := 2; i < len(u.Nodes); i++ {
		u.Nodes[i].Scroller = 2
	}
	s = newUIASnapshot(applyTree(t, nil, u))
	d = viewOf(t, s, 2)
	if got, want := d.rects(s, uiaTextRange{0, len(d.text)}), []platform.Rect{{X: 10, Y: 25, W: 150, H: 5}, {X: 10, Y: 30, W: 80, H: 20}, {X: 20, Y: 65, W: 40, H: 20}}; !slices.Equal(got, want) {
		t.Errorf("scrolled: %v, want %v", got, want)
	}
	// A button that escapes the container (position: fixed) is not cut by it.
	u.Nodes[1].Bounds.Y, u.Nodes[1].Bounds.H = u.Nodes[1].Bounds.Y+125, 50
	u.Nodes[7].Scroller, u.Nodes[8].Scroller = around, around
	s = newUIASnapshot(applyTree(t, nil, u))
	d = viewOf(t, s, 2)
	if got, want := d.rects(s, uiaTextRange{0, len(d.text)}), []platform.Rect{{X: 20, Y: 65, W: 40, H: 20}}; !slices.Equal(got, want) {
		t.Errorf("a fixed button: %v, want %v", got, want)
	}
	if got := d.visible(s); !slices.Equal(got, []uiaTextRange{at("Save")}) {
		t.Errorf("visible lines with a fixed button: %v", got)
	}
	// Without a layout: the node's box, and the caret's share of its width.
	plain := newUIASnapshot(applyTree(t, nil, scrolled(loginTree())))
	e := viewOf(t, plain, 5)
	if got := e.rects(plain, uiaTextRange{0, 3}); !slices.Equal(got, []platform.Rect{{X: 10, Y: 50, W: 300, H: 30}}) {
		t.Errorf("no layout: %v", got)
	}
	if got := e.rects(plain, uiaTextRange{3, 3}); !slices.Equal(got, []platform.Rect{{X: 70, Y: 50, W: 0, H: 30}}) {
		t.Errorf("no layout, caret: %v", got)
	}
	if got := e.offsetAt(plain, 100, 60); got != 0 {
		t.Errorf("no layout, point: %d", got)
	}
}

func TestUIATextAttributes(t *testing.T) {
	was := uiaLocaleID
	uiaLocaleID = func(tag string) int32 { return map[string]int32{"es": 0x0C0A}[tag] }
	defer func() { uiaLocaleID = was }()
	s := newUIASnapshot(applyTree(t, nil, docTree()))
	d := viewOf(t, s, 2)
	hello, bold := uiaTextRange{0, 5}, uiaTextRange{9, 14}
	for _, c := range []struct {
		id    int32
		r     uiaTextRange
		want  uiaVal
		mixed bool
	}{
		{uiaFontNameAttributeID, hello, uiaS("Inter"), false},
		{uiaFontSizeAttributeID, hello, uiaF(12), false},
		{uiaFontWeightAttributeID, hello, uiaI(400), false},
		{uiaFontWeightAttributeID, bold, uiaI(700), false},
		{uiaFontWeightAttributeID, uiaTextRange{0, 14}, uiaVal{}, true},
		{uiaFontNameAttributeID, uiaTextRange{0, 14}, uiaS("Inter"), false},
		{uiaIsItalicAttributeID, bold, uiaB(true), false},
		{uiaUnderlineStyleAttributeID, bold, uiaI(1), false},
		{uiaStrikethroughStyleAttributeID, bold, uiaI(0), false},
		{uiaForegroundColorAttributeID, hello, uiaI(0x302010), false}, // COLORREF: BGR
		{uiaForegroundColorAttributeID, bold, uiaI(0x7F7F7F), false},  // over the background
		{uiaBackgroundColorAttributeID, bold, uiaI(0xFFFFFF), false},
		{uiaCultureAttributeID, hello, uiaI(0x0C0A), false},
		{uiaIsReadOnlyAttributeID, hello, uiaB(true), false},
		{uiaIsReadOnlyAttributeID, uiaTextRange{0, len(d.text)}, uiaVal{}, true},
		// A caret between two runs has the attributes of the one after it.
		{uiaFontWeightAttributeID, uiaTextRange{9, 9}, uiaI(700), false},
		{40002, hello, uiaVal{}, false},
	} {
		if got, mixed := d.attribute(c.id, c.r); got != c.want || mixed != c.mixed {
			t.Errorf("attribute %d of %v = %+v, %v, want %+v, %v", c.id, c.r, got, mixed, c.want, c.mixed)
		}
	}
	all := uiaTextRange{0, len(d.text)}
	for _, c := range []struct {
		id       int32
		want     uiaVal
		r        uiaTextRange
		backward bool
		found    uiaTextRange
		ok       bool
	}{
		{uiaFontWeightAttributeID, uiaI(700), all, false, uiaTextRange{9, 19}, true},
		{uiaFontWeightAttributeID, uiaI(700), uiaTextRange{11, 30}, false, uiaTextRange{11, 19}, true},
		{uiaFontWeightAttributeID, uiaI(400), all, false, uiaTextRange{0, 9}, true},
		{uiaFontWeightAttributeID, uiaI(400), all, true, uiaTextRange{19, 33}, true},
		{uiaFontWeightAttributeID, uiaI(300), all, false, uiaTextRange{}, false},
		{uiaFontSizeAttributeID, uiaF(12), all, false, uiaTextRange{0, 33}, true},
		{uiaFontWeightAttributeID, uiaB(true), all, false, uiaTextRange{}, false},
	} {
		if got, ok := d.findAttribute(c.id, c.want, c.r, c.backward); ok != c.ok || ok && got != c.found {
			t.Errorf("find %d = %+v in %v (backward %v): %v, %v, want %v", c.id, c.want, c.r, c.backward, got, ok, c.found)
		}
	}
	// A color behind the text that is not known is no color.
	clear := *plainStyle
	clear.Background = color.NRGBA{}
	p := uiaPiece{node: &platform.AccessNode{Kind: platform.AccessText, Style: &clear}}
	if got := p.attribute(uiaBackgroundColorAttributeID); got != (uiaVal{}) {
		t.Errorf("a transparent background = %+v", got)
	}
}

func TestUIATextElements(t *testing.T) {
	u := docTree()
	u.Selection = platform.AccessTextRange{Anchor: platform.AccessTextPosition{Node: 7, Offset: 2}, Focus: platform.AccessTextPosition{Node: 4, Offset: 6}}
	s := newUIASnapshot(applyTree(t, nil, u))
	d := viewOf(t, s, 2)
	for id, want := range map[platform.AccessID]uiaTextRange{2: {6, 21}, 4: {6, 9}, 6: {0, 10}, 7: {0, 2}, 10: {4, 4}} {
		if got, ok := s.selection(viewOf(t, s, id)); !ok || got != want {
			t.Errorf("selection of %d = %v, %v, want %v", id, got, ok, want)
		}
	}
	for _, c := range []struct {
		r        uiaTextRange
		in       platform.AccessID
		children []platform.AccessID
	}{
		{uiaTextRange{0, 5}, 4, nil},
		{uiaTextRange{9, 12}, 6, nil},
		{uiaTextRange{0, 12}, 3, nil},
		{uiaTextRange{0, 23}, 3, []platform.AccessID{5}},
		{uiaTextRange{15, 24}, 3, nil}, // with its break
		{uiaTextRange{24, 28}, 8, nil},
		{uiaTextRange{0, 33}, 2, []platform.AccessID{3, 8, 10}},
	} {
		if got := s.enclosing(d, 2, c.r); got != c.in {
			t.Errorf("enclosing(%v) = %d, want %d", c.r, got, c.in)
		}
		if got := s.children(d, 2, c.r); !slices.Equal(got, c.children) {
			t.Errorf("children(%v) = %v, want %v", c.r, got, c.children)
		}
	}
	if got := d.elems[8]; got != (uiaTextRange{24, 28}) {
		t.Errorf("the button's text is at %v", got)
	}
	// Without static text selected, a document has the caret of the field
	// with the focus; a text has none.
	u = docTree()
	u.Focus = 10
	s = newUIASnapshot(applyTree(t, nil, u))
	if got, ok := s.selection(viewOf(t, s, 2)); !ok || got != (uiaTextRange{33, 33}) {
		t.Errorf("the caret in the document = %v, %v", got, ok)
	}
	if got, ok := s.selection(viewOf(t, s, 4)); ok {
		t.Errorf("a text without selection has %v", got)
	}
}

// TestUIATextRebase: the ends of a range stay in their nodes when the text
// before them changes.
func TestUIATextRebase(t *testing.T) {
	t0 := applyTree(t, nil, docTree())
	old := viewOf(t, newUIASnapshot(t0), 2)
	u := docTree()
	para, hello := u.Nodes[2], u.Nodes[3]
	hello.Text, hello.Layout = "Hi wor", nil
	s := newUIASnapshot(applyTree(t, t0, platform.AccessUpdate{Root: 1, Focus: 1, Nodes: []platform.AccessNode{hello}}))
	cur := viewOf(t, s, 2)
	for _, c := range [][2]uiaTextRange{{{12, 14}, {9, 11}}, {{24, 28}, {21, 25}}, {{15, 24}, {12, 21}}, {{2, 9}, {2, 6}}, {{8, 8}, {6, 6}}, {{33, 33}, {30, 30}}} {
		if got := cur.rebase(old, c[0]); got != c[1] {
			t.Errorf("rebase(%v) = %v, want %v", c[0], got, c[1])
		}
	}
	// The bold text goes: its range is before what followed it.
	para.Children = []platform.AccessID{4, 7}
	s = newUIASnapshot(applyTree(t, t0, platform.AccessUpdate{Root: 1, Focus: 1, Nodes: []platform.AccessNode{para}}))
	if got := viewOf(t, s, 2).rebase(old, uiaTextRange{12, 14}); got != (uiaTextRange{9, 9}) {
		t.Errorf("rebase of a removed node's range = %v", got)
	}
}

// TestUIASelectRange: a range of a document selects in the field it is in, or
// the text outside fields with the root's action.
func TestUIASelectRange(t *testing.T) {
	u := docTree()
	at := func(id platform.AccessID, off int) platform.AccessTextPosition {
		return platform.AccessTextPosition{Node: id, Offset: off}
	}
	for _, can := range []bool{true, false} {
		if can {
			u.Nodes[0].Actions = platform.AccessActionsOf(platform.AccessActionSetSelection)
		} else {
			u.Nodes[0].Actions = 0
		}
		s := newUIASnapshot(applyTree(t, nil, u))
		doc := viewOf(t, s, 2)
		for _, c := range []struct {
			r    uiaTextRange
			want platform.AccessTextRange
		}{
			{uiaTextRange{6, 11}, platform.AccessTextRange{Anchor: at(4, 6), Focus: at(6, 2)}},  // "world"
			{uiaTextRange{0, 9}, platform.AccessTextRange{Anchor: at(4, 0), Focus: at(4, 9)}},   // a whole text
			{uiaTextRange{9, 25}, platform.AccessTextRange{Anchor: at(6, 0), Focus: at(9, 1)}},  // into the button
			{uiaTextRange{20, 24}, platform.AccessTextRange{Anchor: at(7, 1), Focus: at(7, 4)}}, // with the break
			{uiaTextRange{12, 12}, platform.AccessTextRange{Anchor: at(6, 3), Focus: at(6, 3)}}, // a caret
		} {
			want := platform.AccessActionEvent{Node: 1, Action: platform.AccessActionSetSelection, Range: c.want}
			if e, ok := s.selectRange(doc, c.r); ok != can || ok && e != want {
				t.Errorf("%v: %+v, %v; want %+v, %v", c.r, e, ok, want, can)
			}
		}
		if e, ok := s.selectRange(doc, uiaTextRange{30, 31}); !ok ||
			e != (platform.AccessActionEvent{Node: 10, Action: platform.AccessActionSetSelection, Selection: platform.AccessSelection{Anchor: 1, Focus: 2}}) {
			t.Errorf("in the field: %+v, %v", e, ok)
		}
		if e, ok := s.selectRange(doc, uiaTextRange{20, 31}); ok {
			t.Errorf("from a text into the field: %+v", e)
		}
	}
}

// lazyText is a layout that must not be computed.
type lazyText struct{ t *testing.T }

func (l lazyText) Lines() []platform.AccessLine { l.t.Error("an update computed lines"); return nil }
func (l lazyText) Chars(int) []platform.AccessChar {
	l.t.Error("an update computed characters")
	return nil
}
func (l lazyText) Same(platform.AccessTextSource) bool { return true }

func TestUIASelectionEvents(t *testing.T) {
	u := docTree()
	for i := range u.Nodes {
		if u.Nodes[i].Layout != nil {
			u.Nodes[i].Layout = platform.NewAccessTextLayout(lazyText{t})
		}
	}
	at := func(n platform.AccessID, off int) platform.AccessTextPosition {
		return platform.AccessTextPosition{Node: n, Offset: off}
	}
	tree := applyTree(t, nil, u)
	snap := newUIASnapshot(tree)
	step := func(name, want string, next platform.AccessUpdate) {
		t.Helper()
		next.Root, next.Focus = 1, 1
		nt := applyTree(t, tree, next)
		ns := newUIASnapshot(nt)
		if got := eventString(uiaEvents(snap, ns, &next, allKnown)); got != want {
			t.Errorf("%s:\n%swant:\n%s", name, got, want)
		}
		tree, snap = nt, ns
	}
	sel := platform.AccessTextRange{Anchor: at(4, 2), Focus: at(4, 5)}
	step("select", "event 20014 on 4\nevent 20014 on 2\nevent 20014 on 1\n", platform.AccessUpdate{Selection: sel})
	step("the same", "", platform.AccessUpdate{Selection: sel})
	sel.Focus = at(7, 1)
	step("extend", "event 20014 on 7\nevent 20014 on 2\nevent 20014 on 1\nevent 20014 on 4\n", platform.AccessUpdate{Selection: sel})
	step("clear", "event 20014 on 7\nevent 20014 on 2\nevent 20014 on 1\nevent 20014 on 4\n", platform.AccessUpdate{})
	label := u.Nodes[8]
	label.Text = "Saved"
	step("a button's text", "event 20015 on 2\nevent 20015 on 1\n", platform.AccessUpdate{Nodes: []platform.AccessNode{label}})
}

func TestUIARelations(t *testing.T) {
	u := loginTree()
	u.Nodes[1].Children = append(u.Nodes[1].Children, 20, 22)
	u.Nodes = append(u.Nodes,
		platform.AccessNode{ID: 20, Kind: platform.AccessElement, Role: "generic", Children: []platform.AccessID{21}},
		platform.AccessNode{ID: 21, Kind: platform.AccessText, Text: "Email"},
		platform.AccessNode{ID: 22, Kind: platform.AccessElement, Role: "paragraph"})
	field := &u.Nodes[4]
	field.LabelledBy = []platform.AccessID{99, 20, 3}
	field.DescribedBy, field.ErrorMessage = 22, 3
	check := func(label platform.AccessID, described ...platform.AccessID) {
		t.Helper()
		s := newUIASnapshot(applyTree(t, nil, u))
		n, _ := s.node(5)
		if got := s.labeledBy(n); got != label {
			t.Errorf("LabeledBy %d, want %d", got, label)
		}
		if got := s.describedBy(n); !slices.Equal(got, described) {
			t.Errorf("DescribedBy %v, want %v", got, described)
		}
	}
	check(21, 22) // the text of a label that is ignored; no message while valid
	field.States |= platform.AccessInvalid
	check(21, 22, 3)
	field.ErrorMessage = 22
	check(21, 22)
	field.LabelledBy, field.DescribedBy, field.ErrorMessage = []platform.AccessID{7}, 98, 0 // hidden in the checkbox; gone
	check(0)
}

// TestUIAScrollAsked: a scroll counts from the one asked for before it, until
// the app answers or lets it pass.
func TestUIAScrollAsked(t *testing.T) {
	list := platform.AccessNode{ID: 2, Kind: platform.AccessElement, Role: "list", States: platform.AccessScrollable,
		Scroll: platform.AccessScroll{Y: 75, ViewW: 200, ViewH: 100, ContentW: 200, ContentH: 400}}
	at := func(y float32) *platform.AccessTree {
		list.Scroll.Y = y
		return applyTree(t, nil, platform.AccessUpdate{Root: 1, Focus: 1, Nodes: []platform.AccessNode{
			{ID: 1, Kind: platform.AccessRoot, Children: []platform.AccessID{2}}, list}})
	}
	m, tree, now := uiaScrolls{}, at(75), time.Unix(1000, 0)
	node := func() *platform.AccessNode { n, _ := tree.Node(2); return n }
	set := func(percent float64, want float32) {
		t.Helper()
		_, dy := m.of(node(), now).By(-1, percent)
		if dy != want {
			t.Errorf("to %v%%: by %v, want %v", percent, dy, want)
		}
		if dy != 0 {
			m.ask(node(), 0, dy, now)
		}
	}
	set(50, 75)
	set(100, 150) // before the UI thread took the first
	m.take(tree, now)
	set(0, -300) // and before the tree has it
	m.take(tree, now)
	set(0, 0)
	tree = at(0)
	set(50, 150)
	m.ask(node(), 0, 900, now) // a page past the end stops there
	set(50, -150)
	m.take(tree, now)
	now = now.Add(uiaScrollWait) // the app did not scroll
	set(50, 150)
	m.take(tree, now)
	tree = at(150)
	m.take(tree, now)
	if len(m) != 0 {
		t.Errorf("%d scrolls kept", len(m))
	}
}

func TestUIASetNumber(t *testing.T) {
	steps := platform.AccessActionsOf(platform.AccessActionIncrement, platform.AccessActionDecrement)
	number := platform.AccessActionsOf(platform.AccessActionSetNumber)
	r := platform.AccessRange{Now: 50, Min: 0, Max: 100, HasNow: true, HasMin: true, HasMax: true}
	for _, c := range []struct {
		actions platform.AccessActions
		v       float64
		want    platform.AccessActionEvent
		ok      bool
	}{
		{steps | number, 72.5, platform.AccessActionEvent{Action: platform.AccessActionSetNumber, Number: 72.5}, true},
		{steps, 72.5, platform.AccessActionEvent{Action: platform.AccessActionIncrement}, true},
		{steps, 3, platform.AccessActionEvent{Action: platform.AccessActionDecrement}, true},
		{steps, 50, platform.AccessActionEvent{}, true},
		{number, 101, platform.AccessActionEvent{}, false},
	} {
		n := &platform.AccessNode{ID: 2, Kind: platform.AccessElement, Role: "slider", Range: r, Actions: c.actions}
		if got, ok := uiaSetNumber(n, c.v); got != c.want || ok != c.ok {
			t.Errorf("SetValue(%v) with %v = %+v, %v, want %+v, %v", c.v, c.actions, got, ok, c.want, c.ok)
		}
		if uiaRangeReadOnly(n) {
			t.Errorf("read only with %v", c.actions)
		}
	}
}

// gridTree is a table of 100 rows that shows three: the headers, and rows 41
// and 42; a cell holds a table of its own.
func gridTree() platform.AccessUpdate {
	el := func(id platform.AccessID, role string, kids ...platform.AccessID) platform.AccessNode {
		return platform.AccessNode{ID: id, Kind: platform.AccessElement, Role: role, Children: kids}
	}
	row := func(id platform.AccessID, index int, kids ...platform.AccessID) platform.AccessNode {
		n := el(id, "row", kids...)
		n.RowIndex = index
		return n
	}
	table := el(2, "table", 3, 4)
	table.RowCount = 100
	return platform.AccessUpdate{Root: 1, Focus: 1, Nodes: []platform.AccessNode{
		{ID: 1, Kind: platform.AccessRoot, Children: []platform.AccessID{2, 40}}, table,
		el(3, "rowgroup", 5), el(4, "rowgroup", 6, 7),
		row(5, 1, 10, 11), row(6, 41, 12, 13), row(7, 42, 14, 15, 16),
		el(10, "columnheader"), el(11, "columnheader"),
		el(12, "rowheader"), el(13, "cell", 20), el(14, "rowheader"), el(15, "cell"), el(16, "cell"),
		el(20, "table", 21), el(21, "row", 22), el(22, "cell"),
		el(40, "cell"), // in no table
	}}
}

func TestUIAGrid(t *testing.T) {
	s := newUIASnapshot(applyTree(t, nil, gridTree()))
	g := s.tree.Table(2)
	if r, c := uiaRowCount(g), uiaColCount(g); r != 100 || c != 3 {
		t.Errorf("%d rows, %d columns", r, c)
	}
	for _, c := range []struct {
		row, col int
		want     platform.AccessID
		ok       bool
	}{{0, 1, 11, true}, {41, 2, 16, true}, {0, 2, 0, true}, {20, 0, 0, true}, {100, 0, 0, false}, {-1, 0, 0, false}, {0, 3, 0, false}} {
		if got, ok := uiaGridItem(g, c.row, c.col); got != c.want || ok != c.ok {
			t.Errorf("item(%d, %d) = %d, %v", c.row, c.col, got, ok)
		}
	}
	if got := g.AllHeaders(true); !slices.Equal(got, []platform.AccessID{10, 11}) {
		t.Errorf("column headers %v", got)
	}
	if got := g.AllHeaders(false); !slices.Equal(got, []platform.AccessID{12, 14}) {
		t.Errorf("row headers %v", got)
	}
	for id, want := range map[platform.AccessID]platform.AccessID{13: 2, 22: 20, 40: 0, 5: 0} {
		c, _ := s.node(id)
		if got := s.gridOf(c); got != want {
			t.Errorf("table of %d = %d, want %d", id, got, want)
		}
	}
	// The app does not know how many there are: those up to the last one.
	u := gridTree()
	u.Nodes[1].RowCount, u.Nodes[1].ColCount = -1, -1
	last := &u.Nodes[len(u.Nodes)-5] // cell 16
	last.ColIndex, last.ColSpan = 7, 2
	g = applyTree(t, nil, u).Table(2)
	if r, c := uiaRowCount(g), uiaColCount(g); r != 42 || c != 8 {
		t.Errorf("unknown counts: %d rows, %d columns, want 42 and 8", r, c)
	}
	if got, ok := uiaGridItem(g, 41, 7); got != 16 || !ok {
		t.Errorf("the second column of a span = %d, %v", got, ok)
	}
}

func TestUIADialogClosed(t *testing.T) {
	u := platform.AccessUpdate{Root: 1, Focus: 1, Nodes: []platform.AccessNode{
		{ID: 1, Kind: platform.AccessRoot, Children: []platform.AccessID{2}},
		{ID: 2, Kind: platform.AccessElement, Role: "dialog"}}}
	t0 := applyTree(t, nil, u)
	u = platform.AccessUpdate{Root: 1, Focus: 1, Nodes: []platform.AccessNode{{ID: 1, Kind: platform.AccessRoot}}}
	if got := eventString(uiaEvents(newUIASnapshot(t0), newUIASnapshot(applyTree(t, t0, u)), &u, allKnown)); got != "structure on 1\nevent 20017 on 2\nevent 20015 on 1\n" {
		t.Errorf("events:\n%s", got)
	}
}

// TestUIAWindowText: the window has the text of everything in it, and a
// selection over several texts whole; its elements say where theirs is.
func TestUIAWindowText(t *testing.T) {
	u := loginTree()
	u.Nodes[3].Layout = textLayout(10, 10, false, "Sign  in")
	u.Selection = platform.AccessTextRange{Anchor: platform.AccessTextPosition{Node: 9, Offset: 4}, Focus: platform.AccessTextPosition{Node: 4, Offset: 6}}
	s := newUIASnapshot(applyTree(t, nil, u))
	w := viewOf(t, s, 1)
	const all = "Sign  in\nana@example.com\nRemember me\nSign in"
	if got := string(utf16Decode(w.text)); got != all {
		t.Fatalf("text %q", got)
	}
	if r, ok := s.selection(w); !ok || all[r.start:r.end] != "in\nana@example.com\nRemember me\nSign" {
		t.Errorf("selection %v, %v", r, ok)
	}
	for id, want := range map[platform.AccessID]string{3: "Sign  in", 4: "Sign  in", 5: "ana@example.com", 6: "Remember me", 8: "Sign in"} {
		if got := s.textContainer(id); got != 1 {
			t.Errorf("the text of %d is in %d", id, got)
		}
		if r := w.elems[id]; all[r.start:r.end] != want {
			t.Errorf("the text of %d is %q", id, all[r.start:r.end])
		}
		n, _ := s.node(id)
		if !s.supports(n, uiaTextChildPatternID) {
			t.Errorf("%d has no TextChild pattern", id)
		}
	}
	root, _ := s.node(1)
	if s.supports(root, uiaTextChildPatternID) {
		t.Error("the root has a TextChild pattern")
	}
	// Inside a document, the document.
	d := newUIASnapshot(applyTree(t, nil, docTree()))
	if got := d.textContainer(4); got != 2 {
		t.Errorf("a text in the document is in %d", got)
	}
	if got := d.textContainer(2); got != 1 {
		t.Errorf("the document is in %d", got)
	}
}

// countText is a layout that counts how often it is computed.
type countText struct {
	platform.AccessTextSource
	n *int
}

func (c countText) Lines() []platform.AccessLine {
	*c.n++
	return []platform.AccessLine{{End: 4, Rect: platform.Rect{W: 40, H: 20}}}
}

func (c countText) Chars(int) []platform.AccessChar {
	return []platform.AccessChar{{End: 4, Rect: platform.Rect{W: 40, H: 20}}}
}

// TestUIAWindowTextLazy: what shows and what is at a point lay out only the
// texts there, not those of the whole window.
func TestUIAWindowTextLazy(t *testing.T) {
	const texts = 1000
	made := 0
	u := platform.AccessUpdate{Root: 1, Focus: 1, Nodes: []platform.AccessNode{{ID: 1, Kind: platform.AccessRoot, Bounds: platform.Rect{W: 400, H: 100}}}}
	for i := range texts {
		id := platform.AccessID(i + 2)
		u.Nodes[0].Children = append(u.Nodes[0].Children, id)
		u.Nodes = append(u.Nodes, platform.AccessNode{ID: id, Kind: platform.AccessText, Text: "text",
			Bounds: platform.Rect{Y: float32(20 * i), W: 40, H: 20}, Layout: platform.NewAccessTextLayout(countText{n: &made})})
	}
	s := newUIASnapshot(applyTree(t, nil, u))
	w := viewOf(t, s, 1)
	if made != 0 {
		t.Errorf("the text alone laid out %d", made)
	}
	w.rects(s, uiaTextRange{0, len(w.text)})
	w.visible(s)
	if made > 6 {
		t.Errorf("the five texts that show laid out %d", made)
	}
	made = 0
	if got := w.offsetAt(s, 5, 20*700+5); got != 700*4 {
		t.Errorf("offset %d", got)
	}
	if made > 3 {
		t.Errorf("a point laid out %d texts", made)
	}
}

// TestUIAPointOverText: the text at a point is that of the element on top.
func TestUIAPointOverText(t *testing.T) {
	u := platform.AccessUpdate{Root: 1, Focus: 1, Nodes: []platform.AccessNode{
		{ID: 1, Kind: platform.AccessRoot, Bounds: platform.Rect{W: 400, H: 100}, Children: []platform.AccessID{2, 3}},
		{ID: 2, Kind: platform.AccessText, Text: "below", Bounds: platform.Rect{W: 50, H: 20}, Layout: textLayout(0, 0, false, "below")},
		{ID: 3, Kind: platform.AccessElement, Role: "dialog", Bounds: platform.Rect{W: 200, H: 80}, Children: []platform.AccessID{4}},
		{ID: 4, Kind: platform.AccessText, Text: "over", Bounds: platform.Rect{X: 10, Y: 30, W: 40, H: 20}, Layout: textLayout(10, 30, false, "over")},
	}}
	s := newUIASnapshot(applyTree(t, nil, u))
	if got := viewOf(t, s, 1).offsetAt(s, 25, 5); got != 7 { // "below" is there, under the dialog
		t.Errorf("offset %d, want 7, in the dialog's text", got)
	}
}
