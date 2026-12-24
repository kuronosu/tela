package main

import (
	"fmt"

	"github.com/kuronosu/tela"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/i18n"
	"github.com/kuronosu/tela/kit"
)

// The pages of the color controls. The look of both is the kit's own:
// shadcn/ui has no color picker.

// brand are the swatches of the demos.
var brand = []tela.Color{
	tela.Hex("#ef4444"), tela.Hex("#f97316"), tela.Hex("#eab308"), tela.Hex("#22c55e"),
	tela.Hex("#06b6d4"), tela.Hex("#3b82f6"), tela.Hex("#8b5cf6"), tela.Hex("#ec4899"),
}

// hexOf writes a color as #rrggbb, or #rrggbbaa when it is not opaque.
func hexOf(c tela.Color) string {
	b := func(v float32) int { return int(max(0, min(1, v))*255 + 0.5) }
	if c.A < 1 {
		return fmt.Sprintf("#%02x%02x%02x%02x", b(c.R), b(c.G), b(c.B), b(c.A))
	}
	return fmt.Sprintf("#%02x%02x%02x", b(c.R), b(c.G), b(c.B))
}

// chip is a rounded rectangle of a color.
func chip(c tela.Color, class string) tela.Node {
	return Div(Class("rounded-md border border-border", class), Style(tela.Bg(c)))
}

// picker is p with its controls named in the language of the window.
func picker(tr trFunc, p kit.ColorPicker) kit.ColorPicker {
	p.AreaLabel, p.HueLabel, p.AlphaLabel, p.HexLabel = colorLabels(tr)
	return p
}

// colorLabels are the names of a picker's area, hue and alpha sliders and hex
// field.
func colorLabels(tr trFunc) (area, hue, alpha, hex string) {
	return tr("colorPicker.area", "Color area"), tr("colorPicker.hue", "Hue"), tr("colorPicker.alpha", "Alpha"), tr("colorPicker.hex", "Hex")
}

// input is c with the controls of its panel named in the language of the
// window.
func input(tr trFunc, c kit.ColorInput) kit.ColorInput {
	c.AreaLabel, c.HueLabel, c.AlphaLabel, c.HexLabel = colorLabels(tr)
	return c
}

func colorPickerPage() tela.Node {
	tr := useTr()
	accent, setAccent := tela.UseState(tela.Hex("#6366f1"))
	overlay, setOverlay := tela.UseState(tela.Hex("#3b82f6").WithAlpha(0.6))
	return grid(
		demo(tr("colorPicker.basicDemo", "Basic"), tr("colorPicker.basicNote", "An area for saturation and brightness, a hue slider and a hex field. The arrow keys move a thumb (Shift or Page Up and Down move it further)."), rowTop,
			picker(tr, kit.ColorPicker{Value: &accent, OnValueChange: setAccent.Set}),
			Div(Class("flex flex-col gap-3"),
				chip(accent, "h-20 w-40"),
				Span(Class("font-mono text-sm"), Text(hexOf(accent))))),
		demo(tr("colorPicker.alphaAndSwatchesDemo", "Alpha and swatches"), tr("colorPicker.alphaAndSwatchesNote", "Alpha adds the opacity slider and lets the hex field take #rrggbbaa; Swatches are preset colors."), rowTop,
			picker(tr, kit.ColorPicker{Value: &overlay, OnValueChange: setOverlay.Set, Alpha: true, Swatches: brand}),
			Div(Class("flex flex-col gap-3"),
				Div(Class("flex h-20 w-40 items-center justify-center rounded-md border border-border bg-muted text-sm"),
					Div(Class("flex size-12 items-center justify-center rounded-full"), Style(tela.Bg(overlay)))),
				Span(Class("font-mono text-sm"), Text(hexOf(overlay))))),
		demo(tr("colorPicker.disabledDemo", "Disabled"), "", "",
			picker(tr, kit.ColorPicker{DefaultValue: new(tela.Hex("#22c55e")), Disabled: true})),
	)
}

func colorInputPage() tela.Node {
	tr := trFor(i18n.UseFormatter())
	fill, setFill := tela.UseState(tela.Hex("#6366f1"))
	saved, setSaved := tela.UseState("")
	return grid(
		demo(tr("color.basicDemo", "Basic"), tr("color.basicNote", "The same picker behind a button that shows the color. The color lives in the ColorInput, so the swatch and the code follow a drag in the panel."), colStart,
			input(tr, kit.ColorInput{DefaultValue: new(tela.Hex("#6366f1")), OnValueCommit: func(c tela.Color) { setSaved.Set(hexOf(c)) }}),
			readout(map[bool]string{true: tr("color.nothing", "Nothing saved yet."), false: tr("color.saved", "Saved {hex}", "hex", saved)}[saved == ""])),
		demo(tr("color.withAlphaAndSwatchesDemo", "With alpha and swatches"), "", "",
			input(tr, kit.ColorInput{DefaultValue: new(tela.Hex("#ec4899").WithAlpha(0.8)), Alpha: true, Swatches: brand})),
		demo(tr("color.asAFormRowDemo", "As a form row"), tr("color.asAFormRowNote", "A Field's label points to the button by id and names it, and the field's description describes it."), col,
			kit.Field{Label: tr("color.brand", "Brand color"), Description: tr("color.brandHint", "Used for buttons and links."), Class: "max-w-xs",
				Children: Div(Class("flex items-center gap-3"),
					input(tr, kit.ColorInput{Value: &fill, OnValueChange: setFill.Set, Swatches: brand}),
					chip(fill, "size-9"))}),
		demo(tr("color.disabledDemo", "Disabled"), "", "",
			input(tr, kit.ColorInput{DefaultValue: new(tela.Hex("#22c55e")), Disabled: true})),
	)
}
