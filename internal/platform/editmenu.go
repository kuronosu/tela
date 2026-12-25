package platform

// EditItems are the commands of the menu for a selection that a finger made
// (ADR-410).
type EditItems uint8

// The commands, in the order a menu shows them.
const (
	EditCut EditItems = 1 << iota
	EditCopy
	EditPaste
	EditSelectAll
)
