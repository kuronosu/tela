package kit_test

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kuronosu/tela"
	checks "github.com/kuronosu/tela/form"
	"github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/i18n"
	"github.com/kuronosu/tela/kit"
	"github.com/kuronosu/tela/telatest"
)

func numberCell[T int | float64](name string, n kit.NumberInput[T]) cell {
	n.AriaLabel = name
	n.Props = h.TestID(name + "-input")
	return cell{name: name, width: 170, tela: n}
}

func numberInputSheet() *sheet {
	s := &sheet{name: "numberinput"}
	for _, l := range []struct {
		name    string
		buttons kit.NumberButtons
	}{{"stacked", kit.NumberStacked}, {"sides", kit.NumberSides}, {"end", kit.NumberEnd}} {
		s.cells = append(s.cells,
			numberCell(l.name, kit.NumberInput[int]{Buttons: l.buttons, DefaultValue: 1250}),
			numberCell(l.name+"-min", kit.NumberInput[float64]{Buttons: l.buttons, DefaultValue: -0.5, Min: new(-0.5), Step: 0.5}),
			numberCell(l.name+"-disabled", kit.NumberInput[int]{Buttons: l.buttons, Disabled: true}),
			numberCell(l.name+"-invalid", kit.NumberInput[int]{Buttons: l.buttons, DefaultValue: 120, Invalid: true}),
		)
	}
	return s
}

func TestNumberInputGolden(t *testing.T) {
	t.Parallel()
	numberInputSheet().golden(t)
}

// The ring goes around the whole field, also when it is invalid, and a button
// shows that the pointer is over it.
func TestNumberInputFocusGolden(t *testing.T) {
	t.Parallel()
	for _, c := range numberInputSheet().cells {
		if strings.HasSuffix(c.name, "-min") || strings.HasSuffix(c.name, "-disabled") || strings.HasSuffix(c.name, "end-invalid") || strings.HasSuffix(c.name, "sides-invalid") {
			continue
		}
		for _, scheme := range []string{"light", "dark"} {
			opts := []telatest.Option{telatest.Theme(kit.Theme()), telatest.Size(800, 68), telatest.RootClass("bg-background text-foreground")}
			if scheme == "dark" {
				opts = append(opts, telatest.Dark())
			}
			app := telatest.Mount(t, h.Div(h.Class("w-[202px] p-4"), c.tela), opts...)
			app.Click(telatest.ByRole("spinbutton", c.name))
			app.Hover(telatest.ByRole("button", "Increase "+c.name))
			app.Golden("numberinput_focus_" + c.name + "_" + scheme)
		}
	}
}

// The buttons are larger for a finger, and not for a narrow window: that has the
// larger text (ADR-414).
func TestNumberInputPointerGolden(t *testing.T) {
	t.Parallel()
	root := func() tela.Node {
		kids := []tela.Child{h.Class("flex w-80 flex-col gap-4 p-4")}
		for _, i := range []int{0, 4, 8} {
			kids = append(kids, numberInputSheet().cells[i].tela)
		}
		return h.Div(kids...)
	}
	for _, w := range []struct {
		name  string
		width float32
	}{{"narrow", 320}, {"wide", 800}} {
		app := telatest.MountFunc(t, root, telatest.Theme(kit.Theme()), telatest.Size(w.width, 172), telatest.RootClass("bg-background text-foreground"))
		size := func(name string) (r [2]float32) {
			b := app.Bounds(telatest.ByRole("button", "Increase "+name))
			return [2]float32{b.Width, b.Height}
		}
		sides, end := size("sides"), size("end")
		if sides[0] != 36 || end != [2]float32{24, 24} {
			t.Errorf("%s, a mouse: buttons of %v and %v, want 36 and 24 px wide", w.name, sides, end)
		}
		app.Golden("numberinput_" + w.name + "_fine")
		app.ExpectAccessible()
		app.SetCoarsePointer(true)
		sides, end = size("sides"), size("end")
		if sides[0] != 44 || end != [2]float32{32, 32} {
			t.Errorf("%s, a finger: buttons of %v and %v, want 44 and 32 px wide", w.name, sides, end)
		}
		app.Golden("numberinput_" + w.name + "_coarse")
		app.ExpectAccessible()
	}
}

