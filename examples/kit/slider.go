package main

import (
	"fmt"

	"github.com/kuronosu/tela"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/kit"
)

// The Slider page. What a page shows is written with tr: in English here,
// and in Spanish and Arabic in the catalogs.

func sliderPage() tela.Node {
	tr := useTr()
	volume, setVolume := tela.UseState(40.0)
	price, setPrice := tela.UseState([]float64{200, 800})
	var bands []tela.Child
	for i, band := range []struct{ key, name string }{
		{"Bass", tr("slider.bass", "Bass")}, {"Mid", tr("slider.mid", "Mid")}, {"Treble", tr("slider.treble", "Treble")},
	} {
		bands = append(bands, Div(Key(band.key), Class("flex flex-col items-center gap-3"),
			kit.Slider{Orientation: kit.Vertical, Class: "h-44", DefaultValue: new(float64(30 + 25*i)), AriaLabel: band.name},
			Span(Class("text-xs text-muted-foreground"), Text(band.name))))
	}
	return grid(
		demo(tr("slider.singleValueDemo", "Single value"), tr("slider.singleValueNote", "Dragging only repaints: the knob follows the pointer without the page being built on every move."), col,
			kit.Slider{Class: "max-w-sm", Value: &volume, OnValueChange: setVolume.Set, Step: 1, AriaLabel: tr("slider.volume", "Volume")},
			readout(tr("slider.volumeIs", "Volume: {value}%", "value", fmt.Sprintf("%.0f", volume)))),
		demo(tr("slider.rangeDemo", "Range"), tr("slider.rangeNote", "Values, with one per knob; the knobs never pass each other."), col,
			kit.Slider{Class: "max-w-sm", Values: &price, OnValuesChange: setPrice.Set, Min: 0, Max: 1000, Step: 10, MinStepsBetweenThumbs: 5,
				ThumbLabels: []string{tr("slider.minPrice", "Minimum price"), tr("slider.maxPrice", "Maximum price")}},
			readout(tr("slider.priceIs", "Price: ${min} - ${max}", "min", fmt.Sprintf("%.0f", price[0]), "max", fmt.Sprintf("%.0f", price[1])))),
		demo(tr("slider.stepsAndDisabledDemo", "Steps and disabled"), tr("slider.stepsAndDisabledNote", "Step 25 over 0 to 100; a disabled slider."), col,
			kit.Slider{Class: "max-w-sm", DefaultValue: new(50.0), Step: 25, AriaLabel: tr("slider.steps", "In steps of 25")},
			kit.Slider{Class: "max-w-sm", DefaultValue: new(70.0), Disabled: true, AriaLabel: tr("slider.disabled", "Disabled")}),
		demo(tr("slider.verticalDemo", "Vertical"), tr("slider.verticalNote", "A vertical slider has its Min at the bottom."), "flex flex-wrap items-end gap-10", Fragment(bands...)),
	)
}
