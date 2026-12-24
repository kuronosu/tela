package kit_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/aria"
	"github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/kit"
	"github.com/kuronosu/tela/telatest"
)

// boundData is a struct that a form edits, one field per kind of control.
type boundData struct {
	Name, Bio  string
	Agree, Dim bool
	Pinned     bool
	Volume     float64
	Plan, Tab  string
	Theme      string
	Align      string
	Day        aria.Date
	Span       aria.DateRange
	Tint       tela.Color
}

func boundItems() []kit.SelectItem[string] {
	return []kit.SelectItem[string]{{Value: "free", Label: "Free"}, {Value: "pro", Label: "Pro"}}
}

// Every control shows its Bind, stores what the user does in it, and
// follows a change from elsewhere; the component that holds the value does
// not build again.
func TestBind(t *testing.T) {
	t.Parallel()
	var v *tela.Value[boundData]
	heard, builds := "", 0
	app := telatest.MountFunc(t, func() tela.Node {
		builds++
		v = tela.UseValue(boundData{Name: "Ada", Volume: 10, Plan: "free", Tab: "one", Theme: "light", Align: "start",
			Day: aria.Date{Year: 2026, Month: 12, Day: 3}, Tint: tela.Hex("#ff0000")})
		field := func(at func(*boundData) *string) tela.Binding[string] { return v.Field(at) }
		return h.Div(
			kit.Input{AriaLabel: "Name", Bind: field(func(d *boundData) *string { return &d.Name }), OnValueChange: func(s string) { heard = s }},
			kit.Textarea{AriaLabel: "Bio", Bind: field(func(d *boundData) *string { return &d.Bio })},
			kit.Checkbox{AriaLabel: "Agree", Bind: v.Field(func(d *boundData) *bool { return &d.Agree })},
			kit.Switch{AriaLabel: "Dim", Bind: v.Field(func(d *boundData) *bool { return &d.Dim })},
			kit.Toggle{Text: "Pinned", Bind: v.Field(func(d *boundData) *bool { return &d.Pinned })},
			kit.Slider{AriaLabel: "Volume", Bind: v.Field(func(d *boundData) *float64 { return &d.Volume })},
			kit.Select[string]{AriaLabel: "Plan", Items: boundItems(), Bind: field(func(d *boundData) *string { return &d.Plan })},
			kit.RadioGroup[string]{AriaLabel: "Theme", Items: []kit.RadioItem[string]{{Value: "light", Label: "Light"}, {Value: "dark", Label: "Dark"}},
				Bind: field(func(d *boundData) *string { return &d.Theme })},
			kit.ToggleGroup[string]{AriaLabel: "Align", Items: []kit.ToggleGroupItem[string]{{Value: "start", Label: "Start"}, {Value: "end", Label: "End"}},
				Bind: field(func(d *boundData) *string { return &d.Align })},
			kit.Tabs[string]{AriaLabel: "Tabs", Tabs: []kit.Tab[string]{{Value: "one", Label: "One"}, {Value: "two", Label: "Two"}},
				Bind: field(func(d *boundData) *string { return &d.Tab })},
			kit.Calendar{Bind: v.Field(func(d *boundData) *aria.Date { return &d.Day })},
			kit.DatePicker{Bind: v.Field(func(d *boundData) *aria.Date { return &d.Day })},
			kit.ColorInput{AriaLabel: "Tint", Bind: v.Field(func(d *boundData) *tela.Color { return &d.Tint })},
		)
	}, telatest.Theme(kit.Theme()), telatest.Size(900, 1400))

	name := telatest.ByRole("textbox", "Name")
	app.Expect(name, telatest.HasValue("Ada"))
	app.Click(name)
	app.Press("End")
	app.Type("!")
	app.Click(telatest.ByRole("textbox", "Bio"))
	app.Type("hi")
	app.Click(telatest.ByRole("checkbox", "Agree"))
	app.Click(telatest.ByRole("switch", "Dim"))
	app.Click(telatest.ByRole("button", "Pinned"))
	app.Click(telatest.ByRole("radio", "Dark"))
	app.Click(telatest.ByRole("radio", "End"))
	app.Click(telatest.ByRole("tab", "Two"))
	app.Focus(telatest.ByRole("slider", "Volume"))
	app.Press("ArrowRight")
	got := v.Get()
	want := got
	want.Name, want.Bio, want.Agree, want.Dim, want.Pinned = "Ada!", "hi", true, true, true
	want.Theme, want.Align, want.Tab, want.Volume = "dark", "end", "two", 11
	if got != want {
		t.Errorf("value\n%+v, want\n%+v", got, want)
	}
	if heard != "Ada!" {
		t.Errorf("OnValueChange beside a Bind heard %q", heard)
	}

	v.Update(func(d boundData) boundData {
		d.Name, d.Agree, d.Theme, d.Plan, d.Day = "Bo", false, "light", "pro", aria.Date{Year: 2026, Month: 12, Day: 9}
		return d
	})
	app.Advance(0)
	app.Expect(name, telatest.HasValue("Bo"))
	app.Expect(telatest.ByRole("checkbox", "Agree"), telatest.Checked(false))
	app.Expect(telatest.ByRole("radio", "Light"), telatest.Checked(true))
	app.ExpectText("Pro")
	app.ExpectText("December 9, 2026")
	if builds != 1 {
		t.Errorf("the component that holds the value built %d times, want 1", builds)
	}
}

