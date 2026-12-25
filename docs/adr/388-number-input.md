# ADR-388: `kit.NumberInput`

- **Date:** 2026-12-24
- **Status:** Accepted by the owner.

## Decision

- `kit.NumberInput[T]` is a field for a number of any integer or float type: `Bind`, `Min`, `Max`, `Step`. It follows React Aria's `useNumberField`.
- `Min` and `Max` are pointers, `Min: new(1)`; nil is no limit.
- `Buttons` places its two buttons: one over the other at the end (`NumberStacked`, the default), `NumberSides` or `NumberEnd`.
- The number is written and read as the language of the field does; there are no format options yet.
- A separator of groups that the user types and that cannot be one is read as that of the decimals, since keypads have a point: `1.5` in Spanish is one and a half, not 15. So is a point or a comma that is nothing in the language, as in French. An integer makes no number of it.
- It writes at least the decimals of `Step`. A form sends the number and not its text (`core.OwnValue`).
- The value follows each key that makes a number within the limits. The rest stays as text until the user leaves the field, which clamps and writes it again. What another change makes of the value replaces the text.

## Why

- A number in a form was an `Input` with a text to parse by hand, which got the languages, the limits and what is half typed wrong.
- 0 is the most common limit, so a zero `Min` cannot be "none". Infinities do not exist in the integers.
- The three layouts stay because the default is small for a finger; the other two are easier on touch.

## What it changes

- `kit.Style` has a `NumberInput`, and each look its own.
- A widget that takes a number from an assistive technology gets it as a number also when it is a text field.
- `aria.UsePress` counts what reaches out of the element's box as the element, for a target larger than its button.
