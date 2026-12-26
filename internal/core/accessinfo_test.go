package core

import (
	"fmt"
	"image/color"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/semantics"
)

// What contract v23 adds to the accessibility tree (ADR-376): relations,
// languages, the geometry and the attributes of texts, the static text
// selection. Core's tests run with TELA_CHECK_SEMANTICS on, so each tree and
// update here is also compared with a full build.

// TestSemanticsRelations: the nodes an element is named and described by.
func TestSemanticsRelations(t *testing.T) {
	title, help, err, self := NewElementRef(), NewElementRef(), NewElementRef(), NewElementRef()
	unmounted := NewElementRef()
	var invalid func(bool)
	tr, _ := snapshotOf(t, div(
		h2(AttachRef(title), Text("Account")),
		div(Role("dialog"), AriaLabelledBy(title)),
		button(AttachRef(self), AriaLabel("Pick"), AriaLabelledBy(title, self, unmounted), Text("x")),
		label(For("email"), Text("Email")),
		Component(func() Node {
			bad, set := UseStateSet(false)
			invalid = set
			return input(ID("email"), AriaDescribedBy(help), AriaErrorMessage(err), AriaInvalid(bad))
		}),
		p(AttachRef(help), Text("We never share it.")),
		p(AttachRef(err), Text("Not an address")),
		label(Text("Name"), input()),
		label(For("zip"), Text("Zip")), input(ID("zip"), AriaLabel("Postal code")),
		button(AriaDescription("Own"), AriaDescribedBy(help), Text("Described")),
		button(Text("Plain")),
	))
	id := func(r ElementRef) semantics.NodeID { return semantics.NodeID(r.r.el.semID) }
	check := func(role, name string, labels []semantics.NodeID, desc, msg semantics.NodeID) {
		t.Helper()
		n := mustNode(t, tr, role, name)
		if !slices.Equal(n.LabelledBy, labels) || n.DescribedBy != desc || n.ErrorMessage != msg {
			t.Errorf("%s %q: labelled by %v, described by %d, error %d; want %v, %d, %d", role, name, n.LabelledBy, n.DescribedBy, n.ErrorMessage, labels, desc, msg)
		}
	}
	var labels []semantics.NodeID // of the Label elements, in order
	tr.Semantics().Walk(func(n *semantics.Node) bool {
		if el := tr.liveElement(n.ID); el != nil && el.kind == elemPrimitive && el.box.kind.String() == "label" {
			labels = append(labels, n.ID)
		}
		return true
	})
	if len(labels) != 3 {
		t.Fatalf("%d labels", len(labels))
	}
	check("dialog", "Account", []semantics.NodeID{id(title)}, 0, 0)
	check("button", "Account Pick", []semantics.NodeID{id(title)}, 0, 0) // not itself
	check("textbox", "Email", labels[:1], id(help), 0)
	check("textbox", "Name", labels[1:2], 0, 0)
	check("textbox", "Postal code", nil, 0, 0) // named by its aria-label
	check("button", "Plain", nil, 0, 0)
	check("button", "Described", nil, 0, 0) // by its aria-description
	invalid(true)
	tr.Frame()
	check("textbox", "Email", labels[:1], id(help), id(err))
	invalid(false)
	tr.Frame()
	check("textbox", "Email", labels[:1], id(help), 0)
}

