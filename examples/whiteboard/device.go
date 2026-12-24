package main

import (
	"slices"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/desktop"
)

// What is kept on this device: the name of the person and the boards that they
// opened.

// opened is a board that was, on this device.
type opened struct{ ID, Title string }

// device is what is kept here, and not on the server. A preview gives one, so
// that it neither shows nor changes what is kept here.
type device struct {
	Name   string
	Boards []opened // the last one first
	Server string   // where its boards are
}

var (
	thisDevice    = new(device) // stands for the real one
	previewDevice = tela.CreateContext(thisDevice)
)

// useLately returns the boards opened here, and what to call when one opens.
func useLately() ([]opened, func(opened)) {
	preview := tela.UseContext(previewDevice)
	lately, set := desktop.UseSetting("whiteboard.boards", []opened(nil))
	if preview != thisDevice {
		return preview.Boards, func(opened) {}
	}
	return lately, func(o opened) {
		const most = 8
		set.Update(func(all []opened) []opened {
			all = slices.DeleteFunc(slices.Clone(all), func(a opened) bool { return a.ID == o.ID })
			all = append([]opened{o}, all...)
			return all[:min(len(all), most)]
		})
	}
}

// useName returns the name of the person, "" before they gave one.
func useName() (string, func(string)) {
	preview := tela.UseContext(previewDevice)
	name, set := desktop.UseSetting("whiteboard.name", "")
	if preview != thisDevice {
		return preview.Name, func(string) {}
	}
	return name, set.Set
}

// useLink returns the link of a board, "" when it has none.
func useLink(id string) string {
	if preview := tela.UseContext(previewDevice); preview != thisDevice {
		return preview.Server + "/b/" + id
	}
	return boardLink(id)
}
