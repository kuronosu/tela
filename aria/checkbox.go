// Portions of this file follow React Aria's useCheckbox, useSwitch and
// useToggle (https://github.com/adobe/react-spectrum,
// packages/@react-aria/checkbox, packages/@react-aria/switch and
// packages/@react-aria/toggle), Copyright 2020 Adobe, licensed under the
// Apache License, Version 2.0. See THIRD_PARTY.md.

package aria

import (
	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/internal/core"
)

// UseCheckbox returns the props of a checkbox (React Aria's useCheckbox):
// press (a click or a tap toggles it, and so does Space, but not Enter,
// as in HTML), the "checkbox" role, `aria-checked`, a tab stop, the
// disabled and read-only states and an ID for a Label. The `checked:`
// variant, and `peer-checked:` and `group-checked:`, match it while it is
// selected (so do `aria-checked:` and its peer and group forms).
//
//	box := aria.UseCheckbox(aria.ToggleOptions{DefaultSelected: true})
//	return Div(Class("flex items-center gap-2"),
//	    Button(box.Props, Class("size-4 rounded border checked:bg-primary")),
//	    Label(For(box.ID), Text("Notifications")))
//
// Render a checkbox with a Button, so that a Label can name it and toggle
// it when it is clicked: Tela's Label does that for an Input, a Textarea
// or a Button.
//
// With an h.Name on the element, a form of web.SubmitTo sends the checkbox as a
// browser does: true for a bool of the request, and nothing while it is not
// checked. In a page without the program it is the browser's own, so leave it its
// state (DefaultSelected), and have in it at all times what shows that it is
// checked:
//
//	Button(box.Props, Name("terms"), Class("group size-4 rounded border checked:bg-primary"),
//	    Icon(check, Class("invisible group-checked:visible")))
//
// Selected, DefaultSelected, OnChange and Indeterminate follow
// [ToggleOptions]. An indeterminate checkbox matches the
// aria-[checked=mixed]: variant and neither checked: nor aria-checked:.
func UseCheckbox(o ToggleOptions) ToggleResult { return useCheck(o, "checkbox") }

// UseSwitch returns the props of a switch (React Aria's useSwitch): the
// same as [UseCheckbox] with the "switch" role.
//
//	sw := aria.UseSwitch(aria.ToggleOptions{Selected: &on, OnChange: setOn.Set})
//	return Button(sw.Props, Class("h-6 w-11 rounded-full bg-muted checked:bg-primary"),
//	    Span(Class("block size-5 rounded-full bg-white transition checked:translate-x-5")))
func UseSwitch(o ToggleOptions) ToggleResult { return useCheck(o, "switch") }

func useCheck(o ToggleOptions, role string) ToggleResult {
	core.QuietHooks(true) // a page says what it needs by the handlers
	defer core.QuietHooks(false)
	selected, toggle, st := useToggleState(o)
	id := useToggleID(o)
	// Enter does nothing on a checkbox: only Space and clicks toggle.
	props, pressed, ref := usePressCore(pressConfig{PressOptions: o.press(toggle)})
	checked := h.AriaChecked(selected)
	if o.Indeterminate && role == "checkbox" {
		checked = h.AriaCheckedMixed()
	}
	ps := []tela.Prop{h.Role(role), h.Disabled(o.Disabled), h.ID(id), checked, readOnlyProp(o.ReadOnly)}
	if !o.Disabled {
		ps = append(ps, h.TabIndex(0))
	}
	return ToggleResult{
		Selected: selected, Pressed: pressed, ID: id, Ref: ref,
		Props: core.ChoiceProps(o.choice(toggle, st), props, core.MergeProps(ps...)),
	}
}