// A Bind is a whole Value too, and a control bound to one is skipped when
// the component above it builds: the pointer is the same.
func TestBindWholeValue(t *testing.T) {
	t.Parallel()
	var on *tela.Value[bool]
	app := telatest.MountFunc(t, func() tela.Node {
		on = tela.UseValue(true)
		return kit.Field{Label: "Dark", Children: kit.Switch{Bind: on}}
	}, telatest.Theme(kit.Theme()))
	sw := telatest.ByRole("switch", "Dark")
	app.Expect(sw, telatest.Checked(true))
	app.Click(sw)
	if on.Get() {
		t.Error("the Value did not change")
	}
}

// A text field bound to a whole Value builds nothing at a key, and its
// OnValueChange still runs.
func TestBindTextBuildsNothing(t *testing.T) {
	t.Parallel()
	var v *tela.Value[string]
	heard := ""
	app := telatest.MountFunc(t, func() tela.Node {
		v = tela.UseValue("a")
		return kit.Input{AriaLabel: "Name", Bind: v, OnValueChange: func(s string) { heard = s }}
	}, telatest.Theme(kit.Theme()))
	app.Focus(telatest.ByRole("textbox", "Name"))
	app.Press("End")
	before := app.Stats().Builds
	app.Type("b")
	if n := app.Stats().Builds - before; n != 0 {
		t.Errorf("a key built %d components, want 0", n)
	}
	if v.Get() != "ab" || heard != "ab" {
		t.Errorf("value %q, heard %q", v.Get(), heard)
	}
	v.Set("c")
	app.Advance(0)
	app.Expect(telatest.ByRole("textbox", "Name"), telatest.HasValue("c"))
}

func TestBindAndValuePanics(t *testing.T) {
	t.Parallel()
	defer func() {
		if s := fmt.Sprint(recover()); !strings.Contains(s, "kit: Input has a Bind and a value of its own") {
			t.Errorf("panic %q", s)
		}
	}()
	telatest.MountFunc(t, func() tela.Node {
		s := "x"
		return kit.Input{Bind: tela.UseValue(""), Value: &s}
	})
}

