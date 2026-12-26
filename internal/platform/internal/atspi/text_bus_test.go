//go:build linux

package atspi

import (
	"image"
	"image/color"
	"slices"
	"testing"

	"github.com/godbus/dbus/v5"

	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/platform/platformtest"
)

// laid gives text node n a layout with the lines given, each a run of
// characters 10 px wide and 20 px high from x, y; goesOn is whether the
// first goes on from the node before.
func laid(n platform.AccessNode, x, y float32, goesOn bool, lines ...string) platform.AccessNode {
	var ls []platform.AccessLine
	var cs [][]platform.AccessChar
	at := 0
	for i, l := range lines {
		if i > 0 {
			x, y = 0, y+20
		}
		var chars []platform.AccessChar
		start := at
		for j, r := range []rune(l) {
			w := float32(10)
			if r == '\n' {
				w = 0
			}
			chars = append(chars, platform.AccessChar{Start: at, End: at + 1, Rect: platform.Rect{X: x + float32(j)*10, Y: y, W: w, H: 20}})
			at++
		}
		ls = append(ls, platform.AccessLine{Start: start, End: at, Continued: goesOn && i == 0,
			Rect: platform.Rect{X: x, Y: y, W: float32(len([]rune(l))) * 10, H: 20}})
		cs = append(cs, chars)
	}
	n.Layout = platform.FixedAccessText(ls, cs)
	n.Style = &platform.AccessTextStyle{Family: "Inter", Size: 14, Weight: 400,
		Color: color.NRGBA{R: 10, G: 20, B: 30, A: 255}, Background: color.NRGBA{R: 255, G: 255, B: 255, A: 255}}
	return n
}

// textTree is the first update of a page of text: a paragraph of three texts
// that wraps inside the second ("The quick brown " and "fox jumps"), another
// one, a text area whose text ends in a line break, and a text without a
// layout.
func textTree() platform.AccessUpdate {
	root := platform.AccessNode{ID: 1, Kind: platform.AccessRoot, Children: []platform.AccessID{2, 7, 9, 10}, Language: "en-US",
		Bounds: platform.Rect{W: 400, H: 300}}
	p := el(2, "paragraph", "", 3, 4, 6)
	p.Bounds = platform.Rect{W: 400, H: 40}
	strong := el(4, "strong", "", 5)
	strong.States = platform.AccessInline
	strong.Language = "es-CO"
	bold := laid(txt(5, "brown fox"), 100, 0, true, "brown ", "fox")
	st := *bold.Style
	st.Weight, st.Italic, st.Underline, st.Strikethrough, st.Size, st.Background.A = 700, true, true, true, 15, 128
	bold.Style = &st
	last := laid(txt(6, " jumps"), 30, 20, true, " jumps")
	p2 := el(7, "paragraph", "", 8)
	area := laid(el(9, "textbox", "Notes"), 0, 60, false, "ab\n", "")
	area.Value, area.HasSelection = "ab\n", true
	area.States = platform.AccessMultiline
	area.Bounds = platform.Rect{Y: 60, W: 400, H: 40}
	return platform.AccessUpdate{Root: 1, Focus: 1, Nodes: []platform.AccessNode{root, p,
		laid(txt(3, "The quick "), 0, 0, false, "The quick "), strong, bold, last,
		p2, laid(txt(8, "Second."), 0, 40, false, "Second."), area, txt(10, "one two")}}
}

// showText activates a bridge with textTree.
func showText(t *testing.T, events ...string) (*harness, *Window, *at) {
	t.Helper()
	h, w, _, _, a := activate(t, events...)
	replaceTree(t, w, textTree())
	return h, w, a
}

// replaceTree gives the window a whole tree and waits for the worker.
func replaceTree(t *testing.T, w *Window, u platform.AccessUpdate) {
	t.Helper()
	w.Update(u)
	eventually(t, "the tree", func() bool { return w.snap.Load().view.tree == w.tree })
}

func pathOf(w *Window, id platform.AccessID) dbus.ObjectPath {
	return w.objectPath(&vnode{n: &platform.AccessNode{ID: id}})
}

type segmentReply struct {
	Text       string
	Start, End int32
}

