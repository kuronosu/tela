# ADR-445: Sticky columns in a virtual table

- **Date:** 2026-12-26
- **Status:** Proposed (the owner reviews it). Amends ADR-139, ADR-199, ADR-263.

## Decision

- **A `kit.Table` with `RowHeight` and `Sticky` columns is laid out as a plain one:** one scroll container, and in its grid an `h.VirtualList` without a scroll of its own. Its pixels are a plain table's. The footer and the caption therefore come after the last row; without sticky columns they stay in view, as before.
- **The last columns can be `Sticky` too**, in every table, and stay at the end edge. A sticky column between others is a dev panic.
- **The table is `isolate`:** its scrollbars are over the sticky cells.
- **An `Alert`'s action is a column of its grid**, of no height: no measuring, no second build. End padding in `Class` now moves the action.
- **Left:** `Input` measures a wide `EndContent`. Its border is the field's own, and no CSS padding follows the width of a sibling; shadcn's `InputGroup` moves the border to the wrapper, another recipe for every look. `kit.Markdown` builds every block: 100 take 15 ms, 5000 take 0.8 s, nearly half of it shaping. A list of its blocks would take from a selection and from a screen reader what is out of view.

## Why

A sticky cell sticks to its nearest scroll container, which was the list of the rows and not what scrolls sideways.

## Changes

`kit/table.go`, `kit/alert.go`. With 100,000 rows and 20 columns, three of them sticky, a frame of a sideways scroll takes about 2 ms at 1000x700.