// TestSemanticsRelationsFollowTheirElements: a label and an error that come
// and go change the relations of the control.
func TestSemanticsRelationsFollowTheirElements(t *testing.T) {
	x := newAccess(t, Component(func() Node {
		on, set := UseState(false)
		msg := UseElementRef()
		return div(button(Text("Toggle"), On("click", func(MouseEvent) { set.Set(!on) })),
			If(on, label(For("email"), Text("Email"))),
			input(ID("email"), AriaInvalid(true), AriaErrorMessage(msg)),
			If(on, p(AttachRef(msg), Text("Required"))))
	}))
	x.on()
	toggle := func() {
		x.act(platform.AccessActionEvent{Node: x.node("button", "Toggle").ID, Action: platform.AccessActionDefault})
	}
	if n := x.node("textbox", ""); n.LabelledBy != nil || n.ErrorMessage != 0 {
		t.Errorf("before: %v, %d", n.LabelledBy, n.ErrorMessage)
	}
	toggle()
	n := x.node("textbox", "Email")
	if len(n.LabelledBy) != 1 || n.ErrorMessage != x.node("paragraph", "").ID {
		t.Fatalf("with a label and an error: %v, %d", n.LabelledBy, n.ErrorMessage)
	}
	if _, ok := x.w.AccessTree().Node(n.LabelledBy[0]); !ok {
		t.Error("the label is not in the tree")
	}
	toggle()
	if n := x.node("textbox", ""); n.LabelledBy != nil || n.ErrorMessage != 0 {
		t.Errorf("after: %v, %d", n.LabelledBy, n.ErrorMessage)
	}
}

// TestSemanticsLanguage: a node has its language where it differs from the
// one around it, the root the app's, and a change of any of them follows.
func TestSemanticsLanguage(t *testing.T) {
	SetDefaultLang("en")
	defer SetDefaultLang("")
	var lang func(string)
	x := newAccess(t, Component(func() Node {
		l, set := UseStateSet("es")
		lang = set
		return div(
			p(Text("Hello")),
			div(Lang(l), h2(Text("Hola")), p(Lang("es"), Text("igual")), div(Class("invisible"), Lang("ja"), button(Class("visible"), Text("Ok")))),
			LangProvider("fr", p(Text("Bonjour"))),
			div(Class("invisible"), Lang("de"), button(Class("visible"), Lang("en"), Text("Fine"))),
		)
	}))
	x.on()
	check := func(what string, want map[string]string) {
		t.Helper()
		tr := x.w.AccessTree()
		got := map[string]string{"root": tr.Language(tr.Root())}
		tr.Walk(func(n *platform.AccessNode, _ int) bool {
			if n.Kind == platform.AccessText {
				got[n.Text] = tr.Language(n.ID)
			}
			if p, ok := tr.Parent(n.ID); ok && n.Language != "" && n.Language == tr.Language(p) {
				t.Errorf("%s: %s %q repeats the language %q of its parent", what, n.Role, n.Name, n.Language)
			}
			return true
		})
		for k, l := range want {
			if got[k] != l {
				t.Errorf("%s: %q in %q, want %q", what, k, got[k], l)
			}
		}
	}
	check("at the start", map[string]string{"root": "en", "Hello": "en", "Hola": "es", "igual": "es", "Ok": "ja", "Bonjour": "fr", "Fine": "en"})
	lang("pt-BR")
	x.w.RequestFrame()
	x.drain()
	check("after Lang changed", map[string]string{"root": "en", "Hello": "en", "Hola": "pt-BR", "igual": "es", "Ok": "ja", "Bonjour": "fr"})
	SetDefaultLang("de")
	x.h.tree.syncLang() // what the posted update does on the UI thread
	x.b.Wake()
	x.drain()
	check("after the default changed", map[string]string{"root": "de", "Hello": "de", "Hola": "pt-BR", "Fine": "en"})
}

// layoutTexts returns the lines of n's text, "+" before a continued one.
func layoutTexts(n *platform.AccessNode) []string {
	s := []rune(n.Text)
	if n.HasSelection {
		s = []rune(n.Value)
	}
	var out []string
	for i, ln := range n.Layout.Lines() {
		q := string(s[ln.Start:ln.End])
		if ln.Continued {
			q = "+" + q
		}
		out = append(out, q)
		at := ln.Start
		for _, c := range n.Layout.Chars(i) {
			if c.Start != at || c.End <= at {
				panic("characters with a gap")
			}
			at = c.End
		}
		if at != ln.End {
			panic("characters that do not cover their line")
		}
	}
	return out
}

