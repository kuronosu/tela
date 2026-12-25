package main

import (
	"github.com/kuronosu/tela"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/kit"

	"github.com/kuronosu/tela/examples/settings/lucide"
)

var importModes = []kit.RadioItem[string]{
	{Value: "copy", Label: "Copy into the library", Description: "Originals stay on the card; the library keeps its own."},
	{Value: "leave", Label: "Leave files where they are", Description: "Darkroom only points at them. Moving a folder breaks the link."},
}

var languages = []kit.SelectItem[string]{
	{Value: "en", Label: "English"}, {Value: "es", Label: "Español"},
	{Value: "de", Label: "Deutsch"}, {Value: "ja", Label: "日本語"},
}

// generalSection has the library folder, how photos are imported and the
// language.
type generalSection struct{ Settings settings }

func (x generalSection) Build() tela.Node {
	edited := x.Settings.Edited
	library := x.Settings.Get().Library
	return Fragment(
		kit.Card{TitleLevel: 2, Title: "Library", Description: "One folder holds every negative, print and sidecar.",
			Children: Div(Class("flex flex-col gap-6"),
				kit.Field{Label: "Library folder", Description: "Read-only here. Changing it does not move existing files.",
					Children: Div(Class("flex flex-wrap gap-2"),
						kit.Input{Class: "min-w-40 flex-1 font-mono text-[0.8125rem]", Value: &library, ReadOnly: true, AriaLabel: "Library folder path"},
						kit.Button{Variant: kit.Outline, Icon: lucide.FolderOpen, Text: "Change…", OnClick: x.Settings.PickLibrary})},
				kit.FieldSet{Legend: "When photos are imported", LegendVariant: kit.LegendVariantLabel,
					Children: kit.RadioGroup[string]{Items: importModes,
						Bind: edited.Field(func(p *Prefs) *string { return &p.Import })}},
				switchRow("Skip duplicates", "Frames already in the library are left out of the import.",
					edited.Field(func(p *Prefs) *bool { return &p.SkipDuplicates })))},
		kit.Card{TitleLevel: 2, Title: "Language", Description: "Menus, dates and messages.",
			Children: kit.Field{Orientation: kit.Horizontal, ControlAfter: true, Class: besideOrUnder,
				Label: "Interface language", Description: "Takes effect the next time Darkroom starts.",
				Children: kit.Select[string]{Items: languages, Class: selectClass, OnOpenChange: x.Settings.PopupOpen,
					Bind: edited.Field(func(p *Prefs) *string { return &p.Language })}}},
	)
}
