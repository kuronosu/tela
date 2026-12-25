# ADR-424: An indeterminate checkbox

- **Date:** 2026-12-25
- **Status:** Accepted: the owner approved the props. Extends ADR-097, ADR-100 and ADR-171.

## Decision

- `Indeterminate` in `aria.ToggleOptions` (only `UseCheckbox` reads it) and in
  `kit.Checkbox`, as React Aria's `isIndeterminate`: it wins over the state in
  the look and the announcement, does not change by itself, and a press still
  asks for the opposite of the state.
- `h.AriaCheckedMixed()` sets `aria-checked="mixed"`; it replaces
  `AriaChecked`, whose argument stays a bool.
- The classes get Tailwind's `aria-[checked=mixed]:`. `checked:` and
  `aria-checked:` match only "true".
- The look is the checked box with Lucide's `minus`. shadcn/ui's new-york-v4
  classes style the checked state only.

## Why

A "select all" box over a partly selected list had no state to show. The
variant is what Tailwind writes for that attribute, and lets the kit's recipe,
and other looks, fill the box.
