package main

import (
	"github.com/kuronosu/tela"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/kit"
)

// ReportDialog is the report dialog, a kit.Dialog opened by state: by the
// palette's New report ("new") and by the weekly report's Edit button
// ("weekly").
type ReportDialog struct{ Reports reports }

func (p ReportDialog) Build() tela.Node {
	dialog := p.Reports.Dialog()
	weekly := p.Reports.Weekly()
	open := dialog != ""
	// The dialog keeps its last mode while it leaves.
	last := tela.UseRef("new")
	if open {
		last.Current = dialog
	}
	mode := last.Current
	title, desc := "New report", "Pick what to include and how to deliver it."
	if mode == "weekly" {
		title, desc = "Weekly report", "What goes out to the team every Monday at 9:00."
	}
	return kit.Dialog{
		Open: &open, OnOpenChange: func(o bool) {
			if !o {
				p.Reports.Close()
			}
		},
		Title: title, Description: desc,
		// The dialog mounts its content when it opens, so the form starts
		// from the defaults each time.
		Children: ReportForm{Mode: mode, Weekly: weekly, Reports: p.Reports},
	}
}

var formats = []string{"PDF", "CSV", "XLSX"}

// ReportForm is the content of the dialog: a kit.Field with a kit.Input, a
// segmented control of formats (a kit.ToggleGroup with a sliding pill), a
// kit.Switch and the buttons.
type ReportForm struct {
	Mode    string // "new" or "weekly"
	Weekly  bool   // the report goes out every Monday
	Reports reports
}

func (p ReportForm) Build() tela.Node {
	s := kit.UseStyle()
	name, setName := tela.UseState("Q3 revenue summary")
	format, setFormat := tela.UseState("PDF")
	weekly, setWeekly := tela.UseState(p.Weekly || p.Mode == "new")
	weeklyID := tela.UseID()
	submit := func() { p.Reports.Save(p.Mode, name, format, weekly) }
	action := "Create report"
	if p.Mode == "weekly" {
		action = "Save"
	}
	items := make([]kit.ToggleGroupItem[string], len(formats))
	for i, f := range formats {
		items[i] = kit.ToggleGroupItem[string]{Value: f, Label: f}
	}
	return Form(Class("flex flex-col gap-5"), OnSubmit(submit),
		kit.Field{Label: "Name", Children: kit.Input{Value: &name, OnValueChange: setName.Set, AutoFocus: true, Placeholder: "Report name"}},
		Div(Class("flex flex-col gap-3"),
			Span(Class("text-sm leading-none font-medium"), Text("Format")),
			kit.ToggleGroup[string]{Items: items, Value: &format, OnValueChange: setFormat.Set, DisallowEmptySelection: true,
				AriaLabel: "Format", Class: "w-full", ItemClass: "flex-1", Indicator: segmentPill("format-pill")},
		),
		Div(Class("flex items-center justify-between"),
			kit.Label{For: weeklyID, Text: "Send every Monday", Class: "pointer-coarse:flex pointer-coarse:min-h-11 pointer-coarse:flex-1 pointer-coarse:items-center"},
			kit.Switch{ID: weeklyID, Checked: &weekly, OnCheckedChange: setWeekly.Set},
		),
		Div(Class(s.Dialog.Footer),
			kit.Button{Type: "button", Variant: kit.Outline, OnClick: p.Reports.Close, Text: "Cancel"},
			kit.Button{Type: "submit", Text: action},
		),
	)
}