// mountNumber mounts n, named Amount, over a button to leave it for.
func mountNumber[T int | int8 | uint | int64 | uint64 | float32 | float64](t *testing.T, n kit.NumberInput[T], opts ...telatest.Option) *telatest.App {
	t.Helper()
	if n.AriaLabel == "" {
		n.AriaLabel = "Amount"
	}
	return telatest.Mount(t, h.Div(h.Class("flex flex-col gap-4 p-6"), n, kit.Button{Text: "Away"}),
		append([]telatest.Option{telatest.Theme(kit.Theme()), telatest.Size(800, 200)}, opts...)...)
}

var (
	amount   = telatest.ByRole("spinbutton", "Amount")
	increase = telatest.ByRole("button", "Increase Amount")
	decrease = telatest.ByRole("button", "Decrease Amount")
	away     = telatest.ByRole("button", "Away")
)

// The keys go from what shows, by the multiples of Step.
func TestNumberInputSteps(t *testing.T) {
	t.Parallel()
	type in = kit.NumberInput[float64]
	for _, c := range []struct {
		name string
		n    in
		keys string
		want string
	}{
		{"one", in{}, "ArrowUp ArrowUp ArrowDown", "1"},
		{"no limit", in{}, "ArrowDown", "-1"},
		{"to the multiple above", in{DefaultValue: 3, Step: 5}, "ArrowUp", "5"},
		{"to the multiple below", in{DefaultValue: 3, Step: 5}, "ArrowDown", "0"},
		{"from Min", in{DefaultValue: 3, Min: new(1.0), Step: 5}, "ArrowUp", "6"},
		{"negative multiples", in{DefaultValue: -3, Step: 5}, "ArrowDown", "-5"},
		{"stops at the last that fits", in{DefaultValue: 5, Max: new(9.0), Min: new(0.0), Step: 5}, "ArrowUp ArrowUp", "5"},
		{"decimals", in{DefaultValue: 0.1, Min: new(0.1), Step: 0.2}, "ArrowUp", "0.3"},
		{"many decimals", in{Step: 0.1}, strings.Repeat("ArrowUp ", 13), "1.3"},
		{"the decimals of Step", in{Step: 0.5}, "ArrowUp ArrowUp", "1.0"},
		{"a page", in{DefaultValue: 3, Step: 5}, "PageUp", "50"},
		{"a page up to the limit", in{Max: new(7.0)}, "PageUp", "7"},
		{"a page down to the limit", in{DefaultValue: 5, Min: new(0.0)}, "PageDown", "0"},
		{"Home and End", in{Min: new(2.0), Max: new(9.0), Step: 5}, "End", "9"},
		{"Home", in{DefaultValue: 8, Min: new(2.0)}, "Home", "2"},
		{"no Home without Min", in{DefaultValue: 8}, "Home", "8"},
		{"grouped", in{DefaultValue: 999}, "ArrowUp", "1,000"},
		{"with a modifier", in{}, "Shift+ArrowUp Control+ArrowUp", "0"},
		{"read-only", in{ReadOnly: true, Max: new(9.0)}, "ArrowUp PageUp End", "0"},
		{"large", in{DefaultValue: 1e21}, "ArrowUp", "1,000,000,000,000,000,000,000"},
		{"not a number", in{DefaultValue: math.NaN(), Min: new(3.0)}, "ArrowUp", "3"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			app := mountNumber(t, c.n)
			app.Focus(amount)
			for _, k := range strings.Fields(c.keys) {
				app.Press(k)
			}
			app.ExpectValue(amount, c.want)
		})
	}
}

// The ends of the type are limits.
func TestNumberInputTypeBounds(t *testing.T) {
	t.Parallel()
	checkBounds(t, int8(math.MinInt8), int8(math.MaxInt8), "-128", "127")
	checkBounds(t, uint(0), uint(math.MaxUint), "0", "18,446,744,073,709,551,615")
	checkBounds(t, uint64(0), uint64(math.MaxUint64), "0", "18,446,744,073,709,551,615")
	checkBounds(t, int64(math.MinInt64), int64(math.MaxInt64), "-9,223,372,036,854,775,808", "9,223,372,036,854,775,807")
	checkBounds(t, float32(-math.MaxFloat32), float32(math.MaxFloat32), "-340,282,350,000,000,000,000,000,000,000,000,000,000", "340,282,350,000,000,000,000,000,000,000,000,000,000")
}