// TestBridgeLines: a line is one on the screen, across the texts of a
// paragraph, with the empty one that follows the last line break of a field.
func TestBridgeLines(t *testing.T) {
	_, w, a := showText(t)
	p, area, plain := pathOf(w, 2), pathOf(w, 9), pathOf(w, 10)
	for _, c := range []struct {
		path   dbus.ObjectPath
		method string
		offset int32
		kind   uint32
		want   segmentReply
	}{
		{p, "GetStringAtOffset", 3, granLine, segmentReply{"The quick brown ", 0, 16}},
		{p, "GetStringAtOffset", 12, granLine, segmentReply{"The quick brown ", 0, 16}},
		{p, "GetStringAtOffset", 16, granLine, segmentReply{"fox jumps", 16, 25}},
		{p, "GetStringAtOffset", 25, granLine, segmentReply{"fox jumps", 16, 25}},
		{p, "GetStringAtOffset", 3, granParagraph, segmentReply{"The quick brown fox jumps", 0, 25}},
		{p, "GetTextAtOffset", 20, boundaryLineStart, segmentReply{"fox jumps", 16, 25}},
		{p, "GetTextAtOffset", 3, boundaryLineEnd, segmentReply{"The quick brown ", 0, 16}},
		{p, "GetTextBeforeOffset", 20, boundaryLineStart, segmentReply{"The quick brown ", 0, 16}},
		{p, "GetTextAfterOffset", 3, boundaryLineStart, segmentReply{"fox jumps", 16, 25}},
		{p, "GetTextAfterOffset", 20, boundaryLineStart, segmentReply{"", 25, 25}},
		{p, "GetTextBeforeOffset", 3, boundaryLineStart, segmentReply{"", 0, 0}},
		{area, "GetStringAtOffset", 1, granLine, segmentReply{"ab\n", 0, 3}},
		{area, "GetStringAtOffset", 3, granLine, segmentReply{"", 3, 3}},
		{area, "GetTextAtOffset", 1, boundaryLineEnd, segmentReply{"ab", 0, 2}},
		{plain, "GetStringAtOffset", 5, granLine, segmentReply{"one two", 0, 7}},
	} {
		var got segmentReply
		a.must(c.path, ifaceText+"."+c.method, []any{c.offset, c.kind}, &got.Text, &got.Start, &got.End)
		if got != c.want {
			t.Errorf("%s %s(%d, %d) = %+v, want %+v", c.path, c.method, c.offset, c.kind, got, c.want)
		}
	}
}

// TestBridgeWords: the words are those of UAX #29, across the texts of a
// paragraph.
func TestBridgeWords(t *testing.T) {
	_, w, _, _, a := activate(t)
	replaceTree(t, w, platform.AccessUpdate{Root: 1, Focus: 1, Nodes: []platform.AccessNode{
		{ID: 1, Kind: platform.AccessRoot, Children: []platform.AccessID{2}},
		el(2, "paragraph", "", 3, 4), txt(3, "日本 un"), txt(4, "even, 3.14!")}})
	for _, c := range []struct {
		offset int32
		want   segmentReply
	}{
		{0, segmentReply{"日", 0, 1}},
		{1, segmentReply{"本 ", 1, 3}},
		{6, segmentReply{"uneven, ", 3, 11}},
		{12, segmentReply{"3.14!", 11, 16}},
	} {
		var got segmentReply
		a.must(pathOf(w, 2), ifaceText+".GetStringAtOffset", []any{c.offset, uint32(granWord)}, &got.Text, &got.Start, &got.End)
		if got != c.want {
			t.Errorf("the word at %d is %+v, want %+v", c.offset, got, c.want)
		}
	}
}

// TestBridgeTextExtents: the boxes of characters and ranges, and the
// character at a point, are those of the layout, in physical pixels of the
// window's scale, from the screen's or the parent's corner.
func TestBridgeTextExtents(t *testing.T) {
	_, w, a := showText(t)
	t.Run("window", func(t *testing.T) { testBridgeTextExtents(t, w, a) })
	replaceTree(t, w, platformtest.AccessScrolled(textTree(), platform.Point{X: 12, Y: 700}))
	t.Run("scrolled", func(t *testing.T) { testBridgeTextExtents(t, w, a) })
}

