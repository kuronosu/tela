package textdoc

import (
	"math/rand/v2"
	"reflect"
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/kuronosu/tela/internal/platform"
)

// parse reads a document: | is the caret, [ and ] a selection, { and } the
// composition.
func parse(s string) Doc {
	var d Doc
	for _, r := range s {
		at := len(d.Text)
		switch r {
		case '|':
			d.Anchor, d.Cursor = at, at
		case '[':
			d.Anchor = at
		case ']':
			d.Cursor = at
		case '{':
			d.MarkStart = at
		case '}':
			d.MarkEnd = at
		default:
			d.Text += string(r)
		}
	}
	return d
}

// app is a field that does what the contract says with each step.
type app struct {
	t              *testing.T
	text, mark     string
	anchor, cursor int
}

func (a *app) do(s Step) {
	a.t.Helper()
	if s.Select {
		if a.mark != "" {
			a.t.Fatalf("a selection during a composition: %+v", s)
		}
		a.anchor, a.cursor = s.Anchor, s.Cursor
		return
	}
	e := s.Event
	if why := platform.CheckIMEEvent(e); why != "" {
		a.t.Fatalf("%+v: %s", e, why)
	}
	lo, hi := min(a.anchor, a.cursor), max(a.anchor, a.cursor)
	sel := a.text[lo:hi]
	head, tail := a.text[:lo-e.DeleteBefore], a.text[hi+e.DeleteAfter:]
	if e.Commit != "" {
		head, sel = head+e.Commit, ""
	}
	if e.Preedit != "" {
		sel = ""
	}
	if e.Commit == "" && e.Preedit == "" && a.mark == "" && e.DeleteBefore == 0 && e.DeleteAfter == 0 {
		a.t.Fatal("an event that changes nothing")
	}
	a.mark = e.Preedit
	a.text, a.anchor, a.cursor = head+sel+tail, len(head), len(head)+len(sel)
}

func (a *app) check(from, to Doc, steps []Step) {
	a.t.Helper()
	v := to.view()
	if a.text != v.text || a.mark != v.mark || v.mark == "" && (a.anchor != v.anchor || a.cursor != v.cursor) || v.mark != "" && a.cursor != v.cursor {
		a.t.Errorf("%+v to %+v: the app has %+v after %+v", from, to, a, steps)
	}
}

func run(t *testing.T, from, to Doc) []Step {
	t.Helper()
	v := from.view()
	a := &app{t: t, text: v.text, mark: v.mark, anchor: v.anchor, cursor: v.cursor}
	steps := Steps(from, to)
	for _, s := range steps {
		a.do(s)
	}
	a.check(from, to, steps)
	return steps
}

