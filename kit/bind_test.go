package kit_test

import (
	"fmt"
	"strings"
	"testing"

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
