package main

import (
	"cmp"
	"fmt"
	"strings"
	"time"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/aria"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/semantics"
	"github.com/kuronosu/tela/kit"
)

// themed is said on the theme's colors, with room under each thing.
func themed(content func(say func(string)) tela.Node) tela.Node {
	return Div(Class("h-full overflow-y-auto bg-background text-foreground"), said(content))
}

// lacks reports whether no element is what spec names.
func (t *T) lacks(spec string) bool { return len(t.find(spec)) == 0 }

// appears and goes wait for an element.
func (t *T) appears(spec string) {
	t.wait(spec+" appears", func() bool { return !t.lacks(spec) })
	t.frame()
}

func (t *T) goes(spec string) {
	t.wait(spec+" goes", func() bool { return t.lacks(spec) })
	t.frame()
}

// holdsFocus reports whether the focus is in an element.
func (t *T) holdsFocus(spec string) (yes bool) {
	t.el(spec).Walk(func(n *semantics.Node) bool {
		yes = yes || n.Has(semantics.StateFocused)
		return true
	})
	return yes
}

// isChecked compares the checked state of an element.
func (t *T) isChecked(spec string, want bool) {
	equal(t, spec+" checked", t.el(spec).Checked == semantics.ToggleTrue, want)
}

// outside taps the corner of the window, out of what is open.
func (t *T) outside() {
	t.finger(1, platform.Point{X: 6, Y: 30}).up()
	t.frame()
}

// open taps a trigger and waits for what it opens.
func (t *T) open(trigger, what string) {
	t.tap(trigger)
	t.appears(what)
}

type invoice struct {
	id     string
	amount int
}

