package uikit

import (
	"testing"

	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/platform/internal/reader"
)

func TestAccessStops(t *testing.T) {
	const click, more, focus = platform.AccessActionDefault, platform.AccessActionIncrement, platform.AccessActionFocus
	type node = platform.AccessNode
	acts := platform.AccessActionsOf
	for _, tc := range []struct {
		name    string
		n       node
		heading int
		traits  accessTraits
		value   string
		action  platform.AccessAction
		done    bool // without a touch
	}{
		{"text", node{Kind: platform.AccessText}, 0, traitStatic, "", 0, false},
		{"heading", node{Role: "heading"}, 2, traitHeader, "", 0, false},
		{"button", node{Role: "button", Actions: acts(click)}, 0, traitButton, "", click, true},
		{"disabled", node{Role: "button", States: platform.AccessDisabled, Actions: acts(click)}, 0, traitButton | traitDisabled, "", 0, true},
		{"pressed", node{Role: "button", Pressed: platform.ToggleTrue, Actions: acts(click)}, 0, traitSwitch, "on", click, true},
		{"checkbox", node{Role: "checkbox", Actions: acts(click)}, 0, traitSwitch, "off", click, true},
		{"mixed", node{Role: "checkbox", Checked: platform.ToggleMixed, Actions: acts(click)}, 0, traitSwitch, "A medias", click, true},
		{"radio", node{Role: "radio", Checked: platform.ToggleTrue, Actions: acts(click)}, 0, traitButton | traitSelected, "", click, true},
		{"tab", node{Role: "tab", Selected: platform.ToggleTrue, Actions: acts(click)}, 0, traitButton | traitSelected, "", click, true},
		{"link", node{Role: "link", Current: "page", Actions: acts(click)}, 0, traitLink | traitSelected, "", click, true},
		{"slider", node{Role: "slider", Value: "30", Actions: acts(more)}, 0, traitAdjustable, "30", 0, true},
		{"menu button", node{Role: "button", Expanded: platform.ToggleFalse, Actions: acts(click)}, 0, traitButton, "Collapsed", click, true},
		{"field", node{Role: "textbox", Placeholder: "you@", States: platform.AccessBusy, Actions: acts(click, focus)}, 0, traitField, "you@", focus, true},
		{"password", node{Role: "textbox", Value: "•••", States: platform.AccessProtected, Actions: acts(focus)}, 0, traitField | traitSecure, "•••", focus, true},
	} {
		e := &reader.Entry{Node: &tc.n, Stop: true, Heading: tc.heading}
		if got := traitsOfStop(e); got != tc.traits {
			t.Errorf("%s: traits %b, want %b", tc.name, got, tc.traits)
		}
		if got := accessValue(e, platform.Strings{platform.StringAccessMixed: "A medias"}, "on", "off", false); got != tc.value {
			t.Errorf("%s: value %q, want %q", tc.name, got, tc.value)
		}
		if a, done := stopAction(e); a != tc.action || done != tc.done {
			t.Errorf("%s: %v, %v", tc.name, a, done)
		}
	}
}

func TestMembers(t *testing.T) {
	root := &reader.Entry{}
	add := func(up *reader.Entry, stop bool) *reader.Entry {
		e := &reader.Entry{Up: up, Stop: stop}
		up.Kids = append(up.Kids, e)
		return e
	}
	list := add(root, false)
	item := add(list, true)
	inner := add(item, true)
	last := add(list, true)
	got := members(list)
	if len(got) != 3 || got[0] != item || got[1] != inner || got[2] != last || len(members(root)) != 1 {
		t.Errorf("members: %v", got)
	}
	if containerOf(inner) != list || containerOf(list) != root {
		t.Error("containerOf")
	}
}
