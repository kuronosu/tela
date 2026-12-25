package kit_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/kit"
	"github.com/kuronosu/tela/telatest"
)

// The three states of the box. shadcn/ui's Checkbox has no look for the
// third, so the sheet has no markup to compare with Chromium.
func TestCheckboxIndeterminateGolden(t *testing.T) {
	t.Parallel()
	labelled := func(name, text string, c kit.Checkbox) cell {
		return cell{name: name, width: 260, tela: kit.Field{Orientation: kit.Horizontal, Label: text, Children: c}}
	}
	s := &sheet{name: "checkbox_indeterminate", slot: 280, cells: []cell{
		labelled("unchecked", "Unchecked", kit.Checkbox{}),
		labelled("checked", "Checked", kit.Checkbox{DefaultChecked: true}),
		labelled("indeterminate", "Indeterminate", kit.Checkbox{Indeterminate: true}),
		labelled("disabled", "Indeterminate, disabled", kit.Checkbox{Indeterminate: true, Disabled: true}),
		labelled("invalid", "Indeterminate, invalid", kit.Checkbox{Indeterminate: true, Invalid: true}),
	}}
	s.golden(t)
}

// selectAll is a "select all" box over two items, controlled by the caller.
type selectAll struct{ asked *[]bool }

func (c selectAll) Build() tela.Node {
	a, setA := tela.UseState(true)
	b, setB := tela.UseState(false)
	all := a && b
	return h.Div(
		kit.Checkbox{AriaLabel: "All", Checked: &all, Indeterminate: a != b, OnCheckedChange: func(v bool) {
			*c.asked = append(*c.asked, v)
			setA.Set(v)
			setB.Set(v)
		}},
		kit.Checkbox{AriaLabel: "A", Checked: &a, OnCheckedChange: setA.Set},
		kit.Checkbox{AriaLabel: "B", Checked: &b, OnCheckedChange: setB.Set},
	)
}

func TestCheckboxSelectAll(t *testing.T) {
	t.Parallel()
	var asked []bool
	app := telatest.Mount(t, selectAll{&asked})
	want := func(line string) {
		t.Helper()
		if snap := app.AriaSnapshot(); !strings.Contains(snap+"\n", line+"\n") {
			t.Errorf("snapshot lacks %q:\n%s", line, snap)
		}
	}
	want(`- checkbox "All" [checked=mixed]`)
	app.Click(checkbox("All"))
	app.Expect(checkbox("All"), telatest.Checked(true))
	app.Expect(checkbox("B"), telatest.Checked(true))
	app.Click(checkbox("B"))
	want(`- checkbox "All" [checked=mixed]`)
	app.Focus(checkbox("All"))
	app.Press("Space")
	app.Expect(checkbox("All"), telatest.Checked(true))
	app.Press("Space")
	app.Expect(checkbox("All"), telatest.Checked(false))
	if fmt.Sprint(asked) != "[true true false]" {
		t.Errorf("OnCheckedChange got %v, want [true true false]", asked)
	}
}

// Indeterminate wins over Checked: the box has the dash, not the check, and
// Icon replaces only the check.
func TestCheckboxIndeterminateMark(t *testing.T) {
	t.Parallel()
	app := telatest.MountFunc(t, func() tela.Node {
		on := true
		return kit.Checkbox{AriaLabel: "x", Checked: &on, Indeterminate: true, Icon: iconX,
			IndicatorClass: "opacity-90", OnCheckedChange: func(bool) {}}
	})
	if n := app.Count(telatest.ByClass("opacity-90")); n != 1 {
		t.Errorf("%d indicators, want 1", n)
	}
	if snap := app.AriaSnapshot(); snap != `- checkbox "x" [checked=mixed]` {
		t.Errorf("snapshot %q", snap)
	}
}