// A controlled value whose change nobody stores warns when the user changes
// it, naming the component, and only then.
func TestFrozenValueWarns(t *testing.T) {
	t.Parallel()
	on, text, plan := true, "x", "free"
	for name, c := range map[string]struct {
		control tela.Component
		loc     telatest.Locator
		want    string
	}{
		"switch":   {kit.Switch{AriaLabel: "c", Checked: &on}, telatest.ByRole("switch", "c"), "OnCheckedChange"},
		"toggle":   {kit.Toggle{AriaLabel: "c", Pressed: &on}, telatest.ByRole("button", "c"), "OnPressedChange"},
		"input":    {kit.Input{AriaLabel: "c", Value: &text}, telatest.ByRole("textbox", "c"), "OnValueChange"},
		"radio":    {kit.RadioGroup[string]{Value: &plan, Items: []kit.RadioItem[string]{{Value: "free", Label: "f"}, {Value: "pro", Label: "c"}}}, telatest.ByRole("radio", "c"), "OnValueChange"},
		"readonly": {kit.Input{AriaLabel: "c", Value: &text, ReadOnly: true}, telatest.ByRole("textbox", "c"), ""},
		"handled":  {kit.Switch{AriaLabel: "c", Checked: &on, OnCheckedChange: func(bool) {}}, telatest.ByRole("switch", "c"), ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var logs []string
			app := telatest.MountFunc(logTB{t, &logs}, func() tela.Node { return h.Div(c.control) }, telatest.Theme(kit.Theme()))
			if len(logs) != 0 {
				t.Errorf("before a change: %q", logs)
			}
			app.Focus(c.loc)
			for range 2 {
				switch name {
				case "input", "readonly":
					app.Type("y")
				default:
					app.Press("Space")
				}
			}
			app.Advance(0)
			switch {
			case c.want == "" && len(logs) != 0:
				t.Errorf("logs %q, want none", logs)
			case c.want != "" && (len(logs) != 1 || !strings.Contains(logs[0], c.want) || !strings.Contains(logs[0], "of kit.") || !strings.Contains(logs[0], "in kit_test.TestFrozenValueWarns")):
				t.Errorf("logs %q, want one that names %s", logs, c.want)
			}
		})
	}
}

// opener is one of the components that open and close: with a binding when b
// is not nil, uncontrolled when it is.
type opener struct {
	name string
	make func(b tela.Binding[bool], heard func(bool)) tela.Component
	// open is what the user does to open it, and shown what is there only
	// while it is open.
	open  func(*telatest.App)
	shown telatest.Locator
}

func openers() []opener {
	click := func(l telatest.Locator) func(*telatest.App) { return func(app *telatest.App) { app.Click(l) } }
	button := func(name string) kit.Button { return kit.Button{Variant: kit.Outline, Text: name} }
	menu := []kit.MenuItem[string]{{Key: "a", Label: "Alpha"}}
	trigger := telatest.ByTestID("trigger")
	return []opener{
		{"Dialog", func(b tela.Binding[bool], heard func(bool)) tela.Component {
			return kit.Dialog{BindOpen: b, OnOpenChange: heard, Trigger: button("Edit"), Title: "Profile"}
		}, click(telatest.ByRole("button", "Edit")), telatest.ByRole("dialog", "Profile")},
		{"AlertDialog", func(b tela.Binding[bool], heard func(bool)) tela.Component {
			return kit.AlertDialog{BindOpen: b, OnOpenChange: heard, Trigger: button("Delete"), Title: "Sure?"}
		}, click(telatest.ByRole("button", "Delete")), telatest.ByRole("alertdialog", "Sure?")},
		{"Popover", func(b tela.Binding[bool], heard func(bool)) tela.Component {
			return kit.Popover{BindOpen: b, OnOpenChange: heard, Trigger: button("Size"), AriaLabel: "Dimensions", Children: h.Text("10 by 20")}
		}, click(telatest.ByRole("button", "Size")), telatest.ByRole("dialog", "Dimensions")},
		{"Tooltip", func(b tela.Binding[bool], heard func(bool)) tela.Component {
			return kit.Tooltip{BindOpen: b, OnOpenChange: heard, Trigger: button("Add"), Text: "Add to library"}
		}, func(app *telatest.App) { app.Hover(telatest.ByRole("button", "Add")) }, telatest.ByRole("tooltip", "")},
		{"DropdownMenu", func(b tela.Binding[bool], heard func(bool)) tela.Component {
			return kit.DropdownMenu[string]{BindOpen: b, OnOpenChange: heard, Trigger: button("Menu"), Items: menu}
		}, click(telatest.ByRole("button", "Menu")), telatest.ByRole("menu", "")},
		{"ContextMenu", func(b tela.Binding[bool], heard func(bool)) tela.Component {
			return kit.ContextMenu[string]{BindOpen: b, OnOpenChange: heard, Items: menu, Props: h.TestID("trigger"),
				Children: h.Div(h.Class("h-20 w-60"), h.Text("Area"))}
		}, func(app *telatest.App) { app.Click(trigger, telatest.Right()) }, telatest.ByRole("menu", "")},
		{"Select", func(b tela.Binding[bool], heard func(bool)) tela.Component {
			return kit.Select[string]{BindOpen: b, OnOpenChange: heard, AriaLabel: "Plan", Items: boundItems(), Props: h.TestID("trigger")}
		}, click(trigger), telatest.ByRole("listbox", "")},
		{"DatePicker", func(b tela.Binding[bool], heard func(bool)) tela.Component {
			return kit.DatePicker{BindOpen: b, OnOpenChange: heard, AriaLabel: "Day", Props: h.TestID("trigger"), Today: aria.Date{Year: 2026, Month: 12, Day: 3}}
		}, click(trigger), telatest.ByRole("dialog", "Day")},
		{"DateRangePicker", func(b tela.Binding[bool], heard func(bool)) tela.Component {
			return kit.DateRangePicker{BindOpen: b, OnOpenChange: heard, AriaLabel: "Stay", Props: h.TestID("trigger"), Today: aria.Date{Year: 2026, Month: 12, Day: 3}}
		}, click(trigger), telatest.ByRole("dialog", "Stay")},
		{"ColorInput", func(b tela.Binding[bool], heard func(bool)) tela.Component {
			return kit.ColorInput{BindOpen: b, OnOpenChange: heard, AriaLabel: "Tint", Props: h.TestID("trigger")}
		}, click(trigger), telatest.ByRole("dialog", "Tint")},
	}
}

