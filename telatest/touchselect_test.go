package telatest_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/aria"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/kit"
	"github.com/kuronosu/tela/telatest"
)

// words returns the words of s in elements whose test ids are the words.
func words(s string) []tela.Child {
	var out []tela.Child
	for i, w := range strings.Fields(s) {
		if i > 0 {
			out = append(out, Text(" "))
		}
		out = append(out, Span(TestID(w), Text(w)))
	}
	return out
}

func mountTouch(t *testing.T, build func() tela.Node, opts ...telatest.Option) *telatest.App {
	t.Helper()
	opts = append([]telatest.Option{telatest.Size(402, 640), telatest.CheckDamage(), telatest.PlatformKeys("linux")}, opts...)
	return telatest.Mount(t, tela.C(build), opts...)
}

func middle(a *telatest.App, id string) (x, y float32) {
	r := a.Bounds(telatest.ByTestID(id))
	return r.X + r.Width/2, r.Y + r.Height/2
}

// hold is a long press that goes on.
func hold(a *telatest.App, x, y float32) *telatest.Finger {
	f := a.Finger()
	f.Down(x, y)
	a.Advance(600 * time.Millisecond)
	return f
}

func tapAt(a *telatest.App, x, y float32) {
	f := a.Finger()
	f.Down(x, y)
	f.Up()
}

func wantSelected(t *testing.T, a *telatest.App, want string) {
	t.Helper()
	if got := a.SelectedText(); got != want {
		t.Errorf("selected %q, want %q", got, want)
	}
}

// menu returns the commands of the menu, "" when it does not show.
func menu(a *telatest.App) string {
	var out []string
	for _, l := range []string{"Cut", "Copy", "Paste", "Select All"} {
		if a.Count(telatest.ByRole("button", l)) > 0 {
			out = append(out, l)
		}
	}
	return strings.Join(out, " ")
}

func wantMenu(t *testing.T, a *telatest.App, want string) {
	t.Helper()
	if got := menu(a); got != want {
		t.Errorf("menu %q, want %q", got, want)
	}
}

func paragraphs() tela.Node {
	return Div(Class("bg-background text-foreground flex h-full flex-col gap-4 p-4 text-base"),
		P(words("uno dos tres cuatro cinco seis siete ocho nueve diez once doce trece catorce")...),
		Div(TestID("empty"), Class("h-20 shrink-0")),
		Button(TestID("button"), Text("Push")))
}

func TestTouchSelectWord(t *testing.T) {
	a := mountTouch(t, paragraphs)
	x, y := middle(a, "dos")
	f := hold(a, x, y)
	wantSelected(t, a, "dos")
	wantMenu(t, a, "") // while the finger is down
	x2, y2 := middle(a, "cuatro")
	f.Move(x2, y2)
	wantSelected(t, a, "dos tres cuatro")
	x2, y2 = middle(a, "uno")
	f.Move(x2, y2)
	wantSelected(t, a, "uno dos") // by words, around the first
	f.Up()
	wantMenu(t, a, "Copy Select All")

	// A tap on the selection hides and shows the menu; one elsewhere clears.
	tapAt(a, x, y)
	wantMenu(t, a, "")
	tapAt(a, x, y)
	wantMenu(t, a, "Copy Select All")
	a.Tap(telatest.ByTestID("button"))
	wantSelected(t, a, "uno dos") // a button acts on it
	x, y = middle(a, "empty")
	tapAt(a, x, y)
	wantSelected(t, a, "")
	wantMenu(t, a, "")
}