// TestAccessTextLayouts: the lines and characters of texts and fields are
// where they show, through wraps, inline elements, scrolling, transforms
// and edits, and only in a tree for a bridge.
func TestAccessTextLayouts(t *testing.T) {
	var width, tail func(string)
	x := newAccess(t, Component(func() Node {
		w, set := UseStateSet("w-24")
		more, setTail := UseStateSet("tail")
		width, tail = set, setTail
		return div(Class("relative"),
			p(Class("text-base "+w), Text("one two three "), strong(Text("four five")), Text(more)),
			div(Class("absolute top-40 left-10 w-40 rotate-90"), p(Text("turned"))),
			div(Class("hidden"), Text("not shown")),
			div(Class("invisible"), Text("nor this")),
			input(AriaLabel("Name"), DefaultValue("héllo"), Class("w-40")),
			input(AriaLabel("Empty")),
			textarea(AriaLabel("Notes"), DefaultValue("first line\n\nthird"), Class("w-40 h-10")),
		)
	}))
	x.on()
	n := x.node("text", "one two three ")
	if n.Layout == nil {
		t.Fatal("a text without a layout")
	}
	got := append(append(layoutTexts(n), layoutTexts(x.node("text", "four five"))...), layoutTexts(x.node("text", "tail"))...)
	if want := []string{"one two ", "three ", "+four ", "five", "+tail"}; !slices.Equal(got, want) {
		t.Errorf("lines %q, want %q", got, want)
	}
	// The union of the lines is the node's bounds.
	check := func(n *platform.AccessNode) {
		t.Helper()
		var u gfx.Rect
		for _, ln := range n.Layout.Lines() {
			u = u.Union(gfx.Rect{X0: ln.Rect.X, Y0: ln.Rect.Y, X1: ln.Rect.X + ln.Rect.W, Y1: ln.Rect.Y + ln.Rect.H})
		}
		b := n.Bounds
		for _, d := range []float32{u.X0 - b.X, u.Y0 - b.Y, u.X1 - b.X - b.W, u.Y1 - b.Y - b.H} {
			if d < -8 || d > 8 { // SelectionRects highlights the wraps too
				t.Errorf("%q: lines in %v, bounds %v", n.Text, u, b)
				break
			}
		}
	}
	check(n)
	check(x.node("text", "turned"))
	turned := x.node("text", "turned").Layout.Chars(0)
	if a, b := turned[0].Rect, turned[1].Rect; a.Y >= b.Y || a.X != b.X {
		t.Errorf("the letters of a turned text at %v and %v", a, b)
	}
	// Another width: other lines; the layout the bridge has stays.
	old := n.Layout.Lines()[0]
	width("w-80")
	x.drain()
	wide := x.node("text", "one two three ")
	if lines := layoutTexts(wide); len(lines) != 1 || n.Layout.Lines()[0] != old || len(n.Layout.Lines()) < 2 {
		t.Errorf("lines at another width %q; the ones before %v", lines, n.Layout.Lines())
	}
	// A change that does not move a text leaves its node alone.
	k := len(x.w.AccessUpdates())
	tail("tall")
	x.drain()
	for _, u := range x.w.AccessUpdates()[k:] {
		for _, m := range u.Nodes {
			if m.ID == wide.ID {
				t.Error("a text that did not move was sent again")
			}
		}
	}
	x.node("text", "tall")

	f := x.node("textbox", "Name")
	if got := layoutTexts(f); len(got) != 1 || got[0] != "héllo" {
		t.Errorf("the input's lines %q", got)
	}
	if c, _ := f.Layout.CharAt(5); c.Rect.X <= f.Bounds.X || c.Rect.X >= f.Bounds.X+f.Bounds.W || c.Rect.W != 0 {
		t.Errorf("the end of the input's text at %v, the input at %v", c.Rect, f.Bounds)
	}
	if e := x.node("textbox", "Empty"); len(e.Layout.Lines()) != 1 || e.Layout.Lines()[0].Rect.H <= 0 {
		t.Errorf("an empty input's lines %v", e.Layout.Lines())
	}
	notes := x.node("textbox", "Notes")
	if got := layoutTexts(notes); !slices.Equal(got, []string{"first line\n", "\n", "third"}) {
		t.Errorf("the textarea's lines %q", got)
	}
	// Scrolled, and typed into.
	y := notes.Layout.Lines()[0].Rect.Y
	x.act(platform.AccessActionEvent{Node: notes.ID, Action: platform.AccessActionFocus})
	x.act(platform.AccessActionEvent{Node: notes.ID, Action: platform.AccessActionSetSelection, Selection: platform.AccessSelection{Anchor: 17, Focus: 17}})
	if got := x.node("textbox", "Notes").Layout.Lines()[0].Rect.Y; got >= y {
		t.Errorf("scrolled to the caret, the first line is at %v, was at %v", got, y)
	}
	x.act(platform.AccessActionEvent{Node: notes.ID, Action: platform.AccessActionSetValue, Value: "x\n"})
	if got := layoutTexts(x.node("textbox", "Notes")); !slices.Equal(got, []string{"x\n", ""}) {
		t.Errorf("after an edit %q", got)
	}
	// Without a bridge there are none.
	x.off()
	x.h.tree.Semantics().Walk(func(n *semantics.Node) bool {
		if n.Layout != nil {
			t.Errorf("%q has a layout without a bridge", n.Text)
		}
		return true
	})
}

