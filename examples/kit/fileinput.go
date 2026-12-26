package main

import (
	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/desktop"
	"github.com/kuronosu/tela/kit"
)

// The File Input page. What a page shows is written with tr: in English here, and
// in Spanish and Arabic in the catalogs.

func fileInputPage() tela.Node {
	tr := useTr()
	const width = "max-w-xs"
	images := []desktop.FileFilter{{Name: tr("fileInput.images", "Images"), Patterns: []string{"*.png", "*.jpg", "*.webp"}}}
	return grid(
		demo(tr("fileInput.basicDemo", "Basic"), tr("fileInput.basicNote", "Press it and choose a file. A form with web.SubmitTo sends it, and an app that does something else with a file asks for it with desktop.OpenFile."), col,
			kit.Field{Class: width, Label: tr("fileInput.contract", "Contract"), Description: tr("fileInput.contractHint", "Any type, up to 10 MB."),
				Children: kit.FileInput{}}),
		demo(tr("fileInput.filtersDemo", "Filters"), tr("fileInput.filtersNote", "Filters are the types that the dialog offers. The server checks what it gets."), col,
			kit.Field{Class: width, Label: tr("fileInput.photo", "Photo"), Children: kit.FileInput{Filters: images}}),
		demo(tr("fileInput.statesDemo", "States"), tr("fileInput.statesNote", "Disabled, and with the error of its field."), col,
			kit.FileInput{Class: width, Disabled: true, AriaLabel: tr("fileInput.disabled", "Disabled")},
			kit.Field{Class: width, Label: tr("fileInput.receipt", "Receipt"), Error: tr("fileInput.missing", "Choose a file."), Children: kit.FileInput{}}),
	)
}