func TestTouchSelectHandles(t *testing.T) {
	a := mountTouch(t, paragraphs)
	r := a.Bounds(telatest.ByTestID("cuatro"))
	a.LongPress(telatest.ByTestID("cuatro"))
	wantSelected(t, a, "cuatro")

	// The end, by characters, keeping where the finger took it.
	f := a.Finger()
	f.Down(r.X+r.Width+12, r.Y+r.Height+16)
	c := a.Bounds(telatest.ByTestID("cinco"))
	f.Move(c.X+c.Width+12, r.Y+r.Height+16)
	wantSelected(t, a, "cuatro cinco")
	wantMenu(t, a, "")
	f.Up()
	wantMenu(t, a, "Copy Select All")

	// The start goes past the end.
	f.Down(r.X-10, r.Y+r.Height+12)
	s := a.Bounds(telatest.ByTestID("seis"))
	f.Move(s.X+s.Width-10, r.Y+r.Height+12)
	wantSelected(t, a, " seis")
	f.Up()
	wantSelected(t, a, " seis")

	// A tap on a handle is one on the selection.
	e := a.Bounds(telatest.ByTestID("seis"))
	tapAt(a, e.X+e.Width+8, e.Y+e.Height+12)
	wantSelected(t, a, " seis")
	wantMenu(t, a, "")
}

func TestTouchSelectMenuCommands(t *testing.T) {
	a := mountTouch(t, paragraphs)
	a.LongPress(telatest.ByTestID("tres"))
	a.Tap(telatest.ByRole("button", "Copy"))
	if got := a.Clipboard().Text(); got != "tres" {
		t.Errorf("clipboard %q", got)
	}
	wantSelected(t, a, "tres")
	wantMenu(t, a, "")
	x, y := middle(a, "tres")
	tapAt(a, x, y)
	a.Tap(telatest.ByRole("button", "Select All"))
	if got := a.SelectedText(); !strings.HasPrefix(got, "uno dos") || !strings.Contains(got, "catorce") {
		t.Errorf("selected %q", got)
	}
	wantMenu(t, a, "Copy")
}

// TestTouchSelectMouse: a mouse beside the finger, as on a laptop with a touch
// screen.
func TestTouchSelectMouse(t *testing.T) {
	a := mountTouch(t, paragraphs)
	a.LongPress(telatest.ByTestID("tres"))
	a.Click(telatest.ByRole("button", "Copy"))
	if got := a.Clipboard().Text(); got != "tres" {
		t.Errorf("the mouse copied %q", got)
	}
	wantSelected(t, a, "tres")
	wantMenu(t, a, "")

	// Elsewhere it clears the selection, as its own.
	x, y := middle(a, "tres")
	tapAt(a, x, y)
	wantMenu(t, a, "Copy Select All")
	a.Click(telatest.ByTestID("empty"))
	wantSelected(t, a, "")
	wantMenu(t, a, "")

	// While a finger goes on with its word, too, and nothing stays of it.
	f := hold(a, x, y)
	a.Click(telatest.ByTestID("empty"))
	f.Move(x+40, y)
	f.Up()
	wantSelected(t, a, "")
	wantMenu(t, a, "")
	a.LongPress(telatest.ByTestID("tres"))
	wantSelected(t, a, "tres")
	wantMenu(t, a, "Copy Select All")
}

// TestTouchSelectOthers: what keeps its meaning.
func TestTouchSelectOthers(t *testing.T) {
	var log []string
	note := func(s string) func() { return func() { log = append(log, s) } }
	a := mountTouch(t, func() tela.Node {
		return Div(Class("flex flex-col gap-4 p-4"),
			P(Class("select-none"), Span(TestID("none"), Text("nothing"))),
			P(A(Href("https://go.dev"), OnClick(func(e tela.MouseEvent) { e.PreventDefault() }), Span(TestID("link"), Text("a link")))),
			Button(TestID("button"), Text("button")),
			Div(OnLongPress(note("long")), P(Span(TestID("own"), Text("its own")))),
			Div(OnClick(note("click")), P(Span(TestID("card"), Text("card")))),
			P(Class("select-all"), Span(TestID("of"), Text("all of it"))),
		)
	})
	for _, id := range []string{"none", "link", "button", "own"} {
		a.LongPress(telatest.ByTestID(id))
		wantSelected(t, a, "")
		wantMenu(t, a, "")
	}
	a.LongPress(telatest.ByTestID("card"))
	wantSelected(t, a, "card")
	tapAt(a, 300, 600) // its handles would take the next press
	a.LongPress(telatest.ByTestID("of"))
	wantSelected(t, a, "all of it")
	if got := fmt.Sprint(log); got != "[long]" {
		t.Errorf("handlers ran: %s", got)
	}
}