// TestAccessTextLayoutFromAnotherGoroutine: a bridge reads the lines while
// the app lays the text out again (go test -race).
func TestAccessTextLayoutFromAnotherGoroutine(t *testing.T) {
	var width func(int)
	x := newAccess(t, Component(func() Node {
		w, set := UseStateSet(20)
		width = set
		return div(Class(fmt.Sprintf("w-%d", w)), p(Class("text-center"), Text("one two three four five six seven")), textarea(AriaLabel("Notes"), Class("w-full"), DefaultValue("one two three four five")))
	}))
	x.on()
	var wg sync.WaitGroup
	for i := range 12 {
		for _, n := range []*platform.AccessNode{x.node("text", "one two three four five six seven"), x.node("textbox", "Notes")} {
			for range 2 {
				wg.Go(func() {
					want := layoutTexts(n)
					for range 20 {
						if !slices.Equal(layoutTexts(n), want) || n.Layout.OffsetAt(0, 0) != 0 {
							t.Error("the lines changed")
						}
					}
				})
			}
		}
		width([]int{40, 16, 24, 60}[i%4])
		x.drain()
	}
	wg.Wait()
}

// TestAccessTextStyles: the font and the colors of each text and field, and
// that the frames of a transition send nothing.
func TestAccessTextStyles(t *testing.T) {
	var on func(bool)
	x := newAccess(t, Component(func() Node {
		v, set := UseStateSet(false)
		on = set
		color := "text-black"
		if v {
			color = "text-white"
		}
		return div(Class("bg-white"),
			p(Class("text-base"), Text("plain "), strong(Class("font-bold italic underline"), Text("strong")), span(Class("line-through bg-black/50"), Text("old"))),
			button(Class("transition-colors duration-150 text-xl "+color), Text("Go")),
			input(AriaLabel("Name"), Class("text-sm"), DefaultValue("v")),
			button(AriaLabel("Icon")))
	}))
	x.on()
	white, black := color.NRGBA{255, 255, 255, 255}, color.NRGBA{A: 255}
	check := func(what string, got *platform.AccessTextStyle, want platform.AccessTextStyle) {
		t.Helper()
		if got == nil {
			t.Fatalf("%s has no style", what)
		}
		want.Family = got.Family
		if *got != want || got.Family == "" {
			t.Errorf("%s: %+v, want %+v", what, *got, want)
		}
	}
	base := platform.AccessTextStyle{Size: 16, Weight: 400, Color: x.node("text", "plain ").Style.Color, Background: white}
	check("plain", x.node("text", "plain ").Style, base)
	bold := base
	bold.Weight, bold.Italic, bold.Underline = 700, true, true
	check("strong", x.node("text", "strong").Style, bold)
	old := base
	old.Strikethrough, old.Background = true, color.NRGBA{128, 128, 128, 255}
	if got := x.node("text", "old").Style; got.Background.R != 127 && got.Background.R != 128 {
		t.Errorf("the background under a translucent one: %v", got.Background)
	} else {
		old.Background = got.Background
	}
	check("old", x.node("text", "old").Style, old)
	if s := x.node("textbox", "Name").Style; s == nil || s.Size != 14 {
		t.Errorf("the input's style %+v", s)
	}
	if s := x.node("button", "Icon").Style; s != nil {
		t.Errorf("a button has the style %+v", s)
	}
	n := len(x.updates())
	on(true)
	x.b.Wake()
	x.drain()
	check("Go, in the first frame", x.node("text", "Go").Style, platform.AccessTextStyle{Size: 20, Weight: 400, Color: white, Background: white})
	for range 30 {
		x.b.Advance(16 * time.Millisecond)
		x.drain()
	}
	if got := len(x.updates()) - n; got != 1 {
		t.Errorf("%d updates in the transition, want 1", got)
	}
	on(false)
	x.b.Wake()
	x.drain()
	check("Go, back", x.node("text", "Go").Style, platform.AccessTextStyle{Size: 20, Weight: 400, Color: black, Background: white})
}