func checkBounds[T int8 | uint | int64 | uint64 | float32](t *testing.T, lo, hi T, loText, hiText string) {
	t.Helper()
	var got T
	for _, c := range []struct {
		start  T
		key    string
		button telatest.Locator
		text   string
	}{{hi, "ArrowUp", increase, hiText}, {hi, "PageUp", increase, hiText}, {lo, "ArrowDown", decrease, loText}, {lo, "PageDown", decrease, loText}} {
		got = c.start
		app := mountNumber(t, kit.NumberInput[T]{DefaultValue: c.start, OnValueChange: func(v T) { got = v }})
		app.Focus(amount)
		app.Press(c.key)
		app.ExpectValue(amount, c.text)
		app.Expect(c.button, telatest.Disabled(true))
		if got != c.start {
			t.Errorf("%s from %v gives %v", c.key, c.start, got)
		}
	}
	// One more digit than the last number has.
	app := mountNumber(t, kit.NumberInput[T]{DefaultValue: lo, OnValueChange: func(v T) { got = v }})
	app.Fill(amount, strings.Repeat("9", len(hiText)+1))
	app.Click(away)
	app.ExpectValue(amount, hiText)
	if got != hi {
		t.Errorf("a longer number gives %v, want %v", got, hi)
	}
}

// An int64 beyond the integers of a float64 has all its digits.
func TestNumberInputLargeIntegers(t *testing.T) {
	t.Parallel()
	var got int64
	app := mountNumber(t, kit.NumberInput[int64]{DefaultValue: 1<<53 + 1, OnValueChange: func(v int64) { got = v }})
	app.ExpectValue(amount, "9,007,199,254,740,993")
	app.Focus(amount)
	app.Press("ArrowUp")
	app.Press("ArrowUp")
	app.ExpectValue(amount, "9,007,199,254,740,995")
	if got != 1<<53+3 {
		t.Errorf("got %d", got)
	}
	app.Fill(amount, "9007199254740997")
	if got != 1<<53+5 {
		t.Errorf("typed: got %d", got)
	}
}

// The value follows each key that makes a number within the limits; the text is
// the user's until they leave it.
func TestNumberInputTyping(t *testing.T) {
	t.Parallel()
	type in = kit.NumberInput[float64]
	for _, c := range []struct {
		name       string
		n          in
		text       string // typed over what there is
		shown      string // while typing
		changes    []float64
		last       string // when done
		lastChange float64
	}{
		{"a number", in{}, "12.50", "12.50", []float64{1, 12, 12.5}, "12.5", 12.5},
		{"groups", in{}, "1234", "1234", []float64{1, 12, 123, 1234}, "1,234", 1234},
		{"its own groups", in{}, "1,234", "1,234", []float64{1, 1.2, 1.23, 1234}, "1,234", 1234},
		{"above", in{Max: new(50.0)}, "120", "120", []float64{1, 12}, "50", 50},
		{"below", in{DefaultValue: 40, Min: new(10.0)}, "5", "5", nil, "10", 10},
		{"through one that is below", in{DefaultValue: 40, Min: new(10.0)}, "25", "25", []float64{25}, "25", 25},
		{"only a minus", in{DefaultValue: 7}, "-", "-", nil, "7", 7},
		{"no minus", in{DefaultValue: 7, Min: new(0.0)}, "-5", "5", []float64{5}, "5", 5},
		{"negative", in{}, "-5", "-5", []float64{-5}, "-5", -5},
		{"minus zero", in{DefaultValue: 7}, "-0", "-0", []float64{0}, "0", 0},
		{"unfinished", in{}, "1.", "1.", []float64{1}, "1", 1},
		{"no whole part", in{}, ".5", ".5", []float64{0.5}, "0.5", 0.5},
		{"letters", in{}, "1e5 kg", "15", []float64{1, 15}, "15", 15},
		{"two decimal separators", in{}, "1.2.3", "1.23", []float64{1, 1.2, 1.23}, "1.23", 1.23},
		{"a minus inside", in{}, "1-2", "12", []float64{1, 12}, "12", 12},
		{"not a multiple of Step", in{Step: 0.5}, "0.3", "0.3", []float64{0.3}, "0.3", 0.3},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			var got []float64
			c.n.OnValueChange = func(v float64) { got = append(got, v) }
			app := mountNumber(t, c.n)
			app.Focus(amount)
			app.Press("ControlOrMeta+a")
			app.Type(c.text)
			app.ExpectValue(amount, c.shown)
			if !slices.Equal(got, c.changes) {
				t.Errorf("typing gives %v, want %v", got, c.changes)
			}
			app.Click(away)
			app.ExpectValue(amount, c.last)
			if n := len(got); n > 0 && got[n-1] != c.lastChange {
				t.Errorf("left with %v, want %v", got[n-1], c.lastChange)
			}
		})
	}
}