// kitChecks use the components of package kit as a person does.
var kitChecks = []check{
	{name: "a button: click, disabled, loading", run: func(t *T) {
		t.show(themed(func(say func(string)) tela.Node {
			return Fragment(
				kit.Button{Text: "Save", OnClick: func() { say("saved") }},
				kit.Button{Text: "Delete", Disabled: true, OnClick: func() { say("deleted") }},
				kit.Button{Text: "Send", Loading: true, OnClick: func() { say("sent") }})
		}))
		t.tap("button Save")
		t.expect("#said", "saved")
		for _, name := range []string{"button Delete", "button Send"} {
			b := t.box(name)
			t.finger(1, platform.Point{X: b.X + b.W/2, Y: b.Y + b.H/2}).up()
			t.frame()
		}
		t.expect("#said", "saved")
		if !t.el("button Delete").Has(semantics.StateDisabled) {
			t.errorf("Delete is not disabled")
		}
		if !t.el("button Send").Has(semantics.StateBusy) {
			t.errorf("Send is not busy")
		}
	}},
	{name: "a checkbox, its label and a switch", run: func(t *T) {
		t.show(themed(func(say func(string)) tela.Node {
			return Fragment(
				kit.Field{Orientation: kit.Horizontal, Label: "Accept the terms", Children: kit.Checkbox{}},
				kit.Field{Orientation: kit.Horizontal, Label: "Airplane mode", Children: kit.Switch{
					OnCheckedChange: func(on bool) { say(fmt.Sprint("plane ", on)) }}})
		}))
		const box, sw = "checkbox Accept the terms", "switch Airplane mode"
		t.isChecked(box, false)
		t.tap(box)
		t.isChecked(box, true)
		at := t.box(box) // the label is the text beside the box
		t.finger(1, platform.Point{X: at.X + at.W + 40, Y: at.Y + at.H/2}).up()
		t.frame()
		t.isChecked(box, false)
		t.tap(sw)
		t.isChecked(sw, true)
		t.expect("#said", "plane true")
	}},
	{name: "toggles and a toggle group", run: func(t *T) {
		t.show(themed(func(say func(string)) tela.Node {
			return Fragment(
				kit.Toggle{AriaLabel: "Bold", Text: "B"},
				kit.ToggleGroup[string]{AriaLabel: "View", DisallowEmptySelection: true, OnValueChange: say,
					Items: []kit.ToggleGroupItem[string]{{Value: "list", Label: "List"}, {Value: "grid", Label: "Grid"}}})
		}))
		t.tap("button Bold")
		equal(t, "Bold pressed", t.el("button Bold").Pressed, semantics.ToggleTrue)
		t.tap("button Bold")
		equal(t, "Bold pressed again", t.el("button Bold").Pressed, semantics.ToggleFalse)
		t.tap("radio Grid")
		t.isChecked("radio Grid", true)
		t.tap("radio List")
		t.isChecked("radio Grid", false)
		t.expect("#said", "list")
	}},
	{name: "a radio group, by finger and arrows", run: func(t *T) {
		t.show(themed(func(say func(string)) tela.Node {
			return kit.RadioGroup[string]{AriaLabel: "Plan", DefaultValue: new("free"), OnValueChange: say,
				Items: []kit.RadioItem[string]{{Value: "free", Label: "Free"}, {Value: "pro", Label: "Pro"}}}
		}))
		t.isChecked("radio Free", true)
		t.tap("radio Pro")
		t.isChecked("radio Pro", true)
		t.isChecked("radio Free", false)
		t.press("ArrowUp")
		t.isChecked("radio Free", true)
		t.expect("#said", "free")
	}},
	{name: "tabs, by finger and arrows", run: func(t *T) {
		t.show(themed(func(say func(string)) tela.Node {
			return kit.Tabs[string]{AriaLabel: "Settings", DefaultValue: new("a"), Tabs: []kit.Tab[string]{
				{Value: "a", Label: "Account", Content: Div(Text("Your account"))},
				{Value: "p", Label: "Password", Content: Div(Text("Your password"))}}}
		}))
		t.expect("tabpanel Account", "Your account")
		t.tap("tab Password")
		t.expect("tabpanel Password", "Your password")
		equal(t, "selected", t.el("tab Password").Selected, semantics.ToggleTrue)
		t.press("ArrowLeft")
		t.expect("tabpanel Account", "Your account")
	}},
	{name: "a slider: drag and arrows", run: func(t *T) {
		t.show(themed(func(say func(string)) tela.Node {
			return kit.Slider{AriaLabel: "Volume", DefaultValue: new(20.0), Class: "w-[300px] py-3",
				OnValueCommit: func(v []float64) { say(fmt.Sprint("kept ", v[0] > 60)) }}
		}))
		now := func() float64 { return t.el("slider Volume").Range.Now }
		at := t.at("slider Volume")
		f := t.finger(1, at)
		f.move(platform.Point{X: at.X + 150, Y: at.Y}, 8)
		f.up()
		t.frame()
		v := now()
		if v < 60 || v > 80 {
			t.errorf("150 of 300 pixels from 20 give %v, want about 70", v)
		}
		t.expect("#said", "kept true")
		t.press("ArrowRight")
		equal(t, "after an arrow", now(), v+1)
	}},
	{name: "progress follows its value", run: func(t *T) {
		t.show(themed(func(say func(string)) tela.Node {
			return tela.C(func() tela.Node {
				v, set := tela.UseState(20.0)
				return Fragment(kit.Progress{Value: v, AriaLabel: "Upload", Class: "w-[300px]"},
					kit.Button{Text: "More", OnClick: func() { set.Set(75) }})
			})
		}))
		equal(t, "at first", t.el("progressbar Upload").Range.Now, 20)
		t.tap("button More")
		equal(t, "after More", t.el("progressbar Upload").Range.Now, 75)
	}},
	{name: "a select picks an option", run: func(t *T) {
		t.show(themed(func(say func(string)) tela.Node {
			return kit.Field{Label: "Fruit", Children: kit.Select[string]{Class: "w-48", Placeholder: "Choose", OnValueChange: say,
				Items: []kit.SelectItem[string]{{Value: "apple", Label: "Apple"}, {Value: "banana", Label: "Banana"}}}}
		}))
		t.open("button Choose Fruit", "listbox")
		t.tap("option Banana")
		t.goes("listbox")
		t.expect("#said", "banana")
		if !t.holdsFocus("button Banana Fruit") {
			t.errorf("the focus did not go back to the select")
		}
	}},
	{name: "a combobox filters as you type", run: func(t *T) {
		t.show(themed(func(say func(string)) tela.Node {
			return tela.C(func() tela.Node {
				cb := aria.UseCombobox(aria.ComboboxOptions[string]{Items: []string{"Apple", "Banana", "Blueberry"}, AriaLabel: "Fruit",
					OnSelectionChange: func(s aria.Selection[string]) { say(fmt.Sprint(s)) }})
				return Fragment(Input(cb.InputProps, Class("w-48 border rounded-md px-3 py-2")),
					Portal(If(cb.Open, Div(cb.PopoverProps, Class("rounded-md border bg-popover p-1"),
						Div(cb.ListBox.Props, Range(len(cb.Keys), func(i int) tela.Node {
							k := cb.Keys[i]
							return Div(cb.ListBox.ItemProps(k), Key(k), Class("w-44 px-2 py-2"), Text(k))
						}))))))
			})
		}))
		t.tap("combobox Fruit")
		t.typeText("blu")
		t.appears("option Blueberry")
		equal(t, "options left", len(t.find("option")), 1)
		t.tap("option Blueberry")
		t.goes("listbox")
		equal(t, "the field", t.el("combobox Fruit").field, "Blueberry")
	}},
	{name: "a dialog keeps the focus", run: func(t *T) {
		t.show(themed(func(say func(string)) tela.Node {
			return kit.Dialog{Trigger: kit.Button{Text: "Edit"}, Title: "Edit profile", Description: "Change your name.",
				OnOpenChange: func(open bool) { say(fmt.Sprint("open ", open)) },
				Children:     kit.Input{AriaLabel: "Name"},
				Footer:       kit.Button{Text: "Done"}}
		}))
		const dialog = "dialog Edit profile"
		t.open("button Edit", dialog)
		for range 3 {
			if !t.holdsFocus(dialog) {
				t.fatalf("the focus is out of the dialog")
			}
			t.press("Tab")
		}
		t.press("Escape")
		t.goes(dialog)
		if !t.holdsFocus("button Edit") {
			t.errorf("after Escape the focus did not go back to the trigger")
		}
		t.open("button Edit", dialog)
		t.outside()
		t.goes(dialog)
		t.open("button Edit", dialog)
		t.tap("button Close")
		t.goes(dialog)
		t.expect("#said", "open false")
	}},
	{name: "an alert dialog waits for an answer", run: func(t *T) {
		t.show(themed(func(say func(string)) tela.Node {
			return kit.AlertDialog{Trigger: kit.Button{Text: "Remove"}, Title: "Remove it?", Description: "This cannot be undone.",
				Action: "Yes, remove", OnAction: func() { say("removed") }, OnCancel: func() { say("kept") }}
		}))
		const dialog = "alertdialog Remove it?"
		t.open("button Remove", dialog)
		t.outside()
		if t.lacks(dialog) {
			t.fatalf("a press outside closed it")
		}
		t.tap("button Cancel")
		t.goes(dialog)
		t.expect("#said", "kept")
		t.open("button Remove", dialog)
		t.tap("button Yes, remove")
		t.goes(dialog)
		t.expect("#said", "removed")
	}},
	{name: "a popover closes outside", run: func(t *T) {
		t.show(themed(func(say func(string)) tela.Node {
			return kit.Popover{Trigger: kit.Button{Text: "Size"}, AriaLabel: "Dimensions",
				Children: kit.Input{AriaLabel: "Width", DefaultValue: "100"}}
		}))
		const pop = "dialog Dimensions"
		t.open("button Size", pop)
		equal(t, "expanded", t.el("button Size").Expanded, semantics.ToggleTrue)
		t.outside()
		t.goes(pop)
		t.open("button Size", pop)
		t.press("Escape")
		t.goes(pop)
	}},
	{name: "a menu with a checkbox and a submenu", run: func(t *T) {
		t.show(themed(func(say func(string)) tela.Node {
			return kit.DropdownMenu[string]{Trigger: kit.Button{Text: "Actions"}, OnSelect: say, Items: []kit.MenuItem[string]{
				{Kind: kit.MenuCheckbox, Key: "bar", Label: "Status bar", OnCheckedChange: func(on bool) { say(fmt.Sprint("bar ", on)) }},
				{Kind: kit.MenuSeparator},
				{Kind: kit.MenuSub, Key: "share", Label: "Share", Items: []kit.MenuItem[string]{{Key: "mail", Label: "E-mail"}}},
			}}
		}))
		t.open("button Actions", "menu")
		t.tap("menuitemcheckbox Status bar")
		t.goes("menu")
		t.expect("#said", "bar true")
		t.open("button Actions", "menu")
		t.isChecked("menuitemcheckbox Status bar", true)
		t.tap("menuitem Share")
		t.appears("menuitem E-mail")
		t.tap("menuitem E-mail")
		t.goes("menu")
		t.expect("#said", "mail")
	}},
	{name: "a context menu by a long press", run: func(t *T) {
		t.show(themed(func(say func(string)) tela.Node {
			return kit.ContextMenu[string]{AriaLabel: "Actions", OnSelect: say, Items: []kit.MenuItem[string]{{Key: "reload", Label: "Reload"}},
				Children: Div(TestID("area"), Class("w-60 h-32 border border-dashed rounded-md"), Text("Hold here"))}
		}))
		f := t.finger(1, t.at("#area"))
		t.appears("menu Actions")
		f.up()
		t.frame()
		t.tap("menuitem Reload")
		t.goes("menu")
		t.expect("#said", "reload")
	}},
	{name: "a menubar", run: func(t *T) {
		t.show(themed(func(say func(string)) tela.Node {
			return kit.Menubar[string]{AriaLabel: "App", OnSelect: func(_, item string) { say(item) }, Menus: []kit.MenubarMenu[string]{
				{Key: "file", Label: "File", Items: []kit.MenuItem[string]{{Key: "new", Label: "New"}}},
				{Key: "edit", Label: "Edit", Items: []kit.MenuItem[string]{{Key: "undo", Label: "Undo"}}}}}
		}))
		t.open("menuitem File", "menuitem New")
		t.press("ArrowRight")
		t.appears("menuitem Undo")
		t.press("Escape")
		t.goes("menu")
		t.open("menuitem File", "menuitem New")
		t.tap("menuitem New")
		t.goes("menu")
		t.expect("#said", "new")
	}},
	{name: "a tooltip under the mouse", run: func(t *T) {
		t.show(themed(func(say func(string)) tela.Node {
			return Div(Class("pt-16 ps-10"), kit.Tooltip{Trigger: kit.Button{Text: "Add"}, Text: "Add to the library"})
		}))
		t.mouse(platform.PointerMove, platform.ButtonNone, 0, t.at("button Add"))
		t.appears("tooltip")
		t.expect("tooltip", "Add to the library")
		away := platform.Point{X: 6, Y: 500}
		t.mouse(platform.PointerMove, platform.ButtonNone, 0, away)
		t.goes("tooltip")
		t.mouse(platform.PointerLeave, platform.ButtonNone, 0, away)
	}},
	{name: "toasts: action, error and time", run: func(t *T) {
		t.show(kit.Toaster{Position: kit.ToastTopCenter, Children: themed(func(say func(string)) tela.Node {
			return tela.C(func() tela.Node {
				toast := kit.UseToast()
				return Div(Class("pt-40 flex gap-2"),
					kit.Button{Text: "Save", OnClick: func() {
						toast.Success("Saved", kit.ToastAction("Undo", func() { say("undone") }))
					}},
					kit.Button{Text: "Fail", OnClick: func() { toast.Error("No network", kit.ToastDuration(800*time.Millisecond)) }})
			})
		})})
		t.tap("button Save")
		t.appears("status")
		if s := t.text("status"); !strings.Contains(s, "Saved") {
			t.errorf("the toast says %q", s)
		}
		t.tap("button Undo")
		t.expect("#said", "undone")
		t.goes("status")
		t.poke("button Fail")
		t.appears("alert")
		t.goes("alert")
	}},
	{name: "a calendar: a day and a month", run: func(t *T) {
		t.show(themed(func(say func(string)) tela.Node {
			return kit.Calendar{Locale: "en-US", Today: aria.Date{Year: 2026, Month: 3, Day: 10},
				OnValueChange: func(d aria.Date) { say(fmt.Sprintf("%d-%d", d.Month, d.Day)) }}
		}))
		t.tap("gridcell Tuesday, March 17, 2026")
		t.expect("#said", "3-17")
		equal(t, "selected", t.el("gridcell Tuesday, March 17, 2026").Selected, semantics.ToggleTrue)
		t.tap("button Next")
		t.tap("gridcell Wednesday, April 1, 2026")
		t.expect("#said", "4-1")
	}},
	{name: "a date picker closes on a day", run: func(t *T) {
		t.show(themed(func(say func(string)) tela.Node {
			return kit.DatePicker{Locale: "en-US", AriaLabel: "Delivery", Today: aria.Date{Year: 2026, Month: 3, Day: 10},
				OnValueChange: func(d aria.Date) { say(fmt.Sprintf("%d-%d", d.Month, d.Day)) }}
		}))
		t.open("button", "grid")
		t.tap("gridcell Friday, March 20, 2026")
		t.goes("grid")
		t.expect("#said", "3-20")
	}},
	{name: "a range calendar takes two days", run: func(t *T) {
		t.show(themed(func(say func(string)) tela.Node {
			return kit.RangeCalendar{Locale: "en-US", Today: aria.Date{Year: 2026, Month: 3, Day: 10},
				OnValueChange: func(r aria.DateRange) { say(fmt.Sprintf("%d to %d", r.Start.Day, r.End.Day)) }}
		}))
		t.tap("gridcell Thursday, March 12, 2026")
		t.tap("gridcell Monday, March 16, 2026")
		t.expect("#said", "12 to 16")
	}},
	{name: "a table sorts by a header", run: func(t *T) {
		t.show(themed(func(say func(string)) tela.Node {
			return kit.Table[invoice]{AriaLabel: "Invoices", RowKey: func(i invoice) any { return i.id },
				Rows: []invoice{{"B", 20}, {"A", 30}, {"C", 10}},
				Columns: []kit.Column[invoice]{
					{Header: "Invoice", Cell: func(i invoice) tela.Node { return Text(i.id) }},
					{Header: "Amount", Cell: func(i invoice) tela.Node { return Textf("%d", i.amount) },
						Sort: func(a, b invoice) int { return cmp.Compare(a.amount, b.amount) }}}}
		}))
		ids := func() (s string) {
			t.el("table Invoices").Walk(func(n *semantics.Node) bool {
				if len(n.Text) == 1 && n.Text >= "A" && n.Text <= "C" {
					s += n.Text
				}
				return true
			})
			return s
		}
		equal(t, "as given", ids(), "BAC")
		t.tap("button Amount")
		equal(t, "ascending", ids(), "CBA")
		equal(t, "aria-sort", t.el("columnheader Amount").Sort, "ascending")
		t.tap("button Amount")
		equal(t, "descending", ids(), "ABC")
	}},
	{name: "a table of 10,000 rows", run: func(t *T) {
		rows := make([]int, 10_000)
		for i := range rows {
			rows[i] = i
		}
		t.show(themed(func(say func(string)) tela.Node {
			return kit.Table[int]{AriaLabel: "Big", Rows: rows, RowKey: func(i int) any { return i }, RowHeight: 37, Class: "h-[300px]",
				Columns: []kit.Column[int]{{Header: "Row", Width: "1fr", Cell: func(i int) tela.Node { return Textf("row %d", i) }}}}
		}))
		if n := len(t.find("row")); n < 6 || n > 40 {
			t.errorf("%d rows are built, want those in view", n)
		}
		first, b := t.box("cell row 0"), t.box("table Big")
		at := platform.Point{X: b.X + 100, Y: b.Y + 250}
		f := t.finger(1, at)
		f.move(platform.Point{X: at.X, Y: at.Y - 200}, 6)
		f.move(f.at, 8) // it rests, so the table does not go on by itself
		f.up()
		t.frame()
		if !t.lacks("cell row 0") && t.box("cell row 0").Y > first.Y-100 {
			t.errorf("a finger did not scroll the table")
		}
	}},
	{name: "a field with an error, and a number", run: func(t *T) {
		t.show(themed(func(say func(string)) tela.Node {
			return tela.C(func() tela.Node {
				n, set := tela.UseState(2)
				return Fragment(
					kit.Field{Label: "Name", Error: "Write your name.", Children: kit.Input{}},
					kit.Field{Label: "Quantity", Children: kit.NumberInput[int]{Value: &n, OnValueChange: set.Set, Min: new(0), Max: new(3)}},
					kit.Field{Label: "Notes", Children: kit.Textarea{}},
					Div(TestID("n"), Textf("%d", n)))
			})
		}))
		if !t.el("textbox Name").Has(semantics.StateInvalid) {
			t.errorf("the field with an error is not invalid")
		}
		t.tap("button Increase Quantity")
		t.expect("#n", "3")
		t.tap("textbox Notes")
		t.typeText("two\nlines")
		equal(t, "the notes", t.el("textbox Notes").field, "two\nlines")
		t.press("Shift+Tab")
		t.press("ArrowDown")
		t.expect("#n", "2")
	}},
	{name: "a color picker", run: func(t *T) {
		t.show(themed(func(say func(string)) tela.Node {
			return kit.ColorPicker{DefaultValue: new(tela.Hex("#ff0000")), Swatches: []tela.Color{tela.Hex("#00ff00")},
				OnValueCommit: func(c tela.Color) { say(c.String()) }}
		}))
		hue := t.at("slider Hue")
		f := t.finger(1, hue)
		f.move(platform.Point{X: hue.X + 90, Y: hue.Y}, 5)
		f.up()
		t.frame()
		if s := t.text("#said"); s == "" || s == "#ff0000" {
			t.errorf("after a drag of the hue the color is %q", s)
		}
	}},
	{name: "a color input opens its picker", run: func(t *T) {
		t.show(themed(func(say func(string)) tela.Node {
			return kit.ColorInput{AriaLabel: "Tint", DefaultValue: new(tela.Hex("#ff0000")), Swatches: []tela.Color{tela.Hex("#00ff00")},
				OnValueChange: func(c tela.Color) { say(c.String()) }}
		}))
		t.open("button Tint, #ff0000", "dialog Tint")
		t.tap("button #00ff00")
		t.expect("#said", "#00ff00")
		t.press("Escape")
		t.goes("dialog Tint")
		t.el("button Tint, #00ff00")
	}},
	{name: "a date range picker", run: func(t *T) {
		t.show(themed(func(say func(string)) tela.Node {
			return kit.DateRangePicker{Locale: "en-US", AriaLabel: "Stay", Today: aria.Date{Year: 2026, Month: 3, Day: 10},
				OnValueChange: func(r aria.DateRange) { say(fmt.Sprintf("%d to %d", r.Start.Day, r.End.Day)) }}
		}))
		t.open("button", "dialog Stay")
		t.tap("gridcell Thursday, March 12, 2026")
		t.tap("gridcell Monday, March 16, 2026")
		t.expect("#said", "12 to 16")
		t.goes("dialog Stay")
	}},
	{name: "Markdown: headings, links, tasks", run: func(t *T) {
		t.show(themed(func(say func(string)) tela.Node {
			return kit.Markdown{Source: "# Title\n\n[the manual](https://telaui.dev)\n\n- [ ] milk",
				OnLink: say, OnToggleTask: func(i int, on bool) { say(fmt.Sprint("task ", i, " ", on)) }}
		}))
		equal(t, "the heading's level", t.el("heading Title").Level, 1)
		t.tap("link the manual")
		t.expect("#said", "https://telaui.dev")
		t.tap("checkbox")
		t.expect("#said", "task 0 true")
	}},
	{name: "a title bar and a file input", run: func(t *T) {
		t.show(themed(func(say func(string)) tela.Node {
			// Their buttons are not pressed: they would close the window or
			// open a dialog of the system.
			return Fragment(kit.TitleBar{Title: "Notes"}, kit.FileInput{AriaLabel: "Photo"})
		}))
		t.el("button Minimize")
		t.el("button Close")
		if len(t.find("button")) < 4 {
			t.errorf("the title bar and the file input have %d buttons", len(t.find("button")))
		}
	}},
	{name: "a style of its own", run: func(t *T) {
		style := kit.DefaultStyle()
		style.Button.Variants["red"] = "bg-[#ff0000] text-white"
		t.show(kit.StyleProvider{Style: &style, Children: Div(Class("p-4"),
			kit.Button{Variant: "red", Class: "w-40", Props: TestID("red")})})
		t.painted("#red", 0.1, 0.5, rgb(0xff0000))
	}},
	{name: "alert, card, badge and avatar", run: func(t *T) {
		t.show(themed(func(say func(string)) tela.Node {
			return Fragment(
				kit.Alert{Title: "Payment failed", Description: "Your card was declined."},
				kit.Card{Title: "Billing", TitleLevel: 2, Children: kit.Badge{Text: "Paid"}, Footer: kit.Separator{Semantic: true}},
				kit.AvatarGroup{AriaLabel: "Team", Max: 1, Avatars: []kit.Avatar{{Name: "Ada Lovelace"}, {Name: "Mei Tanaka"}}},
				kit.Skeleton{Class: "h-4 w-40"})
		}))
		if s := t.text("alert"); !strings.Contains(s, "Payment failed") {
			t.errorf("the alert says %q", s)
		}
		equal(t, "the card's heading", t.el("heading Billing").Level, 2)
		t.el("separator")
		if s := t.text("group Team"); !strings.Contains(s, "AL") || !strings.Contains(s, "+1") {
			t.errorf("the avatars say %q", s)
		}
	}},
}