// TestAccessStaticSelection: the text selected with the pointer, across
// elements, reaches the bridge, and so does its end.
func TestAccessStaticSelection(t *testing.T) {
	x := newAccess(t, div(Class("select-text"),
		p(Text("first "), strong(Text("bold")), Text(" end")), p(Text("second"))))
	x.on()
	at := func(text string, off int) platform.Point {
		c, ok := x.node("text", text).Layout.CharAt(off)
		if !ok {
			t.Fatalf("no character %d in %q", off, text)
		}
		return platform.Point{X: c.Rect.X + 0.5, Y: c.Rect.Y + c.Rect.H/2}
	}
	a, b := at("bold", 1), at("second", 3)
	x.w.Inject(platform.PointerEvent{Action: platform.PointerDown, Pos: a, Button: platform.ButtonPrimary, Buttons: platform.ButtonPrimary.Mask()})
	x.w.Inject(platform.PointerEvent{Action: platform.PointerMove, Pos: b, Buttons: platform.ButtonPrimary.Mask()})
	x.w.Inject(platform.PointerEvent{Action: platform.PointerUp, Pos: b, Button: platform.ButtonPrimary})
	x.drain()
	tr := x.w.AccessTree()
	for text, want := range map[string]string{"first ": "", "bold": "old", " end": " end", "second": "sec"} {
		s, e, ok := tr.SelectedRange(x.node("text", text).ID)
		if got := text[s:e]; ok != (want != "") || ok && got != want {
			t.Errorf("%q: %q selected (%v), want %q; the selection %+v", text, got, ok, want, tr.Selection())
		}
	}
	n := len(x.updates())
	x.w.RequestFrame()
	x.drain()
	if len(x.updates()) != n {
		t.Error("an update without a change")
	}
	x.b.Advance(time.Second) // not a double click
	x.w.Inject(platform.PointerEvent{Action: platform.PointerDown, Pos: a, Button: platform.ButtonPrimary, Buttons: platform.ButtonPrimary.Mask()})
	x.w.Inject(platform.PointerEvent{Action: platform.PointerUp, Pos: a, Button: platform.ButtonPrimary})
	x.drain()
	if sel := x.w.AccessTree().Selection(); sel != (platform.AccessTextRange{}) {
		t.Errorf("after a click %+v", sel)
	}
}