func TestNumberInputEmptyGoesBack(t *testing.T) {
	t.Parallel()
	app := mountNumber(t, kit.NumberInput[int]{DefaultValue: 42})
	app.Fill(amount, "")
	app.ExpectValue(amount, "")
	app.Expect(amount, telatest.HasValue("42"))
	app.Press("ArrowUp") // from the value, which it still has
	app.ExpectValue(amount, "43")
	app.Fill(amount, "")
	app.Click(away)
	app.ExpectValue(amount, "43")
}

// With BindOptional an empty text is nil, at once and after the field is left.
func TestNumberInputOptional(t *testing.T) {
	t.Parallel()
	type guest struct{ Age *int }
	first := new(7)
	var v *tela.Value[guest]
	var told []int
	app := telatest.MountFunc(t, func() tela.Node {
		v = tela.UseValue(guest{})
		return h.Div(
			kit.NumberInput[int]{BindOptional: v.Field(func(g *guest) **int { return &g.Age }), Min: new(3), Max: new(120),
				Placeholder: "Age", AriaLabel: "Amount", OnValueChange: func(n int) { told = append(told, n) }},
			kit.Button{Text: "Away"})
	}, telatest.Theme(kit.Theme()))
	expect := func(text string, want *int) {
		t.Helper()
		app.ExpectValue(amount, text)
		if got := v.Latest().Age; (got == nil) != (want == nil) || got != nil && *got != *want {
			t.Errorf("with %q the value is %v, want %v", text, got, want)
		}
	}
	expect("", nil)
	app.Expect(amount, telatest.HasValue(""))
	app.Focus(amount)
	app.Press("ArrowUp") // from nothing to Min
	expect("3", new(3))
	app.Fill(amount, "")
	expect("", nil)
	app.Click(away)
	expect("", nil)
	app.Click(decrease)
	expect("3", new(3))
	app.Fill(amount, "-") // Min lets no sign in
	app.Click(away)
	expect("3", new(3))
	v.Set(guest{Age: first})
	app.Advance(0)
	expect("7", new(7))
	app.Focus(amount)
	app.Press("ArrowUp")
	expect("8", new(8))
	if *first != 7 {
		t.Errorf("the pointer of the app was written through: %d", *first)
	}
	app.Fill(amount, "1")
	app.Click(away)
	expect("3", new(3))
	v.Set(guest{})
	app.Advance(0)
	expect("", nil)
	if want := []int{3, 3, 8, 3}; !slices.Equal(told, want) {
		t.Errorf("OnValueChange was called with %v, want %v", told, want)
	}
}

func TestNumberInputOptionalWithoutMin(t *testing.T) {
	t.Parallel()
	for _, key := range []string{"ArrowUp", "ArrowDown", "PageUp"} {
		app := telatest.MountFunc(t, func() tela.Node {
			return h.Div(kit.NumberInput[float64]{BindOptional: tela.UseValue[*float64](nil), AriaLabel: "Amount"}, kit.Button{Text: "Away"})
		}, telatest.Theme(kit.Theme()))
		app.Focus(amount)
		app.Press(key)
		app.ExpectValue(amount, "0")
		app.Fill(amount, "-")
		app.Click(away)
		app.ExpectValue(amount, "0")
	}
}

func TestNumberInputOptionalAndBind(t *testing.T) {
	t.Parallel()
	defer func() {
		if r := fmt.Sprint(recover()); !strings.Contains(r, "BindOptional and a value of its own") {
			t.Errorf("panicked with %s", r)
		}
	}()
	telatest.MountFunc(t, func() tela.Node {
		return kit.NumberInput[int]{BindOptional: tela.UseValue[*int](nil), Bind: tela.UseValue(1)}
	})
}

