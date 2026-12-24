# ADR-385: Lists in forms

- **Date:** 2026-12-24
- **Status:** Accepted by the owner. Amends ADR-380.

## Decision

- `Form.List(func(*T) *[]E)` returns a `kit.FormList[E]`: `Field(i, at)`, a `FormField` as any other, `Key(i)`, `Add`, `Remove` and `Move`. It does not have the type of the form, so a component of rows works in any.
- Each row has a key, a number that the form gives and never uses twice. The errors and what the user did are kept by key, so they go with the row.
- The keys are in the same `Value` as the values: no build sees rows with the keys of others.
- `Update` and `Reset` keep the keys by index: the form cannot know what became of each row.
- `form.Errors` takes the address of an element, or of a field in it. `Fields` names it by its index, `lines.2.qty`.
- `Form.Refuse` reads the indices of a server as those of the values that were sent, and shows the message where the row is now.
- A change of a row copies the slice: other goroutines and `Get` have the old one.
- A field of a row that is gone gives the zero value, and setting it warns.

## Why

An order, a list of guests or of addresses is a form with rows, and with an index as their identity an error stayed in its place when the row above was removed.

## What it costs

- Setting a field of a row copies its slice.
- A list in a row of another has no `FormList`; `form.Errors` does reach its elements.