// What opens and closes follows its BindOpen: the user opens and closes it
// and the Value follows, the app sets the Value and it opens and closes, and
// the component that holds the Value does not build again. Opening builds what
// it builds when the component keeps the state itself.
func TestBindOpen(t *testing.T) {
	t.Parallel()
	for _, c := range openers() {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			own := telatest.MountFunc(t, func() tela.Node {
				return h.Div(h.Class("p-6"), c.make(nil, nil))
			}, telatest.Theme(kit.Theme()))
			before := own.Stats().Builds
			c.open(own)
			own.ExpectCount(c.shown, 1)
			opening := own.Stats().Builds - before

			var v *tela.Value[bool]
			var heard []bool
			page := 0
			app := telatest.MountFunc(t, func() tela.Node {
				page++
				v = tela.UseValue(false)
				return h.Div(h.Class("p-6"), c.make(v, func(on bool) { heard = append(heard, on) }))
			}, telatest.Theme(kit.Theme()))
			app.ExpectCount(c.shown, 0)
			before = app.Stats().Builds
			c.open(app)
			app.ExpectCount(c.shown, 1)
			if n := app.Stats().Builds - before; n != opening {
				t.Errorf("opening built %d components, want the %d of the uncontrolled one", n, opening)
			}
			if !v.Get() || fmt.Sprint(heard) != "[true]" {
				t.Errorf("after opening: value %v, heard %v", v.Get(), heard)
			}
			app.Press("Escape")
			app.ExpectCount(c.shown, 0)
			if v.Get() || fmt.Sprint(heard) != "[true false]" {
				t.Errorf("after Escape: value %v, heard %v", v.Get(), heard)
			}
			heard = nil

			app.MouseMove(0, 0)
			v.Set(true)
			app.Advance(0)
			app.ExpectCount(c.shown, 1)
			v.Set(false)
			app.Advance(time.Second)
			app.ExpectCount(c.shown, 0)
			if len(heard) != 0 {
				t.Errorf("OnOpenChange heard %v for changes of the app", heard)
			}
			if page != 1 {
				t.Errorf("the component that holds the value built %d times, want 1", page)
			}
		})
	}
}

// BindOpen is a field of a struct too, and a DefaultOpen beside it is not
// read.
func TestBindOpenField(t *testing.T) {
	t.Parallel()
	type panels struct{ Edit, Help bool }
	var v *tela.Value[panels]
	app := telatest.MountFunc(t, func() tela.Node {
		v = tela.UseValue(panels{})
		return kit.Dialog{BindOpen: v.Field(func(p *panels) *bool { return &p.Help }), DefaultOpen: true, Title: "Help"}
	}, telatest.Theme(kit.Theme()))
	help := telatest.ByRole("dialog", "Help")
	app.ExpectCount(help, 0)
	v.Set(panels{Edit: true, Help: true})
	app.Advance(0)
	app.ExpectCount(help, 1)
	app.Press("Escape")
	app.ExpectCount(help, 0)
	if got := v.Get(); got != (panels{Edit: true}) {
		t.Errorf("value %+v", got)
	}
}

