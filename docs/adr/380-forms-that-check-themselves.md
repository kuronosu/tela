# ADR-380: Forms that check themselves

- **Date:** 2026-12-24
- **Status:** Accepted by the owner. Amends ADR-379.

## Decision

- `kit.UseForm(initial, check)` holds the struct of a form. `Form.Field` gives a field of it, a `tela.Binding` for the `Bind` of a control, with the `Error` to show now, which the app gives to `kit.Field`.
- An error shows when the user leaves a field that they changed; all of them when they send the form, which focuses the first. From then on they follow what is typed. The submit button stays enabled.
- `check` is `func(*T, *form.Errors)`: `e.Add(&a.Email, "...")`. The field is its address, so a wrong one does not compile, and rules of two fields are plain Go.
- Package `form` has `Errors` and `Check` and imports nothing of Tela: a type has its rules without a screen, and a server runs the same ones.
- `Form.Refuse` shows a server's messages at their fields (`web.Error.Fields`).

## Why

- A func and not an interface with a `Check` method: one type may have two forms with other rules, and rules may capture the language or a limit. A method is given as it is.
- An error that appears moves what is below it, so leaving a field by a press waits for the click to end.

## What it costs

- An address in a slice or a map is not a field: an error of an element goes to the field with the slice.
- The form knows when the user leaves the controls of `kit` only; others show their errors when it is sent.
