package aria_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/aria"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/telatest"
)

// What a layout brings under a resting mouse is hovered (core's rehover),
// but nothing opens or moves the focus until the mouse moves.

// A menu that opens with the keys under the mouse keeps the item of the keys.
func TestMenuOpensWithKeysUnderARestingMouse(t *testing.T) {
	var ev events
	app := telatest.MountFunc(t, menuApp(aria.MenuOptions[string]{}, &ev), telatest.Size(400, 300))
	app.Focus(telatest.ByRole("button", "Actions"))
	app.Press("ArrowDown")
	b := app.Bounds(menuitem("Archive"))
	app.Press("Escape")
	app.MouseMove(b.X+b.Width/2, b.Y+b.Height/2)
	app.Press("ArrowDown")
	app.ExpectFocused(menuitem("Edit"))
	app.Press("ArrowDown")
	app.Press("ArrowUp")
	app.ExpectFocused(menuitem("Edit"))
	app.ExpectIdle()
	app.MouseMove(b.X+b.Width/2+1, b.Y+b.Height/2)
	app.ExpectFocused(menuitem("Archive"))
}

// A tooltip that opens over its trigger takes the hover, stays, and stays
// closed after Escape until the mouse moves.
func TestTooltipOverItsTrigger(t *testing.T) {
	app := telatest.MountFunc(t, func() tela.Node {
		tip := aria.UseTooltipTrigger(aria.TooltipTriggerOptions{})
		return Div(Button(tip.TriggerProps, Class("block h-8 w-24"), Text("Save")),
			Portal(If(tip.Open, Div(tip.TooltipProps, TestID("tip"), Class("fixed left-0 top-0 h-8 w-24"), Text("Saves")))))
	}, telatest.Size(200, 100), telatest.NoSettle())
	app.MouseMove(20, 10)
	app.Advance(1600 * time.Millisecond)
	for range 5 {
		if !tipOpen(app, "tip") {
			t.Fatal("the tooltip is not open")
		}
		app.Advance(time.Second)
	}
	app.ExpectIdle()
	app.Press("Escape")
	app.Advance(3 * time.Second)
	if tipOpen(app, "tip") {
		t.Error("the tooltip opened again under a resting mouse")
	}
	app.ExpectIdle()
	app.MouseMove(21, 10)
	app.Advance(1600 * time.Millisecond)
	if !tipOpen(app, "tip") {
		t.Error("the tooltip did not open after a move")
	}
}

// The keys that change the month while a range is chosen keep its end.
func TestRangeCalendarKeysUnderARestingMouse(t *testing.T) {
	app := telatest.MountFunc(t, rangePage(aria.RangeCalendarOptions{}), telatest.Size(400, 360))
	app.Click(cell(d(2026, time.October, 14)))
	expectKeys(t, app, "PageDown", d(2026, time.November, 14))
	snap := app.AriaSnapshot()
	for day := 1; day <= 30; day++ {
		if got := strings.Contains(snap, fmt.Sprintf("gridcell %q [selected]", enDate(d(2026, time.November, day)))); got != (day <= 14) {
			t.Errorf("November %d is in the range: %v, want it to end at the 14th", day, got)
		}
	}
}

// The trigger of a menu bar that comes under the mouse does not take the
// open menu.
func TestMenuBarUnderARestingMouse(t *testing.T) {
	var ev events
	var push func(bool)
	page := barPage(aria.MenuBarOptions[string]{}, &ev)
	app := telatest.MountFunc(t, func() tela.Node {
		down, set := tela.UseState(false)
		push = set.Set
		return Div(If(down, Div(Class("h-[60px]"))), tela.C(page))
	}, telatest.Size(400, 300))
	app.Focus(trigger("File"))
	app.Press("ArrowDown")
	b := app.Bounds(trigger("View"))
	app.MouseMove(b.X+b.Width/2, b.Y+b.Height/2+60)
	push(true)
	app.Advance(500 * time.Millisecond)
	app.ExpectFocused(menuitem("New"))
}
