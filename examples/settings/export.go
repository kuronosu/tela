package main

import (
	"strings"

	"github.com/kuronosu/tela"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/kit"
)

var formats = []kit.RadioItem[string]{
	{Value: "jpeg", Label: "JPEG", Description: "Small and universal. Lossy."},
	{Value: "png", Label: "PNG", Description: "Lossless, with transparency."},
	{Value: "tiff", Label: "TIFF", Description: "Lossless 16-bit, for print."},
	{Value: "heic", Label: "HEIC", Description: "Half the size of JPEG, newer apps only."},
}

var colorSpaces = []kit.SelectItem[string]{
	{Value: "srgb", Label: "sRGB"}, {Value: "p3", Label: "Display P3"}, {Value: "adobe", Label: "Adobe RGB"},
}

var exportSizes = []kit.ToggleGroupItem[string]{
	{Value: "off", Label: "Off"}, {Value: "2048", Label: "2048"}, {Value: "4096", Label: "4096"}, {Value: "custom", Label: "Custom"},
}

var watermarkColors = []kit.RadioItem[string]{
	{Value: "white", Label: "White"}, {Value: "black", Label: "Black"}, {Value: "red", Label: "Safelight"},
}

var watermarkHex = map[string]string{"white": "#ffffff", "black": "#000000", "red": "#e5412f"}

// exportSection has how a finished frame is written: format, size and
// watermark. Some controls are there only when another one asks for them.
type exportSection struct{ Settings settings }

func (x exportSection) Build() tela.Node {
	edited := x.Settings.Edited
	p := x.Settings.Get()
	return Fragment(
		kit.Card{TitleLevel: 2, Title: "Format", Description: "What a finished frame is written as.",
			Children: Div(Class("flex flex-col gap-6"),
				kit.RadioGroup[string]{AriaLabel: "File format", Items: formats, Class: "grid-cols-2 max-[640px]:grid-cols-1",
					Bind:   edited.Field(func(p *Prefs) *string { return &p.Format }),
					Render: func(o kit.RadioItem[string], st kit.RadioState) tela.Node { return optionCard(o, st, nil) }},
				qualityControl{edited},
				kit.Field{Orientation: kit.Horizontal, ControlAfter: true, Class: besideOrUnder,
					Label: "Color space", Description: "sRGB is safest for the web.",
					Children: kit.Select[string]{Items: colorSpaces, Class: selectClass, OnOpenChange: x.Settings.PopupOpen,
						Bind: edited.Field(func(p *Prefs) *string { return &p.ColorSpace })}})},
		kit.Card{TitleLevel: 2, Title: "Size", Description: "Scale the long edge on export.",
			Children: Div(Class("flex flex-col gap-5"),
				kit.FieldSet{Legend: "Resize long edge", LegendVariant: kit.LegendVariantLabel,
					Children: kit.ToggleGroup[string]{Variant: kit.Outline, DisallowEmptySelection: true,
						Items: exportSizes, Bind: edited.Field(func(p *Prefs) *string { return &p.Resize })}},
				If(p.Resize == "custom", customSize{edited}))},
		kit.Card{TitleLevel: 2, Title: "Watermark",
			Children: Div(Class("flex flex-col"),
				switchRow("Stamp exported frames", "A line of text in the lower corner.",
					edited.Field(func(p *Prefs) *bool { return &p.Watermark })),
				If(p.Watermark, watermarkOptions{edited}))},
	)
}

// qualityControl is the slider of the formats that lose detail; the others say
// why they have none.
type qualityControl struct{ Edited *tela.Value[Prefs] }

func (x qualityControl) Build() tela.Node {
	if format := x.Edited.Get().Format; format == "png" || format == "tiff" {
		return Div(Class("rounded-md border border-dashed border-border px-3 py-2.5 text-sm text-muted-foreground"),
			Textf("%s is lossless: there is no quality to set.", strings.ToUpper(format)))
	}
	return sliderRow("Quality", "Higher is larger and sharper",
		x.Edited.Field(func(p *Prefs) *float64 { return &p.Quality }), 1, 100, "%.0f")
}

type customSize struct{ Edited *tela.Value[Prefs] }

func (x customSize) Build() tela.Node {
	wrong := customError(x.Edited.Get())
	return kit.Field{Label: "Long edge (px)", Description: "From 256 to 16384.", Error: wrong,
		Children: kit.Input{Class: "w-40", Type: "text", Invalid: wrong != "",
			Bind: x.Edited.Field(func(p *Prefs) *string { return &p.Custom })}}
}

// watermarkOptions is the text and the color of the stamp, and how it looks on
// a frame.
type watermarkOptions struct{ Edited *tela.Value[Prefs] }

func (x watermarkOptions) Build() tela.Node {
	p := x.Edited.Get()
	return Div(Class("mt-4 flex flex-col gap-5"),
		kit.Field{Label: "Watermark text", Children: kit.Input{
			Bind: x.Edited.Field(func(p *Prefs) *string { return &p.WmText })}},
		kit.FieldSet{Legend: "Watermark color", LegendVariant: kit.LegendVariantLabel,
			Children: kit.RadioGroup[string]{Items: watermarkColors, Orientation: kit.Horizontal, LabelClass: "pointer-coarse:py-3",
				Bind: x.Edited.Field(func(p *Prefs) *string { return &p.WmColor })}},
		Div(Class("flex h-24 items-end justify-end rounded-lg bg-linear-to-br from-[#2d3a4a] via-[#5b4a45] to-[#14110f] p-3"),
			Span(Class("text-sm font-medium tracking-wide text-["+watermarkHex[p.WmColor]+"]"), Text(p.WmText))))
}