// A step goes on from the text, also from one that is out of the limits.
func TestNumberInputStepsFromTheText(t *testing.T) {
	t.Parallel()
	app := mountNumber(t, kit.NumberInput[int]{Max: new(99)})
	app.Fill(amount, "12")
	app.Press("ArrowUp")
	app.ExpectValue(amount, "13")
	app.Fill(amount, "150")
	app.Press("ArrowUp")
	app.ExpectValue(amount, "99")
	app.Fill(amount, "150")
	app.Click(decrease)
	app.ExpectValue(amount, "99")
}

func TestNumberInputPaste(t *testing.T) {
	t.Parallel()
	app := mountNumber(t, kit.NumberInput[int]{DefaultValue: 7})
	paste := func(s string) {
		var d tela.DataTransfer
		d.SetText(s)
		app.SetClipboard(&d)
		app.Focus(amount)
		app.Press("ControlOrMeta+a")
		app.Press("ControlOrMeta+v")
	}
	paste("12 apples")
	app.ExpectValue(amount, "7")
	paste("1.5") // an integer
	app.ExpectValue(amount, "7")
	paste(" 1,234\n")
	app.Click(away)
	app.ExpectValue(amount, "1,234")
}

// Enter settles the text before the form is sent.
func TestNumberInputEnterSubmits(t *testing.T) {
	t.Parallel()
	v, sent := 1, 0
	app := telatest.Mount(t, h.Form(h.OnSubmit(func() { sent = v }),
		kit.NumberInput[int]{AriaLabel: "Amount", Max: new(50), Value: &v, OnValueChange: func(n int) { v = n }}), telatest.Theme(kit.Theme()))
	app.Fill(amount, "80")
	app.Press("Enter")
	app.ExpectValue(amount, "50")
	if sent != 50 {
		t.Errorf("the form was sent with %d, want 50", sent)
	}
}

// What the value is wins over the text; what the text made does not touch it.
func TestNumberInputBind(t *testing.T) {
	t.Parallel()
	var v *tela.Value[float64]
	app := telatest.MountFunc(t, func() tela.Node {
		v = tela.UseValue(2.0)
		return kit.NumberInput[float64]{AriaLabel: "Amount", Bind: v}
	}, telatest.Theme(kit.Theme()))
	app.Fill(amount, "1.50")
	app.ExpectValue(amount, "1.50")
	if v.Latest() != 1.5 {
		t.Errorf("the value is %v", v.Latest())
	}
	v.Set(1234.5)
	app.Advance(0)
	app.ExpectValue(amount, "1,234.5")
}

// A controlled field shows the value that its owner keeps.
func TestNumberInputControlled(t *testing.T) {
	t.Parallel()
	app := telatest.MountFunc(t, func() tela.Node {
		v, set := tela.UseState(4)
		return kit.NumberInput[int]{AriaLabel: "Amount", Value: &v, OnValueChange: func(n int) { set.Set(n / 2 * 2) }}
	}, telatest.Theme(kit.Theme()))
	app.Focus(amount)
	app.Press("ArrowUp") // refused
	app.ExpectValue(amount, "4")
	app.Fill(amount, "7")
	app.ExpectValue(amount, "6")
}

// A button that is held steps at once, after 400 ms and then every 60 ms (at the
// frame that follows), until its limit, its release or the pointer leaving it.
func TestNumberInputHold(t *testing.T) {
	t.Parallel()
	var got []int
	app := mountNumber(t, kit.NumberInput[int]{Max: new(9), OnValueChange: func(v int) { got = append(got, v) }},
		telatest.NoSettle()) // a wait for the transitions is time too
	b := app.Bounds(increase)
	over := func() { app.MouseMove(b.X+b.Width/2, b.Y+b.Height/2) }
	// next returns how long the next change takes.
	next := func() (ms int) {
		for n := len(got); len(got) == n && ms < 1000; ms += 5 {
			app.Advance(5 * time.Millisecond)
		}
		return ms
	}
	over()
	app.MouseDown()
	if !slices.Equal(got, []int{1}) {
		t.Fatalf("a press gives %v", got)
	}
	app.Expect(amount, telatest.Focused(true))
	if ms := next(); ms < 340 || ms > 430 { // the press took a few frames
		t.Errorf("it repeats after %d ms", ms)
	}
	for range 2 {
		if ms := next(); ms < 55 || ms > 85 {
			t.Errorf("it goes on after %d ms", ms)
		}
	}
	app.MouseMove(5, 150) // leaves it
	app.Advance(time.Second)
	app.MouseUp()
	if len(got) != 4 {
		t.Errorf("it goes on without the pointer: %v", got)
	}
	over()
	app.MouseDown()
	app.MouseUp()
	app.Advance(time.Second)
	if len(got) != 5 {
		t.Errorf("a click gives %v", got)
	}
	app.MouseDown()
	app.Advance(2 * time.Second)
	app.ExpectValue(amount, "9")
	app.Expect(increase, telatest.Disabled(true))
	app.MouseUp()
	if !slices.Equal(got, []int{1, 2, 3, 4, 5, 6, 7, 8, 9}) {
		t.Errorf("changes %v", got)
	}
}

