package main

import (
	"fmt"

	"github.com/kuronosu/tela"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/kit"

	"github.com/kuronosu/tela/examples/settings/lucide"
)

var themeChoices = []kit.RadioItem[string]{
	{Value: "light", Label: "Light", Description: "Paper white, for bright rooms."},
	{Value: "dark", Label: "Dark", Description: "The natural habitat."},
	{Value: "system", Label: "System", Description: "Follows the OS."},
}

var densities = []kit.ToggleGroupItem[string]{
	{Value: "compact", Label: "Compact"}, {Value: "default", Label: "Default"}, {Value: "comfortable", Label: "Comfortable"},
}

// safelightSection has how the app looks: theme, accent, density and the size
// of the thumbnails.
type safelightSection struct{ Settings settings }

func (x safelightSection) Build() tela.Node {
	edited := x.Settings.Edited
	p := x.Settings.Get()
	accent := accentKey(p.Accent) // "" for a custom color
	var presets []kit.RadioItem[string]
	for _, a := range accents {
		presets = append(presets, kit.RadioItem[string]{Value: a.Key, Label: a.Label})
	}
	return Fragment(
		kit.Card{TitleLevel: 2, Title: "Theme", Description: "Applied the moment you save.",
			Children: kit.RadioGroup[string]{AriaLabel: "Theme", Items: themeChoices, Class: "grid-cols-3 max-[640px]:grid-cols-1",
				Bind:   edited.Field(func(p *Prefs) *string { return &p.Theme }),
				Render: themeCard}},
		kit.Card{TitleLevel: 2, Title: "Accent", Description: "One color, used sparingly. Safelight red by default.",
			Children: Div(Class("flex flex-wrap items-center gap-x-6 gap-y-4"),
				kit.RadioGroup[string]{AriaLabel: "Accent presets", Items: presets, Value: &accent, Orientation: kit.Horizontal,
					Class:         "max-[640px]:flex max-[640px]:flex-wrap max-[640px]:gap-3",
					OnValueChange: func(key string) { x.Settings.SetAccent(accentColor(key)) },
					Render:        accentSwatch},
				Div(Class("flex items-center gap-2 text-sm text-muted-foreground"), Text("Custom"),
					kit.ColorInput{AriaLabel: "Custom accent color", OnOpenChange: x.Settings.PopupOpen, Bind: edited.Field(func(p *Prefs) *tela.Color { return &p.Accent })}))},
		kit.Card{TitleLevel: 2, Title: "Interface density",
			Children: kit.ToggleGroup[string]{AriaLabel: "Interface density", Variant: kit.Outline, DisallowEmptySelection: true,
				Items: densities, Bind: edited.Field(func(p *Prefs) *string { return &p.Density })}},
		kit.Card{TitleLevel: 2, Title: "Contact sheet", Description: "How large thumbnails are drawn.",
			Children: Div(Class("flex flex-col gap-5"),
				sliderRow("Thumbnail size", "In pixels", edited.Field(func(p *Prefs) *float64 { return &p.Thumb }), 96, 256, "%.0f px"),
				contactSheet(int(p.Thumb)))},
	)
}

// themeCard is a theme as a card with a miniature of the window in it.
func themeCard(o kit.RadioItem[string], st kit.RadioState) tela.Node {
	light := themeMini("#f4f0ea", "#e4ddd2", "#c9bfb0", "#6f655c")
	dark := themeMini("#141110", "#241f1c", "#3a322d", "#a0948a")
	var mini tela.Node
	switch o.Value {
	case "light":
		mini = light
	case "dark":
		mini = dark
	default: // system: half of each
		mini = Fragment(light, dark)
	}
	return optionCard(o, st, Div(Class("mb-1 flex h-16 w-full overflow-hidden rounded-md ring-1 ring-border"), mini))
}

func themeMini(bg, side, line, ink string) tela.Node {
	return Div(Class("flex h-full min-w-0 flex-1 bg-["+bg+"]"),
		Div(Class("flex w-1/4 flex-col gap-1 bg-["+side+"] p-1.5"),
			Div(Class("h-1 w-full rounded-full bg-["+line+"]")), Div(Class("h-1 w-2/3 rounded-full bg-["+line+"]"))),
		Div(Class("flex flex-1 flex-col gap-1.5 p-2"),
			Div(Class("h-1.5 w-1/2 rounded-full bg-["+ink+"]")),
			Div(Class("h-6 w-full rounded-sm bg-["+side+"]")),
			Div(Class("h-1 w-3/4 rounded-full bg-["+line+"]"))))
}

func accentSwatch(o kit.RadioItem[string], st kit.RadioState) tela.Node {
	return Button(Key(o.Value), st.Props, AriaLabel(o.Label), Style(tela.Bg(accentColor(o.Value))),
		Class("flex size-9 items-center justify-center rounded-full text-white shadow-xs outline-none transition-transform pointer-coarse:size-11",
			"hover:scale-110 aria-checked:ring-2 aria-checked:ring-foreground aria-checked:ring-offset-2 aria-checked:ring-offset-card",
			"focus-visible:ring-[3px] focus-visible:ring-ring/50"),
		If(st.Checked, Icon(lucide.Check, Class("size-4"))))
}

var thumbGradients = []string{
	"from-[#2d3a4a] to-[#c98f6a]", "from-[#1f3b2e] to-[#d9c58a]", "from-[#3a2438] to-[#e08a6b]",
	"from-[#10202e] to-[#6aa5c9]", "from-[#46352a] to-[#e9d8b4]", "from-[#22222a] to-[#8f8fa8]",
}

// contactSheet shows thumbnails of a width, in pixels.
func contactSheet(width int) tela.Node {
	return Div(Class("flex h-[300px] flex-wrap content-start gap-3 overflow-hidden rounded-lg bg-muted p-4"), AriaHidden(true),
		Range(len(thumbGradients), func(i int) tela.Node {
			return Div(Class(fmt.Sprintf("flex shrink-0 items-end rounded-md bg-linear-to-br shadow-sm %s h-[%dpx] w-[%dpx]", thumbGradients[i], width*3/4, width)),
				Span(Class("m-1.5 text-[0.625rem] text-white/80 tabular-nums"), Textf("IMG_%04d", 1204+i)))
		}))
}
