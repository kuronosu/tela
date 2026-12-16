# ADR-334: The items of a row break each on its own on a page

- **Date:** 2026-12-14
- **Status:** Accepted. Amends ADR-328 and ADR-330.

## Decision

A page that ends inside a row of a flex box laid out in rows or of a grid breaks each item on its own, as Chromium does (parallel flows, CSS Fragmentation 3): each item is a flow with its own gaps, break values, orphans, widows and forced breaks, and nested rows recurse. An item that cannot break where it may moves the page's end before the row when a gap fits. The next page shows each item's rest from where it broke, and what follows the row below the tallest rest. A page is drawn in slices: the document's part, then a strip per item, each clipped and shifted on its own, with its fills and the repeated bands of its own tables. Strips meet on whole pixels of the paper (96 dpi): an edge inside a pixel would leave a seam of two anti-aliased clips.

Amended the same day: a split box's outline has the box's corners on every fragment, at its breaks too, while its background, border, shadow, mask and overflow clip have them only at its real ends (Chromium). A break-before on an item's first child and a break-after on its last one (through paddings and nested rows) are the item's, so the row's, as CSS propagates them. An item that starts on the page after the row's line (an alignment or a margin between) and cannot break where it may on it, or only where it avoids, goes whole to the top of the next page, as Chromium breaks before it; at the line's top it still moves the row. In an item's strip, the boxes around the row (its container and their ancestors in the row's flow) draw their decorations and outline where the row's fragment is, so a gradient or an image of theirs spans the strips as one (Chromium): a marker each in the document's list, drawn at the row's shift. So are their masks, clip paths, backdrop filters and overflow clips (bracket markers, `gfx.Builder.BracketMarker`, which each slice pushes for its page's fragment), and a split box's clip path is resolved in each fragment, from its top, as tall as the fragments stitched together (Chromium).

An absolutely positioned box placed in a box around a broken row (its containing block; its parent, with no top or bottom inset) is no item's: every strip draws it where that box's fragment puts it, its insets from the edges of the fragments stitched together (Chromium).

## Why

Chromium's PDFs of such rows, nested rows and nested tables (TestPrintParallelFlows, TestPrintNestedTables) differed from Tela's one cut per page: columns broke early, and a short item beside a long one moved to the next page.

## Changes

`internal/core/print.go` (`pageFlow`, `pageRow`, `flowCut`). `PrintPage.Top` after a broken row is the row's end less the tallest rest: it can be before the end of the page before.