func testBridgeTextExtents(t *testing.T, w *Window, a *at) {
	p, area := pathOf(w, 2), pathOf(w, 9)
	for _, scale := range []int32{1, 2} {
		w.SetGeometry(float64(scale), image.Pt(100, 50), true)
		eventually(t, "the geometry", func() bool { s := w.snap.Load(); return s.scale == float64(scale) && s.hasOrigin })
		rect := func(path dbus.ObjectPath, method string, args ...any) extents {
			t.Helper()
			var e extents
			a.must(path, ifaceText+"."+method, args, &e.X, &e.Y, &e.W, &e.H)
			return e
		}
		px := func(x, y, w, h int32) extents { return extents{x * scale, y * scale, w * scale, h * scale} }
		window := uint32(coordWindow)
		for _, c := range []struct {
			what      string
			got, want extents
		}{
			{"b", rect(p, "GetCharacterExtents", int32(10), window), px(100, 0, 10, 20)},
			{"f", rect(p, "GetCharacterExtents", int32(16), window), px(0, 20, 10, 20)},
			{"the end", rect(p, "GetCharacterExtents", int32(25), window), px(90, 20, 0, 20)},
			{"the end of the text area", rect(area, "GetCharacterExtents", int32(3), window), px(0, 80, 0, 20)},
			{"quick", rect(p, "GetRangeExtents", int32(4), int32(9), window), px(40, 0, 50, 20)},
			{"quick to jumps", rect(p, "GetRangeExtents", int32(4), int32(-1), window), px(0, 0, 160, 40)},
			{"an empty range", rect(p, "GetRangeExtents", int32(16), int32(16), window), px(0, 20, 10, 20)},
			{"S from its parent", rect(pathOf(w, 7), "GetCharacterExtents", int32(0), uint32(coordParent)), px(0, 40, 10, 20)},
		} {
			if c.got != c.want {
				t.Errorf("scale %d: the box of %s is %+v, want %+v", scale, c.what, c.got, c.want)
			}
		}
		on := px(100, 0, 10, 20)
		on.X, on.Y = on.X+100, on.Y+50
		if got := rect(p, "GetCharacterExtents", int32(10), uint32(coordScreen)); got != on {
			t.Errorf("scale %d: on the screen b is at %+v, want %+v", scale, got, on)
		}
		for _, c := range []struct{ x, y, want int32 }{
			{105, 5, 10}, {5, 30, 16}, {85, 30, 24}, {390, 38, 24}, {300, 5, 15}, {5, 45, -1},
		} {
			var got int32
			a.must(p, ifaceText+".GetOffsetAtPoint", []any{c.x * scale, c.y * scale, window}, &got)
			if got != c.want {
				t.Errorf("scale %d: the character at %d, %d is %d, want %d", scale, c.x, c.y, got, c.want)
			}
		}
		var e extents
		a.must(area, ifaceComponent+".GetExtents", []any{window}, &e)
		if e != px(0, 60, 400, 40) {
			t.Errorf("scale %d: the text area is at %+v", scale, e)
		}
	}
}

type runReply struct {
	Attrs      map[string]string
	Start, End int32
}