func longPage() tela.Node {
	rows := []tela.Child{TestID("page"), Class("h-full overflow-y-auto p-4 text-base")}
	for i := range 80 {
		rows = append(rows, P(Key(i), Span(TestID(fmt.Sprintf("w%d", i)), Text(fmt.Sprintf("line%d", i)))))
	}
	return Div(rows...)
}

func TestTouchSelectScroll(t *testing.T) {
	a := mountTouch(t, longPage)
	a.LongPress(telatest.ByTestID("w8"))
	wantMenu(t, a, "Copy Select All")
	before := a.Bounds(telatest.ByRole("toolbar", ""))

	// A scroll keeps the selection and hides the menu while it moves.
	f := a.Finger()
	f.Down(300, 400)
	f.Move(300, 370)
	a.Advance(100 * time.Millisecond)
	f.Move(300, 350)
	wantMenu(t, a, "")
	wantSelected(t, a, "line8")
	a.Advance(200 * time.Millisecond)
	f.Up()
	wantMenu(t, a, "Copy Select All")
	if after := a.Bounds(telatest.ByRole("toolbar", "")); after.Y >= before.Y {
		t.Errorf("the menu did not follow: %v, %v", before, after)
	}

	// The end handle at the bottom edge scrolls, until the finger leaves it.
	r := a.Bounds(telatest.ByTestID("w8"))
	f.Down(r.X+r.Width+8, r.Y+r.Height+12)
	f.Move(200, 500)
	was := a.SelectedText()
	f.Move(200, 640-4)
	a.Advance(2 * time.Second)
	if now := a.SelectedText(); len(now) < len(was)+30 {
		t.Errorf("no autoscroll: %q", now)
	}
	f.Up()
	wantMenu(t, a, "Copy Select All")
}

func fields() tela.Node {
	input := func(id, value string, in kit.Input) tela.Node {
		in.DefaultValue, in.Props, in.Class = value, TestID(id), "h-11 shrink-0"
		return tela.C(in.Build)
	}
	return Div(Class("bg-background text-foreground flex h-full flex-col gap-4 p-4 pt-24 text-base"),
		input("name", "uno dos tres cuatro cinco seis siete ocho nueve diez once doce trece", kit.Input{}),
		kit.Textarea{DefaultValue: "a1 a2\nb1 b2\nc1\nd1\ne1\nf1\ng1\nh1\ni1", Props: TestID("note"), Class: "field-sizing-fixed h-24 shrink-0"},
		input("pass", "secret", kit.Input{Type: "password"}),
		input("only", "only this", kit.Input{ReadOnly: true}),
		input("off", "not this", kit.Input{Disabled: true}),
		input("blank", "", kit.Input{}))
}

func wantField(t *testing.T, a *telatest.App, want string) {
	t.Helper()
	if got := fieldSelected(a); got != want {
		t.Errorf("selected %q in the field, want %q", got, want)
	}
}

// fieldSelected returns the selected text of the focused field.
func fieldSelected(a *telatest.App) string {
	a.SetClipboard(nil)
	a.Press("Control+C")
	return a.Clipboard().Text()
}

