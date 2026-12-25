package kit_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/aria"
	"github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/i18n"
	"github.com/kuronosu/tela/kit"
	"github.com/kuronosu/tela/telatest"
)

// Every text kit says by itself is a built-in label (ADR-251, ADR-368), so a
// catalog translates it. The catalog here is a pseudo-translation: each
// label's English between « and », in a made-up locale.

// pseudo mounts node under the pseudo-translation. A test that calls it is not
// parallel: a catalog that loads rebuilds what shows labels in every app of the
// process, and other tests count their builds.
func pseudo(t *testing.T, node tela.Component) *telatest.App {
	t.Helper()
	msgs := map[string]string{}
	for id, en := range tela.Labels() {
		msgs[id] = "«" + en + "»"
	}
	data, err := json.Marshal(msgs)
	if err != nil {
		t.Fatal(err)
	}
	// With no English one, the first catalog is every app's fallback, also in
	// the tests that come after.
	files := fstest.MapFS{"l/qaa.json": {Data: data}, "l/en.json": {Data: []byte("{}")}}
	if err := i18n.Load(files, "l/*.json"); err != nil {
		t.Fatal(err)
	}
	return telatest.Mount(t, i18n.Provider("qaa", node), telatest.Size(640, 560), telatest.Theme(kit.Theme()))
}

// expectAll fails for a name the aria snapshot lacks.
func expectAll(t *testing.T, app *telatest.App, names ...string) {
	t.Helper()
	snap := app.AriaSnapshot()
	for _, n := range names {
		if !strings.Contains(snap, n) {
			t.Errorf("no %q in:\n%s", n, snap)
		}
	}
}

func TestWindowControlsLabelsFromTheCatalogs(t *testing.T) {
	app := pseudo(t, kit.TitleBar{Variant: kit.Windows, State: &tela.WindowState{Focused: true}})
	expectAll(t, app, "«Window controls»", "«Minimize»", "«Maximize»", "«Close»")
	app = pseudo(t, kit.TitleBar{Variant: kit.Windows, State: &tela.WindowState{Maximized: true}})
	expectAll(t, app, "«Restore»")
}

func TestColorPickerLabelsFromTheCatalogs(t *testing.T) {
	c := tela.Hex("#ff0000")
	app := pseudo(t, kit.ColorPicker{DefaultValue: &c, Alpha: true})
	expectAll(t, app, "«Color area»", "«Hue»", "«Alpha»", "«Hex»")
	app.Expect(telatest.ByRole("slider", "«Hue»"), telatest.HasValue("«Hue 0°»"))
	app.Expect(telatest.ByRole("slider", "«Alpha»"), telatest.HasValue("«Alpha 100%»"))
	app.Expect(telatest.ByRole("slider", "«Color area»"),
		telatest.HasValue("««Saturation 100%», «Brightness 100%»»"))

	app = pseudo(t, kit.ColorInput{DefaultValue: &c, DefaultOpen: true})
	expectAll(t, app, `dialog "«Color picker»"`, "«Hex»")
	app.Expect(telatest.ByRole("slider", "«Hue»"), telatest.HasValue("«Hue 0°»"))
}

func TestDatePickerLabelsFromTheCatalogs(t *testing.T) {
	app := pseudo(t, kit.DatePicker{DefaultOpen: true})
	expectAll(t, app, `dialog "«Choose date»"`)
	app = pseudo(t, kit.DateRangePicker{DefaultOpen: true})
	expectAll(t, app, `dialog "«Choose date»"`)
}

func TestCalendarDialogAndPickerLabelsFromTheCatalogs(t *testing.T) {
	app := pseudo(t, kit.DatePicker{})
	expectAll(t, app, "«Pick a date»")
	app = pseudo(t, kit.DateRangePicker{})
	expectAll(t, app, "«Pick a date range»")
	app = pseudo(t, kit.Calendar{})
	expectAll(t, app, `button "«Previous»"`, `button "«Next»"`)
	app = pseudo(t, kit.Dialog{DefaultOpen: true, AriaLabel: "d"})
	expectAll(t, app, `button "«Close»"`)
	app = pseudo(t, kit.AlertDialog{DefaultOpen: true})
	expectAll(t, app, `button "«Cancel»"`, `button "«Continue»"`)
}

func TestNumberInputLabelsFromTheCatalogs(t *testing.T) {
	app := pseudo(t, kit.NumberInput[int]{})
	expectAll(t, app, `button "«Increase»"`, `button "«Decrease»"`)
	app = pseudo(t, kit.Field{Label: "Qty", Children: kit.NumberInput[int]{}})
	expectAll(t, app, `button "«Increase Qty»"`, `button "«Decrease Qty»"`)
}

func TestVideoLabelsFromTheCatalogs(t *testing.T) {
	var f *fakePlayer
	app := pseudo(t, fakeClip{on: func(p *fakePlayer) { f = p }})
	expectAll(t, app, `group "«Video»"`, "«Play»", "«Mute»", "«Volume»", "«Seek»", "«Enter fullscreen»")
	app.Expect(telatest.ByRole("slider", "«Seek»"),
		telatest.HasValue("««0 seconds» of «10 seconds»»"))
	f.CurrentTime.Set(1)
	app.Expect(telatest.ByRole("slider", "«Seek»"),
		telatest.HasValue("««1 second» of «10 seconds»»"))
	f.Err.Set(errors.New("no codec"))
	expectAll(t, app, "«This video does not play»: no codec", "«Try again»")
}

// comboToggle is aria.UseCombobox with its toggle button, which kit has no
// component for.
type comboToggle struct{}

func (comboToggle) Build() tela.Node {
	cb := aria.UseCombobox(aria.ComboboxOptions[string]{Items: []string{"a"}, AriaLabel: "Search"})
	return h.Div(h.Input(cb.InputProps), h.Button(cb.ButtonProps))
}

func TestComboboxButtonLabelFromTheCatalogs(t *testing.T) {
	app := pseudo(t, comboToggle{})
	expectAll(t, app, `button "«Show suggestions»"`)
}