// TestBridgeTextAttributes: a run per style and language, with ATK's names
// and values.
func TestBridgeTextAttributes(t *testing.T) {
	_, w, a := showText(t)
	p := pathOf(w, 2)
	base := map[string]string{"family-name": "Inter", "size": "10.5", "weight": "400", "style": "normal", "underline": "none",
		"strikethrough": "false", "fg-color": "10,20,30", "bg-color": "255,255,255", "language": "en-US"}
	bold := map[string]string{"family-name": "Inter", "size": "11.3", "weight": "700", "style": "italic", "underline": "single",
		"strikethrough": "true", "fg-color": "10,20,30", "language": "es-CO"}
	for _, c := range []struct {
		offset     int32
		attrs      map[string]string
		start, end int32
	}{{0, base, 0, 10}, {10, bold, 10, 19}, {18, bold, 10, 19}, {19, base, 19, 25}, {25, base, 19, 25}} {
		for _, m := range []struct {
			name string
			args []any
		}{{"GetAttributeRun", []any{c.offset, true}}, {"GetAttributes", []any{c.offset}}} {
			var got runReply
			a.must(p, ifaceText+"."+m.name, m.args, &got.Attrs, &got.Start, &got.End)
			if !equalAttrs(got.Attrs, c.attrs) || got.Start != c.start || got.End != c.end {
				t.Errorf("%s(%d) = %+v, want %v in [%d, %d)", m.name, c.offset, got, c.attrs, c.start, c.end)
			}
		}
	}
	var common map[string]string
	a.must(p, ifaceText+".GetDefaultAttributes", nil, &common)
	if want := map[string]string{"family-name": "Inter", "fg-color": "10,20,30"}; !equalAttrs(common, want) {
		t.Errorf("the default attributes are %v, want %v", common, want)
	}
	var weight string
	a.must(p, ifaceText+".GetAttributeValue", []any{int32(12), "weight"}, &weight)
	if weight != "700" {
		t.Errorf("GetAttributeValue(12, weight) = %q", weight)
	}
	// A text that is not laid out has its language alone.
	var got runReply
	a.must(pathOf(w, 10), ifaceText+".GetAttributes", []any{int32(0)}, &got.Attrs, &got.Start, &got.End)
	if !equalAttrs(got.Attrs, map[string]string{"language": "en-US"}) || got.End != 7 {
		t.Errorf("without a style: %+v", got)
	}
}

func equalAttrs(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if w, ok := b[k]; !ok || v != w {
			return false
		}
	}
	return true
}

// TestBridgeLocale: Locale is that of the node's language, the process's
// where nobody said one.
func TestBridgeLocale(t *testing.T) {
	_, w, _, _, a := activate(t)
	u := loginTree()
	u.Nodes[0].Language = "es-CO"
	u.Nodes[2].Language = "zh-Hant"
	replaceTree(t, w, u)
	for path, want := range map[dbus.ObjectPath]string{
		appRootPath: "C", w.path: "es_CO", pathOf(w, 3): "zh_TW", pathOf(w, 5): "es_CO",
	} {
		if got := a.prop(path, ifaceAccessible, "Locale"); got != want {
			t.Errorf("the locale of %s is %v, want %s", path, got, want)
		}
	}
	for tag, want := range map[string]string{"": "", "es": "es", "en-gb": "en_GB", "sr-Latn-RS": "sr_RS", "zh-Hans": "zh_CN",
		"zh-Hant-HK": "zh_HK", "es-419": "es", "de-DE-u-co-phonebk": "de_DE", "x-tela": "", "fil": "fil"} {
		if got := posixLocale(tag); got != want {
			t.Errorf("posixLocale(%q) = %q, want %q", tag, got, want)
		}
	}
}

