# ADR-425: Checkboxes, radios and selects in the forms of pages

- **Date:** 2026-12-25
- **Status:** Accepted: the owner asked for it. Amends ADR-364.

## Decision

- **A `Name` makes it a field**, as on an `Input`: on `kit.Checkbox`, `Switch`, `RadioGroup` and `Select`, and `h.Name` on an element with the props of `aria.UseCheckbox`, a radio or the trigger of `UseSelect`. A form of `web.SubmitTo` sends `on`, or the key as text; nothing for what is off, as HTML.
- **In a page of a server** it is the `<input>` or the `<select>` of HTML, over an element with the same classes. `checked:` and `focus-visible:` ask the field, with `:has()`. The CSS for it is only in pages that have one.
- **The state is the field's.** `Checked`, `Value` and the funcs for changes need the program, and the page's needs say so. A child built only while it is on is not in the page: `kit` puts it there always, a component of one's own uses `group-checked:`.

## Why

The hooks of `aria` keep their state in Go, which a page does not have. A hidden field beside a button would need a script. A component of its own for pages would be a second thing to learn.

## Changes

`core.Choice` says what a form sends of an element that is no text field. What was checked or chosen before the program starts is given to it, by the field's name.
