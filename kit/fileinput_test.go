package kit_test

import (
	"path/filepath"
	"testing"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/desktop"
	"github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/kit"
	"github.com/kuronosu/tela/telatest"
)

func TestFileInputGolden(t *testing.T) {
	t.Parallel()
	s := &sheet{name: "fileinput", cells: []cell{
		{name: "none", width: 280, tela: kit.FileInput{}},
		{name: "disabled", width: 280, tela: kit.FileInput{Disabled: true}},
		{name: "invalid", width: 280, tela: kit.FileInput{Invalid: true}},
		{name: "narrow", width: 140, tela: kit.FileInput{}},
		{name: "input", width: 280, tela: kit.Input{DefaultValue: "Beside an Input"}},
	}}
	s.golden(t)
}

func TestFileInput(t *testing.T) {
	theme := kit.Theme()
	app := telatest.MountApp(t, tela.App{Theme: &theme, Root: h.Div(
		kit.Field{Label: "Photo", Description: "A square one.", Children: kit.FileInput{Name: "photo",
			Filters: []desktop.FileFilter{{Name: "Images", Patterns: []string{"*.png"}}}}},
		kit.FileInput{Disabled: true})})
	button := func(name string) telatest.Locator { return telatest.ByRole("button", name) }
	app.Focus(button("Photo, No file chosen"))
	app.Press("Enter")
	if d := app.FileDialogs(); len(d) != 1 || len(d[0].Filters) != 1 || d[0].Filters[0].Name != "Images" {
		t.Errorf("the dialogs are %+v", d)
	}
	app.AnswerFileDialog(filepath.Join("a", "b c.png"))
	app.Expect(button("Photo, b c.png"), telatest.Focused(true))
	app.Click(button("Photo, b c.png"))
	app.AnswerFileDialog()
	app.Expect(button("Photo, b c.png"), telatest.Disabled(false))
	app.Expect(button("Choose file No file chosen"), telatest.Disabled(true))

	// An error of the system goes away with the next dialog, canceled or not.
	app.Unsupported(telatest.FileDialogs)
	app.Click(button("Photo, b c.png"))
	if app.Count(button("Photo, b c.png")) != 0 {
		t.Error("the field does not say that there is no dialog")
	}
	app.Unsupported()
	app.Press("Enter")
	app.AnswerFileDialog()
	app.Expect(button("Photo, b c.png"), telatest.Focused(true))
}