func TestSteps(t *testing.T) {
	ev := func(e platform.IMEEvent, before int) []Step { return []Step{{Event: e, Before: before}} }
	for _, tc := range []struct {
		name, from, to string
		want           []Step
	}{
		{"a letter", "ab|c", "abx|c", ev(platform.IMEEvent{Commit: "x"}, 0)},
		{"the same letter", "aa|a", "aaa|a", ev(platform.IMEEvent{Commit: "a"}, 0)},
		{"over a selection", "a[bc]d", "ax|d", ev(platform.IMEEvent{Commit: "x"}, 0)},
		{"a composition starts", "ab|", "ab{か|}", ev(platform.IMEEvent{Preedit: "か", CursorStart: 3, CursorEnd: 3}, 0)},
		{"it goes on", "{か|}", "{か[んじ]}", ev(platform.IMEEvent{Preedit: "かんじ", CursorStart: 3, CursorEnd: 9}, 0)},
		{"it is committed as another text", "a{かんじ|}b", "a漢字|b", ev(platform.IMEEvent{Commit: "漢字"}, 0)},
		{"it is committed with a space", "{helo|}", "hello |", ev(platform.IMEEvent{Commit: "hello "}, 0)},
		{"it is canceled", "a{x|}b", "a|b", ev(platform.IMEEvent{}, 0)},
		{"committed, and another starts", "{か|}", "か{な|}", ev(platform.IMEEvent{Commit: "か", Preedit: "な", CursorStart: 3, CursorEnd: 3}, 0)},
		{"the word at the caret is taken back", "one tw|o x", "one {tw|o} x",
			ev(platform.IMEEvent{DeleteBefore: 2, DeleteAfter: 1, Preedit: "two", CursorStart: 2, CursorEnd: 2}, 2)},
		{"a word far from the caret is only noted", "teh cat|", "{teh} cat|", nil},
		{"an emoji is deleted", "a😀|", "a|", ev(platform.IMEEvent{DeleteBefore: 4}, 1)},
		{"a mark is added to a letter", "e|", "e\u0301|", ev(platform.IMEEvent{Commit: "\u0301"}, 0)},
		{"a mark is deleted", "e\u0301|", "e|", ev(platform.IMEEvent{DeleteBefore: 2}, 1)},
		{"a corrected word at the caret", "teh|", "the |", ev(platform.IMEEvent{DeleteBefore: 2, Commit: "he "}, 2)},
		{"the caret moves", "abc|", "a|bc", []Step{{Select: true, Anchor: 1, Cursor: 1}}},
		{"a selection backwards", "abc|", "a]b[c", []Step{{Select: true, Anchor: 2, Cursor: 1}}},
		{"a corrected word far from the caret", "teh cat|", "the| cat",
			[]Step{{Select: true, Anchor: 1, Cursor: 3}, {Event: platform.IMEEvent{Commit: "he"}}}},
		{"the same, and the caret stays", "teh cat|", "the cat|",
			[]Step{{Select: true, Anchor: 1, Cursor: 3}, {Event: platform.IMEEvent{Commit: "he"}}, {Select: true, Anchor: 7, Cursor: 7}}},
		{"a skin tone changes the emoji whole", "👍🏻 a|", "👍🏿 a|",
			[]Step{{Select: true, Anchor: 0, Cursor: 8}, {Event: platform.IMEEvent{Commit: "👍🏿"}}, {Select: true, Anchor: 10, Cursor: 10}}},
		{"a selection is deleted", "a[bc]d", "a|d",
			[]Step{{Select: true, Anchor: 3, Cursor: 3}, {Event: platform.IMEEvent{DeleteBefore: 2}, Before: 2}}},
		{"nothing", "a|b", "a|b", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := run(t, parse(tc.from), parse(tc.to)); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("got  %+v\nwant %+v", got, tc.want)
			}
		})
	}
}

// TestStepsRandom goes from any document to any other.
func TestStepsRandom(t *testing.T) {
	rnd := rand.New(rand.NewPCG(1, 2))
	pieces := []string{"a", "b", "a", " ", "ñ", "e\u0301", "か", "😀", "👩\u200d👧", "🇪🇸"}
	random := func() Doc {
		var d Doc
		at := []int{0}
		for range rnd.IntN(6) {
			d.Text += pieces[rnd.IntN(len(pieces))]
			at = append(at, len(d.Text))
		}
		o := func() int { return at[rnd.IntN(len(at))] }
		d.Anchor = o()
		if d.Cursor = d.Anchor; rnd.IntN(3) == 0 {
			d.Cursor = o()
		}
		if rnd.IntN(2) == 0 {
			if m, n := o(), o(); m != n {
				d.MarkStart, d.MarkEnd = min(m, n), max(m, n)
			}
		}
		return d
	}
	for range 100_000 {
		if run(t, random(), random()); t.Failed() {
			return
		}
	}
}