// A finger may be scrolling: a tap steps when it ends, also on the part of the
// target that is outside the button.
func TestNumberInputTouch(t *testing.T) {
	t.Parallel()
	app := mountNumber(t, kit.NumberInput[int]{}, telatest.NoSettle())
	b := app.Bounds(increase)
	f := app.Finger()
	f.Down(b.X+b.Width/2, b.Y-9) // out of the button's target too, on its label
	f.Up()
	app.ExpectValue(amount, "0")
	f.Down(b.X+b.Width/2, b.Y-4)
	f.Move(b.X+b.Width/2+1, b.Y-5)
	app.ExpectValue(amount, "0")
	f.Up()
	app.ExpectValue(amount, "1")
	app.Expect(amount, telatest.Focused(false)) // which would bring the keyboard up
	f.Down(b.X+b.Width/2, b.Y+5)
	app.Advance(610 * time.Millisecond)
	app.Advance(60 * time.Millisecond)
	f.Up()
	app.ExpectValue(amount, "3")
}

func TestNumberInputWheel(t *testing.T) {
	t.Parallel()
	app := mountNumber(t, kit.NumberInput[int]{DefaultValue: 5})
	app.Focus(amount)
	app.Scroll(amount, 0, 100)
	app.ExpectValue(amount, "5")
}

// A field in a form: its error waits until the user leaves it.
func TestNumberInputInForm(t *testing.T) {
	t.Parallel()
	type order struct{ Qty int }
	app := telatest.MountFunc(t, func() tela.Node {
		f := kit.UseForm(order{Qty: 1}, func(o *order, e *checks.Errors) {
			if o.Qty%2 == 1 {
				e.Add(&o.Qty, "Pairs only.")
			}
		})
		qty := f.Field(func(o *order) *int { return &o.Qty })
		return h.Form(f.OnSubmit(func(order) {}),
			kit.Field{Label: "Quantity", Error: qty.Error(), Children: kit.NumberInput[int]{Bind: qty, Min: new(1)}},
			kit.Button{Text: "Away", Type: "button"})
	}, telatest.Theme(kit.Theme()))
	q := telatest.ByRole("spinbutton", "Quantity")
	app.Fill(q, "7")
	app.ExpectCount(telatest.ByRole("alert", ""), 0)
	app.Click(away)
	app.ExpectText("Pairs only.")
	app.Expect(q, telatest.Invalid(true))
	app.Click(telatest.ByRole("button", "Increase Quantity"))
	app.ExpectValue(q, "8")
	app.ExpectCount(telatest.ByRole("alert", ""), 0)
}

// The rules of a form see nil, and what is wrong shows at the field.
func TestNumberInputOptionalInForm(t *testing.T) {
	t.Parallel()
	type guest struct{ Age *int }
	app := telatest.MountFunc(t, func() tela.Node {
		f := kit.UseForm(guest{}, func(g *guest, e *checks.Errors) {
			if g.Age == nil {
				e.Add(&g.Age, "Say your age.")
			}
		})
		age := f.Field(func(g *guest) **int { return &g.Age })
		return h.Form(f.OnSubmit(func(guest) {}),
			kit.Field{Label: "Age", Error: age.Error(), Children: kit.NumberInput[int]{BindOptional: age, Min: new(0)}},
			kit.Button{Text: "Send", Type: "submit"})
	}, telatest.Theme(kit.Theme()))
	age := telatest.ByRole("spinbutton", "Age")
	app.Click(telatest.ByRole("button", "Send"))
	app.ExpectText("Say your age.")
	app.Expect(age, telatest.Focused(true))
	app.Fill(age, "0")
	app.ExpectCount(telatest.ByRole("alert", ""), 0)
	app.Fill(age, "")
	app.ExpectText("Say your age.")
}

