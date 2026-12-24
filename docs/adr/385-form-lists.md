# ADR-385: Lists in forms

- **Date:** 2026-12-24
- **Status:** Accepted by the owner. Amends ADR-380.

## Decision

- `Form.List(func(*T) *[]E)` returns a `kit.FormList[E]`: `Len`, `Key(i)`, `Field(i, at)`, a `FormField` as any other, `List(i, at)`, a list in a row, at any depth, `Error`, that of the slice, and `Add`, `Remove` and `Move`. It does not have the type of the form, so a component of rows works in any.
- Each row has a key that the form gives once. The errors and what the user did are kept by key, so they go with the row. The keys are in the same `Value` as the values: no build sees rows with the keys of others.
- Typing does not build what loops over the rows: all but `Get` follow the rows and the errors.
- `Update` and `Reset` keep the keys by index: the form cannot know what became of each row.
- `form.Errors` takes the address of an element, or of a field in it, and names it by its index, `lines.2.qty`.
- `Form.Refuse` reads the indices of a server as those of what was sent, and shows the message where the row is now.
- What belongs to a row that is gone is empty, and changing it warns.

## Why

With an index as the identity of a row, an error stayed in its place when the row above was removed.

## What it costs

- A change in a row copies its slice, and those of the rows it is in: others have the old ones.
- `h.Range` keys by index, so the rows need a loop, `lines.Key(i)` and `h.Nodes`.