// TestBridgeStaticSelection: each text says what of it is selected, changes
// reach the texts whose part changed alone, and an AT sets it with the root's
// action.
func TestBridgeStaticSelection(t *testing.T) {
	h, w, a := showText(t)
	a.drain()
	check := func(what string, id platform.AccessID, start, end int32) {
		t.Helper()
		var n, s, e, count int32
		a.must(pathOf(w, id), ifaceText+".GetNSelections", nil, &n)
		a.must(pathOf(w, id), ifaceText+".GetSelection", []any{int32(0)}, &s, &e)
		if start != end {
			count = 1
		}
		if n != count || s != start || e != end {
			t.Errorf("%s: node %d has %d selections, [%d, %d); want [%d, %d)", what, id, n, s, e, start, end)
		}
	}
	// The last event of each update is a name, to know where it ends.
	mark := 0
	selected := func(sel platform.AccessTextRange, nodes ...platform.AccessNode) []dbus.ObjectPath {
		t.Helper()
		mark++
		area := textTree().Nodes[8]
		area.Selection = platform.AccessSelection{Anchor: mark % 3, Focus: mark % 3}
		w.Update(platform.AccessUpdate{Root: 1, Focus: 1, Selection: sel, Nodes: append(nodes, area)})
		w.SetTitle(string(rune('a' + mark)))
		var out []dbus.ObjectPath
		for _, e := range a.waitEvent("the title", func(e event) bool { return e.path == w.path && e.name == "PropertyChange" }) {
			if e.name == "TextSelectionChanged" {
				out = append(out, e.path)
			}
		}
		return out
	}
	at := func(id platform.AccessID, o int) platform.AccessTextPosition {
		return platform.AccessTextPosition{Node: id, Offset: o}
	}
	p, p2 := pathOf(w, 2), pathOf(w, 7)
	check("before", 2, 0, 0)
	if got := selected(platform.AccessTextRange{Anchor: at(3, 4), Focus: at(5, 5)}); !slices.Equal(got, []dbus.ObjectPath{p}) {
		t.Errorf("a selection in the paragraph: events of %v", got)
	}
	check("in the paragraph", 2, 4, 15)
	check("in the paragraph", 7, 0, 0)
	if got := selected(platform.AccessTextRange{Anchor: at(3, 4), Focus: at(8, 3)}); !slices.Equal(got, []dbus.ObjectPath{p, p2}) {
		t.Errorf("into the next paragraph: events of %v", got)
	}
	check("into the next paragraph", 2, 4, 25)
	check("into the next paragraph", 7, 0, 3)
	if got := selected(platform.AccessTextRange{Anchor: at(3, 4), Focus: at(8, 5)}); !slices.Equal(got, []dbus.ObjectPath{p2}) {
		t.Errorf("further in it: events of %v", got)
	}
	// Backward, and the text before the selection changes.
	if got := selected(platform.AccessTextRange{Anchor: at(8, 5), Focus: at(6, 1)}); !slices.Equal(got, []dbus.ObjectPath{p}) {
		t.Errorf("backward: events of %v", got)
	}
	check("backward", 2, 20, 25)
	first := laid(txt(3, "A quick "), 0, 0, false, "A quick ")
	if got := selected(platform.AccessTextRange{Anchor: at(8, 5), Focus: at(6, 1)}, first); !slices.Equal(got, []dbus.ObjectPath{p}) {
		t.Errorf("an edit before it: events of %v", got)
	}
	check("an edit before it", 2, 18, 23)

	ask := func(path dbus.ObjectPath, want bool, name string, args ...any) {
		t.Helper()
		ok := !want
		a.must(path, ifaceText+"."+name, args, &ok)
		if ok != want {
			t.Errorf("%s%v on a static text answered %v", name, args, ok)
		}
	}
	ask(p, false, "SetSelection", int32(0), int32(0), int32(2)) // the root has no action for it
	root := textTree().Nodes[0]
	root.Actions = platform.AccessActionsOf(platform.AccessActionCopy, platform.AccessActionSetSelection)
	selected(platform.AccessTextRange{Anchor: at(8, 5), Focus: at(6, 1)}, root)
	h.b.Dispatch()
	h.events = nil // the title's
	sets := func(anchor, focus platform.AccessTextPosition) {
		t.Helper()
		h.expect(platform.AccessActionEvent{Node: 1, Action: platform.AccessActionSetSelection, Range: platform.AccessTextRange{Anchor: anchor, Focus: focus}})
	}
	ask(p, true, "SetSelection", int32(0), int32(8), int32(17)) // "brown fox", a text of its own
	sets(at(5, 0), at(5, 9))
	ask(p, true, "AddSelection", int32(20), int32(3))
	sets(at(6, 3), at(3, 3))
	ask(p, true, "SetSelection", int32(0), int32(-2), int32(90))
	sets(at(3, 0), at(6, 6))
	ask(p, false, "SetSelection", int32(1), int32(0), int32(2))
	ask(p, false, "SetCaretOffset", int32(1))
	ask(p, true, "RemoveSelection", int32(0))
	sets(platform.AccessTextPosition{}, platform.AccessTextPosition{})
	ask(pathOf(w, 10), false, "RemoveSelection", int32(0)) // nothing of it is selected
	if got := selected(platform.AccessTextRange{}); !slices.Equal(got, []dbus.ObjectPath{p, p2}) {
		t.Errorf("cleared: events of %v", got)
	}
	check("cleared", 2, 0, 0)
	h.b.Dispatch()
	if len(h.events) != 0 {
		t.Errorf("a static text sent %v", h.events)
	}
}
