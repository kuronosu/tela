# ADR-440: Absolute boxes, overflowing items and edges on printed pages

- **Date:** 2026-12-26
- **Status:** Proposed (the owner reviews it). Amends ADR-330, ADR-334 and ADR-403.

## Decision

- **Absolute boxes** never move where a page ends, also when they stick out of the box they are placed in: the pages cut them, before that box too, and pages are added for what is left. One placed in the root by its insets counts from the top of the first page, the pages stitched together.
- **An item of a broken row that paints past its strip** (a line, a shadow) is a list of its own, which the strips beside draw where the item is.
- **A stretched item** is, after a break, as tall as what its fragments leave of the row's height, or as its content.
- **Images of pages** (`Document.DrawPage`, so Windows' printing) round the edges of upright rectangles to whole pixels (`raster.Options.SnapRects`): two that meet share the pixel edge at any resolution. A PDF does not know the pixels: there an opaque split box is painted under the edge between its parts, unless a shadow or an item that overflows crosses it (a faint line can stay).

## Why

The first three are what Chromium's PDFs show. For the edges, Chromium paints a box once; Tela paints a page in parts, and anti-aliased clips that meet inside a pixel let the paper through. One list per item for every row was rejected: only items that overflow need it.

## Changes

`internal/core/print.go`, `internal/gfx/raster`, `print.go`.
