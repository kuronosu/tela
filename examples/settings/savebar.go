package main

import (
	"github.com/kuronosu/tela"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/kit"

	"github.com/kuronosu/tela/examples/settings/lucide"
)

// saveBar is the footer: whether there is something to save, Discard and Save.
type saveBar struct{ Settings settings }

func (x saveBar) Build() tela.Node {
	dirty, valid := x.Settings.Dirty(), x.Settings.Valid()
	return Div(Class("flex shrink-0 flex-wrap items-center justify-between gap-x-4 gap-y-2 border-t border-border bg-card/60 px-10 py-3.5 max-[640px]:px-4"),
		saveStatus{Dirty: dirty, Valid: valid},
		Div(Class("ms-auto flex items-center gap-2"),
			kit.AlertDialog{
				Disabled:    !dirty,
				Trigger:     kit.Button{Variant: kit.Outline, Icon: lucide.Undo2, Text: "Discard"},
				Title:       "Discard your changes?",
				Description: "Everything you changed since the last save goes back to how it was. This can't be undone.",
				Cancel:      "Keep editing", Action: "Discard", Destructive: true,
				OnAction: x.Settings.Discard,
			},
			kit.Button{Icon: lucide.Check, Disabled: !dirty || !valid, OnClick: x.Settings.Save, Text: "Save"}))
}

// saveStatus says in words what the buttons beside it allow.
type saveStatus struct{ Dirty, Valid bool }

func (x saveStatus) Build() tela.Node {
	switch {
	case !x.Valid:
		return Div(Class("flex items-center gap-2 text-sm font-medium text-destructive"), Role("status"),
			Icon(lucide.CircleAlert, Class("size-4")), Text("Fix the highlighted fields to save."))
	case x.Dirty:
		return Div(Class("flex items-center gap-2 text-sm font-medium text-foreground"), Role("status"),
			Span(Class("size-2 rounded-full bg-primary shadow-[0_0_8px_2px] shadow-primary/50")),
			Text("Unsaved changes: still in the bath."))
	}
	return Div(Class("flex items-center gap-2 text-sm text-muted-foreground"), Role("status"),
		Span(Class("size-2 rounded-full bg-muted-foreground/40")), Text("All changes are fixed."))
}