// The menu of a Menubar that is open is its key in the Value, the zero key
// when none is.
func TestBindOpenMenubar(t *testing.T) {
	t.Parallel()
	var v *tela.Value[string]
	var heard []string
	page := 0
	app := telatest.MountFunc(t, func() tela.Node {
		page++
		v = tela.UseValue("")
		return h.Div(h.Class("p-6"), kit.Menubar[string]{AriaLabel: "App", BindOpen: v,
			OnOpenChange: func(k string, on bool) { heard = append(heard, fmt.Sprint(k, "=", on)) },
			Menus: []kit.MenubarMenu[string]{
				{Key: "file", Label: "File", Items: []kit.MenuItem[string]{{Key: "new", Label: "New"}}},
				{Key: "edit", Label: "Edit", Items: []kit.MenuItem[string]{{Key: "undo", Label: "Undo"}}},
			}})
	}, telatest.Theme(kit.Theme()))
	newItem, undo := telatest.ByRole("menuitem", "New"), telatest.ByRole("menuitem", "Undo")
	app.Click(telatest.ByRole("menuitem", "File"))
	app.ExpectCount(newItem, 1)
	if v.Get() != "file" {
		t.Errorf("value %q after opening File", v.Get())
	}
	app.Press("ArrowRight")
	app.ExpectCount(undo, 1)
	if v.Get() != "edit" {
		t.Errorf("value %q after moving to Edit", v.Get())
	}
	app.Press("Escape")
	app.ExpectCount(undo, 0)
	if v.Get() != "" {
		t.Errorf("value %q after Escape", v.Get())
	}
	if got := fmt.Sprint(heard); got != "[file=true edit=true edit=false]" {
		t.Errorf("OnOpenChange heard %v", got)
	}
	v.Set("edit")
	app.Advance(0)
	app.ExpectCount(undo, 1)
	v.Set("file")
	app.Advance(time.Second)
	app.ExpectCount(undo, 0)
	app.ExpectCount(newItem, 1)
	v.Set("")
	app.Advance(time.Second)
	app.ExpectCount(newItem, 0)
	if page != 1 {
		t.Errorf("the component that holds the value built %d times, want 1", page)
	}
}

// boundMenu is the values that the items of a menu bind.
type boundMenu struct {
	Bars, Grid, Wrap bool
	Theme            string
}

func boundMenuItems(v *tela.Value[boundMenu], heard *[]string) []kit.MenuItem[string] {
	return []kit.MenuItem[string]{
		{Kind: kit.MenuCheckbox, Key: "bars", Label: "Status bar", BindChecked: v.Field(func(m *boundMenu) *bool { return &m.Bars }),
			OnCheckedChange: func(on bool) { *heard = append(*heard, fmt.Sprint("bars=", on)) }},
		{Kind: kit.MenuGroup, Items: []kit.MenuItem[string]{
			{Kind: kit.MenuCheckbox, Key: "grid", Label: "Grid", DefaultChecked: true, BindChecked: v.Field(func(m *boundMenu) *bool { return &m.Grid })},
		}},
		{Kind: kit.MenuRadioGroup, Key: "theme", Bind: v.Field(func(m *boundMenu) *string { return &m.Theme }),
			OnValueChange: func(k string) { *heard = append(*heard, "theme="+k) },
			Items:         []kit.MenuItem[string]{{Key: "light", Label: "Light"}, {Key: "dark", Label: "Dark"}}},
		{Kind: kit.MenuSub, Key: "more", Label: "More", Items: []kit.MenuItem[string]{
			{Kind: kit.MenuCheckbox, Key: "wrap", Label: "Wrap", BindChecked: v.Field(func(m *boundMenu) *bool { return &m.Wrap })},
		}},
	}
}

