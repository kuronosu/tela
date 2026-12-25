package uikit

import (
	"strings"

	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/platform/internal/reader"
)

// What VoiceOver is told of a stop: the part of access_ios.go that needs no
// iOS.

// accessTraits are the UIAccessibilityTraits that a stop has. Their values are
// the system's, which accessTraitNames names.
type accessTraits uint16

const (
	traitButton accessTraits = 1 << iota
	traitLink
	traitHeader
	traitImage
	traitSearch
	traitStatic
	traitSelected
	traitDisabled
	traitAdjustable
	traitUpdates
	traitTabs // of the group of the tabs
	// The next are those that a UISwitch and a UITextField have, private ones
	// included: the words "switch button" and "text field" come from them.
	traitSwitch
	traitField
	traitSecure
)

var accessTraitNames = map[accessTraits]string{
	traitButton:     "UIAccessibilityTraitButton",
	traitLink:       "UIAccessibilityTraitLink",
	traitHeader:     "UIAccessibilityTraitHeader",
	traitImage:      "UIAccessibilityTraitImage",
	traitSearch:     "UIAccessibilityTraitSearchField",
	traitStatic:     "UIAccessibilityTraitStaticText",
	traitSelected:   "UIAccessibilityTraitSelected",
	traitDisabled:   "UIAccessibilityTraitNotEnabled",
	traitAdjustable: "UIAccessibilityTraitAdjustable",
	traitUpdates:    "UIAccessibilityTraitUpdatesFrequently",
	traitTabs:       "UIAccessibilityTraitTabBar",
}

// traitsOfStop returns the traits of a stop.
func traitsOfStop(e *reader.Entry) accessTraits {
	n := e.Node
	var t accessTraits
	switch {
	case n.Kind == platform.AccessText:
		t = traitStatic
	case e.Editable():
		if t = traitField; n.Has(platform.AccessProtected) {
			t |= traitSecure
		}
		if n.Role == "searchbox" {
			t |= traitSearch
		}
	case e.Toggle() != platform.ToggleUnset:
		t = traitSwitch
	case n.Role == "link":
		t = traitLink
	case n.Role == "img", n.Role == "image", n.Role == "math":
		t = traitImage
	case n.Role == "progressbar", n.Role == "meter":
		t = traitUpdates
	case e.Adjustable():
		// The value and the hint of an adjustable element say what it is.
	case n.Actions.Has(platform.AccessActionDefault):
		t = traitButton
	case e.Heading == 0:
		t = traitStatic
	}
	if e.Heading > 0 {
		t |= traitHeader
	}
	if e.Adjustable() {
		t |= traitAdjustable
	}
	if e.Selected() {
		t |= traitSelected
	}
	if n.Has(platform.AccessDisabled) {
		t |= traitDisabled
	}
	return t
}

// accessValue returns the value of a stop. on and off are those of a UISwitch;
// expands tells that the system says by itself whether it is expanded.
func accessValue(e *reader.Entry, words platform.Strings, on, off string, expands bool) string {
	n := e.Node
	if e.Editable() {
		if n.Value == "" && n.Placeholder != e.Label {
			return n.Placeholder
		}
		return n.Value // nothing else: VoiceOver compares it as one types
	}
	var out []string
	switch e.Toggle() {
	case platform.ToggleTrue:
		out = append(out, on)
	case platform.ToggleFalse:
		out = append(out, off)
	case platform.ToggleMixed:
		out = append(out, words.Get(platform.StringAccessMixed, "Partially checked"))
	}
	if s := e.Value(); s != "" {
		out = append(out, s)
	}
	if open, ok := e.Expands(); ok && !expands {
		if open {
			out = append(out, words.Get(platform.StringAccessExpanded, "Expanded"))
		} else {
			out = append(out, words.Get(platform.StringAccessCollapsed, "Collapsed"))
		}
	}
	if n.Has(platform.AccessBusy) {
		out = append(out, words.Get(platform.StringAccessBusy, "Busy"))
	}
	return strings.Join(out, ", ")
}

// containerType returns the UIAccessibilityContainerType of a group, which
// VoiceOver tells as it goes in and out of it.
func containerType(e *reader.Entry) int {
	const none, list, landmark, semantic = 0, 2, 3, 4
	switch n := e.Node; {
	case n == nil:
		return none
	case n.Role == "list", n.Role == "listbox", n.Role == "menu", n.Role == "tree", n.Role == "feed":
		return list
	case reader.Landmark(n.Role):
		return landmark
	case e.Label != "":
		return semantic
	}
	return none
}

// members returns what the container e has, in order. An object of UIKit is an
// element or a container, never both: what is inside a stop follows it.
func members(e *reader.Entry) []*reader.Entry {
	var out []*reader.Entry
	for _, k := range e.Kids {
		out = append(out, k)
		if k.Stop {
			out = append(out, members(k)...)
		}
	}
	return out
}

// containerOf returns the group that has e among its members.
func containerOf(e *reader.Entry) *reader.Entry {
	for e = e.Up; e != nil && e.Stop; e = e.Up {
	}
	return e
}

// scrollDirection returns where the reader goes with a
// UIAccessibilityScrollDirection: down is what comes below, as the scroll bar
// moves, but right is the way of the fingers, which shows what is on the left
// (as Flutter's engine found).
func scrollDirection(d int) (to [2]reader.Direction, ok bool) {
	switch d {
	case 1: // right
		return [2]reader.Direction{reader.Left, reader.Left}, true
	case 2: // left
		return [2]reader.Direction{reader.Right, reader.Right}, true
	case 3:
		return [2]reader.Direction{reader.Up, reader.Up}, true
	case 4:
		return [2]reader.Direction{reader.Down, reader.Down}, true
	case 5: // next
		return [2]reader.Direction{reader.Down, reader.Right}, true
	case 6: // previous
		return [2]reader.Direction{reader.Up, reader.Left}, true
	}
	return to, false
}

// stopAction returns what a double tap on e does. ok is false when VoiceOver
// has to touch the place instead: a text inside something that is clicked.
func stopAction(e *reader.Entry) (a platform.AccessAction, ok bool) {
	has := e.Node.Actions.Has
	switch {
	case e.Node.Has(platform.AccessDisabled):
		return 0, true // nothing, and no touch either
	case e.Editable() && has(platform.AccessActionFocus):
		return platform.AccessActionFocus, true // the keyboard comes with it
	case has(platform.AccessActionDefault):
		return platform.AccessActionDefault, true
	case e.Adjustable():
		return 0, true // a touch would move it to its middle
	case has(platform.AccessActionExpand) && e.Node.Expanded != platform.ToggleTrue:
		return platform.AccessActionExpand, true
	case has(platform.AccessActionCollapse):
		return platform.AccessActionCollapse, true
	}
	return 0, false
}