func TestNumberInputSemantics(t *testing.T) {
	t.Parallel()
	app := mountNumber(t, kit.NumberInput[int]{DefaultValue: 1250, Min: new(0), Max: new(2000)})
	app.Expect(amount, telatest.HasValue("1,250"))
	app.ExpectAccessible()
	snap := app.AriaSnapshot()
	for _, want := range []string{`spinbutton "Amount"`, `button "Increase Amount"`, `button "Decrease Amount"`} {
		if !strings.Contains(snap, want) {
			t.Errorf("no %s in\n%s", want, snap)
		}
	}
	app.Press("Tab")
	app.Expect(amount, telatest.Focused(true))
	app.Press("Tab") // the buttons are not in the tab order
	app.Expect(away, telatest.Focused(true))
}

// Right to left, the buttons are at the left and the keys do the same.
func TestNumberInputRTL(t *testing.T) {
	t.Parallel()
	app := telatest.Mount(t, h.Div(h.Dir("rtl"), h.Class("w-60"), kit.NumberInput[int]{AriaLabel: "Amount", Buttons: kit.NumberSides}),
		telatest.Theme(kit.Theme()), telatest.Size(800, 100))
	if up, down := app.Bounds(increase), app.Bounds(decrease); up.X > down.X {
		t.Errorf("Increase is at %v and Decrease at %v, want them mirrored", up.X, down.X)
	}
	app.Focus(amount)
	app.Press("ArrowUp")
	app.ExpectValue(amount, "1")
}

// The text follows the language, with its digits and separators.
func TestNumberInputLanguage(t *testing.T) {
	t.Parallel()
	var lang *tela.Value[string]
	app := telatest.MountFunc(t, func() tela.Node {
		lang = tela.UseValue("en")
		return i18n.Provider(lang.Get(), kit.NumberInput[float64]{AriaLabel: "Amount", DefaultValue: 1234567.5})
	}, telatest.Theme(kit.Theme()))
	for _, c := range [][2]string{{"en", "1,234,567.5"}, {"de", "1.234.567,5"}, {"fr", "1\u202f234\u202f567,5"}, {"hi", "12,34,567.5"}, {"ar-EG", "١٬٢٣٤٬٥٦٧٫٥"}} {
		lang.Set(c[0])
		app.Advance(0)
		app.ExpectValue(amount, c[1])
	}
	lang.Set("de")
	app.Advance(0)
	app.Focus(amount)
	app.Press("ControlOrMeta+a")
	app.Type("2.500,75")
	app.Expect(amount, telatest.HasValue("2.500,75"))
	app.Press("ArrowUp")
	app.ExpectValue(amount, "2.501")
}

// A value of the app that is under Min keeps its minus while the user corrects it.
func TestNumberInputUnderMin(t *testing.T) {
	t.Parallel()
	app := telatest.MountFunc(t, func() tela.Node {
		v := tela.UseValue(-52)
		return h.Div(kit.NumberInput[int]{AriaLabel: "Amount", Bind: v, Min: new(0)}, kit.Button{Text: "Away"}, h.Text(fmt.Sprint("is ", v.Get())))
	}, telatest.Theme(kit.Theme()), telatest.PlatformKeys("linux")) // End moves the caret
	app.Focus(amount)
	app.Press("End")
	app.Press("Backspace")
	app.ExpectValue(amount, "-5")
	app.Press("Backspace")
	app.Press("Backspace")
	app.Type("-7")
	app.ExpectValue(amount, "7")
	app.ExpectText("is 7")
}

// The other separator makes no decimals in an integer, and no other number.
func TestNumberInputIntegerWithDecimals(t *testing.T) {
	t.Parallel()
	var got []int
	app := telatest.Mount(t, h.Div(i18n.Provider("es", kit.NumberInput[int]{AriaLabel: "Amount",
		OnValueChange: func(v int) { got = append(got, v) }}), kit.Button{Text: "Away"}), telatest.Theme(kit.Theme()))
	app.Focus(amount)
	app.Press("ControlOrMeta+a")
	app.Type("1.5")
	app.ExpectValue(amount, "1.5")
	app.Press("Enter")
	app.ExpectValue(amount, "1")
	app.Press("ControlOrMeta+a")
	app.Type("1.500")
	app.Press("Enter")
	app.ExpectValue(amount, "1500")
	if !slices.Equal(got, []int{1, 1500}) {
		t.Errorf("changes %v, want 1 and 1500", got)
	}
}