// TestAccessSelectStatic: a bridge selects text outside fields, in either
// direction, and nothing; text that cannot be selected stays as it is.
func TestAccessSelectStatic(t *testing.T) {
	x := newAccess(t, div(Class("select-text"),
		p(Text("first "), strong(Text("bold")), Text(" end")), p(Text("second")),
		p(Class("select-none"), Text("none")), p(Class("select-all"), Text("whole"))))
	x.on()
	at := func(text string, off int) platform.AccessTextPosition {
		return platform.AccessTextPosition{Node: x.node("text", text).ID, Offset: off}
	}
	root := x.w.AccessTree().Root()
	sel := func(a, f platform.AccessTextPosition) {
		x.w.Inject(platform.AccessActionEvent{Node: root, Action: platform.AccessActionSetSelection, Range: platform.AccessTextRange{Anchor: a, Focus: f}})
		x.drain()
	}
	check := func(text string, want platform.AccessTextRange) {
		t.Helper()
		if got := x.h.tree.SelectedText(); got != text || x.w.AccessTree().Selection() != want {
			t.Errorf("%q selected, %+v, want %q, %+v", got, x.w.AccessTree().Selection(), text, want)
		}
	}
	a, f := at("bold", 1), at("second", 3)
	sel(a, f)
	check("old end\nsec", platform.AccessTextRange{Anchor: a, Focus: f})
	sel(f, a)
	check("old end\nsec", platform.AccessTextRange{Anchor: f, Focus: a})
	sel(at("none", 0), at("none", 4))
	check("old end\nsec", platform.AccessTextRange{Anchor: f, Focus: a})
	sel(platform.AccessTextPosition{}, platform.AccessTextPosition{})
	check("", platform.AccessTextRange{})
	sel(at("whole", 1), at("whole", 2))
	check("whole", platform.AccessTextRange{Anchor: at("whole", 0), Focus: at("whole", 5)})
}

// TestTabStopWarning: a tab stop with neither a role nor a name warns once
// in dev mode; one with either, a field, a button and a scroll container do
// not.
func TestTabStopWarning(t *testing.T) {
	var warns []string
	x := newAccess(t, div(
		div(TabIndex(0), Class("area"), Text("Right click here")),
		div(TabIndex(0), Role("region"), Text("a")), div(TabIndex(0), AriaLabel("b")),
		button(Text("c")), input(), div(Class("h-10 overflow-auto"), div(Class("h-40"), Text("d")))))
	x.w.SetFocused(true)
	x.drain()
	x.h.tree.warn = func(m string) { warns = append(warns, m) }
	for range 12 {
		x.w.Inject(keyEv(platform.KeyPress, platform.KeyTab, platform.CodeTab, 0))
		x.w.Inject(keyEv(platform.KeyRelease, platform.KeyTab, platform.CodeTab, 0))
		x.drain()
	}
	if !devNow() {
		if len(warns) != 0 {
			t.Errorf("warnings without dev mode: %q", warns)
		}
		return
	}
	if len(warns) != 1 || !strings.Contains(warns[0], "area") || !strings.Contains(warns[0], "neither a role nor a name") {
		t.Errorf("warnings %q", warns)
	}
}

// TestSemanticsBuildsOnlyWhatChanged: a change builds the nodes of the
// changed element and those around it, with a bridge or without one. (The
// check of the incremental trees finds a node that should have been built,
// not one built for nothing.)
func TestSemanticsBuildsOnlyWhatChanged(t *testing.T) {
	for _, texts := range []bool{false, true} {
		var set func(string)
		tr, _ := snapshotOf(t, div(
			div(Component(func() Node { // its own paragraph
				s, f := UseStateSet("Save")
				set = f
				return button(Text(s))
			})),
			div(Fragment(semSiblings(30)...))))
		tr.semAccess(texts)
		tr.Semantics()
		set("Saved")
		tr.Frame()
		tr.Semantics()
		built := 0
		var walk func(el *Element)
		walk = func(el *Element) {
			if el.sem.seen == tr.sem.gen {
				built++
			}
			for _, c := range el.children {
				walk(c)
			}
		}
		walk(tr.root)
		if built == 0 || built > 8 {
			t.Errorf("texts %v: %d elements built again for one text", texts, built)
		}
	}
}