// The checkbox items and radio groups of a menu store the choices in what
// they bind and follow it, also while the menu is open and in a submenu.
func TestBindMenuItems(t *testing.T) {
	t.Parallel()
	var v *tela.Value[boundMenu]
	var heard []string
	page := 0
	app := telatest.MountFunc(t, func() tela.Node {
		page++
		v = tela.UseValue(boundMenu{Theme: "light"})
		return h.Div(h.Class("p-6"), kit.DropdownMenu[string]{Trigger: kit.Button{Text: "View"}, Items: boundMenuItems(v, &heard)})
	}, telatest.Theme(kit.Theme()), telatest.Size(700, 500))
	view := telatest.ByRole("button", "View")
	bars, grid := telatest.ByRole("menuitemcheckbox", "Status bar"), telatest.ByRole("menuitemcheckbox", "Grid")
	app.Click(view)
	app.Expect(bars, telatest.Checked(false))
	app.Expect(grid, telatest.Checked(false)) // DefaultChecked is not read
	app.Click(bars)
	app.Click(view)
	app.Expect(bars, telatest.Checked(true))
	app.Click(telatest.ByRole("menuitemradio", "Dark"))
	app.Click(view)
	app.Expect(telatest.ByRole("menuitemradio", "Dark"), telatest.Checked(true))
	v.Update(func(m boundMenu) boundMenu {
		m.Bars, m.Grid, m.Theme, m.Wrap = false, true, "light", true
		return m
	})
	app.Advance(0)
	app.Expect(bars, telatest.Checked(false))
	app.Expect(grid, telatest.Checked(true))
	app.Expect(telatest.ByRole("menuitemradio", "Light"), telatest.Checked(true))
	app.Click(telatest.ByRole("menuitem", "More"))
	wrap := telatest.ByRole("menuitemcheckbox", "Wrap")
	app.Expect(wrap, telatest.Checked(true))
	app.Click(wrap)
	if got := v.Get(); got != (boundMenu{Grid: true, Theme: "light"}) {
		t.Errorf("value %+v", got)
	}
	if got := fmt.Sprint(heard); got != "[bars=true theme=dark]" {
		t.Errorf("handlers beside the bindings heard %v", got)
	}
	if page != 1 {
		t.Errorf("the component that holds the value built %d times, want 1", page)
	}
}

// A native menu shows what its items bind and stores the choice there.
func TestBindNativeMenuItems(t *testing.T) {
	t.Parallel()
	var v *tela.Value[boundMenu]
	var heard []string
	app := telatest.MountFunc(t, func() tela.Node {
		v = tela.UseValue(boundMenu{Theme: "light"})
		return h.Div(
			kit.Menubar[string]{Native: kit.NativeOn, Menus: []kit.MenubarMenu[string]{{Key: "view", Label: "View", Items: boundMenuItems(v, &heard)}}},
			kit.ContextMenu[string]{Native: kit.NativeOn, Items: boundMenuItems(v, &heard), Props: h.TestID("area"),
				Children: h.Div(h.Class("h-20 w-60"), h.Text("Area"))})
	}, telatest.Theme(kit.Theme()))
	app.ChooseMenuItem("View", "Status bar")
	app.ChooseMenuItem("View", "Dark")
	app.ChooseMenuItem("View", "More", "Wrap")
	if got := v.Get(); got != (boundMenu{Bars: true, Wrap: true, Theme: "dark"}) {
		t.Errorf("value after the bar %+v", got)
	}
	v.Update(func(m boundMenu) boundMenu { m.Bars = false; return m })
	app.Advance(0)
	if it := app.MenuBar()[0].Submenu[0]; it.Checked {
		t.Errorf("the bar shows %+v after the app cleared it", it)
	}
	app.Click(telatest.ByTestID("area"), telatest.Right())
	app.ChoosePopupItem("Grid")
	if !v.Get().Grid {
		t.Errorf("value after the context menu %+v", v.Get())
	}
}

