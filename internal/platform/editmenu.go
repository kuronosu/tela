package platform

// The menu of the system for a selection that a finger made (ADR-388).

// EditItems are the commands of an edit menu.
type EditItems uint8

// The commands, in the order a menu shows them.
const (
	EditCut EditItems = 1 << iota
	EditCopy
	EditPaste
	EditSelectAll
)

// EditMenu is a menu that a window shows for the selected text, or for the
// caret of the focused field.
type EditMenu struct {
	// Items are the commands it has, one at least.
	Items EditItems
	// Area is what it is for, in the window: the part of the selection that
	// shows, with its handles. The menu goes above it, or below when there is
	// no room.
	Area Rect
	// Shown is the part of the window that the menu may cover: without the
	// bars of the system and the on-screen keyboard.
	Shown Rect
}

// EditMenuer is an optional interface of a [Window] whose system has an edit
// menu: iOS's knows that the user asked for a paste, so the app reads the
// clipboard without a question. Without it the layers above draw one. The
// commands chosen go to the [EditMenuHandler].
type EditMenuer interface {
	// HasEditMenu reports whether the system has the menu (iOS 16). It does
	// not change while the window is open.
	HasEditMenu() bool
	// SetEditMenu shows the menu, moves it, or hides it when m is nil.
	SetEditMenu(m *EditMenu)
}

// EditMenuHandler is an optional interface of a [Handler]: what the user does
// with the menu of an [EditMenuer]. The backend calls it on the UI thread,
// outside HandleEvent.
type EditMenuHandler interface {
	// EditMenuChosen runs one command, which the menu had. text is what
	// EditPaste inserts: the backend read the clipboard, as the system lets
	// only the menu's own command do it without asking.
	EditMenuChosen(w Window, item EditItems, text string)
	// EditMenuClosed tells that the menu went away and SetEditMenu did not
	// ask for it: a tap outside. It follows EditMenuChosen too.
	EditMenuClosed(w Window)
}