func TestTouchField(t *testing.T) {
	a := mountTouch(t, fields)
	r := a.Bounds(telatest.ByTestID("name"))
	x, y := r.X+20, r.Y+r.Height/2

	// A scroll or a press that goes away does not focus: only a tap does.
	f := a.Finger()
	f.Down(x, y)
	a.Expect(telatest.ByTestID("name"), telatest.Focused(false))
	f.Up()
	a.ExpectFocused(telatest.ByTestID("name"))
	wantMenu(t, a, "")
	a.Advance(time.Second)
	tapAt(a, x, y) // on the caret
	wantMenu(t, a, "Paste Select All")
	a.Advance(time.Second)
	tapAt(a, x, y)
	tapAt(a, x, y) // a double tap
	wantMenu(t, a, "Cut Copy Paste Select All")
	a.Tap(telatest.ByRole("button", "Cut"))
	if got := a.Clipboard().Text(); got != "uno" {
		t.Errorf("clipboard %q", got)
	}
	a.ExpectValue(telatest.ByTestID("name"), " dos tres cuatro cinco seis siete ocho nueve diez once doce trece")
	wantMenu(t, a, "")

	// A long press selects a word, and its handle at the edge scrolls.
	f = hold(a, x+20, y)
	f.Up()
	wantMenu(t, a, "Cut Copy Paste Select All")
	f.Down(r.X+60, y+20)
	f.Move(r.X+r.Width+10, y+20)
	a.Advance(3 * time.Second)
	f.Up()
	a.Tap(telatest.ByRole("button", "Paste"))
	a.ExpectValue(telatest.ByTestID("name"), " uno")
	a.Type("x") // typing takes all away
	wantMenu(t, a, "")
}

// TestTouchFocus: what the handlers of a release focus stays focused, as with a
// mouse, whose press moved the focus before them.
func TestTouchFocus(t *testing.T) {
	role := telatest.ByRole
	a := mountTouch(t, func() tela.Node {
		in := tela.UseElementRef()
		b := aria.UseButton(aria.ButtonOptions{OnPress: func(aria.PressEvent) { in.Focus() }})
		return Div(Class("flex flex-col gap-10 p-4"),
			Input(Ref(in), AriaLabel("Name")), Button(b.Props, Text("Write")),
			kit.Popover{Trigger: kit.Button{Text: "Open"}, Children: Text("inside")},
			kit.Dialog{Trigger: kit.Button{Text: "Edit"}, Title: "Edit it"},
			Div(TestID("out"), Class("mt-60"), Text("other")))
	})
	for _, c := range []struct {
		taps []telatest.Locator
		want telatest.Locator
	}{
		{[]telatest.Locator{role("button", "Write")}, role("textbox", "Name")},
		{[]telatest.Locator{role("button", "Open"), telatest.ByTestID("out")}, role("button", "Open")},
		{[]telatest.Locator{role("button", "Edit"), role("button", "Close")}, role("button", "Edit")},
	} {
		for _, l := range c.taps {
			a.Tap(l)
			a.Advance(time.Second)
		}
		a.ExpectFocused(c.want)
	}
}

func TestTouchFieldKinds(t *testing.T) {
	a := mountTouch(t, fields)
	for _, c := range []struct{ id, selected, menu string }{
		{"pass", "", "Paste"},
		{"only", "only", "Copy Select All"},
		{"off", "", ""},
		{"blank", "", "Paste"},
	} {
		r := a.Bounds(telatest.ByTestID(c.id))
		hold(a, r.X+25, r.Y+r.Height/2).Up()
		wantMenu(t, a, c.menu)
		wantField(t, a, c.selected)
	}
}

// TestTouchFieldCaretHandle drags the handle of the caret, in a textarea that
// scrolls.
func TestTouchFieldCaretHandle(t *testing.T) {
	a := mountTouch(t, fields)
	r := a.Bounds(telatest.ByTestID("note"))
	tapAt(a, r.X+18, r.Y+20)
	f := a.Finger()
	f.Down(r.X+18, r.Y+45)
	f.Move(r.X+18, r.Y+69)
	f.Up()
	a.Type("X")
	a.ExpectValue(telatest.ByTestID("note"), "a1 a2\nbX1 b2\nc1\nd1\ne1\nf1\ng1\nh1\ni1")
	tapAt(a, r.X+18, r.Y+20)
	a.Advance(5 * time.Second)
	f.Down(r.X+300, r.Y+45) // no handle now
	f.Up()
	wantMenu(t, a, "")
}

