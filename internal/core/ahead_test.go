package core

import (
	"testing"

	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/platform/headless"
)

// openAhead opens root as the program of a page in which the visitor did s.
func openAhead(t *testing.T, root Node, s aheadState) *inputHarness {
	t.Helper()
	b := headless.New(headless.Options{Size: platform.Size{W: 300, H: 300}})
	h, err := NewHost(b, Options{Config: Config{Fonts: testFonts}, Root: root})
	if err != nil {
		t.Fatal(err)
	}
	x := &inputHarness{t: t, b: b, h: h, w: h.Window().(*headless.Window)}
	t.Cleanup(h.stopTimer)
	h.takeAhead(s)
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