func TestBindOpenAndOpenPanics(t *testing.T) {
	t.Parallel()
	no := false
	light := "light"
	open := func(items ...kit.MenuItem[string]) func(*tela.Value[bool]) tela.Component {
		return func(*tela.Value[bool]) tela.Component {
			return kit.DropdownMenu[string]{DefaultOpen: true, Trigger: kit.Button{Text: "m"}, Items: items}
		}
	}
	for name, c := range map[string]struct {
		component func(*tela.Value[bool]) tela.Component
		want      string
	}{
		"Dialog":          {func(v *tela.Value[bool]) tela.Component { return kit.Dialog{BindOpen: v, Open: &no} }, "kit: Dialog has a BindOpen"},
		"AlertDialog":     {func(v *tela.Value[bool]) tela.Component { return kit.AlertDialog{BindOpen: v, Open: &no} }, "kit: AlertDialog has a BindOpen"},
		"Popover":         {func(v *tela.Value[bool]) tela.Component { return kit.Popover{BindOpen: v, Open: &no} }, "kit: Popover has a BindOpen"},
		"Tooltip":         {func(v *tela.Value[bool]) tela.Component { return kit.Tooltip{BindOpen: v, Open: &no} }, "kit: Tooltip has a BindOpen"},
		"DropdownMenu":    {func(v *tela.Value[bool]) tela.Component { return kit.DropdownMenu[string]{BindOpen: v, Open: &no} }, "kit: DropdownMenu has a BindOpen"},
		"ContextMenu":     {func(v *tela.Value[bool]) tela.Component { return kit.ContextMenu[string]{BindOpen: v, Open: &no} }, "kit: ContextMenu has a BindOpen"},
		"Select":          {func(v *tela.Value[bool]) tela.Component { return kit.Select[string]{BindOpen: v, Open: &no} }, "kit: Select has a BindOpen"},
		"DatePicker":      {func(v *tela.Value[bool]) tela.Component { return kit.DatePicker{BindOpen: v, Open: &no} }, "kit: DatePicker has a BindOpen"},
		"DateRangePicker": {func(v *tela.Value[bool]) tela.Component { return kit.DateRangePicker{BindOpen: v, Open: &no} }, "kit: DateRangePicker has a BindOpen"},
		"ColorInput":      {func(v *tela.Value[bool]) tela.Component { return kit.ColorInput{BindOpen: v, Open: &no} }, "kit: ColorInput has a BindOpen"},
		"Menubar": {func(*tela.Value[bool]) tela.Component {
			return tela.C(func() tela.Node {
				k := "x"
				return kit.Menubar[string]{BindOpen: tela.UseValue(""), Open: &k}
			})
		}, "kit: Menubar has a BindOpen"},
		"Menubar zero key": {func(*tela.Value[bool]) tela.Component {
			return tela.C(func() tela.Node {
				return kit.Menubar[int]{BindOpen: tela.UseValue(0), Menus: []kit.MenubarMenu[int]{{Label: "File"}}}
			})
		}, `menu "File" has the zero value`},
		"checkbox item": {func(v *tela.Value[bool]) tela.Component {
			return open(kit.MenuItem[string]{Kind: kit.MenuCheckbox, Key: "c", Label: "c", BindChecked: v, Checked: &no})(v)
		}, `kit: DropdownMenu item "c" has a BindChecked and a value of its own`},
		"radio group": {func(*tela.Value[bool]) tela.Component {
			return tela.C(func() tela.Node {
				return open(kit.MenuItem[string]{Kind: kit.MenuRadioGroup, Key: "theme", Bind: tela.UseValue(""), Value: &light})(nil)
			})
		}, "kit: DropdownMenu radio group theme has a Bind and a value of its own"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			defer func() {
				if s := fmt.Sprint(recover()); !strings.Contains(s, c.want) {
					t.Errorf("panic %q, want %q", s, c.want)
				}
			}()
			telatest.MountFunc(t, func() tela.Node { return h.Div(c.component(tela.UseValue(false))) })
		})
	}
}

