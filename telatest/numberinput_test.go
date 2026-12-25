package telatest

import (
	"testing"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/i18n"
	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/semantics"
	"github.com/kuronosu/tela/kit"
)

// What reaches a kit.NumberInput from outside the keyboard and the pointer.

// An assistive technology sets its number, which is not a text in the language
// of the field, and steps it.
func TestNumberInputFromAssistiveTechnology(t *testing.T) {
	var got float64
	a := Mount(t, i18n.Provider("de", kit.NumberInput[float64]{AriaLabel: "Preis", Min: new(0.0), Max: new(5000.0), Step: 0.5,
		OnValueChange: func(v float64) { got = v }}))
	node := func() *semantics.Node { return nodeOf(t, a.tree.Semantics(), "spinbutton", "Preis") }
	if n := node(); !n.Can(semantics.ActionSetNumber) || !n.Can(semantics.ActionIncrement) || n.Range.Max != 5000 {
		t.Fatalf("the field: %+v", n)
	}
	for _, c := range []struct {
		do   func() error
		want float64
		text string
	}{
		{func() error { return a.tree.SetNumberNode(node().ID, 1234.5) }, 1234.5, "1.234,5"},
		{func() error { return a.tree.IncrementNode(node().ID) }, 1235, "1.235,0"},
		{func() error { return a.tree.DecrementNode(node().ID) }, 1234.5, "1.234,5"},
		{func() error { return a.tree.SetNumberNode(node().ID, 9000) }, 5000, "5.000,0"},
	} {
		if err := c.do(); err != nil {
			t.Fatal(err)
		}
		a.settle()
		a.ExpectValue(ByRole("spinbutton", "Preis"), c.text)
		if got != c.want || node().Value != c.text || node().Range.Now != c.want {
			t.Errorf("got %v, read as %q (%v); want %v, %q", got, node().Value, node().Range.Now, c.want, c.text)
		}
	}
}

// A composition cannot be refused key by key: what it leaves is taken if it is a
// number, and goes otherwise.
func TestNumberInputComposition(t *testing.T) {
	var got []int
	a := Mount(t, h.Div(kit.NumberInput[int]{AriaLabel: "Qty", DefaultValue: 7, OnValueChange: func(v int) { got = append(got, v) }}))
	qty := ByRole("spinbutton", "Qty")
	ime := func(e platform.IMEEvent) {
		a.win.Inject(e)
		a.settle()
	}
	a.Focus(qty)
	a.Press("End")
	ime(platform.IMEEvent{Preedit: "かん", CursorStart: 6, CursorEnd: 6})
	a.ExpectValue(qty, "7かん")
	ime(platform.IMEEvent{Commit: "漢"})
	a.ExpectValue(qty, "7")
	ime(platform.IMEEvent{Preedit: "1", CursorStart: 1, CursorEnd: 1})
	ime(platform.IMEEvent{Commit: "12"})
	a.ExpectValue(qty, "712")
	ime(platform.IMEEvent{Commit: "x"}) // without a composition, as a key
	a.ExpectValue(qty, "712")
	if len(got) != 1 || got[0] != 712 {
		t.Errorf("changes %v, want [712]", got)
	}
}

// A drop is refused as a paste is.
func TestNumberInputDrop(t *testing.T) {
	a := Mount(t, h.Div(h.Class("flex flex-col gap-4 p-4"),
		h.Div(h.TestID("src"), h.Draggable(true), h.Class("h-10 w-40"), h.OnDragStart(func(e tela.DragEvent) { e.DataTransfer.SetText("pears") })),
		kit.NumberInput[int]{AriaLabel: "Qty", DefaultValue: 7}))
	a.DragTo(ByTestID("src"), ByRole("spinbutton", "Qty"))
	a.ExpectValue(ByRole("spinbutton", "Qty"), "7")
}
