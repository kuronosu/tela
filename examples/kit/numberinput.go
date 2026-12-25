package main

import (
	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/kit"
)

// The Number Input page. What a page shows is written with tr: in English here,
// and in Spanish and Arabic in the catalogs.

func numberInputPage() tela.Node {
	tr := useTr()
	guests := tela.UseValue(2)
	price := tela.UseValue(1250.5)
	const width = "max-w-40"
	return grid(
		demo(tr("numberInput.basicDemo", "Basic"), tr("numberInput.basicNote", "Type the number, press the buttons, or use the arrow keys: Page Up and Page Down take ten steps, Home and End go to the limits. A button that is held goes on."), col,
			kit.Field{Class: width, Label: tr("numberInput.guests", "Guests"), Description: tr("numberInput.guestsHint", "Between 1 and 12."),
				Children: kit.NumberInput[int]{Bind: guests, Min: new(1), Max: new(12)}},
			tela.C(func() tela.Node {
				return readout(tr("numberInput.table", "A table for {n}", "n", guests.Get()))
			})),
		demo(tr("numberInput.buttonsDemo", "Buttons"), tr("numberInput.buttonsNote", "Buttons places them: one over the other at the end, one at each side, or both at the end. The last two are easier to press with a finger."), col,
			kit.NumberInput[int]{Class: width, DefaultValue: 3, AriaLabel: tr("numberInput.stacked", "One over the other")},
			kit.NumberInput[int]{Class: width, DefaultValue: 3, Buttons: kit.NumberSides, AriaLabel: tr("numberInput.sides", "At the sides")},
			kit.NumberInput[int]{Class: width, DefaultValue: 3, Buttons: kit.NumberEnd, AriaLabel: tr("numberInput.end", "At the end")}),
		demo(tr("numberInput.decimalsDemo", "Decimals"), tr("numberInput.decimalsNote", "The type of the value says whether it has decimals. The number is written as the language does, and read the same way: change the language of the window."), col,
			kit.Field{Class: width, Label: tr("numberInput.price", "Price"), Description: tr("numberInput.priceHint", "In steps of a half."),
				Children: kit.NumberInput[float64]{Bind: price, Min: new(0.0), Step: 0.5}}),
		demo(tr("numberInput.statesDemo", "States"), tr("numberInput.statesNote", "At a limit, disabled, read-only and invalid."), col,
			kit.NumberInput[int]{Class: width, DefaultValue: 10, Max: new(10), AriaLabel: tr("numberInput.limit", "At its limit")},
			kit.NumberInput[int]{Class: width, DefaultValue: 10, Disabled: true, AriaLabel: tr("numberInput.disabled", "Disabled")},
			kit.NumberInput[int]{Class: width, DefaultValue: 10, ReadOnly: true, AriaLabel: tr("numberInput.readOnly", "Read only")},
			kit.NumberInput[int]{Class: width, DefaultValue: 10, Invalid: true, AriaLabel: tr("numberInput.invalid", "Invalid")}),
	)
}
