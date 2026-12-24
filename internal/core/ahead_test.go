package core

import (
	"testing"

	"github.com/kuronosu/tela/internal/assets/fonts/inter"
	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/platform/headless"
	"github.com/kuronosu/tela/internal/text"
)

// openAhead opens root as the program of a page in which the visitor did s.
func openAhead(t *testing.T, root Node, s aheadState) *inputHarness {
	t.Helper()
	return openPage(t, root, testFonts, func() aheadState { return s })
}

func openPage(t *testing.T, root Node, fonts *text.Collection, read func() aheadState) *inputHarness {
	t.Helper()
	b := headless.New(headless.Options{Size: platform.Size{W: 300, H: 300}})
	h, err := NewHost(b, Options{Config: Config{Fonts: fonts}, Root: root})
	if err != nil {
		t.Fatal(err)
	}
	x := &inputHarness{t: t, b: b, h: h, w: h.Window().(*headless.Window)}
	t.Cleanup(h.stopTimer)
	h.readAhead = read
	x.w.SetFocused(true)
	b.Drain(h)
	x.settle()
	return x
}

func TestAhead(t *testing.T) {
	clicks := map[string]int{}
	press := func(name string) Prop { return On("click", func(MouseEvent) { clicks[name]++ }) }
	submits, changes := 0, 0
	app := func() Node {
		text, set := UseState("")
		n, setN := UseState(0)
		return div(
			form(On("submit", func(SubmitEvent) { submits++ }),
				input(Key("name"), Placeholder("Your name"), FieldValue(text), On("change", func(e ChangeEvent) { changes++; set.Set(e.Value) })),
				textarea(Key("text"), AriaLabel("Message"), Placeholder("other words")),
				button(Key("send"), Text("Send "), div(Text("it")))),
			button(Key("one"), press("one"), Text("Delete")), button(Key("two"), press("two"), Text("Delete")),
			button(Key("count"), On("click", func(MouseEvent) { setN.Set(n + 1) }), Textf("%d", n)),
			button(Key("off"), Disabled(true), press("off"), Text("Off")),
		)
	}
	field := func(at int, words, value string, start, end int) aheadRef {
		return aheadRef{at: at, of: 2, words: words, value: value, start: start, end: end}
	}
	pressed := func(at, of int, words string) aheadState {
		return aheadState{click: &aheadRef{button: true, at: at, of: of, words: words}}
	}

	name, text := field(0, "Your name", "Ana \U0001F600 B", 4, 6), field(1, "Message", "Hi\nyou", 2, 2)
	x := openAhead(t, Component(app), aheadState{fields: []aheadRef{name, text}, focus: &name})
	if a, b := x.value("name"), x.value("text"); a != name.value || b != text.value || changes != 1 {
		t.Errorf("the fields have %q and %q, after %d changes", a, b, changes)
	}
	if got := focusedName(x.tree()); got != "name" {
		t.Errorf("the focus is on %s", got)
	}
	if s, e := x.selection("name"); s != 4 || e != 8 { // the emoji, in bytes
		t.Errorf("selected %d to %d", s, e)
	}
	x.typeText("!")
	if got := x.value("name"); got != "Ana ! B" {
		t.Errorf("typing goes on as %q", got)
	}

	// A press needs an element that is certainly the one of the page.
	for _, c := range []struct {
		name  string
		s     aheadState
		count map[string]int
		sent  int
	}{
		{"in its place", pressed(2, 5, "Delete"), map[string]int{"two": 1}, 0},
		{"a submit button", pressed(0, 5, "Send\n  it"), nil, 1},
		{"other words there", pressed(1, 5, "Send it"), nil, 1},
		{"words twice, another count", pressed(1, 4, "Delete"), nil, 0},
		{"no such words", pressed(1, 5, "Remove"), nil, 0},
		{"disabled", pressed(4, 5, "Off"), nil, 0},
		{"out of range", pressed(9, 5, "Delete"), nil, 0},
		{"before all", pressed(-1, 5, ""), nil, 0},
	} {
		clear(clicks)
		submits = 0
		openAhead(t, Component(app), c.s)
		if submits != c.sent || len(clicks) != len(c.count) || clicks["two"] != c.count["two"] {
			t.Errorf("%s: clicked %v and sent %d", c.name, clicks, submits)
		}
	}

	// A field that is not there, or takes no text, is left alone.
	x = openAhead(t, div(input(Key("a"), Placeholder("A"), ReadOnly(true), DefaultValue("kept"))),
		aheadState{fields: []aheadRef{{at: 0, of: 1, words: "A", value: "x"}, {at: 3, of: 9, words: "B", value: "x"}}, focus: &aheadRef{at: 0, of: 1, words: "A", start: -1, end: -1}})
	if x.value("a") != "kept" || focusedName(x.tree()) != "a" {
		t.Errorf("a read-only field: %q, focus on %s", x.value("a"), focusedName(x.tree()))
	}
}

