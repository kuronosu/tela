package main

import (
	"github.com/kuronosu/tela"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/kit"
)

// looks are the film looks, each with the tones it is drawn with.
var looks = []struct {
	Key, Label, Note string
	Strip            []string
}{
	{"neutral", "Neutral", "Flat and honest.", []string{"#3a3a3a", "#6b6b6b", "#9a9a9a", "#c8c8c8", "#ececec"}},
	{"portra", "Portra", "Soft skin, warm shadows.", []string{"#4a3a34", "#8a6a58", "#c99a7b", "#e8c9a6", "#f6e6cf"}},
	{"trix", "Tri-X", "Grain, contrast, black and white.", []string{"#050505", "#2b2b2b", "#6e6e6e", "#b4b4b4", "#f0f0f0"}},
	{"velvia", "Velvia", "Saturated, a little theatrical.", []string{"#1b2a63", "#0f7a4f", "#e0a417", "#d8362b", "#8c2a8f"}},
}

// developSection has what every new photo gets: a look, sharpening, noise
// reduction and lens corrections.
type developSection struct{ Settings settings }

func (x developSection) Build() tela.Node {
	edited := x.Settings.Edited
	var items []kit.RadioItem[string]
	strips := map[string][]string{}
	for _, l := range looks {
		items = append(items, kit.RadioItem[string]{Value: l.Key, Label: l.Label, Description: l.Note})
		strips[l.Key] = l.Strip
	}
	return Fragment(
		kit.Card{TitleLevel: 2, Title: "Default look", Description: "Applied to every new photo. Existing photos are left alone.",
			Children: kit.RadioGroup[string]{AriaLabel: "Default look", Items: items, Class: "grid-cols-2 max-[640px]:grid-cols-1",
				Bind: edited.Field(func(p *Prefs) *string { return &p.Look }),
				Render: func(o kit.RadioItem[string], st kit.RadioState) tela.Node {
					return optionCard(o, st, filmStrip(strips[o.Value]))
				}}},
		kit.Card{TitleLevel: 2, Title: "Detail", Description: "The first pass of sharpening and noise.",
			Children: Div(Class("flex flex-col gap-6"),
				sliderRow("Sharpening", "Amount", edited.Field(func(p *Prefs) *float64 { return &p.Sharpen }), 0, 150, "%.0f"),
				sliderRow("Noise reduction", "Luminance", edited.Field(func(p *Prefs) *float64 { return &p.Noise }), 0, 100, "%.0f"))},
		kit.Card{TitleLevel: 2, Title: "Corrections",
			Children: Div(Class("flex flex-col"),
				switchRow("Lens corrections", "Distortion and vignetting, from the lens profile.",
					edited.Field(func(p *Prefs) *bool { return &p.Lens })),
				switchRow("Auto-straighten horizons", "Levels a tilted horizon up to five degrees.",
					edited.Field(func(p *Prefs) *bool { return &p.Straighten })))},
	)
}

func filmStrip(tones []string) tela.Node {
	return Div(Class("mb-1 flex h-7 w-full overflow-hidden rounded-md ring-1 ring-border"),
		Map(tones, func(c string) tela.Node {
			return Div(Key(c), Class("h-full flex-1 bg-["+c+"]"))
		}))
}