// TestTouchFieldDoubleTap: a double and a triple tap select wherever in the
// field they are, also where the first tap left a handle.
func TestTouchFieldDoubleTap(t *testing.T) {
	a := mountTouch(t, func() tela.Node {
		return Div(Class("p-4 pt-24"), kit.Input{DefaultValue: "uno dos", Props: TestID("f")})
	})
	r := a.Bounds(telatest.ByTestID("f"))
	for dy := float32(4); dy < r.Height; dy += 6 {
		for _, c := range []struct {
			taps           int
			selected, menu string
		}{{2, "uno", "Cut Copy Paste Select All"}, {3, "uno dos", "Cut Copy Paste"}} {
			for range c.taps {
				tapAt(a, r.X+20, r.Y+dy)
				a.Advance(100 * time.Millisecond)
			}
			wantMenu(t, a, c.menu)
			wantField(t, a, c.selected)
			a.Advance(time.Second)
		}
	}
}

func rtlText() tela.Node {
	return Div(Class("bg-background text-foreground flex h-full flex-col gap-6 p-4 pt-28 text-lg"),
		P(Dir("rtl"), TestID("rtl"), Text("هذا سطر من اليمين إلى اليسار مع كلمة Tela في الوسط")),
		P(TestID("ltr"), Text("A line with كلمة عربية inside.")))
}

// TestTouchSelectInsets: on a phone the menu stays out of the system's bars and
// of the keyboard, and what a field near the bottom leaves goes with it.
func TestTouchSelectInsets(t *testing.T) {
	const w, h = 402, 700
	in := telatest.Insets{Top: 59, Bottom: 34}
	a := mountTouch(t, func() tela.Node {
		return Div(Class("bg-background text-foreground flex h-full flex-col justify-between text-base"),
			P(words("uno dos tres")...), kit.Input{DefaultValue: "cuatro", Props: TestID("f")})
	}, telatest.Size(w, h), telatest.WithInsets(in))
	inside := func(when string, bottom float32) {
		t.Helper()
		if r := a.Bounds(telatest.ByRole("toolbar", "")); r.Y < in.Top || r.Y+r.Height > h-bottom || r.X < 0 || r.X+r.Width > w {
			t.Errorf("%s: the menu is at %v", when, r)
		}
	}
	a.LongPress(telatest.ByTestID("dos"))
	wantSelected(t, a, "dos")
	inside("the first line", in.Bottom)

	r := a.Bounds(telatest.ByTestID("f"))
	hold(a, r.X+20, r.Y+r.Height/2).Up()
	inside("the last line", in.Bottom)
	in.Keyboard = 336
	a.SetInsets(in)
	a.Advance(time.Second)
	inside("over the keyboard", in.Keyboard)
	wantField(t, a, "cuatro")
}

func TestTouchSelectGoldens(t *testing.T) {
	for _, dark := range []bool{false, true} {
		name, opts := "light", []telatest.Option(nil)
		if dark {
			name, opts = "dark", []telatest.Option{telatest.Dark()}
		}
		t.Run(name, func(t *testing.T) {
			a := mountTouch(t, fields, opts...)
			r := a.Bounds(telatest.ByTestID("name"))
			hold(a, r.X+60, r.Y+20).Up()
			a.Golden("touchselect_field_" + name + ".png")
			a = mountTouch(t, paragraphs, opts...)
			a.LongPress(telatest.ByTestID("tres"))
			a.Golden("touchselect_text_" + name + ".png")
		})
	}
	t.Run("caret", func(t *testing.T) {
		a := mountTouch(t, fields)
		r := a.Bounds(telatest.ByTestID("note"))
		tapAt(a, r.X+30, r.Y+20)
		a.Golden("touchselect_caret.png")
	})
	t.Run("rtl", func(t *testing.T) {
		a := mountTouch(t, rtlText)
		r := a.Bounds(telatest.ByTestID("rtl"))
		hold(a, r.X+r.Width-60, r.Y+12).Up()
		a.Golden("touchselect_rtl.png")
	})
}