func TestEdits(t *testing.T) {
	for _, tc := range []struct {
		name string
		got  Doc
		want string
	}{
		{"insert", parse("a|b").Insert("xy"), "axy|b"},
		{"insert over a selection", parse("a]b[c").Insert("x"), "ax|c"},
		{"insert over a composition", parse("a{b|c}d").Insert("x"), "ax|d"},
		{"mark", parse("a[b]c").Mark("にほ", 3, 6), "a{に[ほ]}c"},
		{"mark again", parse("a{b|}c").Mark("か", 0, 0), "a{|か}c"},
		{"an empty mark cancels", parse("a{b|}c").Mark("", 0, 0), "a|c"},
		{"unmark", parse("a{b|}c").Unmark(), "ab|c"},
		{"delete a family", parse("a👩\u200d👧|").DeleteBackward(), "a|"},
		{"delete at the start", parse("|a").DeleteBackward(), "|a"},
		{"delete a selection", parse("a[bc]").DeleteBackward(), "a|"},
		{"delete in a composition", parse("a{かん|}c").DeleteBackward(), "a{か|}c"},
		{"delete the last of a composition", parse("a{か|}c").DeleteBackward(), "a|c"},
	} {
		if want := parse(tc.want); tc.got != want {
			t.Errorf("%s: %+v, want %+v", tc.name, tc.got, want)
		}
	}
}

func TestUnits(t *testing.T) {
	const s = "e\u0301😀か|"
	u := utf16.Encode([]rune(s))
	d := FromUnits(u, 4, 4, 2, 5)
	if d.Text != s || d.Cursor != 7 || d.MarkStart != 3 || d.MarkEnd != 10 {
		t.Errorf("%+v", d)
	}
	if got := d.Unit(7); got != 4 {
		t.Errorf("Unit(7) = %d, want 4", got)
	}
	// Half of a pair is one unit and stays one.
	if d = FromUnits([]uint16{'a', 0xd83d, 'b'}, 3, 3, -1, -1); d.Text != "a\ufffdb" || d.Cursor != 5 || d.Marked() {
		t.Errorf("half a pair: %+v", d)
	}
}

func TestField(t *testing.T) {
	var f Field
	if _, ok := f.Doc(); ok {
		t.Error("no field has a document")
	}
	set := func(text string, cursor int) Doc {
		f.Set(&platform.TextInputState{Surrounding: &platform.SurroundingText{Text: text, Cursor: cursor, Anchor: cursor}})
		d, ok := f.Doc()
		if !ok {
			t.Fatal("no document")
		}
		return d
	}
	set("ab", 1)
	f.Sent(platform.IMEEvent{Preedit: "か", CursorStart: 3, CursorEnd: 3})
	if d, _ := f.Doc(); d != parse("a{か|}b") || !f.Composing() {
		t.Errorf("composing: %+v", d)
	}
	f.Reset()
	if d, _ := f.Doc(); d != parse("a|b") || f.Composing() {
		t.Errorf("reset: %+v", d)
	}

	// A long text: a part around the caret, which stays put while the user
	// types, so that the keyboard's offsets do.
	long := strings.Repeat("ñ", 20_000)
	d := set(long, 20_000)
	head := f.Head()
	if len(d.Text) > 2*limit+4 || head == 0 || d.Text != long[head:head+len(d.Text)] || head+d.Cursor != 20_000 {
		t.Fatalf("%d bytes from %d, caret at %d", len(d.Text), head, d.Cursor)
	}
	d = set(long[:20_000]+"x"+long[20_000:], 20_001)
	if f.Head() != head || head+d.Cursor != 20_001 {
		t.Errorf("after a letter: from %d, caret at %d", f.Head(), d.Cursor)
	}
	d = set(long, 2)
	if f.Head() != 0 || d.Cursor != 2 || len(d.Text) > 2*limit {
		t.Errorf("at the start: %d bytes from %d, caret at %d", len(d.Text), f.Head(), d.Cursor)
	}
	if d = set("short", 5); d != parse("short|") {
		t.Errorf("another text: %+v", d)
	}
	f.Set(&platform.TextInputState{Purpose: platform.TextPurposePassword})
	if _, ok := f.Doc(); ok {
		t.Error("a password has a document")
	}
}
