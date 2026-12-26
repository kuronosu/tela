// Portions of this file follow shadcn/ui, input.tsx (apps/v4/registry/new-york-v4/ui) at the commit
// kit.ShadcnCommit (https://github.com/shadcn-ui/ui), Copyright (c) 2023 shadcn,
// licensed under the MIT License.
// See THIRD_PARTY.md.

package kit

import (
	"cmp"
	"io"
	"os"
	"path/filepath"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/desktop"
	"github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/i18n"
	"github.com/kuronosu/tela/internal/core"
	"github.com/kuronosu/tela/internal/platform"
)

// FileInputStyle is the recipe of [FileInput] (shadcn/ui's Input of the type
// "file").
type FileInputStyle struct {
	Root string
	// Button is the text that asks for a file and Name that of the chosen one.
	Button, Name string
}

func init() {
	defaultStyle.FileInput = FileInputStyle{
		Root: "flex h-9 w-full min-w-0 items-center gap-3 rounded-md border border-input bg-transparent px-3 py-1 text-base shadow-xs transition-[color,box-shadow] outline-none " +
			"disabled:pointer-events-none disabled:cursor-not-allowed disabled:opacity-50 md:text-sm dark:bg-input/30 " +
			"focus-visible:border-ring focus-visible:ring-[3px] focus-visible:ring-ring/50 " +
			"aria-invalid:border-destructive aria-invalid:ring-destructive/20 dark:aria-invalid:ring-destructive/40",
		Button: "shrink-0 font-medium",
		Name:   "truncate",
	}
}

// FileInput is a field for a file of a form with web.SubmitTo, HTML's <input
// type="file">: a press opens the system's dialog, and the form sends the file
// as the field Name of its request, a web.File.
//
//	kit.Field{Label: "Photo", Children: kit.FileInput{Name: "photo",
//	    Filters: []desktop.FileFilter{{Name: "Images", Patterns: []string{"*.png", "*.jpg"}}}}}
//
// In a page without the program it is the browser's own, with its texts in the
// language of the browser. A program that does something else with a file asks for
// it with desktop.OpenFile.
type FileInput struct {
	// Name is the field of the request, a web.File.
	Name string
	// Filters are the types of files to choose from, every one without any. They
	// are a help and no check: the handler gets what anyone sent.
	Filters []desktop.FileFilter
	// Disabled makes the field inert and dims it.
	Disabled bool
	// Invalid marks the file as wrong, as [Input]'s does. A [Field] with an Error
	// sets it.
	Invalid bool
	// ID is the field's id, for a [Label]'s For. Inside a [Field] it defaults to
	// the field's.
	ID string
	// AriaLabel names a field that has no label of its own.
	AriaLabel string
	// Class is added after the recipe's classes.
	Class string
	// Props are more props for the element.
	Props tela.Child
}

// Build returns the button that asks for the file.
func (i FileInput) Build() tela.Node {
	s := &UseStyle().FileInput
	f := i18n.UseFormatter()
	fc := tela.UseContext(fieldCtx)
	path, setPath := tela.UseState("")
	problem, setProblem := tela.UseState("") // the system has no dialog, for one
	id, _, field := useChoiceField(i.ID, i.Invalid || problem != "")
	choose := func(path string) {
		setPath.Set(path)
		setProblem.Set("")
	}

	name := cmp.Or(problem, f.Label("tela.fileinput.none"))
	if path != "" && problem == "" {
		name = filepath.Base(path)
	}
	c := &core.Choice{Kind: core.ChoiceFile, Set: choose, Reset: func() { choose("") }, File: func() *core.FormFile {
		if path == "" {
			return nil
		}
		return &core.FormFile{Name: filepath.Base(path), Open: func() (io.ReadSeekCloser, error) { return os.Open(path) }}
	}}
	filters := make([]platform.FileFilter, len(i.Filters))
	for j, f := range i.Filters {
		filters[j] = platform.FileFilter(f)
	}
	c.Accept = platform.AcceptList(filters)
	answer := func(chosen string, err error) {
		switch {
		case err != nil:
			setProblem.Set(err.Error())
		case chosen != "":
			choose(chosen)
		default: // canceled: the file from before stays
			setProblem.Set("")
		}
	}
	ask := func() {
		if err := desktop.OpenFile(answer, desktop.Filters(i.Filters...)); err != nil {
			answer("", err)
		}
	}
	kids := []tela.Child{cls(s.Root, i.Class), core.ChoiceProps(c, h.OnClick(ask), h.Type("button"), h.Disabled(i.Disabled)), i.Props, choiceName(i.Name)}
	kids = append(kids, field...)
	if id != "" {
		kids = append(kids, h.ID(id))
	}
	if label := cmp.Or(i.AriaLabel, fc.label); label != "" {
		if i.Name == "" || !core.InPage() { // the browser says it there
			label += ", " + name
		}
		kids = append(kids, h.AriaLabel(label))
	}
	kids = append(kids, h.Span(cls(s.Button), h.Text(f.Label("tela.fileinput.choose"))), h.Span(cls(s.Name), h.Text(name)))
	return h.Button(kids...)
}
