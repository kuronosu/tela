package core

import "image"

// phoneOnly is what only the windows of phones need: the backgrounds and the colors
// under the bars of the system (insets.go) and the system's menu of a selection
// (touchsel.go). It is nil in an app for a desktop, whose windows have neither,
// and nothing but UsePhone names those functions, so the linker leaves them out
// of its binary.
var phoneOnly *phoneWork

type phoneWork struct {
	place  func(t *Tree, bx, parent *Box) bool
	mark   func(t *Tree)
	same   func(t *Tree, bx *Box) bool
	colors func(v *winView, damage []image.Rectangle)
	menu   func(v *winView)
}

// UsePhone makes the windows work as those of phones where their platform.Window
// says so. Phones and browsers do from the start (phone_on.go); a test that
// plays a phone elsewhere, as those of telatest, calls it before its first tree.
func UsePhone() {
	phoneOnly = &phoneWork{
		place:  (*Tree).placeEdgeBox,
		mark:   (*Tree).markEdgeBoxes,
		same:   (*Tree).sameEdgeBox,
		colors: (*winView).sendBarColors,
		menu:   (*winView).sendEditMenu,
	}
}