// The point of a keypad makes decimals in a language that writes them with a comma,
// and the groups of the field stay groups when it is edited.
func TestNumberInputKeypadPoint(t *testing.T) {
	t.Parallel()
	var got float64
	app := telatest.Mount(t, h.Div(i18n.Provider("es", kit.NumberInput[float64]{AriaLabel: "Amount", DefaultValue: 12500, Step: 0.01,
		OnValueChange: func(v float64) { got = v }}), kit.Button{Text: "Away"}), telatest.Theme(kit.Theme()),
		telatest.PlatformKeys("linux")) // End moves the caret
	app.ExpectValue(amount, "12.500,00")
	app.Focus(amount)
	for _, c := range []struct {
		text, shown string
		want        float64
	}{{"1.5", "1,50", 1.5}, {"1234.50", "1234,50", 1234.5}, {"12.345", "12.345,00", 12345}, {"-0.5", "-0,50", -0.5}} {
		app.Press("ControlOrMeta+a")
		app.Type(c.text)
		app.Press("Enter")
		app.ExpectValue(amount, c.shown)
		if got != c.want {
			t.Errorf("%s is %v, want %v", c.text, got, c.want)
		}
	}
	app.Press("ControlOrMeta+a")
	app.Type("12345")
	app.Press("Enter")
	app.Press("End")
	for range 4 {
		app.Press("Backspace")
	}
	app.ExpectValue(amount, "12.34")
	if got != 1234 {
		t.Errorf("12.345,00 without its last four characters is %v, want 1234", got)
	}
}

// Right to left, the sign of a language that is not is before the number.
func TestNumberInputSignRTL(t *testing.T) {
	t.Parallel()
	app := telatest.Mount(t, h.Div(h.Dir("rtl"), kit.NumberInput[int]{AriaLabel: "Amount", DefaultValue: -5}), telatest.Theme(kit.Theme()))
	app.ExpectValue(amount, "\u200e-5")
	app.Focus(amount)
	app.Press("ArrowUp")
	app.ExpectValue(amount, "\u200e-4")
}

// A form resets what the field keeps itself, and not what the app does.
func TestNumberInputReset(t *testing.T) {
	t.Parallel()
	app := telatest.MountFunc(t, func() tela.Node {
		v := tela.UseValue(1)
		return h.Form(kit.NumberInput[int]{AriaLabel: "Amount", DefaultValue: 3}, kit.NumberInput[int]{AriaLabel: "Bound", Bind: v},
			kit.Button{Text: "Reset", Type: "reset"})
	}, telatest.Theme(kit.Theme()))
	bound := telatest.ByRole("spinbutton", "Bound")
	app.Fill(amount, "7")
	app.Fill(bound, "8")
	app.Click(telatest.ByRole("button", "Reset"))
	app.ExpectValue(amount, "3")
	app.ExpectValue(bound, "8")
	app.Fill(amount, "-")
	app.Click(telatest.ByRole("button", "Reset"))
	app.ExpectValue(amount, "3")
}

// The Props are the input's, with a Ref of the app too.
func TestNumberInputProps(t *testing.T) {
	t.Parallel()
	var ref tela.ElementRef
	app := telatest.MountFunc(t, func() tela.Node {
		ref = tela.UseElementRef()
		return kit.NumberInput[int]{AriaLabel: "Amount", DefaultValue: 3, Props: tela.MergeProps(h.Ref(ref), h.TestID("qty"))}
	}, telatest.Theme(kit.Theme()))
	app.Click(increase)
	app.ExpectValue(telatest.ByTestID("qty"), "4")
	if ref.Value() != "4" {
		t.Errorf("the Ref reads %q", ref.Value())
	}
}

func TestNumberInputWrongStep(t *testing.T) {
	t.Parallel()
	defer func() {
		if r := recover(); !strings.Contains(fmt.Sprint(r), "kit: NumberInput.Step is -1") {
			t.Errorf("panic %v", r)
		}
	}()
	telatest.Mount(t, kit.NumberInput[int]{Step: -1})
}