// The page stays in use while the first frame waits for a font: what is typed
// in it until then is the app's too, and a press on the app is the end of it.
func TestAheadDuringTheWaitForFonts(t *testing.T) {
	for _, press := range []bool{false, true} {
		var arrive func([]byte, error)
		fonts := text.NewCollection()
		if err := fonts.AddSource(&text.FontSource{Family: "Inter", Generics: []string{"sans-serif"},
			Remote: []*text.RemoteFile{{Fetch: func(done func([]byte, error)) { arrive = done }}}}); err != nil {
			t.Fatal(err)
		}
		n, reads := 0, 0
		field := aheadRef{at: 0, of: 1, words: "Name", value: "A", start: 1, end: 1}
		x := openPage(t, div(input(Key("name"), Placeholder("Name"), Class("h-10 w-40")),
			button(Key("add"), Class("h-10"), On("click", func(MouseEvent) { n++ }), Text("Add"))), fonts,
			func() aheadState {
				reads++
				return aheadState{fields: []aheadRef{field}, focus: &field, click: &aheadRef{button: true, at: 0, of: 1, words: "Add"}}
			})
		if arrive == nil || x.h.Presents() != 0 || reads != 0 {
			t.Fatalf("%d frames before the font, and the page read %d times", x.h.Presents(), reads)
		}
		field.value, field.start, field.end = "Ana", 3, 3 // typed while the font comes
		if press {
			x.click(x.center("name"))
			field.value = "Anabel" // of nobody: the app has the keyboard
			x.typeText("!")
			if got := x.value("name"); got != "Ana!" || reads != 1 {
				t.Errorf("typed after a press: %q, the page read %d times", got, reads)
			}
		}
		arrive(inter.Upright, nil)
		x.settle()
		want := "Ana"
		if press {
			want = "Ana!"
		}
		if got := x.value("name"); got != want || focusedName(x.tree()) != "name" || n != 1 || reads != 1 || x.h.Presents() == 0 {
			t.Errorf("press %v: the field has %q, the focus is on %s, %d clicks, the page read %d times", press, got, focusedName(x.tree()), n, reads)
		}
	}
}

// The app opens scrolled as the page was: the page itself, and the containers
// that are certainly the ones of the page.
func TestAheadScrolled(t *testing.T) {
	list := func(key, label string) Node {
		return div(Key(key), AriaLabel(label), Class("h-20 overflow-y-auto scroll-smooth"), div(Class("h-[500px]")))
	}
	root := div(input(Key("name"), Placeholder("Name"), Class("h-10")), list("a", "A"),
		div(Class("h-20 overflow-hidden"), div(Class("h-40"))), list("b", ""), div(Class("h-[900px]")))
	at := func(x *inputHarness, key string) float32 {
		el := x.tree().rootBox
		if key != "" {
			el = keyed(x.tree(), key).box
		}
		return el.scr.pos.Y
	}
	focus := &aheadRef{at: 0, of: 1, words: "Name", start: -1, end: -1}
	x := openAhead(t, root, aheadState{focus: focus, scrolled: []aheadScroll{
		{at: -1, pos: gfx.Point{Y: 200}},
		{at: 0, of: 2, words: "A", pos: gfx.Point{Y: 30}},
		{at: 1, of: 2, pos: gfx.Point{Y: 9000}},
	}})
	if p, a, b := at(x, ""), at(x, "a"), at(x, "b"); p != 200 || a != 30 || b != 420 {
		t.Errorf("the page is at %v and the lists at %v and %v; want 200, 30 and 420, the end", p, a, b)
	}
	if got := focusedName(x.tree()); got != "name" {
		t.Errorf("the focus is on %q", got)
	}
	x = openAhead(t, root, aheadState{scrolled: []aheadScroll{
		{at: 0, of: 3, words: "A", pos: gfx.Point{Y: 30}},
		{at: 1, of: 2, words: "B", pos: gfx.Point{Y: 30}},
	}})
	if p, a, b := at(x, ""), at(x, "a"), at(x, "b"); p != 0 || a != 0 || b != 0 {
		t.Errorf("containers of another page: the page is at %v and the lists at %v and %v", p, a, b)
	}
}