// An open state that nothing stores warns when the user tries to change it,
// and names BindOpen; so do the items of a menu.
func TestFrozenOpenWarns(t *testing.T) {
	t.Parallel()
	no, yes, light, none := false, true, "light", ""
	button := kit.Button{Text: "c"}
	press := func(l telatest.Locator) func(*telatest.App) {
		return func(app *telatest.App) {
			app.Focus(l)
			app.Press("Space")
			app.Press("Space")
		}
	}
	trigger, byTestID := press(telatest.ByRole("button", "c")), press(telatest.ByTestID("c"))
	items := func(it kit.MenuItem[string]) tela.Component {
		return kit.DropdownMenu[string]{DefaultOpen: true, Trigger: button, Items: []kit.MenuItem[string]{it}}
	}
	for name, c := range map[string]struct {
		control tela.Component
		act     func(*telatest.App)
		want    []string
	}{
		"Dialog":          {kit.Dialog{Open: &no, Trigger: button, Title: "t"}, trigger, []string{"Open of kit.Dialog", "OnOpenChange", "BindOpen"}},
		"AlertDialog":     {kit.AlertDialog{Open: &no, Trigger: button, Title: "t"}, trigger, []string{"Open of kit.AlertDialog", "BindOpen"}},
		"Popover":         {kit.Popover{Open: &no, Trigger: button}, trigger, []string{"Open of kit.Popover", "BindOpen"}},
		"Tooltip":         {kit.Tooltip{Open: &no, Trigger: button, Text: "tip"}, func(app *telatest.App) { app.Hover(telatest.ByRole("button", "c")) }, []string{"Open of kit.Tooltip", "BindOpen"}},
		"DropdownMenu":    {kit.DropdownMenu[string]{Open: &no, Trigger: button}, trigger, []string{"Open of kit.DropdownMenu", "BindOpen"}},
		"Select":          {kit.Select[string]{Open: &no, Items: boundItems(), Props: h.TestID("c")}, byTestID, []string{"Open of kit.Select", "BindOpen"}},
		"DatePicker":      {kit.DatePicker{Open: &no, Props: h.TestID("c")}, byTestID, []string{"Open of kit.DatePicker", "BindOpen"}},
		"DateRangePicker": {kit.DateRangePicker{Open: &no, Props: h.TestID("c")}, byTestID, []string{"Open of kit.DateRangePicker", "BindOpen"}},
		"ColorInput":      {kit.ColorInput{Open: &no, Props: h.TestID("c")}, byTestID, []string{"Open of kit.ColorInput", "BindOpen"}},
		"ContextMenu": {kit.ContextMenu[string]{Open: &no, Items: []kit.MenuItem[string]{{Key: "a", Label: "a"}}, Children: button},
			func(app *telatest.App) { app.Click(telatest.ByRole("button", "c"), telatest.Right()) }, []string{"Open of kit.ContextMenu", "BindOpen"}},
		"Menubar": {kit.Menubar[string]{Open: &none, Menus: []kit.MenubarMenu[string]{{Key: "f", Label: "c", Items: []kit.MenuItem[string]{{Key: "a", Label: "a"}}}}},
			press(telatest.ByRole("menuitem", "c")), []string{"Open of kit.Menubar", "BindOpen"}},
		"checkbox item": {items(kit.MenuItem[string]{Kind: kit.MenuCheckbox, Key: "k", Label: "c", Checked: &no}),
			press(telatest.ByRole("menuitemcheckbox", "c")), []string{`Checked of kit.DropdownMenu item "c"`, "OnCheckedChange", "BindChecked"}},
		"radio group": {items(kit.MenuItem[string]{Kind: kit.MenuRadioGroup, Key: "theme", Value: &light, Items: []kit.MenuItem[string]{{Key: "dark", Label: "c"}}}),
			press(telatest.ByRole("menuitemradio", "c")), []string{"Value of kit.DropdownMenu radio group theme", "OnValueChange", "use Bind;"}},
		"disabled": {kit.Dialog{Open: &yes, Disabled: true, Title: "t"}, func(app *telatest.App) { app.Press("Escape") }, nil},
		"handled":  {kit.Dialog{Open: &no, OnOpenChange: func(bool) {}, Trigger: button, Title: "t"}, trigger, nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var logs []string
			app := telatest.MountFunc(logTB{t, &logs}, func() tela.Node { return h.Div(h.Class("p-6"), c.control) }, telatest.Theme(kit.Theme()))
			if len(logs) != 0 {
				t.Errorf("before a change: %q", logs)
			}
			c.act(app)
			app.Advance(0)
			switch {
			case c.want == nil && len(logs) != 0:
				t.Errorf("logs %q, want none", logs)
			case c.want != nil && len(logs) != 1:
				t.Errorf("logs %q, want one", logs)
			}
			for _, want := range append(c.want, "in kit_test.TestFrozenOpenWarns") {
				if c.want != nil && len(logs) == 1 && !strings.Contains(logs[0], want) {
					t.Errorf("log %q does not say %q", logs[0], want)
				}
			}
		})
	}
}
